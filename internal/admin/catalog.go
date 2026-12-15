package admin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

var (
	slugRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	kinds  = []string{"tv", "movie", "ova", "ona", "special"}
	states = []string{"announced", "airing", "finished"}
	seasns = []string{"winter", "spring", "summer", "fall"}
)

// assetURL accepts an http(s) URL or a site path ("" is allowed).
func assetURL(field, v string) error {
	if v == "" || strings.HasPrefix(v, "/") || strings.HasPrefix(v, "https://") || strings.HasPrefix(v, "http://") {
		if len(v) > 1000 {
			return invalid(field, "too long")
		}
		return nil
	}
	return invalid(field, "must be an http(s) URL or a path")
}

func text(field, v string, required bool, max int) error {
	if required && strings.TrimSpace(v) == "" {
		return invalid(field, "required")
	}
	if len([]rune(v)) > max {
		return invalid(field, "at most %d characters", max)
	}
	return nil
}

// AnimeIn is the editable part of an anime.
type AnimeIn struct {
	Slug          string   `json:"slug"`
	TitleUz       string   `json:"title_uz"`
	TitleRu       string   `json:"title_ru"`
	TitleOriginal string   `json:"title_original"`
	SynopsisUz    string   `json:"synopsis_uz"`
	SynopsisRu    string   `json:"synopsis_ru"`
	PosterURL     string   `json:"poster_url"`
	BannerURL     string   `json:"banner_url"`
	Kind          string   `json:"kind"`
	Status        string   `json:"status"`
	Year          *int32   `json:"year"`
	Season        *string  `json:"season"`
	EpisodesTotal *int32   `json:"episodes_total"`
	AgeRating     string   `json:"age_rating"`
	Score         *float64 `json:"score"`
	AccessTier    string   `json:"access_tier"`
	MalID         *int32   `json:"mal_id"`
	AnilistID     *int32   `json:"anilist_id"`
	GenreIDs      []int32  `json:"genre_ids"`
}

func (in *AnimeIn) validate() error {
	in.Slug = strings.TrimSpace(in.Slug)
	if !slugRe.MatchString(in.Slug) || len(in.Slug) > 100 {
		return invalid("slug", "lowercase letters, digits and dashes")
	}
	for _, c := range []struct {
		f, v string
		req  bool
		max  int
	}{{"title_uz", in.TitleUz, true, 200}, {"title_ru", in.TitleRu, false, 200}, {"title_original", in.TitleOriginal, false, 200},
		{"synopsis_uz", in.SynopsisUz, false, 5000}, {"synopsis_ru", in.SynopsisRu, false, 5000}, {"age_rating", in.AgeRating, false, 20}} {
		if err := text(c.f, c.v, c.req, c.max); err != nil {
			return err
		}
	}
	if err := assetURL("poster_url", in.PosterURL); err != nil {
		return err
	}
	if err := assetURL("banner_url", in.BannerURL); err != nil {
		return err
	}
	if !slices.Contains(kinds, in.Kind) {
		return invalid("kind", "one of %s", strings.Join(kinds, ", "))
	}
	if !slices.Contains(states, in.Status) {
		return invalid("status", "one of %s", strings.Join(states, ", "))
	}
	if in.Season != nil && *in.Season == "" {
		in.Season = nil
	}
	if in.Season != nil && !slices.Contains(seasns, *in.Season) {
		return invalid("season", "one of %s", strings.Join(seasns, ", "))
	}
	if in.Year != nil && (*in.Year < 1950 || *in.Year > 2100) {
		return invalid("year", "between 1950 and 2100")
	}
	if in.EpisodesTotal != nil && *in.EpisodesTotal <= 0 {
		in.EpisodesTotal = nil
	}
	if in.Score != nil && (*in.Score < 0 || *in.Score > 10) {
		return invalid("score", "between 0 and 10")
	}
	if in.AccessTier != "" && in.AccessTier != "vip" {
		return invalid("access_tier", `"" or "vip"`)
	}
	if len(in.GenreIDs) > 20 {
		return invalid("genre_ids", "at most 20")
	}
	return nil
}

// AnimeDetail is an anime with its genres and every episode (any status).
type AnimeDetail struct {
	Anime    store.Anime                  `json:"anime"`
	GenreIDs []int32                      `json:"genre_ids"`
	Episodes []store.AdminListEpisodesRow `json:"episodes"`
}

