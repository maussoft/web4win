//go:build windows

package ui

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/update"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	appName = "web4win"
	iconID  = 1

	timerRender = 1
	wmRun       = wmApp + 1
)

// Commands of the accelerators and menus.
const (
	cmdBack uint16 = 0x9000 + iota
	cmdForward
	cmdReload
	cmdStop
	cmdHome
	cmdAddress
	cmdZoomIn
	cmdZoomOut
	cmdZoomReset
	cmdNewWindow
	cmdClose
	cmdViewSource
	cmdCopy
	cmdSelectAll
	cmdDownloads
	cmdOpenLink
	cmdOpenLinkNew
	cmdCopyLink
	cmdMenu
	cmdCheckUpdates
	cmdSaveLink
	cmdAbout
	cmdFind
	cmdNewTab
	cmdCloseTab
	cmdNextTab
	cmdPrevTab
	cmdLastTab
	cmdReopenTab
	cmdOpenLinkTab
	cmdTabReload
	cmdTabDuplicate
	cmdTabClose
	cmdTabCloseOthers
	cmdTab1 // to cmdTab1+7: Ctrl+1 to Ctrl+8
)

// App is the browser window.
type App struct {
	wnd      *ui.Main
	back     *ui.Button
	forward  *ui.Button
	reload   *ui.Button
	home     *ui.Button
	menu     *ui.Button // the menu button right of the address bar
	drop     *ui.Button // the arrow that shows the history of the address bar
	addr     *ui.Edit
	history  *browser.History
	sug      *suggest
	view     *View
	sb       *ui.StatusBar
	version  string
	barFont  uintptr
	client   *fetch.Client
	fonts    *gdiFonts
	ctxLink  *engine.Link
	dlStatus string

	tabs     []*Tab
	cur      *Tab            // the tab shown
	opened   int             // tabs opened from links of cur, placed after it
	closed   []fetch.Request // of closed tabs, to open again
	ctxTab   *Tab            // of the tab menu
	hover    stripHit
	tracking bool

	updater   *update.Updater
	pending   *update.Pending // a downloaded update, for the About box and to install at exit
	updateErr error           // of the last check
	updMu     sync.Mutex      // one check at a time

	mu    sync.Mutex
	queue []func()
}

// Run shows the window and returns the exit code.
func Run(version, start string) int {
	a := &App{version: version, client: fetch.New(), hover: noHit}
	a.history = browser.OpenHistory(browser.HistoryPath())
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
	a.events(start)
	a.stripEvents()
	if u, err := update.New(version); err == nil && u.Enabled() {
		a.updater = u
		u.Cleanup()
		go a.checkUpdates()
	}
	code := a.wnd.RunAsMain()
	if a.updater != nil {
		a.updater.InstallOnExit(a.pending)
	}
	return code
}

// checkUpdates keeps web4win evergreen: shortly after the start and then
// once a day it looks for a newer release and gets it ready. A portable
// exe is replaced right away; an installed web4win installs the update
// when its last window closes.
func (a *App) checkUpdates() {
	time.Sleep(15 * time.Second)
	for {
		a.checkUpdate(nil)
		time.Sleep(24 * time.Hour)
	}
}

// checkUpdate looks for an update and gets it ready, off the UI thread.
// done, when not nil, is called on the UI thread with the result.
func (a *App) checkUpdate(done func(p *update.Pending, err error)) {
	a.updMu.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	p, err := a.updater.Check(ctx)
	cancel()
	if err == nil && p != nil {
		if err = a.updater.Apply(p); err == nil && !a.updater.Installed {
			// The exe on disk is the new version now: the next check
			// compares with that.
			a.updater.Version = p.Version
		}
	}
	a.updMu.Unlock()
	a.post(func() {
		a.updateErr = err
		if err == nil && p != nil {
			a.pending = p
			if a.dlStatus == "" {
				a.setDownloadStatus(a.pendingText())
			}
		}
		if done != nil {
			done(p, err)
		}
	})
}

// checkNow checks for an update when asked to in the menu, and says what
// it found.
func (a *App) checkNow() {
	if a.updater == nil {
		return
	}
	t := a.cur
	t.setStatus("Checking for updates")
	go a.checkUpdate(func(p *update.Pending, err error) {
		t.setStatus("")
		switch {
		case err != nil:
			messageBox(uintptr(a.wnd.Hwnd()), "The check for updates failed:\n"+err.Error(), appName, 0x30) // MB_ICONWARNING
		case p != nil:
			messageBox(uintptr(a.wnd.Hwnd()), a.pendingText()+".", appName, 0x40)
		case a.pending != nil:
			// Found earlier: already downloaded and waiting.
			messageBox(uintptr(a.wnd.Hwnd()), a.pendingText()+".", appName, 0x40)
		default:
			messageBox(uintptr(a.wnd.Hwnd()), appName+" "+a.version+" is the latest version.", appName, 0x40)
		}
	})
}

