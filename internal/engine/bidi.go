package engine

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/bidi"
)

// Bidirectional text: the levels of the Unicode Bidirectional Algorithm
// (UAX #9) for the content of a block, with the embeddings and overrides
// of direction and unicode-bidi, and the visual order of each line.
// Brackets are not paired.

// Directional formatting characters.
const (
	cLRE = '‪'
	cRLE = '‫'
	cPDF = '‬'
	cLRO = '‭'
	cRLO = '‮'
	cLRI = '⁦'
	cRLI = '⁧'
	cFSI = '⁨'
	cPDI = '⁩'
	cObj = '￼' // an atomic inline: a neutral
)

func bidiClass(r rune) bidi.Class {
	switch r {
	case cLRE:
		return bidi.LRE
	case cRLE:
		return bidi.RLE
	case cPDF:
		return bidi.PDF
	case cLRO:
		return bidi.LRO
	case cRLO:
		return bidi.RLO
	case cLRI:
		return bidi.LRI
	case cRLI:
		return bidi.RLI
	case cFSI:
		return bidi.FSI
	case cPDI:
		return bidi.PDI
	case cObj:
		return bidi.ON
	}
	p, _ := bidi.LookupRune(r)
	return p.Class()
}

// needsBidi reports whether text has right-to-left characters or
// directional formatting characters.
func needsBidi(s string) bool {
	for _, r := range s {
		if r < 0x590 {
			continue
		}
		switch bidiClass(r) {
		case bidi.R, bidi.AL, bidi.AN, bidi.LRE, bidi.RLE, bidi.LRO, bidi.RLO, bidi.LRI, bidi.RLI, bidi.FSI, bidi.PDF, bidi.PDI:
			return true
		}
	}
	return false
}

// bidiLevels resolves the embedding level of each character of a
// paragraph with the base level base (0 or 1).
func bidiLevels(cls []bidi.Class, base int8) []int8 {
	// A paragraph separator ends a paragraph: each is resolved on its own.
	for i, c := range cls {
		if c == bidi.B && i+1 < len(cls) {
			return append(paragraphLevels(cls[:i+1], base), bidiLevels(cls[i+1:], base)...)
		}
	}
	return paragraphLevels(cls, base)
}

// plaintextLevels resolves the levels of the characters of paragraphs
// whose base levels their first strong characters give (rules P2 and
// P3). A paragraph without strong characters has the base level of the
// one before it, and the first that of def. It returns the base level of
// the paragraph of each character too.
func plaintextLevels(cls []bidi.Class, def int8) (lv, para []int8) {
	base := def
	for len(cls) > 0 {
		n := len(cls)
		for i, c := range cls {
			if c == bidi.B {
				n = i + 1
				break
			}
		}
		switch firstStrong(cls[:n]) {
		case bidi.R:
			base = 1
		case bidi.L:
			base = 0
		}
		lv = append(lv, paragraphLevels(cls[:n], base)...)
		for range n {
			para = append(para, base)
		}
		cls = cls[n:]
	}
	return lv, para
}

