package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/identity"
	"github.com/MikioNatsu/tensei_v2/internal/payments"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/telegram"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/playback"
	"github.com/MikioNatsu/tensei_v2/internal/progress"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

const (
	searchResults = 8
	inlineResults = 10
	// epsPerPage episode buttons fit one screen: 6 rows of 5.
	epsPerPage = 30
	epsPerRow  = 5
)

// ---- /start ----

func (b *Bot) start(ctx context.Context, c chat, from *telegram.User, payload string) {
	if code, ok := strings.CutPrefix(payload, identity.BotLoginPrefix); ok {
		b.loginAsk(ctx, c, code)
		return
	}
	if id, ok := idAfter(payload, "a_"); ok {
		b.animeCard(ctx, c, id, 0)
		return
	}
	if id, ok := idAfter(payload, "e_"); ok {
		b.episodeCard(ctx, c, id)
		return
	}
	name := from.FirstName
	if name == "" {
		name = from.Username
	}
	b.reply(ctx, c, T(c.lang, "welcome", esc(name)), b.homeKeyboard(c))
}

func idAfter(s, prefix string) (int64, bool) {
	rest, ok := strings.CutPrefix(s, prefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	return id, err == nil && id > 0
}

func (b *Bot) homeKeyboard(c chat) *telegram.Keyboard {
	return telegram.Rows(
		telegram.Row(telegram.Data(T(c.lang, "btn_me"), "me"), telegram.Data(T(c.lang, "btn_pay"), "pay")),
		telegram.Row(telegram.Link(T(c.lang, "open_site"), b.site.URL(c.lang, "/"))),
	)
}

// ---- website login ----

func (b *Bot) loginAsk(ctx context.Context, c chat, code string) {
	req, err := b.ident.BotLoginByCode(ctx, code)
	if errors.Is(err, identity.ErrBotLoginNotFound) || (err == nil && !req.Open) {
		b.reply(ctx, c, T(c.lang, "login_expired"), nil)
		return
	}
	if err != nil {
		b.fail(ctx, c, "login lookup", err)
		return
	}
	device := req.Device
	if device == "" {
		device = T(c.lang, "device_any")
	}
	id := strconv.FormatInt(req.ID, 10)
	b.reply(ctx, c, T(c.lang, "login_ask", esc(device)), telegram.Rows(
		telegram.Row(telegram.Data(T(c.lang, "login_yes"), "ok:"+id), telegram.Data(T(c.lang, "login_no"), "no:"+id)),
	))
}

// ---- callbacks ----

func (b *Bot) onCallback(ctx context.Context, cb *telegram.CallbackQuery) {
	c := chat{id: cb.From.ID, lang: LangOf(cb.From.LanguageCode)}
	if cb.Message != nil {
		c.id, c.msgID = cb.Message.Chat.ID, cb.Message.MessageID
	}
	notice, alert := "", false
	defer func() {
		if err := b.tg.AnswerCallback(ctx, cb.ID, notice, alert); err != nil {
			b.log.Debug("answer callback", "err", err)
		}
	}()
	u, err := b.whoIs(ctx, &cb.From, "", false)
	if errors.Is(err, identity.ErrBanned) {
		notice, alert = T(c.lang, "banned"), true
		return
	}
	if err != nil {
		b.log.Error("bot user", "err", err)
		notice = T(c.lang, "error")
		return
	}
	c.user, c.lang = u, LangOf(u.Lang)

	verb, arg, _ := strings.Cut(cb.Data, ":")
	id, _ := strconv.ParseInt(strings.SplitN(arg, ":", 2)[0], 10, 64)
	switch verb {
	case "ok":
		b.loginAnswer(ctx, c, &cb.From, id, true)
	case "no":
		b.loginAnswer(ctx, c, &cb.From, id, false)
	case "me":
		b.profile(ctx, c)
	case "day":
		notice, alert = b.claimDaily(ctx, c)
	case "pay":
		b.payMenu(ctx, c)
	case "pc":
		b.buyPack(ctx, c, arg)
	case "ps":
		b.buyPlan(ctx, c, arg)
	case "n":
		if arg != "" {
			b.toggleNotify(ctx, &c, arg)
		}
		b.notifyMenu(ctx, c)
	case "lang":
		b.setLang(ctx, &c, arg)
	case "a":
		page := 0
		if _, p, ok := strings.Cut(arg, ":"); ok {
			page, _ = strconv.Atoi(p)
		}
		b.animeCard(ctx, c, id, page)
	case "e":
		b.episodeCard(ctx, c, id)
	case "w":
		notice, alert = b.watch(ctx, c, id, "")
	case "wc":
		notice, alert = b.watch(ctx, c, id, playback.PayCrystal)
	}
}

func (b *Bot) loginAnswer(ctx context.Context, c chat, from *telegram.User, id int64, yes bool) {
	if !yes {
		if err := b.ident.DenyBotLogin(ctx, id); err != nil {
			b.fail(ctx, c, "login deny", err)
			return
		}
		b.show(ctx, c, T(c.lang, "login_denied"), nil)
		return
	}
	err := b.ident.ApproveBotLogin(ctx, id, tgUser(from))
	if errors.Is(err, identity.ErrBotLoginClosed) {
		b.show(ctx, c, T(c.lang, "login_expired"), nil)
		return
	}
	if err != nil {
		b.fail(ctx, c, "login approve", err)
		return
	}
	b.show(ctx, c, T(c.lang, "login_done"), nil)
}

// ---- profile and the daily reward ----

func (b *Bot) profile(ctx context.Context, c chat) {
	cfg := b.settings.Get(ctx)
	now := b.now()
	sumAny, err := b.game.Summary(ctx, c.user.ID)
	if err != nil {
		b.fail(ctx, c, "profile summary", err)
		return
	}
	sum, _ := sumAny.(progress.Summary)
	w, err := b.q.GetWallet(ctx, c.user.ID)
	if err != nil {
		b.fail(ctx, c, "profile wallet", err)
		return
	}
	st, err := economy.EnergyState(ctx, b.q, cfg, economy.UserOwner(c.user.ID), now)
	if err != nil {
		b.fail(ctx, c, "profile energy", err)
		return
	}
	status, err := economy.UserStatus(ctx, b.q, c.user.ID, now)
	if err != nil {
		b.fail(ctx, c, "profile tier", err)
		return
	}
	energy := T(c.lang, "unlimited")
	switch {
	case st.Unlimited:
	case st.NextAt != nil:
		energy = T(c.lang, "energy_next", st.Current, st.Max, clock(*st.NextAt, now))
	default:
		energy = T(c.lang, "energy_full", st.Current, st.Max)
	}
	tier := T(c.lang, "tier_free")
	if status.Tier != economy.TierFree && status.Until != nil {
		tier = T(c.lang, "tier_until", tierName(c.lang, status.Tier), date(*status.Until))
	}
	name := strings.TrimSpace(c.user.FirstName + " " + c.user.LastName)
	text := T(c.lang, "profile", esc(name), esc(sum.Rank), sum.Level, sum.XPInto, sum.XPNext, energy, w.Neon, w.Crystals, tier)

	rows := [][]telegram.Button{}
	if sum.StreakReady {
		rows = append(rows, telegram.Row(telegram.Data(T(c.lang, "daily"), "day")))
	}
	rows = append(rows,
		telegram.Row(telegram.Data(T(c.lang, "btn_pay"), "pay"), telegram.Data(T(c.lang, "btn_notify"), "n")),
		telegram.Row(telegram.Link(T(c.lang, "open_site"), b.site.URL(c.lang, "/profile"))),
	)
	b.show(ctx, c, text, telegram.Rows(rows...))
}

func tierName(l Lang, t economy.Tier) string {
	if t == economy.TierVIP {
		return T(l, "tier_vname")
	}
	return T(l, "tier_name")
}

// claimDaily pays today's streak reward and returns the notice for the button.
func (b *Bot) claimDaily(ctx context.Context, c chat) (string, bool) {
	res, err := b.game.ClaimStreak(ctx, c.user.ID)
	if errors.Is(err, progress.ErrStreakClaimed) {
		b.profile(ctx, c)
		return T(c.lang, "daily_already"), true
	}
	if err != nil {
		b.log.Error("bot daily claim", "user", c.user.ID, "err", err)
		return T(c.lang, "error"), true
	}
	b.profile(ctx, c)
	return T(c.lang, "daily_done", res.Day, rewardText(res.Rewards)), true
}

func rewardText(r progress.Rewards) string {
	var parts []string
	add := func(n int, unit string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("+%d %s", n, unit))
		}
	}
	add(r.Energy, "⚡")
	add(r.Neon, "Neon")
	add(r.Crystals, "💎")
	add(r.XP, "XP")
	add(r.Shards, "🔹")
	if len(parts) == 0 {
		return "—"
	}
	return strings.Join(parts, ", ")
}

