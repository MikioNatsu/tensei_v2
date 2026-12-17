package admin_test

import (
	"context"
	"testing"
	"time"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/progress"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

func questProgress(a *app, userID int64, key string) int64 {
	return a.scalar(`SELECT coalesce(max(uq.progress), 0) FROM user_quests uq JOIN quests q ON q.id = uq.quest_id
		WHERE uq.user_id = $1 AND q.key = $2`, userID, key)
}

func TestStudiosAndFollows(t *testing.T) {
	a := newApp(t, "follows")
	alice, bob := a.staff(3001, "user"), a.staff(3002, "user")
	guest := a.browser()
	studio := a.scalar(`SELECT id FROM fandubs WHERE slug = 'neon-voice'`)
	animeID := a.scalar(`SELECT id FROM anime WHERE slug = 'neon-ronin'`)
	a.giveQuest(alice.id, "d_follow")

	// The guild hall lists the studios; an empty studio has no anime yet.
	list := guest.must(200, "GET", "/studios", nil)["items"].([]any)
	if len(list) != 2 {
		t.Fatalf("studios %v", list)
	}
	for _, it := range list {
		s := it.(map[string]any)
		want := map[string]int64{"neon-voice": 1, "kitsune-dub": 0}[s["slug"].(string)]
		if num(s, "anime_count") != want || num(s, "followers") != 0 {
			t.Fatalf("studio %v", s)
		}
	}
	page := guest.must(200, "GET", "/studios/neon-voice", nil)
	an := page["anime"].([]any)
	if page["name"] != "Neon Voice" || len(an) != 1 || num(an[0].(map[string]any), "episodes") != 4 {
		t.Fatalf("studio page %v", page)
	}
	if code, _ := guest.do("GET", "/studios/nope", nil); code != 404 {
		t.Fatalf("missing studio = %d", code)
	}

	// Following needs a session, a known type and a real target.
	path := "/follow/studio/" + itoa(studio)
	if code, _ := guest.do("POST", path, nil); code != 401 {
		t.Fatalf("guest follow = %d", code)
	}
	if code, out := alice.do("POST", "/follow/user/1", nil); code != 400 || errCode(out) != "bad_type" {
		t.Fatalf("bad type = %d %v", code, out)
	}
	if code, _ := alice.do("POST", "/follow/studio/999999", nil); code != 404 {
		t.Fatalf("missing target = %d", code)
	}

	// The first follow moves the quest; unfollowing and following again doesn't.
	if out := alice.must(200, "POST", path, nil); out["following"] != true || num(out, "followers") != 1 {
		t.Fatalf("follow %v", out)
	}
	if n := questProgress(a, alice.id, "d_follow"); n != 1 {
		t.Fatalf("d_follow progress = %d", n)
	}
	a.exec(`UPDATE user_quests SET progress = 0, done_at = NULL WHERE user_id = $1`, alice.id)
	if out := alice.must(200, "DELETE", path, nil); out["following"] != false || num(out, "followers") != 0 {
		t.Fatalf("unfollow %v", out)
	}
	alice.must(200, "POST", path, nil)
	alice.must(200, "POST", path, nil) // twice is fine
	if n := questProgress(a, alice.id, "d_follow"); n != 0 {
		t.Fatalf("refollow moved the quest: %d", n)
	}
	bob.must(200, "POST", path, nil)
	if got := guest.must(200, "GET", "/studios/neon-voice", nil); num(got, "followers") != 2 {
		t.Fatalf("followers %v", got)
	}

	// Anime follows, and what the user follows.
	alice.must(200, "POST", "/follow/anime/"+itoa(animeID), nil)
	if st := alice.must(200, "GET", "/me/anime/"+itoa(animeID), nil); st["following"] != true || st["score"] != nil {
		t.Fatalf("anime state %v", st)
	}
	mine := alice.must(200, "GET", "/me/follows", nil)
	if len(mine["studios"].([]any)) != 1 || len(mine["anime"].([]any)) != 1 {
		t.Fatalf("my follows %v", mine)
	}
	alice.must(200, "DELETE", "/follow/anime/"+itoa(animeID), nil)
	if st := alice.must(200, "GET", "/me/anime/"+itoa(animeID), nil); st["following"] != false {
		t.Fatalf("anime state after unfollow %v", st)
	}

	// An archived studio leaves the hall and can't be followed.
	a.exec(`UPDATE fandubs SET archived_at = now() WHERE slug = 'kitsune-dub'`)
	if n := len(guest.must(200, "GET", "/studios", nil)["items"].([]any)); n != 1 {
		t.Fatalf("studios after archive = %d", n)
	}

	// A banned user can't follow.
	a.exec(`UPDATE users SET banned_at = now() WHERE id = $1`, bob.id)
	if code, _ := bob.do("DELETE", path, nil); code != 403 {
		t.Fatalf("banned unfollow = %d", code)
	}
}

func TestRatings(t *testing.T) {
	a := newApp(t, "ratings")
	alice, bob := a.staff(3101, "user"), a.staff(3102, "user")
	guest := a.browser()
	animeID := a.scalar(`SELECT id FROM anime WHERE slug = 'neon-ronin'`)
	a.giveQuest(alice.id, "d_rate")

	if code, _ := guest.do("POST", "/rate", map[string]any{"anime_id": animeID, "score": 8}); code != 401 {
		t.Fatalf("guest rate = %d", code)
	}
	for _, s := range []int{0, 11} {
		if code, out := alice.do("POST", "/rate", map[string]any{"anime_id": animeID, "score": s}); code != 400 || errCode(out) != "bad_score" {
			t.Fatalf("score %d = %d %v", s, code, out)
		}
	}
	if code, _ := alice.do("POST", "/rate", map[string]any{"anime_id": 999999, "score": 5}); code != 404 {
		t.Fatalf("missing anime = %d", code)
	}

	// The first score pays XP and moves the quest; a change pays nothing.
	out := alice.must(200, "POST", "/rate", map[string]any{"anime_id": animeID, "score": 8})
	if num(out, "rewards", "xp") <= 0 || num(out, "rating", "count") != 1 {
		t.Fatalf("first rate %v", out)
	}
	if n := questProgress(a, alice.id, "d_rate"); n != 1 {
		t.Fatalf("d_rate progress = %d", n)
	}
	out = alice.must(200, "POST", "/rate", map[string]any{"anime_id": animeID, "score": 6})
	if num(out, "rewards", "xp") != 0 || num(out, "score") != 6 || num(out, "rating", "count") != 1 {
		t.Fatalf("change %v", out)
	}
	if n := a.scalar(`SELECT count(*) FROM xp_events WHERE user_id = $1 AND source = 'rating'`, alice.id); n != 1 {
		t.Fatalf("rating xp events = %d", n)
	}
	bob.must(200, "POST", "/rate", map[string]any{"anime_id": animeID, "score": 9})

	// The anime page shows the site's average; the viewer sees their score.
	d := guest.must(200, "GET", "/anime/neon-ronin", nil)
	r := d["rating"].(map[string]any)
	if r["avg"].(float64) != 7.5 || num(r, "count") != 2 {
		t.Fatalf("rating %v", r)
	}
	if st := alice.must(200, "GET", "/me/anime/"+itoa(animeID), nil); num(st, "score") != 6 {
		t.Fatalf("my score %v", st)
	}

	// XP stops after the daily cap of first ratings.
	limit := economy.DefaultGame.XPDailyCaps["rating"]
	for i := 0; i < limit; i++ {
		a.exec(`INSERT INTO anime (slug, title_uz) VALUES ($1, 'X')`, "cap-"+itoa(int64(i)))
		id := a.scalar(`SELECT id FROM anime WHERE slug = $1`, "cap-"+itoa(int64(i)))
		got := alice.must(200, "POST", "/rate", map[string]any{"anime_id": id, "score": 7})
		paid := num(got, "rewards", "xp") > 0
		if want := i < limit-1; paid != want { // the first rating above used one
			t.Fatalf("rating %d paid=%v", i, paid)
		}
	}
}

func TestFollowedStudioQuestAndNotes(t *testing.T) {
	a := newApp(t, "followquest")
	ctx := context.Background()
	alice, bob := a.staff(3201, "user"), a.staff(3202, "user")
	studio := a.scalar(`SELECT id FROM fandubs WHERE slug = 'neon-voice'`)
	game := progress.NewService(progress.Options{Pool: a.pool, Settings: a.set, Log: quiet})
	q := store.New(a.pool)

	// The quest is handed out only to users who follow a studio.
	if _, err := game.Quests(ctx, bob.id); err != nil {
		t.Fatal(err)
	}
	if n := a.scalar(`SELECT count(*) FROM user_quests uq JOIN quests q ON q.id = uq.quest_id
		WHERE uq.user_id = $1 AND q.type = 'watch_followed'`, bob.id); n != 0 {
		t.Fatalf("non-follower got the quest")
	}

	alice.must(200, "POST", "/follow/studio/"+itoa(studio), nil)
	a.giveQuest(alice.id, "d_watch_followed")
	dub := a.scalar(`SELECT id FROM episodes WHERE fandub_id = $1 AND number = 1`, studio)
	// Another number, without a dub: it moves the watch quests, not this one.
	raw := a.scalar(`SELECT e.id FROM episodes e JOIN anime a ON a.id = e.anime_id
		WHERE a.slug = 'neon-ronin' AND e.fandub_id IS NULL AND e.number = 2`)
	for _, id := range []int64{raw, dub} {
		ep, err := q.GetEpisode(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := game.EpisodeCompleted(ctx, q, alice.id, ep, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if n := questProgress(a, alice.id, "d_watch_followed"); n != 1 {
		t.Fatalf("d_watch_followed progress = %d", n)
	}

	// A new episode from a followed studio is announced to its followers, even
	// those who never watched the anime.
	a.exec(`UPDATE users SET bot_started_at = now() WHERE id IN ($1, $2)`, alice.id, bob.id)
	a.exec(`INSERT INTO episodes (anime_id, fandub_id, number, hls_url, status, released_at)
		SELECT anime_id, fandub_id, 9, 'x', 'published', now() - interval '1 minute' FROM episodes WHERE id = $1`, dub)
	since, now := time.Now().Add(-time.Hour), time.Now()
	rows, err := q.NotifyEpisodeCandidates(ctx, store.NotifyEpisodeCandidatesParams{Since: &since, Now: &now, DefaultOn: true})
	if err != nil {
		t.Fatal(err)
	}
	who := map[int64]bool{}
	for _, r := range rows {
		if r.Number == 9 {
			who[r.UserID] = true
		}
	}
	if !who[alice.id] || who[bob.id] {
		t.Fatalf("notified %v", who)
	}
}
