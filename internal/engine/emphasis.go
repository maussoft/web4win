package engine

import (
	"strings"
	"unicode"

	"github.com/maussoft/web4win/internal/css"
)

// setEmphasis sets text-emphasis-style from v, or with shorthand the
// text-emphasis shorthand, which also sets the color. An invalid value
// changes nothing.
func (s *Style) setEmphasis(v string, shorthand bool) {
	var fill, shape, str string
	var col css.Color
	colSet, hasCol, none := false, false, false
	f := css.Fields(v)
	if len(f) == 0 {
		return
	}
	for _, x := range f {
		lx := strings.ToLower(x)
		switch {
		case lx == "none" && !none && fill == "" && shape == "" && str == "":
			none = true
		case (lx == "filled" || lx == "open") && fill == "" && str == "" && !none:
			fill = lx
		case (lx == "dot" || lx == "circle" || lx == "double-circle" || lx == "triangle" || lx == "sesame") && shape == "" && str == "" && !none:
			shape = lx
		case len(x) > 0 && (x[0] == '"' || x[0] == '\'') && str == "" && fill == "" && shape == "" && !none:
			str = css.Unquote(x)
			if str == "" {
				str = "\x00" // an empty string draws no marks, but is not none
			}
		case shorthand && !hasCol:
			if lx == "currentcolor" {
				hasCol = true
				continue
			}
			c, ok := css.ParseColorWith(lx, s.Color)
			if !ok {
				return
			}
			col, colSet, hasCol = c, true, true
		default:
			return
		}
	}
	if none && len(f) > 1 && !(shorthand && hasCol && len(f) == 2) {
		return
	}
	switch {
	case none:
		s.EmphStyle = ""
	case str != "":
		s.EmphStyle = "\"" + str
	case fill != "" || shape != "":
		if fill == "" {
			fill = "filled"
		}
		// Without a shape: circle, or sesame in vertical writing modes.
		s.EmphStyle = fill + " " + shape
	case shorthand && hasCol:
		s.EmphStyle = ""
	default:
		return
	}
	if shorthand {
		s.EmphColor, s.emphColorSet = col, colSet
	}
}

// emphMark returns the text of the emphasis marks of st, "" for none.
func emphMark(st *Style) string {
	e := st.EmphStyle
	if e == "" {
		return ""
	}
	if e[0] == '"' {
		rs := []rune(e[1:])
		if len(rs) == 0 || rs[0] == 0 {
			return ""
		}
		// The first grapheme cluster.
		return string(rs[:graphemeEnd(rs, 0)])
	}
	filled := strings.HasPrefix(e, "filled")
	shape := e[strings.IndexByte(e, ' ')+1:]
	if shape == "" {
		shape = "circle"
		if st.Upright&uprightVertical != 0 {
			shape = "sesame"
		}
	}
	marks := map[string][2]string{
		"dot":           {"•", "◦"},
		"circle":        {"●", "○"},
		"double-circle": {"◉", "◎"},
		"triangle":      {"▲", "△"},
		"sesame":        {"﹅", "﹆"},
	}[shape]
	if filled {
		return marks[0]
	}
	return marks[1]
}

// emphColor returns the colour of the emphasis marks of st.
func emphColor(st *Style) css.Color {
	if st.emphColorSet {
		return st.EmphColor
	}
	return st.fillColor()
}

// emphasized tells whether a character takes an emphasis mark: not word
// separators, control characters, punctuation or symbols that are not
// letters (CSS Text Decoration 3, 3.1).
func emphasized(r rune) bool {
	switch {
	case unicode.Is(unicode.Zs, r), r == '\t', r == '\n', r == ' ':
		return false
	case unicode.IsControl(r), unicode.Is(unicode.Cf, r), unicode.Is(unicode.Zl, r), unicode.Is(unicode.Zp, r):
		return false
	case unicode.IsPunct(r):
		// But for a few that are like symbols, and those that
		// decompose to them.
		switch r {
		case '#', '%', '&', '@', 0xa7, 0xb6, 0x609, 0x60a, 0x66a, 0x2030, 0x2031, 0x204a, 0x204b, 0x2053, 0x303d,
			0xfe5f, 0xfe60, 0xfe6a, 0xfe6b, 0xff03, 0xff05, 0xff06, 0xff20:
			return true
		}
		return false

	}
	return true
}

// emphStyle returns the style of the emphasis marks of text with style
// st: as a ruby annotation of the text would have it, half its size with
// a line height of 1.
func emphStyle(st *Style) *Style {
	ms := *st
	ms.FontSize = st.FontSize / 2
	ms.LineHeight, ms.lineFactor, ms.lineZero = 0, 1, false
	ms.LetterSpacing, ms.WordSpacing = 0, 0
	ms.Decos, ms.TextShadow = nil, nil
	ms.posShift = 0
	// The marks are upright in vertical text.
	ms.Upright |= uprightOrient
	ms.combined = false
	return &ms
}

// emphExtent returns how far the emphasis marks of text with style st
// and font f reach above its baseline (over) or below it (under), as
// far as an annotation of it would: 0 without marks.
func (l *layouter) emphExtent(st *Style, f Font) (above, below float64) {
	if emphMark(st) == "" {
		return 0, 0
	}
	ms := emphStyle(st)
	lh := ms.lineHeightPx(l.font(ms).LineHeight())
	if emphUnder(st) {
		return 0, f.Descent() + lh
	}
	return f.Ascent() + lh, 0
}

// emphasis paints the emphasis marks of the text of fr: over or under
// each character that takes one, centred on it, where the text of a ruby
// annotation of it would be.
func (p *painter) emphasis(fr *frag) {
	st := fr.st
	mark := emphMark(st)
	if mark == "" || fr.font == nil || fr.ellipsis {
		return
	}
	ms := emphStyle(st)
	mf := p.l.font(ms)
	ma, md := mf.Ascent(), mf.Descent()
	lh := ms.lineHeightPx(mf.LineHeight())
	mw := mf.Width(mark)
	var y float64
	if emphUnder(st) {
		y = fr.y + fr.font.Descent() + (lh-(ma+md))/2 + ma + fr.emphOut
	} else {
		y = fr.y - fr.font.Ascent() - lh + (lh-(ma+md))/2 + ma - fr.emphOut
	}
	col := emphColor(st)
	rs := []rune(fr.text)
	x := 0.0
	for i := 0; i < len(rs); {
		j := graphemeEnd(rs, i)
		if st.combined {
			j = len(rs) // one mark
		}
		c := string(rs[i:j])
		w := fr.font.Width(c) + st.LetterSpacing
		if wordSeparator(rs[i]) {
			w += st.WordSpacing
		}
		if emphasized(rs[i]) {
			cx := fr.x + x
			if fr.rtl {
				cx = fr.x + fr.w - x - w
			}
			cw := w - st.LetterSpacing
			p.temit(Op{Kind: OpText, X: cx + (cw-mw)/2, Y: y, Text: mark, Font: mf, Color: col})
			p.extent(Rect{cx, y - ma, cw, ma + md})
		}
		x += w
		i = j
	}
}

// emphUnder tells whether the emphasis marks of st go under the text. In
// vertical writing modes, which are laid out horizontally, the side of
// text-emphasis-position decides: right is over, as for ruby.
func emphUnder(st *Style) bool {
	if st.Upright&uprightVertical != 0 {
		return st.EmphLeft
	}
	if st.EmphAuto {
		// Under in Chinese, over in the other languages.
		lang := strings.ToLower(st.fx.lang)
		return lang == "zh" || strings.HasPrefix(lang, "zh-")
	}
	return st.EmphUnder
}
