package raster

import (
	"image"
	"image/color"
	"testing"
)

// The narrower image keeps the column it is scaled about.
func TestNarrower(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 12, 1))
	for x := 4; x < 12; x++ {
		m.SetRGBA(x, 0, color.RGBA{A: 255})
	}
	for _, nearest := range []bool{false, true} {
		out := narrower(m, 4, 0.5, nearest)
		if out.Rect.Dx() != 8 {
			t.Fatalf("width %d, want 8", out.Rect.Dx())
		}
		for x := range 8 {
			if a := out.RGBAAt(x, 0).A; (a == 255) != (x >= 4) {
				t.Errorf("nearest %v: column %d has alpha %d", nearest, x, a)
			}
		}
	}
}
