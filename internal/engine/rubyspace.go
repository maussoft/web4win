package engine

import (
	"slices"
	"unicode/utf8"
)

// White space at the edges of ruby bases. The bases are laid out in the line
// as a sequence of inline boxes (CSS Ruby 1 sections 2.5 and 3), so that the
// white space at the start and the end of the text of a base collapses with
// that of the content around it and is dropped at the edges of lines. A
// ruby column is laid out with a space at its edges, or without them:
// Box.rubyKeep.

// edgeSpace tells whether the inline content kids starts (dir 1) or ends
// (dir -1) with collapsible white space, and whether a segment break is in it.
func edgeSpace(kids []*Box, dir int) (space, brk, done bool) {
	for i := range kids {
		k := kids[i]
		if dir < 0 {
			k = kids[len(kids)-1-i]
		}
		switch {
		case k.kind == kText:
			if k.st.preserveSpaces() {
				return space, brk, true
			}
			for s := k.text; s != ""; {
				r, n := utf8.DecodeRuneInString(s)
				if dir < 0 {
					r, n = utf8.DecodeLastRuneInString(s)
					s = s[:len(s)-n]
				} else {
					s = s[n:]
				}
				if !isWS(r) {
					return space, brk, true
				}
				space, brk = true, brk || r == '\n'
			}
		case k.outOfFlow() || k.isFloat():
		case k.kind == kInline:
			s, b, d := edgeSpace(k.kids, dir)
			space, brk = space || s, brk || b
			if d {
				return space, brk, true
			}
		default:
			return space, brk, true
		}
	}
	return space, brk, false
}

// contentRune returns the first (dir 1) or the last character of the text
// s that counts next to a segment break, or -1 without one.
func contentRune(s string, dir int) rune {
	for s != "" {
		r, n := utf8.DecodeRuneInString(s)
		if dir < 0 {
			r, n = utf8.DecodeLastRuneInString(s)
			s = s[:len(s)-n]
		} else {
			s = s[n:]
		}
		if r == '￼' {
			return -1
		}
		if !isWS(r) && !ignorable(r) {
			return r
		}
	}
	return -1
}

// lastContent returns the index of the last item before n that is neither
// the edge of an inline box nor out of flow, or -1.
func (z *itemizer) lastContent(n int) int {
	for n--; n >= 0; n-- {
		p := &z.items[n]
		if p.kind != itOpen && p.kind != itClose && p.kind != itAbs && p.kind != itFloat && !(p.kind == itText && p.text == "") {
			return n
		}
	}
	return -1
}

// breakRune returns the character that item n gives for a segment break
// after it, or -1.
func (z *itemizer) breakRune(n int) rune {
	if n < 0 {
		return -1
	}
	switch p := &z.items[n]; {
	case p.kind == itText:
		return contentRune(p.text, -1)
	case p.kind == itAtomic && p.box.rubyCol:
		return contentRune(rubyRawText(p.box.kids[0].kids), -1)
	}
	return -1
}

// breakSpace notes that a segment break is in the white space that the
// items end with, see endBreak.
func (z *itemizer) breakSpace() {
	if n := z.lastContent(len(z.items)); n >= 0 {
		z.items[n].seg = true
	}
}

// endBreak removes the space that the items end with when there is a
// segment break in it that goes before the character b of the content that
// follows (css-text-4 section 4.1.3), and reports whether it did.
func (z *itemizer) endBreak(b rune, st *Style) bool {
	if b < 0 || !z.lastSpace {
		return false
	}
	n := z.lastContent(len(z.items))
	if n < 0 || !z.items[n].seg {
		return false
	}
	it := &z.items[n]
	if it.kind == itAtomic && it.box.rubyCol && it.box.rubyWS[1] {
		if a := z.breakRune(n); a < 0 || !removesBreak(a, b, st) {
			return false
		}
		it.box.rubyWS[1] = false
		z.l.setRubySpaces(it, it.box.rubyWS[0], false, z.measure, z.rtl)
	} else if it.kind == itSpace && it.collapsible {
		if a := z.breakRune(z.lastContent(n)); a < 0 || !removesBreak(a, b, st) {
			return false
		}
		// The line may break where the space was as between the
		// characters, see word.
		z.items = append(z.items[:n], z.items[n+1:]...)
	} else {
		return false
	}
	z.lastSpace = false
	return true
}

