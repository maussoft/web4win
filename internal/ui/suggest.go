//go:build windows

package ui

import (
	"image/color"
	"syscall"
	"unsafe"

	"github.com/maussoft/web4win/internal/app"
	"github.com/maussoft/web4win/internal/icons"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"
)

// The address bar shows the pages of the history that match what is typed
// in a list under it. The list is a popup window that never takes the
// focus: the keys stay with the address bar, which moves the selection.

var (
	procRegisterClassExW      = user32.NewProc("RegisterClassExW")
	procDefWindowProcW        = user32.NewProc("DefWindowProcW")
	procDwmSetWindowAttribute = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")

	colSugSel   = colorRef(0xdc, 0xe8, 0xf7) // the selected row
	colSugHover = colorRef(0xf0, 0xf2, 0xf5)
	colSugURL   = colorRef(0x1a, 0x5f, 0xb4)
	colSugEdge  = colorRef(0xc8, 0xca, 0xce)
)

// wndClassEx is WNDCLASSEXW.
type wndClassEx struct {
	size, style            uint32
	wndProc                uintptr
	clsExtra, wndExtra     int32
	instance, icon, cursor uintptr
	background             uintptr
	menuName, className    *uint16
	iconSm                 uintptr
}

// suggest draws the list under the address bar, as its app.SuggestList.
type suggest struct {
	a       *App
	hwnd    uintptr
	m       *app.Suggest // the rows and the selection
	hover   int          // the row under the mouse, -1 for none
	border  bool         // draw the edge; Windows 11 draws its own around rounded corners
	tracked bool
	icon    *dib
	// byDrop is set when a click on the arrow button took the focus from
	// the address bar while the list was open: the click closes it.
	byDrop bool
}

var sugOwner *suggest

var sugProc = syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
	if s := sugOwner; s != nil && s.hwnd == hwnd {
		if r, ok := s.handle(uint32(msg), wp, lp); ok {
			return r
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
})

// create makes the window of the list, hidden.
func (s *suggest) create() {
	var mod windows.Handle
	windows.GetModuleHandleEx(0, nil, &mod)
	cls := utf16Ptr("web4win.suggest")
	wc := wndClassEx{
		style:     0x00020000 | 0x0008, // CS_DROPSHADOW | CS_DBLCLKS
		wndProc:   sugProc,
		instance:  uintptr(mod),
		cursor:    loadCursor(idcArrow),
		className: cls,
	}
	wc.size = uint32(unsafe.Sizeof(wc))
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	sugOwner = s
	const exStyle = 0x00000080 | 0x08000000 // WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE
	s.hwnd, _, _ = procCreateWindowExW.Call(exStyle, uintptr(unsafe.Pointer(cls)), 0,
		0x80000000|0x04000000, // WS_POPUP | WS_CLIPSIBLINGS
		0, 0, 1, 1, uintptr(s.a.wnd.Hwnd()), 0, uintptr(mod), 0)
	// Rounded corners on Windows 11, like its menus.
	pref := int32(3)                                                                          // DWMWCP_ROUNDSMALL
	hr, _, _ := procDwmSetWindowAttribute.Call(s.hwnd, 33, uintptr(unsafe.Pointer(&pref)), 4) // DWMWA_WINDOW_CORNER_PREFERENCE
	s.border = hr != 0 || isWine()
}

// Visible implements app.SuggestList.
func (s *suggest) Visible() bool {
	r, _, _ := procIsWindowVisible.Call(s.hwnd)
	return r != 0
}

func (s *suggest) rowHeight() int { return ui.DpiY(32) }
func (s *suggest) pad() int       { return ui.DpiY(4) }

// Show implements app.SuggestList.
func (s *suggest) Show() {
	s.hover = -1
	rc, _ := s.a.addr.Hwnd().GetWindowRect()
	h := len(s.m.Items)*s.rowHeight() + 2*s.pad()
	procSetWindowPos.Call(s.hwnd, 0, uintptr(rc.Left), uintptr(rc.Bottom+int32(ui.DpiY(2))),
		uintptr(rc.Right-rc.Left), uintptr(h), 0x0010|0x0040) // SWP_NOACTIVATE | SWP_SHOWWINDOW
	win.HWND(s.hwnd).InvalidateRect(nil, false)
}

