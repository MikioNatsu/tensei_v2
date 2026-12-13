// Package payments sells crystals and Premium/VIP subscriptions for so'm
// through InPay (or for crystals), and owns the wallet routes: balances, the
// ledger and energy refills.
package payments

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

var (
	ErrNotFound     = errors.New("payment not found")
	ErrUnknownPlan  = errors.New("unknown plan")
	ErrUnavailable  = errors.New("payments are not configured")
	ErrProviderDown = errors.New("payment provider failed")
)

// sweepLimit is how many pending orders one sweep re-checks.
const sweepLimit = 50

type Service struct {
	pool     *pgxpool.Pool
	q        *store.Queries
	settings *economy.Settings
	provider Provider // nil when InPay is not configured
	log      *slog.Logger
	now      func() time.Time
}

type Options struct {
	Pool     *pgxpool.Pool
	Settings *economy.Settings
	Provider Provider
	Log      *slog.Logger
	Now      func() time.Time
}

func NewService(o Options) *Service {
	s := &Service{pool: o.Pool, q: store.New(o.Pool), settings: o.Settings, provider: o.Provider, log: o.Log, now: o.Now}
	if s.now == nil {
		s.now = time.Now
	}
	return s
}

// Enabled reports whether so'm payments are available.
func (s *Service) Enabled() bool { return s.provider != nil }

