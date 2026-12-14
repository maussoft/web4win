//go:build linux

package sdlui

import (
	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/maussoft/web4win/internal/app"
)

// chord is a key with the modifiers that are held.
type chord struct {
	key              sdl.Keycode
	ctrl, alt, shift bool
}

var commands = map[chord]app.Command{
	{key: sdl.K_LEFT, alt: true}:                 app.CmdBack,
	{key: sdl.K_RIGHT, alt: true}:                app.CmdForward,
	{key: sdl.K_AC_BACK}:                         app.CmdBack,
	{key: sdl.K_AC_FORWARD}:                      app.CmdForward,
	{key: sdl.K_BACKSPACE}:                       app.CmdBack,
	{key: sdl.K_BACKSPACE, shift: true}:          app.CmdForward,
	{key: sdl.K_F5}:                              app.CmdReload,
	{key: sdl.K_R, ctrl: true}:                   app.CmdReload,
	{key: sdl.K_HOME, alt: true}:                 app.CmdHome,
	{key: sdl.K_F, alt: true}:                    app.CmdMenu,
	{key: sdl.K_L, ctrl: true}:                   app.CmdAddress,
	{key: sdl.K_D, alt: true}:                    app.CmdAddress,
	{key: sdl.K_F6}:                              app.CmdAddress,
	{key: sdl.K_EQUALS, ctrl: true}:              app.CmdZoomIn,
	{key: sdl.K_EQUALS, ctrl: true, shift: true}: app.CmdZoomIn,
	{key: sdl.K_PLUS, ctrl: true}:                app.CmdZoomIn,
	{key: sdl.K_PLUS, ctrl: true, shift: true}:   app.CmdZoomIn,
	{key: sdl.K_KP_PLUS, ctrl: true}:             app.CmdZoomIn,
	{key: sdl.K_MINUS, ctrl: true}:               app.CmdZoomOut,
	{key: sdl.K_KP_MINUS, ctrl: true}:            app.CmdZoomOut,
	{key: sdl.K_0, ctrl: true}:                   app.CmdZoomReset,
	{key: sdl.K_KP_0, ctrl: true}:                app.CmdZoomReset,
	{key: sdl.K_N, ctrl: true}:                   app.CmdNewWindow,
	{key: sdl.K_W, ctrl: true}:                   app.CmdCloseTab,
	{key: sdl.K_F4, ctrl: true}:                  app.CmdCloseTab,
	{key: sdl.K_T, ctrl: true}:                   app.CmdNewTab,
	{key: sdl.K_T, ctrl: true, shift: true}:      app.CmdReopenTab,
	{key: sdl.K_TAB, ctrl: true}:                 app.CmdNextTab,
	{key: sdl.K_TAB, ctrl: true, shift: true}:    app.CmdPrevTab,
	{key: sdl.K_PAGEDOWN, ctrl: true}:            app.CmdNextTab,
	{key: sdl.K_PAGEUP, ctrl: true}:              app.CmdPrevTab,
	{key: sdl.K_9, ctrl: true}:                   app.CmdLastTab,
	{key: sdl.K_U, ctrl: true}:                   app.CmdViewSource,
	{key: sdl.K_J, ctrl: true}:                   app.CmdDownloads,
	{key: sdl.K_ESCAPE}:                          app.CmdStop,
	{key: sdl.K_C, ctrl: true}:                   app.CmdCopy,
	{key: sdl.K_INSERT, ctrl: true}:              app.CmdCopy,
	{key: sdl.K_A, ctrl: true}:                   app.CmdSelectAll,
}

var scrollKeys = map[chord]app.ScrollKey{
	{key: sdl.K_UP}:                 app.KeyUp,
	{key: sdl.K_DOWN}:               app.KeyDown,
	{key: sdl.K_LEFT}:               app.KeyLeft,
	{key: sdl.K_RIGHT}:              app.KeyRight,
	{key: sdl.K_PAGEUP}:             app.KeyPageUp,
	{key: sdl.K_PAGEDOWN}:           app.KeyPageDown,
	{key: sdl.K_SPACE, shift: true}: app.KeyPageUp,
	{key: sdl.K_SPACE}:              app.KeyPageDown,
	{key: sdl.K_HOME}:               app.KeyHome,
	{key: sdl.K_END}:                app.KeyEnd,
}

func init() {
	for i := range 8 {
		commands[chord{key: sdl.K_1 + sdl.Keycode(i), ctrl: true}] = app.CmdTab1 + app.Command(i)
	}
}

// chordOf returns the key of an event. Caps lock and num lock do not
// count.
func chordOf(key sdl.Keycode, mod sdl.Keymod) chord {
	return chord{key: key, ctrl: mod&sdl.KMOD_CTRL != 0, alt: mod&sdl.KMOD_ALT != 0, shift: mod&sdl.KMOD_SHIFT != 0}
}