// Hide implements app.SuggestList.
func (s *suggest) Hide() {
	if s.hwnd != 0 && s.Visible() {
		procShowWindow.Call(s.hwnd, 0) // SW_HIDE
	}
	s.hover = -1
}

// Redraw implements app.SuggestList.
func (s *suggest) Redraw() { win.HWND(s.hwnd).InvalidateRect(nil, false) }

func (s *suggest) rowAt(y int32) int {
	i := (int(y) - s.pad()) / s.rowHeight()
	if int(y) < s.pad() || i >= len(s.m.Items) {
		return -1
	}
	return i
}

func (s *suggest) handle(msg uint32, wp, lp uintptr) (uintptr, bool) {
	switch msg {
	case 0x0021: // WM_MOUSEACTIVATE
		return 3, true // MA_NOACTIVATE
	case 0x0014: // WM_ERASEBKGND
		return 1, true
	case 0x000F: // WM_PAINT
		s.paint()
		return 0, true
	case 0x0200: // WM_MOUSEMOVE
		if !s.tracked {
			tme := struct {
				size, flags uint32
				hwnd        uintptr
				hover       uint32
			}{flags: 0x2, hwnd: s.hwnd} // TME_LEAVE
			tme.size = uint32(unsafe.Sizeof(tme))
			procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			s.tracked = true
		}
		if i := s.rowAt(int32(int16(lp >> 16))); i != s.hover {
			s.hover = i
			win.HWND(s.hwnd).InvalidateRect(nil, false)
		}
		return 0, true
	case wmMouseLeave:
		s.tracked = false
		if s.hover != -1 {
			s.hover = -1
			win.HWND(s.hwnd).InvalidateRect(nil, false)
		}
		return 0, true
	case 0x0201, 0x0203: // WM_LBUTTONDOWN, WM_LBUTTONDBLCLK
		s.m.Pick(s.rowAt(int32(int16(lp >> 16))))
		return 0, true
	case 0x0207: // WM_MBUTTONDOWN: in a new tab
		s.m.PickInTab(s.rowAt(int32(int16(lp >> 16))))
		return 0, true
	}
	return 0, false
}

// historyIcon is the clock before each row.
func (s *suggest) historyIcon(size int) *dib {
	if s.icon != nil && s.icon.w == size {
		return s.icon
	}
	img, err := icons.Render("history", size, color.RGBA{0x60, 0x62, 0x68, 0xff})
	if err != nil {
		return nil
	}
	d, buf := newDIB(size, size)
	if d == nil {
		return nil
	}
	for i := 0; i < len(img.Pix); i += 4 { // premultiplied RGBA to BGRA
		buf[i], buf[i+1], buf[i+2], buf[i+3] = img.Pix[i+2], img.Pix[i+1], img.Pix[i], img.Pix[i+3]
	}
	procGdiFlush.Call()
	if s.icon != nil {
		s.icon.free()
	}
	s.icon = d
	return d
}

