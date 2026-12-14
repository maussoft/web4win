//go:build windows

package ui

import (
	"unsafe"

	"github.com/maussoft/web4win/internal/app"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// The tab strip is drawn by the window itself, above the address bar: a
// tab for each page, with a close button, and a button for a new tab.

// stripHit is what is under the mouse in the tab strip.
type stripHit struct {
	tab   int  // the index of the tab, -1 for none
	close bool // on the close button of the tab
	plus  bool // on the new tab button
}

var noHit = stripHit{tab: -1}

func (a *App) stripHeight() int { return ui.DpiY(36) }

// tabRects returns the places of the tabs and of the new tab button.
func (a *App) tabRects() ([]win.RECT, win.RECT) {
	rc, _ := a.wnd.Hwnd().GetClientRect()
	left, top, bottom := ui.DpiX(8), int32(ui.DpiY(6)), int32(a.stripHeight())
	pw := ui.DpiX(32)
	room := int(rc.Right) - left - pw - ui.DpiX(40)
	n := max(1, len(a.b.Tabs()))
	w := min(ui.DpiX(240), max(ui.DpiX(40), room/n))
	out := make([]win.RECT, len(a.b.Tabs()))
	x := int32(left)
	for i := range out {
		out[i] = win.RECT{Left: x, Top: top, Right: x + int32(w), Bottom: bottom}
		x += int32(w)
	}
	ps := int32(ui.DpiY(26))
	py := top + (bottom-top-ps)/2
	plus := win.RECT{Left: x + int32(ui.DpiX(4)), Top: py, Right: x + int32(ui.DpiX(4)) + ps, Bottom: py + ps}
	return out, plus
}

// closeRect is the close button of a tab, or empty when the tab is too
// narrow to have one.
func (a *App) closeRect(r win.RECT, active bool) win.RECT {
	s := int32(ui.DpiX(20))
	if r.Right-r.Left < int32(ui.DpiX(90)) && !active {
		return win.RECT{}
	}
	x := r.Right - int32(ui.DpiX(8)) - s
	y := r.Top + (r.Bottom-r.Top-s)/2
	return win.RECT{Left: x, Top: y, Right: x + s, Bottom: y + s}
}

func inRect(r win.RECT, p win.POINT) bool {
	return p.X >= r.Left && p.X < r.Right && p.Y >= r.Top && p.Y < r.Bottom
}

func (a *App) stripHitTest(p win.POINT) stripHit {
	rects, plus := a.tabRects()
	if inRect(plus, p) {
		return stripHit{tab: -1, plus: true}
	}
	for i, r := range rects {
		if inRect(r, p) {
			return stripHit{tab: i, close: inRect(a.closeRect(r, a.b.Tabs()[i] == a.b.Current()), p)}
		}
	}
	return noHit
}

func (a *App) invalidateStrip() {
	if a.wnd.Hwnd() == 0 {
		return
	}
	rc, _ := a.wnd.Hwnd().GetClientRect()
	rc.Bottom = int32(a.stripHeight())
	a.wnd.Hwnd().InvalidateRect(&rc, false)
}

var (
	colStrip   = colorRef(0xdf, 0xe1, 0xe5)
	colBar     = colorRef(0xf3, 0xf3, 0xf3)
	colHover   = colorRef(0xea, 0xeb, 0xee)
	colBtnOver = colorRef(0xd0, 0xd3, 0xd8)
	colSep     = colorRef(0xa8, 0xab, 0xb0)
	colText    = colorRef(0x20, 0x20, 0x20)
	colDim     = colorRef(0x50, 0x52, 0x58)
)

// paintStrip draws the tab strip into hdc, w pixels wide.
func (a *App) paintStrip(hdc uintptr, w int32) {
	h := int32(a.stripHeight())
	fillRect(hdc, &win.RECT{Right: w, Bottom: h}, colStrip)
	rects, plus := a.tabRects()
	r6 := uintptr(ui.DpiX(8))
	procSelectObject.Call(hdc, a.barFont)
	procSetBkMode.Call(hdc, 1) // TRANSPARENT
	for i, r := range rects {
		t := a.b.Tabs()[i]
		active := t == a.b.Current()
		hover := a.hover.tab == i
		switch {
		case active:
			// Rounded at the top, and joined to the bar below.
			roundRect(hdc, r.Left, r.Top, r.Right, r.Bottom+int32(r6), r6, colBar)
		case hover:
			roundRect(hdc, r.Left+2, r.Top+2, r.Right-2, r.Bottom-3, r6, colHover)
		}
		// A line between two tabs that are both plain.
		if i+1 < len(rects) && !active && !hover && a.b.Tabs()[i+1] != a.b.Current() && a.hover.tab != i+1 {
			fillRect(hdc, &win.RECT{Left: r.Right - 1, Top: r.Top + int32(ui.DpiY(8)), Right: r.Right, Bottom: r.Bottom - int32(ui.DpiY(8))}, colSep)
		}
		cr := a.closeRect(r, active)
		text := win.RECT{Left: r.Left + int32(ui.DpiX(12)), Top: r.Top, Right: r.Right - int32(ui.DpiX(8)), Bottom: r.Bottom}
		if cr.Right > 0 {
			text.Right = cr.Left - int32(ui.DpiX(2))
		}
		col := colDim
		if active {
			col = colText
		}
		if t.Loading() {
			// A dot before the title while the page loads.
			d := int32(ui.DpiX(6))
			cy := (r.Top + r.Bottom) / 2
			ellipse(hdc, text.Left, cy-d/2, text.Left+d, cy+d/2, colorRef(0x1a, 0x73, 0xe8))
			text.Left += d + int32(ui.DpiX(6))
		}
		procSetTextColor.Call(hdc, uintptr(col))
		drawText(hdc, t.Title(), &text, 0x20|0x04|0x8000|0x0800) // DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS|DT_NOPREFIX
		if cr.Right > 0 {
			if hover && a.hover.close {
				roundRect(hdc, cr.Left, cr.Top, cr.Right, cr.Bottom, uintptr(cr.Right-cr.Left), colBtnOver)
			}
			drawCross(hdc, cr, int32(ui.DpiX(4)), colDim, false)
		}
	}
	if a.hover.plus {
		roundRect(hdc, plus.Left, plus.Top, plus.Right, plus.Bottom, r6, colBtnOver)
	}
	drawCross(hdc, plus, int32(ui.DpiX(7)), colDim, true)
}

func roundRect(hdc uintptr, l, t, r, b int32, radius uintptr, c uint32) {
	br, _, _ := procCreateSolidBrush.Call(uintptr(c))
	pen, _, _ := procCreatePen.Call(0, 1, uintptr(c))
	ob, _, _ := procSelectObject.Call(hdc, br)
	op, _, _ := procSelectObject.Call(hdc, pen)
	procRoundRect.Call(hdc, uintptr(l), uintptr(t), uintptr(r), uintptr(b), radius, radius)
	procSelectObject.Call(hdc, ob)
	procSelectObject.Call(hdc, op)
	deleteObject(br)
	deleteObject(pen)
}

func ellipse(hdc uintptr, l, t, r, b int32, c uint32) {
	br, _, _ := procCreateSolidBrush.Call(uintptr(c))
	pen, _, _ := procCreatePen.Call(0, 1, uintptr(c))
	ob, _, _ := procSelectObject.Call(hdc, br)
	op, _, _ := procSelectObject.Call(hdc, pen)
	procEllipse.Call(hdc, uintptr(l), uintptr(t), uintptr(r), uintptr(b))
	procSelectObject.Call(hdc, ob)
	procSelectObject.Call(hdc, op)
	deleteObject(br)
	deleteObject(pen)
}

// drawCross draws an × (or a + when plus) of half size s in the middle of r.
func drawCross(hdc uintptr, r win.RECT, s int32, c uint32, plus bool) {
	pen, _, _ := procCreatePen.Call(0, uintptr(max(1, ui.DpiX(1)*3/2)), uintptr(c))
	op, _, _ := procSelectObject.Call(hdc, pen)
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	line := func(x0, y0, x1, y1 int32) {
		procMoveToEx.Call(hdc, uintptr(x0), uintptr(y0), 0)
		procLineTo.Call(hdc, uintptr(x1), uintptr(y1))
	}
	if plus {
		line(cx-s, cy, cx+s+1, cy)
		line(cx, cy-s, cx, cy+s+1)
	} else {
		line(cx-s, cy-s, cx+s+1, cy+s+1)
		line(cx+s, cy-s, cx-s-1, cy+s+1)
	}
	procSelectObject.Call(hdc, op)
	deleteObject(pen)
}

func drawText(hdc uintptr, s string, r *win.RECT, format uint32) {
	u := utf16Ptr(s)
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(u)), ^uintptr(0), uintptr(unsafe.Pointer(r)), uintptr(format))
}

