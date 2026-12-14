package engine

import (
	"strings"
	"unicode"

	"golang.org/x/text/width"
)

// The character classes of text-autospace (css-text-4 section 8.4.1).
const (
	asOther = iota
	asIdeograph
	asLetter
	asNumeral
)

// autospaceClass returns the class of r for text-autospace: an ideograph,
// a non-ideographic letter or numeral, or another character.
func autospaceClass(r rune) int {
	if r < 0x80 {
		switch {
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			return asLetter
		case r >= '0' && r <= '9':
			return asNumeral
		}
		return asOther
	}
	if r >= 0x3041 && r <= 0x30ff && !unicode.IsPunct(r) || r >= 0x31c0 && r <= 0x31ff || unicode.Is(unicode.Han, r) {
		return asIdeograph
	}
	k := width.LookupRune(r).Kind()
	switch {
	case unicode.IsLetter(r) || unicode.IsMark(r):
		if k != width.EastAsianWide && k != width.EastAsianFullwidth {
			return asLetter
		}
	case unicode.Is(unicode.Nd, r):
		if k != width.EastAsianFullwidth {
			return asNumeral
		}
	}
	return asOther
}

// autospaceChinese tells whether r, a character of no class, is spaced from
// ideographs as a letter in Chinese: the punctuation that goes with words
// and numbers, as in 20% and C#, which has the value Conditional in Unicode
// Technical Report 59.
func autospaceChinese(r rune) bool {
	switch r {
	case '"', '\'', '*', '/', 0xb7, 0x2020, 0x2021, 0x2026:
		return false
	}
	if !unicode.Is(unicode.Po, r) {
		return false
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth, width.EastAsianHalfwidth:
		return false
	}
	return true
}

// chineseLang tells whether the language of st is Chinese or one of the
// languages that the tag zh includes.
func chineseLang(st *Style) bool {
	l, _, _ := strings.Cut(langOf(st), "-")
	switch l {
	case "zh", "cmn", "yue", "wuu", "hak", "nan", "gan", "hsn", "lzh", "cdo", "cjy", "cpx", "czh", "czo", "mnp":
		return true
	}
	return false
}

// clusterExtend tells whether r belongs to the typographic character unit
// of the character before it: a combining mark, a variation selector or
// the zero width joiner.
func clusterExtend(r rune) bool {
	return unicode.IsMark(r) || r == 0x200d
}

// autospaced tells whether text-autospace with the spacing left out off
// puts space between characters of the classes a and b.
func autospaced(a, b int, off uint8) bool {
	if a == asNumeral || b == asNumeral {
		return off&autospaceNumeric == 0 && (a == asIdeograph || b == asIdeograph)
	}
	return off&autospaceAlpha == 0 && (a == asIdeograph && b == asLetter || a == asLetter && b == asIdeograph)
}

// autospace inserts the spacing of text-autospace between ideographs and
// the letters and numerals of other scripts next to them on a line
// (css-text-4 section 8.4). The space is an item of its own, which goes
// at the end and the start of a line like a collapsible space; a line
// may break after it where it could between the characters. Margins,
// borders and padding between the characters, and any other content,
// keep them apart. The element that contains the boundary gives the
// spacing.
func (l *layouter) autospace(items []item) []item {
	type gap struct {
		at, off int    // the item and the offset in its text of the character after the gap
		prev    int    // the item of the character before it
		st      *Style // the style of the innermost element around the gap
		after   int    // the item the space goes after when off is 0
	}
	var gaps []gap
	prev, prevClass := -1, asOther
	var close *item // the last inline box end since the character before
	closeAt := -1
	for i := range items {
		it := &items[i]
		switch it.kind {
		case itOpen, itClose:
			if it.w != 0 {
				prev = -1
			} else if it.kind == itClose {
				close, closeAt = it, i
			}
			continue
		case itAbs, itFloat:
			continue
		case itText:
		default:
			prev = -1
			continue
		}
		if it.text == "" {
			continue
		}
		for off, r := range it.text {
			if prev >= 0 && clusterExtend(r) {
				// The character unit before goes on to here.
				prev, close, closeAt = i, nil, -1
				continue
			}
			c := autospaceClass(r)
			if c == asOther && autospaceChinese(r) && chineseLang(it.st) {
				c = asLetter
			}
			if (c == asLetter || c == asNumeral) && (it.combined || it.st.upright() || it.st.orientVert() == vertMixed && inRanges(uprightRunes, r)) {
				c = asOther
			}
			if prev >= 0 {
				st, after := it.st, i-1
				if prev != i {
					st, after = items[prev].st, prev
					if close != nil && closeAt > prev {
						after = closeAt
						if close.box != nil && close.box.parent != nil {
							st = close.box.parent.st
						} else {
							st = it.st
						}
					}
				}
				if autospaced(prevClass, c, st.NoAutospace) {
					gaps = append(gaps, gap{at: i, off: off, prev: prev, st: st, after: after})
				}
			}
			prev, prevClass = i, c
			close, closeAt = nil, -1
		}
	}
	if len(gaps) == 0 {
		return items
	}
	out := make([]item, 0, len(items)+2*len(gaps))
	pos := make([]int, len(items)) // where the last piece of each item is in out
	g := 0
	for i, it := range items {
		// Split the text where the spacing goes inside it.
		from := 0
		for g < len(gaps) && gaps[g].at == i && gaps[g].off > 0 {
			part := it
			part.text = it.text[from:gaps[g].off]
			part.w = l.textWidth(it.st, it.font, part.text)
			part.breakAfter, part.keepBreak, part.shy = false, false, false
			out = append(out, part, l.autospaceItem(gaps[g].st, false, false))
			from = gaps[g].off
			g++
		}
		if from > 0 {
			it.text = it.text[from:]
			it.w = l.textWidth(it.st, it.font, it.text)
		}
		out = append(out, it)
		pos[i] = len(out) - 1
		// The spacing at a boundary between items: the line may break
		// after it where it could after the character before.
		for g < len(gaps) && gaps[g].off == 0 && gaps[g].after == i {
			p := &out[pos[gaps[g].prev]]
			sp := l.autospaceItem(gaps[g].st, p.breakAfter, p.keepBreak)
			sp.avoid = p.avoid
			p.breakAfter, p.keepBreak, p.avoid = false, false, 0
			out = append(out, sp)
			g++
		}
	}
	return out
}

// autospaceItem is the space of text-autospace in an element of style st.
func (l *layouter) autospaceItem(st *Style, breakAfter, keepBreak bool) item {
	w := st.AutospaceSize * st.icRatio(st.fonts.font(st)) * st.FontSize
	return item{kind: itSpace, st: st, font: l.font(st), w: w, collapsible: true, autospace: true, breakAfter: breakAfter, keepBreak: keepBreak}
}
