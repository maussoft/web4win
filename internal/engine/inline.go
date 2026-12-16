package engine

import (
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/width"
	"image"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html/atom"

	"github.com/maussoft/web4win/internal/css"
)

type itemKind int

const (
	itText itemKind = iota
	itSpace
	itOpen
	itClose
	itAtomic
	itBreak
	itFloat
	itAbs
)

// item is a piece of inline content: a word, a space, the start or end of
// an inline box, an atomic box, a forced break or an out-of-flow box.
type item struct {
	kind        itemKind
	text        string
	st          *Style
	font        Font
	w           float64
	minW        float64 // atomic boxes when measuring
	box         *Box
	breakAfter  bool // a line may break after this item
	collapsible bool
	level       int8       // the bidi embedding level
	para        int8       // the level of the bidi paragraph the item is in
	synthetic   bool       // an open or close made for a piece of a box split by bidi reordering
	tab         bool       // a preserved tab: its width depends on where it is in the line
	hang        int8       // white space that hangs at the end of a line: hangAlways or hangCond
	keepBreak   bool       // word-break: keep-all forbids a break after this item, unless the line has no other
	phrase      bool       // the keepBreak is of word-break: auto-phrase
	avoid       int8       // the boxes with wrap-inside: avoid that the keepBreak is in: the fewest break first
	shy         bool       // a soft hyphen follows: the line may break after it with a hyphen
	shySt       *Style     // the style of the soft hyphen, when it is in an inline box of its own
	shyBox      *Box       // that box
	ctx         Context    // the text around it, which its shaping depends on; see shapeContext
	autospace   bool       // the spacing of text-autospace, a collapsible space without text
	ov          [2]float64 // how far a ruby column overhangs on the left and the right, see overhang.go
	combined    bool       // the text of text-combine-upright, which counts as one character
	punct       *punct     // the text is punctuation that text-spacing-trim can make half-width
	seg         bool       // a segment break is in the collapsible white space that this is or ends with
	src         *Box       // the text box a piece of text or white space is from
}

// How white space at the end of a line hangs: always, or only the part of
// it that does not fit.
const (
	hangAlways = 1 + iota
	hangCond
	hangOther // an other space separator of collapsible white space: hangs, and does not count for intrinsic sizes
)

type fragKind int

const (
	fText fragKind = iota
	fDeco
	fAtomic
)

// frag is a piece of a line: a run of text, the background and borders of
// an inline box on this line, or an atomic box.
type frag struct {
	kind        fragKind
	x, y, w, h  float64 // y is the baseline for text
	text        string
	st          *Style
	font        Font
	box         *Box
	first, last bool // a deco frag has the left / right edge of its box
	seq         int
	rtl         bool     // the text is a right-to-left run, in logical order
	ellipsis    bool     // the ellipsis of text-overflow or block-ellipsis
	skipL       bool     // its decorations skip the spacers at its left, at an edge of the line
	skipR       bool     // and at its right
	blockEll    bool     // of block-ellipsis, which text-overflow can cut as content
	shys        []int    // where in left-to-right text soft hyphens were
	decoAt      []decoAt // where the decorations of each box in st.Decos are
	ctx         Context  // the text around it, for shaping
	emphOut     float64  // how far ruby annotations on the side of its emphasis marks reach past it, which the marks go outside
}

// decoAt is where the decorations of a box are drawn on a piece of text:
// at the baseline of the box, dy from that of the text, and with the
// metrics of the font of font: the box, or the block of the line for a
// decoration that a block passes down.
type decoAt struct {
	dy   float64
	font *Style
	l, r float64 // how far text-decoration-inset moves the left and right ends in
}

type line struct {
	y, h, baseline float64
	frags          []frag
	firstLine      *Style  // the style of ::first-line, on the first line
	firstShift     float64 // how far vertical-align moves the ::first-line box down
	x0, x1         float64 // the room of the line, beside the floats
	rtl            bool    // the bidi paragraph of the line is right-to-left
	cleared        bool    // it ends with a line break that clears floats
	clearY         float64 // where the floats it clears end, when cleared
	trimmed        uint8   // the sides text-box-trim trimmed: trimStart, trimEnd
	rubyUnder      float64 // how much taller ruby annotations under the line make it at the bottom
}

func isCJK(r rune) bool {
	return r >= 0x2E80 && r <= 0x9FFF || r >= 0xAC00 && r <= 0xD7AF || r >= 0xF900 && r <= 0xFAFF || r >= 0xFF00 && r <= 0xFFEF || r >= 0x3040 && r <= 0x30FF
}

// langTag is the language of text of style st.
func langTag(st *Style) language.Tag {
	if st.fx.lang != "" {
		if t, err := language.Parse(st.fx.lang); err == nil {
			return t
		}
	}
	return language.Und
}

// transform applies text-transform to s; midWord tells that the text
// before it ends inside a word. Synthesized small caps are capitals.
func transform(s string, st *Style, midWord bool) string {
	return transformText(s, st, midWord, true)
}

// transformText is transform, with the capitals of synthesized small caps
// when caps is set.
func transformText(s string, st *Style, midWord, caps bool) string {
	if st.TextTransform == "math-auto" {
		// A text of one character is italic, by the mapping of MathML.
		if r, n := utf8.DecodeRuneInString(s); n == len(s) && n > 0 {
			if i, ok := mathItalic(r); ok {
				return string(i)
			}
		}
		return s
	}
	var caseOp string
	var full, kana bool
	for _, f := range strings.Fields(st.TextTransform) {
		switch f {
		case "uppercase", "lowercase", "capitalize":
			caseOp = f
		case "full-width":
			full = true
		case "full-size-kana":
			kana = true
		}
	}
	tag := langTag(st)
	switch caseOp {
	case "uppercase":
		// With the full mappings (ß is SS) and those of the language.
		s = upperCase(tag, s)
	case "lowercase":
		s = cases.Lower(tag).String(s)
	case "capitalize":
		base, _ := tag.Base()
		var b strings.Builder
		prevLetter := midWord
		rs := []rune(s)
		for i := 0; i < len(rs); i++ {
			r := rs[i]
			if !prevLetter && unicode.IsLetter(r) {
				switch {
				case base.String() == "nl" && (r == 'i' || r == 'I') && i+1 < len(rs) && (rs[i+1] == 'j' || rs[i+1] == 'J'):
					// The Dutch digraph ij is capitalized as a whole.
					b.WriteString("IJ")
					i++
					prevLetter = true
					continue
				case (base.String() == "tr" || base.String() == "az") && r == 'i':
					r = 'İ'
				default:
					// The full mapping: ß is Ss, ﬂ is Fl.
					if t := []rune(cases.Title(language.Und, cases.NoLower).String(string(r))); len(t) > 1 {
						b.WriteString(string(t[:len(t)-1]))
						r = t[len(t)-1]
					} else {
						r = unicode.ToTitle(r)
					}
				}
			}
			// Punctuation such as the middle dot of cancel·lar is inside a
			// word between letters (MidLetter and MidNumLet of UAX 29).
			mid := prevLetter && strings.ContainsRune(".:··‘’․︓﹒﹕＇．：״‧", r) && i+1 < len(rs) && unicode.IsLetter(rs[i+1])
			prevLetter = unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || unicode.Is(unicode.Mn, r) || mid
			b.WriteRune(r)
		}
		s = b.String()
	}
	// Small caps are made of capitals when the font has none, unless
	// font-synthesis-small-caps turns that off.
	if caps && st.SmallCaps && caseOp == "" && st.fx.noSynth&synthSmallCaps == 0 && !st.hasFeature("smcp") {
		s = upperCase(tag, s)
	}
	if full {
		// White space is widened as it collapses, see fullWidthSpace.
		s = strings.Map(func(r rune) rune {
			if isWS(r) {
				return r
			}
			if w := width.Widen.String(string(r)); w != "" {
				r, _ = utf8.DecodeRuneInString(w)
			}
			return r
		}, s)
	}
	if kana {
		s = strings.Map(fullSizeKana, s)
	}
	return s
}

// fullSizeKana maps a small kana to its full-size form.
// fullWidthSpace is the space of text with style st: the ideographic
// space with text-transform: full-width.
func fullWidthSpace(st *Style) string {
	if strings.Contains(st.TextTransform, "full-width") {
		return "\u3000"
	}
	return " "
}

func fullSizeKana(r rune) rune {
	switch {
	case r >= 0x3041 && r <= 0x30fa:
		// Hiragana and katakana: the small ones come before the full-size
		// ones, except for these.
		switch r {
		case 0x3095:
			return 0x304b
		case 0x3096:
			return 0x3051
		case 0x30f5:
			return 0x30ab
		case 0x30f6:
			return 0x30b1
		case 0x3063, 0x30c3:
			return r + 1
		case 0x308e, 0x30ee:
			return r + 1
		}
		k := r
		if k >= 0x30a1 {
			k -= 0x60
		}
		switch k {
		case 0x3041, 0x3043, 0x3045, 0x3047, 0x3049, 0x3083, 0x3085, 0x3087:
			return r + 1
		}
		return r
	case r >= 0x31f0 && r <= 0x31ff:
		return []rune("クシストヌハヒフヘホムラリルレロ")[r-0x31f0]
	case r >= 0xff67 && r <= 0xff6f:
		return []rune("ｱｲｳｴｵﾔﾕﾖﾂ")[r-0xff67]
	case r == 0x1b132:
		return 0x3053
	case r >= 0x1b150 && r <= 0x1b152:
		return []rune("ゐゑを")[r-0x1b150]
	case r == 0x1b155:
		return 0x30b3
	case r >= 0x1b164 && r <= 0x1b167:
		return []rune("ヰヱヲン")[r-0x1b164]
	}
	return r
}

// itemizer turns the inline content of a block container into items.
type itemizer struct {
	l         *layouter
	items     []item
	lastSpace bool // the content so far ends in a collapsible space
	midWord   bool // the text so far ends inside a word
	measure   bool // for intrinsic sizes: do not lay out atomic boxes
	cbW, cbH  float64
	rtl       bool // the block is right-to-left
	// White space that white-space-trim discards at the start of the text
	// that follows: collapsible white space (trimAfter), or all of it
	// (trimInner).
	dropWS uint8
	in     *Box // the inline box the items are in
	// sized tells that the items depend on more than the text and the
	// styles: on the size of the block, or on whether they are measured.
	sized bool
}

