package economy

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

const every = 2 * time.Hour

func TestRegen(t *testing.T) {
	cases := []struct {
		name   string
		in     Energy
		now    time.Time
		amount int
		at     time.Time
	}{
		{"no time passed", Energy{2, t0}, t0, 2, t0},
		{"partial step keeps anchor", Energy{2, t0}, t0.Add(90 * time.Minute), 2, t0},
		{"one step", Energy{2, t0}, t0.Add(2*time.Hour + 30*time.Minute), 3, t0.Add(2 * time.Hour)},
		{"three steps", Energy{0, t0}, t0.Add(6 * time.Hour), 3, t0.Add(6 * time.Hour)},
		{"caps at max", Energy{5, t0}, t0.Add(48 * time.Hour), 8, t0.Add(48 * time.Hour)},
		{"full stays, anchor moves", Energy{8, t0}, t0.Add(time.Hour), 8, t0.Add(time.Hour)},
		{"overflow never regens", Energy{14, t0}, t0.Add(10 * time.Hour), 14, t0.Add(10 * time.Hour)},
		{"clock skew", Energy{2, t0}, t0.Add(-time.Hour), 2, t0},
	}
	for _, c := range cases {
		got := Regen(c.in, 8, every, c.now)
		if got.Amount != c.amount || !got.At.Equal(c.at) {
			t.Errorf("%s: got %d @%v, want %d @%v", c.name, got.Amount, got.At, c.amount, c.at)
		}
	}
}

func TestSpendKeepsRegenProgress(t *testing.T) {
	// 2 energy, 90 min into a step; spending must not reset the step.
	now := t0.Add(90 * time.Minute)
	e := Regen(Energy{5, t0}, 8, every, now)
	after, ok := Spend(e, 3, 8, now)
	if !ok || after.Amount != 2 || !after.At.Equal(t0) {
		t.Fatalf("got %+v ok=%v", after, ok)
	}
	if got := Regen(after, 8, every, t0.Add(2*time.Hour)); got.Amount != 3 {
		t.Fatalf("next point should land 30 min after the spend, got %d", got.Amount)
	}
}

func TestSpendFromFullStartsRegenNow(t *testing.T) {
	now := t0.Add(5 * time.Hour)
	e := Regen(Energy{8, t0}, 8, every, now)
	after, ok := Spend(e, 3, 8, now)
	if !ok || after.Amount != 5 || !after.At.Equal(now) {
		t.Fatalf("got %+v", after)
	}
	// Spending from overflow back below max also starts regen now.
	after, ok = Spend(Energy{10, now}, 3, 8, now)
	if !ok || after.Amount != 7 || !after.At.Equal(now) {
		t.Fatalf("overflow spend: %+v", after)
	}
}

func TestSpendNotEnough(t *testing.T) {
	e := Energy{2, t0}
	if got, ok := Spend(e, 3, 8, t0); ok || got != e {
		t.Fatalf("spent with too little: %+v", got)
	}
	if _, ok := Spend(e, -1, 8, t0); ok {
		t.Fatal("negative cost accepted")
	}
}

func TestGrantOverflowCap(t *testing.T) {
	got, added := Grant(Energy{7, t0}, 3, 8, 2, t0.Add(time.Minute))
	if got.Amount != 10 || added != 3 || !got.At.Equal(t0.Add(time.Minute)) {
		t.Fatalf("grant past max: %+v added=%d", got, added)
	}
	got, added = Grant(Energy{15, t0}, 3, 8, 2, t0)
	if got.Amount != 16 || added != 1 {
		t.Fatalf("cap at 16: %+v added=%d", got, added)
	}
	got, added = Grant(Energy{16, t0}, 3, 8, 2, t0)
	if got.Amount != 16 || added != 0 {
		t.Fatalf("at cap: %+v added=%d", got, added)
	}
	got, _ = Grant(Energy{2, t0}, 1, 8, 2, t0.Add(time.Hour))
	if got.Amount != 3 || !got.At.Equal(t0) {
		t.Fatalf("grant below max keeps regen anchor: %+v", got)
	}
}

