package diag

import (
	"log/slog"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
	procGetClassNameW       = user32.NewProc("GetClassNameW")
	procGetWindowTextW      = user32.NewProc("GetWindowTextW")
	procGetDlgItem          = user32.NewProc("GetDlgItem")
	procGetMenu             = user32.NewProc("GetMenu")
	procGetMenuStringW      = user32.NewProc("GetMenuStringW")
	procGetCurrentThreadId  = kernel32.NewProc("GetCurrentThreadId")
)

const (
	whGetMessage  = 3
	whCallWndProc = 4
	whCBT         = 5

	hcbtDestroyWnd = 4
	hcbtActivate   = 5

	wmCommand = 0x0111
	pmRemove  = 1
)

// cwp is CWPSTRUCT, and posted the start of MSG.
type cwp struct {
	lParam, wParam uintptr
	message        uint32
	hwnd           uintptr
}

type posted struct {
	hwnd           uintptr
	message        uint32
	wParam, lParam uintptr
}

// uiHook logs the commands of the menus, the clicks on buttons and the
// message boxes of one thread of this program. It sees no other program, and
// it does not look at keys or at what is in a text box.
type uiHook struct {
	thread uintptr
	hooks  []uintptr
}

// A callback of syscall is never freed, so there is one of each.
var (
	onSent   = syscall.NewCallback(sent)
	onPosted = syscall.NewCallback(gotMessage)
	onCBT    = syscall.NewCallback(cbt)
)

// activeWindow is the last window that was logged.
var activeWindow atomic.Uintptr

func newUIHook() *uiHook {
	id, _, _ := procGetCurrentThreadId.Call()
	return &uiHook{thread: id}
}

func (u *uiHook) install() {
	for _, h := range []struct{ kind, fn uintptr }{{whCallWndProc, onSent}, {whGetMessage, onPosted}, {whCBT, onCBT}} {
		hook, _, err := procSetWindowsHookExW.Call(h.kind, h.fn, 0, u.thread)
		if hook == 0 {
			slog.Warn("no hook", "kind", h.kind, "err", err)
			continue
		}
		u.hooks = append(u.hooks, hook)
	}
}

func (u *uiHook) remove() {
	for _, h := range u.hooks {
		procUnhookWindowsHookEx.Call(h)
	}
	u.hooks = nil
}

func next(code, wParam, lParam uintptr) uintptr {
	r, _, _ := procCallNextHookEx.Call(0, code, wParam, lParam)
	return r
}

func sent(code, wParam uintptr, m *cwp) uintptr {
	if int32(code) >= 0 && m.message == wmCommand {
		command(m.hwnd, m.wParam, m.lParam)
	}
	return next(code, wParam, uintptr(unsafe.Pointer(m)))
}

func gotMessage(code, wParam uintptr, m *posted) uintptr {
	if int32(code) >= 0 && wParam == pmRemove && m.message == wmCommand {
		command(m.hwnd, m.wParam, m.lParam)
	}
	return next(code, wParam, uintptr(unsafe.Pointer(m)))
}

func command(hwnd, wParam, lParam uintptr) {
	id, code := wParam&0xffff, wParam>>16&0xffff
	if lParam != 0 { // from a control
		switch class := className(lParam); {
		case code != 0: // not a click
		case strings.EqualFold(class, "Button"):
			slog.Debug("button", "id", id, "text", windowText(lParam))
		case strings.EqualFold(class, "ToolbarWindow32"):
			slog.Debug("toolbar", "id", id)
		}
		return
	}
	text := ""
	if menu, _, _ := procGetMenu.Call(hwnd); menu != 0 {
		var buf [256]uint16
		procGetMenuStringW.Call(menu, id, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
		text, _, _ = strings.Cut(syscall.UTF16ToString(buf[:]), "\t")
	}
	slog.Debug("command", "id", id, "text", text, "key", code == 1)
}

func cbt(code, wParam, lParam uintptr) uintptr {
	switch int32(code) {
	case hcbtDestroyWnd:
		activeWindow.CompareAndSwap(wParam, 0)
	case hcbtActivate:
		if activeWindow.Swap(wParam) == wParam {
			break
		}
		class, title := className(wParam), windowText(wParam)
		const messageText = 0xffff // the text of a message box
		if text, _, _ := procGetDlgItem.Call(wParam, messageText); class == "#32770" && text != 0 {
			slog.Info("message", "title", title, "text", windowText(text))
		} else if class != "" {
			slog.Debug("window", "title", title, "class", class)
		}
	}
	return next(code, wParam, lParam)
}

func className(hwnd uintptr) string {
	var buf [128]uint16
	procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:])
}

func windowText(hwnd uintptr) string {
	var buf [1024]uint16
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:])
}
