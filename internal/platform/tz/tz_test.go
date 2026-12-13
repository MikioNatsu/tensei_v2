package tz

import (
	"testing"
	"time"
)

func TestDayBoundaryIsTashkentMidnight(t *testing.T) {
	// 18:59 UTC = 23:59 Tashkent, 19:00 UTC = 00:00 next day.
	before := time.Date(2026, 12, 13, 18, 59, 0, 0, time.UTC)
	after := before.Add(time.Minute)
	if DayKey(before) != "2026-12-13" || DayKey(after) != "2026-12-14" {
		t.Fatalf("got %s / %s", DayKey(before), DayKey(after))
	}
	if !StartOfDay(after).Equal(after) {
		t.Fatalf("start of day %v", StartOfDay(after))
	}
}

func TestStartOfWeekIsMonday(t *testing.T) {
	sun := time.Date(2026, 12, 13, 12, 0, 0, 0, Tashkent) // Sunday
	mon := time.Date(2026, 12, 14, 0, 0, 0, 0, Tashkent)
	if got := StartOfWeek(sun); got.Format(time.DateOnly) != "2026-12-07" {
		t.Fatalf("sunday -> %v", got)
	}
	if got := StartOfWeek(mon); !got.Equal(mon) {
		t.Fatalf("monday -> %v", got)
	}
	if WeekKey(sun) != "2026-12-07" {
		t.Fatal(WeekKey(sun))
	}
}
