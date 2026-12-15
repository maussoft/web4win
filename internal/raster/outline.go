package raster

import (
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/go-text/typesetting/di"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/unicode/norm"
)

// otSource is the OpenType font that a face draws with, at a size in
// pixels, slanted when it synthesizes italic.
type otSource struct {
	font   *opentype.Font
	size   float64
	italic bool
}

// pathWriter writes path data.
type pathWriter struct {
	b    strings.Builder
	x, y float64 // where the glyph is
	skew float64 // the slant of a synthesized italic, 0 for none
	open bool    // a contour is open
	// The path is scaled by k and moved by ox, oy.
	ox, oy, k float64
	res       float64 // coordinates are rounded to 1/res
}

// close closes the open contour.
func (w *pathWriter) close() {
	if w.open {
		w.b.WriteByte('Z')
		w.open = false
	}
}

func (w *pathWriter) cmd(c byte, pts ...float64) {
	if c == 'M' {
		w.close()
	}
	w.open = true
	w.b.WriteByte(c)
	for i := 0; i < len(pts); i += 2 {
		x, y := pts[i], pts[i+1]
		x -= y * w.skew
		if i > 0 {
			w.b.WriteByte(' ')
		}
		w.b.WriteString(strconv.FormatFloat(math.Round((w.ox+(x+w.x)*w.k)*w.res)/w.res, 'f', -1, 64))
		w.b.WriteByte(' ')
		w.b.WriteString(strconv.FormatFloat(math.Round((w.oy+(y+w.y)*w.k)*w.res)/w.res, 'f', -1, 64))
	}
}

// Outline implements engine.Outliner: the outlines of the glyphs of
// text as path data, unhinted, scaled by k with the pen at x, y on the
// baseline and y down, and the advance, scaled.
func (f *Font) Outline(text string, x, y, k float64) (string, float64) {
	// Thousandths are fine for text of a usual size; tiny text, which is
	// shown enlarged, has more digits.
	w := &pathWriter{ox: x, oy: y, k: k, res: 1000}
	for em := float64(f.by.Size) * k; em > 0 && em*w.res < 10000 && w.res < 1e9; {
		w.res *= 10
	}
	text = keepJoiners(text)
	var runs []textRun
	if f.chain != nil && f.shapes() {
		runs = f.runs(text)
	} else {
		runs = []textRun{{text: text}}
	}
	for _, r := range runs {
		if r.ts != nil {
			f.outlineShaped(w, r.ts, r.text)
		} else {
			f.outlineRunes(w, dropIgnorable(r.text))
		}
	}
	w.close()
	return w.b.String(), w.x * k
}

// outlineShaped writes the glyphs of text shaped by the web font ts.
func (f *Font) outlineShaped(w *pathWriter, ts *tsFace, text string) {
	runes := []rune(text)
	dir := di.DirectionLTR
	if rtlScript(text) {
		dir = di.DirectionRTL
	}
	script := language.Latin
	for _, r := range runes {
		if s := language.LookupScript(r); s.Strong() {
			script = s
			break
		}
	}
	out := ts.shaper.Shape(shaping.Input{
		Text: runes, RunStart: 0, RunEnd: len(runes), Direction: dir, Face: ts.face,
		FontFeatures: ts.feats, Size: fixed.Int26_6(math.Round(ts.size * 64)), Script: script, Language: ts.lang,
	})
	k := ts.scale
	w.skew = 0
	if ts.italic {
		w.skew = ts.slant
	}
	for _, g := range out.Glyphs {
		x0, y0 := w.x, w.y
		w.x += float64(g.XOffset) / 64
		w.y -= float64(g.YOffset) / 64
		if o, ok := ts.face.GlyphDataOutline(g.GlyphID); ok {
			for _, s := range o.Segments {
				var pts []float64
				for _, p := range s.ArgsSlice() {
					pts = append(pts, float64(p.X)*k, -float64(p.Y)*k)
				}
				switch s.Op {
				case ot.SegmentOpMoveTo:
					w.cmd('M', pts...)
				case ot.SegmentOpLineTo:
					w.cmd('L', pts...)
				case ot.SegmentOpQuadTo:
					w.cmd('Q', pts...)
				case ot.SegmentOpCubeTo:
					w.cmd('C', pts...)
				}
			}
			w.close()
		}
		w.x, w.y = x0+float64(g.XAdvance)/64, y0
	}
	w.skew = 0
}

