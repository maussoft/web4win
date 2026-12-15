//go:build windows

package ui

import (
	"math"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/maussoft/web4win/internal/app"
	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/net/html"
)

// View is the control that shows a page. It paints the display list of
// the engine, scrolls, follows links and puts native edit boxes over the
// text fields of forms.
type View struct {
	ctl *ui.Control
	app.Viewport
	fonts  *gdiFonts
	images *imageCache
	cw, ch int32

	memDC, memBmp, oldBmp uintptr
	memW, memH            int32

	hover    *engine.Link
	hoverCtl *engine.Control
	overText bool // the mouse is on text, and shows a text cursor
	pressed  bool
	dragged  bool
	downX    int32
	downY    int32
	// When and where the last double click was, to tell a triple one.
	dblAt    time.Time
	dblX     int32
	dblY     int32
	tracking bool
	wheelAcc int

	hbar          bool
	edits         map[*html.Node]*editBox
	pendingSubmit *html.Node

	// Callbacks to the window.
	OnLink    func(l *engine.Link, where int)
	OnHover   func(url string)
	OnControl func(c *engine.Control, x, y float64) // x, y is where it is clicked, as its rectangles are
	OnSubmit  func(n *html.Node)
	OnEdit    func(n *html.Node, text string)
	// OnClick hears of a click on element n first; it calls then for
	// what the page does.
	OnClick   func(n *html.Node, x, y float64, ctrl, shift bool, then func())
	OnResize  func()
	OnContext func(pt win.POINT, l *engine.Link)
	OnBack    func()
	OnForward func()
	OnZoom    func(dir int)
	// OnMouseMove, OnKey and OnFocusField tell the scripts of the page
	// what the user does: OnKey reports whether they cancelled the key.
	OnMouseMove  func(n *html.Node, x, y float64, ctrl, shift bool)
	OnKey        func(n *html.Node, down bool, k app.KeyEvent) bool
	OnFocusField func(n *html.Node, focused bool)
	OnScroll     func()
	// OnWheelAt scrolls the scroll container or frame at x, y by dx,
	// dy, and reports whether there was one that scrolled.
	OnWheelAt func(x, y, dx, dy float64) bool
	// OnBar handles the left button going down (0), the mouse moving
	// (1) and the button going up (2) at x, y on a scroll bar of a
	// scroll container or a frame, and reports whether it did.
	OnBar func(what int, x, y float64) bool
	// OverBar tells whether x, y is on such a scroll bar.
	OverBar func(x, y float64) bool
	// OnScrollKey scrolls the scroll container that a scroll key moves,
	// and reports whether there was one.
	OnScrollKey func(k app.ScrollKey, line float64) bool
	eatChar     bool // the scripts cancelled the key of the next WM_CHAR
}

// editBox is a native edit control over a text field.
type editBox struct {
	hwnd  uintptr
	node  *html.Node
	font  uintptr
	fsize float64
	multi bool
	textH float64 // the height of a line of the font
	r     engine.Rect
	fixed bool
}

var editOwners = map[uintptr]*View{}

// NewView creates the view as a child of parent.
func NewView(parent ui.Parent) *View {
	v := &View{fonts: nil, images: newImageCache(), edits: map[*html.Node]*editBox{}}
	v.ctl = ui.NewControl(parent, ui.OptsControl().
		ClassBrush(win.HBRUSH(0)).
		ClassStyle(co.CS_DBLCLKS).
		Style(co.WS_CHILD|co.WS_VISIBLE|co.WS_TABSTOP|co.WS_VSCROLL|co.WS_CLIPCHILDREN).
		ExStyle(co.WS_EX_LEFT))
	v.events()
	return v
}

// Hwnd returns the window of the view.
func (v *View) Hwnd() win.HWND { return v.ctl.Hwnd() }

