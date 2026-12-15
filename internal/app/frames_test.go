package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"golang.org/x/net/html"
)

const framePage = `<!doctype html><title>outer</title><body style="margin:0">
<iframe name=side src="/inner" style="display:block;width:400px;height:200px;border:0"></iframe>
<a id=aimed href="/other" target=side style="display:block;height:20px">into the frame</a>
<div style="height:3000px"></div>`

const innerPage = `<!doctype html><title>inner</title><body style="margin:0">
<a id=here href="/other" style="display:block;height:20px">here</a>
<a id=out href="/other" target=_top style="display:block;height:20px">out</a>
<form action="/found"><input id=q name=q style="display:block;width:100px;height:20px"><input id=box type=checkbox name=c></form>
<div style="height:2000px"></div><p id=end>end</p>`

// startFrames opens a page with a frame in it.
func startFrames(t *testing.T, scripts bool) *fixture {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, framePage)
		case "/inner":
			fmt.Fprint(w, innerPage)
		case "/scripted":
			fmt.Fprint(w, `<!doctype html><p id=p onclick="this.textContent = 'clicked ' + where()" style="height:20px">click</p><script>function where() { return document.title || 'frame'; }</script>`)
		default:
			fmt.Fprintf(w, `<!doctype html><title>%s</title><p>%s %s</p>`, strings.TrimPrefix(r.URL.Path, "/"), r.URL.Path, r.URL.RawQuery)
		}
	}))
	t.Cleanup(srv.Close)
	f := &fixture{t: t, w: &fakeWindow{queue: make(chan func(), 1000), pick: -1}, v: &fakeView{}, a: &fakeAddress{}, base: srv.URL}
	f.v.W, f.v.H = 800, 600
	f.Browser = New(f.w, f.v, f.a, &fakeList{}, browser.OpenHistory(""), fetch.New())
	f.NewTab(srv.URL+"/", 0, true)
	f.loaded()
	if !scripts {
		f.cur.stopScripts()
	}
	f.Render(true)
	return f
}

// frame returns the frame of the page.
func (f *fixture) frame() *engine.FrameView {
	f.t.Helper()
	p := f.v.Page()
	if p == nil || len(p.Frames) == 0 {
		f.t.Fatal("the page has no frame")
	}
	return &p.Frames[0]
}

// frameURL returns the URL of the document in the frame.
func (f *fixture) frameURL() string {
	if d := f.frame().Doc; d != nil {
		return d.URL
	}
	return ""
}

// link returns the link with the id on the page.
func (f *fixture) link(id string) *engine.Link {
	f.t.Helper()
	for i, l := range f.v.Page().Links {
		if engine.Attr(l.Node, "id") == id {
			return &f.v.Page().Links[i]
		}
	}
	f.t.Fatalf("no link %s", id)
	return nil
}

// control returns the form control with the id on the page.
func (f *fixture) control(id string) *engine.Control {
	f.t.Helper()
	for i, c := range f.v.Page().Controls {
		if engine.Attr(c.Node, "id") == id {
			return &f.v.Page().Controls[i]
		}
	}
	f.t.Fatalf("no control %s", id)
	return nil
}

func TestFrameScrolls(t *testing.T) {
	f := startFrames(t, false)
	fr := f.frame()
	if fr.MaxY < 1000 || fr.SY != 0 || fr.R.W != 400 || fr.R.H != 200 {
		t.Fatalf("the frame is %+v", fr.R)
	}
	// It has a scroll bar.
	bar := false
	for _, op := range f.v.Page().Ops {
		if op.Kind == engine.OpFill && op.R.X >= 380 && op.R.X < 400 && op.R.Y < 200 && op.R.H > 10 && op.R.W < 20 {
			bar = true
		}
	}
	if !bar {
		t.Error("the frame has no scroll bar")
	}
	if !f.ScrollFrame(100, 100, 0, 120) {
		t.Fatal("the wheel did not scroll the frame")
	}
	if fr := f.frame(); fr.SY != 120 || f.v.SY != 0 {
		t.Errorf("the frame scrolled to %v, the page to %v", fr.SY, f.v.SY)
	}
	// The links of the frame moved with it.
	if l := f.v.Page().LinkAt(10, 5, 0, 0); l != nil && engine.Attr(l.Node, "id") == "here" {
		t.Error("the link of the frame did not scroll away")
	}
	f.ScrollFrame(100, 100, 0, 1e6)
	if fr := f.frame(); fr.SY != fr.MaxY {
		t.Errorf("the frame scrolled to %v of %v", fr.SY, fr.MaxY)
	}
	// At the end the page scrolls.
	if f.ScrollFrame(100, 100, 0, 50) {
		t.Error("a frame at its end scrolled")
	}
	// Outside the frame nothing does.
	if f.ScrollFrame(600, 400, 0, 50) {
		t.Error("the wheel scrolled a frame it is not over")
	}
	// The thumb of the bar drags, and a click beside it pages.
	f.frame().ScrollTo(0, 0)
	f.Render(true)
	th := f.frame().VThumb
	if !f.FrameBarDown(th.X+th.W/2, th.Y+th.H/2) || !f.FrameBarDrag(th.X+th.W/2, th.Y+th.H/2+20) || !f.FrameBarUp() {
		t.Fatal("the thumb does not drag")
	}
	if fr := f.frame(); fr.SY < 100 {
		t.Errorf("dragging the thumb scrolled the frame to %v", fr.SY)
	}
	was := f.frame().SY
	if !f.FrameBarDown(th.X+th.W/2, 195) || f.frame().SY <= was {
		t.Errorf("a click on the bar scrolled the frame from %v to %v", was, f.frame().SY)
	}
	if f.FrameBarUp() || f.FrameBarDown(100, 100) {
		t.Error("the frame took a click beside its bar")
	}
}

