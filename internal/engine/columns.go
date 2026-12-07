package engine

import (
	"cmp"
	"math"
	"slices"
)

// A multi-column container lays out its content in one column, as tall as
// it gets, and then cuts that into columns: at the tops of lines and of
// boxes that cannot break, so that each fits in the column height, which
// balancing makes as low as it can be. Each piece then moves to its
// column. The blocks that the cuts go through stay where they are, and
// paint their backgrounds and borders once per piece, see colFrag.

// multicol is the layout of a multi-column container.
type multicol struct {
	n        int     // the column count
	w, gap   float64 // the column width and gap
	fullW    float64 // the content width of the container
	spanners []*Box
	sets     []colSet
}

// colSet is a row of columns between spanners, in page coordinates: its
// columns are at the left of the container plus i times w + gap (from
// the right in a right-to-left container).
type colSet struct {
	top, h float64
	n      int // the columns that have content
	cols   int // the columns, with those that only boxes go through
}

// colFrag is the piece of a block in one column: the part of it between
// top and bottom (in page coordinates, in its column) is painted moved by
// dx and dy.
type colFrag struct {
	top, bottom float64
	dx, dy      float64
}

// columnGap is the used column-gap of a multi-column container: normal
// is 1em.
func columnGap(st *Style, w float64) float64 {
	if !st.colGapSet {
		return st.FontSize
	}
	return max(0, st.ColGap.Resolve(w))
}

// columnCount returns the used column count and width for a content
// width u (CSS Multi-column Layout 3.4).
func columnCount(st *Style, u, gap float64) (int, float64) {
	c := &st.Cols
	n := c.Count
	if !c.Width.Auto {
		cw := max(1, c.Width.Resolve(u))
		fit := max(1, int(math.Floor((u+gap)/(cw+gap))))
		if n == 0 || fit < n {
			n = fit
		}
	}
	n = max(1, n)
	return n, max(0, (u+gap)/float64(n)-gap)
}

// unit kinds: what the column breaks go between.
const (
	uLine  = iota // a line box
	uMono         // a box that does not break
	uAvoid        // a box with break-inside: avoid, which breaks only when taller than a column
	uSoft         // a box without content, which breaks anywhere
)

type mcUnit struct {
	top, bot float64
	breakY   float64 // where a break before it goes: the top of the boxes that start with it
	kind     int8
	forced   bool // a forced break before it
	avoid    bool // break-before or break-after avoids a break before it
	// For lines: the index of the line in its block, the number of
	// lines, and the orphans and widows of the block.
	line, lines    int
	orphans, widow int
}

// mcSeg is the content between two spanners, or before or after them.
type mcSeg struct {
	units      []mcUnit
	start, end float64
	spanner    *Box // the spanner after it, if any
}

type mcCollect struct {
	segs      []mcSeg
	pendTop   float64
	pendForce bool
	pendAvoid bool
	m         *multicol
}

func (c *mcCollect) seg() *mcSeg { return &c.segs[len(c.segs)-1] }

func (c *mcCollect) add(u mcUnit) {
	u.breakY = min(u.top, c.pendTop)
	u.forced, u.avoid = c.pendForce, c.pendAvoid && !c.pendForce
	c.pendTop, c.pendForce, c.pendAvoid = math.Inf(1), false, false
	s := c.seg()
	s.units = append(s.units, u)
	s.end = max(s.end, u.bot)
}

// monolithic tells that a box in the columns is not broken.
func monolithic(k *Box) bool {
	return k.kind != kBlock && k.kind != kGrid && k.kind != kFlex || clips(k) && scrolls(k) || k.mcol != nil || k.isInlineLevel() || k.st.ContainSize&2 != 0
}

// float adds the units of a float, which breaks as a block does.
func (c *mcCollect) float(f *Box) {
	r := f.borderBox()
	if monolithic(f) {
		c.add(mcUnit{top: r.Y, bot: r.Bottom(), kind: uMono})
		return
	}
	if avoidBreak(f.st.Cols.Inside) {
		c.add(mcUnit{top: r.Y, bot: r.Bottom(), kind: uAvoid})
	}
	n := len(c.seg().units)
	c.collect(f)
	if n == len(c.seg().units) {
		c.add(mcUnit{top: r.Y, bot: r.Bottom(), kind: uSoft})
	}
	c.seg().end = max(c.seg().end, r.Bottom())
}

