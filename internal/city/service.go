// Package city backs City mode: the ghost avatars of recently active users,
// building visits (they move the city quests) and the audio A/B test's
// session log.
package city

import (
	"context"
	"errors"
	"hash/fnv"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/avatar"
	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/progress"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// Buildings are the doors on the street.
var Buildings = []string{"cinema", "guild", "shop", "bank", "quests", "cafe", "apartment", "newsstand"}

var ErrBadBuilding = errors.New("city: unknown building")

// maxSession caps one reported session (a tab left open overnight).
const maxSession = 4 * 60 * 60

type Service struct {
	pool     *pgxpool.Pool
	q        *store.Queries
	settings *economy.Settings
	looks    *avatar.Service
	game     *progress.Service
	log      *slog.Logger
	now      func() time.Time
}

type Options struct {
	Pool     *pgxpool.Pool
	Settings *economy.Settings
	Looks    *avatar.Service
	Game     *progress.Service
	Log      *slog.Logger
	Now      func() time.Time
}

func NewService(o Options) *Service {
	s := &Service{pool: o.Pool, q: store.New(o.Pool), settings: o.Settings, looks: o.Looks, game: o.Game, log: o.Log, now: o.Now}
	if s.now == nil {
		s.now = time.Now
	}
	return s
}

// Viewer identifies who is in the city: a user, a guest or nobody yet.
type Viewer struct {
	UserID  int64
	GuestID string
}

// AudioGroup splits viewers in half for the music A/B test: "a" starts muted,
// "b" starts the music on the first tap. Stable per user or guest.
func AudioGroup(v Viewer) string {
	key := v.GuestID
	if v.UserID > 0 {
		key = "u:" + strconv.FormatInt(v.UserID, 10)
	} else if key == "" {
		return "a"
	} else {
		key = "g:" + key
	}
	h := fnv.New32a()
	h.Write([]byte(key))
	if h.Sum32()%2 == 0 {
		return "a"
	}
	return "b"
}

// Ghost is another player walking the street.
type Ghost struct {
	ID    int64       `json:"id"`
	Name  string      `json:"name"`
	Level int         `json:"level"`
	Rank  string      `json:"rank"`
	Look  avatar.Look `json:"look"`
}

// View is what the City needs on entry.
type View struct {
	Ghosts     []Ghost  `json:"ghosts"`
	AudioGroup string   `json:"audio_group"`
	Visited    []string `json:"visited"` // buildings entered today (signed-in viewers)
	Buildings  []string `json:"buildings"`
}

// Enter returns the ghosts and the viewer's city state.
func (s *Service) Enter(ctx context.Context, v Viewer) (View, error) {
	cfg := s.settings.Get(ctx)
	now := s.now()
	out := View{Ghosts: []Ghost{}, Visited: []string{}, AudioGroup: AudioGroup(v), Buildings: Buildings}
	if cfg.CityGhosts.Max > 0 {
		rows, err := s.q.ListGhosts(ctx, store.ListGhostsParams{
			Now: now, Since: now.Add(-time.Duration(cfg.CityGhosts.Hours) * time.Hour), Viewer: v.UserID, Lim: int32(cfg.CityGhosts.Max),
		})
		if err != nil {
			return View{}, err
		}
		ws := make([]avatar.Wearer, len(rows))
		for i, r := range rows {
			ws[i] = avatar.Wearer{UserID: r.ID, Loadout: r.Loadout, VIP: r.Vip}
		}
		looks, err := s.looks.PublicLooks(ctx, s.q, ws)
		if err != nil {
			return View{}, err
		}
		for _, r := range rows {
			out.Ghosts = append(out.Ghosts, Ghost{
				ID: r.ID, Name: r.FirstName, Level: int(r.Level), Rank: cfg.Game.RankFor(int(r.Level)), Look: looks[r.ID],
			})
		}
	}
	if v.UserID > 0 {
		visited, err := s.q.ListCityVisits(ctx, store.ListCityVisitsParams{UserID: v.UserID, Day: day(now)})
		if err != nil {
			return View{}, err
		}
		if visited != nil {
			out.Visited = visited
		}
	}
	return out, nil
}

// day is t's Tashkent date.
func day(t time.Time) pgtype.Date {
	d, _ := time.Parse(time.DateOnly, tz.DayKey(t))
	return pgtype.Date{Time: d, Valid: true}
}

// VisitResult is the day's visits and any quest progress the visit made.
type VisitResult struct {
	Visited []string          `json:"visited"`
	New     bool              `json:"new"`
	Rewards *progress.Rewards `json:"rewards,omitempty"`
}

// Visit records that a user entered a building; the first entry of each
// building per Tashkent day moves the city quests.
func (s *Service) Visit(ctx context.Context, userID int64, building string) (VisitResult, error) {
	if !valid(building) {
		return VisitResult{}, ErrBadBuilding
	}
	now := s.now()
	var out VisitResult
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		_, err := q.InsertCityVisit(ctx, store.InsertCityVisitParams{UserID: userID, Day: day(now), Building: building})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return err
		default:
			out.New = true
			if s.game != nil {
				qp, err := s.game.Track(ctx, q, userID, "city_visit", 1)
				if err != nil {
					return err
				}
				if len(qp) > 0 {
					out.Rewards = &progress.Rewards{Quests: qp}
				}
			}
		}
		if out.Visited, err = q.ListCityVisits(ctx, store.ListCityVisitsParams{UserID: userID, Day: day(now)}); err != nil {
			return err
		}
		return nil
	})
	return out, err
}

// Session logs how long a viewer stayed in the city.
func (s *Service) Session(ctx context.Context, v Viewer, seconds int) error {
	if v.UserID == 0 && v.GuestID == "" {
		return nil // nobody to count
	}
	p := store.InsertCitySessionParams{AudioGroup: AudioGroup(v), Seconds: int32(min(max(seconds, 0), maxSession))}
	if v.UserID > 0 {
		p.UserID = &v.UserID
	} else {
		p.GuestID = &v.GuestID
	}
	return s.q.InsertCitySession(ctx, p)
}

func valid(b string) bool {
	for _, x := range Buildings {
		if x == b {
			return true
		}
	}
	return false
}
