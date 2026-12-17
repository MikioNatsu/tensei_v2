// Package progress is the game layer: XP and levels, Hunter rank, quests, the
// daily login streak, referrals and the profile character sheet. Every number
// comes from economy_config (economy.Game) or the quests table.
package progress

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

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

// LevelUp describes levels gained by one action.
type LevelUp struct {
	From   int      `json:"from"`
	To     int      `json:"to"`
	Rank   string   `json:"rank"`
	RankUp bool     `json:"rank_up"`
	Neon   int      `json:"neon"`            // level-up Neon paid
	Energy int      `json:"energy"`          // energy refilled
	Items  []string `json:"items,omitempty"` // milestone cosmetics granted
}

// Rewards is what one action paid the user; it is shown as toasts.
type Rewards struct {
	XP       int      `json:"xp"`
	Neon     int      `json:"neon"`
	Energy   int      `json:"energy"`
	Crystals int      `json:"crystals"`
	Shards   int      `json:"shards"`
	Level    int      `json:"level,omitempty"`
	LevelUp  *LevelUp `json:"level_up,omitempty"`
	// Episode completion only.
	NeonCapped    bool            `json:"neon_capped,omitempty"`
	AnimeFinished bool            `json:"anime_finished,omitempty"`
	Quests        []QuestProgress `json:"quests,omitempty"`
}

func (r *Rewards) addLevelUp(l *LevelUp) {
	if l == nil {
		return
	}
	if r.LevelUp == nil {
		c := *l
		r.LevelUp = &c
		return
	}
	r.LevelUp.To, r.LevelUp.Rank = l.To, l.Rank
	r.LevelUp.RankUp = r.LevelUp.RankUp || l.RankUp
	r.LevelUp.Neon += l.Neon
	r.LevelUp.Energy += l.Energy
	r.LevelUp.Items = append(r.LevelUp.Items, l.Items...)
}

func (r *Rewards) merge(o Rewards) {
	r.XP += o.XP
	r.Neon += o.Neon
	r.Energy += o.Energy
	r.Crystals += o.Crystals
	r.Shards += o.Shards
	if o.Level > r.Level {
		r.Level = o.Level
	}
	r.addLevelUp(o.LevelUp)
}

// addXP grants base XP (boosted by the user's tier) once per idem key and
// handles level-ups. Call inside a transaction.
func addXP(ctx context.Context, q store.Querier, cfg economy.Config, userID int64, source string, base int, ref, idem string, now time.Time) (Rewards, error) {
	if base <= 0 {
		return Rewards{}, nil
	}
	tier, err := economy.OwnerTier(ctx, q, economy.UserOwner(userID), now)
	if err != nil {
		return Rewards{}, err
	}
	amount := cfg.Game.Boost(tier, base)
	if _, err := q.InsertXPEvent(ctx, store.InsertXPEventParams{
		UserID: userID, Source: source, Base: int32(base), Amount: int32(amount), Ref: ref, IdemKey: idem,
	}); errors.Is(err, pgx.ErrNoRows) {
		return Rewards{}, nil // granted before
	} else if err != nil {
		return Rewards{}, err
	}
	row, err := q.AddUserXP(ctx, store.AddUserXPParams{ID: userID, Amount: int64(amount)})
	if err != nil {
		return Rewards{}, err
	}
	stored := int(row.Level)
	level, _ := cfg.Game.LevelFor(row.TotalXp)
	r := Rewards{XP: amount, Level: max(level, stored)}
	if level > stored {
		lu, err := levelUp(ctx, q, cfg, userID, stored, level, now)
		if err != nil {
			return Rewards{}, err
		}
		r.LevelUp = &lu
	}
	return r, nil
}

