package engine

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Ruby overhang (CSS Ruby 1, ruby-overhang: spaces): the annotations of a
// ruby column that are wider than its base may reach over the spaces next
// to the ruby, which the column then takes less room in the line for, by
// negative margins. The spaces are white space, other space separators,
// tabs, the blank halves of fullwidth closing punctuation before the ruby
// and opening punctuation after it, and the blank quarters of fullwidth
// middle dots. How far a column may overhang is where its base starts and
// ends in it (rubyGaps); how far it does depends on where it is in the
// line: see overhang.

// rubyOverhang finds how far the ruby columns among items may overhang,
// before they go in lines. Measuring, the columns are laid out for that.
func (l *layouter) rubyOverhang(items []item, measure, rtl bool) {
	for i := range items {
		it := &items[i]
		if it.kind != itAtomic || !it.box.rubyCol {
			continue
		}
		if measure && overhangs(it.box, rtl) {
			l.layoutRubyColumn(it.box)
			it.w = it.box.marginBox().W
		}
		prepOverhang(it, rtl)
	}
}

// overhangs tells whether the annotations of ruby column c may overhang
// what is next to the ruby.
func overhangs(c *Box, rtl bool) bool {
	if rtl || c.st.Direction == "rtl" {
		return false
	}
	for _, a := range c.kids[1:] {
		if a.st.RubyOverhang != "none" {
			return true
		}
	}
	return false
}

// prepOverhang finds how far the ruby column of item it, laid out, may
// overhang, and keeps its margins without overhang.
func prepOverhang(it *item, rtl bool) {
	c := it.box
	c.rubyGap, it.ov, c.rubyAuto = [2]float64{}, [2]float64{}, 0
	if overhangs(c, rtl) {
		c.rubyGap[0], c.rubyGap[1] = rubyGaps(c)
		c.rubyM = [2]float64{c.m[3], c.m[1]}
		for _, a := range c.kids[1:] {
			if a.st.RubyOverhang == "" {
				c.rubyAuto = max(c.rubyAuto, a.st.FontSize/2)
			}
		}
	}
}

// rubyGaps returns how far the inline content of the base of ruby column
// c is from its left and right edges.
func rubyGaps(c *Box) (float64, float64) {
	base := c.kids[0]
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, ln := range base.lines {
		for _, fr := range ln.frags {
			if fr.kind == fDeco {
				continue
			}
			lo, hi = min(lo, fr.x), max(hi, fr.x+fr.w)
		}
	}
	if math.IsInf(lo, 1) {
		return 0, 0
	}
	return max(0, lo-base.x), max(0, base.x+base.w-hi)
}

// setOverhang makes ruby column item it overhang v on side 0 (left) or 1
// (right).
func setOverhang(it *item, side int, v float64) {
	c := it.box
	it.w -= v - it.ov[side]
	it.ov[side] = v
	c.m[3-2*side] = c.rubyM[side] - v
}

// overhang sets how far ruby column items[i] overhangs the spaces next to
// it, and returns how much that pulls in the line after it: on the left
// as far as the spaces before it on the line reach (only after content
// on the line, start), on the right as far as those after it reach. As
// in browsers, the line is laid out first as without overhang, with the
// tabs at their tab stops then, and then pulled in: at is where the
// column would be, and tabs reach as far as they would from there, with
// short as for tabWidth.
func (l *layouter) overhang(b *Box, items []item, i int, at float64, start, short bool) float64 {
	it := &items[i]
	c := it.box
	if c.rubyGap == [2]float64{} {
		return 0
	}
	left, right := 0.0, 0.0
	if c.rubyAuto > 0 {
		// ruby-overhang: auto: as in browsers, up to half the size of
		// the annotations over text next to the ruby.
		if start && textNext(items, i, -1) {
			left = min(c.rubyGap[0], c.rubyAuto)
		}
		if textNext(items, i, 1) {
			right = min(c.rubyGap[1], c.rubyAuto)
		}
	} else {
		if start && c.rubyGap[0] > 0 {
			left = min(c.rubyGap[0], l.spacesBefore(items, i))
		}
		if c.rubyGap[1] > 0 {
			end := at + it.w + it.ov[0] + it.ov[1]
			right = min(c.rubyGap[1], l.spacesEnd(b, items, i, end, short)-end)
		}
	}
	setOverhang(it, 0, left)
	setOverhang(it, 1, right)
	return left + right
}

