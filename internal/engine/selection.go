package engine

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TextPos is a place in the text of a page: before byte Off of the text
// of Ops[Op]. Text is selected from one TextPos to another, in the order
// the page paints its text, as browsers select it in document order.
type TextPos struct {
	Op, Off int
}

// Before tells whether a comes before b.
func (a TextPos) Before(b TextPos) bool {
	return a.Op < b.Op || a.Op == b.Op && a.Off < b.Off
}

// selectable tells whether an op is text that a selection can start or
// end in, at a place along it.
func selectable(op *Op) bool {
	return op.Kind == OpText && op.Font != nil && !op.Fixed && op.Text != ""
}

// textBox returns the rectangle of the text of an op, or false for text
// turned in a vertical line, which a selection takes whole.
func textBox(op *Op) (Rect, bool) {
	if op.Rot != 0 || op.ScaleX != 0 {
		return Rect{}, false
	}
	w := op.width(len(op.Text))
	return Rect{X: op.X, Y: op.Y - op.Font.Ascent(), W: w, H: op.Font.Ascent() + op.Font.Descent()}, true
}

// width is the advance of the first n bytes of the text of an op.
func (op *Op) width(n int) float64 {
	s := op.Text[:n]
	return op.Font.Width(s) + op.Spacing*float64(utf8.RuneCountInString(s))
}

// textClip returns the area that op i is clipped to on the page, false
// when it is not clipped.
func (p *Page) textClip(i int) (Rect, bool) {
	if p.clipOf == nil {
		p.clipOf = make([]int32, len(p.Ops))
		var stack []int32 // indexes in clipRects, -1 for an unknown one
		p.clipRects = nil
		for j := range p.Ops {
			op := &p.Ops[j]
			switch op.Kind {
			case OpClip, OpMask:
				top := int32(-1)
				if len(stack) > 0 {
					top = stack[len(stack)-1]
				}
				r := op.R
				if op.Fixed || op.Kind == OpMask {
					stack = append(stack, top) // in the viewport, or of a mask: left out
					break
				}
				if top >= 0 {
					r = r.Intersect(p.clipRects[top])
				}
				p.clipRects = append(p.clipRects, r)
				stack = append(stack, int32(len(p.clipRects)-1))
			case OpUnclip:
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			}
			p.clipOf[j] = -1
			if len(stack) > 0 {
				p.clipOf[j] = stack[len(stack)-1]
			}
		}
	}
	if i >= len(p.clipOf) || p.clipOf[i] < 0 {
		return Rect{}, false
	}
	return p.clipRects[p.clipOf[i]], true
}

// shows tells whether the text of op i shows in the clips it is in, so
// that a selection can start in it.
func (p *Page) shows(i int, r Rect) bool {
	c, ok := p.textClip(i)
	if !ok {
		return true
	}
	in := r.Intersect(c)
	return in.W > 0 && in.H > 0
}

// TextPosAt returns the place in the text nearest to x, y on the page:
// in the line at that height, or the nearest line. It returns false for a
// page without text.
func (p *Page) TextPosAt(x, y float64) (TextPos, bool) {
	best, bestScore := -1, math.Inf(1)
	top, bottom := math.Inf(1), math.Inf(-1)
	for i := range p.Ops {
		op := &p.Ops[i]
		if !selectable(op) {
			continue
		}
		r, ok := textBox(op)
		if !ok || !p.shows(i, r) {
			continue
		}
		top, bottom = math.Min(top, r.Y), math.Max(bottom, r.Bottom())
		dy := math.Max(0, math.Max(r.Y-y, y-r.Bottom()))
		dx := math.Max(0, math.Max(r.X-x, x-r.Right()))
		// The line comes first, then the place along it.
		if score := dy*1e6 + dx; score < bestScore {
			best, bestScore = i, score
		}
	}
	switch {
	case best < 0:
		return TextPos{}, false
	case y < top:
		// Above all the text is its start, below it its end.
		return p.FirstTextPos(), true
	case y > bottom:
		return p.LastTextPos(), true
	}
	op := &p.Ops[best]
	if op.RTL {
		// Logical order runs against x; take the run whole, from the
		// side nearest to the point.
		if r, _ := textBox(op); x < r.X+r.W/2 {
			return TextPos{best, len(op.Text)}, true
		}
		return TextPos{best, 0}, true
	}
	off, bestD := 0, math.Inf(1)
	for i := 0; ; {
		if d := math.Abs(op.X + op.width(i) - x); d < bestD {
			off, bestD = i, d
		}
		if i >= len(op.Text) {
			break
		}
		_, n := utf8.DecodeRuneInString(op.Text[i:])
		i += n
	}
	return TextPos{best, off}, true
}

