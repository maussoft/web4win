//go:build windows

package ui

import (
	"image/color"
	"strings"
	"syscall"
	"unsafe"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/icons"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"
)

// The address bar shows the pages of the history that match what is typed
// in a list under it. The list is a popup window that never takes the
// focus: the keys stay with the address bar, which moves the selection.

const (
	maxMatches = 8  // rows while typing
	maxRecent  = 12 // rows of the most recent pages
)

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

// suggest is the list under the address bar.
type suggest struct {
	a       *App
	hwnd    uintptr
	items   []browser.Visit
	sel     int    // the selected row, -1 for the typed text
	hover   int    // the row under the mouse, -1 for none
	typed   string // the text the user typed, shown again when no row is selected
	text    string // the text of the address bar after the last change
	border  bool   // draw the edge; Windows 11 draws its own around rounded corners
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

func newSuggest(a *App) *suggest {
	s := &suggest{a: a, sel: -1, hover: -1}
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
		0, 0, 1, 1, uintptr(a.wnd.Hwnd()), 0, uintptr(mod), 0)
	// Rounded corners on Windows 11, like its menus.
	pref := int32(3)                                                                          // DWMWCP_ROUNDSMALL
	hr, _, _ := procDwmSetWindowAttribute.Call(s.hwnd, 33, uintptr(unsafe.Pointer(&pref)), 4) // DWMWA_WINDOW_CORNER_PREFERENCE
	s.border = hr != 0 || isWine()
	return s
}

func (s *suggest) visible() bool {
	if s == nil {
		return false
	}
	r, _, _ := procIsWindowVisible.Call(s.hwnd)
	return r != 0
}

func (s *suggest) rowHeight() int { return ui.DpiY(32) }
func (s *suggest) pad() int       { return ui.DpiY(4) }

// show shows items under the address bar, or hides the list when there
// are none.
func (s *suggest) show(items []browser.Visit) {
	s.items = items
	s.sel, s.hover = -1, -1
	if len(items) == 0 {
		s.hide()
		return
	}
	rc, _ := s.a.addr.Hwnd().GetWindowRect()
	h := len(items)*s.rowHeight() + 2*s.pad()
	procSetWindowPos.Call(s.hwnd, 0, uintptr(rc.Left), uintptr(rc.Bottom+int32(ui.DpiY(2))),
		uintptr(rc.Right-rc.Left), uintptr(h), 0x0010|0x0040) // SWP_NOACTIVATE | SWP_SHOWWINDOW
	win.HWND(s.hwnd).InvalidateRect(nil, false)
}

func (s *suggest) hide() {
	if s == nil {
		return
	}
	if s.hwnd != 0 && s.visible() {
		procShowWindow.Call(s.hwnd, 0) // SW_HIDE
	}
	s.items = nil
	s.sel, s.hover = -1, -1
}

// edited is called after a key or a paste in the address bar: what the user
// typed is matched against the history.
func (s *suggest) edited() {
	t := windowText(uintptr(s.a.addr.Hwnd()))
	if t == s.text {
		return
	}
	s.text, s.typed = t, t
	s.show(s.a.history.Match(t, maxMatches))
}

// openList shows the list without typing: the most recent pages (Alt+Down,
// F4, the arrow), or with typed the matches of what was typed when there
// are any (Down).
func (s *suggest) openList(typed bool) {
	a := s.a
	t := windowText(uintptr(a.addr.Hwnd()))
	s.text, s.typed = t, t
	var items []browser.Visit
	if typed && t != "" && t != a.cur.address {
		items = a.history.Match(t, maxMatches)
	}
	if len(items) == 0 {
		items = a.history.Recent(maxRecent)
	}
	s.show(items)
}

// move moves the selection by d rows and puts its URL in the address bar;
// above the first row is the typed text.
func (s *suggest) move(d int) {
	n := len(s.items)
	s.sel += d
	switch {
	case s.sel < -1:
		s.sel = n - 1
	case s.sel >= n:
		s.sel = -1
	}
	s.selected()
}

