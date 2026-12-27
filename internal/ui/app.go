//go:build windows

package ui

import (
	"os"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/maussoft/web4win/internal/app"
	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/script"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

const (
	appName = app.Name
	iconID  = 1

	timerRender = 1
	wmRun       = wmApp + 1
)

// App is the browser window. The browser in it, with its tabs and commands,
// is b; App is its app.Window.
type App struct {
	wnd      *ui.Main
	back     *ui.Button
	forward  *ui.Button
	reload   *ui.Button
	home     *ui.Button
	menu     *ui.Button // the menu button right of the address bar
	drop     *ui.Button // the arrow that shows the history of the address bar
	addr     *ui.Edit
	sug      *suggest
	view     *View
	sb       *ui.StatusBar
	version  string
	barFont  uintptr
	fonts    *gdiFonts
	b        *app.Browser
	hover    stripHit
	tracking bool
	// The render timer is to call RenderLoaded, see RenderSoon.
	renderSoon bool

	mu    sync.Mutex
	queue []func()
}

// Run shows the window and returns the exit code. The demo, for
// screenshots, has an empty history and keeps no history and localStorage.
func Run(version, start string, demo bool) int {
	a := &App{version: version, hover: noHit}
	if start == "" {
		start = "about:home"
	}
	a.wnd = ui.NewMain(ui.OptsMain().
		Title(appName).
		ClassIconId(iconID).
		ClassBrush(win.HBRUSH(0)).
		AccelTable(accelerators()).
		Size(ui.Dpi(1100, 760)).
		Center(true).
		Style(co.WS_OVERLAPPEDWINDOW | co.WS_CLIPCHILDREN))
	btn := func(text string) *ui.Button {
		return ui.NewButton(a.wnd, ui.OptsButton().Text(text).Width(ui.DpiX(32)).Height(ui.DpiY(28)))
	}
	// The buttons show Fluent icons, set when the window is created.
	a.back = btn("")
	a.forward = btn("")
	a.reload = btn("")
	a.home = btn("")
	a.addr = ui.NewEdit(a.wnd, ui.OptsEdit().Width(ui.DpiX(400)).Height(ui.DpiY(26)))
	a.drop = btn("")
	a.menu = btn("")
	a.view = NewView(a.wnd)
	a.sb = ui.NewStatusBar(a.wnd, ui.OptsStatusBar().
		FlexPart(1, "").
		FixedPart(ui.DpiX(360), ""))
	a.sug = &suggest{a: a, hover: -1}
	history := "" // in memory
	if !demo {
		history = browser.HistoryPath()
		script.SetStorageDir(script.StorageDir())
	}
	a.b = app.New(a, a.view, addressBar{a.addr}, a.sug, browser.OpenHistory(history), fetch.New())
	a.sug.m = a.b.Sug
	a.events(start)
	a.stripEvents()
	return a.wnd.RunAsMain()
}

func accelerators() win.HACCEL {
	const ctrl = co.ACCELF_VIRTKEY | co.ACCELF_CONTROL
	const alt = co.ACCELF_VIRTKEY | co.ACCELF_ALT
	const vk = co.ACCELF_VIRTKEY
	keys := []win.ACCEL{
		win.ACCEL{FVirt: alt, Key: co.VK_LEFT, Cmd: uint16(app.CmdBack)},
		win.ACCEL{FVirt: alt, Key: co.VK_RIGHT, Cmd: uint16(app.CmdForward)},
		win.ACCEL{FVirt: vk, Key: co.VK_BROWSER_BACK, Cmd: uint16(app.CmdBack)},
		win.ACCEL{FVirt: vk, Key: co.VK_BROWSER_FORWARD, Cmd: uint16(app.CmdForward)},
		win.ACCEL{FVirt: vk, Key: co.VK_F5, Cmd: uint16(app.CmdReload)},
		win.ACCEL{FVirt: ctrl, Key: co.VK('R'), Cmd: uint16(app.CmdReload)},
		win.ACCEL{FVirt: alt, Key: co.VK_HOME, Cmd: uint16(app.CmdHome)},
		win.ACCEL{FVirt: alt, Key: co.VK('F'), Cmd: uint16(app.CmdMenu)},
		win.ACCEL{FVirt: ctrl, Key: co.VK('L'), Cmd: uint16(app.CmdAddress)},
		win.ACCEL{FVirt: alt, Key: co.VK('D'), Cmd: uint16(app.CmdAddress)},
		win.ACCEL{FVirt: vk, Key: co.VK_F6, Cmd: uint16(app.CmdAddress)},
		win.ACCEL{FVirt: ctrl, Key: co.VK_OEM_PLUS, Cmd: uint16(app.CmdZoomIn)},
		win.ACCEL{FVirt: ctrl, Key: co.VK_ADD, Cmd: uint16(app.CmdZoomIn)},
		win.ACCEL{FVirt: ctrl, Key: co.VK_OEM_MINUS, Cmd: uint16(app.CmdZoomOut)},
		win.ACCEL{FVirt: ctrl, Key: co.VK_SUBTRACT, Cmd: uint16(app.CmdZoomOut)},
		win.ACCEL{FVirt: ctrl, Key: co.VK('0'), Cmd: uint16(app.CmdZoomReset)},
		win.ACCEL{FVirt: ctrl, Key: co.VK_NUMPAD0, Cmd: uint16(app.CmdZoomReset)},
		win.ACCEL{FVirt: ctrl, Key: co.VK('N'), Cmd: uint16(app.CmdNewWindow)},
		win.ACCEL{FVirt: ctrl, Key: co.VK('W'), Cmd: uint16(app.CmdCloseTab)},
		win.ACCEL{FVirt: ctrl, Key: co.VK_F4, Cmd: uint16(app.CmdCloseTab)},
		win.ACCEL{FVirt: ctrl, Key: co.VK('T'), Cmd: uint16(app.CmdNewTab)},
		win.ACCEL{FVirt: ctrl | co.ACCELF_SHIFT, Key: co.VK('T'), Cmd: uint16(app.CmdReopenTab)},
		win.ACCEL{FVirt: ctrl, Key: co.VK_TAB, Cmd: uint16(app.CmdNextTab)},
		win.ACCEL{FVirt: ctrl | co.ACCELF_SHIFT, Key: co.VK_TAB, Cmd: uint16(app.CmdPrevTab)},
		win.ACCEL{FVirt: ctrl, Key: co.VK_NEXT, Cmd: uint16(app.CmdNextTab)},
		win.ACCEL{FVirt: ctrl, Key: co.VK_PRIOR, Cmd: uint16(app.CmdPrevTab)},
		win.ACCEL{FVirt: ctrl, Key: co.VK('9'), Cmd: uint16(app.CmdLastTab)},
		win.ACCEL{FVirt: ctrl, Key: co.VK('U'), Cmd: uint16(app.CmdViewSource)},
		win.ACCEL{FVirt: ctrl, Key: co.VK('J'), Cmd: uint16(app.CmdDownloads)},
		win.ACCEL{FVirt: vk, Key: co.VK_ESCAPE, Cmd: uint16(app.CmdStop)},
		win.ACCEL{FVirt: ctrl, Key: co.VK('C'), Cmd: uint16(app.CmdCopy)},
		win.ACCEL{FVirt: ctrl, Key: co.VK_INSERT, Cmd: uint16(app.CmdCopy)},
		win.ACCEL{FVirt: ctrl, Key: co.VK('A'), Cmd: uint16(app.CmdSelectAll)},
	}
	for i := range 8 {
		keys = append(keys, win.ACCEL{FVirt: ctrl, Key: co.VK('1' + i), Cmd: uint16(app.CmdTab1) + uint16(i)})
	}
	h, _ := win.CreateAcceleratorTable(keys...)
	return h
}

// Post implements app.Window.
func (a *App) Post(f func()) {
	a.mu.Lock()
	a.queue = append(a.queue, f)
	a.mu.Unlock()
	a.wnd.Hwnd().PostMessage(co.WM(wmRun), 0, 0)
}

func (a *App) events(start string) {
	on := a.wnd.On()
	on.WmCreate(func(_ ui.WmCreate) int {
		a.fonts = newGDIFonts()
		a.view.fonts = a.fonts
		mf := messageFont()
		mf.Height = -int32(ui.DpiY(15))
		a.barFont = createFont(&mf)
		setButtonIcon(a.back, "arrow_left")
		setButtonIcon(a.forward, "arrow_right")
		setButtonIcon(a.home, "home")
		setButtonIcon(a.menu, "more_horizontal")
		setButtonIcon(a.drop, "chevron_down")
		sendMessage(uintptr(a.addr.Hwnd()), wmSetFont, a.barFont, 1)
		procSetWindowSubclass.Call(uintptr(a.addr.Hwnd()), addrSubclass, 0x4144, 0)
		addrOwner = a
		a.sug.create()
		a.layout()
		a.wnd.Hwnd().PostMessage(co.WM(wmApp+2), 0, 0)
		return 0
	})
	on.Wm(co.WM(wmApp+2), func(_ ui.Wm) uintptr {
		a.b.NewTab(start, 0, true)
		return 0
	})
	on.Wm(co.WM(wmRun), func(_ ui.Wm) uintptr {
		a.mu.Lock()
		q := a.queue
		a.queue = nil
		a.mu.Unlock()
		for _, f := range q {
			f()
		}
		return 0
	})
	on.WmMove(func(_ ui.WmMove) { a.b.Sug.Hide() })
	on.WmSize(func(p ui.WmSize) {
		a.b.Sug.Hide()
		if p.Request() != co.SIZE_REQ_MINIMIZED {
			a.layout()
		}
	})
	on.WmEraseBkgnd(func(_ ui.WmEraseBkgnd) int { return 1 })
	on.WmPaint(func() {
		var ps win.PAINTSTRUCT
		hdc, err := a.wnd.Hwnd().BeginPaint(&ps)
		if err != nil {
			return
		}
		a.paintBars(uintptr(hdc))
		a.wnd.Hwnd().EndPaint(&ps)
	})
	on.WmGetMinMaxInfo(func(p ui.WmGetMinMaxInfo) {
		p.Info().PtMinTrackSize = win.POINT{X: int32(ui.DpiX(320)), Y: int32(ui.DpiY(200))}
	})
	on.WmDestroy(func() {
		a.b.Shutdown()
	})
	on.WmTimer(timerRender, func() {
		a.wnd.Hwnd().KillTimer(timerRender)
		a.renderSoon = false
		a.b.RenderLoaded()
	})
	a.back.On().BnClicked(func() { a.b.Run(app.CmdBack) })
	a.forward.On().BnClicked(func() { a.b.Run(app.CmdForward) })
	a.reload.On().BnClicked(a.b.ReloadOrStop)
	a.home.On().BnClicked(func() { a.b.Run(app.CmdHome) })
	a.menu.On().BnClicked(a.ShowMenu)
	a.drop.On().BnClicked(func() {
		// A click that closed the list only gives the focus back.
		closed := a.sug.byDrop
		a.sug.byDrop = false
		a.addr.Hwnd().SetFocus()
		if !closed {
			a.addr.SetSelection(0, -1)
			a.b.Sug.Open(false)
		}
	})

	for c := app.CmdBack; c < app.CmdEnd; c++ {
		on.WmCommandAccelMenu(uint16(c), func() { a.run(c) })
	}

	v := a.view
	v.OnResize = func() { a.b.Render(true) }
	v.OnHover = a.b.Hover
	v.OnLink = a.b.ClickLink
	v.OnControl = a.b.Control
	v.OnSubmit = a.b.SubmitField
	v.OnEdit = a.b.Edit
	v.OnClick = a.b.Click
	v.OnContext = func(pt win.POINT, l *engine.Link) { a.popup(a.b.PageMenu(l), pt) }
	v.OnBack = func() { a.b.Run(app.CmdBack) }
	v.OnForward = func() { a.b.Run(app.CmdForward) }
	v.OnZoom = a.b.Zoom
	v.OnMouseMove = a.b.MouseMove
	v.OnKey = a.b.Key
	v.OnFocusField = a.b.FocusField
	v.OnScroll = a.b.Scrolled
	v.OnWheelAt = a.b.ScrollAt
	v.OverBar = a.b.OverBar
	v.OnScrollKey = a.b.ScrollKey
	v.OnBar = func(what int, x, y float64) bool {
		switch what {
		case 0:
			return a.b.BarDown(x, y)
		case 1:
			return a.b.BarDrag(x, y)
		}
		return a.b.BarUp()
	}
}

// run runs a command. Copy and select all are for the edit that has the
// focus, if any.
func (a *App) run(c app.Command) {
	if c == app.CmdCopy || c == app.CmdSelectAll {
		if focus, _, _ := procGetFocus.Call(); focus != uintptr(a.view.Hwnd()) {
			if c == app.CmdCopy {
				sendMessage(focus, 0x0301, 0, 0) // WM_COPY
			} else {
				sendMessage(focus, 0x00B1, 0, ^uintptr(0)) // EM_SETSEL all
			}
			return
		}
	}
	a.b.Run(c)
}

func (a *App) barHeight() int { return ui.DpiY(38) }

func (a *App) layout() {
	rc, _ := a.wnd.Hwnd().GetClientRect()
	w := int(rc.Right)
	top := a.stripHeight()
	bh := top + a.barHeight()
	pad := ui.DpiX(5)
	bw, bhh := ui.DpiX(34), ui.DpiY(28)
	y := top + (a.barHeight()-bhh)/2
	x := pad
	for _, b := range []*ui.Button{a.back, a.forward, a.reload, a.home} {
		b.Hwnd().SetWindowPos(0, win.POINT{X: int32(x), Y: int32(y)}, win.SIZE{Cx: int32(bw), Cy: int32(bhh)}, co.SWP_NOZORDER)
		x += bw + ui.DpiX(2)
	}
	x += pad
	eh := ui.DpiY(26)
	dw := ui.DpiX(26)
	aw := max(50, w-x-pad-ui.DpiX(4)-bw-ui.DpiX(2)-dw)
	a.addr.Hwnd().SetWindowPos(0, win.POINT{X: int32(x), Y: int32(top + (a.barHeight()-eh)/2)}, win.SIZE{Cx: int32(aw), Cy: int32(eh)}, co.SWP_NOZORDER)
	a.drop.Hwnd().SetWindowPos(0, win.POINT{X: int32(x + aw + ui.DpiX(2)), Y: int32(y)}, win.SIZE{Cx: int32(dw), Cy: int32(bhh)}, co.SWP_NOZORDER)
	a.menu.Hwnd().SetWindowPos(0, win.POINT{X: int32(x + aw + ui.DpiX(2) + dw + ui.DpiX(4)), Y: int32(y)}, win.SIZE{Cx: int32(bw), Cy: int32(bhh)}, co.SWP_NOZORDER)
	a.sb.Hwnd().SendMessage(co.WM_SIZE, 0, 0)
	src, _ := a.sb.Hwnd().GetWindowRect()
	sbh := int(src.Bottom - src.Top)
	a.view.Hwnd().SetWindowPos(0, win.POINT{X: 0, Y: int32(bh)}, win.SIZE{Cx: int32(w), Cy: int32(max(0, int(rc.Bottom)-bh-sbh))}, co.SWP_NOZORDER)
	a.wnd.Hwnd().InvalidateRect(nil, false)
}

// sbText sets the text of a status bar part. SB_SETTEXT is sent directly:
// windigo panics when it returns 0, which Wine does.
func (a *App) sbText(part int, s string) {
	sendMessage(uintptr(a.sb.Hwnd()), 0x040B, uintptr(part), uintptr(unsafe.Pointer(utf16Ptr(s)))) // SB_SETTEXTW
}

// ---- app.Window ----

// RenderSoon implements app.Window. Calls while it waits do not make it
// wait longer, so that what changes all the time, as an animation, shows.
func (a *App) RenderSoon() {
	if !a.renderSoon {
		a.renderSoon = true
		a.wnd.Hwnd().SetTimer(timerRender, 120)
	}
}

// Fonts implements app.Window.
func (a *App) Fonts() engine.FontSource {
	if a.fonts == nil {
		return nil
	}
	return a.fonts
}

// Scale implements app.Window.
func (a *App) Scale() float64 { return float64(ui.DpiX(96)) / 96 }

// SetTitle implements app.Window.
func (a *App) SetTitle(s string) { a.wnd.Hwnd().SetWindowText(s) }

// SetStatus implements app.Window.
func (a *App) SetStatus(s string) { a.sbText(0, s) }

// SetDownloadStatus implements app.Window.
func (a *App) SetDownloadStatus(s string) { a.sbText(1, s) }

// SetButtons implements app.Window.
func (a *App) SetButtons(back, forward, loading bool) {
	a.back.Hwnd().EnableWindow(back)
	a.forward.Hwnd().EnableWindow(forward)
	if loading {
		setButtonIcon(a.reload, "dismiss")
	} else {
		setButtonIcon(a.reload, "arrow_clockwise")
	}
}

// TabsChanged implements app.Window.
func (a *App) TabsChanged() {
	if a.hover.tab >= len(a.b.Tabs()) {
		a.hover = noHit
	}
	a.invalidateStrip()
}

// ShowError implements app.Window.
func (a *App) ShowError(text string) {
	messageBox(uintptr(a.wnd.Hwnd()), text, appName, 0x10) // MB_ICONERROR
}

// Confirm implements app.Window.
func (a *App) Confirm(title, text string) bool {
	return messageBox(uintptr(a.wnd.Hwnd()), text, title, 0x04|0x20) == 6 // MB_YESNO|MB_ICONQUESTION, IDYES
}

// CopyText implements app.Window.
func (a *App) CopyText(s string) { copyText(uintptr(a.wnd.Hwnd()), s) }

// OpenExternal implements app.Window.
func (a *App) OpenExternal(target string) bool { return shellOpen(uintptr(a.wnd.Hwnd()), target) }

// OpenWindow implements app.Window.
func (a *App) OpenWindow(u string) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	shellRun(uintptr(a.wnd.Hwnd()), exe, `"`+strings.ReplaceAll(u, `"`, "%22")+`"`)
}

