package main

// Extras for the instance list: usage, last opened, notes, and the options that skip the
// update checks. The list itself is in instances.go, the window in gui/.

import (
	"fmt"
	"strings"
	"time"

	"claude-webext-patcher/gui"
	"claude-webext-patcher/utils"
)

// usageStaleAfter is how old a usage reading can be before the list says so: it's only
// refreshed while that instance is running.
const usageStaleAfter = 30 * time.Minute

// listName is the name an instance has in the list, and so in its notes, usage and
// last-opened time (the main instance may be launched under its legacy name).
func listName(instance string) string {
	if strings.EqualFold(instance, mainInstanceName) || strings.EqualFold(instance, legacyMainInstanceName) {
		return mainInstanceName
	}
	return instance
}

// recordLastOpened notes that an instance is being launched now.
func recordLastOpened(instance string) {
	name := listName(instance)
	err := utils.UpdateSettings(func(s *utils.Settings) {
		if s.LastOpened == nil {
			s.LastOpened = map[string]int64{}
		}
		s.LastOpened[name] = time.Now().UnixMilli()
	})
	if err != nil {
		fmt.Printf("Warning: could not save the last opened time: %v\n", err)
	}
}

// agoText is a rough "3 hours ago".
func agoText(d time.Duration) string {
	plural := func(n int, unit string) string {
		if n == 1 {
			return fmt.Sprintf("1 %s ago", unit)
		}
		return fmt.Sprintf("%d %ss ago", n, unit)
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return plural(int(d.Minutes()), "minute")
	case d < 24*time.Hour:
		return plural(int(d.Hours()), "hour")
	default:
		return plural(int(d.Hours()/24), "day")
	}
}

func usageText(name string) string {
	u, ok := utils.ReadUsage(name)
	if !ok {
		return "Usage: –"
	}
	pct := func(label string, v *float64) string {
		if v == nil {
			return label + " –"
		}
		return fmt.Sprintf("%s %.0f%%", label, *v)
	}
	// A limit that has reset since the reading shows 0%, not the old number.
	five, week, reset := u.Current(time.Now())
	text := "Usage: " + pct("5h", five) + " · " + pct("7d", week)
	if !reset && u.Age() > usageStaleAfter {
		text += " (" + agoText(u.Age()) + ")"
	}
	return text
}

func lastOpenedText(ms int64) string {
	if ms == 0 {
		return "Last opened: never"
	}
	return "Last opened: " + agoText(time.Since(time.UnixMilli(ms)))
}

// instanceLastOpened is the text of an instance's "last opened" column in the list, or
// "" when that's turned off.
func instanceLastOpened(name string) string {
	s := utils.LoadSettings()
	if s.HideLastOpened {
		return ""
	}
	if instanceRunning(launchable(name)) {
		// Opened some time ago but still open: "7 hours ago" would read as closed.
		return "Open now"
	}
	ms := s.LastOpened[name]
	if ms == 0 {
		return "never"
	}
	return agoText(time.Since(time.UnixMilli(ms)))
}

// instanceUsage is an instance's usage for the list's bars and free-usage badge.
func instanceUsage(name string) gui.UsageInfo {
	if utils.LoadSettings().HideUsage {
		return gui.UsageInfo{Hidden: true}
	}
	info := gui.UsageInfo{FiveHour: -1, Weekly: -1}
	u, ok := utils.ReadUsage(name)
	if !ok {
		return info
	}
	now := time.Now()
	five, week, reset := u.Current(now)
	if five != nil {
		info.FiveHour = *five
	}
	if week != nil {
		info.Weekly = *week
	}
	future := func(ms *int64) int64 {
		if ms != nil && *ms > now.UnixMilli() {
			return *ms
		}
		return 0
	}
	info.FiveResetsAt, info.WeekResetsAt = future(u.FiveHourResetsAt), future(u.WeeklyResetsAt)
	if !reset && u.Age() > usageStaleAfter {
		info.Stale = "read " + agoText(u.Age())
	}
	return info
}

// sortUsage is what the "usage" sort orders by: the 5-hour percentage as it stands now,
// or -1 when there's no reading.
func sortUsage(name string) float64 {
	u, ok := utils.ReadUsage(name)
	if !ok {
		return -1
	}
	five, _, _ := u.Current(time.Now())
	if five == nil {
		return -1
	}
	return *five
}

// recentConversations is an instance's latest chats for the list's Recent screen (at
// most 5, newest first); enabled is false when the option is off.
func recentConversations(name string) (chats []gui.RecentChat, enabled bool) {
	if utils.LoadSettings().HideRecent {
		return nil, false
	}
	r, ok := utils.ReadRecent(name)
	if !ok {
		return nil, true
	}
	for _, c := range r.Conversations {
		if len(chats) == 5 {
			break
		}
		title := strings.Join(strings.Fields(c.Title), " ")
		if title == "" {
			title = "(untitled)"
		}
		chats = append(chats, gui.RecentChat{Title: title, Ago: agoText(time.Since(time.UnixMilli(c.UpdatedAt)))})
	}
	return chats, true
}
