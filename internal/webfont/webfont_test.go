package webfont

import (
	"os"
	"reflect"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// TestDecode decodes the same font as WOFF and WOFF2, with and without
// the transform of hmtx, and compares the glyphs with the TrueType file.
func TestDecode(t *testing.T) {
	ttf, err := os.ReadFile("testdata/go.ttf")
	if err != nil {
		t.Fatal(err)
	}
	want, err := sfnt.Parse(ttf)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"go.ttf", "go.woff", "go.woff2", "go-hmtx.woff2"} {
		data, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		out, err := Decode(data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got, err := sfnt.Parse(out)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got.NumGlyphs() != want.NumGlyphs() {
			t.Errorf("%s: %d glyphs, want %d", name, got.NumGlyphs(), want.NumGlyphs())
			continue
		}
		var b1, b2 sfnt.Buffer
		ppem := fixed.I(1000)
		for i := range want.NumGlyphs() {
			x := sfnt.GlyphIndex(i)
			s1, err1 := want.LoadGlyph(&b1, x, ppem, nil)
			s2, err2 := got.LoadGlyph(&b2, x, ppem, nil)
			if (err1 == nil) != (err2 == nil) || !reflect.DeepEqual(s1, s2) {
				t.Errorf("%s: glyph %d differs: %v %v", name, i, err1, err2)
			}
			a1, _ := want.GlyphAdvance(&b1, x, ppem, font.HintingNone)
			a2, _ := got.GlyphAdvance(&b2, x, ppem, font.HintingNone)
			if a1 != a2 {
				t.Errorf("%s: advance of glyph %d is %v, want %v", name, i, a2, a1)
			}
		}
	}
	renamed, err := Rename(ttf, "web4win-font-1")
	if err != nil {
		t.Fatal(err)
	}
	f, err := sfnt.Parse(renamed)
	if err != nil {
		t.Fatal(err)
	}
	if name, err := f.Name(nil, sfnt.NameIDFamily); err != nil || name != "web4win-font-1" {
		t.Errorf("renamed to %q, %v", name, err)
	}
	if f.NumGlyphs() != want.NumGlyphs() {
		t.Error("the renamed font lost glyphs")
	}
	for _, id := range []sfnt.NameID{sfnt.NameIDSubfamily, sfnt.NameIDUniqueIdentifier, sfnt.NameIDFull, sfnt.NameIDPostScript} {
		if name, err := f.Name(nil, id); err != nil || name == "" {
			t.Errorf("the renamed font has no name %d: %v", id, err)
		}
	}
	// The checksum of the whole file, with the adjustment in head, is
	// the magic number of the format.
	if sum := checksum(renamed); sum != 0xb1b0afba {
		t.Errorf("the checksum of the renamed font is %#x", sum)
	}
	for i := range int(renamed[4])<<8 | int(renamed[5]) {
		rec := renamed[12+16*i:]
		tag := string(rec[:4])
		data := append([]byte(nil), Table(renamed, tag)...)
		if tag == "head" {
			data[8], data[9], data[10], data[11] = 0, 0, 0, 0
		}
		if got, want := uint32(rec[4])<<24|uint32(rec[5])<<16|uint32(rec[6])<<8|uint32(rec[7]), checksum(data); got != want {
			t.Errorf("the checksum of %s is %#x, want %#x", tag, got, want)
		}
	}
	if _, err := Decode([]byte("wOF2 not really a font file at all")); err == nil {
		t.Error("a broken file decodes")
	}
}