// Close implements app.Window.
func (a *App) Close() { a.wnd.Hwnd().SendMessage(co.WM_CLOSE, 0, 0) }

// About implements app.Window.
func (a *App) About() {
	showAboutWindow(a.wnd, func(o *ui.VarOptsModal) *ui.Modal { return plainModal(a.wnd, o) },
		a.version, "A small web browser for Windows.", iconID, aboutLinkLight)
}

// ---- menus ----

// fillMenu adds items to m.
func fillMenu(m win.HMENU, items []app.MenuItem) {
	for _, it := range items {
		if it.Label == "" {
			appendMenu(m, 0x0800, 0, "") // MF_SEPARATOR
			continue
		}
		flags := uintptr(0)
		if it.Checked {
			flags |= 0x0008 // MF_CHECKED
		}
		if it.Disabled {
			flags |= 0x0001 // MF_GRAYED
		}
		label := it.Label
		if it.Key != "" {
			label += "\t" + it.Key
		}
		appendMenu(m, flags, uintptr(it.Cmd), label)
	}
}

// popup shows a menu at pt, whose commands come as messages.
func (a *App) popup(items []app.MenuItem, pt win.POINT) {
	m, _ := win.CreatePopupMenu()
	defer m.DestroyMenu()
	fillMenu(m, items)
	procTrackPopupMenu.Call(uintptr(m), 0x0002, uintptr(pt.X), uintptr(pt.Y), 0, uintptr(a.wnd.Hwnd()), 0) // TPM_RIGHTBUTTON
}

