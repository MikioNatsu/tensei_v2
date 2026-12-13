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
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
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

// Tier is the viewer's subscription tier. Until phase 2 everyone is TierFree.
type Tier string

const (
	TierFree    Tier = "free"
	TierPremium Tier = "premium"
	TierVIP     Tier = "vip"
)

type Service struct {
	pool     *pgxpool.Pool
	q        *store.Queries
	settings *economy.Settings
	log      *slog.Logger
	now      func() time.Time
	// tierOf resolves the viewer's tier; phase 2 plugs subscriptions in here.
	tierOf func(ctx context.Context, o economy.Owner) Tier
}

type Options struct {
	Pool     *pgxpool.Pool
	Settings *economy.Settings
	Log      *slog.Logger
	Now      func() time.Time
	TierOf   func(ctx context.Context, o economy.Owner) Tier
}

func NewService(o Options) *Service {
	s := &Service{pool: o.Pool, q: store.New(o.Pool), settings: o.Settings, log: o.Log, now: o.Now, tierOf: o.TierOf}
	if s.now == nil {
		s.now = time.Now
	}
	if s.tierOf == nil {
		s.tierOf = func(context.Context, economy.Owner) Tier { return TierFree }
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

// gate returns ErrVIPOnly or ErrEarly when the tier may not watch e at now.
func gate(e store.GetEpisodeRow, tier Tier, now time.Time) error {
	if e.AccessTier == "vip" && tier != TierVIP {
		return ErrVIPOnly
	}
	if e.EarlyUntil != nil && now.Before(*e.EarlyUntil) && tier != TierVIP {
		return ErrEarly
	}
	return nil
}

// Unlock is an open episode window.
type Unlock struct {
	Via       string        `json:"via"`
	ExpiresAt time.Time     `json:"expires_at"`
	Spent     int           `json:"spent"`   // energy spent by this call (0 if it was already open)
	Already   bool          `json:"already"` // it was already unlocked
	Energy    economy.State `json:"energy"`
}

func (s *Service) activeUnlock(ctx context.Context, q *store.Queries, o economy.Owner, animeID int64, number int32, now time.Time) (store.EpisodeUnlock, error) {
	if o.IsUser() {
		return q.ActiveUserUnlock(ctx, store.ActiveUserUnlockParams{UserID: &o.UserID, AnimeID: animeID, Number: number, Now: now})
	}
	return q.ActiveGuestUnlock(ctx, store.ActiveGuestUnlockParams{GuestClusterID: &o.ClusterID, AnimeID: animeID, Number: number, Now: now})
}

// Unlock opens episode e for o, spending energy unless it is already open.
// The unlock covers the episode number, so every dub of it opens.
// Insufficient energy returns *economy.NotEnoughEnergy.
func (s *Service) Unlock(ctx context.Context, o economy.Owner, e store.GetEpisodeRow) (Unlock, error) {
	cfg := s.settings.Get(ctx)
	now := s.now()
	tier := s.tierOf(ctx, o)
	if err := gate(e, tier, now); err != nil {
		return Unlock{}, err
	}
	var out Unlock
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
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
		st, err := economy.SpendEnergy(ctx, q, cfg, o, cfg.EpisodeCost, now, economy.Entry{
			Reason: "episode_unlock", RefType: "episode", RefID: strconv.FormatInt(e.ID, 10),
		})
		if err != nil {
			return err
		}
		u, err = q.InsertUnlock(ctx, store.InsertUnlockParams{
			UserID: ptrIf(o.UserID), GuestClusterID: ptrIf(o.ClusterID), AnimeID: e.AnimeID, Number: e.Number,
			Via: "energy", Cost: int32(cfg.EpisodeCost), UnlockedAt: now, ExpiresAt: now.Add(cfg.UnlockFor),
		})
		if err != nil {
			return err
		}
		if err := q.IncrementAnimeViews(ctx, e.AnimeID); err != nil {
			return err
		}
		out = Unlock{Via: u.Via, ExpiresAt: u.ExpiresAt, Spent: cfg.EpisodeCost, Energy: st}
		return nil
	})
	return out, err
}

// Access is what the viewer may do with an episode right now.
type Access struct {
	State     string     `json:"state"` // open | locked | early | vip_only
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Cost      int        `json:"cost"`
}

// Check reports o's access to e without changing anything. A zero owner (a
// visitor with no guest yet) sees "locked".
func (s *Service) Check(ctx context.Context, o economy.Owner, e store.GetEpisodeRow) (Access, error) {
	cfg := s.settings.Get(ctx)
	now := s.now()
	switch err := gate(e, s.tierOf(ctx, o), now); {
	case errors.Is(err, ErrVIPOnly):
		return Access{State: "vip_only"}, nil
	case errors.Is(err, ErrEarly):
		return Access{State: "early", ExpiresAt: e.EarlyUntil}, nil
	}
	if !o.Valid() {
		return Access{State: "locked", Cost: cfg.EpisodeCost}, nil
	}
	u, err := s.activeUnlock(ctx, s.q, o, e.AnimeID, e.Number, now)
	if errors.Is(err, pgx.ErrNoRows) {
		return Access{State: "locked", Cost: cfg.EpisodeCost}, nil
	}
	if err != nil {
		return Access{}, err
	}
	return Access{State: "open", ExpiresAt: &u.ExpiresAt}, nil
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
	// completion threshold (quests and XP hook in here later).
	NewlyCompleted bool `json:"newly_completed"`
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
	row, err := s.q.UpsertProgress(ctx, store.UpsertProgressParams{
		UserID: userID, EpisodeID: e.ID, AnimeID: e.AnimeID,
		PositionSeconds: position, DurationSeconds: duration, CompletedAt: completed,
	})
	if err != nil {
		return Progress{}, err
	}
	return Progress{
		PositionSeconds: row.PositionSeconds, DurationSeconds: row.DurationSeconds, CompletedAt: row.CompletedAt,
		NewlyCompleted: completed != nil && row.CompletedAt != nil && row.CompletedAt.Equal(now),
	}, nil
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