// ---- payments ----

func (b *Bot) payMenu(ctx context.Context, c chat) {
	if !b.pay.Enabled() {
		b.show(ctx, c, T(c.lang, "pay_off"), nil)
		return
	}
	cfg := b.settings.Get(ctx)
	var rows [][]telegram.Button
	for _, p := range cfg.CrystalPacks {
		rows = append(rows, telegram.Row(telegram.Data(T(c.lang, "pack", p.Crystals, som(p.Som)), "pc:"+p.Key)))
	}
	for _, tier := range []economy.Tier{economy.TierPremium, economy.TierVIP} {
		months := make([]int, 0, len(cfg.SubPricesSom[tier]))
		for m := range cfg.SubPricesSom[tier] {
			months = append(months, m)
		}
		slices.Sort(months)
		for _, m := range months {
			price, ok := cfg.SubPricesSom.Price(tier, m)
			if !ok {
				continue
			}
			rows = append(rows, telegram.Row(telegram.Data(
				T(c.lang, "plan", tierName(c.lang, tier), m, som(price)),
				fmt.Sprintf("ps:%s:%d", tier, m),
			)))
		}
	}
	rows = append(rows, telegram.Row(telegram.Link(T(c.lang, "open_site"), b.site.URL(c.lang, "/premium"))))
	b.show(ctx, c, T(c.lang, "pay_menu"), telegram.Rows(rows...))
}

