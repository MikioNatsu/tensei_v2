package progress

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// StreakState is the 7-day login calendar.
type StreakState struct {
	Day          int              `json:"day"`  // last claimed day of the cycle (0 = none or broken)
	Next         int              `json:"next"` // the day the next claim pays
	ClaimedToday bool             `json:"claimed_today"`
	Run          int              `json:"run"`
	Best         int              `json:"best"`
	Rewards      []economy.Reward `json:"rewards"` // day 1..7
	XPBase       int              `json:"xp_base"`
	XPPerDay     int              `json:"xp_per_day"`
}

var ErrStreakClaimed = errors.New("streak already claimed today")

// dateKey is the Tashkent calendar date as YYYY-MM-DD.
func dateKey(d pgtype.Date) string {
	if !d.Valid {
		return ""
	}
	return d.Time.Format(time.DateOnly)
}

func yesterdayKey(now time.Time) string {
	return tz.DayKey(tz.StartOfDay(now).Add(-12 * time.Hour))
}

// nextDay works out which cycle day a claim made now pays.
func nextDay(st store.Streak, now time.Time) (day, run int, claimedToday bool) {
	last := dateKey(st.LastClaimDate)
	switch last {
	case tz.DayKey(now):
		return int(st.DayIndex)%7 + 1, int(st.Run), true
	case yesterdayKey(now):
		return int(st.DayIndex)%7 + 1, int(st.Run) + 1, false
	}
	return 1, 1, false
}

func (s *Service) streakState(ctx context.Context, q store.Querier, cfg economy.Config, userID int64, now time.Time) (StreakState, error) {
	st, err := q.GetStreak(ctx, userID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return StreakState{}, err
	}
	next, _, today := nextDay(st, now)
	out := StreakState{
		Next: next, ClaimedToday: today, Run: int(st.Run), Best: int(st.Best),
		Rewards: cfg.Game.Streak, XPBase: cfg.Game.XP.DailyLogin, XPPerDay: cfg.Game.XP.StreakDayBonus,
	}
	switch last := dateKey(st.LastClaimDate); {
	case today:
		out.Day = int(st.DayIndex)
	case last == yesterdayKey(now):
		if next > 1 { // after day 7 the calendar starts over
			out.Day = int(st.DayIndex)
		}
	default:
		out.Run = 0 // broken: the next claim restarts at day 1
	}
	return out, nil
}

// StreakClaimed is POST /streak/claim.
type StreakClaimed struct {
	Day     int         `json:"day"`
	Rewards Rewards     `json:"rewards"`
	Streak  StreakState `json:"streak"`
}

// ClaimStreak pays today's login reward once per Tashkent day.
func (s *Service) ClaimStreak(ctx context.Context, userID int64) (StreakClaimed, error) {
	cfg := s.settings.Get(ctx)
	now := s.now()
	var out StreakClaimed
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.EnsureStreak(ctx, userID); err != nil {
			return err
		}
		st, err := q.GetStreakForUpdate(ctx, userID)
		if err != nil {
			return err
		}
		day, run, today := nextDay(st, now)
		if today {
			return ErrStreakClaimed
		}
		date, err := time.Parse(time.DateOnly, tz.DayKey(now))
		if err != nil {
			return err
		}
		if err := q.SaveStreak(ctx, store.SaveStreakParams{
			UserID: userID, DayIndex: int32(day), LastClaimDate: pgtype.Date{Time: date, Valid: true},
			Run: int32(run), Best: max(st.Best, int32(run)),
		}); err != nil {
			return err
		}
		key := tz.DayKey(now)
		out.Day = day
		out.Rewards, err = pay(ctx, q, cfg, userID, cfg.Game.StreakReward(day), "streak", "streak", key,
			fmt.Sprintf("streak:%d:%s", userID, key), now)
		if err != nil {
			return err
		}
		x, err := addXP(ctx, q, cfg, userID, "daily_login", cfg.Game.XP.DailyLogin+cfg.Game.XP.StreakDayBonus*day,
			key, fmt.Sprintf("login:%d:%s", userID, key), now)
		if err != nil {
			return err
		}
		out.Rewards.merge(x)
		moved, err := track(ctx, q, cfg, userID, "daily_claim", 1, now)
		if err != nil {
			return err
		}
		out.Rewards.Quests = moved
		out.Streak, err = s.streakState(ctx, q, cfg, userID, now)
		return err
	})
	return out, err
}
