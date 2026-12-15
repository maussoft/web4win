//go:build linux

package gtkui

import (
	"log/slog"
	"strconv"

	"github.com/jwijenbergh/puregotk/v4/gdk"
	"github.com/jwijenbergh/puregotk/v4/glib"
	"github.com/jwijenbergh/puregotk/v4/gtk"
	"github.com/maussoft/web4win/internal/app"
)

// commands are the keys that work in the whole window, as GTK writes them.
var commands = map[string]app.Command{
	"<Alt>Left":                    app.CmdBack,
	"<Alt>Right":                   app.CmdForward,
	"Back":                         app.CmdBack,
	"Forward":                      app.CmdForward,
	"F5":                           app.CmdReload,
	"<Control>r":                   app.CmdReload,
	"<Alt>Home":                    app.CmdHome,
	"<Alt>f":                       app.CmdMenu,
	"<Control>l":                   app.CmdAddress,
	"<Alt>d":                       app.CmdAddress,
	"F6":                           app.CmdAddress,
	"<Control>equal":               app.CmdZoomIn,
	"<Control>plus":                app.CmdZoomIn,
	"<Control>KP_Add":              app.CmdZoomIn,
	"<Control>minus":               app.CmdZoomOut,
	"<Control>KP_Subtract":         app.CmdZoomOut,
	"<Control>0":                   app.CmdZoomReset,
	"<Control>KP_0":                app.CmdZoomReset,
	"<Control>n":                   app.CmdNewWindow,
	"<Control>w":                   app.CmdCloseTab,
	"<Control>F4":                  app.CmdCloseTab,
	"<Control>t":                   app.CmdNewTab,
	"<Control><Shift>t":            app.CmdReopenTab,
	"<Control>Tab":                 app.CmdNextTab,
	"<Control><Shift>Tab":          app.CmdPrevTab,
	"<Control><Shift>ISO_Left_Tab": app.CmdPrevTab,
	"<Control>Page_Down":           app.CmdNextTab,
	"<Control>Page_Up":             app.CmdPrevTab,
	"<Control>9":                   app.CmdLastTab,
	"<Control>u":                   app.CmdViewSource,
	"<Control>j":                   app.CmdDownloads,
	"Escape":                       app.CmdStop,
}

// pageCommands are the keys that work when the page has the focus.
var pageCommands = map[string]app.Command{
	"BackSpace":        app.CmdBack,
	"<Shift>BackSpace": app.CmdForward,
	"<Control>c":       app.CmdCopy,
	"<Control>Insert":  app.CmdCopy,
	"<Control>a":       app.CmdSelectAll,
}

// scrollKeys scroll the page when it has the focus.
var scrollKeys = map[string]app.ScrollKey{
	"Up":           app.KeyUp,
	"Down":         app.KeyDown,
	"Left":         app.KeyLeft,
	"Right":        app.KeyRight,
	"Page_Up":      app.KeyPageUp,
	"Page_Down":    app.KeyPageDown,
	"<Shift>space": app.KeyPageUp,
	"space":        app.KeyPageDown,
	"Home":         app.KeyHome,
	"End":          app.KeyEnd,
	"KP_Up":        app.KeyUp,
	"KP_Down":      app.KeyDown,
	"KP_Page_Up":   app.KeyPageUp,
	"KP_Page_Down": app.KeyPageDown,
	"KP_Home":      app.KeyHome,
	"KP_End":       app.KeyEnd,
}

func init() {
	for i := range 8 {
		commands["<Control>"+strconv.Itoa(i+1)] = app.CmdTab1 + app.Command(i)
	}
}

// addKeys connects the keys to the window and the page.
func (w *Window) addKeys() {
	w.onCommand = func(_ uintptr, _ *glib.Variant, cmd uintptr) bool {
		if w.menu != nil {
			// These keys come here before the menu.
			w.closeMenu()
			if c := app.Command(cmd); c == app.CmdStop || c == app.CmdMenu {
				return true
			}
		}
		w.b.Run(app.Command(cmd))
		return true
	}
	w.onScrollKey = func(_ uintptr, _ *glib.Variant, k uintptr) bool {
		w.view.scrollBy(w.view.KeyDelta(app.ScrollKey(k), w.view.lineStep()))
		return true
	}
	all := gtk.NewShortcutController()
	all.SetPropagationPhase(gtk.PhaseCaptureValue) // before the widget with the focus
	for k, cmd := range commands {
		addKey(all, k, &w.onCommand, uintptr(cmd))
	}
	w.win.AddController(&all.EventController)
	page := gtk.NewShortcutController()
	for k, cmd := range pageCommands {
		addKey(page, k, &w.onCommand, uintptr(cmd))
	}
	for k, key := range scrollKeys {
		addKey(page, k, &w.onScrollKey, uintptr(key))
	}
	w.view.area.AddController(&page.EventController)
}

// nothing is for what the binding wants to call when it drops a function.
var nothing glib.DestroyNotify = func(uintptr) {}

func addKey(c *gtk.ShortcutController, key string, f *gtk.ShortcutFunc, arg uintptr) {
	t := gtk.ShortcutTriggerParseString(key)
	if t == nil {
		slog.Error("unknown key", "key", key)
		return
	}
	c.AddShortcut(gtk.NewShortcut(t, &gtk.NewCallbackAction(f, arg, &nothing).ShortcutAction))
}

// held returns the modifiers of the event that c handles.
func held(c *gtk.EventController) (ctrl, shift bool) {
	m := c.GetCurrentEventState()
	return m&gdk.ControlMaskValue != 0, m&gdk.ShiftMaskValue != 0
}