// isWS tells whether r is a white space character for white-space-trim.
func isWS(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' }

// trimEnd removes the white space at the end of the items for
// white-space-trim, back to the item from: only collapsible spaces, or
// with all also preserved spaces and segment breaks. Inline box
// boundaries are passed.
func (z *itemizer) trimEnd(from int, all bool) {
	removed := false
	for n := len(z.items) - 1; n >= from; n-- {
		it := &z.items[n]
		switch {
		case it.kind == itOpen || it.kind == itClose:
			continue
		case it.kind == itSpace && it.text != "" && (it.collapsible || all), it.kind == itBreak && it.box == nil && all:
			z.items = slices.Delete(z.items, n, n+1)
			removed = true
			continue
		}
		break
	}
	if !removed {
		return
	}
	// The white space that follows collapses as after what is left.
	z.lastSpace = true
	for n := len(z.items) - 1; n >= 0; n-- {
		if it := z.items[n]; it.kind != itOpen && it.kind != itClose && it.kind != itAbs && it.kind != itFloat {
			z.lastSpace = it.kind == itSpace && it.collapsible || it.kind == itBreak
			break
		}
	}
}

// trimsAround tells whether discard-before and discard-after apply to
// the box k: an inline box or a block container.
func trimsAround(k *Box) bool {
	if k.kind == kInline {
		return true
	}
	switch k.st.Display {
	case "inline-block", "block", "flow-root", "inline flow-root", "list-item":
		return k.kind != kReplaced
	}
	return false
}

func (z *itemizer) width(st *Style, f Font, s string) float64 {
	return z.l.textWidth(st, f, s)
}

// markOnSpace puts the combining mark r on the space just before it, as
// one typographic character unit: shaped with the space, and with the
// word-spacing after both. A space with a mark shows: it neither collapses
// nor hangs. It reports whether there was such a space.
func (z *itemizer) markOnSpace(r rune) bool {
	if !isMark(r) || len(z.items) == 0 {
		return false
	}
	it := &z.items[len(z.items)-1]
	if it.kind != itSpace || it.text == "" || it.tab || it.autospace {
		return false
	}
	it.text += string(r)
	it.w = z.width(it.st, it.font, it.text) + it.st.WordSpacing
	it.collapsible, it.hang = false, 0
	z.lastSpace = false
	return true
}

func (z *itemizer) word(st *Style, f Font, s string, wrap bool) {
	if s == "" {
		return
	}
	if strings.TrimFunc(s, isBidiFormat) == "" {
		// Only directional formatting: it takes no room and does not stop
		// spaces from collapsing.
		z.add(item{kind: itText, text: s, st: st, font: f})
		return
	}
	// Other space separators hang at the end of a line, like preserved
	// spaces, except with break-spaces.
	var spHang int8 = hangOther
	if st.preserveSpaces() {
		switch {
		case st.WSCollapse == "break-spaces":
			spHang = 0
		case wrap:
			spHang = hangAlways
		default:
			spHang = hangCond
		}
	}
	start := 0
	prev := rune(-1)
	// The text before, in another element, may end where a line can break.
	for n := len(z.items) - 1; n >= 0; n-- {
		p := &z.items[n]
		if p.kind == itOpen || p.kind == itClose || p.kind == itAbs || p.kind == itFloat {
			continue
		}
		first, _ := utf8.DecodeRuneInString(s)
		if p.kind == itText && p.text != "" {
			r, _ := utf8.DecodeLastRuneInString(p.text)

			ok := wrap || !p.st.NoWrap
			if w, edges := z.boundaryWrap(); edges {
				ok = w
			}
			if ok && !otherSpace(r) && !otherSpace(first) && canBreak(st, r, first) {
				p.breakAfter = true
			}
		}
		if p.kind == itAtomic && glue(first) {
			// A glue character keeps an atomic inline on its line.
			p.breakAfter = false
		} else if p.kind == itAtomic && p.box.rubyCol {
			// As its base text would.
			w, ok := z.boundaryWrap()
			p.breakAfter = ok && w || !ok && p.breakAfter
			if _, l := rubyEdges(p.box); p.breakAfter && l >= 0 {
				p.breakAfter = canBreak(st, l, first)
			}
		} else if p.kind == itAtomic {
			if w, ok := z.boundaryWrap(); ok && w {
				p.breakAfter = true
			}
		}
		break
	}
	small := z.l.capsSynth(st)
	piece := func(end int, breakAfter bool) {
		if end > start && small != nil {
			z.smallCaps(s[start:end], st, f, small, breakAfter)
		} else if end > start {
			t := s[start:end]
			z.add(item{kind: itText, text: t, st: st, font: f, w: z.width(st, f, t), breakAfter: breakAfter})
		}
		start = end
	}
	for i, r := range s {
		if r == 0xad {
			// A soft hyphen: the line may break after the text before
			// it, with a hyphen, unless hyphens is none.
			if i > start {
				piece(i, false)
			}
			// The text before it may be in another element.
			for n := len(z.items) - 1; n >= 0 && wrap && st.Hyphens != "none"; n-- {
				if p := &z.items[n]; p.kind == itText && p.text != "" {
					p.shy = true
					p.shySt, p.shyBox = nil, nil
					if z.in != nil && (p.st != st || p.src != nil) && i == 0 && len(s) == utf8.RuneLen(r) {
						p.shySt, p.shyBox = st, z.in
					}
				} else if p.kind == itOpen || p.kind == itClose || p.kind == itAbs || p.kind == itFloat {
					continue
				}
				break
			}
			start = i + utf8.RuneLen(r)
			continue
		}
		if r == 0x200b {
			// The zero width space, as from <wbr>: a break opportunity,
			// also with word-break: keep-all.
			piece(i, wrap && st.LineBreak == "anywhere")
			n := utf8.RuneLen(r)
			z.add(item{kind: itText, text: s[i : i+n], st: st, font: f, breakAfter: wrap})
			start, prev = i+n, r
			continue
		}
		if otherSpace(r) {
			piece(i, wrap && st.LineBreak == "anywhere")
			n := utf8.RuneLen(r)
			z.add(item{kind: itText, text: s[i : i+n], st: st, font: f, w: z.width(st, f, s[i:i+n]), hang: spHang, breakAfter: wrap && (r != 0x2007 && r != 0x202f || st.LineBreak == "anywhere")})
			start, prev = i+n, r
			continue
		}
		if wrap && prev >= 0 && i > start {
			if canBreak(st, prev, r) {
				piece(i, true)
			} else if st.WordBreak == "keep-all" && (isCJK(prev) || isCJK(r)) {
				ks := *st
				ks.WordBreak = "normal"
				if canBreak(&ks, prev, r) {
					piece(i, false)
					z.items[len(z.items)-1].keepBreak = true
				}
			} else if st.WordBreak != "keep-all" && st.WordBreak != "manual" && saBreak(prev, r) {
				// Between the clusters of the scripts that need a
				// dictionary to find words, when nothing else breaks
				// the line.
				piece(i, false)
				z.items[len(z.items)-1].keepBreak = true
			}
		}
		prev = r
	}
	piece(len(s), false)
	z.lastSpace = false
}

// segmentBreaks removes the segment breaks of collapsible text s that
// the segment break transformation rules of CSS Text 4 remove: next to a
// zero width space, and between characters of writing systems without
// spaces between words. The others become spaces when white space
// collapses.
func (z *itemizer) segmentBreaks(s string, st *Style) string {
	rs := []rune(s)
	// The character before the text, in the content before it, past
	// inline box edges and out-of-flow boxes.
	before := rune(-1)
	for n := len(z.items) - 1; n >= 0; n-- {
		p := &z.items[n]
		if p.kind == itOpen || p.kind == itClose || p.kind == itAbs || p.kind == itFloat || p.kind == itText && p.text == "" {
			continue
		}
		if p.kind == itText {
			before, _ = utf8.DecodeLastRuneInString(p.text)
		} else if p.kind == itAtomic && p.box.rubyCol {
			before = z.breakRune(n)
		} else if p.kind == itSpace && !p.collapsible && p.text == "" {
			before = 0x200b // the item of a zero width space in collapsible text
		}
		break
	}
	ws := func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' }
	var out []rune
	for i := 0; i < len(rs); i++ {
		if rs[i] != '\n' {
			out = append(out, rs[i])
			continue
		}
		// The characters on either side, past white space and
		// characters that are ignored.
		a, b := before, rune(-1)
		for j := i - 1; j >= 0; j-- {
			if r := rs[j]; !ws(r) && !ignorable(r) {
				a = r
				break
			}
		}
		for k := i + 1; k < len(rs); k++ {
			if r := rs[k]; !ws(r) && !ignorable(r) {
				b = r
				break
			}
		}
		if a < 0 || b < 0 || !removesBreak(a, b, st) {
			out = append(out, rs[i])
			continue
		}
		// The break goes, with the white space around it.
		for len(out) > 0 && (out[len(out)-1] == ' ' || out[len(out)-1] == '\t') {
			out = out[:len(out)-1]
		}
		for i+1 < len(rs) && ws(rs[i+1]) {
			i++
		}
	}
	return string(out)
}

// ignorable tells whether r is skipped when looking for the characters
// around a segment break: default ignorable code points and soft hyphens.
func ignorable(r rune) bool {
	return r == 0xad || r >= 0xfe00 && r <= 0xfe0f || r >= 0xe0100 && r <= 0xe01ef || isBidiFormat(r) ||
		r == 0x200c || r == 0x200d || r == 0x2060 || r == 0xfeff
}

// removesBreak tells whether the segment break between the characters a
// and b goes.
func removesBreak(a, b rune, st *Style) bool {
	if a == 0x200b || b == 0x200b {
		return true
	}
	if spaceDiscarding(a) && spaceDiscarding(b) {
		return true
	}
	// Between wide characters, but currency signs keep their spaces.
	if wideKind(a) && wideKind(b) && !unicode.Is(unicode.Sc, a) && !unicode.Is(unicode.Sc, b) {
		return true
	}
	// Next to wide punctuation or an ideographic space, as in browsers.
	if widePunct(a) || widePunct(b) {
		return true
	}
	// Next to ambiguous punctuation in Chinese, Japanese and Yi.
	if chineseOrJapanese(st) || yiWritingSystem(st) {
		amb := func(r rune) bool {
			return width.LookupRune(r).Kind() == width.EastAsianAmbiguous && (unicode.IsPunct(r) || unicode.IsSymbol(r) && !unicode.Is(unicode.Sc, r))
		}
		return amb(a) && wideKind(b) || amb(b) && wideKind(a)
	}
	return false
}

// wideKind tells whether r has an East Asian Width of fullwidth, wide or
// halfwidth and is not Hangul.
// widePunct tells whether r is punctuation or a symbol other than a
// currency sign of East Asian width full, wide or half, or the
// ideographic space.
func widePunct(r rune) bool {
	return r == 0x3000 || (unicode.IsPunct(r) || unicode.IsSymbol(r) && !unicode.Is(unicode.Sc, r)) && wideKind(r)
}

func wideKind(r rune) bool {
	if unicode.Is(unicode.Hangul, r) {
		return false
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianFullwidth, width.EastAsianHalfwidth:
		return true
	case width.EastAsianWide:
		return !emoji(r)
	}
	return false
}

// emoji tells roughly whether r is an emoji, which counts as ambiguous
// for segment breaks.
func emoji(r rune) bool {
	return r >= 0x1f000 && r <= 0x1faff || r >= 0x2600 && r <= 0x27bf
}

// spaceDiscarding tells whether r is in the space-discarding character
// set of CSS Text 4.
func spaceDiscarding(r rune) bool {
	for _, g := range [][2]rune{{0x2e80, 0x2fdf}, {0x2ff0, 0x30ff}, {0x3130, 0x319f}, {0x31c0, 0x31ff},
		{0x3300, 0x4dbf}, {0x4e00, 0x9fff}, {0xa000, 0xa4cf}, {0xf900, 0xfaff}, {0xfe10, 0xfe1f},
		{0xfe30, 0xfe6f}, {0xff00, 0xffef}, {0x1b000, 0x1b16f}, {0x20000, 0x2a6df}, {0x2a700, 0x2ebef},
		{0x2f800, 0x2fa1f}, {0x30000, 0x3134f}} {
		if r >= g[0] && r <= g[1] {
			return true
		}
	}
	return false
}

// glue tells whether r keeps the characters on either side of it on one
// line, except the no-break space, which does not keep an atomic inline
// to its text.
func glue(r rune) bool {
	switch r {
	case 0x034f, 0x0f08, 0x0f0c, 0x0f12, 0x0fd9, 0x0fda, 0x180e, 0x2007, 0x2011, 0x202f, 0x2060, 0xfeff, 0x200d:
		return true
	}
	return r >= 0x035c && r <= 0x0362
}

// endsInGlue tells whether the content so far ends in a glue character.
func (z *itemizer) endsInGlue() bool {
	for n := len(z.items) - 1; n >= 0; n-- {
		switch p := z.items[n]; p.kind {
		case itOpen, itClose:
			continue
		case itText:
			r, _ := utf8.DecodeLastRuneInString(p.text)
			return glue(r)
		}
		return false
	}
	return false
}

// afterSpaceBreak tells whether the line li ends in a collapsible space
// at a break opportunity, lastBreak, right after content that does not
// hang.
func afterSpaceBreak(items []item, li []int, lastBreak int) bool {
	n := len(li) - 1
	if n < 1 || lastBreak != n || items[li[n]].kind != itSpace || !items[li[n]].collapsible {
		return false
	}
	for n--; n >= 0; n-- {
		p := &items[li[n]]
		if p.kind == itOpen || p.kind == itClose {
			continue
		}
		return p.kind == itText && p.hang == 0 || p.kind == itAtomic
	}
	return false
}

// otherSpace tells whether r is a space separator other than the space
// and the no-break space, which hangs at the end of a line.
func otherSpace(r rune) bool {
	return r == 0x1680 || r >= 0x2000 && r <= 0x200a || r == 0x202f || r == 0x205f || r == 0x3000
}

// canBreak tells whether a line may break between the characters a and b
// of a word: a simplified form of the rules of UAX #14 with the CSS
// properties that change them.
func canBreak(st *Style, a, b rune) bool {
	if st.LineBreak == "anywhere" {
		return true
	}
	if asciiWord(a) && asciiWord(b) {
		return st.WordBreak == "break-all" // most text, without the tables
	}
	if noBreakAfter(a) || noBreakBefore(b, st) || unicode.Is(unicode.Mn, b) || glue(a) || glue(b) || a == 0xa0 || b == 0xa0 {
		return false
	}
	// Nor in an emoji sequence: before a skin tone modifier or a tag.
	if b >= 0x1f3fb && b <= 0x1f3ff || b >= 0xe0020 && b <= 0xe007f {
		return false
	}
	// No break after a prefix or before a postfix next to an ideograph
	// (UAX 14 LB23a), unless line-break is loose in Chinese or Japanese.
	if (prefix(a) && isCJK(b) || isCJK(a) && postfix(b)) && (st.LineBreak != "loose" || !chineseOrJapanese(st)) {
		return false
	}
	// Between inseparable characters (UAX 14 class IN) with loose in
	// Chinese or Japanese.
	if inseparable(a) && inseparable(b) {
		return st.LineBreak == "loose" && chineseOrJapanese(st)
	}
	if st.WordBreak == "break-all" && (unicode.IsLetter(a) || unicode.IsNumber(a) || unicode.Is(unicode.So, a) || a == '/') {
		// After a letter, but punctuation keeps its usual rules.
		return true
	}
	if isCJK(a) || isCJK(b) {
		if st.WordBreak != "keep-all" {
			return true
		}
		// With keep-all ideographs are letters of words, which keep
		// their brackets as LB30 keeps those of other letters: no break
		// before an opening bracket or after a closing one.
		if unicode.Is(unicode.Ps, b) && wordChar(a) || unicode.In(a, unicode.Pe, unicode.Pf) && wordChar(b) {
			return false
		}
		return isCJKPunct(a) || isCJKPunct(b)
	}
	switch a {
	case '-':
		// After a hyphen, but not in front of a number.
		return unicode.IsLetter(b)
	case 0x2010, 0x2012, 0x2013, 0x0964, 0x0965, 0x0e5a, 0x0e5b, 0x0f0b, 0x1361, 0x17d4, 0x17d5, 0x17d8, 0x17da, 0x2027:
		// Hyphens and the word separators and stops of other scripts.
		return true
	case 0x2014:
		return b != 0x2014
	}
	return b == 0x2014
}

// inseparable tells whether r is of the UAX 14 class IN.
func inseparable(r rune) bool {
	return r >= 0x2024 && r <= 0x2026 || r == 0x22ef || r == 0xfe19 || r == 0x10af6
}

// asciiWord tells whether r is an ASCII letter or digit.
func asciiWord(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}

// saScript tells whether r is a letter or mark of the scripts without
// spaces between words that UAX 14 leaves to a dictionary (class SA):
// Thai, Lao, Myanmar, Khmer, Tai Tham and Javanese.
func saScript(r rune) bool {
	return r >= 0x0e01 && r <= 0x0e4e || r >= 0x0e81 && r <= 0x0ece || r >= 0x1000 && r <= 0x103f ||
		r >= 0x1050 && r <= 0x108f || r >= 0x1780 && r <= 0x17d3 || r >= 0x1a20 && r <= 0x1a7f ||
		r >= 0xa980 && r <= 0xa9c0 || r >= 0xa9e0 && r <= 0xa9fe
}

// saBreak tells whether a line may break between a and b of a script
// of class SA without a dictionary: between clusters, so not before a
// mark, after a vowel written before its consonant or after a virama
// that stacks the next consonant.
func saBreak(a, b rune) bool {
	if !saScript(a) || !saScript(b) || unicode.In(b, unicode.Mn, unicode.Mc) {
		return false
	}
	switch {
	case a >= 0x0e40 && a <= 0x0e44, a >= 0x0ec0 && a <= 0x0ec4, a == 0x1a55:
		return false // a vowel before its consonant
	case a == 0x1039, a == 0x17d2, a == 0x1a60:
		return false // a virama or coeng
	case b == 0x0e46 || b == 0x0ec6 || b == 0x17d4 || b == 0x17d5:
		return false // repetition marks and Khmer stops
	}
	return true
}

// wordChar tells whether r is a letter or number.
func wordChar(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

// isCJKPunct tells whether r is punctuation of the CJK scripts, at which
// a line may break even with word-break: keep-all.
func isCJKPunct(r rune) bool {
	return r >= 0x3000 && r <= 0x303f || r >= 0xff01 && r <= 0xff0f || r >= 0xff1a && r <= 0xff20 || r >= 0xff3b && r <= 0xff40 || r >= 0xff5b && r <= 0xff65
}

// noBreakBefore tells whether a line may not start with r: closing
// punctuation and the other characters of UAX 14 that do not start a
// line, with the exceptions that line-break makes for Chinese and
// Japanese (CSS Text 3 5.2): small kana with strict, hyphens with loose
// (〜 and ゠ only in Chinese or Japanese, where normal allows them too),
// and in Chinese or Japanese with loose iteration marks, inseparable
// characters and centered punctuation.
func noBreakBefore(r rune, st *Style) bool {
	lb := st.LineBreak
	if unicode.Is(unicode.Pe, r) {
		return true // closing punctuation
	}
	switch r {
	case ')', ']', '}', ',', '.', ':', ';', '!', '?', '%', '/', 0x00bb, 0x2019, 0x201d, 0x203a,
		0x3001, 0x3002, 0xff0c, 0xff0e, 0xff09, 0x300d, 0x300f, 0x3011, 0x3015, 0x3009, 0x300b,
		0x3019, 0x3017, 0x301f, 0xff5d, 0xff3d, 0x00b7, 0xfe50, 0xfe52, 0xff61, 0xff64,
		0xfe10, 0xfe11, 0xfe12, 0xfe13, 0xfe14,
		0x0964, 0x0965, 0x0e5a, 0x0e5b, 0x0f0b, 0x1361, 0x17d4, 0x17d5, 0x17d8, 0x17da, 0x2027,
		0x17d6, 0x303c, 0x309b, 0x309c, 0xfe54, 0xfe55, 0xfe56, 0xfe57, 0xff9e, 0xff9f:
		return true
	}
	if r < 0x2010 {
		return false // before the characters below
	}
	cj := chineseOrJapanese(st)
	switch r {
	case 0x30fb, 0xff1a, 0xff1b, 0xff65, 0x203c, 0x2047, 0x2048, 0x2049, 0xff01, 0xff1f,
		0x2024, 0x2025, 0x2026, 0x22ef, 0xfe19:
		// Centered punctuation and inseparable characters.
		return lb != "loose" || !cj
	case 0x3005, 0x303b, 0x309d, 0x309e, 0x30fd, 0x30fe:
		// Iteration marks.
		return lb != "loose" || !cj
	case 0x301c, 0x30a0:
		// Hyphens of Chinese and Japanese.
		return lb == "strict" || !cj
	case 0x2010, 0x2013:
		// Other hyphens.
		return lb != "loose"
	}
	if lb == "strict" {
		// Small kana and the prolonged sound mark.
		switch r {
		case 0x3041, 0x3043, 0x3045, 0x3047, 0x3049, 0x3063, 0x3083, 0x3085, 0x3087, 0x308e, 0x3095, 0x3096,
			0x30a1, 0x30a3, 0x30a5, 0x30a7, 0x30a9, 0x30c3, 0x30e3, 0x30e5, 0x30e7, 0x30ee, 0x30f5, 0x30f6, 0x30fc,
			0x31f0, 0x31f1, 0x31f2, 0x31f3, 0x31f4, 0x31f5, 0x31f6, 0x31f7, 0x31f8, 0x31f9, 0x31fa, 0x31fb,
			0x31fc, 0x31fd, 0x31fe, 0x31ff, 0xff67, 0xff68, 0xff69, 0xff6a, 0xff6b, 0xff6c, 0xff6d, 0xff6e, 0xff6f, 0xff70:
			return true
		}
	}
	return false
}

// chineseOrJapanese tells whether the writing system of text with style
// st is Chinese or Japanese, for line-break: that of the script subtag of
// its language when it has one, else of the language.
func chineseOrJapanese(st *Style) bool {
	lang, script := langScript(st)
	switch script {
	case "":
		return lang == "ja" || lang == "zh"
	case "hani", "hans", "hant", "hanb", "bopo", "hira", "kana", "hrkt", "jpan":
		return true
	}
	return false
}

// yiWritingSystem tells whether the writing system of text with style st
// is Yi.
func yiWritingSystem(st *Style) bool {
	lang, script := langScript(st)
	return script == "yiii" || script == "" && lang == "ii"
}

// langScript returns the primary language subtag of the language of
// text with style st and its script subtag, if it has one, in lower case.
func langScript(st *Style) (lang, script string) {
	tags := strings.Split(strings.ToLower(st.fx.lang), "-")
	for _, t := range tags[1:] {
		if len(t) == 4 && t[0] >= 'a' && t[0] <= 'z' {
			return tags[0], t
		}
		if len(t) == 1 {
			break // extensions and private use
		}
	}
	return tags[0], ""
}

// prefix and postfix tell whether r is of the UAX 14 classes PR and PO
// that CSS Text 3 lists for line-break: loose.
func prefix(r rune) bool {
	switch r {
	case '$', 0x00a3, 0x00a5, 0x20ac, 0x2116, 0xff04, 0xffe1, 0xffe5:
		return true
	}
	return false
}

func postfix(r rune) bool {
	switch r {
	case '%', 0x00a2, 0x00b0, 0x2030, 0x2032, 0x2033, 0x2103, 0xff05, 0xffe0:
		return true
	}
	return false
}

// noBreakAfter tells whether a line may not end with r: opening
// punctuation.
func noBreakAfter(r rune) bool {
	if unicode.Is(unicode.Ps, r) {
		return true // opening punctuation
	}
	switch r {
	case '(', '[', '{', 0x00ab, 0x2018, 0x201c, 0x2039, 0xff08, 0x300c, 0x300e, 0x3010, 0x3014,
		0x3008, 0x300a, 0x3018, 0x3016, 0x301d, 0xff5b, 0xff3b:
		return true
	}
	return false
}

func (z *itemizer) add(it item) { z.items = append(z.items, it) }

// smallCaps adds the text t of style st with synthesized small caps: the
// letters that have capitals as capitals of the smaller style small.
func (z *itemizer) smallCaps(t string, st *Style, f Font, small *Style, breakAfter bool) {
	tag := langTag(st)
	sf := z.l.font(small)
	start, lower := 0, false
	flush := func(end int, last bool) {
		if end <= start {
			return
		}
		run, rst, rf := t[start:end], st, f
		if lower {
			run, rst, rf = upperCase(tag, run), small, sf
		}
		z.add(item{kind: itText, text: run, st: rst, font: rf, w: z.width(rst, rf, run), breakAfter: last && breakAfter})
		start = end
	}
	for i, r := range t {
		// A combining mark goes with the letter before it.
		if l := upperCase(tag, string(r)) != string(r); l != lower && !unicode.Is(unicode.Mn, r) {
			flush(i, false)
			lower = l
		}
	}
	flush(len(t), true)
}

func (z *itemizer) text(s string, st *Style) {
	if !z.combine(s, st) {
		z.plainText(s, st)
	}
}

// plainText adds text that is not combined.
func (z *itemizer) plainText(s string, st *Style) {
	st = z.l.positionSynth(st, s)
	f := z.l.font(st)
	if i := strings.IndexAny(s, "\v\f\u0085\u2028\u2029"); i >= 0 {
		// The characters of the UAX 14 classes BK and NL force a break
		// after them; the control characters among them are visible.
		r, n := utf8.DecodeRuneInString(s[i:])
		z.plainText(s[:i], st)
		if unicode.IsControl(r) {
			z.word(st, f, s[i:i+n], !st.NoWrap)
		}
		br := item{kind: itBreak, st: st, font: f}
		if r == 0x2028 {
			br.text = "\u2028" // a line separator, which does not end the bidi paragraph
		}
		z.add(br)
		z.lastSpace, z.midWord = true, false
		z.plainText(s[i+n:], st)
		return
	}
	in := s
	s = transformText(s, st, z.midWord, z.l.capsSynth(st) == nil)
	if r, _ := utf8.DecodeLastRuneInString(in); in != "" {
		z.midWord = unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\''
	}
	wrap := !st.NoWrap
	if z.dropWS != 0 && s != "" {
		if z.dropWS&trimInner != 0 || !st.preserveSpaces() {
			s = strings.TrimLeftFunc(s, func(r rune) bool {
				return isWS(r) && (r == ' ' || r == '\t' || z.dropWS&trimInner != 0 || !st.preserveBreaks())
			})
		}
		if s == "" {
			return
		}
		z.dropWS = 0
	}
	if !st.preserveSpaces() && z.lastSpace {
		if b := contentRune(s, 1); b >= 0 {
			if i := strings.IndexRune(s, b); strings.Contains(s[:i], "\n") && !st.preserveBreaks() {
				z.breakSpace()
			}
			if z.endBreak(b, st) {
				s = strings.TrimLeftFunc(s, isWS)
			}
		}
	}
	if !st.preserveBreaks() && strings.ContainsAny(s, "\n\r") {
		s = z.segmentBreaks(s, st)
	}
	if st.WSCollapse == "discard" {
		s = strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
				return -1
			}
			return r
		}, s)
	}
	if !utf8.ValidString(s) {
		s = string([]rune(s)) // with replacement characters
	}
	if !st.preserveSpaces() {
		start, end := 0, 0 // the word so far in s
		flush := func() {
			z.word(st, f, s[start:end], wrap)
			start = end
		}
		for i, r := range s {
			switch r {
			case ' ', '\t', '\n', '\r':
				if r == '\n' && st.preserveBreaks() {
					flush()
					// The collapsible space before it goes, also before
					// inline box edges.
					for n := len(z.items) - 1; n >= 0; n-- {
						if it := z.items[n]; it.kind == itSpace && it.collapsible {
							z.items = slices.Delete(z.items, n, n+1)
						} else if it.kind == itOpen || it.kind == itClose {
							continue
						}
						break
					}
					z.add(item{kind: itBreak, st: st, font: f})
					z.lastSpace, z.midWord = true, false
					continue
				}
				if z.lastSpace && end > start && strings.TrimFunc(s[start:end], isBidiFormat) == "" {
					flush()
				}
				if z.lastSpace && end == start && r == '\n' {
					z.breakSpace()
				}
				if z.lastSpace && end == start {
					// The space collapses into the one before, which
					// becomes a break opportunity if this one is.
					if wrap {
						for n := len(z.items) - 1; n >= 0; n-- {
							if it := &z.items[n]; it.kind == itSpace {
								it.breakAfter = true
								break
							} else if it.kind != itOpen && it.kind != itClose {
								break
							}
						}
					}
					continue
				}
				flush()
				sp := fullWidthSpace(st)
				w := z.spaceWidth(st, f, sp) + st.WordSpacing
				z.add(item{kind: itSpace, text: sp, st: st, font: f, w: w, breakAfter: wrap, collapsible: true, seg: r == '\n'})
				z.lastSpace = true
			case '​':
				// A break opportunity without width, which is not white
				// space: the spaces on either side do not collapse.
				flush()
				z.add(item{kind: itSpace, st: st, font: f, breakAfter: wrap})
				z.lastSpace = false
			default:
				if end == start {
					if z.markOnSpace(r) {
						continue
					}
					start = i
				}
				end = i + utf8.RuneLen(r)
			}
		}
		flush()
		return
	}
	// Preserved white space: with wrapping it hangs at the end of a line,
	// and the line may break after it, except break-spaces, which is like
	// other characters and may break after each space.
	breakSpaces := st.WSCollapse == "break-spaces"
	var hang int8
	switch {
	case !wrap:
		hang = hangCond
	case !breakSpaces:
		hang = hangAlways
	}
	space := func(it item) {
		if breakSpaces && wrap && st.LineBreak == "anywhere" {
			// The line may also break before each space.
			for n := len(z.items) - 1; n >= 0; n-- {
				if p := &z.items[n]; p.kind == itText || p.kind == itSpace {
					p.breakAfter = true
					break
				} else if p.kind != itOpen && p.kind != itClose {
					break
				}
			}
		}
		if !breakSpaces {
			// The line may break only after the last of a run of spaces.
			for n := len(z.items) - 1; n >= 0; n-- {
				if p := &z.items[n]; p.kind == itSpace && !p.collapsible && p.hang != 0 {
					p.breakAfter = false
					break
				} else if p.kind != itOpen && p.kind != itClose {
					break
				}
			}
		}
		z.add(it)
	}
	// A carriage return is like a space (the parser leaves only those of
	// character references).
	text := strings.ReplaceAll(s, "\r", " ")
	if !st.preserveBreaks() {
		text = strings.ReplaceAll(text, "\n", " ")
	}
	for i, ln := range strings.Split(text, "\n") {
		if i > 0 {
			z.add(item{kind: itBreak, st: st, font: f})
			z.midWord = false
		}
		start, end := 0, 0 // the word so far in ln
		flush := func() {
			z.word(st, f, ln[start:end], wrap)
			start = end
		}
		for i, r := range ln {
			switch r {
			case '\t':
				flush()
				// A tab that does not wrap does not hang either: it
				// overflows, and the line breaks before it.
				th := hang
				if !wrap {
					th = 0
				}
				space(item{kind: itSpace, text: " ", st: st, font: f, w: z.width(st, f, " "), breakAfter: wrap, tab: true, hang: th})
			case ' ':
				flush()
				sp := fullWidthSpace(st)
				space(item{kind: itSpace, text: sp, st: st, font: f, w: z.spaceWidth(st, f, sp) + st.WordSpacing, breakAfter: wrap, hang: hang})
			default:
				if end == start {
					if z.markOnSpace(r) {
						continue
					}
					start = i
				}
				end = i + utf8.RuneLen(r)
			}
		}
		flush()
	}
	z.lastSpace = false
}