// collect lists the units of the content of b.
func (c *mcCollect) collect(b *Box) {
	if b.kind == kGrid || b.kind == kFlex {
		// The columns break between the rows of a grid or the lines of
		// a flex container.
		var items []*Box
		for _, k := range b.kids {
			k.colFrags = nil
			if !k.outOfFlow() {
				items = append(items, k)
			}
		}
		slices.SortStableFunc(items, func(a, b *Box) int { return cmp.Compare(a.borderBox().Y, b.borderBox().Y) })
		for _, k := range items {
			r := k.borderBox()
			c.add(mcUnit{top: r.Y, bot: r.Bottom(), kind: uMono})
		}
		return
	}
	if b.inlineFC {
		orph, wid := 2, 2
		if b.st.Cols.Orphans > 0 {
			orph = b.st.Cols.Orphans
		}
		if b.st.Cols.Widows > 0 {
			wid = b.st.Cols.Widows
		}
		for i, ln := range b.lines {
			c.add(mcUnit{top: ln.y, bot: ln.y + ln.h, kind: uLine, line: i, lines: len(b.lines), orphans: orph, widow: wid})
		}
		var floats func(k *Box)
		floats = func(k *Box) {
			for _, f := range k.kids {
				f.colFrags = nil
				switch {
				case f.isFloat():
					c.float(f)
				case f.kind == kInline:
					floats(f)
				}
			}
		}
		floats(b)
		return
	}
	for _, k := range b.kids {
		k.colFrags = nil
		if k.outOfFlow() || k == b.legend && b.mcol != nil {
			continue // the legend of a fieldset is in its border
		}
		r := k.borderBox()
		if k.isFloat() {
			c.float(k)
			continue
		}
		if containsBox(c.m.spanners, k) {
			s := c.seg()
			mb := k.marginBox()
			s.end = max(s.start, min(s.end, mb.Y))
			s.spanner = k
			c.segs = append(c.segs, mcSeg{start: mb.Bottom(), end: mb.Bottom()})
			c.pendTop, c.pendForce, c.pendAvoid = math.Inf(1), false, false
			continue
		}
		if forcedBreak(k.st.Cols.Before) {
			c.pendForce = true
		}
		if avoidBreak(k.st.Cols.Before) {
			c.pendAvoid = true
		}
		c.pendTop = min(c.pendTop, r.Y)
		if monolithic(k) {
			c.add(mcUnit{top: r.Y, bot: r.Bottom(), kind: uMono})
		} else {
			if avoidBreak(k.st.Cols.Inside) {
				// It goes first, and takes the pending break.
				c.add(mcUnit{top: r.Y, bot: r.Bottom(), kind: uAvoid})
				c.pendTop = r.Y
			}
			seg, n := len(c.segs), len(c.seg().units)
			c.collect(k)
			if seg == len(c.segs) && n == len(c.seg().units) {
				c.add(mcUnit{top: r.Y, bot: r.Bottom(), kind: uSoft})
			}
			if s := c.seg(); seg == len(c.segs) {
				s.end = max(s.end, r.Bottom())
			}
		}
		if forcedBreak(k.st.Cols.After) {
			c.pendForce = true
		}
		if avoidBreak(k.st.Cols.After) {
			c.pendAvoid = true
		}
	}
}

const mcEps = 0.01

