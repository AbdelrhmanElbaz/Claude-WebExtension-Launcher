package gui

import (
	"image/color"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Instances is what the instance list needs from the launcher. The callbacks run on
// the UI thread unless noted, so they should be quick.
type Instances struct {
	// Enabled reports whether to show the list. It's asked once the work is done,
	// since the first-run setup can turn the list on.
	Enabled func() bool
	List    func() []Instance
	// Launch starts an instance. It runs on a background goroutine.
	Launch func(name string) error
	// Validate returns why name can't be added, or "" if it can.
	Validate func(name string) string
	Add      func(name string) error
	// Running reports whether an instance is open (it can't be deleted then).
	Running func(name string) bool
	Delete  func(name string) error
	// Settings returns an instance's settings screen, or nil if there's nothing to set
	// (no Settings button then). Its Apply runs on a background goroutine.
	Settings func(name string) *Setup
	// LauncherSettings returns the launcher's own settings screen (Launcher settings,
	// at the bottom of the list). Its Apply runs on a background goroutine.
	LauncherSettings func() *Setup

	// Details returns the dim line under an instance's name (usage, last opened), or
	// "". It's asked again every few seconds while the list is shown, and runs on the UI
	// thread, so it should only read small files. Optional.
	Details func(name string) string
	// Notes returns an instance's quick note (shown in the list) and its full note
	// (Markdown); SaveNotes stores them. Without both there's no Notes button.
	Notes     func(name string) (quick, full string)
	SaveNotes func(name, quick, full string) error

	// Recent returns an instance's latest conversations (newest first); enabled is
	// false when the option is off (no button then). Optional.
	Recent func(name string) (chats []RecentChat, enabled bool)
	// Refresh asks the running instance name (all running ones if "") to read its usage
	// and recent conversations again. It runs on a background goroutine. Optional.
	Refresh func(name string)
	// Sort and SetSort load and store the list's order ("", "opened", "name" or
	// "usage"). Optional; without them the order isn't kept.
	Sort    func() string
	SetSort func(mode string)
}

// RecentChat is one line of an instance's recent conversations.
type RecentChat struct {
	Title string
	Ago   string // "3 hours ago"
}

// Instance is one row of the list.
type Instance struct {
	Name      string // what Launch/Delete/Settings take
	Display   string
	Deletable bool
	// For sorting: when it was last launched (Unix ms, 0 never) and its 5-hour usage
	// (-1: unknown).
	LastOpened int64
	Usage5h    float64
}

// Sort orders of the list, as stored.
const (
	sortAdded  = ""
	sortOpened = "opened"
	sortName   = "name"
	sortUsage  = "usage"
)

var sortChoices = []struct{ label, mode string }{
	{"Order added", sortAdded},
	{"Last opened", sortOpened},
	{"Name", sortName},
	{"Lowest 5h usage", sortUsage},
}

// rowShades gives the rows' background colors: dark, less dark, dark, less dark... so
// neighbouring rows are told apart at a glance. They follow the rows' position, so the
// pattern stays the same whatever the sort.
func rowShades(n int) []color.NRGBA {
	dark := color.NRGBA{R: 0x22, G: 0x22, B: 0x20, A: 0xFF}
	light := color.NRGBA{R: 0x2D, G: 0x2D, B: 0x2A, A: 0xFF}
	shades := make([]color.NRGBA, n)
	for i := range shades {
		if i%2 == 0 {
			shades[i] = dark
		} else {
			shades[i] = light
		}
	}
	return shades
}

// sortedRows returns list ordered by mode (stable, so ties stay in the order added),
// with each instance's index in the original order alongside.
func sortedRows(list []Instance, mode string) (rows []Instance, shade []int) {
	idx := make([]int, len(list))
	for i := range idx {
		idx[i] = i
	}
	less := func(a, b Instance) bool { return false }
	switch mode {
	case sortOpened:
		less = func(a, b Instance) bool { return a.LastOpened > b.LastOpened }
	case sortName:
		less = func(a, b Instance) bool { return strings.ToLower(a.Display) < strings.ToLower(b.Display) }
	case sortUsage:
		// Unknown (-1) goes last: it says nothing about the account being free.
		less = func(a, b Instance) bool {
			if (a.Usage5h < 0) != (b.Usage5h < 0) {
				return a.Usage5h >= 0
			}
			return a.Usage5h < b.Usage5h
		}
	}
	sort.SliceStable(idx, func(x, y int) bool { return less(list[idx[x]], list[idx[y]]) })
	for _, i := range idx {
		rows = append(rows, list[i])
	}
	return rows, idx
}

const maxNameLength = 32

// showList switches to the instance list. UI thread only.
func (w *window) showList() {
	w.notes = map[string]*widget.Label{}
	w.details = map[string]*widget.Label{}
	w.lastChat = map[string]*widget.Label{}
	w.lastAgo = map[string]*widget.Label{}
	w.recent = nil
	w.startDetailsRefresh()
	list := w.inst.List()
	shades := rowShades(len(list))
	mode := ""
	if w.inst.Sort != nil {
		mode = w.inst.Sort()
	}
	rows := container.NewVBox()
	ordered, _ := sortedRows(list, mode)
	for i, inst := range ordered {
		rows.Add(w.listRow(inst, shades[i]))
	}

	// The order picker, top right of the heading.
	labels := make([]string, len(sortChoices))
	current := sortChoices[0].label
	for i, c := range sortChoices {
		labels[i] = c.label
		if c.mode == mode {
			current = c.label
		}
	}
	picker := widget.NewSelect(labels, nil)
	picker.SetSelected(current)
	picker.OnChanged = func(label string) {
		for _, c := range sortChoices {
			if c.label == label {
				if w.inst.SetSort != nil {
					w.inst.SetSort(c.mode)
				}
				w.showList()
				return
			}
		}
	}
	var refresh fyne.CanvasObject = layout.NewSpacer()
	if w.inst.Refresh != nil {
		refresh = widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), func() {
			w.reloadView() // what's on disk now: re-reads last opened and re-sorts
			w.autoRefresh("", 0)
		})
	}
	top := container.NewBorder(nil, nil, heading("Instances"), container.NewHBox(refresh, widget.NewLabel("Sort:"), picker))

	settings := widget.NewButtonWithIcon("Launcher settings", theme.SettingsIcon(), w.showLauncherSettings)
	gutter := theme.Size(theme.SizeNameScrollBar) // keeps the rows clear of the scrollbar
	content := screen(container.NewBorder(
		top,
		container.NewHBox(widget.NewButtonWithIcon("Add instance", theme.ContentAddIcon(), w.showAdd), layout.NewSpacer(), settings),
		nil, nil,
		container.NewVScroll(container.New(layout.NewCustomPaddedLayout(0, 0, 0, gutter), rows)),
	))
	w.listContent = content
	w.win.SetContent(content)
}

