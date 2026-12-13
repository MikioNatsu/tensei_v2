// Package tz holds Tashkent calendar helpers. Daily limits, quests and streaks
// reset at 00:00 Asia/Tashkent; weekly ones on Monday 00:00. Uzbekistan has no
// daylight saving, so a fixed UTC+5 zone is exact and needs no tzdata.
package tz

import "time"

var Tashkent = time.FixedZone("Asia/Tashkent", 5*60*60)

// DayKey is the Tashkent calendar day of t, "2006-01-02".
func DayKey(t time.Time) string { return t.In(Tashkent).Format(time.DateOnly) }

// StartOfDay is 00:00 Tashkent of the day containing t.
func StartOfDay(t time.Time) time.Time {
	y, m, d := t.In(Tashkent).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, Tashkent)
}

// StartOfWeek is Monday 00:00 Tashkent of the week containing t.
func StartOfWeek(t time.Time) time.Time {
	day := StartOfDay(t)
	offset := (int(day.Weekday()) + 6) % 7 // Monday = 0
	return day.AddDate(0, 0, -offset)
}

// WeekKey is the ISO-like key of t's Tashkent week, the date of its Monday.
func WeekKey(t time.Time) string { return StartOfWeek(t).Format(time.DateOnly) }
