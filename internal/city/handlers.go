package city

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
)

type Handlers struct {
	svc *Service
}

func NewHandlers(svc *Service) *Handlers { return &Handlers{svc: svc} }

func (h *Handlers) Mount(r chi.Router) {
	r.Get("/city/ghosts", h.enter)
	r.Post("/city/session", h.session)
	r.With(auth.RequireUser).Post("/city/visit", h.visit)
}

func viewer(r *http.Request) Viewer {
	if u := auth.User(r.Context()); u != nil {
		return Viewer{UserID: u.UserID}
	}
	return Viewer{GuestID: auth.GuestID(r.Context())}
}

func (h *Handlers) internal(w http.ResponseWriter, err error) {
	h.svc.log.Error("city", "err", err)
	httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
}

func (h *Handlers) enter(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Enter(r.Context(), viewer(r))
	if err != nil {
		h.internal(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, v)
}

func (h *Handlers) visit(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Building string `json:"building"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid JSON body.")
		return
	}
	res, err := h.svc.Visit(r.Context(), auth.User(r.Context()).UserID, body.Building)
	if errors.Is(err, ErrBadBuilding) {
		httpx.Error(w, http.StatusBadRequest, "unknown_building", "No such building.")
		return
	}
	if err != nil {
		h.internal(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

// session takes the length of a city visit; sent with sendBeacon on leave.
func (h *Handlers) session(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Seconds int `json:"seconds"`
	}
	if err := httpx.Decode(w, r, &body); err != nil || body.Seconds < 0 {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid JSON body.")
		return
	}
	if err := h.svc.Session(r.Context(), viewer(r), body.Seconds); err != nil {
		h.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