// reloadView redraws the list, or the recent conversations, if that's what is on screen
// (and nothing else: a notes or settings screen has text the user is typing). UI thread
// only.
func (w *window) reloadView() {
	switch {
	case w.listContent != nil && w.win.Content() == w.listContent:
		w.showList()
	case w.recent != nil && w.recentContent != nil && w.win.Content() == w.recentContent:
		w.showRecent(*w.recent)
	}
}

// autoRefresh asks the running instance name ("" for all) to read its usage and chats
// again, after each of the delays, and redraws what's on screen a few seconds later when
// the answer is on disk. It doesn't hold up closing the window.
func (w *window) autoRefresh(name string, delays ...time.Duration) {
	if w.inst.Refresh == nil {
		return
	}
	go func() {
		for _, d := range delays {
			time.Sleep(d)
			if w.s.isClosed() {
				return
			}
			w.inst.Refresh(name)
			time.Sleep(4 * time.Second) // the bridge answers within a few seconds
			w.runOnUI(w.reloadView)
		}
	}()
}

// lastChatParts is the title and the age of an account's latest conversation, or empty
// strings when there's nothing to show.
func (w *window) lastChatParts(name string) (title, ago string) {
	if w.inst.Recent == nil {
		return "", ""
	}
	chats, enabled := w.inst.Recent(name)
	if !enabled || len(chats) == 0 {
		return "", ""
	}
	return chats[0].Title, chats[0].Ago
}

