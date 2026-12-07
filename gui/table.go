package gui

import (
	"fmt"
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
)

// tableLayout is the instance list: every row has a background and cols cells, and a
// column is as wide as its widest cell, so the cells of different rows line up (the
// names are all as wide as the longest, and so on). The flex column takes whatever
// width is left. The container's objects go row by row: background, cell 0, cell 1...
// Hidden cells take no room; a column with no visible cell vanishes, gap included.
type tableLayout struct {
	cols, flex int
}

const (
	tablePadX = 12 // inside a row, at its edges
	tablePadY = 6
	tableGap  = 16 // between columns
)

func (t *tableLayout) metrics(objs []fyne.CanvasObject) (widths, heights []float32) {
	n := t.cols + 1
	rows := len(objs) / n
	widths = make([]float32, t.cols)
	heights = make([]float32, rows)
	for r := 0; r < rows; r++ {
		for c := 0; c < t.cols; c++ {
			o := objs[r*n+1+c]
			if !o.Visible() {
				continue
			}
			ms := o.MinSize()
			if ms.Width > widths[c] {
				widths[c] = ms.Width
			}
			if ms.Height > heights[r] {
				heights[r] = ms.Height
			}
		}
		heights[r] += 2 * tablePadY
	}
	return widths, heights
}

func (t *tableLayout) shown(widths []float32) (count int) {
	for _, w := range widths {
		if w > 0 {
			count++
		}
	}
	return count
}

func (t *tableLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	if len(objs) < t.cols+1 {
		return fyne.NewSize(0, 0)
	}
	widths, heights := t.metrics(objs)
	var w, h float32
	for _, cw := range widths {
		w += cw
	}
	if n := t.shown(widths); n > 1 {
		w += float32(n-1) * tableGap
	}
	w += 2 * tablePadX
	for _, rh := range heights {
		h += rh
	}
	if len(heights) > 1 {
		h += float32(len(heights)-1) * 4
	}
	return fyne.NewSize(w, h)
}

func (t *tableLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	if len(objs) < t.cols+1 {
		return
	}
	n := t.cols + 1
	widths, heights := t.metrics(objs)
	used := float32(2 * tablePadX)
	for _, cw := range widths {
		used += cw
	}
	if c := t.shown(widths); c > 1 {
		used += float32(c-1) * tableGap
	}
	if t.flex >= 0 && t.flex < t.cols && widths[t.flex] > 0 && size.Width > used {
		widths[t.flex] += size.Width - used
	}
	var y float32
	for r, rh := range heights {
		objs[r*n].Move(fyne.NewPos(0, y))
		objs[r*n].Resize(fyne.NewSize(size.Width, rh))
		x := float32(tablePadX)
		for c := 0; c < t.cols; c++ {
			if widths[c] == 0 {
				continue
			}
			o := objs[r*n+1+c]
			if o.Visible() {
				h := o.MinSize().Height
				o.Move(fyne.NewPos(x, y+(rh-h)/2))
				o.Resize(fyne.NewSize(widths[c], h))
			}
			x += widths[c] + tableGap
		}
		y += rh + 4
	}
}

// usageBar is a thin horizontal bar, filled to a fraction in a color.
type usageBar struct {
	obj    *fyne.Container
	fill   *canvas.Rectangle
	layout *barLayout
}

type barLayout struct {
	frac float64
	h    float32
}

func (b *barLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(90, b.h) }

func (b *barLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	y := (size.Height - b.h) / 2
	objs[0].Move(fyne.NewPos(0, y))
	objs[0].Resize(fyne.NewSize(size.Width, b.h))
	w := size.Width * float32(b.frac)
	if b.frac > 0 && w < b.h {
		w = b.h // a rounded end needs at least its own width
	}
	objs[1].Move(fyne.NewPos(0, y))
	objs[1].Resize(fyne.NewSize(w, b.h))
}

func newUsageBar() *usageBar {
	track := canvas.NewRectangle(trackColor)
	track.CornerRadius = 4
	fill := canvas.NewRectangle(trackColor)
	fill.CornerRadius = 4
	l := &barLayout{h: 8}
	return &usageBar{obj: container.New(l, track, fill), fill: fill, layout: l}
}

// set fills the bar to used percent (negative: unknown, empty) in color c.
func (b *usageBar) set(used float64, c color.NRGBA) {
	if used < 0 {
		used = 0
	}
	if used > 100 {
		used = 100
	}
	b.layout.frac = used / 100
	b.fill.FillColor = c
	b.fill.Refresh()
	b.obj.Refresh()
}

// Usage levels: how much of a limit is used decides the color of its bar and of the
// badge on the row's right.
var (
	levelGreen  = rgb(0x3FB950) // plenty left
	levelYellow = rgb(0xE0B340) // close to the limit
	levelRed    = rgb(0xE5484D) // used up
	levelGrey   = rgb(0x6E6D68) // unknown
)

const (
	yellowFrom = 75.0 // percent used
	redFrom    = 98.0
)

func levelColor(used float64) color.NRGBA {
	switch {
	case used < 0:
		return levelGrey
	case used >= redFrom:
		return levelRed
	case used >= yellowFrom:
		return levelYellow
	}
	return levelGreen
}

// UsageInfo is an instance's usage for the list. Percentages are used, not free; -1
// means not reported.
type UsageInfo struct {
	Hidden   bool // the user turned usage off
	FiveHour float64
	Weekly   float64
	// When each limit resets (Unix ms), 0 if unknown or already past.
	FiveResetsAt, WeekResetsAt int64
	Stale                      string // "2 hours ago" when the reading is old, else ""
}

// freeBadge says how much is left, for the badge: its color's level, its text and a
// second line. The tighter of the two limits counts.
func freeBadge(u UsageInfo, now time.Time) (level color.NRGBA, text, sub string) {
	if u.FiveHour < 0 && u.Weekly < 0 {
		return levelGrey, "–", "no reading"
	}
	used, name, resets := u.FiveHour, "5h", u.FiveResetsAt
	if u.Weekly > used {
		used, name, resets = u.Weekly, "7d", u.WeekResetsAt
	}
	level = levelColor(used)
	if used >= redFrom {
		text = "Used up"
	} else {
		text = fmt.Sprintf("%.0f%% free", 100-used)
	}
	switch {
	case level != levelGreen && resets > 0:
		if d := time.UnixMilli(resets).Sub(now); d > 0 {
			sub = name + " resets in " + durationText(d)
		}
	case level != levelGreen:
		sub = name + " limit"
	}
	if sub == "" && u.Stale != "" {
		sub = u.Stale
	}
	return level, text, sub
}

func durationText(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%dd %dh", int(d.Hours())/24, int(d.Hours())%24)
	case d >= time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	}
	m := int(d.Minutes())
	if m < 1 {
		m = 1
	}
	return fmt.Sprintf("%dm", m)
}

// sizer is an invisible box of a given minimum size, to keep a slot's room.
func sizer(s fyne.Size) fyne.CanvasObject {
	r := canvas.NewRectangle(color.Transparent)
	r.SetMinSize(s)
	return r
}
