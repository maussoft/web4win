//go:build windows

package ui

import (
	"strconv"
	utf16s "unicode/utf16"
	"unsafe"

	"github.com/maussoft/web4win/internal/app"
	"github.com/rodrigocfd/windigo/co"
)

var (
	procToUnicodeEx      = user32.NewProc("ToUnicodeEx")
	procGetKeyboardState = user32.NewProc("GetKeyboardState")
	procGetKeyboardLyt   = user32.NewProc("GetKeyboardLayout")
)

// vkNames are the keys that do not type, by virtual key, as
// KeyboardEvent.key has them.
var vkNames = map[uintptr]string{
	0x08: "Backspace", 0x09: "Tab", 0x0D: "Enter", 0x10: "Shift", 0x11: "Control", 0x12: "Alt", 0x13: "Pause",
	0x14: "CapsLock", 0x1B: "Escape", 0x21: "PageUp", 0x22: "PageDown", 0x23: "End", 0x24: "Home",
	0x25: "ArrowLeft", 0x26: "ArrowUp", 0x27: "ArrowRight", 0x28: "ArrowDown", 0x2D: "Insert", 0x2E: "Delete",
	0x5B: "Meta", 0x5C: "Meta", 0x5D: "ContextMenu", 0x90: "NumLock", 0x91: "ScrollLock",
}

func init() {
	for i := range 24 {
		vkNames[uintptr(0x70+i)] = "F" + strconv.Itoa(i+1)
	}
}

// keyEvent makes the key of a WM_KEYDOWN or WM_KEYUP for the scripts.
func keyEvent(wp, lp uintptr) app.KeyEvent {
	k := app.KeyEvent{KeyCode: int(wp), Ctrl: keyDown(co.VK_CONTROL), Shift: keyDown(co.VK_SHIFT),
		Alt: keyDown(co.VK_MENU), Meta: keyDown(co.VK_LWIN) || keyDown(co.VK_RWIN), Repeat: lp&(1<<30) != 0}
	if name, ok := vkNames[wp]; ok {
		k.Key = name
		return k
	}
	// What the key types, without changing the state of dead keys (flag
	// 4, from Windows 10 1607).
	var state [256]byte
	procGetKeyboardState.Call(uintptr(unsafe.Pointer(&state[0])))
	if !k.Alt {
		// The character without Ctrl; with Alt it is AltGr.
		state[0x11], state[0xA2], state[0xA3] = 0, 0, 0
	}
	var buf [8]uint16
	layout, _, _ := procGetKeyboardLyt.Call(0)
	n, _, _ := procToUnicodeEx.Call(wp, (lp>>16)&0xFF, uintptr(unsafe.Pointer(&state[0])), uintptr(unsafe.Pointer(&buf[0])), 8, 4, layout)
	switch {
	case int32(n) > 0:
		k.Key = string(utf16s.Decode(buf[:n]))
	case int32(n) < 0:
		k.Key = "Dead"
	default:
		k.Key = "Unidentified"
	}
	return k
}
