package gui

import (
	"fmt"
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

	// CloseAll force-closes every open Claude (the button next to Launcher settings; it
	// asks first). It runs on a background goroutine. Optional.
	CloseAll func() error
	// CloseInstance force-closes one instance (the stop button in its row; it asks
	// first). It runs on a background goroutine. Optional.
	CloseInstance func(name string) error
	// LastOpened returns the text of an instance's last opened column ("3 hours ago",
	// "Open now"), or "" to leave it empty. It's asked again every few seconds while the
	// list is shown, and runs on the UI thread, so it should only read small files.
	LastOpened func(name string) string
	// Usage returns an instance's usage for the bars and the free-usage badge (same
	// rules as LastOpened). Optional.
	Usage func(name string) UsageInfo
	// FontScales returns the font sizes in percent by key (FontGlobal, FontNames...);
	// a missing key is 100. Optional.
	FontScales func() map[string]int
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
	w.applyFonts()
	if sz := w.win.Canvas().Size(); sz.Width < listMinWidth {
		w.win.Resize(fyne.NewSize(listMinWidth, fyne.Max(sz.Height, 560)))
	}
	w.notes = map[string]*widget.Label{}
	w.rows = map[string]*rowView{}
	w.recent = nil
	w.startDetailsRefresh()
	list := w.inst.List()
	shades := rowShades(len(list))
	mode := ""
	if w.inst.Sort != nil {
		mode = w.inst.Sort()
	}
	// One table for all rows, so each column is as wide as its widest cell.
	table := container.New(&tableLayout{cols: colCount, flex: colChat})
	ordered, _ := sortedRows(list, mode)
	w.shownOrder = orderKey(ordered)
	for i, inst := range ordered {
		for _, o := range w.listRow(inst, shades[i]) {
			table.Add(o)
		}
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
		refresh = widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), func() {
			w.reloadView() // what's on disk now: re-reads last opened and re-sorts
			w.autoRefresh("", 0)
		})
	}
	top := container.NewBorder(nil, nil, heading("Instances"), container.NewHBox(refresh, widget.NewLabel("Sort:"), picker))

	settings := widget.NewButtonWithIcon("", theme.SettingsIcon(), w.showLauncherSettings)
	bottomRight := container.NewHBox()
	if w.inst.CloseAll != nil {
		closeAll := widget.NewButtonWithIcon("", theme.MediaStopIcon(), nil)
		closeAll.OnTapped = func() { w.showCloseAll(closeAll) }
		closeAll.Importance = widget.DangerImportance
		bottomRight.Add(closeAll)
	}
	bottomRight.Add(settings)
	gutter := theme.Size(theme.SizeNameScrollBar) // keeps the rows clear of the scrollbar
	content := screen(container.NewBorder(
		top,
		container.NewHBox(widget.NewButtonWithIcon("", theme.ContentAddIcon(), w.showAdd), layout.NewSpacer(), bottomRight),
		nil, nil,
		container.NewVScroll(container.New(layout.NewCustomPaddedLayout(0, 0, 0, gutter), table)),
	))
	w.listContent = content
	w.win.SetContent(content)
	w.refreshRows()
}

// orderKey is the instances' names in the order given, to compare two orders.
func orderKey(rows []Instance) string {
	names := make([]string, len(rows))
	for i, r := range rows {
		names[i] = r.Name
	}
	return strings.Join(names, "\x00")
}

// syncList brings the list on screen up to date: the rows are filled in place, and the
// whole list is rebuilt only when the order changed (a rebuild jumps the scrolling back
// to the top). Does nothing when another screen is shown. UI thread only.
func (w *window) syncList() {
	if w.listContent == nil || w.win.Content() != w.listContent {
		return
	}
	mode := ""
	if w.inst.Sort != nil {
		mode = w.inst.Sort()
	}
	ordered, _ := sortedRows(w.inst.List(), mode)
	if orderKey(ordered) != w.shownOrder {
		w.showList()
		return
	}
	w.refreshRows()
}