func (b *Bot) buyPack(ctx context.Context, c chat, key string) {
	cfg := b.settings.Get(ctx)
	i := slices.IndexFunc(cfg.CrystalPacks, func(p economy.CrystalPack) bool { return p.Key == key })
	if i < 0 {
		b.payMenu(ctx, c)
		return
	}
	p, err := b.pay.BuyCrystals(ctx, c.user.ID, key, b.site.Base(c.lang))
	b.payLink(ctx, c, p, T(c.lang, "pack_what", cfg.CrystalPacks[i].Crystals), err)
}

func (b *Bot) buyPlan(ctx context.Context, c chat, arg string) {
	t, m, _ := strings.Cut(arg, ":")
	tier, ok := economy.ParseTier(t)
	months, err := strconv.Atoi(m)
	if !ok || err != nil {
		b.payMenu(ctx, c)
		return
	}
	res, err := b.pay.Subscribe(ctx, c.user.ID, tier, months, "inpay", b.site.Base(c.lang))
	var p payments.Payment
	if res.Payment != nil {
		p = *res.Payment
	}
	b.payLink(ctx, c, p, T(c.lang, "plan_what", tierName(c.lang, tier), months), err)
}

func (b *Bot) payLink(ctx context.Context, c chat, p payments.Payment, what string, err error) {
	switch {
	case errors.Is(err, payments.ErrUnavailable):
		b.show(ctx, c, T(c.lang, "pay_off"), nil)
	case errors.Is(err, payments.ErrUnknownPlan):
		b.payMenu(ctx, c)
	case errors.Is(err, payments.ErrProviderDown):
		b.reply(ctx, c, T(c.lang, "pay_down"), nil)
	case err != nil:
		b.fail(ctx, c, "payment", err)
	case p.PayURL == "":
		b.reply(ctx, c, T(c.lang, "pay_down"), nil)
	default:
		b.reply(ctx, c, T(c.lang, "pay_ready", som(p.AmountSom), esc(what)), telegram.Rows(
			telegram.Row(telegram.Link(T(c.lang, "pay_btn"), p.PayURL)),
		))
	}
}

// ---- settings ----

func (b *Bot) notifyMenu(ctx context.Context, c chat) {
	cfg := b.settings.Get(ctx)
	p := prefs(c.user.Notify)
	var rows [][]telegram.Button
	for _, k := range economy.NotifyKindList {
		mark := "▫️ "
		if cfg.NotifyOn(k, p) {
			mark = "✅ "
		}
		rows = append(rows, telegram.Row(telegram.Data(mark+T(c.lang, "n_"+k), "n:"+k)))
	}
	b.show(ctx, c, T(c.lang, "notify_menu"), telegram.Rows(rows...))
}

