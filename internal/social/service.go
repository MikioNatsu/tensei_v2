// Package social backs episode comments (likes, reports and the comment
// quests), the news feed and the schedule quest. Comments are keyed by anime
// and episode number, so every dub of an episode shares one thread.
package social

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/avatar"
	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/progress"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

var (
	ErrNotFound    = errors.New("social: not found")
	ErrOwnComment  = errors.New("social: own comment")
	ErrNotAuthor   = errors.New("social: not the author")
	ErrTooMany     = errors.New("social: too many comments")
	ErrBadReason   = errors.New("social: unknown report reason")
	ErrBadBody     = errors.New("social: bad body")
	ErrLevelTooLow = errors.New("social: level too low")
)

// ReportReasons are the reasons a viewer can pick.
var ReportReasons = []string{"spoiler", "spam", "abuse", "other"}

// maxTimestamp caps a comment's video timestamp (a full-length film fits).
const maxTimestamp = 6 * 60 * 60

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
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{pool: o.Pool, q: store.New(o.Pool), settings: o.Settings, looks: o.Looks, game: o.Game, log: o.Log, now: o.Now}
}

// Author is who wrote a comment.
type Author struct {
	ID       int64       `json:"id"`
	Name     string      `json:"name"`
	Username *string     `json:"username"`
	Level    int         `json:"level"`
	Rank     string      `json:"rank"`
	Role     string      `json:"role,omitempty"` // staff only
	VIP      bool        `json:"vip"`
	Look     avatar.Look `json:"look"`
}

type Comment struct {
	ID        int64     `json:"id"`
	Body      string    `json:"body"`
	TsSeconds *int32    `json:"ts_seconds"`
	Spoiler   bool      `json:"spoiler"`
	Likes     int       `json:"likes"`
	Liked     bool      `json:"liked"`
	Mine      bool      `json:"mine"`
	Hidden    bool      `json:"hidden"` // hidden after reports; only the author sees it
	CreatedAt time.Time `json:"created_at"`
	Author    Author    `json:"author"`
}

type Page struct {
	Items      []Comment `json:"items"`
	Total      int64     `json:"total"`
	NextBefore *int64    `json:"next_before"`
}

type ListOpts struct {
	Viewer int64 // 0 for guests
	Top    bool
	Before *int64
	Limit  int
}

// episode resolves an anime slug and episode number to a commentable episode.
func (s *Service) episode(ctx context.Context, slug string, number int32) (int64, error) {
	a, err := s.q.GetAnimeBySlug(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	ok, err := s.q.EpisodeNumberExists(ctx, store.EpisodeNumberExistsParams{AnimeID: a.ID, Number: number})
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, ErrNotFound
	}
	return a.ID, nil
}

// List returns one page of an episode's thread.
func (s *Service) List(ctx context.Context, slug string, number int32, o ListOpts) (Page, error) {
	animeID, err := s.episode(ctx, slug, number)
	if err != nil {
		return Page{}, err
	}
	cfg := s.settings.Get(ctx)
	lim := min(max(o.Limit, 1), 50)
	before := o.Before
	if o.Top {
		before = nil // the top list is one page
	}
	rows, err := s.q.ListComments(ctx, store.ListCommentsParams{
		Now: s.now(), Viewer: o.Viewer, AnimeID: animeID, EpisodeNumber: number, Before: before, Top: o.Top, Lim: int32(lim) + 1,
	})
	if err != nil {
		return Page{}, err
	}
	total, err := s.q.CountComments(ctx, store.CountCommentsParams{AnimeID: animeID, EpisodeNumber: number})
	if err != nil {
		return Page{}, err
	}
	out := Page{Items: []Comment{}, Total: total}
	if len(rows) > lim {
		rows = rows[:lim]
		if !o.Top {
			last := rows[lim-1].ID
			out.NextBefore = &last
		}
	}
	ws := make([]avatar.Wearer, 0, len(rows))
	seen := map[int64]bool{}
	for _, r := range rows {
		if !seen[r.UserID] {
			seen[r.UserID] = true
			ws = append(ws, avatar.Wearer{UserID: r.UserID, Loadout: r.Loadout, VIP: r.Vip})
		}
	}
	looks, err := s.looks.PublicLooks(ctx, s.q, ws)
	if err != nil {
		return Page{}, err
	}
	for _, r := range rows {
		a := Author{ID: r.UserID, Name: r.FirstName, Username: r.Username, Level: int(r.Level),
			Rank: cfg.Game.RankFor(int(r.Level)), VIP: r.Vip, Look: looks[r.UserID]}
		if auth.Role(r.Role).IsStaff() {
			a.Role = r.Role
		}
		out.Items = append(out.Items, Comment{
			ID: r.ID, Body: r.Body, TsSeconds: r.TsSeconds, Spoiler: r.Spoiler, Likes: int(r.Likes), Liked: r.Liked,
			Mine: o.Viewer > 0 && r.UserID == o.Viewer, Hidden: r.Hidden, CreatedAt: r.CreatedAt, Author: a,
		})
	}
	return out, nil
}

type NewComment struct {
	Body      string `json:"body"`
	TsSeconds *int32 `json:"ts_seconds"`
	Spoiler   bool   `json:"spoiler"`
}

type Posted struct {
	ID        int64            `json:"id"`
	CreatedAt time.Time        `json:"created_at"`
	Rewards   progress.Rewards `json:"rewards"`
}

// Invalid carries the limit a rejected comment broke.
type Invalid struct {
	Err   error
	Limit int
}

