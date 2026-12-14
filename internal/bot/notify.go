package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/telegram"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// How far back each scan looks. Every message has a dedupe key, so scanning
// the same window twice sends nothing new; the windows only need to outlast a
// worker restart.
const (
	episodeLookback = 6 * time.Hour
	energyLookback  = time.Hour
	vipLookback     = 48 * time.Hour
	questsActive    = 7 * 24 * time.Hour
	// outboxKeep is how long sent rows (and their dedupe keys) are kept.
	outboxKeep = 30 * 24 * time.Hour
	// loginKeep is how long finished website-login requests are kept.
	loginKeep = 24 * time.Hour
)

// Notifier queues notifications in bot_outbox and sends them. The worker
// runs Produce and Deliver every few minutes.
type Notifier struct {
	pool     *pgxpool.Pool
	q        *store.Queries
	settings *economy.Settings
	tg       *telegram.Client
	site     Site
	log      *slog.Logger
	now      func() time.Time
	sleep    func(time.Duration)
}

type NotifierOptions struct {
	Pool     *pgxpool.Pool
	Settings *economy.Settings
	TG       *telegram.Client
	SiteURL  string
	Log      *slog.Logger
	Now      func() time.Time    // tests
	Sleep    func(time.Duration) // tests: the send rate
}

func NewNotifier(o NotifierOptions) *Notifier {
	n := &Notifier{pool: o.Pool, q: store.New(o.Pool), settings: o.Settings, tg: o.TG,
		site: NewSite(o.SiteURL), log: o.Log, now: o.Now, sleep: o.Sleep}
	if n.now == nil {
		n.now = time.Now
	}
	if n.sleep == nil {
		n.sleep = time.Sleep
	}
	return n
}

// note is one message to queue.
type note struct {
	user   int64
	kind   string
	dedupe string
	text   string
	button telegram.Button
}

func (n *Notifier) queue(ctx context.Context, m note) (bool, error) {
	btn, err := json.Marshal(m.button)
	if err != nil {
		return false, err
	}
	rows, err := n.q.InsertOutbox(ctx, store.InsertOutboxParams{
		UserID: m.user, Kind: m.kind, Dedupe: m.dedupe, Text: m.text, Button: btn,
	})
	return rows > 0, err
}

// Produce scans for everything that should be announced now and queues it.
// It returns how many new messages were queued.
func (n *Notifier) Produce(ctx context.Context) (int, error) {
	cfg := n.settings.Get(ctx)
	now := n.now()
	var notes []note
	for _, scan := range []func(context.Context, economy.Config, time.Time) ([]note, error){
		n.episodes, n.energy, n.streaks, n.subscriptions, n.vip, n.quests,
	} {
		got, err := scan(ctx, cfg, now)
		if err != nil {
			return 0, err
		}
		notes = append(notes, got...)
	}
	queued := 0
	for _, m := range notes {
		ok, err := n.queue(ctx, m)
		if err != nil {
			return queued, err
		}
		if ok {
			queued++
		}
	}
	return queued, nil
}

func (n *Notifier) episodes(ctx context.Context, cfg economy.Config, now time.Time) ([]note, error) {
	since := now.Add(-episodeLookback)
	rows, err := n.q.NotifyEpisodeCandidates(ctx, store.NotifyEpisodeCandidatesParams{
		Since: &since, Now: &now, DefaultOn: cfg.NotifyKinds["episode"],
	})
	if err != nil {
		return nil, err
	}
	out := make([]note, 0, len(rows))
	for _, r := range rows {
		l := LangOf(r.Lang)
		dub := ""
		if r.Fandub != "" {
			dub = T(l, "note_fandub", esc(r.Fandub))
		}
		out = append(out, note{
			user: r.UserID, kind: "episode",
			dedupe: fmt.Sprintf("ep:%d:%d:%d", r.AnimeID, r.Number, r.UserID),
			text:   T(l, "note_episode", esc(title(l, r.TitleUz, r.TitleRu)), r.Number, dub),
			button: telegram.Data(T(l, "watch"), "e:"+strconv.FormatInt(r.EpisodeID, 10)),
		})
	}
	return out, nil
}

