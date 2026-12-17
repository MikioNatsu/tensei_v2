package yuuki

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
	// Sends re-read the user, so a ban applies at once.
	member := auth.RequireRole(h.roles, func(auth.Role) bool { return true })

	r.With(auth.RequireUser).Get("/yuuki", h.state)
	r.With(member).Post("/yuuki/chat", h.ask)
	r.With(auth.RequireUser).Delete("/yuuki", h.clear)
}

func private(w http.ResponseWriter) { w.Header().Set("Cache-Control", "private, no-store") }

func (h *Handlers) fail(w http.ResponseWriter, err error) {
	var lim *Limited
	switch {
	case errors.Is(err, ErrOff):
		httpx.Error(w, http.StatusServiceUnavailable, "yuuki_off", "Yuuki is not available right now.")
	case errors.Is(err, ErrBusy):
		httpx.Error(w, http.StatusServiceUnavailable, "yuuki_busy", "Yuuki couldn't answer. Try again in a minute.")
	case errors.As(err, &lim) && errors.Is(err, ErrLimit):
		httpx.ErrorDetails(w, http.StatusTooManyRequests, "yuuki_limit", "No more questions today.", map[string]int{"limit": lim.Limit})
	case errors.As(err, &lim) && errors.Is(err, ErrBadBody):
		httpx.ErrorDetails(w, http.StatusBadRequest, "bad_body", "The message is empty or too long.", map[string]int{"max_length": lim.Limit})
	default:
		h.svc.log.Error("yuuki", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
	}
}

func (h *Handlers) state(w http.ResponseWriter, r *http.Request) {
	var before *int64
	if v, err := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64); err == nil && v > 0 {
		before = &v
	}
	st, err := h.svc.State(r.Context(), auth.User(r.Context()).UserID, before)
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, st)
}

func (h *Handlers) ask(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Message string `json:"message"`
		Lang    string `json:"lang"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid JSON body.")
		return
	}
	out, err := h.svc.Ask(r.Context(), auth.User(r.Context()).UserID, in.Message, in.Lang)
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handlers) clear(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Clear(r.Context(), auth.User(r.Context()).UserID); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
