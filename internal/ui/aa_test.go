package ui

import (
	"image"
	"math"
	"testing"
)

func area(cov []byte) float64 {
	a := 0.0
	for _, v := range cov {
		a += float64(v) / 255
	}
	return a
}

func TestCoverageEllipse(t *testing.T) {
	var c coverage
	f := ellipseFigure(10, 10, 110, 70)
	got := area(c.rasterize([]figure{f}, f.bounds()))
	want := math.Pi * 50 * 30
	if math.Abs(got-want) > want*0.005 {
		t.Errorf("area %v, want %v", got, want)
	}
	// Antialiased: some pixels on the edge are partly covered.
	partial := 0
	for _, v := range c.rasterize([]figure{f}, f.bounds()) {
		if v > 0 && v < 255 {
			partial++
		}
	}
	if partial < 100 {
		t.Errorf("%d partly covered pixels", partial)
	}
}

func TestCoverageHole(t *testing.T) {
	var c coverage
	outer := roundRectFigure(0, 0, 100, 60, 12)
	inner := reversed(roundRectFigure(4, 4, 96, 56, 8))
	got := area(c.rasterize([]figure{outer, inner}, outer.bounds()))
	ring := func(w, h, r float64) float64 { return w*h - (4-math.Pi)*r*r }
	want := ring(100, 60, 12) - ring(92, 52, 8)
	if math.Abs(got-want) > 2 {
		t.Errorf("area %v, want %v", got, want)
	}
}

// A part of a shape is the same as that part of the whole shape, also
// when the shape reaches far outside it.
func TestCoverageClipped(t *testing.T) {
	var c coverage
	f := ellipseFigure(-5000, -3000, 5000, 3000)
	full := image.Rect(4900, -200, 5010, -100)
	got := append([]byte(nil), c.rasterize([]figure{f}, full)...)
	part := image.Rect(4950, -180, 4990, -150)
	sub := c.rasterize([]figure{f}, part)
	for y := 0; y < part.Dy(); y++ {
		for x := 0; x < part.Dx(); x++ {
			a := got[(y+part.Min.Y-full.Min.Y)*full.Dx()+x+part.Min.X-full.Min.X]
			b := sub[y*part.Dx()+x]
			if d := int(a) - int(b); d < -1 || d > 1 {
				t.Fatalf("pixel %d,%d: %d in the whole, %d in the part", x, y, a, b)
			}
		}
	}
}
