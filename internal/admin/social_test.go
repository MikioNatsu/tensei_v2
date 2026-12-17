package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/MikioNatsu/tensei_v2/internal/catalog"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// giveQuest gives a user today's daily quest key (picks are random otherwise).
func (a *app) giveQuest(userID int64, key string) {
	a.t.Helper()
	a.exec(`INSERT INTO user_quests (user_id, quest_id, period, goal) SELECT $1, id, $2, goal FROM quests WHERE key = $3`,
		userID, "d:"+tz.DayKey(time.Now()), key)
}

func TestComments(t *testing.T) {
	a := newApp(t, "social")
	alice, bob, carol, dan := a.staff(2001, "user"), a.staff(2002, "user"), a.staff(2003, "user"), a.staff(2004, "user")
	mod := a.staff(2005, "moderator")
	guest := a.browser()
	thread := "/anime/neon-ronin/episodes/1/comments"
	a.giveQuest(alice.id, "d_comment")
	a.giveQuest(alice.id, "d_likes")

	if code, _ := guest.do("POST", thread, map[string]any{"body": "hi"}); code != 401 {
		t.Fatalf("guest post = %d", code)
	}
	if code, _ := alice.do("POST", "/anime/neon-ronin/episodes/999/comments", map[string]any{"body": "hi"}); code != 404 {
		t.Fatalf("missing episode = %d", code)
	}
	if code, out := alice.do("POST", thread, map[string]any{"body": "   "}); code != 400 || errCode(out) != "bad_body" {
		t.Fatalf("empty body = %d %v", code, out)
	}
	if code, out := alice.do("POST", thread, map[string]any{"body": strings.Repeat("a", 1001)}); code != 400 || errCode(out) != "bad_body" {
		t.Fatalf("long body = %d %v", code, out)
	}

	// A comment pays XP and moves the comment quest.
	posted := alice.must(201, "POST", thread, map[string]any{"body": "Zo'r qism!", "ts_seconds": 125, "spoiler": true})
	id := num(posted, "id")
	if num(posted, "rewards", "xp") <= 0 {
		t.Fatalf("no xp: %v", posted)
	}
	if n := a.scalar(`SELECT count(*) FROM xp_events WHERE user_id = $1 AND source = 'comment'`, alice.id); n != 1 {
		t.Fatalf("xp events = %d", n)
	}
	if n := a.scalar(`SELECT coalesce(max(uq.progress), 0) FROM user_quests uq JOIN quests q ON q.id = uq.quest_id
		WHERE uq.user_id = $1 AND q.key = 'd_comment'`, alice.id); n != 1 {
		t.Fatalf("d_comment progress = %d", n)
	}

	// Every dub of the episode shares the thread; the guest sees it too.
	page := guest.must(200, "GET", thread, nil)
	items := page["items"].([]any)
	if len(items) != 1 || num(page, "total") != 1 {
		t.Fatalf("thread %v", page)
	}
	c := items[0].(map[string]any)
	if c["body"] != "Zo'r qism!" || c["spoiler"] != true || num(c, "ts_seconds") != 125 || c["mine"] != false {
		t.Fatalf("comment %v", c)
	}
	if author := c["author"].(map[string]any); author["rank"] == "" || author["look"] == nil {
		t.Fatalf("author %v", author)
	}

	// Likes: no self-like; the author's quest moves on a user's first like only.
	if code, out := alice.do("POST", "/comments/"+itoa(id)+"/like", map[string]any{"liked": true}); code != 403 || errCode(out) != "own_comment" {
		t.Fatalf("self like = %d %v", code, out)
	}
	likesQuest := func() int64 {
		return a.scalar(`SELECT coalesce(max(uq.progress), 0) FROM user_quests uq JOIN quests q ON q.id = uq.quest_id
			WHERE uq.user_id = $1 AND q.key = 'd_likes'`, alice.id)
	}
	if out := bob.must(200, "POST", "/comments/"+itoa(id)+"/like", map[string]any{"liked": true}); num(out, "likes") != 1 {
		t.Fatalf("like %v", out)
	}
	bob.must(200, "POST", "/comments/"+itoa(id)+"/like", map[string]any{"liked": true}) // no double count
	if out := bob.must(200, "POST", "/comments/"+itoa(id)+"/like", map[string]any{"liked": false}); num(out, "likes") != 0 {
		t.Fatalf("unlike %v", out)
	}
	if out := bob.must(200, "POST", "/comments/"+itoa(id)+"/like", map[string]any{"liked": true}); num(out, "likes") != 1 {
		t.Fatalf("re-like %v", out)
	}
	if got := likesQuest(); got != 1 {
		t.Fatalf("d_likes = %d, want 1 (re-likes do not count)", got)
	}
	if v := bob.must(200, "GET", thread, nil)["items"].([]any)[0].(map[string]any); v["liked"] != true {
		t.Fatalf("bob's like not shown: %v", v)
	}

	// Reports: three users hide it; the author still sees it, marked hidden.
	if code, _ := bob.do("POST", "/comments/"+itoa(id)+"/report", map[string]any{"reason": "nope"}); code != 400 {
		t.Fatalf("bad reason = %d", code)
	}
	for _, c := range []*client{bob, bob, carol, dan} {
		c.must(204, "POST", "/comments/"+itoa(id)+"/report", map[string]any{"reason": "spoiler"})
	}
	if n := a.scalar(`SELECT reports FROM comments WHERE id = $1`, id); n != 3 {
		t.Fatalf("reports = %d, want 3 (one per user)", n)
	}
	if items := guest.must(200, "GET", thread, nil)["items"].([]any); len(items) != 0 {
		t.Fatalf("hidden comment still public: %v", items)
	}
	if v := alice.must(200, "GET", thread, nil)["items"].([]any); len(v) != 1 || v[0].(map[string]any)["hidden"] != true {
		t.Fatalf("author view %v", v)
	}

	// A moderator keeps it: shown again, later reports do not hide it.
	queue := mod.must(200, "GET", "/admin/comments", nil)["items"].([]any)
	if len(queue) != 1 {
		t.Fatalf("report queue %v", queue)
	}
	if reps := mod.must(200, "GET", "/admin/comments/"+itoa(id)+"/reports", nil)["items"].([]any); len(reps) != 3 {
		t.Fatalf("reports %v", reps)
	}
	if code, _ := bob.do("POST", "/admin/comments/"+itoa(id)+"/keep", nil); code != 403 {
		t.Fatalf("user moderating = %d", code)
	}
	mod.must(204, "POST", "/admin/comments/"+itoa(id)+"/keep", nil)
	if items := guest.must(200, "GET", thread, nil)["items"].([]any); len(items) != 1 {
		t.Fatalf("kept comment not shown: %v", items)
	}
	if n := a.scalar(`SELECT count(*) FROM audit_log WHERE action = 'comment.keep' AND target_id = $1`, itoa(id)); n != 1 {
		t.Fatalf("audit rows = %d", n)
	}

	// Only the author deletes their own comment; a moderator can restore it.
	if code, _ := bob.do("DELETE", "/comments/"+itoa(id), nil); code != 403 {
		t.Fatalf("other user delete = %d", code)
	}
	alice.must(204, "DELETE", "/comments/"+itoa(id), nil)
	if num(guest.must(200, "GET", thread, nil), "total") != 0 {
		t.Fatal("deleted comment still counted")
	}
	mod.must(204, "POST", "/admin/comments/"+itoa(id)+"/restore", nil)
	if num(guest.must(200, "GET", thread, nil), "total") != 1 {
		t.Fatal("restore did not bring it back")
	}

	// Banned users can't post, and their comments disappear.
	a.exec(`UPDATE users SET banned_at = now(), ban_reason = 'test' WHERE id = $1`, alice.id)
	if code, _ := alice.do("POST", thread, map[string]any{"body": "again"}); code != 403 {
		t.Fatalf("banned post = %d", code)
	}
	if num(guest.must(200, "GET", thread, nil), "total") != 0 {
		t.Fatal("banned user's comment still shown")
	}
}