// levelUp pays the level rewards for every level in (from, to]: Neon per
// level, milestone cosmetics, a raised max-energy bonus every N levels and one
// energy refill.
func levelUp(ctx context.Context, q store.Querier, cfg economy.Config, userID int64, from, to int, now time.Time) (LevelUp, error) {
	lu := LevelUp{From: from, To: to, Rank: cfg.Game.RankFor(to)}
	lu.RankUp = lu.Rank != cfg.Game.RankFor(from)
	if err := q.SetUserLevel(ctx, store.SetUserLevelParams{ID: userID, Level: int32(to)}); err != nil {
		return LevelUp{}, err
	}
	for l := from + 1; l <= to; l++ {
		n := cfg.Game.LevelUpNeonFor(l)
		if n <= 0 {
			continue
		}
		lv := strconv.Itoa(l)
		_, err := economy.Change(ctx, q, userID, economy.Neon, int64(n), economy.Entry{
			Reason: "level_up", RefType: "level", RefID: lv, IdemKey: fmt.Sprintf("level:%d:%d", userID, l),
		})
		if errors.Is(err, economy.ErrAlreadyApplied) {
			continue
		}
		if err != nil {
			return LevelUp{}, err
		}
		lu.Neon += n
	}
	if cfg.LevelBonusEvery > 0 {
		bonus := min(to/cfg.LevelBonusEvery, cfg.LevelBonusCap)
		if err := q.RaiseEnergyBonusMax(ctx, store.RaiseEnergyBonusMaxParams{UserID: userID, Bonus: int32(bonus)}); err != nil {
			return LevelUp{}, err
		}
	}
	items, err := q.GrantLevelItems(ctx, store.GrantLevelItemsParams{UserID: userID, FromLevel: int32(from), ToLevel: int32(to)})
	if err != nil {
		return LevelUp{}, err
	}
	lu.Items = items
	_, added, err := economy.FillEnergy(ctx, q, cfg, economy.UserOwner(userID), now, economy.Entry{
		Reason: "level_up", RefType: "level", RefID: strconv.Itoa(to), IdemKey: fmt.Sprintf("levelfill:%d:%d", userID, to),
	})
	if err != nil {
		return LevelUp{}, err
	}
	lu.Energy = added
	return lu, nil
}

// pay credits a reward bundle. idem is the base of every ledger/XP idem key,
// so paying the same bundle twice is a no-op. Call inside a transaction.
func pay(ctx context.Context, q store.Querier, cfg economy.Config, userID int64, r economy.Reward, reason, refType, refID, idem string, now time.Time) (Rewards, error) {
	var out Rewards
	en := func(cur string) economy.Entry {
		return economy.Entry{Reason: reason, RefType: refType, RefID: refID, IdemKey: idem + ":" + cur}
	}
	for _, c := range []struct {
		cur economy.Currency
		n   int
		dst *int
	}{{economy.Neon, r.Neon, &out.Neon}, {economy.Crystals, r.Crystals, &out.Crystals}, {economy.Shards, r.Shards, &out.Shards}} {
		if c.n <= 0 {
			continue
		}
		_, err := economy.Change(ctx, q, userID, c.cur, int64(c.n), en(string(c.cur)))
		if errors.Is(err, economy.ErrAlreadyApplied) {
			continue
		}
		if err != nil {
			return Rewards{}, err
		}
		*c.dst = c.n
	}
	if r.Energy > 0 {
		_, added, err := economy.GrantEnergy(ctx, q, cfg, economy.UserOwner(userID), r.Energy, now, en("energy"))
		if err != nil {
			return Rewards{}, err
		}
		out.Energy = added
	}
	if r.XP > 0 {
		x, err := addXP(ctx, q, cfg, userID, reason, r.XP, refType+":"+refID, idem+":xp", now)
		if err != nil {
			return Rewards{}, err
		}
		out.merge(x)
	}
	return out, nil
}

