package progress

import (
	"context"
	"time"

	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// Profile is the character sheet (GET /me/profile).
type Profile struct {
	Summary
	Stats    Stats                    `json:"stats"`
	Genres   []store.GenreStatsRow    `json:"genres"`
	Finished []store.FinishedAnimeRow `json:"finished"`
	Streak   StreakState              `json:"streak"`
	Since    time.Time                `json:"since"` // account created
}

type Stats struct {
	Episodes      int     `json:"episodes"`
	Hours         float64 `json:"hours"`
	AnimeFinished int     `json:"anime_finished"`
	QuestsDone    int     `json:"quests_done"`
}

const (
	profileGenres   = 8
	profileFinished = 12
)

func (s *Service) Profile(ctx context.Context, userID int64) (Profile, error) {
	cfg := s.settings.Get(ctx)
	now := s.now()
	u, err := s.q.GetUser(ctx, userID)
	if err != nil {
		return Profile{}, err
	}
	p := Profile{Summary: summarize(cfg, int(u.Level), u.TotalXp), Since: u.CreatedAt}
	ws, err := s.q.WatchStats(ctx, userID)
	if err != nil {
		return Profile{}, err
	}
	p.Stats.Episodes = int(ws.Episodes)
	p.Stats.Hours = float64(ws.Seconds*10/3600) / 10
	n, err := s.q.CountXPSource(ctx, store.CountXPSourceParams{UserID: userID, Source: "anime_finish"})
	if err != nil {
		return Profile{}, err
	}
	p.Stats.AnimeFinished = int(n)
	if n, err = s.q.CountClaimedQuests(ctx, userID); err != nil {
		return Profile{}, err
	}
	p.Stats.QuestsDone = int(n)
	if p.Genres, err = s.q.GenreStats(ctx, store.GenreStatsParams{UserID: userID, Lim: profileGenres}); err != nil {
		return Profile{}, err
	}
	if p.Finished, err = s.q.FinishedAnime(ctx, store.FinishedAnimeParams{UserID: userID, Lim: profileFinished}); err != nil {
		return Profile{}, err
	}
	if p.Streak, err = s.streakState(ctx, s.q, cfg, userID, now); err != nil {
		return Profile{}, err
	}
	rd, err := s.q.CountReadyQuests(ctx, store.CountReadyQuestsParams{UserID: userID, Day: dayPeriod(now), Week: weekPeriod(now)})
	if err != nil {
		return Profile{}, err
	}
	p.QuestsReady, p.StreakReady = int(rd), !p.Streak.ClaimedToday
	return p, nil
}
