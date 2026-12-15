//go:build linux

package gtkui

import (
	"github.com/jwijenbergh/puregotk/v4/gdk"
	"github.com/jwijenbergh/puregotk/v4/glib"
	"github.com/jwijenbergh/puregotk/v4/gtk"
)

// The dialogs of pages: alert, confirm and prompt. The script that shows
// one waits for the answer; the main loop runs meanwhile, so that the
// window goes on painting.

// dialogFuncs are the functions GTK calls for the dialogs of pages, kept
// for all of them, see Window.
type dialogFuncs struct {
	ok, cancel func(gtk.Button)
	enter      func(gtk.Entry)
	closing    func(gtk.Window) bool
	key        func(gtk.EventControllerKey, uint32, uint32, gdk.ModifierType) bool
}

// PageDialog implements app.Window.
func (w *Window) PageDialog(title, text string, cancel, input bool, value string) (string, bool) {
	// The focus goes back where it was, as GTK puts it in the address bar.
	focus := w.win.GetFocus()
	if focus != nil {
		defer focus.Unref()
	}
	d := gtk.NewWindow()
	d.SetTitle(title)
	d.SetTransientFor(w.win)
	d.SetModal(true)
	d.SetResizable(false)
	d.SetDefaultSize(400, -1)

	box := gtk.NewBox(gtk.OrientationVerticalValue, 12)
	box.SetMarginTop(18)
	box.SetMarginBottom(18)
	box.SetMarginStart(18)
	box.SetMarginEnd(18)
	label := gtk.NewLabel(text)
	label.SetWrap(true)
	label.SetMaxWidthChars(60)
	label.SetXalign(0)
	box.Append(&label.Widget)
	var entry *gtk.Entry
	if input {
		entry = gtk.NewEntry()
		entry.SetText(value)
		box.Append(&entry.Widget)
	}
	buttons := gtk.NewBox(gtk.OrientationHorizontalValue, 6)
	buttons.SetHalign(gtk.AlignEndValue)
	ok := gtk.NewButtonWithMnemonic("_OK")
	ok.AddCssClass("suggested-action")
	if cancel {
		no := gtk.NewButtonWithMnemonic("_Cancel")
		no.ConnectClicked(&w.dialog.cancel)
		buttons.Append(&no.Widget)
	}
	buttons.Append(&ok.Widget)
	box.Append(&buttons.Widget)
	d.SetChild(&box.Widget)
	d.SetDefaultWidget(&ok.Widget)

	answer, chosen, done := value, false, false
	finish := func(yes bool) {
		if done {
			return
		}
		done, chosen = true, yes
		if entry != nil {
			answer = entry.GetText()
		}
	}
	w.dialog.ok = func(gtk.Button) { finish(true) }
	w.dialog.cancel = func(gtk.Button) { finish(false) }
	w.dialog.enter = func(gtk.Entry) { finish(true) }
	w.dialog.closing = func(gtk.Window) bool {
		finish(!cancel)
		return true // destroyed below
	}
	w.dialog.key = func(_ gtk.EventControllerKey, key, _ uint32, _ gdk.ModifierType) bool {
		if key == 0xff1b { // Escape
			finish(!cancel)
			return true
		}
		return false
	}
	ok.ConnectClicked(&w.dialog.ok)
	if entry != nil {
		entry.ConnectActivate(&w.dialog.enter)
	}
	d.ConnectCloseRequest(&w.dialog.closing)
	keys := gtk.NewEventControllerKey()
	keys.ConnectKeyPressed(&w.dialog.key)
	d.AddController(&keys.EventController)

	d.Present()
	if entry != nil {
		entry.GrabFocus()
	} else {
		ok.GrabFocus()
	}
	for !done && !w.quit {
		glib.MainContextDefault().Iteration(true)
	}
	d.Destroy()
	if focus != nil && !w.quit {
		focus.GrabFocus()
	}
	if !chosen {
		return "", false
	}
	return answer, true
}
