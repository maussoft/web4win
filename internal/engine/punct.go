package engine

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The values of Style.SpacingTrim, which text-spacing-trim sets. The zero
// value is normal: space-start trim-adjacent allow-end.
const (
	spacingTrimStart  = 1 << iota // trim-start: brackets are flush at the start of lines
	spacingTrimFirst              // space-first: the same but on the first line and after forced breaks
	spacingSpacePairs             // space-adjacent: no collapsing
	spacingTrimEnd                // trim-end: flush at the end of lines
	spacingSpaceEnd               // space-end: never flush there
	spacingTrimAll                // trim-all: half-width everywhere

	spacingSpaceAll = spacingSpacePairs | spacingSpaceEnd
)

// parseSpacingTrim parses a word list of text-spacing-trim.
func parseSpacingTrim(words []string) (uint8, bool) {
	if len(words) == 1 {
		switch words[0] {
		case "normal", "auto":
			return 0, true
		case "space-all":
			return spacingSpaceAll, true
		case "trim-both":
			return spacingTrimStart | spacingTrimEnd, true
		case "trim-all":
			return spacingTrimAll, true
		}
	}
	// Left out, the start is trim-start, the pairs trim-adjacent and the
	// end allow-end.
	v := uint8(spacingTrimStart)
	var seen [3]bool
	for _, w := range words {
		pos := 0
		switch w {
		case "trim-start":
		case "space-start":
			v &^= spacingTrimStart
		case "space-first":
			v = v&^spacingTrimStart | spacingTrimFirst
		case "trim-adjacent":
			pos = 1
		case "space-adjacent":
			pos = 1
			v |= spacingSpacePairs
		case "allow-end":
			pos = 2
		case "trim-end":
			pos = 2
			v |= spacingTrimEnd
		case "space-end":
			pos = 2
			v |= spacingSpaceEnd
		default:
			return 0, false
		}
		if seen[pos] {
			return 0, false
		}
		seen[pos] = true
	}
	return v, len(words) > 0
}

// setTextSpacing sets text-spacing, the shorthand of text-spacing-trim and
// text-autospace: none | auto | <spacing-trim> || <autospace>.
func (s *Style) setTextSpacing(v string) {
	switch v {
	case "none":
		s.SpacingTrim, s.NoAutospace = spacingSpaceAll, autospaceAlpha|autospaceNumeric
		return
	case "auto", "normal":
		s.SpacingTrim, s.NoAutospace = 0, 0
		return
	}
	var trim, auto []string
	for _, w := range strings.Fields(v) {
		if _, ok := parseSpacingTrim([]string{w}); ok && w != "normal" && w != "auto" {
			trim = append(trim, w)
		} else {
			auto = append(auto, w)
		}
	}
	var t, a uint8
	ok := true
	if len(trim) > 0 {
		t, ok = parseSpacingTrim(trim)
	}
	if len(auto) > 0 && ok {
		a, ok = parseAutospace(strings.Join(auto, " "))
	}
	if ok && len(trim)+len(auto) > 0 {
		s.SpacingTrim, s.NoAutospace = t, a
	}
}

// The classes of full-width punctuation (css-text-4 section 8.6.3).
const (
	punctNone = iota
	punctOpen
	punctClose // also the stops and colons, when their glyphs leave the second half blank
	punctMiddle
)

// punctClass returns the class of r.
func punctClass(r rune) int {
	switch {
	case r < 0xb7 || r > 0x2027 && r < 0x3001 || r > 0xff60:
		return punctNone
	case r == 0xb7 || r == 0x2027 || r == 0x30fb:
		return punctMiddle
	case r == 0x2018 || r == 0x201c:
		return punctOpen
	case r == 0x2019 || r == 0x201d || r == 0x3001 || r == 0x3002 || r == 0xff0c || r == 0xff0e || r == 0xff1a || r == 0xff1b:
		return punctClose
	case r >= 0x3008 && r <= 0x301f || r >= 0xff08 && r <= 0xff60:
		switch {
		case unicode.Is(unicode.Ps, r):
			return punctOpen
		case unicode.Is(unicode.Pe, r):
			return punctClose
		}
	}
	return punctNone
}

// trimFont is a font whose text, full-width punctuation, is set half-width:
// the blank half of each glyph goes. Its text is drawn by ops.
type trimFont struct {
	Font
	class int
}

