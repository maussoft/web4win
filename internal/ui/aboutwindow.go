//go:build windows

package ui

// The About window, laid out like the one of the other 4win programs: the
// logo on the left; on the right the name, the version, a one-line
// description, the copyright, the licence and a link to the project. No
// buttons: Esc, Enter or the window's close button close it.

import (
	"fmt"
	"time"
	"unsafe"

	"github.com/maussoft/web4win/internal/update"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"
)

var (
	aboutUser32             = windows.NewLazySystemDLL("user32.dll")
	aboutGdi32              = windows.NewLazySystemDLL("gdi32.dll")
	aboutProcLoadImage      = aboutUser32.NewProc("LoadImageW")
	aboutProcDrawIconEx     = aboutUser32.NewProc("DrawIconEx")
	aboutProcDestroyIcon    = aboutUser32.NewProc("DestroyIcon")
	aboutProcGetObject      = aboutGdi32.NewProc("GetObjectW")
	aboutProcCreateFontIndi = aboutGdi32.NewProc("CreateFontIndirectW")
	aboutProcDeleteObject   = aboutGdi32.NewProc("DeleteObject")
	aboutProcSelectObject   = aboutGdi32.NewProc("SelectObject")
	aboutProcSetTextColor   = aboutGdi32.NewProc("SetTextColor")
	aboutProcSetBkMode      = aboutGdi32.NewProc("SetBkMode")
	aboutProcDrawText       = aboutUser32.NewProc("DrawTextW")
	aboutProcGetSysColor    = aboutUser32.NewProc("GetSysColor")
	aboutProcLoadCursor     = aboutUser32.NewProc("LoadCursorW")
	aboutProcSetCursor      = aboutUser32.NewProc("SetCursor")
)

// aboutLogFont is LOGFONTW.
type aboutLogFont struct {
	Height, Width, Escapement, Orientation, Weight int32
	Italic, Underline, StrikeOut, CharSet          byte
	OutPrecision, ClipPrecision, Quality, Pitch    byte
	FaceName                                       [32]uint16
}

// Link colours of the About window, as COLORREF (0x00bbggrr): the ones of
// Windows 11 for light and dark mode. aboutLinkSystem is the system colour
// for links, for high contrast.
const (
	aboutLinkLight  uint32 = 0x00C06700 // rgb(0, 103, 192)
	aboutLinkDark   uint32 = 0x00FFCD60 // rgb(96, 205, 255)
	aboutLinkSystem uint32 = 0xFFFFFFFF
)

