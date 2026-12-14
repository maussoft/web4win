//go:build windows

package ui

import (
	"math"
	"strings"
	"syscall"
	"unsafe"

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
	ctl    *ui.Control
	page   *engine.Page
	fonts  *gdiFonts
	images *imageCache
	sx, sy float64
	cw, ch int32

	memDC, memBmp, oldBmp uintptr
	memW, memH            int32

	hover     *engine.Link
	hoverCtl  *engine.Control
	pressed   bool
	dragged   bool
	downX     int32
	downY     int32
	selection engine.Rect // in page coordinates; W == 0 when none
	tracking  bool
	wheelAcc  int

	hbar          bool
	edits         map[*html.Node]*editBox
	pendingSubmit *html.Node

	// Callbacks to the window.
	OnLink    func(l *engine.Link, where int)
	OnHover   func(url string)
	OnControl func(c *engine.Control, x, y float64) // x, y is where it is clicked, as its rectangles are
	OnSubmit  func(n *html.Node)
	OnEdit    func(n *html.Node, text string)
	OnResize  func()
	OnContext func(pt win.POINT, l *engine.Link)
	OnBack    func()
	OnForward func()
	OnZoom    func(dir int)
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

// Size returns the size of the area that shows the page.
func (v *View) Size() (float64, float64) { return float64(v.cw), float64(v.ch) }

// Page returns the page shown.
func (v *View) Page() *engine.Page { return v.page }

// SetPage shows a page. keepScroll keeps the scroll position (a relayout
// of the same document); otherwise it goes to the top.
func (v *View) SetPage(p *engine.Page, keepScroll bool) {
	sameDoc := v.page != nil && p != nil && v.page.Doc == p.Doc
	if !sameDoc {
		v.clearEdits()
		v.images.clear()
		v.selection = engine.Rect{}
	}
	v.page = p
	v.hover, v.hoverCtl = nil, nil
	if !keepScroll {
		v.sx, v.sy = 0, 0
	}
	v.clampScroll()
	v.syncEdits()
	v.updateScrollBars()
	v.Hwnd().InvalidateRect(nil, false)
}

// ScrollTo scrolls to a vertical position.
func (v *View) ScrollTo(y float64) {
	v.sy = y
	v.clampScroll()
	v.scrolled()
}

// ScrollY returns the vertical scroll position.
func (v *View) ScrollY() float64 { return v.sy }

func (v *View) events() {
	on := v.ctl.On()
	on.WmCreate(func(_ ui.WmCreate) int {
		v.memDC, _, _ = procCreateCompatibleDC.Call(0)
		rc, _ := v.Hwnd().GetClientRect()
		v.cw, v.ch = rc.Right, rc.Bottom
		return 0
	})
	on.WmDestroy(func() {
		v.clearEdits()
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
		v.cw, v.ch = sz.Cx, sz.Cy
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
			v.scrollBy(0, -float64(lines)*v.lineStep())
		}
		return 0
	})
	on.Wm(wmMouseHWheel, func(p ui.Wm) uintptr {
		delta := int(int16(p.WParam >> 16))
		v.scrollBy(float64(delta)*v.lineStep()/40, 0)
		return 0
	})
	on.WmGetDlgCode(func(_ ui.WmGetDlgCode) co.DLGC { return co.DLGC_WANTARROWS | co.DLGC_WANTCHARS })
	on.WmKeyDown(v.onKey)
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
		if v.pressed {
			if abs32(pt.X-v.downX) > 4 || abs32(pt.Y-v.downY) > 4 {
				v.dragged = true
			}
			if v.dragged {
				x0, y0 := float64(min(pt.X, v.downX))+v.sx, float64(min(pt.Y, v.downY))+v.sy
				x1, y1 := float64(max(pt.X, v.downX))+v.sx, float64(max(pt.Y, v.downY))+v.sy
				v.selection = engine.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
				// Scroll when dragging past the edges.
				if pt.Y > v.ch {
					v.scrollBy(0, v.lineStep())
				} else if pt.Y < 0 {
					v.scrollBy(0, -v.lineStep())
				}
				v.Hwnd().InvalidateRect(nil, false)
			}
			return
		}
		v.updateHover(pt)
	})
	on.Wm(wmMouseLeave, func(_ ui.Wm) uintptr {
		v.tracking = false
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
		c := v.hoverCtl
		switch {
		case v.hover != nil, c != nil && (c.Kind == engine.CtlSubmit || c.Kind == engine.CtlCheckbox || c.Kind == engine.CtlRadio || c.Kind == engine.CtlSelect || c.Kind == engine.CtlReset || c.Kind == engine.CtlRange):
			setCursor(idcHand)
		default:
			setCursor(idcArrow)
		}
		return true
	})
	on.WmLButtonDown(func(p ui.WmMouse) {
		v.Hwnd().SetFocus()
		v.Hwnd().SetCapture()
		v.pressed, v.dragged = true, false
		v.downX, v.downY = p.Pos().X, p.Pos().Y
		if v.selection.W > 0 {
			v.selection = engine.Rect{}
			v.Hwnd().InvalidateRect(nil, false)
		}
	})
	on.WmLButtonUp(func(p ui.WmMouse) {
		if !v.pressed {
			return
		}
		v.pressed = false
		win.ReleaseCapture()
		if v.dragged || v.page == nil {
			return
		}
		pt := p.Pos()
		x, y := float64(pt.X), float64(pt.Y)
		if c := v.page.ControlAt(x, y, v.sx, v.sy); c != nil && v.OnControl != nil {
			if c.Fixed {
				v.OnControl(c, x, y)
			} else {
				v.OnControl(c, x+v.sx, y+v.sy)
			}
			return
		}
		if l := v.page.LinkAt(x, y, v.sx, v.sy); l != nil && v.OnLink != nil {
			v.OnLink(l, linkTarget(p.HasCtrl(), p.HasShift()))
		}
	})
	on.WmCaptureChanged(func(_ ui.WmCaptureChanged) { v.pressed = false })
	on.WmMButtonUp(func(p ui.WmMouse) {
		if v.page == nil {
			return
		}
		pt := p.Pos()
		if l := v.page.LinkAt(float64(pt.X), float64(pt.Y), v.sx, v.sy); l != nil && v.OnLink != nil {
			v.OnLink(l, linkNewTab)
		}
	})
	on.WmRButtonUp(func(p ui.WmMouse) {
		pt := p.Pos()
		var l *engine.Link
		if v.page != nil {
			l = v.page.LinkAt(float64(pt.X), float64(pt.Y), v.sx, v.sy)
		}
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

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func (v *View) lineStep() float64 { return math.Round(40 * float64(ui.DpiY(96)) / 96) }

func (v *View) updateHover(pt win.POINT) {
	if v.page == nil {
		return
	}
	x, y := float64(pt.X), float64(pt.Y)
	l := v.page.LinkAt(x, y, v.sx, v.sy)
	c := v.page.ControlAt(x, y, v.sx, v.sy)
	changed := (l == nil) != (v.hover == nil) || l != nil && v.hover != nil && l.URL != v.hover.URL
	v.hover, v.hoverCtl = l, c
	if changed && v.OnHover != nil {
		if l != nil {
			v.OnHover(l.URL)
		} else {
			v.OnHover("")
		}
	}
}

// ---- scrolling ----

func (v *View) maxScroll() (float64, float64) {
	if v.page == nil {
		return 0, 0
	}
	return math.Max(0, v.page.W-float64(v.cw)), math.Max(0, v.page.H-float64(v.ch))
}

func (v *View) clampScroll() {
	mx, my := v.maxScroll()
	v.sx = math.Max(0, math.Min(v.sx, mx))
	v.sy = math.Max(0, math.Min(v.sy, my))
}

func (v *View) updateScrollBars() {
	h := v.Hwnd()
	ph, pw := float64(v.ch), float64(v.cw)
	if v.page != nil {
		ph, pw = v.page.H, v.page.W
	}
	si := win.SCROLLINFO{Mask: co.SIF_ALL | co.SIF_DISABLENOSCROLL, Min: 0, Max: int32(ph) - 1, Page: uint32(v.ch), Pos: int32(v.sy)}
	si.SetCbSize()
	h.SetScrollInfo(co.SBB_VERT, &si, true)
	// The horizontal bar only when the page is wider than the view.
	wide := pw > float64(v.cw)+1
	if wide != v.hbar {
		v.hbar = wide
		procShowScrollBar.Call(uintptr(h), 0, boolArg(wide)) // SB_HORZ
	}
	if wide {
		si = win.SCROLLINFO{Mask: co.SIF_ALL, Min: 0, Max: int32(pw) - 1, Page: uint32(v.cw), Pos: int32(v.sx)}
		si.SetCbSize()
		h.SetScrollInfo(co.SBB_HORZ, &si, true)
	}
}

func (v *View) scrollBy(dx, dy float64) {
	ox, oy := v.sx, v.sy
	v.sx += dx
	v.sy += dy
	v.clampScroll()
	if v.sx != ox || v.sy != oy {
		v.scrolled()
	}
}

func (v *View) scrolled() {
	v.updateScrollBars()
	v.syncEdits()
	v.Hwnd().InvalidateRect(nil, false)
	if v.page != nil {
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
	pos := v.sx
	if vertical {
		pos = v.sy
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
		v.scrollBy(0, pos-v.sy)
	} else {
		v.scrollBy(pos-v.sx, 0)
	}
}

func (v *View) onKey(p ui.WmKey) {
	line := v.lineStep()
	page := float64(v.ch) - line
	switch p.VirtualKeyCode() {
	case co.VK_DOWN:
		v.scrollBy(0, line)
	case co.VK_UP:
		v.scrollBy(0, -line)
	case co.VK_RIGHT:
		v.scrollBy(line, 0)
	case co.VK_LEFT:
		v.scrollBy(-line, 0)
	case co.VK_NEXT:
		v.scrollBy(0, page)
	case co.VK_PRIOR:
		v.scrollBy(0, -page)
	case co.VK_SPACE:
		if keyDown(co.VK_SHIFT) {
			v.scrollBy(0, -page)
		} else {
			v.scrollBy(0, page)
		}
	case co.VK_HOME:
		v.scrollBy(-v.sx, -v.sy)
	case co.VK_END:
		v.scrollBy(0, 1e12)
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
	if v.page != nil {
		bg = v.page.Background
	}
	rc := win.RECT{Right: v.cw, Bottom: v.ch}
	fillRect(v.memDC, &rc, cref(bg))
	if v.page != nil {
		gp := &gdiPainter{hdc: v.memDC, images: v.images}
		// Only the operations that can be on screen.
		gp.paint(visibleOps(v.page.Ops, v.sy, float64(v.ch)), v.sx, v.sy)
		gp.free()
		if v.selection.W > 0 {
			gp2 := &gdiPainter{hdc: v.memDC}
			s := v.selection
			gp2.alphaFill(rnd(s.X-v.sx), rnd(s.Y-v.sy), rnd(s.X+s.W-v.sx), rnd(s.Y+s.H-v.sy), css.Color{R: 0, G: 120, B: 215, A: 60})
			gp2.free()
		}
	}
	procBitBlt.Call(hdc, 0, 0, uintptr(v.cw), uintptr(v.ch), v.memDC, 0, 0, srcCopy)
}

// visibleOps drops drawing operations that are far outside the viewport,
// keeping clips balanced.
func visibleOps(ops []engine.Op, sy, h float64) []engine.Op {
	if len(ops) < 2000 {
		return ops
	}
	out := make([]engine.Op, 0, 512)
	top, bottom := sy-200, sy+h+200
	for _, op := range ops {
		if op.Fixed {
			out = append(out, op)
			continue
		}
		switch op.Kind {
		case engine.OpClip, engine.OpUnclip, engine.OpMask, engine.OpMaskEnd, engine.OpLayer, engine.OpLayerEnd:
			out = append(out, op)
		case engine.OpText:
			if op.Y < top || op.Y-200 > bottom {
				continue
			}
			out = append(out, op)
		case engine.OpPoly:
			out = append(out, op)
		default:
			if op.R.Y > bottom || op.R.Y+op.R.H < top {
				continue
			}
			out = append(out, op)
		}
	}
	return out
}

// SelectedText returns the text in the selection rectangle.
func (v *View) SelectedText() string {
	if v.page == nil || v.selection.W == 0 {
		return ""
	}
	return v.page.TextInRect(v.selection)
}

// SelectAll selects the whole page.
func (v *View) SelectAll() {
	if v.page == nil {
		return
	}
	v.selection = engine.Rect{X: 0, Y: 0, W: v.page.W, H: v.page.H}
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
	case wmKeyDown:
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
	case wmChar:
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

func (v *View) clearEdits() {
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
	if v.page == nil {
		v.clearEdits()
		return
	}
	seen := map[*html.Node]bool{}
	hdwp, _, _ := procBeginDeferWindowPos.Call(uintptr(len(v.edits) + 4))
	for i := range v.page.Controls {
		c := &v.page.Controls[i]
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
		x, y := c.Content.X-v.sx, c.Content.Y-v.sy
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
	text := v.page.Doc.InputValue(c.Node)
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
	if v.page == nil {
		return
	}
	for n, e := range v.edits {
		v.page.Doc.SetValue(n, strings.ReplaceAll(windowText(e.hwnd), "\r\n", "\n"))
	}
}

// FocusFirstField puts the caret in the first text field that has the
// autofocus attribute.
func (v *View) FocusFirstField() bool {
	if v.page == nil {
		return false
	}
	for _, c := range v.page.Controls {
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
