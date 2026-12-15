//go:build windows

package ui

import (
	"encoding/binary"
	"math"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/font/opentype/tables"
	"github.com/maussoft/web4win/internal/engine"
)

// The glyphs of vertical text. GDI only has vertical text as that of the
// fonts whose names start with @, with the glyphs on their sides and no
// word of their metrics, so the tables of the font are read here: GSUB has
// the glyphs that punctuation has in vertical text, and vhea, vmtx and VORG
// the advances down and the origins.

// vertTables are the tables of a font for vertical text.
type vertTables struct {
	glyphs  map[uint16]uint16 // the glyphs for vertical text, by the usual ones
	metrics tables.Hmtx       // vmtx: the advances and the space above each glyph
	origins *tables.VORG
	upem    float64
}

const etoGlyphIndex = 0x10 // ETO_GLYPH_INDEX

// fontTable returns the table tag of the font selected in dc, or nil.
func fontTable(dc uintptr, tag string) []byte {
	t := uintptr(binary.LittleEndian.Uint32([]byte(tag)))
	n, _, _ := procGetFontData.Call(dc, t, 0, 0, 0)
	if uint32(n) == 0xffffffff || n == 0 {
		return nil
	}
	b := make([]byte, n)
	if m, _, _ := procGetFontData.Call(dc, t, 0, uintptr(unsafe.Pointer(&b[0])), n); m != n {
		return nil
	}
	return b
}

// vertical returns the tables of f, read once for all its sizes.
func (f *gdiFont) vertical() *vertTables {
	lf := f.lf
	lf.Height = 0
	if v, ok := f.fs.verticals[lf]; ok {
		return v
	}
	v := &vertTables{}
	if f.fs.verticals == nil {
		f.fs.verticals = map[logFont]*vertTables{}
	}
	f.fs.verticals[lf] = v
	f.fs.selectFont(f.h)
	dc := f.fs.dc
	v.glyphs = vertGlyphs(fontTable(dc, "GSUB"))
	head, maxp := fontTable(dc, "head"), fontTable(dc, "maxp")
	if len(head) < 20 || len(maxp) < 6 {
		return v
	}
	v.upem = float64(binary.BigEndian.Uint16(head[18:]))
	vhea, _, err := tables.ParseHhea(fontTable(dc, "vhea"))
	if err != nil || v.upem == 0 {
		return v
	}
	n, long := int(binary.BigEndian.Uint16(maxp[4:])), int(vhea.NumOfLongMetrics)
	if m, _, err := tables.ParseHmtx(fontTable(dc, "vmtx"), long, max(0, n-long)); err == nil {
		v.metrics = m
	}
	if o, _, err := tables.ParseVORG(fontTable(dc, "VORG")); err == nil {
		v.origins = &o
	}
	return v
}

