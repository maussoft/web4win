//go:build windows

package ui

import (
	"context"
	"errors"
	"fmt"
	"html"
	"image"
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

	timerRender  = 1
	timerRefresh = 2
	wmRun        = wmApp + 1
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
)

// entry is a page in the history.
type entry struct {
	url    string
	req    fetch.Request
	scroll float64
	title  string
}

// App is the browser window.
type App struct {
	wnd      *ui.Main
	back     *ui.Button
	forward  *ui.Button
	reload   *ui.Button
	home     *ui.Button
	menu     *ui.Button // the menu button right of the address bar
	addr     *ui.Edit
	view     *View
	sb       *ui.StatusBar
	version  string
	barFont  uintptr
	client   *fetch.Client
	fonts    *gdiFonts
	doc      *engine.Document
	history  []entry
	index    int
	zoom     int
	loading  bool
	seq      int
	cancel   context.CancelFunc
	imgReq   map[string]bool
	imgCtx   context.Context
	imgStop  context.CancelFunc
	refresh  *engine.Refresh
	ctxLink  *engine.Link
	status   string
	dlStatus string

	updater   *update.Updater
	pending   *update.Pending // a downloaded update, for the About box and to install at exit
	updateErr error           // of the last check
	updMu     sync.Mutex      // one check at a time

	mu    sync.Mutex
	queue []func()
}