func paragraphLevels(cls []bidi.Class, base int8) []int8 {
	n := len(cls)
	lv := make([]int8, n)
	t := make([]bidi.Class, n)
	removed := make([]bool, n)
	match := matchIsolates(cls)
	// X1-X8: explicit levels.
	type entry struct {
		level    int8
		override bidi.Class // L, R, or ON for none
		isolate  bool
	}
	stack := []entry{{base, bidi.ON, false}}
	overIsolates, overEmbeds, isolates := 0, 0, 0
	deeper := func(l int8, rtl bool) int8 {
		if rtl {
			return (l + 1) | 1
		}
		return (l + 2) &^ 1
	}
	for i, c := range cls {
		top := stack[len(stack)-1]
		switch c {
		case bidi.RLE, bidi.LRE, bidi.RLO, bidi.LRO:
			lv[i], removed[i] = top.level, true
			nl := deeper(top.level, c == bidi.RLE || c == bidi.RLO)
			ov := bidi.ON
			switch c {
			case bidi.RLO:
				ov = bidi.R
			case bidi.LRO:
				ov = bidi.L
			}
			if nl <= 125 && overIsolates == 0 && overEmbeds == 0 {
				stack = append(stack, entry{nl, ov, false})
			} else if overIsolates == 0 {
				overEmbeds++
			}
		case bidi.RLI, bidi.LRI, bidi.FSI:
			// An isolate initiator is a neutral at the level outside.
			lv[i], t[i] = top.level, c
			if top.override != bidi.ON {
				t[i] = top.override
			}
			rtl := c == bidi.RLI
			if c == bidi.FSI {
				end := match[i]
				if end < 0 {
					end = n
				}
				rtl = firstStrong(cls[i+1:end]) == bidi.R
			}
			nl := deeper(top.level, rtl)
			if nl <= 125 && overIsolates == 0 && overEmbeds == 0 {
				isolates++
				stack = append(stack, entry{nl, bidi.ON, true})
			} else {
				overIsolates++
			}
		case bidi.PDI:
			switch {
			case overIsolates > 0:
				overIsolates--
			case isolates > 0:
				overEmbeds = 0
				for !stack[len(stack)-1].isolate {
					stack = stack[:len(stack)-1]
				}
				stack = stack[:len(stack)-1]
				isolates--
			}
			top = stack[len(stack)-1]
			lv[i], t[i] = top.level, c
			if top.override != bidi.ON {
				t[i] = top.override
			}
		case bidi.PDF:
			lv[i], removed[i] = top.level, true
			switch {
			case overIsolates > 0:
			case overEmbeds > 0:
				overEmbeds--
			case !top.isolate && len(stack) > 1:
				stack = stack[:len(stack)-1]
			}
		case bidi.B:
			lv[i], t[i] = base, bidi.B
			stack = stack[:1]
		case bidi.BN:
			lv[i], removed[i] = top.level, true
		default:
			lv[i], t[i] = top.level, c
			if top.override != bidi.ON {
				t[i] = top.override
			}
		}
	}
	// X10: level runs of the characters that are left, joined into
	// isolating run sequences from an isolate initiator to its PDI.
	var idx []int
	pos := make([]int, n) // where a character is in idx
	for i := range n {
		if !removed[i] {
			pos[i] = len(idx)
			idx = append(idx, i)
		}
	}
	dirOf := func(l int8) bidi.Class {
		if l%2 == 1 {
			return bidi.R
		}
		return bidi.L
	}
	runEnd := func(s int) int {
		e := s
		for e < len(idx) && lv[idx[e]] == lv[idx[s]] {
			e++
		}
		return e
	}
	// An isolate initiator at the end of a level run goes on with the
	// level run its PDI starts.
	joined := func(init int) bool {
		pdi := match[init]
		if !isIsolateInit(cls[init]) || pdi < 0 {
			return false
		}
		a, z := pos[init], pos[pdi]
		return a+1 < len(idx) && lv[idx[a+1]] != lv[init] && lv[idx[z-1]] != lv[pdi]
	}
	for s := 0; s < len(idx); {
		e := runEnd(s)
		if first := idx[s]; cls[first] == bidi.PDI && match[first] >= 0 && joined(match[first]) {
			// It goes on from the sequence of its isolate initiator.
			s = e
			continue
		}
		seq := append([]int{}, idx[s:e]...)
		for {
			last := seq[len(seq)-1]
			if !joined(last) {
				break
			}
			p := pos[match[last]]
			seq = append(seq, idx[p:runEnd(p)]...)
		}
		first, last := seq[0], seq[len(seq)-1]
		prev, next := base, base
		if p := pos[first]; p > 0 {
			prev = lv[idx[p-1]]
		}
		if p := pos[last]; p+1 < len(idx) && !isIsolateInit(cls[last]) {
			next = lv[idx[p+1]]
		}
		resolveRun(t, seq, dirOf(max(lv[first], prev)), dirOf(max(lv[last], next)), dirOf(lv[first]))
		s = e
	}
	// I1, I2: implicit levels.
	for _, i := range idx {
		switch {
		case lv[i]%2 == 0 && t[i] == bidi.R:
			lv[i]++
		case lv[i]%2 == 0 && (t[i] == bidi.AN || t[i] == bidi.EN):
			lv[i] += 2
		case lv[i]%2 == 1 && (t[i] == bidi.L || t[i] == bidi.AN || t[i] == bidi.EN):
			lv[i]++
		}
	}
	// Removed characters take the level of the one before.
	for i := range n {
		if removed[i] {
			if i > 0 {
				lv[i] = lv[i-1]
			} else {
				lv[i] = base
			}
		}
	}
	// L1: segment separators (tabs) go to the paragraph level, with the
	// white space and isolate formatting characters before them.
	for i := range n {
		if cls[i] != bidi.S {
			continue
		}
		lv[i] = base
		for j := i - 1; j >= 0; j-- {
			if c := cls[j]; c != bidi.WS && c != bidi.BN && !isIsolateInit(c) && c != bidi.PDI && !removed[j] {
				break
			}
			lv[j] = base
		}
	}
	return lv
}

