package engine

import (
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html/atom"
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
	level       int8 // the bidi embedding level
	synthetic   bool // an open or close made for a piece of a box split by bidi reordering
	tab         bool // a preserved tab: its width depends on where it is in the line
}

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
	rtl         bool // the text is a right-to-left run, in logical order
}

type line struct {
	y, h, baseline float64
	frags          []frag
	firstLine      *Style  // the style of ::first-line, on the first line
	firstShift     float64 // how far vertical-align moves the ::first-line box down
}

func isCJK(r rune) bool {
	return r >= 0x2E80 && r <= 0x9FFF || r >= 0xAC00 && r <= 0xD7AF || r >= 0xF900 && r <= 0xFAFF || r >= 0xFF00 && r <= 0xFFEF || r >= 0x3040 && r <= 0x30FF
}

// transform applies text-transform to s; midWord tells that the text
// before it ends inside a word.
func transform(s string, st *Style, midWord bool) string {
	switch st.TextTransform {
	case "uppercase":
		// With the full mappings: ß is SS.
		return cases.Upper(language.Und).String(s)
	case "lowercase":
		return strings.ToLower(s)
	case "capitalize":
		var b strings.Builder
		prevLetter := midWord
		for _, r := range s {
			if !prevLetter && unicode.IsLetter(r) {
				r = unicode.ToUpper(r)
			}
			prevLetter = unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\''
			b.WriteRune(r)
		}
		return b.String()
	}
	if st.SmallCaps {
		return strings.ToUpper(s)
	}
	return s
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
}

func (z *itemizer) width(st *Style, f Font, s string) float64 {
	return z.l.textWidth(st, f, s)
}

func (z *itemizer) word(st *Style, f Font, s string, wrap bool) {
	if s == "" {
		return
	}
	breakAll := st.WordBreak == "break-all" && wrap
	if breakAll || wrap && strings.IndexFunc(s, isCJK) >= 0 {
		// Every character (or ideograph) may start a new line.
		start := 0
		for i, r := range s {
			if breakAll || isCJK(r) {
				if i > start {
					z.add(item{kind: itText, text: s[start:i], st: st, font: f, w: z.width(st, f, s[start:i])})
					if wrap {
						z.items[len(z.items)-1].breakAfter = true
					}
				}
				n := utf8.RuneLen(r)
				z.add(item{kind: itText, text: s[i : i+n], st: st, font: f, w: z.width(st, f, s[i:i+n]), breakAfter: true})
				start = i + n
			}
		}
		if start < len(s) {
			z.add(item{kind: itText, text: s[start:], st: st, font: f, w: z.width(st, f, s[start:])})
		}
		z.lastSpace = false
		return
	}
	if strings.TrimFunc(s, isBidiFormat) == "" {
		// Only directional formatting: it takes no room and does not stop
		// spaces from collapsing.
		z.add(item{kind: itText, text: s, st: st, font: f})
		return
	}
	z.add(item{kind: itText, text: s, st: st, font: f, w: z.width(st, f, s)})
	z.lastSpace = false
}

func (z *itemizer) add(it item) { z.items = append(z.items, it) }

