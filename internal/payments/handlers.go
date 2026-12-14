package payments

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

const (
	ledgerPageMax = 100
	webhookMax    = 64 << 10
)

// SignatureChecker verifies a webhook signature (InPay's X-InPAY-Signature).
type SignatureChecker interface {
	ValidSignature(body []byte, sig string) bool
}

type Handlers struct {
	svc *Service
	// sig checks webhook signatures when a secret is configured (nil = skip;
	// the outcome always comes from the provider's API anyway).
	sig SignatureChecker
	// origins the buyer may be sent back to after paying; the first is the default.
	origins []string
}

func NewHandlers(svc *Service, sig SignatureChecker, origins []string) *Handlers {
	return &Handlers{svc: svc, sig: sig, origins: origins}
}

func (h *Handlers) Mount(r chi.Router) {
	r.Get("/plans", h.plans)
	r.Post("/payments/inpay/webhook", h.webhook)
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireUser)
		r.Get("/me/wallet", h.wallet)
		r.Get("/me/ledger", h.ledger)
		r.Post("/energy/refill", h.refill)
		r.Post("/crystals/checkout", h.buyCrystals)
		r.Post("/subscribe", h.subscribe)
		r.Get("/payments/{id}", h.payment)
	})
}

// Plans is the price list the shop and recharge screens show.
type Plans struct {
	PaymentsEnabled     bool                  `json:"payments_enabled"`
	CrystalPacks        []economy.CrystalPack `json:"crystal_packs"`
	Subscriptions       []SubPlan             `json:"subscriptions"`
	EarlyUnlockCrystals int                   `json:"early_unlock_crystals"`
	EarlyHours          int                   `json:"early_hours"`
	EpisodeCost         int                   `json:"episode_cost"` // energy, for the Free column
	MaxEnergy           int                   `json:"max_energy"`   // a signed-in free user's bar
	VIPMonthlyCrystals  int                   `json:"vip_monthly_crystals"`
	NeonRefill          economy.NeonRefill    `json:"neon_refill"`
	CrystalRefill       economy.CrystalRefill `json:"crystal_refill"`
	Sponsor             economy.SponsorRule   `json:"sponsor"`
	MonthDays           int                   `json:"month_days"`
}

// SubPlan is one tier and period.
type SubPlan struct {
	Tier     economy.Tier `json:"tier"`
	Months   int          `json:"months"`
	Som      int64        `json:"som"`
	Crystals int64        `json:"crystals"` // 0 = not sold for crystals
}

func (h *Handlers) plans(w http.ResponseWriter, r *http.Request) {
	cfg := h.svc.settings.Get(r.Context())
	out := Plans{
		PaymentsEnabled: h.svc.Enabled(), CrystalPacks: cfg.CrystalPacks,
		EarlyUnlockCrystals: cfg.EarlyUnlockCrystals, EarlyHours: cfg.EarlyHours,
		EpisodeCost: cfg.EpisodeCost, MaxEnergy: cfg.MaxUser, VIPMonthlyCrystals: cfg.VIPMonthlyCrystals,
		NeonRefill: cfg.NeonRefill, CrystalRefill: cfg.CrystalRefill, Sponsor: cfg.Sponsor, MonthDays: cfg.MonthDays,
	}
	for _, t := range []economy.Tier{economy.TierPremium, economy.TierVIP} {
		var months []int
		for m := range cfg.SubPricesSom[t] {
			months = append(months, m)
		}
		slices.Sort(months)
		for _, m := range months {
			som, _ := cfg.SubPricesSom.Price(t, m)
			cr, _ := cfg.SubPricesCrystal.Price(t, m)
			out.Subscriptions = append(out.Subscriptions, SubPlan{Tier: t, Months: m, Som: som, Crystals: cr})
		}
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	httpx.JSON(w, http.StatusOK, out)
}

// Wallet is the signed-in user's money state.
type Wallet struct {
	economy.Balances
	Subscription   economy.Status `json:"subscription"`
	Energy         economy.State  `json:"energy"`
	NeonRefillLeft int            `json:"neon_refill_left"` // today
}

func (h *Handlers) wallet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := auth.User(ctx).UserID
	cfg := h.svc.settings.Get(ctx)
	now := h.svc.now()
	var out Wallet
	err := db.InTx(ctx, h.svc.pool, func(tx pgx.Tx) error {
		q := h.svc.q.WithTx(tx)
		var err error
		if out.Balances, err = economy.GetBalances(ctx, q, uid); err != nil {
			return err
		}
		if out.Subscription, err = economy.UserStatus(ctx, q, uid, now); err != nil {
			return err
		}
		if out.Energy, err = economy.EnergyState(ctx, q, cfg, economy.UserOwner(uid), now); err != nil {
			return err
		}
		used, err := q.CountLedgerSince(ctx, store.CountLedgerSinceParams{
			UserID: &uid, Currency: "energy", Reason: "refill_neon", Since: tz.StartOfDay(now),
		})
		out.NeonRefillLeft = max(0, cfg.NeonRefill.Daily-int(used))
		return err
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handlers) ledger(w http.ResponseWriter, r *http.Request) {
	uid := auth.User(r.Context()).UserID
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > ledgerPageMax {
		limit = 30
	}
	rows, err := h.svc.q.ListLedger(r.Context(), store.ListLedgerParams{UserID: &uid, BeforeID: max(before, 0), Lim: int32(limit)})
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

func (h *Handlers) refill(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind economy.RefillKind `json:"kind"`
	}
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid refill payload.")
		return
	}
	ctx := r.Context()
	cfg := h.svc.settings.Get(ctx)
	var out economy.Refilled
	err := db.InTx(ctx, h.svc.pool, func(tx pgx.Tx) error {
		var err error
		out, err = economy.Refill(ctx, h.svc.q.WithTx(tx), cfg, auth.User(ctx).UserID, req.Kind, h.svc.now())
		return err
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, out)
}

// returnBase picks where the buyer comes back after paying: the requested
// origin when it is one of ours, else the default site.
func (h *Handlers) returnBase(requested string) string {
	requested = strings.TrimRight(requested, "/")
	if requested != "" && slices.Contains(h.origins, requested) {
		return requested
	}
	if len(h.origins) > 0 {
		return h.origins[0]
	}
	return ""
}

func (h *Handlers) buyCrystals(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Pack     string `json:"pack"`
		ReturnTo string `json:"return_to"`
	}
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid checkout payload.")
		return
	}
	p, err := h.svc.BuyCrystals(r.Context(), auth.User(r.Context()).UserID, req.Pack, h.returnBase(req.ReturnTo))
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusCreated, p)
}