// Run shows the window and returns the exit code.
func Run(version, start string) int {
	a := &App{version: version, client: fetch.New(), zoom: 100, index: -1}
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
	a.menu = btn("")
	a.view = NewView(a.wnd)
	a.sb = ui.NewStatusBar(a.wnd, ui.OptsStatusBar().
		FlexPart(1, "").
		FixedPart(ui.DpiX(360), ""))
	a.events(start)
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
	a.setStatus("Checking for updates")
	go a.checkUpdate(func(p *update.Pending, err error) {
		a.setStatus("")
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
	h, _ := win.CreateAcceleratorTable(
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
		win.ACCEL{FVirt: ctrl, Key: co.VK('W'), Cmd: cmdClose},
		win.ACCEL{FVirt: ctrl, Key: co.VK('U'), Cmd: cmdViewSource},
		win.ACCEL{FVirt: ctrl, Key: co.VK('J'), Cmd: cmdDownloads},
		win.ACCEL{FVirt: vk, Key: co.VK_ESCAPE, Cmd: cmdStop},
		win.ACCEL{FVirt: ctrl, Key: co.VK('C'), Cmd: cmdCopy},
		win.ACCEL{FVirt: ctrl, Key: co.VK_INSERT, Cmd: cmdCopy},
		win.ACCEL{FVirt: ctrl, Key: co.VK('A'), Cmd: cmdSelectAll},
	)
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
		sendMessage(uintptr(a.addr.Hwnd()), wmSetFont, a.barFont, 1)
		procSetWindowSubclass.Call(uintptr(a.addr.Hwnd()), addrSubclass, 0x4144, 0)
		addrOwner = a
		a.layout()
		a.updateButtons()
		a.wnd.Hwnd().PostMessage(co.WM(wmApp+2), 0, 0)
		return 0
	})
	on.Wm(co.WM(wmApp+2), func(_ ui.Wm) uintptr {
		a.open(start, true)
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
	on.WmSize(func(p ui.WmSize) {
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
		rc, _ := a.wnd.Hwnd().GetClientRect()
		rc.Bottom = int32(a.barHeight())
		fillRect(uintptr(hdc), &rc, colorRef(0xf3, 0xf3, 0xf3))
		line := rc
		line.Top = rc.Bottom - 1
		fillRect(uintptr(hdc), &line, colorRef(0xd0, 0xd0, 0xd0))
		a.wnd.Hwnd().EndPaint(&ps)
	})
	on.WmGetMinMaxInfo(func(p ui.WmGetMinMaxInfo) {
		p.Info().PtMinTrackSize = win.POINT{X: int32(ui.DpiX(320)), Y: int32(ui.DpiY(200))}
	})
	on.WmDestroy(func() {
		if a.cancel != nil {
			a.cancel()
		}
		if a.imgStop != nil {
			a.imgStop()
		}
	})
	on.WmTimer(timerRender, func() {
		a.wnd.Hwnd().KillTimer(timerRender)
		a.render(true)
		a.loadImages()
	})
	on.WmTimer(timerRefresh, func() {
		a.wnd.Hwnd().KillTimer(timerRefresh)
		if r := a.refresh; r != nil && a.doc != nil {
			a.refresh = nil
			target := a.doc.URL
			if r.URL != "" {
				target = a.doc.Resolve(r.URL)
			}
			a.navigate(fetch.Request{URL: target, Referer: a.doc.URL}, false)
		}
	})
	a.back.On().BnClicked(a.goBack)
	a.forward.On().BnClicked(a.goForward)
	a.reload.On().BnClicked(func() {
		if a.loading {
			a.stop()
		} else {
			a.reloadPage()
		}
	})
	a.home.On().BnClicked(func() { a.open("about:home", true) })
	a.menu.On().BnClicked(a.showMenu)

	cmds := map[uint16]func(){
		cmdBack:         a.goBack,
		cmdMenu:         a.showMenu,
		cmdCheckUpdates: a.checkNow,
		cmdForward:      a.goForward,
		cmdReload:       a.reloadPage,
		cmdStop: func() {
			if focus, _, _ := procGetFocus.Call(); focus == uintptr(a.addr.Hwnd()) && !a.loading {
				// Escape in the address bar undoes the typing.
				a.showAddress()
				a.addr.SetSelection(0, -1)
				return
			}
			a.stop()
		},
		cmdHome: func() { a.open("about:home", true) },
		cmdAddress: func() {
			a.addr.Hwnd().SetFocus()
			a.addr.SetSelection(0, -1)
		},
		cmdZoomIn:    func() { a.setZoom(a.zoom + 10) },
		cmdZoomOut:   func() { a.setZoom(a.zoom - 10) },
		cmdZoomReset: func() { a.setZoom(100) },
		cmdNewWindow: func() { a.newWindow("about:home") },
		cmdClose:     func() { a.wnd.Hwnd().SendMessage(co.WM_CLOSE, 0, 0) },
		cmdViewSource: func() {
			if a.doc != nil && !strings.HasPrefix(a.doc.URL, "about:") {
				a.open("view-source:"+a.currentURL(), true)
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
				a.followLink(a.ctxLink.URL, false)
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
	for id, f := range cmds {
		on.WmCommandAccelMenu(id, f)
	}

	v := a.view
	v.OnResize = func() { a.render(true) }
	v.OnHover = func(u string) {
		if u == "" {
			a.setStatus(a.status)
		} else {
			a.sbText(0, u)
		}
	}
	v.OnLink = func(l *engine.Link, newWindow bool) {
		if newWindow {
			a.newWindow(l.URL)
			return
		}
		a.followLink(l.URL, l.Node != nil && engine.Attr(l.Node, "download") != "")
	}
	v.OnControl = a.control
	v.OnSubmit = func(n *xhtml.Node) {
		if a.doc != nil {
			a.submit(engine.FormOf(n), nil)
		}
	}
	v.OnEdit = func(n *xhtml.Node, text string) {
		if a.doc != nil {
			a.doc.SetValue(n, strings.ReplaceAll(text, "\r\n", "\n"))
		}
	}
	v.OnContext = a.contextMenu
	v.OnBack = a.goBack
	v.OnForward = a.goForward
	v.OnZoom = func(dir int) { a.setZoom(a.zoom + 10*dir) }
}

func (a *App) barHeight() int { return ui.DpiY(38) }

func (a *App) layout() {
	rc, _ := a.wnd.Hwnd().GetClientRect()
	w := int(rc.Right)
	bh := a.barHeight()
	pad := ui.DpiX(5)
	bw, bhh := ui.DpiX(34), ui.DpiY(28)
	y := (bh - bhh) / 2
	x := pad
	for _, b := range []*ui.Button{a.back, a.forward, a.reload, a.home} {
		b.Hwnd().SetWindowPos(0, win.POINT{X: int32(x), Y: int32(y)}, win.SIZE{Cx: int32(bw), Cy: int32(bhh)}, co.SWP_NOZORDER)
		x += bw + ui.DpiX(2)
	}
	x += pad
	eh := ui.DpiY(26)
	aw := max(50, w-x-pad-ui.DpiX(4)-bw)
	a.addr.Hwnd().SetWindowPos(0, win.POINT{X: int32(x), Y: int32((bh - eh) / 2)}, win.SIZE{Cx: int32(aw), Cy: int32(eh)}, co.SWP_NOZORDER)
	a.menu.Hwnd().SetWindowPos(0, win.POINT{X: int32(x + aw + ui.DpiX(4)), Y: int32(y)}, win.SIZE{Cx: int32(bw), Cy: int32(bhh)}, co.SWP_NOZORDER)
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

func (a *App) setStatus(s string) {
	a.status = s
	a.sbText(0, s)
}

func (a *App) setDownloadStatus(s string) {
	a.dlStatus = s
	a.sbText(1, s)
}

func (a *App) updateButtons() {
	a.back.Hwnd().EnableWindow(a.index > 0)
	a.forward.Hwnd().EnableWindow(a.index < len(a.history)-1)
	if a.loading {
		setButtonIcon(a.reload, "dismiss")
	} else {
		setButtonIcon(a.reload, "arrow_clockwise")
	}
}

func (a *App) scale() float64 { return float64(ui.DpiX(96)) / 96 * float64(a.zoom) / 100 }

func (a *App) setZoom(z int) {
	z = max(30, min(300, z))
	if z == a.zoom {
		return
	}
	frac := 0.0
	if p := a.view.Page(); p != nil && p.H > 0 {
		frac = a.view.ScrollY() / p.H
	}
	a.zoom = z
	a.render(true)
	if p := a.view.Page(); p != nil {
		a.view.ScrollTo(frac * p.H)
	}
	a.setStatus(fmt.Sprintf("Zoom %d%%", z))
}

// showAddress puts the URL of the current page in the address bar.
func (a *App) showAddress() {
	u := a.currentURL()
	if u == "about:home" {
		u = ""
	}
	a.addr.SetText(u)
}

func (a *App) currentURL() string {
	if a.index >= 0 && a.index < len(a.history) {
		return a.history[a.index].url
	}
	return ""
}

// render lays out the document for the current size and shows it.
func (a *App) render(keepScroll bool) {
	if a.doc == nil || a.fonts == nil {
		return
	}
	a.view.FlushEdits()
	w, h := a.view.Size()
	if w <= 0 || h <= 0 {
		return
	}
	page := a.safeRender(a.doc, w, h)
	a.view.SetPage(page, keepScroll)
}

// safeRender lays out doc. A bug in the layout of one page shows an error
// page instead of ending the program.
func (a *App) safeRender(doc *engine.Document, w, h float64) (page *engine.Page) {
	defer func() {
		if r := recover(); r != nil {
			msg := fmt.Sprintf("web4win could not lay out this page: %v\n\n%s", r, debug.Stack())
			errDoc := engine.ParseString(errorPage(doc.URL, errors.New(msg)), doc.URL)
			page = errDoc.Render(a.fonts, w, h, a.scale())
			page.Doc = doc
		}
	}()
	return doc.Render(a.fonts, w, h, a.scale())
}

// open goes to what was typed or asked for: a URL, a host name, a file or
// a search.
func (a *App) open(text string, push bool) {
	u := normalizeInput(text)
	a.navigate(fetch.Request{URL: u}, push)
}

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
	return "https://html.duckduckgo.com/html/?q=" + url.QueryEscape(t)
}

// followLink goes to a link of the current page.
func (a *App) followLink(target string, download bool) {
	if download {
		a.saveLink(target)
		return
	}
	// A link to a place in the same page.
	cur := a.currentURL()
	if i := strings.IndexByte(target, '#'); i >= 0 && a.doc != nil {
		base := cur
		if j := strings.IndexByte(base, '#'); j >= 0 {
			base = base[:j]
		}
		if target[:i] == base {
			a.history = a.history[:a.index+1]
			a.history[a.index].scroll = a.view.ScrollY()
			a.history = append(a.history, entry{url: target, req: fetch.Request{URL: target}, title: a.doc.Title})
			a.index++
			a.addr.SetText(target)
			a.scrollToFragment(target[i+1:])
			a.updateButtons()
			return
		}
	}
	a.navigate(fetch.Request{URL: target, Referer: cur}, true)
}

func (a *App) scrollToFragment(frag string) {
	if frag == "" || a.view.Page() == nil {
		if frag == "" {
			return
		}
	}
	name, _ := url.PathUnescape(frag)
	if y, ok := a.view.Page().Anchor(name); ok {
		a.view.ScrollTo(y)
	} else if name == "top" {
		a.view.ScrollTo(0)
	}
}

// navigate loads a page in the background and shows it when it is there.
func (a *App) navigate(req fetch.Request, push bool) {
	if a.cancel != nil {
		a.cancel()
	}
	a.seq++
	seq := a.seq
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.loading = true
	a.updateButtons()
	if !strings.HasPrefix(req.URL, "about:") {
		a.addr.SetText(req.URL)
	}
	a.setStatus("Loading " + req.URL)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				err := fmt.Errorf("web4win failed on this page: %v\n\n%s", r, debug.Stack())
				a.post(func() { a.loaded(seq, req, &browser.Result{URL: req.URL, Err: err}, push) })
			}
		}()
		res := browser.Load(ctx, a.client, req, func(s string) {
			a.post(func() {
				if seq == a.seq {
					a.setStatus(s)
				}
			})
		})
		a.post(func() { a.loaded(seq, req, res, push) })
	}()
}

func (a *App) loaded(seq int, req fetch.Request, res *browser.Result, push bool) {
	if seq != a.seq {
		if res.Download != nil {
			res.Download.Body.Close()
		}
		return
	}
	a.loading = false
	a.updateButtons()
	switch {
	case res.Err != nil && browser.IsExternal(res.Err):
		shellOpen(uintptr(a.wnd.Hwnd()), req.URL)
		a.setStatus("")
		a.showAddress()
		return
	case res.Err != nil && res.Err == context.Canceled:
		a.setStatus("Stopped")
		a.showAddress()
		return
	case res.Download != nil:
		a.showAddress()
		a.setStatus("")
		a.startDownload(res.Download)
		return
	case res.Err != nil:
		res.Doc = engine.ParseString(errorPage(req.URL, res.Err), req.URL)
		res.URL = req.URL
	}
	// Remember where the old page was scrolled to.
	if a.index >= 0 && a.index < len(a.history) {
		a.history[a.index].scroll = a.view.ScrollY()
	}
	e := entry{url: res.URL, req: req, title: res.Doc.Title}
	e.req.URL = res.URL
	if req.Method == "POST" {
		e.req = req
	}
	scroll := -1.0
	switch {
	case push:
		a.history = append(a.history[:a.index+1], e)
		a.index++
	case a.index >= 0:
		scroll = a.history[a.index].scroll
		a.history[a.index] = e
	default:
		a.history = append(a.history, e)
		a.index = 0
	}
	a.show(res.Doc, res.URL, scroll)
}

// show shows a loaded document.
func (a *App) show(doc *engine.Document, u string, scroll float64) {
	if a.imgStop != nil {
		a.imgStop()
	}
	a.doc = doc
	a.imgReq = map[string]bool{}
	a.imgCtx, a.imgStop = context.WithCancel(context.Background())
	a.wnd.Hwnd().KillTimer(timerRefresh)
	title := doc.Title
	if title == "" {
		title = u
		if u == "about:home" {
			title = ""
		}
	}
	if title != "" {
		a.wnd.Hwnd().SetWindowText(title + " - " + appName)
	} else {
		a.wnd.Hwnd().SetWindowText(appName)
	}
	if u == "about:home" {
		a.addr.SetText("")
	} else {
		a.addr.SetText(u)
	}
	a.render(false)
	if scroll > 0 {
		a.view.ScrollTo(scroll)
	} else if i := strings.IndexByte(u, '#'); i >= 0 {
		a.scrollToFragment(u[i+1:])
	}
	a.updateButtons()
	a.setStatus("Done")
	if focus, _, _ := procGetFocus.Call(); focus != uintptr(a.addr.Hwnd()) || u == "about:home" {
		if !a.view.FocusFirstField() {
			if u == "about:home" {
				a.addr.Hwnd().SetFocus()
			} else {
				a.view.Hwnd().SetFocus()
			}
		}
	}
	a.loadImages()
	if r := doc.Refresh; r != nil && r.Seconds <= 30 {
		target := doc.URL
		if r.URL != "" {
			target = doc.Resolve(r.URL)
		}
		if target != doc.URL || r.Seconds > 0 {
			a.refresh = r
			a.wnd.Hwnd().SetTimer(timerRefresh, max(1, r.Seconds*1000))
		}
	}
}

// loadImages loads the images that the last layout asked for.
func (a *App) loadImages() {
	if a.doc == nil {
		return
	}
	var urls []string
	for _, u := range a.doc.ImageRequests() {
		if !a.imgReq[u] && (strings.HasPrefix(u, "http") || strings.HasPrefix(u, "data:") || strings.HasPrefix(u, "file:")) {
			a.imgReq[u] = true
			urls = append(urls, u)
		}
	}
	if len(urls) == 0 {
		return
	}
	doc, ctx := a.doc, a.imgCtx
	a.setStatus(fmt.Sprintf("Loading %d images", len(urls)))
	go browser.LoadImages(ctx, a.client, urls, doc.URL, func(u string, img image.Image) {
		a.post(func() {
			if a.doc != doc {
				return
			}
			doc.SetImage(u, img)
			a.wnd.Hwnd().SetTimer(timerRender, 120)
		})
	})
}

func (a *App) stop() {
	if a.cancel != nil {
		a.cancel()
	}
	if a.imgStop != nil {
		a.imgStop()
	}
	a.wnd.Hwnd().KillTimer(timerRefresh)
	a.loading = false
	a.updateButtons()
	a.setStatus("Stopped")
}

func (a *App) reloadPage() {
	if a.index < 0 {
		return
	}
	a.history[a.index].scroll = a.view.ScrollY()
	a.navigate(a.history[a.index].req, false)
}

func (a *App) goBack() {
	if a.index <= 0 {
		return
	}
	a.go2(a.index - 1)
}

func (a *App) goForward() {
	if a.index >= len(a.history)-1 {
		return
	}
	a.go2(a.index + 1)
}

func (a *App) go2(i int) {
	if a.index >= 0 && a.index < len(a.history) {
		a.history[a.index].scroll = a.view.ScrollY()
	}
	a.index = i
	a.navigate(a.history[i].req, false)
	a.updateButtons()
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
	if a.doc == nil {
		return
	}
	n := c.Node
	switch c.Kind {
	case engine.CtlCheckbox:
		a.doc.SetChecked(n, !a.doc.IsChecked(n))
		a.render(true)
	case engine.CtlRadio:
		a.doc.SetChecked(n, true)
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
			a.doc.ResetForm(f)
			a.view.clearEdits()
			a.render(true)
		}
	}
}

func (a *App) submit(form, button *xhtml.Node) {
	if form == nil || a.doc == nil {
		return
	}
	a.view.FlushEdits()
	s := a.doc.Submit(form, button)
	if s == nil {
		return
	}
	req := fetch.Request{URL: s.URL, Method: s.Method, Body: s.Body, ContentType: s.ContentType, Referer: a.doc.URL}
	a.navigate(req, true)
}

func (a *App) selectMenu(c *engine.Control) {
	opts := engine.SelectOptions(c.Node)
	if len(opts) == 0 {
		return
	}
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
	a.doc.SelectOption(c.Node, int(r)-1)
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
		appendMenu(m, 0, uintptr(cmdOpenLinkNew), "Open link in new &window")
		appendMenu(m, 0, uintptr(cmdSaveLink), "&Save link as download")
		appendMenu(m, 0, uintptr(cmdCopyLink), "Copy link &address")
		appendMenu(m, 0x0800, 0, "")
	}
	appendMenu(m, gray(a.index > 0), uintptr(cmdBack), "&Back\tAlt+Left")
	appendMenu(m, gray(a.index < len(a.history)-1), uintptr(cmdForward), "&Forward\tAlt+Right")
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
	messageBox(uintptr(a.wnd.Hwnd()),
		fmt.Sprintf("%s %s\n\nA web browser without JavaScript, written in Go with Windigo.\nIt renders HTML and CSS itself and draws with GDI.\n\nDownloads go to %s.\n\n%s", appName, a.version, browser.DownloadsDir(), a.updateText()),
		"About "+appName, 0x40) // MB_ICONINFORMATION
}