// columns returns where the columns start when the content of seg is cut
// into columns h high, the least height more that would save a break
// (+Inf if none would), and the number of breaks that break-before,
// break-after or break-inside avoid.
func (s *mcSeg) columns(h float64) ([]float64, float64, int) {
	start, used := s.start, s.start
	softEnd := s.start // the end of the boxes without content so far
	starts := []float64{s.start}
	need := math.Inf(1)
	bad := 0
	avoidTop, avoidBot := 0.0, 0.0 // the box with break-inside: avoid that is open
	// Empty space breaks at least a pixel apart, into a limited number
	// of columns.
	const maxCols = 1000
	step := max(h, 1)
	newCol := func(y, more float64) {
		starts = append(starts, y)
		start, used = y, y
		if more > mcEps {
			need = min(need, more)
		}
		if y > avoidTop+mcEps && y < avoidBot-mcEps {
			bad++
		}
	}
	for i, u := range s.units {
		if u.avoid && u.breakY > start+mcEps && (u.breakY >= start+h-mcEps || u.bot > start+h+mcEps) {
			bad++
		}
		if u.forced && u.breakY > start+mcEps {
			newCol(u.breakY, math.Inf(1))
		}
		for u.breakY > start+mcEps && u.breakY >= start+h-mcEps && len(starts) < maxCols {
			more := u.breakY - (start + h) + mcEps
			if u.kind != uSoft {
				more = u.bot - (start + h)
			}
			at := max(start+step, min(used, u.breakY))
			if max(used, softEnd) <= start+h+mcEps && u.breakY < start+h+step {
				// Only margins before it: they are truncated.
				at = u.breakY
			}
			newCol(at, more)
		}
		if u.kind != uSoft && u.bot > start+h+mcEps && u.breakY > start+mcEps && (u.kind != uAvoid || u.bot-u.breakY <= h+mcEps) {
			at := u.breakY
			if u.kind == uLine && u.lines > 1 {
				// Orphans and widows: the break goes before an
				// earlier line when it can.
				j := u.line
				if u.lines-j < u.widow {
					j = u.lines - u.widow
				}
				if j < u.orphans {
					j = 0
				}
				if j < u.line {
					if y := s.units[i-(u.line-j)].breakY; y > start+mcEps {
						at = y
					}
				}
			}
			newCol(at, u.bot-(start+h))
		}
		if u.kind != uSoft {
			used = max(used, u.bot)
		} else {
			softEnd = max(softEnd, u.bot)
		}
		if u.kind == uAvoid {
			avoidTop, avoidBot = u.top, u.bot
		}
	}
	for s.end > max(start+step, used)+mcEps && len(starts) < maxCols {
		newCol(max(start+step, used), s.end-(start+h))
	}
	return starts, need, bad
}

// from returns the content of s from y on.
func (s *mcSeg) from(y float64) *mcSeg {
	if y <= s.start+mcEps {
		return s
	}
	r := &mcSeg{start: y, end: max(y, s.end), spanner: s.spanner}
	for _, u := range s.units {
		if u.bot > y+mcEps || u.breakY >= y-mcEps {
			r.units = append(r.units, u)
		}
	}
	return r
}

// filled returns the number of columns that have content.
func (s *mcSeg) filled(starts []float64) int {
	n := 0
	for _, u := range s.units {
		for n < len(starts) && starts[n] <= u.breakY+mcEps {
			n++
		}
	}
	return n
}

// colPiece is the content between two column breaks, from s on in the
// single column, and how far it moves.
type colPiece struct {
	s      float64
	dx, dy float64
	span   bool // a spanner
}

