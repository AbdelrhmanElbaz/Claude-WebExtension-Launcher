package utils

import (
	"testing"
	"time"
)

func TestUsageCurrentAfterReset(t *testing.T) {
	now := time.UnixMilli(1_000_000_000_000)
	f := func(v float64) *float64 { return &v }
	i := func(v int64) *int64 { return &v }
	ms := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }

	// Reset time known and passed: back to 0.
	u := Usage{FiveHour: f(80), Weekly: f(10), UpdatedAt: ms(-3 * time.Hour),
		FiveHourResetsAt: i(ms(-time.Hour)), WeeklyResetsAt: i(ms(24 * time.Hour))}
	five, week, reset := u.Current(now)
	if *five != 0 || *week != 10 || !reset {
		t.Fatalf("got %v %v %v", *five, *week, reset)
	}

	// Reset time known and still ahead: unchanged.
	u = Usage{FiveHour: f(80), UpdatedAt: ms(-time.Hour), FiveHourResetsAt: i(ms(time.Hour))}
	if five, _, reset = u.Current(now); *five != 80 || reset {
		t.Fatalf("got %v %v", *five, reset)
	}

	// No reset time (older snapshot): the window length decides.
	u = Usage{FiveHour: f(50), Weekly: f(5), UpdatedAt: ms(-6 * time.Hour)}
	five, week, _ = u.Current(now)
	if *five != 0 || *week != 5 {
		t.Fatalf("got %v %v", *five, *week)
	}
}
