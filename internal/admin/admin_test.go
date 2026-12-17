package admin_test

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
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/db"
	"github.com/MikioNatsu/tensei_v2/internal/admin"
	"github.com/MikioNatsu/tensei_v2/internal/api"
	"github.com/MikioNatsu/tensei_v2/internal/avatar"
	"github.com/MikioNatsu/tensei_v2/internal/catalog"
	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/identity"
	"github.com/MikioNatsu/tensei_v2/internal/media"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db/dbtest"
	"github.com/MikioNatsu/tensei_v2/internal/platform/queue"
	"github.com/MikioNatsu/tensei_v2/internal/platform/ratelimit"
	"github.com/MikioNatsu/tensei_v2/internal/platform/storage"
	"github.com/MikioNatsu/tensei_v2/internal/playback"
	"github.com/MikioNatsu/tensei_v2/internal/progress"
	"github.com/MikioNatsu/tensei_v2/internal/social"
	"github.com/MikioNatsu/tensei_v2/internal/store"
	"github.com/MikioNatsu/tensei_v2/internal/yuuki"
)

const botToken = "test-bot-token"

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// jobs records enqueued tasks instead of sending them to Redis.
type jobs struct {
	mu   sync.Mutex
	list []media.Job
}

func (j *jobs) Enqueue(_ context.Context, typ string, payload any, _ ...asynq.Option) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if typ == queue.TypeMediaTranscode {
		j.list = append(j.list, payload.(media.Job))
	}
	return nil
}

type app struct {
	t     *testing.T
	pool  *pgxpool.Pool
	srv   *httptest.Server
	jobs  *jobs
	media *media.Service
	blobs *storage.Local
	set   *economy.Settings
	ai    *fakeAI
}

func newApp(t *testing.T, suffix string) *app {
	t.Helper()
	pool := dbtest.Fresh(t, suffix)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, db.DevSeed); err != nil {
		t.Fatal(err)
	}
	settings := economy.NewSettings(store.New(pool), quiet, time.Minute)
	authm := auth.NewManager("test-secret-test-secret-test-secret", botToken)
	ident := identity.NewHandlers(identity.NewService(identity.Options{
		Pool: pool, Auth: authm, Settings: settings, IPHashSalt: "salt", Log: quiet,
	}), auth.CookiesFor("http://localhost:3000"))
	play := playback.NewHandlers(playback.NewService(playback.Options{Pool: pool, Settings: settings, Log: quiet}), ident.Viewer)
	game := progress.NewService(progress.Options{Pool: pool, Settings: settings, Log: quiet})
	looks := avatar.NewService(avatar.Options{Pool: pool, Settings: settings, Game: game, Log: quiet})

	a := &app{t: t, pool: pool, jobs: &jobs{}, set: settings, ai: newFakeAI(t)}
	// The media URL is only known once the server runs; a placeholder is
	// replaced below by pointing the local store at the server.
	mux := http.NewServeMux()
	a.srv = httptest.NewServer(mux)
	t.Cleanup(a.srv.Close)
	blobs, err := storage.NewLocal(t.TempDir(), a.srv.URL+"/media")
	if err != nil {
		t.Fatal(err)
	}
	a.blobs = blobs
	a.media = media.NewService(media.Options{Pool: pool, Blobs: blobs, Jobs: a.jobs, Log: quiet, TempDir: t.TempDir()})
	staff := admin.NewHandlers(admin.NewService(admin.Options{
		Pool: pool, Settings: settings, Media: a.media, Log: quiet, IPHashSalt: "salt",
	}), 64<<20)
	h := api.NewRouter(api.Deps{
		Log: quiet, Auth: authm, Limiter: ratelimit.New(0, nil),
		Modules: []api.Module{ident, catalog.NewHandlers(store.New(pool), quiet), play, staff,
			catalog.NewScheduleHandlers(store.New(pool), settings, quiet),
			social.NewHandlers(social.NewService(social.Options{Pool: pool, Settings: settings, Looks: looks, Game: game, Log: quiet})),
			yuuki.NewHandlers(yuuki.NewService(yuuki.Options{
				Pool: pool, Settings: settings, Game: game, Log: quiet, URL: a.ai.srv.URL, Key: "test-key",
			}))},
		Mounts: map[string]http.Handler{"/media": blobs.Handler("/media")},
	})
	mux.Handle("/", h)
	return a
}

type client struct {
	a  *app
	hc *http.Client
	id int64
}

