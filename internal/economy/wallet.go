package economy

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// Owner is whose energy it is: a signed-in user or a guest cluster (exactly one).
type Owner struct {
	UserID    int64
	ClusterID int64
}

func UserOwner(id int64) Owner   { return Owner{UserID: id} }
func GuestOwner(id int64) Owner  { return Owner{ClusterID: id} }
func (o Owner) IsUser() bool     { return o.UserID > 0 }
func (o Owner) Valid() bool      { return (o.UserID > 0) != (o.ClusterID > 0) }
func (o Owner) userPtr() *int64  { return ptrIf(o.UserID) }
func (o Owner) guestPtr() *int64 { return ptrIf(o.ClusterID) }
func ptrIf(v int64) *int64 {
	if v > 0 {
		return &v
	}
	return nil
}
func (o Owner) String() string {
	if o.IsUser() {
		return "u" + strconv.FormatInt(o.UserID, 10)
	}
	return "g" + strconv.FormatInt(o.ClusterID, 10)
}

var errNoRows = pgx.ErrNoRows

var (
	ErrNotEnoughEnergy = errors.New("not enough energy")
	ErrInvalidOwner    = errors.New("economy: invalid owner")
)

// NotEnoughEnergy carries the state so callers can show the recharge timer.
type NotEnoughEnergy struct {
	State State
	Need  int
}

func (e *NotEnoughEnergy) Error() string { return ErrNotEnoughEnergy.Error() }
func (e *NotEnoughEnergy) Is(target error) bool {
	return target == ErrNotEnoughEnergy
}

// Entry describes why energy moved; it becomes a ledger row.
type Entry struct {
	Reason  string
	RefType string
	RefID   string
	IdemKey string // optional; a repeated key is a no-op
	ActorID *int64 // staff member for manual adjustments
}

// load reads the stored balance and its max. forUpdate locks the row (use in a tx).
func load(ctx context.Context, q store.Querier, cfg Config, o Owner, forUpdate bool) (Energy, int, error) {
	switch {
	case !o.Valid():
		return Energy{}, 0, ErrInvalidOwner
	case o.IsUser():
		var w store.Wallet
		var err error
		if forUpdate {
			w, err = q.GetWalletForUpdate(ctx, o.UserID)
		} else {
			w, err = q.GetWallet(ctx, o.UserID)
		}
		if err != nil {
			return Energy{}, 0, err
		}
		return Energy{Amount: int(w.Energy), At: w.EnergyAt}, cfg.MaxForUser(int(w.EnergyBonusMax)), nil
	default:
		var c store.GuestCluster
		var err error
		if forUpdate {
			c, err = q.GetClusterForUpdate(ctx, o.ClusterID)
		} else {
			c, err = q.GetCluster(ctx, o.ClusterID)
		}
		if err != nil {
			return Energy{}, 0, err
		}
		return Energy{Amount: int(c.Energy), At: c.EnergyAt}, cfg.MaxGuest, nil
	}
}

func save(ctx context.Context, q store.Querier, o Owner, e Energy) error {
	if o.IsUser() {
		return q.SetWalletEnergy(ctx, store.SetWalletEnergyParams{UserID: o.UserID, Energy: int32(e.Amount), EnergyAt: e.At})
	}
	return q.SetClusterEnergy(ctx, store.SetClusterEnergyParams{ID: o.ClusterID, Energy: int32(e.Amount), EnergyAt: e.At})
}

// Lock takes the row lock on o's balance for the rest of the transaction, so
// a check-then-spend sequence cannot run twice concurrently for one owner.
func Lock(ctx context.Context, q store.Querier, o Owner) error {
	if !o.Valid() {
		return ErrInvalidOwner
	}
	var err error
	if o.IsUser() {
		_, err = q.GetWalletForUpdate(ctx, o.UserID)
	} else {
		_, err = q.GetClusterForUpdate(ctx, o.ClusterID)
	}
	return err
}