func (z *itemizer) text(s string, st *Style) {
	f := z.l.font(st)
	in := s
	s = transform(s, st, z.midWord)
	if r, _ := utf8.DecodeLastRuneInString(in); in != "" {
		z.midWord = unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\''
	}
	s = strings.ReplaceAll(s, "­", "")
	ws := st.WhiteSpace
	wrap := ws != "nowrap" && ws != "pre"
	collapse := ws == "normal" || ws == "nowrap" || ws == "pre-line" || ws == ""
	if collapse {
		var word strings.Builder
		flush := func() {
			z.word(st, f, word.String(), wrap)
			word.Reset()
		}
		for _, r := range s {
			switch r {
			case ' ', '\t', '\n', '\r', '\f':
				if r == '\n' && ws == "pre-line" {
					flush()
					if n := len(z.items); n > 0 && z.items[n-1].kind == itSpace {
						z.items = z.items[:n-1]
					}
					z.add(item{kind: itBreak, st: st, font: f})
					z.lastSpace, z.midWord = true, false
					continue
				}
				if z.lastSpace && word.Len() > 0 && strings.TrimFunc(word.String(), isBidiFormat) == "" {
					flush()
				}
				if z.lastSpace && word.Len() == 0 {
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
				sp := " "
				w := z.width(st, f, sp) + st.WordSpacing
				z.add(item{kind: itSpace, text: sp, st: st, font: f, w: w, breakAfter: wrap, collapsible: true})
				z.lastSpace = true
			case '​':
				// A break opportunity without width, which is not white
				// space: the spaces on either side do not collapse.
				flush()
				z.add(item{kind: itSpace, st: st, font: f, breakAfter: wrap})
				z.lastSpace = false
			default:
				word.WriteRune(r)
			}
		}
		flush()
		return
	}
	// Preserved white space.
	for i, ln := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if i > 0 {
			z.add(item{kind: itBreak, st: st, font: f})
			z.midWord = false
		}
		col := 0
		var word strings.Builder
		flush := func() {
			if word.Len() > 0 {
				z.add(item{kind: itText, text: word.String(), st: st, font: f, w: z.width(st, f, word.String())})
				word.Reset()
			}
		}
		for _, r := range ln {
			switch r {
			case '\t':
				flush()
				n := 8 - col%8
				sp := strings.Repeat(" ", n)
				z.add(item{kind: itSpace, text: " ", st: st, font: f, w: z.width(st, f, sp), breakAfter: wrap, tab: true})
				col += n
			case ' ':
				flush()
				z.add(item{kind: itSpace, text: " ", st: st, font: f, w: z.width(st, f, " ") + st.WordSpacing, breakAfter: wrap})
				col++
			default:
				word.WriteRune(r)
				col++
			}
		}
		flush()
	}
	z.lastSpace = false
}

func (z *itemizer) walk(k *Box) {
	switch {
	case k.kind == kText:
		z.text(k.text, k.st)
	case k.kind == kBr:
		z.add(item{kind: itBreak, st: k.st, font: z.l.font(k.st), box: k})
		z.lastSpace, z.midWord = true, false
	case k.outOfFlow():
		z.add(item{kind: itAbs, box: k, st: k.st})
	case k.isFloat():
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
		z.add(item{kind: itOpen, box: k, st: k.st, font: f, w: k.m[si] + k.b[si] + k.p[si], synthetic: k.noStart})
		for _, c := range k.kids {
			c.parent = k
			z.walk(c)
		}
		z.add(item{kind: itClose, box: k, st: k.st, font: f, w: k.m[ei] + k.b[ei] + k.p[ei], synthetic: k.noEnd})
	default:
		wrap := k.parent == nil || k.parent.st.WhiteSpace != "nowrap" && k.parent.st.WhiteSpace != "pre"
		it := item{kind: itAtomic, box: k, st: k.st, breakAfter: wrap}
		if z.measure {
			mn, mx := z.l.intrinsic(k)
			z.l.resolveEdges(k, 0)
			it.w, it.minW = mx+k.m[1]+k.m[3], mn+k.m[1]+k.m[3]
		} else {
			z.l.layoutAtomic(k, z.cbW, z.cbH)
			it.w = k.marginBox().W
		}
		if n := len(z.items); n > 0 && wrap {
			z.items[n-1].breakAfter = true
		}
		z.add(it)
		z.lastSpace = false
	}
}

func (l *layouter) itemize(b *Box, measure bool) []item {
	z := &itemizer{l: l, lastSpace: true, measure: measure, cbW: b.w, cbH: b.cssHeight, rtl: b.st.Direction == "rtl"}
	if mb := markerBox(b); mb != nil {
		if t, ok := markerText(mb.st, mb.listNumber); ok {
			if t == "" {
				// Triangles from WGL4, which every Windows text font has.
				t = map[string]string{"circle": "◦ ", "square": "▪ ", "disclosure-closed": "► ", "disclosure-open": "▼ "}[mb.st.ListType]
				if t == "" {
					t = "• "
				}
			}
			f := l.font(mb.st)
			z.add(item{kind: itText, text: t, st: mb.st, font: f, w: f.Width(t)})
			z.lastSpace = false
		}
	}
	for _, k := range b.kids {
		k.parent = b
		z.walk(k)
	}
	// Trailing collapsible spaces of the block do not count.
	return z.items
}

