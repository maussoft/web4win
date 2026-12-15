//go:build windows

// Package ui is the web4win window: a toolbar with the address bar, the
// page view that paints the display list of the engine with GDI, and a
// status bar.
package ui

import (
	"syscall"
	"unsafe"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"
)

// Win32 functions that windigo does not wrap, or not in the form needed.
var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	comctl32 = windows.NewLazySystemDLL("comctl32.dll")
	msimg32  = windows.NewLazySystemDLL("msimg32.dll")
	ntdll    = windows.NewLazySystemDLL("ntdll.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procGlobalAlloc   = kernel32.NewProc("GlobalAlloc")
	procGlobalLock    = kernel32.NewProc("GlobalLock")
	procGlobalUnlock  = kernel32.NewProc("GlobalUnlock")
	procGdiFlush      = gdi32.NewProc("GdiFlush")
	procRtlMoveMemory = kernel32.NewProc("RtlMoveMemory")

	procSystemParametersInfoW = user32.NewProc("SystemParametersInfoW")
	procFillRect              = user32.NewProc("FillRect")
	procSetCursor             = user32.NewProc("SetCursor")
	procGetDoubleClickTime    = user32.NewProc("GetDoubleClickTime")
	procLoadCursorW           = user32.NewProc("LoadCursorW")
	procGetSysColor           = user32.NewProc("GetSysColor")
	procCreateWindowExW       = user32.NewProc("CreateWindowExW")
	procSetWindowPos          = user32.NewProc("SetWindowPos")
	procBeginDeferWindowPos   = user32.NewProc("BeginDeferWindowPos")
	procDeferWindowPos        = user32.NewProc("DeferWindowPos")
	procEndDeferWindowPos     = user32.NewProc("EndDeferWindowPos")
	procDestroyWindow         = user32.NewProc("DestroyWindow")
	procSendMessageW          = user32.NewProc("SendMessageW")
	procGetWindowTextW        = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW  = user32.NewProc("GetWindowTextLengthW")
	procSetWindowTextW        = user32.NewProc("SetWindowTextW")
	procTrackPopupMenu        = user32.NewProc("TrackPopupMenu")
	procAppendMenuW           = user32.NewProc("AppendMenuW")
	procMessageBeep           = user32.NewProc("MessageBeep")
	procOpenClipboard         = user32.NewProc("OpenClipboard")
	procCloseClipboard        = user32.NewProc("CloseClipboard")
	procEmptyClipboard        = user32.NewProc("EmptyClipboard")
	procSetClipboardData      = user32.NewProc("SetClipboardData")
	procSetFocus              = user32.NewProc("SetFocus")
	procGetFocus              = user32.NewProc("GetFocus")
	procIsWindowVisible       = user32.NewProc("IsWindowVisible")
	procShowWindow            = user32.NewProc("ShowWindow")
	procGetKeyState           = user32.NewProc("GetKeyState")
	procTrackMouseEvent       = user32.NewProc("TrackMouseEvent")
	procMessageBoxW           = user32.NewProc("MessageBoxW")
	procMessageBoxIndirectW   = user32.NewProc("MessageBoxIndirectW")
	procShowScrollBar         = user32.NewProc("ShowScrollBar")
	procDrawTextW             = user32.NewProc("DrawTextW")

	procCreateFontIndirectW    = gdi32.NewProc("CreateFontIndirectW")
	procGetTextMetricsW        = gdi32.NewProc("GetTextMetricsW")
	procGetTextExtentPoint32W  = gdi32.NewProc("GetTextExtentPoint32W")
	procGetTextExtentExPointW  = gdi32.NewProc("GetTextExtentExPointW")
	procExtTextOutW            = gdi32.NewProc("ExtTextOutW")
	procSetGraphicsMode        = gdi32.NewProc("SetGraphicsMode")
	procSetWorldTransform      = gdi32.NewProc("SetWorldTransform")
	procModifyWorldTransform   = gdi32.NewProc("ModifyWorldTransform")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procCreateDIBSection       = gdi32.NewProc("CreateDIBSection")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procSetTextColor           = gdi32.NewProc("SetTextColor")
	procSetBkMode              = gdi32.NewProc("SetBkMode")
	procSetTextAlign           = gdi32.NewProc("SetTextAlign")
	procCreateSolidBrush       = gdi32.NewProc("CreateSolidBrush")
	procCreatePen              = gdi32.NewProc("CreatePen")
	procGetStockObject         = gdi32.NewProc("GetStockObject")
	procPolygon                = gdi32.NewProc("Polygon")
	procMoveToEx               = gdi32.NewProc("MoveToEx")
	procLineTo                 = gdi32.NewProc("LineTo")
	procEllipse                = gdi32.NewProc("Ellipse")
	procRoundRect              = gdi32.NewProc("RoundRect")
	procSaveDC                 = gdi32.NewProc("SaveDC")
	procRestoreDC              = gdi32.NewProc("RestoreDC")
	procIntersectClipRect      = gdi32.NewProc("IntersectClipRect")
	procGetClipBox             = gdi32.NewProc("GetClipBox")
	procCreatePolygonRgn       = gdi32.NewProc("CreatePolygonRgn")
	procCreatePolyPolygonRgn   = gdi32.NewProc("CreatePolyPolygonRgn")
	procExtSelectClipRgn       = gdi32.NewProc("ExtSelectClipRgn")
	procPolyPolygon            = gdi32.NewProc("PolyPolygon")
	procSetPolyFillMode        = gdi32.NewProc("SetPolyFillMode")
	procBeginPath              = gdi32.NewProc("BeginPath")
	procEndPath                = gdi32.NewProc("EndPath")
	procGetFontData            = gdi32.NewProc("GetFontData")
	procGetGlyphIndicesW       = gdi32.NewProc("GetGlyphIndicesW")
	procGetGlyphOutlineW       = gdi32.NewProc("GetGlyphOutlineW")
	procGetTextExtentPointI    = gdi32.NewProc("GetTextExtentPointI")
	procAbortPath              = gdi32.NewProc("AbortPath")
	procGetPath                = gdi32.NewProc("GetPath")
	procGetOutlineTextMetricsW = gdi32.NewProc("GetOutlineTextMetricsW")
	procStrokePath             = gdi32.NewProc("StrokePath")
	procSelectClipPath         = gdi32.NewProc("SelectClipPath")
	procSetBrushOrgEx          = gdi32.NewProc("SetBrushOrgEx")
	procEnumFontFamiliesExW    = gdi32.NewProc("EnumFontFamiliesExW")
	procGetDeviceCaps          = gdi32.NewProc("GetDeviceCaps")

	procAlphaBlend = msimg32.NewProc("AlphaBlend")

	procShellExecuteW = shell32.NewProc("ShellExecuteW")

	procSetWindowSubclass = comctl32.NewProc("SetWindowSubclass")
	procDefSubclassProc   = comctl32.NewProc("DefSubclassProc")

	procWineGetVersion = ntdll.NewProc("wine_get_version")
)

