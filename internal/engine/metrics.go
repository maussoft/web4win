package engine

import "math"

// styleFonts gives the cascade the metrics of fonts, for the units that
// depend on them.
type styleFonts struct {
	src   FontSource
	cache map[string]Font
}

func newStyleFonts(src FontSource) *styleFonts {
	if src == nil {
		return nil
	}
	return &styleFonts{src: src, cache: map[string]Font{}}
}

// font returns the font of s as the layout picks it, or nil.
func (f *styleFonts) font(s *Style) Font {
	if f == nil || s.FontSize < 0.5 || len(s.FontFamily) == 0 {
		return nil
	}
	d := FontDesc{Family: s.FontFamily, Size: math.Round(max(1, s.FontSize)), Weight: s.FontWeight, Italic: s.Italic}
	k := d.key()
	ft, ok := f.cache[k]
	if !ok {
		ft = f.src.Font(d)
		f.cache[k] = ft
	}
	return ft
}

// normalLineHeight is the line height of line-height: normal.
func (s *Style) normalLineHeight() float64 {
	if f := s.fonts.font(s); f != nil {
		return f.LineHeight() * s.FontSize / math.Round(max(1, s.FontSize))
	}
	return s.FontSize * 1.2
}

// fontRatio returns the advance of text in the font of s, in em. ok is
// false when the font is not known.
func (s *Style) fontRatio(text string) (float64, bool) {
	f := s.fonts.font(s)
	if f == nil {
		return 0, false
	}
	size := math.Round(max(1, s.FontSize))
	w := f.Width(text)
	if w <= 0 {
		return 0, false
	}
	return w / size, true
}
