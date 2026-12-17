// Package catalog serves the public anime catalog: genres, listings, anime
// pages and the latest episodes. Responses never depend on the viewer, so they
// can be cached; per-viewer unlocks come from the playback module.
package catalog

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

const (
	defaultLimit = 24
	maxLimit     = 48
	maxQuery     = 100
	latestLimit  = 24
)

var (
	kinds    = map[string]bool{"tv": true, "movie": true, "ova": true, "ona": true, "special": true}
	statuses = map[string]bool{"announced": true, "airing": true, "finished": true}
	sorts    = map[string]bool{"new": true, "score": true, "popular": true, "relevance": true}
)

type Handlers struct {
	q   store.Querier
	log *slog.Logger
}

func NewHandlers(q store.Querier, log *slog.Logger) *Handlers {
	return &Handlers{q: q, log: log}
}

func (h *Handlers) Mount(r chi.Router) {
	r.Get("/genres", h.genres)
	r.Get("/anime", h.list)
	r.Get("/anime/{slug}", h.detail)
	r.Get("/episodes/latest", h.latest)
}

func (h *Handlers) genres(w http.ResponseWriter, r *http.Request) {
	gs, err := h.q.ListGenres(r.Context())
	if err != nil {
		h.internal(w, err)
		return
	}
	cache(w, 300)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": gs})
}

// Page is a catalog listing page.
type Page struct {
	Items []Card `json:"items"`
	Total int64  `json:"total"`
	Page  int    `json:"page"`
	Limit int    `json:"limit"`
}

// Card is an anime in a listing.
type Card struct {
	ID            int64    `json:"id"`
	Slug          string   `json:"slug"`
	TitleUz       string   `json:"title_uz"`
	TitleRu       string   `json:"title_ru"`
	TitleOriginal string   `json:"title_original"`
	PosterURL     string   `json:"poster_url"`
	Kind          string   `json:"kind"`
	Status        string   `json:"status"`
	Year          *int32   `json:"year"`
	Season        *string  `json:"season"`
	EpisodesTotal *int32   `json:"episodes_total"`
	Score         *float64 `json:"score"`
	VIPOnly       bool     `json:"vip_only"`
	Views         int64    `json:"views"`
}

// ListParams parses and validates the listing query string.
func ListParams(v map[string][]string) (store.ListAnimeParams, int, string) {
	get := func(k string) string {
		if s := v[k]; len(s) > 0 {
			return strings.TrimSpace(s[0])
		}
		return ""
	}
	p := store.ListAnimeParams{}
	opt := func(k string, allowed map[string]bool) (*string, bool) {
		s := get(k)
		if s == "" {
			return nil, true
		}
		if allowed != nil && !allowed[s] {
			return nil, false
		}
		return &s, true
	}
	var ok bool
	if p.Genre, ok = opt("genre", nil); !ok {
		return p, 0, "genre"
	}
	if p.Kind, ok = opt("kind", kinds); !ok {
		return p, 0, "kind"
	}
	if p.Status, ok = opt("status", statuses); !ok {
		return p, 0, "status"
	}
	if s := get("year"); s != "" {
		y, err := strconv.Atoi(s)
		if err != nil || y < 1950 || y > 2100 {
			return p, 0, "year"
		}
		y32 := int32(y)
		p.Year = &y32
	}
	if s := get("q"); s != "" {
		if len([]rune(s)) > maxQuery {
			return p, 0, "q"
		}
		p.Q = &s
	}
	p.Sort = get("sort")
	switch {
	case p.Sort == "" && p.Q != nil:
		p.Sort = "relevance"
	case p.Sort == "":
		p.Sort = "new"
	case !sorts[p.Sort]:
		return p, 0, "sort"
	}
	limit := defaultLimit
	if s := get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxLimit {
			return p, 0, "limit"
		}
		limit = n
	}
	page := 1
	if s := get("page"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 10_000 {
			return p, 0, "page"
		}
		page = n
	}
	p.Lim = int32(limit)
	p.Off = int32((page - 1) * limit)
	return p, page, ""
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	p, page, bad := ListParams(r.URL.Query())
	if bad != "" {
		httpx.Error(w, http.StatusBadRequest, "bad_param", "Invalid parameter: "+bad+".")
		return
	}
	rows, err := h.q.ListAnime(r.Context(), p)
	if err != nil {
		h.internal(w, err)
		return
	}
	out := Page{Items: make([]Card, 0, len(rows)), Page: page, Limit: int(p.Lim)}
	for _, a := range rows {
		out.Total = a.Total
		out.Items = append(out.Items, Card{ID: a.ID, Slug: a.Slug, TitleUz: a.TitleUz, TitleRu: a.TitleRu,
			TitleOriginal: a.TitleOriginal, PosterURL: a.PosterUrl, Kind: a.Kind, Status: a.Status, Year: a.Year,
			Season: a.Season, EpisodesTotal: a.EpisodesTotal, Score: a.Score, VIPOnly: a.AccessTier == "vip", Views: a.Views})
	}
	cache(w, 60)
	httpx.JSON(w, http.StatusOK, out)
}

