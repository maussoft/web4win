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

	"github.com/jwijenbergh/puregotk/v4/gdk"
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
		if r.URL.Path == "/keys" {
			fmt.Fprint(rw, `<!doctype html><title>keys</title><input name="q" autofocus><script>
addEventListener('focusin', (e) => { document.title = 'focus ' + e.target.name; });
addEventListener('keydown', (e) => { document.title = 'key ' + e.key + ' in ' + (e.target.name || e.target.nodeName); e.preventDefault(); });
</script>`)
			return
		}
		if r.URL.Path == "/form" {
			fmt.Fprint(rw, `<!doctype html><title>/form</title><form action="/sent"><input name="q" autofocus><textarea name="t">a</textarea></form>`)
			return
		}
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
	if v.cursor != "pointer" || !strings.HasSuffix(w.status, "/two") {
		t.Errorf("over a link: cursor %q, status %q", v.cursor, w.status)
	}
	// Dragging selects the text along the lines, not a rectangle, and
	// does not follow the link.
	v.mouseDown(1, 1, 1)
	v.mouseMove(300, 60)
	v.mouseUp(300, 60, false, false)
	until("drawing", func() bool { return true })
	if got := strings.TrimSpace(v.SelectedText()); got != "next" || w.loading {
		t.Errorf("selected %q, loading %v", got, w.loading)
	}
	rs := v.SelectionRects()
	if len(rs) != 1 {
		t.Fatalf("the selection covers %v", rs)
	}
	r := rs[0]
	px := func(x, y float64) []uint8 { return v.pix[4*(int(v.W)*int(y)+int(x)):][:3] }
	if in, out := px(r.X+r.W/2, r.Y+r.H-1), px(r.X+r.W+40, r.Y+r.H/2); in[1] == 255 || out[0] != 0 || out[1] != 255 || out[2] != 0 {
		t.Errorf("the selection has the color %v, the page beside it %v", in, out)
	}
	// A double click selects the word, and does not follow the link.
	v.mouseDown(10, 10, 1)
	v.mouseUp(10, 10, false, false)
	until("the link", title("/two"))
	w.b.Run(app.CmdBack)
	until("going back", title("/one"))
	v.mouseDown(10, 10, 2)
	v.mouseUp(10, 10, false, false)
	if got := v.SelectedText(); got != "next" {
		t.Errorf("a double click selected %q", got)
	}
	v.mouseDown(10, 10, 3)
	v.mouseUp(10, 10, false, false)
	if got := v.SelectedText(); got != "next" {
		t.Errorf("a triple click selected %q", got)
	}
	v.mouseDown(10, 10, 1)
	v.mouseUp(10, 10, false, false)
	until("the link", title("/two"))
	w.b.Run(app.CmdBack)
	until("going back", title("/one"))

	// Typing shows the list, as the page that is set does not.
	if w.addr.Text() != srv.URL+"/one" || w.list.Visible() {
		t.Errorf("the address is %q, the list is open: %v", w.addr.Text(), w.list.Visible())
	}
	w.b.Run(app.CmdAddress)
	if !w.addr.Focused() {
		t.Error("the address bar has no focus")
	}
	w.addr.entry.SetText("two")
	until("the list", w.list.Visible)
	if n := len(w.b.Sug.Items); n != 1 || w.list.rows.GetRowAtIndex(0) == nil || w.list.rows.GetRowAtIndex(1) != nil {
		t.Errorf("%d pages match", n)
	}
	w.addr.key(gdk.KEY_Down, false, false)
	if w.addr.Text() != srv.URL+"/two" {
		t.Errorf("the first row gives %q", w.addr.Text())
	}
	w.b.Run(app.CmdStop)
	if w.addr.Text() != "two" || w.list.Visible() {
		t.Errorf("after Escape: %q, the list is open: %v", w.addr.Text(), w.list.Visible())
	}
	w.b.Run(app.CmdStop)
	if w.addr.Text() != srv.URL+"/one" {
		t.Errorf("after Escape again: %q", w.addr.Text())
	}

	// Text fields are GTK fields over the page.
	w.b.OpenTyped(srv.URL + "/form")
	until("the form", title("/form"))
	if n := len(v.fields.all); n != 2 {
		t.Fatalf("%d fields", n)
	}
	var q, area *field
	for _, f := range v.fields.all {
		if f.entry != nil {
			q = f
		} else {
			area = f
		}
	}
	until("the fields", func() bool { return q.widget.GetMapped() })
	focused := v.FocusFirstField()
	if f := w.win.GetFocus(); !focused || f == nil || !f.IsAncestor(q.widget) {
		t.Error("the autofocus field gets no focus")
	}
	if r := v.fields.place(q); r.Width < 100 || r.Height < 10 {
		t.Errorf("the field is at %v", r)
	}
	q.entry.SetText("typed")
	area.text.GetBuffer().SetText("b\nc", -1)
	v.FlushEdits()
	if doc := v.Page().Doc; doc.InputValue(q.node) != "typed" || doc.InputValue(area.node) != "b\nc" {
		t.Errorf("the document has %q and %q", doc.InputValue(q.node), doc.InputValue(area.node))
	}
	v.fields.onEnter(*q.entry) // as Enter does
	until("sending the form", title("/sent"))
	if !strings.Contains(w.addr.Text(), "q=typed&t=b%0D%0Ac") || len(v.fields.all) != 0 {
		t.Errorf("sent %q, %d fields are left", w.addr.Text(), len(v.fields.all))
	}

	// The scripts hear of the focus and the keys.
	w.b.OpenTyped(srv.URL + "/keys")
	until("the keys page", title("keys"))
	until("the field", func() bool { return len(v.fields.all) == 1 })
	for _, f := range v.fields.all {
		until("the field", f.widget.GetMapped)
	}
	// The field has the focus before the scripts run.
	v.Focus()
	v.FocusFirstField()
	until("the focus", title("focus q"))
	if !v.onKeyDown(gtk.EventControllerKey{}, uint32(gdk.KEY_x), 0, 0) {
		t.Error("a cancelled key is not")
	}
	until("the key", title("key x in q"))

	// More menus than there can be functions that GTK calls.
	items := w.b.MainMenu()
	closed := 0
	for range 2100 {
		w.popup(items, &v.area.Widget, gdk.Rectangle{}, gtk.AlignStartValue, func(int) { closed++ })
	}
	until("the menu", func() bool { return w.menu.pop.GetMapped() })
	w.menu.pop.ActivateActionVariant("menu.i1", nil)
	chosen := -1
	w.menu.done = func(i int) { chosen = i }
	w.menu.pop.Popdown()
	until("the choice", func() bool { return w.menu == nil })
	if closed != 2099 || chosen != 1 {
		t.Errorf("%d menus closed, chosen is %d", closed, chosen)
	}

	for range 30 {
		w.b.Run(app.CmdNewTab)
	}
	a := w.strip.scroll.GetHadjustment()
	until("the last tab", func() bool { return !w.strip.reveals && a.GetValue() > 0 })
	if n := len(w.strip.tabs); n != 31 || !w.strip.tabs[30].active || w.strip.tabs[0].active {
		t.Errorf("%d tabs, or not the last one is active", n)
	}
	w.b.Run(app.CmdTab1)
	until("the first tab", func() bool { return a.GetValue() < float64(tabMin) })
	w.b.TabMenu(w.b.Current())
	w.b.Run(app.CmdTabCloseOthers)
	if len(w.strip.tabs) != 1 {
		t.Errorf("%d tabs are left", len(w.strip.tabs))
	}

	w.b.Run(app.CmdCloseTab)
	if !w.quit {
		t.Error("closing the last tab does not close the window")
	}
	w.destroy()
}