func (w *window) listRow(inst Instance, shade color.NRGBA) fyne.CanvasObject {
	name := widget.NewLabel(inst.Display)
	name.TextStyle.Bold = true
	w.mu.Lock()
	note := widget.NewLabel(w.note[inst.Name])
	w.mu.Unlock()
	w.notes[inst.Name] = note
	note.Importance = widget.LowImportance
	note.Truncation = fyne.TextTruncateEllipsis
	note.Hidden = note.Text == "" // so the name is centered next to the buttons

	// Usage and last opened, refreshed while the list is shown.
	details := widget.NewLabel("")
	if w.inst.Details != nil {
		details.SetText(w.inst.Details(inst.Name))
	}
	details.Importance = widget.LowImportance
	details.Truncation = fyne.TextTruncateEllipsis
	details.Hidden = details.Text == ""
	w.details[inst.Name] = details

	// The latest conversation of the account (from the Usage Bridge): its title in the
	// middle of the row and how long ago on its right. They're separate labels so a title
	// in Arabic never swaps the places of the brackets or the age around it.
	chatTitle, chatAgo := w.lastChatParts(inst.Name)
	lastTitle := widget.NewLabel(chatTitle)
	lastTitle.Truncation = fyne.TextTruncateEllipsis
	lastAgo := widget.NewLabel(chatAgo)
	lastAgo.Importance = widget.LowImportance
	w.lastChat[inst.Name] = lastTitle
	w.lastAgo[inst.Name] = lastAgo
	lastTitle.Hidden, lastAgo.Hidden = chatTitle == "", chatTitle == ""
	chat := container.NewBorder(nil, nil, nil, lastAgo, lastTitle)

	// The quick note, on one line.
	quickNote := widget.NewLabel("")
	if w.inst.Notes != nil {
		quick, _ := w.inst.Notes(inst.Name)
		quickNote.SetText(strings.Join(strings.Fields(quick), " "))
	}
	quickNote.TextStyle.Italic = true
	quickNote.Importance = widget.LowImportance
	quickNote.Truncation = fyne.TextTruncateEllipsis
	quickNote.Hidden = quickNote.Text == ""

	// Launch is always last, so it lines up on the right whatever else a row has.
	buttons := container.NewHBox()
	if w.inst.Notes != nil && w.inst.SaveNotes != nil {
		b := widget.NewButtonWithIcon("", theme.DocumentIcon(), func() { w.showNotes(inst) })
		b.Importance = widget.LowImportance
		buttons.Add(b)
	}
	if w.inst.Recent != nil {
		if _, enabled := w.inst.Recent(inst.Name); enabled {
			b := widget.NewButtonWithIcon("", theme.HistoryIcon(), func() { w.showRecent(inst); w.autoRefresh(inst.Name, 0) })
			b.Importance = widget.LowImportance
			buttons.Add(b)
		}
	}
	if w.inst.Settings != nil && w.inst.Settings(inst.Name) != nil {
		b := widget.NewButtonWithIcon("", theme.SettingsIcon(), func() { w.showSettings(inst) })
		b.Importance = widget.LowImportance
		buttons.Add(b)
	}
	if inst.Deletable {
		b := widget.NewButtonWithIcon("", theme.NewErrorThemedResource(theme.DeleteIcon()), func() { w.showDelete(inst) })
		b.Importance = widget.LowImportance
		buttons.Add(b)
	}
	buttons.Add(primaryButton("Launch", theme.MediaPlayIcon(), func() { w.launch(inst.Name) }))

	// Labels pad their text, which on top of the box's gap would space the name and its
	// note far apart: overlap that padding instead.
	label := container.New(layout.NewCustomPaddedVBoxLayout(-theme.Padding()-theme.InnerPadding()), name, details, quickNote, note)
	row := container.NewBorder(nil, nil, container.NewVBox(layout.NewSpacer(), label, layout.NewSpacer()), container.NewCenter(buttons), container.NewVBox(layout.NewSpacer(), chat, layout.NewSpacer()))
	// Each row on its own shade of dark (see rowShades).
	bg := canvas.NewRectangle(shade)
	bg.CornerRadius = 8
	return container.NewStack(bg, container.NewPadded(row))
}

// showRecent switches to inst's latest conversations (from the Usage Bridge). UI thread
// only.
func (w *window) showRecent(inst Instance) {
	w.recent = &inst
	chats, _ := w.inst.Recent(inst.Name)
	list := container.NewVBox()
	if len(chats) == 0 {
		list.Add(dim("Nothing read from this account yet. Launch it once and give it a minute."))
	}
	for _, c := range chats {
		title := widget.NewLabel(c.Title)
		title.Truncation = fyne.TextTruncateEllipsis
		ago := widget.NewLabel(c.Ago)
		ago.Importance = widget.LowImportance
		list.Add(container.NewBorder(nil, nil, nil, ago, title))
		list.Add(widget.NewSeparator())
	}
	buttons := container.NewHBox(widget.NewButton("Back", func() {
		w.showList()
		w.autoRefresh("", 0) // the list shows what the accounts have now
	}))
	if w.inst.Refresh != nil {
		buttons.Add(widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), func() {
			w.reloadView()
			w.autoRefresh(inst.Name, 0)
		}))
	}
	content := screen(container.NewBorder(
		heading("Recent conversations: "+inst.Display),
		buttons,
		nil, nil,
		container.NewVScroll(list),
	))
	w.recentContent = content
	w.win.SetContent(content)
}

