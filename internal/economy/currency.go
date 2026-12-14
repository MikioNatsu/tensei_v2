package economy

import (
	"context"
	"errors"
	"fmt"

	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// Currency is a wallet balance other than energy. Only signed-in users hold them.
type Currency string

const (
	Neon     Currency = "neon"
	Crystals Currency = "crystal"
	Shards   Currency = "shard" // cosmetic shards; N of them buy one Epic item
)

var (
	ErrNotEnoughFunds = errors.New("not enough funds")
	// ErrAlreadyApplied: an entry with this idem key was applied before.
	ErrAlreadyApplied = errors.New("ledger entry already applied")
)

// NotEnoughFunds carries the balance so the client can offer a top-up.
type NotEnoughFunds struct {
	Currency Currency
	Need     int64
	Have     int64
}

func (e *NotEnoughFunds) Error() string {
	return fmt.Sprintf("not enough %s: need %d, have %d", e.Currency, e.Need, e.Have)
}
func (e *NotEnoughFunds) Is(target error) bool { return target == ErrNotEnoughFunds }

// Balances is a user's currencies.
type Balances struct {
	Neon     int64 `json:"neon"`
	Crystals int64 `json:"crystals"`
	Shards   int64 `json:"shards"`
}

// GetBalances reads a user's wallet.
func GetBalances(ctx context.Context, q store.Querier, userID int64) (Balances, error) {
	w, err := q.GetWallet(ctx, userID)
	if err != nil {
		return Balances{}, err
	}
	return Balances{Neon: w.Neon, Crystals: w.Crystals, Shards: int64(w.Shards)}, nil
}

// Change moves delta of c for a user and writes the ledger row. Call inside a
// transaction. A spend below zero returns *NotEnoughFunds; an IdemKey that was
// used before returns ErrAlreadyApplied and changes nothing.
func Change(ctx context.Context, q store.Querier, userID int64, c Currency, delta int64, en Entry) (int64, error) {
	if userID <= 0 || delta == 0 {
		return 0, ErrInvalidOwner
	}
	w, err := q.GetWalletForUpdate(ctx, userID)
	if err != nil {
		return 0, err
	}
	if en.IdemKey != "" {
		done, err := q.LedgerExists(ctx, &en.IdemKey)
		if err != nil {
			return 0, err
		}
		if done {
			return 0, ErrAlreadyApplied
		}
	}
	var balance int64
	switch c {
	case Neon:
		balance, err = q.AddWalletNeon(ctx, store.AddWalletNeonParams{UserID: userID, Delta: delta})
		if errors.Is(err, errNoRows) {
			return 0, &NotEnoughFunds{Currency: c, Need: -delta, Have: w.Neon}
		}
	case Crystals:
		balance, err = q.AddWalletCrystals(ctx, store.AddWalletCrystalsParams{UserID: userID, Delta: delta})
		if errors.Is(err, errNoRows) {
			return 0, &NotEnoughFunds{Currency: c, Need: -delta, Have: w.Crystals}
		}
	case Shards:
		var n int32
		n, err = q.AddWalletShards(ctx, store.AddWalletShardsParams{UserID: userID, Delta: int32(delta)})
		balance = int64(n)
		if errors.Is(err, errNoRows) {
			return 0, &NotEnoughFunds{Currency: c, Need: -delta, Have: int64(w.Shards)}
		}
	default:
		return 0, fmt.Errorf("economy: unknown currency %q", c)
	}
	if err != nil {
		return 0, err
	}
	var idem *string
	if en.IdemKey != "" {
		idem = &en.IdemKey
	}
	_, err = q.InsertLedger(ctx, store.InsertLedgerParams{
		UserID: &userID, Currency: string(c), Delta: delta, BalanceAfter: balance,
		Reason: en.Reason, RefType: en.RefType, RefID: en.RefID, IdemKey: idem, ActorID: en.ActorID,
	})
	if errors.Is(err, errNoRows) {
		// Same key applied concurrently: the caller's transaction must roll back.
		return 0, ErrAlreadyApplied
	}
	return balance, err
}
