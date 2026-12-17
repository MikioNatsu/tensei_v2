package social

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// NewsKinds are the kinds of post (news_posts.kind).
var NewsKinds = []string{"news", "announcement", "release", "review", "guide", "industry"}

type NewsAnime struct {
	Slug      string  `json:"slug"`
	TitleUz   string  `json:"title_uz"`
	TitleRu   string  `json:"title_ru"`
	PosterURL *string `json:"poster_url,omitempty"`
}

type NewsCard struct {
	Slug        string     `json:"slug"`
	Kind        string     `json:"kind"`
	TitleUz     string     `json:"title_uz"`
	TitleRu     string     `json:"title_ru"`
	SummaryUz   string     `json:"summary_uz"`
	SummaryRu   string     `json:"summary_ru"`
	CoverURL    string     `json:"cover_url"`
	Tags        []string   `json:"tags"`
	Pinned      bool       `json:"pinned"`
	PublishedAt time.Time  `json:"published_at"`
	Anime       *NewsAnime `json:"anime"`
}

type NewsPost struct {
	NewsCard
	BodyUz     string    `json:"body_uz"` // Markdown
	BodyRu     string    `json:"body_ru"`
	SourceName string    `json:"source_name"`
	SourceURL  string    `json:"source_url"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type NewsPage struct {
	Items []NewsCard `json:"items"`
	Total int64      `json:"total"`
	Page  int        `json:"page"`
	Limit int        `json:"limit"`
}

func tags(t []string) []string {
	if t == nil {
		return []string{}
	}
	return t
}

// News lists published posts, pinned first.
func (s *Service) News(ctx context.Context, kind, anime string, page, limit int) (NewsPage, error) {
	now := s.now()
	limit = min(max(limit, 1), 48)
	page = max(page, 1)
	rows, err := s.q.ListNews(ctx, store.ListNewsParams{Now: now, Kind: kind, AnimeSlug: anime, Off: int32((page - 1) * limit), Lim: int32(limit)})
	if err != nil {
		return NewsPage{}, err
	}
	total, err := s.q.CountNews(ctx, store.CountNewsParams{Now: now, Kind: kind, AnimeSlug: anime})
	if err != nil {
		return NewsPage{}, err
	}
	out := NewsPage{Items: make([]NewsCard, 0, len(rows)), Total: total, Page: page, Limit: limit}
	for _, r := range rows {
		c := NewsCard{Slug: r.Slug, Kind: r.Kind, TitleUz: r.TitleUz, TitleRu: r.TitleRu, SummaryUz: r.SummaryUz,
			SummaryRu: r.SummaryRu, CoverURL: r.CoverUrl, Tags: tags(r.Tags), Pinned: r.Pinned, PublishedAt: r.PublishedAt}
		if r.AnimeSlug != nil {
			c.Anime = &NewsAnime{Slug: *r.AnimeSlug, TitleUz: deref(r.AnimeTitleUz), TitleRu: deref(r.AnimeTitleRu)}
		}
		out.Items = append(out.Items, c)
	}
	return out, nil
}

// NewsPost returns one published post.
func (s *Service) NewsPost(ctx context.Context, slug string) (NewsPost, error) {
	r, err := s.q.GetNews(ctx, store.GetNewsParams{Slug: slug, Now: s.now()})
	if errors.Is(err, pgx.ErrNoRows) {
		return NewsPost{}, ErrNotFound
	}
	if err != nil {
		return NewsPost{}, err
	}
	p := NewsPost{
		NewsCard: NewsCard{Slug: r.Slug, Kind: r.Kind, TitleUz: r.TitleUz, TitleRu: r.TitleRu, SummaryUz: r.SummaryUz,
			SummaryRu: r.SummaryRu, CoverURL: r.CoverUrl, Tags: tags(r.Tags), Pinned: r.Pinned, PublishedAt: r.PublishedAt},
		BodyUz: r.BodyUz, BodyRu: r.BodyRu, SourceName: r.SourceName, SourceURL: r.SourceUrl, UpdatedAt: r.UpdatedAt,
	}
	if r.AnimeSlug != nil {
		p.Anime = &NewsAnime{Slug: *r.AnimeSlug, TitleUz: deref(r.AnimeTitleUz), TitleRu: deref(r.AnimeTitleRu), PosterURL: r.AnimePoster}
	}
	return p, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
