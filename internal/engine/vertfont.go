package engine

import (
	"math"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/width"
)

// UprightFont is a Font that knows the metrics of its glyphs set upright
// in vertical text.
type UprightFont interface {
	// Upright returns the vertical advance of the character s, a
	// grapheme cluster, and how far its alphabetic baseline is below
	// the start of that advance.
	Upright(s string) (adv, base float64)
}

// vertMode is how vertical text is set in lines that run down the page,
// which are laid out as horizontal ones, turned.
type vertMode uint8

const (
	vertNone     vertMode = iota // all of it turned, or no vertical text
	vertMixed                    // text-orientation: mixed
	vertUpright                  // text-orientation: upright
	vertCombined                 // the text of text-combine-upright: upright in a square of 1em
)

// vertFont is the font of vertical text: that of horizontal text with the
// characters that are upright measured by their vertical advance. Its text
// is drawn by orient.
type vertFont struct {
	Font
	up   Font // for upright characters: with the glyphs for vertical text
	mode vertMode
	em   float64
}

// orientVert returns the mode of text of style st in a frame with
// vertical lines: st is the style as that frame sees it.
func (s *Style) orientVert() vertMode {
	switch {
	case s.viewOf == nil || !s.verticalText():
		return vertNone
	case s.combined:
		return vertCombined
	case s.Upright&uprightOrient != 0:
		return vertUpright
	}
	return vertMixed
}

// vertRun is a piece of vertical text that is turned, or one character
// that is upright.
type vertRun struct {
	text    string
	upright bool
}

// runs splits text into what is turned and what is upright.
func (f *vertFont) runs(text string) []vertRun {
	if f.mode == vertMixed && !strings.ContainsFunc(text, func(r rune) bool { return r >= 0xa7 && (inRanges(uprightRunes, r) || inRanges(transformedRunes, r)) }) {
		return []vertRun{{text: text}}
	}
	var out []vertRun
	rs := []rune(text)
	for i := 0; i < len(rs); {
		j := graphemeEnd(rs, i)
		c, up := f.orient(rs[i], string(rs[i:j]))
		if up && i > 0 && rs[i] == ' ' && verticalScript(rs[i-1]) {
			up = false // a space is turned with the word before it
		}
		if n := len(out) - 1; !up && n >= 0 && !out[n].upright {
			out[n].text += c
		} else {
			out = append(out, vertRun{c, up})
		}
		i = j
	}
	return out
}

// orient tells whether the character c, which starts with r, is upright,
// and returns the text that draws it: with a presentation form for
// vertical text when the font has no glyph of its own for that.
func (f *vertFont) orient(r rune, c string) (string, bool) {
	turn := f.mode != vertUpright && !inRanges(uprightRunes, r) || verticalScript(r)
	tr := inRanges(transformedRunes, r)
	if turn && !tr {
		return c, false
	}
	if tr || inRanges(smallRunes, r) {
		if sc, ok := f.Font.(SubstitutionChecker); ok && sc.SubstitutesAll(c, "vert") {
			return c, true
		}
		if v, ok := verticalForms[r]; ok {
			if g, checks := f.Font.(GlyphChecker); !checks || g.HasGlyph(v) {
				return string(v), true
			}
		}
	}
	return c, !turn
}

// verticalScript tells whether r is a letter of a script that is written
// vertically, Mongolian or Phags-pa: its glyphs are turned with the line in
// any text-orientation.
func verticalScript(r rune) bool {
	return r >= 0x1800 && r <= 0x18af || r >= 0x11660 && r <= 0x1167f || r >= 0xa840 && r <= 0xa87f
}

// uprightMetrics is Upright of the font f. A font without vertical metrics
// has its ascent and descent as the advance.
func uprightMetrics(f Font, s string) (adv, base float64) {
	if u, ok := f.(UprightFont); ok {
		return u.Upright(s)
	}
	return f.Ascent() + f.Descent(), f.Ascent()
}

// WideRune tells whether r is a wide character of East Asian scripts, such
// as an ideograph.
func WideRune(r rune) bool {
	k := width.LookupRune(r).Kind()
	return k == width.EastAsianWide || k == width.EastAsianFullwidth
}