// energy announces wallets that became full within the last energyLookback.
func (n *Notifier) energy(ctx context.Context, cfg economy.Config, now time.Time) ([]note, error) {
	top := cfg.MaxForUser(cfg.LevelBonusCap)
	// A wallet anchored before this cannot have filled up recently.
	since := now.Add(-time.Duration(top)*cfg.RegenEvery - energyLookback)
	rows, err := n.q.NotifyEnergyCandidates(ctx, store.NotifyEnergyCandidatesParams{
		MaxEnergy: int32(top), Since: since, Now: &now, DefaultOn: cfg.NotifyKinds["energy"],
	})
	if err != nil {
		return nil, err
	}
	var out []note
	for _, r := range rows {
		max := cfg.MaxForUser(int(r.EnergyBonusMax))
		if int(r.Energy) >= max || cfg.RegenEvery <= 0 {
			continue
		}
		full := r.EnergyAt.Add(time.Duration(max-int(r.Energy)) * cfg.RegenEvery)
		if full.After(now) || !full.After(now.Add(-energyLookback)) {
			continue
		}
		l := LangOf(r.Lang)
		out = append(out, note{
			user: r.UserID, kind: "energy",
			dedupe: fmt.Sprintf("energy:%d:%d", r.UserID, full.Unix()),
			text:   T(l, "note_energy", max, max),
			button: telegram.Link(T(l, "btn_site"), n.site.URL(l, "/")),
		})
	}
	return out, nil
}

// streaks warns, from the evening on, users who claimed yesterday but not today.
func (n *Notifier) streaks(ctx context.Context, cfg economy.Config, now time.Time) ([]note, error) {
	if now.In(tz.Tashkent).Hour() < cfg.NotifyRules.StreakHour {
		return nil, nil
	}
	yesterday, err := pgDate(tz.StartOfDay(now).Add(-12 * time.Hour))
	if err != nil {
		return nil, err
	}
	rows, err := n.q.NotifyStreakCandidates(ctx, store.NotifyStreakCandidatesParams{
		Yesterday: yesterday, DefaultOn: cfg.NotifyKinds["streak"],
	})
	if err != nil {
		return nil, err
	}
	day := tz.DayKey(now)
	out := make([]note, 0, len(rows))
	for _, r := range rows {
		l := LangOf(r.Lang)
		out = append(out, note{
			user: r.UserID, kind: "streak",
			dedupe: fmt.Sprintf("streak:%d:%s", r.UserID, day),
			text:   T(l, "note_streak", r.Run),
			button: telegram.Data(T(l, "daily"), "day"),
		})
	}
	return out, nil
}

// subscriptions reminds before Premium/VIP ends, once per configured day mark.
func (n *Notifier) subscriptions(ctx context.Context, cfg economy.Config, now time.Time) ([]note, error) {
	days := slices.Clone(cfg.NotifyRules.SubDays)
	slices.Sort(days)
	slices.Reverse(days) // 3, 1
	var out []note
	for i, d := range days {
		after := now
		if i+1 < len(days) {
			after = now.Add(time.Duration(days[i+1]) * 24 * time.Hour)
		}
		upto := now.Add(time.Duration(d) * 24 * time.Hour)
		rows, err := n.q.NotifySubscriptionCandidates(ctx, store.NotifySubscriptionCandidatesParams{
			After: &after, Upto: &upto, DefaultOn: cfg.NotifyKinds["subscription"],
		})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			l := LangOf(r.Lang)
			out = append(out, note{
				user: r.UserID, kind: "subscription",
				dedupe: fmt.Sprintf("sub:%d:%d:%d", r.UserID, r.EndsAt.Unix(), d),
				text:   T(l, "note_subscription", date(r.EndsAt)),
				button: telegram.Data(T(l, "btn_renew"), "pay"),
			})
		}
	}
	return out, nil
}

func (n *Notifier) vip(ctx context.Context, cfg economy.Config, now time.Time) ([]note, error) {
	rows, err := n.q.NotifyVIPCandidates(ctx, store.NotifyVIPCandidatesParams{
		Since: now.Add(-vipLookback), DefaultOn: cfg.NotifyKinds["vip"],
	})
	if err != nil {
		return nil, err
	}
	out := make([]note, 0, len(rows))
	for _, r := range rows {
		l := LangOf(r.Lang)
		out = append(out, note{
			user: r.UserID, kind: "vip",
			dedupe: fmt.Sprintf("vip:%d", r.LedgerID),
			text:   T(l, "note_vip", r.Delta),
			button: telegram.Data(T(l, "btn_me"), "me"),
		})
	}
	return out, nil
}