func (z *itemizer) walk(k *Box) {
	switch {
	case k.kind == kText:
		from := len(z.items)
		z.text(k.text, k.st)
		for n := min(from, len(z.items)); n < len(z.items); n++ {
			if it := &z.items[n]; it.kind == itText || it.kind == itSpace {
				it.src = k
			}
		}
	case k.kind == kBr:
		z.add(item{kind: itBreak, st: k.st, font: z.l.font(k.st), box: k})
		z.lastSpace, z.midWord = true, false
	case k.outOfFlow():
		z.add(item{kind: itAbs, box: k, st: k.st})
	case k.isFloat():
		z.sized = true
		it := item{kind: itFloat, box: k, st: k.st}
		if z.measure {
			mn, mx := z.l.intrinsic(k)
			z.l.resolveEdges(k, 0)
			it.w, it.minW = mx+k.m[1]+k.m[3], mn+k.m[1]+k.m[3]
		}
		z.add(it)
	case k.kind == kInline:
		f := z.l.font(k.st)
		z.l.resolveEdges(k, z.cbW)
		for i := range 4 {
			z.sized = z.sized || k.st.Margin[i].IsPct() || k.st.Padding[i].IsPct()
		}
		z.sized = z.sized || k.st.Ruby != ""
		if k.st.Ruby == "ruby-base-container" {
			// A ruby base container has no margins, borders or padding.
			k.m, k.b, k.p = [4]float64{}, [4]float64{}, [4]float64{}
		}
		// A piece of an inline split around a block has the edges only
		// where the inline begins and ends.
		// The start of a right-to-left box is on the right. The open item
		// is on the left in a left-to-right block.
		ss, es := 3, 1
		if k.st.Direction == "rtl" {
			ss, es = 1, 3
		}
		si, ei := 3, 1
		if z.rtl && k.st.Direction == "rtl" {
			si, ei = 1, 3
		}
		if k.noStart {
			k.m[ss], k.b[ss], k.p[ss] = 0, 0, 0
		}
		if k.noEnd {
			k.m[es], k.b[es], k.p[es] = 0, 0, 0
		}
		if k.st.WSTrim&trimBefore != 0 && !k.noStart {
			z.trimEnd(0, false)
		}
		z.add(item{kind: itOpen, box: k, st: k.st, font: f, w: k.m[si] + k.b[si] + k.p[si], synthetic: k.noStart})
		k.cloneOpen, k.cloneClose = 0, 0
		if k.st.DecoClone {
			k.cloneOpen, k.cloneClose = k.m[si]+k.b[si]+k.p[si], k.m[ei]+k.b[ei]+k.p[ei]
		}
		open := len(z.items)
		outer := z.dropWS
		if k.st.WSTrim&trimInner != 0 && !k.noStart {
			z.dropWS = trimInner
		}
		in := z.in
		z.in = k
		for _, c := range k.kids {
			c.parent = k
			z.walk(c)
		}
		z.in = in
		if k.st.WSTrim&trimInner != 0 && !k.noEnd {
			z.trimEnd(open, true)
			if z.dropWS&trimInner != 0 {
				// The white space after the box stays, unless that of
				// an enclosing box goes.
				z.dropWS = outer
			}
		}
		if k.st.WrapAvoid {
			// The line breaks inside only when it cannot elsewhere, and
			// in a box inside only when it cannot in this one.
			for n := open; n < len(z.items)-1; n++ {
				if it := &z.items[n]; it.breakAfter || it.keepBreak && it.avoid > 0 {
					it.breakAfter, it.keepBreak = false, true
					it.avoid++
				}
			}
		}
		if k.st.Ruby != "" && !z.l.edgeWrap {
			// A ruby breaks only before and after its columns, and in
			// them as breakRubyColumn breaks them, and without
			// annotations between its bases.
			col := func(it *item) bool { return it.kind == itAtomic && it.box.rubyCol }
			for n := open; n < len(z.items)-1; n++ {
				it := &z.items[n]
				if !it.breakAfter || col(it) {
					continue
				}
				m, base := n+1, false
				for m < len(z.items)-1 && (z.items[m].kind == itOpen || z.items[m].kind == itClose) {
					r := z.items[m].st.Ruby
					base = base || r == "ruby-base" || r == "ruby-base-container"
					m++
				}
				if !base && !col(&z.items[m]) {
					it.breakAfter = false
				}
			}
		}
		z.add(item{kind: itClose, box: k, st: k.st, font: f, w: k.m[ei] + k.b[ei] + k.p[ei], synthetic: k.noEnd})
		if k.st.WSTrim&trimAfter != 0 && !k.noEnd {
			z.dropWS = trimAfter
		}
	default:
		z.sized = true
		wrap := k.parent == nil || !k.parent.st.NoWrap
		it := item{kind: itAtomic, box: k, st: k.st, breakAfter: wrap}
		trail := false // it ends in a space
		if k.rubyCol {
			old := k.rubyKeep
			trail, it.seg = z.rubySpaces(k)
			if k.rubyKeep != old {
				clearIntrinsic(k)
			}
		}
		if z.measure {
			mn, mx := z.l.intrinsic(k)
			z.l.resolveEdges(k, 0)
			it.w, it.minW = mx+k.m[1]+k.m[3], mn+k.m[1]+k.m[3]
		} else {
			z.l.layoutAtomic(k, z.cbW, z.cbH)
			it.w = k.marginBox().W
		}
		if k.st.WSTrim&trimBefore != 0 && trimsAround(k) {
			z.trimEnd(0, false)
		}
		if k.rubyCol {
			// A ruby column breaks from what is before it as its base
			// text would.
			for n := len(z.items) - 1; n >= 0; n-- {
				if p := &z.items[n]; p.kind != itOpen && p.kind != itClose {
					w, ok := z.boundaryWrap()
					brk := (ok && w || !ok && wrap) && !z.endsInGlue()
					if r := lastRune(p); brk && r >= 0 {
						if f, _ := rubyEdges(k); f >= 0 {
							brk = canBreak(k.st, r, f)
						}
					}
					if brk || p.kind == itAtomic && p.box.rubyCol {
						p.breakAfter = brk
					}
					break
				}
			}
		} else if w, ok := z.boundaryWrap(); ok {
			// Past inline box edges: the break goes after the content
			// before them.
			for n := len(z.items) - 1; n >= 0 && w && !z.endsInGlue(); n-- {
				if p := &z.items[n]; p.kind != itOpen && p.kind != itClose {
					p.breakAfter = true
					break
				}
			}
		} else if n := len(z.items); n > 0 && wrap && !z.endsInGlue() {
			z.items[n-1].breakAfter = true
		}
		z.add(it)
		z.lastSpace, z.dropWS = trail, 0
		if k.st.WSTrim&trimAfter != 0 && trimsAround(k) {
			z.dropWS = trimAfter
		}
	}
}

// lastRune returns the last character of the content of item p, for line
// breaking: of its text, or of the base text of a ruby column; -1 for
// other content.
func lastRune(p *item) rune {
	switch {
	case p.kind == itText && p.text != "":
		r, _ := utf8.DecodeLastRuneInString(p.text)
		return r
	case p.kind == itAtomic && p.box.rubyCol:
		_, r := rubyEdges(p.box)
		return r
	}
	return -1
}

// rubyEdges returns the first and the last character of the base text of
// ruby column c, which it breaks from the content around it as; -1 when
// the base does not start or end with text, or with white space, which
// the line may break at.
func rubyEdges(c *Box) (rune, rune) {
	t := rubyRawText(c.kids[0].kids)
	f, _ := utf8.DecodeRuneInString(t)
	l, _ := utf8.DecodeLastRuneInString(t)
	if t == "" {
		return -1, -1
	}
	if f == '￼' || isWS(f) {
		f = -1
	}
	if l == '￼' || isWS(l) {
		l = -1
	}
	return f, l
}

// boundaryWrap tells whether the line may wrap at the end of the items,
// when inline box edges separate it from the content before: the
// nearest common ancestor of the two sides decides, the parent of the
// outermost box whose edge is passed. ok is false without such edges.
func (z *itemizer) boundaryWrap() (wrap, ok bool) {
	// The last end edge, or else the first start edge, is of the
	// outermost box.
	var lastClose, firstOpen *Box
	for n := len(z.items) - 1; n >= 0; n-- {
		p := &z.items[n]
		if p.kind != itOpen && p.kind != itClose {
			break
		}
		if p.kind == itClose && lastClose == nil {
			lastClose = p.box
		} else if p.kind == itOpen {
			firstOpen = p.box
		}
	}
	outer := lastClose
	if outer == nil {
		outer = firstOpen
	}
	if outer == nil || outer.parent == nil {
		return false, false
	}
	return !outer.parent.st.NoWrap, true
}

// itemize returns the items of the inline content of b. Once they are done
// with, releaseItems makes their room free for the next content.
//
// Most content is measured once and laid out once, from the same items: when
// they do not depend on the size, measuring keeps a copy for the layout.
func (l *layouter) itemize(b *Box, measure bool) []item {
	z := &itemizer{l: l, lastSpace: true, measure: measure, cbW: b.w, cbH: b.cssHeight, rtl: b.st.Direction == "rtl"}
	if b.parent != nil && b.parent.rubyCol && b == b.parent.kids[0] && b.parent.rubyKeep[0] {
		z.lastSpace = false
	}
	kept := b.items
	b.items = nil
	if kept != nil && !measure && !l.restyled && !l.edgeWrap && b.itemsRTL == z.rtl {
		return kept
	}
	if n := len(l.freeItems); n > 0 {
		z.items, l.freeItems = l.freeItems[n-1], l.freeItems[:n-1]
	}
	if mb := markerBox(b); mb != nil {
		z.sized = true
		if st, t, shape, ok := listMarker(mb); ok || mb.markerKind == markerImage {
			if shape {
				// Triangles from WGL4, which every Windows text font has.
				t = map[string]string{"circle": "◦ ", "square": "▪ ", "disclosure-closed": "► ", "disclosure-open": "▼ "}[mb.st.ListType]
				if t == "" {
					t = "• "
				}
			}
			f := l.font(st)
			// The marker is an isolate: an inline box of its own for the
			// bidi algorithm.
			ist := l.markerStyle(st, mb.markerSt == nil, 0)
			iso := &Box{kind: kInline, st: ist, parent: b, cssHeight: -1, colSpan: 1, rowSpan: 1}
			z.add(item{kind: itOpen, box: iso, st: ist, font: f})
			var img image.Image
			var w, h float64
			if imageMarker(mb, st) {
				img, w, h = l.markerImage(st)
			}
			if img != nil {
				// An image marker is an image on the line, with the gap
				// browsers leave after that of list-style-image.
				rst := st.inherit()
				rst.Display = "inline-block"
				end := 1
				if st.Direction == "rtl" {
					end = 3
				}
				if mb.markerKind == markerNormal {
					rst.Margin[end] = css.Px(7 * st.scale)
				}
				ib := &Box{kind: kReplaced, st: rst, parent: iso, img: img, intrW: w, intrH: h, cssHeight: -1, colSpan: 1, rowSpan: 1, pseudo: "marker"}
				z.walk(ib)
			} else {
				// Its text is laid out as any, in its own style, with the
				// white space of white-space: pre.
				part := 1
				if shape {
					part = 3
				}
				tst := l.markerStyle(st, mb.markerSt == nil, part)
				in := z.in
				z.in = iso
				z.walk(&Box{kind: kText, st: tst, parent: iso, text: t, cssHeight: -1, colSpan: 1, rowSpan: 1})
				z.in = in
			}
			z.add(item{kind: itClose, box: iso, st: ist, font: f})
			z.lastSpace = false
		}
	}
	for _, k := range b.kids {
		k.parent = b
		z.walk(k)
	}
	if b.parent != nil && b.parent.rubyCol {
		z.items = keepEdgeSpaces(z.items, b)
	}
	z.items = l.phrases(z.items)
	z.items = l.transformWordSpaces(z.items)
	z.items = l.hyphenate(z.items)
	if b.st.WSTrim&trimInner != 0 {
		z.items = trimBlockEdges(z.items)
	}
	z.items = l.autospace(z.items)
	z.items = l.trimPunct(z.items)
	z.l.shapeContext(z.items)
	l.rubyOverhang(z.items, measure, z.rtl)
	if b.parent != nil && b.parent.rubyCol {
		// The end of a ruby base or annotation is not the end of a line:
		// its preserved spaces and other space separators take room.
		for n := range z.items {
			z.items[n].hang = 0
		}
		z.sized = true
	}
	if measure && !z.sized && b.st.WSTrim == 0 && !l.restyled && !l.edgeWrap {
		b.items, b.itemsRTL = slices.Clone(z.items), z.rtl
	}
	// Trailing collapsible spaces of the block do not count.
	return z.items
}

// releaseItems takes back items that itemize returned, which nothing may
// refer to any more.
func (l *layouter) releaseItems(items []item) {
	if cap(items) >= 64 { // not the small copies of measured content
		l.freeItems = append(l.freeItems, items[:0])
	}
}

// transformWordSpaces turns the zero width spaces (also of <wbr>) into
// spaces or ideographic spaces for word-space-transform, except at the
// start and end of the block and next to forced breaks. It is done
// before spaces collapse: a space that it makes collapses with one next
// to it.
func (l *layouter) transformWordSpaces(items []item) []item {
	near := func(n, d int) *item { // the item next to n in the direction d, past inline box edges
		for n += d; n >= 0 && n < len(items); n += d {
			if k := items[n].kind; k != itOpen && k != itClose {
				return &items[n]
			}
		}
		return nil
	}
	for n := 0; n < len(items); n++ {
		it := &items[n]
		zwsp := it.kind == itText && it.text == "\u200b" || it.kind == itSpace && it.text == "" // see itemizer.text
		if !zwsp || it.st.WordSpaceTransform == "" {
			continue
		}
		if p := near(n, -1); p == nil || p.kind == itBreak {
			continue
		}
		if p := near(n, 1); p == nil || p.kind == itBreak {
			continue
		}
		st := it.st
		wrap := !st.NoWrap
		if st.WordSpaceTransform == "ideographic-space" {
			sp := "\u3000"
			var hang int8 = hangOther
			if st.preserveSpaces() {
				hang = hangCond
				if wrap {
					hang = hangAlways
				}
			}
			*it = item{kind: itText, text: sp, st: st, font: it.font, w: l.textWidth(st, it.font, sp), hang: hang, breakAfter: wrap}
			continue
		}
		sp := fullWidthSpace(st)
		w := l.textWidth(st, it.font, sp) + st.WordSpacing
		if st.preserveSpaces() {
			var hang int8 = hangCond
			if wrap && st.WSCollapse != "break-spaces" {
				hang = hangAlways
			}
			*it = item{kind: itSpace, text: sp, st: st, font: it.font, w: w, breakAfter: wrap, hang: hang}
			continue
		}
		// A collapsible space collapses with one next to it, and so do
		// the spaces it was between.
		p, qi := near(n, -1), n+1
		for qi < len(items) && (items[qi].kind == itOpen || items[qi].kind == itClose) {
			qi++
		}
		q := &items[qi]
		pSpace, qSpace := p.kind == itSpace && p.collapsible, q.kind == itSpace && q.collapsible
		if pSpace || qSpace {
			if pSpace && qSpace {
				p.breakAfter = p.breakAfter || q.breakAfter
				items = slices.Delete(items, qi, qi+1)
			} else if pSpace {
				p.breakAfter = p.breakAfter || wrap
			}
			items = slices.Delete(items, n, n+1)
			n--
			continue
		}
		*it = item{kind: itSpace, text: sp, st: st, font: it.font, w: w, breakAfter: wrap, collapsible: true}
	}
	return items
}

// trimBlockEdges discards, for white-space-trim: discard-inner on a
// block container, the white space at the start of its content up to the
// last segment break in it, and that at the end from the first segment
// break in it.
func trimBlockEdges(items []item) []item {
	ws := func(it *item) bool {
		return it.kind == itSpace && it.text != "" || it.kind == itBreak && it.box == nil
	}
	skip := func(it *item) bool {
		return it.kind == itOpen || it.kind == itClose || it.kind == itAbs || it.kind == itFloat
	}
	cut := -1 // the last segment break at the start
	for n := range items {
		if it := &items[n]; it.kind == itBreak && it.box == nil {
			cut = n
		} else if !ws(it) && !skip(it) {
			break
		}
	}
	from := len(items) // the first segment break at the end
	for n := len(items) - 1; n > cut; n-- {
		if it := &items[n]; it.kind == itBreak && it.box == nil {
			from = n
		} else if !ws(it) && !skip(it) {
			break
		}
	}
	var out []item
	for n := range items {
		if (n <= cut || n >= from) && ws(&items[n]) {
			continue
		}
		out = append(out, items[n])
	}
	return out
}

// valignShift is how far an inline box or atomic box with style st sits
// below the baseline of its parent with style ps.
func valignShift(st, ps *Style) float64 {
	v, l := st.VAlign, st.VAlignLen
	if st.alignBase != "" && v == st.alignBase {
		// baseline-shift moves the box from its alignment baseline.
		v, l = st.baseShift, st.shiftLen
	}
	switch v {
	case "sub":
		return ps.FontSize * 0.2
	case "super":
		return -ps.FontSize * 0.34
	case "length":
		return -l.Px
	}
	return 0
}