func (h *Handlers) subscribe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tier     string `json:"tier"`
		Months   int    `json:"months"`
		Pay      string `json:"pay"` // inpay | crystal
		ReturnTo string `json:"return_to"`
	}
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid subscribe payload.")
		return
	}
	tier, ok := economy.ParseTier(req.Tier)
	if !ok {
		h.fail(w, ErrUnknownPlan)
		return
	}
	res, err := h.svc.Subscribe(r.Context(), auth.User(r.Context()).UserID, tier, req.Months, req.Pay, h.returnBase(req.ReturnTo))
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	status := http.StatusOK
	if res.Payment != nil {
		status = http.StatusCreated
	}
	httpx.JSON(w, status, res)
}

func (h *Handlers) payment(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		h.fail(w, ErrNotFound)
		return
	}
	p, err := h.svc.Get(r.Context(), auth.User(r.Context()).UserID, id)
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, p)
}

// webhook handles the provider's callback. The body only names the order; the
// outcome always comes from the provider's API.
func (h *Handlers) webhook(w http.ResponseWriter, r *http.Request) {
	if !h.svc.Enabled() {
		h.fail(w, ErrUnavailable)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, webhookMax))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Unreadable body.")
		return
	}
	if sig := r.Header.Get("X-InPAY-Signature"); h.sig != nil && sig != "" && !h.sig.ValidSignature(body, sig) {
		httpx.Error(w, http.StatusUnauthorized, "bad_signature", "Invalid signature.")
		return
	}
	var payload map[string]any
	if json.Unmarshal(body, &payload) != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid JSON.")
		return
	}
	id, err := h.svc.FindByRef(r.Context(), WebhookRefs(payload))
	if err != nil {
		h.fail(w, err)
		return
	}
	if err := h.svc.Check(r.Context(), id); err != nil {
		h.svc.log.Error("webhook check", "payment", id, "err", err)
		httpx.Error(w, http.StatusBadGateway, "provider_unreachable", "Could not confirm the payment with the provider.")
		return
	}
	p, err := h.svc.q.GetPayment(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "status": p.Status})
}

func (h *Handlers) fail(w http.ResponseWriter, err error) {
	var funds *economy.NotEnoughFunds
	switch {
	case errors.As(err, &funds):
		code := "not_enough_crystals"
		if funds.Currency == economy.Neon {
			code = "not_enough_neon"
		}
		httpx.ErrorDetails(w, http.StatusPaymentRequired, code, "Not enough funds.",
			map[string]any{"need": funds.Need, "have": funds.Have})
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "payment_not_found", "Payment not found.")
	case errors.Is(err, ErrUnknownPlan):
		httpx.Error(w, http.StatusBadRequest, "unknown_plan", "This plan is not sold.")
	case errors.Is(err, ErrUnavailable):
		httpx.Error(w, http.StatusServiceUnavailable, "payments_unavailable", "Payments are not available right now.")
	case errors.Is(err, ErrProviderDown):
		httpx.Error(w, http.StatusBadGateway, "provider_unreachable", "The payment service did not answer. Try again.")
	case errors.Is(err, economy.ErrUnlimited):
		httpx.Error(w, http.StatusConflict, "unlimited_energy", "Your subscription already has unlimited energy.")
	case errors.Is(err, economy.ErrEnergyFull):
		httpx.Error(w, http.StatusConflict, "energy_full", "Energy is already full.")
	case errors.Is(err, economy.ErrRefillLimit):
		httpx.Error(w, http.StatusTooManyRequests, "refill_limit", "Daily refill limit reached.")
	case errors.Is(err, economy.ErrBadRefill):
		httpx.Error(w, http.StatusBadRequest, "bad_refill", "Unknown refill kind.")
	default:
		h.svc.log.Error("payments", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
	}
}

func private(w http.ResponseWriter) { w.Header().Set("Cache-Control", "private, no-store") }