// isolating reports whether an inline box with style st is an isolate.
func isolating(st *Style) bool {
	switch st.UnicodeBidi {
	case "isolate", "isolate-override", "plaintext":
		return true
	}
	return false
}

func isIsolateInit(c bidi.Class) bool { return c == bidi.RLI || c == bidi.LRI || c == bidi.FSI }

// matchIsolates pairs the isolate initiators with their PDIs (BD9): the
// index of the other of the pair, or -1.
func matchIsolates(cls []bidi.Class) []int {
	match := make([]int, len(cls))
	var open []int
	for i, c := range cls {
		match[i] = -1
		switch {
		case isIsolateInit(c):
			open = append(open, i)
		case c == bidi.PDI && len(open) > 0:
			o := open[len(open)-1]
			open = open[:len(open)-1]
			match[i], match[o] = o, i
		}
	}
	return match
}

// firstStrong returns L or R for the first strong character outside
// isolates (rules P2 and P3), or ON without one.
func firstStrong(cls []bidi.Class) bidi.Class {
	depth := 0
	for _, c := range cls {
		switch {
		case isIsolateInit(c):
			depth++
		case c == bidi.PDI:
			if depth > 0 {
				depth--
			}
		case depth > 0:
		case c == bidi.L:
			return bidi.L
		case c == bidi.R || c == bidi.AL:
			return bidi.R
		}
	}
	return bidi.ON
}

// resolveRun applies the weak and neutral rules (W1-W7, N1-N2) to the
// types of an isolating run sequence.
func resolveRun(t []bidi.Class, run []int, sos, eos, emb bidi.Class) {
	// W1: a non-spacing mark takes the type of the character before, or
	// ON after an isolate initiator or PDI.
	prev := sos
	for _, i := range run {
		if t[i] == bidi.NSM {
			t[i] = prev
			if isIsolateInit(prev) || prev == bidi.PDI {
				t[i] = bidi.ON
			}
		}
		prev = t[i]
	}
	// W2: European numbers after Arabic letters are Arabic numbers.
	strong := sos
	for _, i := range run {
		switch t[i] {
		case bidi.L, bidi.R, bidi.AL:
			strong = t[i]
		case bidi.EN:
			if strong == bidi.AL {
				t[i] = bidi.AN
			}
		}
	}
	// W3
	for _, i := range run {
		if t[i] == bidi.AL {
			t[i] = bidi.R
		}
	}
	// W4: one separator between two numbers of the same kind.
	for k := 1; k+1 < len(run); k++ {
		a, c, b := t[run[k-1]], t[run[k]], t[run[k+1]]
		if c == bidi.ES && a == bidi.EN && b == bidi.EN || c == bidi.CS && a == bidi.EN && b == bidi.EN {
			t[run[k]] = bidi.EN
		} else if c == bidi.CS && a == bidi.AN && b == bidi.AN {
			t[run[k]] = bidi.AN
		}
	}
	// W5: terminators next to European numbers.
	for k := 0; k < len(run); k++ {
		if t[run[k]] != bidi.ET {
			continue
		}
		e := k
		for e < len(run) && t[run[e]] == bidi.ET {
			e++
		}
		if k > 0 && t[run[k-1]] == bidi.EN || e < len(run) && t[run[e]] == bidi.EN {
			for j := k; j < e; j++ {
				t[run[j]] = bidi.EN
			}
		}
		k = e - 1
	}
	// W6
	for _, i := range run {
		switch t[i] {
		case bidi.ES, bidi.ET, bidi.CS:
			t[i] = bidi.ON
		}
	}
	// W7: European numbers after left-to-right text are left-to-right.
	strong = sos
	for _, i := range run {
		switch t[i] {
		case bidi.L, bidi.R:
			strong = t[i]
		case bidi.EN:
			if strong == bidi.L {
				t[i] = bidi.L
			}
		}
	}
	// N1, N2: neutrals between characters of the same direction take it,
	// others the direction of the embedding.
	isNeutral := func(c bidi.Class) bool {
		return c == bidi.B || c == bidi.S || c == bidi.WS || c == bidi.ON || isIsolateInit(c) || c == bidi.PDI
	}
	dir := func(c bidi.Class) bidi.Class {
		if c == bidi.EN || c == bidi.AN {
			return bidi.R
		}
		return c
	}
	for k := 0; k < len(run); k++ {
		if !isNeutral(t[run[k]]) {
			continue
		}
		e := k
		for e < len(run) && isNeutral(t[run[e]]) {
			e++
		}
		before, after := sos, eos
		if k > 0 {
			before = dir(t[run[k-1]])
		}
		if e < len(run) {
			after = dir(t[run[e]])
		}
		d := emb
		if before == after {
			d = before
		}
		for j := k; j < e; j++ {
			t[run[j]] = d
		}
		k = e - 1
	}
}

