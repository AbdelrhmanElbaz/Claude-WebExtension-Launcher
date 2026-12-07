package utils

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Usage is an instance's last known 5-hour and weekly usage, as written by the
// launcher's wrapper.js (injected into Claude) whenever Claude reads its usage. A nil
// percentage means that limit wasn't reported.
type Usage struct {
	FiveHour  *float64 `json:"fiveHour"`
	Weekly    *float64 `json:"weekly"`
	UpdatedAt int64    `json:"updatedAt"` // Unix milliseconds
	// When each limit resets (Unix milliseconds), if the reading said.
	FiveHourResetsAt *int64 `json:"fiveHourResetsAt,omitempty"`
	WeeklyResetsAt   *int64 `json:"weeklyResetsAt,omitempty"`
}

// Window lengths of the two limits. Used to tell that a limit has reset when the
// reading didn't say when it would: a window can't outlive its length after the last
// reading (new usage only shows up while that instance runs, and then there's a new
// reading).
const (
	fiveHourWindow = 5 * time.Hour
	weeklyWindow   = 7 * 24 * time.Hour
)

// afterReset gives the percentage to show now: 0 once the limit's reset time has
// passed since the reading, else the reading itself.
func afterReset(v *float64, resetsAt *int64, updatedAt int64, window time.Duration, now time.Time) (shown *float64, wasReset bool) {
	if v == nil {
		return nil, false
	}
	updated := time.UnixMilli(updatedAt)
	reset := updated.Add(window)
	if resetsAt != nil && *resetsAt > updatedAt {
		reset = time.UnixMilli(*resetsAt)
	}
	if !now.Before(reset) && *v != 0 {
		zero := 0.0
		return &zero, true
	}
	return v, false
}

// Current returns the readings as they stand at now: a limit whose reset time has
// passed shows 0, not what it was when Claude last reported. reset says that happened
// to at least one of them.
func (u Usage) Current(now time.Time) (fiveHour, weekly *float64, reset bool) {
	fiveHour, r1 := afterReset(u.FiveHour, u.FiveHourResetsAt, u.UpdatedAt, fiveHourWindow, now)
	weekly, r2 := afterReset(u.Weekly, u.WeeklyResetsAt, u.UpdatedAt, weeklyWindow, now)
	return fiveHour, weekly, r1 || r2
}

// Age is how long ago the reading was taken.
func (u Usage) Age() time.Duration {
	return time.Since(time.UnixMilli(u.UpdatedAt))
}

// ReadUsage returns the last usage snapshot of an instance (by the name the list shows
// it under); ok is false if there isn't a readable one.
func ReadUsage(instance string) (u Usage, ok bool) {
	data, err := os.ReadFile(filepath.Join(logDir(), "usage", instance+".json"))
	if err != nil || json.Unmarshal(data, &u) != nil {
		return Usage{}, false
	}
	return u, u.FiveHour != nil || u.Weekly != nil
}

// DeleteUsage forgets an instance's usage snapshot.
func DeleteUsage(instance string) {
	os.Remove(filepath.Join(logDir(), "usage", instance+".json"))
}
