package engine

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Phrases of Japanese text, for word-break: auto-phrase and the
// auto-phrase of word-space-transform (css-text-4 appendix H). There is no
// dictionary: a phrase, a bunsetsu, is mostly a word in kanji or katakana
// with its particles and endings in hiragana, so that a new one starts
// where hiragana ends. A boundary that is missed leaves a longer phrase,
// which still breaks as without auto-phrase when it does not fit.

// phraseLang tells whether phrases are found in text of style st.
func phraseLang(st *Style) bool {
	l := langOf(st)
	return l == "ja" || strings.HasPrefix(l, "ja-")
}

func hiragana(r rune) bool { return r >= 0x3041 && r <= 0x309f }

// phraseStem tells whether r is the hiragana that ends the stem of many
// verbs in a compound: 食べ物, 取り引き, 話し合い.
func phraseStem(r rune) bool {
	return strings.ContainsRune("きぎしじちみりびべめけげせえれね", r)
}

// phraseStart tells whether a phrase starts at rs[i], i > 0.
func phraseStart(rs []rune, i int) bool {
	p, r := rs[i-1], rs[i]
	word := func(r rune) bool { return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Katakana, r) }
	if glue(p) || glue(r) || p == 0xa0 || r == 0xa0 || clusterExtend(r) {
		return false
	}
	switch {
	case strings.ContainsRune("、。，．！？!?", p):
		return !noBreakBefore(r, &Style{}) && punctClass(r) != punctClose
	case punctClass(p) == punctOpen || punctClass(r) == punctClose:
		return false
	case punctClass(r) == punctOpen:
		return true
	case punctClass(p) == punctClose:
		return word(r)
	case !hiragana(p):
		return false
	case p == 'を':
		return r != 'も' && r != 'ば' && !noBreakBefore(r, &Style{}) // always the end of one
	case (r == 'お' || r == 'ご') && i+1 < len(rs):
		return unicode.Is(unicode.Han, rs[i+1]) // the honorific prefix: 〜にお願い
	case !word(r) && !(r < 0x250 && (unicode.IsLetter(r) || unicode.IsDigit(r))):
		return false
	case i < 2:
		return true
	case (p == 'お' || p == 'ご') && unicode.Is(unicode.Han, r):
		return false
	}
	return !(unicode.Is(unicode.Han, rs[i-2]) && phraseStem(p) && unicode.Is(unicode.Han, r))
}

// phrases keeps the phrases of the text together where auto-phrase asks
// it: the breaks in them are only taken when a phrase does not fit on a
// line, and word-space-transform gets a zero width space between them.
func (l *layouter) phrases(items []item) []item {
	asks := func(it *item) bool {
		return it.kind == itText && it.text != "" && (it.st.WordBreak == "auto-phrase" || it.st.phraseSpaces) && phraseLang(it.st)
	}
	if !slices.ContainsFunc(items, func(it item) bool { return asks(&it) }) {
		return items
	}
	// The text that nothing but inline box boundaries and out-of-flow
	// boxes separates, and the item each character is of.
	type place struct{ at, off int }
	var rs []rune
	var pl []place
	starts := map[place]bool{}
	end := func() {
		for i := 1; i < len(rs); i++ {
			if phraseStart(rs, i) {
				starts[pl[i]] = true
			}
		}
		rs, pl = rs[:0], pl[:0]
	}
	for i := range items {
		switch it := &items[i]; it.kind {
		case itOpen, itClose, itAbs, itFloat:
		case itText:
			if it.text == "​" {
				end()
				continue
			}
			for off, r := range it.text {
				rs, pl = append(rs, r), append(pl, place{i, off})
			}
		default:
			end()
		}
	}
	end()
	out := make([]item, 0, len(items))
	prev := -1 // the last text in out, when only box boundaries follow it
	// boundary is called before the text that starts at p goes in out.
	boundary := func(p place) {
		if prev < 0 {
			return
		}
		b := &out[prev]
		start := starts[p]
		if !start && b.breakAfter && asks(b) && b.st.WordBreak == "auto-phrase" {
			b.breakAfter, b.keepBreak, b.phrase = false, true, true
		}
		if !start {
			return
		}
		// The separator goes in the outermost element at the boundary.
		at, st := prev+1, b.st
		for n := prev + 1; n < len(out); n++ {
			if k := &out[n]; k.kind == itClose && k.box.parent != nil {
				at, st = n+1, k.box.parent.st
			} else if k.kind == itOpen && at == prev+1 && k.box.parent != nil {
				st = k.box.parent.st
				break
			}
		}
		if st.phraseSpaces && phraseLang(st) {
			b.breakAfter, b.keepBreak = false, false
			out = slices.Insert(out, at, item{kind: itText, text: "​", st: st, font: l.font(st), breakAfter: !st.NoWrap})
		}
	}
	for i, it := range items {
		if it.kind != itText || it.text == "" {
			out = append(out, it)
			if it.kind != itOpen && it.kind != itClose && it.kind != itAbs && it.kind != itFloat {
				prev = -1
			}
			continue
		}
		boundary(place{i, 0})
		// Its text is cut where a separator goes inside it.
		from := 0
		if it.st.phraseSpaces {
			for off := range it.text {
				if off == 0 || !starts[place{i, off}] {
					continue
				}
				part := it
				part.text = it.text[from:off]
				part.w = l.textWidth(it.st, it.font, part.text)
				part.breakAfter, part.keepBreak, part.shy = false, false, false
				out = append(out, part)
				prev = len(out) - 1
				boundary(place{i, off})
				from = off
			}
		}
		if from > 0 {
			it.text = it.text[from:]
			it.w = l.textWidth(it.st, it.font, it.text)
		}
		out = append(out, it)
		prev = len(out) - 1
		if r, _ := utf8.DecodeLastRuneInString(it.text); r == 0x200b {
			prev = -1
		}
	}
	return out
}
