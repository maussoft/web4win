package engine

import (
	"slices"
	"testing"

	"github.com/maussoft/web4win/internal/css"
)

// A srcdoc document is laid out in the content box of its iframe, with
// the size of that box as its viewport.
func TestSrcdocFrame(t *testing.T) {
	p := render(t, `<!doctype html><body style="margin:0"><iframe style="border:5px solid; width:200px; height:100px"
		srcdoc="<body style='margin:0;background:lime'><div style='width:50vw;height:10px;background:blue'></div>"></iframe>`)
	var canvas, div bool
	for _, op := range p.Ops {
		if op.Kind != OpFill {
			continue
		}
		switch op.Color {
		case css.Color{G: 255, A: 255}:
			canvas = op.R == Rect{5, 5, 200, 100}
		case css.Color{B: 255, A: 255}:
			div = op.R == Rect{5, 5, 100, 10}
		}
	}
	if !canvas || !div {
		t.Errorf("canvas %v, div %v: %+v", canvas, div, p.Ops)
	}
}

// The frames are asked for by URL and their documents handed in, with
// the images they ask for in turn.
func TestFrameRequests(t *testing.T) {
	d := ParseString(`<iframe src="a.html"></iframe><frame src="b.html"><object data="c.html"></object><object data="d.png"></object><iframe src="about:blank"></iframe>`, "http://example.com/")
	got := d.FrameRequests()
	want := []string{"http://example.com/a.html", "http://example.com/c.html"}
	if !slices.Equal(got, want) {
		t.Fatalf("requests %q, want %q", got, want)
	}
	d.SetFrame(want[0], ParseString(`<img src="i.png">`, want[0]))
	d.SetFrame(want[1], nil)
	if r := d.FrameRequests(); len(r) != 0 {
		t.Errorf("requests %q after loading", r)
	}
	d.Render(fakeFonts{}, 400, 300, 1)
	if r := d.ImageRequests(); !slices.Contains(r, "http://example.com/i.png") {
		t.Errorf("image requests %q, want the image of the frame", r)
	}
}

func TestDimensionPixels(t *testing.T) {
	for _, c := range []struct {
		list  string
		avail float64
		want  []float64
	}{
		{"", 100, []float64{100}},
		{"20,*", 100, []float64{20, 80}},
		{"25%,2*,*", 200, []float64{50, 100, 50}},
		{"4294967227%,*", 100, []float64{100, 0}},
		{"4294967227,*", 100, []float64{100, 0}},
		{"30,10", 80, []float64{60, 20}},
	} {
		if got := dimensionPixels(parseDimensionList(c.list), c.avail); !slices.Equal(got, c.want) {
			t.Errorf("%q in %v: %v, want %v", c.list, c.avail, got, c.want)
		}
	}
}
