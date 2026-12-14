//go:build linux

package gtkui

import (
	"github.com/jwijenbergh/puregotk/v4/gtk"
	"github.com/jwijenbergh/puregotk/v4/pango"
	"github.com/maussoft/web4win/internal/app"
)

// list is the app.SuggestList: a popover under the address bar, which
// keeps the focus.
type list struct {
	w     *Window
	pop   *gtk.Popover
	room  *gtk.ScrolledWindow // makes the rows as wide as the address bar
	rows  *gtk.ListBox
	shown int // the number of rows
}

func newList(w *Window) *list {
	l := &list{w: w, pop: gtk.NewPopover(), room: gtk.NewScrolledWindow(), rows: gtk.NewListBox()}
	l.rows.SetSelectionMode(gtk.SelectionSingleValue)
	l.room.SetPolicy(gtk.PolicyExternalValue, gtk.PolicyNeverValue)
	l.room.SetChild(&l.rows.Widget)
	l.pop.SetChild(&l.room.Widget)
	l.pop.SetAutohide(false)
	l.pop.SetCanFocus(false)
	l.pop.SetHasArrow(false)
	l.pop.AddCssClass("suggest")
	l.pop.SetPosition(gtk.PosBottomValue)
	l.pop.SetParent(&w.addr.entry.Widget)

	click := gtk.NewGestureClick()
	click.SetButton(0)
	click.SetPropagationPhase(gtk.PhaseCaptureValue)
	down := func(_ gtk.GestureClick, _ int32, _, y float64) {
		row := l.rows.GetRowAtY(int32(y))
		if row == nil {
			return
		}
		i := int(row.GetIndex())
		switch click.GetCurrentButton() {
		case 1:
			w.Post(func() { w.b.Sug.Pick(i) }) // which takes the row away
		case 2:
			w.Post(func() { w.b.Sug.PickInTab(i) })
		}
	}
	click.ConnectPressed(&down)
	l.rows.AddController(&click.EventController)
	return l
}

// Show implements app.SuggestList.
func (l *list) Show() {
	if l.Visible() && l.shown != len(l.w.b.Sug.Items) {
		l.pop.Popdown() // it does not get lower while it is open
	}
	l.shown = len(l.w.b.Sug.Items)
	l.rows.RemoveAll()
	for _, v := range l.w.b.Sug.Items {
		box := gtk.NewBox(gtk.OrientationHorizontalValue, 8)
		box.Append(&gtk.NewImageFromIconName("document-open-recent-symbolic").Widget)
		text := func(s string) *gtk.Label {
			n := gtk.NewLabel(s)
			n.SetEllipsize(pango.EllipsizeEndValue)
			n.SetSingleLineMode(true)
			n.SetXalign(0)
			box.Append(&n.Widget)
			return n
		}
		if v.Title != "" && v.Title != v.URL {
			text(v.Title)
		}
		url := text(app.DisplayURL(v.URL))
		url.SetHexpand(true)
		url.AddCssClass("dim-label")
		row := gtk.NewListBoxRow()
		row.SetChild(&box.Widget)
		l.rows.Append(&row.Widget)
	}
	l.Redraw()
	l.room.SetSizeRequest(l.w.addr.entry.GetWidth(), -1)
	l.pop.Popup()
}

// Hide implements app.SuggestList.
func (l *list) Hide() {
	if l.Visible() {
		l.pop.Popdown()
	}
}

// Visible implements app.SuggestList.
func (l *list) Visible() bool { return l.pop.GetVisible() }

// Redraw implements app.SuggestList.
func (l *list) Redraw() {
	if i := l.w.b.Sug.Sel; i >= 0 {
		l.rows.SelectRow(l.rows.GetRowAtIndex(int32(i)))
	} else {
		l.rows.UnselectAll()
	}
}