// Payment is what the buyer sees about an order.
type Payment struct {
	ID        int64      `json:"id"`
	Kind      string     `json:"kind"`
	PlanKey   string     `json:"plan_key"`
	AmountSom int64      `json:"amount_som"`
	Crystals  int32      `json:"crystals"`
	Tier      string     `json:"tier"`
	Months    int32      `json:"months"`
	Status    string     `json:"status"`
	PayURL    string     `json:"pay_url,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	PaidAt    *time.Time `json:"paid_at"`
}

func publicPayment(p store.Payment) Payment {
	out := Payment{ID: p.ID, Kind: p.Kind, PlanKey: p.PlanKey, AmountSom: p.AmountSom, Crystals: p.Crystals,
		Tier: p.Tier, Months: p.Months, Status: p.Status, CreatedAt: p.CreatedAt, PaidAt: p.PaidAt}
	if p.Status == "pending" {
		out.PayURL = p.PayUrl
	}
	return out
}

func orderID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return "t2-" + hex.EncodeToString(b)
}

// checkout records a pending order and asks the provider for a payment page.
// returnURL gets "/payment/<id>" appended.
func (s *Service) checkout(ctx context.Context, p store.InsertPaymentParams, returnBase string) (Payment, error) {
	if s.provider == nil {
		return Payment{}, ErrUnavailable
	}
	p.Provider, p.OrderID = s.provider.Name(), orderID()
	row, err := s.q.InsertPayment(ctx, p)
	if err != nil {
		return Payment{}, err
	}
	inv, err := s.provider.CreateInvoice(ctx, row.AmountSom, row.OrderID, returnBase+"/payment/"+strconv.FormatInt(row.ID, 10))
	if err != nil {
		s.log.Error("create invoice", "payment", row.ID, "err", err)
		if serr := s.q.SettlePayment(ctx, store.SettlePaymentParams{ID: row.ID, Status: "failed", ProviderPayload: []byte("{}")}); serr != nil {
			s.log.Error("mark payment failed", "payment", row.ID, "err", serr)
		}
		return Payment{}, ErrProviderDown
	}
	if err := s.q.SetPaymentInvoice(ctx, store.SetPaymentInvoiceParams{ID: row.ID, ExtID: inv.ExtID, PayUrl: inv.PayURL}); err != nil {
		return Payment{}, err
	}
	row.ExtID, row.PayUrl = inv.ExtID, inv.PayURL
	return publicPayment(row), nil
}

// BuyCrystals starts a crystal pack purchase.
func (s *Service) BuyCrystals(ctx context.Context, userID int64, pack, returnBase string) (Payment, error) {
	pk, ok := s.settings.Get(ctx).Pack(pack)
	if !ok {
		return Payment{}, ErrUnknownPlan
	}
	return s.checkout(ctx, store.InsertPaymentParams{
		UserID: userID, Kind: "crystals", PlanKey: pk.Key, AmountSom: pk.Som, Crystals: int32(pk.Crystals),
	}, returnBase)
}

// SubscribeResult is either a started payment (InPay) or applied time (crystals).
type SubscribeResult struct {
	Payment  *Payment          `json:"payment,omitempty"`
	Applied  *economy.Applied  `json:"applied,omitempty"`
	Balances *economy.Balances `json:"balances,omitempty"`
}

// Subscribe buys months of tier, paid with "inpay" or "crystal".
func (s *Service) Subscribe(ctx context.Context, userID int64, tier economy.Tier, months int, pay, returnBase string) (SubscribeResult, error) {
	cfg := s.settings.Get(ctx)
	planKey := string(tier) + ":" + strconv.Itoa(months)
	switch pay {
	case "inpay":
		som, ok := cfg.SubPricesSom.Price(tier, months)
		if !ok {
			return SubscribeResult{}, ErrUnknownPlan
		}
		p, err := s.checkout(ctx, store.InsertPaymentParams{
			UserID: userID, Kind: "subscription", PlanKey: planKey, AmountSom: som, Tier: string(tier), Months: int32(months),
		}, returnBase)
		if err != nil {
			return SubscribeResult{}, err
		}
		return SubscribeResult{Payment: &p}, nil
	case "crystal":
		price, ok := cfg.SubPricesCrystal.Price(tier, months)
		if !ok {
			return SubscribeResult{}, ErrUnknownPlan
		}
		var out SubscribeResult
		err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
			q := s.q.WithTx(tx)
			if _, err := economy.Change(ctx, q, userID, economy.Crystals, -price, economy.Entry{
				Reason: "subscription", RefType: "plan", RefID: planKey,
			}); err != nil {
				return err
			}
			a, err := economy.ApplySubscription(ctx, q, cfg, userID, economy.SubGrant{
				Tier: tier, Months: months, Source: "crystal", PriceCrystals: int(price),
			}, s.now())
			if err != nil {
				return err
			}
			bal, err := economy.GetBalances(ctx, q, userID)
			out = SubscribeResult{Applied: &a, Balances: &bal}
			return err
		})
		return out, err
	}
	return SubscribeResult{}, ErrUnknownPlan
}

// Get returns a user's payment, first asking the provider when it is pending.
func (s *Service) Get(ctx context.Context, userID, id int64) (Payment, error) {
	p, err := s.q.GetPayment(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && p.UserID != userID) {
		return Payment{}, ErrNotFound
	}
	if err != nil {
		return Payment{}, err
	}
	if p.Status == "pending" && p.ExtID != "" && s.provider != nil {
		if err := s.Check(ctx, p.ID); err != nil {
			s.log.Warn("payment status check", "payment", p.ID, "err", err)
		} else if p, err = s.q.GetPayment(ctx, id); err != nil {
			return Payment{}, err
		}
	}
	return publicPayment(p), nil
}

// FindByRef finds the payment a webhook names.
func (s *Service) FindByRef(ctx context.Context, refs []string) (int64, error) {
	if s.provider == nil {
		return 0, ErrUnavailable
	}
	for _, ref := range refs {
		p, err := s.q.FindPaymentByOrder(ctx, store.FindPaymentByOrderParams{Provider: s.provider.Name(), Ref: ref})
		if err == nil {
			return p.ID, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
	}
	return 0, ErrNotFound
}

// Check asks the provider about a pending payment and settles it.
func (s *Service) Check(ctx context.Context, id int64) error {
	if s.provider == nil {
		return ErrUnavailable
	}
	p, err := s.q.GetPayment(ctx, id)
	if err != nil {
		return err
	}
	if p.Status != "pending" || p.ExtID == "" {
		return nil
	}
	status, payload, err := s.provider.OrderStatus(ctx, p.ExtID)
	if err != nil {
		return err
	}
	return s.settle(ctx, id, status, payload)
}

// settle records the provider's verdict once and, when paid, applies what was
// bought in the same transaction.
func (s *Service) settle(ctx context.Context, id int64, status string, payload map[string]any) error {
	if status == "pending" {
		return nil
	}
	raw, err := json.Marshal(payload)
	if err != nil || payload == nil {
		raw = []byte("{}")
	}
	cfg := s.settings.Get(ctx)
	now := s.now()
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		p, err := q.GetPaymentForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if p.Status != "pending" {
			return nil // settled by a concurrent webhook or sweep
		}
		if status != "paid" {
			return q.SettlePayment(ctx, store.SettlePaymentParams{ID: id, Status: status, ProviderPayload: raw})
		}
		if err := s.fulfil(ctx, q, cfg, p, now); err != nil {
			return err
		}
		s.log.Info("payment paid", "payment", p.ID, "user", p.UserID, "kind", p.Kind, "plan", p.PlanKey, "som", p.AmountSom)
		return q.SettlePayment(ctx, store.SettlePaymentParams{ID: id, Status: "paid", ProviderPayload: raw, PaidAt: &now})
	})
}

func (s *Service) fulfil(ctx context.Context, q *store.Queries, cfg economy.Config, p store.Payment, now time.Time) error {
	ref := strconv.FormatInt(p.ID, 10)
	switch p.Kind {
	case "crystals":
		_, err := economy.Change(ctx, q, p.UserID, economy.Crystals, int64(p.Crystals), economy.Entry{
			Reason: "crystal_pack", RefType: "payment", RefID: ref, IdemKey: "payment:" + ref,
		})
		return err
	case "subscription":
		tier, ok := economy.ParseTier(p.Tier)
		if !ok {
			return fmt.Errorf("payment %d: bad tier %q", p.ID, p.Tier)
		}
		_, err := economy.ApplySubscription(ctx, q, cfg, p.UserID, economy.SubGrant{
			Tier: tier, Months: int(p.Months), Source: "inpay", PaymentID: &p.ID,
		}, now)
		return err
	}
	return fmt.Errorf("payment %d: unknown kind %q", p.ID, p.Kind)
}

// Sweep re-checks recent pending orders with the provider, so a payment is
// applied even when the buyer closed the page and the webhook was lost, then
// expires orders left pending too long.
func (s *Service) Sweep(ctx context.Context) error {
	if s.provider == nil {
		return nil
	}
	cfg := s.settings.Get(ctx)
	cutoff := s.now().Add(-time.Duration(cfg.PendingHours) * time.Hour)
	list, err := s.q.PendingPayments(ctx, store.PendingPaymentsParams{Since: cutoff, Lim: sweepLimit})
	if err != nil {
		return err
	}
	for _, p := range list {
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		if err := s.Check(cctx, p.ID); err != nil {
			s.log.Warn("sweep payment", "payment", p.ID, "err", err)
		}
		cancel()
	}
	n, err := s.q.ExpirePayments(ctx, cutoff)
	if n > 0 {
		s.log.Info("expired pending payments", "count", n)
	}
	return err
}

// GrantVIPBonuses pays every due monthly VIP crystal bonus (catching up on
// missed months one at a time).
func (s *Service) GrantVIPBonuses(ctx context.Context) error {
	cfg := s.settings.Get(ctx)
	for range 12 { // at most a year of catch-up per run
		now := s.now()
		users, err := s.q.DueVIPBonuses(ctx, store.DueVIPBonusesParams{Now: &now, Lim: 200})
		if err != nil || len(users) == 0 {
			return err
		}
		for _, uid := range users {
			if err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
				_, err := economy.GrantDueVIPBonus(ctx, s.q.WithTx(tx), cfg, uid, now)
				return err
			}); err != nil {
				return fmt.Errorf("vip bonus for user %d: %w", uid, err)
			}
		}
	}
	return nil
}