// stripEvents handles the mouse in the tab strip.
func (a *App) stripEvents() {
	on := a.wnd.On()
	on.WmLButtonDown(func(p ui.WmMouse) {
		h := a.stripHitTest(p.Pos())
		switch {
		case h.plus:
			a.b.Run(app.CmdNewTab)
		case h.tab >= 0 && h.close:
			a.b.CloseTab(a.b.Tabs()[h.tab])
		case h.tab >= 0:
			a.b.SwitchTo(a.b.Tabs()[h.tab])
		}
	})
	on.WmLButtonDblClk(func(p ui.WmMouse) {
		if pt := p.Pos(); pt.Y < int32(a.stripHeight()) && a.stripHitTest(pt) == noHit {
			a.b.Run(app.CmdNewTab)
		}
	})
	on.WmMButtonUp(func(p ui.WmMouse) {
		if h := a.stripHitTest(p.Pos()); h.tab >= 0 {
			a.b.CloseTab(a.b.Tabs()[h.tab])
		}
	})
	on.WmRButtonUp(func(p ui.WmMouse) {
		if h := a.stripHitTest(p.Pos()); h.tab >= 0 {
			pt := p.Pos()
			a.wnd.Hwnd().ClientToScreenPt(&pt)
			a.popup(a.b.TabMenu(a.b.Tabs()[h.tab]), pt)
		}
	})
	on.WmMouseMove(func(p ui.WmMouse) {
		if !a.tracking {
			tme := struct {
				size, flags uint32
				hwnd        uintptr
				hover       uint32
			}{flags: 0x2, hwnd: uintptr(a.wnd.Hwnd())} // TME_LEAVE
			tme.size = uint32(unsafe.Sizeof(tme))
			procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			a.tracking = true
		}
		a.setHover(a.stripHitTest(p.Pos()))
	})
	on.WmMouseLeave(func() {
		a.tracking = false
		a.setHover(noHit)
	})
}

