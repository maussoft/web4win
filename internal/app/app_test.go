package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/raster"
)

// fakeWindow is a window without a screen. Posted work waits in queue,
// which the test runs as the UI thread.
type fakeWindow struct {
	queue                    chan func()
	fonts                    raster.Fonts
	title, status, copied    string
	back, forward, isLoading bool
	closed, menus            int
	opened, external         []string
	pick                     int
	dialogs                  []string
	answer                   string // of PageDialog, "" cancels
}

func (w *fakeWindow) Post(f func())              { w.queue <- f }
func (w *fakeWindow) RenderSoon()                {}
func (w *fakeWindow) Fonts() engine.FontSource   { return &w.fonts }
func (w *fakeWindow) Scale() float64             { return 1 }
func (w *fakeWindow) SetTitle(s string)          { w.title = s }
func (w *fakeWindow) SetStatus(s string)         { w.status = s }
func (w *fakeWindow) SetDownloadStatus(s string) {}
func (w *fakeWindow) SetButtons(back, forward, loading bool) {
	w.back, w.forward, w.isLoading = back, forward, loading
}
func (w *fakeWindow) TabsChanged()                                 {}
func (w *fakeWindow) ShowMenu()                                    { w.menus++ }
func (w *fakeWindow) ChooseOption(*engine.Control, []MenuItem) int { return w.pick }
func (w *fakeWindow) ShowError(string)                             {}
func (w *fakeWindow) Confirm(string, string) bool                  { return false }
func (w *fakeWindow) PageDialog(title, text string, cancel, input bool, value string) (string, bool) {
	w.dialogs = append(w.dialogs, title+": "+text)
	return w.answer, w.answer != "" || !cancel
}
func (w *fakeWindow) About()                     {}
func (w *fakeWindow) CheckForUpdates()           {}
func (w *fakeWindow) CopyText(s string)          { w.copied = s }
func (w *fakeWindow) OpenExternal(s string) bool { w.external = append(w.external, s); return true }
func (w *fakeWindow) OpenWindow(u string)        { w.opened = append(w.opened, u) }
func (w *fakeWindow) Close()                     { w.closed++ }

type fakeView struct {
	Viewport
	focused bool
}

func (v *fakeView) SetPage(p *engine.Page, keep bool) { v.Show(p, keep) }
func (v *fakeView) ScrollTo(y float64)                { v.SY = y; v.Clamp() }
func (v *fakeView) FlushEdits()                       {}
func (v *fakeView) ClearEdits()                       {}
func (v *fakeView) Focus()                            { v.focused = true }
func (v *fakeView) FocusFirstField() bool             { return false }
func (v *fakeView) SelectAll()                        { v.SelectPage() }

type fakeAddress struct {
	text    string
	focused bool
}

func (a *fakeAddress) Text() string     { return a.text }
func (a *fakeAddress) SetText(s string) { a.text = s }
func (a *fakeAddress) SelectAll()       {}
func (a *fakeAddress) CaretToEnd()      {}
func (a *fakeAddress) Focus()           { a.focused = true }
func (a *fakeAddress) Focused() bool    { return a.focused }

type fakeList struct{ visible bool }

func (l *fakeList) Show()         { l.visible = true }
func (l *fakeList) Hide()         { l.visible = false }
func (l *fakeList) Visible() bool { return l.visible }
func (l *fakeList) Redraw()       {}

type fixture struct {
	*Browser
	t    *testing.T
	w    *fakeWindow
	v    *fakeView
	a    *fakeAddress
	base string
}

// wait runs the posted work until done.
func (f *fixture) wait(what string, done func() bool) {
	f.t.Helper()
	limit := time.After(10 * time.Second)
	for !done() {
		select {
		case g := <-f.w.queue:
			g()
		case <-limit:
			f.t.Fatalf("timeout: %s", what)
		}
	}
}

func (f *fixture) loaded() {
	f.t.Helper()
	f.wait("loading", func() bool { return !f.cur.loading })
}