// selected shows the selected row in the address bar.
func (s *suggest) selected() {
	t := s.typed
	if s.sel >= 0 {
		t = s.items[s.sel].URL
	}
	s.setText(t)
	win.HWND(s.hwnd).InvalidateRect(nil, false)
}

func (s *suggest) setText(t string) {
	s.text = t
	s.a.addr.SetText(t)
	n := len(utf16(t))
	s.a.addr.SetSelection(n, n)
}

// cancel closes the list and shows what was typed again.
func (s *suggest) cancel() {
	if s.sel >= 0 {
		s.setText(s.typed)
	}
	s.hide()
}

// remove takes the selected row out of the history.
func (s *suggest) remove() {
	if s.sel < 0 || s.sel >= len(s.items) {
		return
	}
	a := s.a
	a.history.Remove(s.items[s.sel].URL)
	a.saveHistory()
	s.items = append(s.items[:s.sel:s.sel], s.items[s.sel+1:]...)
	sel := min(s.sel, len(s.items)-1)
	s.show(s.items)
	s.sel = sel
	s.selected()
}

// open opens row i.
func (s *suggest) open(i int) {
	if i < 0 || i >= len(s.items) {
		return
	}
	u := s.items[i].URL
	s.hide()
	s.a.openTyped(u)
}

func (s *suggest) rowAt(y int32) int {
	i := (int(y) - s.pad()) / s.rowHeight()
	if int(y) < s.pad() || i >= len(s.items) {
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
		s.open(s.rowAt(int32(int16(lp >> 16))))
		return 0, true
	case 0x0207: // WM_MBUTTONDOWN: in a new tab
		if i := s.rowAt(int32(int16(lp >> 16))); i >= 0 {
			u := s.items[i].URL
			s.cancel()
			s.a.newTab(u, len(s.a.tabs), true)
		}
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
	for i, v := range s.items {
		top := int32(s.pad()) + int32(i)*rh
		row := win.RECT{Left: inset, Top: top, Right: w - inset, Bottom: top + rh}
		switch {
		case i == s.sel:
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
			drawText(mem, displayURL(v.URL), &text, dtFlags)
		}
	}
	procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), mem, 0, 0, srcCopy)
}

// displayURL is a URL as the list shows it: without "https://" and
// without the slash of an empty path.
func displayURL(u string) string {
	u = strings.TrimPrefix(u, "https://")
	if n := len(u); n > 0 && u[n-1] == '/' {
		rest := u[:n-1]
		if !strings.Contains(rest, "/") {
			u = rest
		}
	}
	return u
}

// addrKey handles a key of the address bar for the list. It returns true
// when the key was used.
func (s *suggest) addrKey(msg uint32, vk uintptr) bool {
	open := s.visible()
	switch {
	case msg == wmSysKeyDown && (vk == uintptr(co.VK_DOWN) || vk == uintptr(co.VK_UP)),
		msg == wmKeyDown && vk == uintptr(co.VK_F4):
		if open {
			s.cancel()
		} else {
			s.openList(false)
		}
		return true
	case msg != wmKeyDown:
		return false
	case vk == uintptr(co.VK_DOWN):
		if open {
			s.move(1)
		} else {
			s.openList(true)
		}
		return true
	case vk == uintptr(co.VK_UP) && open:
		s.move(-1)
		return true
	case vk == uintptr(co.VK_NEXT) && open:
		s.sel = len(s.items) - 1
		s.selected()
		return true
	case vk == uintptr(co.VK_PRIOR) && open:
		s.sel = 0
		s.selected()
		return true
	case vk == uintptr(co.VK_DELETE) && open && s.sel >= 0 && keyDown(co.VK_SHIFT):
		s.remove()
		return true
	}
	return false
}
