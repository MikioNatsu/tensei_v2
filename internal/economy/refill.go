package economy

import (
	"context"
	"errors"
	"time"

	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// RefillKind is how a user buys energy.
type RefillKind string

const (
	RefillNeon        RefillKind = "neon"         // +Amount for Neon, a few times a day
	RefillCrystal     RefillKind = "crystal"      // +Amount for crystals
	RefillCrystalFull RefillKind = "crystal_full" // fill to max for crystals
)

var (
	ErrUnlimited   = errors.New("tier has unlimited energy")
	ErrEnergyFull  = errors.New("energy is already full")
	ErrRefillLimit = errors.New("daily refill limit reached")
	ErrBadRefill   = errors.New("unknown refill kind")
)

// Refilled is the outcome of a refill.
type Refilled struct {
	Added    int      `json:"added"`
	Paid     int64    `json:"paid"`
	Currency Currency `json:"currency"`
	Energy   State    `json:"energy"`
	Balances Balances `json:"balances"`
}

// Refill sells energy to a free user for Neon or crystals. Call inside a
// transaction. Energy may go above max (rewards overflow), but a refill that
// would be cut by the overflow cap is refused rather than half-delivered.
func Refill(ctx context.Context, q store.Querier, cfg Config, userID int64, kind RefillKind, now time.Time) (Refilled, error) {
	tier, err := OwnerTier(ctx, q, UserOwner(userID), now)
	if err != nil {
		return Refilled{}, err
	}
	if tier.Unlimited() {
		return Refilled{}, ErrUnlimited
	}
	o := UserOwner(userID)
	e, max, err := load(ctx, q, cfg, o, true)
	if err != nil {
		return Refilled{}, err
	}
	cur := Regen(e, max, cfg.RegenEvery, now)

	var amount int
	var price int64
	var cur2 Currency
	switch kind {
	case RefillNeon:
		amount, price, cur2 = cfg.NeonRefill.Amount, int64(cfg.NeonRefill.Price), Neon
		n, err := q.CountLedgerSince(ctx, store.CountLedgerSinceParams{
			UserID: &userID, Currency: "energy", Reason: "refill_neon", Since: tz.StartOfDay(now),
		})
		if err != nil {
			return Refilled{}, err
		}
		if n >= int64(cfg.NeonRefill.Daily) {
			return Refilled{}, ErrRefillLimit
		}
	case RefillCrystal:
		amount, price, cur2 = cfg.CrystalRefill.Amount, int64(cfg.CrystalRefill.Price), Crystals
	case RefillCrystalFull:
		amount, price, cur2 = max-cur.Amount, int64(cfg.CrystalRefill.FullPrice), Crystals
	default:
		return Refilled{}, ErrBadRefill
	}
	if amount <= 0 || cur.Amount+amount > max*cfg.OverflowMultiplier {
		return Refilled{}, ErrEnergyFull
	}
	reason := "refill_" + string(kind)
	if _, err := Change(ctx, q, userID, cur2, -price, Entry{Reason: reason}); err != nil {
		return Refilled{}, err
	}
	st, added, err := GrantEnergy(ctx, q, cfg, o, amount, now, Entry{Reason: reason})
	if err != nil {
		return Refilled{}, err
	}
	bal, err := GetBalances(ctx, q, userID)
	if err != nil {
		return Refilled{}, err
	}
	return Refilled{Added: added, Paid: price, Currency: cur2, Energy: st, Balances: bal}, nil
}