// setNote sets an instance's note in the list, keeping it across list rebuilds.
func (w *window) setNote(name, v string) {
	w.mu.Lock()
	w.note[name] = v
	w.mu.Unlock()
	w.runOnUI(func() {
		if l := w.notes[name]; l != nil {
			l.SetText(v)
			if v == "" {
				l.Hide()
			} else {
				l.Show()
			}
		}
	})
}

func (w *window) launch(name string) {
	w.setNote(name, "Starting…")
	w.mu.Lock()
	w.launching[name]++ // counted: Launch can be clicked again before the first finishes
	w.mu.Unlock()
	w.background(func() {
		defer func() {
			w.mu.Lock()
			if w.launching[name]--; w.launching[name] <= 0 {
				delete(w.launching, name)
			}
			w.mu.Unlock()
		}()
		if err := w.inst.Launch(name); err != nil {
			w.setNote(name, "Couldn't start: "+err.Error())
			return
		}
		w.setNote(name, "Started")
		time.AfterFunc(5*time.Second, func() { w.setNote(name, "") })
		// Claude takes a while to load; read its usage and chats once it has.
		w.autoRefresh(name, 12*time.Second, 30*time.Second)
	})
}

// showAdd switches to the add-an-instance screen. UI thread only.
func (w *window) showAdd() {
	problem := errorLabel()
	field := widget.NewEntry()
	field.SetPlaceHolder("Name, e.g. work")
	submit := func() {
		name := strings.TrimSpace(field.Text)
		if msg := w.inst.Validate(name); msg != "" {
			problem.SetText(msg)
			return
		}
		if err := w.inst.Add(name); err != nil {
			problem.SetText(err.Error())
			return
		}
		w.showList()
	}
	field.OnSubmitted = func(string) { submit() }
	field.OnChanged = func(v string) {
		if r := []rune(v); len(r) > maxNameLength {
			field.SetText(string(r[:maxNameLength]))
		}
		problem.SetText("")
	}

	w.win.SetContent(screen(container.NewBorder(
		container.NewVBox(
			heading("Add an instance"),
			dim("Each instance has its own login, settings and sessions."),
			field,
			problem,
		),
		container.NewHBox(primaryButton("Add", nil, submit), widget.NewButton("Cancel", w.showList)),
		nil, nil,
	)))
	w.win.Canvas().Focus(field)
}

// showDelete switches to the delete confirmation for inst. UI thread only.
func (w *window) showDelete(inst Instance) {
	content := container.NewVBox(heading("Delete " + inst.Display + "?"))
	var buttons *fyne.Container
	w.mu.Lock()
	starting := w.launching[inst.Name] > 0 // not holding its lock yet, so Running can't tell
	w.mu.Unlock()
	if starting || w.inst.Running(inst.Name) {
		content.Add(dim("It's open right now. Close it first, then try again."))
		buttons = container.NewHBox(widget.NewButton("Back", w.showList))
	} else {
		problem := errorLabel()
		content.Add(dim("This removes its data folder (its login, settings and local sessions) and its menu and startup shortcuts. It can't be undone."))
		content.Add(problem)

		// Both buttons lock once the delete starts: going back to the list meanwhile would
		// allow launching the instance while its folder is being removed.
		var del, cancel *widget.Button
		del = widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
			del.Disable()
			cancel.Disable()
			problem.SetText("Deleting…")
			// A big data folder takes a while to remove: keep the UI thread free.
			w.background(func() {
				err := w.inst.Delete(inst.Name)
				w.runOnUI(func() {
					if err != nil {
						del.Enable()
						cancel.Enable()
						problem.SetText(err.Error())
						return
					}
					w.showList()
				})
			})
		})
		del.Importance = widget.DangerImportance
		cancel = widget.NewButton("Cancel", w.showList)
		buttons = container.NewHBox(del, cancel)
	}
	w.win.SetContent(screen(container.NewBorder(content, buttons, nil, nil)))
}

// showSettings switches to inst's settings. Saving returns to the list right away and
// applies them in the background (creating shortcuts can take a moment), with the
// row's note saying how it went.
func (w *window) showSettings(inst Instance) {
	setup := w.inst.Settings(inst.Name)
	if setup == nil {
		return
	}
	w.win.SetContent(w.buildSetup(setup, "Save", func(checked []bool, values []string) {
		w.setNote(inst.Name, "Saving settings…")
		w.showList()
		w.background(func() {
			setup.Apply(checked, values)
			w.setNote(inst.Name, "Settings saved")
		})
	}, w.showList))
}