// stateSignature is everything the list shows that can change on its own: which
// instances are open, when they were last opened, their usage and latest conversation.
// (Not the "3 minutes ago" texts: they change with the clock, and the 30 second refresh
// keeps them.) Two equal signatures mean the list is up to date.
func (w *window) stateSignature() string {
	var b strings.Builder
	for _, inst := range w.inst.List() {
		fmt.Fprintf(&b, "%s|%d|%.1f|%t|", inst.Name, inst.LastOpened, inst.Usage5h, w.inst.Running(inst.Name))
		if w.inst.Usage != nil {
			fmt.Fprintf(&b, "%v|", w.inst.Usage(inst.Name))
		}
		title, _ := w.lastChatParts(inst.Name)
		b.WriteString(title)
		b.WriteByte(';')
	}
	return b.String()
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

// The list's columns, left to right.
const (
	colName    = iota // name, with the usage bars under it
	colChat           // the latest conversation (and the note), centered; takes the spare width
	colOpened         // when the instance was last opened
	colFree           // the free-usage badge
	colButtons        // notes, recent, settings, delete and launch
	colCount
)

// rowView is the parts of a row that change while the list is shown.
type rowView struct {
	title, chatAge, quick, status *widget.Label
	opened                        *widget.Label
	openedCell                    *fyne.Container
	usageBox                      *fyne.Container
	bar5, bar7                    *usageBar
	pct5, pct7                    *widget.Label
	freeCell                      *fyne.Container
	dot                           *canvas.Circle
	freeText, freeSub             *widget.Label
	stopBtn                       *widget.Button // closes just this instance; enabled while it's open
}

// partLabel is a label in one of the list's parts (its size follows that part's font
// setting).
func partLabel(size fyne.ThemeSizeName, low bool) *widget.Label {
	l := widget.NewLabel("")
	l.SizeName = size
	if low {
		l.Importance = widget.LowImportance
	}
	return l
}

// usageLine is "5h  [bar]  92%": the bar fills as the limit is used.
func usageLine(tag string) (row fyne.CanvasObject, bar *usageBar, pct *widget.Label) {
	t := partLabel(sizeRowUsage, true)
	t.SetText(tag)
	pct = partLabel(sizeRowUsage, false)
	pct.Alignment = fyne.TextAlignTrailing
	bar = newUsageBar()
	// A fixed room for the number, so the bars of all rows end at the same place.
	room := fyne.MeasureText("100%", theme.Size(sizeRowUsage), fyne.TextStyle{}).Width + 2*theme.InnerPadding()
	right := container.NewStack(sizer(fyne.NewSize(room, 0)), pct)
	return container.NewBorder(nil, nil, t, right, bar.obj), bar, pct
}

// slot returns b, or an invisible box of its size when there's no such button, so the
// buttons of every row line up.
func slot(b fyne.CanvasObject, size fyne.Size) fyne.CanvasObject {
	if b == nil {
		return sizer(size)
	}
	return b
}

func (w *window) listRow(inst Instance, shade color.NRGBA) []fyne.CanvasObject {
	rv := &rowView{}
	w.rows[inst.Name] = rv

	// Column: name, with its usage bars under it.
	name := widget.NewLabel(inst.Display)
	name.TextStyle.Bold = true
	name.SizeName = sizeRowName
	var row5, row7 fyne.CanvasObject
	row5, rv.bar5, rv.pct5 = usageLine("5h")
	row7, rv.bar7, rv.pct7 = usageLine("7d")
	rv.usageBox = container.New(layout.NewCustomPaddedVBoxLayout(-theme.Padding()-theme.InnerPadding()), row5, row7)
	nameCell := container.New(layout.NewCustomPaddedVBoxLayout(-theme.Padding()-theme.InnerPadding()), name, rv.usageBox)

	// Column: the latest conversation of the account (from the Usage Bridge), centered,
	// right-to-left or left-to-right by its first letter; under it how long ago, the
	// quick note and what the launcher is doing (Starting...).
	rv.title = partLabel(sizeRowChat, false)
	rv.title.Alignment = fyne.TextAlignCenter
	rv.title.Truncation = fyne.TextTruncateEllipsis
	rv.chatAge = partLabel(sizeRowChatAge, true)
	rv.chatAge.Alignment = fyne.TextAlignCenter
	rv.quick = partLabel(sizeRowNote, true)
	rv.quick.Alignment = fyne.TextAlignCenter
	rv.quick.TextStyle.Italic = true
	rv.quick.Truncation = fyne.TextTruncateEllipsis
	rv.status = partLabel(sizeRowNote, true)
	rv.status.Alignment = fyne.TextAlignCenter
	rv.status.Truncation = fyne.TextTruncateEllipsis
	w.notes[inst.Name] = rv.status
	w.mu.Lock()
	rv.status.SetText(w.note[inst.Name])
	w.mu.Unlock()
	rv.status.Hidden = rv.status.Text == ""
	chatCell := container.New(layout.NewCustomPaddedVBoxLayout(-theme.Padding()-theme.InnerPadding()), rv.title, rv.chatAge, rv.quick, rv.status)

	// Column: last opened.
	caption := partLabel(sizeRowOpened, true)
	caption.Alignment = fyne.TextAlignCenter
	caption.SetText("Last opened")
	rv.opened = partLabel(sizeRowOpened, false)
	rv.opened.Alignment = fyne.TextAlignCenter
	rv.openedCell = container.New(layout.NewCustomPaddedVBoxLayout(-theme.Padding()-theme.InnerPadding()), caption, rv.opened)

	// Column: the badge. Green: plenty left; yellow: close to the limit; red: used up.
	rv.dot = canvas.NewCircle(levelGrey)
	dotBox := container.NewStack(sizer(fyne.NewSize(14, 14)), rv.dot)
	rv.freeText = partLabel(sizeRowUsage, false)
	rv.freeText.TextStyle.Bold = true
	rv.freeSub = partLabel(sizeRowUsage, true)
	rv.freeSub.Alignment = fyne.TextAlignCenter
	rv.freeCell = container.NewCenter(container.New(layout.NewCustomPaddedVBoxLayout(-theme.Padding()-theme.InnerPadding()),
		container.NewHBox(container.NewCenter(dotBox), rv.freeText), rv.freeSub))

	// Column: the buttons, icons only. A missing one leaves its place empty. Launch is
	// always last, so it lines up on the right whatever else a row has.
	iconSize := widget.NewButtonWithIcon("", theme.DocumentIcon(), nil).MinSize()
	icon := func(res fyne.Resource, onClick func()) fyne.CanvasObject {
		b := widget.NewButtonWithIcon("", res, onClick)
		b.Importance = widget.LowImportance
		return b
	}
	var notesBtn, recentBtn, settingsBtn, deleteBtn fyne.CanvasObject
	if w.inst.Notes != nil && w.inst.SaveNotes != nil {
		notesBtn = icon(theme.DocumentIcon(), func() { w.showNotes(inst) })
	}
	if w.inst.Recent != nil {
		if _, enabled := w.inst.Recent(inst.Name); enabled {
			recentBtn = icon(theme.HistoryIcon(), func() { w.showRecent(inst); w.autoRefresh(inst.Name, 0) })
		}
	}
	if w.inst.Settings != nil && w.inst.Settings(inst.Name) != nil {
		settingsBtn = icon(theme.SettingsIcon(), func() { w.showSettings(inst) })
	}
	// The main instance is the default one (the official install's folder and
	// sessions), so it has no delete button; its place is kept.
	if inst.Deletable {
		deleteBtn = icon(theme.NewErrorThemedResource(theme.DeleteIcon()), func() { w.showDelete(inst) })
	}
	var stopBtn fyne.CanvasObject
	if w.inst.CloseInstance != nil {
		rv.stopBtn = widget.NewButtonWithIcon("", theme.NewErrorThemedResource(theme.MediaStopIcon()), nil)
		rv.stopBtn.Importance = widget.LowImportance
		rv.stopBtn.OnTapped = func() { w.showCloseOne(rv.stopBtn, inst) }
		stopBtn = rv.stopBtn
	}
	launch := primaryButton("", theme.MediaPlayIcon(), func() { w.launch(inst.Name) })
	buttons := container.NewHBox(slot(notesBtn, iconSize), slot(recentBtn, iconSize), slot(settingsBtn, iconSize), slot(deleteBtn, iconSize), slot(stopBtn, iconSize), launch)

	// Each row on its own shade of dark (see rowShades).
	bg := canvas.NewRectangle(shade)
	bg.CornerRadius = 8

	w.fillRow(inst.Name)
	cells := make([]fyne.CanvasObject, colCount+1)
	cells[0] = bg
	cells[1+colName], cells[1+colChat], cells[1+colOpened], cells[1+colFree], cells[1+colButtons] =
		nameCell, chatCell, rv.openedCell, rv.freeCell, buttons
	return cells
}

// fillRow sets a row's changing parts from the launcher's current data. UI thread only.
func (w *window) fillRow(name string) {
	rv := w.rows[name]
	if rv == nil {
		return
	}
	show := func(l *widget.Label) {
		if l.Text == "" {
			l.Hide()
		} else {
			l.Show()
		}
	}

	if rv.stopBtn != nil { // only an open instance can be closed
		if w.inst.Running != nil && w.inst.Running(name) {
			rv.stopBtn.Enable()
		} else {
			rv.stopBtn.Disable()
		}
	}

	title, ago := w.lastChatParts(name)
	rv.title.SetText(dirText(title))
	rv.chatAge.SetText(ago)
	show(rv.title)
	show(rv.chatAge)

	quick := ""
	if w.inst.Notes != nil {
		q, _ := w.inst.Notes(name)
		quick = strings.Join(strings.Fields(q), " ")
	}
	rv.quick.SetText(dirText(quick))
	show(rv.quick)

	opened := ""
	if w.inst.LastOpened != nil {
		opened = w.inst.LastOpened(name)
	}
	rv.opened.SetText(opened)
	if opened == "" {
		rv.openedCell.Hide()
	} else {
		rv.openedCell.Show()
	}

	u := UsageInfo{Hidden: true}
	if w.inst.Usage != nil {
		u = w.inst.Usage(name)
	}
	if u.Hidden {
		rv.usageBox.Hide()
		rv.freeCell.Hide()
		return
	}
	rv.usageBox.Show()
	rv.freeCell.Show()
	set := func(bar *usageBar, pct *widget.Label, used float64) {
		bar.set(used, levelColor(used))
		if used < 0 {
			pct.SetText("–")
		} else {
			pct.SetText(fmt.Sprintf("%.0f%%", used))
		}
	}
	set(rv.bar5, rv.pct5, u.FiveHour)
	set(rv.bar7, rv.pct7, u.Weekly)

	level, text, sub := freeBadge(u, time.Now())
	rv.dot.FillColor = level
	rv.dot.Refresh()
	rv.freeText.SetText(text)
	rv.freeSub.SetText(sub)
	show(rv.freeSub)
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
		title := widget.NewLabel(dirText(c.Title))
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

// openNames returns the display names of the instances that are open now.
func (w *window) openNames() []string {
	var open []string
	for _, inst := range w.inst.List() {
		if w.inst.Running(inst.Name) {
			open = append(open, inst.Display)
		}
	}
	return open
}

// showCloseAll asks before force-closing every open Claude, in a small popup above the
// button (like a tooltip) rather than a screen of its own. UI thread only.
func (w *window) showCloseAll(anchor fyne.CanvasObject) {
	open := w.openNames()
	message := "No Claude is open."
	if len(open) > 0 {
		message = fmt.Sprintf("%d open: %s.\nThey're closed at once, so anything unsent in them is lost.", len(open), strings.Join(open, ", "))
	}
	w.confirmClose(anchor, "Close all Claude?", message, len(open) > 0, w.inst.CloseAll, w.openNames)
}

// showCloseOne is the same popup for one instance (the stop button of its row).
func (w *window) showCloseOne(anchor fyne.CanvasObject, inst Instance) {
	running := w.inst.Running(inst.Name)
	message := inst.Display + " isn't open."
	if running {
		message = "It's closed at once, so anything unsent in it is lost."
	}
	w.confirmClose(anchor, "Close "+inst.Display+"?", message, running,
		func() error { return w.inst.CloseInstance(inst.Name) },
		func() []string {
			if w.inst.Running(inst.Name) {
				return []string{inst.Display}
			}
			return nil
		})
}

// confirmClose shows the small close popup above anchor (right edges lined up). With
// canClose false there's only an OK button. closeFn runs on a background goroutine;
// afterwards stillOpen says what is open, and anything left is reported in the popup.
// UI thread only.
func (w *window) confirmClose(anchor fyne.CanvasObject, title, message string, canClose bool, closeFn func() error, stillOpen func() []string) {
	if old := w.closePopup; old != nil { // tapping the button again closes the popup
		w.closePopup = nil
		if old.Visible() { // (one tapped away is already hidden: open a fresh one)
			old.Hide()
			return
		}
	}
	heading := widget.NewLabel(title)
	heading.TextStyle.Bold = true
	text := widget.NewLabel(message)
	text.Wrapping = fyne.TextWrapWord
	problem := errorLabel()
	var popup *widget.PopUp
	dismiss := func() {
		popup.Hide()
		if w.closePopup == popup {
			w.closePopup = nil
		}
	}

	var buttons fyne.CanvasObject
	if !canClose {
		buttons = container.NewHBox(widget.NewButton("OK", dismiss))
	} else {
		var closeBtn, cancel *widget.Button
		closeBtn = widget.NewButtonWithIcon("Close", theme.MediaStopIcon(), func() {
			closeBtn.Disable()
			cancel.Disable()
			problem.SetText("Closing…")
			w.background(func() {
				err := closeFn()
				time.Sleep(time.Second) // let the processes go before asking who's still open
				left := stillOpen()
				w.runOnUI(func() {
					if err == nil && len(left) > 0 {
						err = fmt.Errorf("still open: %s", strings.Join(left, ", "))
					}
					if err != nil {
						closeBtn.Enable()
						cancel.Enable()
						problem.SetText(err.Error())
						if w.closePopup == popup { // tapped away meanwhile: show the problem again
							popup.Show()
						}
						return
					}
					dismiss()
					w.syncList()
				})
			})
		})
		closeBtn.Importance = widget.DangerImportance
		cancel = widget.NewButton("Cancel", dismiss)
		buttons = container.NewHBox(closeBtn, cancel)
	}

	body := container.NewVBox(heading, text, problem, buttons)
	popup = widget.NewPopUp(container.NewStack(sizer(fyne.NewSize(300, 0)), container.NewPadded(body)), w.win.Canvas())
	w.closePopup = popup

	// Above the anchor, its right edge lined up with the anchor's; below it when
	// there's no room above (a row near the top).
	size := popup.MinSize()
	popup.Resize(size)
	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(anchor)
	x := pos.X + anchor.Size().Width - size.Width
	y := pos.Y - size.Height - theme.Padding()
	if y < theme.Padding() {
		y = pos.Y + anchor.Size().Height + theme.Padding()
	}
	popup.ShowAtPosition(fyne.NewPos(fyne.Max(x, theme.Padding()), y))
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
		w.background(func() {
			setup.Apply(checked, values)
			w.runOnUI(w.showList) // the saved settings (font sizes, what to show) take effect
		})
	}, w.showList))
}