func (s *Service) Anime(ctx context.Context, id int64) (AnimeDetail, error) {
	a, err := s.q.AdminGetAnime(ctx, id)
	if err != nil {
		return AnimeDetail{}, err
	}
	genres, err := s.q.GetAnimeGenres(ctx, id)
	if err != nil {
		return AnimeDetail{}, err
	}
	eps, err := s.q.AdminListEpisodes(ctx, id)
	if err != nil {
		return AnimeDetail{}, err
	}
	out := AnimeDetail{Anime: a, GenreIDs: []int32{}, Episodes: eps}
	for _, g := range genres {
		out.GenreIDs = append(out.GenreIDs, g.ID)
	}
	return out, nil
}

// SaveAnime creates (id 0) or updates an anime and its genres.
func (s *Service) SaveAnime(ctx context.Context, a Actor, id int64, in AnimeIn) (int64, error) {
	if err := in.validate(); err != nil {
		return 0, err
	}
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		action := "anime.update"
		if id == 0 {
			row, err := q.AdminCreateAnime(ctx, store.AdminCreateAnimeParams{
				Slug: in.Slug, TitleUz: in.TitleUz, TitleRu: in.TitleRu, TitleOriginal: in.TitleOriginal,
				SynopsisUz: in.SynopsisUz, SynopsisRu: in.SynopsisRu, PosterUrl: in.PosterURL, BannerUrl: in.BannerURL,
				Kind: in.Kind, Status: in.Status, Year: in.Year, Season: in.Season, EpisodesTotal: in.EpisodesTotal,
				AgeRating: in.AgeRating, Score: in.Score, AccessTier: in.AccessTier, MalID: in.MalID, AnilistID: in.AnilistID,
			})
			if err != nil {
				return err
			}
			id, action = row.ID, "anime.create"
		} else {
			_, err := q.AdminUpdateAnime(ctx, store.AdminUpdateAnimeParams{
				ID: id, Slug: in.Slug, TitleUz: in.TitleUz, TitleRu: in.TitleRu, TitleOriginal: in.TitleOriginal,
				SynopsisUz: in.SynopsisUz, SynopsisRu: in.SynopsisRu, PosterUrl: in.PosterURL, BannerUrl: in.BannerURL,
				Kind: in.Kind, Status: in.Status, Year: in.Year, Season: in.Season, EpisodesTotal: in.EpisodesTotal,
				AgeRating: in.AgeRating, Score: in.Score, AccessTier: in.AccessTier, MalID: in.MalID, AnilistID: in.AnilistID,
			})
			if err != nil {
				return err
			}
		}
		if err := q.ClearAnimeGenres(ctx, id); err != nil {
			return err
		}
		if len(in.GenreIDs) > 0 {
			if err := q.AddAnimeGenres(ctx, store.AddAnimeGenresParams{AnimeID: id, GenreIds: in.GenreIDs}); err != nil {
				return err
			}
		}
		return audit(ctx, q, a, action, "anime", id, map[string]any{
			"slug": in.Slug, "title": in.TitleUz, "access_tier": in.AccessTier, "genres": in.GenreIDs,
		})
	})
	return id, err
}

func (s *Service) ArchiveAnime(ctx context.Context, a Actor, id int64, archived bool) error {
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		n, err := q.AdminSetAnimeArchived(ctx, store.AdminSetAnimeArchivedParams{ID: id, Archived: archived})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return audit(ctx, q, a, "anime.archive", "anime", id, map[string]bool{"archived": archived})
	})
}

// EpisodeIn is the editable part of an episode.
type EpisodeIn struct {
	FandubID        *int64     `json:"fandub_id"`
	Number          int32      `json:"number"`
	Title           string     `json:"title"`
	HlsURL          string     `json:"hls_url"`
	DurationSeconds int32      `json:"duration_seconds"`
	OpStart         *int32     `json:"op_start"`
	OpEnd           *int32     `json:"op_end"`
	EdStart         *int32     `json:"ed_start"`
	Status          string     `json:"status"` // draft | published
	ReleasedAt      *time.Time `json:"released_at"`
	// Early keeps the episode VIP-only for subs.early_hours after release.
	Early bool `json:"early"`
}

func (in *EpisodeIn) validate() error {
	if in.Number <= 0 || in.Number > 10000 {
		return invalid("number", "a positive number")
	}
	if err := text("title", in.Title, false, 200); err != nil {
		return err
	}
	in.HlsURL = strings.TrimSpace(in.HlsURL)
	if err := assetURL("hls_url", in.HlsURL); err != nil {
		return err
	}
	if in.DurationSeconds < 0 || in.DurationSeconds > 6*3600 {
		return invalid("duration_seconds", "0 to 6 hours")
	}
	for _, m := range []struct {
		f string
		v *int32
	}{{"op_start", in.OpStart}, {"op_end", in.OpEnd}, {"ed_start", in.EdStart}} {
		if m.v != nil && (*m.v < 0 || (in.DurationSeconds > 0 && *m.v > in.DurationSeconds)) {
			return invalid(m.f, "inside the episode")
		}
	}
	if in.OpStart != nil && in.OpEnd != nil && *in.OpEnd <= *in.OpStart {
		return invalid("op_end", "after op_start")
	}
	if in.Status != "draft" && in.Status != "published" {
		return invalid("status", `"draft" or "published"`)
	}
	if in.FandubID != nil && *in.FandubID <= 0 {
		in.FandubID = nil
	}
	return nil
}

