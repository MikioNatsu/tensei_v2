package progress

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

func dayPeriod(now time.Time) string  { return "d:" + tz.DayKey(now) }
func weekPeriod(now time.Time) string { return "w:" + tz.WeekKey(now) }

// QuestProgress is a quest that moved, for the player's toasts.
type QuestProgress struct {
	ID       int32  `json:"id"`
	Kind     string `json:"kind"`
	TitleUz  string `json:"title_uz"`
	TitleRu  string `json:"title_ru"`
	Progress int32  `json:"progress"`
	Goal     int32  `json:"goal"`
	Done     bool   `json:"done"`
}

// Quest is one quest on the quests page.
type Quest struct {
	ID       int32          `json:"id"`
	Kind     string         `json:"kind"` // daily | weekly | chain
	Category string         `json:"category"`
	Type     string         `json:"type"`
	Step     int32          `json:"step,omitempty"`
	TitleUz  string         `json:"title_uz"`
	TitleRu  string         `json:"title_ru"`
	StoryUz  string         `json:"story_uz,omitempty"`
	StoryRu  string         `json:"story_ru,omitempty"`
	Progress int32          `json:"progress"`
	Goal     int32          `json:"goal"`
	Reward   economy.Reward `json:"reward"`
	Done     bool           `json:"done"`
	Claimed  bool           `json:"claimed"`
}

// Board is GET /quests.
type Board struct {
	Daily      []Quest     `json:"daily"`
	Weekly     []Quest     `json:"weekly"`
	Chain      *Quest      `json:"chain"` // the current step; nil once the chain is claimed
	ChainSteps int         `json:"chain_steps"`
	DailyEnds  time.Time   `json:"daily_ends"`
	WeeklyEnds time.Time   `json:"weekly_ends"`
	Streak     StreakState `json:"streak"`
}

// seedFor makes quest picks stable for a user and period, so concurrent
// assignments agree.
func seedFor(userID int64, period string) uint64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d|%s", userID, period)
	return h.Sum64()
}

// pickQuests chooses n quests from pool. Daily picks follow the spec's slots:
// one watch quest, one social or explore quest, then any; a slot with no
// candidate falls back to any.
func pickQuests(pool []store.Quest, n int, seed uint64, daily bool) []store.Quest {
	if n <= 0 || len(pool) == 0 {
		return nil
	}
	rest := make([]store.Quest, len(pool))
	copy(rest, pool)
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	r.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })

	var out []store.Quest
	take := func(ok func(store.Quest) bool) {
		for i, q := range rest {
			if ok(q) {
				out = append(out, q)
				rest = append(rest[:i], rest[i+1:]...)
				return
			}
		}
	}
	if daily {
		take(func(q store.Quest) bool { return q.Category == "watch" })
		if len(out) < n {
			take(func(q store.Quest) bool { return q.Category == "social" || q.Category == "explore" })
		}
	}
	for len(out) < n && len(rest) > 0 {
		out = append(out, rest[0])
		rest = rest[1:]
	}
	return out
}