// vertGlyphs returns the single substitutions of the feature vert, or else
// vrt2, of the table gsub.
func vertGlyphs(gsub []byte) map[uint16]uint16 {
	la, _, err := tables.ParseLayout(gsub)
	if err != nil {
		return nil
	}
	for _, tag := range []string{"vert", "vrt2"} {
		out := map[uint16]uint16{}
		done := map[uint16]bool{}
		for i, ft := range la.FeatureList.Features {
			if la.FeatureList.Records[i].Tag != opentype.MustNewTag(tag) {
				continue
			}
			for _, k := range ft.LookupListIndices {
				if int(k) >= len(la.LookupList.Lookups) || done[k] {
					continue
				}
				done[k] = true
				subs, err := la.LookupList.Lookups[k].AsGSUBLookups()
				if err != nil {
					continue
				}
				for _, sub := range subs {
					if ext, ok := sub.(tables.ExtensionSubs); ok {
						if sub, err = ext.Resolve(); err != nil {
							continue
						}
					}
					if s, ok := sub.(tables.SingleSubs); ok {
						addSingles(out, s)
					}
				}
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// addSingles adds the substitutions of s to m.
func addSingles(m map[uint16]uint16, s tables.SingleSubs) {
	each := func(c tables.Coverage, f func(i int, g uint16)) {
		switch c := c.(type) {
		case tables.Coverage1:
			for i, g := range c.Glyphs {
				f(i, uint16(g))
			}
		case tables.Coverage2:
			for _, r := range c.Ranges {
				for g := int(r.StartGlyphID); g <= int(r.EndGlyphID); g++ {
					f(int(r.StartCoverageIndex)+g-int(r.StartGlyphID), uint16(g))
				}
			}
		}
	}
	add := func(g, to uint16) {
		if _, ok := m[g]; !ok {
			m[g] = to
		}
	}
	switch d := s.Data.(type) {
	case tables.SingleSubstData1:
		each(d.Coverage, func(_ int, g uint16) { add(g, g+uint16(d.DeltaGlyphID)) })
	case tables.SingleSubstData2:
		each(d.Coverage, func(i int, g uint16) {
			if i < len(d.SubstituteGlyphIDs) {
				add(g, uint16(d.SubstituteGlyphIDs[i]))
			}
		})
	}
}

// glyph returns the glyph of r in the font f itself, ok false when it has
// none.
func (f *gdiFont) glyph(r rune) (g uint16, ok bool) {
	if r >= 0x10000 {
		return 0, false
	}
	f.fs.selectFont(f.h)
	u := uint16(r)
	n, _, _ := procGetGlyphIndicesW.Call(f.fs.dc, uintptr(unsafe.Pointer(&u)), 1, uintptr(unsafe.Pointer(&g)), 1) // GGI_MARK_NONEXISTING_GLYPHS
	return g, uint32(n) == 1 && g != 0xffff && g != 0
}

// cjkFonts are the fonts of Windows for the characters of East Asian
// scripts that the font of upright text does not have, for each language.
// Windows does take glyphs from other fonts for them by itself, but not
// those for vertical text, and it does not tell from which.
var cjkFonts = []struct {
	lang  string
	fonts []string
}{
	{"ja", []string{"Yu Gothic", "Meiryo", "MS Gothic", "Noto Sans CJK JP"}},
	{"zh-tw", []string{"Microsoft JhengHei", "MingLiU", "Noto Sans CJK TC"}},
	{"zh-hk", []string{"Microsoft JhengHei", "MingLiU", "Noto Sans CJK HK"}},
	{"zh-hant", []string{"Microsoft JhengHei", "MingLiU", "Noto Sans CJK TC"}},
	{"zh", []string{"Microsoft YaHei", "SimSun", "Noto Sans CJK SC"}},
	{"ko", []string{"Malgun Gothic", "Gulim", "Noto Sans CJK KR"}},
}

// cjkNames returns the fonts to look for East Asian characters in, in
// order, for text in the language lang.
func cjkNames(lang string) []string {
	var first, rest []string
	found := false
	lang = strings.ToLower(lang)
	for _, c := range cjkFonts {
		if !found && (lang == c.lang || strings.HasPrefix(lang, c.lang+"-")) {
			first, found = c.fonts, true
		} else {
			rest = append(rest, c.fonts...)
		}
	}
	return append(first[:len(first):len(first)], rest...)
}

// uprightGlyph is the glyph that draws an upright character.
type uprightGlyph struct {
	f    *gdiFont
	g    uint16
	vert bool // a glyph for vertical text
}

// uprightGlyph returns the glyph that the single character s has upright
// in vertical text: of f, or of one of cjkFonts. It returns nil when text
// draws it as well as any glyph that is known.
func (f *gdiFont) uprightGlyph(s string) *uprightGlyph {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || n < len(s) {
		return nil
	}
	if u, ok := f.uprights[r]; ok {
		return u
	}
	var u *uprightGlyph
	if g, ok := f.glyph(r); ok {
		to, vert := f.vertical().glyphs[g]
		if !vert {
			to = g
		}
		u = &uprightGlyph{f, to, vert}
	} else if engine.WideRune(r) {
		for _, name := range cjkNames(f.by.Lang) {
			if _, ok := f.fs.installed[strings.ToLower(name)]; !ok {
				continue
			}
			o, ok := f.fs.Font(engine.FontDesc{Family: []string{name}, Size: f.em, Weight: f.by.Weight, Italic: f.by.Italic}).(*gdiFont)
			if !ok {
				continue
			}
			if g, ok := o.glyph(r); ok {
				to, vert := o.vertical().glyphs[g]
				if !vert {
					to = g
				}
				u = &uprightGlyph{o, to, vert}
				break
			}
		}
	}
	if f.uprights == nil {
		f.uprights = map[rune]*uprightGlyph{}
	}
	f.uprights[r] = u
	return u
}

// drawnGlyph returns the glyph to draw s with when it is not drawn as text:
// in a font for upright characters, a glyph for vertical text or of another
// font.
func (f *gdiFont) drawnGlyph(s string) *uprightGlyph {
	if !f.upright {
		return nil
	}
	if u := f.uprightGlyph(s); u != nil && (u.vert || u.f.h != f.h) {
		return u
	}
	return nil
}

// width returns the advance of the glyph in horizontal text.
func (u *uprightGlyph) width() float64 {
	u.f.fs.selectFont(u.f.h)
	var sz size
	procGetTextExtentPointI.Call(u.f.fs.dc, uintptr(unsafe.Pointer(&u.g)), 1, uintptr(unsafe.Pointer(&sz)))
	return float64(sz.cx)
}

// metrics returns the advance down of the glyph and how far its baseline is
// below the start of that, ok false when the font does not have them.
func (u *uprightGlyph) metrics() (adv, base float64, ok bool) {
	v := u.f.vertical()
	if v.metrics.IsEmpty() || v.upem == 0 {
		return 0, 0, false
	}
	g := tables.GlyphID(u.g)
	a := float64(uint16(v.metrics.Advance(g)))
	if a == 0 {
		return 0, 0, false
	}
	k := u.f.em / v.upem
	if v.origins != nil {
		return math.Round(a * k), math.Round(float64(v.origins.YOrigin(g)) * k), true
	}
	// The space above the glyph, which is measured at the size of its
	// outlines.
	o := u.f.outlineFace()
	if o.em == 0 {
		return 0, 0, false
	}
	u.f.fs.selectFont(o.h)
	var gm glyphMetrics
	one := [8]uint16{1: 1, 7: 1}                                                                                                           // the identity MAT2 of 16.16 numbers
	n, _, _ := procGetGlyphOutlineW.Call(u.f.fs.dc, uintptr(u.g), 0x80, uintptr(unsafe.Pointer(&gm)), 0, 0, uintptr(unsafe.Pointer(&one))) // GGO_METRICS | GGO_GLYPH_INDEX
	if uint32(n) == 0xffffffff {
		return 0, 0, false
	}
	top := float64(gm.originY) * v.upem / o.em
	return math.Round(a * k), math.Round((top + float64(sideBearing(v.metrics, int(u.g)))) * k), true
}

// glyphMetrics is GLYPHMETRICS.
type glyphMetrics struct {
	blackBoxX, blackBoxY uint32
	originX, originY     int32
	cellIncX, cellIncY   int16
}

// sideBearing returns the space above the glyph g in vmtx.
func sideBearing(m tables.Hmtx, g int) int16 {
	if g < len(m.Metrics) {
		return m.Metrics[g].LeftSideBearing
	}
	if g -= len(m.Metrics); g < len(m.LeftSideBearings) {
		return m.LeftSideBearings[g]
	}
	return 0
}

// SubstitutesAll implements engine.SubstitutionChecker, for the glyphs of
// vertical text only: GDI does not draw with other features.
func (f *gdiFont) SubstitutesAll(text, tag string) bool {
	if tag != "vert" || text == "" {
		return false
	}
	u := f.uprightGlyph(text)
	return u != nil && u.vert
}

// Upright implements engine.UprightFont: with the vertical metrics of the
// font that draws s. Without them an ideograph has the em, in the middle
// of the ascent and descent, and other characters have the ascent and
// descent.
func (f *gdiFont) Upright(s string) (adv, base float64) {
	from := f
	if u := f.uprightGlyph(s); u != nil {
		if adv, base, ok := u.metrics(); ok {
			return adv, base
		}
		from = u.f
	}
	if r, _ := utf8.DecodeRuneInString(s); s != "" && engine.WideRune(r) && f.em > 0 {
		return f.em, math.Round((f.em-from.asc-from.desc)/2 + from.asc)
	}
	return from.asc + from.desc, from.asc
}
