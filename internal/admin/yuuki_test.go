package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/MikioNatsu/tensei_v2/internal/yuuki"
)

// fakeAI stands in for ai_service: it records the last request and answers
// with status and reply.
type fakeAI struct {
	srv *httptest.Server

	mu     sync.Mutex
	status int
	reply  string
	last   map[string]any
	key    string
	calls  int
}

func newFakeAI(t *testing.T) *fakeAI {
	f := &fakeAI{status: 200, reply: "Salom! 🌸"}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls++
		f.key = r.Header.Get("X-Internal-Key")
		f.last = nil
		_ = json.NewDecoder(r.Body).Decode(&f.last)
		if r.URL.Path != "/yuuki/chat" {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(f.status)
		_ = json.NewEncoder(w).Encode(map[string]any{"reply": f.reply, "via": "model"})
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAI) set(status int, reply string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status, f.reply = status, reply
}

func (f *fakeAI) request() (map[string]any, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last, f.key
}

func TestYuukiChat(t *testing.T) {
	a := newApp(t, "yuuki")
	alice := a.staff(2101, "user")
	guest := a.browser()
	a.giveQuest(alice.id, "d_yuuki")
	a.exec(`UPDATE economy_config SET value = '{"daily":{"free":2,"premium":5,"vip":9},"max_length":40,"history":2,"keep_days":30}' WHERE key = 'yuuki.rules'`)
	a.set.Invalidate()

	if code, _ := guest.do("GET", "/yuuki", nil); code != 401 {
		t.Fatalf("guest state = %d", code)
	}
	st := alice.must(200, "GET", "/yuuki", nil)
	if st["enabled"] != true || st["limit"].(float64) != 2 || st["used"].(float64) != 0 || len(st["messages"].([]any)) != 0 {
		t.Fatalf("state = %v", st)
	}

	if code, body := alice.do("POST", "/yuuki/chat", map[string]any{"message": "   "}); code != 400 || body["error"].(map[string]any)["code"] != "bad_body" {
		t.Fatalf("empty = %d %v", code, body)
	}
	if code, _ := alice.do("POST", "/yuuki/chat", map[string]any{"message": "this message is far longer than forty characters"}); code != 400 {
		t.Fatalf("long = %d", code)
	}

	r := alice.must(200, "POST", "/yuuki/chat", map[string]any{"message": "Salom Yuuki", "lang": "uz"})
	if r["answer"].(map[string]any)["body"] != "Salom! 🌸" || r["used"].(float64) != 1 {
		t.Fatalf("reply = %v", r)
	}
	quests := r["rewards"].(map[string]any)["quests"].([]any)
	if len(quests) != 1 || quests[0].(map[string]any)["done"] != true {
		t.Fatalf("talk_yuuki quest = %v", quests)
	}
	req, key := a.ai.request()
	if key != "test-key" || req["lang"] != "uz" || req["name"] == "" {
		t.Fatalf("ai request = %v key %q", req, key)
	}
	if msgs := req["messages"].([]any); len(msgs) != 1 {
		t.Fatalf("first question carries history: %v", msgs)
	}
	// ai_service never gets ids.
	if _, ok := req["user_id"]; ok {
		t.Fatal("user id sent to ai_service")
	}

	// A failed answer doesn't count and isn't kept.
	a.ai.set(503, "")
	if code, body := alice.do("POST", "/yuuki/chat", map[string]any{"message": "Hali bormisan?"}); code != 503 || body["error"].(map[string]any)["code"] != "yuuki_busy" {
		t.Fatalf("busy = %d %v", code, body)
	}
	if n := a.scalar(`SELECT count(*) FROM yuuki_messages WHERE user_id = $1`, alice.id); n != 2 {
		t.Fatalf("messages after a failed answer = %d", n)
	}

	a.ai.set(200, "Ikkinchi javob")
	alice.must(200, "POST", "/yuuki/chat", map[string]any{"message": "Yana savol", "lang": "ru"})
	req, _ = a.ai.request()
	if msgs := req["messages"].([]any); len(msgs) != 3 { // 2 earlier + the question
		t.Fatalf("history = %v", msgs)
	}
	if code, body := alice.do("POST", "/yuuki/chat", map[string]any{"message": "Uchinchi"}); code != 429 || body["error"].(map[string]any)["code"] != "yuuki_limit" {
		t.Fatalf("limit = %d %v", code, body)
	}

	// Clearing hides the chat but keeps today's count.
	alice.must(204, "DELETE", "/yuuki", nil)
	st = alice.must(200, "GET", "/yuuki", nil)
	if len(st["messages"].([]any)) != 0 || st["used"].(float64) != 2 {
		t.Fatalf("after clear = %v", st)
	}
	if n := a.scalar(`SELECT count(*) FROM yuuki_messages WHERE user_id = $1 AND body <> ''`, alice.id); n != 0 {
		t.Fatalf("text kept after clear: %d rows", n)
	}
	if code, _ := alice.do("POST", "/yuuki/chat", map[string]any{"message": "Endi-chi?"}); code != 429 {
		t.Fatalf("clear reset the limit: %d", code)
	}

	// VIP gets their own limit.
	a.exec(`INSERT INTO user_tiers (user_id, vip_until) VALUES ($1, now() + interval '30 days') ON CONFLICT (user_id) DO UPDATE SET vip_until = EXCLUDED.vip_until`, alice.id)
	if st := alice.must(200, "GET", "/yuuki", nil); st["limit"].(float64) != 9 {
		t.Fatalf("vip limit = %v", st["limit"])
	}

	// A banned user can't send.
	bob := a.staff(2102, "user")
	a.exec(`UPDATE users SET banned_at = now() WHERE id = $1`, bob.id)
	if code, _ := bob.do("POST", "/yuuki/chat", map[string]any{"message": "hi there"}); code != 403 {
		t.Fatalf("banned = %d", code)
	}
}

func TestYuukiOffAndPurge(t *testing.T) {
	a := newApp(t, "yuuki_off")
	alice := a.staff(2111, "user")
	ctx := context.Background()

	off := yuuki.NewService(yuuki.Options{Pool: a.pool, Settings: a.set, Log: quiet})
	st, err := off.State(ctx, alice.id, nil)
	if err != nil || st.Enabled {
		t.Fatalf("off state = %+v, %v", st, err)
	}
	if _, err := off.Ask(ctx, alice.id, "salom", "uz"); !errors.Is(err, yuuki.ErrOff) {
		t.Fatalf("off ask = %v", err)
	}

	// Chats older than keep_days (30) are purged; recent ones stay.
	a.exec(`INSERT INTO yuuki_messages (user_id, role, body, created_at) VALUES
		($1, 'user', 'old', now() - interval '40 days'),
		($1, 'assistant', 'old answer', now() - interval '40 days'),
		($1, 'user', 'new', now() - interval '1 day')`, alice.id)
	n, err := off.Purge(ctx)
	if err != nil || n != 2 {
		t.Fatalf("purge = %d, %v", n, err)
	}
	if left := a.scalar(`SELECT count(*) FROM yuuki_messages WHERE user_id = $1`, alice.id); left != 1 {
		t.Fatalf("left after purge = %d", left)
	}
}
