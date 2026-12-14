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

func TestEdges(t *testing.T) {
	var c coverage
	for name, tc := range map[string]struct {
		f    figure
		most int // pixels in the parts
	}{
		"rounded box":        {roundRectFigure(10, 10, 110, 210, 12), 4 * 13 * 13},
		"box between pixels": {roundRectFigure(10.5, 10, 110, 210, 0), 200},
		"circle":             {ellipseFigure(10, 10, 110, 110), 100 * 100},
		"outside":            {roundRectFigure(-100, -100, 300, 300, 5), 0},
	} {
		r := tc.f.bounds().Intersect(image.Rect(0, 0, 150, 250))
		cov := append([]byte{}, c.rasterize([]figure{tc.f}, r)...)
		n := 0
		for _, e := range c.edges(tc.f, r) {
			for y := e.r.Min.Y; y < e.r.Max.Y; y++ {
				for x := e.r.Min.X; x < e.r.Max.X; x++ {
					i := (y-r.Min.Y)*r.Dx() + x - r.Min.X
					if got := e.cov[((y-e.r.Min.Y)*e.r.Dx()+x-e.r.Min.X)%len(e.cov)]; int(got)-int(cov[i]) > 1 || int(cov[i])-int(got) > 1 { // rounded
						t.Fatalf("%s: %d at %d,%d, want %d", name, got, x, y, cov[i])
					}
					cov[i] = 255
					n++
				}
			}
		}
		for i, v := range cov {
			if v != 255 {
				t.Fatalf("%s: the pixel at %d,%d is in no part", name, r.Min.X+i%r.Dx(), r.Min.Y+i/r.Dx())
			}
		}
		if n > tc.most {
			t.Errorf("%s: %d pixels in the parts, want at most %d", name, n, tc.most)
		}
	}
}