func isWine() bool { return procWineGetVersion.Find() == nil }

// logFont is LOGFONTW.
type logFont struct {
	Height, Width, Escapement, Orientation, Weight int32
	Italic, Underline, StrikeOut, CharSet          byte
	OutPrecision, ClipPrecision, Quality, Pitch    byte
	FaceName                                       [32]uint16
}

func (lf *logFont) setFace(name string) {
	lf.FaceName = [32]uint16{}
	u, _ := syscall.UTF16FromString(name)
	copy(lf.FaceName[:31], u)
}

// textMetric is TEXTMETRICW.
type textMetric struct {
	Height, Ascent, Descent, InternalLeading, ExternalLeading int32
	AveCharWidth, MaxCharWidth, Weight, Overhang              int32
	DigitizedAspectX, DigitizedAspectY                        int32
	FirstChar, LastChar, DefaultChar, BreakChar               uint16
	Italic, Underlined, StruckOut, PitchAndFamily, CharSet    byte
}

type size struct{ cx, cy int32 }

type point struct{ x, y int32 }

const (
	wmMouseWheel       = 0x020A
	wmMouseHWheel      = 0x020E
	wmMouseLeave       = 0x02A3
	wmApp              = 0x8000
	wmCommand          = 0x0111
	wmKeyDown          = 0x0100
	wmKeyUp            = 0x0101
	wmChar             = 0x0102
	wmSysKeyDown       = 0x0104
	wmSetFont          = 0x0030
	wmGetDlgCode       = 0x0087
	enChange           = 0x0300
	srcCopy            = 0x00CC0020
	cfUnicodeText      = 13
	gmemMoveable       = 0x0002
	idcArrow           = 32512
	idcIbeam           = 32513
	idcIBeam           = 32513
	idcWait            = 32514
	idcHand            = 32649
	idcAppStarting     = 32650
	spiGetWheelLines   = 0x0068
	spiNonClientMetric = 0x0029
)

func utf16Ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func colorRef(r, g, b uint8) uint32 { return uint32(r) | uint32(g)<<8 | uint32(b)<<16 }

// brushes caches solid brushes by colour.
var brushes = map[uint32]uintptr{}

func solidBrush(c uint32) uintptr {
	b, ok := brushes[c]
	if !ok {
		if len(brushes) > 512 {
			for k, v := range brushes {
				procDeleteObject.Call(v)
				delete(brushes, k)
			}
		}
		b, _, _ = procCreateSolidBrush.Call(uintptr(c))
		brushes[c] = b
	}
	return b
}

func fillRect(hdc uintptr, rc *win.RECT, color uint32) {
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(rc)), solidBrush(color))
}

func loadCursor(id uintptr) uintptr {
	h, _, _ := procLoadCursorW.Call(0, id)
	return h
}

func setCursor(id uintptr) { procSetCursor.Call(loadCursor(id)) }

