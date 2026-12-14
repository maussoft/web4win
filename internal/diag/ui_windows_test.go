package diag

import (
	"log/slog"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// TestUIHook shows a message box and presses its button.
func TestUIHook(t *testing.T) {
	root := cacheDir(t)
	setLevel(t, "", "debug")
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := begin(t, root)

	title, _ := syscall.UTF16PtrFromString("diag test")
	text, _ := syscall.UTF16PtrFromString("Could not do it")
	findWindow, post := user32.NewProc("FindWindowW"), user32.NewProc("PostMessageW")
	go func() {
		for range 500 {
			if h, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(title))); h != 0 {
				time.Sleep(100 * time.Millisecond)
				if b, _, _ := procGetDlgItem.Call(h, 2); b != 0 { // the only button of MB_OK
					post.Call(b, 0x00F5, 0, 0) // BM_CLICK
				} else {
					post.Call(h, 0x0010, 0, 0) // WM_CLOSE
				}
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0)
	command(0, 7, 0)
	slog.Info("end")
	l := read(t, s.log.path)
	if strings.Contains(l, "no hook") || !strings.Contains(l, `"text":"Could not do it"`) || !strings.Contains(l, `"msg":"command"`) {
		t.Errorf("log: %s", l)
	}
	t.Log(l)
}