// quests tells users who opted in that the day's quests are new.
func (n *Notifier) quests(ctx context.Context, cfg economy.Config, now time.Time) ([]note, error) {
	if now.In(tz.Tashkent).Hour() < cfg.NotifyRules.QuestsHour {
		return nil, nil
	}
	active := now.Add(-questsActive)
	rows, err := n.q.NotifyQuestCandidates(ctx, store.NotifyQuestCandidatesParams{
		ActiveSince: &active, DefaultOn: cfg.NotifyKinds["quests"],
	})
	if err != nil {
		return nil, err
	}
	day := tz.DayKey(now)
	out := make([]note, 0, len(rows))
	for _, r := range rows {
		l := LangOf(r.Lang)
		out = append(out, note{
			user: r.UserID, kind: "quests",
			dedupe: fmt.Sprintf("quests:%d:%s", r.UserID, day),
			text:   T(l, "note_quests"),
			button: telegram.Link(T(l, "btn_quests"), n.site.URL(l, "/quests")),
		})
	}
	return out, nil
}

// pgDate is t's Tashkent calendar date.
func pgDate(t time.Time) (pgtype.Date, error) {
	d, err := time.Parse(time.DateOnly, tz.DayKey(t))
	return pgtype.Date{Time: d, Valid: true}, err
}

// Delivered counts the outcome of one Deliver run.
type Delivered struct {
	Sent, Failed, Blocked int
	Throttled             bool
}

// Deliver sends queued messages at the configured rate. A user who blocked
// the bot is marked and their queue dropped; a 429 ends the run (the rest
// waits for the next one).
func (n *Notifier) Deliver(ctx context.Context) (Delivered, error) {
	cfg := n.settings.Get(ctx)
	var out Delivered
	rows, err := n.q.DueOutbox(ctx, int32(cfg.NotifyRules.PerRun))
	if err != nil {
		return out, err
	}
	gap := time.Second / time.Duration(max(cfg.NotifyRules.PerSecond, 1))
	blocked := map[int64]bool{}
	for i, r := range rows {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if blocked[r.UserID] {
			continue
		}
		if i > 0 {
			n.sleep(gap)
		}
		var btn telegram.Button
		var kb *telegram.Keyboard
		if json.Unmarshal(r.Button, &btn) == nil && btn.Text != "" {
			kb = telegram.Rows(telegram.Row(btn))
		}
		_, err := n.tg.SendMessage(ctx, telegram.Send{ChatID: r.TgID, Text: r.Text, Markup: kb})
		switch {
		case err == nil:
			out.Sent++
			if err := n.q.MarkOutboxSent(ctx, r.ID); err != nil {
				return out, err
			}
		case telegram.Blocked(err):
			out.Blocked++
			blocked[r.UserID] = true
			if err := n.q.MarkBotBlocked(ctx, r.UserID); err != nil {
				return out, err
			}
			if err := n.q.DropUserOutbox(ctx, r.UserID); err != nil {
				return out, err
			}
		default:
			if _, ok := telegram.Throttled(err); ok {
				out.Throttled = true
				return out, nil
			}
			out.Failed++
			msg := err.Error()
			if len(msg) > 200 {
				msg = msg[:200]
			}
			if err := n.q.MarkOutboxFailed(ctx, store.MarkOutboxFailedParams{ID: r.ID, Error: msg}); err != nil {
				return out, err
			}
		}
	}
	return out, nil
}

// Run is one worker pass: queue, then send.
func (n *Notifier) Run(ctx context.Context) error {
	queued, err := n.Produce(ctx)
	if err != nil {
		return fmt.Errorf("notify produce: %w", err)
	}
	d, err := n.Deliver(ctx)
	if err != nil {
		return fmt.Errorf("notify deliver: %w", err)
	}
	if queued > 0 || d.Sent > 0 || d.Failed > 0 || d.Blocked > 0 {
		n.log.Info("notifications", "queued", queued, "sent", d.Sent, "failed", d.Failed, "blocked", d.Blocked, "throttled", d.Throttled)
	}
	return nil
}

// Cleanup removes old outbox rows and finished website-login requests.
func (n *Notifier) Cleanup(ctx context.Context) error {
	now := n.now()
	if _, err := n.q.DeleteOldOutbox(ctx, now.Add(-outboxKeep)); err != nil {
		return err
	}
	_, err := n.q.DeleteOldBotLogins(ctx, now.Add(-loginKeep))
	return err
}
