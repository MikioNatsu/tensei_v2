package progress_test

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
	"github.com/MikioNatsu/tensei_v2/internal/catalog"
	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/identity"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db/dbtest"
	"github.com/MikioNatsu/tensei_v2/internal/platform/ratelimit"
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
	pool := dbtest.Fresh(t, "progress")
	ctx := context.Background()
	if _, err := pool.Exec(ctx, db.DevSeed); err != nil {
		t.Fatal(err)
	}
	// The clock only moves when a test advances it, so a test's actions
	// share one Tashkent day until then.
	clk := &clock{t: time.Now()}
	settings := economy.NewSettings(store.New(pool), quiet, time.Hour)
	game := progress.NewService(progress.Options{Pool: pool, Settings: settings, Log: quiet, Now: clk.Now})
	authm := auth.NewManager("test-secret-test-secret-test-secret", botToken)
	ident := identity.NewHandlers(identity.NewService(identity.Options{
		Pool: pool, Auth: authm, Settings: settings, IPHashSalt: "salt", Log: quiet, Now: clk.Now,
		OnSignup: game.OnSignup, Game: game.Summary,
	}), auth.CookiesFor("http://localhost:3000"))
	play := playback.NewHandlers(playback.NewService(playback.Options{
		Pool: pool, Settings: settings, Log: quiet, Now: clk.Now, OnComplete: game.EpisodeCompleted,
	}), ident.Viewer)
	h := api.NewRouter(api.Deps{
		Log: quiet, Auth: authm, Limiter: ratelimit.New(0, nil),
		Modules: []api.Module{ident, catalog.NewHandlers(store.New(pool), quiet), play, progress.NewHandlers(game)},
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &app{t: t, pool: pool, srv: srv, clock: clk, settings: settings}
}

// setConfig changes one economy_config value and reloads the settings.
func (a *app) setConfig(key, value string) {
	a.t.Helper()
	if _, err := a.pool.Exec(context.Background(), `UPDATE economy_config SET value = $2 WHERE key = $1`, key, value); err != nil {
		a.t.Fatal(err)
	}
	a.settings.Invalidate()
}

type client struct {
	a  *app
	hc *http.Client
}

func (a *app) browser() *client {
	jar, _ := cookiejar.New(nil)
	return &client{a: a, hc: &http.Client{Jar: jar}}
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
	req.Header.Set("User-Agent", "Progress/1")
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

func widget(tgID int64, name string) map[string]any {
	f := map[string]string{
		"id": strconv.FormatInt(tgID, 10), "first_name": name,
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
	return map[string]any{"id": tgID, "first_name": name, "auth_date": ad, "hash": hex.EncodeToString(mac.Sum(nil))}
}

func (a *app) login(tgID int64, ref string) *client {
	c := a.browser()
	path := "/auth/telegram"
	if ref != "" {
		path += "?ref=" + ref
	}
	c.must(200, "POST", path, widget(tgID, "User"))
	return c
}

func (a *app) episodeID(slug string, number int, dub string) int64 {
	a.t.Helper()
	var id int64
	err := a.pool.QueryRow(context.Background(), `
		SELECT e.id FROM episodes e JOIN anime a ON a.id = e.anime_id LEFT JOIN fandubs f ON f.id = e.fandub_id
		WHERE a.slug = $1 AND e.number = $2 AND coalesce(f.slug, '') = $3`, slug, number, dub).Scan(&id)
	if err != nil {
		a.t.Fatalf("episode %s #%d %q: %v", slug, number, dub, err)
	}
	return id
}

// watch unlocks an episode and reports it fully watched; returns the rewards.
func (c *client) watch(id int64) map[string]any {
	c.a.t.Helper()
	path := "/episodes/" + strconv.FormatInt(id, 10)
	c.must(200, "POST", path+"/unlock", nil)
	p := c.must(200, "POST", "/watch/progress", map[string]any{"episode_id": id, "position_seconds": 596, "duration_seconds": 596})
	if p["newly_completed"] != true {
		c.a.t.Fatalf("progress: %v", p)
	}
	r, _ := p["rewards"].(map[string]any)
	return r
}

func num(m map[string]any, k string) int {
	v, _ := m[k].(float64)
	return int(v)
}

func (c *client) wallet() map[string]any {
	return c.must(200, "GET", "/me", nil)["wallet"].(map[string]any)
}

func (c *client) game() map[string]any {
	return c.must(200, "GET", "/me", nil)["game"].(map[string]any)
}

func TestEpisodeRewardsAndNeonCap(t *testing.T) {
	a := newApp(t)
	u := a.login(4001, "")
	if g := u.game(); num(g, "level") != 1 || g["rank"] != "E" || num(g, "xp_next") != 75 || g["streak_ready"] != true {
		t.Fatalf("fresh game state: %v", g)
	}

	r := u.watch(a.episodeID("neon-ronin", 1, ""))
	if num(r, "xp") != 10 || num(r, "neon") != 5 || r["neon_capped"] == true {
		t.Fatalf("first episode rewards: %v", r)
	}
	if len(r["quests"].([]any)) == 0 {
		t.Fatalf("a watch quest should move: %v", r)
	}

	// The same number in another dub pays nothing.
	p := u.must(200, "POST", "/watch/progress", map[string]any{
		"episode_id": a.episodeID("neon-ronin", 1, "neon-voice"), "position_seconds": 596, "duration_seconds": 596,
	})
	if p["newly_completed"] != true || p["rewards"] != nil {
		t.Fatalf("second dub: %v", p)
	}

	// Watching Neon is capped per day; XP is not.
	a.setConfig("neon.daily_cap", "7")
	r = u.watch(a.episodeID("neon-ronin", 2, ""))
	if num(r, "neon") != 2 || r["neon_capped"] != true || num(r, "xp") != 10 {
		t.Fatalf("capped episode: %v", r)
	}
	r = u.watch(a.episodeID("neon-ronin", 3, ""))
	if num(r, "neon") != 0 || r["neon_capped"] != true {
		t.Fatalf("over the cap: %v", r)
	}
	if w := u.wallet(); num(w, "neon") != 7 {
		t.Fatalf("wallet: %v", w)
	}
	// A new Tashkent day resets the cap (energy has regenerated by then).
	a.clock.Advance(24 * time.Hour)
	if r = u.watch(a.episodeID("neon-ronin", 4, "")); num(r, "neon") != 5 {
		t.Fatalf("next day: %v", r)
	}
}

func TestAnimeFinishAndLevelUp(t *testing.T) {
	a := newApp(t)
	u := a.login(4101, "")
	// A finished one-episode movie: episode XP + the anime bonus = 60 XP.
	r := u.watch(a.episodeID("last-train-to-aoi", 1, ""))
	if r["anime_finished"] != true || num(r, "xp") != 60 || r["level_up"] != nil {
		t.Fatalf("movie: %v", r)
	}
	// Two more episodes cross 75 XP: level 2 pays 40 Neon and refills energy.
	u.watch(a.episodeID("sky-guild-academy", 1, ""))
	r = u.watch(a.episodeID("sky-guild-academy", 2, ""))
	lu, ok := r["level_up"].(map[string]any)
	if !ok || num(lu, "from") != 1 || num(lu, "to") != 2 || num(lu, "neon") != 40 || num(lu, "energy") == 0 {
		t.Fatalf("level up: %v", r)
	}
	g := u.game()
	if num(g, "level") != 2 || num(g, "total_xp") != 80 || num(g, "xp_into") != 5 || num(g, "xp_next") != 100 {
		t.Fatalf("game after level up: %v", g)
	}
	me := u.must(200, "GET", "/me", nil)
	if e := me["energy"].(map[string]any); num(e, "current") != num(e, "max") {
		t.Fatalf("energy not refilled: %v", e)
	}
	prof := u.must(200, "GET", "/me/profile", nil)
	st := prof["stats"].(map[string]any)
	if num(st, "episodes") != 3 || num(st, "anime_finished") != 1 || len(prof["finished"].([]any)) != 1 || len(prof["genres"].([]any)) == 0 {
		t.Fatalf("profile: %v", prof)
	}
}

func TestQuestsAndChain(t *testing.T) {
	a := newApp(t)
	u := a.login(4201, "")
	b := u.must(200, "GET", "/quests", nil)
	daily, weekly := b["daily"].([]any), b["weekly"].([]any)
	if len(daily) != 3 || len(weekly) != 5 {
		t.Fatalf("board sizes: %d daily, %d weekly", len(daily), len(weekly))
	}
	if daily[0].(map[string]any)["category"] != "watch" {
		t.Fatalf("first daily must be a watch quest: %v", daily[0])
	}
	chain := b["chain"].(map[string]any)
	if num(chain, "step") != 1 || chain["story_uz"] == "" || num(b, "chain_steps") != 5 {
		t.Fatalf("chain: %v", b["chain"])
	}
	// The board is stable for the day.
	again := u.must(200, "GET", "/quests", nil)
	if ids(again["daily"]) != ids(b["daily"]) || ids(again["weekly"]) != ids(b["weekly"]) {
		t.Fatal("quests changed between two reads")
	}

	cid := num(chain, "id")
	u.must(409, "POST", "/quests/"+strconv.Itoa(cid)+"/claim", nil)
	u.watch(a.episodeID("neon-ronin", 1, ""))
	u.watch(a.episodeID("neon-ronin", 2, ""))
	if g := u.game(); num(g, "quests_ready") == 0 {
		t.Fatalf("quests_ready: %v", g)
	}
	c := u.must(200, "POST", "/quests/"+strconv.Itoa(cid)+"/claim", nil)
	if num(c["rewards"].(map[string]any), "xp") != 20 || c["next_step"] == nil {
		t.Fatalf("chain claim: %v", c)
	}
	u.must(409, "POST", "/quests/"+strconv.Itoa(cid)+"/claim", nil)
	b = u.must(200, "GET", "/quests", nil)
	if num(b["chain"].(map[string]any), "step") != 2 {
		t.Fatalf("chain step 2: %v", b["chain"])
	}

	// A finished daily pays its reward once.
	for _, q := range b["daily"].([]any) {
		q := q.(map[string]any)
		if q["done"] == true && q["claimed"] == false {
			before := num(u.wallet(), "neon")
			r := u.must(200, "POST", "/quests/"+strconv.Itoa(num(q, "id"))+"/claim", nil)["rewards"].(map[string]any)
			want := num(q["reward"].(map[string]any), "neon")
			if num(r, "neon") != want || num(u.wallet(), "neon") != before+want {
				t.Fatalf("daily claim %v: %v", q, r)
			}
		}
	}
	u.must(400, "POST", "/quests/abc/claim", nil)
}

func ids(v any) string {
	var out []string
	for _, q := range v.([]any) {
		out = append(out, strconv.Itoa(num(q.(map[string]any), "id")))
	}
	return strings.Join(out, ",")
}

func TestStreak(t *testing.T) {
	a := newApp(t)
	u := a.login(4301, "")
	c := u.must(200, "POST", "/streak/claim", nil)
	r := c["rewards"].(map[string]any)
	if num(c, "day") != 1 || num(r, "neon") != 20 || num(r, "xp") != 12 {
		t.Fatalf("day 1: %v", c)
	}
	u.must(409, "POST", "/streak/claim", nil)
	if g := u.game(); g["streak_ready"] != false {
		t.Fatalf("streak_ready after claim: %v", g)
	}
	a.clock.Advance(24 * time.Hour)
	c = u.must(200, "POST", "/streak/claim", nil)
	if num(c, "day") != 2 || num(c["rewards"].(map[string]any), "xp") != 14 {
		t.Fatalf("day 2: %v", c)
	}
	if st := c["streak"].(map[string]any); num(st, "day") != 2 || num(st, "run") != 2 || num(st, "next") != 3 {
		t.Fatalf("streak state: %v", st)
	}
	// Missing a day starts over at day 1.
	a.clock.Advance(48 * time.Hour)
	if c = u.must(200, "POST", "/streak/claim", nil); num(c, "day") != 1 {
		t.Fatalf("after a gap: %v", c)
	}
	// Day 7 pays crystals and a shard.
	for d := 2; d <= 7; d++ {
		a.clock.Advance(24 * time.Hour)
		c = u.must(200, "POST", "/streak/claim", nil)
	}
	if r := c["rewards"].(map[string]any); num(c, "day") != 7 || num(r, "crystals") != 10 || num(r, "shards") != 1 {
		t.Fatalf("day 7: %v", c)
	}
	if w := u.wallet(); num(w, "shards") != 1 {
		t.Fatalf("shards: %v", w)
	}
	a.clock.Advance(24 * time.Hour)
	if b := u.must(200, "GET", "/quests", nil)["streak"].(map[string]any); num(b, "day") != 0 || num(b, "next") != 1 {
		t.Fatalf("new cycle: %v", b)
	}
}

func TestReferral(t *testing.T) {
	a := newApp(t)
	a.setConfig("referral", `{"min_episodes":3,"min_account_age_days":30,"inviter":{"neon":50,"xp":100,"energy":3},"friend":{"energy":3},"premium_bonus":{"friends":1,"days":3}}`)
	inviter := a.login(4401, "")
	info := inviter.must(200, "GET", "/me/referral", nil)
	code, _ := info["code"].(string)
	if len(code) != 8 || num(info, "min_episodes") != 3 || num(info, "to_bonus") != 1 {
		t.Fatalf("referral info: %v", info)
	}
	if again := inviter.must(200, "GET", "/me/referral", nil); again["code"] != code {
		t.Fatal("code must be stable")
	}

	friend := a.login(4402, code)
	a.login(4402, code) // a second login is not a new signup
	friend.watch(a.episodeID("neon-ronin", 1, ""))
	friend.watch(a.episodeID("neon-ronin", 2, ""))
	before := num(inviter.wallet(), "neon")
	r := friend.watch(a.episodeID("neon-ronin", 3, ""))
	if num(r, "energy") != 3 {
		t.Fatalf("friend reward: %v", r)
	}
	if w := inviter.wallet(); num(w, "neon") < before+50 {
		t.Fatalf("inviter neon: %v (before %d)", w, before)
	}
	me := inviter.must(200, "GET", "/me", nil)
	if me["tier"] != "premium" || num(me["game"].(map[string]any), "level") != 2 {
		t.Fatalf("inviter after a qualified friend: tier %v game %v", me["tier"], me["game"])
	}
	if info := inviter.must(200, "GET", "/me/referral", nil); num(info, "qualified") != 1 || num(info, "pending") != 0 {
		t.Fatalf("counts: %v", info)
	}

	// Self-referral and unknown codes are ignored.
	a.login(4403, "zzzzzzzz")

	// With an account-age limit, a newer Telegram ID is rejected.
	a.setConfig("referral.max_friend_tg_id", "4000")
	late := a.login(4404, code)
	for n := 1; n <= 3; n++ {
		late.watch(a.episodeID("sky-guild-academy", n, ""))
	}
	var status, reason string
	if err := a.pool.QueryRow(context.Background(), `SELECT r.status, r.reason FROM referrals r JOIN users u ON u.id = r.friend_id WHERE u.tg_id = 4404`).Scan(&status, &reason); err != nil {
		t.Fatal(err)
	}
	if status != "rejected" || reason != "account_too_new" {
		t.Fatalf("late friend: %s %s", status, reason)
	}
}