// SaveEpisode creates (id 0, animeID set) or updates an episode. Publishing
// needs a video; the release time defaults to now; the early window follows
// the release time.
func (s *Service) SaveEpisode(ctx context.Context, a Actor, animeID, id int64, in EpisodeIn) (store.Episode, error) {
	if err := in.validate(); err != nil {
		return store.Episode{}, err
	}
	cfg := s.settings.Get(ctx)
	now := s.now()
	var out store.Episode
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var cur store.Episode
		if id != 0 {
			var err error
			if cur, err = q.AdminGetEpisodeForUpdate(ctx, id); err != nil {
				return err
			}
			animeID = cur.AnimeID
		} else if _, err := q.AdminGetAnime(ctx, animeID); err != nil {
			return err
		}
		if in.Status == "published" {
			if in.HlsURL == "" {
				return invalid("hls_url", "upload a video or set an HLS URL before publishing")
			}
			if in.ReleasedAt == nil {
				in.ReleasedAt = &now
			}
		}
		var early *time.Time
		if in.Early && in.ReleasedAt != nil {
			t := in.ReleasedAt.Add(time.Duration(cfg.EarlyHours) * time.Hour)
			early = &t
		}
		// A hand-set URL makes the media ready; clearing it resets the state,
		// unless a transcode is running (it will set its own URL).
		state := cur.MediaState
		if id == 0 || in.HlsURL != cur.HlsUrl {
			busy := state == "uploaded" || state == "processing"
			switch {
			case in.HlsURL != "" && !busy:
				state = "ready"
			case in.HlsURL == "" && !busy:
				state = "none"
			}
		}
		var err error
		action := "episode.update"
		if id == 0 {
			action = "episode.create"
			out, err = q.AdminCreateEpisode(ctx, store.AdminCreateEpisodeParams{
				AnimeID: animeID, FandubID: in.FandubID, Number: in.Number, Title: in.Title, HlsUrl: in.HlsURL,
				DurationSeconds: in.DurationSeconds, OpStart: in.OpStart, OpEnd: in.OpEnd, EdStart: in.EdStart,
				Status: in.Status, ReleasedAt: in.ReleasedAt, EarlyUntil: early, MediaState: state,
			})
		} else {
			out, err = q.AdminUpdateEpisode(ctx, store.AdminUpdateEpisodeParams{
				ID: id, FandubID: in.FandubID, Number: in.Number, Title: in.Title, HlsUrl: in.HlsURL,
				DurationSeconds: in.DurationSeconds, OpStart: in.OpStart, OpEnd: in.OpEnd, EdStart: in.EdStart,
				Status: in.Status, ReleasedAt: in.ReleasedAt, EarlyUntil: early, MediaState: state,
			})
		}
		if err != nil {
			return err
		}
		payload := map[string]any{"anime_id": animeID, "number": in.Number, "status": in.Status, "early": in.Early}
		if id != 0 && cur.Status != in.Status {
			payload["was"] = cur.Status
		}
		return audit(ctx, q, a, action, "episode", out.ID, payload)
	})
	return out, err
}

func (s *Service) DeleteEpisode(ctx context.Context, a Actor, id int64) error {
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		e, err := q.AdminGetEpisodeForUpdate(ctx, id)
		if err != nil {
			return err
		}
		n, err := q.AdminDeleteEpisode(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return invalid("status", "unpublish the episode before deleting it")
		}
		return audit(ctx, q, a, "episode.delete", "episode", id, map[string]any{"anime_id": e.AnimeID, "number": e.Number})
	})
}

// ---------------------------------------------------------------- handlers

func (h *Handlers) listAnime(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 30, 1, 100)
	page := queryInt(r, "page", 1, 1, 10000)
	rows, err := h.svc.q.AdminListAnime(r.Context(), store.AdminListAnimeParams{
		Q: optStr(r, "q"), Archived: r.URL.Query().Get("archived") == "1", Lim: int32(limit), Off: int32((page - 1) * limit),
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].Total
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows, "total": total, "page": page, "limit": limit})
}

