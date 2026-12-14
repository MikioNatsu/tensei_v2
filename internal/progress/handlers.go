package progress

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
)

type Handlers struct {
	svc *Service
}

func NewHandlers(svc *Service) *Handlers { return &Handlers{svc: svc} }

func (h *Handlers) Mount(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireUser)
		r.Get("/me/progress", h.progress)
		r.Get("/me/profile", h.profile)
		r.Get("/me/referral", h.referral)
		r.Get("/quests", h.quests)
		r.Post("/quests/{id}/claim", h.claim)
		r.Post("/streak/claim", h.streak)
	})
}

func (h *Handlers) internal(w http.ResponseWriter, err error) {
	h.svc.log.Error("progress", "err", err)
	httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
}

func private(w http.ResponseWriter) { w.Header().Set("Cache-Control", "private, no-store") }

func (h *Handlers) progress(w http.ResponseWriter, r *http.Request) {
	s, err := h.svc.Summary(r.Context(), auth.User(r.Context()).UserID)
	if err != nil {
		h.internal(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, s)
}

func (h *Handlers) profile(w http.ResponseWriter, r *http.Request) {
	p, err := h.svc.Profile(r.Context(), auth.User(r.Context()).UserID)
	if err != nil {
		h.internal(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, p)
}

func (h *Handlers) referral(w http.ResponseWriter, r *http.Request) {
	info, err := h.svc.Referral(r.Context(), auth.User(r.Context()).UserID)
	if err != nil {
		h.internal(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, info)
}

func (h *Handlers) quests(w http.ResponseWriter, r *http.Request) {
	b, err := h.svc.Quests(r.Context(), auth.User(r.Context()).UserID)
	if err != nil {
		h.internal(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, b)
}

func (h *Handlers) claim(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 32)
	if err != nil || id <= 0 {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid quest id.")
		return
	}
	out, err := h.svc.ClaimQuest(r.Context(), auth.User(r.Context()).UserID, int32(id))
	switch {
	case errors.Is(err, ErrQuestNotReady):
		httpx.Error(w, http.StatusConflict, "quest_not_ready", "This quest is not finished or was already claimed.")
	case err != nil:
		h.internal(w, err)
	default:
		httpx.JSON(w, http.StatusOK, out)
	}
}

func (h *Handlers) streak(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ClaimStreak(r.Context(), auth.User(r.Context()).UserID)
	switch {
	case errors.Is(err, ErrStreakClaimed):
		httpx.Error(w, http.StatusConflict, "streak_claimed", "Today's reward was already claimed.")
	case err != nil:
		h.internal(w, err)
	default:
		httpx.JSON(w, http.StatusOK, out)
	}
}
