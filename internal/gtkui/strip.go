//go:build linux

package gtkui

import (
	"math"

	"github.com/jwijenbergh/puregotk/v4/gdk"
	"github.com/jwijenbergh/puregotk/v4/gtk"
	"github.com/jwijenbergh/puregotk/v4/pango"
	"github.com/maussoft/web4win/internal/app"
)

const (
	tabMax  = 240
	tabMin  = 40
	tabFull = 90 // narrower ones have no close button, except the active one
)

// strip is the tab strip. Its clicks are handled in one place for all the
// tabs.
type strip struct {
	w      *Window
	box    *gtk.Box // all of it
	scroll *gtk.ScrolledWindow
	row    *gtk.Box
	tabs   []*tabWidget // a widget for each tab, from left to right
	width  int32        // of each tab

	active  int  // the index of the active tab
	reveals bool // scroll to it when there is room for it
}

// tabWidget shows one tab; which one can change.
type tabWidget struct {
	box    *gtk.Box
	dot    *gtk.Box // while the page loads
	title  *gtk.Label
	close  *gtk.Image
	text   string
	active bool
}

func newStrip(w *Window) *strip {
	s := &strip{w: w, box: gtk.NewBox(gtk.OrientationHorizontalValue, 4), scroll: gtk.NewScrolledWindow(), row: gtk.NewBox(gtk.OrientationHorizontalValue, 0)}
	s.box.AddCssClass("tabs")
	s.scroll.SetPolicy(gtk.PolicyExternalValue, gtk.PolicyNeverValue)
	s.scroll.SetPropagateNaturalWidth(true)
	s.scroll.SetChild(&s.row.Widget)
	s.scroll.SetHexpand(false) // the titles in it do
	plus := gtk.NewButtonFromIconName("list-add-symbolic")
	plus.SetHasFrame(false)
	plus.SetFocusOnClick(false)
	plus.SetTooltipText("New tab (Ctrl+T)")
	plus.SetValign(gtk.AlignCenterValue)
	add := func(gtk.Button) { w.b.Run(app.CmdNewTab) }
	plus.ConnectClicked(&add)
	s.box.Append(&s.scroll.Widget)
	s.box.Append(&plus.Widget)

	// The tabs can change by what is done here, so that waits until the
	// click is handled.
	click := gtk.NewGestureClick()
	click.SetButton(0)
	down := func(_ gtk.GestureClick, n int32, x, y float64) {
		t, onClose := s.at(x, y)
		switch click.GetCurrentButton() {
		case 1:
			switch {
			case t == nil && n == 2:
				w.Post(func() { w.b.Run(app.CmdNewTab) })
			case t == nil:
			case onClose:
				w.Post(func() { w.b.CloseTab(t) })
			default:
				w.Post(func() { w.b.SwitchTo(t) })
			}
		case 3:
			if t != nil {
				w.commandMenu(w.b.TabMenu(t), &s.box.Widget, gdk.Rectangle{X: int32(x), Y: int32(y), Width: 1, Height: 1}, gtk.AlignStartValue)
			}
		}
	}
	click.ConnectPressed(&down)
	up := func(_ gtk.GestureClick, _ int32, x, y float64) {
		if t, _ := s.at(x, y); t != nil && click.GetCurrentButton() == 2 {
			w.Post(func() { w.b.CloseTab(t) })
		}
	}
	click.ConnectReleased(&up)
	s.box.AddController(&click.EventController)

	wheel := gtk.NewEventControllerScroll(gtk.EventControllerScrollBothAxesValue)
	turned := func(_ gtk.EventControllerScroll, dx, dy float64) bool {
		by := dx + dy
		if wheel.GetUnit() == gdk.ScrollUnitWheelValue {
			by *= float64(s.width)
		}
		a := s.scroll.GetHadjustment()
		a.SetValue(a.GetValue() + by)
		return true
	}
	wheel.ConnectScroll(&turned)
	wheel.SetPropagationPhase(gtk.PhaseCaptureValue)
	s.box.AddController(&wheel.EventController)

	// When the tabs have their places.
	changed := func(gtk.Adjustment) { w.Post(s.reveal) }
	s.scroll.GetHadjustment().ConnectChanged(&changed)
	return s
}

// at returns the tab at x, y of the strip, or nil, and whether that is on
// its close button.
func (s *strip) at(x, y float64) (t *app.Tab, onClose bool) {
	hit := s.box.Pick(x, y, gtk.PickDefaultValue)
	if hit == nil {
		return nil, false
	}
	for i, t := range s.w.b.Tabs() {
		if i < len(s.tabs) && (hit.GoPointer() == s.tabs[i].box.GoPointer() || hit.IsAncestor(&s.tabs[i].box.Widget)) {
			return t, hit.GoPointer() == s.tabs[i].close.GoPointer()
		}
	}
	return nil, false
}

