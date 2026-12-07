package engine

import (
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// fontExtra holds the font properties that only the font matching uses.
type fontExtra struct {
	stretch float64 // font-stretch in percent; 0 is normal
	oblique bool    // font-style is oblique rather than italic
	angle   float64 // of oblique
	noSynth uint8   // the kinds of synthesis font-synthesis turns off
}

// The kinds of font synthesis.
const (
	synthWeight = 1 << iota
	synthStyle
	synthSmallCaps
	synthPosition
)

var fontExtraProps = []string{"font-stretch", "font-width", "font-synthesis", "font-synthesis-weight",
	"font-synthesis-style", "font-synthesis-small-caps", "font-synthesis-position"}

func init() {
	for _, p := range fontExtraProps {
		inheritedProps[p] = true
	}
}

// setFontExtra sets one of fontExtraProps.
func (s *Style) setFontExtra(prop, lv string) {
	switch prop {
	case "font-stretch", "font-width":
		if v, ok := stretchValue(lv); ok {
			s.fx.stretch = v
		}
	case "font-synthesis":
		var n uint8 = synthWeight | synthStyle | synthSmallCaps | synthPosition
		if lv != "none" {
			for _, w := range strings.Fields(lv) {
				bit := map[string]uint8{"weight": synthWeight, "style": synthStyle, "small-caps": synthSmallCaps, "position": synthPosition}[w]
				if bit == 0 || n&bit == 0 {
					return
				}
				n &^= bit
			}
		}
		s.fx.noSynth = n
	default:
		bit := map[string]uint8{"font-synthesis-weight": synthWeight, "font-synthesis-style": synthStyle,
			"font-synthesis-small-caps": synthSmallCaps, "font-synthesis-position": synthPosition}[prop]
		switch lv {
		case "auto":
			s.fx.noSynth &^= bit
		case "none":
			s.fx.noSynth |= bit
		}
	}
}

// setFontStyle sets the oblique angle of font-style.
func (s *Style) setFontStyle(lv string) {
	s.fx.oblique, s.fx.angle = false, 0
	f := strings.Fields(lv)
	if len(f) > 0 && f[0] == "oblique" {
		s.fx.oblique, s.fx.angle = true, 14
		if len(f) > 1 {
			if d, ok := css.EvalMath(strings.Join(f[1:], " "), nil); ok && d.Unit == "deg" {
				s.fx.angle = d.V
			}
		}
	}
}

// copyFontExtra copies one of fontExtraProps from p.
func (s *Style) copyFontExtra(prop string, p *Style) {
	switch prop {
	case "font-stretch", "font-width":
		s.fx.stretch = p.fx.stretch
	case "font-style":
		s.fx.oblique, s.fx.angle = p.fx.oblique, p.fx.angle
	default:
		s.fx.noSynth = p.fx.noSynth
	}
}

// fontQuery is what the font matching looks for in the style.
func (s *Style) fontQuery() fontQuery {
	q := fontQuery{weight: float64(s.FontWeight), stretch: s.fx.stretch}
	if q.stretch == 0 {
		q.stretch = 100
	}
	switch {
	case s.Italic && s.fx.oblique:
		q.style, q.angle = fsOblique, s.fx.angle
	case s.Italic:
		q.style = fsItalic
	}
	return q
}

// fontDesc returns the font that text in the style asks for, with the
// faces of the @font-face rules for its families.
func (d *Document) fontDesc(st *Style, fonts FontSource) FontDesc {
	fd := FontDesc{Family: st.FontFamily, Size: max(1, st.FontSize), Weight: st.FontWeight, Italic: st.Italic}
	if d == nil || len(d.fontFaces()) == 0 {
		return fd
	}
	q := st.fontQuery()
	synth := [2]bool{st.fx.noSynth&synthWeight == 0, st.fx.noSynth&synthStyle == 0}
	var k strings.Builder
	for _, f := range st.FontFamily {
		k.WriteString(f)
		k.WriteByte(',')
	}
	k.WriteString(ftoa(q.weight) + "|" + ftoa(q.stretch) + "|" + itoa(q.style) + "|" + ftoa(q.angle))
	if synth[0] {
		k.WriteString("b")
	}
	if synth[1] {
		k.WriteString("i")
	}
	key := k.String()
	if web, ok := d.fontCache[key]; ok {
		fd.Web = web
		return fd
	}
	var web [][]*WebFont
	for i, f := range st.FontFamily {
		w, ok := d.webFamily(f, q, synth, fonts)
		if ok {
			if web == nil {
				web = make([][]*WebFont, len(st.FontFamily))
			}
			web[i] = w
		}
	}
	if d.fontCache == nil {
		d.fontCache = map[string][][]*WebFont{}
	}
	d.fontCache[key] = web
	fd.Web = web
	return fd
}

// FallbackMetrics is a Font that draws the characters it lacks with other
// fonts. With line-height: normal, the inline box of text covers the
// line height of each font that draws some of it.
type FallbackMetrics interface {
	// TextExtent returns the extent above and below the baseline of
	// text, half leading included, given that of the font itself.
	TextExtent(text string, above, below float64) (float64, float64)
}

// normalLine tells whether line-height is normal.
func (s *Style) normalLine() bool {
	return !s.lineZero && s.lineFactor == 0 && s.LineHeight == 0
}
