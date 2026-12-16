package raster

import (
	"image"
	"math"
	"testing"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/image/vector"
)

// TestGlyphsMatchText draws the outlines that Glyphs gives and compares
// them with the text that the painter draws: they cover the same pixels,
// but for the hinting of the painter.
func TestGlyphsMatchText(t *testing.T) {
	fs := &Fonts{}
	for _, c := range []struct {
		text    string
		spacing float64
		italic  bool
		weight  int
	}{
		{"Invoice 2026-042, total € 1.234,50", 0, false, 400},
		{"Letter spacing", 3, false, 400},
		{"Bold italic AVATAR", 0, true, 700},
	} {
		f := fs.Font(engine.FontDesc{Family: []string{"sans-serif"}, Size: 40, Weight: c.weight, Italic: c.italic})
		op := engine.Op{Kind: engine.OpText, X: 10.3, Y: 60, Text: c.text, Font: f, Color: css.Color{A: 255}, Spacing: c.spacing}
		w, h := 1200, 90
		want := PaintArea([]engine.Op{op}, image.Rect(0, 0, w, h), 0, 0)
		glyphs := f.(*Font).Glyphs(op)
		if len(glyphs) == 0 {
			t.Fatalf("%q: no glyphs", c.text)
		}
		z := vector.NewRasterizer(w, h)
		for _, g := range glyphs {
			var cx, cy float32
			for _, s := range g.Path {
				pt := func(i int) (float32, float32) { return float32(g.X + s.P[2*i]), float32(g.Y + s.P[2*i+1]) }
				switch s.Op {
				case 'M':
					z.ClosePath()
					cx, cy = pt(0)
					z.MoveTo(cx, cy)
				case 'L':
					z.LineTo(pt(0))
				case 'Q':
					x0, y0 := pt(0)
					x1, y1 := pt(1)
					z.QuadTo(x0, y0, x1, y1)
				case 'C':
					x0, y0 := pt(0)
					x1, y1 := pt(1)
					x2, y2 := pt(2)
					z.CubeTo(x0, y0, x1, y1, x2, y2)
				}
			}
			z.ClosePath()
		}
		got := image.NewAlpha(image.Rect(0, 0, w, h))
		z.Draw(got, got.Bounds(), image.Opaque, image.Point{})
		var both, either float64
		for i := range got.Pix {
			a, b := float64(want.Pix[4*i+3])/255, float64(got.Pix[i])/255
			both += math.Min(a, b)
			either += math.Max(a, b)
		}
		if iou := both / either; iou < 0.97 {
			t.Errorf("%q: the outlines cover %.2f of what the text does", c.text, iou)
		}
	}
}
