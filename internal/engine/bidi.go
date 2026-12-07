package engine

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/bidi"
)

// Bidirectional text: the levels of the Unicode Bidirectional Algorithm
// (UAX #9) for the content of a block, with the embeddings and overrides
// of direction and unicode-bidi, and the visual order of each line.
// Isolates are treated as embeddings and brackets are not paired.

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

func paragraphLevels(cls []bidi.Class, base int8) []int8 {
	n := len(cls)
	lv := make([]int8, n)
	t := make([]bidi.Class, n)
	removed := make([]bool, n)
	// X1-X8: explicit levels.
	type entry struct {
		level    int8
		override bidi.Class // L, R, or ON for none
	}
	stack := []entry{{base, bidi.ON}}
	for i, c := range cls {
		top := stack[len(stack)-1]
		switch c {
		case bidi.RLE, bidi.LRE, bidi.RLO, bidi.LRO, bidi.RLI, bidi.LRI, bidi.FSI:
			lv[i], removed[i] = top.level, true
			var nl int8
			if c == bidi.RLE || c == bidi.RLO || c == bidi.RLI {
				nl = (top.level + 1) | 1
			} else {
				nl = (top.level + 2) &^ 1
			}
			ov := bidi.ON
			switch c {
			case bidi.RLO:
				ov = bidi.R
			case bidi.LRO:
				ov = bidi.L
			}
			if nl <= 125 && len(stack) < 126 {
				stack = append(stack, entry{nl, ov})
			} else {
				stack = append(stack, top) // overflow: keep the nesting
			}
		case bidi.PDF, bidi.PDI:
			lv[i], removed[i] = top.level, true
			if len(stack) > 1 {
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
	// X10: level runs of the characters that are left.
	var idx []int
	for i := range n {
		if !removed[i] {
			idx = append(idx, i)
		}
	}
	dirOf := func(l int8) bidi.Class {
		if l%2 == 1 {
			return bidi.R
		}
		return bidi.L
	}
	for s := 0; s < len(idx); {
		e := s
		for e < len(idx) && lv[idx[e]] == lv[idx[s]] {
			e++
		}
		run := idx[s:e]
		level := lv[run[0]]
		prev, next := base, base
		if s > 0 {
			prev = lv[idx[s-1]]
		}
		if e < len(idx) {
			next = lv[idx[e]]
		}
		resolveRun(t, run, dirOf(max(level, prev)), dirOf(max(level, next)), dirOf(level))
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
	return lv
}

// resolveRun applies the weak and neutral rules (W1-W7, N1-N2) to the
// types of a level run.
func resolveRun(t []bidi.Class, run []int, sos, eos, emb bidi.Class) {
	// W1: a non-spacing mark takes the type of the character before.
	prev := sos
	for _, i := range run {
		if t[i] == bidi.NSM {
			t[i] = prev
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
		return c == bidi.B || c == bidi.S || c == bidi.WS || c == bidi.ON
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
		// the other way round too.
		if it.kind == itOpen && (it.box.st.UnicodeBidi != "" && it.box.st.UnicodeBidi != "normal" || it.box.st.Direction != b.st.Direction) || it.kind == itText && needsBidi(it.text) {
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
		case "isolate", "plaintext":
			if r {
				return []rune{cRLI}
			}
			return []rune{cLRI}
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
	if override {
		// The block's own override covers all of its content.
		if rtl {
			add(cRLO)
		} else {
			add(cLRO)
		}
	}
	for i := range items {
		it := &items[i]
		start[i] = len(cls)
		switch it.kind {
		case itText:
			for _, r := range it.text {
				add(r)
			}
		case itSpace:
			if it.text == "" {
				add('​')
			} else {
				for _, r := range it.text {
					add(r)
				}
			}
		case itOpen:
			add(opener(it.box.st)...)
		case itClose:
			add(closer(it.box.st)...)
		case itAtomic:
			add(cObj)
		case itBreak:
			add('\n')
		}
	}
	base := int8(0)
	if rtl {
		base = 1
	}
	lv := bidiLevels(cls, base)
	b.bidiBase = base
	out := make([]item, 0, len(items))
	for i := range items {
		it := items[i]
		s := start[i]
		switch it.kind {
		case itText:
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
				last.level = base
			}
			out = append(out, last)
			continue
		case itSpace, itAtomic, itBreak:
			if s < len(lv) {
				it.level = lv[s]
			} else {
				it.level = base
			}
		default:
			it.level = base
		}
		out = append(out, it)
	}
	// The formatting characters have done their work: they are not drawn.
	for i := range out {
		it := &out[i]
		if it.kind == itText && strings.IndexFunc(it.text, isBidiFormat) >= 0 {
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

func (l *layouter) textWidth(st *Style, f Font, s string) float64 {
	if strings.IndexFunc(s, isBidiFormat) >= 0 {
		s = strings.Map(func(r rune) rune {
			if isBidiFormat(r) {
				return -1
			}
			return r
		}, s)
	}
	w := f.Width(s)
	if st.LetterSpacing != 0 {
		w += st.LetterSpacing * float64(utf8.RuneCountInString(s))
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
	}
	chain := append([]*Box{}, stack...)
	var leaves []leaf
	openIn := map[*Box]*item{}
	closeIn := map[*Box]*item{}
	lastLevel := base
	for i, e := range ents {
		switch e.it.kind {
		case itOpen:
			chain = append(chain, e.it.box)
			openIn[e.it.box] = e.it
			// An empty box still shows its edges.
			if i+1 < len(ents) && ents[i+1].it.kind == itClose && ents[i+1].it.box == e.it.box {
				leaves = append(leaves, leaf{chain: append([]*Box{}, chain...), level: lastLevel})
			}
		case itClose:
			if len(chain) > 0 {
				closeIn[chain[len(chain)-1]] = e.it
				chain = chain[:len(chain)-1]
			}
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
			continue
		}
		if lf.e.trailing || lf.e.it.kind == itSpace || lf.e.it.kind == itBreak {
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
		if leftHere {
			o := ps[0].open
			out[o].it = &item{kind: itOpen, box: bx, st: bx.st, font: out[o].it.font, w: bx.m[3] + bx.b[3] + bx.p[3]}
		}
		if rightHere {
			c := ps[len(ps)-1].close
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