// Width implements Font: the length of text along the line.
func (f *vertFont) Width(s string) float64 { return f.WidthIn(s, Context{}) }

// WidthIn implements ContextShaper.
func (f *vertFont) WidthIn(s string, c Context) float64 {
	if f.mode == vertCombined {
		if s == "" {
			return 0
		}
		return f.em
	}
	runs := f.runs(s)
	w := 0.0
	for i, r := range runs {
		if r.upright {
			adv, _ := uprightMetrics(f.up, r.text)
			w += adv
			continue
		}
		w += f.turnedWidth(r.text, runContext(c, i, len(runs)))
	}
	return w
}

// turnedWidth is the width of turned text in the context c.
func (f *vertFont) turnedWidth(s string, c Context) float64 {
	if cs, ok := f.Font.(ContextShaper); ok && c != (Context{}) {
		return cs.WidthIn(s, c)
	}
	return f.Font.Width(s)
}

// runContext is the part of the context c of text in n runs that run i is
// next to.
func runContext(c Context, i, n int) Context {
	if i > 0 {
		c.Pre, c.SamePre = "", false
	}
	if i < n-1 {
		c.Post, c.SamePost = "", false
	}
	return c
}

// XHeight implements XHeighter, 0 when the font does not.
func (f *vertFont) XHeight() float64 {
	if x, ok := f.Font.(XHeighter); ok {
		return x.XHeight()
	}
	return 0
}

// Baseline implements Baseliner.
func (f *vertFont) Baseline(tag string) (float64, bool) { return fontBaseline(f.Font, tag) }

// Underline implements Underliner.
func (f *vertFont) Underline() (pos, thick float64, ok bool) {
	if u, is := f.Font.(Underliner); is {
		return u.Underline()
	}
	return 0, 0, false
}

// TextExtent implements FallbackMetrics.
func (f *vertFont) TextExtent(text string, above, below float64) (float64, float64) {
	if m, ok := f.Font.(FallbackMetrics); ok && f.mode != vertCombined {
		return m.TextExtent(text, above, below)
	}
	return above, below
}

// SubstitutesAll implements SubstitutionChecker.
func (f *vertFont) SubstitutesAll(text, tag string) bool {
	sc, ok := f.Font.(SubstitutionChecker)
	return ok && sc.SubstitutesAll(text, tag)
}

// Ink implements Inker, for the turned text: a line passes upright
// characters by.
func (f *vertFont) Ink(op Op, y0, y1 float64) [][2]float64 {
	var out [][2]float64
	for _, o := range f.ops(op) {
		if in, ok := o.Font.(Inker); ok && o.Rot == op.Rot {
			out = append(out, in.Ink(o, y0, y1)...)
		}
	}
	return out
}

// center returns how far the central line of the text is above its
// alphabetic baseline, as Box.alphaShift has it.
func (f *vertFont) center() float64 {
	a, d := f.Ascent(), f.Descent()
	return a - (a + d - math.Floor((a+d)/2))
}

// ops returns the operations that draw the text of op, which is in the
// font f in a line of vertical text, each in a font of the platform. Turned
// text is turned with the line; an upright character is turned back, and
// is centered on the central line.
func (f *vertFont) ops(op Op) []Op {
	mid := op.Y - f.center()
	if f.mode == vertCombined {
		return f.combinedOps(op, mid)
	}
	runs := f.runs(op.Text)
	var out []Op
	x := op.X
	for i := range runs {
		k := i
		if op.RTL {
			k = len(runs) - 1 - i // in visual order
		}
		r := runs[k]
		o := op
		o.Text = r.text
		if !r.upright {
			o.Font, o.X, o.Ctx = f.Font, x, runContext(op.Ctx, k, len(runs))
			out = append(out, o)
			x += f.turnedWidth(r.text, o.Ctx) + op.Spacing*float64(spacedRunes(r.text))
			continue
		}
		adv, base := uprightMetrics(f.up, r.text)
		o.Font, o.X, o.Y, o.Ctx, o.Spacing = f.up, x+base, mid+f.up.Width(r.text)/2, Context{}, 0
		o.RTL = false
		o.Rot = (op.Rot + 3) % 4
		out = append(out, o)
		x += adv + op.Spacing*float64(spacedRunes(r.text))
	}
	return out
}