func TestView(t *testing.T) {
	s := View(Energy{5, t0}, 8, every)
	if s.NextAt == nil || !s.NextAt.Equal(t0.Add(2*time.Hour)) || !s.FullAt.Equal(t0.Add(6*time.Hour)) {
		t.Fatalf("%+v", s)
	}
	if s := View(Energy{8, t0}, 8, every); s.NextAt != nil || s.FullAt != nil {
		t.Fatalf("full: %+v", s)
	}
}

func TestParseConfig(t *testing.T) {
	cfg, problems := Parse(map[string]json.RawMessage{
		"energy.episode_cost":        json.RawMessage(`3`),
		"energy.max_guest":           json.RawMessage(`3`),
		"energy.max_user":            json.RawMessage(`10`),
		"energy.regen_minutes":       json.RawMessage(`60`),
		"energy.unlock_hours":        json.RawMessage(`24`),
		"energy.overflow_multiplier": json.RawMessage(`2`),
		"energy.level_bonus":         json.RawMessage(`{"every_levels":10,"cap":5}`),
		"energy.signup_bonus":        json.RawMessage(`"three"`), // invalid: keeps default
		"subs.early_hours":           json.RawMessage(`12`),
		"watch.complete_percent":     json.RawMessage(`70`),
	})
	if cfg.MaxUser != 10 || cfg.RegenEvery != time.Hour || cfg.UnlockFor != 24*time.Hour {
		t.Fatalf("parsed %+v", cfg)
	}
	if cfg.SignupBonus != Defaults.SignupBonus || !hasProblem(problems, "energy.signup_bonus") {
		t.Fatalf("invalid key handling: %d %v", cfg.SignupBonus, problems)
	}
	if cfg.MaxForUser(9) != 15 || cfg.MaxForUser(2) != 12 {
		t.Fatalf("level bonus cap: %d %d", cfg.MaxForUser(9), cfg.MaxForUser(2))
	}
	if _, problems := Parse(nil); len(problems) == 0 {
		t.Fatal("empty config must report problems")
	}
}

func hasProblem(problems []string, key string) bool {
	for _, p := range problems {
		if strings.HasPrefix(p, key+":") {
			return true
		}
	}
	return false
}

func TestParseMoneyConfig(t *testing.T) {
	cfg, problems := Parse(map[string]json.RawMessage{
		"crystal.packs":         json.RawMessage(`[{"key":"a","crystals":10,"som":1000},{"key":"a","crystals":5,"som":500}]`),
		"subs.prices_som":       json.RawMessage(`{"premium":{"1":20000,"3":54000},"vip":{"1":40000}}`),
		"subs.prices_crystal":   json.RawMessage(`{"premium":{"1":200},"gold":{"1":5}}`),
		"energy.crystal_refill": json.RawMessage(`{"amount":3,"price":15,"full_price":25}`),
	})
	if !hasProblem(problems, "crystal.packs") || len(cfg.CrystalPacks) != len(Defaults.CrystalPacks) {
		t.Fatalf("duplicate pack keys must keep the default: %v", problems)
	}
	if p, ok := cfg.SubPricesSom.Price(TierPremium, 3); !ok || p != 54000 {
		t.Fatalf("premium 3: %d %v", p, ok)
	}
	if _, ok := cfg.SubPricesSom.Price(TierVIP, 3); ok {
		t.Fatal("vip 3 months is not sold in this config")
	}
	if !hasProblem(problems, "subs.prices_crystal") || cfg.SubPricesCrystal[TierVIP][1] != 390 {
		t.Fatalf("unknown tier must keep the default: %v", problems)
	}
	if pk, ok := Defaults.Pack("c520"); !ok || pk.Crystals != 520 {
		t.Fatalf("pack lookup: %+v", pk)
	}
}