// pendingText says what happens with the downloaded update.
func (a *App) pendingText() string {
	if a.updater.Installed {
		return appName + " " + a.pending.Version + " is installed when you close " + appName
	}
	return appName + " " + a.pending.Version + " starts the next time you open " + appName
}

// updateText is the update state for the About box.
func (a *App) updateText() string {
	switch {
	case a.updater == nil:
		return "This build does not update itself."
	case a.pending != nil:
		return a.pendingText() + "."
	case a.updateErr != nil:
		return "web4win updates itself, but the last check failed: " + a.updateErr.Error()
	default:
		return "web4win updates itself: it checks for a new version every day."
	}
}

func accelerators() win.HACCEL {
	const ctrl = co.ACCELF_VIRTKEY | co.ACCELF_CONTROL
	const alt = co.ACCELF_VIRTKEY | co.ACCELF_ALT
	const vk = co.ACCELF_VIRTKEY
	keys := []win.ACCEL{
		win.ACCEL{FVirt: alt, Key: co.VK_LEFT, Cmd: cmdBack},
		win.ACCEL{FVirt: alt, Key: co.VK_RIGHT, Cmd: cmdForward},
		win.ACCEL{FVirt: vk, Key: co.VK_BROWSER_BACK, Cmd: cmdBack},
		win.ACCEL{FVirt: vk, Key: co.VK_BROWSER_FORWARD, Cmd: cmdForward},
		win.ACCEL{FVirt: vk, Key: co.VK_F5, Cmd: cmdReload},
		win.ACCEL{FVirt: ctrl, Key: co.VK('R'), Cmd: cmdReload},
		win.ACCEL{FVirt: alt, Key: co.VK_HOME, Cmd: cmdHome},
		win.ACCEL{FVirt: alt, Key: co.VK('F'), Cmd: cmdMenu},
		win.ACCEL{FVirt: ctrl, Key: co.VK('L'), Cmd: cmdAddress},
		win.ACCEL{FVirt: alt, Key: co.VK('D'), Cmd: cmdAddress},
		win.ACCEL{FVirt: vk, Key: co.VK_F6, Cmd: cmdAddress},
		win.ACCEL{FVirt: ctrl, Key: co.VK_OEM_PLUS, Cmd: cmdZoomIn},
		win.ACCEL{FVirt: ctrl, Key: co.VK_ADD, Cmd: cmdZoomIn},
		win.ACCEL{FVirt: ctrl, Key: co.VK_OEM_MINUS, Cmd: cmdZoomOut},
		win.ACCEL{FVirt: ctrl, Key: co.VK_SUBTRACT, Cmd: cmdZoomOut},
		win.ACCEL{FVirt: ctrl, Key: co.VK('0'), Cmd: cmdZoomReset},
		win.ACCEL{FVirt: ctrl, Key: co.VK_NUMPAD0, Cmd: cmdZoomReset},
		win.ACCEL{FVirt: ctrl, Key: co.VK('N'), Cmd: cmdNewWindow},
		win.ACCEL{FVirt: ctrl, Key: co.VK('W'), Cmd: cmdCloseTab},
		win.ACCEL{FVirt: ctrl, Key: co.VK_F4, Cmd: cmdCloseTab},
		win.ACCEL{FVirt: ctrl, Key: co.VK('T'), Cmd: cmdNewTab},
		win.ACCEL{FVirt: ctrl | co.ACCELF_SHIFT, Key: co.VK('T'), Cmd: cmdReopenTab},
		win.ACCEL{FVirt: ctrl, Key: co.VK_TAB, Cmd: cmdNextTab},
		win.ACCEL{FVirt: ctrl | co.ACCELF_SHIFT, Key: co.VK_TAB, Cmd: cmdPrevTab},
		win.ACCEL{FVirt: ctrl, Key: co.VK_NEXT, Cmd: cmdNextTab},
		win.ACCEL{FVirt: ctrl, Key: co.VK_PRIOR, Cmd: cmdPrevTab},
		win.ACCEL{FVirt: ctrl, Key: co.VK('9'), Cmd: cmdLastTab},
		win.ACCEL{FVirt: ctrl, Key: co.VK('U'), Cmd: cmdViewSource},
		win.ACCEL{FVirt: ctrl, Key: co.VK('J'), Cmd: cmdDownloads},
		win.ACCEL{FVirt: vk, Key: co.VK_ESCAPE, Cmd: cmdStop},
		win.ACCEL{FVirt: ctrl, Key: co.VK('C'), Cmd: cmdCopy},
		win.ACCEL{FVirt: ctrl, Key: co.VK_INSERT, Cmd: cmdCopy},
		win.ACCEL{FVirt: ctrl, Key: co.VK('A'), Cmd: cmdSelectAll},
	}
	for i := range 8 {
		keys = append(keys, win.ACCEL{FVirt: ctrl, Key: co.VK('1' + i), Cmd: cmdTab1 + uint16(i)})
	}
	h, _ := win.CreateAcceleratorTable(keys...)
	return h
}