// layoutMulticol lays out a multi-column container, see multicol.
func (l *layouter) layoutMulticol(b *Box, cssH float64, mc *margins, fl *floats) {
	st := b.st
	u := b.w
	gap := columnGap(st, u)
	n, w := columnCount(st, u, gap)
	m := &multicol{n: n, w: w, gap: gap, fullW: u}
	b.mcol = m
	b.w = w
	save := l.spanCtx
	l.spanCtx = b
	l.layoutFlow(b, cssH, mc, fl, false)
	l.spanCtx = save
	b.w = u

	c := mcCollect{pendTop: math.Inf(1), m: m}
	c.segs = []mcSeg{{start: b.y, end: b.y}}
	c.collect(b)
	// The height the columns may have: column-height, else that of the
	// container, else its max-height.
	avail := cssH
	if avail < 0 {
		avail = math.Inf(1)
		if !st.MaxHeight.Auto {
			avail = b.clampH(math.Inf(1), b.parentHeight())
		}
	}
	colH := !st.Cols.Height.Auto
	if colH {
		avail = max(0, st.Cols.Height.Resolve(0))
	}
	// With column-wrap, the columns that do not fit in a row go to the
	// next row, a row gap below it. Rows that are avail high start at
	// slots of avail plus the gap; spanners take room in them too.
	wrap := st.Cols.wraps()
	rowGap := 0.0
	if wrap && st.rowGapSet {
		rowGap = max(0, st.RowGap.Resolve(max(cssH, 0)))
	}
	slotted := wrap && !math.IsInf(avail, 1)
	// slot returns the top and the room left of the slot that a row
	// that starts at y goes in.
	slot := func(y float64) (float64, float64) {
		k := math.Floor((y - b.y + mcEps) / (avail + rowGap))
		top := b.y + k*(avail+rowGap)
		if y > top+mcEps && y >= top+avail-mcEps {
			top += avail + rowGap
		}
		return top, max(0, top+avail-max(y, top))
	}
	rtl := st.Direction == "rtl"
	colX := func(i int) float64 {
		if rtl {
			return u - w - float64(i)*(w+gap)
		}
		return float64(i) * (w + gap)
	}
	var pieces []colPiece
	y := b.y
	discard := math.Inf(1) // where continue: discard discards the content
	for si := range c.segs {
		seg := &c.segs[si]
		last := si == len(c.segs)-1
		for from := seg.start; ; {
			s := seg.from(from)
			// The room left in the container: column-fill: auto fills the
			// last row of columns.
			room := avail
			switch {
			case slotted:
				var top float64
				top, room = slot(y)
				y = max(y, top)
			case colH:
			case !math.IsInf(avail, 1):
				room = max(1, avail-(y-b.y))
			}
			// The content of the row: with column-wrap and no room
			// limit, up to the forced break before the n+1st column.
			rowEnd := s.end
			if wrap && math.IsInf(room, 1) {
				k := 0
				for _, u := range s.units {
					if u.forced && u.breakY > s.start+mcEps {
						if k++; k == n {
							rowEnd = u.breakY
							break
						}
					}
				}
			}
			endsRow := func(starts []float64) bool {
				return len(starts) <= n || wrap && math.IsInf(room, 1) && starts[n] >= rowEnd-mcEps
			}
			var h float64
			var starts []float64
			fill := st.Cols.FillAuto && !math.IsInf(room, 1) && (last || slotted)
			if slotted && !fill {
				// Rows before the last are full.
				if starts, _, _ = s.columns(room); len(starts) > n {
					fill = true
				}
			}
			switch {
			case len(s.units) == 0:
				// Only margins.
				h = max(0, s.end-s.start)
				starts = []float64{s.start}
				if slotted {
					h = min(h, room)
				}
			case fill:
				h = room
				starts, _, _ = s.columns(h)
			default:
				// At least as tall as the tallest piece that cannot break.
				h = max(0, (rowEnd-s.start)/float64(n))
				for _, u := range s.units {
					if u.kind != uSoft && u.breakY < rowEnd-mcEps {
						h = max(h, u.bot-u.top)
					}
				}
				for range 500 {
					var need float64
					var bad int
					starts, need, bad = s.columns(h)
					if endsRow(starts) && bad == 0 || h >= room || math.IsInf(need, 1) {
						break
					}
					h += need
				}
				if h > room {
					h = room
					starts, _, _ = s.columns(h)
				}
			}
			if st.Clamp.On && st.Clamp.discard && len(starts) > n && math.IsInf(discard, 1) {
				discard = starts[n]
				starts = starts[:n]
			}
			more := wrap && len(starts) > n
			if more {
				starts = starts[:n+1]
			}
			row := starts
			if more {
				row = starts[:n]
			}
			set := colSet{top: y, h: h, n: s.filled(row), cols: len(row)}
			if last && !more {
				switch {
				case si > 0 && cssH >= 0 && !wrap:
					// The last row of columns reaches the bottom of the
					// container.
					set.h = max(h, b.y+cssH-y)
				case slotted && colH:
					// That of column-height.
					set.h = max(h, room)
				}
			}
			m.sets = append(m.sets, set)
			for i, sy := range row {
				pieces = append(pieces, colPiece{s: sy, dx: colX(i), dy: y - sy})
			}
			if !more {
				y += set.h
				break
			}
			if slotted {
				top, _ := slot(y)
				y = top + avail + rowGap
			} else {
				y += h + rowGap
			}
			from = starts[n]
		}
		if k := seg.spanner; k != nil {
			sh := k.marginBox().Bottom() - seg.end
			if slotted {
				// In the room left in its slot, else in the next one.
				top, room := slot(y)
				y = max(y, top)
				if sh > room+mcEps && y > top+mcEps {
					y = top + avail + rowGap
				}
			}
			// From where the content before it ends, with the margin
			// between them.
			pieces = append(pieces, colPiece{s: seg.end, dy: y - seg.end, span: true})
			y += sh
		}
	}
	if !math.IsInf(discard, 1) {
		l.discardAfter(b, discard)
	}
	p := mcPlacer{pieces: pieces, atomic: map[*Box]int{}}
	p.content(b)
	// The baselines are those of the first and the last line.
	if b.hasBase {
		b.baseline += pieces[p.at(b.baseline)].dy
		b.lastBase += pieces[p.at(b.lastBase)].dy
	}
	total := y - b.y
	h := total
	if cssH >= 0 {
		h = cssH
	}
	b.contentH = total
	b.h = b.kwClampH(b.clampH(max(0, h), b.parentHeight()), total)
}

