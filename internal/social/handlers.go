package social

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

type Handlers struct {
	svc   *Service
	roles auth.RoleSource
}

func NewHandlers(svc *Service) *Handlers {
	return &Handlers{svc: svc, roles: store.Roles{Q: svc.q}}
}

func (h *Handlers) Mount(r chi.Router) {
	// Writes re-read the user, so a ban applies at once.
	member := auth.RequireRole(h.roles, func(auth.Role) bool { return true })

	r.Get("/anime/{slug}/episodes/{number}/comments", h.list)
	r.With(member).Post("/anime/{slug}/episodes/{number}/comments", h.post)
	r.With(member).Delete("/comments/{id}", h.remove)
	r.With(member).Post("/comments/{id}/like", h.like)
	r.With(member).Post("/comments/{id}/report", h.report)
	r.With(auth.RequireUser).Post("/schedule/seen", h.scheduleSeen)

	r.Get("/studios", h.studios)
	r.Get("/studios/{slug}", h.studio)
	r.With(member).Post("/follow/{type}/{id}", h.follow)
	r.With(member).Delete("/follow/{type}/{id}", h.unfollow)
	r.With(auth.RequireUser).Get("/me/follows", h.myFollows)
	r.With(auth.RequireUser).Get("/me/anime/{id}", h.animeState)
	r.With(member).Post("/rate", h.rate)

	r.Get("/news", h.news)
	r.Get("/news/{slug}", h.newsPost)
}

func (h *Handlers) internal(w http.ResponseWriter, err error) {
	h.svc.log.Error("social", "err", err)
	httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
}

func (h *Handlers) fail(w http.ResponseWriter, err error) {
	var bad *Invalid
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "Not found.")
	case errors.Is(err, ErrOwnComment):
		httpx.Error(w, http.StatusForbidden, "own_comment", "You can't do that to your own comment.")
	case errors.Is(err, ErrNotAuthor):
		httpx.Error(w, http.StatusForbidden, "forbidden", "Not allowed.")
	case errors.Is(err, ErrBadType):
		httpx.Error(w, http.StatusBadRequest, "bad_type", "You can follow a studio or an anime.")
	case errors.Is(err, ErrBadScore):
		httpx.ErrorDetails(w, http.StatusBadRequest, "bad_score", "The score is out of range.", map[string]int{"min": MinScore, "max": MaxScore})
	case errors.Is(err, ErrBadReason):
		httpx.Error(w, http.StatusBadRequest, "bad_reason", "Unknown report reason.")
	case errors.As(err, &bad) && errors.Is(err, ErrBadBody):
		httpx.ErrorDetails(w, http.StatusBadRequest, "bad_body", "The comment is empty or too long.", map[string]int{"max_length": bad.Limit})
	case errors.As(err, &bad) && errors.Is(err, ErrLevelTooLow):
		httpx.ErrorDetails(w, http.StatusForbidden, "level_too_low", "Your level is too low to comment.", map[string]int{"min_level": bad.Limit})
	case errors.As(err, &bad) && errors.Is(err, ErrTooMany):
		httpx.ErrorDetails(w, http.StatusTooManyRequests, "too_many_comments", "Too many comments this hour.", map[string]int{"per_hour": bad.Limit})
	default:
		h.internal(w, err)
	}
}

func private(w http.ResponseWriter) { w.Header().Set("Cache-Control", "private, no-store") }

func pathInt(r *http.Request, name string) (int64, bool) {
	v, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	return v, err == nil && v > 0
}

func episodeNumber(r *http.Request) (int32, bool) {
	v, err := strconv.ParseInt(chi.URLParam(r, "number"), 10, 32)
	return int32(v), err == nil && v > 0
}

func badRequest(w http.ResponseWriter) {
	httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid request.")
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	n, ok := episodeNumber(r)
	if !ok {
		badRequest(w)
		return
	}
	qs := r.URL.Query()
	o := ListOpts{Top: qs.Get("sort") == "top", Limit: 20}
	if u := auth.User(r.Context()); u != nil {
		o.Viewer = u.UserID
	}
	if v, err := strconv.Atoi(qs.Get("limit")); err == nil {
		o.Limit = v
	}
	if v, err := strconv.ParseInt(qs.Get("before"), 10, 64); err == nil && v > 0 {
		o.Before = &v
	}
	p, err := h.svc.List(r.Context(), chi.URLParam(r, "slug"), n, o)
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w) // liked/mine differ per viewer
	httpx.JSON(w, http.StatusOK, p)
}

func (h *Handlers) post(w http.ResponseWriter, r *http.Request) {
	n, ok := episodeNumber(r)
	if !ok {
		badRequest(w)
		return
	}
	var in NewComment
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid JSON body.")
		return
	}
	res, err := h.svc.Post(r.Context(), auth.User(r.Context()).UserID, chi.URLParam(r, "slug"), n, in)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, res)
}

func (h *Handlers) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		badRequest(w)
		return
	}
	if err := h.svc.Delete(r.Context(), auth.User(r.Context()).UserID, id); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) like(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		badRequest(w)
		return
	}
	var body struct {
		Liked bool `json:"liked"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid JSON body.")
		return
	}
	res, err := h.svc.Like(r.Context(), auth.User(r.Context()).UserID, id, body.Liked)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

func (h *Handlers) report(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		badRequest(w)
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid JSON body.")
		return
	}
	if err := h.svc.Report(r.Context(), auth.User(r.Context()).UserID, id, body.Reason); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) scheduleSeen(w http.ResponseWriter, r *http.Request) {
	q, err := h.svc.ScheduleSeen(r.Context(), auth.User(r.Context()).UserID)
	if err != nil {
		h.internal(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"quests": q})
}

func (h *Handlers) news(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	page, _ := strconv.Atoi(qs.Get("page"))
	limit, err := strconv.Atoi(qs.Get("limit"))
	if err != nil {
		limit = 12
	}
	p, err := h.svc.News(r.Context(), qs.Get("kind"), qs.Get("anime"), page, limit)
	if err != nil {
		h.internal(w, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	httpx.JSON(w, http.StatusOK, p)
}

func (h *Handlers) newsPost(w http.ResponseWriter, r *http.Request) {
	p, err := h.svc.NewsPost(r.Context(), chi.URLParam(r, "slug"))
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	httpx.JSON(w, http.StatusOK, p)
}
