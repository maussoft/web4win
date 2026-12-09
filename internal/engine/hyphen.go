package engine

import (
	_ "embed"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// The TeX hyphenation patterns of American English and Dutch, by
// Liang's algorithm, for hyphens: auto in text of those languages.
//
//go:embed hyph-en-us.txt
var hyphEnUS string

//go:embed hyph-nl.txt
var hyphNL string

type hyphenator struct {
	patterns    map[string][]uint8 // the letters of a pattern and its values between them
	exceptions  map[string][]int   // words and where they break
	maxLen      int
	left, right int // the fewest letters before and after a hyphen
	dutch       bool
}

// The hyphenators of the languages, made when first needed, with the
// fewest letters before and after a hyphen that TeX has for them.
var (
	enHyph = sync.OnceValue(func() *hyphenator { return parseHyphenator(hyphEnUS, 2, 3) })
	nlHyph = sync.OnceValue(func() *hyphenator {
		h := parseHyphenator(hyphNL, 2, 2)
		h.dutch = true
		return h
	})
)

// hyphenatorFor returns the hyphenator of the language lang, or nil.
func hyphenatorFor(lang string) *hyphenator {
	lang = strings.ToLower(lang)
	switch {
	case lang == "en" || strings.HasPrefix(lang, "en-"):
		return enHyph()
	case lang == "nl" || strings.HasPrefix(lang, "nl-"):
		return nlHyph()
	}
	return nil
}

func parseHyphenator(src string, left, right int) *hyphenator {
	h := &hyphenator{patterns: map[string][]uint8{}, exceptions: map[string][]int{}, left: left, right: right}
	exceptions := false
	for _, ln := range strings.Split(src, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "%" {
			exceptions = true
			continue
		}
		if ln == "" || ln[0] == '%' {
			continue
		}
		if exceptions {
			var at []int
			n := 0
			for _, r := range ln {
				if r == '-' {
					at = append(at, n)
				} else {
					n++
				}
			}
			h.exceptions[strings.ReplaceAll(ln, "-", "")] = at
			continue
		}
		var letters []rune
		vals := []uint8{0}
		for _, r := range ln {
			if r >= '0' && r <= '9' {
				vals[len(vals)-1] = uint8(r - '0')
			} else {
				letters = append(letters, r)
				vals = append(vals, 0)
			}
		}
		h.patterns[string(letters)] = vals
		h.maxLen = max(h.maxLen, len(letters))
	}
	return h
}

// dutchDiminutive tells whether a Dutch word that goes on with -tje after
// before has doubled its last vowel for it, as cafeetje, which the
// spelling undoes at a hyphen there (café-tje): a vowel after another
// syllable (oma, omaatje), not a long vowel of the word (zee, zeetje).
func dutchDiminutive(before, after string) bool {
	low := strings.ToLower(before)
	if !strings.HasPrefix(strings.ToLower(after), "tj") || len(low) < 3 || len(low) != len(before) {
		return false
	}
	v := low[len(low)-1]
	return strings.IndexByte("aeou", v) >= 0 && low[len(low)-2] == v && strings.ContainsAny(low[:len(low)-2], "aeiouy")
}

// pinyinApostrophe tells whether the text of it has an apostrophe at i
// that separates the syllables of Pinyin, with hyphens: auto.
func pinyinApostrophe(it *item, i int) bool {
	r, n := utf8.DecodeRuneInString(it.text[i:])
	if r != 0x2019 && r != '\'' || it.st.Hyphens != "auto" || it.st.NoWrap || !strings.HasPrefix(langOf(it.st), "zh-latn") {
		return false
	}
	b, _ := utf8.DecodeRuneInString(it.text[i+n:])
	return unicode.IsLetter(b)
}

// points returns where the word, all letters, may be hyphenated: the
// numbers of letters before each hyphen. limits are those of
// hyphenate-limit-chars: the fewest letters of the word, and before and
// after a hyphen, 0 for the defaults.
func (h *hyphenator) points(word string, limits [3]int) []int {
	lw := []rune(strings.ToLower(word))
	n := len(lw)
	left, right := h.left, h.right
	if limits[1] > 0 {
		left = limits[1]
	}
	if limits[2] > 0 {
		right = limits[2]
	}
	least := h.left + h.right
	if limits[0] > 0 {
		least = limits[0]
	}
	if n < max(least, left+right) {
		return nil
	}
	if at, ok := h.exceptions[string(lw)]; ok {
		return slices.DeleteFunc(slices.Clone(at), func(k int) bool { return k < left || k > n-right })
	}
	w := append(append([]rune{'.'}, lw...), '.')
	vals := make([]uint8, len(w)+1)
	for i := range w {
		for j := i + 1; j <= len(w) && j-i <= h.maxLen; j++ {
			if p, ok := h.patterns[string(w[i:j])]; ok {
				for k, v := range p {
					vals[i+k] = max(vals[i+k], v)
				}
			}
		}
	}
	var at []int
	// vals[k+1] is between letters k-1 and k of the word.
	for k := max(left, 1); k <= n-right; k++ {
		if vals[k+1]%2 == 1 || h.dutch && dutchDiminutive(string(lw[:k]), string(lw[k:])) {
			at = append(at, k)
		}
	}
	return at
}

// hyphenate splits the words of the items where hyphens: auto lets lines
// break, with a hyphen, as after a soft hyphen. A word may run across
// inline boxes; a word with a soft hyphen in it is not hyphenated.
func (l *layouter) hyphenate(items []item) []item {
	if !slices.ContainsFunc(items, func(it item) bool { return it.kind == itText && it.st.Hyphens == "auto" }) {
		return items
	}
	type letter struct{ item, at int }
	var word []letter
	var text []rune
	soft := false
	type split struct{ item, at int }
	var splits []split
	flush := func() {
		if !soft && len(word) > 1 {
			h := hyphenatorFor(items[word[0].item].st.fx.lang)
			var at []int
			if h != nil {
				at = h.points(string(text), items[word[0].item].st.HyphChars)
			}
			for _, k := range at {
				a, b := word[k-1], word[k]
				if st := items[a.item].st; st.Hyphens != "auto" || st.NoWrap || st.LineBreak == "anywhere" || hyphenatorFor(st.fx.lang) != h {
					continue
				}
				if b.item != a.item {
					items[a.item].shy = true
				} else {
					splits = append(splits, split{b.item, b.at})
				}
			}
		}
		word, text, soft = word[:0], text[:0], false
	}
	for n := range items {
		it := &items[n]
		switch it.kind {
		case itOpen, itClose, itAbs, itFloat:
			continue
		case itText:
			for i, r := range it.text {
				if unicode.IsLetter(r) || unicode.Is(unicode.Mn, r) && len(word) > 0 {
					word = append(word, letter{n, i})
					text = append(text, r)
				} else if !isBidiFormat(r) {
					if len(word) > 0 && pinyinApostrophe(it, i) {
						// The syllables of Pinyin may be hyphenated
						// where an apostrophe separates them.
						if a := word[len(word)-1]; a.item == n {
							splits = append(splits, split{n, i})
						} else {
							items[a.item].shy = true
						}
					}
					flush()
				}
			}
			if it.shy {
				soft = true
			}
			continue
		}
		flush()
	}
	flush()
	if len(splits) == 0 {
		return items
	}
	for i := len(splits) - 1; i >= 0; i-- {
		sp := splits[i]
		head := items[sp.item]
		tail := head
		head.text, tail.text = head.text[:sp.at], head.text[sp.at:]
		head.shy, head.breakAfter = true, false
		head.w, tail.w = l.textWidth(head.st, head.font, head.text), l.textWidth(tail.st, tail.font, tail.text)
		items[sp.item] = tail
		items = slices.Insert(items, sp.item, head)
	}
	return items
}
