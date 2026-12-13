package payments_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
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
	"github.com/MikioNatsu/tensei_v2/internal/catalog"
	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/identity"
	"github.com/MikioNatsu/tensei_v2/internal/payments"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	pdb "github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db/dbtest"
	"github.com/MikioNatsu/tensei_v2/internal/platform/ratelimit"
	"github.com/MikioNatsu/tensei_v2/internal/playback"
	"github.com/MikioNatsu/tensei_v2/internal/sponsor"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

const (
	botToken      = "test-bot-token"
	webhookSecret = "test-webhook-secret"
	site          = "http://localhost:3000"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time          { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Advance(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

// fakeInPay stands in for inpay.uz: one token, invoices, and order states the test sets.
type fakeInPay struct {
	mu      sync.Mutex
	status  map[string]string
	amounts map[string]float64
	returns map[string]string
}

func (f *fakeInPay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case strings.HasPrefix(r.URL.Path, "/authorization/"):
		_ = json.NewEncoder(w).Encode(map[string]any{"token": "tok"})
	case r.Header.Get("Authorization") != "Bearer tok":
		w.WriteHeader(http.StatusUnauthorized)
	case r.URL.Path == "/create/":
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		id := "cs-" + in["order_id"].(string)
		f.status[id], f.amounts[id], f.returns[id] = "pending", in["amount"].(float64), in["return_url"].(string)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"pay_url": "https://pay.example/" + id, "cardsystem_order_id": id}})
	case r.URL.Path == "/transactions/":
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"status": f.status[r.URL.Query().Get("order_id")]}})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeInPay) set(order, status string) {
	f.mu.Lock()
	f.status[order] = status
	f.mu.Unlock()
}

type app struct {
	t     *testing.T
	pool  *pgxpool.Pool
	srv   *httptest.Server
	clock *clock
	cfg   economy.Config
	inpay *fakeInPay
	pay   *payments.Service
}