// TabsChanged implements app.Window.
func (w *Window) TabsChanged() { w.strip.update() }

// update shows the tabs as they are now.
func (s *strip) update() {
	tabs := s.w.b.Tabs()
	for len(s.tabs) < len(tabs) {
		t := newTabWidget()
		s.row.Append(&t.box.Widget)
		s.tabs = append(s.tabs, t)
		s.reveals = true
	}
	for n := len(s.tabs) - 1; n >= len(tabs); n-- {
		s.row.Remove(&s.tabs[n].box.Widget)
		s.tabs = s.tabs[:n]
		s.reveals = true
	}
	for i, t := range tabs {
		w := s.tabs[i]
		if active := t == s.w.b.Current(); active != w.active {
			w.active = active
			if active {
				w.box.AddCssClass("active")
			} else {
				w.box.RemoveCssClass("active")
			}
		}
		if w.active && i != s.active {
			s.active, s.reveals = i, true
		}
		if title := t.Title(); title != w.text {
			w.text = title
			w.title.SetText(title)
			w.box.SetTooltipText(title)
		}
		w.dot.SetVisible(t.Loading())
	}
	s.layout()
}

// layout gives the tabs the width that there is for them.
func (s *strip) layout() {
	if len(s.tabs) == 0 {
		return
	}
	const others = 60 // the new tab button and the edges
	room := int(s.w.win.GetWidth()) - others
	width := int32(min(tabMax, max(tabMin, room/len(s.tabs))))
	if width != s.width {
		s.width, s.reveals = width, true
	}
	for _, t := range s.tabs {
		t.box.SetSizeRequest(width, -1)
		t.close.SetVisible(width >= tabFull || t.active)
	}
	s.reveal()
}

// reveal scrolls to the active tab, once that has its place.
func (s *strip) reveal() {
	if !s.reveals || s.active >= len(s.tabs) {
		return
	}
	a := s.scroll.GetHadjustment()
	t := s.tabs[s.active].box
	var left, top float64
	if t.GetWidth() <= 0 || !t.TranslateCoordinates(&s.row.Widget, 0, 0, &left, &top) {
		return
	}
	right := left + float64(t.GetWidth())
	if a.GetPageSize() <= 0 || right > a.GetUpper() {
		return
	}
	s.reveals = false
	a.SetValue(math.Min(left, math.Max(a.GetValue(), right-a.GetPageSize())))
}

func newTabWidget() *tabWidget {
	t := &tabWidget{box: gtk.NewBox(gtk.OrientationHorizontalValue, 6), dot: gtk.NewBox(gtk.OrientationHorizontalValue, 0),
		title: gtk.NewLabel(""), close: gtk.NewImageFromIconName("window-close-symbolic")}
	t.box.AddCssClass("tab")
	t.dot.AddCssClass("dot")
	t.dot.SetValign(gtk.AlignCenterValue)
	t.close.AddCssClass("close")
	t.close.SetValign(gtk.AlignCenterValue)
	t.title.SetEllipsize(pango.EllipsizeEndValue)
	t.title.SetSingleLineMode(true)
	t.title.SetWidthChars(1)
	t.title.SetMaxWidthChars(1) // it takes what is left in the tab
	t.title.SetXalign(0)
	t.title.SetHexpand(true)
	t.box.Append(&t.dot.Widget)
	t.box.Append(&t.title.Widget)
	t.box.Append(&t.close.Widget)
	return t
}

// style is for the widgets of this program, in the colours of the theme.
const style = `
.field, .field textview, .field text { background: white; color: black; caret-color: black; }
entry.field { min-height: 0; padding: 0; margin: 0; border: none; border-radius: 0; box-shadow: none; outline: none; }
.tabs { padding: 6px 8px 0 8px; background-color: alpha(currentColor, 0.12); }
.tab { padding: 5px 6px 5px 12px; border-radius: 8px 8px 0 0; min-height: 20px; }
.tab:hover { background-color: alpha(currentColor, 0.07); }
.tab.active { background-color: @theme_bg_color; }
.tab .close { padding: 2px; border-radius: 10px; }
.tab .close:hover { background-color: alpha(currentColor, 0.15); }
.tab .dot { min-width: 6px; min-height: 6px; border-radius: 3px; background-color: @theme_selected_bg_color; }
.bar { padding: 5px; border-bottom: 1px solid alpha(currentColor, 0.2); }
.suggest row { padding: 6px 8px; }
`