// layoutInline lays out the lines of a block container with inline
// content and returns the bottom of the last line.
func (l *layouter) layoutInline(b *Box, fl *floats) float64 {
	// In a trial layout of balanced lines around it, the content of an
	// inline-block or float is not balanced: that does not change its size.
	if b.st.WrapStyle != "balance" || b.st.NoWrap || l.balanceTrial {
		c := l.clamp
		if c == nil || c.done || b.st.Clamp.Ellipsis == "" {
			return l.breakLines(b, fl, 0)
		}
		restore := l.saveInline(b, fl)
		y := l.breakLines(b, fl, 0)
		if n := len(b.lines); c.done && c.left != 0 && n > 0 && c.last == b.lines[n-1] && c.contentAfter {
			// The height clamped the lines after the last one kept:
			// they are laid out again up to it, which then makes room
			// for the block ellipsis as when max-lines clamps them.
			restore()
			c.left = n
			y = l.breakLines(b, fl, 0)
		}
		return y
	}
	return l.balanceLines(b, fl)
}

// ellipsisBesideFloats tells that the line li of b, beside floats that
// leave too little room for its content, is the last line before the
// clamp point of a line-clamp container, and that the block ellipsis fits
// in its room avail: then the line is not moved below the floats, and its
// content goes for the ellipsis (css-overflow-4 4.2). It returns how many
// of the items in li come before the content.
func (l *layouter) ellipsisBesideFloats(b *Box, items []item, li []int, avail float64) (int, bool) {
	c := l.clamp
	ell := b.st.Clamp.Ellipsis
	if c == nil || c.done || c.left != 1 || ell == "" || l.textWidth(b.st, l.font(b.st), ell) > avail+0.01 {
		return 0, false
	}
	for n, k := range li {
		switch it := &items[k]; it.kind {
		case itText, itAtomic:
			return n, true
		case itSpace:
			if !it.collapsible {
				return n, true
			}
		}
	}
	return len(li), true
}

// maxBalanced is the most lines that text-wrap: balance balances.
const maxBalanced = 10

// balanceLines lays out the lines of b for text-wrap: balance: the room
// of every line is made as much smaller as it can be without more lines,
// or other content before the clamp point of a line-clamp container.
func (l *layouter) balanceLines(b *Box, fl *floats) float64 {
	restore := l.saveInline(b, fl)
	y := l.breakLines(b, fl, 0)
	n, left := len(b.lines), l.inlineLeft
	if n < 2 || n > maxBalanced {
		return y
	}
	// A block ellipsis at the end of the last line goes with the content
	// before it, which the lines must keep.
	if c := l.clamp; c != nil && c.done && c.last == b.lines[n-1] && b.st.Clamp.Ellipsis != "" &&
		(c.contentAfter || followedByContent(b, c.box)) {
		l.balanceEll = l.textWidth(b.st, l.font(b.st), b.st.Clamp.Ellipsis)
		defer func() { l.balanceEll = 0 }()
		restore()
		l.breakLines(b, fl, 0)
		left = l.inlineLeft
	}
	widest := 0.0
	for _, ln := range b.lines {
		widest = max(widest, ln.x1-ln.x0)
	}
	lo, hi := 0.0, widest
	for hi-lo > 0.25 {
		cut := (lo + hi) / 2
		restore()
		if c := l.clamp; c != nil && !math.IsInf(c.limit, 1) {
			// The lines that the height of a line-clamp container
			// kept are balanced as they are, and clamped again after:
			// balancing can make one of them not fit.
			c.limit = math.Inf(1)
			if c.left < 0 || c.left > n {
				c.left = n
			}
		}
		l.balanceTrial = true
		l.breakLines(b, fl, cut)
		l.balanceTrial = false
		if len(b.lines) == n && l.inlineLeft == left {
			lo = cut
		} else {
			hi = cut
		}
	}
	restore()
	return l.breakLines(b, fl, lo)
}

// shownLeft returns how many of the items are after the content of the
// line li that a block ellipsis of width ew leaves in the room avail: up to
// the last break opportunity before which it fits, which at a soft hyphen
// keeps the hyphen.
func (l *layouter) shownLeft(items []item, li []int, avail, ew float64) int {
	for k := len(li) - 1; k >= 0; k-- {
		it := &items[li[k]]
		if k < len(li)-1 && !it.breakAfter && !it.shy {
			continue
		}
		w, hy := 0.0, 0.0
		if k < len(li)-1 && !it.breakAfter {
			hy = l.textWidth(it.st, it.font, hyphenChar(it.st)) - it.st.LetterSpacing
		}
		for j, end := 0, 0.0; j <= k; j++ {
			n := &items[li[j]]
			end += n.w
			if !n.collapsible && n.hang == 0 {
				w = end
			}
		}
		if w+hy+ew <= avail+0.01 {
			return len(items) - li[k] - 1
		}
	}
	if len(li) == 0 {
		return 0
	}
	return len(items) - li[0]
}

// followedByContent tells whether content that a line-clamp container c
// hides follows the block b in it.
func followedByContent(b, c *Box) bool {
	for k := b; k != c && k.parent != nil; k = k.parent {
		after := false
		for _, s := range k.parent.kids {
			if s == k {
				after = true
			} else if after && !s.outOfFlow() && (s.node != nil || !s.inlineFC || hasInlineContent(s)) {
				return true
			}
		}
	}
	return false
}

// saveInline returns what undoes the layout of the inline content of b,
// for a trial layout of it.
func (l *layouter) saveInline(b *Box, fl *floats) func() {
	var saved floats
	if fl != nil {
		saved = *fl
		saved.list = slices.Clone(fl.list)
	}
	nAbs := len(l.abs)
	var clamp clampCtx
	if l.clamp != nil {
		clamp = *l.clamp
	}
	var unplaced []*Box
	var walk func(k *Box)
	walk = func(k *Box) {
		for _, c := range k.kids {
			if c.isFloat() {
				if !c.placed {
					unplaced = append(unplaced, c)
				}
				continue
			}
			if c.kind == kInline {
				walk(c)
			}
		}
	}
	walk(b)
	return func() {
		if fl != nil {
			*fl = saved
			fl.list = slices.Clone(saved.list)
		}
		l.abs = l.abs[:nAbs]
		if l.clamp != nil {
			*l.clamp = clamp
			for _, k := range b.kids {
				unclamp(k)
			}
		}
		for _, k := range unplaced {
			k.placed = false
		}
	}
}

// breakLines lays out the inline content of b in lines, which break as
// if their room were cut narrower, for text-wrap: balance.
func (l *layouter) breakLines(b *Box, fl *floats, cut float64) float64 {
	if !slices.ContainsFunc(b.kids, func(k *Box) bool { return k.pseudo == "first-letter" && k.st.letterPush > 0 }) {
		return l.fitBreakLines(b, fl, cut)
	}
	// An initial letter raised above the first line: when ruby makes the
	// line taller, the lines are laid out again pushed down less.
	restore := l.saveInline(b, fl)
	if l.letterUp == nil {
		l.letterUp = map[*Box]float64{}
	}
	l.letterUp[b] = 0
	h := l.fitBreakLines(b, fl, cut)
	if up := l.letterUp[b]; up > 0 {
		restore()
		l.letterUp[b] = -up
		h = l.fitBreakLines(b, fl, cut)
	}
	delete(l.letterUp, b)
	return h
}

// fitBreakLines is breakLines with the lines fitted by text-fit.
func (l *layouter) fitBreakLines(b *Box, fl *floats, cut float64) float64 {
	fs := textFit(b, fl)
	if fs == nil || fs.fit.Lines != fitConsistent {
		return l.fitLines(b, fl, cut, fs)
	}
	// All lines scale by the smallest factor of any: a first pass breaks
	// them to find it.
	restore := l.saveInline(b, fl)
	fs.collect = true
	l.fitLines(b, fl, cut, fs)
	restore()
	fs.collect, fs.fixed = false, fs.least
	return l.fitLines(b, fl, cut, fs)
}

