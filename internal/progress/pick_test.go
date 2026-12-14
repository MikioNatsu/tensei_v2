package progress

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

func TestPickQuests(t *testing.T) {
	pool := []store.Quest{
		{ID: 1, Category: "watch"}, {ID: 2, Category: "watch"}, {ID: 3, Category: "social"},
		{ID: 4, Category: "explore"}, {ID: 5, Category: "watch"},
	}
	for seed := uint64(0); seed < 50; seed++ {
		got := pickQuests(pool, 3, seed, true)
		if len(got) != 3 || got[0].Category != "watch" || (got[1].Category != "social" && got[1].Category != "explore") {
			t.Fatalf("seed %d: %+v", seed, got)
		}
		seen := map[int32]bool{}
		for _, q := range got {
			if seen[q.ID] {
				t.Fatalf("seed %d: duplicate %d", seed, q.ID)
			}
			seen[q.ID] = true
		}
		again := pickQuests(pool, 3, seed, true)
		for i := range got {
			if got[i].ID != again[i].ID {
				t.Fatalf("seed %d: picks are not stable", seed)
			}
		}
	}
	if got := pickQuests(pool[:2], 5, 1, false); len(got) != 2 {
		t.Fatalf("small pool: %d", len(got))
	}
	if got := pickQuests([]store.Quest{{ID: 9, Category: "watch"}}, 3, 1, true); len(got) != 1 {
		t.Fatalf("no social quest: %+v", got)
	}
	if pool[0].ID != 1 || pool[4].ID != 5 {
		t.Fatal("the pool must not be reordered")
	}
}

func TestNextDay(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, tz.Tashkent)
	date := func(d time.Time) pgtype.Date {
		t, _ := time.Parse(time.DateOnly, tz.DayKey(d))
		return pgtype.Date{Time: t, Valid: true}
	}
	if d, run, today := nextDay(store.Streak{}, now); d != 1 || run != 1 || today {
		t.Fatalf("never claimed: %d %d %v", d, run, today)
	}
	st := store.Streak{DayIndex: 3, Run: 3, LastClaimDate: date(now.AddDate(0, 0, -1))}
	if d, run, today := nextDay(st, now); d != 4 || run != 4 || today {
		t.Fatalf("continued: %d %d %v", d, run, today)
	}
	st.DayIndex = 7
	if d, _, _ := nextDay(st, now); d != 1 {
		t.Fatalf("after day 7: %d", d)
	}
	st.LastClaimDate = date(now)
	if _, _, today := nextDay(st, now); !today {
		t.Fatal("claimed today")
	}
	st.LastClaimDate = date(now.AddDate(0, 0, -2))
	if d, run, _ := nextDay(st, now); d != 1 || run != 1 {
		t.Fatalf("broken: %d %d", d, run)
	}
}
