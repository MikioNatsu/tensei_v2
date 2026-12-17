package progress

import (
	"context"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// socialXP is the base XP of a social action before the tier boost.
func socialXP(g economy.Game, source string) int {
	switch source {
	case "comment":
		return g.XP.Comment
	case "rating":
		return g.XP.Rating
	case "review":
		return g.XP.Review
	}
	return 0
}

// SocialAction pays the XP for one social action (a comment, a rating), at most
// xp.daily_caps[source] times per Tashkent day, and moves the quests of
// questType. ref identifies the action, so it is never paid twice. Call inside
// a transaction.
func (s *Service) SocialAction(ctx context.Context, q store.Querier, userID int64, source, ref, questType string) (Rewards, error) {
	cfg, now := s.settings.Get(ctx), s.now()
	var r Rewards
	pay := true
	if limit, ok := cfg.Game.XPDailyCaps[source]; ok {
		n, err := q.CountXPEventsSince(ctx, store.CountXPEventsSinceParams{UserID: userID, Source: source, Since: tz.StartOfDay(now)})
		if err != nil {
			return Rewards{}, err
		}
		pay = n < int64(limit)
	}
	if pay {
		got, err := addXP(ctx, q, cfg, userID, source, socialXP(cfg.Game, source), ref, source+":"+ref, now)
		if err != nil {
			return Rewards{}, err
		}
		r = got
	}
	if questType != "" {
		moved, err := track(ctx, q, cfg, userID, questType, 1, now)
		if err != nil {
			return Rewards{}, err
		}
		r.Quests = moved
	}
	return r, nil
}
