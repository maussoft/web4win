package ui

import (
	"fmt"
	"image"
	"testing"

	"github.com/maussoft/web4win/internal/engine"
)

type testFont struct{}

func (testFont) Ascent() float64        { return 12 }
func (testFont) Descent() float64       { return 4 }
func (testFont) LineHeight() float64    { return 18 }
func (testFont) Width(s string) float64 { return float64(8 * len(s)) }

func TestVisibleOps(t *testing.T) {
	text := func(name string, y float64) engine.Op {
		return engine.Op{Kind: engine.OpText, Text: name, Y: y, Font: testFont{}}
	}
	fill := func(y, h float64) engine.Op {
		return engine.Op{Kind: engine.OpFill, R: engine.Rect{Y: y, W: 10, H: h}}
	}
	clip, unclip := engine.Op{Kind: engine.OpClip}, engine.Op{Kind: engine.OpUnclip}
	layer, end := engine.Op{Kind: engine.OpLayer, Width: 0.5}, engine.Op{Kind: engine.OpLayerEnd}
	blur := engine.Op{Kind: engine.OpLayer, Width: 1, Radius: 20}
	fixed := fill(0, 10)
	fixed.Fixed = true
	for _, c := range []struct {
		name string
		ops  []engine.Op
		want []int
	}{
		{"rows", []engine.Op{fill(0, 900), fill(0, 1100), fill(1500, 10), fill(2100, 10), fixed, text("a", 900), text("b", 1500), text("c", 2100)}, []int{1, 2, 4, 6}},
		{"empty groups", []engine.Op{clip, layer, text("a", 10), end, unclip, clip, layer, text("a", 1500), end, unclip}, []int{5, 6, 7, 8, 9}},
		{"room in a blurred layer", []engine.Op{blur, fill(850, 10), fill(100, 10), end, fill(850, 10)}, []int{0, 1, 3}},
		{"unbalanced", []engine.Op{unclip, text("a", 1500), clip}, []int{0, 1, 2}},
	} {
		got := visibleOps(c.ops, 1000, 1000)
		var want []engine.Op
		for _, i := range c.want {
			want = append(want, c.ops[i])
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: got %v, want %v", c.name, got, want)
		}
	}
}

func TestVisibleParts(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 100, 80))
	for y := range 80 {
		for x := range 100 {
			if x < 6 || x >= 92 || y < 4 || y >= 70 || x+y < 14 {
				m.Pix[m.PixOffset(x, y)+3] = 9
			}
		}
	}
	parts := visibleParts(m)
	if len(parts) != 4 {
		t.Fatalf("parts %v, want 4", parts)
	}
	area := 0
	for i, r := range parts {
		area += r.Dx() * r.Dy()
		for _, q := range parts[:i] {
			if !q.Intersect(r).Empty() {
				t.Errorf("%v and %v overlap", q, r)
			}
		}
	}
	if area > 100*80/2 {
		t.Errorf("%d pixels are drawn", area)
	}
	for y := range 80 {
		for x := range 100 {
			in := false
			for _, r := range parts {
				in = in || image.Pt(x, y).In(r)
			}
			if !in && m.Pix[m.PixOffset(x, y)+3] != 0 {
				t.Fatalf("the pixel at %d,%d is in no part", x, y)
			}
		}
	}
	m.Pix[m.PixOffset(50, 40)+3] = 1
	if parts := visibleParts(m); len(parts) != 1 || parts[0] != m.Rect {
		t.Errorf("parts %v of an image with a middle", parts)
	}
}

func TestSteadyRows(t *testing.T) {
	outer := roundRectFigure(10, 10, 110, 210, 12)
	inner := reversed(roundRectFigure(14, 20, 106, 206, 8))
	r := outer.bounds()
	y0, y1 := steadyRows([]figure{outer, inner}, r)
	if y0 != 28 || y1 != 198 {
		t.Errorf("rows %d to %d, want 28 to 198", y0, y1)
	}
	var c coverage
	cov := c.rasterize([]figure{outer, inner}, r)
	w := r.Dx()
	first := cov[(y0-r.Min.Y)*w:][:w]
	for y := y0; y < y1; y++ {
		if string(cov[(y-r.Min.Y)*w:][:w]) != string(first) {
			t.Fatalf("row %d differs from row %d", y, y0)
		}
	}
	// An edge that slants has no steady rows.
	if y0, y1 := steadyRows([]figure{{{0, 0}, {50, 100}, {0, 100}}}, image.Rect(0, 0, 50, 100)); y0 != y1 {
		t.Errorf("rows %d to %d of a triangle", y0, y1)
	}
}
