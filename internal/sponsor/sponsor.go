// Package sponsor serves rewarded sponsor clips: a free viewer watches a short
// clip and gets energy. The server hands out a random start token and credits
// only after the clip's length has passed, once per token, within a daily limit.
package sponsor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// tokenTTL: a started clip must be finished within this time.
const tokenTTL = time.Hour

var (
	ErrNoAds       = errors.New("subscribers do not see sponsor clips")
	ErrDailyLimit  = errors.New("daily sponsor limit reached")
	ErrNoClip      = errors.New("no sponsor clip available")
	ErrEnergyFull  = errors.New("energy is full")
	ErrBadToken    = errors.New("unknown or expired token")
	ErrTooEarly    = errors.New("clip not watched yet")
	ErrAlreadyDone = errors.New("clip already credited")
)

// TooEarly says how long the viewer still has to watch.
type TooEarly struct{ WaitSeconds int }

func (e *TooEarly) Error() string        { return ErrTooEarly.Error() }
func (e *TooEarly) Is(target error) bool { return target == ErrTooEarly }

// Viewer resolves whose energy a request uses (see identity.Handlers.Viewer).
type Viewer func(w http.ResponseWriter, r *http.Request, create bool) (economy.Owner, error)

type Service struct {
	pool     *pgxpool.Pool
	q        *store.Queries
	settings *economy.Settings
	log      *slog.Logger
	now      func() time.Time
}

type Options struct {
	Pool     *pgxpool.Pool
	Settings *economy.Settings
	Log      *slog.Logger
	Now      func() time.Time
}

func NewService(o Options) *Service {
	s := &Service{pool: o.Pool, q: store.New(o.Pool), settings: o.Settings, log: o.Log, now: o.Now}
	if s.now == nil {
		s.now = time.Now
	}
	return s
}

// Clip is what the client plays.
type Clip struct {
	ID              int64  `json:"id"`
	Title           string `json:"title"`
	VideoURL        string `json:"video_url"`
	HasLink         bool   `json:"has_link"`
	DurationSeconds int32  `json:"duration_seconds"`
}

// Started is a clip the viewer may now watch.
type Started struct {
	Token       string `json:"token"`
	Clip        Clip   `json:"clip"`
	WatchFor    int    `json:"watch_seconds"` // seconds before finish is accepted
	Reward      int    `json:"reward"`
	LeftToday   int    `json:"left_today"` // credits left today, counting this one
	ExpiresInS  int    `json:"expires_in"`
	StartedAtMS int64  `json:"started_at_ms"`
}

// Finished is a credited clip.
type Finished struct {
	Added     int           `json:"added"`
	Energy    economy.State `json:"energy"`
	LeftToday int           `json:"left_today"`
}

func ownerParams(o economy.Owner) (*int64, *int64) {
	var u, g *int64
	if o.IsUser() {
		u = &o.UserID
	} else {
		g = &o.ClusterID
	}
	return u, g
}

// left returns how many clips o may still be credited for today.
func (s *Service) left(ctx context.Context, q *store.Queries, cfg economy.Config, o economy.Owner, now time.Time) (int, error) {
	u, g := ownerParams(o)
	since := tz.StartOfDay(now)
	n, err := q.CountSponsorCredits(ctx, store.CountSponsorCreditsParams{Since: &since, UserID: u, GuestClusterID: g})
	return max(0, cfg.Sponsor.Daily-int(n)), err
}

func watchFor(cfg economy.Config, clipSeconds int32) int {
	return max(cfg.Sponsor.MinSeconds, int(clipSeconds))
}

// Start picks a clip for o and issues a token.
func (s *Service) Start(ctx context.Context, o economy.Owner) (Started, error) {
	cfg := s.settings.Get(ctx)
	now := s.now()
	tier, err := economy.OwnerTier(ctx, s.q, o, now)
	if err != nil {
		return Started{}, err
	}
	if tier.Unlimited() {
		return Started{}, ErrNoAds
	}
	left, err := s.left(ctx, s.q, cfg, o, now)
	if err != nil {
		return Started{}, err
	}
	if left == 0 {
		return Started{}, ErrDailyLimit
	}
	st, err := economy.EnergyState(ctx, s.q, cfg, o, now)
	if err != nil {
		return Started{}, err
	}
	if st.Current >= st.Max*cfg.OverflowMultiplier {
		return Started{}, ErrEnergyFull
	}
	c, err := s.q.PickSponsorClip(ctx, store.PickSponsorClipParams{Now: now, DayStart: tz.StartOfDay(now)})
	if errors.Is(err, pgx.ErrNoRows) {
		return Started{}, ErrNoClip
	}
	if err != nil {
		return Started{}, err
	}
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	u, g := ownerParams(o)
	v, err := s.q.InsertSponsorView(ctx, store.InsertSponsorViewParams{
		ClipID: c.ID, UserID: u, GuestClusterID: g, Token: hex.EncodeToString(b), StartedAt: now,
	})
	if err != nil {
		return Started{}, err
	}
	return Started{
		Token: v.Token, Reward: cfg.Sponsor.Reward, LeftToday: left, WatchFor: watchFor(cfg, c.DurationSeconds),
		ExpiresInS: int(tokenTTL.Seconds()), StartedAtMS: now.UnixMilli(),
		Clip: Clip{ID: c.ID, Title: c.Title, VideoURL: c.VideoUrl, HasLink: c.LinkUrl != "", DurationSeconds: c.DurationSeconds},
	}, nil
}