func (a *App) setHover(h stripHit) {
	if h != a.hover {
		a.hover = h
		a.invalidateStrip()
		tip := ""
		if h.tab >= 0 && h.tab < len(a.b.Tabs()) {
			tip = a.b.Tabs()[h.tab].Title()
		}
		a.b.Hover(tip)
	}
}

// paintBars draws the tab strip and the bar under it, through a bitmap so
// that it does not flicker.
func (a *App) paintBars(hdc uintptr) {
	rc, _ := a.wnd.Hwnd().GetClientRect()
	w, h := rc.Right, int32(a.stripHeight()+a.barHeight())
	mem, _, _ := procCreateCompatibleDC.Call(hdc)
	bmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
	old, _, _ := procSelectObject.Call(mem, bmp)
	a.paintStrip(mem, w)
	sh := int32(a.stripHeight())
	fillRect(mem, &win.RECT{Top: sh, Right: w, Bottom: h}, colBar)
	fillRect(mem, &win.RECT{Top: h - 1, Right: w, Bottom: h}, colorRef(0xd0, 0xd0, 0xd0))
	procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), mem, 0, 0, 0x00CC0020) // SRCCOPY
	procSelectObject.Call(mem, old)
	deleteObject(bmp)
	procDeleteDC.Call(mem)
}
