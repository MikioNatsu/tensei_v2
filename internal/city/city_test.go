package city_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/db"
	"github.com/MikioNatsu/tensei_v2/internal/api"
	"github.com/MikioNatsu/tensei_v2/internal/avatar"
	"github.com/MikioNatsu/tensei_v2/internal/catalog"
	"github.com/MikioNatsu/tensei_v2/internal/city"
	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/identity"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db/dbtest"
	"github.com/MikioNatsu/tensei_v2/internal/platform/ratelimit"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/playback"
	"github.com/MikioNatsu/tensei_v2/internal/progress"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

const botToken = "test-bot-token"

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time          { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Advance(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

type app struct {
	t        *testing.T
	pool     *pgxpool.Pool
	srv      *httptest.Server
	clock    *clock
	settings *economy.Settings
}

func newApp(t *testing.T) *app {
	t.Helper()
	pool := dbtest.Fresh(t, "city")
	if _, err := pool.Exec(context.Background(), db.DevSeed); err != nil {
		t.Fatal(err)
	}
	clk := &clock{t: time.Now()}
	settings := economy.NewSettings(store.New(pool), quiet, time.Hour)
	game := progress.NewService(progress.Options{Pool: pool, Settings: settings, Log: quiet, Now: clk.Now})
	looks := avatar.NewService(avatar.Options{Pool: pool, Settings: settings, Game: game, Log: quiet, Now: clk.Now})
	authm := auth.NewManager("test-secret-test-secret-test-secret", botToken)
	ident := identity.NewHandlers(identity.NewService(identity.Options{
		Pool: pool, Auth: authm, Settings: settings, IPHashSalt: "salt", Log: quiet, Now: clk.Now,
		OnSignup: game.OnSignup, Game: game.Summary, Avatar: looks.LookOf,
	}), auth.CookiesFor("http://localhost:3000"))
	play := playback.NewHandlers(playback.NewService(playback.Options{
		Pool: pool, Settings: settings, Log: quiet, Now: clk.Now, OnComplete: game.EpisodeCompleted,
	}), ident.Viewer)
	h := api.NewRouter(api.Deps{
		Log: quiet, Auth: authm, Limiter: ratelimit.New(0, nil),
		Modules: []api.Module{ident, catalog.NewHandlers(store.New(pool), quiet), play,
			progress.NewHandlers(game), avatar.NewHandlers(looks),
			city.NewHandlers(city.NewService(city.Options{Pool: pool, Settings: settings, Looks: looks, Game: game, Log: quiet, Now: clk.Now}))},
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &app{t: t, pool: pool, srv: srv, clock: clk, settings: settings}
}

func (a *app) exec(sql string, args ...any) {
	a.t.Helper()
	if _, err := a.pool.Exec(context.Background(), sql, args...); err != nil {
		a.t.Fatal(err)
	}
	a.settings.Invalidate()
}

type client struct {
	a  *app
	hc *http.Client
}

func (c *client) do(method, path string, body any) (int, map[string]any) {
	c.a.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.a.srv.URL+"/api/v1"+path, rd)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "City/1")
	res, err := c.hc.Do(req)
	if err != nil {
		c.a.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	if res.StatusCode != http.StatusNoContent {
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			c.a.t.Fatalf("%s %s: decode: %v", method, path, err)
		}
	}
	return res.StatusCode, out
}

func (c *client) must(want int, method, path string, body any) map[string]any {
	c.a.t.Helper()
	code, out := c.do(method, path, body)
	if code != want {
		c.a.t.Fatalf("%s %s = %d %v, want %d", method, path, code, out, want)
	}
	return out
}

func errCode(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func (a *app) login(tgID int64) (*client, int64) {
	f := map[string]string{
		"id": strconv.FormatInt(tgID, 10), "first_name": "User",
		"auth_date": strconv.FormatInt(time.Now().Unix(), 10),
	}
	keys := make([]string, 0, len(f))
	for k := range f {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := make([]string, len(keys))
	for i, k := range keys {
		lines[i] = k + "=" + f[k]
	}
	secret := sha256.Sum256([]byte(botToken))
	mac := hmac.New(sha256.New, secret[:])
	mac.Write([]byte(strings.Join(lines, "\n")))
	ad, _ := strconv.ParseInt(f["auth_date"], 10, 64)
	jar, _ := cookiejar.New(nil)
	c := &client{a: a, hc: &http.Client{Jar: jar}}
	out := c.must(200, "POST", "/auth/telegram", map[string]any{
		"id": tgID, "first_name": "User", "auth_date": ad, "hash": hex.EncodeToString(mac.Sum(nil)),
	})
	id, _ := out["user"].(map[string]any)["id"].(float64)
	return c, int64(id)
}

func ghostNames(v map[string]any) []string {
	var out []string
	for _, g := range v["ghosts"].([]any) {
		out = append(out, g.(map[string]any)["name"].(string))
	}
	return out
}

func TestGhostsVisitsAndSessions(t *testing.T) {
	a := newApp(t)
	guest := &client{a: a, hc: &http.Client{}}
	if v := guest.must(200, "GET", "/city/ghosts", nil); len(v["ghosts"].([]any)) != 0 || v["audio_group"] != "a" || len(v["buildings"].([]any)) != 8 {
		t.Fatalf("empty city: %v", v)
	}

	aziz, azizID := a.login(601)
	_, _ = a.login(602)
	banned, bannedID := a.login(603)
	_ = banned
	a.exec(`UPDATE users SET banned_at = now() WHERE id = $1`, bannedID)
	// Aziz wears a VIP aura (stored while VIP) and a bought hat.
	a.exec(`INSERT INTO avatars (user_id, loadout) VALUES ($1, '{"aura":"aura_vip","hair":"hair_spiky_blue"}')`, azizID)

	v := aziz.must(200, "GET", "/city/ghosts", nil)
	names := ghostNames(v)
	if len(names) != 1 {
		t.Fatalf("aziz sees %v (not himself, not the banned user)", names)
	}
	other := guest.must(200, "GET", "/city/ghosts", nil)
	if len(ghostNames(other)) != 2 {
		t.Fatalf("guest sees %v", ghostNames(other))
	}
	for _, g := range other["ghosts"].([]any) {
		m := g.(map[string]any)
		if int64(m["id"].(float64)) != azizID {
			continue
		}
		look := m["look"].(map[string]any)
		if look["aura"] != nil || look["hair"].(map[string]any)["key"] != "hair_spiky_blue" || look["body"] == nil {
			t.Fatalf("aziz's ghost look: %v", look)
		}
		if m["rank"] != "E" {
			t.Fatalf("rank %v", m["rank"])
		}
	}

	// Users not seen within city.ghosts.hours drop out.
	a.exec(`UPDATE users SET last_seen_at = now() - interval '2 days' WHERE id = $1`, azizID)
	if names := ghostNames(guest.must(200, "GET", "/city/ghosts", nil)); len(names) != 1 {
		t.Fatalf("stale ghost still shown: %v", names)
	}
	// GET /me brings a user back.
	aziz.must(200, "GET", "/me", nil)
	if names := ghostNames(guest.must(200, "GET", "/city/ghosts", nil)); len(names) != 2 {
		t.Fatalf("/me did not refresh: %v", names)
	}

	// Visits: three buildings complete the daily city quest; repeats do not count.
	a.exec(`UPDATE economy_config SET value = '{"daily":10,"weekly":10}' WHERE key = 'quests.counts'`)
	// The daily city quest is today's (picks are random otherwise).
	a.exec(`INSERT INTO user_quests (user_id, quest_id, period, goal)
		SELECT u.id, q.id, $1, q.goal FROM users u, quests q WHERE q.key = 'd_city' ON CONFLICT DO NOTHING`,
		"d:"+tz.DayKey(a.clock.Now()))
	if code, out := guest.do("POST", "/city/visit", map[string]any{"building": "shop"}); code != 401 {
		t.Fatalf("guest visit: %d %v", code, out)
	}
	if code, out := aziz.do("POST", "/city/visit", map[string]any{"building": "casino"}); code != 400 || errCode(out) != "unknown_building" {
		t.Fatalf("bad building: %d %v", code, out)
	}
	var last map[string]any
	for _, b := range []string{"cinema", "shop", "shop", "apartment"} {
		last = aziz.must(200, "POST", "/city/visit", map[string]any{"building": b})
	}
	if last["new"] != true || len(last["visited"].([]any)) != 3 {
		t.Fatalf("visits: %v", last)
	}
	done := false
	for _, q := range last["rewards"].(map[string]any)["quests"].([]any) {
		m := q.(map[string]any)
		if m["goal"].(float64) == 3 && m["done"] == true {
			done = true
		}
	}
	if !done {
		t.Fatalf("daily city quest not done: %v", last["rewards"])
	}
	if again := aziz.must(200, "POST", "/city/visit", map[string]any{"building": "cinema"}); again["new"] != false || again["rewards"] != nil {
		t.Fatalf("repeat visit counted: %v", again)
	}
	if v := aziz.must(200, "GET", "/city/ghosts", nil); len(v["visited"].([]any)) != 3 {
		t.Fatalf("visited: %v", v["visited"])
	}
	// A new Tashkent day starts a new count.
	a.clock.Advance(24 * time.Hour)
	if v := aziz.must(200, "GET", "/city/ghosts", nil); len(v["visited"].([]any)) != 0 {
		t.Fatalf("visited after midnight: %v", v["visited"])
	}

	// Sessions: users and guests with a guest key are logged, capped at 4h.
	aziz.must(204, "POST", "/city/session", map[string]any{"seconds": 90})
	aziz.must(204, "POST", "/city/session", map[string]any{"seconds": 999999})
	guest.must(204, "POST", "/city/session", map[string]any{"seconds": 30}) // no guest key: not stored
	var n, maxSec int
	if err := a.pool.QueryRow(context.Background(), `SELECT count(*), max(seconds) FROM city_sessions`).Scan(&n, &maxSec); err != nil || n != 2 || maxSec != 14400 {
		t.Fatalf("sessions %d max %d %v", n, maxSec, err)
	}
}

func TestAudioGroupIsStableAndSplit(t *testing.T) {
	seen := map[string]int{}
	for id := int64(1); id <= 200; id++ {
		g := city.AudioGroup(city.Viewer{UserID: id})
		if g != city.AudioGroup(city.Viewer{UserID: id}) {
			t.Fatal("unstable")
		}
		seen[g]++
	}
	if seen["a"] < 70 || seen["b"] < 70 {
		t.Fatalf("split %v", seen)
	}
	if city.AudioGroup(city.Viewer{}) != "a" {
		t.Fatal("anonymous viewers start muted")
	}
}