// fitLines lays out the lines of b for breakLines, with the font sizes
// of text-fit when fs is not nil.
func (l *layouter) fitLines(b *Box, fl *floats, cut float64, fs *fitState) float64 {
	items := l.itemize(b, false)
	defer l.releaseItems(items)
	items, b.bidiOn = l.bidiItems(b, items)
	if fs != nil && slices.ContainsFunc(items, func(it item) bool { return it.kind == itFloat }) {
		fs = nil // floats beside the lines could change their room
	}
	// The first line has the style of ::first-line: it is broken from
	// items made with that style, the other lines from the normal ones.
	var later []item
	fls := l.firstLineOf(b)
	if fls != nil {
		later = items
		items = l.firstLineItems(b, fls)
		if len(items) != len(later) {
			items, later = later, nil
		}
	}
	if later == nil {
		fls = nil
	}
	b.lines = nil
	f := l.font(b.st)
	strutH := b.st.lineHeightPx(f.LineHeight())
	y := b.y
	for _, it := range items {
		// An initial letter raised above the first line pushes it
		// down, and so does one before on the same side that it would
		// overlap: the first line clears it (CSS Inline Layout 3, 7.6).
		if it.kind == itFloat && it.box.pseudo == "first-letter" {
			if it.box.st.InitialLetter[0] > 0 && fl != nil {
				y = fl.letterClear(it.box, y)
			}
			y += it.box.st.letterPush
			if up := l.letterUp[b]; up < 0 {
				y += up
			}
			break
		}
		if it.kind != itOpen && it.kind != itClose && it.kind != itAbs && (it.kind != itSpace || !it.collapsible) {
			break
		}
	}
	var stack []*Box // inline boxes open at the start of the line
	var pending []*Box
	var pendingAt []int // the item of each pending float
	first := true
	pos := 0
	placeFloat := func(k *Box, top float64) {
		mb := k.marginBox()
		if fl == nil {
			fl = &floats{}
		}
		letter := k.pseudo == "first-letter" && k.st.InitialLetter[0] > 0
		if k.st.Clear != "none" {
			if cy := fl.clearOf(k.st.Clear, false); cy > top {
				top = cy
			}
		}
		if !letter {
			// A float goes below an initial letter on its side, which
			// clear does not clear (CSS Inline Layout 3, 7.6).
			top = fl.letterClear(k, top)
		}
		var x, ty float64
		if letter {
			// An initial letter is no float: it is at the start of
			// its line, also when floats before it are lower.
			minY, hasMin := fl.minY, fl.hasMin
			fl.hasMin = false
			x, ty = fl.place(mb.W, mb.H, top, b.x, b.x+b.w, k.st.Float == "left")
			fl.minY, fl.hasMin = minY, hasMin
		} else {
			x, ty = fl.place(mb.W, mb.H, top, b.x, b.x+b.w, k.st.Float == "left")
		}
		shift(k, x-mb.X, ty-mb.Y)
		fl.list = append(fl.list, floatBox{r: k.marginBox(), left: k.st.Float == "left", box: k, shape: l.floatShape(k, b.w)})
		// Relative positioning moves it from where it takes room.
		dx, dy := relativeOffset(k.st, b.w, b.cssHeight, b.st.Direction == "rtl")
		// And so does that of the inline boxes it is in.
		for p := k.inlineParent; p != nil && p != b && p.kind == kInline; p = p.parent {
			px, py := relativeOffset(p.st, b.w, b.cssHeight, b.st.Direction == "rtl")
			dx, dy = dx+px, dy+py
		}
		shift(k, dx, dy)
	}
	tryH := strutH       // the height the line is taken to have beside floats
	retries := 0         // how many times the line was laid out again beside a shape
	hyphRun := 0         // the lines in a row that end with a hyphen, for hyphenate-limit-lines
	afterForced := false // the line before ends with a forced break
	// The breaks that keep-all forbids are taken only in text that has
	// no other place to break at all, as words that overflow-wrap does
	// not break: with other breaks the words overflow, as in browsers.
	keepAllOK := !slices.ContainsFunc(items, func(it item) bool { return it.breakAfter })
	lineTop := y // where the line goes, before floats move it down
	shown := -1  // the items after the content a block ellipsis leaves
	for guard := 0; pos < len(items) && guard < 100000; guard++ {
		x0, x1 := fl.lineSpace(y, tryH, b.x, b.x+b.w)
		start := pos
		ellOnly := false // the line keeps only the block ellipsis
		// The first line is indented, with each-line also those after
		// forced breaks and after blocks, and with hanging the other lines
		// instead.
		indent := 0.0
		if (first && (indented(b) || b.st.IndentEach) || b.st.IndentEach && afterForced) != b.st.IndentHanging {
			indent = b.st.TextIndent.Resolve(b.w)
		}
		avail := x1 - x0 - indent
		var li []int
		// The inline boxes with box-decoration-break: clone that are
		// open at the start of the line have their start edges on it,
		// and those open where it breaks their end edges.
		width, cloneEnd := 0.0, 0.0
		pulled := 0.0 // how much ruby overhang pulls in the line so far, see overhang
		for _, k := range stack {
			width += k.cloneOpen
			cloneEnd += k.cloneClose
		}
		content := false
		var below []*Box    // block-level absolute boxes after content on the line
		solid := 0.0        // the width without trailing collapsible spaces
		lastBreak := -1     // index in li after which the line may break
		lastKeep := -1      // the same for a break that keep-all or wrap-inside forbids
		lastShy := -1       // the same for the first soft hyphen whose hyphen does not fit
		overHyphen := false // the line breaks there
		endLS := 0.0        // the letter-spacing after the last character on the line
		hung := 0.0         // the room of punctuation that hangs at the start
		forced := false
		// The avoid of lastKeep: of the breaks in the fewest boxes with
		// wrap-inside: avoid, the last.
		keepAvoid := int8(0)
		i := pos
	fill:
		for i < len(items) {
			it := &items[i]
			if it.kind == itAtomic && it.box.rubyFirst && !first {
				// Laid out for the first line, it is on a later one.
				it.box.rubyFirst = false
				l.layoutRubyColumn(it.box)
				it.w = it.box.marginBox().W
				prepOverhang(it, b.st.Direction == "rtl")
			}
			if it.kind == itAtomic && it.box.rubyWS != [2]bool{} {
				l.setRubySpaces(it, it.box.rubyWS[0] && content, it.box.rubyWS[1], false, b.st.Direction == "rtl")
			}
			pull := 0.0
			if it.kind == itAtomic && it.box.rubyCol {
				l.rubyTabs(b, it, x0-b.x+indent+width+pulled, false)
				pull = l.overhang(b, items, i, x0-b.x+indent+width+pulled, content, true)
				pulled += pull
			}
			switch it.kind {
			case itBreak:
				li = append(li, i)
				i++
				// The inline boxes that end right after the break end on
				// this line.
				for i < len(items) && items[i].kind == itClose {
					li = append(li, i)
					i++
				}
				forced = true
				break fill
			case itFloat:
				k := it.box
				if k.placed {
					i++
					continue
				}
				k.placed = true
				if k.parent != nil && k.parent != b && k.parent.kind == kInline {
					k.inlineParent = k.parent
				}
				k.parent = b
				l.layoutAtomic(k, b.w, b.cssHeight)
				fw := k.marginBox().W
				// The content after the float up to where the line may
				// break is on this line too: the float must fit with it.
				after := 0.0
				if content && !(i > pos && items[i-1].breakAfter) {
					for j := i + 1; j < len(items); j++ {
						n := &items[j]
						if n.kind == itBreak || n.kind == itFloat || n.kind == itSpace && n.collapsible && n.breakAfter {
							break
						}
						after += n.w
						if n.breakAfter {
							break
						}
					}
				}
				// With nothing after it on the line, the spaces before it
				// hang at the end of the line.
				used := width
				if after == 0 {
					used = solid
				}
				// A float after one that waits for the next line waits
				// too: floats keep their order.
				if len(pending) == 0 && (!content || used+fw+after <= avail+0.01) {
					placeFloat(k, y)
					nx0, nx1 := fl.lineSpace(y, strutH, b.x, b.x+b.w)
					avail += (nx1 - nx0) - (x1 - x0)
					x0, x1 = nx0, nx1
				} else {
					pending = append(pending, k)
					pendingAt = append(pendingAt, i)
				}
				i++
				continue
			case itAbs:
				if k := it.box; k.parent != nil && k.parent != b && k.parent.kind == kInline {
					k.inlineParent = k.parent // its containing block may be the inline
				}
				it.box.parent = b
				it.box.staticX = x0 + indent + width
				it.box.staticY = y
				// In the line box, whose height the line sets below; a
				// block-level one after content is in a line below it.
				it.box.staticRect, it.box.staticLineH = staticLine, strutH
				if b.st.Direction == "rtl" {
					// The line starts on the right.
					it.box.staticR, it.box.staticRTL = x1-indent-width, true
				}
				// Where it would be with position: static: an inline one in
				// the line, a block one below it.
				if !it.box.st.inlineOrigin && (it.box.st.IsBlockLevel() || it.box.st.Display == "block") {
					if content || openEdges(items, li) {
						// Below the line, once its height is known.
						it.box.staticY = y + strutH
						below = append(below, it.box)
					} else {
						it.box.staticRect = staticBlock
					}
					it.box.staticX = b.x
					it.box.staticR, it.box.staticRTL = b.x+b.w, b.st.Direction == "rtl"
				}
				l.abs = append(l.abs, it.box)
				// On the line, for the static position of an inline-level
				// one.
				li = append(li, i)
				i++
				continue
			case itSpace:
				if !content && it.collapsible {
					i++
					continue
				}
			}
			if it.punct != nil {
				it.placePunct(!content, first || afterForced)
			}
			if it.tab {
				// To the next tab stop: they are tab-size apart, in spaces
				// of the block's font or as a length, from the start of
				// the block's content box.
				sp := l.textWidth(b.st, f, " ") + b.st.WordSpacing
				ts := it.st.TabSize * sp
				if it.st.TabPx {
					ts = it.st.TabSize
				}
				it.w = 0
				if ts > 0 {
					at := x0 - b.x + indent + width + pulled + tabOrigin(b)
					// A negative text-indent puts the start before the
					// content edge, and the stops before it too.
					it.w = ts - math.Mod(at, ts)
					if at < 0 {
						it.w -= ts
					}
					if it.w < f.Width("0")/2 {
						it.w += ts
					}
				}
			}
			// The ends of inline boxes right after an item, with their
			// margins, borders and padding, stay with it on the line.
			tail := 0.0
			ends := cloneEnd // the end edges of the boxes still open after it
			if it.kind == itOpen {
				ends += it.box.cloneClose
			}
			if !it.breakAfter && it.kind != itSpace {
				for j := i + 1; j < len(items) && items[j].kind == itClose; j++ {
					tail += items[j].w
					ends -= items[j].box.cloneClose
					if items[j].breakAfter {
						break
					}
				}
			}
			// The letter-spacing after the last character of a line goes.
			trim := trailSpacing(it)
			if it.kind != itText && it.w == 0 && tail == 0 {
				trim = endLS
			}
			trim += l.rubyTrail(it)
			if it.kind == itText && !edgeAfter(items, i) {
				if h := l.endHang(it, restEmpty(items[i+1:]), true); h > 0 {
					trim += h
				} else {
					trim += it.endPunct()
				}
			}
			// An other space separator right after a collapsible space at
			// a break opportunity after content starts the next line when
			// it does not fit, as in browsers, rather than hang after the
			// space.
			hangs := it.hang != 0 && !(it.hang == hangOther && afterSpaceBreak(items, li, lastBreak))
			if it.kind == itAtomic && it.box.rubyCol && width+it.w+ends-trim > avail-cut+0.01 {
				// A ruby column that does not fit breaks inside, where
				// it may, so that the first piece fits, or with nothing
				// before it to break at, where the first piece is
				// smallest. The line then breaks after that piece.
				force := !content || lastBreak < 0 && lastKeep < 0
				if l.splitRubyItem(&items, &later, i, avail-cut-width-ends, force, b.st.Direction == "rtl") {
					pulled -= pull
					continue
				}
			}
			// Text that takes no room, as a zero width space after
			// spaces that hang, does not overflow.
			if it.kind == itText && it.w == 0 && tail == 0 {
				hangs = true
			}
			// The start of an inline box that takes no room does not
			// overflow: what is in it may hang, as may what is before it.
			if it.kind == itOpen && it.w+tail == 0 {
				hangs = true
			}
			if content && width+it.w+tail+ends-trim > avail-cut+0.01 && !hangs && !it.collapsible && it.kind != itClose && !shrinksToFit(items, i, width+ends-trim, avail-cut+0.01) {
				// Without a break opportunity, a break that keep-all
				// forbids is taken.
				at := lastBreak
				if at < 0 {
					at = lastKeep
				}
				if at < 0 {
					at, overHyphen = lastShy, lastShy >= 0
				}
				if j := l.splitRubyBack(&items, &later, li, at, stack, avail-cut, b.st.Direction == "rtl"); j >= 0 {
					// A ruby column after the last break opportunity
					// breaks inside instead, and its first piece ends the
					// line.
					li = li[:j+1]
					i = li[j] + 1
					for n := len(pending) - 1; n >= 0; n-- {
						if pendingAt[n] >= i {
							pending[n].placed = false
							pending = append(pending[:n], pending[n+1:]...)
							pendingAt = append(pendingAt[:n], pendingAt[n+1:]...)
						}
					}
					break fill
				}
				if at >= 0 {
					// Inline boxes without start edges that begin at the
					// break with an out-of-flow box start on this line, at
					// its end, as containing blocks of what is in them.
					// One that begins with content starts on the next line.
					j := at + 1
					for j < len(li) && items[li[j]].kind == itOpen && items[li[j]].w == 0 {
						j++
					}
					if j > at+1 && j < len(li) && items[li[j]].kind == itAbs {
						at = j - 1
					}
					// The ends of inline boxes right after the white space
					// of the break end on this line.
					if items[li[at]].kind == itSpace {
						for at+1 < len(li) && li[at+1] == li[at]+1 && items[li[at+1]].kind == itClose {
							at++
						}
					}
					// So does an inline box with just the soft hyphen of
					// the break, which has its style.
					var shyTail []int
					if sh := items[li[at]].shyBox; sh != nil && !items[li[at]].breakAfter {
						for j := li[at] + 1; j < len(items) && (items[j].kind == itOpen || items[j].kind == itClose); j++ {
							if items[j].kind == itClose && items[j].box == sh {
								for k := li[at] + 1; k <= j; k++ {
									shyTail = append(shyTail, k)
								}
								break
							}
						}
					}
					li = append(li[:at+1], shyTail...)
					i = li[len(li)-1] + 1
					// Floats after the break belong to the next line.
					for n := len(pending) - 1; n >= 0; n-- {
						if pendingAt[n] >= i {
							pending[n].placed = false
							pending = append(pending[:n], pending[n+1:]...)
							pendingAt = append(pendingAt[:n], pendingAt[n+1:]...)
						}
					}
					break fill
				}
				// No break opportunity: overflow-wrap may break before
				// the character that does not fit.
				if it.st.breakWord() && (it.kind == itSpace || it.kind == itText && utf8.RuneCountInString(it.text) == 1) {
					break fill
				}
				// Nor after the last character of text that it breaks,
				// before content that it does not.
				for n := len(li) - 1; n >= 0 && !it.st.breakWord(); n-- {
					if p := &items[li[n]]; p.kind != itOpen && p.kind != itClose {
						if p.kind == itText && p.st.breakWord() {
							break fill
						}
						break
					}
				}
			}
			if it.kind == itText && width+it.w+cloneEnd > avail+0.01 && it.st.breakWord() && utf8.RuneCountInString(it.text) > 1 {
				// No break opportunity: split the word at the last
				// grapheme cluster that fits.
				room := avail - width - cloneEnd
				cut := 0
				starts := clusterStarts(it.text)
				for _, j := range starts {
					if j > 0 {
						// Shaped as in the whole word.
						head := *it
						head.text = it.text[:j]
						head.ctx.Post, head.ctx.SamePost = it.text[j:]+it.ctx.Post, false
						if l.contextWidth(&head) > room+0.01 {
							break
						}
					}
					cut = j
				}
				if cut == 0 && !content {
					cut = len(it.text)
					if len(starts) > 1 {
						cut = starts[1]
					}
				}
				if cut > 0 {
					// The pieces keep the shaping of the whole word.
					rest := *it
					rest.text = it.text[cut:]
					rest.ctx.Pre, rest.ctx.SamePre = it.ctx.Pre+it.text[:cut], false
					rest.w = l.contextWidth(&rest)
					it.text = it.text[:cut]
					it.ctx.Post, it.ctx.SamePost = rest.text+it.ctx.Post, false
					it.w = l.contextWidth(it)
					it.breakAfter = true
					items = append(items[:i+1], append([]item{rest}, items[i+1:]...)...)
				} else if content {
					break fill
				}
			}
			li = append(li, i)
			width += it.w
			switch it.kind {
			case itOpen:
				cloneEnd += it.box.cloneClose
			case itClose:
				cloneEnd -= it.box.cloneClose
			}
			if !it.collapsible && it.hang == 0 && !(it.kind == itOpen && it.w == 0) {
				solid = width
				if width > avail {
					solid -= it.endPunct()
				}
			}
			if it.kind == itText || it.w != 0 {
				endLS = trailSpacing(it)
			}
			if !content && first && it.kind == itText && !openEdges(items, li) {
				// Punctuation that hangs at the start of the first line
				// takes no room in it.
				hung = l.startHang(it)
				avail += hung
			}
			if it.kind == itText || it.kind == itAtomic || it.kind == itSpace && !it.collapsible {
				content = true
			}
			hyphOK := it.shy && (b.st.HyphLines == 0 || hyphRun < b.st.HyphLines-1)
			hyphFits := hyphOK && width+cloneEnd+l.hyphenWidth(items, i) <= avail-cut+0.01
			if it.breakAfter || hyphFits && it.st.WordBreak != "auto-phrase" {
				lastBreak = len(li) - 1
			} else if it.kind == itClose && lastBreak == len(li)-2 && !it.shy {
				// The end of an inline box right at a break opportunity
				// stays on the line before it.
				lastBreak = len(li) - 1
			} else if it.keepBreak && (keepAllOK || it.st.WordBreak != "keep-all") && (lastKeep < 0 || it.avoid <= keepAvoid) {
				lastKeep, keepAvoid = len(li)-1, it.avoid
			} else if hyphOK && (lastShy < 0 || hyphFits) {
				// Without other break opportunities, the line breaks
				// there even though the hyphen does not fit. With
				// auto-phrase only then, after the last that fits.
				lastShy = len(li) - 1
			}
			i++
		}
		if (!content && !forced && i < len(items) || solid > avail+0.01 || overHyphen) && fl != nil && (x0 > b.x || x1 < b.x+b.w) && len(li) > 0 {
			if n, ok := l.ellipsisBesideFloats(b, items, li, avail); ok {
				// The last line before the clamp point stays beside the
				// floats with only the block ellipsis, which fits there.
				if n < len(li) {
					i, li = li[n], li[:n]
				}
				ellOnly = true
			} else if ny := fl.lineNextY(y, tryH); ny > y && !b.st.NoWrap {
				// Nothing fits beside the floats: go below them. Lines
				// that do not wrap stay, and overflow.
				y = ny
				continue
			}
		}
		if len(li) == 0 && i == pos && !ellOnly {
			i++ // safety: always advance
		}
		pos = i
		lx := x0 + indent
		if b.st.Direction == "rtl" {
			lx = x0 // the indent is on the right
		}
		// The ::first-line box takes part in the vertical alignment of
		// the first line.
		l.lineWrap = nil
		l.ellLine = ellOnly
		if fls != nil && len(b.lines) == 0 && fls.VAlign != "" && fls.VAlign != "baseline" {
			l.lineWrap = &Box{kind: kInline, st: fls, parent: b}
		}
		ellW := 0.0 // the room kept for a block ellipsis
		firstFL := fls != nil && len(b.lines) == 0
		var flsOf *Style // ::first-line, for the first line
		if firstFL {
			flsOf = fls
		}
		l.trimRubyEnd(items, li, b.st.Direction == "rtl")
		trimLineEnd(items, li, avail-cloneEnd)
		fit := 0.0 // the text-fit factor of the line, 0 when none
		if fs != nil {
			f := fs.fixed
			if fs.fixed == 0 {
				f = l.lineFactor(fs, b, items, li, avail-hung, forced || pos >= len(items), flsOf)
			}
			if fs.collect {
				if f > 0 && (fs.least == 0 || f < fs.least) {
					fs.least = f
				}
			} else if f > 0 && (f < 0.999 || f > 1.001) {
				fit = f
			}
		}
		finish := func() *line {
			if fs != nil && fs.collect {
				return nil // only the factor of the line matters in the first pass
			}
			lineItems, lineFLS := items, fls
			if fit != 0 {
				// text-fit scales the font sizes of the line.
				if si := l.fitItems(b, flsOf, fit); len(si) == len(items) {
					for _, k := range li {
						if items[k].tab {
							si[k].w = items[k].w
						}
					}
					defer scaleInline(b, fit)()
					lineItems = si
					if fls != nil {
						lineFLS = scaledStyle(fls, fit)
					}
				}
			}
			if firstFL {
				// The strut of the first line has the font and line
				// height of ::first-line.
				old := b.st
				bs := *old
				inheritFirstLine(&bs, old, old, lineFLS)
				b.st = &bs
				defer func() { b.st = old }()
			}
			lineItems, lineLi, lineStack := l.cloneEdges(lineItems, li, stack)
			return l.finishLine(b, lineItems, lineLi, lineStack, lx, avail-hung-ellW, y, forced || pos >= len(items), first)
		}
		ln := finish()
		l.lineWrap, l.ellLine = nil, false
		// Beside a float with shape-outside the room changes with the
		// height of the line, both ways: a line laid out again in less
		// room can come out lower and have more.
		shapedRetry := fl.shaped() && ln != nil && math.Abs(ln.h-tryH) > 0.01 && retries < 4
		if ln != nil && (ln.h > tryH+0.01 || shapedRetry) && fl != nil && len(fl.list) > 0 {
			// The line is taller than was thought: if the floats leave
			// less room over its height, lay it out again in that room.
			nx0, nx1 := fl.lineSpace(y, ln.h, b.x, b.x+b.w)
			if nx0 > x0+0.01 || nx1 < x1-0.01 || shapedRetry && (nx0 < x0-0.01 || nx1 > x1+0.01) {
				tryH = ln.h
				retries++
				pos = start
				continue
			}
		}
		clampStop := false
		if ln != nil {
			ln.x0, ln.x1 = x0, x1
			if l.clamp != nil && !l.clamp.done {
				keep, stop := l.clampLine(b, ln, items[pos:])
				if !keep {
					// The line does not fit: it and what follows are hidden.
					// So do the floats that moved it down.
					y = lineTop
					l.hideItems(b, items[start:], b.x, y, fl)
					pos = start
					break
				}
				clampStop = stop
				if stop && l.balanceEll > 0 {
					shown = l.shownLeft(items, li, avail-cut, l.balanceEll)
				}
				if c := l.clamp; stop && b.st.Clamp.Ellipsis != "" && (c.contentAfter || followedByContent(b, c.box)) {
					// The content that the block ellipsis displaces is
					// not in the line: without it the line can be less
					// tall, and with none left it has only its strut. A
					// justified line is justified with the ellipsis.
					ew := l.textWidth(b.st, l.font(b.st), b.st.Clamp.Ellipsis)
					end := len(items) - l.shownLeft(items, li, avail-cut, ew-l.ellipsisHang(b.st, b.st.Clamp.Ellipsis))
					n := 0
					for n < len(li) && li[n] < end {
						n++
					}
					// The white space that would hang at its end goes.
					for n > 0 {
						if it := &items[li[n-1]]; (it.kind == itSpace || it.kind == itText) && (it.collapsible || it.hang != 0) {
							n--
							continue
						}
						break
					}
					if n < len(li) || b.st.TextAlign == "justify" && len(li) > 0 {
						if n < len(li) {
							li, pos = li[:n], li[n]
						}
						l.ellLine = true
						if b.st.TextAlign == "justify" {
							ellW = ew
						}
						nl := finish()
						if nl.rtl && ellW > 0 {
							shiftFrags(nl, ellW) // the ellipsis is on the left
						}
						l.ellLine, ellW = false, 0
						nl.x0, nl.x1 = x0, x1
						if c.last == ln {
							c.last = nl
						}
						ln = nl
					}
				}
			}
		}
		tryH, retries = strutH, 0
		first, afterForced = false, forced
		if endsHyphen(items, li) && !forced && pos < len(items) {
			hyphRun++
		} else {
			hyphRun = 0
		}
		if later != nil {
			if len(later) == len(items) {
				items = later
			}
			later = nil
		}
		if !forced && pos < len(items) {
			l.carryHyphen(items, li, pos)
		}
		// Update the stack of open inline boxes.
		for _, k := range li {
			switch items[k].kind {
			case itOpen:
				stack = append(stack, items[k].box)
			case itClose:
				for s := len(stack) - 1; s >= 0; s-- {
					if stack[s] == items[k].box {
						stack = append(stack[:s], stack[s+1:]...)
						break
					}
				}
			}
		}
		if ln != nil {
			if len(b.lines) == 0 {
				ln.firstLine = fls
				l.alignLetter(b, ln, items[start:pos], fl)
			}
			b.lines = append(b.lines, ln)
			for _, k := range li {
				if it := items[k]; it.kind == itAbs {
					// For one below the line: as high as this one.
					it.box.staticLineH = ln.h
				}
			}
			y += ln.h
			lineTop = y
			for _, k := range below {
				k.staticY = y
			}
		}
		if clampStop {
			for _, k := range pending {
				hideClamped(k, false)
			}
			l.hideItems(b, items[pos:], b.x, y, fl)
			break
		}
		for _, k := range pending {
			placeFloat(k, y)
		}
		pending, pendingAt = nil, nil
		// A break with clear puts the next line below the floats.
		for _, k := range li {
			if it := items[k]; it.kind == itBreak && it.box != nil && it.box.st.Clear != "none" && fl != nil {
				cy := fl.clearY(it.box.st.Clear)
				if cy > y {
					y = cy
				}
				if ln != nil {
					if !ln.cleared || cy > ln.clearY {
						ln.clearY = cy
					}
					ln.cleared = true
				}
			}
		}
	}
	l.inlineLeft = len(items) - pos
	if shown >= 0 {
		l.inlineLeft = shown
	}
	l.decoInsets(b)
	markLineEdges(b)
	return y
}

// cloneEdges gives the line li of items the edges of the inline boxes
// with box-decoration-break: clone that do not start or end on it: those
// open at its start, in stack, get open items and those open at its end
// close items, with the widths of their margins, borders and padding.
// Boxes outside them get empty ones, so that they nest; stack keeps the
// boxes before them.
func (l *layouter) cloneEdges(items []item, li []int, stack []*Box) ([]item, []int, []*Box) {
	end := append([]*Box{}, stack...)
	for _, k := range li {
		switch items[k].kind {
		case itOpen:
			end = append(end, items[k].box)
		case itClose:
			if i := slices.Index(end, items[k].box); i >= 0 {
				end = slices.Delete(end, i, i+1)
			}
		}
	}
	clone := func(k *Box) bool { return k.cloneOpen+k.cloneClose != 0 }
	s := slices.IndexFunc(stack, clone)
	e := slices.IndexFunc(end, clone)
	if s < 0 && e < 0 {
		return items, li, stack
	}
	items = slices.Clip(items)
	var nli []int
	if s >= 0 {
		for _, k := range stack[s:] {
			items = append(items, item{kind: itOpen, box: k, st: k.st, font: l.font(k.st), w: k.cloneOpen, synthetic: !clone(k)})
			nli = append(nli, len(items)-1)
		}
		stack = stack[:s]
	}
	nli = append(nli, li...)
	if e >= 0 {
		for n := len(end) - 1; n >= e; n-- {
			k := end[n]
			items = append(items, item{kind: itClose, box: k, st: k.st, font: l.font(k.st), w: k.cloneClose, synthetic: !clone(k)})
			nli = append(nli, len(items)-1)
		}
	}
	return items, nli, stack
}

// nextText returns the text item that follows item n, past inline box
// edges, or nil.
func nextText(items []item, n int) *item {
	for k := n + 1; k < len(items); k++ {
		switch it := &items[k]; it.kind {
		case itOpen, itClose:
			continue
		case itText:
			return it
		}
		break
	}
	return nil
}

func langOf(st *Style) string { return strings.ToLower(st.fx.lang) }

// hyphenSpelling returns the hyphen of a line that breaks at the soft
// hyphen after item n, with the changes that the spelling of its language
// makes before it: the number of bytes of the item that go, and the
// letters that the hyphen comes after. Hungarian writes the long
// consonants of digraphs, as ssz, in full on both sides; Dutch undoes the
// doubled vowel of a diminutive, as in cafeetje, café-tje.
func hyphenSpelling(items []item, n int, hyphen string) (int, string) {
	it := &items[n]
	lang := langOf(it.st)
	hu := strings.HasPrefix(lang, "hu")
	nl := lang == "nl" || strings.HasPrefix(lang, "nl-")
	if !hu && !nl {
		return 0, hyphen
	}
	next := nextText(items, n)
	if next == nil {
		return 0, hyphen
	}
	a, _ := utf8.DecodeLastRuneInString(it.text)
	rs := []rune(next.text)
	if nl {
		// The word may be in several items, split at its other hyphens.
		word := it.text
		for k := n - 1; k >= 0; k-- {
			if p := &items[k]; p.kind == itText {
				word = p.text + word
			} else if p.kind != itOpen && p.kind != itClose {
				break
			}
		}
		if i := strings.LastIndexFunc(word, func(r rune) bool { return !unicode.IsLetter(r) }); i >= 0 {
			word = word[i+1:]
		}
		if !strings.HasSuffix(word, it.text) || !dutchDiminutive(word, next.text) {
			return 0, hyphen
		}
		if a == 'e' || a == 'E' {
			e := "é"
			if a == 'E' {
				e = "É"
			}
			return 2, e + hyphen
		}
		return 1, hyphen
	}
	if len(rs) < 2 || unicode.ToLower(rs[0]) != unicode.ToLower(a) {
		return 0, hyphen
	}
	switch strings.ToLower(string(rs[:2])) {
	case "cs", "dz", "gy", "ly", "ny", "sz", "ty", "zs":
		return 0, string(rs[1]) + hyphen
	}
	return 0, hyphen
}

// hyphenWidth returns the room that a line that breaks at the soft hyphen
// after item n takes for the hyphen, with what the spelling changes.
func (l *layouter) hyphenWidth(items []item, n int) float64 {
	it := &items[n]
	cut, h := hyphenSpelling(items, n, hyphenChar(it.st))
	if cut > 0 {
		return l.textWidth(it.st, it.font, it.text[:len(it.text)-cut]+h) - it.w - it.st.LetterSpacing
	}
	return l.textWidth(it.st, it.font, h) - it.st.LetterSpacing
}