// showLauncherSettings switches to the launcher's settings; saving returns to the list
// and applies them in the background.
func (w *window) showLauncherSettings() {
	setup := w.inst.LauncherSettings()
	w.win.SetContent(w.buildSetup(setup, "Save", func(checked []bool, values []string) {
		w.showList()
		w.background(func() { setup.Apply(checked, values) })
	}, w.showList))
}

// startDetailsRefresh keeps the rows' usage and last opened lines current while the list
// is shown (usage changes as Claude runs). Started once; it ends with the window.
func (w *window) startDetailsRefresh() {
	if w.inst.Details == nil {
		return
	}
	w.tick.Do(func() {
		go func() {
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-w.s.closed:
					return
				case <-t.C:
					w.runOnUI(w.refreshDetails)
				}
			}
		}()
	})
}

// refreshDetails rereads every row's details. UI thread only.
func (w *window) refreshDetails() {
	for name, l := range w.lastChat {
		title, ago := w.lastChatParts(name)
		l.SetText(title)
		if a := w.lastAgo[name]; a != nil {
			a.SetText(ago)
			if title == "" {
				a.Hide()
			} else {
				a.Show()
			}
		}
		if title == "" {
			l.Hide()
		} else {
			l.Show()
		}
	}
	for name, l := range w.details {
		text := w.inst.Details(name)
		l.SetText(text)
		if text == "" {
			l.Hide()
		} else {
			l.Show()
		}
	}
}

// showNotes switches to inst's notes: the quick note shown in the list, and a longer
// Markdown note with a preview and RTL/LTR switches (Ctrl+` flips the whole note, Ctrl+\
// the current line). UI thread only.
func (w *window) showNotes(inst Instance) {
	quickText, fullText := w.inst.Notes(inst.Name)

	quick := widget.NewMultiLineEntry()
	quick.SetText(quickText)
	quick.SetPlaceHolder("Quick note (shown in the list)")
	quick.Wrapping = fyne.TextWrapWord
	quick.SetMinRowsVisible(2)

	full := widget.NewMultiLineEntry()
	full.SetText(fullText)
	full.SetPlaceHolder("Notes (Markdown)")
	full.Wrapping = fyne.TextWrapWord

	preview := widget.NewRichTextFromMarkdown("")
	preview.Wrapping = fyne.TextWrapWord
	previewBox := container.NewVScroll(preview)
	previewBox.Hide()
	body := container.NewStack(full, previewBox)

	problem := errorLabel()

	canvas := w.win.Canvas()
	wholeKey := &desktop.CustomShortcut{KeyName: fyne.KeyBackTick, Modifier: fyne.KeyModifierControl}
	lineKey := &desktop.CustomShortcut{KeyName: fyne.KeyBackslash, Modifier: fyne.KeyModifierControl}
	flipWhole := func() {
		if full.Visible() {
			full.SetText(toggleWholeDirection(full.Text))
		}
	}
	flipLine := func() {
		if full.Visible() {
			full.SetText(toggleLineDirection(full.Text, full.CursorRow))
		}
	}
	canvas.AddShortcut(wholeKey, func(fyne.Shortcut) { flipWhole() })
	canvas.AddShortcut(lineKey, func(fyne.Shortcut) { flipLine() })
	leave := func() {
		canvas.RemoveShortcut(wholeKey)
		canvas.RemoveShortcut(lineKey)
		w.showList()
	}

	save := func() {
		if err := w.inst.SaveNotes(inst.Name, quick.Text, full.Text); err != nil {
			problem.SetText("Couldn't save: " + err.Error())
			return
		}
		leave()
	}

	previewing := false
	var previewBtn *widget.Button
	previewBtn = widget.NewButton("Preview", func() {
		previewing = !previewing
		if previewing {
			preview.ParseMarkdown(full.Text)
			full.Hide()
			previewBox.Show()
			previewBtn.SetText("Edit")
		} else {
			previewBox.Hide()
			full.Show()
			previewBtn.SetText("Preview")
		}
	})

	w.win.SetContent(screen(container.NewBorder(
		container.NewVBox(heading("Notes: "+inst.Display), quick),
		container.NewVBox(problem, container.NewHBox(
			primaryButton("Save", nil, save),
			widget.NewButton("Cancel", leave),
			previewBtn,
			widget.NewButton("RTL/LTR", flipWhole),
			widget.NewButton("Line", flipLine),
		)),
		nil, nil,
		body,
	)))
}