// halfOf returns the half of the advance of the character c that goes.
func (f *trimFont) halfOf(c string) float64 { return f.Font.Width(c) / 2 }

// Width implements Font.
func (f *trimFont) Width(s string) float64 {
	w := 0.0
	for _, r := range s {
		w += f.halfOf(string(r))
	}
	return w
}

// ops returns the operations that draw op, one for each character.
func (f *trimFont) ops(op Op) []Op {
	// The blank part before the glyph, of the half that goes. A bracket
	// of right-to-left text is mirrored.
	lead := 0.0
	switch {
	case f.class == punctMiddle:
		lead = 0.5
	case f.class == punctOpen != op.RTL:
		lead = 1
	}
	rs := []rune(op.Text)
	if op.RTL {
		slices.Reverse(rs)
	}
	out := make([]Op, 0, len(rs))
	for _, r := range rs {
		o := op
		o.Text, o.Font, o.Ctx = string(r), f.Font, Context{}
		h := f.halfOf(o.Text)
		o.X -= h * lead
		if vf, ok := f.Font.(*vertFont); ok {
			out = append(out, vf.ops(o)...)
		} else {
			out = append(out, o)
		}
		op.X += h + op.Spacing
	}
	return out
}

// XHeight implements XHeighter, 0 when the font does not.
func (f *trimFont) XHeight() float64 {
	if x, ok := f.Font.(XHeighter); ok {
		return x.XHeight()
	}
	return 0
}

// Baseline implements Baseliner.
func (f *trimFont) Baseline(tag string) (float64, bool) { return fontBaseline(f.Font, tag) }

// Underline implements Underliner.
func (f *trimFont) Underline() (pos, thick float64, ok bool) {
	if u, is := f.Font.(Underliner); is {
		return u.Underline()
	}
	return 0, 0, false
}

// TextExtent implements FallbackMetrics.
func (f *trimFont) TextExtent(text string, above, below float64) (float64, float64) {
	if m, ok := f.Font.(FallbackMetrics); ok {
		return m.TextExtent(text, above, below)
	}
	return above, below
}

// Ink implements Inker.
func (f *trimFont) Ink(op Op, y0, y1 float64) [][2]float64 {
	var out [][2]float64
	for _, o := range f.ops(op) {
		if in, ok := o.Font.(Inker); ok && o.Rot == op.Rot {
			out = append(out, in.Ink(o, y0, y1)...)
		}
	}
	return out
}

// punct is full-width punctuation that text-spacing-trim may set
// half-width, the text of an item of its own.
type punct struct {
	class       int
	full, half  Font
	fullW, trim float64 // the width with the font full, and how much less it is with half
	pair        bool    // the characters next to it make it half-width
}

// setPunct sets the punctuation of the item half-width or full-width.
func (it *item) setPunct(half bool) {
	if half {
		it.font, it.w = it.punct.half, it.punct.fullW-it.punct.trim
	} else {
		it.font, it.w = it.punct.full, it.punct.fullW
	}
}

// trimmed tells whether the punctuation of the item is half-width.
func (it *item) trimmed() bool { return it.font == it.punct.half }

// placePunct sets the punctuation of the item for its place on a line:
// first when it is the first content on it, of a line that is the first or
// comes after a forced break when forced.
func (it *item) placePunct(first, forced bool) {
	p, trim := it.punct, it.st.SpacingTrim
	if first && p.class == punctOpen && trim&spacingTrimAll == 0 {
		it.setPunct(trim&spacingTrimStart != 0 || trim&spacingTrimFirst != 0 && !forced)
		return
	}
	it.setPunct(p.pair)
}

// endPunct is how much narrower the punctuation of the item may get at the
// end of a line that it does not fit on.
func (it *item) endPunct() float64 {
	if it.punct == nil || it.punct.class != punctClose || it.trimmed() || it.st.SpacingTrim&spacingSpaceEnd != 0 {
		return 0
	}
	return it.punct.trim
}

