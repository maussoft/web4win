package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"golang.org/x/net/html"
)

const boxPage = `<!doctype html><title>boxes</title><body style="margin:0">
<div id=outer style="overflow:auto; width:400px; height:300px">
<div id=inner style="overflow:auto; width:200px; height:100px">
<a id=top href="/top" style="display:block; height:20px">top</a>
<div style="height:400px"></div>
<a id=deep href="/deep" style="display:block; height:20px">deep</a>
<input id=field style="display:block; box-sizing:border-box; width:100px; height:20px">
</div>
<div style="height:1000px"></div>
</div>
<div id=hidden style="overflow:hidden; width:100px; height:50px"><div style="height:200px"></div><p id=hid style="height:20px; margin:0">hid</p></div>
<div style="height:3000px"></div>
<script>
var log = [];
inner.addEventListener('scroll', function (e) { log.push('scroll:' + e.target.id + ':' + inner.scrollTop + ':' + e.bubbles); });
</script>`

// startBoxes opens a page with scroll containers in it.
func startBoxes(t *testing.T) *fixture {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(boxPage))
	}))
	t.Cleanup(srv.Close)
	f := &fixture{t: t, w: &fakeWindow{queue: make(chan func(), 1000), pick: -1}, v: &fakeView{}, a: &fakeAddress{}, base: srv.URL}
	f.v.W, f.v.H = 800, 600
	f.Browser = New(f.w, f.v, f.a, &fakeList{}, browser.OpenHistory(""), fetch.New())
	f.NewTab(srv.URL+"/", 0, true)
	f.loaded()
	f.Render(true)
	return f
}

// scroller returns the scroll container with the id on the page.
func (f *fixture) scroller(id string) *engine.Scroller {
	f.t.Helper()
	for i, s := range f.v.Page().Scrollers {
		if engine.Attr(s.Elem, "id") == id {
			return &f.v.Page().Scrollers[i]
		}
	}
	f.t.Fatalf("no scroller %s", id)
	return nil
}