// rubySpaces finds which spaces at the edges of its base ruby column k
// keeps after the items so far, and reports whether white space ends it.
func (z *itemizer) rubySpaces(k *Box) (trail, brk bool) {
	k.rubyWS = [2]bool{}
	base := k.kids[0].kids
	raw := rubyRawText(base)
	first := contentRune(raw, 1)
	lead, lbrk, _ := edgeSpace(base, 1)
	if k.rubyLone {
		k.rubyWS = [2]bool{!z.lastSpace, !z.lastSpace}
		k.rubyKeep = k.rubyWS
		return true, false
	}
	if lead && lbrk && z.lastSpace {
		z.breakSpace()
	}
	removed := z.endBreak(first, k.st)
	if lead && !removed && !z.lastSpace {
		a := z.breakRune(z.lastContent(len(z.items)))
		k.rubyWS[0] = !(lbrk && a >= 0 && first >= 0 && removesBreak(a, first, k.st))
	}
	k.rubyWS[1], brk, _ = edgeSpace(base, -1)
	k.rubyKeep = k.rubyWS
	return k.rubyWS[1], brk
}

// setRubySpaces lays out the ruby column of item it again, with or without
// the spaces at the start and the end of its base.
func (l *layouter) setRubySpaces(it *item, lead, trail, measure, rtl bool) {
	c := it.box
	if c.rubyKeep == [2]bool{lead, trail} {
		return
	}
	c.rubyKeep = [2]bool{lead, trail}
	clearIntrinsic(c)
	if measure {
		mn, mx := l.intrinsic(c)
		it.w, it.minW = mx+c.m[1]+c.m[3], mn+c.m[1]+c.m[3]
		return
	}
	l.layoutRubyColumn(c)
	it.w = c.marginBox().W
	prepOverhang(it, rtl)
}

// rubyTrail returns how much narrower the ruby column of item it is without
// the space at the end of its base, which goes at the end of a line.
func (l *layouter) rubyTrail(it *item) float64 {
	if it.kind != itAtomic || !it.box.rubyCol || !it.box.rubyKeep[1] {
		return 0
	}
	c := it.box
	w, _ := l.rubyColumnWidth(c)
	c.rubyKeep[1] = false
	clearIntrinsic(c)
	n, _ := l.rubyColumnWidth(c)
	c.rubyKeep[1] = true
	clearIntrinsic(c)
	return w - n
}

// trimRubyEnd drops the space at the end of the base of a ruby column that
// ends the line li.
func (l *layouter) trimRubyEnd(items []item, li []int, rtl bool) {
	for n := len(li) - 1; n >= 0; n-- {
		switch it := &items[li[n]]; it.kind {
		case itOpen, itClose, itAbs, itFloat, itBreak:
			continue
		case itAtomic:
			if it.box.rubyCol && it.box.rubyKeep[1] {
				l.setRubySpaces(it, it.box.rubyKeep[0], false, false, rtl)
			}
		}
		return
	}
}

// keepEdgeSpaces makes the spaces at the edges of b, the base of a ruby
// column, that the column keeps count as content. The space of a base that
// is just a space goes with them, and that of an annotation with it.
func keepEdgeSpaces(items []item, b *Box) []item {
	c := b.parent
	keep := c.rubyKeep
	base := b == c.kids[0]
	if c.rubyLone && (base || b.rubyLone) {
		if keep == [2]bool{true, true} {
			return items
		}
		return slices.DeleteFunc(items, func(it item) bool { return it.kind == itSpace })
	}
	if !base {
		return items
	}
	edge := func(n int) bool {
		it := &items[n]
		if it.kind == itSpace {
			it.collapsible = false
		}
		return it.kind != itOpen && it.kind != itClose && it.kind != itAbs && it.kind != itFloat
	}
	for n := 0; keep[0] && n < len(items) && !edge(n); n++ {
	}
	for n := len(items) - 1; keep[1] && n >= 0 && !edge(n); n-- {
	}
	return items
}
