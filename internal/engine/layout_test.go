package engine

import (
	"image"
	"math"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// render lays out src at 400 by 300 with the fake fonts: 16px text is 8px
// a character and lines are 19.2px.
func render(t *testing.T, src string) *Page {
	t.Helper()
	return ParseString(src, "http://example.com/dir/page.html").Render(fakeFonts{}, 400, 300, 1)
}

// byID finds the box of the element with the id.
func byID(t *testing.T, p *Page, id string) *Box {
	t.Helper()
	var found *Box
	var walk func(b *Box)
	walk = func(b *Box) {
		if found != nil {
			return
		}
		if b.node != nil && attrVal(b.node, "id") == id && b.pseudo == "" {
			found = b
			return
		}
		for _, k := range b.kids {
			walk(k)
		}
		for _, k := range b.absKids {
			walk(k)
		}
	}
	walk(p.boxes)
	if found == nil {
		t.Fatalf("no box for #%s", id)
	}
	return found
}

// border returns the border box of the element with the id.
func border(t *testing.T, p *Page, id string) Rect {
	t.Helper()
	b := byID(t, p, id)
	return Rect{b.x - b.p[3] - b.b[3], b.y - b.p[0] - b.b[0],
		b.w + b.p[1] + b.p[3] + b.b[1] + b.b[3], b.h + b.p[0] + b.p[2] + b.b[0] + b.b[2]}
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func wantRect(t *testing.T, p *Page, id string, x, y, w, h float64) {
	t.Helper()
	r := border(t, p, id)
	if !near(r.X, x) || !near(r.Y, y) || !near(r.W, w) || !near(r.H, h) {
		t.Errorf("#%s is %v,%v %vx%v, want %v,%v %vx%v", id, r.X, r.Y, r.W, r.H, x, y, w, h)
	}
}

const reset = `<style>body{margin:0}</style>`

func TestBlockWidthAndMargins(t *testing.T) {
	p := render(t, reset+`<div id=a style="width:100px;height:10px;margin:0 auto"></div>
<div id=b style="margin:5px 10px;padding:2px;border:3px solid;height:10px"></div>
<div id=c style="box-sizing:border-box;width:50%;padding:10px;height:20px"></div>`)
	wantRect(t, p, "a", 150, 0, 100, 10)
	wantRect(t, p, "b", 10, 15, 380, 20)
	wantRect(t, p, "c", 0, 40, 200, 20)
}

func TestMarginCollapsing(t *testing.T) {
	// Siblings: the larger margin wins.
	p := render(t, reset+`<div id=a style="height:10px;margin-bottom:20px"></div><div id=b style="height:10px;margin-top:30px"></div>`)
	wantRect(t, p, "b", 0, 40, 400, 10)

	// A parent without border or padding shares the margin of its first child.
	p = render(t, reset+`<div id=p style="margin-top:10px"><div id=c style="margin-top:25px;height:10px"></div></div>`)
	wantRect(t, p, "p", 0, 25, 400, 10)
	wantRect(t, p, "c", 0, 25, 400, 10)

	// Padding stops it.
	p = render(t, reset+`<div id=p style="margin-top:10px;padding-top:1px"><div id=c style="margin-top:25px;height:10px"></div></div>`)
	wantRect(t, p, "c", 0, 36, 400, 10)

	// An empty block collapses through.
	p = render(t, reset+`<div style="height:10px;margin-bottom:10px"></div><div style="margin:20px 0"></div><div id=c style="height:10px;margin-top:5px"></div>`)
	wantRect(t, p, "c", 0, 30, 400, 10)

	// Negative margins add to the largest positive one.
	p = render(t, reset+`<div style="height:10px;margin-bottom:20px"></div><div id=c style="height:10px;margin-top:-5px"></div>`)
	wantRect(t, p, "c", 0, 25, 400, 10)
}

func TestFloats(t *testing.T) {
	p := render(t, reset+`<div id=l style="float:left;width:100px;height:50px"></div>
<div id=r style="float:right;width:50px;height:20px"></div>
<p id=t style="margin:0">text</p>
<div id=c style="clear:both;height:5px"></div>`)
	wantRect(t, p, "l", 0, 0, 100, 50)
	wantRect(t, p, "r", 350, 0, 50, 20)
	// The paragraph box is full width; its line is beside the floats.
	if len(byID(t, p, "t").lines) == 0 {
		t.Fatal("no lines")
	}
	if x := byID(t, p, "t").lines[0].frags[0].x; !near(x, 100) {
		t.Errorf("text starts at %v, want 100", x)
	}
	wantRect(t, p, "c", 0, 50, 400, 5)

	// Floats that do not fit go below.
	p = render(t, reset+`<div id=a style="float:left;width:300px;height:10px"></div><div id=b style="float:left;width:200px;height:10px"></div>`)
	wantRect(t, p, "b", 0, 10, 200, 10)

	// A block formatting context does not overlap floats.
	p = render(t, reset+`<div style="float:left;width:100px;height:10px"></div><div id=o style="overflow:hidden;height:10px"></div>`)
	wantRect(t, p, "o", 100, 0, 300, 10)

	// Relative positioning moves a float, but not the room it takes.
	p = render(t, reset+`<div id=a style="float:left;position:relative;top:-5px;left:3px;width:40px;height:10px"></div>
<div id=b style="float:left;width:40px;height:10px"></div><p style="margin:0"><span id=c style="float:left;position:relative;top:5px;width:40px;height:10px"></span>x</p>`)
	wantRect(t, p, "a", 3, -5, 40, 10)
	wantRect(t, p, "b", 40, 0, 40, 10)
	wantRect(t, p, "c", 80, 5, 40, 10)
}

func TestInlineLines(t *testing.T) {
	// 10 characters of 8px: 5 words of "abcd " fit 400px? Each word is 32px
	// plus 8px space; force wrapping with a narrow box.
	p := render(t, reset+`<p id=p style="width:100px;margin:0">aaaa bbbb cccc dddd</p>`)
	b := byID(t, p, "p")
	if len(b.lines) != 2 {
		t.Fatalf("%d lines, want 2", len(b.lines))
	}
	wantRect(t, p, "p", 0, 0, 100, 2*19.2)

	p = render(t, reset+`<p id=p style="text-align:center;margin:0">ab</p>`)
	if x := byID(t, p, "p").lines[0].frags[0].x; !near(x, 192) {
		t.Errorf("centered text at %v, want 192", x)
	}
	p = render(t, reset+`<p id=p style="text-align:right;margin:0">ab</p>`)
	if x := byID(t, p, "p").lines[0].frags[0].x; !near(x, 384) {
		t.Errorf("right aligned text at %v, want 384", x)
	}
	// Preformatted text keeps its line breaks.
	p = render(t, reset+`<pre id=p style="margin:0">a
b
c</pre>`)
	if n := len(byID(t, p, "p").lines); n != 3 {
		t.Errorf("pre has %d lines, want 3", n)
	}
	// nowrap does not wrap.
	p = render(t, reset+`<p id=p style="width:50px;white-space:nowrap;margin:0">aaaa bbbb cccc</p>`)
	if n := len(byID(t, p, "p").lines); n != 1 {
		t.Errorf("nowrap has %d lines, want 1", n)
	}
}

func TestInlineBlock(t *testing.T) {
	p := render(t, reset+`<div><span id=a style="display:inline-block;width:50px;height:30px"></span><span id=b style="display:inline-block;width:60px;height:10px"></span></div>`)
	ra, rb := border(t, p, "a"), border(t, p, "b")
	if !near(rb.X, ra.X+ra.W) {
		t.Errorf("b at %v, want right after a at %v", rb.X, ra.X+ra.W)
	}
	// Both sit on the baseline: their bottoms line up.
	if !near(ra.Bottom(), rb.Bottom()) {
		t.Errorf("bottoms %v and %v differ", ra.Bottom(), rb.Bottom())
	}
}

func TestTable(t *testing.T) {
	p := render(t, reset+`<table id=t style="border-spacing:0;width:300px"><tr><td id=a style="width:100px;padding:0">a<td id=b style="padding:0">b</tr>
<tr><td id=c colspan=2 style="padding:0;height:40px">c</tr></table>`)
	wantRect(t, p, "t", 0, 0, 300, 19.2+40)
	wantRect(t, p, "a", 0, 0, 100, 19.2)
	wantRect(t, p, "b", 100, 0, 200, 19.2)
	wantRect(t, p, "c", 0, 19.2, 300, 40)

	// Cells of a row have the same height.
	p = render(t, reset+`<table style="border-spacing:0"><tr><td id=a style="padding:0;height:50px">a<td id=b style="padding:0">b</table>`)
	if ha, hb := border(t, p, "a").H, border(t, p, "b").H; !near(ha, hb) || !near(ha, 50) {
		t.Errorf("cell heights %v and %v, want 50", ha, hb)
	}

	// Auto layout gives the wide content more room.
	p = render(t, reset+`<table style="border-spacing:0;width:400px"><tr><td id=a style="padding:0">a<td id=b style="padding:0">bbbbbbbbbbbbbbbbbbbb</table>`)
	if wa, wb := border(t, p, "a").W, border(t, p, "b").W; wb <= wa {
		t.Errorf("cell widths %v and %v: the long one should be wider", wa, wb)
	}
}

// A table in <center> is centred, as other blocks are, and columns with
// a percentage width make an auto table as wide as the other columns
// need for the percentage left over.
func TestTableCenterPercent(t *testing.T) {
	p := render(t, reset+`<center><form><table id=t style="border-spacing:0"><tr><td style="padding:0">aaaa</table></form></center>`)
	wantRect(t, p, "t", 184, 0, 32, 19.2)
	p = render(t, reset+`<table id=t style="border-spacing:0"><tr><td id=a width="25%" style="padding:0">a<td id=b style="padding:0">bbbbbbbbbb<td width="25%" style="padding:0">c</table>`)
	wantRect(t, p, "t", 0, 0, 160, 19.2)
	wantRect(t, p, "a", 0, 0, 40, 19.2)
	wantRect(t, p, "b", 40, 0, 80, 19.2)
	// With all the room in percentages the table takes the whole width.
	p = render(t, reset+`<table id=t style="border-spacing:0"><tr><td width="100%" style="padding:0">a<td style="padding:0">b</table>`)
	wantRect(t, p, "t", 0, 0, 400, 19.2)
}

// A hidden input is not rendered, whatever display the page gives it.
func TestHiddenInput(t *testing.T) {
	p := render(t, reset+`<style>form input{display:inline-flex;width:50px}</style><form style="display:flex"><input type=hidden><input type=HIDDEN><div id=a style="width:10px;height:10px"></div></form>`)
	wantRect(t, p, "a", 0, 0, 10, 10)
}

// A text field lines up its text with the text around it.
func TestTextFieldBaseline(t *testing.T) {
	p := render(t, reset+`<div>x<input value=y style="font-size:16px;padding:6px 1px;border:2px solid"> z</div>`)
	ys := map[string]float64{}
	for _, op := range p.Ops {
		if op.Kind == OpText {
			ys[strings.TrimSpace(op.Text)] = op.Y
		}
	}
	// The text in the field is on a whole pixel.
	if math.Abs(ys["y"]-ys["x"]) > 0.5 || ys["z"] != ys["x"] {
		t.Errorf("baselines x %v, y %v, z %v, want the same", ys["x"], ys["y"], ys["z"])
	}
}

func TestFlex(t *testing.T) {
	p := render(t, reset+`<div style="display:flex;height:50px"><div id=a style="flex:1"></div><div id=b style="flex:3"></div><div id=c style="width:40px"></div></div>`)
	wantRect(t, p, "a", 0, 0, 90, 50)
	wantRect(t, p, "b", 90, 0, 270, 50)
	wantRect(t, p, "c", 360, 0, 40, 50)

	p = render(t, reset+`<div style="display:flex;justify-content:space-between;align-items:center;height:50px"><div id=a style="width:50px;height:10px"></div><div id=b style="width:50px;height:20px"></div></div>`)
	wantRect(t, p, "a", 0, 20, 50, 10)
	wantRect(t, p, "b", 350, 15, 50, 20)

	p = render(t, reset+`<div style="display:flex;flex-direction:column"><div id=a style="height:10px"></div><div id=b style="height:20px;margin-top:5px"></div></div>`)
	wantRect(t, p, "b", 0, 15, 400, 20)

	p = render(t, reset+`<div style="display:flex;flex-wrap:wrap"><div id=a style="width:300px;height:10px"></div><div id=b style="width:300px;height:10px"></div></div>`)
	wantRect(t, p, "b", 0, 10, 300, 10)

	p = render(t, reset+`<div style="display:flex"><div id=a style="margin-left:auto;width:100px;height:10px"></div></div>`)
	wantRect(t, p, "a", 300, 0, 100, 10)

	// Items of a later line that hold an inline-flex box: a box laid out
	// again must not keep the baseline of its earlier position, or the
	// lines grow (GitHub's topic labels, issue #3).
	label := `<span style="display:inline-flex;height:24px;width:90px;align-items:center;line-height:1">x</span>`
	p = render(t, reset+`<div style="display:flex;flex-direction:column"><div style="display:flex;flex-wrap:wrap;align-items:center;gap:8px">
<a>`+label+`</a><a>`+label+`</a><a>`+label+`</a><a>`+label+`</a><a id=a5>`+label+`</a><a id=a6>`+label+`</a></div></div>`)
	wantRect(t, p, "a5", 0, 32, 90, 24)
	wantRect(t, p, "a6", 98, 32, 90, 24)

	// A shrink-to-fit flex container is wide enough for an item that
	// can grow past its narrow width to its content, but not for one
	// that cannot grow.
	p = render(t, reset+`<div style="display:flex;float:left"><div id=a style="flex:auto;width:10px"><div style="width:60px;height:10px"></div></div></div>`)
	wantRect(t, p, "a", 0, 0, 60, 10)
	p = render(t, reset+`<div style="display:flex;float:left"><div id=a style="flex:0 1 auto;width:10px"><div style="width:60px;height:10px"></div></div></div>`)
	wantRect(t, p, "a", 0, 0, 10, 10)
}

func TestGrid(t *testing.T) {
	p := render(t, reset+`<div style="display:grid;grid-template-columns:100px 1fr 1fr;gap:10px">
<div id=a style="height:10px"></div><div id=b style="height:20px"></div><div id=c></div><div id=d style="grid-column:span 2;height:5px"></div></div>`)
	wantRect(t, p, "a", 0, 0, 100, 10)
	wantRect(t, p, "b", 110, 0, 140, 20)
	wantRect(t, p, "c", 260, 0, 140, 20)
	wantRect(t, p, "d", 0, 30, 250, 5)

	// An icon that spans two rows, with a heading and a text next to it.
	p = render(t, reset+`<div style="display:grid;grid-template-columns:48px minmax(0,1fr);column-gap:10px;row-gap:4px">
<div id=i style="grid-row:span 2;height:48px"></div><div id=h style="height:20px"></div><div id=p style="height:10px"></div><div id=n style="height:5px"></div></div>`)
	wantRect(t, p, "i", 0, 0, 48, 48)
	wantRect(t, p, "h", 58, 0, 342, 20)
	wantRect(t, p, "p", 58, 31, 342, 10) // the 14px over the rows spreads over both
	wantRect(t, p, "n", 0, 52, 48, 5)

	// Minified, without white space between the tracks.
	p = render(t, reset+`<div style="display:grid;grid-template-columns:minmax(0,1fr)minmax(0,3fr)"><div id=a></div><div id=b></div></div>`)
	wantRect(t, p, "b", 100, 0, 300, 0)

	// An auto column is as wide as its content, the fr column takes the
	// rest; a percentage width refers to the grid area.
	p = render(t, reset+`<div style="display:grid;grid-template-columns:minmax(0,1fr) auto 100px"><div id=a></div><div id=b style="width:150px"></div><div><div id=c style="width:50%"></div></div></div>`)
	wantRect(t, p, "a", 0, 0, 150, 0)
	wantRect(t, p, "b", 150, 0, 150, 0)
	wantRect(t, p, "c", 300, 0, 50, 0)
}

func TestPositioning(t *testing.T) {
	p := render(t, reset+`<div id=p style="position:relative;margin:20px;height:100px">
<div id=a style="position:absolute;right:10px;bottom:10px;width:30px;height:30px"></div>
<div id=r style="position:relative;left:5px;top:5px;height:10px"></div></div>`)
	wantRect(t, p, "a", 20+360-40, 20+100-40, 30, 30)
	wantRect(t, p, "r", 25, 25, 360, 10)

	p = render(t, reset+`<div id=f style="position:fixed;bottom:0;left:0;width:10px;height:10px"></div>`)
	wantRect(t, p, "f", 0, 290, 10, 10)

	// Logical offsets and sizes; the containing block is the padding box.
	p = render(t, reset+`<section style="position:relative;margin:0 24px;padding:0 10px;height:100px"><div id=w style="position:absolute;inline-size:100%;inset-block-end:0;inset-inline:0;height:10px"></div></section>`)
	wantRect(t, p, "w", 24, 90, 352, 10)
}

func TestDisplayNone(t *testing.T) {
	p := render(t, reset+`<div style="display:none;height:100px"></div><div id=a style="height:10px"></div><noscript><div id=n style="height:10px"></div></noscript>`)
	wantRect(t, p, "a", 0, 0, 400, 10)
	// Without JavaScript the content of noscript shows.
	wantRect(t, p, "n", 0, 10, 400, 10)
}

func TestCascade(t *testing.T) {
	p := render(t, reset+`<style>
#x{width:10px} .y{width:20px !important} div{width:30px}
@media (max-width:500px){.m{height:7px}}
@media (min-width:500px){.m{height:9px}}
:root{--w:42px} .v{width:var(--w)}
</style><div id=x class=y style="width:40px;height:1px"></div><div id=m class=m></div><div id=v class=v style="height:1px"></div>`)
	wantRect(t, p, "x", 0, 0, 20, 1)
	wantRect(t, p, "m", 0, 1, 30, 7)
	wantRect(t, p, "v", 0, 8, 42, 1)
}

// TestRootOverflow: the overflow of html is the viewport's, so it must not
// cut the page at the height of the window.
func TestRootOverflow(t *testing.T) {
	p := render(t, `<style>html,body{height:100%;margin:0}html{overflow:hidden;overflow-y:auto}body{overflow:hidden;height:auto}</style><div style="height:1000px"></div><p id=end>end`)
	for _, op := range p.Ops {
		if op.Kind == OpClip && op.R.H < 1000 {
			t.Fatalf("page clipped to %+v", op.R)
		}
	}
	if p.H < 1000 {
		t.Errorf("page height %v", p.H)
	}
}

func TestLinks(t *testing.T) {
	p := render(t, reset+`<base href="http://other.example/x/"><p style="margin:0"><a href="../y?q=1#f">link</a></p>`)
	if len(p.Links) == 0 {
		t.Fatal("no links")
	}
	if got := p.Links[0].URL; got != "http://other.example/y?q=1#f" {
		t.Errorf("link %q", got)
	}
	if l := p.LinkAt(5, 5, 0, 0); l == nil {
		t.Error("no link at 5,5")
	}
	if l := p.LinkAt(300, 5, 0, 0); l != nil {
		t.Error("a link at 300,5")
	}
}

// TestHiddenLinks checks that links with visibility hidden, as in a closed
// menu over the page, take no clicks, while a visible link inside one does.
func TestHiddenLinks(t *testing.T) {
	p := render(t, reset+`<p style="margin:0"><a href="/under">under the menu</a></p>
<div style="visibility:hidden;position:absolute;top:0;left:0;width:500px;height:300px">
<a href="/menu" style="display:block;height:100px">menu</a><a href="/inline">inline</a>
<input id=q style="width:200px"><a href="/shown" style="visibility:visible;display:block">shown</a></div>`)
	if l := p.LinkAt(5, 5, 0, 0); l == nil || !strings.HasSuffix(l.URL, "/under") {
		t.Errorf("link at 5,5 is %v, want /under", l)
	}
	for _, l := range p.Links {
		if !strings.HasSuffix(l.URL, "/under") && !strings.HasSuffix(l.URL, "/shown") {
			t.Errorf("hidden link %s at %v", l.URL, l.R)
		}
	}
	if len(p.Controls) != 0 {
		t.Errorf("hidden controls: %v", p.Controls)
	}
}

func findNode(n *html.Node, id string) *html.Node {
	if n.Type == html.ElementNode && attrVal(n, "id") == id {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if f := findNode(c, id); f != nil {
			return f
		}
	}
	return nil
}

func TestFormSubmit(t *testing.T) {
	d := ParseString(`<form id=f action="search" method=get>
<input name=q value="a b">
<input type=hidden name=h value=1>
<input type=checkbox name=c value=yes checked>
<input type=checkbox name=d value=no>
<input type=radio name=r value=1><input type=radio name=r value=2 checked>
<select name=s><option>x<option selected value=y>Y</select>
<textarea name=t>line</textarea>
<input name=dis disabled value=z>
<button id=b name=go value=1>Go</button>
</form>`, "http://example.com/dir/page.html")
	form := findNode(d.Root, "f")
	s := d.Submit(form, findNode(d.Root, "b"))
	if s.Method != "GET" {
		t.Errorf("method %s", s.Method)
	}
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Path != "/dir/search" {
		t.Errorf("path %s", u.Path)
	}
	q := u.Query()
	want := map[string]string{"q": "a b", "h": "1", "c": "yes", "r": "2", "s": "y", "t": "line", "go": "1"}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s=%q, want %q (%s)", k, q.Get(k), v, s.URL)
		}
	}
	for _, k := range []string{"d", "dis"} {
		if q.Has(k) {
			t.Errorf("%s should not be sent", k)
		}
	}

	// Typed text and POST.
	d = ParseString(`<form id=f action="/post" method=post><input id=q name=q></form>`, "http://example.com/")
	d.SetValue(findNode(d.Root, "q"), "héllo & bye")
	s = d.Submit(findNode(d.Root, "f"), nil)
	if s.Method != "POST" || s.URL != "http://example.com/post" || s.ContentType != "application/x-www-form-urlencoded" {
		t.Errorf("submission %+v", s)
	}
	if !strings.Contains(string(s.Body), "q=h%C3%A9llo+%26+bye") {
		t.Errorf("body %s", s.Body)
	}
}