// eval runs a script on the page and returns its value as text.
func (f *fixture) eval(src string) string {
	f.t.Helper()
	v, err := f.cur.js.Eval(src)
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

// The wheel scrolls the innermost box under the mouse that can still
// scroll that way, then the boxes around it, then the page.
func TestWheelScrollsBoxes(t *testing.T) {
	f := startBoxes(t)
	in := f.scroller("inner")
	if in.MaxY != 360 || in.Y != 0 {
		t.Fatalf("inner scrolls %v, at %v", in.MaxY, in.Y)
	}
	if !f.ScrollAt(50, 50, 0, 100) {
		t.Fatal("the wheel did not scroll the box")
	}
	if in, out := f.scroller("inner"), f.scroller("outer"); in.Y != 100 || out.Y != 0 || f.v.SY != 0 {
		t.Errorf("inner at %v, outer at %v, page at %v", in.Y, out.Y, f.v.SY)
	}
	f.ScrollAt(50, 50, 0, 1000)
	if in := f.scroller("inner"); in.Y != 360 {
		t.Errorf("inner at %v, want the end", in.Y)
	}
	// At its end the box around it scrolls.
	f.ScrollAt(50, 50, 0, 100)
	if in, out := f.scroller("inner"), f.scroller("outer"); in.Y != 360 || out.Y != 100 {
		t.Errorf("inner at %v, outer at %v", in.Y, out.Y)
	}
	f.ScrollAt(50, 50, 0, 1e6)
	if f.ScrollAt(350, 100, 0, 100) {
		t.Error("a box at its end scrolled")
	}
	// The box with hidden overflow is not scrolled by the wheel.
	if f.ScrollAt(50, 320, 0, 50) {
		t.Error("the wheel scrolled hidden overflow")
	}
	// Up again.
	if !f.ScrollAt(350, 100, 0, -50) || f.scroller("outer").Y != f.scroller("outer").MaxY-50 {
		t.Errorf("outer at %v after scrolling up", f.scroller("outer").Y)
	}
}

// Links, fields and elements in a scrolled box are where it shows them,
// and those it scrolled out of view take no clicks.
func TestScrolledBoxHits(t *testing.T) {
	f := startBoxes(t)
	f.cur.stopScripts()
	if l := f.v.LinkAt(10, 10); l == nil || engine.Attr(l.Node, "id") != "top" {
		t.Fatalf("link %v at the top", l)
	}
	// deep is at 420 in the box, 70 when scrolled 350: the field below
	// it is half out of view.
	f.ScrollAt(50, 50, 0, 350)
	if l := f.v.LinkAt(10, 10); l != nil {
		t.Errorf("the link scrolled out of the box takes a click: %v", engine.Attr(l.Node, "id"))
	}
	if l := f.v.LinkAt(10, 75); l == nil || engine.Attr(l.Node, "id") != "deep" {
		t.Errorf("link %v where deep shows", l)
	}
	for _, c := range f.v.Page().Controls {
		if engine.Attr(c.Node, "id") == "field" {
			t.Errorf("the field half out of view is there, at %v", c.R)
		}
	}
	f.ScrollAt(50, 50, 0, 10)
	found := false
	for _, c := range f.v.Page().Controls {
		if engine.Attr(c.Node, "id") == "field" {
			found = c.R.Y == 80
		}
	}
	if !found {
		t.Error("the field in view is not at 80")
	}
	if n := f.v.ElementAt(10, 65); n == nil || engine.Attr(n, "id") != "deep" {
		t.Errorf("element %v at the link", n)
	}
	// Text that a box scrolled out of view is not selected.
	if f.v.OverText(10, 5) {
		t.Error("text scrolled out of view is under the mouse")
	}
}

// The scroll bar of a box drags its thumb, and pages beside it.
func TestBoxScrollBar(t *testing.T) {
	f := startBoxes(t)
	in := f.scroller("inner")
	if in.VBar.W == 0 || in.VBar.X+in.VBar.W != 200 || in.HBar.W != 0 {
		t.Fatalf("bars %v %v", in.VBar, in.HBar)
	}
	th := in.VThumb
	if !f.OverBar(th.X+1, th.Y+1) || f.OverBar(th.X-2, th.Y+1) {
		t.Error("the mouse is not over the bar where it is")
	}
	if !f.BarDown(th.X+th.W/2, th.Y+th.H/2) || !f.BarDrag(th.X+th.W/2, th.Y+th.H/2+10) || !f.BarUp() {
		t.Fatal("the thumb did not drag")
	}
	if in := f.scroller("inner"); in.Y <= 10 || f.scroller("outer").Y != 0 {
		t.Errorf("dragged to %v", in.Y)
	}
	was := f.scroller("inner").Y
	if !f.BarDown(th.X+th.W/2, 95) || f.scroller("inner").Y <= was {
		t.Error("a click below the thumb did not page down")
	}
	f.BarUp()
	if f.BarDown(100, 50) {
		t.Error("a click beside the bar is on it")
	}
}

// Scripts read and set where boxes are scrolled to, and hear of it.
func TestScriptsScrollBoxes(t *testing.T) {
	f := startBoxes(t)
	if got := f.eval("[inner.scrollTop, inner.scrollHeight, inner.clientHeight, outer.scrollTop].join()"); got != "0,460,100,0" {
		t.Errorf("got %q", got)
	}
	if got := f.eval("inner.scrollTop = 50; inner.scrollTop"); got != "50" {
		t.Errorf("scrollTop %q after setting it", got)
	}
	if got := f.eval("inner.scrollTop = 1e6; inner.scrollTop"); got != "360" {
		t.Errorf("scrollTop %q past the end", got)
	}
	f.wait("the scroll event", func() bool { return f.eval("log.length") == "1" })
	if got := f.eval("log.join()"); got != "scroll:inner:360:false" {
		t.Errorf("log %q", got)
	}
	if f.scroller("inner").Y != 360 {
		t.Errorf("the page shows it at %v", f.scroller("inner").Y)
	}
	if got := f.eval("inner.scrollBy(0, -40); inner.scrollTo({top: inner.scrollTop - 10}); inner.scrollTop"); got != "310" {
		t.Errorf("scrollTop %q after scrollBy and scrollTo", got)
	}
	// Hidden overflow scrolls by script.
	if got := f.eval("hidden.scrollTop = 200; hidden.scrollTop"); got != "170" {
		t.Errorf("hidden scrollTop %q", got)
	}
	if got := f.eval("hid.getBoundingClientRect().top"); got != "330" {
		t.Errorf("the paragraph scrolled into the hidden box is at %q", got)
	}
	// scrollIntoView scrolls the boxes it is in.
	if got := f.eval("inner.scrollTop = 0; document.getElementById('deep').scrollIntoView(); [inner.scrollTop, outer.scrollTop, Math.round(document.getElementById('deep').getBoundingClientRect().top)].join()"); got != "360,60,0" {
		t.Errorf("after scrollIntoView %q", got)
	}
	if got := f.eval("hidden.scrollTop = 0; hid.scrollIntoView(); hidden.scrollTop"); got != "170" {
		t.Errorf("hidden after scrollIntoView %q", got)
	}
}

// Scrolling a box keeps it there when the page is laid out again.
func TestBoxScrollKept(t *testing.T) {
	f := startBoxes(t)
	f.ScrollAt(50, 50, 0, 100)
	f.Render(true)
	if in := f.scroller("inner"); in.Y != 100 {
		t.Errorf("inner at %v after a layout", in.Y)
	}
	var n *html.Node = f.scroller("inner").Elem
	if x, y := f.cur.doc.BoxScroll(n); x != 0 || y != 100 {
		t.Errorf("the document has it at %v, %v", x, y)
	}
}

// A fragment scrolls the boxes its element is in to it.
func TestFragmentInBox(t *testing.T) {
	f := startBoxes(t)
	f.scrollToFragment("deep")
	if in, out := f.scroller("inner"), f.scroller("outer"); in.Y != 360 || out.Y != 60 || f.v.SY != 0 {
		t.Errorf("inner at %v, outer at %v, page at %v", in.Y, out.Y, f.v.SY)
	}
}

// The scroll keys move the box clicked last, then those around it, then
// the page.
func TestKeysScrollBox(t *testing.T) {
	f := startBoxes(t)
	f.cur.stopScripts()
	if f.ScrollKey(KeyDown, 40) {
		t.Error("a key scrolled a box before a click")
	}
	f.Click(f.v.ElementAt(10, 50), 10, 50, false, false, func() {})
	if !f.ScrollKey(KeyDown, 40) || f.scroller("inner").Y != 40 {
		t.Errorf("inner at %v after the down key", f.scroller("inner").Y)
	}
	f.ScrollKey(KeyEnd, 40)
	if in := f.scroller("inner"); in.Y != 360 {
		t.Errorf("inner at %v after end", in.Y)
	}
	f.ScrollKey(KeyPageDown, 40)
	if in, out := f.scroller("inner"), f.scroller("outer"); in.Y != 360 || out.Y != 260 {
		t.Errorf("inner at %v, outer at %v after page down", in.Y, out.Y)
	}
	f.ScrollKey(KeyHome, 40)
	if in, out := f.scroller("inner"), f.scroller("outer"); in.Y != 0 || out.Y != 260 {
		t.Errorf("inner at %v, outer at %v after home", in.Y, out.Y)
	}
}