// Detail is the anime page.
type Detail struct {
	ID            int64         `json:"id"`
	Slug          string        `json:"slug"`
	TitleUz       string        `json:"title_uz"`
	TitleRu       string        `json:"title_ru"`
	TitleOriginal string        `json:"title_original"`
	SynopsisUz    string        `json:"synopsis_uz"`
	SynopsisRu    string        `json:"synopsis_ru"`
	PosterURL     string        `json:"poster_url"`
	BannerURL     string        `json:"banner_url"`
	Kind          string        `json:"kind"`
	Status        string        `json:"status"`
	Year          *int32        `json:"year"`
	Season        *string       `json:"season"`
	EpisodesTotal *int32        `json:"episodes_total"`
	AgeRating     string        `json:"age_rating"`
	Score         *float64      `json:"score"`
	VIPOnly       bool          `json:"vip_only"`
	Views         int64         `json:"views"`
	Genres        []store.Genre `json:"genres"`
	Episodes      []Number      `json:"episodes"`
	Rating        Rating        `json:"rating"` // site users' scores (Score is the imported one)
}

// Rating is the average of the site's 1-10 scores and how many there are.
type Rating struct {
	Avg   float64 `json:"avg"`
	Count int64   `json:"count"`
}

// Number is one episode number with every dub available for it.
type Number struct {
	Number     int32      `json:"number"`
	Title      string     `json:"title"`
	ReleasedAt *time.Time `json:"released_at"`
	// EarlyUntil: before this time the episode is VIP-early.
	EarlyUntil *time.Time `json:"early_until"`
	Dubs       []Dub      `json:"dubs"`
}

// Dub is one published episode file.
type Dub struct {
	EpisodeID       int64   `json:"episode_id"`
	FandubSlug      *string `json:"fandub_slug"`
	FandubName      *string `json:"fandub_name"`
	DurationSeconds int32   `json:"duration_seconds"`
}

func (h *Handlers) detail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, err := h.q.GetAnimeBySlug(ctx, chi.URLParam(r, "slug"))
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, "anime_not_found", "Anime not found.")
		return
	}
	if err != nil {
		h.internal(w, err)
		return
	}
	genres, err := h.q.GetAnimeGenres(ctx, a.ID)
	if err != nil {
		h.internal(w, err)
		return
	}
	eps, err := h.q.ListAnimeEpisodes(ctx, a.ID)
	if err != nil {
		h.internal(w, err)
		return
	}
	rating, err := h.q.AnimeRating(ctx, a.ID)
	if err != nil {
		h.internal(w, err)
		return
	}
	cache(w, 60)
	httpx.JSON(w, http.StatusOK, Detail{
		ID: a.ID, Slug: a.Slug, TitleUz: a.TitleUz, TitleRu: a.TitleRu, TitleOriginal: a.TitleOriginal,
		SynopsisUz: a.SynopsisUz, SynopsisRu: a.SynopsisRu, PosterURL: a.PosterUrl, BannerURL: a.BannerUrl,
		Kind: a.Kind, Status: a.Status, Year: a.Year, Season: a.Season, EpisodesTotal: a.EpisodesTotal,
		AgeRating: a.AgeRating, Score: a.Score, VIPOnly: a.AccessTier == "vip", Views: a.Views,
		Genres: genres, Episodes: GroupEpisodes(eps), Rating: Rating{Avg: rating.Avg, Count: rating.Count},
	})
}

// GroupEpisodes folds rows (ordered by number) into one entry per number. The
// number's release time is its first dub's; its early window is the latest one.
func GroupEpisodes(rows []store.ListAnimeEpisodesRow) []Number {
	out := []Number{}
	for _, e := range rows {
		if len(out) == 0 || out[len(out)-1].Number != e.Number {
			out = append(out, Number{Number: e.Number, Title: e.Title, ReleasedAt: e.ReleasedAt, EarlyUntil: e.EarlyUntil})
		}
		n := &out[len(out)-1]
		if n.Title == "" {
			n.Title = e.Title
		}
		if e.ReleasedAt != nil && (n.ReleasedAt == nil || e.ReleasedAt.Before(*n.ReleasedAt)) {
			n.ReleasedAt = e.ReleasedAt
		}
		if e.EarlyUntil != nil && (n.EarlyUntil == nil || e.EarlyUntil.After(*n.EarlyUntil)) {
			n.EarlyUntil = e.EarlyUntil
		}
		n.Dubs = append(n.Dubs, Dub{EpisodeID: e.ID, FandubSlug: e.FandubSlug, FandubName: e.FandubName, DurationSeconds: e.DurationSeconds})
	}
	return out
}

func (h *Handlers) latest(w http.ResponseWriter, r *http.Request) {
	rows, err := h.q.LatestEpisodes(r.Context(), latestLimit)
	if err != nil {
		h.internal(w, err)
		return
	}
	cache(w, 60)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

func (h *Handlers) internal(w http.ResponseWriter, err error) {
	h.log.Error("catalog", "err", err)
	httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
}

// cache marks a viewer-independent response as cacheable for a short time.
func cache(w http.ResponseWriter, seconds int) {
	w.Header().Set("Cache-Control", "public, max-age="+strconv.Itoa(seconds)+", stale-while-revalidate="+strconv.Itoa(seconds*5))
}
