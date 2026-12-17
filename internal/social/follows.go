package social

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/progress"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

var (
	ErrBadType  = errors.New("social: unknown follow type")
	ErrBadScore = errors.New("social: score out of range")
)

// Follow types in POST /follow/{type}/{id}.
const (
	FollowStudio = "studio"
	FollowAnime  = "anime"
)

// Score bounds of a rating.
const (
	MinScore = 1
	MaxScore = 10
)

// Studio is one card in the Fandub Guild Hall.
type Studio = store.ListStudiosRow

// StudioPage is GET /studios/{slug}.
type StudioPage struct {
	store.GetStudioBySlugRow
	Anime []store.ListStudioAnimeRow `json:"anime"`
}

// Studios lists the studios that are not archived, most followed first.
func (s *Service) Studios(ctx context.Context) ([]Studio, error) {
	now := s.now()
	return s.q.ListStudios(ctx, now)
}

// Studio loads one studio and the anime it dubbed.
func (s *Service) Studio(ctx context.Context, slug string) (StudioPage, error) {
	st, err := s.q.GetStudioBySlug(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return StudioPage{}, ErrNotFound
	}
	if err != nil {
		return StudioPage{}, err
	}
	anime, err := s.q.ListStudioAnime(ctx, store.ListStudioAnimeParams{FandubID: &st.ID, Now: s.now()})
	if err != nil {
		return StudioPage{}, err
	}
	return StudioPage{GetStudioBySlugRow: st, Anime: anime}, nil
}

// Followed is the answer to a follow or unfollow.
type Followed struct {
	Following bool                     `json:"following"`
	Followers int64                    `json:"followers"`
	Quests    []progress.QuestProgress `json:"quests,omitempty"`
}

// Follow follows a studio or an anime. Following a studio moves the follow
// quest only the first time the user ever follows it.
func (s *Service) Follow(ctx context.Context, userID int64, typ string, id int64) (Followed, error) {
	if err := s.exists(ctx, typ, id); err != nil {
		return Followed{}, err
	}
	out := Followed{Following: true}
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if typ == FollowAnime {
			if err := q.FollowAnime(ctx, store.FollowAnimeParams{UserID: userID, AnimeID: id}); err != nil {
				return err
			}
			n, err := q.CountAnimeFollowers(ctx, id)
			out.Followers = n
			return err
		}
		first, err := q.FollowStudio(ctx, store.FollowStudioParams{UserID: userID, FandubID: id})
		if err != nil {
			return err
		}
		if first {
			if out.Quests, err = s.game.Track(ctx, q, userID, "follow_studio", 1); err != nil {
				return err
			}
		}
		out.Followers, err = q.CountStudioFollowers(ctx, id)
		return err
	})
	return out, err
}

// Unfollow stops following a studio or an anime.
func (s *Service) Unfollow(ctx context.Context, userID int64, typ string, id int64) (Followed, error) {
	if err := s.exists(ctx, typ, id); err != nil {
		return Followed{}, err
	}
	var out Followed
	var err error
	switch typ {
	case FollowStudio:
		if err = s.q.UnfollowStudio(ctx, store.UnfollowStudioParams{UserID: userID, FandubID: id}); err != nil {
			return Followed{}, err
		}
		out.Followers, err = s.q.CountStudioFollowers(ctx, id)
	case FollowAnime:
		if err = s.q.UnfollowAnime(ctx, store.UnfollowAnimeParams{UserID: userID, AnimeID: id}); err != nil {
			return Followed{}, err
		}
		out.Followers, err = s.q.CountAnimeFollowers(ctx, id)
	}
	return out, err
}

func (s *Service) exists(ctx context.Context, typ string, id int64) error {
	var ok bool
	var err error
	switch typ {
	case FollowStudio:
		ok, err = s.q.StudioExists(ctx, id)
	case FollowAnime:
		ok, err = s.q.AnimeExists(ctx, id)
	default:
		return ErrBadType
	}
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// Follows is GET /me/follows: what the user follows, for the profile and the
// follow buttons.
type Follows struct {
	Studios []store.ListFollowedStudiosRow `json:"studios"`
	Anime   []store.ListFollowedAnimeRow   `json:"anime"`
}

func (s *Service) Follows(ctx context.Context, userID int64) (Follows, error) {
	st, err := s.q.ListFollowedStudios(ctx, userID)
	if err != nil {
		return Follows{}, err
	}
	an, err := s.q.ListFollowedAnime(ctx, userID)
	if err != nil {
		return Follows{}, err
	}
	return Follows{Studios: st, Anime: an}, nil
}

// Rating is an anime's average score and how many users rated it.
type Rating struct {
	Avg   float64 `json:"avg"`
	Count int64   `json:"count"`
}

// AnimeState is GET /me/anime/{id}: the viewer's follow and score.
type AnimeState struct {
	Following bool   `json:"following"`
	Score     *int16 `json:"score"`
}

func (s *Service) AnimeState(ctx context.Context, userID, animeID int64) (AnimeState, error) {
	var out AnimeState
	var err error
	if out.Following, err = s.q.FollowsAnime(ctx, store.FollowsAnimeParams{UserID: userID, AnimeID: animeID}); err != nil {
		return out, err
	}
	score, err := s.q.UserRating(ctx, store.UserRatingParams{UserID: userID, AnimeID: animeID})
	if err == nil {
		out.Score = &score
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	return out, nil
}

// Rated is the answer to POST /rate.
type Rated struct {
	Score   int16            `json:"score"`
	Rating  Rating           `json:"rating"`
	Rewards progress.Rewards `json:"rewards"`
}

// Rate sets the user's score for an anime. The first score pays the rating XP
// (capped per day) and moves the rating quest; changing it later pays nothing.
func (s *Service) Rate(ctx context.Context, userID, animeID int64, score int) (Rated, error) {
	if score < MinScore || score > MaxScore {
		return Rated{}, ErrBadScore
	}
	if err := s.exists(ctx, FollowAnime, animeID); err != nil {
		return Rated{}, err
	}
	out := Rated{Score: int16(score)}
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		first, err := q.UpsertRating(ctx, store.UpsertRatingParams{UserID: userID, AnimeID: animeID, Score: int16(score)})
		if err != nil {
			return err
		}
		if first {
			ref := fmt.Sprintf("%d:%d", userID, animeID)
			if out.Rewards, err = s.game.SocialAction(ctx, q, userID, "rating", ref, "rate"); err != nil {
				return err
			}
		}
		r, err := q.AnimeRating(ctx, animeID)
		out.Rating = Rating{Avg: r.Avg, Count: r.Count}
		return err
	})
	return out, err
}
