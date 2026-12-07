package gui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// Font sizes of the instance list's parts. Each is the theme's text (or caption) size
// times the whole-app scale times the part's own scale (see FontKeys), all set in the
// launcher settings as percentages.
const (
	sizeRowName    fyne.ThemeSizeName = "launcherRowName"
	sizeRowUsage   fyne.ThemeSizeName = "launcherRowUsage"
	sizeRowChat    fyne.ThemeSizeName = "launcherRowChat"
	sizeRowChatAge fyne.ThemeSizeName = "launcherRowChatAge"
	sizeRowOpened  fyne.ThemeSizeName = "launcherRowOpened"
	sizeRowNote    fyne.ThemeSizeName = "launcherRowNote"
)

// Keys of the font scales (Settings.FontScales, Instances.FontScales).
const (
	FontGlobal = "global" // the whole launcher
	FontNames  = "names"  // instance names
	FontUsage  = "usage"  // the usage bars and the free-usage badge
	FontChat   = "chat"   // the last conversation's title and age
	FontOpened = "opened" // the last opened column
	FontNotes  = "notes"  // quick notes and status messages
)

// fontPercent holds the scales in use, by key (percent; missing means 100). UI thread
// only (it's changed by applyFonts and read while drawing).
var fontPercent = map[string]int{}

func fontScale(key string) float32 {
	if p := fontPercent[key]; p > 0 {
		return float32(p) / 100
	}
	return 1
}

// partSize maps a list part's size name to the part's key and the theme size it's based
// on.
func partSize(name fyne.ThemeSizeName) (key string, base fyne.ThemeSizeName, ok bool) {
	switch name {
	case sizeRowName:
		return FontNames, theme.SizeNameText, true
	case sizeRowUsage:
		return FontUsage, theme.SizeNameCaptionText, true
	case sizeRowChat:
		return FontChat, theme.SizeNameText, true
	case sizeRowChatAge:
		return FontChat, theme.SizeNameCaptionText, true
	case sizeRowOpened:
		return FontOpened, theme.SizeNameCaptionText, true
	case sizeRowNote:
		return FontNotes, theme.SizeNameCaptionText, true
	}
	return "", "", false
}

func sameScales(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// applyFonts makes the font scales from the launcher's settings current, redrawing
// everything if they changed. UI thread only.
func (w *window) applyFonts() {
	if w.inst == nil || w.inst.FontScales == nil {
		return
	}
	m := w.inst.FontScales()
	if sameScales(m, fontPercent) {
		return
	}
	fontPercent = map[string]int{}
	for k, v := range m {
		fontPercent[k] = v
	}
	w.app.Settings().SetTheme(newLauncherTheme())
}