// Finish credits a watched clip once.
func (s *Service) Finish(ctx context.Context, o economy.Owner, token string) (Finished, error) {
	if !o.Valid() || token == "" {
		return Finished{}, ErrBadToken
	}
	cfg := s.settings.Get(ctx)
	now := s.now()
	var out Finished
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := economy.Lock(ctx, q, o); err != nil {
			return err
		}
		v, err := q.GetSponsorViewForUpdate(ctx, token)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrBadToken
		}
		if err != nil {
			return err
		}
		mine := (o.IsUser() && v.UserID != nil && *v.UserID == o.UserID) ||
			(!o.IsUser() && v.GuestClusterID != nil && *v.GuestClusterID == o.ClusterID)
		if !mine || now.Sub(v.StartedAt) > tokenTTL {
			return ErrBadToken
		}
		if v.CreditedAt != nil {
			return ErrAlreadyDone
		}
		if wait := time.Duration(watchFor(cfg, v.DurationSeconds))*time.Second - now.Sub(v.StartedAt); wait > 0 {
			return &TooEarly{WaitSeconds: int(wait.Seconds()) + 1}
		}
		left, err := s.left(ctx, q, cfg, o, now)
		if err != nil {
			return err
		}
		if left == 0 {
			return ErrDailyLimit
		}
		ref := strconv.FormatInt(v.ID, 10)
		st, added, err := economy.GrantEnergy(ctx, q, cfg, o, cfg.Sponsor.Reward, now, economy.Entry{
			Reason: "sponsor_clip", RefType: "sponsor_view", RefID: ref, IdemKey: "sponsor:" + ref,
		})
		if err != nil {
			return err
		}
		if err := q.CreditSponsorView(ctx, store.CreditSponsorViewParams{ID: v.ID, CreditedAt: &now}); err != nil {
			return err
		}
		out = Finished{Added: added, Energy: st, LeftToday: left - 1}
		return nil
	})
	return out, err
}

// Click records a click on the sponsor's link and returns it.
func (s *Service) Click(ctx context.Context, token string) (string, error) {
	id, err := s.q.ClickSponsorView(ctx, token)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrBadToken
	}
	if err != nil {
		return "", err
	}
	c, err := s.q.GetSponsorClip(ctx, id)
	if err != nil {
		return "", err
	}
	return c.LinkUrl, nil
}

type Handlers struct {
	svc    *Service
	viewer Viewer
}

func NewHandlers(svc *Service, viewer Viewer) *Handlers {
	return &Handlers{svc: svc, viewer: viewer}
}

func (h *Handlers) Mount(r chi.Router) {
	r.Post("/sponsor/start", h.start)
	r.Post("/sponsor/finish", h.finish)
	r.Post("/sponsor/click", h.click)
}

type tokenReq struct {
	Token string `json:"token"`
}

func (h *Handlers) start(w http.ResponseWriter, r *http.Request) {
	o, err := h.viewer(w, r, true)
	if err != nil {
		h.fail(w, err)
		return
	}
	out, err := h.svc.Start(r.Context(), o)
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handlers) finish(w http.ResponseWriter, r *http.Request) {
	var req tokenReq
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid payload.")
		return
	}
	o, err := h.viewer(w, r, false)
	if err != nil {
		h.fail(w, err)
		return
	}
	out, err := h.svc.Finish(r.Context(), o, req.Token)
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handlers) click(w http.ResponseWriter, r *http.Request) {
	var req tokenReq
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid payload.")
		return
	}
	link, err := h.svc.Click(r.Context(), req.Token)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"link_url": link})
}

func (h *Handlers) fail(w http.ResponseWriter, err error) {
	var early *TooEarly
	switch {
	case errors.As(err, &early):
		httpx.ErrorDetails(w, http.StatusConflict, "too_early", "Watch the clip to the end.",
			map[string]int{"wait_seconds": early.WaitSeconds})
	case errors.Is(err, ErrNoAds):
		httpx.Error(w, http.StatusConflict, "no_ads", "Subscribers have unlimited energy.")
	case errors.Is(err, ErrDailyLimit):
		httpx.Error(w, http.StatusTooManyRequests, "sponsor_limit", "No more sponsor clips today.")
	case errors.Is(err, ErrNoClip):
		httpx.Error(w, http.StatusNotFound, "no_clip", "No sponsor clip is available right now.")
	case errors.Is(err, ErrEnergyFull):
		httpx.Error(w, http.StatusConflict, "energy_full", "Energy is already full.")
	case errors.Is(err, ErrBadToken):
		httpx.Error(w, http.StatusNotFound, "bad_token", "This clip session is unknown or expired.")
	case errors.Is(err, ErrAlreadyDone):
		httpx.Error(w, http.StatusConflict, "already_credited", "This clip was already rewarded.")
	default:
		h.svc.log.Error("sponsor", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
	}
}
