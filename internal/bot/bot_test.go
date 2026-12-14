package bot_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/db"
	"github.com/MikioNatsu/tensei_v2/internal/api"
	"github.com/MikioNatsu/tensei_v2/internal/bot"
	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/identity"
	"github.com/MikioNatsu/tensei_v2/internal/payments"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db/dbtest"
	"github.com/MikioNatsu/tensei_v2/internal/platform/ratelimit"
	"github.com/MikioNatsu/tensei_v2/internal/platform/telegram"
	"github.com/MikioNatsu/tensei_v2/internal/platform/telegram/telegramtest"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/playback"
	"github.com/MikioNatsu/tensei_v2/internal/progress"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Set(t time.Time)     { c.mu.Lock(); c.t = t; c.mu.Unlock() }
func (c *clock) Add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

// fakeInPay hands out invoices without a network.
type fakeInPay struct{}

func (fakeInPay) Name() string { return "inpay" }
func (fakeInPay) CreateInvoice(_ context.Context, _ int64, orderID, _ string) (payments.Invoice, error) {
	return payments.Invoice{ExtID: "x-" + orderID, PayURL: "https://pay.example/" + orderID}, nil
}
func (fakeInPay) OrderStatus(context.Context, string) (string, map[string]any, error) {
	return "pending", map[string]any{}, nil
}

type app struct {
	t        *testing.T
	ctx      context.Context
	pool     *pgxpool.Pool
	q        *store.Queries
	clock    *clock
	settings *economy.Settings
	tg       *telegramtest.Server
	bot      *bot.Bot
	notifier *bot.Notifier
	ident    *identity.Service
	srv      *httptest.Server
}