// mcPlacer moves the content of a multi-column container to its columns.
type mcPlacer struct {
	pieces []colPiece
	atomic map[*Box]int // the piece of the line of an atomic inline
}

// at returns the piece that y of the single column is in.
func (p *mcPlacer) at(y float64) int {
	i := 0
	for j, c := range p.pieces {
		if c.s <= y+mcEps {
			i = j
		}
	}
	return i
}

// moveOwn moves the position of b, but not what is in it.
func moveOwn(b *Box, dx, dy float64) {
	b.x += dx
	b.y += dy
	b.staticX += dx
	b.staticR += dx
	b.staticY += dy
	b.baseline += dy
	b.lastBase += dy
}

func (p *mcPlacer) content(b *Box) {
	for _, ln := range b.lines {
		i := p.at(ln.y)
		c := p.pieces[i]
		ln.y += c.dy
		ln.baseline += c.dy
		ln.x0 += c.dx
		ln.x1 += c.dx
		for j := range ln.frags {
			ln.frags[j].x += c.dx
			ln.frags[j].y += c.dy
			if k := ln.frags[j].box; k != nil && k.atomic() {
				p.atomic[k] = i
			}
		}
	}
	for _, k := range b.kids {
		if k != b.legend || b.mcol == nil { // the legend of a multi-column fieldset stays above the columns
			p.box(k)
		}
	}
}

func (p *mcPlacer) box(k *Box) {
	if k.outOfFlow() {
		c := p.pieces[p.at(k.staticY)]
		k.staticX += c.dx
		k.staticR += c.dx
		k.staticY += c.dy
		return
	}
	p.flow(k)
}

// flow moves a box in the flow, or an absolutely positioned one whose
// containing block the columns break.
func (p *mcPlacer) flow(k *Box) {
	switch k.kind {
	case kText, kBr:
		c := p.pieces[p.at(k.y)]
		moveOwn(k, c.dx, c.dy)
		return
	case kInline:
		c := p.pieces[p.at(k.y)]
		moveOwn(k, c.dx, c.dy)
		for i := range k.spanRects {
			r := &k.spanRects[i]
			c := p.pieces[p.at(r.Y)]
			r.X += c.dx
			r.Y += c.dy
		}
		for _, kk := range k.kids {
			p.box(kk)
		}
		return
	}
	if i, ok := p.atomic[k]; ok {
		shift(k, p.pieces[i].dx, p.pieces[i].dy)
		return
	}
	r := k.borderBox()
	c0, c1 := p.at(r.Y), p.at(max(r.Y, r.Bottom()-2*mcEps))
	if monolithic(k) {
		shift(k, p.pieces[c0].dx, p.pieces[c0].dy)
		return
	}
	// Its content moves piece by piece: floats in it may reach other
	// columns, even when it does not.
	c := p.pieces[c0]
	if c0 == c1 {
		moveOwn(k, c.dx, c.dy)
		if k.floatList != nil {
			k.floatList.minY += c.dy
			for i := range k.floatList.list {
				k.floatList.list[i].r.X += c.dx
				k.floatList.list[i].r.Y += c.dy
			}
		}
	} else {
		// The columns break it: it paints in pieces.
		for i := c0; i <= c1; i++ {
			c := p.pieces[i]
			if c.span {
				continue
			}
			f := colFrag{top: math.Inf(-1), bottom: math.Inf(1), dx: c.dx, dy: c.dy}
			if i > c0 {
				f.top = c.s + c.dy
			}
			if i < c1 {
				f.bottom = p.pieces[i+1].s + c.dy
			}
			k.colFrags = append(k.colFrags, f)
			k.colPieces = p.pieces
		}
		if k.hasBase {
			k.baseline += p.pieces[p.at(k.baseline)].dy
			k.lastBase += p.pieces[p.at(k.lastBase)].dy
		}
	}
	for i := range k.markerOp {
		op := &k.markerOp[i]
		op.R.X += c.dx
		op.R.Y += c.dy
		op.X += c.dx
		op.Y += c.dy
	}
	p.content(k)
}

