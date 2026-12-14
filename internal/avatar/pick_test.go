package avatar

import (
	"testing"

	"github.com/MikioNatsu/tensei_v2/internal/store"
)

func pool() []store.Item {
	var out []store.Item
	add := func(n int, rarity string) {
		for range n {
			out = append(out, store.Item{ID: int32(len(out) + 1), Rarity: rarity})
		}
	}
	add(8, "rare")
	add(5, "epic")
	add(2, "legendary")
	return out
}

func TestPickRotation(t *testing.T) {
	a := pickRotation(pool(), nil, 6, "2026-12-14")
	b := pickRotation(pool(), nil, 6, "2026-12-14")
	if len(a) != 6 {
		t.Fatalf("picked %d", len(a))
	}
	count := map[string]int{}
	for i := range a {
		if a[i].ID != b[i].ID {
			t.Fatal("same week picked differently")
		}
		count[a[i].Rarity]++
	}
	if count["legendary"] != 1 || count["epic"] != 2 || count["rare"] != 3 {
		t.Fatalf("mix %v", count)
	}
	// Last week's items wait while others are left.
	prev := map[int32]bool{}
	for _, it := range a {
		prev[it.ID] = true
	}
	for _, it := range pickRotation(pool(), prev, 6, "2026-12-21") {
		if prev[it.ID] {
			t.Fatalf("item %d repeated though others were left", it.ID)
		}
	}
	// A small pool fills what it can.
	if got := pickRotation(pool()[:3], nil, 6, "w"); len(got) != 3 {
		t.Fatalf("small pool: %d", len(got))
	}
}
