package avatar_test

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
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/db"
	"github.com/MikioNatsu/tensei_v2/internal/api"
	"github.com/MikioNatsu/tensei_v2/internal/avatar"
	"github.com/MikioNatsu/tensei_v2/internal/catalog"
	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/identity"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	dbx "github.com/MikioNatsu/tensei_v2/internal/platform/db"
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
	pool := dbtest.Fresh(t, "avatar")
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
			progress.NewHandlers(game), avatar.NewHandlers(looks)},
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
	req.Header.Set("User-Agent", "Avatar/1")
	res, err := c.hc.Do(req)
	if err != nil {
		c.a.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		c.a.t.Fatalf("%s %s: decode: %v", method, path, err)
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

func keysOf(list any) []string {
	var out []string
	for _, v := range list.([]any) {
		out = append(out, v.(map[string]any)["key"].(string))
	}
	return out
}

func lookKey(look any, slot string) string {
	p, _ := look.(map[string]any)[slot].(map[string]any)
	s, _ := p["key"].(string)
	return s
}

func TestShopAndWardrobe(t *testing.T) {
	a := newApp(t)
	guest := &client{a: a, hc: &http.Client{}}

	items := guest.must(200, "GET", "/items", nil)["items"].([]any)
	if len(items) < 40 {
		t.Fatalf("items: %d", len(items))
	}

	shop := guest.must(200, "GET", "/shop", nil)
	rot := shop["rotation"].([]any)
	if len(rot) != 6 {
		t.Fatalf("rotation: %v", rot)
	}
	rarities := map[string]int{}
	for _, it := range rot {
		rarities[it.(map[string]any)["rarity"].(string)]++
	}
	if rarities["legendary"] != 1 || rarities["epic"] != 2 || rarities["rare"] != 3 {
		t.Fatalf("rotation rarities: %v", rarities)
	}
	if again := guest.must(200, "GET", "/shop", nil); !slices.Equal(keysOf(again["rotation"]), keysOf(rot)) {
		t.Fatal("rotation changed between views")
	}
	if n := len(shop["permanent"].([]any)); n == 0 || int(shop["shard_price"].(float64)) != 4 {
		t.Fatalf("permanent %d, shard price %v", n, shop["shard_price"])
	}

	c, uid := a.login(501)
	me := c.must(200, "GET", "/me", nil)
	for _, slot := range []string{"body", "skin", "eyes", "hair", "top", "bottom", "shoes"} {
		if lookKey(me["avatar"], slot) == "" {
			t.Fatalf("default look misses %s: %v", slot, me["avatar"])
		}
	}

	// Wearing what you do not own is refused.
	if code, out := c.do("PUT", "/me/avatar", map[string]any{"loadout": map[string]string{"hair": "hair_spiky_blue"}}); code != 403 || errCode(out) != "item_locked" {
		t.Fatalf("locked: %d %v", code, out)
	}
	for _, bad := range []map[string]string{{"body": ""}, {"hat": "x"}, {"hair": "top_tee_ink"}, {"hair": "nope"}} {
		if code, out := c.do("PUT", "/me/avatar", map[string]any{"loadout": bad}); code != 400 || errCode(out) != "bad_loadout" {
			t.Fatalf("%v: %d %v", bad, code, out)
		}
	}

	// Buying needs Neon; the charge and the item land together.
	if code, out := c.do("POST", "/shop/buy", map[string]any{"key": "hair_spiky_blue"}); code != 402 || errCode(out) != "not_enough_neon" {
		t.Fatalf("poor buy: %d %v", code, out)
	}
	a.exec(`UPDATE wallets SET neon = 1000, crystals = 500 WHERE user_id = $1`, uid)
	p := c.must(200, "POST", "/shop/buy", map[string]any{"key": "hair_spiky_blue"})
	if bal := p["balances"].(map[string]any); bal["neon"].(float64) != 700 {
		t.Fatalf("after buy: %v", p)
	}
	if code, out := c.do("POST", "/shop/buy", map[string]any{"key": "hair_spiky_blue"}); code != 409 || errCode(out) != "already_owned" {
		t.Fatalf("second buy: %d %v", code, out)
	}
	var ledger int
	if err := a.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM ledger WHERE user_id = $1 AND reason = 'shop_buy' AND delta = -300 AND currency = 'neon'`, uid).Scan(&ledger); err != nil || ledger != 1 {
		t.Fatalf("ledger rows %d %v", ledger, err)
	}

	// Rotation items are on sale only in their week; level items never.
	var offWeek string
	if err := a.pool.QueryRow(context.Background(), `
		SELECT key FROM items WHERE source = 'shop' AND NOT permanent
		AND id NOT IN (SELECT item_id FROM shop_rotation) LIMIT 1`).Scan(&offWeek); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{offWeek, "outfit_s_rank", "body_a"} {
		if code, out := c.do("POST", "/shop/buy", map[string]any{"key": k}); code != 409 || errCode(out) != "not_for_sale" {
			t.Fatalf("buy %s: %d %v", k, code, out)
		}
	}
	if code, _ := c.do("POST", "/shop/buy", map[string]any{"key": "missing_item"}); code != 404 {
		t.Fatalf("missing item: %d", code)
	}
	legendary := ""
	for _, it := range rot {
		if m := it.(map[string]any); m["rarity"] == "legendary" {
			legendary = m["key"].(string)
		}
	}
	p = c.must(200, "POST", "/shop/buy", map[string]any{"key": legendary})
	if bal := p["balances"].(map[string]any); bal["crystals"].(float64) != 300 {
		t.Fatalf("legendary: %v", p)
	}

	// The outfit quest is today's (picks are random otherwise), so it counts the change.
	a.exec(`INSERT INTO user_quests (user_id, quest_id, period, goal)
		SELECT u.id, q.id, $1, q.goal FROM users u, quests q WHERE q.key = 'd_outfit' ON CONFLICT DO NOTHING`,
		"d:"+tz.DayKey(a.clock.Now()))
	res := c.must(200, "PUT", "/me/avatar", map[string]any{"loadout": map[string]string{"hair": "hair_spiky_blue", "accessory": ""}})
	st := res["state"].(map[string]any)
	if lookKey(st["look"], "hair") != "hair_spiky_blue" || !slices.Contains(toStrings(st["owned"]), "hair_spiky_blue") {
		t.Fatalf("saved: %v", st)
	}
	qs := res["rewards"].(map[string]any)["quests"].([]any)
	if len(qs) != 1 || qs[0].(map[string]any)["done"] != true {
		t.Fatalf("outfit quest: %v", qs)
	}
	// Saving the same outfit again does not count.
	if res := c.must(200, "PUT", "/me/avatar", map[string]any{"loadout": map[string]string{"hair": "hair_spiky_blue"}}); res["rewards"] != nil {
		t.Fatalf("unchanged outfit tracked: %v", res)
	}

	// Shards buy from the shard catalog only.
	if code, out := c.do("POST", "/shop/redeem", map[string]any{"key": "aura_sakura"}); code != 402 || errCode(out) != "not_enough_shards" {
		t.Fatalf("poor redeem: %d %v", code, out)
	}
	a.exec(`UPDATE wallets SET shards = 5 WHERE user_id = $1`, uid)
	if code, out := c.do("POST", "/shop/redeem", map[string]any{"key": "aura_prism"}); code != 409 || errCode(out) != "not_for_sale" {
		t.Fatalf("redeem non-shard item: %d %v", code, out)
	}
	p = c.must(200, "POST", "/shop/redeem", map[string]any{"key": "aura_sakura"})
	if bal := p["balances"].(map[string]any); bal["shards"].(float64) != 1 {
		t.Fatalf("redeem: %v", p)
	}

	// VIP items are wearable while VIP and drop off when it ends.
	if code, _ := c.do("PUT", "/me/avatar", map[string]any{"loadout": map[string]string{"aura": "aura_vip"}}); code != 403 {
		t.Fatalf("vip aura without vip: %d", code)
	}
	err := dbx.InTx(context.Background(), a.pool, func(tx pgx.Tx) error {
		_, err := economy.ApplySubscription(context.Background(), store.New(a.pool).WithTx(tx), a.settings.Get(context.Background()), uid,
			economy.SubGrant{Tier: economy.TierVIP, Days: 1, Source: "admin"}, a.clock.Now())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	c.must(200, "PUT", "/me/avatar", map[string]any{"loadout": map[string]string{"aura": "aura_vip"}})
	if got := lookKey(c.must(200, "GET", "/me", nil)["avatar"], "aura"); got != "aura_vip" {
		t.Fatalf("vip aura: %q", got)
	}
	a.clock.Advance(48 * time.Hour)
	if got := lookKey(c.must(200, "GET", "/me/avatar", nil)["look"], "aura"); got != "" {
		t.Fatalf("expired vip still wears %q", got)
	}

	// Shop owned list.
	if owned := toStrings(c.must(200, "GET", "/shop", nil)["owned"]); len(owned) != 3 {
		t.Fatalf("owned: %v", owned)
	}
}

func toStrings(v any) []string {
	var out []string
	for _, s := range v.([]any) {
		out = append(out, s.(string))
	}
	return out
}

func TestLevelMilestoneItems(t *testing.T) {
	a := newApp(t)
	// One finished episode (10 XP) climbs ten levels with a 1-XP curve.
	a.exec(`UPDATE economy_config SET value = '{"base":1,"per_level":0}' WHERE key = 'xp.level_curve'`)
	c, _ := a.login(502)
	var ep int64
	if err := a.pool.QueryRow(context.Background(), `
		SELECT e.id FROM episodes e JOIN anime a ON a.id = e.anime_id
		WHERE e.fandub_id IS NULL ORDER BY a.id, e.number LIMIT 1`).Scan(&ep); err != nil {
		t.Fatal(err)
	}
	path := "/episodes/" + strconv.FormatInt(ep, 10)
	c.must(200, "POST", path+"/unlock", nil)
	p := c.must(200, "POST", "/watch/progress", map[string]any{"episode_id": ep, "position_seconds": 596, "duration_seconds": 596})
	lu := p["rewards"].(map[string]any)["level_up"].(map[string]any)
	if items := toStrings(lu["items"]); !slices.Equal(items, []string{"acc_scarf_mint"}) {
		t.Fatalf("level up %v", lu)
	}
	c.must(200, "PUT", "/me/avatar", map[string]any{"loadout": map[string]string{"accessory": "acc_scarf_mint"}})
}