func TestCommentLimits(t *testing.T) {
	a := newApp(t, "social_limits")
	adm := a.staff(2101, "admin")
	u := a.staff(2102, "user")
	thread := "/anime/neon-ronin/episodes/2/comments"
	adm.must(200, "PUT", "/admin/config/comments.rules", map[string]any{
		"value": map[string]any{"max_length": 50, "per_hour": 2, "min_level": 1, "hide_after_reports": 3},
	})
	a.set.Invalidate()
	if code, out := u.do("POST", thread, map[string]any{"body": strings.Repeat("b", 51)}); code != 400 || num(out, "error", "details", "max_length") != 50 {
		t.Fatalf("length = %d %v", code, out)
	}
	u.must(201, "POST", thread, map[string]any{"body": "one"})
	u.must(201, "POST", thread, map[string]any{"body": "two"})
	if code, out := u.do("POST", thread, map[string]any{"body": "three"}); code != 429 || errCode(out) != "too_many_comments" {
		t.Fatalf("rate = %d %v", code, out)
	}
	// XP for comments stops at the daily cap (10 by default); the quest still moves.
	a.exec(`UPDATE economy_config SET value = '{"max_length":50,"per_hour":100,"min_level":1,"hide_after_reports":3}' WHERE key = 'comments.rules'`)
	a.set.Invalidate()
	for i := 0; i < 10; i++ {
		u.must(201, "POST", thread, map[string]any{"body": "more " + itoa(int64(i))})
	}
	if n := a.scalar(`SELECT count(*) FROM xp_events WHERE user_id = $1 AND source = 'comment'`, u.id); n != 10 {
		t.Fatalf("paid comments = %d, want the cap of 10", n)
	}
}