// valignShift is how far an inline box or atomic box with style st sits
// below the baseline of its parent with style ps.
func valignShift(st, ps *Style) float64 {
	switch st.VAlign {
	case "sub":
		return ps.FontSize * 0.2
	case "super":
		return -ps.FontSize * 0.34
	case "length":
		return -st.VAlignLen.Px
	}
	return 0
}

// layoutInline lays out the lines of a block container with inline
// content and returns the bottom of the last line.
func (l *layouter) layoutInline(b *Box, fl *floats) float64 {
	items := l.itemize(b, false)
	items, b.bidiOn = l.bidiItems(b, items)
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
		if k.st.Clear != "none" {
			if cy := fl.clearY(k.st.Clear); cy > top {
				top = cy
			}
		}
		x, ty := fl.place(mb.W, mb.H, top, b.x, b.x+b.w, k.st.Float == "left")
		shift(k, x-mb.X, ty-mb.Y)
		fl.list = append(fl.list, floatBox{r: k.marginBox(), left: k.st.Float == "left", box: k})
	}
	tryH := strutH // the height the line is taken to have beside floats
	for guard := 0; pos < len(items) && guard < 100000; guard++ {
		x0, x1 := fl.space(y, tryH, b.x, b.x+b.w)
		start := pos
		indent := 0.0
		if first && indented(b) {
			indent = b.st.TextIndent.Resolve(b.w)
		}
		avail := x1 - x0 - indent
		var li []int
		width := 0.0
		content := false
		solid := 0.0    // the width without trailing collapsible spaces
		lastBreak := -1 // index in li after which the line may break
		forced := false
		i := pos
	fill:
		for i < len(items) {
			it := &items[i]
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
				if content || i > pos && items[i-1].breakAfter {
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
					nx0, nx1 := fl.space(y, strutH, b.x, b.x+b.w)
					avail += (nx1 - nx0) - (x1 - x0)
					x0, x1 = nx0, nx1
				} else {
					pending = append(pending, k)
					pendingAt = append(pendingAt, i)
				}
				i++
				continue
			case itAbs:
				it.box.parent = b
				it.box.staticX = x0 + indent + width
				it.box.staticY = y
				if b.st.Direction == "rtl" {
					// The line starts on the right.
					it.box.staticR, it.box.staticRTL = x1-indent-width, true
				}
				// Where it would be with position: static: an inline one in
				// the line, a block one below it.
				if !it.box.st.inlineOrigin && (it.box.st.IsBlockLevel() || it.box.st.Display == "block") {
					if content {
						it.box.staticY = y + strutH
					}
					it.box.staticX = b.x
					it.box.staticR, it.box.staticRTL = b.x+b.w, b.st.Direction == "rtl"
				}
				l.abs = append(l.abs, it.box)
				i++
				continue
			case itSpace:
				if !content && it.collapsible {
					i++
					continue
				}
			}
			// The ends of inline boxes right after an item, with their
			// margins, borders and padding, stay with it on the line.
			tail := 0.0
			if !it.breakAfter && it.kind != itSpace {
				for j := i + 1; j < len(items) && items[j].kind == itClose; j++ {
					tail += items[j].w
					if items[j].breakAfter {
						break
					}
				}
			}
			if content && width+it.w+tail > avail+0.01 && it.kind != itSpace && it.kind != itClose {
				if lastBreak >= 0 {
					i = li[lastBreak] + 1
					li = li[:lastBreak+1]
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
				// No break opportunity: break long words if allowed.
			}
			if it.kind == itText && width+it.w > avail+0.01 && (it.st.WordBreak == "break-word" || it.st.WordBreak == "anywhere") && utf8.RuneCountInString(it.text) > 1 {
				// Split the word at the last character that fits.
				room := avail - width
				cut := 0
				for j := range it.text {
					if j > 0 && it.font.Width(it.text[:j]) > room {
						break
					}
					cut = j
				}
				if cut == 0 && !content {
					_, n := utf8.DecodeRuneInString(it.text)
					cut = n
				}
				if cut > 0 {
					rest := *it
					rest.text = it.text[cut:]
					rest.w = it.font.Width(rest.text)
					it.text = it.text[:cut]
					it.w = it.font.Width(it.text)
					it.breakAfter = true
					items = append(items[:i+1], append([]item{rest}, items[i+1:]...)...)
				} else if content {
					break fill
				}
			}
			if it.tab {
				// To the next tab stop, eight spaces of the block apart,
				// from the start of the line.
				sp := l.textWidth(b.st, f, " ") + b.st.WordSpacing
				if ts := 8 * sp; ts > 0 {
					it.w = ts - math.Mod(indent+width, ts)
					if it.w < sp/2 {
						it.w += ts
					}
				}
			}
			li = append(li, i)
			width += it.w
			if it.kind != itSpace || !it.collapsible {
				solid = width
			}
			if it.kind == itText || it.kind == itAtomic || it.kind == itSpace && !it.collapsible {
				content = true
			}
			if it.breakAfter {
				lastBreak = len(li) - 1
			}
			i++
		}
		if (!content && !forced && i < len(items) || solid > avail+0.01) && fl != nil && (x0 > b.x || x1 < b.x+b.w) && len(li) > 0 {
			// Nothing fits beside the floats: go below them.
			if ny := fl.nextY(y); ny > y {
				y = ny
				continue
			}
		}
		if len(li) == 0 && i == pos {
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
		if fls != nil && len(b.lines) == 0 && fls.VAlign != "" && fls.VAlign != "baseline" {
			l.lineWrap = &Box{kind: kInline, st: fls, parent: b}
		}
		ln := l.finishLine(b, items, li, stack, lx, avail, y, forced || pos >= len(items), first)
		l.lineWrap = nil
		if ln != nil && ln.h > tryH+0.01 && fl != nil && len(fl.list) > 0 {
			// The line is taller than was thought: if the floats leave
			// less room over its height, lay it out again in that room.
			if nx0, nx1 := fl.space(y, ln.h, b.x, b.x+b.w); nx0 > x0+0.01 || nx1 < x1-0.01 {
				tryH = ln.h
				pos = start
				continue
			}
		}
		tryH = strutH
		first = false
		if later != nil {
			if len(later) == len(items) {
				items = later
			}
			later = nil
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
			}
			b.lines = append(b.lines, ln)
			y += ln.h
		}
		for _, k := range pending {
			placeFloat(k, y)
		}
		pending, pendingAt = nil, nil
		// A break with clear puts the next line below the floats.
		for _, k := range li {
			if it := items[k]; it.kind == itBreak && it.box != nil && it.box.st.Clear != "none" && fl != nil {
				if cy := fl.clearY(it.box.st.Clear); cy > y {
					y = cy
				}
			}
		}
	}
	return y
}