// ShowMenu shows the menu of the menu button, under the button and
// aligned to its right edge.
func (a *App) ShowMenu() {
	m, _ := win.CreatePopupMenu()
	defer m.DestroyMenu()
	fillMenu(m, a.b.MainMenu())
	rc, _ := a.menu.Hwnd().GetWindowRect()
	// TPM_RIGHTALIGN | TPM_TOPALIGN | TPM_LEFTBUTTON
	procTrackPopupMenu.Call(uintptr(m), 0x0008, uintptr(rc.Right), uintptr(rc.Bottom), 0, uintptr(a.wnd.Hwnd()), 0)
}

// ChooseOption implements app.Window.
func (a *App) ChooseOption(c *engine.Control, opts []app.MenuItem) int {
	items := make([]app.MenuItem, len(opts))
	for i, o := range opts {
		o.Cmd = app.Command(i + 1)
		o.Label = strings.ReplaceAll(o.Label, "&", "&&")
		if o.Label == "" {
			o.Label = " "
		}
		items[i] = o
	}
	m, _ := win.CreatePopupMenu()
	defer m.DestroyMenu()
	fillMenu(m, items)
	pt := win.POINT{X: int32(c.R.X - a.view.SX), Y: int32(c.R.Y + c.R.H - a.view.SY)}
	a.view.Hwnd().ClientToScreenPt(&pt)
	r, _, _ := procTrackPopupMenu.Call(uintptr(m), 0x0100|0x0002, uintptr(pt.X), uintptr(pt.Y), 0, uintptr(a.wnd.Hwnd()), 0) // TPM_RETURNCMD|TPM_RIGHTBUTTON
	return int(r) - 1
}