// showAboutWindow shows the About window. modal makes a modal window in
// the colours of the program; iconID is the RT_GROUP_ICON of the logo and
// link the colour of the link.
func showAboutWindow(owner ui.Parent, modal func(opts *ui.VarOptsModal) *ui.Modal, version, description string, iconID int, link uint32) {
	wnd := modal(ui.OptsModal().Title("About " + appName).Size(ui.Dpi(460, 190)))
	x, w := 124, 320
	text := func(t string, y, h int) *ui.Static {
		return ui.NewStatic(wnd, ui.OptsStatic().Text(t).Position(ui.Dpi(x, y)).Size(ui.Dpi(w, h)).
			CtrlStyle(co.SS_LEFT|co.SS_NOPREFIX))
	}
	ver := "Version " + version
	if !update.IsRelease(version) {
		ver = "Development build (" + version + ")"
	}
	title := text(appName, 20, 34)
	text(ver, 58, 20)
	text(description, 86, 20)
	text(fmt.Sprintf("© %d Maussoft B.V. (author: Maurits van der Schee)", max(time.Now().Year(), 2026)), 114, 20)
	text("Released under the MIT License.", 136, 20)
	openLink := func() {
		verb, _ := windows.UTF16PtrFromString("open")
		url, _ := windows.UTF16PtrFromString(repoURL)
		windows.ShellExecute(windows.Handle(wnd.Hwnd()), verb, url, nil, nil, windows.SW_SHOWNORMAL)
	}

	closeWnd := func() { wnd.Hwnd().SendMessage(co.WM_CLOSE, 0, 0) }
	wnd.On().WmCommandAccelMenu(uint16(co.ID_OK), closeWnd)     // Enter
	wnd.On().WmCommandAccelMenu(uint16(co.ID_CANCEL), closeWnd) // Esc

	iconSize := ui.DpiX(72)
	hInst, _ := owner.Hwnd().HInstance()
	icon, _, _ := aboutProcLoadImage.Call(uintptr(hInst), uintptr(iconID), 1, // IMAGE_ICON
		uintptr(iconSize), uintptr(iconSize), 0)
	var titleFont, normalFont uintptr
	wnd.On().WmCreate(func(_ ui.WmCreate) int {
		// The title in the font of the other text, twice as big and bold.
		var lf aboutLogFont
		if f, _ := title.Hwnd().SendMessage(co.WM_GETFONT, 0, 0); f != 0 {
			normalFont = uintptr(f)
			aboutProcGetObject.Call(uintptr(f), unsafe.Sizeof(lf), uintptr(unsafe.Pointer(&lf)))
			lf.Height *= 2
			lf.Weight = 600
			titleFont, _, _ = aboutProcCreateFontIndi.Call(uintptr(unsafe.Pointer(&lf)))
			title.Hwnd().SendMessage(co.WM_SETFONT, win.WPARAM(titleFont), 1)
		}
		return 0
	})
	// The link is painted by the window itself, in the link colour, like
	// in the About window of the other programs.
	var linkRect win.RECT
	wnd.On().WmPaint(func() {
		var ps win.PAINTSTRUCT
		hdc, err := wnd.Hwnd().BeginPaint(&ps)
		if err != nil {
			return
		}
		defer wnd.Hwnd().EndPaint(&ps)
		if icon != 0 {
			aboutProcDrawIconEx.Call(uintptr(hdc), uintptr(ui.DpiX(26)), uintptr(ui.DpiY(24)), icon,
				uintptr(iconSize), uintptr(iconSize), 0, 0, 3) // DI_NORMAL
		}
		text, _ := windows.UTF16FromString(repoURL)
		old, _, _ := aboutProcSelectObject.Call(uintptr(hdc), normalFont)
		linkRect = win.RECT{Left: int32(ui.DpiX(x)), Top: int32(ui.DpiY(158))}
		aboutProcDrawText.Call(uintptr(hdc), uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)-1),
			uintptr(unsafe.Pointer(&linkRect)), 0x0400|0x0020|0x0800) // DT_CALCRECT|DT_SINGLELINE|DT_NOPREFIX
		color := uintptr(link)
		if link == aboutLinkSystem {
			color, _, _ = aboutProcGetSysColor.Call(26) // COLOR_HOTLIGHT
		}
		aboutProcSetTextColor.Call(uintptr(hdc), color)
		aboutProcSetBkMode.Call(uintptr(hdc), 1) // TRANSPARENT
		aboutProcDrawText.Call(uintptr(hdc), uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)-1),
			uintptr(unsafe.Pointer(&linkRect)), 0x0020|0x0800)
		aboutProcSelectObject.Call(uintptr(hdc), old)
	})
	inLink := func() bool {
		pt, err := win.GetCursorPos()
		if err != nil {
			return false
		}
		wnd.Hwnd().ScreenToClientPt(&pt)
		return pt.X >= linkRect.Left && pt.X < linkRect.Right && pt.Y >= linkRect.Top && pt.Y < linkRect.Bottom
	}
	wnd.On().WmSetCursor(func(p ui.WmSetCursor) bool {
		if p.Hwnd() != wnd.Hwnd() || p.Raw.LParam.LoWord() != 1 { // not the client area
			return wnd.Hwnd().DefWindowProc(co.WM_SETCURSOR, p.Raw.WParam, p.Raw.LParam) != 0
		}
		id := uintptr(32512) // IDC_ARROW
		if inLink() {
			id = 32649 // IDC_HAND
		}
		c, _, _ := aboutProcLoadCursor.Call(0, id)
		aboutProcSetCursor.Call(c)
		return true
	})
	wnd.On().WmLButtonUp(func(_ ui.WmMouse) {
		if inLink() {
			openLink()
		}
	})
	wnd.ShowModal()

	if icon != 0 {
		aboutProcDestroyIcon.Call(icon)
	}
	if titleFont != 0 {
		aboutProcDeleteObject.Call(titleFont)
	}
}
