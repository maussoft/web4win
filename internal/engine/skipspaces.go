package engine

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// The bits of text-decoration-skip-spaces.
const (
	skipStart = 1 << iota // spacers at the start of a line
	skipEnd               // spacers at the end of a line
	skipAll               // all spacers
)

// parseSkipSpaces parses a value of text-decoration-skip-spaces:
// none | all | [ start || end ].
func parseSkipSpaces(v string) (int, bool) {
	switch v {
	case "none":
		return 0, true
	case "all":
		return skipAll, true
	}
	f := strings.Fields(v)
	if len(f) == 0 || len(f) > 2 {
		return 0, false
	}
	bits := 0
	for _, w := range f {
		b := 0
		switch w {
		case "start":
			b = skipStart
		case "end":
			b = skipEnd
		default:
			return 0, false
		}
		if bits&b != 0 {
			return 0, false
		}
		bits |= b
	}
	return bits, true
}

// spacer tells that r is a spacer of text-decoration-skip-spaces: a space
// separator other than the narrow no-break space.
func spacer(r rune) bool {
	return r != 0x202f && unicode.Is(unicode.Zs, r)
}

// onlySpacers tells that s has nothing but spacers.
func onlySpacers(s string) bool {
	for _, r := range s {
		if !spacer(r) {
			return false
		}
	}
	return true
}

// markLineEdges marks the pieces of text of the lines of b whose
// decorations skip the spacers at their left or right edge, which only
// spacers separate from the start or the end of the line.
func markLineEdges(b *Box) {
	for _, ln := range b.lines {
		mark := func(i int, left bool) bool {
			fr := &ln.frags[i]
			switch fr.kind {
			case fAtomic:
				return false
			case fText:
				// The left of a line is its start, unless it is
				// right-to-left.
				bit := skipStart
				if left == ln.rtl {
					bit = skipEnd
				}
				if fr.st.SkipSpaces&(bit|skipAll) != 0 {
					if left {
						fr.skipL = true
					} else {
						fr.skipR = true
					}
				}
				return onlySpacers(fr.text)
			}
			return true
		}
		for i := range ln.frags {
			ln.frags[i].skipL, ln.frags[i].skipR = false, false
		}
		for i := 0; i < len(ln.frags) && mark(i, true); i++ {
		}
		for i := len(ln.frags) - 1; i >= 0 && mark(i, false); i-- {
		}
	}
}

// decoGaps returns where the decorations of a piece of text skip its
// spacers: those at the edges of the line, see
// markLineEdges, or all of them for text-decoration-skip-spaces: all,
// each with the spacing next to it.
func (p *painter) decoGaps(fr *frag) [][2]float64 {
	st := fr.st
	all := st.SkipSpaces&skipAll != 0
	if !fr.skipL && !fr.skipR && !(all && strings.ContainsFunc(fr.text, spacer)) {
		return nil
	}
	// The advance of the text up to each rune, in logical order.
	var at []float64
	var adv float64
	for i, r := range fr.text {
		at = append(at, adv)
		pre := fr.text[:i+utf8.RuneLen(r)]
		adv = fr.font.Width(pre) + st.LetterSpacing*float64(spacedRunes(pre))
		if st.WordSpacing != 0 {
			adv += st.WordSpacing * float64(strings.Count(pre, " ")+strings.Count(pre, "\u00a0"))
		}
	}
	runes := []rune(fr.text)
	at = append(at, fr.w)
	// glyphEnd is where the ink of rune i ends: before its spacing.
	glyphEnd := func(i int) float64 {
		e := at[i+1]
		if spacedRunes(string(runes[i])) > 0 {
			e -= st.LetterSpacing
		}
		return max(at[i], e)
	}
	var gaps [][2]float64 // logical
	skipFrom := func(i, j int) {
		// Spacers i to j (excluding), with the spacing of the rune before.
		a := at[i]
		if i > 0 {
			a = glyphEnd(i - 1)
		}
		gaps = append(gaps, [2]float64{a, at[j]})
	}
	startEdge, endEdge := fr.skipL, fr.skipR
	if fr.rtl {
		startEdge, endEdge = endEdge, startEdge
	}
	n := len(runes)
	if startEdge {
		j := 0
		for j < n && spacer(runes[j]) {
			j++
		}
		if j > 0 {
			gaps = append(gaps, [2]float64{0, at[j]})
		}
	}
	if all {
		for i := 0; i < n; {
			if !spacer(runes[i]) {
				i++
				continue
			}
			j := i
			for j < n && spacer(runes[j]) {
				j++
			}
			skipFrom(i, j)
			i = j
		}
	}
	if endEdge {
		j := n
		for j > 0 && spacer(runes[j-1]) {
			j--
		}
		if j > 0 {
			// The spacing after the last rune at the end of the line too.
			gaps = append(gaps, [2]float64{glyphEnd(j - 1), at[n]})
		} else {
			gaps = append(gaps, [2]float64{0, at[n]})
		}
	}
	for i, g := range gaps {
		if fr.rtl {
			gaps[i] = [2]float64{fr.x + fr.w - g[1], fr.x + fr.w - g[0]}
		} else {
			gaps[i] = [2]float64{fr.x + g[0], fr.x + g[1]}
		}
	}
	return gaps
}
