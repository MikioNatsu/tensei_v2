// Package playback decides who may watch an episode, unlocks episodes with
// energy, hands out stream info and records watch progress.
package playback

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

var (
	ErrNotFound = errors.New("episode not found")
	// ErrEarly: the episode is still in its VIP-early window.
	ErrEarly = errors.New("episode is in early access")
	// ErrVIPOnly: the anime is a VIP-exclusive title.
	ErrVIPOnly = errors.New("vip-only title")
	// ErrLocked: the viewer has not unlocked this episode.
	ErrLocked = errors.New("episode locked")
)

// ErrLoginRequired: paying with crystals needs a signed-in user.
var ErrLoginRequired = errors.New("login required")

// PayCrystal asks Unlock to open an early episode with crystals.
const PayCrystal = "crystal"

type Service struct {
	pool     *pgxpool.Pool
	q        *store.Queries
	settings *economy.Settings
	log      *slog.Logger
	now      func() time.Time
	// tierOf resolves the viewer's tier (tests may override it).
	tierOf     func(ctx context.Context, o economy.Owner) (economy.Tier, error)
	onComplete CompleteHook
}

type Options struct {
	Pool     *pgxpool.Pool
	Settings *economy.Settings
	Log      *slog.Logger
	Now      func() time.Time
	TierOf   func(ctx context.Context, o economy.Owner) (economy.Tier, error)
	// OnComplete runs in the transaction that first marks an episode
	// completed for a user (XP, Neon, quests); its result is returned to the
	// player as Progress.Rewards.
	OnComplete CompleteHook
}

// CompleteHook is called once per user and episode when it is first completed.
type CompleteHook func(ctx context.Context, q store.Querier, userID int64, e store.GetEpisodeRow, now time.Time) (any, error)

func NewService(o Options) *Service {
	s := &Service{pool: o.Pool, q: store.New(o.Pool), settings: o.Settings, log: o.Log, now: o.Now, tierOf: o.TierOf, onComplete: o.OnComplete}
	if s.now == nil {
		s.now = time.Now
	}
	if s.tierOf == nil {
		s.tierOf = func(ctx context.Context, o economy.Owner) (economy.Tier, error) {
			return economy.OwnerTier(ctx, s.q, o, s.now())
		}
	}
	return s
}

// Episode loads a watchable episode: published, anime not archived.
func (s *Service) Episode(ctx context.Context, id int64) (store.GetEpisodeRow, error) {
	e, err := s.q.GetEpisode(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (e.Status != "published" || e.AnimeArchivedAt != nil)) {
		return store.GetEpisodeRow{}, ErrNotFound
	}
	return e, err
}

func vipOnly(e store.GetEpisodeRow, tier economy.Tier) bool {
	return e.AccessTier == "vip" && tier != economy.TierVIP
}

func early(e store.GetEpisodeRow, tier economy.Tier, now time.Time) bool {
	return e.EarlyUntil != nil && now.Before(*e.EarlyUntil) && tier != economy.TierVIP
}

// Unlock is an open episode window.
type Unlock struct {
	Via       string        `json:"via"`
	ExpiresAt time.Time     `json:"expires_at"`
	Spent     int           `json:"spent"`   // energy or crystals spent by this call (0 if it was already open)
	Already   bool          `json:"already"` // it was already unlocked
	Energy    economy.State `json:"energy"`
	// Crystals left after a crystal unlock.
	Crystals *int64 `json:"crystals,omitempty"`
}

func (s *Service) activeUnlock(ctx context.Context, q *store.Queries, o economy.Owner, animeID int64, number int32, now time.Time) (store.EpisodeUnlock, error) {
	if o.IsUser() {
		return q.ActiveUserUnlock(ctx, store.ActiveUserUnlockParams{UserID: &o.UserID, AnimeID: animeID, Number: number, Now: now})
	}
	return q.ActiveGuestUnlock(ctx, store.ActiveGuestUnlockParams{GuestClusterID: &o.ClusterID, AnimeID: animeID, Number: number, Now: now})
}

