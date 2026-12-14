package webfont

import (
	"bytes"
	"os"
	"testing"

	tsfont "github.com/go-text/typesetting/font"
)

// TestInstance checks the glyph, the advance and the weight of a variable
// font, whose bar is 100 wide at its default weight of 300 and 300 at 700,
// at weights within and past its axis.
func TestInstance(t *testing.T) {
	data, err := os.ReadFile("testdata/bar-var.ttf")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		wght          float64
		right, weight int
	}{{300, 150, 300}, {500, 250, 500}, {700, 350, 700}, {900, 350, 700}} {
		out, ok := Instance(data, []Axis{{"wght", c.wght}, {"opsz", 12}})
		if !ok {
			t.Fatalf("%v: not made", c.wght)
		}
		if Table(out, "fvar") != nil || Table(out, "gvar") != nil {
			t.Errorf("%v: still variable", c.wght)
		}
		if sum := checksum(out); sum != 0xb1b0afba {
			t.Errorf("%v: checksum %x", c.wght, sum)
		}
		if w := ReadInfo(out).Weight; w != c.weight {
			t.Errorf("%v: weight %d, want %d", c.wght, w, c.weight)
		}
		face, err := tsfont.ParseTTF(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		gid, _ := face.NominalGlyph('I')
		e, _ := face.GlyphExtents(gid)
		if got := int(e.XBearing + e.Width); e.XBearing != 50 || got != c.right {
			t.Errorf("%v: the bar goes from %v to %v, want 50 to %d", c.wght, e.XBearing, got, c.right)
		}
		if adv := int(face.HorizontalAdvance(gid)); adv != c.right+50 {
			t.Errorf("%v: advance %d, want %d", c.wght, adv, c.right+50)
		}
	}
	if got := AxesOf(data, []Axis{{"wght", 500}, {"opsz", 12}}); len(got) != 1 || got[0].Tag != "wght" {
		t.Errorf("axes %v", got)
	}
	ttf, _ := os.ReadFile("testdata/go.ttf")
	if _, ok := Instance(ttf, []Axis{{"wght", 700}}); ok {
		t.Error("made an instance of a font that is not variable")
	}
}