// SetPage shows a page. keepScroll keeps the scroll position (a relayout
// of the same document); otherwise it goes to the top.
func (v *View) SetPage(p *engine.Page, keepScroll bool) {
	if !v.Show(p, keepScroll) {
		v.ClearEdits()
		v.images.clear()
	}
	if v.hover != nil && v.OnHover != nil {
		v.OnHover("")
	}
	v.hover, v.hoverCtl = nil, nil
	v.syncEdits()
	v.updateScrollBars()
	v.Hwnd().InvalidateRect(nil, false)
}

// ScrollTo scrolls to a vertical position.
func (v *View) ScrollTo(y float64) {
	v.SY = y
	v.Clamp()
	v.scrolled()
}

// Focus implements app.PageView.
func (v *View) Focus() { v.Hwnd().SetFocus() }

func (v *View) events() {
	on := v.ctl.On()
	on.WmCreate(func(_ ui.WmCreate) int {
		v.memDC, _, _ = procCreateCompatibleDC.Call(0)
		rc, _ := v.Hwnd().GetClientRect()
		v.setSize(rc.Right, rc.Bottom)
		return 0
	})
	on.WmDestroy(func() {
		v.ClearEdits()
		v.images.clear()
		if v.oldBmp != 0 {
			procSelectObject.Call(v.memDC, v.oldBmp)
		}
		deleteObject(v.memBmp)
		procDeleteDC.Call(v.memDC)
	})
	on.WmSize(func(p ui.WmSize) {
		sz := p.ClientAreaSize()
		if sz.Cx == v.cw && sz.Cy == v.ch {
			return
		}
		v.setSize(sz.Cx, sz.Cy)
		if v.OnResize != nil {
			v.OnResize()
		}
	})
	on.WmEraseBkgnd(func(_ ui.WmEraseBkgnd) int { return 1 })
	on.WmPaint(v.paint)
	on.WmVScroll(func(p ui.WmScroll) { v.onScroll(p, true) })
	on.WmHScroll(func(p ui.WmScroll) { v.onScroll(p, false) })
	on.Wm(wmMouseWheel, func(p ui.Wm) uintptr {
		delta := int(int16(p.WParam >> 16))
		if p.WParam&0x0008 != 0 { // MK_CONTROL: zoom
			if v.OnZoom != nil {
				if delta > 0 {
					v.OnZoom(1)
				} else {
					v.OnZoom(-1)
				}
			}
			return 0
		}
		v.wheelAcc += delta
		lines := v.wheelAcc * wheelLines() / 120
		if lines != 0 {
			v.wheelAcc -= lines * 120 / max(1, wheelLines())
			if !v.wheelAt(uintptr(p.LParam), 0, -float64(lines)*v.lineStep()) {
				v.scrollBy(0, -float64(lines)*v.lineStep())
			}
		}
		return 0
	})
	on.Wm(wmMouseHWheel, func(p ui.Wm) uintptr {
		delta := int(int16(p.WParam >> 16))
		if !v.wheelAt(uintptr(p.LParam), float64(delta)*v.lineStep()/40, 0) {
			v.scrollBy(float64(delta)*v.lineStep()/40, 0)
		}
		return 0
	})
	on.WmGetDlgCode(func(_ ui.WmGetDlgCode) co.DLGC { return co.DLGC_WANTARROWS | co.DLGC_WANTCHARS })
	on.WmKeyDown(func(p ui.WmKey) {
		if v.key(0, true, uintptr(p.Raw.WParam), uintptr(p.Raw.LParam)) {
			return
		}
		v.onKey(p)
	})
	on.WmKeyUp(func(p ui.WmKey) { v.key(0, false, uintptr(p.Raw.WParam), uintptr(p.Raw.LParam)) })
	on.WmChar(func(p ui.WmChar) { v.eatChar = false })
	on.WmMouseMove(func(p ui.WmMouse) {
		pt := p.Pos()
		if !v.tracking {
			tme := struct {
				size, flags uint32
				hwnd        uintptr
				hover       uint32
			}{flags: 0x2, hwnd: uintptr(v.Hwnd())} // TME_LEAVE
			tme.size = uint32(unsafe.Sizeof(tme))
			procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			v.tracking = true
		}
		if v.OnMouseMove != nil && v.Page() != nil {
			x, y := float64(pt.X), float64(pt.Y)
			v.OnMouseMove(v.ElementAt(x, y), x, y, p.HasCtrl(), p.HasShift())
		}
		if v.OnBar != nil && v.OnBar(1, float64(pt.X), float64(pt.Y)) {
			return
		}
		if v.pressed {
			if abs32(pt.X-v.downX) > 4 || abs32(pt.Y-v.downY) > 4 {
				v.dragged = true
			}
			if v.dragged {
				// Scroll when dragging past the edges; the selection
				// starts at the same place of the page.
				old := v.SY
				if pt.Y > v.ch {
					v.scrollBy(0, v.lineStep())
				} else if pt.Y < 0 {
					v.scrollBy(0, -v.lineStep())
				}
				v.downY -= int32(math.Round(v.SY - old))
				v.Select(float64(v.downX), float64(v.downY), float64(pt.X), float64(pt.Y))
				v.Hwnd().InvalidateRect(nil, false)
			}
			return
		}
		v.updateHover(pt)
	})
	on.Wm(wmMouseLeave, func(_ ui.Wm) uintptr {
		v.tracking = false
		if v.OnMouseMove != nil {
			v.OnMouseMove(nil, -1, -1, false, false)
		}
		if v.hover != nil {
			v.hover = nil
			if v.OnHover != nil {
				v.OnHover("")
			}
		}
		return 0
	})
	on.WmSetCursor(func(p ui.WmSetCursor) bool {
		if p.Hwnd() != v.Hwnd() || uint16(p.Raw.LParam) != 1 { // HTCLIENT
			return false
		}
		switch {
		case v.hover != nil, app.Clickable(v.hoverCtl):
			setCursor(idcHand)
		case v.overText:
			setCursor(idcIbeam)
		default:
			setCursor(idcArrow)
		}
		return true
	})
	// The window class has CS_DBLCLKS: the second press of a double
	// click comes as WM_LBUTTONDBLCLK, and selects a word. A third press
	// soon after it selects the paragraph.
	down := func(p ui.WmMouse, n int) {
		v.Hwnd().SetFocus()
		v.Hwnd().SetCapture()
		pt := p.Pos()
		if v.OnBar != nil && v.OnBar(0, float64(pt.X), float64(pt.Y)) {
			return
		}
		v.pressed, v.dragged = true, false
		v.downX, v.downY = pt.X, pt.Y
		if n == 1 && time.Since(v.dblAt) <= doubleClickTime() && abs32(pt.X-v.dblX) <= 4 && abs32(pt.Y-v.dblY) <= 4 {
			n = 3
		}
		if n == 2 {
			v.dblAt, v.dblX, v.dblY = time.Now(), pt.X, pt.Y
		} else {
			v.dblAt = time.Time{}
		}
		if n > 1 && v.Page() != nil {
			sel := v.SelectWord
			if n == 3 {
				sel = v.SelectParagraph
			}
			if sel(float64(pt.X), float64(pt.Y)) {
				// Not a click, nor the start of a drag.
				v.pressed = false
				win.ReleaseCapture()
				v.Hwnd().InvalidateRect(nil, false)
				return
			}
		}
		if v.ClearSelection() {
			v.Hwnd().InvalidateRect(nil, false)
		}
	}
	on.WmLButtonDown(func(p ui.WmMouse) { down(p, 1) })
	on.WmLButtonDblClk(func(p ui.WmMouse) { down(p, 2) })
	on.WmLButtonUp(func(p ui.WmMouse) {
		if v.OnBar != nil && v.OnBar(2, 0, 0) || !v.pressed {
			win.ReleaseCapture() // also after a click on the bar of a frame
			return
		}
		v.pressed = false
		win.ReleaseCapture()
		if v.dragged || v.Page() == nil {
			return
		}
		pt := p.Pos()
		x, y := float64(pt.X), float64(pt.Y)
		ctrl, shift := p.HasCtrl(), p.HasShift()
		click := func() {
			if c := v.ControlAt(x, y); c != nil && v.OnControl != nil {
				px, py := v.OnPage(c, x, y)
				v.OnControl(c, px, py)
				return
			}
			if l := v.LinkAt(x, y); l != nil && v.OnLink != nil {
				v.OnLink(l, app.LinkTarget(ctrl, shift))
			}
		}
		if v.OnClick != nil {
			v.OnClick(v.ElementAt(x, y), x, y, ctrl, shift, click)
		} else {
			click()
		}
	})
	on.WmCaptureChanged(func(_ ui.WmCaptureChanged) { v.pressed = false })
	on.WmMButtonUp(func(p ui.WmMouse) {
		if v.Page() == nil {
			return
		}
		pt := p.Pos()
		if l := v.LinkAt(float64(pt.X), float64(pt.Y)); l != nil && v.OnLink != nil {
			v.OnLink(l, app.LinkNewTab)
		}
	})
	on.WmRButtonUp(func(p ui.WmMouse) {
		pt := p.Pos()
		l := v.LinkAt(float64(pt.X), float64(pt.Y))
		v.Hwnd().ClientToScreenPt(&pt)
		if v.OnContext != nil {
			v.OnContext(pt, l)
		}
	})
	on.WmXButtonUp(func(p ui.WmMouse) {
		if p.IsXBtn1() || p.Raw.WParam>>16 == 1 {
			if v.OnBack != nil {
				v.OnBack()
			}
		} else if v.OnForward != nil {
			v.OnForward()
		}
	})
	on.Wm(co.WM(wmApp+7), func(_ ui.Wm) uintptr {
		if n := v.pendingSubmit; n != nil {
			v.pendingSubmit = nil
			if v.OnSubmit != nil {
				v.OnSubmit(n)
			}
		}
		return 0
	})
	on.Wm(co.WM(wmCommand), func(p ui.Wm) uintptr {
		if uint32(p.WParam>>16) == enChange {
			h := uintptr(p.LParam)
			for _, e := range v.edits {
				if e.hwnd == h && v.OnEdit != nil {
					v.OnEdit(e.node, windowText(h))
				}
			}
		}
		return 0
	})
}