// finishLine aligns the items li of a line and makes its fragments.
func (l *layouter) finishLine(b *Box, items []item, li []int, stack []*Box, x0, avail, y float64, last, first bool) *line {
	// Trailing collapsible spaces hang.
	end := len(li)
	for end > 0 {
		it := &items[li[end-1]]
		if it.kind == itSpace && it.collapsible || it.kind == itClose && end > 1 && false {
			end--
			continue
		}
		break
	}
	trailing := map[int]bool{}
	for _, k := range li[end:] {
		trailing[k] = true
	}
	// Remove collapsible spaces before the closes at the end too.
	for k := end - 1; k >= 0; k-- {
		it := &items[li[k]]
		if it.kind == itClose {
			continue
		}
		if it.kind == itSpace && it.collapsible {
			trailing[li[k]] = true
			continue
		}
		break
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
	if !hasContent {
		return nil
	}
	// Vertical metrics.
	f := l.font(b.st)
	half := func(st *Style, f Font) (float64, float64) {
		a, d := f.Ascent(), f.Descent()
		lh := st.lineHeightPx(f.LineHeight())
		hl := (lh - (a + d)) / 2
		return a + hl, d + hl
	}
	above, below := half(b.st, f)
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
			s = a - l.font(ps).Ascent()
		case "text-bottom":
			_, d := half(k.st, l.font(k.st))
			s = l.font(ps).Descent() - d
		}
		var dx, dy float64
		if len(os) > 0 {
			s += os[len(os)-1].shift
			dx, dy = os[len(os)-1].dx, os[len(os)-1].dy
		}
		rx, ry := relativeOffset(k.st, b.w, -1, b.st.Direction == "rtl")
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
	type deferred struct {
		k   int
		top bool
	}
	var tops []deferred
	atomicBase := func(k *Box) float64 {
		mb := k.marginBox()
		if k.kind != kReplaced && k.hasBase {
			if k.st.Overflow != "visible" {
				// The last line, unless the box clips it: then its
				// bottom margin edge.
				if lb := k.lastBase - mb.Y; lb <= mb.H-k.m[2] {
					return min(lb, mb.H)
				}
				return mb.H
			}
			return k.lastBase - mb.Y
		}
		return mb.H
	}
	// An inline box aligned with the top or bottom of the line is
	// measured on its own, from its baseline, in subA and subD.
	type subtree struct {
		box        *Box
		top        bool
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
	startDetach := func(depth int) {
		os[depth].shift = 0
		det = append(det, detach{depth, math.Inf(-1), math.Inf(-1)})
	}
	endDetach := func() {
		d := det[len(det)-1]
		det = det[:len(det)-1]
		bx := os[d.depth].box
		subs = append(subs, subtree{bx, bx.st.VAlign == "top", d.subA, d.subD})
	}
	if wrap != nil && (wrap.st.VAlign == "top" || wrap.st.VAlign == "bottom") {
		startDetach(0)
	}
	for _, sb := range os {
		a, d := half(sb.box.st, l.font(sb.box.st))
		grow(a-sb.shift, d+sb.shift)
	}
	for _, k := range li {
		it := &items[k]
		switch it.kind {
		case itText, itSpace:
			if trailing[k] {
				continue
			}
			a, d := half(it.st, it.font)
			s := curShift()
			grow(a-s, d+s)
		case itOpen:
			os = push(os, it.box)
			if va := it.box.st.VAlign; va == "top" || va == "bottom" {
				startDetach(len(os) - 1)
			}
			a, d := half(it.box.st, it.font)
			s := curShift()
			grow(a-s, d+s)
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
			case "top", "bottom":
				tops = append(tops, deferred{k, k2.st.VAlign == "top"})
			case "middle":
				c := l.halfXHeight(ps)
				grow(mb.H/2+c-s, mb.H/2-c+s)
			case "text-top":
				pa := l.font(ps).Ascent()
				grow(pa-s, mb.H-pa+s)
			case "text-bottom":
				pd := l.font(ps).Descent()
				grow(mb.H-pd-s, pd+s)
			default:
				base := atomicBase(k2)
				grow(base-s, mb.H-base+s)
			}
		}
	}
	for len(det) > 0 {
		// Not closed on this line.
		endDetach()
	}
	lineH := above + below
	for _, t := range subs {
		if h := t.above + t.bel; h > lineH {
			if t.top {
				below += h - lineH
			} else {
				above += h - lineH
			}
			lineH = h
		}
	}
	for _, t := range subs {
		if t.top {
			placedShift[t.box] = t.above - above
		} else {
			placedShift[t.box] = lineH - t.bel - above
		}
	}
	for _, t := range tops {
		mb := items[t.k].box.marginBox()
		if mb.H > lineH {
			if t.top {
				below += mb.H - lineH
			} else {
				above += mb.H - lineH
			}
			lineH = mb.H
		}
	}
	baseline := y + above
	ln := &line{y: y, h: lineH, baseline: baseline}
	// Horizontal alignment.
	width := 0.0
	spaces := 0
	for _, k := range li {
		if trailing[k] {
			continue
		}
		width += items[k].w
	}
	lastContent := -1
	for n, k := range li {
		if !trailing[k] && items[k].kind != itClose && items[k].kind != itBreak {
			lastContent = n
		}
	}
	for n, k := range li {
		if n < lastContent && items[k].kind == itSpace && !trailing[k] {
			spaces++
		}
	}
	align := b.st.TextAlign
	justifyLast := false
	if last && b.st.TextAlignLast != "" {
		// The last line, and one before a forced break.
		align = b.st.TextAlignLast
		justifyLast = align == "justify"
	}
	if b.st.Direction == "rtl" {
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
	case "justify":
		if (!last || justifyLast) && spaces > 0 && avail > width {
			extra = (avail - width) / float64(spaces)
		} else if b.st.Direction == "rtl" {
			off = avail - width // a line not justified is at the start
		}
	}
	if b.node != nil && b.node.DataAtom == atom.Center && align == "start" {
		off = (avail - width) / 2
	}
	if off < 0 && align != "right" && align != "end" && !(align == "justify" && b.st.Direction == "rtl") {
		off = 0
	}
	x := x0 + off
	// The items in the order they are drawn.
	ents := make([]lineEntry, 0, len(li))
	for _, k := range li {
		ents = append(ents, lineEntry{&items[k], trailing[k]})
	}
	if b.bidiOn {
		ents = visualOrder(ents, stack, b.bidiBase)
		stack = nil
		lastContent = -1
		for n, e := range ents {
			if !e.trailing && e.it.kind != itClose && e.it.kind != itBreak {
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
	}
	var spans []span
	seq := 0
	for _, sb := range os {
		if sb.box == wrap {
			continue // it paints nothing of its own
		}
		spans = append(spans, span{box: sb.box, start: x, seq: seq, dx: sb.dx, dy: sb.dy, shift: sb.shift})
		seq++
	}
	var decos []frag
	closeSpan := func(sp span, endX float64, isLast bool) {
		k := sp.box
		fk := l.font(k.st)
		top := baseline + sp.shift - fk.Ascent() - k.p[0] - k.b[0] + sp.dy
		bot := baseline + sp.shift + fk.Descent() + k.p[2] + k.b[2] + sp.dy
		left := sp.start + sp.dx
		if sp.first {
			left += k.m[3]
		}
		right := endX + sp.dx
		if isLast {
			right -= k.m[1]
		}
		r := Rect{left, top, max(0, right-left), bot - top}
		k.spanRects = append(k.spanRects, r)
		decos = append(decos, frag{kind: fDeco, x: r.X, y: r.Y, w: r.W, h: r.H, box: k, st: k.st, first: sp.first, last: isLast, seq: sp.seq})
	}
	var run *frag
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
			spans = append(spans, span{box: it.box, start: x, first: !it.synthetic, seq: seq, dx: top.dx, dy: top.dy, shift: top.shift})
			seq++
			x += it.w
		case itClose:
			flushRun()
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
			w := it.w
			if it.kind == itSpace && extra > 0 && n < lastContent {
				w += extra
			}
			var dx, dy, s float64
			if len(os) > 0 {
				top := os[len(os)-1]
				dx, dy, s = top.dx, top.dy, top.shift
			}
			if it.tab {
				// Blank, as wide as to the tab stop.
				flushRun()
				x += w
				continue
			}
			rtl := it.level%2 == 1
			if run != nil && run.st == it.st && run.font == it.font && extra == 0 && run.x+run.w == x+dx && run.rtl == rtl {
				if rtl {
					run.text = it.text + run.text // logical order
				} else {
					run.text += it.text
				}
				run.w += w
			} else {
				flushRun()
				run = &frag{kind: fText, x: x + dx, y: baseline + s + dy, w: w, text: it.text, st: it.st, font: it.font, rtl: rtl}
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
			case "bottom":
				ty = y + lineH - mb.H
			case "middle":
				ty = baseline + s - l.halfXHeight(ps) - mb.H/2
			case "text-top":
				ty = baseline + s - l.font(ps).Ascent()
			case "text-bottom":
				ty = baseline + s + l.font(ps).Descent() - mb.H
			default:
				ty = baseline + s - atomicBase(k2)
			}
			rx, ry := relativeOffset(k2.st, b.w, -1, b.st.Direction == "rtl")
			shift(k2, x-mb.X+dx+rx, ty-mb.Y+dy+ry)
			for _, sp := range spans {
				sp.box.spanRects = append(sp.box.spanRects, k2.borderBox())
			}
			ln.frags = append(ln.frags, frag{kind: fAtomic, box: k2})
			x += it.w
		case itBreak:
			flushRun()
		}
	}
	flushRun()
	for i := len(spans) - 1; i >= 0; i-- {
		closeSpan(spans[i], x, false)
	}
	sort.SliceStable(decos, func(i, j int) bool { return decos[i].seq < decos[j].seq })
	ln.frags = append(decos, ln.frags...)
	return ln
}

