package admin

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// ---------------------------------------------------------------- news

var newsKinds = []string{"news", "announcement", "release", "review", "guide", "industry"}

// NewsIn is an editable news post. A nil PublishedAt is a draft; a future one
// goes live then.
type NewsIn struct {
	Slug        string     `json:"slug"`
	Kind        string     `json:"kind"`
	TitleUz     string     `json:"title_uz"`
	TitleRu     string     `json:"title_ru"`
	SummaryUz   string     `json:"summary_uz"`
	SummaryRu   string     `json:"summary_ru"`
	BodyUz      string     `json:"body_uz"`
	BodyRu      string     `json:"body_ru"`
	CoverURL    string     `json:"cover_url"`
	AnimeID     *int64     `json:"anime_id"`
	Tags        []string   `json:"tags"`
	SourceName  string     `json:"source_name"`
	SourceURL   string     `json:"source_url"`
	Pinned      bool       `json:"pinned"`
	PublishedAt *time.Time `json:"published_at"`
}

func (in *NewsIn) validate() error {
	in.Slug = strings.TrimSpace(in.Slug)
	if !slugRe.MatchString(in.Slug) || len(in.Slug) > 120 {
		return invalid("slug", "lowercase letters, digits and dashes")
	}
	if !slices.Contains(newsKinds, in.Kind) {
		return invalid("kind", "one of %s", strings.Join(newsKinds, ", "))
	}
	for _, c := range []struct {
		f, v string
		req  bool
		max  int
	}{{"title_uz", in.TitleUz, true, 200}, {"title_ru", in.TitleRu, true, 200},
		{"summary_uz", in.SummaryUz, false, 500}, {"summary_ru", in.SummaryRu, false, 500},
		{"body_uz", in.BodyUz, true, 50000}, {"body_ru", in.BodyRu, false, 50000},
		{"source_name", in.SourceName, false, 120}} {
		if err := text(c.f, c.v, c.req, c.max); err != nil {
			return err
		}
	}
	if err := assetURL("cover_url", in.CoverURL); err != nil {
		return err
	}
	if in.SourceURL != "" && !strings.HasPrefix(in.SourceURL, "https://") && !strings.HasPrefix(in.SourceURL, "http://") {
		return invalid("source_url", "an http(s) URL")
	}
	clean := make([]string, 0, len(in.Tags))
	for _, t := range in.Tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" || slices.Contains(clean, t) {
			continue
		}
		if len([]rune(t)) > 30 {
			return invalid("tags", "each at most 30 characters")
		}
		clean = append(clean, t)
	}
	if len(clean) > 10 {
		return invalid("tags", "at most 10")
	}
	in.Tags = clean
	return nil
}

func (s *Service) SaveNews(ctx context.Context, a Actor, id int64, in NewsIn) (store.NewsPost, error) {
	if err := in.validate(); err != nil {
		return store.NewsPost{}, err
	}
	var out store.NewsPost
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		if id == 0 {
			author := a.ID
			out, err = q.InsertNews(ctx, store.InsertNewsParams{
				Slug: in.Slug, Kind: in.Kind, TitleUz: in.TitleUz, TitleRu: in.TitleRu, SummaryUz: in.SummaryUz,
				SummaryRu: in.SummaryRu, BodyUz: in.BodyUz, BodyRu: in.BodyRu, CoverUrl: in.CoverURL, AnimeID: in.AnimeID,
				Tags: in.Tags, SourceName: in.SourceName, SourceUrl: in.SourceURL, Pinned: in.Pinned,
				PublishedAt: in.PublishedAt, AuthorID: &author,
			})
		} else {
			out, err = q.UpdateNews(ctx, store.UpdateNewsParams{
				ID: id, Slug: in.Slug, Kind: in.Kind, TitleUz: in.TitleUz, TitleRu: in.TitleRu, SummaryUz: in.SummaryUz,
				SummaryRu: in.SummaryRu, BodyUz: in.BodyUz, BodyRu: in.BodyRu, CoverUrl: in.CoverURL, AnimeID: in.AnimeID,
				Tags: in.Tags, SourceName: in.SourceName, SourceUrl: in.SourceURL, Pinned: in.Pinned, PublishedAt: in.PublishedAt,
			})
		}
		if err != nil {
			return err
		}
		return audit(ctx, q, a, "news.save", "news_post", out.ID,
			map[string]any{"slug": in.Slug, "published": in.PublishedAt != nil, "pinned": in.Pinned})
	})
	return out, err
}

func (s *Service) DeleteNews(ctx context.Context, a Actor, id int64) error {
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		cur, err := q.AdminGetNews(ctx, id)
		if err != nil {
			return err
		}
		if _, err := q.DeleteNews(ctx, id); err != nil {
			return err
		}
		return audit(ctx, q, a, "news.delete", "news_post", id, map[string]string{"slug": cur.Slug})
	})
}