// combinedOps draws the text of op side by side and upright in the square
// of 1em of text-combine-upright, made narrower when it does not fit.
func (f *vertFont) combinedOps(op Op, mid float64) []Op {
	a, d := f.Font.Ascent(), f.Font.Descent()
	runs := visualRuns(op.Text, false)
	w := 0.0
	for _, r := range runs {
		w += f.Font.Width(r.text)
	}
	scale := 1.0
	if w > f.em {
		scale = f.em / w
	}
	// The text runs up in the line, which is turned clockwise.
	y := mid + w*scale/2
	var out []Op
	for _, r := range runs {
		o := op
		o.Text, o.RTL, o.Font, o.Ctx, o.Spacing = r.text, r.rtl, f.Font, Context{}, 0
		o.X, o.Y = op.X+(f.em-(a+d))/2+a, y
		o.Rot = (op.Rot + 3) % 4
		if scale < 1 {
			o.ScaleX = scale
		}
		out = append(out, o)
		y -= f.Font.Width(r.text) * scale
	}
	return out
}

// spaceWidth is the width of the space sp after the items so far: in upright
// text it is as that after the last character, see vertFont.runs.
func (z *itemizer) spaceWidth(st *Style, f Font, sp string) float64 {
	if st.orientVert() == vertUpright && sp == " " && len(z.items) > 0 {
		t := z.items[len(z.items)-1].text
		if r, _ := utf8.DecodeLastRuneInString(t); t != "" && verticalScript(r) {
			return f.Width(string(r)+sp) - f.Width(string(r)) + st.LetterSpacing
		}
	}
	return z.width(st, f, sp)
}

// combinedStyle returns the style of text that text-combine-upright
// combines in text of style st: without spacing, see vertCombined.
func (l *layouter) combinedStyle(st *Style) *Style {
	if c, ok := l.combinedSt[st]; ok {
		return c
	}
	c := *st
	c.combined = true
	c.LetterSpacing, c.WordSpacing = 0, 0
	if l.combinedSt == nil {
		l.combinedSt = map[*Style]*Style{}
	}
	l.combinedSt[st] = &c
	return &c
}

// combine adds the text s of a text box that has text-combine-upright, and
// reports whether it did: all the text as one character, or with digits
// each sequence of up to that many digits.
func (z *itemizer) combine(s string, st *Style) bool {
	if st.orientVert() == vertNone || st.combined || st.Upright&uprightCombine == 0 || s == "" {
		return false
	}
	if st.combineDigits == 0 {
		z.combined(s, st)
		return true
	}
	digit := func(c byte) bool { return c >= '0' && c <= '9' }
	from, found := 0, false
	for i := 0; i < len(s); {
		if !digit(s[i]) {
			i++
			continue
		}
		j := i
		for j < len(s) && digit(s[j]) {
			j++
		}
		if j-i <= int(st.combineDigits) {
			if i > from {
				z.plainText(s[from:i], st)
			}
			z.combined(s[i:j], st)
			from, found = j, true
		}
		i = j
	}
	if !found {
		return false
	}
	if from < len(s) {
		z.plainText(s[from:], st)
	}
	return true
}

// combined adds the text s as one character 1em long.
func (z *itemizer) combined(s string, st *Style) {
	if len(z.items) == 0 && !st.preserveSpaces() && strings.Trim(s, " \t\n\r") == "" {
		return // white space at the start of a block makes no text
	}
	st = z.l.combinedStyle(st)
	s = transform(s, st, z.midWord)
	if !st.preserveSpaces() {
		// Only the first and last spaces go: white space alone keeps
		// the room of the character.
		if t := strings.Join(strings.Fields(s), " "); t != "" || s == "" {
			s = t
		} else {
			s = " "
		}
	}
	f := z.l.font(st)
	it := item{kind: itText, text: s, st: st, font: f, w: f.Width(s), combined: true}
	if strings.TrimSpace(s) == "" {
		z.add(it)
	} else {
		// Lines break before and after it as at its text.
		n := len(z.items)
		z.word(st, f, s, !st.NoWrap)
		z.items = append(z.items[:n], it)
	}
	z.lastSpace, z.midWord = false, false
}
