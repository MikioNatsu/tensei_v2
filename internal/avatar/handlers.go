package avatar

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
)

type Handlers struct {
	svc *Service
}

func NewHandlers(svc *Service) *Handlers { return &Handlers{svc: svc} }

func (h *Handlers) Mount(r chi.Router) {
	r.Get("/items", h.items)
	r.Get("/shop", h.shop)
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireUser)
		r.Post("/shop/buy", h.buy)
		r.Post("/shop/redeem", h.redeem)
		r.Get("/me/avatar", h.avatar)
		r.Put("/me/avatar", h.save)
	})
}

func (h *Handlers) fail(w http.ResponseWriter, err error) {
	var (
		funds  *economy.NotEnoughFunds
		locked *LockedError
	)
	switch {
	case errors.As(err, &funds):
		code := map[economy.Currency]string{
			economy.Neon: "not_enough_neon", economy.Crystals: "not_enough_crystals", economy.Shards: "not_enough_shards",
		}[funds.Currency]
		httpx.ErrorDetails(w, http.StatusPaymentRequired, code, "Not enough funds.",
			map[string]any{"need": funds.Need, "have": funds.Have})
	case errors.As(err, &locked):
		httpx.ErrorDetails(w, http.StatusForbidden, "item_locked", "You do not own this item.", map[string]any{"key": locked.Key})
	case errors.Is(err, ErrNoItem):
		httpx.Error(w, http.StatusNotFound, "item_not_found", "No such item.")
	case errors.Is(err, ErrNotForSale):
		httpx.Error(w, http.StatusConflict, "not_for_sale", "This item is not on sale.")
	case errors.Is(err, ErrOwned):
		httpx.Error(w, http.StatusConflict, "already_owned", "You already own this item.")
	case errors.Is(err, ErrBadLoadout):
		httpx.Error(w, http.StatusBadRequest, "bad_loadout", "That outfit is not valid.")
	default:
		h.svc.log.Error("avatar", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
	}
}

func (h *Handlers) items(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.Catalog(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handlers) shop(w http.ResponseWriter, r *http.Request) {
	var uid int64
	if u := auth.User(r.Context()); u != nil {
		uid = u.UserID
	}
	v, err := h.svc.Shop(r.Context(), uid)
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, v)
}

type keyBody struct {
	Key string `json:"key"`
}

func (h *Handlers) buy(w http.ResponseWriter, r *http.Request)    { h.acquire(w, r, h.svc.Buy) }
func (h *Handlers) redeem(w http.ResponseWriter, r *http.Request) { h.acquire(w, r, h.svc.Redeem) }

func (h *Handlers) acquire(w http.ResponseWriter, r *http.Request, fn func(context.Context, int64, string) (Purchase, error)) {
	var body keyBody
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid JSON body.")
		return
	}
	if body.Key == "" {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "key is required.")
		return
	}
	p, err := fn(r.Context(), auth.User(r.Context()).UserID, body.Key)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, p)
}

func (h *Handlers) avatar(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.State(r.Context(), auth.User(r.Context()).UserID)
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, st)
}

func (h *Handlers) save(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Loadout Loadout `json:"loadout"`
	}
	if err := httpx.Decode(w, r, &body); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid JSON body.")
		return
	}
	if len(body.Loadout) == 0 {
		httpx.Error(w, http.StatusBadRequest, "bad_loadout", "That outfit is not valid.")
		return
	}
	res, err := h.svc.Save(r.Context(), auth.User(r.Context()).UserID, body.Loadout)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}