func (b *Bot) toggleNotify(ctx context.Context, c *chat, kind string) {
	if !slices.Contains(economy.NotifyKindList, kind) {
		return
	}
	cfg := b.settings.Get(ctx)
	on := !cfg.NotifyOn(kind, prefs(c.user.Notify))
	raw, err := b.q.SetUserNotify(ctx, store.SetUserNotifyParams{ID: c.user.ID, Kind: kind, Enabled: on})
	if err != nil {
		b.log.Error("bot notify toggle", "user", c.user.ID, "err", err)
		return
	}
	c.user.Notify = raw
}

func (b *Bot) langMenu(ctx context.Context, c chat) {
	b.show(ctx, c, T(c.lang, "lang_set"), telegram.Rows(
		telegram.Row(telegram.Data("Oʻzbekcha", "lang:uz"), telegram.Data("Русский", "lang:ru")),
	))
}

func (b *Bot) setLang(ctx context.Context, c *chat, code string) {
	if code != string(UZ) && code != string(RU) {
		return
	}
	if err := b.q.SetUserLang(ctx, store.SetUserLangParams{ID: c.user.ID, Lang: code}); err != nil {
		b.log.Error("bot set lang", "user", c.user.ID, "err", err)
		return
	}
	c.lang = Lang(code)
	b.show(ctx, *c, T(c.lang, "lang_set"), b.homeKeyboard(*c))
}

// ---- search and anime ----

func (b *Bot) find(ctx context.Context, q string, limit int32) ([]store.ListAnimeRow, error) {
	p := store.ListAnimeParams{Sort: "relevance", Lim: limit}
	if q = strings.TrimSpace(q); q != "" {
		p.Q = &q
	} else {
		p.Sort = "popular"
	}
	return b.q.ListAnime(ctx, p)
}

func title(l Lang, uz, ru string) string {
	if l == RU && ru != "" {
		return ru
	}
	if uz == "" {
		return ru
	}
	return uz
}

func (b *Bot) search(ctx context.Context, c chat, q string) {
	q = strings.TrimSpace(q)
	if len([]rune(q)) > 64 {
		q = string([]rune(q)[:64])
	}
	if q == "" {
		b.reply(ctx, c, T(c.lang, "search_prompt"), nil)
		return
	}
	rows, err := b.find(ctx, q, searchResults)
	if err != nil {
		b.fail(ctx, c, "search", err)
		return
	}
	if len(rows) == 0 {
		b.reply(ctx, c, T(c.lang, "search_none", esc(q)), nil)
		return
	}
	var kb [][]telegram.Button
	for _, a := range rows {
		label := title(c.lang, a.TitleUz, a.TitleRu)
		if a.Year != nil {
			label += fmt.Sprintf(" (%d)", *a.Year)
		}
		kb = append(kb, telegram.Row(telegram.Data(label, "a:"+strconv.FormatInt(a.ID, 10))))
	}
	b.reply(ctx, c, T(c.lang, "search_found", esc(q)), telegram.Rows(kb...))
}

// numbers lists an anime's episode numbers once each, with the episode the bot
// sends for it (the first dub).
func numbers(eps []store.ListAnimeEpisodesRow) []store.ListAnimeEpisodesRow {
	out := make([]store.ListAnimeEpisodesRow, 0, len(eps))
	for _, e := range eps {
		if len(out) == 0 || out[len(out)-1].Number != e.Number {
			out = append(out, e)
		}
	}
	return out
}

