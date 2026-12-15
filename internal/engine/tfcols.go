package engine

import "math"

// A transform applies to each piece of a box that the columns of a
// multi-column container break on its own, with its transform-origin in
// that piece (CSS Fragmentation 3, 5.4): the content of the box that
// overflows it into later columns, also that of absolutely positioned
// boxes in it, is in pieces of it that are empty, at the top of those
// columns.

// tfFrag is a piece of a transformed box: the transform applies to what
// is in clip, the column of the piece, from its border box ref.
type tfFrag struct {
	ref, clip Rect
}

func (f *tfFrag) move(dx, dy float64) {
	f.ref.X += dx
	f.ref.Y += dy
	f.clip.X += dx
	f.clip.Y += dy
}

// tfCol is where a transformed box is in the single column of the
// multi-column container m: its border box r, and how far it and what
// overflows it reach, from start to end.
type tfCol struct {
	m          *Box
	r          Rect
	start, end float64
}

// transformed keeps where the transformed box k is in the single column,
// before p moves it, and sets its pieces.
func (p *mcPlacer) transformed(k *Box) {
	m := p.owner
	if m == nil || m.mcol == nil || len(m.mcol.pieces) == 0 || len(p.pieces) == 0 || &m.mcol.pieces[0] != &p.pieces[0] && !p.own || p.stop != 0 {
		return
	}
	k.tfCol = &tfCol{m: m, r: k.borderBox(), start: k.borderBox().Y, end: flowBottom(k)}
	k.setTfFrags(p.pieces, 0)
}

// setTfFrags sets the pieces of transformed box k, from the columns
// pieces of the multi-column container that k is in, when relative
// offsets moved it rel down from where the columns put it.
func (k *Box) setTfFrags(pieces []colPiece, rel float64) {
	t := k.tfCol
	k.tfFrags = nil
	r := t.r
	r.Y -= rel
	t.start -= rel
	t.end -= rel
	defer func() {
		t.start += rel
		t.end += rel
	}()
	c0, c1 := pieceAt(pieces, min(r.Y, t.start)), pieceAt(pieces, max(r.Y, t.end-2*mcEps))
	if c1 <= c0 {
		return
	}
	// Absolutely positioned boxes above it are in empty pieces of it, at
	// their top in the column.
	first := pieceAt(pieces, r.Y)
	// Far enough for what overflows, near enough to draw the clip
	// through the transform precisely.
	const far = 4000
	w := t.m.mcol.w
	row := func(c colPiece) float64 { return c.s + c.dy - c.te }
	for i := c0; i <= c1; i++ {
		c := pieces[i]
		if c.span != nil {
			continue
		}
		top, bot := max(r.Y, c.s), r.Bottom()
		if i < c1 {
			bot = min(bot, pieces[i+1].s)
		}
		empty := i < first || c.s >= r.Bottom()-mcEps
		if i < first {
			top = max(t.start, c.s)
			bot = top
		}
		ref := Rect{r.X + c.dx, top + c.dy, r.W, max(0, bot-top)}
		if !empty {
			// The relative offsets move the pieces of the box with what
			// is in them, its empty pieces stay in their columns.
			ref.Y += rel
		}
		// The column, up to the middle of the gaps beside it.
		x0, x1 := t.m.x+c.dx, t.m.x+c.dx+w
		left, right := x0-far, x1+far
		for j, o := range pieces {
			if j == i || o.span != nil || math.Abs(row(o)-row(c)) > mcEps {
				continue
			}
			if o.dx < c.dx {
				left = max(left, x0-(c.dx-o.dx-w)/2)
			} else if o.dx > c.dx {
				right = min(right, x1+(o.dx-c.dx-w)/2)
			}
		}
		cl := Rect{X: left, Y: ref.Y - far, W: right - left}
		if i > c0 {
			cl.Y = row(c)
		}
		cl.H = ref.Bottom() + far - cl.Y
		if n := pieces[min(i+1, c1)]; i < c1 && (n.span != nil || row(n) > row(c)+mcEps) {
			cl.H = row(c) + c.h - cl.Y
		}
		cl.Y += rel
		k.tfFrags = append(k.tfFrags, tfFrag{ref: ref, clip: cl})
	}
}

// tfAbs adds the columns that absolutely positioned box b reaches to the
// pieces of the transformed boxes that it is in, after absInColumns put
// it in them.
func tfAbs(b *Box) {
	start, end := b.borderBox().Y, flowBottom(b)
	if len(b.colFrags) == 0 {
		start -= b.colDY
		end -= b.colDY
	}
	for a := absCB(b); a != nil; a = a.parent {
		if t := a.tfCol; t != nil && (end > t.end+mcEps || start < t.start-mcEps) {
			t.start, t.end = min(t.start, start), max(t.end, end)
			rel := relTo(a, t.m)
			t.m.addCols(t.end - rel)
			a.setTfFrags(t.m.mcol.pieces, rel)
		}
		if a.mcol != nil {
			return
		}
	}
}
