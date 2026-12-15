package engine

import (
	"fmt"
	"testing"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
)

var (
	lime = css.Color{G: 255, A: 255}
	blue = css.Color{B: 255, A: 255}
	red  = css.Color{R: 255, A: 255}
)

// fillOf returns the rectangle of the first fill in a color.
func fillOf(p *Page, c css.Color) (Rect, bool) {
	for _, op := range p.Ops {
		if op.Kind == OpFill && op.Color == c {
			return op.R, true
		}
	}
	return Rect{}, false
}

// elemByID returns the element with the id.
func elemByID(d *Document, id string) *html.Node {
	var found *html.Node
	walkElements(d.Root, func(n *html.Node) {
		if found == nil && attrVal(n, "id") == id {
			found = n
		}
	})
	return found
}

const scrollPage = `<!doctype html><body style="margin:0">
	<div id=s style="overflow:auto; width:100px; height:100px; padding:0 0 10px">
	<div style="height:300px; width:50px; background:lime"></div>
	<div style="height:20px; width:50px; background:blue"></div>
	</div>`

// A scroll container scrolls as far as its content and the padding at
// its end overflow it, and its content moves when it does.
func TestScrollerRange(t *testing.T) {
	d := ParseString(scrollPage, "http://example.com/")
	p := d.Render(fakeFonts{}, 400, 300, 1)
	if len(p.Scrollers) != 1 {
		t.Fatalf("%d scrollers, want 1", len(p.Scrollers))
	}
	s := &p.Scrollers[0]
	if s.MinY != 0 || s.MaxY != 220 || s.MaxX != 0 || !s.UserX || !s.UserY {
		t.Fatalf("scroller %+v, want it to scroll 220 down", s)
	}
	if s.R != (Rect{0, 0, 100, 110}) || s.Clip != s.R {
		t.Errorf("scrollport %v, clip %v", s.R, s.Clip)
	}
	if !s.ScrollTo(0, 1000) || s.Y != 220 {
		t.Fatalf("scrolled to %v, want 230", s.Y)
	}
	q := p.Repaint()
	if q == nil {
		t.Fatal("no repaint")
	}
	if r, _ := fillOf(q, blue); r.Y != 300-220 {
		t.Errorf("blue at %v, want it 220 up", r)
	}
	// A layout again keeps where it is scrolled to.
	r := d.Render(fakeFonts{}, 400, 300, 1)
	if a, b := opsText(q), opsText(r); a != b {
		t.Errorf("repaint\n%s\nlayout\n%s", a, b)
	}
	if r.Scrollers[0].Y != 220 {
		t.Errorf("scrolled to %v after a layout", r.Scrollers[0].Y)
	}
}

// opsText describes the ops of a page, to compare them.
func opsText(p *Page) string {
	s := ""
	for _, op := range p.Ops {
		s += fmt.Sprintf("%d %v %v %q\n", op.Kind, op.R, op.Color, op.Text)
	}
	return s
}

// Boxes positioned against a box outside the scroll container stay; those
// positioned against it or a box in it scroll.
func TestScrollerPositioned(t *testing.T) {
	d := ParseString(`<!doctype html><body style="margin:0">
	<div id=s style="overflow:auto; width:100px; height:100px">
	<div style="height:300px"></div>
	<div style="position:absolute; top:10px; left:10px; width:10px; height:10px; background:lime"></div>
	<div style="position:relative"><div style="position:absolute; top:0; width:10px; height:10px; background:blue"></div></div>
	</div>`, "http://example.com/")
	d.SetBoxScroll(elemByID(d, "s"), 0, 50)
	p := d.Render(fakeFonts{}, 400, 300, 1)
	if r, _ := fillOf(p, lime); r.Y != 10 {
		t.Errorf("absolute box at %v, want it to stay", r)
	}
	if r, _ := fillOf(p, blue); r.Y != 250 {
		t.Errorf("box in the scroller at %v, want 250", r)
	}
}

// A sticky box in a scroll container sticks to its top as it scrolls.
func TestScrollerSticky(t *testing.T) {
	d := ParseString(`<!doctype html><body style="margin:0">
	<div id=s style="overflow:auto; width:100px; height:100px">
	<div style="height:50px"></div>
	<div style="position:sticky; top:0; height:10px; background:lime"></div>
	<div style="height:300px"></div>
	</div>`, "http://example.com/")
	p := d.Render(fakeFonts{}, 400, 300, 1)
	if r, _ := fillOf(p, lime); r.Y != 50 {
		t.Fatalf("sticky box at %v before scrolling", r)
	}
	for _, y := range []float64{30, 120, 10} {
		p.Scrollers[0].ScrollTo(0, y)
		if p = p.Repaint(); p == nil {
			t.Fatal("no repaint")
		}
		want := max(0, 50-y)
		if r, _ := fillOf(p, lime); r.Y != want {
			t.Errorf("scrolled to %v: sticky box at %v, want %v", y, r, want)
		}
	}
}

// Scroll bars are drawn only when the app asks for them, over the content
// of what the user scrolls.
func TestScrollerBars(t *testing.T) {
	d := ParseString(scrollPage, "http://example.com/")
	p := d.Render(fakeFonts{}, 400, 300, 1)
	if s := p.Scrollers[0]; s.VBar != (Rect{}) {
		t.Errorf("bar %v without FrameScrollbars", s.VBar)
	}
	d.FrameScrollbars = true
	p = d.Render(fakeFonts{}, 400, 300, 1)
	s := p.Scrollers[0]
	if s.VBar != (Rect{90, 0, 10, 110}) || s.HBar != (Rect{}) {
		t.Errorf("bars %v %v", s.VBar, s.HBar)
	}
	if s.VThumb.Y != 0 || s.VThumb.H <= 0 || s.VThumb.H >= 110 {
		t.Errorf("thumb %v", s.VThumb)
	}
	// Hidden overflow has no bar.
	d = ParseString(`<!doctype html><div style="overflow:hidden; height:50px"><div style="height:100px"></div></div>`, "http://example.com/")
	d.FrameScrollbars = true
	p = d.Render(fakeFonts{}, 400, 300, 1)
	if len(p.Scrollers) != 1 || p.Scrollers[0].VBar != (Rect{}) || p.Scrollers[0].UserY {
		t.Errorf("hidden overflow: %+v", p.Scrollers)
	}
}

// The innermost scroller at a point is found first, then those around it.
func TestScrollerAt(t *testing.T) {
	d := ParseString(`<!doctype html><body style="margin:0">
	<div id=a style="overflow:auto; width:200px; height:200px">
	<div id=b style="overflow:auto; width:100px; height:100px"><div style="height:300px"></div></div>
	<div style="height:300px"></div>
	</div>`, "http://example.com/")
	p := d.Render(fakeFonts{}, 400, 300, 1)
	s := p.ScrollerAt(50, 50, 0, 0, d)
	if s == nil || attrVal(s.Elem, "id") != "b" {
		t.Fatalf("scroller %+v, want b", s)
	}
	if o := p.OuterScroller(s); o == nil || attrVal(o.Elem, "id") != "a" || p.OuterScroller(o) != nil {
		t.Errorf("outer %+v, want a", o)
	}
	if s := p.ScrollerAt(150, 50, 0, 0, d); s == nil || attrVal(s.Elem, "id") != "a" {
		t.Errorf("scroller %+v, want a", s)
	}
	if s := p.ScrollerAt(250, 50, 0, 0, d); s != nil {
		t.Errorf("scroller %+v outside them", s)
	}
}
