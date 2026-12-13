package economy

import "time"

// Energy is a stored energy balance: the amount at the anchor time At.
// Regeneration is not stored; it is computed on read from At (lazy regen).
//
// Rules (docs/DESIGN.md §3):
//   - below Max, +1 every RegenEvery, never past Max;
//   - at or above Max (rewards may overflow), nothing regenerates;
//   - spending keeps partial regen progress when the balance was regenerating.
type Energy struct {
	Amount int
	At     time.Time
}

// State is energy as shown to a player.
type State struct {
	Current   int        `json:"current"`
	Max       int        `json:"max"`
	NextAt    *time.Time `json:"next_at,omitempty"` // when the next +1 lands (nil when full)
	FullAt    *time.Time `json:"full_at,omitempty"` // when regen reaches Max (nil when full)
	Unlimited bool       `json:"unlimited"`         // Premium/VIP
}

// Regen returns the balance at now. The returned At is the new anchor: now when
// the balance is full, otherwise the time of the last whole regen step, so partial
// progress toward the next point is kept.
func Regen(e Energy, max int, every time.Duration, now time.Time) Energy {
	if e.Amount >= max || every <= 0 {
		return Energy{Amount: e.Amount, At: now}
	}
	if now.Before(e.At) { // clock skew: never regenerate backwards
		return e
	}
	steps := int(now.Sub(e.At) / every)
	if e.Amount+steps >= max {
		return Energy{Amount: max, At: now}
	}
	return Energy{Amount: e.Amount + steps, At: e.At.Add(time.Duration(steps) * every)}
}

// View converts a regenerated balance (from Regen) into a State.
func View(e Energy, max int, every time.Duration) State {
	s := State{Current: e.Amount, Max: max}
	if e.Amount < max && every > 0 {
		next := e.At.Add(every)
		full := e.At.Add(time.Duration(max-e.Amount) * every)
		s.NextAt, s.FullAt = &next, &full
	}
	return s
}

// Spend takes cost from a regenerated balance. ok is false when it is not enough.
func Spend(e Energy, cost, max int, now time.Time) (Energy, bool) {
	if cost < 0 || e.Amount < cost {
		return e, false
	}
	after := Energy{Amount: e.Amount - cost, At: e.At}
	if e.Amount >= max {
		// Regen was stopped at full; it starts counting from now.
		after.At = now
	}
	return after, true
}

// Grant adds amount to a regenerated balance, capped at max x overflow.
// It returns the new balance and how much was actually added.
func Grant(e Energy, amount, max, overflow int, now time.Time) (Energy, int) {
	if amount <= 0 {
		return e, 0
	}
	ceiling := max * overflow
	if ceiling < max {
		ceiling = max
	}
	added := amount
	if e.Amount+added > ceiling {
		added = ceiling - e.Amount
	}
	if added <= 0 {
		return e, 0
	}
	after := Energy{Amount: e.Amount + added, At: e.At}
	if after.Amount >= max {
		after.At = now
	}
	return after, added
}