func TestNewsAndSchedule(t *testing.T) {
	a := newApp(t, "news")
	adm := a.staff(2201, "admin")
	mod := a.staff(2202, "moderator")
	guest := a.browser()

	post := map[string]any{"slug": "season-start", "kind": "announcement", "title_uz": "Yangi mavsum", "title_ru": "Новый сезон",
		"summary_uz": "Qisqa", "body_uz": "# Salom\n\nMatn", "tags": []string{"Season", "season", " news "}, "pinned": true}
	if code, _ := mod.do("POST", "/admin/news", post); code != 403 {
		t.Fatalf("moderator news = %d", code)
	}
	if code, out := adm.do("POST", "/admin/news", map[string]any{"slug": "Bad Slug", "kind": "news"}); code != 400 || errCode(out) != "invalid" {
		t.Fatalf("bad news = %d %v", code, out)
	}
	draft := adm.must(201, "POST", "/admin/news", post)
	id := num(draft, "id")
	if tags := draft["tags"].([]any); len(tags) != 2 {
		t.Fatalf("tags not cleaned: %v", tags)
	}
	// A draft is not public.
	if code, _ := guest.do("GET", "/news/season-start", nil); code != 404 {
		t.Fatalf("draft visible = %d", code)
	}
	post["published_at"] = time.Now().Add(-time.Minute)
	adm.must(200, "PUT", "/admin/news/"+itoa(id), post)
	got := guest.must(200, "GET", "/news/season-start", nil)
	if got["title_uz"] != "Yangi mavsum" || got["body_uz"] != "# Salom\n\nMatn" {
		t.Fatalf("post %v", got)
	}
	list := guest.must(200, "GET", "/news?kind=announcement", nil)
	if num(list, "total") != 1 {
		t.Fatalf("list %v", list)
	}
	if num(guest.must(200, "GET", "/news?kind=review", nil), "total") != 0 {
		t.Fatal("kind filter")
	}
	// Scheduled for later: not live yet.
	post["slug"], post["published_at"] = "later", time.Now().Add(time.Hour)
	adm.must(201, "POST", "/admin/news", post)
	if num(guest.must(200, "GET", "/news", nil), "total") != 1 {
		t.Fatal("scheduled post is live")
	}
	adm.must(204, "DELETE", "/admin/news/"+itoa(id), nil)
	if code, _ := guest.do("GET", "/news/season-start", nil); code != 404 {
		t.Fatalf("deleted post = %d", code)
	}

	// Schedule: an admin-typed next episode shows on its Tashkent day.
	animeID := a.scalar(`SELECT id FROM anime WHERE slug = 'neon-ronin'`)
	at := time.Now().Add(26 * time.Hour).UTC().Truncate(time.Second)
	if code, _ := adm.do("PUT", "/admin/anime/"+itoa(animeID)+"/next-episode", map[string]any{"next_episode_number": 13}); code != 400 {
		t.Fatalf("half next episode = %d", code)
	}
	adm.must(204, "PUT", "/admin/anime/"+itoa(animeID)+"/next-episode", map[string]any{"next_episode_number": 13, "next_episode_at": at})
	sched := guest.must(200, "GET", "/schedule", nil)
	found := false
	for _, d := range sched["days"].([]any) {
		for _, s := range d.(map[string]any)["slots"].([]any) {
			s := s.(map[string]any)
			if s["slug"] == "neon-ronin" && num(s, "number") == 13 && s["released"] == false {
				found = true
			}
		}
	}
	if !found || len(sched["days"].([]any)) != 7 {
		t.Fatalf("schedule %v", sched)
	}

	// The schedule quest.
	u := a.staff(2203, "user")
	a.giveQuest(u.id, "d_schedule")
	u.must(200, "POST", "/schedule/seen", nil)
	if n := a.scalar(`SELECT coalesce(max(uq.progress), 0) FROM user_quests uq JOIN quests q ON q.id = uq.quest_id
		WHERE uq.user_id = $1 AND q.key = 'd_schedule'`, u.id); n != 1 {
		t.Fatalf("d_schedule progress = %d", n)
	}
}