// FirstTextPos and LastTextPos are the start and end of the text of the
// page, for selecting all of it.
func (p *Page) FirstTextPos() TextPos {
	for i := range p.Ops {
		if selectable(&p.Ops[i]) {
			return TextPos{i, 0}
		}
	}
	return TextPos{}
}

func (p *Page) LastTextPos() TextPos {
	for i := len(p.Ops) - 1; i >= 0; i-- {
		if selectable(&p.Ops[i]) {
			return TextPos{i, len(p.Ops[i].Text)}
		}
	}
	return TextPos{}
}

// span calls f with each op between a and b with the part of its text
// selected, from byte from to byte to.
func (p *Page) span(a, b TextPos, f func(i int, op *Op, from, to int)) {
	if b.Before(a) {
		a, b = b, a
	}
	for i := a.Op; i <= b.Op && i < len(p.Ops); i++ {
		op := &p.Ops[i]
		if !selectable(op) {
			continue
		}
		from, to := 0, len(op.Text)
		if i == a.Op {
			from = min(a.Off, to)
		}
		if i == b.Op {
			to = min(b.Off, to)
		}
		if op.RTL && from < to {
			from, to = 0, len(op.Text)
		}
		if from < to {
			f(i, op, from, to)
		}
	}
}

// SelectionRects returns the rectangles on the page that the text from a
// to b covers.
func (p *Page) SelectionRects(a, b TextPos) []Rect {
	var rs []Rect
	p.span(a, b, func(i int, op *Op, from, to int) {
		r, ok := textBox(op)
		if !ok {
			return
		}
		if !op.RTL {
			x0, x1 := op.X+op.width(from), op.X+op.width(to)
			r.X, r.W = x0, x1-x0
		}
		if c, ok := p.textClip(i); ok {
			if r = r.Intersect(c); r.W <= 0 || r.H <= 0 {
				return
			}
		}
		rs = append(rs, r)
	})
	return rs
}

// TextBetween returns the text from a to b, with a line break between
// lines.
func (p *Page) TextBetween(a, b TextPos) string {
	var sb strings.Builder
	lastY := math.Inf(-1)
	p.span(a, b, func(_ int, op *Op, from, to int) {
		if !math.IsInf(lastY, -1) && op.Y > lastY+1 {
			sb.WriteByte('\n')
		}
		lastY = op.Y
		sb.WriteString(op.Text[from:to])
	})
	return sb.String()
}

// OverText tells whether x, y on the page is on text that can be
// selected, where a browser shows a text cursor.
func (p *Page) OverText(x, y float64) bool {
	for i := range p.Ops {
		op := &p.Ops[i]
		if !selectable(op) {
			continue
		}
		if r, ok := textBox(op); ok && r.Contains(x, y) && p.shows(i, Rect{x, y, 1, 1}) {
			return true
		}
	}
	return false
}

// selWordChar tells whether r is part of a word, for selecting words.
func selWordChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_' || r == '\''
}

// WordAt returns the start and end of the word at pos, as a double
// click selects it: the letters and digits around it, or the spaces or
// the one other character there.
func (p *Page) WordAt(pos TextPos) (TextPos, TextPos) {
	if pos.Op < 0 || pos.Op >= len(p.Ops) || !selectable(&p.Ops[pos.Op]) {
		return pos, pos
	}
	op := &p.Ops[pos.Op]
	s := op.Text
	if op.RTL {
		return TextPos{pos.Op, 0}, TextPos{pos.Op, len(s)}
	}
	off := min(pos.Off, len(s))
	if off == len(s) && off > 0 {
		// After the last letter: the word that ends there.
		_, n := utf8.DecodeLastRuneInString(s)
		off -= n
	}
	r, n := utf8.DecodeRuneInString(s[off:])
	same := func(c rune) bool { return c == r }
	switch {
	case selWordChar(r):
		same = selWordChar
	case unicode.IsSpace(r):
		same = unicode.IsSpace
	}
	from, to := off, off+n
	for from > 0 {
		c, n := utf8.DecodeLastRuneInString(s[:from])
		if !same(c) {
			break
		}
		from -= n
	}
	for to < len(s) {
		c, n := utf8.DecodeRuneInString(s[to:])
		if !same(c) {
			break
		}
		to += n
	}
	a, b := TextPos{pos.Op, from}, TextPos{pos.Op, to}
	if same(r) && selWordChar(r) {
		// A word may go on in the next or the last op, as where its
		// style changes.
		a, b = p.wordBack(a), p.wordOn(b)
	}
	return a, b
}