// start opens /one of a server with pages one, two and three.
func start(t *testing.T) *fixture {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<!doctype html><title>%s</title><body><a href="/two">next</a><div style="height:5000px"></div><p id="end">end %s</p>`, name, r.URL.RawQuery)
	}))
	t.Cleanup(srv.Close)
	f := &fixture{t: t, w: &fakeWindow{queue: make(chan func(), 1000), pick: -1}, v: &fakeView{}, a: &fakeAddress{}, base: srv.URL}
	f.v.W, f.v.H = 800, 600
	f.Browser = New(f.w, f.v, f.a, &fakeList{}, browser.OpenHistory(""), fetch.New())
	f.NewTab(srv.URL+"/one", 0, true)
	f.loaded()
	return f
}

func (f *fixture) at(path, title string) {
	f.t.Helper()
	if got := f.cur.currentURL(); got != f.base+path {
		f.t.Errorf("the page is %q, want %q", got, path)
	}
	if f.a.text != f.base+path {
		f.t.Errorf("the address bar has %q, want %q", f.a.text, path)
	}
	if want := title + " - " + Name; f.w.title != want {
		f.t.Errorf("the title is %q, want %q", f.w.title, want)
	}
}

func TestNavigation(t *testing.T) {
	f := start(t)
	f.at("/one", "one")
	if f.w.back || f.w.forward {
		t.Error("back or forward on the first page")
	}
	f.v.ScrollTo(1234)
	f.ClickLink(&engine.Link{URL: f.base + "/two"}, LinkHere)
	if !f.w.isLoading {
		t.Error("not loading after a click")
	}
	f.loaded()
	f.at("/two", "two")
	if !f.w.back || f.w.forward || f.v.SY != 0 {
		t.Errorf("after a link: back %v, forward %v, scrolled to %v", f.w.back, f.w.forward, f.v.SY)
	}
	f.v.ScrollTo(321)
	f.Run(CmdBack)
	f.loaded()
	f.at("/one", "one")
	if f.w.back || !f.w.forward || f.v.SY != 1234 {
		t.Errorf("after back: back %v, forward %v, scrolled to %v", f.w.back, f.w.forward, f.v.SY)
	}
	f.Run(CmdForward)
	f.loaded()
	if f.at("/two", "two"); f.v.SY != 321 {
		t.Errorf("after forward: scrolled to %v", f.v.SY)
	}
	f.Run(CmdReload)
	f.loaded()
	if f.at("/two", "two"); f.v.SY != 321 {
		t.Errorf("after a reload: scrolled to %v", f.v.SY)
	}
	f.Run(CmdBack)
	f.loaded()
	// A place in the same page scrolls without loading.
	f.ClickLink(&engine.Link{URL: f.base + "/one#end"}, LinkHere)
	if f.cur.loading || f.v.SY < 4000 || !f.w.back || f.w.forward {
		t.Errorf("after a fragment: loading %v, scrolled to %v", f.cur.loading, f.v.SY)
	}
	// Links to these pages have the colour of visited ones.
	for path, want := range map[string]bool{"/one": true, "/two": true, "/one#end": true, "/three": false} {
		if got := f.v.Page().Doc.Visited(f.base + path); got != want {
			t.Errorf("%s visited: %v", path, got)
		}
	}
}

func TestTabs(t *testing.T) {
	f := start(t)
	first := f.cur
	f.v.ScrollTo(700)
	for _, p := range []string{"/two", "/three"} {
		f.ClickLink(&engine.Link{URL: f.base + p}, LinkNewTab)
	}
	if len(f.tabs) != 3 || f.cur != first {
		t.Fatalf("%d tabs, or a link in a new tab was shown", len(f.tabs))
	}
	f.wait("the tabs", func() bool { return !f.tabs[1].loading && !f.tabs[2].loading })
	if a, b := f.tabs[1].Title(), f.tabs[2].Title(); a != "two" || b != "three" {
		t.Errorf("the new tabs are %q and %q", a, b)
	}
	f.Run(CmdNextTab)
	f.at("/two", "two")
	f.Run(CmdTab1)
	f.at("/one", "one")
	if f.v.SY != 700 {
		t.Errorf("the tab came back scrolled to %v", f.v.SY)
	}
	f.Run(CmdCloseTab)
	f.at("/two", "two")
	f.Run(CmdReopenTab)
	f.loaded()
	f.at("/one", "one")
	f.TabMenu(f.cur)
	f.Run(CmdTabCloseOthers)
	if len(f.tabs) != 1 || f.w.closed != 0 {
		t.Errorf("%d tabs are left, window closed %d times", len(f.tabs), f.w.closed)
	}
	f.Run(CmdCloseTab)
	if f.w.closed != 1 {
		t.Error("closing the last tab does not close the window")
	}
}

func TestZoomKeepsPlace(t *testing.T) {
	f := start(t)
	f.v.ScrollTo(2000)
	before := f.v.SY / f.v.Page().H
	f.Zoom(1)
	if f.cur.zoom != 110 || f.w.status != "Zoom 110%" {
		t.Errorf("zoom %d, status %q", f.cur.zoom, f.w.status)
	}
	if after := f.v.SY / f.v.Page().H; after < before-0.01 || after > before+0.01 {
		t.Errorf("the place went from %v to %v", before, after)
	}
}

func TestSuggest(t *testing.T) {
	f := start(t)
	f.OpenTyped(f.base + "/two")
	f.loaded()
	f.a.focused = true
	f.a.text = "two"
	f.Sug.Edited()
	if !f.Sug.Visible() || len(f.Sug.Items) != 1 {
		t.Fatalf("%d matches", len(f.Sug.Items))
	}
	f.Sug.Move(1)
	if f.a.text != f.base+"/two" {
		t.Errorf("the selected row gives %q", f.a.text)
	}
	f.Run(CmdStop) // Escape closes the list first
	if f.Sug.Visible() || f.a.text != "two" {
		t.Errorf("after Escape: visible %v, %q", f.Sug.Visible(), f.a.text)
	}
	f.Run(CmdStop) // and then undoes the typing
	if f.a.text != f.base+"/two" {
		t.Errorf("after a second Escape: %q", f.a.text)
	}
	f.Sug.Toggle()
	n := len(f.Sug.Items)
	f.Sug.Move(-1) // to the last
	if f.Sug.Sel != n-1 {
		t.Errorf("row %d of %d is selected", f.Sug.Sel, n)
	}
	f.Sug.Remove()
	if len(f.Sug.Items) != n-1 || f.Sug.Sel != n-2 {
		t.Errorf("after removing: %d rows, row %d selected", len(f.Sug.Items), f.Sug.Sel)
	}
}

func TestMenus(t *testing.T) {
	f := start(t)
	label := func(items []MenuItem, c Command) (MenuItem, bool) {
		for _, it := range items {
			if it.Cmd == c {
				return it, true
			}
		}
		return MenuItem{}, false
	}
	m := f.PageMenu(nil)
	if _, ok := label(m, CmdOpenLink); ok {
		t.Error("a link item outside a link")
	}
	if it, _ := label(m, CmdBack); !it.Disabled {
		t.Error("back is enabled on the first page")
	}
	f.PageMenu(&engine.Link{URL: f.base + "/two"})
	f.Run(CmdCopyLink)
	f.Run(CmdOpenLinkNew)
	if f.w.copied != f.base+"/two" || len(f.w.opened) != 1 {
		t.Errorf("copied %q, opened %q", f.w.copied, f.w.opened)
	}
}

func TestNormalizeInput(t *testing.T) {
	for in, want := range map[string]string{
		"":                 "about:home",
		" example.com ":    "https://example.com",
		"localhost:80/a":   "https://localhost:80/a",
		"http://a.b":       "http://a.b",
		`C:\a\b.html`:      "file:///" + `C:\a\b.html`,
		"two words":        searchURL + "two+words",
		"view-source:x":    "view-source:x",
		"what is go1.5 ok": searchURL + "what+is+go1.5+ok",
	} {
		got := normalizeInput(in)
		if strings.HasPrefix(in, `C:`) {
			got, want = strings.ReplaceAll(got, `\`, "/"), strings.ReplaceAll(want, `\`, "/")
		}
		if got != want {
			t.Errorf("%q gives %q, want %q", in, got, want)
		}
	}
}