func (v *View) setSize(w, h int32) {
	v.cw, v.ch = w, h
	v.W, v.H = float64(w), float64(h)
}

// doubleClickTime is the most time between the clicks of a double
// click, as set in Windows.
func doubleClickTime() time.Duration {
	ms, _, _ := procGetDoubleClickTime.Call()
	return time.Duration(ms) * time.Millisecond
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func (v *View) lineStep() float64 { return math.Round(40 * float64(ui.DpiY(96)) / 96) }

func (v *View) updateHover(pt win.POINT) {
	if v.Page() == nil {
		return
	}
	x, y := float64(pt.X), float64(pt.Y)
	var l *engine.Link
	var c *engine.Control
	bar := v.OverBar != nil && v.OverBar(x, y)
	if !bar {
		l, c = v.LinkAt(x, y), v.ControlAt(x, y)
	}
	changed := (l == nil) != (v.hover == nil) || l != nil && v.hover != nil && l.URL != v.hover.URL
	v.hover, v.hoverCtl = l, c
	v.overText = l == nil && c == nil && !bar && v.OverText(x, y)
	if changed && v.OnHover != nil {
		if l != nil {
			v.OnHover(l.URL)
		} else {
			v.OnHover("")
		}
	}
}

// ---- scrolling ----

func (v *View) updateScrollBars() {
	h := v.Hwnd()
	ph, pw := float64(v.ch), float64(v.cw)
	if v.Page() != nil {
		ph, pw = v.Page().H, v.Page().W
	}
	si := win.SCROLLINFO{Mask: co.SIF_ALL | co.SIF_DISABLENOSCROLL, Min: 0, Max: int32(ph) - 1, Page: uint32(v.ch), Pos: int32(v.SY)}
	si.SetCbSize()
	h.SetScrollInfo(co.SBB_VERT, &si, true)
	// The horizontal bar only when the page is wider than the view.
	wide := pw > float64(v.cw)+1
	if wide != v.hbar {
		v.hbar = wide
		procShowScrollBar.Call(uintptr(h), 0, boolArg(wide)) // SB_HORZ
	}
	if wide {
		si = win.SCROLLINFO{Mask: co.SIF_ALL, Min: 0, Max: int32(pw) - 1, Page: uint32(v.cw), Pos: int32(v.SX)}
		si.SetCbSize()
		h.SetScrollInfo(co.SBB_HORZ, &si, true)
	}
}

func (v *View) scrollBy(dx, dy float64) {
	if v.Move(dx, dy) {
		v.scrolled()
	}
}

// wheelAt scrolls the scroll container or frame under the mouse, at the
// point on the screen in lParam of a wheel message, by dx, dy. It
// reports whether one scrolled.
func (v *View) wheelAt(lParam uintptr, dx, dy float64) bool {
	if p := v.Page(); v.OnWheelAt == nil || p == nil || len(p.Frames)+len(p.Scrollers) == 0 {
		return false
	}
	pt := win.POINT{X: int32(int16(lParam)), Y: int32(int16(lParam >> 16))}
	v.Hwnd().ScreenToClientPt(&pt)
	if !v.OnWheelAt(float64(pt.X), float64(pt.Y), dx, dy) {
		return false
	}
	v.updateHover(pt)
	return true
}

func (v *View) scrolled() {
	if v.OnScroll != nil {
		v.OnScroll()
	}
	v.updateScrollBars()
	v.syncEdits()
	v.Hwnd().InvalidateRect(nil, false)
	if v.Page() != nil {
		if pt, err := win.GetCursorPos(); err == nil {
			v.Hwnd().ScreenToClientPt(&pt)
			if pt.X >= 0 && pt.Y >= 0 && pt.X < v.cw && pt.Y < v.ch {
				v.updateHover(pt)
			}
		}
	}
}

func (v *View) onScroll(p ui.WmScroll, vertical bool) {
	bar := co.SBB_HORZ
	page := float64(v.cw)
	if vertical {
		bar = co.SBB_VERT
		page = float64(v.ch)
	}
	si := win.SCROLLINFO{Mask: co.SIF_ALL}
	si.SetCbSize()
	v.Hwnd().GetScrollInfo(bar, &si)
	pos := v.SX
	if vertical {
		pos = v.SY
	}
	line := v.lineStep()
	switch p.Request() {
	case co.SB_REQ_LINEUP:
		pos -= line
	case co.SB_REQ_LINEDOWN:
		pos += line
	case co.SB_REQ_PAGEUP:
		pos -= page - line
	case co.SB_REQ_PAGEDOWN:
		pos += page - line
	case co.SB_REQ_THUMBTRACK, co.SB_REQ_THUMBPOSITION:
		pos = float64(si.TrackPos)
	case co.SB_REQ_TOP:
		pos = 0
	case co.SB_REQ_BOTTOM:
		pos = 1e12
	default:
		return
	}
	if vertical {
		v.scrollBy(0, pos-v.SY)
	} else {
		v.scrollBy(pos-v.SX, 0)
	}
}

func (v *View) onKey(p ui.WmKey) {
	scroll := func(k app.ScrollKey) {
		if v.OnScrollKey == nil || !v.OnScrollKey(k, v.lineStep()) {
			v.scrollBy(v.KeyDelta(k, v.lineStep()))
		}
	}
	switch p.VirtualKeyCode() {
	case co.VK_DOWN:
		scroll(app.KeyDown)
	case co.VK_UP:
		scroll(app.KeyUp)
	case co.VK_RIGHT:
		scroll(app.KeyRight)
	case co.VK_LEFT:
		scroll(app.KeyLeft)
	case co.VK_NEXT:
		scroll(app.KeyPageDown)
	case co.VK_PRIOR:
		scroll(app.KeyPageUp)
	case co.VK_SPACE:
		if keyDown(co.VK_SHIFT) {
			scroll(app.KeyPageUp)
		} else {
			scroll(app.KeyPageDown)
		}
	case co.VK_HOME:
		scroll(app.KeyHome)
	case co.VK_END:
		scroll(app.KeyEnd)
	case co.VK_BACK:
		if keyDown(co.VK_SHIFT) {
			if v.OnForward != nil {
				v.OnForward()
			}
		} else if v.OnBack != nil {
			v.OnBack()
		}
	}
}

// ---- painting ----

func (v *View) paint() {
	var ps win.PAINTSTRUCT
	hdcW, err := v.Hwnd().BeginPaint(&ps)
	if err != nil {
		return
	}
	defer v.Hwnd().EndPaint(&ps)
	hdc := uintptr(hdcW)
	if v.cw <= 0 || v.ch <= 0 {
		return
	}
	if v.memBmp == 0 || v.memW < v.cw || v.memH < v.ch {
		if v.memBmp != 0 {
			procSelectObject.Call(v.memDC, v.oldBmp)
			deleteObject(v.memBmp)
		}
		v.memW, v.memH = max(v.memW, v.cw+64), max(v.memH, v.ch+64)
		v.memBmp, _, _ = procCreateCompatibleBitmap.Call(hdc, uintptr(v.memW), uintptr(v.memH))
		v.oldBmp, _, _ = procSelectObject.Call(v.memDC, v.memBmp)
	}
	bg := css.Color{R: 255, G: 255, B: 255, A: 255}
	if v.Page() != nil {
		bg = v.Page().Background
	}
	rc := win.RECT{Right: v.cw, Bottom: v.ch}
	fillRect(v.memDC, &rc, cref(bg))
	if v.Page() != nil {
		gp := &gdiPainter{hdc: v.memDC, images: v.images}
		// Only the operations that can be on screen.
		gp.paint(visibleOps(v.Page().Ops, v.SY, float64(v.ch)), v.SX, v.SY)
		gp.free()
		if rs := v.SelectionRects(); len(rs) > 0 {
			gp2 := &gdiPainter{hdc: v.memDC}
			for _, s := range rs {
				gp2.alphaFill(rnd(s.X-v.SX), rnd(s.Y-v.SY), rnd(s.X+s.W-v.SX), rnd(s.Y+s.H-v.SY), css.Color{R: 0, G: 120, B: 215, A: 60})
			}
			gp2.free()
		}
	}
	procBitBlt.Call(hdc, 0, 0, uintptr(v.cw), uintptr(v.ch), v.memDC, 0, 0, srcCopy)
}

// SelectAll selects the whole page.
func (v *View) SelectAll() {
	if v.Page() == nil {
		return
	}
	v.SelectPage()
	v.Hwnd().InvalidateRect(nil, false)
}

// ---- text fields ----

var editSubclass = syscall.NewCallback(func(hwnd, msg, wp, lp, id, ref uintptr) uintptr {
	v := editOwners[hwnd]
	switch uint32(msg) {
	case wmGetDlgCode:
		// Enter and Escape go to the edit, not to the dialog manager of
		// the message loop.
		r, _, _ := procDefSubclassProc.Call(hwnd, msg, wp, lp)
		return r | 0x0004 // DLGC_WANTALLKEYS
	case wmKeyDown, wmKeyUp:
		if v != nil && v.key(hwnd, uint32(msg) == wmKeyDown, wp, lp) {
			return 0
		}
		if uint32(msg) == wmKeyUp {
			break
		}
		if v != nil && wp == uintptr(co.VK_RETURN) {
			for _, e := range v.edits {
				if e.hwnd == hwnd && !e.multi {
					if v.OnSubmit != nil {
						n := e.node
						// Leave the edit's message first.
						v.Hwnd().PostMessage(co.WM(wmApp+7), 0, 0)
						v.pendingSubmit = n
					}
					return 0
				}
			}
		}
		if v != nil && wp == uintptr('A') && keyDown(co.VK_CONTROL) {
			sendMessage(hwnd, 0x00B1, 0, ^uintptr(0)) // EM_SETSEL all
			return 0
		}
	case 0x0007, 0x0008: // WM_SETFOCUS, WM_KILLFOCUS
		if v != nil && v.OnFocusField != nil {
			if n := v.editNode(hwnd); n != nil {
				v.OnFocusField(n, msg == 0x0007)
			}
		}
	case wmChar:
		if v != nil && v.eatChar {
			v.eatChar = false
			return 0
		}
		if wp == '\r' || wp == 1 { // Enter, Ctrl+A
			if v != nil {
				for _, e := range v.edits {
					if e.hwnd == hwnd && !e.multi {
						return 0
					}
				}
			}
		}
	}
	r, _, _ := procDefSubclassProc.Call(hwnd, msg, wp, lp)
	return r
})

// key tells the scripts of a key that went down or up in the edit box
// hwnd, or in the page for 0. It reports whether they cancelled it; then
// the character it types goes too.
func (v *View) key(hwnd uintptr, down bool, wp, lp uintptr) bool {
	if v.OnKey == nil || v.Page() == nil {
		return false
	}
	var n *html.Node
	if hwnd != 0 {
		if n = v.editNode(hwnd); n == nil {
			return false
		}
	}
	if down {
		v.eatChar = false
	}
	if v.OnKey(n, down, keyEvent(wp, lp)) {
		v.eatChar = down
		return true
	}
	return false
}

// editNode returns the text field of an edit box.
func (v *View) editNode(hwnd uintptr) *html.Node {
	for _, e := range v.edits {
		if e.hwnd == hwnd {
			return e.node
		}
	}
	return nil
}

// ClearEdits implements app.PageView.
func (v *View) ClearEdits() {
	for _, e := range v.edits {
		delete(editOwners, e.hwnd)
		procDestroyWindow.Call(e.hwnd)
		deleteObject(e.font)
	}
	v.edits = map[*html.Node]*editBox{}
}

var editID uintptr = 2000

// syncEdits creates, moves and removes the edit boxes for the text fields
// of the page.
func (v *View) syncEdits() {
	if v.Page() == nil {
		v.ClearEdits()
		return
	}
	seen := map[*html.Node]bool{}
	hdwp, _, _ := procBeginDeferWindowPos.Call(uintptr(len(v.edits) + 4))
	for i := range v.Page().Controls {
		c := &v.Page().Controls[i]
		if c.Kind != engine.CtlText && c.Kind != engine.CtlPassword && c.Kind != engine.CtlTextArea {
			continue
		}
		if c.Content.W < 4 || c.Content.H < 4 {
			continue
		}
		seen[c.Node] = true
		e := v.edits[c.Node]
		if e == nil || e.fsize != c.Font.Size {
			if e != nil {
				delete(editOwners, e.hwnd)
				procDestroyWindow.Call(e.hwnd)
				deleteObject(e.font)
			}
			e = v.newEdit(c)
			if e == nil {
				continue
			}
			v.edits[c.Node] = e
		}
		e.r, e.fixed = c.Content, c.Fixed
		x, y := c.Content.X-v.SX, c.Content.Y-v.SY
		if c.Fixed {
			x, y = c.Content.X, c.Content.Y
		}
		// A single-line edit control draws its text at the top, where
		// browsers center the line in a taller field: the control gets
		// the height of the line, in the middle of the content box.
		h := c.Content.H
		if !e.multi && e.textH > 0 && e.textH < h {
			y += math.Floor((h - e.textH) / 2)
			h = e.textH
		}
		if hdwp != 0 {
			hdwp, _, _ = procDeferWindowPos.Call(hdwp, e.hwnd, 0, uintptr(rnd(x)), uintptr(rnd(y)), uintptr(rnd(c.Content.W)), uintptr(rnd(h)), 0x0004|0x0010) // SWP_NOZORDER|SWP_NOACTIVATE
		}
	}
	if hdwp != 0 {
		procEndDeferWindowPos.Call(hdwp)
	}
	for n, e := range v.edits {
		if !seen[n] {
			delete(editOwners, e.hwnd)
			procDestroyWindow.Call(e.hwnd)
			deleteObject(e.font)
			delete(v.edits, n)
		}
	}
}

func (v *View) newEdit(c *engine.Control) *editBox {
	const (
		wsChild       = 0x40000000
		wsVisible     = 0x10000000
		wsVScroll     = 0x00200000
		wsTabStop     = 0x00010000
		esAutoHScroll = 0x0080
		esAutoVScroll = 0x0040
		esMultiline   = 0x0004
		esPassword    = 0x0020
		esWantReturn  = 0x1000
	)
	style := uintptr(wsChild | wsVisible | wsTabStop)
	multi := c.Kind == engine.CtlTextArea
	switch {
	case multi:
		style |= esMultiline | esAutoVScroll | esWantReturn | wsVScroll
	case c.Kind == engine.CtlPassword:
		style |= esAutoHScroll | esPassword
	default:
		style |= esAutoHScroll
	}
	editID++
	h, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(utf16Ptr("EDIT"))), 0, style,
		0, 0, 10, 10, uintptr(v.Hwnd()), editID, 0, 0)
	if h == 0 {
		return nil
	}
	face := v.fonts.resolve(c.Font.Family)
	lf := logFont{Height: -int32(math.Round(c.Font.Size)), Weight: int32(c.Font.Weight), Quality: 5, CharSet: 1}
	lf.setFace(face)
	font := createFont(&lf)
	sendMessage(h, wmSetFont, font, 0)
	var tm textMetric
	prev, _, _ := procSelectObject.Call(v.fonts.dc, font)
	procGetTextMetricsW.Call(v.fonts.dc, uintptr(unsafe.Pointer(&tm)))
	procSelectObject.Call(v.fonts.dc, prev)
	// No margins inside: the page draws the padding.
	sendMessage(h, 0x00D3, 3, 0) // EM_SETMARGINS left and right 0
	text := v.Page().Doc.InputValue(c.Node)
	if multi {
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	}
	setWindowText(h, text)
	if ml := engine.Attr(c.Node, "maxlength"); ml != "" {
		n := 0
		for _, ch := range ml {
			if ch < '0' || ch > '9' {
				n = 0
				break
			}
			n = n*10 + int(ch-'0')
		}
		if n > 0 {
			sendMessage(h, 0x00C5, uintptr(n), 0) // EM_SETLIMITTEXT
		}
	}
	if ph := engine.Attr(c.Node, "placeholder"); ph != "" && !multi {
		sendMessage(h, 0x1501, 1, uintptr(unsafe.Pointer(utf16Ptr(ph)))) // EM_SETCUEBANNER
	}
	editOwners[h] = v
	procSetWindowSubclass.Call(h, editSubclass, 0x5745, 0)
	return &editBox{hwnd: h, node: c.Node, font: font, fsize: c.Font.Size, multi: multi, textH: float64(tm.Height)}
}

// FlushEdits stores the text of every edit box in the document.
func (v *View) FlushEdits() {
	if v.Page() == nil {
		return
	}
	for n, e := range v.edits {
		v.Page().Doc.SetValue(n, strings.ReplaceAll(windowText(e.hwnd), "\r\n", "\n"))
	}
}

// FocusNode puts the caret in the edit box of n, for a script.
func (v *View) FocusNode(n *html.Node) bool {
	if e := v.edits[n]; e != nil {
		procSetFocus.Call(e.hwnd)
		return true
	}
	return false
}

// FocusFirstField puts the caret in the first text field that has the
// autofocus attribute.
func (v *View) FocusFirstField() bool {
	if v.Page() == nil {
		return false
	}
	for _, c := range v.Page().Controls {
		if e := v.edits[c.Node]; e != nil {
			if _, ok := attrOK(c.Node, "autofocus"); ok {
				procSetFocus.Call(e.hwnd)
				return true
			}
		}
	}
	return false
}

func attrOK(n *html.Node, k string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val, true
		}
	}
	return "", false
}

func boolArg(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}