// ---- the address bar ----

// addressBar is the app.AddressBar on an edit control.
type addressBar struct{ ed *ui.Edit }

func (b addressBar) Text() string     { return windowText(uintptr(b.ed.Hwnd())) }
func (b addressBar) SetText(s string) { b.ed.SetText(s) }
func (b addressBar) SelectAll()       { b.ed.SetSelection(0, -1) }
func (b addressBar) Focus()           { b.ed.Hwnd().SetFocus() }

func (b addressBar) CaretToEnd() {
	n := len(utf16(b.Text()))
	b.ed.SetSelection(n, n)
}

func (b addressBar) Focused() bool {
	focus, _, _ := procGetFocus.Call()
	return focus == uintptr(b.ed.Hwnd())
}

var addrOwner *App

var addrSubclass = newAddrSubclass()

// addrEdits are the messages with which the user changes the text of the
// address bar.
var addrEdits = map[uint32]bool{
	wmChar: true,
	0x0300: true, // WM_CUT
	0x0302: true, // WM_PASTE
	0x0303: true, // WM_CLEAR
	0x0304: true, // WM_UNDO
	0x00C7: true, // EM_UNDO
}

func newAddrSubclass() uintptr {
	return syscall.NewCallback(func(hwnd, msg, wp, lp, id, ref uintptr) uintptr {
		a := addrOwner
		switch uint32(msg) {
		case wmGetDlgCode:
			// Enter and Escape go to the edit, not to the dialog manager of
			// the message loop.
			r, _, _ := procDefSubclassProc.Call(hwnd, msg, wp, lp)
			return r | 0x0004 // DLGC_WANTALLKEYS
		case wmSysKeyDown:
			if a != nil && a.sug.addrKey(wmSysKeyDown, wp) {
				return 0
			}
		case wmKeyDown:
			if a == nil {
				break
			}
			if wp == uintptr(co.VK_RETURN) {
				a.b.OpenTyped(windowText(hwnd))
				return 0
			}
			if wp == uintptr(co.VK_ESCAPE) {
				a.b.EscapeAddress()
				return 0
			}
			if wp == uintptr('A') && keyDown(co.VK_CONTROL) {
				sendMessage(hwnd, 0x00B1, 0, ^uintptr(0))
				return 0
			}
			if a.sug.addrKey(wmKeyDown, wp) {
				return 0
			}
			if wp == uintptr(co.VK_DELETE) || wp == uintptr(co.VK_INSERT) {
				return a.addrEdit(hwnd, msg, wp, lp)
			}
		case wmChar:
			if wp == '\r' || wp == 27 || wp == 1 {
				return 0
			}
		case 0x0007: // WM_SETFOCUS
			if a != nil {
				a.sug.byDrop = false
			}
		case 0x0008: // WM_KILLFOCUS: the list closes, wp has the focus now
			if a != nil && a.sug.Visible() {
				a.sug.byDrop = wp == uintptr(a.drop.Hwnd())
				a.b.Sug.Hide()
			}
		case 0x0201: // WM_LBUTTONDOWN: select all on the first click
			focus, _, _ := procGetFocus.Call()
			if focus != hwnd {
				r, _, _ := procDefSubclassProc.Call(hwnd, msg, wp, lp)
				sendMessage(hwnd, 0x00B1, 0, ^uintptr(0))
				return r
			}
		}
		if a != nil && addrEdits[uint32(msg)] {
			return a.addrEdit(hwnd, msg, wp, lp)
		}
		r, _, _ := procDefSubclassProc.Call(hwnd, msg, wp, lp)
		return r
	})
}

// addrEdit lets the address bar handle a message that may change its
// text, and matches the new text with the history.
func (a *App) addrEdit(hwnd, msg, wp, lp uintptr) uintptr {
	before := windowText(hwnd)
	r, _, _ := procDefSubclassProc.Call(hwnd, msg, wp, lp)
	if windowText(hwnd) != before {
		a.b.Sug.Edited()
	}
	return r
}