func (a *app) browser() *client {
	jar, _ := cookiejar.New(nil)
	return &client{a: a, hc: &http.Client{Jar: jar}}
}

// staff signs a new Telegram user in and gives them role.
func (a *app) staff(tgID int64, role string) *client {
	a.t.Helper()
	c := a.browser()
	c.login(tgID, "Rin"+strconv.FormatInt(tgID, 10))
	if role != "user" {
		a.exec(`UPDATE users SET role = $1 WHERE id = $2`, role, c.id)
	}
	return c
}

func (a *app) exec(sql string, args ...any) {
	a.t.Helper()
	if _, err := a.pool.Exec(context.Background(), sql, args...); err != nil {
		a.t.Fatal(err)
	}
}

func (a *app) scalar(sql string, args ...any) int64 {
	a.t.Helper()
	var n int64
	if err := a.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		a.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (c *client) raw(method, path string, body io.Reader, ctype string) (int, map[string]any) {
	c.a.t.Helper()
	req, _ := http.NewRequest(method, c.a.srv.URL+"/api/v1"+path, body)
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("User-Agent", "admin-test")
	res, err := c.hc.Do(req)
	if err != nil {
		c.a.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	if res.StatusCode != http.StatusNoContent {
		b, _ := io.ReadAll(res.Body)
		if len(b) > 0 && b[0] == '{' {
			if err := json.Unmarshal(b, &out); err != nil {
				c.a.t.Fatalf("%s %s: decode: %v", method, path, err)
			}
		}
	}
	return res.StatusCode, out
}

func (c *client) do(method, path string, body any) (int, map[string]any) {
	c.a.t.Helper()
	var r io.Reader = http.NoBody
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	return c.raw(method, path, r, "application/json")
}

func (c *client) must(want int, method, path string, body any) map[string]any {
	c.a.t.Helper()
	code, out := c.do(method, path, body)
	if code != want {
		c.a.t.Fatalf("%s %s = %d %v, want %d", method, path, code, out, want)
	}
	return out
}

func (c *client) login(tgID int64, username string) {
	c.a.t.Helper()
	f := map[string]string{"id": strconv.FormatInt(tgID, 10), "first_name": "Rin", "username": username,
		"auth_date": strconv.FormatInt(time.Now().Unix(), 10)}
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
	out := c.must(200, "POST", "/auth/telegram", map[string]any{"id": tgID, "first_name": "Rin", "username": username,
		"auth_date": ad, "hash": hex.EncodeToString(mac.Sum(nil))})
	c.id = int64(out["user"].(map[string]any)["id"].(float64))
}

func errCode(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func num(m map[string]any, path ...string) int64 {
	var v any = m
	for _, p := range path {
		v = v.(map[string]any)[p]
	}
	f, ok := v.(float64)
	if !ok {
		panic("no number at " + strings.Join(path, "."))
	}
	return int64(f)
}

func anime(slug string) map[string]any {
	return map[string]any{"slug": slug, "title_uz": "Yangi anime", "title_ru": "Новое аниме", "kind": "tv", "status": "airing",
		"year": 2026, "season": "winter", "genre_ids": []int{1, 2}}
}

func episode(number int, status, hls string) map[string]any {
	return map[string]any{"number": number, "title": "", "hls_url": hls, "duration_seconds": 1400, "status": status}
}

func TestRoleGates(t *testing.T) {
	a := newApp(t, "admroles")
	user := a.staff(9001, "user")
	uploader := a.staff(9002, "uploader")
	mod := a.staff(9003, "moderator")
	adm := a.staff(9004, "admin")
	owner := a.staff(9005, "owner")

	if code, _ := a.browser().do("GET", "/admin/session", nil); code != 401 {
		t.Fatalf("anonymous session = %d", code)
	}
	if code, _ := user.do("GET", "/admin/session", nil); code != 403 {
		t.Fatalf("user session = %d", code)
	}
	sections := func(c *client) string {
		out := c.must(200, "GET", "/admin/session", nil)
		var s []string
		for _, v := range out["sections"].([]any) {
			s = append(s, v.(string))
		}
		return strings.Join(s, ",")
	}
	if got := sections(uploader); got != "catalog" {
		t.Fatalf("uploader sections %q", got)
	}
	if got := sections(mod); got != "users,comments" {
		t.Fatalf("moderator sections %q", got)
	}
	if got := sections(adm); got != "dashboard,catalog,news,users,comments,economy,quests,shop,sponsor,studios,audit" {
		t.Fatalf("admin sections %q", got)
	}
	if got := sections(owner); !strings.Contains(got, "payments") {
		t.Fatalf("owner sections %q", got)
	}

	gates := []struct {
		c      *client
		method string
		path   string
		want   int
	}{
		{uploader, "GET", "/admin/anime", 200},
		{uploader, "POST", "/admin/anime", 403},
		{uploader, "GET", "/admin/users", 403},
		{uploader, "GET", "/admin/overview", 403},
		{mod, "GET", "/admin/users", 200},
		{mod, "GET", "/admin/anime", 403},
		{mod, "GET", "/admin/config", 403},
		{adm, "GET", "/admin/overview", 200},
		{adm, "GET", "/admin/config", 200},
		{adm, "GET", "/admin/payments", 403},
		{adm, "PUT", "/admin/users/1/role", 403},
		{owner, "GET", "/admin/payments", 200},
	}
	for _, g := range gates {
		code, out := g.c.do(g.method, g.path, nil)
		if code != g.want && !(g.want == 200 && code == 400) {
			t.Errorf("%s %s by %d = %d %v, want %d", g.method, g.path, g.c.id, code, out, g.want)
		}
	}

	// A demotion applies at once: the role is re-read on every request.
	a.exec(`UPDATE users SET role = 'user' WHERE id = $1`, adm.id)
	if code, _ := adm.do("GET", "/admin/overview", nil); code != 403 {
		t.Fatalf("demoted admin = %d", code)
	}
	// So does a ban.
	a.exec(`UPDATE users SET banned_at = now() WHERE id = $1`, owner.id)
	if code, _ := owner.do("GET", "/admin/session", nil); code != 403 {
		t.Fatalf("banned owner = %d", code)
	}
}

func TestCatalogFlow(t *testing.T) {
	a := newApp(t, "admcat")
	adm := a.staff(9101, "admin")
	uploader := a.staff(9102, "uploader")

	bad := anime("Bad Slug")
	if code, out := adm.do("POST", "/admin/anime", bad); code != 400 || errCode(out) != "invalid" {
		t.Fatalf("bad slug = %d %v", code, out)
	}
	created := adm.must(201, "POST", "/admin/anime", anime("new-show"))
	id := num(created, "anime", "id")
	if g := created["genre_ids"].([]any); len(g) != 2 {
		t.Fatalf("genres %v", g)
	}
	if code, out := adm.do("POST", "/admin/anime", anime("new-show")); code != 409 || errCode(out) != "duplicate" {
		t.Fatalf("duplicate slug = %d %v", code, out)
	}
	upd := anime("new-show")
	upd["access_tier"] = "vip"
	upd["genre_ids"] = []int{3}
	out := adm.must(200, "PUT", "/admin/anime/"+strconv.FormatInt(id, 10), upd)
	if out["anime"].(map[string]any)["access_tier"] != "vip" || len(out["genre_ids"].([]any)) != 1 {
		t.Fatalf("update %v", out)
	}

	// The uploader adds episodes.
	base := "/admin/anime/" + strconv.FormatInt(id, 10)
	draft := uploader.must(201, "POST", base+"/episodes", episode(1, "draft", ""))
	eid := num(draft, "id")
	if draft["media_state"] != "none" {
		t.Fatalf("draft media state %v", draft["media_state"])
	}
	epPath := "/admin/episodes/" + strconv.FormatInt(eid, 10)
	if code, out := uploader.do("PUT", epPath, episode(1, "published", "")); code != 400 || errCode(out) != "invalid" {
		t.Fatalf("publish without video = %d %v", code, out)
	}
	pub := episode(1, "published", "https://cdn.example/ep1/master.m3u8")
	pub["early"] = true
	ep := uploader.must(200, "PUT", epPath, pub)
	if ep["media_state"] != "ready" || ep["released_at"] == nil || ep["early_until"] == nil {
		t.Fatalf("published %v", ep)
	}
	rel, _ := time.Parse(time.RFC3339Nano, ep["released_at"].(string))
	early, _ := time.Parse(time.RFC3339Nano, ep["early_until"].(string))
	if hours := early.Sub(rel).Hours(); int(hours+0.5) != a.set.Get(context.Background()).EarlyHours {
		t.Fatalf("early window %vh", hours)
	}
	// The public catalog shows it.
	detail := a.browser().must(200, "GET", "/anime/new-show", nil)
	if eps := detail["episodes"].([]any); len(eps) != 1 {
		t.Fatalf("public episodes %v", eps)
	}
	// A published episode is not deleted; a draft is.
	if code, _ := uploader.do("DELETE", epPath, nil); code != 400 {
		t.Fatalf("delete published = %d", code)
	}
	uploader.must(200, "PUT", epPath, episode(1, "draft", "https://cdn.example/ep1/master.m3u8"))
	if code, _ := uploader.do("DELETE", epPath, nil); code != 204 {
		t.Fatalf("delete draft = %d", code)
	}

	// Archive hides it from the public catalog.
	adm.must(200, "POST", base+"/archive", map[string]bool{"archived": true})
	if code, _ := a.browser().do("GET", "/anime/new-show", nil); code != 404 {
		t.Fatalf("archived anime public = %d", code)
	}
	list := adm.must(200, "GET", "/admin/anime?q=new-show&archived=1", nil)
	if num(list, "total") != 1 {
		t.Fatalf("admin list %v", list)
	}

	// Every change is audited with its actor.
	if n := a.scalar(`SELECT count(*) FROM audit_log WHERE action LIKE 'anime.%' AND actor_id = $1`, adm.id); n != 3 {
		t.Fatalf("anime audit rows = %d", n)
	}
	if n := a.scalar(`SELECT count(*) FROM audit_log WHERE action LIKE 'episode.%' AND actor_id = $1`, uploader.id); n != 4 {
		t.Fatalf("episode audit rows = %d", n)
	}
	audit := adm.must(200, "GET", "/admin/audit?action=episode.", nil)
	if len(audit["items"].([]any)) != 4 {
		t.Fatalf("audit list %v", audit)
	}
}

func TestUsersFlow(t *testing.T) {
	a := newApp(t, "admusers")
	mod := a.staff(9201, "moderator")
	adm := a.staff(9202, "admin")
	owner := a.staff(9203, "owner")
	viewer := a.staff(9204, "user")
	u := "/admin/users/" + strconv.FormatInt(viewer.id, 10)

	found := mod.must(200, "GET", "/admin/users?q=@rin9204", nil)
	if num(found, "total") != 1 {
		t.Fatalf("search %v", found)
	}
	if code, _ := mod.do("POST", u+"/ban", map[string]string{"reason": ""}); code != 400 {
		t.Fatalf("ban without reason = %d", code)
	}
	out := mod.must(200, "POST", u+"/ban", map[string]string{"reason": "spam"})
	if out["user"].(map[string]any)["banned_at"] == nil {
		t.Fatalf("not banned %v", out["user"])
	}
	if code, _ := mod.do("POST", "/admin/users/"+strconv.FormatInt(adm.id, 10)+"/ban", map[string]string{"reason": "x"}); code != 403 {
		t.Fatalf("moderator banned an admin: %d", code)
	}
	mod.must(200, "DELETE", u+"/ban", nil)

	// Grants: Neon and energy by admins, crystals by the owner.
	g := adm.must(200, "POST", u+"/grant", map[string]any{"currency": "neon", "amount": 250, "note": "contest prize"})
	if num(g, "balance") != 250 {
		t.Fatalf("neon grant %v", g)
	}
	if code, _ := adm.do("POST", u+"/grant", map[string]any{"currency": "crystal", "amount": 10, "note": "x"}); code != 403 {
		t.Fatalf("admin crystals = %d", code)
	}
	if code, out := adm.do("POST", u+"/grant", map[string]any{"currency": "neon", "amount": -1000, "note": "x"}); code != 409 || errCode(out) != "not_enough_funds" {
		t.Fatalf("overdraw = %d %v", code, out)
	}
	owner.must(200, "POST", u+"/grant", map[string]any{"currency": "crystal", "amount": 40, "note": "refund"})
	adm.must(200, "POST", u+"/grant", map[string]any{"currency": "energy", "amount": 3, "note": "apology"})
	if n := a.scalar(`SELECT count(*) FROM ledger WHERE user_id = $1 AND reason = 'admin_grant' AND actor_id IS NOT NULL`, viewer.id); n != 3 {
		t.Fatalf("admin ledger rows = %d", n)
	}

	sub := owner.must(200, "POST", u+"/subscription", map[string]any{"tier": "vip", "days": 30, "note": "partner"})
	if sub["status"].(map[string]any)["tier"] != "vip" {
		t.Fatalf("subscription %v", sub)
	}
	if code, _ := adm.do("POST", u+"/subscription", map[string]any{"tier": "vip", "days": 30, "note": "x"}); code != 403 {
		t.Fatalf("admin subscription = %d", code)
	}

	owner.must(200, "PUT", u+"/role", map[string]string{"role": "uploader"})
	if code, _ := owner.do("PUT", u+"/role", map[string]string{"role": "owner"}); code != 400 {
		t.Fatalf("assign owner = %d", code)
	}
	if code, _ := owner.do("PUT", "/admin/users/"+strconv.FormatInt(owner.id, 10)+"/role", map[string]string{"role": "admin"}); code != 403 {
		t.Fatalf("self demotion = %d", code)
	}

	var key string
	if err := a.pool.QueryRow(context.Background(), `SELECT key FROM items WHERE active AND source = 'shop' ORDER BY id LIMIT 1`).Scan(&key); err != nil {
		t.Fatal(err)
	}
	adm.must(200, "POST", u+"/items", map[string]string{"key": key})
	if code, _ := adm.do("POST", u+"/items", map[string]string{"key": key}); code != 409 {
		t.Fatalf("second item grant = %d", code)
	}

	detail := owner.must(200, "GET", u, nil)
	vipBonus := int64(a.set.Get(context.Background()).VIPMonthlyCrystals) // VIP pays its first month's crystals at once
	if detail["user"].(map[string]any)["role"] != "uploader" || num(detail, "wallet", "crystals") != 40+vipBonus ||
		num(detail, "wallet", "neon") != 250 || len(detail["items"].([]any)) == 0 {
		t.Fatalf("detail %v", detail)
	}
	if len(detail["audit"].([]any)) < 6 {
		t.Fatalf("user audit %v", detail["audit"])
	}
	if _, ok := detail["payments"]; !ok {
		t.Fatal("owner sees no payments")
	}
	if _, ok := adm.must(200, "GET", u, nil)["payments"]; ok {
		t.Fatal("admin sees payments")
	}
	ledger := mod.must(200, "GET", u+"/ledger?limit=2", nil)
	if len(ledger["items"].([]any)) != 2 {
		t.Fatalf("ledger %v", ledger)
	}
}

func TestConfigEditing(t *testing.T) {
	a := newApp(t, "admcfg")
	adm := a.staff(9301, "admin")
	owner := a.staff(9302, "owner")
	ctx := context.Background()

	list := adm.must(200, "GET", "/admin/config", nil)
	if p := list["problems"].([]any); len(p) != 0 {
		t.Fatalf("seed problems %v", p)
	}
	adm.must(200, "PUT", "/admin/config/energy.episode_cost", map[string]any{"value": 4})
	if got := a.set.Get(ctx).EpisodeCost; got != 4 {
		t.Fatalf("episode cost after edit = %d", got)
	}
	if code, out := adm.do("PUT", "/admin/config/energy.episode_cost", map[string]any{"value": -1}); code != 400 || errCode(out) != "invalid" {
		t.Fatalf("negative cost = %d %v", code, out)
	}
	if code, _ := adm.do("PUT", "/admin/config/notify.rules", map[string]any{"value": map[string]any{"per_second": 99}}); code != 400 {
		t.Fatalf("bad rules = %d", code)
	}
	if code, _ := adm.do("PUT", "/admin/config/no.such.key", map[string]any{"value": 1}); code != 404 {
		t.Fatalf("unknown key = %d", code)
	}
	// Real-money prices are the owner's.
	if code, _ := adm.do("PUT", "/admin/config/crystal.som_per_crystal", map[string]any{"value": 120}); code != 403 {
		t.Fatalf("admin money key = %d", code)
	}
	owner.must(200, "PUT", "/admin/config/crystal.som_per_crystal", map[string]any{"value": 120})

	log := adm.must(200, "GET", "/admin/config/log?key=energy.episode_cost", nil)
	items := log["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("config log %v", items)
	}
	e := items[0].(map[string]any)
	if e["old_value"].(float64) != 3 || e["new_value"].(float64) != 4 || int64(e["actor_id"].(float64)) != adm.id {
		t.Fatalf("log entry %v", e)
	}
}

func TestAnalytics(t *testing.T) {
	a := newApp(t, "admstats")
	adm := a.staff(9401, "admin")
	owner := a.staff(9402, "owner")
	ctx := context.Background()

	// A viewer starts and finishes an episode: the trigger counts both.
	viewer := a.staff(9403, "user")
	var eid, animeID int64
	if err := a.pool.QueryRow(ctx, `SELECT e.id, e.anime_id FROM episodes e JOIN anime a ON a.id = e.anime_id
		WHERE a.slug = 'sky-guild-academy' AND e.number = 1`).Scan(&eid, &animeID); err != nil {
		t.Fatal(err)
	}
	a.exec(`INSERT INTO watch_progress (user_id, episode_id, anime_id, position_seconds, duration_seconds) VALUES ($1, $2, $3, 10, 1400)`,
		viewer.id, eid, animeID)
	a.exec(`UPDATE watch_progress SET completed_at = now() WHERE user_id = $1`, viewer.id)
	a.exec(`UPDATE watch_progress SET position_seconds = 20 WHERE user_id = $1`, viewer.id) // no double count

	// A guest with no energy hits the wall on the second episode.
	guest := a.browser()
	ep2 := a.scalar(`SELECT id FROM episodes WHERE anime_id = $1 AND number = 2 AND fandub_id IS NULL`, animeID)
	guest.must(200, "POST", "/episodes/"+strconv.FormatInt(eid, 10)+"/unlock", nil)
	if code, out := guest.do("POST", "/episodes/"+strconv.FormatInt(ep2, 10)+"/unlock", nil); code != 402 {
		t.Fatalf("second unlock = %d %v", code, out)
	}

	// DAU comes from /me.
	viewer.must(200, "GET", "/me", nil)

	ov := adm.must(200, "GET", "/admin/overview?days=7", nil)
	series := ov["series"].([]any)
	if len(series) != 7 {
		t.Fatalf("series length %d", len(series))
	}
	today := series[6].(map[string]any)
	if num(today, "starts") != 1 || num(today, "completes") != 1 {
		t.Fatalf("watch stats %v", today)
	}
	if num(today, "energy_wall") < 1 {
		t.Fatalf("energy wall %v", today)
	}
	if num(today, "active") < 1 || num(today, "signups") != 3 {
		t.Fatalf("active/signups %v", today)
	}
	if _, ok := today["revenue_som"]; ok {
		t.Fatal("admin sees revenue")
	}
	if _, ok := ov["revenue"]; ok {
		t.Fatal("admin sees revenue totals")
	}
	if top := ov["top_anime"].([]any); len(top) == 0 || top[0].(map[string]any)["slug"] != "sky-guild-academy" {
		t.Fatalf("top anime %v", ov["top_anime"])
	}

	ov = owner.must(200, "GET", "/admin/overview?days=7", nil)
	if _, ok := ov["series"].([]any)[6].(map[string]any)["revenue_som"]; !ok {
		t.Fatal("owner sees no revenue")
	}
}

func TestStudio(t *testing.T) {
	a := newApp(t, "admstudio")
	adm := a.staff(9501, "admin")
	lead := a.staff(9502, "user")
	helper := a.staff(9503, "user")
	outsider := a.staff(9504, "user")

	f := adm.must(200, "POST", "/admin/fandubs", map[string]any{"slug": "aurora-dub", "name": "Aurora Dub", "description": "Ovozlar"})
	fid := strconv.FormatInt(num(f, "id"), 10)
	adm.must(200, "POST", "/admin/fandubs/"+fid+"/members", map[string]string{"user": strconv.FormatInt(lead.id, 10), "role": "owner"})

	// The studio gets a dubbed episode that was watched.
	var eid, animeID int64
	if err := a.pool.QueryRow(context.Background(), `SELECT id, anime_id FROM episodes WHERE fandub_id IS NULL ORDER BY id LIMIT 1`).Scan(&eid, &animeID); err != nil {
		t.Fatal(err)
	}
	a.exec(`INSERT INTO episodes (anime_id, fandub_id, number, hls_url, status, released_at, media_state)
		SELECT anime_id, $1, number, hls_url, 'published', now(), 'ready' FROM episodes WHERE id = $2`, num(f, "id"), eid)
	dub := a.scalar(`SELECT id FROM episodes WHERE fandub_id = $1`, num(f, "id"))
	a.exec(`INSERT INTO watch_progress (user_id, episode_id, anime_id, completed_at) VALUES ($1, $2, $3, now())`, outsider.id, dub, animeID)

	mine := lead.must(200, "GET", "/studio", nil)
	if items := mine["items"].([]any); len(items) != 1 || items[0].(map[string]any)["member_role"] != "owner" {
		t.Fatalf("my studios %v", mine)
	}
	st := lead.must(200, "GET", "/studio/"+fid+"?days=7", nil)
	if num(st, "totals", "starts") != 1 || num(st, "totals", "completes") != 1 || num(st, "viewers", "viewers") != 1 {
		t.Fatalf("studio stats %v", st)
	}
	if len(st["episodes"].([]any)) != 1 || len(st["series"].([]any)) != 7 {
		t.Fatalf("studio episodes/series %v", st)
	}
	if code, _ := outsider.do("GET", "/studio/"+fid, nil); code != 403 {
		t.Fatalf("outsider = %d", code)
	}
	if items := outsider.must(200, "GET", "/studio", nil)["items"].([]any); len(items) != 0 {
		t.Fatalf("outsider studios %v", items)
	}

	// The studio owner adds a viewer by username; a viewer cannot add anyone.
	lead.must(200, "POST", "/studio/"+fid+"/members", map[string]string{"user": "@rin9503", "role": "viewer"})
	helper.must(200, "GET", "/studio/"+fid, nil)
	if code, _ := helper.do("POST", "/studio/"+fid+"/members", map[string]string{"user": "@rin9504", "role": "viewer"}); code != 403 {
		t.Fatalf("viewer added a member: %d", code)
	}
	if code, _ := lead.do("POST", "/studio/"+fid+"/members", map[string]string{"user": "@nobody", "role": "viewer"}); code != 400 {
		t.Fatalf("unknown user = %d", code)
	}
	members := lead.must(200, "DELETE", "/studio/"+fid+"/members/"+strconv.FormatInt(helper.id, 10), nil)
	if len(members["items"].([]any)) != 1 {
		t.Fatalf("members after removal %v", members)
	}
	// Admins see every studio.
	if items := adm.must(200, "GET", "/studio", nil)["items"].([]any); len(items) < 1 {
		t.Fatalf("admin studios %v", items)
	}
}

func TestQuestsShopSponsor(t *testing.T) {
	a := newApp(t, "admcontent")
	adm := a.staff(9601, "admin")

	q := map[string]any{"key": "e_winter", "kind": "event", "category": "watch", "type": "watch_episode", "goal": 5,
		"reward": map[string]int{"neon": 100, "crystals": 5}, "title_uz": "Qishki marafon", "title_ru": "Зимний марафон", "active": true}
	created := adm.must(200, "POST", "/admin/quests", q)
	q["reward"] = map[string]int{"neon": 99999}
	if code, _ := adm.do("PUT", "/admin/quests/"+strconv.FormatInt(num(created, "id"), 10), q); code != 400 {
		t.Fatalf("huge reward = %d", code)
	}
	q["type"] = "dance"
	q["reward"] = map[string]int{"neon": 10}
	if code, _ := adm.do("POST", "/admin/quests", q); code != 400 {
		t.Fatalf("unknown type = %d", code)
	}

	items := adm.must(200, "GET", "/admin/items", nil)["items"].([]any)
	var shopIDs []int64
	var first map[string]any
	for _, it := range items {
		m := it.(map[string]any)
		if m["source"] == "shop" && m["permanent"] == false && m["active"] == true {
			shopIDs = append(shopIDs, num(m, "id"))
			if first == nil {
				first = m
			}
		}
	}
	if len(shopIDs) < 2 {
		t.Fatalf("seed shop items %d", len(shopIDs))
	}
	first["price_neon"], first["price_crystals"] = 777, nil
	delete(first, "owners")
	delete(first, "created_at")
	delete(first, "id")
	delete(first, "key")
	upd := adm.must(200, "PUT", "/admin/items/"+strconv.FormatInt(shopIDs[0], 10), first)
	if num(upd, "price_neon") != 777 {
		t.Fatalf("item update %v", upd)
	}

	rot := adm.must(200, "GET", "/admin/rotation", nil)
	next := rot["weeks"].([]any)[1].(map[string]any)["week"].(string)
	set := adm.must(200, "PUT", "/admin/rotation/"+next, map[string]any{"item_ids": shopIDs[:2]})
	if got := set["weeks"].([]any)[1].(map[string]any)["items"].([]any); len(got) != 2 {
		t.Fatalf("rotation %v", set)
	}
	if code, _ := adm.do("PUT", "/admin/rotation/2001-01-01", map[string]any{"item_ids": shopIDs[:1]}); code != 400 {
		t.Fatalf("old week = %d", code)
	}

	clip := adm.must(200, "POST", "/admin/sponsor", map[string]any{"title": "Choyxona", "video_url": "https://cdn.example/ad.mp4",
		"link_url": "https://example.uz", "duration_seconds": 20, "daily_cap": 100, "active": true})
	if clip["active"] != true {
		t.Fatalf("clip %v", clip)
	}
	if list := adm.must(200, "GET", "/admin/sponsor", nil)["items"].([]any); len(list) < 1 {
		t.Fatalf("clips %v", list)
	}
	if code, _ := adm.do("POST", "/admin/sponsor", map[string]any{"title": "x", "video_url": "ftp://x", "duration_seconds": 20}); code != 400 {
		t.Fatalf("bad clip = %d", code)
	}
}

func TestUploadAndTranscode(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	a := newApp(t, "admmedia")
	uploader := a.staff(9701, "uploader")
	ctx := context.Background()

	// A 3-second test clip.
	clip := filepath.Join(t.TempDir(), "clip.mp4")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=duration=3:size=160x90:rate=10",
		"-f", "lavfi", "-i", "sine=duration=3", "-shortest", "-pix_fmt", "yuv420p", clip).CombinedOutput(); err != nil {
		t.Fatalf("make clip: %v %s", err, out)
	}
	video, err := os.ReadFile(clip)
	if err != nil {
		t.Fatal(err)
	}

	animeID := a.scalar(`SELECT id FROM anime WHERE slug = 'last-train-to-aoi'`)
	ep := uploader.must(201, "POST", "/admin/anime/"+strconv.FormatInt(animeID, 10)+"/episodes", episode(2, "draft", ""))
	path := "/admin/episodes/" + strconv.FormatInt(num(ep, "id"), 10)

	if code, out := uploader.raw("POST", path+"/source?name=clip.exe", bytes.NewReader(video), "application/octet-stream"); code != 400 || errCode(out) != "bad_format" {
		t.Fatalf("bad format = %d %v", code, out)
	}
	code, out := uploader.raw("POST", path+"/source?name=clip.mp4", bytes.NewReader(video), "video/mp4")
	if code != 202 || out["media_state"] != "uploaded" {
		t.Fatalf("upload = %d %v", code, out)
	}
	if len(a.jobs.list) != 1 {
		t.Fatalf("jobs %v", a.jobs.list)
	}
	// The worker's part.
	if err := a.media.Transcode(ctx, a.jobs.list[0]); err != nil {
		t.Fatal(err)
	}
	var state, hls string
	var secs int
	if err := a.pool.QueryRow(ctx, `SELECT media_state, hls_url, duration_seconds FROM episodes WHERE id = $1`, num(ep, "id")).
		Scan(&state, &hls, &secs); err != nil {
		t.Fatal(err)
	}
	if state != "ready" || secs != 3 || !strings.HasPrefix(hls, a.srv.URL+"/media/hls/") {
		t.Fatalf("after transcode: %s %q %d", state, hls, secs)
	}
	res, err := http.Get(hls)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "#EXTM3U") {
		t.Fatalf("playlist %d %s", res.StatusCode, body)
	}
	// Sources are never served.
	res, err = http.Get(a.srv.URL + "/media/sources/")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Fatalf("sources listing = %d", res.StatusCode)
	}

	// A stale job (the source was replaced) does nothing; a broken source fails visibly.
	if err := a.media.Transcode(ctx, media.Job{EpisodeID: num(ep, "id"), SourceKey: "sources/old.mp4"}); err != nil {
		t.Fatal(err)
	}
	code, _ = uploader.raw("POST", path+"/source?name=broken.mp4", strings.NewReader("not a video"), "video/mp4")
	if code != 202 {
		t.Fatalf("second upload = %d", code)
	}
	if err := a.media.Transcode(ctx, a.jobs.list[1]); err == nil {
		t.Fatal("broken source transcoded")
	}
	if err := a.pool.QueryRow(ctx, `SELECT media_state, hls_url FROM episodes WHERE id = $1`, num(ep, "id")).Scan(&state, &hls); err != nil {
		t.Fatal(err)
	}
	if state != "failed" || hls == "" {
		t.Fatalf("after failure: %s %q (the old video should stay)", state, hls)
	}
	uploader.must(202, "POST", path+"/retranscode", nil)
}