// post runs f on the UI thread.
func (a *App) post(f func()) {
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
		a.sug = newSuggest(a)
		a.layout()
		a.updateButtons()
		a.wnd.Hwnd().PostMessage(co.WM(wmApp+2), 0, 0)
		return 0
	})
	on.Wm(co.WM(wmApp+2), func(_ ui.Wm) uintptr {
		a.newTab(start, 0, true)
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
	on.WmMove(func(_ ui.WmMove) { a.sug.hide() })
	on.WmSize(func(p ui.WmSize) {
		a.sug.hide()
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
		for _, t := range a.tabs {
			t.close()
		}
	})
	on.WmTimer(timerRender, func() {
		a.wnd.Hwnd().KillTimer(timerRender)
		a.render(true)
		a.cur.loadImages()
	})
	a.back.On().BnClicked(func() { a.cur.goBack() })
	a.forward.On().BnClicked(func() { a.cur.goForward() })
	a.reload.On().BnClicked(func() {
		if a.cur.loading {
			a.cur.stop()
		} else {
			a.cur.reloadPage()
		}
	})
	a.home.On().BnClicked(func() { a.cur.open("about:home", true) })
	a.menu.On().BnClicked(a.showMenu)
	a.drop.On().BnClicked(func() {
		// A click that closed the list only gives the focus back.
		closed := a.sug.byDrop
		a.sug.byDrop = false
		a.addr.Hwnd().SetFocus()
		if !closed {
			a.addr.SetSelection(0, -1)
			a.sug.openList(false)
		}
	})

	cmds := map[uint16]func(){
		cmdBack:         func() { a.cur.goBack() },
		cmdMenu:         a.showMenu,
		cmdCheckUpdates: a.checkNow,
		cmdForward:      func() { a.cur.goForward() },
		cmdReload:       func() { a.cur.reloadPage() },
		cmdStop: func() {
			focus, _, _ := procGetFocus.Call()
			if focus == uintptr(a.addr.Hwnd()) && a.sug.visible() {
				// Escape closes the history list first.
				a.sug.cancel()
				return
			}
			if focus == uintptr(a.addr.Hwnd()) && !a.cur.loading {
				// Escape in the address bar undoes the typing.
				a.cur.showAddress()
				a.addr.SetSelection(0, -1)
				return
			}
			a.cur.stop()
		},
		cmdHome: func() { a.cur.open("about:home", true) },
		cmdAddress: func() {
			a.addr.Hwnd().SetFocus()
			a.addr.SetSelection(0, -1)
		},
		cmdZoomIn:    func() { a.setZoom(a.cur.zoom + 10) },
		cmdZoomOut:   func() { a.setZoom(a.cur.zoom - 10) },
		cmdZoomReset: func() { a.setZoom(100) },
		cmdNewWindow: func() { a.newWindow("about:home") },
		cmdClose:     func() { a.wnd.Hwnd().SendMessage(co.WM_CLOSE, 0, 0) },
		cmdNewTab:    func() { a.newTab("about:home", len(a.tabs), true) },
		cmdCloseTab:  func() { a.closeTab(a.cur) },
		cmdNextTab:   func() { a.switchTo(a.tabs[(a.tabIndex(a.cur)+1)%len(a.tabs)]) },
		cmdPrevTab:   func() { a.switchTo(a.tabs[(a.tabIndex(a.cur)+len(a.tabs)-1)%len(a.tabs)]) },
		cmdLastTab:   func() { a.switchTo(a.tabs[len(a.tabs)-1]) },
		cmdReopenTab: a.reopenTab,
		cmdTabReload: func() {
			if a.ctxTab != nil {
				a.ctxTab.reloadPage()
			}
		},
		cmdTabDuplicate: func() {
			if t := a.ctxTab; t != nil && t.index >= 0 {
				n := a.newTabReq(t.history[t.index].req, a.tabIndex(t)+1, true)
				n.zoom = t.zoom
			}
		},
		cmdTabClose: func() {
			if a.ctxTab != nil {
				a.closeTab(a.ctxTab)
			}
		},
		cmdTabCloseOthers: func() {
			for _, t := range append([]*Tab(nil), a.tabs...) {
				if t != a.ctxTab {
					a.closeTab(t)
				}
			}
		},
		cmdViewSource: func() {
			if d := a.cur.doc; d != nil && !strings.HasPrefix(d.URL, "about:") {
				a.newTab("view-source:"+a.cur.currentURL(), a.tabIndex(a.cur)+1, true)
			}
		},
		cmdCopy: a.copySelection,
		cmdSelectAll: func() {
			if focus, _, _ := procGetFocus.Call(); focus != uintptr(a.view.Hwnd()) {
				sendMessage(focus, 0x00B1, 0, ^uintptr(0)) // EM_SETSEL all in the edit that has the focus
				return
			}
			a.view.SelectAll()
		},
		cmdDownloads: func() { shellOpen(uintptr(a.wnd.Hwnd()), browser.DownloadsDir()) },
		cmdOpenLink: func() {
			if a.ctxLink != nil {
				a.cur.followLink(a.ctxLink.URL)
			}
		},
		cmdOpenLinkTab: func() {
			if a.ctxLink != nil {
				a.openInTab(a.ctxLink.URL)
			}
		},
		cmdOpenLinkNew: func() {
			if a.ctxLink != nil {
				a.newWindow(a.ctxLink.URL)
			}
		},
		cmdCopyLink: func() {
			if a.ctxLink != nil {
				copyText(uintptr(a.wnd.Hwnd()), a.ctxLink.URL)
			}
		},
		cmdSaveLink: func() {
			if a.ctxLink != nil {
				a.saveLink(a.ctxLink.URL)
			}
		},
		cmdAbout: a.about,
	}
	for i := range 8 {
		cmds[cmdTab1+uint16(i)] = func() {
			if i < len(a.tabs) {
				a.switchTo(a.tabs[i])
			}
		}
	}
	for id, f := range cmds {
		on.WmCommandAccelMenu(id, f)
	}

	v := a.view
	v.OnResize = func() { a.render(true) }
	v.OnHover = func(u string) {
		if u == "" {
			a.sbText(0, a.cur.status)
		} else {
			a.sbText(0, u)
		}
	}
	v.OnLink = func(l *engine.Link, where int) {
		switch {
		case l.Node != nil && engine.Attr(l.Node, "download") != "":
			a.saveLink(l.URL)
		case where == linkNewWindow:
			a.newWindow(l.URL)
		case where == linkNewTab:
			a.openInTab(l.URL)
		default:
			a.cur.followLink(l.URL)
		}
	}
	v.OnControl = a.control
	v.OnSubmit = func(n *xhtml.Node) {
		if a.cur.doc != nil {
			a.submit(engine.FormOf(n), nil)
		}
	}
	v.OnEdit = func(n *xhtml.Node, text string) {
		if a.cur.doc != nil {
			a.cur.doc.SetValue(n, strings.ReplaceAll(text, "\r\n", "\n"))
		}
	}
	v.OnContext = a.contextMenu
	v.OnBack = func() { a.cur.goBack() }
	v.OnForward = func() { a.cur.goForward() }
	v.OnZoom = func(dir int) { a.setZoom(a.cur.zoom + 10*dir) }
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

func (a *App) setDownloadStatus(s string) {
	a.dlStatus = s
	a.sbText(1, s)
}

func (a *App) updateButtons() {
	t := a.cur
	if t == nil {
		return
	}
	a.back.Hwnd().EnableWindow(t.index > 0)
	a.forward.Hwnd().EnableWindow(t.index < len(t.history)-1)
	if t.loading {
		setButtonIcon(a.reload, "dismiss")
	} else {
		setButtonIcon(a.reload, "arrow_clockwise")
	}
}

// updateTitle shows the title of the page of the active tab in the title
// bar.
func (a *App) updateTitle() {
	if title := a.cur.title(); a.cur.doc != nil && title != "New tab" {
		a.wnd.Hwnd().SetWindowText(title + " - " + appName)
	} else {
		a.wnd.Hwnd().SetWindowText(appName)
	}
}

func (a *App) dpiScale() float64 { return float64(ui.DpiX(96)) / 96 }

func (a *App) setZoom(z int) {
	t := a.cur
	z = max(30, min(300, z))
	if z == t.zoom {
		return
	}
	frac := 0.0
	if p := a.view.Page(); p != nil && p.H > 0 {
		frac = a.view.ScrollY() / p.H
	}
	t.zoom = z
	a.render(true)
	if p := a.view.Page(); p != nil {
		a.view.ScrollTo(frac * p.H)
	}
	t.setStatus(fmt.Sprintf("Zoom %d%%", z))
}

// render lays out the document of the active tab for the current size and
// shows it.
func (a *App) render(keepScroll bool) {
	t := a.cur
	if t == nil || a.fonts == nil {
		return
	}
	if t.doc == nil {
		a.view.SetPage(nil, false)
		return
	}
	a.view.FlushEdits()
	w, h := a.view.Size()
	if w <= 0 || h <= 0 {
		return
	}
	a.view.SetPage(a.safeRender(t.doc, w, h, t.scale()), keepScroll)
}

// safeRender lays out doc. A bug in the layout of one page shows an error
// page instead of ending the program.
func (a *App) safeRender(doc *engine.Document, w, h, scale float64) (page *engine.Page) {
	defer func() {
		if r := recover(); r != nil {
			msg := fmt.Sprintf("web4win could not lay out this page: %v\n\n%s", r, debug.Stack())
			errDoc := engine.ParseString(errorPage(doc.URL, errors.New(msg)), doc.URL)
			page = errDoc.Render(a.fonts, w, h, scale)
			page.Doc = doc
		}
	}()
	return doc.Render(a.fonts, w, h, scale)
}

// searchURL is where what is typed in the address bar is looked up when
// it is not an address.
const searchURL = "https://html.duckduckgo.com/html/?q="

func normalizeInput(text string) string {
	t := strings.TrimSpace(text)
	if t == "" {
		return "about:home"
	}
	lower := strings.ToLower(t)
	for _, p := range []string{"http://", "https://", "file:", "about:", "data:", "view-source:"} {
		if strings.HasPrefix(lower, p) {
			return t
		}
	}
	// A Windows path.
	if len(t) > 2 && t[1] == ':' && (t[2] == '\\' || t[2] == '/') || strings.HasPrefix(t, `\\`) {
		return "file:///" + filepath.ToSlash(t)
	}
	if !strings.ContainsAny(t, " ") && (strings.Contains(t, ".") || strings.HasPrefix(lower, "localhost")) {
		return "https://" + t
	}
	return searchURL + url.QueryEscape(t)
}

func (a *App) scrollToFragment(frag string) {
	if frag == "" || a.view.Page() == nil {
		return
	}
	name, _ := url.PathUnescape(frag)
	if y, ok := a.view.Page().Anchor(name); ok {
		a.view.ScrollTo(y)
	} else if name == "top" {
		a.view.ScrollTo(0)
	}
}

// ---- tabs ----

func (a *App) tabIndex(t *Tab) int {
	for i, x := range a.tabs {
		if x == t {
			return i
		}
	}
	return -1
}

// newTab opens text (as typed in the address bar) in a new tab at
// position at.
func (a *App) newTab(text string, at int, activate bool) *Tab {
	return a.newTabReq(fetch.Request{URL: normalizeInput(text)}, at, activate)
}

func (a *App) newTabReq(req fetch.Request, at int, activate bool) *Tab {
	t := newTab(a)
	at = max(0, min(at, len(a.tabs)))
	a.tabs = append(a.tabs[:at], append([]*Tab{t}, a.tabs[at:]...)...)
	if activate || a.cur == nil {
		a.switchTo(t)
	}
	t.navigate(req, true)
	a.invalidateStrip()
	return t
}

// openInTab opens a link of the active page in a new tab in the
// background, after the tabs opened from it before.
func (a *App) openInTab(u string) {
	a.opened++
	t := newTab(a)
	at := min(a.tabIndex(a.cur)+a.opened, len(a.tabs))
	a.tabs = append(a.tabs[:at], append([]*Tab{t}, a.tabs[at:]...)...)
	t.navigate(fetch.Request{URL: u, Referer: a.cur.currentURL()}, true)
	a.invalidateStrip()
}

// switchTo shows tab t.
func (a *App) switchTo(t *Tab) {
	if t == a.cur {
		return
	}
	a.opened = 0
	if old := a.cur; old != nil && !old.closed {
		a.view.FlushEdits() // into the document of the old tab
		old.sx, old.sy = a.view.sx, a.view.sy
	}
	a.cur = t
	a.sug.hide()
	a.view.SetPage(nil, false)
	a.view.sx, a.view.sy = t.sx, t.sy
	a.render(true)
	a.addr.SetText(t.address)
	a.sbText(0, t.status)
	a.updateButtons()
	a.updateTitle()
	a.invalidateStrip()
	if t.doc == nil || t.address == "" {
		a.addr.Hwnd().SetFocus()
		a.addr.SetSelection(0, -1)
	} else {
		a.view.Hwnd().SetFocus()
	}
	t.loadImages()
}

// closeTab closes a tab, and the window with its last tab.
func (a *App) closeTab(t *Tab) {
	i := a.tabIndex(t)
	if i < 0 {
		return
	}
	if t.index >= 0 {
		a.closed = append(a.closed, t.history[t.index].req)
		if len(a.closed) > 25 {
			a.closed = a.closed[1:]
		}
	}
	if len(a.tabs) == 1 {
		a.wnd.Hwnd().SendMessage(co.WM_CLOSE, 0, 0)
		return
	}
	if t == a.cur {
		a.view.FlushEdits()
	}
	t.close()
	a.tabs = append(a.tabs[:i], a.tabs[i+1:]...)
	if t == a.cur {
		a.cur = nil
		a.switchTo(a.tabs[min(i, len(a.tabs)-1)])
	}
	if a.hover.tab >= len(a.tabs) {
		a.hover = noHit
	}
	a.invalidateStrip()
}

// dropEmpty closes a tab that was opened for a download or a link to
// another program, and so has no page.
func (a *App) dropEmpty(t *Tab) {
	if t.doc == nil && len(a.tabs) > 1 {
		t.index = -1 // nothing to reopen
		a.closeTab(t)
	}
}

func (a *App) reopenTab() {
	if n := len(a.closed); n > 0 {
		req := a.closed[n-1]
		a.closed = a.closed[:n-1]
		a.newTabReq(req, a.tabIndex(a.cur)+1, true)
	}
}

// tabMenu is the menu of a tab, at pt.
func (a *App) tabMenu(t *Tab, pt win.POINT) {
	a.ctxTab = t
	m, _ := win.CreatePopupMenu()
	defer m.DestroyMenu()
	appendMenu(m, 0, uintptr(cmdNewTab), "&New tab\tCtrl+T")
	appendMenu(m, 0x0800, 0, "")
	appendMenu(m, 0, uintptr(cmdTabReload), "&Reload")
	appendMenu(m, 0, uintptr(cmdTabDuplicate), "&Duplicate")
	appendMenu(m, 0x0800, 0, "")
	appendMenu(m, 0, uintptr(cmdTabClose), "&Close tab\tCtrl+W")
	gray := uintptr(0)
	if len(a.tabs) < 2 {
		gray = 0x0001
	}
	appendMenu(m, gray, uintptr(cmdTabCloseOthers), "Close &other tabs")
	gray = 0
	if len(a.closed) == 0 {
		gray = 0x0001
	}
	appendMenu(m, gray, uintptr(cmdReopenTab), "Reopen closed &tab\tCtrl+Shift+T")
	procTrackPopupMenu.Call(uintptr(m), 0x0002, uintptr(pt.X), uintptr(pt.Y), 0, uintptr(a.wnd.Hwnd()), 0)
}

func (a *App) newWindow(u string) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	shellRun(uintptr(a.wnd.Hwnd()), exe, `"`+strings.ReplaceAll(u, `"`, "%22")+`"`)
}

// ---- forms ----

// control handles a click on a form control.
func (a *App) control(c *engine.Control) {
	doc := a.cur.doc
	if doc == nil {
		return
	}
	n := c.Node
	switch c.Kind {
	case engine.CtlCheckbox:
		doc.SetChecked(n, !doc.IsChecked(n))
		a.render(true)
	case engine.CtlRadio:
		doc.SetChecked(n, true)
		a.render(true)
	case engine.CtlSelect:
		a.selectMenu(c)
	case engine.CtlSubmit:
		btn := n
		if n.DataAtom != atom.Button && n.DataAtom != atom.Input {
			btn = engine.ButtonAt(n)
		}
		if btn != nil {
			a.submit(engine.FormOf(btn), btn)
		}
	case engine.CtlReset:
		if f := engine.FormOf(n); f != nil {
			doc.ResetForm(f)
			a.view.clearEdits()
			a.render(true)
		}
	}
}

func (a *App) submit(form, button *xhtml.Node) {
	doc := a.cur.doc
	if form == nil || doc == nil {
		return
	}
	a.view.FlushEdits()
	s := doc.Submit(form, button)
	if s == nil {
		return
	}
	req := fetch.Request{URL: s.URL, Method: s.Method, Body: s.Body, ContentType: s.ContentType, Referer: doc.URL}
	a.cur.navigate(req, true)
}

func (a *App) selectMenu(c *engine.Control) {
	opts := engine.SelectOptions(c.Node)
	if len(opts) == 0 {
		return
	}
	doc := a.cur.doc
	m, _ := win.CreatePopupMenu()
	defer m.DestroyMenu()
	for i, o := range opts {
		flags := uintptr(0)
		if o.Selected {
			flags |= 0x0008 // MF_CHECKED
		}
		if o.Disabled {
			flags |= 0x0001 // MF_GRAYED
		}
		label := o.Label
		if label == "" {
			label = " "
		}
		appendMenu(m, flags, uintptr(i+1), strings.ReplaceAll(label, "&", "&&"))
	}
	pt := win.POINT{X: int32(c.R.X - a.view.sx), Y: int32(c.R.Y + c.R.H - a.view.sy)}
	a.view.Hwnd().ClientToScreenPt(&pt)
	r, _, _ := procTrackPopupMenu.Call(uintptr(m), 0x0100|0x0002, uintptr(pt.X), uintptr(pt.Y), 0, uintptr(a.wnd.Hwnd()), 0) // TPM_RETURNCMD|TPM_RIGHTBUTTON
	if r == 0 {
		return
	}
	doc.SelectOption(c.Node, int(r)-1)
	a.render(true)
}

// ---- menus ----

func (a *App) contextMenu(pt win.POINT, l *engine.Link) {
	a.ctxLink = l
	m, _ := win.CreatePopupMenu()
	defer m.DestroyMenu()
	gray := func(on bool) uintptr {
		if on {
			return 0
		}
		return 0x0001
	}
	if l != nil {
		appendMenu(m, 0, uintptr(cmdOpenLink), "&Open link")
		appendMenu(m, 0, uintptr(cmdOpenLinkTab), "Open link in new &tab")
		appendMenu(m, 0, uintptr(cmdOpenLinkNew), "Open link in new &window")
		appendMenu(m, 0, uintptr(cmdSaveLink), "&Save link as download")
		appendMenu(m, 0, uintptr(cmdCopyLink), "Copy link &address")
		appendMenu(m, 0x0800, 0, "")
	}
	t := a.cur
	appendMenu(m, gray(t.index > 0), uintptr(cmdBack), "&Back\tAlt+Left")
	appendMenu(m, gray(t.index < len(t.history)-1), uintptr(cmdForward), "&Forward\tAlt+Right")
	appendMenu(m, 0, uintptr(cmdReload), "&Reload\tF5")
	appendMenu(m, 0x0800, 0, "")
	appendMenu(m, gray(a.view.SelectedText() != ""), uintptr(cmdCopy), "&Copy\tCtrl+C")
	appendMenu(m, 0, uintptr(cmdSelectAll), "Select &all\tCtrl+A")
	appendMenu(m, 0x0800, 0, "")
	appendMenu(m, 0, uintptr(cmdZoomIn), "Zoom &in\tCtrl+Plus")
	appendMenu(m, 0, uintptr(cmdZoomOut), "Zoom o&ut\tCtrl+Minus")
	appendMenu(m, 0, uintptr(cmdZoomReset), "Actual si&ze\tCtrl+0")
	appendMenu(m, 0x0800, 0, "")
	appendMenu(m, 0, uintptr(cmdViewSource), "View page &source\tCtrl+U")
	procTrackPopupMenu.Call(uintptr(m), 0x0002, uintptr(pt.X), uintptr(pt.Y), 0, uintptr(a.wnd.Hwnd()), 0)
}

// showMenu shows the menu of the menu button, under the button and
// aligned to its right edge.
func (a *App) showMenu() {
	m, _ := win.CreatePopupMenu()
	defer m.DestroyMenu()
	appendMenu(m, 0, uintptr(cmdNewTab), "New &tab\tCtrl+T")
	appendMenu(m, 0, uintptr(cmdNewWindow), "&New window\tCtrl+N")
	appendMenu(m, 0x0800, 0, "")
	appendMenu(m, 0, uintptr(cmdZoomIn), "Zoom &in\tCtrl+Plus")
	appendMenu(m, 0, uintptr(cmdZoomOut), "Zoom o&ut\tCtrl+Minus")
	appendMenu(m, 0, uintptr(cmdZoomReset), "Actual si&ze\tCtrl+0")
	appendMenu(m, 0x0800, 0, "")
	appendMenu(m, 0, uintptr(cmdViewSource), "View page &source\tCtrl+U")
	appendMenu(m, 0, uintptr(cmdDownloads), "Open &Downloads folder\tCtrl+J")
	appendMenu(m, 0x0800, 0, "")
	flags := uintptr(0)
	if a.updater == nil {
		flags = 0x0001 // MF_GRAYED: a development build does not update
	}
	appendMenu(m, flags, uintptr(cmdCheckUpdates), "Check for &updates")
	appendMenu(m, 0, uintptr(cmdAbout), "&About "+appName)
	rc, _ := a.menu.Hwnd().GetWindowRect()
	// TPM_RIGHTALIGN | TPM_TOPALIGN | TPM_LEFTBUTTON
	procTrackPopupMenu.Call(uintptr(m), 0x0008, uintptr(rc.Right), uintptr(rc.Bottom), 0, uintptr(a.wnd.Hwnd()), 0)
}

func (a *App) copySelection() {
	if focus, _, _ := procGetFocus.Call(); focus != uintptr(a.view.Hwnd()) {
		sendMessage(focus, 0x0301, 0, 0) // WM_COPY to the edit that has the focus
		return
	}
	if t := a.view.SelectedText(); t != "" {
		copyText(uintptr(a.wnd.Hwnd()), t)
	}
}

func (a *App) about() {
	iconMessageBox(uintptr(a.wnd.Hwnd()),
		fmt.Sprintf("%s %s\n\nA web browser without JavaScript, written in Go with Windigo.\nIt renders HTML and CSS itself and draws with GDI.\n\n%s", appName, a.version, a.updateText()),
		"About "+appName, iconID)
}

// ---- downloads ----

func (a *App) saveLink(u string) {
	go func() {
		ctx := context.Background()
		r, err := a.client.Open(ctx, fetch.Request{URL: u, Referer: a.cur.currentURL()})
		a.post(func() {
			if err != nil {
				messageBox(uintptr(a.wnd.Hwnd()), "The download failed: "+err.Error(), appName, 0x10)
				return
			}
			a.startDownload(r)
		})
	}()
}

func (a *App) startDownload(r *fetch.Response) {
	name := r.Filename()
	dir := browser.DownloadsDir()
	a.setDownloadStatus("Downloading " + name)
	go func() {
		path, err := browser.Save(context.Background(), r, dir, func(done, total int64) {
			a.post(func() {
				if total > 0 {
					a.setDownloadStatus(fmt.Sprintf("%s: %s of %s", name, mb(done), mb(total)))
				} else {
					a.setDownloadStatus(fmt.Sprintf("%s: %s", name, mb(done)))
				}
			})
		})
		a.post(func() {
			if err != nil {
				a.setDownloadStatus("Download failed: " + name)
				messageBox(uintptr(a.wnd.Hwnd()), "The download of "+name+" failed:\n"+err.Error(), appName, 0x10)
				return
			}
			a.setDownloadStatus("Downloaded " + filepath.Base(path))
			msg := fmt.Sprintf("%s was saved in %s.\n\nOpen it now?", filepath.Base(path), filepath.Dir(path))
			if strings.EqualFold(filepath.Ext(path), ".exe") || strings.EqualFold(filepath.Ext(path), ".msi") {
				msg = fmt.Sprintf("%s was saved in %s.\n\nRun it now? Only run programs from sites you trust.", filepath.Base(path), filepath.Dir(path))
			}
			if messageBox(uintptr(a.wnd.Hwnd()), msg, "Download complete", 0x04|0x20) == 6 { // MB_YESNO|MB_ICONQUESTION, IDYES
				if !shellOpen(uintptr(a.wnd.Hwnd()), path) {
					shellOpen(uintptr(a.wnd.Hwnd()), filepath.Dir(path))
				}
			}
		})
	}()
}

func mb(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}

func errorPage(u string, err error) string {
	return `<!doctype html><title>Cannot open page</title>
<body style="font-family:'Segoe UI',sans-serif;margin:0;background:#f7f7f7">
<div style="max-width:640px;margin:80px auto;padding:0 24px">
<h1 style="font-weight:600;font-size:26px">This page cannot be opened</h1>
<p style="color:#444">` + html.EscapeString(u) + `</p>
<p style="color:#a00;white-space:pre-wrap">` + html.EscapeString(err.Error()) + `</p>
<p><a href="` + html.EscapeString(u) + `">Try again</a></p>
</div>`
}

// ---- the address bar ----

// openTyped opens what was typed in the address bar, or picked from its
// list, and remembers it.
func (a *App) openTyped(text string) {
	a.sug.hide()
	if u := normalizeInput(text); !strings.HasPrefix(u, searchURL) && a.history.Add(u, "") {
		a.saveHistory()
	}
	a.cur.open(text, true)
	a.view.Hwnd().SetFocus()
}

// saveHistory writes the history of the address bar in the background.
func (a *App) saveHistory() {
	go a.history.Save()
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
				a.openTyped(windowText(hwnd))
				return 0
			}
			if wp == uintptr(co.VK_ESCAPE) {
				if a.sug.visible() {
					a.sug.cancel()
				} else {
					a.cur.showAddress()
					a.addr.SetSelection(0, -1)
				}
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
			if a != nil && a.sug.visible() {
				a.sug.byDrop = wp == uintptr(a.drop.Hwnd())
				a.sug.hide()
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
		a.sug.edited()
	}
	return r
}