// spacesBefore returns the width of the spaces right before items[i] that
// ruby annotations may overhang.
func (l *layouter) spacesBefore(items []item, i int) float64 {
	w := 0.0
	for n := i - 1; n >= 0; n-- {
		it := &items[n]
		switch {
		case overhangSkips(it):
			continue
		case it.kind == itSpace:
			w += it.w
			continue
		case it.kind == itText:
			s := it.text
			for s != "" {
				r, size := utf8.DecodeLastRuneInString(s)
				rw := l.textWidth(it.st, it.font, s) - l.textWidth(it.st, it.font, s[:len(s)-size])
				s = s[:len(s)-size]
				if !overhangSpace(r) {
					return w + overhangBlank(r, rw, it.st, false)
				}
				w += rw
			}
			continue
		}
		break
	}
	return w
}

// spacesEnd returns where the spaces right after items[i] end that ruby
// annotations may overhang, when they start at at.
func (l *layouter) spacesEnd(b *Box, items []item, i int, at float64, short bool) float64 {
	for n := i + 1; n < len(items); n++ {
		it := &items[n]
		switch {
		case overhangSkips(it):
			continue
		case it.kind == itSpace && it.tab:
			at += l.tabWidth(b, it.st, at, short)
			continue
		case it.kind == itSpace:
			at += it.w
			continue
		case it.kind == itText:
			for k, r := range it.text {
				size := utf8.RuneLen(r)
				rw := l.textWidth(it.st, it.font, it.text[:k+size]) - l.textWidth(it.st, it.font, it.text[:k])
				if !overhangSpace(r) {
					return at + overhangBlank(r, rw, it.st, true)
				}
				at += rw
			}
			continue
		}
		break
	}
	return at
}

// overhangSkips tells whether item it, next to a ruby column, lets its
// annotations overhang past it: the edge of an inline box without
// margins, borders or padding there.
func overhangSkips(it *item) bool {
	return (it.kind == itOpen || it.kind == itClose) && it.w == 0
}

// overhangSpace tells whether ruby annotations may overhang r as a whole:
// a no-break space or another space separator.
func overhangSpace(r rune) bool {
	return r == ' ' || r == ' ' || otherSpace(r)
}

// overhangBlank returns how much of r, w wide, ruby annotations may
// overhang from the side of the ruby, which is after r or else before it:
// the blank half of fullwidth opening punctuation after the ruby and of
// closing punctuation before it, and a quarter of a fullwidth middle dot.
func overhangBlank(r rune, w float64, st *Style, after bool) float64 {
	if w < st.FontSize*0.99 {
		return 0 // not fullwidth
	}
	switch {
	case r == '・' || r == '·' || r == '：' || r == '；':
		return w / 4
	case after && unicode.Is(unicode.Ps, r), !after && unicode.Is(unicode.Pe, r):
		return w / 2
	}
	return 0
}

// tabOrigin returns where the tab stops of the lines of b start, from
// the start of its content box: in a ruby base or annotation they are
// those of the line the ruby is in.
func tabOrigin(b *Box) float64 {
	if b.parent != nil && b.parent.rubyCol {
		return b.parent.tabAt
	}
	return 0
}

// rubyTabs lays out ruby column item it again when it has tabs and is
// now at another position at in a line of b, which its tab stops are
// from.
func (l *layouter) rubyTabs(b *Box, it *item, at float64, measure bool) {
	c := it.box
	at += tabOrigin(b)
	if c.tabAt == at || !hasTab(c) {
		return
	}
	c.tabAt = at
	clearIntrinsic(c)
	l.layoutRubyColumn(c)
	it.w = c.marginBox().W
	if measure {
		it.minW = it.w
	}
	prepOverhang(it, b.st.Direction == "rtl")
}

// hasTab tells whether there is a preserved tab in b.
func hasTab(b *Box) bool {
	if b.kind == kText {
		return b.st.preserveSpaces() && strings.Contains(b.text, "\t")
	}
	for _, k := range b.kids {
		if hasTab(k) {
			return true
		}
	}
	return false
}

// textNext tells whether text comes right before (dir -1) or after (dir
// 1) items[i], with only edges of inline boxes that ruby annotations may
// overhang between them.
func textNext(items []item, i, dir int) bool {
	for n := i + dir; n >= 0 && n < len(items); n += dir {
		switch it := &items[n]; {
		case overhangSkips(it):
			continue
		case it.kind == itText:
			return it.w > 0
		}
		return false
	}
	return false
}