// bidiItems resolves the levels of the inline content of a block and
// splits text where the level changes. It returns the items unchanged and
// false when everything is left-to-right.
func (l *layouter) bidiItems(b *Box, items []item) ([]item, bool) {
	rtl := b.st.Direction == "rtl"
	override := b.st.UnicodeBidi == "bidi-override" || b.st.UnicodeBidi == "isolate-override"
	need := rtl || override
	for i := range items {
		it := &items[i]
		// An inline of the other direction has its start and end edges
		// the other way round too. Without right-to-left text or boxes
		// all levels are even: embeddings, isolates and overrides then
		// change nothing.
		if it.kind == itOpen && it.box.st.Direction != b.st.Direction || it.kind == itText && !it.combined && it.st.orientVert() != vertUpright && needsBidi(it.text) {
			need = true
			break
		}
	}
	if !need {
		return items, false
	}
	// The paragraph: the characters of the items, with formatting
	// characters for the inline boxes.
	var cls []bidi.Class
	start := make([]int, len(items))
	opener := func(st *Style) []rune {
		r := st.Direction == "rtl"
		switch st.UnicodeBidi {
		case "embed":
			if r {
				return []rune{cRLE}
			}
			return []rune{cLRE}
		case "bidi-override":
			if r {
				return []rune{cRLO}
			}
			return []rune{cLRO}
		case "isolate":
			if r {
				return []rune{cRLI}
			}
			return []rune{cLRI}
		case "plaintext":
			return []rune{cFSI}
		case "isolate-override":
			if r {
				return []rune{cRLI, cRLO}
			}
			return []rune{cLRI, cLRO}
		}
		return nil
	}
	closer := func(st *Style) []rune {
		switch st.UnicodeBidi {
		case "embed", "bidi-override":
			return []rune{cPDF}
		case "isolate", "plaintext":
			return []rune{cPDI}
		case "isolate-override":
			return []rune{cPDF, cPDI}
		}
		return nil
	}
	add := func(rs ...rune) {
		for _, r := range rs {
			cls = append(cls, bidiClass(r))
		}
	}
	// The embeddings and isolates open at each item, which a paragraph
	// break closes and the next paragraph opens again.
	var open [][]rune
	if override {
		// The block's own override covers all of its content.
		if rtl {
			open = append(open, []rune{cRLO})
		} else {
			open = append(open, []rune{cLRO})
		}
		add(open[0]...)
	}
	for i := range items {
		it := &items[i]
		start[i] = len(cls)
		switch it.kind {
		case itText:
			switch {
			case it.combined:
				add(cObj) // as one character
				// Its own text is ordered when it is painted, which an
				// override around it also applies to.
				for _, o := range slices.Backward(open) {
					if len(o) == 0 {
						continue
					}
					if o[len(o)-1] == cRLO {
						it.text = string(rune(cRLO)) + it.text + string(rune(cPDF))
					}
					break
				}
			case it.st.orientVert() == vertUpright:
				// All its characters are strong left-to-right ones.
				for range it.text {
					add('A')
				}
			default:
				for _, r := range it.text {
					add(r)
				}
			}
		case itSpace:
			if it.autospace {
				// No character: it takes the level of the characters
				// around it, see below.
			} else if it.text == "" {
				add('​')
			} else if it.tab {
				add('\t') // a segment separator
			} else {
				for _, r := range it.text {
					add(r)
				}
			}
		case itOpen:
			o := opener(it.box.st)
			open = append(open, o)
			add(o...)
		case itClose:
			if len(open) > 0 {
				open = open[:len(open)-1]
			}
			add(closer(it.box.st)...)
		case itAtomic, itAbs:
			// An absolute box takes a neutral's level, for its static
			// position.
			add(cObj)
		case itBreak:
			if it.text == "\u2028" {
				add(' ') // white space to the bidi algorithm
				continue
			}
			for n := len(open) - 1; n >= 0; n-- {
				for _, r := range slices.Backward(open[n]) {
					switch r {
					case cRLE, cLRE, cRLO, cLRO:
						add(cPDF)
					default:
						add(cPDI)
					}
				}
			}
			add('\n')
			for _, o := range open {
				add(o...)
			}
		}
	}
	base := int8(0)
	if rtl {
		base = 1
	}
	var lv, para []int8
	if b.st.UnicodeBidi == "plaintext" {
		// The text gives the direction of each paragraph.
		lv, para = plaintextLevels(cls, base)
		if len(para) > 0 {
			base = para[0]
		}
	} else {
		lv = bidiLevels(cls, base)
	}
	b.bidiBase = base
	paraOf := func(i int) int8 {
		if i < len(para) {
			return para[i]
		}
		return base
	}
	out := make([]item, 0, len(items))
	for i := range items {
		it := items[i]
		s := start[i]
		it.para = paraOf(s)
		switch it.kind {
		case itText:
			if it.combined {
				it.level = lv[s]
				out = append(out, it)
				continue
			}
			// Split where the level changes.
			text := it.text
			p, from := s, 0
			for j, r := range text {
				if j > 0 && lv[p] != lv[p-1] {
					part := it
					part.text, part.level = text[from:j], lv[p-1]
					part.w = l.textWidth(it.st, it.font, part.text)
					part.breakAfter = false
					out = append(out, part)
					from = j
				}
				_ = r
				p++
			}
			last := it
			last.text = text[from:]
			if from > 0 {
				last.w = l.textWidth(it.st, it.font, last.text)
			}
			if p > s {
				last.level = lv[p-1]
			} else {
				last.level = it.para
			}
			out = append(out, last)
			continue
		case itSpace, itAtomic, itBreak, itAbs:
			if it.autospace && s > 0 && s < len(lv) {
				// The spacing is put in after reordering, between the
				// characters it was between: it is at the boundary of
				// their runs, with the lower level of the two.
				it.level = min(lv[s-1], lv[s])
			} else if s < len(lv) {
				it.level = lv[s]
			} else {
				it.level = it.para
			}
		case itOpen, itClose:
			// The level of the isolate initiator or PDI, outside the
			// isolate, which parts the runs on either side of it.
			it.level = it.para
			if isolating(it.box.st) && s < len(lv) {
				if it.kind == itOpen {
					it.level = lv[s]
				} else {
					it.level = lv[s+len(closer(it.box.st))-1]
				}
			}
		default:
			it.level = it.para
		}
		out = append(out, it)
	}
	// The formatting characters have done their work: they are not drawn.
	for i := range out {
		it := &out[i]
		if it.kind == itText && !it.combined && strings.IndexFunc(it.text, isBidiFormat) >= 0 {
			it.text = strings.Map(func(r rune) rune {
				if isBidiFormat(r) {
					return -1
				}
				return r
			}, it.text)
			it.w = l.textWidth(it.st, it.font, it.text)
		}
	}
	kept := out[:0]
	for _, it := range out {
		if it.kind == itText && it.text == "" {
			if it.breakAfter && len(kept) > 0 {
				kept[len(kept)-1].breakAfter = true
			}
			continue
		}
		kept = append(kept, it)
	}
	return kept, true
}

