package playback_test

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
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

const botToken = "test-bot-token"

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// clock is a settable time source shared by the services under test.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time          { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Advance(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

type app struct {
	t     *testing.T
	pool  *pgxpool.Pool
	srv   *httptest.Server
	clock *clock
	cfg   economy.Config
}

func newApp(t *testing.T) *app {
	t.Helper()
	pool := dbtest.Fresh(t, "playback")
	ctx := context.Background()
	if _, err := pool.Exec(ctx, db.DevSeed); err != nil {
		t.Fatal(err)
	}
	clk := &clock{t: time.Now()}
	settings := economy.NewSettings(store.New(pool), quiet, time.Minute)
	authm := auth.NewManager("test-secret-test-secret-test-secret", botToken)
	ident := identity.NewHandlers(identity.NewService(identity.Options{
		Pool: pool, Auth: authm, Settings: settings, IPHashSalt: "salt", Log: quiet, Now: clk.Now,
	}), auth.CookiesFor("http://localhost:3000"))
	play := playback.NewHandlers(playback.NewService(playback.Options{Pool: pool, Settings: settings, Log: quiet, Now: clk.Now}), ident.Viewer)
	h := api.NewRouter(api.Deps{
		Log: quiet, Auth: authm, Limiter: ratelimit.New(0, nil),
		Modules: []api.Module{ident, catalog.NewHandlers(store.New(pool), quiet), play},
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &app{t: t, pool: pool, srv: srv, clock: clk, cfg: settings.Get(ctx)}
}

// client is one browser: its own cookie jar and user-agent.
type client struct {
	a  *app
	hc *http.Client
	ua string
}

func (a *app) browser(ua string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{a: a, hc: &http.Client{Jar: jar}, ua: ua}
}

func (c *client) do(method, path string, body any) (int, map[string]any) {
	c.a.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.a.srv.URL+"/api/v1"+path, rd)
	req.Header.Set("User-Agent", c.ua)
	req.Header.Set("Content-Type", "application/json")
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

// episodeID finds a seeded episode; dub "" means original audio.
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

func ep(id int64) string { return "/episodes/" + strconv.FormatInt(id, 10) }

func energyOf(t *testing.T, m map[string]any) int {
	t.Helper()
	e, ok := m["energy"].(map[string]any)
	if !ok {
		t.Fatalf("no energy in %v", m)
	}
	return int(e["current"].(float64))
}

// widget returns a Login Widget payload signed like Telegram does, with id and
// auth_date as JSON numbers (as the widget sends them).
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

func TestCatalog(t *testing.T) {
	a := newApp(t)
	c := a.browser("Cat/1")

	list := c.must(200, "GET", "/anime", nil)
	if list["total"].(float64) != 4 {
		t.Fatalf("total = %v, want 4", list["total"])
	}
	found := c.must(200, "GET", "/anime?q=ronin", nil)
	items := found["items"].([]any)
	if len(items) == 0 || items[0].(map[string]any)["slug"] != "neon-ronin" {
		t.Fatalf("search: %v", items)
	}
	vip := c.must(200, "GET", "/anime?genre=fantasy&sort=score", nil)["items"].([]any)
	if len(vip) != 2 || vip[0].(map[string]any)["slug"] != "crystal-crown" || vip[0].(map[string]any)["vip_only"] != true {
		t.Fatalf("genre+score: %v", vip)
	}
	c.must(400, "GET", "/anime?kind=bogus", nil)
	c.must(400, "GET", "/anime?limit=500", nil)

	d := c.must(200, "GET", "/anime/neon-ronin", nil)
	eps := d["episodes"].([]any)
	if len(eps) != 5 {
		t.Fatalf("numbers = %d, want 5", len(eps))
	}
	if dubs := eps[0].(map[string]any)["dubs"].([]any); len(dubs) != 2 {
		t.Fatalf("episode 1 dubs = %d, want 2", len(dubs))
	}
	if len(d["genres"].([]any)) != 3 {
		t.Fatalf("genres: %v", d["genres"])
	}
	c.must(404, "GET", "/anime/nope", nil)
	if latest := c.must(200, "GET", "/episodes/latest", nil)["items"].([]any); len(latest) == 0 {
		t.Fatal("no latest episodes")
	}
	if g := c.must(200, "GET", "/genres", nil)["items"].([]any); len(g) < 10 {
		t.Fatalf("genres = %d", len(g))
	}
}

func TestGuestWatchFlow(t *testing.T) {
	a := newApp(t)
	g := a.browser("Guest/1")
	ep1, ep1dub, ep2 := a.episodeID("neon-ronin", 1, ""), a.episodeID("neon-ronin", 1, "neon-voice"), a.episodeID("neon-ronin", 2, "")

	me := g.must(200, "GET", "/me", nil)
	if me["guest"] != true || me["energy"] != nil {
		t.Fatalf("fresh visitor /me: %v", me)
	}
	if acc := g.must(200, "GET", ep(ep1)+"/access", nil); acc["state"] != "locked" || acc["cost"].(float64) != 3 {
		t.Fatalf("access before unlock: %v", acc)
	}
	g.must(403, "GET", ep(ep1)+"/stream", nil)

	u := g.must(200, "POST", ep(ep1)+"/unlock", nil)
	if u["spent"].(float64) != 3 || energyOf(t, u) != a.cfg.MaxGuest-3 {
		t.Fatalf("unlock: %v", u)
	}
	// The unlock covers the number: the dub streams without paying again.
	s := g.must(200, "GET", ep(ep1dub)+"/stream", nil)
	if s["hls_url"] == "" || s["next_episode_id"] == nil {
		t.Fatalf("stream: %v", s)
	}
	if again := g.must(200, "POST", ep(ep1)+"/unlock", nil); again["already"] != true || again["spent"].(float64) != 0 {
		t.Fatalf("repeat unlock: %v", again)
	}

	code, body := g.do("POST", ep(ep2)+"/unlock", nil)
	if code != http.StatusPaymentRequired {
		t.Fatalf("broke unlock = %d %v", code, body)
	}
	errb := body["error"].(map[string]any)
	if errb["code"] != "not_enough_energy" || errb["details"].(map[string]any)["energy"].(map[string]any)["next_at"] == nil {
		t.Fatalf("402 body: %v", body)
	}

	// Energy regenerates: one point per RegenEvery.
	a.clock.Advance(3 * a.cfg.RegenEvery)
	if u := g.must(200, "POST", ep(ep2)+"/unlock", nil); energyOf(t, u) != 0 {
		t.Fatalf("after regen: %v", u)
	}

	// The window closes after UnlockFor.
	a.clock.Advance(a.cfg.UnlockFor + time.Minute)
	g.must(403, "GET", ep(ep1)+"/stream", nil)

	// Clearing cookies on the same device does not refill energy.
	fresh := a.browser("Guest/1")
	if me := fresh.must(200, "POST", "/guest", nil); energyOf(t, me) != g.energy() {
		t.Fatalf("same device got a new bar: %v", me)
	}
}

func (c *client) energy() int {
	return energyOf(c.a.t, c.must(200, "GET", "/me", nil))
}

func TestGates(t *testing.T) {
	a := newApp(t)
	g := a.browser("Gate/1")
	early := a.episodeID("neon-ronin", 5, "")
	vip := a.episodeID("crystal-crown", 1, "")

	if acc := g.must(200, "GET", ep(early)+"/access", nil); acc["state"] != "early" {
		t.Fatalf("early access: %v", acc)
	}
	if _, b := g.do("POST", ep(early)+"/unlock", nil); b["error"].(map[string]any)["code"] != "early_access" {
		t.Fatalf("early unlock: %v", b)
	}
	if _, b := g.do("POST", ep(vip)+"/unlock", nil); b["error"].(map[string]any)["code"] != "vip_only" {
		t.Fatalf("vip unlock: %v", b)
	}
	// Neither cost energy.
	if e := g.energy(); e != a.cfg.MaxGuest {
		t.Fatalf("energy = %d, want %d", e, a.cfg.MaxGuest)
	}
	g.must(404, "GET", "/episodes/999999/stream", nil)
	g.must(404, "GET", "/episodes/abc/stream", nil)
}

func TestUserFlow(t *testing.T) {
	a := newApp(t)
	b := a.browser("User/1")
	ep1, ep3, ep4 := a.episodeID("neon-ronin", 1, ""), a.episodeID("neon-ronin", 3, ""), a.episodeID("neon-ronin", 4, "")

	// Watch one episode as a guest, then sign in from the same browser.
	b.must(200, "POST", ep(ep1)+"/unlock", nil)
	bad := widget(42, "Rin")
	bad["hash"] = strings.Repeat("0", 64)
	b.must(401, "POST", "/auth/telegram", bad)
	login := b.must(200, "POST", "/auth/telegram", widget(42, "Rin"))
	if login["created"] != true || login["token"] != nil {
		t.Fatalf("login: %v", login)
	}
	me := b.must(200, "GET", "/me", nil)
	if me["guest"] != false || me["tier"] != "free" || energyOf(t, me) != a.cfg.MaxUser+a.cfg.SignupBonus {
		t.Fatalf("/me after login: %v", me)
	}

	b.must(200, "POST", ep(ep3)+"/unlock", nil)
	p := b.must(200, "POST", "/watch/progress", map[string]any{"episode_id": ep3, "position_seconds": 100, "duration_seconds": 596})
	if p["newly_completed"] != false || p["completed_at"] != nil {
		t.Fatalf("early progress: %v", p)
	}
	p = b.must(200, "POST", "/watch/progress", map[string]any{"episode_id": ep3, "position_seconds": 500, "duration_seconds": 596})
	if p["newly_completed"] != true {
		t.Fatalf("completing progress: %v", p)
	}
	a.clock.Advance(time.Minute)
	p = b.must(200, "POST", "/watch/progress", map[string]any{"episode_id": ep3, "position_seconds": 590, "duration_seconds": 596})
	if p["newly_completed"] != false || p["completed_at"] == nil {
		t.Fatalf("rewatch progress: %v", p)
	}
	b.must(403, "POST", "/watch/progress", map[string]any{"episode_id": ep4, "position_seconds": 10, "duration_seconds": 596})
	b.must(400, "POST", "/watch/progress", map[string]any{"episode_id": ep3, "position_seconds": 5000, "duration_seconds": 596})

	if s := b.must(200, "GET", ep(ep3)+"/stream", nil); s["position_seconds"].(float64) != 590 {
		t.Fatalf("resume point: %v", s)
	}
	cont := b.must(200, "GET", "/me/continue", nil)["items"].([]any)
	if len(cont) != 1 || cont[0].(map[string]any)["slug"] != "neon-ronin" {
		t.Fatalf("continue: %v", cont)
	}

	var animeID int64
	_ = a.pool.QueryRow(context.Background(), `SELECT id FROM anime WHERE slug = 'neon-ronin'`).Scan(&animeID)
	open := b.must(200, "GET", "/anime/"+strconv.FormatInt(animeID, 10)+"/unlocks", nil)["items"].([]any)
	if len(open) != 1 || open[0].(map[string]any)["number"].(float64) != 3 {
		t.Fatalf("open numbers for user: %v", open)
	}

	b.must(204, "POST", "/auth/logout", nil)
	if me := b.must(200, "GET", "/me", nil); me["guest"] != true {
		t.Fatalf("/me after logout: %v", me)
	}
	b.must(401, "GET", "/me/continue", nil)
	b.must(401, "POST", "/watch/progress", map[string]any{"episode_id": ep3, "position_seconds": 1, "duration_seconds": 596})
}

func TestConcurrentUnlockChargesOnce(t *testing.T) {
	a := newApp(t)
	b := a.browser("Race/1")
	b.must(200, "POST", "/auth/telegram", widget(77, "Kai"))
	id := a.episodeID("sky-guild-academy", 1, "")

	var wg sync.WaitGroup
	codes := make([]int, 6)
	for i := range codes {
		wg.Add(1)
		go func(i int) { defer wg.Done(); codes[i], _ = b.do("POST", ep(id)+"/unlock", nil) }(i)
	}
	wg.Wait()
	for _, c := range codes {
		if c != 200 {
			t.Fatalf("codes = %v", codes)
		}
	}
	var spends, unlocks int
	ctx := context.Background()
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM ledger WHERE reason = 'episode_unlock'`).Scan(&spends)
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM episode_unlocks`).Scan(&unlocks)
	if spends != 1 || unlocks != 1 {
		t.Fatalf("spends = %d, unlocks = %d, want 1 and 1", spends, unlocks)
	}
	if e := b.energy(); e != a.cfg.MaxUser+a.cfg.SignupBonus-a.cfg.EpisodeCost {
		t.Fatalf("energy = %d", e)
	}
}