// outlineRunes writes the glyphs of text one character after the other,
// with the kerning of the font between them.
func (f *Font) outlineRunes(w *pathWriter, text string) {
	var buf sfnt.Buffer
	text = f.composed(&buf, text)
	var prev sfnt.GlyphIndex
	var prevFace font.Face
	bs, _ := f.face.(blankSpaces)
	for _, r := range text {
		if bs.Face != nil {
			if adv, ok := bs.blank(r); ok {
				w.x += float64(adv) / 64
				prevFace = nil
				continue
			}
			r = bs.hyphen(r)
		}
		face := f.goFace
		if f.chain != nil {
			face = f.chain.pick(r)
		}
		src, ok := f.sources[face]
		if !ok {
			// A face without an outline: its advance only.
			if a, ok := face.GlyphAdvance(r); ok {
				w.x += float64(a) / 64
			}
			prevFace = nil
			continue
		}
		ppem := fixed.Int26_6(math.Round(src.size * 64))
		gi, err := src.font.GlyphIndex(&buf, r)
		if err != nil {
			gi = 0
		}
		if face == prevFace {
			if k, err := src.font.Kern(&buf, prev, gi, ppem, font.HintingNone); err == nil {
				w.x += float64(k) / 64
			}
		}
		segs, err := src.font.LoadGlyph(&buf, gi, ppem, nil)
		if err == nil {
			if src.italic {
				w.skew = skew
			}
			for _, s := range segs {
				var pts []float64
				for _, p := range s.Args {
					pts = append(pts, float64(p.X)/64, float64(p.Y)/64)
				}
				switch s.Op {
				case sfnt.SegmentOpMoveTo:
					w.cmd('M', pts[:2]...)
				case sfnt.SegmentOpLineTo:
					w.cmd('L', pts[:2]...)
				case sfnt.SegmentOpQuadTo:
					w.cmd('Q', pts[:4]...)
				case sfnt.SegmentOpCubeTo:
					w.cmd('C', pts[:6]...)
				}
			}
			w.close()
			w.skew = 0
		}
		adv, err := src.font.GlyphAdvance(&buf, gi, ppem, font.HintingNone)
		if err == nil {
			a := float64(adv) / 64
			if bs.Face != nil && bs.wide(r) {
				a = float64(bs.em) / 64
			}
			w.x += a
		}
		prev, prevFace = gi, face
	}
}

// composed returns text with each character and the marks on it as one
// character where Unicode composes them and the font has a glyph for
// that, as a shaper draws them.
func (f *Font) composed(buf *sfnt.Buffer, text string) string {
	if norm.NFC.IsNormalString(text) {
		return text
	}
	var b strings.Builder
	rs := []rune(text)
	for i := 0; i < len(rs); {
		j := i + 1
		for j < len(rs) && unicode.Is(unicode.Mn, rs[j]) {
			j++
		}
		cluster := string(rs[i:j])
		if j > i+1 {
			if c := []rune(norm.NFC.String(cluster)); len(c) == 1 && f.hasGlyph(buf, c[0]) {
				cluster = string(c)
			}
		}
		b.WriteString(cluster)
		i = j
	}
	return b.String()
}

// hasGlyph reports whether the font draws r with a glyph of its own.
func (f *Font) hasGlyph(buf *sfnt.Buffer, r rune) bool {
	face := f.goFace
	if f.chain != nil {
		face = f.chain.pick(r)
	}
	src, ok := f.sources[face]
	if !ok {
		return false
	}
	gi, err := src.font.GlyphIndex(buf, r)
	return err == nil && gi != 0
}