func (h *Handlers) listNews(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	page := queryInt(r, "page", 1, 1, 1000)
	limit := queryInt(r, "limit", 30, 1, 100)
	rows, err := h.svc.q.AdminListNews(r.Context(), store.AdminListNewsParams{Q: q, Off: int32((page - 1) * limit), Lim: int32(limit)})
	if err != nil {
		h.fail(w, err)
		return
	}
	total, err := h.svc.q.AdminCountNews(r.Context(), q)
	if err != nil {
		h.fail(w, err)
		return
	}
	if rows == nil {
		rows = []store.AdminListNewsRow{}
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows, "total": total, "page": page, "limit": limit})
}

func (h *Handlers) getNews(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	n, err := h.svc.q.AdminGetNews(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, n)
}

func (h *Handlers) createNews(w http.ResponseWriter, r *http.Request) { h.saveNews(w, r, 0) }

func (h *Handlers) updateNews(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	h.saveNews(w, r, id)
}

func (h *Handlers) saveNews(w http.ResponseWriter, r *http.Request, id int64) {
	var in NewsIn
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.SaveNews(r.Context(), h.actor(r), id, in)
	if err != nil {
		h.fail(w, err)
		return
	}
	status := http.StatusOK
	if id == 0 {
		status = http.StatusCreated
	}
	httpx.JSON(w, status, out)
}

func (h *Handlers) deleteNews(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	if err := h.svc.DeleteNews(r.Context(), h.actor(r), id); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- next episode

type NextEpisodeIn struct {
	Number *int32     `json:"next_episode_number"`
	At     *time.Time `json:"next_episode_at"`
}

// SetNextEpisode types the next episode for the schedule; both empty clears it.
func (s *Service) SetNextEpisode(ctx context.Context, a Actor, id int64, in NextEpisodeIn) error {
	if (in.Number == nil) != (in.At == nil) {
		return invalid("next_episode_at", "set both the number and the time, or neither")
	}
	if in.Number != nil && (*in.Number < 1 || *in.Number > 5000) {
		return invalid("next_episode_number", "1 to 5000")
	}
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		n, err := q.AdminSetNextEpisode(ctx, store.AdminSetNextEpisodeParams{NextNumber: in.Number, NextAt: in.At, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return audit(ctx, q, a, "anime.next_episode", "anime", id, in)
	})
}

func (h *Handlers) setNextEpisode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	var in NextEpisodeIn
	if !decode(w, r, &in) {
		return
	}
	if err := h.svc.SetNextEpisode(r.Context(), h.actor(r), id, in); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- comment moderation

// ModerateComment keeps (shows again and stops auto-hiding), deletes or
// restores a comment.
func (s *Service) ModerateComment(ctx context.Context, a Actor, id int64, action string) error {
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		c, err := q.GetComment(ctx, id)
		if err != nil {
			return err
		}
		var n int64
		switch action {
		case "keep":
			n, err = q.KeepComment(ctx, id)
		case "delete":
			actor := a.ID
			n, err = q.SoftDeleteComment(ctx, store.SoftDeleteCommentParams{Actor: &actor, ID: id})
		case "restore":
			n, err = q.RestoreComment(ctx, id)
		default:
			return invalid("action", "keep, delete or restore")
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrConflict
		}
		return audit(ctx, q, a, "comment."+action, "comment", id,
			map[string]any{"author_id": c.UserID, "reports": c.Reports, "body": truncate(c.Body, 200)})
	})
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func (h *Handlers) listComments(w http.ResponseWriter, r *http.Request) {
	p := store.AdminListCommentsParams{
		Reported: r.URL.Query().Get("filter") != "all",
		Deleted:  r.URL.Query().Get("deleted") == "1",
		Lim:      int32(queryInt(r, "limit", 50, 1, 100)),
	}
	if id, ok := queryID(r, "user"); ok {
		p.UserID = &id
	}
	if id, ok := queryID(r, "anime"); ok {
		p.AnimeID = &id
	}
	if id, ok := queryID(r, "before"); ok {
		p.Before = &id
	}
	rows, err := h.svc.q.AdminListComments(r.Context(), p)
	if err != nil {
		h.fail(w, err)
		return
	}
	if rows == nil {
		rows = []store.AdminListCommentsRow{}
	}
	var next *int64
	if len(rows) == int(p.Lim) {
		last := rows[len(rows)-1].ID
		next = &last
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows, "next_before": next})
}

func (h *Handlers) commentReports(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	rows, err := h.svc.q.ListCommentReports(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	if rows == nil {
		rows = []store.ListCommentReportsRow{}
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

func (h *Handlers) moderateComment(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "id")
		if !ok {
			badID(w)
			return
		}
		if err := h.svc.ModerateComment(r.Context(), h.actor(r), id, action); err != nil {
			h.fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