// Unlock opens episode e for o. The unlock covers the episode number, so
// every dub of it opens. How it is paid:
//   - Premium/VIP: free (via subscription).
//   - an early episode for a non-VIP: crystals, only with pay = PayCrystal.
//   - otherwise energy; short energy returns *economy.NotEnoughEnergy.
func (s *Service) Unlock(ctx context.Context, o economy.Owner, e store.GetEpisodeRow, pay string) (Unlock, error) {
	cfg := s.settings.Get(ctx)
	now := s.now()
	tier, err := s.tierOf(ctx, o)
	if err != nil {
		return Unlock{}, err
	}
	if vipOnly(e, tier) {
		return Unlock{}, ErrVIPOnly
	}
	var out Unlock
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := economy.Lock(ctx, q, o); err != nil {
			return err
		}
		u, err := s.activeUnlock(ctx, q, o, e.AnimeID, e.Number, now)
		if err == nil {
			st, err := economy.EnergyState(ctx, q, cfg, o, now)
			out = Unlock{Via: u.Via, ExpiresAt: u.ExpiresAt, Already: true, Energy: st}
			return err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		ref := strconv.FormatInt(e.ID, 10)
		via, cost := "energy", cfg.EpisodeCost
		switch {
		case early(e, tier, now):
			if pay != PayCrystal {
				return ErrEarly
			}
			if !o.IsUser() {
				return ErrLoginRequired
			}
			via, cost = "crystal", cfg.EarlyUnlockCrystals
			left, err := economy.Change(ctx, q, o.UserID, economy.Crystals, -int64(cost), economy.Entry{
				Reason: "early_unlock", RefType: "episode", RefID: ref,
			})
			if err != nil {
				return err
			}
			out.Crystals = &left
			out.Energy, err = economy.EnergyState(ctx, q, cfg, o, now)
			if err != nil {
				return err
			}
		case tier.Unlimited():
			via, cost = "subscription", 0
			out.Energy, err = economy.EnergyState(ctx, q, cfg, o, now)
			if err != nil {
				return err
			}
		default:
			out.Energy, err = economy.SpendEnergy(ctx, q, cfg, o, cost, now, economy.Entry{
				Reason: "episode_unlock", RefType: "episode", RefID: ref,
			})
			if err != nil {
				return err
			}
		}
		u, err = q.InsertUnlock(ctx, store.InsertUnlockParams{
			UserID: ptrIf(o.UserID), GuestClusterID: ptrIf(o.ClusterID), AnimeID: e.AnimeID, Number: e.Number,
			Via: via, Cost: int32(cost), UnlockedAt: now, ExpiresAt: now.Add(cfg.UnlockFor),
		})
		if err != nil {
			return err
		}
		if err := q.IncrementAnimeViews(ctx, e.AnimeID); err != nil {
			return err
		}
		out.Via, out.ExpiresAt, out.Spent = u.Via, u.ExpiresAt, cost
		return nil
	})
	if errors.Is(err, economy.ErrNotEnoughEnergy) {
		// The "energy wall": how often viewers run dry (admin analytics).
		if cerr := s.q.BumpDailyCounter(context.WithoutCancel(ctx), store.BumpDailyCounterParams{
			Day: pgDate(now), Key: CounterEnergyWall,
		}); cerr != nil {
			s.log.Warn("energy wall counter", "err", cerr)
		}
	}
	return out, err
}

// Access is what the viewer may do with an episode right now.
type Access struct {
	State     string     `json:"state"` // open | locked | early | vip_only
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// Cost is the energy to unlock a locked episode; 0 means free (subscribers).
	Cost int `json:"cost"`
	// Crystals opens an early episode for a non-VIP.
	Crystals int `json:"crystals,omitempty"`
}

// Check reports o's access to e without changing anything. A zero owner (a
// visitor with no guest yet) sees "locked". An episode unlocked earlier stays
// open even inside its early window (it was paid with crystals).
func (s *Service) Check(ctx context.Context, o economy.Owner, e store.GetEpisodeRow) (Access, error) {
	cfg := s.settings.Get(ctx)
	now := s.now()
	tier, err := s.tierOf(ctx, o)
	if err != nil {
		return Access{}, err
	}
	if vipOnly(e, tier) {
		return Access{State: "vip_only"}, nil
	}
	if o.Valid() {
		u, err := s.activeUnlock(ctx, s.q, o, e.AnimeID, e.Number, now)
		if err == nil {
			return Access{State: "open", ExpiresAt: &u.ExpiresAt}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return Access{}, err
		}
	}
	if early(e, tier, now) {
		return Access{State: "early", ExpiresAt: e.EarlyUntil, Crystals: cfg.EarlyUnlockCrystals}, nil
	}
	if tier.Unlimited() {
		return Access{State: "locked", Cost: 0}, nil
	}
	return Access{State: "locked", Cost: cfg.EpisodeCost}, nil
}

// OpenNumbers lists the episode numbers of an anime o has unlocked right now.
func (s *Service) OpenNumbers(ctx context.Context, o economy.Owner, animeID int64) ([]store.ListActiveUnlocksRow, error) {
	if !o.Valid() {
		return []store.ListActiveUnlocksRow{}, nil
	}
	return s.q.ListActiveUnlocks(ctx, store.ListActiveUnlocksParams{
		AnimeID: animeID, Now: s.now(), UserID: ptrIf(o.UserID), GuestClusterID: ptrIf(o.ClusterID),
	})
}

// Stream is what the player needs for an unlocked episode.
type Stream struct {
	EpisodeID       int64     `json:"episode_id"`
	AnimeID         int64     `json:"anime_id"`
	AnimeSlug       string    `json:"anime_slug"`
	Number          int32     `json:"number"`
	Title           string    `json:"title"`
	HLSURL          string    `json:"hls_url"`
	DurationSeconds int32     `json:"duration_seconds"`
	OpStart         *int32    `json:"op_start"`
	OpEnd           *int32    `json:"op_end"`
	EdStart         *int32    `json:"ed_start"`
	ExpiresAt       time.Time `json:"expires_at"`
	NextEpisodeID   *int64    `json:"next_episode_id"`
	PositionSeconds int32     `json:"position_seconds"` // resume point (signed-in users)
}