// startDetailsRefresh keeps the rows current while the list is shown: every 30 seconds
// it rereads what's on disk, and every minute it also asks the open instances to read
// their usage and conversations again (otherwise a chat started in an open Claude
// wouldn't show until Refresh). Started once; it ends with the window.
func (w *window) startDetailsRefresh() {
	w.tick.Do(func() {
		// Every couple of seconds, look for a change (an instance opened or closed, a new
		// conversation, usage read) and show it at once, so nobody has to press Refresh.
		go func() {
			t := time.NewTicker(2 * time.Second)
			defer t.Stop()
			last := w.stateSignature()
			for {
				select {
				case <-w.s.closed:
					return
				case <-t.C:
					if sig := w.stateSignature(); sig != last {
						last = sig
						w.runOnUI(w.syncList)
					}
				}
			}
		}()
		go func() {
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			n := 0
			for {
				select {
				case <-w.s.closed:
					return
				case <-t.C:
					n++
					if n%2 == 0 && w.inst.Refresh != nil {
						w.inst.Refresh("") // open instances only; answers within seconds
						time.Sleep(4 * time.Second)
					}
					w.runOnUI(w.refreshRows)
				}
			}
		}()
	})
}

// refreshRows rereads every row's data. UI thread only.
func (w *window) refreshRows() {
	for name := range w.rows {
		w.fillRow(name)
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