// isBidiFormat reports whether r is a directional formatting character or
// a directional mark, which take no room.
func isBidiFormat(r rune) bool {
	return r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 || r == 0x200e || r == 0x200f || r == 0x61c
}

// spacedRunes counts the characters of s that letter-spacing spaces: the
// default ignorable ones, such as the joiners and the bidi formatting
// characters, take no room and get no spacing either, nor do the letters
// of the cursive scripts.
func spacedRunes(s string) int {
	n := 0
	prev := rune(-1)
	for _, r := range s {
		if Spaced(r) && !Conjoined(prev, r) {
			n++
		}
		prev = r
	}
	return n
}

// Conjoined tells whether the letter r after prev is in the cluster of
// prev: after the virama of an Indic script that links consonants into
// conjuncts (UAX 29 GB9c), and after which a yaphala joins a vowel.
func Conjoined(prev, r rune) bool {
	switch prev {
	case 0x094d, 0x09cd, 0x0acd, 0x0b4d, 0x0c4d, 0x0d4d:
		return unicode.IsLetter(r)
	}
	return false
}

// Spaced tells whether letter-spacing spaces r, as spacedRunes counts it:
// combining marks are spaced with the character they combine with.
func Spaced(r rune) bool {
	return !isBidiFormat(r) && !Cursive(r) && !isMark(r) && !(r >= 0x200b && r <= 0x200d || r >= 0x2060 && r <= 0x2064 || r == 0xfeff || r == 0x034f || r == 0x180e)
}