func TestAiringSync(t *testing.T) {
	a := newApp(t, "airing")
	ctx := context.Background()
	a.exec(`UPDATE anime SET anilist_id = 101, status = 'airing' WHERE slug = 'neon-ronin'`)
	a.exec(`UPDATE anime SET anilist_id = 102 WHERE slug = 'sky-guild-academy'`)
	a.exec(`UPDATE anime SET anilist_id = 103 WHERE slug = 'last-train-to-aoi'`)
	airAt := time.Now().Add(3 * time.Hour).Unix()
	var asked []any
	anilist := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Variables struct {
				IDs []any `json:"ids"`
			} `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		asked = append(asked, body.Variables.IDs...)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"Page": map[string]any{"media": []any{
			map[string]any{"id": 101, "status": "RELEASING", "episodes": 24, "nextAiringEpisode": map[string]any{"episode": 13, "airingAt": airAt}},
			map[string]any{"id": 102, "status": "FINISHED", "episodes": 12, "nextAiringEpisode": nil},
		}}}})
	}))
	defer anilist.Close()
	sync := catalog.NewAiringSync(store.New(a.pool), anilist.URL, quiet)
	sync.Gap = 0
	n, err := sync.Run(ctx)
	if err != nil || n != 2 {
		t.Fatalf("run = %d, %v", n, err)
	}
	if len(asked) < 3 {
		t.Fatalf("asked %v", asked)
	}
	if got := a.scalar(`SELECT next_episode_number FROM anime WHERE slug = 'neon-ronin'`); got != 13 {
		t.Fatalf("next = %d", got)
	}
	if got := a.scalar(`SELECT extract(epoch FROM next_episode_at)::bigint FROM anime WHERE slug = 'neon-ronin'`); got != airAt {
		t.Fatalf("at = %d, want %d", got, airAt)
	}
	if got := a.scalar(`SELECT count(*) FROM anime WHERE slug = 'sky-guild-academy' AND status = 'finished' AND next_episode_at IS NULL AND episodes_total = 12`); got != 1 {
		t.Fatal("finished show not updated")
	}
	if got := a.scalar(`SELECT count(*) FROM anime WHERE slug = 'last-train-to-aoi' AND airing_synced_at IS NOT NULL`); got != 1 {
		t.Fatal("unknown show not marked")
	}
	// Fresh rows wait for the next stale window.
	asked = nil
	if n, err := sync.Run(ctx); err != nil || n != 0 || len(asked) != 0 {
		t.Fatalf("second run = %d %v asked %v", n, err, asked)
	}
}