// forUser drops quests the user can't do yet: watching a followed studio's
// episode needs a followed studio.
func forUser(ctx context.Context, q store.Querier, userID int64, pool []store.Quest) ([]store.Quest, error) {
	out := pool[:0:0]
	follows := int64(-1)
	for _, p := range pool {
		if p.Type == "watch_followed" {
			if follows < 0 {
				n, err := q.CountUserStudioFollows(ctx, userID)
				if err != nil {
					return nil, err
				}
				follows = n
			}
			if follows == 0 {
				continue
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// assign hands out today's and this week's quests if the user has none yet.
func assign(ctx context.Context, q store.Querier, cfg economy.Config, userID int64, now time.Time) error {
	for _, k := range []struct {
		kind, period string
		n            int
	}{
		{"daily", dayPeriod(now), cfg.Game.Quests.Daily},
		{"weekly", weekPeriod(now), cfg.Game.Quests.Weekly},
		{"chain", weekPeriod(now), 1},
	} {
		have, err := q.CountAssignedQuests(ctx, store.CountAssignedQuestsParams{UserID: userID, Period: k.period, Kind: k.kind})
		if err != nil {
			return err
		}
		if have > 0 || k.n == 0 {
			continue
		}
		pool, err := q.ListQuestPool(ctx, store.ListQuestPoolParams{Kind: k.kind, Now: now})
		if err != nil {
			return err
		}
		if pool, err = forUser(ctx, q, userID, pool); err != nil {
			return err
		}
		var picks []store.Quest
		if k.kind == "chain" {
			if len(pool) > 0 {
				picks = pool[:1]
				for _, p := range pool {
					if p.Step < picks[0].Step {
						picks[0] = p
					}
				}
			}
		} else {
			picks = pickQuests(pool, k.n, seedFor(userID, k.period), k.kind == "daily")
		}
		for _, p := range picks {
			if err := q.InsertUserQuest(ctx, store.InsertUserQuestParams{
				UserID: userID, QuestID: p.ID, Period: k.period, Goal: p.Goal,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// track moves every open quest of one type by n. Call inside a transaction.
func track(ctx context.Context, q store.Querier, cfg economy.Config, userID int64, typ string, n int, now time.Time) ([]QuestProgress, error) {
	if err := assign(ctx, q, cfg, userID, now); err != nil {
		return nil, err
	}
	rows, err := q.AdvanceQuests(ctx, store.AdvanceQuestsParams{
		N: int32(n), Now: now, UserID: userID, Type: typ, Day: dayPeriod(now), Week: weekPeriod(now),
	})
	if err != nil {
		return nil, err
	}
	out := make([]QuestProgress, 0, len(rows))
	for _, r := range rows {
		out = append(out, QuestProgress{
			ID: r.QuestID, Kind: r.Kind, TitleUz: r.TitleUz, TitleRu: r.TitleRu,
			Progress: r.Progress, Goal: r.Goal, Done: r.DoneAt != nil,
		})
	}
	return out, nil
}

// Track records a quest event from another module (comments, city, avatar...).
func (s *Service) Track(ctx context.Context, q store.Querier, userID int64, typ string, n int) ([]QuestProgress, error) {
	return track(ctx, q, s.settings.Get(ctx), userID, typ, n, s.now())
}

func decodeReward(raw json.RawMessage) economy.Reward {
	var r economy.Reward
	_ = json.Unmarshal(raw, &r) // a broken reward pays nothing rather than failing the page
	return r
}

// Quests returns the user's quest board, handing out quests first.
func (s *Service) Quests(ctx context.Context, userID int64) (Board, error) {
	cfg := s.settings.Get(ctx)
	now := s.now()
	var rows []store.ListUserQuestsRow
	var steps int
	var streak StreakState
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := assign(ctx, q, cfg, userID, now); err != nil {
			return err
		}
		var err error
		rows, err = q.ListUserQuests(ctx, store.ListUserQuestsParams{UserID: userID, Day: dayPeriod(now), Week: weekPeriod(now)})
		if err != nil {
			return err
		}
		pool, err := q.ListQuestPool(ctx, store.ListQuestPoolParams{Kind: "chain", Now: now})
		steps = len(pool)
		if err != nil {
			return err
		}
		streak, err = s.streakState(ctx, q, cfg, userID, now)
		return err
	})
	if err != nil {
		return Board{}, err
	}
	b := Board{
		Daily: []Quest{}, Weekly: []Quest{}, ChainSteps: steps, Streak: streak,
		DailyEnds:  tz.StartOfDay(now).AddDate(0, 0, 1),
		WeeklyEnds: tz.StartOfWeek(now).AddDate(0, 0, 7),
	}
	for _, r := range rows {
		qu := Quest{
			ID: r.QuestID, Kind: r.Kind, Category: r.Category, Type: r.Type, Step: r.Step,
			TitleUz: r.TitleUz, TitleRu: r.TitleRu, StoryUz: r.StoryUz, StoryRu: r.StoryRu,
			Progress: r.Progress, Goal: r.Goal, Reward: decodeReward(r.Reward),
			Done: r.DoneAt != nil, Claimed: r.ClaimedAt != nil,
		}
		switch r.Kind {
		case "daily":
			b.Daily = append(b.Daily, qu)
		case "weekly":
			b.Weekly = append(b.Weekly, qu)
		case "chain":
			// Steps are listed in order; the current one is the last handed out,
			// unless every step is claimed.
			c := qu
			b.Chain = &c
		}
	}
	if b.Chain != nil && b.Chain.Claimed && int(b.Chain.Step) >= steps {
		b.Chain = nil
	}
	return b, nil
}

var (
	ErrQuestNotReady = errors.New("quest is not finished or already claimed")
)

// Claimed is POST /quests/{id}/claim.
type Claimed struct {
	Rewards Rewards `json:"rewards"`
	Next    *int32  `json:"next_step,omitempty"` // the chain's next quest id
}

// ClaimQuest pays a finished quest once.
func (s *Service) ClaimQuest(ctx context.Context, userID int64, questID int32) (Claimed, error) {
	cfg := s.settings.Get(ctx)
	now := s.now()
	var out Claimed
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := q.ClaimUserQuest(ctx, store.ClaimUserQuestParams{
			Now: now, UserID: userID, QuestID: questID, Day: dayPeriod(now), Week: weekPeriod(now),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrQuestNotReady
		}
		if err != nil {
			return err
		}
		ref := fmt.Sprintf("%d:%s", questID, row.Period)
		out.Rewards, err = pay(ctx, q, cfg, userID, decodeReward(row.Reward), "quest", "quest", ref,
			fmt.Sprintf("quest:%d:%s", userID, ref), now)
		if err != nil {
			return err
		}
		if row.Kind != "chain" {
			return nil
		}
		pool, err := q.ListQuestPool(ctx, store.ListQuestPoolParams{Kind: "chain", Now: now})
		if err != nil {
			return err
		}
		var next *store.Quest
		for i := range pool {
			if pool[i].Step > row.Step && (next == nil || pool[i].Step < next.Step) {
				next = &pool[i]
			}
		}
		if next == nil {
			return nil
		}
		out.Next = &next.ID
		return q.InsertUserQuest(ctx, store.InsertUserQuestParams{UserID: userID, QuestID: next.ID, Period: row.Period, Goal: next.Goal})
	})
	return out, err
}
