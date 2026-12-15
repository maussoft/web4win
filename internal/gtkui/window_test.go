//go:build linux

package gtkui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jwijenbergh/puregotk/v4/glib"
	"github.com/jwijenbergh/puregotk/v4/gtk"
	"github.com/maussoft/web4win/internal/app"
)

// TestWindow uses a window on a display of its own.
func TestWindow(t *testing.T) {
	xvfb, err := exec.LookPath("Xvfb")
	if err != nil {
		t.Skip("needs Xvfb")
	}
	number, in, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	server := exec.Command(xvfb, "-displayfd", "3", "-screen", "0", "1280x1024x24")
	server.ExtraFiles = []*os.File{in}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer server.Wait()
	defer server.Process.Kill()
	in.Close()
	var display int
	if _, err := fmt.Fscan(number, &display); err != nil {
		t.Fatal("Xvfb: ", err)
	}
	t.Setenv("DISPLAY", fmt.Sprint(":", display))
	t.Setenv("GDK_BACKEND", "x11")
	t.Setenv("GSK_RENDERER", "cairo")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	// GTK stays on one thread, which has to outlive it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(rw, `<!doctype html><title>%s</title><body style="margin:0;background:#0f0"><a href="/two" style="display:block;height:100px">next</a><div style="height:5000px"></div>`, r.URL.Path)
	}))
	defer srv.Close()

	w, err := open("test")
	if err != nil {
		t.Fatal(err)
	}
	for _, keys := range []map[string]app.Command{commands, pageCommands} {
		for k := range keys {
			if gtk.ShortcutTriggerParseString(k) == nil {
				t.Errorf("GTK does not know the key %s", k)
			}
		}
	}
	for k := range scrollKeys {
		if gtk.ShortcutTriggerParseString(k) == nil {
			t.Errorf("GTK does not know the key %s", k)
		}
	}
	until := func(what string, done func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !done() || w.drawing; {
			if time.Now().After(end) {
				t.Fatalf("timeout: %s", what)
			}
			if !glib.MainContextDefault().Iteration(false) {
				time.Sleep(time.Millisecond)
			}
		}
	}
	title := func(s string) func() bool {
		return func() bool { return !w.loading && w.view.Page() != nil && w.b.Current().Title() == s }
	}

	v := w.view
	w.b.NewTab(srv.URL+"/one", 0, true)
	w.win.Present()
	until("the first page", title("/one"))
	if v.W < 900 || v.H < 600 {
		t.Errorf("the page is %v x %v", v.W, v.H)
	}

	// The scroll bar moves the page and the page the scroll bar.
	v.scroll.SetValue(700)
	if v.SY != 700 {
		t.Errorf("the scroll bar scrolls to %v", v.SY)
	}
	v.scrollBy(v.KeyDelta(app.KeyEnd, v.lineStep()))
	until("drawing", func() bool { return true })
	if end := v.Page().H - v.H; v.SY != end || v.scroll.GetValue() != end {
		t.Errorf("the end is %v, the page is at %v and the scroll bar at %v", end, v.SY, v.scroll.GetValue())
	}
	v.wheel(0, -1, true, false, false)
	if want := v.Page().H - v.H - 3*v.lineStep(); v.SY != want {
		t.Errorf("the wheel scrolls to %v, want %v", v.SY, want)
	}
	v.ScrollTo(0)

	// A touchpad zooms in small steps.
	for range 4 {
		v.wheel(0, -10, false, true, false)
	}
	if w.status != "Zoom 110%" {
		t.Errorf("zooming says %q", w.status)
	}
	w.b.Run(app.CmdZoomReset)

	v.mouseMove(10, 10)
	if !v.hand || !strings.HasSuffix(w.status, "/two") {
		t.Errorf("over a link: hand %v, status %q", v.hand, w.status)
	}
	// Dragging selects, and does not follow the link.
	v.mouseDown(1, 1)
	v.mouseMove(300, 60)
	v.mouseUp(300, 60, false, false)
	until("drawing", func() bool { return true })
	if got := strings.TrimSpace(v.SelectedText()); got != "next" || w.loading {
		t.Errorf("selected %q, loading %v", got, w.loading)
	}
	if in, out := v.pix[4*(int(v.W)*20+200):][:3], v.pix[4*(int(v.W)*300+200):][:3]; in[1] == 255 || out[0] != 0 || out[1] != 255 || out[2] != 0 {
		t.Errorf("the selection has the color %v, the page %v", in, out)
	}
	v.mouseDown(10, 10)
	v.mouseUp(10, 10, false, false)
	until("the link", title("/two"))
	w.b.Run(app.CmdBack)
	until("going back", title("/one"))

	w.b.Run(app.CmdCloseTab)
	if !w.quit {
		t.Error("closing the last tab does not close the window")
	}
	w.b.Shutdown()
	w.win.Destroy()
}