// EpisodeCompleted runs inside the transaction that first marks an episode
// completed: episode XP and capped Neon (once per anime + number, so a second
// dub pays nothing), the anime-finished bonus, quest progress and referral
// qualification.
func (s *Service) EpisodeCompleted(ctx context.Context, q store.Querier, userID int64, e store.GetEpisodeRow, now time.Time) (any, error) {
	cfg := s.settings.Get(ctx)
	g := cfg.Game
	key := fmt.Sprintf("ep:%d:%d:%d", userID, e.AnimeID, e.Number)
	ref := fmt.Sprintf("%d:%d", e.AnimeID, e.Number)

	var out Rewards
	x, err := addXP(ctx, q, cfg, userID, "episode_complete", g.XP.EpisodeComplete, ref, key, now)
	if err != nil {
		return nil, err
	}
	if x.XP == 0 && g.XP.EpisodeComplete > 0 {
		return nil, nil // this episode number was rewarded before (another dub)
	}
	out.merge(x)

	// Watching Neon, capped per Tashkent day.
	got, err := q.SumLedgerSince(ctx, store.SumLedgerSinceParams{
		UserID: &userID, Currency: string(economy.Neon), Reason: "episode_complete", Since: tz.StartOfDay(now),
	})
	if err != nil {
		return nil, err
	}
	if n := min(int64(g.NeonEpisode), int64(g.NeonDailyCap)-got); n > 0 {
		if _, err := economy.Change(ctx, q, userID, economy.Neon, n, economy.Entry{
			Reason: "episode_complete", RefType: "episode", RefID: ref, IdemKey: key + ":neon",
		}); err != nil && !errors.Is(err, economy.ErrAlreadyApplied) {
			return nil, err
		} else if err == nil {
			out.Neon += int(n)
		}
		out.NeonCapped = n < int64(g.NeonEpisode)
	} else {
		out.NeonCapped = true
	}

	moved, err := track(ctx, q, cfg, userID, "watch_episode", 1, now)
	if err != nil {
		return nil, err
	}
	out.Quests = append(out.Quests, moved...)

	if e.FandubID != nil {
		follows, err := q.FollowsStudio(ctx, store.FollowsStudioParams{UserID: userID, FandubID: *e.FandubID})
		if err != nil {
			return nil, err
		}
		if follows {
			moved, err := track(ctx, q, cfg, userID, "watch_followed", 1, now)
			if err != nil {
				return nil, err
			}
			out.Quests = append(out.Quests, moved...)
		}
	}

	fresh, err := q.CountNewGenres(ctx, store.CountNewGenresParams{
		AnimeID: e.AnimeID, UserID: userID, Since: tz.StartOfWeek(now), EpisodeID: e.ID,
	})
	if err != nil {
		return nil, err
	}
	if fresh > 0 {
		moved, err := track(ctx, q, cfg, userID, "new_genre", 1, now)
		if err != nil {
			return nil, err
		}
		out.Quests = append(out.Quests, moved...)
	}

	c, err := q.AnimeCompletion(ctx, store.AnimeCompletionParams{Now: now, UserID: userID, AnimeID: e.AnimeID})
	if err != nil {
		return nil, err
	}
	if c.Status == "finished" && c.Released > 0 && c.Completed >= c.Released {
		aid := strconv.FormatInt(e.AnimeID, 10)
		x, err := addXP(ctx, q, cfg, userID, "anime_finish", g.XP.AnimeFinish, aid, fmt.Sprintf("anime:%d:%d", userID, e.AnimeID), now)
		if err != nil {
			return nil, err
		}
		if x.XP > 0 {
			out.AnimeFinished = true
			out.merge(x)
			moved, err := track(ctx, q, cfg, userID, "finish_anime", 1, now)
			if err != nil {
				return nil, err
			}
			out.Quests = append(out.Quests, moved...)
		}
	}

	friend, err := qualifyReferral(ctx, q, cfg, userID, now)
	if err != nil {
		return nil, err
	}
	out.merge(friend)
	return out, nil
}

// Summary is the game part of GET /me, shown in the HUD.
type Summary struct {
	Level       int    `json:"level"`
	Rank        string `json:"rank"`
	TotalXP     int64  `json:"total_xp"`
	XPInto      int64  `json:"xp_into"` // XP collected inside the current level
	XPNext      int64  `json:"xp_next"` // XP the current level needs
	QuestsReady int    `json:"quests_ready"`
	StreakReady bool   `json:"streak_ready"`
}

func summarize(cfg economy.Config, level int, totalXP int64) Summary {
	l, into := cfg.Game.LevelFor(totalXP)
	if level < l {
		level = l
	}
	s := Summary{Level: level, Rank: cfg.Game.RankFor(level), TotalXP: totalXP, XPNext: cfg.Game.XPToNext(level)}
	if level == l {
		s.XPInto = into
	}
	return s
}

// Summary builds the HUD state of a user.
func (s *Service) Summary(ctx context.Context, userID int64) (any, error) {
	cfg := s.settings.Get(ctx)
	now := s.now()
	u, err := s.q.GetUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := summarize(cfg, int(u.Level), u.TotalXp)
	n, err := s.q.CountReadyQuests(ctx, store.CountReadyQuestsParams{UserID: userID, Day: dayPeriod(now), Week: weekPeriod(now)})
	if err != nil {
		return nil, err
	}
	out.QuestsReady = int(n)
	st, err := s.streakState(ctx, s.q, cfg, userID, now)
	if err != nil {
		return nil, err
	}
	out.StreakReady = !st.ClaimedToday
	return out, nil
}
