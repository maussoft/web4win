//go:build linux

package gtkui

import (
	"github.com/jwijenbergh/puregotk/v4/gdk"
	"github.com/jwijenbergh/puregotk/v4/glib"
	"github.com/jwijenbergh/puregotk/v4/gobject"
	"github.com/jwijenbergh/puregotk/v4/gtk"
	"github.com/maussoft/web4win/internal/app"
)

// bar is the row with the buttons and the address bar.
type bar struct {
	box                                     *gtk.Box
	back, forward, reload, home, drop, menu *gtk.Button
	loading                                 bool // the reload button stops
}

// address is the app.AddressBar.
type address struct {
	w       *Window
	entry   *gtk.Entry
	setting bool // the text is not changed by the user
	asked   bool // edited is to be called
}

func newBar(w *Window) *bar {
	b := &bar{box: gtk.NewBox(gtk.OrientationHorizontalValue, 2)}
	b.box.AddCssClass("bar")
	button := func(icon, tip string, f func()) *gtk.Button {
		n := gtk.NewButtonFromIconName(icon)
		n.SetHasFrame(false)
		n.SetFocusOnClick(false) // it stays with the page or the address bar
		n.SetTooltipText(tip)
		clicked := func(gtk.Button) { f() }
		n.ConnectClicked(&clicked)
		return n
	}
	run := func(c app.Command) func() { return func() { w.b.Run(c) } }
	b.back = button("go-previous-symbolic", "Back (Alt+Left)", run(app.CmdBack))
	b.forward = button("go-next-symbolic", "Forward (Alt+Right)", run(app.CmdForward))
	b.reload = button("view-refresh-symbolic", "Reload (F5)", func() { w.b.ReloadOrStop() })
	b.home = button("go-home-symbolic", "Home (Alt+Home)", run(app.CmdHome))
	b.drop = button("pan-down-symbolic", "Show the history", w.toggleHistory)
	b.menu = button("open-menu-symbolic", "Menu (Alt+F)", w.ShowMenu)
	w.addr = newAddress(w)
	for _, c := range []*gtk.Widget{&b.back.Widget, &b.forward.Widget, &b.reload.Widget, &b.home.Widget, &w.addr.entry.Widget, &b.drop.Widget, &b.menu.Widget} {
		b.box.Append(c)
	}
	return b
}

// SetButtons implements app.Window.
func (w *Window) SetButtons(back, forward, loading bool) {
	w.loading = loading
	b := w.bar
	b.back.SetSensitive(back)
	b.forward.SetSensitive(forward)
	if loading == b.loading {
		return
	}
	b.loading = loading
	if loading {
		b.reload.SetIconName("process-stop-symbolic")
		b.reload.SetTooltipText("Stop (Esc)")
	} else {
		b.reload.SetIconName("view-refresh-symbolic")
		b.reload.SetTooltipText("Reload (F5)")
	}
}

// toggleHistory is the arrow button.
func (w *Window) toggleHistory() {
	if w.b.Sug.Visible() {
		w.b.Sug.Cancel()
		return
	}
	w.addr.Focus()
	w.addr.SelectAll()
	w.b.Sug.Open(false)
}

func newAddress(w *Window) *address {
	a := &address{w: w, entry: gtk.NewEntry()}
	a.entry.SetHexpand(true)
	a.entry.SetInputPurpose(gtk.InputPurposeUrlValue)
	a.entry.SetPlaceholderText("Search or type an address")

	enter := func(gtk.Entry) { w.b.OpenTyped(a.Text()) }
	a.entry.ConnectActivate(&enter)
	// The binding has no function for this signal. Replacing text gives it
	// twice, so what is left in the end counts.
	changed := func(uintptr) {
		if a.setting || a.asked {
			return
		}
		a.asked = true
		w.Post(func() {
			a.asked = false
			w.b.Sug.Edited()
		})
	}
	gobject.SignalConnect(a.entry.GoPointer(), "changed", glib.NewCallback(&changed))

	keys := gtk.NewEventControllerKey()
	keys.SetPropagationPhase(gtk.PhaseCaptureValue)
	pressed := func(_ gtk.EventControllerKey, key, _ uint32, mod gdk.ModifierType) bool {
		return a.key(int32(key), mod&gdk.AltMaskValue != 0, mod&gdk.ShiftMaskValue != 0)
	}
	keys.ConnectKeyPressed(&pressed)
	a.entry.AddController(&keys.EventController)

	focus := gtk.NewEventControllerFocus()
	left := func(gtk.EventControllerFocus) { w.b.Sug.Hide() }
	focus.ConnectLeave(&left)
	a.entry.AddController(&focus.EventController)

	// The first click selects all.
	click := gtk.NewGestureClick()
	click.SetPropagationPhase(gtk.PhaseCaptureValue)
	down := func(gtk.GestureClick, int32, float64, float64) {
		if !a.Focused() {
			a.Focus() // which selects all
			click.SetState(gtk.EventSequenceClaimedValue)
		}
	}
	click.ConnectPressed(&down)
	a.entry.AddController(&click.EventController)
	return a
}

// key handles a key for the list under the address bar, and tells whether
// it did.
func (a *address) key(key int32, alt, shift bool) bool {
	s := a.w.b.Sug
	open := s.Visible()
	up, down := key == gdk.KEY_Up || key == gdk.KEY_KP_Up, key == gdk.KEY_Down || key == gdk.KEY_KP_Down
	switch {
	case alt && (up || down), key == gdk.KEY_F4:
		s.Toggle()
	case alt:
		return false
	case down && !open:
		s.Open(true)
	case down:
		s.Move(1)
	case up:
		if open { // else the caret would leave the address bar
			s.Move(-1)
		}
	case open && key == gdk.KEY_Page_Down:
		s.Select(len(s.Items) - 1)
	case open && key == gdk.KEY_Page_Up:
		s.Select(0)
	case open && shift && s.Sel >= 0 && (key == gdk.KEY_Delete || key == gdk.KEY_KP_Delete):
		s.Remove()
	default:
		return false
	}
	return true
}

func (a *address) Text() string { return a.entry.GetText() }

func (a *address) SetText(s string) {
	if s == a.Text() {
		// What is selected stays: selecting it again at once fails on X11,
		// where the message that the old selection is gone comes later.
		return
	}
	a.setting = true
	a.entry.SetText(s)
	a.setting = false
}

func (a *address) SelectAll()  { a.entry.SelectRegion(0, -1) }
func (a *address) CaretToEnd() { a.entry.SetPosition(-1) }
func (a *address) Focus()      { a.entry.GrabFocus() }

// Focused implements app.AddressBar: the text in the entry is a widget of
// its own.
func (a *address) Focused() bool {
	f := a.w.win.GetFocus()
	return f != nil && f.IsAncestor(&a.entry.Widget)
}