// EnergyState returns the current (regenerated) energy without writing.
// Unlimited is set for Premium/VIP users.
func EnergyState(ctx context.Context, q store.Querier, cfg Config, o Owner, now time.Time) (State, error) {
	e, max, err := load(ctx, q, cfg, o, false)
	if err != nil {
		return State{}, err
	}
	st := View(Regen(e, max, cfg.RegenEvery, now), max, cfg.RegenEvery)
	tier, err := OwnerTier(ctx, q, o, now)
	st.Unlimited = tier.Unlimited()
	return st, err
}

// SpendEnergy takes cost from o. Call inside a transaction: it locks the balance.
// Returns *NotEnoughEnergy (errors.Is ErrNotEnoughEnergy) when short.
func SpendEnergy(ctx context.Context, q store.Querier, cfg Config, o Owner, cost int, now time.Time, en Entry) (State, error) {
	e, max, err := load(ctx, q, cfg, o, true)
	if err != nil {
		return State{}, err
	}
	cur := Regen(e, max, cfg.RegenEvery, now)
	after, ok := Spend(cur, cost, max, now)
	if !ok {
		return State{}, &NotEnoughEnergy{State: View(cur, max, cfg.RegenEvery), Need: cost}
	}
	if err := save(ctx, q, o, after); err != nil {
		return State{}, err
	}
	if cost > 0 {
		if _, err := insertLedger(ctx, q, o, -int64(cost), int64(after.Amount), en); err != nil {
			return State{}, err
		}
	}
	return View(after, max, cfg.RegenEvery), nil
}

// GrantEnergy adds amount to o, capped at max x overflow. With an IdemKey that was
// already used it changes nothing and reports added = 0. Call inside a transaction.
func GrantEnergy(ctx context.Context, q store.Querier, cfg Config, o Owner, amount int, now time.Time, en Entry) (State, int, error) {
	e, max, err := load(ctx, q, cfg, o, true)
	if err != nil {
		return State{}, 0, err
	}
	cur := Regen(e, max, cfg.RegenEvery, now)
	if en.IdemKey != "" {
		done, err := q.LedgerExists(ctx, &en.IdemKey)
		if err != nil {
			return State{}, 0, err
		}
		if done {
			return View(cur, max, cfg.RegenEvery), 0, nil
		}
	}
	after, added := Grant(cur, amount, max, cfg.OverflowMultiplier, now)
	if added == 0 {
		return View(cur, max, cfg.RegenEvery), 0, nil
	}
	inserted, err := insertLedger(ctx, q, o, int64(added), int64(after.Amount), en)
	if err != nil {
		return State{}, 0, err
	}
	if !inserted { // lost a race on the same idem key
		return View(cur, max, cfg.RegenEvery), 0, nil
	}
	if err := save(ctx, q, o, after); err != nil {
		return State{}, 0, err
	}
	return View(after, max, cfg.RegenEvery), added, nil
}

// FillEnergy tops o up to its max (never past it). With an IdemKey that was
// already used it changes nothing. Call inside a transaction.
func FillEnergy(ctx context.Context, q store.Querier, cfg Config, o Owner, now time.Time, en Entry) (State, int, error) {
	e, max, err := load(ctx, q, cfg, o, true)
	if err != nil {
		return State{}, 0, err
	}
	cur := Regen(e, max, cfg.RegenEvery, now)
	if cur.Amount >= max {
		return View(cur, max, cfg.RegenEvery), 0, nil
	}
	return GrantEnergy(ctx, q, cfg, o, max-cur.Amount, now, en)
}

func insertLedger(ctx context.Context, q store.Querier, o Owner, delta, balance int64, en Entry) (bool, error) {
	var idem *string
	if en.IdemKey != "" {
		idem = &en.IdemKey
	}
	_, err := q.InsertLedger(ctx, store.InsertLedgerParams{
		UserID:         o.userPtr(),
		GuestClusterID: o.guestPtr(),
		Currency:       "energy",
		Delta:          delta,
		BalanceAfter:   balance,
		Reason:         en.Reason,
		RefType:        en.RefType,
		RefID:          en.RefID,
		IdemKey:        idem,
		ActorID:        en.ActorID,
	})
	if errors.Is(err, errNoRows) {
		return false, nil
	}
	return err == nil, err
}