func newApp(t *testing.T, suffix string) *app {
	t.Helper()
	pool := dbtest.Fresh(t, suffix)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, db.DevSeed); err != nil {
		t.Fatal(err)
	}
	fake := &fakeInPay{status: map[string]string{}, amounts: map[string]float64{}, returns: map[string]string{}}
	inpaySrv := httptest.NewServer(fake)
	t.Cleanup(inpaySrv.Close)
	provider := payments.NewInPay(payments.InPayConfig{
		MerchantID: "m1", MerchantToken: "t1", WebhookSecret: webhookSecret, BaseURL: inpaySrv.URL,
	})

	clk := &clock{t: time.Now()}
	settings := economy.NewSettings(store.New(pool), quiet, time.Minute)
	authm := auth.NewManager("test-secret-test-secret-test-secret", botToken)
	ident := identity.NewHandlers(identity.NewService(identity.Options{
		Pool: pool, Auth: authm, Settings: settings, IPHashSalt: "salt", Log: quiet, Now: clk.Now,
	}), auth.CookiesFor(site))
	play := playback.NewHandlers(playback.NewService(playback.Options{Pool: pool, Settings: settings, Log: quiet, Now: clk.Now}), ident.Viewer)
	paySvc := payments.NewService(payments.Options{Pool: pool, Settings: settings, Provider: provider, Log: quiet, Now: clk.Now})
	ads := sponsor.NewHandlers(sponsor.NewService(sponsor.Options{Pool: pool, Settings: settings, Log: quiet, Now: clk.Now}), ident.Viewer)
	h := api.NewRouter(api.Deps{
		Log: quiet, Auth: authm, Limiter: ratelimit.New(0, nil),
		Modules: []api.Module{
			ident, catalog.NewHandlers(store.New(pool), quiet), play,
			payments.NewHandlers(paySvc, provider, []string{site, "http://ru.localhost:3000"}), ads,
		},
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &app{t: t, pool: pool, srv: srv, clock: clk, cfg: settings.Get(ctx), inpay: fake, pay: paySvc}
}

type client struct {
	a  *app
	hc *http.Client
	ua string
}

func (a *app) browser(ua string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{a: a, hc: &http.Client{Jar: jar}, ua: ua}
}

func (c *client) raw(method, path string, body []byte, header map[string]string) (int, map[string]any) {
	c.a.t.Helper()
	req, _ := http.NewRequest(method, c.a.srv.URL+"/api/v1"+path, bytes.NewReader(body))
	req.Header.Set("User-Agent", c.ua)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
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

func (c *client) do(method, path string, body any) (int, map[string]any) {
	c.a.t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	return c.raw(method, path, b, nil)
}

func (c *client) must(want int, method, path string, body any) map[string]any {
	c.a.t.Helper()
	code, out := c.do(method, path, body)
	if code != want {
		c.a.t.Fatalf("%s %s = %d %v, want %d", method, path, code, out, want)
	}
	return out
}

func errCode(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

// login signs the browser in as a new Telegram user and returns the user id.
func (c *client) login(tgID int64) int64 {
	c.a.t.Helper()
	f := map[string]string{"id": strconv.FormatInt(tgID, 10), "first_name": "Rin", "auth_date": strconv.FormatInt(time.Now().Unix(), 10)}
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
	out := c.must(200, "POST", "/auth/telegram", map[string]any{"id": tgID, "first_name": "Rin", "auth_date": ad, "hash": hex.EncodeToString(mac.Sum(nil))})
	return int64(out["user"].(map[string]any)["id"].(float64))
}

func (c *client) wallet() map[string]any { return c.must(200, "GET", "/me/wallet", nil) }

func num(m map[string]any, key string) int64 {
	v, ok := m[key].(float64)
	if !ok {
		panic("no number " + key)
	}
	return int64(v)
}

func (a *app) grant(uid int64, c economy.Currency, n int64) {
	a.t.Helper()
	err := pdb.InTx(context.Background(), a.pool, func(tx pgx.Tx) error {
		_, err := economy.Change(context.Background(), store.New(a.pool).WithTx(tx), uid, c, n, economy.Entry{Reason: "test_grant"})
		return err
	})
	if err != nil {
		a.t.Fatal(err)
	}
}

func (a *app) episodeID(slug string, number int) int64 {
	a.t.Helper()
	var id int64
	err := a.pool.QueryRow(context.Background(), `
		SELECT e.id FROM episodes e JOIN anime a ON a.id = e.anime_id
		WHERE a.slug = $1 AND e.number = $2 AND e.fandub_id IS NULL`, slug, number).Scan(&id)
	if err != nil {
		a.t.Fatal(err)
	}
	return id
}

func ep(id int64) string { return "/episodes/" + strconv.FormatInt(id, 10) }

func sign(body []byte) string {
	m := hmac.New(sha256.New, []byte(webhookSecret))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

func TestSeededConfigHasNoProblems(t *testing.T) {
	pool := dbtest.Fresh(t, "paycfg")
	rows, err := store.New(pool).ListEconomyConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]json.RawMessage{}
	for _, r := range rows {
		m[r.Key] = r.Value
	}
	if _, problems := economy.Parse(m); len(problems) != 0 {
		t.Fatalf("seeded economy_config does not parse cleanly: %v", problems)
	}
}

func TestCrystalPackViaInPay(t *testing.T) {
	a := newApp(t, "paypack")
	b := a.browser("Pay/1")
	b.must(401, "POST", "/crystals/checkout", map[string]any{"pack": "c100"})
	b.login(501)

	plans := b.must(200, "GET", "/plans", nil)
	if plans["payments_enabled"] != true || plans["early_hours"].(float64) != 12 || len(plans["crystal_packs"].([]any)) != 4 || len(plans["subscriptions"].([]any)) != 8 {
		t.Fatalf("plans: %v", plans)
	}
	b.must(400, "POST", "/crystals/checkout", map[string]any{"pack": "c7"})

	p := b.must(201, "POST", "/crystals/checkout", map[string]any{"pack": "c100", "return_to": "http://ru.localhost:3000"})
	if p["status"] != "pending" || p["amount_som"].(float64) != 10000 || !strings.HasPrefix(p["pay_url"].(string), "https://pay.example/") {
		t.Fatalf("checkout: %v", p)
	}
	id := strconv.FormatInt(num(p, "id"), 10)
	order := strings.TrimPrefix(p["pay_url"].(string), "https://pay.example/")
	if got := a.inpay.returns[order]; got != "http://ru.localhost:3000/payment/"+id {
		t.Fatalf("return url %q", got)
	}

	// Somebody else cannot read it.
	other := a.browser("Pay/2")
	other.login(502)
	other.must(404, "GET", "/payments/"+id, nil)

	// A forged webhook does not credit: InPay still says pending.
	forged := []byte(`{"order_id":"` + order + `","status":"paid","is_paid":true}`)
	if code, w := b.raw("POST", "/payments/inpay/webhook", forged, map[string]string{"X-InPAY-Signature": "00"}); code != 401 {
		t.Fatalf("bad signature: %d %v", code, w)
	}
	if code, w := b.raw("POST", "/payments/inpay/webhook", forged, map[string]string{"X-InPAY-Signature": sign(forged)}); code != 200 || w["status"] != "pending" {
		t.Fatalf("forged webhook: %d %v", code, w)
	}
	if num(b.wallet(), "crystals") != 0 {
		t.Fatal("credited on a forged webhook")
	}

	// Paid at InPay: the webhook credits once.
	a.inpay.set(order, "paid")
	body := []byte(`{"data":{"cardsystem_order_id":"` + order + `"}}`)
	for range 2 {
		if code, w := b.raw("POST", "/payments/inpay/webhook", body, nil); code != 200 || w["status"] != "paid" {
			t.Fatalf("webhook: %d %v", code, w)
		}
	}
	if c := num(b.wallet(), "crystals"); c != 100 {
		t.Fatalf("crystals after paid = %d", c)
	}
	if got := b.must(200, "GET", "/payments/"+id, nil); got["status"] != "paid" || got["pay_url"] != nil {
		t.Fatalf("payment after paid: %v", got)
	}
	l := b.must(200, "GET", "/me/ledger", nil)["items"].([]any)
	if top := l[0].(map[string]any); top["reason"] != "crystal_pack" || top["currency"] != "crystal" || num(top, "delta") != 100 {
		t.Fatalf("ledger: %v", l)
	}
	b.must(404, "POST", "/payments/inpay/webhook", map[string]any{"order_id": "nope"})
}

func TestPollAndSweep(t *testing.T) {
	a := newApp(t, "paysweep")
	b := a.browser("Sweep/1")
	b.login(511)
	p1 := b.must(201, "POST", "/subscribe", map[string]any{"tier": "vip", "months": 3, "pay": "inpay"})["payment"].(map[string]any)
	p2 := b.must(201, "POST", "/crystals/checkout", map[string]any{"pack": "c30"})
	p3 := b.must(201, "POST", "/crystals/checkout", map[string]any{"pack": "c520"})
	if p1["amount_som"].(float64) != 105000 || p1["tier"] != "vip" || p1["months"].(float64) != 3 {
		t.Fatalf("vip checkout: %v", p1)
	}
	order := func(p map[string]any) string {
		return strings.TrimPrefix(p["pay_url"].(string), "https://pay.example/")
	}

	// The status poll settles a paid order without any webhook.
	a.inpay.set(order(p1), "paid")
	if got := b.must(200, "GET", "/payments/"+strconv.FormatInt(num(p1, "id"), 10), nil); got["status"] != "paid" {
		t.Fatalf("poll: %v", got)
	}
	me := b.must(200, "GET", "/me", nil)
	if me["tier"] != "vip" || me["energy"].(map[string]any)["unlimited"] != true {
		t.Fatalf("/me after vip: %v", me)
	}
	// The first VIP month's bonus came with it.
	if c := num(me["wallet"].(map[string]any), "crystals"); c != int64(a.cfg.VIPMonthlyCrystals) {
		t.Fatalf("vip bonus crystals = %d", c)
	}

	// The sweep settles the rest: one canceled, one still pending then expired.
	a.inpay.set(order(p2), "cancelled")
	if err := a.pay.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	status := func(p map[string]any) string {
		var s string
		_ = a.pool.QueryRow(context.Background(), `SELECT status FROM payments WHERE id = $1`, num(p, "id")).Scan(&s)
		return s
	}
	if status(p2) != "canceled" || status(p3) != "pending" {
		t.Fatalf("after sweep: %s %s", status(p2), status(p3))
	}
	a.clock.Advance(time.Duration(a.cfg.PendingHours)*time.Hour + time.Minute)
	if err := a.pay.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if status(p3) != "expired" {
		t.Fatalf("stale order: %s", status(p3))
	}
	// Paying after expiry changes nothing.
	a.inpay.set(order(p3), "paid")
	if err := a.pay.Check(context.Background(), num(p3, "id")); err != nil || status(p3) != "expired" {
		t.Fatalf("expired then paid: %v %s", err, status(p3))
	}
}

func near(t *testing.T, label string, got time.Time, want time.Time) {
	t.Helper()
	if d := got.Sub(want); math.Abs(d.Seconds()) > 2 {
		t.Fatalf("%s = %v, want %v (off by %v)", label, got, want, d)
	}
}

func parseTime(t *testing.T, v any) time.Time {
	t.Helper()
	s, _ := v.(string)
	tm, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatalf("time %v: %v", v, err)
	}
	return tm
}

func TestSubscriptionsWithCrystals(t *testing.T) {
	a := newApp(t, "paysubs")
	b := a.browser("Subs/1")
	uid := b.login(521)
	day := 24 * time.Hour
	month := time.Duration(a.cfg.MonthDays) * day
	start := a.clock.Now()

	b.must(402, "POST", "/subscribe", map[string]any{"tier": "premium", "months": 1, "pay": "crystal"})
	b.must(400, "POST", "/subscribe", map[string]any{"tier": "gold", "months": 1, "pay": "crystal"})
	b.must(400, "POST", "/subscribe", map[string]any{"tier": "premium", "months": 2, "pay": "crystal"})
	a.grant(uid, economy.Crystals, 1000)

	// Premium: free episodes, early still needs crystals, VIP titles closed.
	res := b.must(200, "POST", "/subscribe", map[string]any{"tier": "premium", "months": 1, "pay": "crystal"})
	if num(res["balances"].(map[string]any), "crystals") != 810 {
		t.Fatalf("premium: %v", res)
	}
	ep1, early, vipEp := a.episodeID("sky-guild-academy", 1), a.episodeID("neon-ronin", 5), a.episodeID("crystal-crown", 1)
	if acc := b.must(200, "GET", ep(ep1)+"/access", nil); acc["state"] != "locked" || acc["cost"].(float64) != 0 {
		t.Fatalf("premium access: %v", acc)
	}
	if u := b.must(200, "POST", ep(ep1)+"/unlock", nil); u["via"] != "subscription" || u["spent"].(float64) != 0 {
		t.Fatalf("premium unlock: %v", u)
	}
	acc := b.must(200, "GET", ep(early)+"/access", nil)
	if acc["state"] != "early" || acc["crystals"].(float64) != float64(a.cfg.EarlyUnlockCrystals) {
		t.Fatalf("premium early access: %v", acc)
	}
	if _, out := b.do("POST", ep(early)+"/unlock", nil); errCode(out) != "early_access" {
		t.Fatalf("early without pay: %v", out)
	}
	u := b.must(200, "POST", ep(early)+"/unlock", map[string]any{"pay": "crystal"})
	if u["via"] != "crystal" || num(u, "crystals") != 795 {
		t.Fatalf("early with crystals: %v", u)
	}
	if acc := b.must(200, "GET", ep(early)+"/access", nil); acc["state"] != "open" {
		t.Fatalf("early after paying: %v", acc)
	}
	b.must(403, "POST", ep(vipEp)+"/unlock", nil)
	b.must(409, "POST", "/energy/refill", map[string]any{"kind": "crystal"})
	b.must(409, "POST", "/sponsor/start", nil)

	// Upgrade after 10 days: 20 Premium days become 20 x 19/39 VIP days.
	a.clock.Advance(10 * day)
	res = b.must(200, "POST", "/subscribe", map[string]any{"tier": "vip", "months": 1, "pay": "crystal"})
	ap := res["applied"].(map[string]any)
	wantConv := time.Duration(float64(20*day) * 19000 / 39000)
	if got := time.Duration(num(ap, "converted_seconds")) * time.Second; (got - wantConv).Abs() > time.Second {
		t.Fatalf("converted %v, want %v", got, wantConv)
	}
	st := ap["status"].(map[string]any)
	if st["tier"] != "vip" || st["premium_until"] != nil {
		t.Fatalf("after upgrade: %v", st)
	}
	vipEnd := start.Add(10*day + month + wantConv)
	near(t, "vip_until", parseTime(t, st["vip_until"]), vipEnd)
	if c := num(res["balances"].(map[string]any), "crystals"); c != 795-390+int64(a.cfg.VIPMonthlyCrystals) {
		t.Fatalf("crystals after vip = %d", c)
	}
	b.must(200, "POST", ep(vipEp)+"/unlock", nil)
	if u := b.must(200, "POST", ep(a.episodeID("neon-ronin", 4))+"/unlock", nil); u["via"] != "subscription" {
		t.Fatalf("vip unlock: %v", u)
	}

	// Premium bought during VIP waits for VIP to end.
	st = b.must(200, "POST", "/subscribe", map[string]any{"tier": "premium", "months": 1, "pay": "crystal"})["applied"].(map[string]any)["status"].(map[string]any)
	near(t, "queued premium_until", parseTime(t, st["premium_until"]), vipEnd.Add(month))
	if st["tier"] != "vip" {
		t.Fatalf("still vip: %v", st)
	}

	// Monthly VIP bonus: due 30 days after the VIP start, paid once.
	crystals := func() int64 { return num(b.wallet(), "crystals") }
	before := crystals()
	a.clock.Advance(month - time.Minute)
	if err := a.pay.GrantVIPBonuses(context.Background()); err != nil || crystals() != before {
		t.Fatalf("bonus before due: %v %d", err, crystals())
	}
	a.clock.Advance(2 * time.Minute)
	for range 2 {
		if err := a.pay.GrantVIPBonuses(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if crystals() != before+int64(a.cfg.VIPMonthlyCrystals) {
		t.Fatalf("bonus once: %d -> %d", before, crystals())
	}

	// After VIP ends the queued Premium runs, without more VIP bonuses.
	a.clock.Advance(vipEnd.Sub(a.clock.Now()) + time.Minute)
	if err := a.pay.GrantVIPBonuses(context.Background()); err != nil {
		t.Fatal(err)
	}
	me := b.must(200, "GET", "/me", nil)
	if me["tier"] != "premium" || num(me["wallet"].(map[string]any), "crystals") != before+int64(a.cfg.VIPMonthlyCrystals) {
		t.Fatalf("after vip: %v", me)
	}
	b.must(403, "POST", ep(a.episodeID("crystal-crown", 2))+"/unlock", nil)
}

func TestRefills(t *testing.T) {
	a := newApp(t, "payrefill")
	b := a.browser("Refill/1")
	uid := b.login(531)
	energy := func(m map[string]any) int { return int(m["energy"].(map[string]any)["current"].(float64)) }

	if _, out := b.do("POST", "/energy/refill", map[string]any{"kind": "crystal_full"}); errCode(out) != "energy_full" {
		t.Fatalf("full bar: %v", out)
	}
	b.must(402, "POST", "/energy/refill", map[string]any{"kind": "neon"})
	b.must(400, "POST", "/energy/refill", map[string]any{"kind": "gold"})
	a.grant(uid, economy.Neon, 1000)
	a.grant(uid, economy.Crystals, 100)

	// Spend energy below one episode, unlocking episodes nobody opened yet.
	var eps []int64
	for n := 1; n <= 6; n++ {
		eps = append(eps, a.episodeID("sky-guild-academy", n))
	}
	for n := 1; n <= 4; n++ {
		eps = append(eps, a.episodeID("neon-ronin", n))
	}
	spendDown := func() int {
		for {
			e := energy(b.must(200, "GET", "/me", nil))
			if e < a.cfg.EpisodeCost {
				return e
			}
			b.must(200, "POST", ep(eps[0])+"/unlock", nil)
			eps = eps[1:]
		}
	}

	low := spendDown()
	for i := 1; i <= a.cfg.NeonRefill.Daily; i++ {
		r := b.must(200, "POST", "/energy/refill", map[string]any{"kind": "neon"})
		if energy(r) != low+i*a.cfg.NeonRefill.Amount || num(r["balances"].(map[string]any), "neon") != 1000-int64(i*a.cfg.NeonRefill.Price) {
			t.Fatalf("neon refill %d: %v", i, r)
		}
	}
	if w := b.wallet(); num(w, "neon_refill_left") != 0 {
		t.Fatalf("wallet: %v", w)
	}
	b.must(429, "POST", "/energy/refill", map[string]any{"kind": "neon"})

	spendDown()
	r := b.must(200, "POST", "/energy/refill", map[string]any{"kind": "crystal_full"})
	if energy(r) != a.cfg.MaxUser || num(r["balances"].(map[string]any), "crystals") != 100-int64(a.cfg.CrystalRefill.FullPrice) {
		t.Fatalf("crystal_full: %v", r)
	}
	r = b.must(200, "POST", "/energy/refill", map[string]any{"kind": "crystal"})
	if energy(r) != a.cfg.MaxUser+a.cfg.CrystalRefill.Amount {
		t.Fatalf("crystal: %v", r)
	}

	// Each refill is in the ledger next to what paid for it.
	l := b.must(200, "GET", "/me/ledger?limit=4", nil)["items"].([]any)
	if len(l) != 4 || l[0].(map[string]any)["reason"] != "refill_crystal" || l[0].(map[string]any)["currency"] != "energy" ||
		l[1].(map[string]any)["currency"] != "crystal" {
		t.Fatalf("ledger: %v", l)
	}
	next := b.must(200, "GET", "/me/ledger?limit=4&before="+strconv.FormatInt(num(l[3].(map[string]any), "id"), 10), nil)["items"].([]any)
	if len(next) != 4 || num(next[0].(map[string]any), "id") >= num(l[3].(map[string]any), "id") {
		t.Fatalf("ledger page 2: %v", next)
	}
}

func TestSponsorClips(t *testing.T) {
	a := newApp(t, "paysponsor")
	g := a.browser("Sponsor/1")
	if _, out := g.do("POST", ep(a.episodeID("neon-ronin", 5))+"/unlock", map[string]any{"pay": "crystal"}); errCode(out) != "login_required" {
		t.Fatalf("guest crystal unlock: %v", out)
	}
	// A guest at a full bar (3) may still earn up to the overflow cap.
	s := g.must(200, "POST", "/sponsor/start", nil)
	token := s["token"].(string)
	if s["reward"].(float64) != float64(a.cfg.Sponsor.Reward) || s["watch_seconds"].(float64) != 20 || s["left_today"].(float64) != 2 {
		t.Fatalf("start: %v", s)
	}
	if clip := s["clip"].(map[string]any); clip["title"] != "Neon Cola" || clip["has_link"] != true {
		t.Fatalf("clip: %v", clip)
	}
	if _, out := g.do("POST", "/sponsor/finish", map[string]any{"token": token}); errCode(out) != "too_early" {
		t.Fatalf("finish early: %v", out)
	}
	other := a.browser("Sponsor/2")
	other.must(200, "POST", "/guest", nil)
	a.clock.Advance(20 * time.Second)
	other.must(404, "POST", "/sponsor/finish", map[string]any{"token": token})

	f := g.must(200, "POST", "/sponsor/finish", map[string]any{"token": token})
	if f["added"].(float64) != 3 || int(f["energy"].(map[string]any)["current"].(float64)) != a.cfg.MaxGuest+3 || f["left_today"].(float64) != 1 {
		t.Fatalf("finish: %v", f)
	}
	g.must(409, "POST", "/sponsor/finish", map[string]any{"token": token})
	if l := g.must(200, "POST", "/sponsor/click", map[string]any{"token": token}); l["link_url"] != "https://example.com/neon-cola" {
		t.Fatalf("click: %v", l)
	}

	// The bar is at the overflow cap now (2 x 3): no more clips until it drops.
	if _, out := g.do("POST", "/sponsor/start", nil); errCode(out) != "energy_full" {
		t.Fatalf("at overflow cap: %v", out)
	}
	g.must(200, "POST", ep(a.episodeID("sky-guild-academy", 1))+"/unlock", nil)
	s = g.must(200, "POST", "/sponsor/start", nil)
	a.clock.Advance(20 * time.Second)
	g.must(200, "POST", "/sponsor/finish", map[string]any{"token": s["token"]})
	if _, out := g.do("POST", "/sponsor/start", nil); errCode(out) != "sponsor_limit" {
		t.Fatalf("daily limit: %v", out)
	}

	// A token expires after an hour.
	s = other.must(200, "POST", "/sponsor/start", nil)
	a.clock.Advance(2 * time.Hour)
	other.must(404, "POST", "/sponsor/finish", map[string]any{"token": s["token"]})
}
