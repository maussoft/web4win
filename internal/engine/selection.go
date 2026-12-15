package engine

import (
	"math"
	"strings"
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
		if !ok {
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
func (p *Page) span(a, b TextPos, f func(op *Op, from, to int)) {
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
			f(op, from, to)
		}
	}
}

// SelectionRects returns the rectangles on the page that the text from a
// to b covers.
func (p *Page) SelectionRects(a, b TextPos) []Rect {
	var rs []Rect
	p.span(a, b, func(op *Op, from, to int) {
		r, ok := textBox(op)
		if !ok {
			return
		}
		if !op.RTL {
			x0, x1 := op.X+op.width(from), op.X+op.width(to)
			r.X, r.W = x0, x1-x0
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
	p.span(a, b, func(op *Op, from, to int) {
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
		if r, ok := textBox(op); ok && r.Contains(x, y) {
			return true
		}
	}
	return false
}