func isMark(r rune) bool {
	return r >= 0x300 && unicode.In(r, unicode.Mn, unicode.Mc, unicode.Me)
}

// SpacedAt tells whether letter-spacing goes after rs[i], for the
// painters, which add it character by character: after the last
// character of a cluster whose first character is spaced. In reversed
// text, as VisualText makes it, the marks come before that character.
func SpacedAt(rs []rune, i int, spaced func(rune) bool, reversed bool) bool {
	if reversed {
		return !isMark(rs[i]) && spaced(rs[i])
	}
	if i+1 < len(rs) && (isMark(rs[i+1]) || Conjoined(rs[i], rs[i+1])) {
		return false
	}
	for j := i; j >= 0; j-- {
		if !isMark(rs[j]) {
			return spaced(rs[j])
		}
	}
	return false
}

func (l *layouter) textWidth(st *Style, f Font, s string) float64 {
	s = dropBidiFormats(s)
	return f.Width(s) + textSpacing(st, s)
}

// dropBidiFormats leaves out the bidi formatting characters of s.
func dropBidiFormats(s string) string {
	if isASCII(s) || strings.IndexFunc(s, isBidiFormat) < 0 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if isBidiFormat(r) {
			return -1
		}
		return r
	}, s)
}

// textSpacing is the room that letter-spacing and word-spacing add to s.
func textSpacing(st *Style, s string) float64 {
	w := 0.0
	if st.LetterSpacing != 0 {
		w += st.LetterSpacing * float64(spacedRunes(s))
	}
	if st.WordSpacing != 0 {
		// A no-break space separates words too.
		w += st.WordSpacing * float64(strings.Count(s, "\u00a0"))
	}
	return w
}

// lineEntry is an item of a line in the order it is drawn.
type lineEntry struct {
	it       *item
	trailing bool
}

