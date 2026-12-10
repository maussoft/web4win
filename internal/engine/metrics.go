package engine

import "math"

// styleFonts gives the cascade the metrics of fonts, for the units that
// depend on them.
type styleFonts struct {
	src   FontSource
	doc   *Document
	cache map[string]Font
}

func newStyleFonts(src FontSource, doc *Document) *styleFonts {
	if src == nil {
		return nil
	}
	return &styleFonts{src: src, doc: doc, cache: map[string]Font{}}
}

// font returns the font of s as the layout picks it, or nil.
func (f *styleFonts) font(s *Style) Font {
	if f == nil || s.FontSize < 0.5 || len(s.FontFamily) == 0 {
		return nil
	}
	d := f.doc.fontDesc(s, f.src)
	d.Size = math.Round(max(1, s.FontSize))
	var buf [256]byte
	k := d.appendKey(buf[:0])
	ft, ok := f.cache[string(k)]
	if !ok {
		ft = f.src.Font(d)
		f.cache[string(k)] = ft
	}
	return ft
}

// normalLineHeight is the line height of line-height: normal.
func (s *Style) normalLineHeight() float64 {
	return s.normalLineHeightOf(s.fonts.font(s))
}

// normalLineHeightOf is normalLineHeight with f, the font of s.
func (s *Style) normalLineHeightOf(f Font) float64 {
	if f != nil {
		return f.LineHeight() * s.FontSize / math.Round(max(1, s.FontSize))
	}
	return s.FontSize * 1.2
}

// GlyphChecker is a Font that tells whether one of its fonts has a glyph
// for a character, rather than drawing the missing glyph.
type GlyphChecker interface {
	HasGlyph(r rune) bool
}

// FeatureChecker is a Font that tells whether its first available font
// has an OpenType feature, such as "smcp".
type FeatureChecker interface {
	HasFeature(tag string) bool
}

// SubstitutionChecker is a Font that tells whether its first available
// font has a glyph for each character of a text that an OpenType feature,
// such as "sups", substitutes.
type SubstitutionChecker interface {
	SubstitutesAll(text, tag string) bool
}

// hasFeature tells whether the font of s has the OpenType feature tag.
func (s *Style) hasFeature(tag string) bool {
	f, ok := s.fonts.font(s).(FeatureChecker)
	return ok && f.HasFeature(tag)
}

// glyphRatio returns the advance of the glyph of r in f, the font of s, that
// draws it, in em. ok is false when the font is not known or has no
// glyph for r. An advance of 0 counts only when the font tells that it has
// the glyph, as a font that fails to measure gives 0 too.
func (s *Style) glyphRatio(f Font, r rune) (float64, bool) {
	if f == nil {
		return 0, false
	}
	g, checks := f.(GlyphChecker)
	if checks && !g.HasGlyph(r) {
		return 0, false
	}
	size := math.Round(max(1, s.FontSize))
	w := f.Width(string(r))
	if w < 0 || w == 0 && !checks {
		return 0, false
	}
	return w / size, true
}
