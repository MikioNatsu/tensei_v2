package playback

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

const continueLimit = 12

// Viewer resolves whose energy a request uses (see identity.Handlers.Viewer).
type Viewer func(w http.ResponseWriter, r *http.Request, create bool) (economy.Owner, error)

type Handlers struct {
	svc    *Service
	viewer Viewer
}

func NewHandlers(svc *Service, viewer Viewer) *Handlers {
	return &Handlers{svc: svc, viewer: viewer}
}

func (h *Handlers) Mount(r chi.Router) {
	r.Get("/anime/{id}/unlocks", h.unlocks)
	r.Get("/episodes/{id}/access", h.access)
	r.Post("/episodes/{id}/unlock", h.unlock)
	r.Get("/episodes/{id}/stream", h.stream)
	r.With(auth.RequireUser).Post("/watch/progress", h.progress)
	r.With(auth.RequireUser).Get("/me/continue", h.continueWatching)
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	return id, err == nil && id > 0
}

// episode loads the {id} episode or writes the error response.
func (h *Handlers) episode(w http.ResponseWriter, r *http.Request) (store.GetEpisodeRow, bool) {
	id, ok := pathID(r)
	if !ok {
		httpx.Error(w, http.StatusNotFound, "episode_not_found", "Episode not found.")
		return store.GetEpisodeRow{}, false
	}
	return h.episodeByID(w, r, id)
}

func (h *Handlers) episodeByID(w http.ResponseWriter, r *http.Request, id int64) (store.GetEpisodeRow, bool) {
	e, err := h.svc.Episode(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return store.GetEpisodeRow{}, false
	}
	return e, true
}

// unlocks lists the viewer's open episode numbers of one anime.
func (h *Handlers) unlocks(w http.ResponseWriter, r *http.Request) {
	animeID, ok := pathID(r)
	if !ok {
		httpx.Error(w, http.StatusNotFound, "anime_not_found", "Anime not found.")
		return
	}
	o, err := h.viewer(w, r, false)
	if err != nil {
		h.fail(w, err)
		return
	}
	rows, err := h.svc.OpenNumbers(r.Context(), o, animeID)
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

func (h *Handlers) access(w http.ResponseWriter, r *http.Request) {
	e, ok := h.episode(w, r)
	if !ok {
		return
	}
	o, err := h.viewer(w, r, false)
	if err != nil {
		h.fail(w, err)
		return
	}
	acc, err := h.svc.Check(r.Context(), o, e)
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, acc)
}

func (h *Handlers) unlock(w http.ResponseWriter, r *http.Request) {
	e, ok := h.episode(w, r)
	if !ok {
		return
	}
	// A first-time visitor becomes a guest here, with a guest's starting energy.
	o, err := h.viewer(w, r, true)
	if err != nil {
		h.fail(w, err)
		return
	}
	var req struct {
		Pay string `json:"pay"`
	}
	if r.ContentLength != 0 {
		if err := httpx.Decode(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
			httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid unlock payload.")
			return
		}
	}
	u, err := h.svc.Unlock(r.Context(), o, e, req.Pay)
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, u)
}

func (h *Handlers) stream(w http.ResponseWriter, r *http.Request) {
	e, ok := h.episode(w, r)
	if !ok {
		return
	}
	o, err := h.viewer(w, r, false)
	if err != nil {
		h.fail(w, err)
		return
	}
	s, err := h.svc.Stream(r.Context(), o, e)
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, s)
}

type progressReq struct {
	EpisodeID       int64 `json:"episode_id"`
	PositionSeconds int32 `json:"position_seconds"`
	DurationSeconds int32 `json:"duration_seconds"`
}

func (h *Handlers) progress(w http.ResponseWriter, r *http.Request) {
	var req progressReq
	if err := httpx.Decode(w, r, &req); err != nil || req.EpisodeID <= 0 {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid progress payload.")
		return
	}
	e, ok := h.episodeByID(w, r, req.EpisodeID)
	if !ok {
		return
	}
	p, err := h.svc.SaveProgress(r.Context(), auth.User(r.Context()).UserID, e, req.PositionSeconds, req.DurationSeconds)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, p)
}

func (h *Handlers) continueWatching(w http.ResponseWriter, r *http.Request) {
	rows, err := h.svc.ContinueWatching(r.Context(), auth.User(r.Context()).UserID, continueLimit)
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

// fail maps service errors to responses.
func (h *Handlers) fail(w http.ResponseWriter, err error) {
	var short *economy.NotEnoughEnergy
	var funds *economy.NotEnoughFunds
	switch {
	case errors.As(err, &short):
		httpx.ErrorDetails(w, http.StatusPaymentRequired, "not_enough_energy", "Not enough energy.",
			map[string]any{"need": short.Need, "energy": short.State})
	case errors.As(err, &funds):
		httpx.ErrorDetails(w, http.StatusPaymentRequired, "not_enough_crystals", "Not enough crystals.",
			map[string]any{"need": funds.Need, "have": funds.Have})
	case errors.Is(err, ErrLoginRequired):
		httpx.Error(w, http.StatusUnauthorized, "login_required", "Sign in to pay with crystals.")
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "episode_not_found", "Episode not found.")
	case errors.Is(err, ErrVIPOnly):
		httpx.Error(w, http.StatusForbidden, "vip_only", "This title is for VIP members.")
	case errors.Is(err, ErrEarly):
		httpx.Error(w, http.StatusForbidden, "early_access", "This episode is in early access.")
	case errors.Is(err, ErrLocked):
		httpx.Error(w, http.StatusForbidden, "locked", "Unlock this episode first.")
	case errors.Is(err, ErrBadProgress):
		httpx.Error(w, http.StatusBadRequest, "bad_progress", "Invalid position or duration.")
	default:
		h.svc.log.Error("playback", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
	}
}

func private(w http.ResponseWriter) { w.Header().Set("Cache-Control", "private, no-store") }