// trimLineEnd sets the punctuation at the end of the line li half-width
// with trim-end, and else when the line does not fit in avail.
func trimLineEnd(items []item, li []int, avail float64) {
	for n := len(li) - 1; n >= 0; n-- {
		it := &items[li[n]]
		if it.kind != itText {
			if it.kind == itAtomic || it.kind == itSpace && !it.collapsible && it.hang == 0 {
				return
			}
			continue
		}
		if it.hang != 0 {
			continue
		}
		if it.endPunct() == 0 {
			return
		}
		w := 0.0
		for m, k := range li {
			if m <= n || items[k].kind == itClose {
				w += items[k].w
			}
		}
		if it.st.SpacingTrim&spacingTrimEnd != 0 || w-trailSpacing(it) > avail+0.01 {
			it.setPunct(true)
		}
		return
	}
}

// trimPunct makes items of their own of the full-width punctuation that
// text-spacing-trim sets half-width, for the characters next to it or
// where it is at the start or the end of a line (css-text-4 section 8.6).
func (l *layouter) trimPunct(items []item) []item {
	type cut struct {
		at, off, n int // the item, where the character starts in it and its length
		p          *punct
	}
	var cuts []cut
	// The character before, when nothing is between.
	type char struct {
		class int
		r     rune
		size  float64
		cut   int // its index in cuts, or -1
	}
	prev := char{cut: -1}
	for i := range items {
		it := &items[i]
		if it.kind != itText {
			if it.kind == itOpen || it.kind == itClose {
				if it.w == 0 {
					continue
				}
			} else if it.kind == itAbs || it.kind == itFloat {
				continue
			}
			prev = char{cut: -1}
			continue
		}
		if it.combined {
			prev = char{cut: -1}
			continue
		}
		trim := it.st.SpacingTrim
		for off, r := range it.text {
			if r < 0x80 && r != '(' && r != ')' && r != '[' && r != ']' && r != '{' && r != '}' {
				prev = char{r: r, cut: -1}
				continue
			}
			if clusterExtend(r) {
				prev = char{cut: -1}
				continue
			}
			c := char{class: punctClass(r), r: r, size: it.st.FontSize, cut: -1}
			if c.class != punctNone && r >= 0x2018 && r <= 0x201d && l.punctOf(it, r) == nil {
				// A narrow quotation mark is as a narrow bracket.
				if c.r = '('; c.class == punctClose {
					c.r = ')'
				}
				c.class = punctNone
			}
			pairs := trim&(spacingSpacePairs|spacingTrimAll) == 0
			switch c.class {
			case punctOpen:
				if trim&(spacingTrimAll|spacingTrimStart|spacingTrimFirst) != 0 || pairs && l.startsPair(prev.r, prev.class, prev.size >= c.size) {
					if p := l.punctOf(it, r); p != nil {
						p.pair = trim&spacingTrimAll != 0 || pairs && l.startsPair(prev.r, prev.class, prev.size >= c.size)
						c.cut = len(cuts)
						cuts = append(cuts, cut{i, off, utf8.RuneLen(r), p})
					}
				}
			case punctClose:
				if trim&spacingSpaceAll != spacingSpaceAll {
					if p := l.punctOf(it, r); p != nil {
						p.pair = trim&spacingTrimAll != 0
						c.cut = len(cuts)
						cuts = append(cuts, cut{i, off, utf8.RuneLen(r), p})
					}
				}
			case punctMiddle:
				if trim&spacingTrimAll != 0 {
					if p := l.punctOf(it, r); p != nil {
						p.pair = true
						c.cut = len(cuts)
						cuts = append(cuts, cut{i, off, utf8.RuneLen(r), p})
					}
				}
			}
			if prev.cut >= 0 && cuts[prev.cut].p.class == punctClose && items[cuts[prev.cut].at].st.SpacingTrim&spacingSpacePairs == 0 {
				if c.class == punctClose || c.class == punctMiddle || r == 0x3000 || unicode.Is(unicode.Pe, c.r) || c.class == punctOpen && c.size > prev.size {
					cuts[prev.cut].p.pair = true
				}
			}
			prev = c
		}
	}
	if len(cuts) == 0 {
		return items
	}
	out := make([]item, 0, len(items)+2*len(cuts))
	n := 0
	for i, it := range items {
		from := 0
		// The part of the item up to the offset to; what is at its end
		// goes to the last part.
		add := func(to int, p *punct) {
			part := it
			part.text = it.text[from:to]
			if to < len(it.text) {
				part.breakAfter, part.keepBreak, part.shy = false, false, false
			}
			if p != nil {
				part.punct = p
				part.setPunct(p.pair)
			} else if from > 0 || to < len(it.text) {
				part.w = l.textWidth(it.st, it.font, part.text)
			}
			out = append(out, part)
			from = to
		}
		for ; n < len(cuts) && cuts[n].at == i; n++ {
			if cuts[n].off > from {
				add(cuts[n].off, nil)
			}
			add(cuts[n].off+cuts[n].n, cuts[n].p)
		}
		if from < len(it.text) || from == 0 {
			add(len(it.text), nil)
		}
	}
	return out
}