func (b *Bot) animeCard(ctx context.Context, c chat, id int64, page int) {
	a, err := b.q.GetAnimeByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		b.show(ctx, c, T(c.lang, "gone"), nil)
		return
	}
	if err != nil {
		b.fail(ctx, c, "anime", err)
		return
	}
	eps, err := b.q.ListAnimeEpisodes(ctx, id)
	if err != nil {
		b.fail(ctx, c, "episodes", err)
		return
	}
	nums := numbers(eps)
	var head []string
	if a.Year != nil {
		head = append(head, strconv.Itoa(int(*a.Year)))
	}
	head = append(head, T(c.lang, "eps_count", len(nums)))
	if a.AccessTier == "vip" {
		head = append(head, "VIP")
	}
	text := "<b>" + esc(title(c.lang, a.TitleUz, a.TitleRu)) + "</b>\n" + esc(strings.Join(head, " · ")) + "\n\n"
	if len(nums) == 0 {
		text += T(c.lang, "no_episodes")
	} else {
		text += T(c.lang, "choose_ep")
	}

	pages := max(1, (len(nums)+epsPerPage-1)/epsPerPage)
	page = min(max(page, 0), pages-1)
	var rows [][]telegram.Button
	var row []telegram.Button
	for _, e := range nums[min(page*epsPerPage, len(nums)):min((page+1)*epsPerPage, len(nums))] {
		row = append(row, telegram.Data(strconv.Itoa(int(e.Number)), "e:"+strconv.FormatInt(e.ID, 10)))
		if len(row) == epsPerRow {
			rows, row = append(rows, row), nil
		}
	}
	rows = append(rows, row)
	if pages > 1 {
		var nav []telegram.Button
		sid := strconv.FormatInt(id, 10)
		if page > 0 {
			nav = append(nav, telegram.Data(T(c.lang, "prev"), fmt.Sprintf("a:%s:%d", sid, page-1)))
		}
		nav = append(nav, telegram.Data(fmt.Sprintf("%d/%d", page+1, pages), fmt.Sprintf("a:%s:%d", sid, page)))
		if page < pages-1 {
			nav = append(nav, telegram.Data(T(c.lang, "next"), fmt.Sprintf("a:%s:%d", sid, page+1)))
		}
		rows = append(rows, nav)
	}
	rows = append(rows, telegram.Row(telegram.Link(T(c.lang, "open_site"), b.site.URL(c.lang, "/anime/"+a.Slug))))
	b.show(ctx, c, text, telegram.Rows(rows...))
}

// ---- episodes ----

func (b *Bot) episodeCard(ctx context.Context, c chat, id int64) {
	cfg := b.settings.Get(ctx)
	now := b.now()
	e, err := b.play.Episode(ctx, id)
	if errors.Is(err, playback.ErrNotFound) {
		b.show(ctx, c, T(c.lang, "no_episode"), nil)
		return
	}
	if err != nil {
		b.fail(ctx, c, "episode", err)
		return
	}
	a, err := b.q.GetAnimeByID(ctx, e.AnimeID)
	if err != nil {
		b.fail(ctx, c, "episode anime", err)
		return
	}
	owner := economy.UserOwner(c.user.ID)
	acc, err := b.play.Check(ctx, owner, e)
	if err != nil {
		b.fail(ctx, c, "episode access", err)
		return
	}
	sid := strconv.FormatInt(e.ID, 10)
	text := "<b>" + esc(title(c.lang, a.TitleUz, a.TitleRu)) + "</b> · " + T(c.lang, "ep_title", e.Number)
	if e.Title != "" {
		text += "\n" + esc(e.Title)
	}
	text += "\n\n"
	var rows [][]telegram.Button
	switch acc.State {
	case "open":
		text += T(c.lang, "ep_open", clock(*acc.ExpiresAt, now))
		rows = append(rows, telegram.Row(telegram.Data(T(c.lang, "watch"), "w:"+sid)))
	case "early":
		text += T(c.lang, "ep_early", clock(*acc.ExpiresAt, now), acc.Crystals)
		rows = append(rows, telegram.Row(telegram.Data(T(c.lang, "unlock_early", acc.Crystals), "wc:"+sid)))
	case "vip_only":
		text += T(c.lang, "ep_vip")
		rows = append(rows, telegram.Row(telegram.Data(T(c.lang, "btn_pay"), "pay")))
	default: // locked
		if acc.Cost == 0 {
			text += T(c.lang, "ep_free")
			rows = append(rows, telegram.Row(telegram.Data(T(c.lang, "watch"), "w:"+sid)))
			break
		}
		st, err := economy.EnergyState(ctx, b.q, cfg, owner, now)
		if err != nil {
			b.fail(ctx, c, "episode energy", err)
			return
		}
		have := fmt.Sprintf("%d/%d⚡", st.Current, st.Max)
		text += T(c.lang, "ep_locked", acc.Cost, int(cfg.UnlockFor.Hours()), have)
		rows = append(rows, telegram.Row(telegram.Data(T(c.lang, "unlock", acc.Cost), "w:"+sid)))
	}
	rows = append(rows, telegram.Row(
		telegram.Data(T(c.lang, "back"), b.backTo(ctx, e)),
		telegram.Link(T(c.lang, "open_site"), b.episodeURL(c.lang, e)),
	))
	b.show(ctx, c, text, telegram.Rows(rows...))
}

