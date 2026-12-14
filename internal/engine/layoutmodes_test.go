package engine

import "testing"

// The rows of a vertical table go along its block axis, and a cell in
// another writing mode than its table has lines of its own.
func TestVerticalTables(t *testing.T) {
	p := render(t, reset+`<style>table{border-spacing:0} td{padding:0}</style>
<table id=t style="writing-mode:vertical-rl">
<tr><td id=a style="width:30px;height:40px"><td id=b style="height:50px">
<tr><td id=c style="width:20px"><td id=d></table>`)
	wantRect(t, p, "t", 0, 0, 50, 90)
	wantRect(t, p, "a", 20, 0, 30, 40)
	wantRect(t, p, "b", 20, 40, 30, 50)
	wantRect(t, p, "c", 0, 0, 20, 40)
	wantRect(t, p, "d", 0, 40, 20, 50)

	p = render(t, reset+`<style>table{border-spacing:0} td{padding:0}</style>
<table id=t><tr><td id=a style="writing-mode:vertical-rl;line-height:20px">AB<br>CD
<td id=b style="width:50px;height:60px"></table>`)
	wantRect(t, p, "t", 0, 0, 90, 60)
	wantRect(t, p, "a", 0, 0, 40, 60)
}

// An item whose lines run across those of its flex container is as wide as
// its lines need.
func TestFlexOrthogonal(t *testing.T) {
	p := render(t, reset+`<div style="display:flex;height:100px">
<div id=a style="writing-mode:vertical-rl;line-height:20px">AB<br>CD</div><div id=b style="flex:1"></div></div>`)
	wantRect(t, p, "a", 0, 0, 40, 100)
	wantRect(t, p, "b", 40, 0, 360, 100)
}

// An item whose lines run across those of its grid is broken to the height
// of its row, which makes its column wider.
func TestGridOrthogonal(t *testing.T) {
	p := render(t, reset+`<div id=g style="display:inline-grid;grid-template-rows:40px;vertical-align:top">
<div id=a style="writing-mode:vertical-rl;line-height:20px">AAAA BBBB</div></div>`)
	wantRect(t, p, "g", 0, 0, 40, 40)
	wantRect(t, p, "a", 0, 0, 40, 40)
}

// The items of a column line up by the baselines of their vertical lines
// with justify-self, those that start on the other side in a group of
// their own there.
func TestGridColumnBaselines(t *testing.T) {
	p := render(t, reset+`<style>#g>*{writing-mode:vertical-rl;line-height:20px;height:20px}</style>
<div id=g style="display:grid;width:100px;grid-template-columns:100px;justify-items:baseline">
<div id=a>A</div><div id=b style="padding-right:10px">B</div>
<div id=c style="writing-mode:vertical-lr">C</div></div>`)
	wantRect(t, p, "a", 70, 0, 20, 20)
	wantRect(t, p, "b", 70, 20, 30, 20)
	wantRect(t, p, "c", 0, 40, 20, 20)
}

// The room that lines up the content of an item makes the item larger.
func TestGridContentBaseline(t *testing.T) {
	p := render(t, reset+`<style>#g>*{align-content:baseline;line-height:20px}</style>
<div id=g style="display:grid;grid-template-columns:50px 50px 50px;align-items:start">
<div id=a style="padding-top:10px">A</div><div id=b>B</div><div id=c style="height:20px">C</div></div>`)
	wantRect(t, p, "a", 0, 0, 50, 30)
	wantRect(t, p, "b", 50, 0, 50, 30)
	wantRect(t, p, "c", 100, 0, 50, 20)
}

// The empty tracks at the edges of a subgrid have its padding.
func TestSubgridEmptyEdge(t *testing.T) {
	p := render(t, reset+`<div style="display:grid;grid-template-rows:auto auto auto">
<div style="display:grid;grid-template-rows:subgrid;grid-row:span 3;grid-column:1;padding-bottom:6px"><div style="height:10px"></div></div>
<div id=a style="grid-area:1/2"></div><div id=b style="grid-area:2/2"></div><div id=c style="grid-area:3/2"></div></div>`)
	for id, h := range map[string]float64{"a": 10, "b": 0, "c": 6} {
		if got := border(t, p, id).H; !near(got, h) {
			t.Errorf("row of #%s is %v high, want %v", id, got, h)
		}
	}
}

// The annotation of a ruby is on the over side of the line, the right one
// in both vertical writing modes, and the left one in sideways-lr.
func TestVerticalRubySide(t *testing.T) {
	for mode, right := range map[string]bool{"vertical-rl": true, "vertical-lr": true, "sideways-lr": false} {
		p := render(t, reset+`<div style="writing-mode:`+mode+`"><ruby id=r>AB<rt>c</ruby></div>`)
		var col *Box
		var walk func(b *Box)
		walk = func(b *Box) {
			if b.rubyCol {
				col = b
			}
			for _, k := range b.kids {
				walk(k)
			}
		}
		walk(p.boxes)
		if col == nil || len(col.kids) != 2 {
			t.Fatalf("%s: no ruby column with an annotation", mode)
		}
		if base, anno := col.kids[0], col.kids[1]; (anno.x > base.x) != right {
			t.Errorf("%s: the annotation is at %v, its base at %v", mode, anno.x, base.x)
		}
	}
}

// A click on a range input sets its value to what the middle of the thumb
// has there, along the lines of its writing mode.
func TestRangeClick(t *testing.T) {
	for _, c := range []struct {
		style string
		x, y  float64 // where is clicked, as parts of the control
		want  string
	}{
		{"", 0, 0.5, "10"},
		{"", 1, 0.5, "20"},
		{"", 0.5, 0.5, "15"},
		{"direction:rtl", 0, 0.5, "20"},
		{"writing-mode:vertical-lr", 0.5, 1, "20"},
		{"writing-mode:vertical-lr;direction:rtl", 0.5, 1, "10"},
	} {
		p := render(t, reset+`<form id=f><input id=r name=r type=range min=10 max=20 style="`+c.style+`"></form>`)
		if len(p.Controls) != 1 {
			t.Fatalf("%s: %d controls", c.style, len(p.Controls))
		}
		k := &p.Controls[0]
		p.Doc.SetRangeAt(k, k.Content.X+c.x*k.Content.W, k.Content.Y+c.y*k.Content.H)
		s := p.Doc.Submit(findNode(p.Doc.Root, "f"), nil)
		if s == nil || s.URL != "http://example.com/dir/page.html?r="+c.want {
			t.Errorf("%s: click at %v,%v submits %+v, want r=%s", c.style, c.x, c.y, s, c.want)
		}
	}
}