// visualOrder puts the items of a line in visual order (rules L1 and L2)
// and nests the inline boxes again around them: a box whose content is not
// together any more is split in pieces. stack holds the boxes open at the
// start of the line. The left edge of a box (its open item's width) goes
// to its leftmost piece when the line has that edge, the right edge to the
// rightmost.
func visualOrder(ents []lineEntry, stack []*Box, base int8) []lineEntry {
	type leaf struct {
		e     lineEntry
		chain []*Box
		level int8
		iso   bool // the edge of an isolate, with nothing to show
	}
	chain := append([]*Box{}, stack...)
	var leaves []leaf
	openIn := map[*Box]*item{}
	closeIn := map[*Box]*item{}
	lastLevel := base
	for i, e := range ents {
		if (e.it.kind == itOpen || e.it.kind == itClose) && !e.it.synthetic && isolating(e.it.box.st) {
			// An isolate initiator or PDI: a neutral between the runs.
			c := chain
			if e.it.kind == itClose && len(c) > 0 {
				c = c[:len(c)-1]
			}
			leaves = append(leaves, leaf{chain: append([]*Box{}, c...), level: e.it.level, iso: true})
		}
		switch e.it.kind {
		case itOpen:
			chain = append(chain, e.it.box)
			if !e.it.synthetic {
				openIn[e.it.box] = e.it
			}
			// An empty box still shows its edges.
			if i+1 < len(ents) && ents[i+1].it.kind == itClose && ents[i+1].it.box == e.it.box {
				leaves = append(leaves, leaf{chain: append([]*Box{}, chain...), level: lastLevel})
			}
		case itClose:
			if len(chain) > 0 && !e.it.synthetic {
				closeIn[chain[len(chain)-1]] = e.it
			}
			if len(chain) > 0 {
				chain = chain[:len(chain)-1]
			}
		case itAbs:
			leaves = append(leaves, leaf{e: e, chain: append([]*Box{}, chain...), level: e.it.level})
		default:
			lev := e.it.level
			leaves = append(leaves, leaf{e: e, chain: append([]*Box{}, chain...), level: lev})
			lastLevel = lev
		}
	}
	// L1: white space at the end of the line goes to the paragraph level.
	for i := len(leaves) - 1; i >= 0; i-- {
		lf := &leaves[i]
		if lf.e.it == nil {
			if lf.iso {
				lf.level = base
			}
			continue
		}
		if lf.e.trailing || lf.e.it.kind == itSpace || lf.e.it.kind == itBreak || lf.e.it.kind == itAbs {
			lf.level = base
			continue
		}
		break
	}
	// L2: reverse the runs at each level from the highest down to the
	// lowest odd one.
	var hi, lowOdd int8 = 0, 127
	for _, lf := range leaves {
		hi = max(hi, lf.level)
		if lf.level%2 == 1 {
			lowOdd = min(lowOdd, lf.level)
		}
	}
	for lev := hi; lev >= lowOdd && lev > 0; lev-- {
		for i := 0; i < len(leaves); {
			if leaves[i].level < lev {
				i++
				continue
			}
			j := i
			for j < len(leaves) && leaves[j].level >= lev {
				j++
			}
			for a, z := i, j-1; a < z; a, z = a+1, z-1 {
				leaves[a], leaves[z] = leaves[z], leaves[a]
			}
			i = j
		}
	}
	// Nest the boxes again.
	type piece struct{ open, close int }
	var out []lineEntry
	var cur []*Box
	pieces := map[*Box][]piece{}
	openAt := map[*Box]int{}
	closeTo := func(n int) {
		for len(cur) > n {
			bx := cur[len(cur)-1]
			out = append(out, lineEntry{it: &item{kind: itClose, box: bx, st: bx.st, synthetic: true}})
			pieces[bx] = append(pieces[bx], piece{openAt[bx], len(out) - 1})
			cur = cur[:len(cur)-1]
		}
	}
	for _, lf := range leaves {
		p := 0
		for p < len(cur) && p < len(lf.chain) && cur[p] == lf.chain[p] {
			p++
		}
		closeTo(p)
		for _, bx := range lf.chain[p:] {
			out = append(out, lineEntry{it: &item{kind: itOpen, box: bx, st: bx.st, synthetic: true}})
			openAt[bx] = len(out) - 1
			cur = append(cur, bx)
		}
		if lf.e.it != nil {
			out = append(out, lf.e)
		}
	}
	closeTo(0)
	for bx, ps := range pieces {
		rtl := bx.st.Direction == "rtl"
		leftHere, rightHere := openIn[bx] != nil, closeIn[bx] != nil
		if rtl {
			leftHere, rightHere = rightHere, leftHere
		}
		// A piece with only the white space at the end of the line, which
		// L1 moves to its side, gets no edge while another piece shows.
		shown := func(p piece) bool {
			for _, e := range out[p.open+1 : p.close] {
				if !e.trailing && e.it.kind != itOpen && e.it.kind != itClose {
					return true
				}
			}
			return false
		}
		lp, rp := ps[0], ps[len(ps)-1]
		if i := slices.IndexFunc(ps, shown); i >= 0 {
			lp = ps[i]
			for j := len(ps) - 1; j >= i; j-- {
				if shown(ps[j]) {
					rp = ps[j]
					break
				}
			}
		}
		if leftHere {
			o := lp.open
			out[o].it = &item{kind: itOpen, box: bx, st: bx.st, font: out[o].it.font, w: bx.m[3] + bx.b[3] + bx.p[3]}
		}
		if rightHere {
			c := rp.close
			out[c].it = &item{kind: itClose, box: bx, st: bx.st, w: bx.m[1] + bx.b[1] + bx.p[1]}
		}
	}
	return out
}

