package svg

import (
	"image/color"
	"testing"
)

// TestNestedClip checks that an element clipped in a clipped group is
// clipped by both, and keeps the fill it inherits.
func TestNestedClip(t *testing.T) {
	src := `<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40">
<clipPath id="a"><rect width="30" height="30"/></clipPath>
<clipPath id="b"><rect x="10" y="10" width="30" height="30"/></clipPath>
<g fill="green"><g clip-path="url(#b)"><rect width="40" height="40" clip-path="url(#a)"/></g></g></svg>`
	img, err := Render(src, 40, 40, color.RGBA{A: 255})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		x, y  int
		inked bool
	}{{20, 20, true}, {5, 20, false}, {35, 20, false}, {20, 5, false}, {20, 35, false}} {
		px := img.RGBAAt(c.x, c.y)
		if inked := px.A > 0; inked != c.inked {
			t.Errorf("at %d,%d: %v, want inked %v", c.x, c.y, px, c.inked)
		}
		if c.inked && (px.G < 100 || px.R > 0) {
			t.Errorf("at %d,%d: %v, want green", c.x, c.y, px)
		}
	}
}
