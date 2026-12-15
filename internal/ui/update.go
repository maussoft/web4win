//go:build windows

package ui

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

const repoURL = "https://github.com/maussoft/web4win"

// installed reports whether this is the copy the MSI installed, in
// %LOCALAPPDATA%\Programs\web4win, and not the portable exe.
func installed() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "web4win")
	return strings.EqualFold(filepath.Clean(filepath.Dir(exe)), filepath.Clean(dir))
}

// plainModal is a modal window whose static controls and links are drawn
// on the dialog colour of Windows.
func plainModal(owner ui.Parent, opts *ui.VarOptsModal) *ui.Modal {
	wnd := ui.NewModal(owner, opts)
	wnd.On().WmCtlColorStatic(func(p ui.WmCtlColor) win.HBRUSH {
		p.Hdc().SetBkColor(win.GetSysColor(co.COLOR_BTNFACE))
		br, _ := win.GetSysColorBrush(co.COLOR_BTNFACE)
		return br
	})
	return wnd
}

// CheckForUpdates implements app.Window; see updatecheck.go.
func (a *App) CheckForUpdates() {
	checkUpdates(updateHooks{
		version: a.version,
		owner:   func() ui.Parent { return a.wnd },
		modal:   func(o *ui.VarOptsModal) *ui.Modal { return plainModal(a.wnd, o) },
		msgBox: func(text string, flags co.MB) co.ID {
			return co.ID(messageBox(uintptr(a.wnd.Hwnd()), text, appName, uint32(flags)))
		},
		quit: func() {
			a.wnd.Hwnd().PostMessage(co.WM_CLOSE, 0, 0)
		},
	})
}