var mirrored = map[rune]rune{
	'(': ')', ')': '(', '[': ']', ']': '[', '{': '}', '}': '{', '<': '>', '>': '<',
	'«': '»', '»': '«', '‹': '›', '›': '‹', '⁅': '⁆', '⁆': '⁅',
}

// VisualText returns right-to-left text in the order it is shown: reversed,
// with brackets mirrored.
func VisualText(s string) string {
	rs := []rune(s)
	for i, j := 0, len(rs)-1; i < j; i, j = i+1, j-1 {
		rs[i], rs[j] = rs[j], rs[i]
	}
	for i, r := range rs {
		if m, ok := mirrored[r]; ok {
			rs[i] = m
		}
	}
	return string(rs)
}

// OverrideText returns the text of a run between the characters that
// override its direction, for a platform that orders text by the bidi
// classes of its characters, and whether it needs them: a left-to-right run
// with right-to-left letters, or the other way round, as bidi overrides
// make.
func OverrideText(s string, rtl bool) (string, bool) {
	for _, r := range s {
		if r < 0x590 && !rtl {
			continue
		}
		switch bidiClass(r) {
		case bidi.R, bidi.AL, bidi.AN:
			if !rtl {
				return "\u202d" + s + "\u202c", true
			}
		case bidi.L, bidi.EN:
			if rtl {
				return "\u202e" + s + "\u202c", true
			}
		}
	}
	return s, false
}

// textRun is a piece of a line of text at one embedding level.
type textRun struct {
	text string // in logical order
	rtl  bool
}

// visualRuns returns the runs of a line of text in an isolate of the given
// direction from left to right: the text is resolved as a paragraph on its
// own, with rules L1 and L2.
func visualRuns(s string, rtl bool) []textRun {
	if !rtl && !needsBidi(s) {
		return []textRun{{text: s}}
	}
	base := int8(0)
	if rtl {
		base = 1
	}
	rs := []rune(s)
	cls := make([]bidi.Class, len(rs))
	for i, r := range rs {
		cls[i] = bidiClass(r)
	}
	lv := bidiLevels(cls, base)
	// L1: white space at the end goes to the paragraph level.
	for i := len(rs) - 1; i >= 0; i-- {
		if cls[i] != bidi.WS && !isBidiFormat(rs[i]) {
			break
		}
		lv[i] = base
	}
	type run struct {
		from, to int
		level    int8
	}
	var runs []run
	for i := range rs {
		if i == 0 || lv[i] != lv[i-1] {
			runs = append(runs, run{i, i + 1, lv[i]})
		} else {
			runs[len(runs)-1].to = i + 1
		}
	}
	// L2: reverse the runs at each level from the highest down to the
	// lowest odd one.
	var hi, lowOdd int8 = 0, 127
	for _, r := range runs {
		hi = max(hi, r.level)
		if r.level%2 == 1 {
			lowOdd = min(lowOdd, r.level)
		}
	}
	for lev := hi; lev >= lowOdd && lev > 0; lev-- {
		for i := 0; i < len(runs); {
			if runs[i].level < lev {
				i++
				continue
			}
			j := i
			for j < len(runs) && runs[j].level >= lev {
				j++
			}
			for a, z := i, j-1; a < z; a, z = a+1, z-1 {
				runs[a], runs[z] = runs[z], runs[a]
			}
			i = j
		}
	}
	out := make([]textRun, 0, len(runs))
	for _, r := range runs {
		t := strings.Map(func(r rune) rune {
			if isBidiFormat(r) {
				return -1
			}
			return r
		}, string(rs[r.from:r.to]))
		if t != "" {
			out = append(out, textRun{text: t, rtl: r.level%2 == 1})
		}
	}
	return out
}

// isASCII tells whether s has only ASCII characters.
func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
