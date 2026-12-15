//go:build linux

package gtkui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/jwijenbergh/puregotk/v4/gdk"
	"github.com/jwijenbergh/puregotk/v4/gio"
	"github.com/jwijenbergh/puregotk/v4/glib"
	"github.com/jwijenbergh/puregotk/v4/gtk"
	"github.com/maussoft/web4win/internal/app"
	"github.com/maussoft/web4win/internal/engine"
)

// menu is the menu that is open.
type menu struct {
	pop    *gtk.PopoverMenu
	chosen int       // the index of the item, -1 for none
	done   func(int) // called once with it, after the menu closed
}

// popup shows a menu at r of the widget parent, below it and from its left
// side or, with AlignEndValue, its right. It calls done with the index of the
// item that was chosen, or -1.
func (w *Window) popup(items []app.MenuItem, parent *gtk.Widget, r gdk.Rectangle, side gtk.Align, done func(int)) {
	w.closeMenu()
	model := gio.NewMenu()
	section := gio.NewMenu()
	endSection := func() {
		mi := gio.NewMenuItemSection("", &section.MenuModel)
		mi.SetAttributeValue("label", nil) // an empty one is shown
		model.AppendItem(mi)
		mi.Unref()
		section.Unref()
	}
	group := gio.NewSimpleActionGroup()
	for i, it := range items {
		if it.Label == "" {
			endSection()
			section = gio.NewMenu()
			continue
		}
		name := "i" + strconv.Itoa(i)
		var a *gio.SimpleAction
		if it.Checked {
			a = gio.NewSimpleActionStateful(name, nil, glib.NewVariantBoolean(true))
		} else {
			a = gio.NewSimpleAction(name, nil)
		}
		a.SetEnabled(!it.Disabled)
		a.ConnectActivate(&w.onItem)
		group.AddAction(a)
		a.Unref()
		mi := gio.NewMenuItem(mnemonic(it.Label), "menu."+name)
		if it.Key != "" {
			mi.SetAttributeValue("accel", glib.NewVariantString(accelerator(it.Key)))
		}
		section.AppendItem(mi)
		mi.Unref()
	}
	endSection()

	m := &menu{pop: gtk.NewPopoverMenuFromModel(&model.MenuModel), chosen: -1, done: done}
	model.Unref()
	m.pop.InsertActionGroup("menu", group)
	group.Unref()
	m.pop.SetHasArrow(false)
	m.pop.SetHalign(side)
	m.pop.SetPosition(gtk.PosBottomValue)
	m.pop.SetParent(parent)
	m.pop.SetPointingTo(&r)
	m.pop.ConnectClosed(&w.onMenuClosed)
	w.menu = m
	// GTK adds the lines between the items when it is idle, at 200: before
	// that the menu is too low.
	glib.IdleAddFull(250, &w.onPopup, 0, nil)
}

// menuEvents sets the functions that GTK calls for menus.
func (w *Window) menuEvents() {
	w.onItem = func(a gio.SimpleAction, _ uintptr) {
		if i, err := strconv.Atoi(strings.TrimPrefix(a.GetName(), "i")); err == nil && w.menu != nil {
			w.menu.chosen = i
		}
	}
	w.onPopup = func(uintptr) bool {
		if w.menu != nil {
			w.menu.pop.Popup()
		}
		return false
	}
	w.onMenuClosed = func(gtk.Popover) {
		// The action of the item can still come.
		m := w.menu
		w.Post(func() {
			if m != nil && m == w.menu {
				w.endMenu()
			}
		})
	}
}

// closeMenu closes the menu that is open, if any, without a choice.
func (w *Window) closeMenu() {
	if w.menu != nil {
		w.menu.chosen = -1
		w.endMenu()
	}
}

func (w *Window) endMenu() {
	m := w.menu
	w.menu = nil
	m.pop.Popdown()
	m.pop.Unparent()
	if !w.addr.Focused() {
		w.view.Focus()
	}
	m.done(m.chosen)
}

// commandMenu shows a menu of commands and runs the one chosen.
func (w *Window) commandMenu(items []app.MenuItem, parent *gtk.Widget, r gdk.Rectangle, side gtk.Align) {
	w.popup(items, parent, r, side, func(i int) {
		if i >= 0 {
			w.b.Run(items[i].Cmd)
		}
	})
}

// ShowMenu implements app.Window.
func (w *Window) ShowMenu() {
	b := &w.bar.menu.Widget
	w.commandMenu(w.b.MainMenu(), b, gdk.Rectangle{Width: b.GetWidth(), Height: b.GetHeight()}, gtk.AlignEndValue)
}

// ChooseOption implements app.Window.
func (w *Window) ChooseOption(c *engine.Control, opts []app.MenuItem) int {
	items := make([]app.MenuItem, len(opts))
	for i, o := range opts {
		o.Label = strings.ReplaceAll(o.Label, "&", "&&")
		if o.Label == "" {
			o.Label = " " // not a line
		}
		items[i] = o
	}
	x, y := c.R.X, c.R.Y
	if !c.Fixed {
		x, y = x-w.view.SX, y-w.view.SY
	}
	units := func(v float64) int32 { return int32(v / w.device) }
	chosen, done := -1, false
	w.popup(items, &w.view.area.Widget, gdk.Rectangle{X: units(x), Y: units(y), Width: units(c.R.W), Height: units(c.R.H)}, gtk.AlignStartValue, func(i int) {
		chosen, done = i, true
	})
	for !done && !w.quit {
		glib.MainContextDefault().Iteration(true)
	}
	return chosen
}

// mnemonic writes a label with & before its key as GTK does, with _.
func mnemonic(label string) string {
	label = strings.ReplaceAll(label, "_", "__")
	var b strings.Builder
	for i := 0; i < len(label); i++ {
		if label[i] != '&' {
			b.WriteByte(label[i])
		} else if i+1 < len(label) && label[i+1] == '&' {
			b.WriteByte('&')
			i++
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// accelerator writes the keys of a menu item, as Ctrl+Shift+T, as GTK does.
func accelerator(key string) string {
	parts := strings.Split(key, "+")
	last := len(parts) - 1
	var b strings.Builder
	for _, p := range parts[:last] {
		if p == "Ctrl" {
			p = "Control"
		}
		fmt.Fprintf(&b, "<%s>", p)
	}
	switch k := parts[last]; {
	case k == "Plus", k == "Minus", len(k) == 1:
		b.WriteString(strings.ToLower(k))
	default:
		b.WriteString(k)
	}
	return b.String()
}