func (e *Invalid) Error() string { return e.Err.Error() }
func (e *Invalid) Unwrap() error { return e.Err }

// Post adds a comment and pays its XP and quest progress.
func (s *Service) Post(ctx context.Context, userID int64, slug string, number int32, in NewComment) (Posted, error) {
	cfg := s.settings.Get(ctx)
	rules := cfg.Comments
	body := strings.TrimSpace(in.Body)
	if n := utf8.RuneCountInString(body); n == 0 || n > rules.MaxLength {
		return Posted{}, &Invalid{Err: ErrBadBody, Limit: rules.MaxLength}
	}
	if in.TsSeconds != nil && (*in.TsSeconds < 0 || *in.TsSeconds > maxTimestamp) {
		in.TsSeconds = nil
	}
	animeID, err := s.episode(ctx, slug, number)
	if err != nil {
		return Posted{}, err
	}
	u, err := s.q.GetUser(ctx, userID)
	if err != nil {
		return Posted{}, err
	}
	if int(u.Level) < rules.MinLevel {
		return Posted{}, &Invalid{Err: ErrLevelTooLow, Limit: rules.MinLevel}
	}
	now := s.now()
	recent, err := s.q.CountUserCommentsSince(ctx, store.CountUserCommentsSinceParams{UserID: userID, Since: now.Add(-time.Hour)})
	if err != nil {
		return Posted{}, err
	}
	if recent >= int64(rules.PerHour) {
		return Posted{}, &Invalid{Err: ErrTooMany, Limit: rules.PerHour}
	}
	var out Posted
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := q.InsertComment(ctx, store.InsertCommentParams{
			AnimeID: animeID, EpisodeNumber: number, UserID: userID, Body: body, TsSeconds: in.TsSeconds, Spoiler: in.Spoiler,
		})
		if err != nil {
			return err
		}
		out.ID, out.CreatedAt = row.ID, row.CreatedAt
		out.Rewards, err = s.game.SocialAction(ctx, q, userID, "comment", strconv.FormatInt(row.ID, 10), "comment")
		return err
	})
	return out, err
}

// live loads a comment that is not deleted.
func (s *Service) live(ctx context.Context, id int64) (store.GetCommentRow, error) {
	c, err := s.q.GetComment(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && c.DeletedAt != nil) {
		return c, ErrNotFound
	}
	return c, err
}

// Delete removes the caller's own comment.
func (s *Service) Delete(ctx context.Context, userID, id int64) error {
	c, err := s.live(ctx, id)
	if err != nil {
		return err
	}
	if c.UserID != userID {
		return ErrNotAuthor
	}
	_, err = s.q.SoftDeleteComment(ctx, store.SoftDeleteCommentParams{Actor: &userID, ID: id})
	return err
}

type LikeState struct {
	Likes int  `json:"likes"`
	Liked bool `json:"liked"`
}

// Like sets the caller's like on a comment. Only the first like by each user
// moves the author's "likes received" quest, so unlike/like again pays nothing.
func (s *Service) Like(ctx context.Context, userID, id int64, liked bool) (LikeState, error) {
	c, err := s.live(ctx, id)
	if err != nil {
		return LikeState{}, err
	}
	if c.HiddenAt != nil {
		return LikeState{}, ErrNotFound
	}
	if c.UserID == userID {
		return LikeState{}, ErrOwnComment
	}
	out := LikeState{Likes: int(c.Likes), Liked: liked}
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		delta := 0
		if liked {
			first, err := q.UpsertCommentLike(ctx, store.UpsertCommentLikeParams{CommentID: id, UserID: userID})
			switch {
			case errors.Is(err, pgx.ErrNoRows): // already liked
			case err != nil:
				return err
			default:
				delta = 1
				if first {
					if _, err := s.game.Track(ctx, q, c.UserID, "comment_likes", 1); err != nil {
						return err
					}
				}
			}
		} else {
			n, err := q.DeactivateCommentLike(ctx, store.DeactivateCommentLikeParams{CommentID: id, UserID: userID})
			if err != nil {
				return err
			}
			if n > 0 {
				delta = -1
			}
		}
		if delta == 0 {
			return nil
		}
		likes, err := q.AddCommentLikes(ctx, store.AddCommentLikesParams{Delta: int32(delta), ID: id})
		out.Likes = int(likes)
		return err
	})
	return out, err
}

// Report flags a comment once per user; enough reports hide it until a
// moderator looks, unless a moderator already kept it.
func (s *Service) Report(ctx context.Context, userID, id int64, reason string) error {
	ok := false
	for _, r := range ReportReasons {
		ok = ok || r == reason
	}
	if !ok {
		return ErrBadReason
	}
	c, err := s.live(ctx, id)
	if err != nil {
		return err
	}
	if c.UserID == userID {
		return ErrOwnComment
	}
	hideAfter := s.settings.Get(ctx).Comments.HideAfterReports
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		n, err := q.InsertCommentReport(ctx, store.InsertCommentReportParams{CommentID: id, UserID: userID, Reason: reason})
		if err != nil || n == 0 {
			return err
		}
		_, err = q.AddCommentReport(ctx, store.AddCommentReportParams{HideAfter: int32(hideAfter), ID: id})
		return err
	})
}

// ScheduleSeen moves the "look at today's schedule" quest.
func (s *Service) ScheduleSeen(ctx context.Context, userID int64) ([]progress.QuestProgress, error) {
	var out []progress.QuestProgress
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		out, err = s.game.Track(ctx, s.q.WithTx(tx), userID, "schedule_view", 1)
		return err
	})
	return out, err
}