// carryHyphen changes the start of the line at pos after the line li
// that breaks at a hyphen, as the spelling of Pinyin has it: an
// apostrophe after a soft hyphen goes, and a hyphen is written again.
func (l *layouter) carryHyphen(items []item, li []int, pos int) {
	var last *item
	for n := len(li) - 1; n >= 0; n-- {
		it := &items[li[n]]
		if it.kind == itClose || it.kind == itOpen || it.kind == itAbs || it.kind == itFloat || it.collapsible || it.hang != 0 {
			continue
		}
		if it.kind == itText {
			last = it
		}
		break
	}
	if last == nil || !strings.HasPrefix(langOf(last.st), "zh-latn") {
		return
	}
	next := nextText(items, pos-1)
	if next == nil {
		return
	}
	r, _ := utf8.DecodeLastRuneInString(last.text)
	switch {
	case last.shy:
		t := strings.TrimPrefix(strings.TrimPrefix(next.text, "\u2019"), "'")
		if t == next.text || t == "" {
			return
		}
		next.text = t
	case r == '-' || r == 0x2010:
		next.text = string(r) + next.text
	default:
		return
	}
	next.w = l.contextWidth(next)
}

// endsHyphen tells whether the line li of items ends at a soft hyphen.
func endsHyphen(items []item, li []int) bool {
	for n := len(li) - 1; n >= 0; n-- {
		it := &items[li[n]]
		switch {
		case it.kind == itClose || it.kind == itOpen || it.kind == itAbs || it.kind == itFloat || it.collapsible || it.hang != 0:
			continue
		case it.kind == itText:
			return it.shy
		}
		return false
	}
	return false
}

// hangOpen tells whether r may hang at the start of the first line with
// hanging-punctuation: first, hangClose at the end of the last line with
// last, and hangStop at the end of a line with force-end or allow-end.
func hangOpen(r rune) bool {
	return unicode.In(r, unicode.Ps, unicode.Pi, unicode.Pf) || r == 0x27 || r == 0x22
}

func hangClose(r rune) bool {
	return unicode.In(r, unicode.Pe, unicode.Pi, unicode.Pf) || r == 0x27 || r == 0x22
}

func hangStop(r rune) bool {
	switch r {
	case ',', '.', 0x060c, 0x06d4, 0x3001, 0x3002, 0xff0c, 0xff0e, 0xfe50, 0xfe51, 0xfe52, 0xff61, 0xff64:
		return true
	}
	return false
}

// startHang is the width of the punctuation at the start of the text item
// it that hangs at the start of the first line.
func (l *layouter) startHang(it *item) float64 {
	r, n := utf8.DecodeRuneInString(it.text)
	// The ideographic space that indents a paragraph hangs too.
	if it.st.HangPunct&hangFirst == 0 || n == 0 || !hangOpen(r) && r != 0x3000 {
		return 0
	}
	return l.textWidth(it.st, it.font, it.text[:n])
}

// endHang is the width of the punctuation at the end of the text item it
// that hangs at the end of a line, the last of the block when blockEnd.
// Without overflow, a stop that only may hang (allow-end) does not.
func (l *layouter) endHang(it *item, blockEnd, overflow bool) float64 {
	r, n := utf8.DecodeLastRuneInString(it.text)
	if n == 0 {
		return 0
	}
	hp := it.st.HangPunct
	if hp&hangLast != 0 && blockEnd && hangClose(r) || hangStop(r) && (hp&hangForceEnd != 0 || hp&hangAllowEnd != 0 && overflow) {
		return l.textWidth(it.st, it.font, it.text[len(it.text)-n:])
	}
	return 0
}

// shrinksToFit tells whether the content from item i up to the next
// break opportunity fits in room after w when the negative margins of
// the inline boxes that end in it pull its end back in.
func shrinksToFit(items []item, i int, w, room float64) bool {
	neg := false
	for j := i; j < len(items); j++ {
		it := &items[j]
		if it.kind == itBreak || it.kind == itFloat || j > i && it.kind == itSpace {
			break
		}
		w += it.w
		neg = neg || it.w < 0
		if it.breakAfter {
			for j++; j < len(items) && items[j].kind == itClose; j++ {
				w += items[j].w
				neg = neg || items[j].w < 0
			}
			break
		}
	}
	return neg && w <= room
}

// edgeAfter tells whether the end edge of an inline box with borders or
// padding follows item i, after white space that collapses: the
// punctuation of i does not hang past it.
func edgeAfter(items []item, i int) bool {
	for _, it := range items[i+1:] {
		switch {
		case it.kind == itClose && it.box != nil && it.box.b[1]+it.box.p[1]+it.box.b[3]+it.box.p[3] > 0:
			return true
		case it.kind == itClose, it.kind == itOpen && it.w == 0, it.kind == itSpace && it.collapsible:
			continue
		}
		return false
	}
	return false
}