// inlineIntrinsic returns the min-content and max-content widths of
// inline content.
func (l *layouter) inlineIntrinsic(b *Box) (float64, float64) {
	items := l.itemize(b, true)
	var mn, mx, chunk, lineW, trailing float64
	// The indent is part of the first line, and of its first piece that
	// cannot be broken.
	if ind := b.st.TextIndent; !ind.IsPct() && indented(b) {
		chunk, lineW = ind.Px, ind.Px
	}
	lineStart := true // nothing on the line yet: collapsible spaces go
	for _, it := range items {
		if lineStart && it.kind == itSpace && it.collapsible {
			continue
		}
		if it.kind != itOpen && it.kind != itClose && it.kind != itAbs {
			lineStart = false
		}
		switch it.kind {
		case itBreak:
			mx = max(mx, lineW-trailing)
			mn = max(mn, chunk)
			lineW, chunk, trailing = 0, 0, 0
			lineStart = true
			continue
		case itAbs:
			continue
		case itFloat:
			mn = max(mn, it.minW)
			lineW += it.w
			continue
		case itAtomic:
			mn = max(mn, chunk+it.minW)
			chunk = 0
			lineW += it.w
			trailing = 0
			continue
		}
		if it.kind == itSpace && it.collapsible {
			trailing = it.w
		} else if it.kind != itClose {
			trailing = 0
		}
		lineW += it.w
		if it.kind == itSpace && it.breakAfter {
			mn = max(mn, chunk)
			chunk = 0
			continue
		}
		chunk += it.w
		if it.breakAfter {
			mn = max(mn, chunk)
			chunk = 0
		}
	}
	mn = max(mn, chunk)
	mx = max(mx, lineW-trailing)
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
		if p == nil || p.kind == kInline || k.isFloat() || k.outOfFlow() || k.kind == kTable || k.st.Display == "table-cell" || k.st.Display == "inline-block" {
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
		k.st = &c
		for _, kid := range k.kids {
			if kid.kind == kInline || kid.kind == kText || kid.kind == kBr {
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
		}
	}
	items := l.itemize(b, false)
	items, _ = l.bidiItems(b, items)
	for k, st := range saved {
		k.st = st
	}
	return items
}

// restyle gives k and its content the text properties of the parent
// style np instead of op.
func restyle(k *Box, op, np *Style) {
	old := k.st
	c := *old
	inheritFirstLine(&c, old, op, np)
	k.st = &c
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
	if all || st.LetterSpacing == op.LetterSpacing {
		c.LetterSpacing = np.LetterSpacing
	}
	if all || st.WordSpacing == op.WordSpacing {
		c.WordSpacing = np.WordSpacing
	}
	if all || st.TextTransform == op.TextTransform {
		c.TextTransform = np.TextTransform
	}
	if all {
		c.DecoAll = np.DecoAll
	} else {
		c.DecoAll = st.DecoAll | np.DecoAll
	}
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

// indented reports whether the first line of b is indented: not when b
// is an anonymous block after other boxes of its parent.
func indented(b *Box) bool {
	if b.node != nil || b.parent == nil || b.pseudo != "" {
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