func TestFrameLinks(t *testing.T) {
	f := startFrames(t, false)
	top := f.cur.currentURL()
	f.ClickLink(f.link("here"), LinkHere)
	f.wait("the frame", func() bool { return strings.HasSuffix(f.frameURL(), "/other") })
	if f.cur.currentURL() != top {
		t.Errorf("a link in the frame took the tab to %s", f.cur.currentURL())
	}
	// A link of the page aimed at the frame by its name.
	f.cur.navigateFrame(f.frame().Elem, fetch.Request{URL: f.base + "/inner"})
	f.wait("the frame back", func() bool { return strings.HasSuffix(f.frameURL(), "/inner") })
	f.ClickLink(f.link("aimed"), LinkHere)
	f.wait("the aimed frame", func() bool { return strings.HasSuffix(f.frameURL(), "/other") })
	if f.cur.currentURL() != top {
		t.Errorf("a link aimed at the frame took the tab to %s", f.cur.currentURL())
	}
	// target=_top takes the tab.
	f.cur.navigateFrame(f.frame().Elem, fetch.Request{URL: f.base + "/inner"})
	f.wait("the frame back", func() bool { return strings.HasSuffix(f.frameURL(), "/inner") })
	f.ClickLink(f.link("out"), LinkHere)
	f.loaded()
	if !strings.HasSuffix(f.cur.currentURL(), "/other") {
		t.Errorf("a link to _top left the tab at %s", f.cur.currentURL())
	}
}

func TestFrameForms(t *testing.T) {
	f := startFrames(t, false)
	box := f.control("box")
	f.Control(box, box.R.X+2, box.R.Y+2)
	if !f.cur.doc.IsChecked(box.Node) || !f.frame().Doc.IsChecked(box.Node) {
		t.Error("the checkbox in the frame did not check")
	}
	q := f.control("q")
	f.Edit(q.Node, "hello")
	if got := f.frame().Doc.InputValue(q.Node); got != "hello" {
		t.Errorf("the field in the frame has %q", got)
	}
	f.SubmitField(q.Node)
	f.wait("the form", func() bool { return strings.Contains(f.frameURL(), "/found?") })
	if u := f.frameURL(); !strings.Contains(u, "q=hello") || !strings.Contains(u, "c=on") {
		t.Errorf("the frame went to %s", u)
	}
	if strings.Contains(f.cur.currentURL(), "found") {
		t.Errorf("the form took the tab to %s", f.cur.currentURL())
	}
}

func TestFrameScripts(t *testing.T) {
	f := startFrames(t, true)
	f.cur.navigateFrame(f.frame().Elem, fetch.Request{URL: f.base + "/scripted"})
	f.wait("the frame", func() bool { return strings.HasSuffix(f.frameURL(), "/scripted") })
	var p *html.Node
	var find func(n *html.Node)
	find = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if engine.Attr(c, "id") == "p" {
				p = c
			}
			find(c)
		}
	}
	find(f.frame().Doc.Root)
	if p == nil {
		t.Fatal("no p in the frame")
	}
	f.Click(p, 10, 5, false, false, func() {})
	f.wait("the change", func() bool { return f.cur.jsDirty })
	f.Render(true)
	text := ""
	for _, op := range f.v.Page().Ops {
		if op.Kind == engine.OpText {
			text += op.Text + " "
		}
	}
	if !strings.Contains(text, "clicked frame") {
		t.Errorf("the page shows %q", text)
	}
	if el := f.v.Page().ElementAt(10, 25, 0, 0); el != p {
		t.Errorf("the element at the place of p is %v", el)
	}
}

func TestFrameRects(t *testing.T) {
	f := startFrames(t, true)
	f.wait("the frame for the scripts", func() bool {
		got, _ := f.cur.js.Eval(`!!document.querySelector('iframe').contentDocument.getElementById('out')`)
		return got == "true"
	})
	f.v.ScrollTo(30)
	f.ScrollFrame(100, 100, 0, 10)
	got, err := f.cur.js.Eval(`var r = document.querySelector('iframe').contentDocument.getElementById('out').getBoundingClientRect(); r.top + ' ' + r.height`)
	if err != nil || got != "10 20" {
		t.Errorf("the rectangle of an element in the frame is %q, %v", got, err)
	}
}