// startsPair tells whether an opening bracket after the character r of the
// class given is half-width; large when r is as large or larger.
func (l *layouter) startsPair(r rune, class int, large bool) bool {
	return class == punctOpen || class == punctMiddle || r == 0x3000 || class == punctClose && large || unicode.Is(unicode.Ps, r)
}

// punctOf returns the punctuation r of the item it when its glyph is
// full-width and leaves the half blank that its class asks, else nil.
func (l *layouter) punctOf(it *item, r rune) *punct {
	s := string(r)
	em := math.Round(max(1, it.st.FontSize))
	adv := it.font.Width(s)
	if math.Abs(adv-em) > em*0.1 {
		return nil
	}
	class := l.blankHalf(it, r)
	if class == punctNone {
		return nil
	}
	k := trimKey{it.font, class}
	half, ok := l.trimFonts[k]
	if !ok {
		half = &trimFont{Font: it.font, class: class}
		if l.trimFonts == nil {
			l.trimFonts = map[trimKey]*trimFont{}
		}
		l.trimFonts[k] = half
	}
	return &punct{class: class, full: it.font, half: half, fullW: l.textWidth(it.st, it.font, s), trim: half.halfOf(s)}
}

type trimKey struct {
	font  Font
	class int
}

type blankKey struct {
	font Font
	r    rune
}

// blankHalf returns the class of the punctuation r by where its glyph has
// ink: as punctClass has it when the half is blank that goes when it is
// trimmed, or punctMiddle for a stop or colon in the middle. It is
// punctNone when there is no half to trim.
func (l *layouter) blankHalf(it *item, r rune) int {
	// Measured large, so that the edges of the glyph are clear at any
	// size.
	st := *it.st
	st.FontSize = 40
	f := l.font(&st)
	k := blankKey{f, r}
	if c, ok := l.blanks[k]; ok {
		return c
	}
	class := punctClass(r)
	lo, hi := inkSpan(f, string(r))
	switch {
	case hi <= lo:
		class = punctNone // no ink, or the font does not tell
	case class == punctOpen && lo < 0.48, class == punctClose && hi > 0.52:
		if class == punctOpen || lo < 0.23 || hi > 0.77 {
			class = punctNone
		} else {
			class = punctMiddle
		}
	case class == punctMiddle && (lo < 0.23 || hi > 0.77):
		class = punctNone
	}
	if l.blanks == nil {
		l.blanks = map[blankKey]int{}
	}
	l.blanks[k] = class
	return class
}

// inkSpan returns where the glyph of the character s has ink along the line
// in the font f, as parts of its advance; 0, 0 when that is not known.
func inkSpan(f Font, s string) (lo, hi float64) {
	asc, desc := f.Ascent(), f.Descent()
	adv := f.Width(s)
	if vf, ok := f.(*vertFont); ok {
		rs := vf.runs(s)
		if len(rs) != 1 || vf.mode == vertCombined {
			return 0, 0
		}
		f, s = vf.Font, rs[0].text
		if rs[0].upright {
			// Down the glyph, in bands a pixel high.
			in, ok := vf.up.(Inker)
			if !ok {
				return 0, 0
			}
			_, base := uprightMetrics(vf.up, s)
			op := Op{Kind: OpText, Text: s, Font: vf.up}
			for y := -math.Round(base); y < adv-base; y++ {
				if len(in.Ink(op, y, y+1)) > 0 {
					if hi == 0 {
						lo = (y + base) / adv
					}
					hi = (y + 1 + base) / adv
				}
			}
			return lo, hi
		}
	}
	in, ok := f.(Inker)
	if !ok {
		return 0, 0
	}
	sp := in.Ink(Op{Kind: OpText, Text: s, Font: f}, -asc-desc, asc+desc)
	if len(sp) == 0 {
		return 0, 0
	}
	return sp[0][0] / adv, sp[len(sp)-1][1] / adv
}