func (h *Handlers) getAnime(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	out, err := h.svc.Anime(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handlers) createAnime(w http.ResponseWriter, r *http.Request) {
	var in AnimeIn
	if !decode(w, r, &in) {
		return
	}
	id, err := h.svc.SaveAnime(r.Context(), h.actor(r), 0, in)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.writeAnime(w, r, id, http.StatusCreated)
}

func (h *Handlers) updateAnime(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	var in AnimeIn
	if !decode(w, r, &in) {
		return
	}
	if _, err := h.svc.SaveAnime(r.Context(), h.actor(r), id, in); err != nil {
		h.fail(w, err)
		return
	}
	h.writeAnime(w, r, id, http.StatusOK)
}

func (h *Handlers) writeAnime(w http.ResponseWriter, r *http.Request, id int64, status int) {
	out, err := h.svc.Anime(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, status, out)
}

func (h *Handlers) archiveAnime(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	var in struct {
		Archived bool `json:"archived"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := h.svc.ArchiveAnime(r.Context(), h.actor(r), id, in.Archived); err != nil {
		h.fail(w, err)
		return
	}
	h.writeAnime(w, r, id, http.StatusOK)
}

func (h *Handlers) createEpisode(w http.ResponseWriter, r *http.Request) {
	animeID, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	var in EpisodeIn
	if !decode(w, r, &in) {
		return
	}
	e, err := h.svc.SaveEpisode(r.Context(), h.actor(r), animeID, 0, in)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, e)
}

func (h *Handlers) updateEpisode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	var in EpisodeIn
	if !decode(w, r, &in) {
		return
	}
	e, err := h.svc.SaveEpisode(r.Context(), h.actor(r), 0, id, in)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, e)
}

func (h *Handlers) deleteEpisode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	if err := h.svc.DeleteEpisode(r.Context(), h.actor(r), id); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// uploadSource takes the raw video as the request body; the file name comes
// from ?name= (its extension picks the format).
func (h *Handlers) uploadSource(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	if h.svc.media == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "uploads_off", "Video uploads are not configured.")
		return
	}
	if r.ContentLength > h.maxUpload {
		httpx.Error(w, http.StatusRequestEntityTooLarge, "too_large", "The file is too large.")
		return
	}
	body := http.MaxBytesReader(w, r.Body, h.maxUpload)
	e, err := h.svc.media.Upload(r.Context(), id, r.URL.Query().Get("name"), body, r.ContentLength,
		h.actor(r).ID, h.actor(r).IPHash)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		httpx.Error(w, http.StatusRequestEntityTooLarge, "too_large", "The file is too large.")
		return
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	// Drain anything left so the client sees the response.
	_, _ = io.Copy(io.Discard, body)
	httpx.JSON(w, http.StatusAccepted, e)
}

func (h *Handlers) retranscode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	if h.svc.media == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "uploads_off", "Video uploads are not configured.")
		return
	}
	if err := h.svc.media.Retranscode(r.Context(), id); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// ---------------------------------------------------------------- genres

type GenreIn struct {
	Slug   string `json:"slug"`
	NameUz string `json:"name_uz"`
	NameRu string `json:"name_ru"`
}

func (in GenreIn) validate() error {
	if !slugRe.MatchString(in.Slug) || len(in.Slug) > 60 {
		return invalid("slug", "lowercase letters, digits and dashes")
	}
	if err := text("name_uz", in.NameUz, true, 60); err != nil {
		return err
	}
	return text("name_ru", in.NameRu, true, 60)
}

func (h *Handlers) listGenres(w http.ResponseWriter, r *http.Request) {
	rows, err := h.svc.q.ListGenres(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

func (h *Handlers) createGenre(w http.ResponseWriter, r *http.Request) { h.saveGenre(w, r, 0) }

func (h *Handlers) updateGenre(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	h.saveGenre(w, r, int32(id))
}

func (h *Handlers) saveGenre(w http.ResponseWriter, r *http.Request, id int32) {
	var in GenreIn
	if !decode(w, r, &in) {
		return
	}
	if err := in.validate(); err != nil {
		h.fail(w, err)
		return
	}
	a := h.actor(r)
	var out store.Genre
	err := db.InTx(r.Context(), h.svc.pool, func(tx pgx.Tx) error {
		q := h.svc.q.WithTx(tx)
		var err error
		if id == 0 {
			out, err = q.AdminCreateGenre(r.Context(), store.AdminCreateGenreParams{Slug: in.Slug, NameUz: in.NameUz, NameRu: in.NameRu})
		} else {
			out, err = q.AdminUpdateGenre(r.Context(), store.AdminUpdateGenreParams{ID: id, Slug: in.Slug, NameUz: in.NameUz, NameRu: in.NameRu})
		}
		if err != nil {
			return err
		}
		return audit(r.Context(), q, a, "genre.save", "genre", strconv.Itoa(int(out.ID)), in)
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