// multicolIntrinsic returns the min-content and max-content widths of the
// content box of a multi-column container: those of a column times the
// column count with the gaps when it is given, or those of a
// spanner when wider.
func (l *layouter) multicolIntrinsic(b *Box) (float64, float64) {
	var mn, mx, smn, smx float64
	if b.inlineFC {
		mn, mx = l.inlineIntrinsic(b)
	} else {
		mn, mx, smn, smx = l.columnIntrinsic(b)
	}
	c := &b.st.Cols
	if !c.Width.Auto {
		cw := c.Width.Resolve(0)
		mn, mx = min(mn, cw), max(mx, cw)
		mn = min(mn, mx)
	}
	if c.Count > 0 {
		n := float64(c.Count)
		g := columnGap(b.st, 0) * (n - 1)
		mn, mx = mn*n+g, mx*n+g
	}
	return max(mn, smn), max(mx, smx)
}

// columnIntrinsic returns the min-content and max-content widths of the
// content of b in a column, and those of the spanners in it.
func (l *layouter) columnIntrinsic(b *Box) (mn, mx, smn, smx float64) {
	for _, k := range b.kids {
		if k.outOfFlow() {
			continue
		}
		m := k.st.Margin[1].Resolve(0) + k.st.Margin[3].Resolve(0)
		if k.st.Cols.SpanAll && !k.isFloat() {
			kn, kx := l.intrinsic(k)
			smn, smx = max(smn, kn+m), max(smx, kx+m)
			continue
		}
		if k.kind == kBlock && !k.inlineFC && !k.isFloat() && !k.establishesBFC() && k.st.Width.Auto && hasSpanner(k) {
			l.resolveEdges(k, 0)
			e := m + k.bpH()
			a, bb, c, d := l.columnIntrinsic(k)
			mn, mx = max(mn, a+e), max(mx, bb+e)
			smn, smx = max(smn, c+e), max(smx, d+e)
			continue
		}
		kn, kx := l.intrinsic(k)
		mn, mx = max(mn, kn+m), max(mx, kx+m)
	}
	return
}

// hasSpanner tells that a block has a spanner in its formatting context.
func hasSpanner(b *Box) bool {
	for _, k := range b.kids {
		if k.outOfFlow() || k.isFloat() || k.kind != kBlock {
			continue
		}
		if k.st.Cols.SpanAll || !k.establishesBFC() && hasSpanner(k) {
			return true
		}
	}
	return false
}

// absInColumns moves an absolutely positioned box whose containing block
// columns break into those columns, in pieces as the content of that
// block. One at its static position is there already.
func absInColumns(b *Box) {
	if b.st.Position != "absolute" || b.st.Top.Auto && b.st.Bottom.Auto {
		return
	}
	for p := b.parent; p != nil; p = p.parent {
		if p.st.positioned() || p.st.containsFixed() && p.kind != kInline {
			if p.kind == kBlock && len(p.colFrags) > 0 {
				pl := mcPlacer{pieces: p.colPieces, atomic: map[*Box]int{}}
				pl.flow(b)
			}
			return
		}
	}
}