func keyDown(vk co.VK) bool {
	r, _, _ := procGetKeyState.Call(uintptr(vk))
	return int16(r) < 0
}

func beep() { procMessageBeep.Call(0xFFFFFFFF) }

func windowText(h uintptr) string {
	n, _, _ := procGetWindowTextLengthW.Call(h)
	buf := make([]uint16, n+1)
	procGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return syscall.UTF16ToString(buf)
}

func setWindowText(h uintptr, s string) {
	procSetWindowTextW.Call(h, uintptr(unsafe.Pointer(utf16Ptr(s))))
}

func sendMessage(h uintptr, msg uint32, w, l uintptr) uintptr {
	r, _, _ := procSendMessageW.Call(h, uintptr(msg), w, l)
	return r
}

// shellOpen opens a file or URL with its default application.
func shellOpen(owner uintptr, target string) bool {
	r, _, _ := procShellExecuteW.Call(owner, uintptr(unsafe.Pointer(utf16Ptr("open"))),
		uintptr(unsafe.Pointer(utf16Ptr(target))), 0, 0, 1) // SW_SHOWNORMAL
	return r > 32
}

// shellRun starts a program with arguments.
func shellRun(owner uintptr, exe, args string) bool {
	r, _, _ := procShellExecuteW.Call(owner, uintptr(unsafe.Pointer(utf16Ptr("open"))),
		uintptr(unsafe.Pointer(utf16Ptr(exe))), uintptr(unsafe.Pointer(utf16Ptr(args))), 0, 1)
	return r > 32
}

// messageBox shows a message box and returns the button pressed.
func messageBox(owner uintptr, text, title string, flags uint32) int {
	r, _, _ := procMessageBoxW.Call(owner, uintptr(unsafe.Pointer(utf16Ptr(text))), uintptr(unsafe.Pointer(utf16Ptr(title))), uintptr(flags))
	return int(r)
}

// msgBoxParams is MSGBOXPARAMSW.
type msgBoxParams struct {
	size           uint32
	owner          uintptr
	instance       uintptr
	text, caption  *uint16
	style          uint32
	icon           uintptr
	contextHelpID  uintptr
	msgBoxCallback uintptr
	languageID     uint32
}

// iconMessageBox shows a message box with the icon resource icon of the
// exe, such as the web4win logo, instead of a system icon.
func iconMessageBox(owner uintptr, text, title string, icon uint16) {
	var mod windows.Handle
	windows.GetModuleHandleEx(0, nil, &mod)
	p := msgBoxParams{
		owner: owner, instance: uintptr(mod),
		text: utf16Ptr(text), caption: utf16Ptr(title),
		style: 0x80,          // MB_USERICON
		icon:  uintptr(icon), // MAKEINTRESOURCE
	}
	p.size = uint32(unsafe.Sizeof(p))
	procMessageBoxIndirectW.Call(uintptr(unsafe.Pointer(&p)))
}

// copyText puts text on the clipboard.
func copyText(owner uintptr, s string) {
	u, _ := syscall.UTF16FromString(s)
	if r, _, _ := procOpenClipboard.Call(owner); r == 0 {
		return
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()
	h, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(len(u)*2))
	if h == 0 {
		return
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return
	}
	procRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)*2))
	procGlobalUnlock.Call(h)
	procSetClipboardData.Call(cfUnicodeText, h)
}

func appendMenu(h win.HMENU, flags uintptr, id uintptr, text string) {
	var p *uint16
	if text != "" {
		p = utf16Ptr(text)
	}
	procAppendMenuW.Call(uintptr(h), flags, id, uintptr(unsafe.Pointer(p)))
}

// nonClientMetrics is NONCLIENTMETRICSW.
type nonClientMetrics struct {
	size                                   uint32
	borderWidth, scrollWidth, scrollHeight int32
	captionWidth, captionHeight            int32
	captionFont                            logFont
	smCaptionWidth, smCaptionHeight        int32
	smCaptionFont                          logFont
	menuWidth, menuHeight                  int32
	menuFont, statusFont, messageFont      logFont
	paddedBorderWidth                      int32
}

// messageFont returns the font of message boxes, which dialogs use.
func messageFont() logFont {
	var ncm nonClientMetrics
	ncm.size = uint32(unsafe.Sizeof(ncm))
	procSystemParametersInfoW.Call(spiNonClientMetric, uintptr(ncm.size), uintptr(unsafe.Pointer(&ncm)), 0)
	return ncm.messageFont
}

func createFont(lf *logFont) uintptr {
	h, _, _ := procCreateFontIndirectW.Call(uintptr(unsafe.Pointer(lf)))
	return h
}

func deleteObject(h uintptr) {
	if h != 0 {
		procDeleteObject.Call(h)
	}
}

func wheelLines() int {
	n := uint32(3)
	procSystemParametersInfoW.Call(spiGetWheelLines, 0, uintptr(unsafe.Pointer(&n)), 0)
	if n == 0xFFFFFFFF {
		return 20
	}
	return int(n)
}