// backTo is the anime card page that lists e.
func (b *Bot) backTo(ctx context.Context, e store.GetEpisodeRow) string {
	page := 0
	if eps, err := b.q.ListAnimeEpisodes(ctx, e.AnimeID); err == nil {
		nums := numbers(eps)
		if i := slices.IndexFunc(nums, func(r store.ListAnimeEpisodesRow) bool { return r.Number == e.Number }); i > 0 {
			page = i / epsPerPage
		}
	}
	return fmt.Sprintf("a:%d:%d", e.AnimeID, page)
}

func (b *Bot) episodeURL(l Lang, e store.GetEpisodeRow) string {
	return b.site.URL(l, fmt.Sprintf("/anime/%s/%d", e.AnimeSlug, e.Number))
}

// watch opens the episode (paying like the website does) and sends the video.
func (b *Bot) watch(ctx context.Context, c chat, id int64, pay string) (string, bool) {
	cfg := b.settings.Get(ctx)
	now := b.now()
	e, err := b.play.Episode(ctx, id)
	if errors.Is(err, playback.ErrNotFound) {
		return T(c.lang, "no_episode"), true
	}
	if err != nil {
		b.log.Error("bot watch episode", "err", err)
		return T(c.lang, "error"), true
	}
	un, err := b.play.Unlock(ctx, economy.UserOwner(c.user.ID), e, pay)
	var short *economy.NotEnoughEnergy
	switch {
	case errors.As(err, &short):
		at := "—"
		if short.State.NextAt != nil {
			at = clock(*short.State.NextAt, now)
		}
		return T(c.lang, "no_energy", short.State.Current, short.Need, at), true
	case errors.Is(err, economy.ErrNotEnoughFunds):
		return T(c.lang, "no_crystals"), true
	case errors.Is(err, playback.ErrVIPOnly):
		return T(c.lang, "ep_vip"), true
	case errors.Is(err, playback.ErrEarly):
		b.episodeCard(ctx, c, id)
		return "", false
	case err != nil:
		b.log.Error("bot unlock", "user", c.user.ID, "episode", id, "err", err)
		return T(c.lang, "error"), true
	}

	if err := b.q.TouchWatchProgress(ctx, store.TouchWatchProgressParams{
		UserID: c.user.ID, EpisodeID: e.ID, AnimeID: e.AnimeID, DurationSeconds: e.DurationSeconds,
	}); err != nil {
		b.log.Error("bot touch progress", "user", c.user.ID, "err", err)
	}

	a, err := b.q.GetAnimeByID(ctx, e.AnimeID)
	if err != nil {
		b.log.Error("bot watch anime", "err", err)
		return T(c.lang, "error"), true
	}
	var rows [][]telegram.Button
	if next, err := b.q.NextEpisodeNumber(ctx, store.NextEpisodeNumberParams{AnimeID: e.AnimeID, Number: e.Number, FandubID: e.FandubID}); err == nil {
		rows = append(rows, telegram.Row(telegram.Data(T(c.lang, "next_ep"), "e:"+strconv.FormatInt(next, 10))))
	}
	rows = append(rows, telegram.Row(telegram.Link(T(c.lang, "open_site"), b.episodeURL(c.lang, e))))
	kb := telegram.Rows(rows...)
	caption := T(c.lang, "video_caption", esc(title(c.lang, a.TitleUz, a.TitleRu)), e.Number)
	if e.TgFileID != "" {
		if _, err := b.tg.SendVideo(ctx, c.id, e.TgFileID, caption, kb); err != nil {
			b.sendFailed(ctx, c, err)
			return T(c.lang, "error"), true
		}
	} else {
		b.reply(ctx, c, caption+"\n\n"+T(c.lang, "no_video"), kb)
	}

	switch {
	case un.Already || un.Spent == 0:
		return "", false
	case un.Via == "crystal":
		return T(c.lang, "spent_c", un.Spent), false
	default:
		return T(c.lang, "spent", un.Spent, int(cfg.UnlockFor.Hours())), false
	}
}