// An inline <svg> is drawn in its box, in the color of its text, and keeps
// the aspect ratio of its viewBox at width:100%.
func TestInlineSVG(t *testing.T) {
	p := render(t, `<div style="width:200px;color:#0000ff"><svg id=s style="width:100%;height:auto;display:block" viewBox="0 0 20 10" fill="none" stroke="currentColor" stroke-width="2"><path d="M0 5H20"/></svg></div>`)
	b := byID(t, p, "s")
	if b.w != 200 || b.h != 100 {
		t.Fatalf("svg is %vx%v", b.w, b.h)
	}
	var img image.Image
	for _, op := range p.Ops {
		if op.Kind == OpImage {
			img = op.Img
			if op.R != (Rect{b.x, b.y, 200, 100}) {
				t.Errorf("drawn at %v", op.R)
			}
		}
	}
	if img == nil {
		t.Fatal("the svg is not drawn")
	}
	if r, g, bl, _ := img.At(100, 50).RGBA(); r != 0 || g != 0 || bl < 0xf000 {
		t.Errorf("middle of the line: %v %v %v", r, g, bl)
	}
}

// A block in a relatively positioned inline moves with it, but the
// inline, not the block, is the containing block of the absolutely
// positioned boxes in it (tailwindcss.com: the line numbers of code).
func TestAbsInBlockInRelativeInline(t *testing.T) {
	d := ParseString(`<!DOCTYPE html><style>code{position:relative}.line{display:block;margin-left:36px}.n{position:absolute;left:0;width:24px}</style>`+
		`<pre style="margin:0;padding-left:10px"><code><span class=line><span class=n id=n>1</span>abc</span></code></pre>`, "http://x/")
	p := d.Render(fakeFonts{}, 400, 200, 1)
	if n := byID(t, p, "n"); n.x != 18 {
		t.Errorf("number at %v, want 18", n.x)
	}
}