// wordOn and wordBack carry a word on into the text ops after and before
// it on the same line.
func (p *Page) wordOn(b TextPos) TextPos {
	for b.Off == len(p.Ops[b.Op].Text) {
		i := p.nextText(b.Op, 1)
		if i < 0 || !p.sameLine(b.Op, i) {
			break
		}
		s, to := p.Ops[i].Text, 0
		for to < len(s) {
			c, n := utf8.DecodeRuneInString(s[to:])
			if !selWordChar(c) {
				break
			}
			to += n
		}
		if to == 0 {
			break
		}
		b = TextPos{i, to}
	}
	return b
}

func (p *Page) wordBack(a TextPos) TextPos {
	for a.Off == 0 {
		i := p.nextText(a.Op, -1)
		if i < 0 || !p.sameLine(i, a.Op) {
			break
		}
		s := p.Ops[i].Text
		from := len(s)
		for from > 0 {
			c, n := utf8.DecodeLastRuneInString(s[:from])
			if !selWordChar(c) {
				break
			}
			from -= n
		}
		if from == len(s) {
			break
		}
		a = TextPos{i, from}
	}
	return a
}

// nextText returns the next selectable text op after i (dir 1) or before
// it (dir -1), or -1.
func (p *Page) nextText(i, dir int) int {
	for i += dir; i >= 0 && i < len(p.Ops); i += dir {
		if selectable(&p.Ops[i]) {
			return i
		}
	}
	return -1
}

// sameLine tells whether text ops i and j sit on the same line and touch.
func (p *Page) sameLine(i, j int) bool {
	a, b := &p.Ops[i], &p.Ops[j]
	ra, ok := textBox(a)
	rb, ok2 := textBox(b)
	return ok && ok2 && math.Abs(a.Y-b.Y) < 1 && math.Abs(ra.Right()-rb.X) < 1
}

// ParagraphAt returns the start and end of the paragraph at pos, as a
// triple click selects it: the lines of text around it that follow one
// another without a gap.
func (p *Page) ParagraphAt(pos TextPos) (TextPos, TextPos) {
	if pos.Op < 0 || pos.Op >= len(p.Ops) || !selectable(&p.Ops[pos.Op]) {
		return pos, pos
	}
	// near tells whether text op j comes right after i: on its line, or
	// on the next line with no more than a third of a line between.
	near := func(i, j int) bool {
		ri, ok := textBox(&p.Ops[i])
		rj, ok2 := textBox(&p.Ops[j])
		if !ok || !ok2 {
			return false
		}
		if math.Abs(p.Ops[i].Y-p.Ops[j].Y) < 1 {
			return true
		}
		h := max(ri.H, rj.H)
		return rj.Y >= ri.Y+ri.H/2 && rj.Y-ri.Bottom() <= h/3
	}
	first, last := pos.Op, pos.Op
	for {
		i := p.nextText(first, -1)
		if i < 0 || !near(i, first) {
			break
		}
		first = i
	}
	for {
		i := p.nextText(last, 1)
		if i < 0 || !near(last, i) {
			break
		}
		last = i
	}
	return TextPos{first, 0}, TextPos{last, len(p.Ops[last].Text)}
}

// CharPosAt is TextPosAt, but before the character under x rather than at
// the nearest boundary between characters, for picking a word.
func (p *Page) CharPosAt(x, y float64) (TextPos, bool) {
	pos, ok := p.TextPosAt(x, y)
	if !ok || pos.Off == 0 {
		return pos, ok
	}
	op := &p.Ops[pos.Op]
	if !op.RTL && op.Rot == 0 && op.ScaleX == 0 && op.X+op.width(pos.Off) > x {
		_, n := utf8.DecodeLastRuneInString(op.Text[:pos.Off])
		pos.Off -= n
	}
	return pos, true
}