// Stream returns playback info when o has e open, else ErrLocked/ErrEarly/ErrVIPOnly.
func (s *Service) Stream(ctx context.Context, o economy.Owner, e store.GetEpisodeRow) (Stream, error) {
	acc, err := s.Check(ctx, o, e)
	if err != nil {
		return Stream{}, err
	}
	switch acc.State {
	case "vip_only":
		return Stream{}, ErrVIPOnly
	case "early":
		return Stream{}, ErrEarly
	case "locked":
		return Stream{}, ErrLocked
	}
	out := Stream{EpisodeID: e.ID, AnimeID: e.AnimeID, AnimeSlug: e.AnimeSlug, Number: e.Number, Title: e.Title,
		HLSURL: e.HlsUrl, DurationSeconds: e.DurationSeconds, OpStart: e.OpStart, OpEnd: e.OpEnd, EdStart: e.EdStart,
		ExpiresAt: *acc.ExpiresAt}
	next, err := s.q.NextEpisodeNumber(ctx, store.NextEpisodeNumberParams{AnimeID: e.AnimeID, Number: e.Number, FandubID: e.FandubID})
	switch {
	case err == nil:
		out.NextEpisodeID = &next
	case !errors.Is(err, pgx.ErrNoRows):
		return Stream{}, err
	}
	if o.IsUser() {
		p, err := s.q.GetProgress(ctx, store.GetProgressParams{UserID: o.UserID, EpisodeID: e.ID})
		switch {
		case err == nil:
			out.PositionSeconds = p.PositionSeconds
		case !errors.Is(err, pgx.ErrNoRows):
			return Stream{}, err
		}
	}
	return out, nil
}

// Progress is the result of a progress report.
type Progress struct {
	PositionSeconds int32      `json:"position_seconds"`
	DurationSeconds int32      `json:"duration_seconds"`
	CompletedAt     *time.Time `json:"completed_at"`
	// NewlyCompleted is true only for the report that first crossed the
	// completion threshold; Rewards is what that paid (see CompleteHook).
	NewlyCompleted bool `json:"newly_completed"`
	Rewards        any  `json:"rewards,omitempty"`
}

// ErrBadProgress: position/duration out of range.
var ErrBadProgress = errors.New("invalid progress")

// SaveProgress records a signed-in user's position in an episode they have open.
// The episode's stored duration wins over the client's when known.
func (s *Service) SaveProgress(ctx context.Context, userID int64, e store.GetEpisodeRow, position, duration int32) (Progress, error) {
	o := economy.UserOwner(userID)
	acc, err := s.Check(ctx, o, e)
	if err != nil {
		return Progress{}, err
	}
	if acc.State != "open" {
		return Progress{}, ErrLocked
	}
	if e.DurationSeconds > 0 {
		duration = e.DurationSeconds
	}
	if duration <= 0 || position < 0 || position > duration+30 {
		return Progress{}, ErrBadProgress
	}
	position = min(position, duration)
	cfg := s.settings.Get(ctx)
	now := s.now().UTC().Truncate(time.Microsecond)
	var completed *time.Time
	if int64(position)*100 >= int64(cfg.CompletePercent)*int64(duration) {
		completed = &now
	}
	var out Progress
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := q.UpsertProgress(ctx, store.UpsertProgressParams{
			UserID: userID, EpisodeID: e.ID, AnimeID: e.AnimeID,
			PositionSeconds: position, DurationSeconds: duration, CompletedAt: completed,
		})
		if err != nil {
			return err
		}
		out = Progress{
			PositionSeconds: row.PositionSeconds, DurationSeconds: row.DurationSeconds, CompletedAt: row.CompletedAt,
			NewlyCompleted: completed != nil && row.CompletedAt != nil && row.CompletedAt.Equal(now),
		}
		if out.NewlyCompleted && s.onComplete != nil {
			out.Rewards, err = s.onComplete(ctx, q, userID, e, now)
		}
		return err
	})
	if err != nil {
		return Progress{}, err
	}
	return out, nil
}

// ContinueWatching lists the user's most recently watched anime.
func (s *Service) ContinueWatching(ctx context.Context, userID int64, limit int32) ([]store.ContinueWatchingRow, error) {
	return s.q.ContinueWatching(ctx, store.ContinueWatchingParams{UserID: userID, Lim: limit})
}

func ptrIf(v int64) *int64 {
	if v > 0 {
		return &v
	}
	return nil
}

// CounterEnergyWall is the daily_counters key for "not enough energy" hits.
const CounterEnergyWall = "energy_wall"

func pgDate(t time.Time) pgtype.Date {
	d, _ := time.Parse(time.DateOnly, tz.DayKey(t))
	return pgtype.Date{Time: d, Valid: true}
}