// ---- inline mode ----

func (b *Bot) onInline(ctx context.Context, iq *telegram.InlineQuery) {
	l := LangOf(iq.From.LanguageCode)
	if u, err := b.q.GetUserByTgID(ctx, iq.From.ID); err == nil {
		l = LangOf(u.Lang)
	}
	q := strings.TrimSpace(iq.Query)
	if len([]rune(q)) > 64 {
		q = string([]rune(q)[:64])
	}
	rows, err := b.find(ctx, q, inlineResults)
	if err != nil {
		b.log.Error("bot inline search", "err", err)
		return
	}
	results := make([]telegram.InlineArticle, 0, len(rows))
	for _, a := range rows {
		name := title(l, a.TitleUz, a.TitleRu)
		var desc []string
		if a.Year != nil {
			desc = append(desc, strconv.Itoa(int(*a.Year)))
		}
		if a.TitleOriginal != "" {
			desc = append(desc, a.TitleOriginal)
		}
		link := b.site.URL(l, "/anime/"+a.Slug)
		results = append(results, telegram.InlineArticle{
			Type: "article", ID: strconv.FormatInt(a.ID, 10), Title: name,
			Description: strings.Join(desc, " · "), ThumbURL: b.site.Abs(a.PosterUrl),
			Content: map[string]any{
				"message_text": "<b>" + esc(name) + "</b>\n" + esc(link),
				"parse_mode":   "HTML",
			},
			Markup: telegram.Rows(
				telegram.Row(telegram.Link(T(l, "inline_watch"), b.startLink("a_"+strconv.FormatInt(a.ID, 10)))),
				telegram.Row(telegram.Link(T(l, "open_site"), link)),
			),
		})
	}
	if err := b.tg.AnswerInline(ctx, iq.ID, results, 300); err != nil {
		b.log.Warn("answer inline", "err", err)
	}
}

func (b *Bot) startLink(payload string) string {
	return "https://t.me/" + b.username + "?start=" + payload
}

// ---- staff ----

func (b *Bot) stats(ctx context.Context, c chat) {
	if !b.role(ctx, c.user.ID).AtLeast(auth.RoleAdmin) {
		b.reply(ctx, c, T(c.lang, "help", b.username), nil)
		return
	}
	s, err := b.q.BotStats(ctx, tz.StartOfDay(b.now()))
	if err != nil {
		b.fail(ctx, c, "stats", err)
		return
	}
	b.reply(ctx, c, T(c.lang, "stats", s.NewUsers, s.ActiveUsers, s.Payments, som(s.Som), s.Users, s.BotUsers), nil)
}

// setVideo stores the file id of a video sent to the bot with the caption
// "/setvideo <episode id>", so the bot can send that episode.
func (b *Bot) setVideo(ctx context.Context, c chat, m *telegram.Message, arg string) {
	if !b.role(ctx, c.user.ID).CanUpload() {
		b.reply(ctx, c, T(c.lang, "help", b.username), nil)
		return
	}
	id, err := strconv.ParseInt(arg, 10, 64)
	if m.Video == nil || err != nil {
		b.reply(ctx, c, T(c.lang, "setvideo_use"), nil)
		return
	}
	e, err := b.q.GetEpisode(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		b.reply(ctx, c, T(c.lang, "no_episode"), nil)
		return
	}
	if err != nil {
		b.fail(ctx, c, "setvideo episode", err)
		return
	}
	err = db.InTx(ctx, b.pool, func(tx pgx.Tx) error {
		q := b.q.WithTx(tx)
		if err := q.SetEpisodeFileID(ctx, store.SetEpisodeFileIDParams{ID: id, TgFileID: m.Video.FileID}); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]any{"replaced": e.TgFileID != "", "via": "bot"})
		return q.InsertAudit(ctx, store.InsertAuditParams{
			ActorID: &c.user.ID, Action: "episode.tg_file", TargetType: "episode", TargetID: arg, Payload: payload,
		})
	})
	if err != nil {
		b.fail(ctx, c, "setvideo", err)
		return
	}
	b.reply(ctx, c, T(c.lang, "setvideo_ok", esc(e.AnimeSlug), e.Number), nil)
}