// ---- downloads ----

func (a *App) saveLink(u string) {
	go func() {
		ctx := context.Background()
		r, err := a.client.Open(ctx, fetch.Request{URL: u, Referer: a.currentURL()})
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

var addrOwner *App

var addrSubclass = newAddrSubclass()

func newAddrSubclass() uintptr {
	return syscall.NewCallback(func(hwnd, msg, wp, lp, id, ref uintptr) uintptr {
		a := addrOwner
		switch uint32(msg) {
		case wmGetDlgCode:
			// Enter and Escape go to the edit, not to the dialog manager of
			// the message loop.
			r, _, _ := procDefSubclassProc.Call(hwnd, msg, wp, lp)
			return r | 0x0004 // DLGC_WANTALLKEYS
		case wmKeyDown:
			if wp == uintptr(co.VK_RETURN) && a != nil {
				text := windowText(hwnd)
				a.open(text, true)
				a.view.Hwnd().SetFocus()
				return 0
			}
			if wp == uintptr(co.VK_ESCAPE) && a != nil {
				a.showAddress()
				a.addr.SetSelection(0, -1)
				return 0
			}
			if wp == uintptr('A') && keyDown(co.VK_CONTROL) {
				sendMessage(hwnd, 0x00B1, 0, ^uintptr(0))
				return 0
			}
		case wmChar:
			if wp == '\r' || wp == 27 || wp == 1 {
				return 0
			}
		case 0x0201: // WM_LBUTTONDOWN: select all on the first click
			focus, _, _ := procGetFocus.Call()
			if focus != hwnd {
				r, _, _ := procDefSubclassProc.Call(hwnd, msg, wp, lp)
				sendMessage(hwnd, 0x00B1, 0, ^uintptr(0))
				return r
			}
		}
		r, _, _ := procDefSubclassProc.Call(hwnd, msg, wp, lp)
		return r
	})
}
