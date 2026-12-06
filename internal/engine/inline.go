package engine

import (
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
}

type line struct {
	y, h, baseline float64
	frags          []frag
}

func isCJK(r rune) bool {
	return r >= 0x2E80 && r <= 0x9FFF || r >= 0xAC00 && r <= 0xD7AF || r >= 0xF900 && r <= 0xFAFF || r >= 0xFF00 && r <= 0xFFEF || r >= 0x3040 && r <= 0x30FF
}

func transform(s string, st *Style) string {
	switch st.TextTransform {
	case "uppercase":
		return strings.ToUpper(s)
	case "lowercase":
		return strings.ToLower(s)
	case "capitalize":
		var b strings.Builder
		prevLetter := false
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
	measure   bool // for intrinsic sizes: do not lay out atomic boxes
	cbW, cbH  float64
}

func (z *itemizer) width(st *Style, f Font, s string) float64 {
	w := f.Width(s)
	if st.LetterSpacing != 0 {
		w += st.LetterSpacing * float64(utf8.RuneCountInString(s))
	}
	return w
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
	z.add(item{kind: itText, text: s, st: st, font: f, w: z.width(st, f, s)})
	z.lastSpace = false
}

func (z *itemizer) add(it item) { z.items = append(z.items, it) }

func (z *itemizer) text(s string, st *Style) {
	f := z.l.font(st)
	s = transform(s, st)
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
					z.lastSpace = true
					continue
				}
				if z.lastSpace && word.Len() == 0 {
					continue
				}
				flush()
				sp := " "
				w := z.width(st, f, sp) + st.WordSpacing
				z.add(item{kind: itSpace, text: sp, st: st, font: f, w: w, breakAfter: wrap, collapsible: true})
				z.lastSpace = true
			case '​':
				flush()
				z.add(item{kind: itSpace, st: st, font: f, breakAfter: wrap})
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
				z.add(item{kind: itSpace, text: sp, st: st, font: f, w: z.width(st, f, sp), breakAfter: wrap})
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
		z.lastSpace = true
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
		z.add(item{kind: itOpen, box: k, st: k.st, font: f, w: k.m[3] + k.b[3] + k.p[3]})
		for _, c := range k.kids {
			c.parent = k
			z.walk(c)
		}
		z.add(item{kind: itClose, box: k, st: k.st, font: f, w: k.m[1] + k.b[1] + k.p[1]})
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
	z := &itemizer{l: l, lastSpace: true, measure: measure, cbW: b.w, cbH: b.cssHeight}
	if b.st.Display == "list-item" && b.st.ListPos == "inside" {
		if t, ok := markerText(b.st, b.listNumber); ok {
			if t == "" {
				// Triangles from WGL4, which every Windows text font has.
				t = map[string]string{"circle": "◦ ", "square": "▪ ", "disclosure-closed": "► ", "disclosure-open": "▼ "}[b.st.ListType]
				if t == "" {
					t = "• "
				}
			}
			f := l.font(b.st)
			z.add(item{kind: itText, text: t, st: b.st, font: f, w: f.Width(t)})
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
	b.lines = nil
	f := l.font(b.st)
	strutH := b.st.lineHeightPx(f.LineHeight())
	y := b.y
	var stack []*Box // inline boxes open at the start of the line
	var pending []*Box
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
		fl.list = append(fl.list, floatBox{r: k.marginBox(), left: k.st.Float == "left"})
	}
	for guard := 0; pos < len(items) && guard < 100000; guard++ {
		x0, x1 := fl.space(y, strutH, b.x, b.x+b.w)
		indent := 0.0
		if first {
			indent = b.st.TextIndent.Resolve(b.w)
		}
		avail := x1 - x0 - indent
		var li []int
		width := 0.0
		content := false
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
				forced = true
				break fill
			case itFloat:
				k := it.box
				if k.placed {
					i++
					continue
				}
				k.placed = true
				k.parent = b
				l.layoutAtomic(k, b.w, b.cssHeight)
				fw := k.marginBox().W
				if !content || width+fw <= avail {
					placeFloat(k, y)
					nx0, nx1 := fl.space(y, strutH, b.x, b.x+b.w)
					avail += (nx1 - nx0) - (x1 - x0)
					x0, x1 = nx0, nx1
				} else {
					pending = append(pending, k)
				}
				i++
				continue
			case itAbs:
				it.box.parent = b
				it.box.staticX = x0 + indent + width
				it.box.staticY = y
				if it.box.st.IsBlockLevel() || it.box.st.Display == "block" {
					if content {
						it.box.staticY = y + strutH
					}
					it.box.staticX = b.x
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
			if content && width+it.w > avail+0.01 && it.kind != itSpace && it.kind != itClose {
				if lastBreak >= 0 {
					i = li[lastBreak] + 1
					li = li[:lastBreak+1]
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
			li = append(li, i)
			width += it.w
			if it.kind == itText || it.kind == itAtomic || it.kind == itSpace && !it.collapsible {
				content = true
			}
			if it.breakAfter {
				lastBreak = len(li) - 1
			}
			i++
		}
		if !content && !forced && i < len(items) && fl != nil && (x0 > b.x || x1 < b.x+b.w) && len(li) > 0 {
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
		ln := l.finishLine(b, items, li, stack, x0+indent, avail, y, forced || pos >= len(items), first)
		first = false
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
			b.lines = append(b.lines, ln)
			y += ln.h
		}
		for _, k := range pending {
			placeFloat(k, y)
		}
		pending = nil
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
			if it.box.b[1]+it.box.b[3]+it.box.p[1]+it.box.p[3] > 0 {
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
	push := func(os []openBox, k *Box) []openBox {
		ps := parentStyle(os)
		s := valignShift(k.st, ps)
		var dx, dy float64
		if len(os) > 0 {
			s += os[len(os)-1].shift
			dx, dy = os[len(os)-1].dx, os[len(os)-1].dy
		}
		rx, ry := relativeOffset(k.st, b.w, -1)
		return append(os, openBox{box: k, shift: s, dx: dx + rx, dy: dy + ry})
	}
	var os []openBox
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
		if k.kind != kReplaced && k.hasBase && k.st.Overflow == "visible" {
			return k.lastBase - mb.Y
		}
		return mb.H
	}
	for _, sb := range os {
		a, d := half(sb.box.st, l.font(sb.box.st))
		above, below = max(above, a-sb.shift), max(below, d+sb.shift)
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
			above, below = max(above, a-s), max(below, d+s)
		case itOpen:
			os = push(os, it.box)
			a, d := half(it.box.st, it.font)
			s := curShift()
			above, below = max(above, a-s), max(below, d+s)
		case itClose:
			if len(os) > 0 {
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
				c := ps.FontSize * 0.25
				above, below = max(above, mb.H/2+c-s), max(below, mb.H/2-c+s)
			case "text-top":
				pa := l.font(ps).Ascent()
				above, below = max(above, pa-s), max(below, mb.H-pa+s)
			case "text-bottom":
				pd := l.font(ps).Descent()
				above, below = max(above, mb.H-pd-s), max(below, pd+s)
			default:
				base := atomicBase(k2)
				above, below = max(above, base-s), max(below, mb.H-base+s)
			}
		}
	}
	lineH := above + below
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
	extra := 0.0
	off := 0.0
	switch align {
	case "right", "end":
		off = avail - width
	case "center":
		off = (avail - width) / 2
	case "justify":
		if !last && spaces > 0 && avail > width {
			extra = (avail - width) / float64(spaces)
		}
	}
	if b.node != nil && b.node.DataAtom == atom.Center && align == "start" {
		off = (avail - width) / 2
	}
	if off < 0 && align != "right" && align != "end" {
		off = 0
	}
	x := x0 + off
	// Fragments.
	os = os[:0]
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
	for n, k := range li {
		it := &items[k]
		switch it.kind {
		case itOpen:
			flushRun()
			os = push(os, it.box)
			top := os[len(os)-1]
			spans = append(spans, span{box: it.box, start: x, first: true, seq: seq, dx: top.dx, dy: top.dy, shift: top.shift})
			seq++
			x += it.w
		case itClose:
			flushRun()
			x += it.w
			if len(spans) > 0 {
				closeSpan(spans[len(spans)-1], x, true)
				spans = spans[:len(spans)-1]
			}
			if len(os) > 0 {
				os = os[:len(os)-1]
			}
		case itText, itSpace:
			if trailing[k] {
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
			if run != nil && run.st == it.st && run.font == it.font && extra == 0 && run.x+run.w == x+dx {
				run.text += it.text
				run.w += w
			} else {
				flushRun()
				run = &frag{kind: fText, x: x + dx, y: baseline + s + dy, w: w, text: it.text, st: it.st, font: it.font}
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
				ty = baseline + s - ps.FontSize*0.25 - mb.H/2
			case "text-top":
				ty = baseline + s - l.font(ps).Ascent()
			case "text-bottom":
				ty = baseline + s + l.font(ps).Descent() - mb.H
			default:
				ty = baseline + s - atomicBase(k2)
			}
			rx, ry := relativeOffset(k2.st, b.w, -1)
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
	for _, it := range items {
		switch it.kind {
		case itBreak:
			mx = max(mx, lineW-trailing)
			lineW, chunk, trailing = 0, 0, 0
			continue
		case itAbs:
			continue
		case itFloat:
			mn = max(mn, it.minW)
			lineW += it.w
			continue
		case itAtomic:
			mn = max(mn, chunk, it.minW)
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
	indent := b.st.TextIndent.Px
	return mn, max(mx+indent, mn)
}