func (s *suggest) paint() {
	var ps win.PAINTSTRUCT
	hw := win.HWND(s.hwnd)
	hdcW, err := hw.BeginPaint(&ps)
	if err != nil {
		return
	}
	defer hw.EndPaint(&ps)
	hdc := uintptr(hdcW)
	rc, _ := hw.GetClientRect()
	w, h := rc.Right, rc.Bottom
	mem, _, _ := procCreateCompatibleDC.Call(hdc)
	bmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
	old, _, _ := procSelectObject.Call(mem, bmp)
	defer func() {
		procSelectObject.Call(mem, old)
		deleteObject(bmp)
		procDeleteDC.Call(mem)
	}()

	fillRect(mem, &win.RECT{Right: w, Bottom: h}, colorRef(0xff, 0xff, 0xff))
	if s.border {
		fillRect(mem, &win.RECT{Right: w, Bottom: 1}, colSugEdge)
		fillRect(mem, &win.RECT{Top: h - 1, Right: w, Bottom: h}, colSugEdge)
		fillRect(mem, &win.RECT{Right: 1, Bottom: h}, colSugEdge)
		fillRect(mem, &win.RECT{Left: w - 1, Right: w, Bottom: h}, colSugEdge)
	}
	procSelectObject.Call(mem, s.a.barFont)
	procSetBkMode.Call(mem, 1) // TRANSPARENT
	rh := int32(s.rowHeight())
	inset := int32(ui.DpiX(4))
	isz := max(16, ui.DpiX(16))
	icon := s.historyIcon(isz)
	const dtFlags = 0x20 | 0x04 | 0x8000 | 0x0800 // DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS|DT_NOPREFIX
	for i, v := range s.m.Items {
		top := int32(s.pad()) + int32(i)*rh
		row := win.RECT{Left: inset, Top: top, Right: w - inset, Bottom: top + rh}
		switch {
		case i == s.m.Sel:
			roundRect(mem, row.Left, row.Top, row.Right, row.Bottom, uintptr(ui.DpiX(8)), colSugSel)
		case i == s.hover:
			roundRect(mem, row.Left, row.Top, row.Right, row.Bottom, uintptr(ui.DpiX(8)), colSugHover)
		}
		x := row.Left + int32(ui.DpiX(10))
		if icon != nil {
			y := top + (rh-int32(isz))/2
			procAlphaBlend.Call(mem, uintptr(x), uintptr(y), uintptr(isz), uintptr(isz), icon.dc, 0, 0, uintptr(isz), uintptr(isz), uintptr(255<<16|1<<24))
		}
		x += int32(isz) + int32(ui.DpiX(10))
		text := win.RECT{Left: x, Top: row.Top, Right: row.Right - int32(ui.DpiX(10)), Bottom: row.Bottom}
		if v.Title != "" && v.Title != v.URL {
			// The title, at most 60% of the row, then the URL.
			var sz size
			if u := utf16(v.Title); len(u) > 0 {
				procGetTextExtentPoint32W.Call(mem, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&sz)))
			}
			tr := text
			tr.Right = min(text.Left+sz.cx, text.Left+(text.Right-text.Left)*3/5)
			procSetTextColor.Call(mem, uintptr(colText))
			drawText(mem, v.Title, &tr, dtFlags)
			text.Left = tr.Right + int32(ui.DpiX(6))
			procSetTextColor.Call(mem, uintptr(colDim))
			drawText(mem, "\u2013", &text, dtFlags)
			text.Left += int32(ui.DpiX(14))
		}
		if text.Right > text.Left {
			procSetTextColor.Call(mem, uintptr(colSugURL))
			drawText(mem, app.DisplayURL(v.URL), &text, dtFlags)
		}
	}
	procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), mem, 0, 0, srcCopy)
}

// addrKey handles a key of the address bar for the list. It returns true
// when the key was used.
func (s *suggest) addrKey(msg uint32, vk uintptr) bool {
	open := s.Visible()
	switch {
	case msg == wmSysKeyDown && (vk == uintptr(co.VK_DOWN) || vk == uintptr(co.VK_UP)),
		msg == wmKeyDown && vk == uintptr(co.VK_F4):
		s.m.Toggle()
		return true
	case msg != wmKeyDown:
		return false
	case vk == uintptr(co.VK_DOWN):
		if open {
			s.m.Move(1)
		} else {
			s.m.Open(true)
		}
		return true
	case vk == uintptr(co.VK_UP) && open:
		s.m.Move(-1)
		return true
	case vk == uintptr(co.VK_NEXT) && open:
		s.m.Select(len(s.m.Items) - 1)
		return true
	case vk == uintptr(co.VK_PRIOR) && open:
		s.m.Select(0)
		return true
	case vk == uintptr(co.VK_DELETE) && open && s.m.Sel >= 0 && keyDown(co.VK_SHIFT):
		s.m.Remove()
		return true
	}
	return false
}