func newApp(t *testing.T, payOn bool) *app {
	t.Helper()
	pool := dbtest.Fresh(t, "bot")
	ctx := context.Background()
	if _, err := pool.Exec(ctx, db.DevSeed); err != nil {
		t.Fatal(err)
	}
	clk := &clock{t: time.Now()}
	settings := economy.NewSettings(store.New(pool), quiet, time.Hour)
	game := progress.NewService(progress.Options{Pool: pool, Settings: settings, Log: quiet, Now: clk.Now})
	authm := auth.NewManager("test-secret-test-secret-test-secret", "test-bot-token")
	ident := identity.NewService(identity.Options{
		Pool: pool, Auth: authm, Settings: settings, IPHashSalt: "salt", Log: quiet, Now: clk.Now,
		OnSignup: game.OnSignup, Game: game.Summary, BotUsername: "tensei_test_bot",
	})
	play := playback.NewService(playback.Options{Pool: pool, Settings: settings, Log: quiet, Now: clk.Now, OnComplete: game.EpisodeCompleted})
	var provider payments.Provider
	if payOn {
		provider = fakeInPay{}
	}
	pay := payments.NewService(payments.Options{Pool: pool, Settings: settings, Provider: provider, Log: quiet, Now: clk.Now})
	tg := telegramtest.New(t)
	client := telegram.New("test-bot-token", tg.URL)
	b := bot.New(bot.Options{
		Pool: pool, Settings: settings, TG: client, Identity: ident, Play: play, Game: game, Pay: pay,
		SiteURL: "https://tensei.test", Username: "tensei_test_bot", Log: quiet, Now: clk.Now,
	})
	n := bot.NewNotifier(bot.NotifierOptions{
		Pool: pool, Settings: settings, TG: client, SiteURL: "https://tensei.test", Log: quiet, Now: clk.Now,
		Sleep: func(time.Duration) {},
	})
	h := api.NewRouter(api.Deps{
		Log: quiet, Auth: authm, Limiter: ratelimit.New(0, nil),
		Modules: []api.Module{identity.NewHandlers(ident, auth.CookiesFor("http://localhost:3000"))},
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &app{t: t, ctx: ctx, pool: pool, q: store.New(pool), clock: clk, settings: settings, tg: tg,
		bot: b, notifier: n, ident: ident, srv: srv}
}

func (a *app) exec(sql string, args ...any) {
	a.t.Helper()
	if _, err := a.pool.Exec(a.ctx, sql, args...); err != nil {
		a.t.Fatal(err)
	}
	a.settings.Invalidate()
}

func (a *app) num(sql string, args ...any) int64 {
	a.t.Helper()
	var n int64
	if err := a.pool.QueryRow(a.ctx, sql, args...).Scan(&n); err != nil {
		a.t.Fatal(err)
	}
	return n
}

func (a *app) str(sql string, args ...any) string {
	a.t.Helper()
	var s string
	if err := a.pool.QueryRow(a.ctx, sql, args...).Scan(&s); err != nil {
		a.t.Fatal(err)
	}
	return s
}

func person(id int64, lang string) telegram.User {
	return telegram.User{ID: id, FirstName: "Aki" + strconv.FormatInt(id%100, 10), Username: "aki" + strconv.FormatInt(id, 10), LanguageCode: lang}
}

// say sends a private text message from u.
func (a *app) say(u telegram.User, text string) {
	a.bot.Handle(a.ctx, telegram.Update{Message: &telegram.Message{
		MessageID: 1, From: &u, Chat: telegram.Chat{ID: u.ID, Type: "private"}, Text: text,
	}})
}

// press presses a button with data on message 7 of u's chat.
func (a *app) press(u telegram.User, data string) {
	a.bot.Handle(a.ctx, telegram.Update{CallbackQuery: &telegram.CallbackQuery{
		ID: "cb-" + data, From: u, Data: data,
		Message: &telegram.Message{MessageID: 7, Chat: telegram.Chat{ID: u.ID, Type: "private"}},
	}})
}

// last returns the latest message the bot sent or edited in.
func (a *app) last() telegramtest.Call {
	a.t.Helper()
	var out telegramtest.Call
	for _, c := range a.tg.Calls("") {
		switch c.Method {
		case "sendMessage", "editMessageText", "sendVideo":
			out = c
		}
	}
	if out.Method == "" {
		a.t.Fatal("the bot sent nothing")
	}
	return out
}

// notice is the text of the latest callback answer.
func (a *app) notice() string {
	a.t.Helper()
	c, ok := a.tg.Last("answerCallbackQuery")
	if !ok {
		a.t.Fatal("no callback answer")
	}
	return c.Str("text")
}

func text(c telegramtest.Call) string {
	if c.Method == "sendVideo" {
		return c.Str("caption")
	}
	return c.Str("text")
}

// button finds the button whose text contains label and returns its target.
func button(t *testing.T, c telegramtest.Call, label string) string {
	t.Helper()
	for _, b := range c.Buttons() {
		txt, target, _ := strings.Cut(b, "|")
		if strings.Contains(txt, label) {
			return target
		}
	}
	t.Fatalf("no %q button in %v", label, c.Buttons())
	return ""
}

func (a *app) userID(tg int64) int64 {
	return a.num(`SELECT id FROM users WHERE tg_id = $1`, tg)
}

func (a *app) episodeID(slug string, number int) int64 {
	return a.num(`SELECT e.id FROM episodes e JOIN anime x ON x.id = e.anime_id
		WHERE x.slug = $1 AND e.number = $2 ORDER BY e.fandub_id NULLS FIRST LIMIT 1`, slug, number)
}

func TestStartRegistersInTheUsersLanguage(t *testing.T) {
	a := newApp(t, false)
	ru := person(500100, "ru")
	a.say(ru, "/start")
	msg := a.last()
	if !strings.Contains(text(msg), "Привет, Aki0") {
		t.Fatalf("welcome = %q", text(msg))
	}
	if a.str(`SELECT lang FROM users WHERE tg_id = $1`, ru.ID) != "ru" {
		t.Fatal("language not taken from Telegram")
	}
	if a.num(`SELECT count(*) FROM users WHERE tg_id = $1 AND bot_started_at IS NOT NULL`, ru.ID) != 1 {
		t.Fatal("bot start not recorded")
	}
	// The wallet starts full plus the signup bonus, as on the website.
	if got := a.num(`SELECT energy FROM wallets WHERE user_id = $1`, a.userID(ru.ID)); got != 11 {
		t.Fatalf("energy = %d, want 8 + 3", got)
	}

	uz := person(500101, "en")
	a.say(uz, "/start")
	if !strings.Contains(text(a.last()), "Salom") {
		t.Fatalf("default language is Uzbek, got %q", text(a.last()))
	}
	// /lang switches.
	a.press(uz, "lang:ru")
	if a.str(`SELECT lang FROM users WHERE tg_id = $1`, uz.ID) != "ru" || !strings.Contains(text(a.last()), "русский") {
		t.Fatal("lang:ru did not switch")
	}
}

func TestStartWithReferralLinksTheInviter(t *testing.T) {
	a := newApp(t, false)
	inviter := person(500200, "uz")
	a.say(inviter, "/start")
	a.exec(`UPDATE users SET ref_code = 'abcd2345' WHERE tg_id = $1`, inviter.ID)

	friend := person(7_900_000_001, "uz")
	a.say(friend, "/start ref_abcd2345")
	if got := a.num(`SELECT count(*) FROM referrals WHERE friend_id = $1 AND inviter_id = $2`,
		a.userID(friend.ID), a.userID(inviter.ID)); got != 1 {
		t.Fatalf("referral rows = %d", got)
	}
}

func TestBannedUserIsTurnedAway(t *testing.T) {
	a := newApp(t, false)
	u := person(500300, "uz")
	a.say(u, "/start")
	a.exec(`UPDATE users SET banned_at = now() WHERE tg_id = $1`, u.ID)
	a.say(u, "/me")
	if !strings.Contains(text(a.last()), "bloklangan") {
		t.Fatalf("banned user got %q", text(a.last()))
	}
}

// webClient is a browser with a cookie jar.
func (a *app) webClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func (a *app) web(c *http.Client, method, path string) (int, map[string]any) {
	a.t.Helper()
	req, _ := http.NewRequest(method, a.srv.URL+"/api/v1"+path, strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 Chrome/131.0 Mobile Safari/537.36")
	res, err := c.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestWebsiteLoginThroughTheBot(t *testing.T) {
	a := newApp(t, false)
	browser := a.webClient()

	code, started := a.web(browser, "POST", "/auth/bot")
	if code != 200 {
		t.Fatalf("start login: %d %v", code, started)
	}
	link, _ := started["url"].(string)
	payload, ok := strings.CutPrefix(link, "https://t.me/tensei_test_bot?start=")
	if !ok || !strings.HasPrefix(payload, identity.BotLoginPrefix) || len(payload) > 64 {
		t.Fatalf("login link = %q", link)
	}
	if code, st := a.web(browser, "GET", "/auth/bot"); code != 200 || st["status"] != "pending" {
		t.Fatalf("poll before confirming: %d %v", code, st)
	}

	u := person(500400, "uz")
	a.say(u, "/start "+payload)
	ask := a.last()
	if !strings.Contains(text(ask), "Chrome, Android") {
		t.Fatalf("the bot should name the browser: %q", text(ask))
	}
	a.press(u, button(t, ask, "Ha"))
	if !strings.Contains(text(a.last()), "Brauzerga qayting") {
		t.Fatalf("after confirm: %q", text(a.last()))
	}

	code, st := a.web(browser, "GET", "/auth/bot")
	if code != 200 || st["status"] != "approved" {
		t.Fatalf("poll after confirming: %d %v", code, st)
	}
	user, _ := st["user"].(map[string]any)
	if user["id"] != float64(a.userID(u.ID)) {
		t.Fatalf("signed in as %v", user)
	}
	// The browser now holds a session.
	if code, me := a.web(browser, "GET", "/me"); code != 200 || me["guest"] == true {
		t.Fatalf("/me after bot login: %d %v", code, me)
	}
	// The login is taken once: the cookie is gone and the request is used.
	if code, _ := a.web(browser, "GET", "/auth/bot"); code != 404 {
		t.Fatalf("second poll = %d, want 404", code)
	}
	// Pressing the old button again changes nothing.
	a.press(u, button(t, ask, "Ha"))
	if !strings.Contains(text(a.last()), "eskirgan") {
		t.Fatalf("reused confirm: %q", text(a.last()))
	}
}

func TestWebsiteLoginDeniedAndExpired(t *testing.T) {
	a := newApp(t, false)
	u := person(500500, "uz")

	start, err := a.ident.StartBotLogin(a.ctx, "tensei_test_bot", "Mozilla/5.0 (iPhone) Version/17.0 Mobile Safari/604.1", "")
	if err != nil {
		t.Fatal(err)
	}
	a.say(u, "/start "+strings.TrimPrefix(start.URL, "https://t.me/tensei_test_bot?start="))
	a.press(u, button(t, a.last(), "Yoʻq"))
	poll, err := a.ident.PollBotLogin(a.ctx, start.Secret, "")
	if err != nil || poll.Status != "denied" {
		t.Fatalf("denied login polls as %v %v", poll.Status, err)
	}

	start, err = a.ident.StartBotLogin(a.ctx, "tensei_test_bot", "", "")
	if err != nil {
		t.Fatal(err)
	}
	a.clock.Add(time.Duration(a.settings.Get(a.ctx).BotLoginMinutes+1) * time.Minute)
	a.say(u, "/start "+strings.TrimPrefix(start.URL, "https://t.me/tensei_test_bot?start="))
	if !strings.Contains(text(a.last()), "eskirgan") {
		t.Fatalf("expired link: %q", text(a.last()))
	}
	if poll, _ := a.ident.PollBotLogin(a.ctx, start.Secret, ""); poll.Status != "expired" {
		t.Fatalf("expired login polls as %q", poll.Status)
	}
	a.say(u, "/start login_not-a-real-code")
	if !strings.Contains(text(a.last()), "eskirgan") {
		t.Fatalf("unknown code: %q", text(a.last()))
	}
}

func TestSearchAnimeCardAndPaging(t *testing.T) {
	a := newApp(t, false)
	u := person(500600, "uz")
	a.say(u, "/start")

	a.say(u, "ronin")
	found := a.last()
	target := button(t, found, "Neon Ronin")
	if !strings.HasPrefix(target, "a:") {
		t.Fatalf("search result target = %q", target)
	}
	a.say(u, "zzzzqqqq")
	if !strings.Contains(text(a.last()), "topilmadi") {
		t.Fatalf("no results: %q", text(a.last()))
	}

	a.press(u, target)
	card := a.last()
	if card.Method != "editMessageText" || !strings.Contains(text(card), "Neon Ronin") {
		t.Fatalf("anime card: %s %q", card.Method, text(card))
	}
	// One button per episode number, though episode 1 has two dubs.
	n := 0
	for _, b := range card.Buttons() {
		if strings.Contains(b, "|e:") {
			n++
		}
	}
	if n != 5 {
		t.Fatalf("episode buttons = %d, want 5: %v", n, card.Buttons())
	}
	if site := button(t, card, "Saytda"); site != "https://tensei.test/anime/neon-ronin" {
		t.Fatalf("site link = %q", site)
	}

	// 40 episodes page into two screens.
	animeID := a.num(`SELECT id FROM anime WHERE slug = 'sky-guild-academy'`)
	a.exec(`INSERT INTO episodes (anime_id, number, title, hls_url, duration_seconds, status, released_at)
		SELECT $1, n, '', 'x', 600, 'published', now() - interval '30 days' FROM generate_series(7, 40) n`, animeID)
	a.press(u, "a:"+strconv.FormatInt(animeID, 10))
	page1 := a.last()
	a.press(u, button(t, page1, "▶"))
	page2 := a.last()
	if !strings.Contains(strings.Join(page2.Buttons(), ","), "40|e:") || strings.Contains(strings.Join(page2.Buttons(), ","), ",1|e:") {
		t.Fatalf("second page: %v", page2.Buttons())
	}
}

func TestWatchInTheBot(t *testing.T) {
	a := newApp(t, false)
	u := person(500700, "uz")
	a.say(u, "/start")
	uid := a.userID(u.ID)
	ep := a.episodeID("sky-guild-academy", 2)
	a.exec(`UPDATE episodes SET tg_file_id = 'FILE-sky-2' WHERE id = $1`, ep)

	a.press(u, "e:"+strconv.FormatInt(ep, 10))
	card := a.last()
	if !strings.Contains(text(card), "3⚡") {
		t.Fatalf("episode card: %q", text(card))
	}
	a.press(u, button(t, card, "Ochish"))
	video := a.last()
	if video.Method != "sendVideo" || video.Str("video") != "FILE-sky-2" || video.Params["protect_content"] != true {
		t.Fatalf("video message: %s %v", video.Method, video.Params)
	}
	if !strings.Contains(a.notice(), "−3⚡") {
		t.Fatalf("notice = %q", a.notice())
	}
	if got := a.num(`SELECT energy FROM wallets WHERE user_id = $1`, uid); got != 8 {
		t.Fatalf("energy after unlock = %d, want 11 - 3", got)
	}
	if a.num(`SELECT count(*) FROM watch_progress WHERE user_id = $1 AND episode_id = $2`, uid, ep) != 1 {
		t.Fatal("watching in the bot should count as started")
	}
	// The next episode is one tap away.
	if !strings.HasPrefix(button(t, video, "Keyingi"), "e:") {
		t.Fatal("no next episode button")
	}

	// Watching again inside the window is free.
	a.press(u, "w:"+strconv.FormatInt(ep, 10))
	if got := a.num(`SELECT energy FROM wallets WHERE user_id = $1`, uid); got != 8 {
		t.Fatalf("second watch spent energy: %d", got)
	}
	if a.notice() != "" {
		t.Fatalf("second watch notice = %q", a.notice())
	}

	// An episode not uploaded to the bot opens and links to the site.
	ep3 := a.episodeID("sky-guild-academy", 3)
	a.press(u, "w:"+strconv.FormatInt(ep3, 10))
	msg := a.last()
	if msg.Method != "sendMessage" || button(t, msg, "Saytda") != "https://tensei.test/anime/sky-guild-academy/3" {
		t.Fatalf("no-video fallback: %s %v", msg.Method, msg.Buttons())
	}

	// Out of energy: an alert, nothing sent.
	a.exec(`UPDATE wallets SET energy = 1, energy_at = $2 WHERE user_id = $1`, uid, a.clock.Now())
	a.tg.Reset()
	a.press(u, "w:"+strconv.FormatInt(a.episodeID("sky-guild-academy", 4), 10))
	if !strings.Contains(a.notice(), "Energiya yetmaydi: 1/3") {
		t.Fatalf("no-energy notice = %q", a.notice())
	}
	if len(a.tg.Calls("sendVideo"))+len(a.tg.Calls("sendMessage")) != 0 {
		t.Fatal("nothing should be sent without energy")
	}
}

func TestEarlyAndVIPEpisodes(t *testing.T) {
	a := newApp(t, false)
	u := person(500800, "uz")
	a.say(u, "/start")
	uid := a.userID(u.ID)
	cfg := a.settings.Get(a.ctx)

	early := a.episodeID("neon-ronin", 5)
	a.press(u, "e:"+strconv.FormatInt(early, 10))
	card := a.last()
	target := button(t, card, "Erta ochish")
	if target != "wc:"+strconv.FormatInt(early, 10) {
		t.Fatalf("early button = %q", target)
	}
	a.press(u, target)
	if !strings.Contains(a.notice(), "Kristallar yetmaydi") {
		t.Fatalf("no crystals notice = %q", a.notice())
	}
	a.exec(`UPDATE wallets SET crystals = $2 WHERE user_id = $1`, uid, cfg.EarlyUnlockCrystals+5)
	a.press(u, target)
	if got := a.num(`SELECT crystals FROM wallets WHERE user_id = $1`, uid); got != 5 {
		t.Fatalf("crystals after early unlock = %d", got)
	}
	if !strings.Contains(a.notice(), "💎") {
		t.Fatalf("early notice = %q", a.notice())
	}

	vip := a.episodeID("crystal-crown", 1)
	a.press(u, "e:"+strconv.FormatInt(vip, 10))
	if !strings.Contains(text(a.last()), "faqat VIP") {
		t.Fatalf("vip card: %q", text(a.last()))
	}
	a.press(u, "w:"+strconv.FormatInt(vip, 10))
	if !strings.Contains(a.notice(), "faqat VIP") {
		t.Fatalf("vip watch notice = %q", a.notice())
	}
}

func TestProfileDailyRewardAndSettings(t *testing.T) {
	a := newApp(t, false)
	u := person(500900, "uz")
	a.say(u, "/start")
	uid := a.userID(u.ID)

	a.say(u, "/me")
	card := a.last()
	if !strings.Contains(text(card), "⚡ 11/8") && !strings.Contains(text(card), "11/8") {
		t.Fatalf("profile: %q", text(card))
	}
	a.press(u, button(t, card, "Kunlik"))
	if !strings.Contains(a.notice(), "1-kun") {
		t.Fatalf("daily notice = %q", a.notice())
	}
	a.press(u, "day")
	if !strings.Contains(a.notice(), "allaqachon") {
		t.Fatalf("second daily notice = %q", a.notice())
	}
	if a.num(`SELECT run FROM streaks WHERE user_id = $1`, uid) != 1 {
		t.Fatal("streak not claimed")
	}

	// Notification toggles: quests is off by default, energy on.
	a.press(u, "n")
	menu := a.last()
	if !strings.HasPrefix(button(t, menu, "topshiriqlar"), "n:quests") || !strings.Contains(strings.Join(menu.Buttons(), ","), "✅ Energiya") {
		t.Fatalf("notify menu: %v", menu.Buttons())
	}
	a.press(u, "n:quests")
	a.press(u, "n:energy")
	if a.str(`SELECT notify::text FROM users WHERE id = $1`, uid) != `{"energy": false, "quests": true}` {
		t.Fatalf("notify = %s", a.str(`SELECT notify::text FROM users WHERE id = $1`, uid))
	}
	a.press(u, "n:bogus")
	if a.str(`SELECT notify::text FROM users WHERE id = $1`, uid) != `{"energy": false, "quests": true}` {
		t.Fatal("unknown kinds must be ignored")
	}
}

func TestPayments(t *testing.T) {
	off := newApp(t, false)
	u := person(501000, "uz")
	off.say(u, "/pay")
	if !strings.Contains(text(off.last()), "ishlamayapti") {
		t.Fatalf("pay off: %q", text(off.last()))
	}

	a := newApp(t, true)
	a.say(u, "/start")
	a.say(u, "/pay")
	menu := a.last()
	pack := button(t, menu, "💎 100 —")
	a.press(u, pack)
	link := a.last()
	if !strings.Contains(text(link), "10 000 soʻm") || !strings.HasPrefix(button(t, link, "Toʻlash"), "https://pay.example/") {
		t.Fatalf("pack invoice: %q %v", text(link), link.Buttons())
	}
	a.press(u, button(t, menu, "VIP · 1 oy"))
	if !strings.HasPrefix(button(t, a.last(), "Toʻlash"), "https://pay.example/") {
		t.Fatalf("plan invoice: %v", a.last().Buttons())
	}
	if got := a.num(`SELECT count(*) FROM payments WHERE user_id = $1 AND status = 'pending'`, a.userID(u.ID)); got != 2 {
		t.Fatalf("pending payments = %d", got)
	}
}

func TestInlineSharing(t *testing.T) {
	a := newApp(t, false)
	a.bot.Handle(a.ctx, telegram.Update{InlineQuery: &telegram.InlineQuery{ID: "iq1", From: person(501100, "ru"), Query: "ronin"}})
	c, ok := a.tg.Last("answerInlineQuery")
	if !ok {
		t.Fatal("no inline answer")
	}
	results, _ := c.Params["results"].([]any)
	if len(results) == 0 {
		t.Fatal("no inline results")
	}
	first := results[0].(map[string]any)
	if first["title"] != "Неоновый ронин" {
		t.Fatalf("inline title = %v", first["title"])
	}
	kb := first["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
	watch := kb[0].([]any)[0].(map[string]any)["url"].(string)
	if !strings.HasPrefix(watch, "https://t.me/tensei_test_bot?start=a_") {
		t.Fatalf("watch link = %q", watch)
	}
	site := kb[1].([]any)[0].(map[string]any)["url"].(string)
	if site != "https://ru.tensei.test/anime/neon-ronin" {
		t.Fatalf("site link = %q", site)
	}

	// The shared link opens the anime card.
	u := person(501101, "uz")
	a.say(u, "/start "+strings.TrimPrefix(watch, "https://t.me/tensei_test_bot?start="))
	if !strings.Contains(text(a.last()), "Neon Ronin") {
		t.Fatalf("deep link card: %q", text(a.last()))
	}
}

func TestStaffCommands(t *testing.T) {
	a := newApp(t, false)
	u := person(501200, "uz")
	a.say(u, "/start")
	uid := a.userID(u.ID)
	ep := a.episodeID("last-train-to-aoi", 1)

	a.say(u, "/stats")
	if strings.Contains(text(a.last()), "Bugun") {
		t.Fatal("a regular user must not see stats")
	}
	upload := func() {
		a.bot.Handle(a.ctx, telegram.Update{Message: &telegram.Message{
			MessageID: 2, From: &u, Chat: telegram.Chat{ID: u.ID, Type: "private"},
			Caption: "/setvideo " + strconv.FormatInt(ep, 10), Video: &telegram.Video{FileID: "FILE-aoi", Duration: 5400},
		}})
	}
	upload()
	if a.str(`SELECT tg_file_id FROM episodes WHERE id = $1`, ep) != "" {
		t.Fatal("a regular user must not set videos")
	}

	a.exec(`UPDATE users SET role = 'uploader' WHERE id = $1`, uid)
	upload()
	if a.str(`SELECT tg_file_id FROM episodes WHERE id = $1`, ep) != "FILE-aoi" {
		t.Fatal("uploader could not set the video")
	}
	if a.num(`SELECT count(*) FROM audit_log WHERE action = 'episode.tg_file' AND actor_id = $1`, uid) != 1 {
		t.Fatal("video change not audited")
	}
	a.say(u, "/stats")
	if strings.Contains(text(a.last()), "Bugun") {
		t.Fatal("stats are for admins")
	}
	a.exec(`UPDATE users SET role = 'admin' WHERE id = $1`, uid)
	a.say(u, "/stats")
	if !strings.Contains(text(a.last()), "Bugun") {
		t.Fatalf("admin stats: %q", text(a.last()))
	}
}

// ---- notifications ----

// started registers a bot user and returns their user id.
func (a *app) started(tg int64, lang string) int64 {
	a.say(person(tg, lang), "/start")
	return a.userID(tg)
}

func (a *app) produce(want int) {
	a.t.Helper()
	got, err := a.notifier.Produce(a.ctx)
	if err != nil {
		a.t.Fatal(err)
	}
	if got != want {
		rows, _ := a.pool.Query(a.ctx, `SELECT dedupe FROM bot_outbox ORDER BY id`)
		var keys []string
		for rows.Next() {
			var k string
			_ = rows.Scan(&k)
			keys = append(keys, k)
		}
		rows.Close()
		a.t.Fatalf("queued %d, want %d (outbox: %v)", got, want, keys)
	}
}

func (a *app) deliver() bot.Delivered {
	a.t.Helper()
	d, err := a.notifier.Deliver(a.ctx)
	if err != nil {
		a.t.Fatal(err)
	}
	return d
}

// atTashkent sets the clock to hour:30 today in Tashkent.
func (a *app) atTashkent(hour int) {
	a.clock.Set(tz.StartOfDay(time.Now()).Add(time.Duration(hour)*time.Hour + 30*time.Minute))
}

func TestNewEpisodeNotification(t *testing.T) {
	a := newApp(t, false)
	a.atTashkent(9) // before the evening and quest reminders
	// The sample episodes are released relative to the real clock: move them
	// out of the scanned window.
	a.exec(`UPDATE episodes SET released_at = now() - interval '60 days', early_until = NULL`)
	fan := a.started(502000, "ru")
	other := a.started(502001, "uz")
	muted := a.started(502002, "uz")
	anime := a.num(`SELECT id FROM anime WHERE slug = 'sky-guild-academy'`)
	for _, u := range []int64{fan, muted} {
		a.exec(`INSERT INTO watch_progress (user_id, episode_id, anime_id) VALUES ($1, $2, $3)`,
			u, a.episodeID("sky-guild-academy", 1), anime)
	}
	a.exec(`UPDATE users SET notify = '{"episode": false}' WHERE id = $1`, muted)
	a.deliver() // nothing yet
	a.tg.Reset()

	a.exec(`INSERT INTO episodes (anime_id, number, title, hls_url, duration_seconds, status, released_at)
		VALUES ($1, 7, '', 'x', 600, 'published', $2)`, anime, a.clock.Now().Add(-time.Minute))
	a.produce(1)
	a.produce(0) // dedupe
	d := a.deliver()
	if d.Sent != 1 {
		t.Fatalf("delivered %+v", d)
	}
	msg, _ := a.tg.Last("sendMessage")
	if msg.Chat() != 502000 || !strings.Contains(msg.Str("text"), "Академия небесной гильдии") || !strings.Contains(msg.Str("text"), "серия 7") {
		t.Fatalf("notification to %d: %q", msg.Chat(), msg.Str("text"))
	}
	if !strings.HasPrefix(button(t, msg, "Смотреть"), "e:") {
		t.Fatalf("buttons: %v", msg.Buttons())
	}
	_ = other
	if d := a.deliver(); d.Sent != 0 {
		t.Fatalf("sent twice: %+v", d)
	}

	// An early episode is announced when it becomes public, not before.
	a.exec(`INSERT INTO episodes (anime_id, number, title, hls_url, duration_seconds, status, released_at, early_until)
		VALUES ($1, 8, '', 'x', 600, 'published', $2, $3)`, anime, a.clock.Now(), a.clock.Now().Add(2*time.Hour))
	a.produce(0)
	a.clock.Add(2*time.Hour + time.Minute)
	a.produce(1)
}

func TestEnergyStreakSubscriptionVIPAndQuestNotifications(t *testing.T) {
	a := newApp(t, false)
	a.atTashkent(21)
	now := a.clock.Now()
	cfg := a.settings.Get(a.ctx)

	// Energy: spent long enough ago that the bar filled 10 minutes ago.
	tired := a.started(503000, "uz")
	a.exec(`UPDATE wallets SET energy = 0, energy_at = $2 WHERE user_id = $1`,
		tired, now.Add(-time.Duration(cfg.MaxUser)*cfg.RegenEvery-10*time.Minute))
	// Still refilling: no message yet.
	refilling := a.started(503001, "uz")
	a.exec(`UPDATE wallets SET energy = 2, energy_at = $2 WHERE user_id = $1`, refilling, now)

	// Streak: claimed yesterday, not today.
	streaky := a.started(503002, "uz")
	yesterday := tz.StartOfDay(now).Add(-12 * time.Hour).In(tz.Tashkent).Format(time.DateOnly)
	a.exec(`INSERT INTO streaks (user_id, day_index, last_claim_date, run, best) VALUES ($1, 3, $2, 3, 3)`, streaky, yesterday)

	// Subscription ending in two days; VIP bonus granted.
	subbed := a.started(503003, "uz")
	a.exec(`INSERT INTO user_tiers (user_id, premium_until) VALUES ($1, $2)`, subbed, now.Add(48*time.Hour))
	vip := a.started(503004, "ru")
	a.exec(`INSERT INTO ledger (user_id, currency, delta, balance_after, reason) VALUES ($1, 'crystal', 50, 50, 'vip_monthly')`, vip)

	// Quests: only for users who turned them on.
	quester := a.started(503005, "uz")
	a.exec(`UPDATE users SET notify = '{"quests": true}', last_seen_at = $2 WHERE id = $1`, quester, now)

	a.produce(5)
	kinds := map[string]bool{}
	rows, err := a.pool.Query(a.ctx, `SELECT kind || ':' || user_id FROM bot_outbox`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		kinds[k] = true
	}
	rows.Close()
	for _, want := range []string{
		"energy:" + strconv.FormatInt(tired, 10), "streak:" + strconv.FormatInt(streaky, 10),
		"subscription:" + strconv.FormatInt(subbed, 10), "vip:" + strconv.FormatInt(vip, 10),
		"quests:" + strconv.FormatInt(quester, 10),
	} {
		if !kinds[want] {
			t.Errorf("missing %s in %v", want, kinds)
		}
	}
	a.produce(0)
	if d := a.deliver(); d.Sent != 5 {
		t.Fatalf("delivered %+v", d)
	}

	// The 1-day reminder is a separate message.
	a.clock.Add(25 * time.Hour)
	a.produce(2) // the 1-day subscription reminder and tomorrow's quests
}

func TestBlockedAndThrottledDelivery(t *testing.T) {
	a := newApp(t, false)
	a.atTashkent(21)
	blocker := a.started(504000, "uz")
	slow := a.started(504001, "uz")
	for _, u := range []int64{blocker, slow} {
		a.exec(`UPDATE users SET notify = '{"quests": true}', last_seen_at = now() WHERE id = $1`, u)
	}
	a.produce(2)

	a.tg.Block(504000)
	a.tg.Throttle(504001)
	d := a.deliver()
	if d.Blocked != 1 || !d.Throttled {
		t.Fatalf("delivered %+v", d)
	}
	if a.num(`SELECT count(*) FROM users WHERE id = $1 AND bot_blocked_at IS NOT NULL`, blocker) != 1 {
		t.Fatal("blocked user not marked")
	}
	if a.num(`SELECT count(*) FROM bot_outbox WHERE user_id = $1 AND sent_at IS NULL`, slow) != 1 {
		t.Fatal("throttled message must wait for the next run")
	}

	// A blocked user gets nothing new until they press Start again.
	a.clock.Add(24 * time.Hour)
	a.exec(`UPDATE users SET last_seen_at = $2 WHERE id = $1`, slow, a.clock.Now())
	a.produce(1)
	a.tg.Unblock(504000)
	a.say(person(504000, "uz"), "/start")
	if a.num(`SELECT count(*) FROM users WHERE id = $1 AND bot_blocked_at IS NULL`, blocker) != 1 {
		t.Fatal("/start should clear the block")
	}

	// Cleanup keeps recent rows.
	if err := a.notifier.Cleanup(a.ctx); err != nil {
		t.Fatal(err)
	}
	if a.num(`SELECT count(*) FROM bot_outbox`) == 0 {
		t.Fatal("cleanup removed recent rows")
	}
	a.clock.Add(31 * 24 * time.Hour)
	if err := a.notifier.Cleanup(a.ctx); err != nil {
		t.Fatal(err)
	}
	if n := a.num(`SELECT count(*) FROM bot_outbox`); n != 0 {
		t.Fatalf("old rows left: %d", n)
	}
}