// restEmpty tells whether the items have no content: the line that ends
// before them is the last of the block.
func restEmpty(items []item) bool {
	for _, it := range items {
		switch it.kind {
		case itClose, itAbs, itFloat:
		case itSpace:
			if !it.collapsible {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// wordSeparator tells whether r separates words for justification, as
// the space does.
func wordSeparator(r rune) bool {
	switch r {
	case ' ', 0x00a0, 0x1361, 0x10100, 0x10101, 0x1039f, 0x1091f:
		return true
	}
	return false
}

// justifyAfter tells whether justification may add room after the cluster
// c of text with style st: after a word separator or, with
// inter-character, after any character but one of a cursive script.
func justifyAfter(c string, st *Style) bool {
	r, _ := utf8.DecodeLastRuneInString(c)
	switch st.TextJustify {
	case "none":
		return false
	case "inter-character":
		return !Cursive(r)
	}
	return wordSeparator(r) || st.TextJustify != "inter-word" && cjkJustify(r)
}

// cjkJustify tells whether text-justify: auto justifies after r: the
// Chinese and Japanese characters, which are not written with spaces
// between words.
func cjkJustify(r rune) bool {
	return isCJK(r) && !(r >= 0xAC00 && r <= 0xD7AF)
}

// justifyClusters splits the text s with style st where justification
// may add room: after word separators, and with inter-character between
// characters, but not inside a run of cursive ones.
func justifyClusters(s string, st *Style) []string {
	ic := st.TextJustify == "inter-character"
	cjk := st.TextJustify != "inter-word" && st.TextJustify != "none"
	var cl []string
	start := 0
	prev := rune(-1)
	for i, r := range s {
		if i > 0 && !isMark(r) && !Conjoined(prev, r) && (ic && !(Cursive(prev) && Cursive(r)) || wordSeparator(prev) || cjk && cjkJustify(prev)) {
			cl = append(cl, s[start:i])
			start = i
		}
		prev = r
	}
	if start < len(s) {
		cl = append(cl, s[start:])
	}
	return cl
}

// justifyGaps is the number of justification opportunities after the
// item: after a space unless text-justify is none, and with
// inter-character after each character and atomic box, but not after the
// last of the line. With ic, as in ruby, every character is one.
func justifyGaps(it *item, lastOfLine, ic bool) int {
	n := 0
	switch it.kind {
	case itSpace:
		if it.st.TextJustify != "none" && !it.autospace {
			n = 1
		}
	case itText:
		st := interChar(it.st, ic)
		for _, c := range justifyClusters(it.text, st) {
			if justifyAfter(c, st) {
				n++
			}
		}
		if lastOfLine && n > 0 && !justifyAfter(it.text, st) {
			return n // the last character takes no room after it anyway
		}
	case itAtomic:
		if ic || it.box != nil && it.box.parent != nil && it.box.parent.st.TextJustify == "inter-character" {
			n = 1
		}
	}
	if lastOfLine && n > 0 {
		n--
	}
	return n
}

// interChar returns st, with text-justify: inter-character when ic.
func interChar(st *Style, ic bool) *Style {
	if !ic || st.TextJustify == "inter-character" || st.TextJustify == "none" {
		return st
	}
	c := *st
	c.TextJustify = "inter-character"
	return &c
}

// trailSpacing is the letter-spacing after the last character of the
// item, which is left out at the end of a line.
func trailSpacing(it *item) float64 {
	if it.kind != itText || it.st.LetterSpacing == 0 || spacedRunes(it.text) == 0 {
		return 0
	}
	return it.st.LetterSpacing
}

// seq returns 0 to n-1.
func seq(n int) []int {
	s := make([]int, n)
	for i := range s {
		s[i] = i
	}
	return s
}

// openEdges tells whether one of the inline boxes that start among the
// items li has a margin, border or padding at its start: the line is not
// empty then (CSS 2 9.4.2).
func openEdges(items []item, li []int) bool {
	for _, k := range li {
		if it := items[k]; it.kind == itOpen && it.box != nil {
			s := 3
			if it.box.st.Direction == "rtl" {
				s = 1
			}
			if bx := it.box; bx.b[s]+bx.p[s] > 0 || bx.m[s] != 0 {
				return true
			}
		}
	}
	return false
}

// hideRubyAtEnd hides the annotations of the ruby column at the end of
// the line li that are the same as its base without the white space at
// its end, see rubyEndHide, and shows them in the other columns.
func (l *layouter) hideRubyAtEnd(items []item, li []int) {
	var end *Box
	for n := len(li) - 1; n >= 0; n-- {
		it := &items[li[n]]
		if it.kind == itClose || it.kind == itOpen || it.kind == itAbs || it.collapsible {
			continue
		}
		if it.kind == itAtomic && it.box.rubyCol {
			end = it.box
		}
		break
	}
	for _, k := range li {
		c := items[k].box
		if items[k].kind != itAtomic || !c.rubyCol || c.rubyAtEnd == (c == end) {
			continue
		}
		if slices.ContainsFunc(c.kids[1:], func(a *Box) bool { return a.rubyEndHide != nil }) {
			c.rubyAtEnd = c == end
			l.layoutRubyColumn(c)
		}
	}
}

// finishLine aligns the items li of a line and makes its fragments.
func (l *layouter) finishLine(b *Box, items []item, li []int, stack []*Box, x0, avail, y float64, last, first bool) *line {
	l.hideRubyAtEnd(items, li)
	// Collapsible spaces at the end of the line go, also before the ends
	// of inline boxes; preserved white space and other space separators
	// there hang: they are drawn but do not count for the alignment, or
	// only as far as they fit.
	trailing := map[int]bool{}
	hanging := map[int]bool{}
	forcedEnd := last // the end of the block counts as a forced break
	condW, hangW := 0.0, 0.0
	var others []int // other space separators before white space that hangs conditionally
trail:
	for n := len(li) - 1; n >= 0; n-- {
		it := &items[li[n]]
		switch {
		case it.kind == itClose || it.kind == itOpen || it.kind == itAbs:
		case it.kind == itBreak:
			forcedEnd = true
		case it.collapsible && len(hanging) == 0:
			trailing[li[n]] = true
		case it.hang != 0 || it.collapsible:
			// A collapsible space before preserved ones hangs with them.
			hanging[li[n]] = true
			hangW += it.w
			if it.hang == hangOther && condW > 0 {
				others = append(others, li[n])
			}
			if it.hang == hangOther {
				// An other space separator of collapsible white space
				// hangs unconditionally: the spaces before it are not
				// at a forced break.
				forcedEnd = false
			} else if it.hang != hangAlways || forcedEnd {
				condW += it.w
			}
		default:
			break trail
		}
	}
	// Other space separators before white space that hangs conditionally
	// hang only when none of that fits: otherwise they take room.
	if len(others) > 0 {
		w := 0.0
		for _, k := range li {
			if !trailing[k] && !hanging[k] || slices.Contains(others, k) {
				w += items[k].w
			}
		}
		if w < avail-0.01 {
			for _, k := range others {
				delete(hanging, k)
				hangW -= items[k].w
			}
		} else {
			condW = 0 // it starts past the end of the line
		}
	}
	// A line that breaks at a soft hyphen ends with a hyphen.
	hyphenAt, hyphen, hyphenW, hyphenCut := -1, "", 0.0, 0
	if !last {
		for n := len(li) - 1; n >= 0; n-- {
			it := &items[li[n]]
			if it.kind == itClose || it.kind == itOpen || it.kind == itAbs || it.kind == itFloat || trailing[li[n]] || hanging[li[n]] {
				continue
			}
			if it.kind == itText && it.shy {
				hyphenCut, hyphen = hyphenSpelling(items, li[n], hyphenChar(it.st))
				hyphenAt = li[n]
				hyphenW = l.textWidth(it.st, it.font, hyphen)
				if hyphenCut > 0 {
					// What it takes, less what goes.
					hyphenW = l.textWidth(it.st, it.font, it.text[:len(it.text)-hyphenCut]+hyphen) - it.w
				}
			}
			break
		}
	}
	// The hyphen of a soft hyphen in an inline box of its own has the style
	// of that box and is drawn in it.
	var hyphenSt *Style
	var hyphenBox *Box
	if hyphenAt >= 0 {
		if sh, sb := items[hyphenAt].shySt, items[hyphenAt].shyBox; sb != nil && slices.ContainsFunc(li, func(k int) bool { return k > hyphenAt && items[k].kind == itClose && items[k].box == sb }) {
			hyphenSt, hyphenBox, hyphen, hyphenCut = sh, sb, hyphenChar(sh), 0
			hyphenW = l.textWidth(sh, l.font(sh), hyphen)
		}
	}
	hasContent := false
	for _, k := range li {
		it := &items[k]
		switch it.kind {
		case itText, itAtomic, itBreak:
			hasContent = true
		case itSpace:
			if !it.collapsible {
				hasContent = true
			}
		case itOpen, itClose:
			// Margins, borders or padding make an empty inline count.
			if it.box.b[1]+it.box.b[3]+it.box.p[1]+it.box.p[3] > 0 || it.box.m[1] != 0 || it.box.m[3] != 0 {
				hasContent = true
			}
		}
	}
	if !hasContent && !l.ellLine {
		// The inline boxes that start on the empty line are at its start,
		// as containing blocks of absolute boxes in them.
		at := x0
		if b.st.Direction == "rtl" {
			at = x0 + avail
		}
		for _, k := range li {
			if it := items[k]; it.kind == itOpen && it.box != nil {
				it.box.spanRects = append(it.box.spanRects, Rect{at, y, 0, 0})
				it.box.spanSt = append(it.box.spanSt, nil)
			}
		}
		return nil
	}
	// Vertical metrics.
	f := l.font(b.st)
	half := func(st *Style, f Font) (float64, float64) {
		a, d := b.fontExtent(f)
		lh := st.lineHeightPx(f.LineHeight())
		hl := (lh - (a + d)) / 2
		return a + hl, d + hl
	}
	// The line height calculation quirk: in quirks mode, the root
	// inline box and inline boxes without vertical borders, padding and
	// margins that have no text of their own on the line have a line
	// height of 0. A line with a block ellipsis has text: the ellipsis. A
	// line break has the line height of its own style, when it does not
	// inherit it or the line has nothing else.
	zeroLH, onlyBreak := false, false
	var withText map[*Box]bool // the boxes with text, nil for the root
	if l.quirks && !l.ellLine {
		zeroLH, onlyBreak = true, true
		withText = map[*Box]bool{}
		var open []*Box
		if l.lineWrap != nil {
			open = append(open, l.lineWrap)
		}
		open = append(open, stack...)
		for _, k := range li {
			switch it := items[k]; {
			case it.kind == itOpen:
				open = append(open, it.box)
			case it.kind == itClose:
				if len(open) > 0 {
					open = open[:len(open)-1]
				}
			case it.kind == itAtomic:
				onlyBreak = false
			case it.kind == itText || it.kind == itBreak && it.box == nil || it.kind == itSpace && !it.collapsible:
				onlyBreak = false
				var in *Box
				if len(open) > 0 {
					in = open[len(open)-1]
				}
				withText[in] = true
			}
		}
	}
	boxHalf := func(k *Box, f Font) (float64, float64) {
		if zeroLH && !withText[k] && (k == nil || k.b[0]+k.b[2]+k.p[0]+k.p[2] == 0 && k.m[0] == 0 && k.m[2] == 0) {
			a, d := b.fontExtent(f)
			return (a - d) / 2, (d - a) / 2
		}
		if k == nil {
			return half(b.st, f)
		}
		return half(k.st, f)
	}
	above, below := boxHalf(nil, f)
	type openBox struct {
		box   *Box
		shift float64
		dx    float64
		dy    float64
	}
	parentStyle := func(st []openBox) *Style {
		if len(st) == 0 {
			return b.st
		}
		return st[len(st)-1].box.st
	}
	// placedShift is the shift of inline boxes aligned with the top or
	// bottom of the line, once the line is measured.
	placedShift := map[*Box]float64{}
	push := func(os []openBox, k *Box) []openBox {
		ps := parentStyle(os)
		s := valignShift(k.st, ps)
		if v, ok := placedShift[k]; ok {
			// Aligned with the top or bottom of the line.
			return append(os, openBox{box: k, shift: v})
		}
		switch k.st.VAlign {
		case "text-top":
			// The top of the box, leading included, at the top of the
			// parent's text.
			a, _ := half(k.st, l.font(k.st))
			pa, _ := b.fontExtent(l.font(ps))
			s += a - pa
		case "middle":
			// The middle of the box, leading included, half the x-height
			// of the parent above its baseline.
			a, d := half(k.st, l.font(k.st))
			s += (a-d)/2 - l.halfXHeight(ps)
		case "text-bottom":
			_, d := half(k.st, l.font(k.st))
			_, pd := b.fontExtent(l.font(ps))
			s += pd - d
		case "central", "ideographic", "mathematical", "hanging":
			// That baseline of the box on that of its parent.
			s += b.baselinePos(l.font(k.st), k.st.FontSize, k.st.VAlign) - b.baselinePos(l.font(ps), ps.FontSize, k.st.VAlign)
		}
		var dx, dy float64
		if len(os) > 0 {
			s += os[len(os)-1].shift
			dx, dy = os[len(os)-1].dx, os[len(os)-1].dy
		}
		rx, ry := relativeOffset(k.st, b.w, b.cssHeight, b.st.Direction == "rtl")
		return append(os, openBox{box: k, shift: s, dx: dx + rx, dy: dy + ry})
	}
	var os []openBox
	wrap := l.lineWrap
	if wrap != nil {
		os = push(os, wrap)
	}
	for _, k := range stack {
		os = push(os, k)
	}
	curShift := func() float64 {
		if len(os) == 0 {
			return 0
		}
		return os[len(os)-1].shift
	}
	// lineEdge tells boxes aligned with the line box apart: "top",
	// "center" (baseline-shift: center) or "bottom", else "".
	lineEdge := func(st *Style) string {
		switch st.VAlign {
		case "top", "center", "bottom":
			return st.VAlign
		}
		return ""
	}
	type deferred struct {
		k    int
		edge string
	}
	var tops []deferred
	atomicBase := func(k *Box) float64 {
		mb := k.marginBox()
		// A baseline of its own, from the over side of the line.
		own := func(base float64) float64 {
			if b.mirror {
				return mb.Bottom() - base
			}
			return base - mb.Y
		}
		// Without one, it has its baseline at its under side, or in the
		// middle for the central baseline.
		synth := mb.H
		if b.central {
			synth = mb.H - math.Floor(mb.H/2)
		}
		if (k.kind == kGrid || k.kind == kTable) && k.hasBase {
			// An inline grid or table lines up its first baseline.
			return own(k.baseline)
		}
		if y, ok := l.fieldBaseline(k); ok {
			// A text field lines up the text it shows.
			return y - mb.Y - b.alphaShift(l.font(k.st))
		}
		if k.kind != kReplaced && k.hasBase {
			if k.st.Overflow != "visible" {
				// The last line, unless the box clips it: then its
				// bottom margin edge, as always with size containment,
				// whose content does not size the box it may fit in.
				if lb := own(k.lastBase); lb <= mb.H-k.m[2] && k.st.ContainSize&2 == 0 {
					return min(lb, mb.H)
				}
				return synth
			}
			return own(k.lastBase)
		}
		return synth
	}
	// An inline box aligned with the top, center or bottom of the line
	// is measured on its own, from its baseline, in subA and subD.
	type subtree struct {
		box        *Box
		edge       string
		above, bel float64
	}
	// Such boxes nest: one inside another is measured on its own too.
	var subs []subtree
	type detach struct {
		depth      int // in os
		subA, subD float64
	}
	var det []detach
	grow := func(a, d float64) {
		if n := len(det) - 1; n >= 0 {
			det[n].subA, det[n].subD = max(det[n].subA, a), max(det[n].subD, d)
		} else {
			above, below = max(above, a), max(below, d)
		}
	}
	if !hasContent {
		// A line whose content a block ellipsis displaced has only the
		// strut of the root inline box, which the ellipsis is in: the
		// inline boxes it interrupts do not count (css-overflow-4 4.2).
		grow = func(a, d float64) {}
	}
	startDetach := func(depth int) {
		os[depth].shift = 0
		det = append(det, detach{depth, math.Inf(-1), math.Inf(-1)})
	}
	endDetach := func() {
		d := det[len(det)-1]
		det = det[:len(det)-1]
		bx := os[d.depth].box
		subs = append(subs, subtree{bx, lineEdge(bx.st), d.subA, d.subD})
	}
	if wrap != nil && lineEdge(wrap.st) != "" {
		startDetach(0)
	}
	// How far the content of the line reaches up from the baseline,
	// leading left out, and how far down without ruby annotations under
	// it: an annotation that sticks out under the line can take the
	// leading over the content of the next line, see rubyUnder.
	inkA, plainD := math.Inf(-1), below
	measured := !zeroLH
	ink := func(a, d float64) {
		if len(det) == 0 {
			inkA, plainD = max(inkA, a), max(plainD, d)
		} else {
			measured = false
		}
	}
	if a, _ := b.fontExtent(f); measured {
		inkA = a
	}
	for _, sb := range os {
		a, d := boxHalf(sb.box, l.font(sb.box.st))
		grow(a-sb.shift, d+sb.shift)
		fa, _ := b.fontExtent(l.font(sb.box.st))
		ink(fa-sb.shift, d+sb.shift)
	}
	for _, k := range li {
		it := &items[k]
		switch it.kind {
		case itText, itSpace:
			if trailing[k] {
				continue
			}
			a, d := half(it.st, it.font)
			fa, _ := b.fontExtent(it.font)
			if fm, ok := it.font.(FallbackMetrics); ok && it.st.normalLine() {
				as := b.alphaShift(it.font)
				a, d = fm.TextExtent(it.text, a+as, d-as)
				a, d = a-as, d+as
				fa = a
			}
			s := curShift()
			grow(a-s, d+s)
			ink(fa-s, d+s)
			if it.kind == itText && it.st.EmphStyle != "" {
				// The line holds the emphasis marks, as it would ruby.
				ea, ed := l.emphExtent(it.st, it.font)
				as := b.alphaShift(it.font)
				grow(ea-as-s, ed+as+s)
				ink(ea-as-s, ed+as+s)
			}
		case itBreak:
			if ps := parentStyle(os); zeroLH && it.box != nil && (onlyBreak || it.box.st.LineHeight != ps.LineHeight || it.box.st.lineFactor != ps.lineFactor || it.box.st.lineZero != ps.lineZero) {
				a, d := half(it.box.st, l.font(it.box.st))
				s := curShift()
				grow(a-s, d+s)
			}
		case itOpen:
			os = push(os, it.box)
			if lineEdge(it.box.st) != "" {
				startDetach(len(os) - 1)
			}
			a, d := boxHalf(it.box, it.font)
			s := curShift()
			grow(a-s, d+s)
			fa, _ := b.fontExtent(it.font)
			ink(fa-s, d+s)
		case itClose:
			if len(os) > 0 {
				if n := len(det) - 1; n >= 0 && det[n].depth == len(os)-1 {
					endDetach()
				}
				os = os[:len(os)-1]
			}
		case itAtomic:
			k2 := it.box
			mb := k2.marginBox()
			ps := parentStyle(os)
			s := curShift() + valignShift(k2.st, ps)
			switch k2.st.VAlign {
			case "top", "center", "bottom":
				tops = append(tops, deferred{k, k2.st.VAlign})
				measured = false
			case "middle":
				c := l.halfXHeight(ps)
				grow(mb.H/2+c-s, mb.H/2-c+s)
				ink(mb.H/2+c-s, mb.H/2-c+s)
			case "text-top":
				pa, _ := b.fontExtent(l.font(ps))
				grow(pa-s, mb.H-pa+s)
				ink(pa-s, mb.H-pa+s)
			case "text-bottom":
				_, pd := b.fontExtent(l.font(ps))
				grow(mb.H-pd-s, pd+s)
				ink(mb.H-pd-s, pd+s)
			default:
				base := atomicBase(k2)
				grow(base-s, mb.H-base+s)
				if k2.rubyCol {
					// The line holds the annotations too.
					grow(base-k2.rubyOver-s, mb.H-base+k2.rubyBelow+s)
					// The top of the base text or of the annotations
					// over it.
					top := k2.m[0] + k2.b[0] + k2.p[0] + k2.rubyReach[0]
					ink(base-top-s, mb.H-base+s)
				} else {
					ink(base-s, mb.H-base+s)
				}
			}
		}
	}
	for len(det) > 0 {
		// Not closed on this line.
		endDetach()
	}
	lineH := above + below
	// A box taller than the line grows it on the side away from the
	// edge it is aligned with, or on both for the center.
	fit := func(h float64, edge string) {
		if h <= lineH {
			return
		}
		switch edge {
		case "top":
			below += h - lineH
		case "center":
			above += (h - lineH) / 2
			below += (h - lineH) / 2
		default:
			above += h - lineH
		}
		lineH = h
	}
	for _, t := range subs {
		fit(t.above+t.bel, t.edge)
	}
	for _, t := range tops {
		fit(items[t.k].box.marginBox().H, t.edge)
	}
	for _, t := range subs {
		switch t.edge {
		case "top":
			placedShift[t.box] = t.above - above
		case "center":
			placedShift[t.box] = (lineH-t.above-t.bel)/2 + t.above - above
		default:
			placedShift[t.box] = lineH - t.bel - above
		}
	}
	if len(subs) > 0 || len(tops) > 0 || math.IsInf(inkA, -1) {
		measured = false
	}
	if n := len(b.lines); measured && n > 0 && !first {
		// The annotations under the previous line that made it taller
		// take the leading over the content of this one (CSS Ruby 1,
		// line spacing: ruby fits between lines in twice the
		// half-leading), as in browsers.
		if up := min(b.lines[n-1].rubyUnder, above-inkA); up > 0 {
			above -= up
			lineH -= up
		}
	}
	baseline := y + above
	ln := &line{y: y, h: lineH, baseline: baseline, rtl: b.st.Direction == "rtl"}
	if measured {
		ln.rubyUnder = max(0, below-plainD)
	}
	base := b.bidiBase
	if b.bidiOn && len(li) > 0 {
		// The direction of the line is that of its paragraph, which the
		// text gives with unicode-bidi: plaintext.
		base = items[li[0]].para
		ln.rtl = base == 1
	}
	// Horizontal alignment.
	width := 0.0
	spaces := 0
	for _, k := range li {
		if trailing[k] || hanging[k] {
			continue
		}
		width += items[k].w
	}
	width += hyphenW
	// The letter-spacing after the last character of the line goes, and
	// punctuation at its end may hang.
	hangEnd := 0.0
	for n := len(li) - 1; n >= 0; n-- {
		it := &items[li[n]]
		if trailing[li[n]] || hanging[li[n]] || it.kind == itClose || it.kind == itOpen || it.kind == itAbs || it.kind == itFloat || it.kind == itBreak {
			if it.kind == itClose && it.box != nil && it.box.b[1]+it.box.p[1]+it.box.b[3]+it.box.p[3] > 0 {
				break // punctuation does not hang past the edge of an inline box
			}
			continue
		}
		if hyphenW > 0 || hyphenCut > 0 {
			width -= it.st.LetterSpacing
		} else {
			width -= trailSpacing(it)
			if it.kind == itText {
				end := li[len(li)-1]
				blockEnd := last && items[end].kind != itBreak && restEmpty(items[end+1:])
				hangEnd = l.endHang(it, blockEnd, width > avail+0.01)
			}
		}
		break
	}
	width -= hangEnd
	// Punctuation at the start of the first line hangs.
	hangStart := 0.0
	if first {
		for _, k := range li {
			it := &items[k]
			if it.kind == itOpen && openEdges(items, []int{k}) {
				break
			}
			if it.kind == itText {
				hangStart = l.startHang(it)
				break
			}
			if it.kind != itOpen && it.kind != itClose && it.kind != itAbs && it.kind != itFloat {
				break
			}
		}
	}
	width -= hangStart
	// Conditionally hanging white space counts as far as it fits.
	counted := min(condW, max(0, avail-width))
	width += counted

	lastContent := -1
	for n, k := range li {
		if !trailing[k] && !hanging[k] && items[k].kind != itClose && items[k].kind != itBreak && items[k].kind != itAbs {
			lastContent = n
		}
	}
	// Tab stops stay where they are: only what follows the last tab is
	// justified.
	lastTab := -1
	for n, k := range li {
		if items[k].tab {
			lastTab = n
		}
	}
	// ruby-align spreads the room between all the characters.
	ic := b.st.TextAlign == "ruby-around" || b.st.TextAlign == "ruby-between"
	// The justification opportunities: spaces, and with text-justify:
	// inter-character also the characters but the last on the line.
	// A run of atomic inlines is one unit: no room goes between them.
	inRun := map[*item]bool{}
	for n, k := range li {
		if items[k].kind != itAtomic || items[k].box.rubyCol {
			continue
		}
		for _, j := range li[n+1:] {
			if p := &items[j]; p.kind == itAtomic && !p.box.rubyCol {
				inRun[&items[k]] = true
			} else if (p.kind == itOpen || p.kind == itClose) && p.w == 0 {
				continue
			}
			break
		}
	}
	for n, k := range li {
		if n > lastContent || n <= lastTab || trailing[k] || inRun[&items[k]] {
			continue
		}
		spaces += justifyGaps(&items[k], n == lastContent, ic)
	}
	align := b.st.TextAlign
	justifyLast := false
	if last && b.st.TextAlignLast != "" {
		// The last line, and one before a forced break.
		align = b.st.TextAlignLast
		justifyLast = align == "justify"
	}
	if ln.rtl {
		switch align {
		case "start", "":
			align = "right"
		case "end":
			align = "left"
		}
	}
	extra := 0.0
	off := 0.0
	switch align {
	case "right", "end":
		off = avail - width
	case "center":
		off = (avail - width) / 2
	case "ruby-around", "ruby-between":
		// ruby-align: the room is shared by the justification
		// opportunities, with half of one at each end for space-around;
		// without them the content is centered.
		switch {
		case spaces > 0 && avail > width && align == "ruby-around":
			extra = (avail - width) / float64(spaces+1)
			off = extra / 2
		case spaces > 0 && avail > width:
			extra = (avail - width) / float64(spaces)
		default:
			off = (avail - width) / 2
		}
	case "justify":
		if (!last || justifyLast) && spaces > 0 && avail > width {
			extra = (avail - width) / float64(spaces)
		} else if ln.rtl {
			off = avail - width // a line not justified is at the start
		}
	}
	if b.node != nil && b.node.DataAtom == atom.Center && align == "start" {
		off = (avail - width) / 2
	}
	if width > avail {
		// Content that does not fit is at the start, and overflows at
		// the end.
		off = 0
		if ln.rtl {
			off = avail - width
		}
	}
	x := x0 + off
	if ln.rtl {
		// The white space and punctuation that hang are on the left.
		x -= hangW - counted + hangEnd
	} else {
		x -= hangStart
	}
	// The items in the order they are drawn.
	ents := make([]lineEntry, 0, len(li))
	for _, k := range li {
		ents = append(ents, lineEntry{&items[k], trailing[k]})
	}
	// Spaces from the last content on get no extra room: in logical
	// order, since bidi reordering can put them anywhere.
	noExtra := map[*item]bool{}
	beforeTab := map[*item]bool{}
	for n, k := range li {
		if n >= lastContent || n <= lastTab {
			noExtra[&items[k]] = true
		}
		if n <= lastTab {
			beforeTab[&items[k]] = true
		}
	}
	if b.bidiOn {
		ents = visualOrder(ents, stack, base)
		stack = nil
		lastContent = -1
		for n, e := range ents {
			if !e.trailing && e.it.kind != itClose && e.it.kind != itBreak && e.it.kind != itAbs {
				lastContent = n
			}
		}
	}
	// Fragments.
	os = os[:0]
	if wrap != nil {
		os = push(os, wrap)
		ln.firstShift = os[0].shift
	}
	for _, k := range stack {
		os = push(os, k)
	}
	type span struct {
		box   *Box
		start float64
		first bool
		seq   int
		dx    float64
		dy    float64
		shift float64
		at    int    // the number of fragments before it on the line
		st    *Style // the style of the box on this line, as ::first-line has it
	}
	var spans []span
	seq := 0
	for _, sb := range os {
		if sb.box == wrap {
			continue // it paints nothing of its own
		}
		spans = append(spans, span{box: sb.box, start: x, seq: seq, dx: sb.dx, dy: sb.dy, shift: sb.shift, st: sb.box.st})
		seq++
	}
	var decos []frag
	var decosAt []int
	closeSpan := func(sp span, endX float64, isLast bool) {
		k := sp.box
		fk := l.font(k.st)
		fa, fd := b.fontExtent(fk)
		if trim := k.st.TextBoxTrim; trim != 0 {
			// text-box-trim of an inline box trims its content area
			// to the edges of text-box-edge, on its block-start and
			// block-end sides (CSS Inline Layout 3, 6.1).
			over, under := trimStart, trimEnd
			if b.mirror {
				over, under = under, over
			}
			if trim&over != 0 {
				fa = l.textEdge(k.st, false, b.central)
			}
			if trim&under != 0 {
				fd = l.textEdge(k.st, true, b.central)
			}
		}
		top := baseline + sp.shift - fa - k.p[0] - k.b[0] + sp.dy
		bot := baseline + sp.shift + fd + k.p[2] + k.b[2] + sp.dy
		left := sp.start + sp.dx
		if sp.first {
			left += k.m[3]
		}
		right := endX + sp.dx
		if isLast {
			right -= k.m[1]
		}
		r := Rect{left, top, max(0, right-left), bot - top}
		k.spanRects = append(k.spanRects, b.fromLine(ln, r))
		st := sp.st
		if st == nil {
			st = k.st
		}
		k.spanSt = append(k.spanSt, st)
		decos = append(decos, frag{kind: fDeco, x: r.X, y: r.Y, w: r.W, h: r.H, box: k, st: st, first: sp.first, last: isLast, seq: sp.seq})
		decosAt = append(decosAt, sp.at)
	}
	// The decorations of a box are at its baseline, not at that of the
	// text in it that vertical-align moves; they move with the text that
	// relative positioning moves.
	decoBase := func(st *Style, f Font, s float64) []decoAt {
		if len(st.Decos) == 0 {
			return nil
		}
		at := make([]decoAt, len(st.Decos))
		for i, ds := range st.Decos {
			at[i] = decoAt{dy: -s, font: b.st}
			for _, ob := range os {
				if ob.box.st.is(ds) {
					at[i] = decoAt{dy: ob.shift - s, font: ob.box.st}
				}
			}
			if b.central {
				// From the alphabetic baseline of the text to that of
				// the box.
				at[i].dy += b.alphaShift(l.font(at[i].font)) - b.alphaShift(f)
			}
		}
		return at
	}
	var run *frag
	var runSrc *Box // the text box of run, nil when not known
	flushRun := func() {
		if run != nil {
			ln.frags = append(ln.frags, *run)
			run = nil
		}
	}
	for n, e := range ents {
		it := e.it
		switch it.kind {
		case itOpen:
			flushRun()
			os = push(os, it.box)
			top := os[len(os)-1]
			spans = append(spans, span{box: it.box, start: x, first: !it.synthetic, seq: seq, dx: top.dx, dy: top.dy, shift: top.shift, at: len(ln.frags), st: it.st})
			seq++
			x += it.w
		case itClose:
			flushRun()
			if hyphenSt != nil && it.box == hyphenBox && len(os) > 0 {
				top := os[len(os)-1]
				ln.frags = append(ln.frags, frag{kind: fText, x: x + top.dx, y: baseline + top.shift + top.dy + b.alphaShift(l.font(hyphenSt)), w: hyphenW, text: hyphen, st: hyphenSt, font: l.font(hyphenSt), box: top.box, rtl: it.level%2 == 1, decoAt: decoBase(hyphenSt, l.font(hyphenSt), top.shift)})
				x += hyphenW
				hyphenSt = nil
			}
			x += it.w
			if len(spans) > 0 {
				closeSpan(spans[len(spans)-1], x, !it.synthetic)
				spans = spans[:len(spans)-1]
			}
			if len(os) > 0 {
				os = os[:len(os)-1]
			}
		case itText, itSpace:
			if e.trailing {
				continue
			}
			w, text := it.w, it.text
			if hyphenAt >= 0 && it == &items[hyphenAt] && hyphenBox == nil {
				w, text = w+hyphenW, text[:len(text)-hyphenCut]+hyphen
			}
			if it.kind == itSpace && extra > 0 && !noExtra[it] && it.st.TextJustify != "none" && !it.autospace {
				w += extra
			}
			var dx, dy, s float64
			var in *Box // the inline box the text is in
			if len(os) > 0 {
				top := os[len(os)-1]
				dx, dy, s, in = top.dx, top.dy, top.shift, top.box
			}
			if it.tab || it.autospace {
				// Blank, as wide as to the tab stop, or the spacing of
				// text-autospace.
				flushRun()
				x += w
				continue
			}
			rtl := it.level%2 == 1
			if it.kind == itText && extra > 0 && justifyGaps(it, false, ic) > 0 && !beforeTab[it] {
				// Each cluster of characters on its own, with the extra
				// room after it.
				flushRun()
				jst := interChar(it.st, ic)
				cl := justifyClusters(text, jst)
				last := n == lastContent
				if rtl {
					slices.Reverse(cl)
				}
				for i, c := range cl {
					cw := l.textWidth(it.st, it.font, c)
					fr := frag{kind: fText, x: x + dx, y: baseline + s + dy + b.alphaShift(it.font), w: cw, text: c, st: it.st, font: it.font, box: in, rtl: rtl, decoAt: decoBase(it.st, it.font, s)}
					x += cw
					// Not after the last character of the line, which is the
					// first cluster drawn of a right-to-left run.
					if !(last && (rtl && i == 0 || !rtl && i == len(cl)-1)) && justifyAfter(c, jst) {
						x += extra
						fr.w += extra
					}
					ln.frags = append(ln.frags, fr)
				}
				continue
			}
			if run != nil && run.st == it.st && (runSrc == it.src || runSrc == nil || it.src == nil) && run.font == it.font && run.box == in && extra == 0 && run.x+run.w == x+dx && run.rtl == rtl {
				if rtl {
					run.text = text + run.text // logical order
					run.ctx.Pre, run.ctx.SamePre = it.ctx.Pre, it.ctx.SamePre
				} else {
					run.text += text
					run.ctx.Post, run.ctx.SamePost = it.ctx.Post, it.ctx.SamePost
				}
				run.w += w
				if runSrc == nil {
					runSrc = it.src
				}
			} else {
				flushRun()
				runSrc = it.src
				run = &frag{kind: fText, x: x + dx, y: baseline + s + dy + b.alphaShift(it.font), w: w, text: text, st: it.st, font: it.font, box: in, rtl: rtl, decoAt: decoBase(it.st, it.font, s), ctx: it.ctx}
			}
			if it.shy && !rtl && text == it.text {
				run.shys = append(run.shys, len(run.text))
			}
			x += w
		case itAtomic:
			flushRun()
			k2 := it.box
			mb := k2.marginBox()
			ps := parentStyle(os)
			var dx, dy, s float64
			if len(os) > 0 {
				top := os[len(os)-1]
				dx, dy, s = top.dx, top.dy, top.shift
			}
			s += valignShift(k2.st, ps)
			var ty float64
			switch k2.st.VAlign {
			case "top":
				ty = y
			case "center":
				ty = y + (lineH-mb.H)/2
			case "bottom":
				ty = y + lineH - mb.H
			case "middle":
				ty = baseline + s - l.halfXHeight(ps) - mb.H/2
			case "text-top":
				pa, _ := b.fontExtent(l.font(ps))
				ty = baseline + s - pa
			case "text-bottom":
				_, pd := b.fontExtent(l.font(ps))
				ty = baseline + s + pd - mb.H
			default:
				ty = baseline + s - atomicBase(k2)
			}
			rx, ry := relativeOffset(k2.st, b.w, b.cssHeight, b.st.Direction == "rtl")
			if b.mirror {
				ry = -ry // its style is that of the frame, not of the line
			}
			shift(k2, x-mb.X+dx+rx, ty-mb.Y+dy+ry)
			for _, sp := range spans {
				sp.box.atomRects = append(sp.box.atomRects, b.fromLine(ln, k2.borderBox()))
			}
			ln.frags = append(ln.frags, frag{kind: fAtomic, box: k2})
			x += it.w
			if extra > 0 && justifyGaps(it, n == lastContent, ic) > 0 && !beforeTab[it] && !inRun[it] {
				x += extra
			}
		case itAbs:
			// An inline-level absolute box: its static position is where
			// the line puts it after alignment and bidi reordering, and
			// it runs in the direction of its level there.
			if k := it.box; k.st.inlineOrigin || !k.st.IsBlockLevel() && k.st.Display != "block" {
				lev := base
				if b.bidiOn {
					lev = it.level
				}
				if lev%2 == 1 {
					k.staticR, k.staticRTL = x, true
				} else {
					k.staticX, k.staticRTL = x, false
				}
			}
		case itBreak:
			flushRun()
		}
	}
	flushRun()
	for i := len(spans) - 1; i >= 0; i-- {
		closeSpan(spans[i], x, false)
	}
	// The background of an inline box is painted over the content
	// before it on the line, as the boxes are painted in tree order.
	idx := make([]int, len(decos))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool {
		a, b := idx[i], idx[j]
		if decosAt[a] != decosAt[b] {
			return decosAt[a] < decosAt[b]
		}
		return decos[a].seq < decos[b].seq
	})
	frags := make([]frag, 0, len(decos)+len(ln.frags))
	n := 0
	for i, fr := range ln.frags {
		for n < len(idx) && decosAt[idx[n]] <= i {
			frags = append(frags, decos[idx[n]])
			n++
		}
		frags = append(frags, fr)
	}
	for ; n < len(idx); n++ {
		frags = append(frags, decos[idx[n]])
	}
	ln.frags = frags
	return ln
}

// tabWidth returns the width of a tab of style st at position at of a
// line of b: to the next tab stop. They are tab-size apart, in spaces of
// the block's font or as a length, from the start of the block's content
// box, or in a ruby base or annotation from that of the block of the line
// the ruby is in. With short, a tab narrower than half a 0 goes to the
// stop after.
func (l *layouter) tabWidth(b *Box, st *Style, at float64, short bool) float64 {
	at += tabOrigin(b)
	f := l.font(b.st)
	ts := st.TabSize * (l.textWidth(b.st, f, " ") + b.st.WordSpacing)
	if st.TabPx {
		ts = st.TabSize
	}
	if ts <= 0 {
		return 0
	}
	w := ts - math.Mod(at, ts)
	if short && w < f.Width("0")/2 {
		w += ts
	}
	return w
}

// inlineIntrinsic returns the min-content and max-content widths of
// inline content.
func (l *layouter) inlineIntrinsic(b *Box) (float64, float64) {
	items := l.itemize(b, true)
	defer l.releaseItems(items)
	var mn, mx, chunk, lineW, trailing, hang float64
	ls := 0.0 // the letter-spacing after the last character so far, which a line end leaves out
	// The indent is part of the lines that layout indents, and of their
	// first pieces that cannot be broken: the first line, with each-line
	// also those after forced breaks, and with hanging the others
	// instead. Percentages are of 0 for the intrinsic widths.
	ind := b.st.TextIndent.Resolve(0)
	softInd, forcedInd := 0.0, 0.0 // after soft and forced breaks
	if b.st.IndentHanging {
		softInd = ind
	}
	if b.st.IndentEach != b.st.IndentHanging {
		forcedInd = ind
	}
	if (indented(b) || b.st.IndentEach) != b.st.IndentHanging {
		chunk, lineW = ind, ind
	}
	lineStart := true // nothing on the line yet: collapsible spaces go
	// After a break opportunity the ends of the inline boxes that close
	// right there still go on the line before it.
	broken := false
	// The start and end edges of the inline boxes with
	// box-decoration-break: clone that are open, which each line has.
	cloneS, cloneE := 0.0, 0.0
	// Punctuation that hangs at the start of the first line and at the
	// end of the last does not count.
	first := true
	var last *item  // the text at the end of the content so far
	pulled := 0.0   // how much ruby overhang pulls in the line so far, see overhang
	endSpace := 0.0 // the space that a ruby column at the end so far ends with
	for n := range items {
		it := items[n]
		if it.kind == itBreak {
			lineW -= endSpace
		}
		if it.kind != itOpen && it.kind != itClose && it.kind != itAbs && it.kind != itFloat {
			endSpace = 0
		}
		if broken {
			if it.kind == itClose {
				chunk += it.w
				lineW += it.w
				cloneS -= it.box.cloneOpen
				cloneE -= it.box.cloneClose
				continue
			}
			mn = max(mn, chunk+cloneE-ls)
			chunk, broken = cloneS+softInd, false
		}
		switch it.kind {
		case itOpen:
			cloneS += it.box.cloneOpen
			cloneE += it.box.cloneClose
		case itClose:
			cloneS -= it.box.cloneOpen
			cloneE -= it.box.cloneClose
		}
		if lineStart && it.kind == itSpace && it.collapsible {
			continue
		}
		if it.kind == itAtomic && it.box.rubyCol {
			l.rubyTabs(b, &items[n], lineW+pulled, true)
			pulled += l.overhang(b, items, n, lineW+pulled, !lineStart, false)
			it = items[n]
		}
		if it.kind != itOpen && it.kind != itClose && it.kind != itAbs {
			if it.punct != nil {
				it.placePunct(lineStart, true)
				if c := it; !lineStart && chunk == cloneS+softInd {
					// The room it takes when it starts a line.
					c.placePunct(true, false)
					chunk += c.w - it.w
				}
			}
			lineStart = false
			if first && it.kind == itText && !openEdges(items, seq(n)) {
				h := l.startHang(&it)
				lineW -= h
				chunk -= h
			}
			if it.kind != itFloat {
				first = false
			}
			if it.kind == itText {
				last = &items[n]
			} else if it.kind != itSpace || !it.collapsible {
				last = nil
			}
		}
		switch it.kind {
		case itBreak:
			mx = max(mx, lineW+cloneE-trailing-ls)
			mn = max(mn, chunk+cloneE-ls)
			lineW, chunk, trailing, hang, ls = cloneS+forcedInd, cloneS+forcedInd, 0, 0, 0
			pulled = 0
			lineStart = true
			continue
		case itAbs:
			continue
		case itFloat:
			mn = max(mn, it.minW)
			if it.box.st.Clear != "none" && it.box.st.Clear != "" {
				// It goes below the floats before it.
				mx = max(mx, lineW-trailing)
				lineW, trailing = 0, 0
			}
			lineW += it.w
			continue
		case itAtomic:
			w := it.minW
			if it.box.rubyCol {
				endSpace = l.rubyTrail(&it)
				w -= endSpace
			}
			if chunk > 0 {
				// A ruby column on the line with the spaces before it
				// overhangs them.
				w -= it.ov[0]
			}
			mn = max(mn, chunk+w)
			chunk = softInd
			lineW += it.w
			trailing, ls = 0, 0
			continue
		}
		if it.tab {
			it.w = l.tabWidth(b, it.st, lineW+pulled, false)
			items[n].w = it.w
		}
		// White space that would hang or go at the end of a line does not
		// count, unless more content follows it.
		switch {
		case it.collapsible:
			trailing += it.w
		case it.hang == hangOther:
			trailing += it.w
		case it.kind != itClose && it.kind != itOpen:
			trailing, ls = 0, trailSpacing(&it)
		}
		lineW += it.w
		if it.collapsible || it.hang == hangAlways || it.hang == hangOther {
			hang += it.w
			if it.breakAfter || it.keepBreak && it.st.WordBreak != "keep-all" && !it.phrase {
				hang, broken = 0, true
			}
			continue
		}
		if (it.kind == itClose || it.kind == itOpen) && it.w == 0 {
			// The spaces before still hang if nothing follows.
			if it.breakAfter {
				hang, broken = 0, true
			}
			continue
		}
		chunk += hang
		hang = 0
		if it.kind == itText && it.st.breakAnywhere() {
			// Each grapheme cluster may start a line, and so may what
			// follows them.
			starts := append(clusterStarts(it.text), len(it.text))
			for k := 1; k < len(starts); k++ {
				w := l.textWidth(it.st, it.font, it.text[starts[k-1]:starts[k]])
				mn = max(mn, chunk-ls, softInd+w-it.st.LetterSpacing)
				chunk = softInd + w
			}
		} else {
			chunk += it.w
		}
		if it.breakAfter || it.keepBreak && it.st.WordBreak != "keep-all" && !it.phrase || it.kind == itText && it.st.breakAnywhere() {
			broken = true
		} else if it.shy && it.st.WordBreak != "auto-phrase" {
			// A line may end here, with a hyphen.
			mn = max(mn, chunk+l.textWidth(it.st, it.font, hyphenChar(it.st))-it.st.LetterSpacing)
			chunk = softInd
		}
	}
	if last != nil && trailing == 0 {
		h := l.endHang(last, true, false)
		chunk -= h
		lineW -= h
	}
	mn = max(mn, chunk-ls)
	mx = max(mx, lineW-trailing-ls-endSpace)
	return mn, max(mx, mn)
}

// firstLineOf returns the ::first-line style for the first line of b: its
// own or, when b is the first thing in an ancestor's first line, that of
// the ancestor.
func (l *layouter) firstLineOf(b *Box) *Style {
	for k := b; k != nil; k = k.parent {
		if k.firstLine != nil {
			return k.firstLine
		}
		p := k.parent
		if p == nil || p.kind == kInline || p.kind == kGrid || p.kind == kFlex || k.isFloat() || k.outOfFlow() || k.kind == kTable || k.st.Display == "table-cell" || k.st.Display == "inline-block" {
			return nil
		}
		// k must be the first in-flow child of p, before any line.
		for _, c := range p.kids {
			if c.isFloat() || c.outOfFlow() {
				continue
			}
			if c != k {
				return nil
			}
			break
		}
	}
	return nil
}

// firstLineItems makes the items of b with the style fls of ::first-line
// on b and its inline content.
func (l *layouter) firstLineItems(b *Box, fls *Style) []item {
	saved := map[*Box]*Style{}
	var walk func(k *Box, oldParent, newParent *Style)
	walk = func(k *Box, oldParent, newParent *Style) {
		old := k.st
		saved[k] = old
		c := *old
		inheritFirstLine(&c, old, oldParent, newParent)
		if ns := l.doc.styles[k.node]; k.kind == kInline && k.node != nil && ns != nil && ns.lineSt != nil && ns.st == old {
			// The lengths of its box on the line, in the font of the line.
			ls := ns.lineSt
			c.BorderWidth, c.computedBorderW, c.Padding, c.Margin = ls.BorderWidth, ls.computedBorderW, ls.Padding, ls.Margin
		}
		k.st = &c
		for _, kid := range k.kids {
			if kid.kind == kInline || kid.kind == kText || kid.kind == kBr || kid.rubyCol || k.rubyCol {
				// The content of a ruby column is on the line too.
				kid.rubyFirst = kid.rubyFirst || kid.rubyCol
				walk(kid, old, k.st)
			} else if kid.isFloat() && !l.firstLineDone[kid] {
				// A float in an inline inherits from it: for good,
				// as it is laid out and painted on its own.
				if l.firstLineDone == nil {
					l.firstLineDone = map[*Box]bool{}
				}
				l.firstLineDone[kid] = true
				restyle(kid, old, k.st)
			}
		}
	}
	old := b.st
	saved[b] = old
	bs := *old
	inheritFirstLine(&bs, old, old, fls)
	b.st = &bs
	for _, kid := range b.kids {
		if kid.kind == kInline || kid.kind == kText || kid.kind == kBr {
			walk(kid, old, b.st)
		} else if kid.isFloat() && kid.pseudo == "first-letter" && !l.firstLineDone[kid] {
			// A floating ::first-letter inherits from ::first-line.
			if l.firstLineDone == nil {
				l.firstLineDone = map[*Box]bool{}
			}
			l.firstLineDone[kid] = true
			restyle(kid, old, b.st)
		}
	}
	was := l.restyled
	l.restyled = true
	items := l.itemize(b, false)
	l.restyled = was
	items, _ = l.bidiItems(b, items)
	for k, st := range saved {
		k.st = st
	}
	return items
}

// alignLetter moves an initial letter among the items of the first line
// ln of b down as far as the line has its baseline lower than its strut
// alone would put it, as ruby over it does: the letter is sunk to the
// baselines of the lines as they are laid out.
func (l *layouter) alignLetter(b *Box, ln *line, items []item, fl *floats) {
	if b.mirror || b.central || fl == nil {
		return
	}
	for _, it := range items {
		k := it.box
		if it.kind != itFloat || k == nil || k.pseudo != "first-letter" || k.st.InitialLetter[0] == 0 {
			continue
		}
		f := l.font(b.st)
		a, d := b.fontExtent(f)
		lh := b.st.lineHeightPx(f.LineHeight())
		dy := ln.baseline - ln.y - ((lh-(a+d))/2 + a)
		if dy <= 0.01 {
			return
		}
		if up, ok := l.letterUp[b]; ok && up == 0 && k.st.letterPush > 0 {
			// The lines go up into the room the letter takes above
			// them, and are laid out again, see breakLines.
			l.letterUp[b] = min(dy, k.st.letterPush)
		}
		shift(k, 0, dy)
		for i := range fl.list {
			if fl.list[i].box == k {
				fl.list[i].r.Y += dy
			}
		}
		return
	}
}

// restyle gives k and its content the text properties of the parent
// style np instead of op.
func restyle(k *Box, op, np *Style) {
	old := k.st
	c := *old
	inheritFirstLine(&c, old, op, np)
	k.st, k.items = &c, nil
	for _, kid := range k.kids {
		restyle(kid, old, k.st)
	}
}

// inheritFirstLine changes the text properties of c, a copy of st, that
// st has from its parent op to those of the parent np on the first line.
// When st is the block itself, op is st and every property changes.
func inheritFirstLine(c, st, op, np *Style) {
	all := st == op
	if all || st.Color == op.Color {
		c.Color = np.Color
	}
	if all || slices.Equal(st.FontFamily, op.FontFamily) {
		c.FontFamily = np.FontFamily
	}
	if all || st.FontSize == op.FontSize {
		c.FontSize = np.FontSize
	}
	if all || st.FontWeight == op.FontWeight {
		c.FontWeight = np.FontWeight
	}
	if all || st.Italic == op.Italic {
		c.Italic = np.Italic
	}
	if all || st.SmallCaps == op.SmallCaps {
		c.SmallCaps = np.SmallCaps
	}
	// The other font properties, such as font-synthesis, go together; the
	// language is that of the element.
	sfx, ofx := st.fx, op.fx
	sfx.lang, ofx.lang = "", ""
	if all || sfx == ofx {
		c.fx = np.fx
		c.fx.lang = st.fx.lang
	}
	if all || st.LetterSpacing == op.LetterSpacing {
		c.LetterSpacing = np.LetterSpacing
	}
	if all || st.WordSpacing == op.WordSpacing {
		c.WordSpacing = np.WordSpacing
	}
	if all || st.LineHeight == op.LineHeight && st.lineFactor == op.lineFactor && st.lineZero == op.lineZero {
		c.LineHeight, c.lineFactor, c.lineZero = np.LineHeight, np.lineFactor, np.lineZero
	}
	if all || st.TextTransform == op.TextTransform {
		c.TextTransform = np.TextTransform
	}
	if all || st.RubyPos == op.RubyPos {
		c.RubyPos = np.RubyPos
	}
	if all {
		c.DecoAll = np.DecoAll
		c.Decos = np.Decos
	} else {
		c.DecoAll = st.DecoAll | np.DecoAll
		// Those of the first line, and those st has below op.
		c.Decos = slices.Clone(np.Decos)
		for _, d := range st.Decos {
			if !slices.Contains(op.Decos, d) && !slices.Contains(c.Decos, d) {
				c.Decos = append(c.Decos, d)
			}
		}
	}
	if c.Color != st.Color {
		c.recolor()
	}
}

// markerKey names a style of the text of a marker, see markerStyle.
type markerKey struct {
	st   *Style
	ua   bool
	part int
}

// markerStyle returns a style of the marker in style st, kept for the
// next layouts: part 0 of the isolate it is in, 1 of its text, 2 of the
// line of an outside marker, 3 of the text of a bullet, which is drawn as
// a shape, not spaced as text. With ua, st is that of the list item, as no
// rule styles its ::marker: the properties of ::marker in the UA style
// sheet are set here, so that no style is made for each marker.
func (l *layouter) markerStyle(st *Style, ua bool, part int) *Style {
	k := markerKey{st, ua, part}
	if c := l.markerSts[k]; c != nil {
		return c
	}
	if part == 3 {
		c := *l.markerStyle(st, ua, 1)
		c.LetterSpacing, c.WordSpacing = 0, 0
		l.markerSts[k] = &c
		return &c
	}
	c := st.inherit()
	// Seen through the same frame as st: upright text stays upright.
	c.viewOf, c.viewK = st.viewOf, st.viewK
	switch part {
	case 0:
		if ua {
			c.UnicodeBidi = "isolate"
		} else {
			c.UnicodeBidi = st.UnicodeBidi
		}
	case 1:
		if ua {
			c.WSCollapse, c.TextTransform = "preserve", ""
			c.fx.variant[2] = "tabular-nums"
		}
	case 2:
		// text-align does not apply to it; nor does that of the item.
		c.Display, c.TextAlign, c.TextAlignLast, c.TextIndent, c.NoWrap = "block", "left", "", css.Px(0), true
	}
	if l.markerSts == nil {
		l.markerSts = map[markerKey]*Style{}
	}
	l.markerSts[k] = c
	return c
}

// markerBox returns the list item whose inside marker starts the lines of
// b, or nil.
func markerBox(b *Box) *Box {
	if b.markerOf != nil {
		return b.markerOf
	}
	if b.st.Display == "list-item" && b.st.ListPos == "inside" {
		return b
	}
	return nil
}

// clusterStarts returns where the grapheme clusters of s start, as byte
// offsets.
func clusterStarts(s string) []int {
	rs := []rune(s)
	var at []int
	b := 0
	for i := 0; i < len(rs); {
		at = append(at, b)
		e := graphemeEnd(rs, i)
		b += len(string(rs[i:e]))
		i = e
	}
	return at
}

// indented reports whether the first line of b is indented: not when b
// is an anonymous block after other boxes of its parent. An anonymous
// flex or grid item is a block container of its own, whose first line
// is.
func indented(b *Box) bool {
	if b.node != nil || b.parent == nil || b.pseudo != "" || b.parent.kind == kFlex || b.parent.kind == kGrid {
		return true
	}
	for _, k := range b.parent.kids {
		if k == b {
			return true
		}
		if !k.outOfFlow() {
			return false
		}
	}
	return true
}
