//go:build windows

package ui

import (
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"slices"
	"testing"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/image/font/gofont/goregular"
)

// withTables returns the font data with more tables.
func withTables(data []byte, more map[string][]byte) []byte {
	be := binary.BigEndian
	tabs := map[string][]byte{}
	for i := range int(be.Uint16(data[4:])) {
		e := data[12+16*i:]
		tabs[string(e[:4])] = data[be.Uint32(e[8:]):][:be.Uint32(e[12:])]
	}
	for k, v := range more {
		tabs[k] = v
	}
	var tags []string
	for k := range tabs {
		tags = append(tags, k)
	}
	slices.Sort(tags)
	out := append([]byte{}, data[:4]...)
	n := uint16(len(tags))
	log := uint16(math.Log2(float64(n)))
	for _, v := range []uint16{n, 16 << log, log, 16*n - 16<<log} {
		out = be.AppendUint16(out, v)
	}
	out = append(out, make([]byte, 16*len(tags))...)
	for i, k := range tags {
		t := append([]byte{}, tabs[k]...)
		size := len(t)
		for len(t)%4 != 0 {
			t = append(t, 0)
		}
		sum := uint32(0)
		for j := 0; j < len(t); j += 4 {
			sum += be.Uint32(t[j:])
		}
		e := out[12+16*i:]
		copy(e, k)
		be.PutUint32(e[4:], sum)
		be.PutUint32(e[8:], uint32(len(out)))
		be.PutUint32(e[12:], uint32(size))
		out = append(out, t...)
	}
	return out
}

func u16s(v ...uint16) []byte {
	var b []byte
	for _, x := range v {
		b = binary.BigEndian.AppendUint16(b, x)
	}
	return b
}

// TestVerticalGlyphs checks that upright characters are drawn with the
// glyphs that the feature vert gives, and measured by vhea and vmtx.
func TestVerticalGlyphs(t *testing.T) {
	fonts := newGDIFonts()
	find := func(data []byte, feats string) *gdiFont {
		w := &engine.WebFont{Data: data, Ascent: -1, Descent: -1, LineGap: -1}
		return fonts.Font(engine.FontDesc{Family: []string{"x"}, Size: 64, Weight: 400, Features: feats, Web: [][]*engine.WebFont{{w}}}).(*gdiFont)
	}
	plain := find(goregular.TTF, "")
	a, okA := plain.glyph('A')
	g, okG := plain.glyph('g')
	if !okA || !okG {
		t.Fatal("no glyphs")
	}
	if _, ok := plain.glyph('漢'); ok {
		t.Error("the Go font has an ideograph")
	}
	numGlyphs := int(binary.BigEndian.Uint16(fontTable(fonts.dc, "maxp")[4:]))
	vmtx := u16s(1536, 100)
	for range numGlyphs - 1 {
		vmtx = append(vmtx, u16s(100)...)
	}
	vhea := append(u16s(1, 0), make([]byte, 32)...)
	binary.BigEndian.PutUint16(vhea[34:], 1)
	data := withTables(goregular.TTF, map[string][]byte{
		"vhea": vhea,
		"vmtx": vmtx,
		"GSUB": u16s(1, 0, 10, 30, 44,
			1, 0x4446, 0x4c54, 8, 4, 0, 0, 0xffff, 1, 0, // DFLT
			1, 0x7665, 0x7274, 8, 0, 1, 0, // vert
			1, 4, 1, 0, 1, 8, // a lookup of type 1
			1, 6, g-a, 1, 1, a), // A to g
	})
	f := find(data, "")
	if !f.SubstitutesAll("A", "vert") || f.SubstitutesAll("B", "vert") || f.SubstitutesAll("A", "sups") {
		t.Errorf("the substitutions are %v", f.vertical().glyphs)
	}
	up := find(data, "liga=0,vert=1")
	if up == f || !up.upright || f.upright {
		t.Fatal("no font for upright characters")
	}
	if got, want := up.Width("A"), f.Width("g"); got != want || f.Width("A") == want {
		t.Errorf("the width is %v, want %v", got, want)
	}
	op := func(f *gdiFont, s string) image.Rectangle {
		return ink(paintOps(t, []engine.Op{{Kind: engine.OpText, X: 10, Y: 70, Text: s, Font: f, Color: css.Color{A: 255}}}, 100, 100), image.Rect(0, 0, 100, 100))
	}
	if got, want := op(up, "A"), op(f, "g"); got != want || got.Empty() {
		t.Errorf("drawn in %v, want %v", got, want)
	}
	if got, want := op(up, "B"), op(f, "B"); got != want || got.Empty() {
		t.Errorf("a character without another glyph is drawn in %v, want %v", got, want)
	}
	// An advance of 1536/2048 em, and the top of the glyph, which is at the
	// height of an H, 100/2048 em below the start of it.
	adv, base := up.Upright("H")
	h := op(f, "H")
	if want := float64(70-h.Min.Y) + 100*64/2048.0; adv != 48 || math.Abs(base-want) > 1.5 {
		t.Errorf("an advance of %v with the baseline at %v, want 48 and %v", adv, base, want)
	}
	if adv, base := find(goregular.TTF, "vert=1").Upright("H"); adv != plain.asc+plain.desc || base != plain.asc {
		t.Errorf("without vertical metrics %v and %v", adv, base)
	}
}

// TestVerticalText checks vertical text with a font that has East Asian
// characters, when there is one: the corner bracket is at the bottom of its
// em and turned, the full stop at the top right.
func TestVerticalText(t *testing.T) {
	fonts := newGDIFonts()
	name := ""
	for _, n := range cjkNames("ja") {
		if fonts.HasLocal(n) {
			name = n
			break
		}
	}
	if name == "" {
		t.Skip("no font with East Asian characters")
	}
	for _, family := range []string{name, "sans-serif"} {
		m := paintPage(t, fonts, `<!DOCTYPE html><style>body{margin:0}div{position:absolute;top:0;left:0;writing-mode:vertical-rl;font:50px/100px `+family+`}</style>
<div lang=ja>「日。縦</div>`, 100, 220)
		cell := func(i int) image.Rectangle {
			r := ink(m, image.Rect(0, i*50, 100, i*50+50))
			return r.Sub(image.Pt(25, i*50))
		}
		for i, want := range []image.Rectangle{image.Rect(10, 30, 50, 50), image.Rect(5, 0, 45, 50), image.Rect(28, 0, 50, 22), image.Rect(0, 0, 50, 50)} {
			if r := cell(i); r.Empty() || !r.In(want.Inset(-1)) {
				t.Errorf("%s: character %d is in %v, want it in %v", family, i, r, want)
			}
		}
		if px := m.RGBAAt(0, 0); px != (color.RGBA{255, 255, 255, 255}) {
			t.Errorf("%v in the corner", px)
		}
	}
}
