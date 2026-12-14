//go:build linux

package sdlui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/maussoft/web4win/internal/app"
)

func TestChords(t *testing.T) {
	for _, tc := range []struct {
		key  sdl.Keycode
		mod  sdl.Keymod
		want app.Command // 0 for none
	}{
		{sdl.K_T, sdl.KMOD_LCTRL, app.CmdNewTab},
		{sdl.K_T, sdl.KMOD_RCTRL | sdl.KMOD_LSHIFT | sdl.KMOD_NUM, app.CmdReopenTab},
		{sdl.K_T, sdl.KMOD_CAPS, 0},
		{sdl.K_LEFT, sdl.KMOD_LALT, app.CmdBack},
		{sdl.K_LEFT, 0, 0},
		{sdl.K_3, sdl.KMOD_LCTRL, app.CmdTab1 + 2},
		{sdl.K_9, sdl.KMOD_LCTRL, app.CmdLastTab},
	} {
		if got := commands[chordOf(tc.key, tc.mod)]; got != tc.want {
			t.Errorf("key %x with %x runs %x, want %x", tc.key, tc.mod, got, tc.want)
		}
	}
}

// event makes an SDL event of one of its kinds.
func event[T any](e T) *sdl.Event {
	var out sdl.Event
	*(*T)(unsafe.Pointer(&out)) = e
	return &out
}

// TestWindow uses a window without a screen.
func TestWindow(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("SDL_VIDEODRIVER", "offscreen")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(rw, `<!doctype html><title>%s</title><body style="margin:0;background:#0f0"><a href="/two" style="display:block;height:100px">next</a><div style="height:5000px"></div>`, r.URL.Path)
	}))
	defer srv.Close()

	w, err := open("test")
	if err != nil {
		t.Fatal(err)
	}
	defer w.win.Destroy()
	if left, _ := os.ReadDir(temp); len(left) > 0 || os.Getenv("TMPDIR") != temp {
		t.Errorf("loading SDL leaves %v, TMPDIR %s", left, os.Getenv("TMPDIR"))
	}
	// until runs the window as loop does.
	until := func(what string, done func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !done(); {
			if time.Now().After(end) {
				t.Fatalf("timeout: %s", what)
			}
			var e sdl.Event
			if sdl.WaitEventTimeout(&e, 50) {
				w.handle(&e)
			}
			w.runPosted()
			w.update()
		}
	}
	title := func(s string) func() bool {
		return func() bool { return !w.loading && w.b.Current().Title() == s }
	}
	mouse := func(kind sdl.EventType, x, y float32) {
		if kind == sdl.EVENT_MOUSE_MOTION {
			w.handle(event(sdl.MouseMotionEvent{Type: kind, X: x, Y: y}))
		} else {
			w.handle(event(sdl.MouseButtonEvent{Type: kind, Button: uint8(sdl.BUTTON_LEFT), X: x, Y: y}))
		}
	}
	key := func(k sdl.Keycode, mod sdl.Keymod) {
		w.handle(event(sdl.KeyboardEvent{Type: sdl.EVENT_KEY_DOWN, Key: k, Mod: mod, Down: true}))
	}

	w.b.NewTab(srv.URL+"/one", 0, true)
	until("the first page", title("/one"))
	if err := w.compose(); err != nil {
		t.Fatal(err)
	}
	shot, err := w.r.ReadPixels(nil)
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _, err := shot.ReadPixel(300, 300); err != nil || r != 0 || g != 255 || b != 0 {
		t.Errorf("the page has the color %d, %d, %d, %v", r, g, b, err)
	}
	shot.Destroy()

	key(sdl.K_PAGEDOWN, 0)
	if want := w.view.H - w.view.lineStep(); w.view.SY != want {
		t.Errorf("page down scrolls to %v, want %v", w.view.SY, want)
	}
	// The thumb of the scroll bar, to the end.
	y, _, ok := w.view.thumbRect()
	if !ok {
		t.Fatal("no scroll bar")
	}
	x := float32(w.view.W + 2)
	mouse(sdl.EVENT_MOUSE_BUTTON_DOWN, x, float32(y+3))
	mouse(sdl.EVENT_MOUSE_MOTION, x, 5000)
	mouse(sdl.EVENT_MOUSE_BUTTON_UP, x, 5000)
	if end := w.view.Page().H - w.view.H; w.view.SY != end {
		t.Errorf("the thumb scrolls to %v of %v", w.view.SY, end)
	}
	key(sdl.K_HOME, 0)

	mouse(sdl.EVENT_MOUSE_MOTION, 10, 10)
	if !w.view.hand || !strings.HasSuffix(w.status, "/two") {
		t.Errorf("over a link: hand %v, status %q", w.view.hand, w.status)
	}
	// Dragging selects, and does not follow the link.
	mouse(sdl.EVENT_MOUSE_BUTTON_DOWN, 1, 1)
	mouse(sdl.EVENT_MOUSE_MOTION, 300, 60)
	mouse(sdl.EVENT_MOUSE_BUTTON_UP, 300, 60)
	if got := strings.TrimSpace(w.view.SelectedText()); got != "next" || w.loading {
		t.Errorf("selected %q, loading %v", got, w.loading)
	}
	mouse(sdl.EVENT_MOUSE_BUTTON_DOWN, 10, 10)
	mouse(sdl.EVENT_MOUSE_BUTTON_UP, 10, 10)
	until("the link", title("/two"))
	key(sdl.K_LEFT, sdl.KMOD_LALT)
	until("going back", title("/one"))

	key(sdl.K_W, sdl.KMOD_LCTRL)
	if !w.quit {
		t.Error("closing the last tab does not close the window")
	}
}
