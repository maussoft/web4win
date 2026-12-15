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
	broken   bool // its rows go in the columns of the multi-column container it is in
	outer    *Box // that multi-column container
	// Where its content goes, with the columns that absolutely
	// positioned boxes in it add when they reach below the content, see
	// colsTo.
	pieces []colPiece
}

// colSet is a row of columns between spanners, in page coordinates: its
// columns are at the left of the container plus i times w + gap (from
// the right in a right-to-left container).
type colSet struct {
	top, h   float64
	dx       float64 // how far the columns moved from the container
	n        int     // the columns that have content
	cols     int     // the columns, with those that only boxes go through
	gapAbove float64 // with column-wrap, the row gap above a row of columns that follows another
	cont     bool    // it goes on with the row before it, which a fragmentainer of the outer container cut
}

// colFrag is the piece of a block in one column: the part of it between
// top and bottom (in page coordinates, in its column) is painted moved by
// dx and dy.
type colFrag struct {
	top, bottom float64
	dx, dy      float64
	grow        float64 // how far it reaches below where the column breaks it, to the end of the column
	brk         float64 // where the content of the next piece starts, moved as this one; +Inf for none
	// With box-decoration-break: clone, top and bottom are the edges of
	// the border box of the piece, which has all its borders.
	clone bool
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
	// How much text-box-trim trims from a line that starts or ends a
	// column, and whether that is the trim of the multi-column
	// container, which only trims the columns at its edges.
	trimTop, trimBot float64
	mcTop, mcBot     bool
	blk              *Box
	// A box that does not break beside content that breaks anywhere,
	// in flex or grid items side by side: where it overflows a column
	// that starts with it, the others still break at its end.
	beside bool
	// For a box that does not break: the bottom of the innermost box of
	// a definite height that it starts in, 0 for none. When that box
	// ends in the column, it is not broken before it, and the box
	// overflows the column.
	cbot float64
	// The space before it is a row gap of a grid, which a break
	// truncates however tall it is.
	gap bool
}

// mcSeg is the content between two spanners, or before or after them.
type mcSeg struct {
	units      []mcUnit
	start, end float64
	spanner    *Box      // the spanner after it, if any
	discardAt  int       // the column from which continue: discard discards, 0 for none
	clones     []mcClone // the blocks with box-decoration-break: clone
	first      float64   // where the segment starts, before from
	// The columns that text-box-trim of the container trims: those of
	// the first row at their start, of the last at their end.
	trimStart, trimEnd bool
	h                  float64 // the height of the columns it is cut into
	over               float64 // how far boxes without content reach that overflow a box of a definite height
	loose              bool    // breaks go where orphans and widows avoid them, see mcRows
}

// startTrim returns how much text-box-trim trims from the content of a
// column that starts at y, at a break: that of its first line.
func (s *mcSeg) startTrim(y float64) float64 {
	if y <= s.first+mcEps {
		return 0
	}

	for _, u := range s.units {
		if math.Abs(u.breakY-y) <= mcEps {
			if u.kind == uLine && u.top <= y+mcEps && (!u.mcTop || s.trimStart) {
				return u.trimTop
			}
			return 0
		}
	}
	return 0
}

// endTrim returns how much text-box-trim trims from line u when it ends
// a column.
func (s *mcSeg) endTrim(u mcUnit) float64 {
	if u.kind == uLine && (!u.mcBot || s.trimEnd) {
		return u.trimBot
	}
	return 0
}

// mcClone is a block with box-decoration-break: clone in the columns,
// from top to bot in the single column: where the columns break it, each
// piece has its top and bottom borders and padding, et and eb high,
// which take room in the column.
//
// The header and footer of a table are its edges too, see repeated: sect
// is the taller of them. They repeat when that is at most a quarter of
// the height of the columns where the table starts.
type mcClone struct {
	box      *Box
	top, bot float64
	et, eb   float64
	sect     float64
}

// on tells that the edges of c repeat in s.
func (s *mcSeg) on(c mcClone) bool {
	if c.sect == 0 {
		return true
	}
	if c.top >= s.start-mcEps {
		return 4*c.sect <= s.h+mcEps
	}
	return !c.box.repeatOff
}

// cloneTop returns the room that the top edges of the cloned blocks that
// a column starting at y breaks take at its start.
func (s *mcSeg) cloneTop(y float64) float64 {
	e := 0.0
	for _, c := range s.clones {
		if c.top < y-mcEps && c.bot > y+mcEps && s.on(c) {
			e += c.et
		}
	}
	return e
}

// cloneBottom returns the room that the bottom edges of the cloned blocks
// that a break at y goes through take at the end of the column before it.
func (s *mcSeg) cloneBottom(y float64) float64 {
	e := 0.0
	for _, c := range s.clones {
		// A break where they start leaves them in the column, where
		// they take no more room.
		if c.top < y-mcEps && c.bot > y+mcEps && math.Abs(c.bot-c.eb-y) > mcEps && s.on(c) {
			e += c.eb
		}
	}
	return e
}

type mcCollect struct {
	segs      []mcSeg
	clones    []mcClone
	pendTop   float64
	pendForce bool
	pendAvoid bool
	m         *multicol
	l         *layouter
	owner     *Box    // the multi-column container
	cbot      float64 // see mcUnit
}

func (c *mcCollect) seg() *mcSeg { return &c.segs[len(c.segs)-1] }

func (c *mcCollect) add(u mcUnit) {
	u.breakY = min(u.top, c.pendTop)
	u.forced, u.avoid = c.pendForce, c.pendAvoid && !c.pendForce
	if c.cbot > u.breakY+mcEps && u.kind == uMono {
		u.cbot = c.cbot
	}
	if c.cbot > 0 && u.kind == uSoft && u.bot > c.cbot && !u.forced {
		// What overflows a box of a definite height without content
		// goes on in the next column beside the content after the
		// box, see mcPlacer.flow.
		s := c.seg()
		s.over = max(s.over, u.bot)
		if u.top >= c.cbot-mcEps {
			c.pendTop, c.pendAvoid = math.Inf(1), false
			return
		}
		u.bot = c.cbot
	}
	c.pendTop, c.pendForce, c.pendAvoid = math.Inf(1), false, false
	s := c.seg()
	s.units = append(s.units, u)
	s.end = max(s.end, u.bot)
}

// monolithic tells that a box in the columns is not broken. That holds for
// those with a writing mode of their own too.
func monolithic(k *Box) bool {
	return k.fr != nil || k.kind != kBlock && k.kind != kGrid && k.kind != kFlex && k.kind != kTable && k.kind != kRowGroup && k.kind != kRow || clips(k) && scrolls(k) || k.mcol != nil && !k.mcol.broken || k.isInlineLevel() || k.st.ContainSize&2 != 0
}

// float adds the units of a float, which breaks as a block does.
func (c *mcCollect) float(f *Box) {
	r := f.borderBox()
	if monolithic(f) {
		// Its margins do not break either: they are not truncated.
		mb := f.marginBox()
		c.add(mcUnit{top: mb.Y, bot: mb.Bottom(), kind: uMono})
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
	if b.kind == kGrid || b.kind == kFlex || b.kind == kRow {
		// The columns break between the rows of a grid or the lines of
		// a flex container; the cells of a table row are side by side.
		var items []*Box
		for _, k := range b.kids {
			k.colFrags = nil
			if !k.outOfFlow() {
				items = append(items, k)
			}
		}
		slices.SortStableFunc(items, func(a, b *Box) int { return cmp.Compare(a.borderBox().Y, b.borderBox().Y) })
		// The rows of a grid without items break anywhere, and the
		// gaps between them, which are not in the units, are truncated
		// at a break as margins are.
		rows := gridRows(b)
		empty := rows
		rowsTo := func(y float64) {
			for len(empty) > 0 && empty[0][1] <= y+mcEps {
				c.add(mcUnit{top: empty[0][0], bot: empty[0][1], kind: uSoft})
				empty = empty[1:]
			}
		}
		seg, n := len(c.segs), len(c.seg().units)
		defer func() {
			rowsTo(math.Inf(1))
			if seg != len(c.segs) {
				return
			}
			for i := n; i < len(c.seg().units); i++ {
				u := &c.seg().units[i]
				for k := 1; k < len(rows); k++ {
					if rows[k][0] > rows[k-1][1]+mcEps && math.Abs(u.breakY-rows[k][0]) <= mcEps {
						u.gap = true
					}
				}
			}
		}()
		// An item alone in its row breaks as a block does, the items
		// side by side break together.
		for i := 0; i < len(items); {
			j, bot := i+1, items[i].borderBox().Bottom()
			for j < len(items) && items[j].borderBox().Y < bot-mcEps {
				bot = max(bot, items[j].borderBox().Bottom())
				j++
			}
			rowsTo(items[i].borderBox().Y)
			// A break before them goes at the top of their row: the
			// margins of grid items are not truncated.
			for _, r := range rows {
				if y := items[i].borderBox().Y; r[0] <= y+mcEps && y < r[1]-mcEps {
					c.pendTop = min(c.pendTop, r[0])
				}
			}
			rowEnd := bot
			for len(empty) > 0 && empty[0][0] < bot-mcEps {
				rowEnd = max(rowEnd, empty[0][1])
				empty = empty[1:]
			}
			if j == i+1 {
				c.child(b, items[i])
			} else {
				c.parallel(b, items[i:j])
			}
			i = j
			// The rest of their row below them is content too, which
			// breaks anywhere.
			if rowEnd > bot+mcEps && (i == len(items) || items[i].borderBox().Y >= rowEnd-mcEps) {
				c.add(mcUnit{top: bot, bot: rowEnd, kind: uSoft})
			}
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
		// The lines of an inline split around a block are in one
		// formatting context with that block, which counts as a line:
		// the block before them counts for orphans, the one after them
		// for widows.
		after, before := false, false
		for _, k := range b.kids {
			if b.node == nil && k.kind == kInline {
				after, before = after || k.noStart, before || k.noEnd
			}
		}
		if after {
			orph = max(1, orph-1)
		}
		if before {
			wid = max(1, wid-1)
		}
		seg, n := len(c.segs), len(c.seg().units)
		for i, ln := range b.lines {
			u := mcUnit{top: ln.y, bot: ln.y + ln.h, kind: uLine, line: i, lines: len(b.lines), orphans: orph, widow: wid, blk: b}
			u.trimTop, u.mcTop = c.lineTrim(b, i, true)
			u.trimBot, u.mcBot = c.lineTrim(b, i, false)
			c.add(u)
		}
		defer func() {
			// The floats go between the lines, where they are.
			if seg == len(c.segs) {
				slices.SortStableFunc(c.seg().units[n:], func(x, y mcUnit) int { return cmp.Compare(x.breakY, y.breakY) })
			}
		}()
		var floats func(k *Box)
		floats = func(k *Box) {
			for _, f := range k.kids {
				f.colFrags = nil
				f.colDX, f.colDY = 0, 0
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
	kids := b.kids
	if b.kind == kTable {
		// The footer is at the end, where it is in the tree.
		kids = slices.Clone(kids)
		slices.SortStableFunc(kids, func(x, y *Box) int {
			if x.outOfFlow() || y.outOfFlow() {
				return 0
			}
			return cmp.Compare(x.borderBox().Y, y.borderBox().Y)
		})
	}
	for _, k := range kids {
		c.child(b, k)
	}
}

// gridRows returns the rows of grid b, from top to bottom in the page,
// when its rows run down it.
func gridRows(b *Box) [][2]float64 {
	g := b.gridLast
	if b.kind != kGrid || g == nil || !g.rowAxis[1] || g.revAxis[1] || b.lineT != nil {
		return nil
	}
	var out [][2]float64
	for _, t := range g.ax[1].tracks {
		if !t.collapsed && t.base > mcEps {
			out = append(out, [2]float64{b.y + t.pos, b.y + t.pos + t.base})
		}
	}
	return out
}

// lineTrim returns how much text-box-trim trims from line i of b at its
// start or end when a column break goes before or after it, and whether
// that is the trim of the multi-column container. The innermost box
// that trims that side decides: the container trims its columns, a box
// in it only the pieces of box-decoration-break: clone. Borders and
// padding of the boxes in between keep the line from the edge.
func (c *mcCollect) lineTrim(b *Box, i int, start bool) (float64, bool) {
	side := uint8(trimEnd)
	if start {
		side = trimStart
	}
	ln := b.lines[i]
	if c.owner == nil || b.mirror || ln.trimmed&side != 0 {
		return 0, false
	}
	edge := i == 0 // the line is at that edge of k
	if !start {
		edge = i == len(b.lines)-1
	}
	mc := false
	for k := b; ; k = k.parent {
		if k == nil {
			return 0, false
		}
		if k == c.owner {
			if k.st.TextBoxTrim&side == 0 {
				return 0, false
			}
			mc = true
			break
		}
		if k.kind != kBlock || k.fr != nil {
			return 0, false
		}
		if k.st.TextBoxTrim&side != 0 {
			if !k.st.DecoClone {
				return 0, false
			}
			break
		}
		e := k.b[0] + k.p[0]
		if !start {
			e = k.b[2] + k.p[2]
		}
		if e > 0 && (edge || k.st.DecoClone) {
			return 0, false
		}
		if edge && k.parent != nil {
			var kids []*Box
			for _, s := range k.parent.kids {
				if !s.outOfFlow() && !s.isFloat() && !emptyAnon(s) {
					kids = append(kids, s)
				}
			}
			if start {
				edge = len(kids) > 0 && kids[0] == k
			} else {
				edge = len(kids) > 0 && kids[len(kids)-1] == k
			}
		}
	}
	st := rootLineStyle(b, ln)
	if start {
		return b.lineBase(ln) - ln.y - c.l.textEdge(st, false, b.central), mc
	}
	return ln.y + ln.h - b.lineBase(ln) - c.l.textEdge(st, true, b.central), mc
}

// child adds the units of k, a child of b in the flow that the columns cut.
func (c *mcCollect) child(b, k *Box) {
	k.colFrags, k.repeats, k.repeatOff, k.tfFrags, k.tfCol = nil, nil, false, nil, nil
	k.colDX, k.colDY = 0, 0
	if k.outOfFlow() || k == b.legend && b.mcol != nil {
		return // the legend of a fieldset is in its border
	}
	r := k.borderBox()
	if k.isFloat() {
		c.float(k)
		return
	}
	if containsBox(c.m.spanners, k) {
		s := c.seg()
		mb := k.marginBox()
		s.end = max(s.start, s.end)
		s.spanner = k
		c.segs = append(c.segs, mcSeg{start: mb.Bottom(), end: mb.Bottom()})
		c.pendTop, c.pendForce, c.pendAvoid = math.Inf(1), false, false
		return
	}
	// A forced break in the overflow of a box, below where it ends,
	// is not between boxes of the flow that the columns cut: the
	// content after the box is above it.
	over := b.mcol != c.m && r.Y >= b.borderBox().Bottom()-mcEps && r.Y > b.borderBox().Y+mcEps
	if forcedBreak(k.st.Cols.Before) && !over {
		c.pendForce = true
	}
	if avoidBreak(k.st.Cols.Before) {
		c.pendAvoid = true
	}
	if !k.gapTop {
		// Not where the columns pushed its content from, see expandRows.
		c.pendTop = min(c.pendTop, r.Y)
	}
	if c.pendForce && b.kind == kBlock {
		// The margin after a forced break is kept (CSS Fragmentation
		// 3, 5.2).
		c.pendTop = min(c.pendTop, r.Y-max(0, k.m[0]))
	}
	if !monolithic(k) && k.st.DecoClone {
		if et, eb := k.b[0]+k.p[0], k.b[2]+k.p[2]; et+eb > 0 {
			c.clones = append(c.clones, mcClone{box: k, top: r.Y, bot: r.Bottom(), et: et, eb: eb})
		}
	}
	if cl, ok := repeated(k); ok && !monolithic(k) {
		// A box around it that clips its overflow is as high in the
		// columns as in the single column, with no room for repeats.
		for a := k.parent; a != nil && a.mcol != c.m; a = a.parent {
			if _, ok := blockClipEnd(a); ok {
				k.repeatOff = true
			}
		}
		if !k.repeatOff {
			c.clones = append(c.clones, cl)
		}
	}
	seg0, n0, end0 := len(c.segs), len(c.seg().units), c.seg().end
	if monolithic(k) {
		c.add(mcUnit{top: r.Y, bot: r.Bottom(), kind: uMono})
	} else if k.mcol != nil {
		c.rows(k)
		c.clipUnits(k, seg0, n0, end0)
	} else {
		if avoidBreak(k.st.Cols.Inside) {
			// It goes first, and takes the pending break.
			c.add(mcUnit{top: r.Y, bot: r.Bottom(), kind: uAvoid})
			c.pendTop = r.Y
		}
		seg, n := len(c.segs), len(c.seg().units)
		if k.b[0]+k.p[0] > 0 {
			// Its top border and padding are content too, before
			// a spanner in it.
			c.seg().end = max(c.seg().end, k.y)
		}
		cbot := c.cbot
		if !k.st.Height.Auto && k.kind == kBlock && (cbot == 0 || r.Bottom() < cbot) {
			c.cbot = r.Bottom()
		}
		c.collect(k)
		if k.kind == kTable && seg == len(c.segs) {
			c.tableGrid(k, n)
		}
		c.cbot = cbot
		c.clipUnits(k, seg0, n0, end0)
		if seg == len(c.segs) && n == len(c.seg().units) {
			c.add(mcUnit{top: r.Y, bot: r.Bottom(), kind: uSoft})
		}
		if s := c.seg(); seg == len(c.segs) {
			end := math.Inf(-1)
			for _, u := range s.units[n:] {
				end = max(end, u.bot)
			}
			if e := c.glueEnd(k, n, end); e > end {
				end = e
			} else if e := lastMargin(k, end); e > end {
				// The bottom margin of its last child is truncated
				// at a break, and takes no room in the next column.
				end = e
			}
			if r.Bottom() > end+mcEps {
				// Below its content, it breaks anywhere. A forced
				// break after its last child goes after it.
				force, avoid, top := c.pendForce, c.pendAvoid, c.pendTop
				c.pendForce, c.pendAvoid, c.pendTop = false, false, math.Inf(1)
				c.add(mcUnit{top: end, bot: r.Bottom(), kind: uSoft})
				c.pendForce, c.pendAvoid, c.pendTop = force, avoid, top
			}
			s.end = max(s.end, r.Bottom())
		} else if r.Bottom() > s.start+mcEps {
			// The rest of it after a spanner in it.
			if len(s.units) == 0 {
				c.add(mcUnit{top: s.start, bot: r.Bottom(), kind: uSoft})
			}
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

// tableGrid adds the box of table k between its captions, when no rows
// are in it, to its units from the n-th on: it breaks anywhere, and is
// not a margin between them.
func (c *mcCollect) tableGrid(k *Box, n int) {
	r := k.borderBox()
	top, bot := r.Y+k.capTop, r.Bottom()-k.capBottom
	s := c.seg()
	if bot <= top+mcEps || n == len(s.units) {
		return
	}
	i := len(s.units)
	for j, u := range s.units[n:] {
		if u.top < bot-mcEps && u.bot > top+mcEps {
			return
		}
		if u.breakY >= bot-mcEps && i == len(s.units) {
			i = n + j
		}
	}
	s.units = slices.Insert(s.units, i, mcUnit{top: top, bot: bot, breakY: top, kind: uSoft})
}

// glueEnd keeps the bottom border and padding of k with its last
// content, from the n-th unit of the segment on, which ends at end: the
// columns do not break in them (CSS Fragmentation 3, 4.4). A box that
// avoids breaks inside goes from the last content, or the last lines
// that widows keep together, to the bottom of k, and that is returned.
func (c *mcCollect) glueEnd(k *Box, n int, end float64) float64 {
	s := c.seg()
	r := k.borderBox()
	pe := k.p[2] + k.b[2]
	if pe <= mcEps || n >= len(s.units) || end < r.Bottom()-pe-mcEps || end >= r.Bottom()-mcEps {
		return end
	}
	i := len(s.units) - 1
	for i > n && s.units[i].kind == uSoft {
		i--
	}
	u := s.units[i]
	if u.kind == uSoft || u.bot < r.Bottom()-pe-mcEps {
		return end
	}
	if u.kind == uLine && u.line == u.lines-1 {
		i = max(n, i-min(u.line, u.widow-1))
	}
	v := s.units[i]
	g := mcUnit{top: v.top, bot: r.Bottom(), breakY: v.breakY, kind: uAvoid, forced: v.forced, avoid: v.avoid}
	s.units = slices.Insert(s.units, i, g)
	s.end = max(s.end, g.bot)
	return g.bot
}

// lastMargin returns the bottom of the margin box of the last child in
// the flow of k, an auto-height block, when its border box ends at end:
// how far k reaches by that margin alone, else end.
func lastMargin(k *Box, end float64) float64 {
	if !k.st.Height.Auto || k.kind != kBlock || k.inlineFC {
		return end
	}
	for i := len(k.kids) - 1; i >= 0; i-- {
		kk := k.kids[i]
		if kk.outOfFlow() || kk.isFloat() {
			continue
		}
		if math.Abs(kk.borderBox().Bottom()-end) > mcEps || kk.m[2] <= 0 {
			return end
		}
		return min(kk.borderBox().Bottom()+kk.m[2], k.borderBox().Bottom()-k.p[2]-k.b[2])
	}
	return end
}

// sections returns the header and footer groups of table t that repeat
// where the columns break it, nil for none, and its rows between them.
func sections(t *Box) (head, foot *Box, body []*Box) {
	if t.kind != kTable {
		return nil, nil, nil
	}
	for _, k := range t.kids {
		switch {
		case k.outOfFlow() || k.st.Display == "table-caption":
		case k.st.Display == "table-header-group" && head == nil:
			head = k
		case k.st.Display == "table-footer-group" && foot == nil:
			foot = k
		case k.kind == kRowGroup || k.kind == kRow:
			body = append(body, k)
		}
	}
	return head, foot, body
}

// repeated returns the header and footer of table k as the edges of a
// cloned block: in each column that breaks its rows the header is
// repeated at the start, the footer at the end (CSS 2, 17.2).
func repeated(k *Box) (mcClone, bool) {
	head, foot, body := sections(k)
	if head == nil && foot == nil || len(body) == 0 {
		return mcClone{}, false
	}
	top, bot := math.Inf(1), math.Inf(-1)
	for _, r := range body {
		rb := r.borderBox()
		top, bot = min(top, rb.Y), max(bot, rb.Bottom())
	}
	cl := mcClone{box: k, top: top, bot: bot}
	if head != nil {
		cl.top = head.borderBox().Y
		cl.et = top - cl.top
		cl.sect = head.h
	}
	if foot != nil {
		cl.bot = foot.borderBox().Bottom()
		cl.eb = cl.bot - bot
		cl.sect = max(cl.sect, foot.h)
	}
	return cl, cl.et > 0 || cl.eb > 0
}

// clipUnits drops the units of the content of k, from the n-th of
// segment seg on, that its overflow clip hides below its clip edge in the
// block axis, and cuts those that it crosses: the content that k clips
// does not take room in the columns (CSS Fragmentation 3, 4.1 and CSS
// Overflow 3, 3.1). end is where the segment ended before.
func (c *mcCollect) clipUnits(k *Box, seg, n int, end float64) {
	bot, ok := blockClipEnd(k)
	if !ok || seg != len(c.segs) {
		return
	}
	s := c.seg()
	units := s.units[:n]
	dropped := false
	for _, u := range s.units[n:] {
		dropped = u.top >= bot-mcEps
		if dropped {
			continue
		}
		u.bot = min(u.bot, bot)
		units = append(units, u)
		end = max(end, u.bot)
	}
	s.units, s.end = units, end
	if dropped {
		// A break after the last child goes with it.
		c.pendForce, c.pendAvoid = false, false
	}
}

// blockClipEnd returns where the overflow clip of k ends in the block
// axis, if it clips its overflow there.
func blockClipEnd(k *Box) (float64, bool) {
	if !clips(k) {
		return 0, false
	}
	r := clipBox(k).r
	if r.Bottom() > 1e5 {
		return 0, false
	}
	return r.Bottom(), true
}

// parallel adds the units of flex or grid items side by side: the
// columns break them where all of them can break, between their lines
// and boxes that do not break, and anywhere in boxes without content.
// Orphans and widows keep lines together. A forced break in one of them
// breaks them all, and break-before and break-after of the items go
// before and after the row.
func (c *mcCollect) parallel(b *Box, items []*Box) {
	type span struct {
		top, bot float64
		n        int  // the units in it
		keep     bool // orphans and widows avoid a break before it
	}
	var spans []span
	var forced []float64
	top, bot := math.Inf(1), math.Inf(-1)
	for _, k := range items {
		r := k.borderBox()
		top, bot = min(top, r.Y), max(bot, r.Bottom())
	}
	force, avoid, after, avoidAfter := false, false, false, false
	for _, k := range items {
		sub := &mcCollect{segs: []mcSeg{{start: top, end: top}}, pendTop: math.Inf(1), m: c.m, l: c.l, owner: c.owner}
		sub.child(b, k)
		first := true
		for _, s := range sub.segs {
			for _, u := range s.units {
				if first && k.laneBreak&1 != 0 {
					first = false
				} else if first && u.breakY <= top+mcEps {
					force, avoid, first = force || u.forced, avoid || u.avoid, false
				} else if first = false; u.forced {
					forced = append(forced, u.breakY)
				}
				switch {
				case u.kind == uLine && u.line > 0 && (u.line < u.orphans || u.lines-u.line < u.widow) && len(spans) > 0 && u.top <= spans[len(spans)-1].bot+mcEps:
					// Orphans and widows keep it with the line before,
					// unless the columns pushed it from there already,
					// see expandRows. They give way before break-before
					// and break-after do.
					spans = append(spans, span{u.top, u.bot, 2, true})
				case u.kind != uSoft && u.bot > u.top+mcEps:
					n := 1
					if u.kind != uMono {
						n = 2
					}
					spans = append(spans, span{u.top, u.bot, n, false})
				}
			}
		}
		after, avoidAfter = after || sub.pendForce && k.laneBreak&2 == 0, avoidAfter || sub.pendAvoid
		c.clones = append(c.clones, sub.clones...)
	}
	c.pendForce = c.pendForce || force
	c.pendAvoid = c.pendAvoid || avoid
	add := func(t, e float64, kind int8) {
		for _, y := range forced {
			if kind == uSoft && y > t+mcEps && y < e-mcEps {
				c.add(mcUnit{top: t, bot: y, kind: uSoft})
				t = y
			}
		}
		for _, y := range forced {
			if math.Abs(y-t) <= mcEps {
				c.pendForce = true
			}
		}
		c.add(mcUnit{top: t, bot: e, kind: kind})
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.top, b.top) })
	slices.Sort(forced)
	for i := 0; i < len(spans); {
		s := spans[i]
		i++
		for i < len(spans) && spans[i].top < s.bot-mcEps {
			s.bot = max(s.bot, spans[i].bot)
			s.n += spans[i].n
			i++
		}
		if s.top > top+mcEps {
			add(top, s.top, uSoft)
		} else if s.keep {
			c.pendAvoid = true
		}
		add(s.top, s.bot, uMono)
		if s.n == 1 && bot > s.bot+mcEps {
			c.seg().units[len(c.seg().units)-1].beside = true
		}
		top = s.bot
	}
	if bot > top+mcEps {
		add(top, bot, uSoft)
	}
	c.pendForce = c.pendForce || after
	c.pendAvoid = c.pendAvoid || avoidAfter
}

// rows adds the units of a multi-column container that breaks: its rows
// of columns, which it put in the columns already, and its spanners.
func (c *mcCollect) rows(k *Box) {
	type item struct {
		top float64
		set *colSet
		sp  *Box
	}
	var items []item
	for i := range k.mcol.sets {
		// An empty row, before a spanner at its start, is not content
		// that a break before the spanner goes after.
		if s := &k.mcol.sets[i]; s.h > mcEps {
			items = append(items, item{top: s.top, set: s})
		}
	}
	for _, sp := range k.mcol.spanners {
		sp.colFrags = nil
		items = append(items, item{top: sp.borderBox().Y, sp: sp})
	}
	slices.SortStableFunc(items, func(a, b item) int { return cmp.Compare(a.top, b.top) })
	n := len(c.seg().units)
	after := false // a forced break after the last spanner
	for _, it := range items {
		after = false
		switch {
		case it.set != nil:
			c.add(mcUnit{top: it.set.top, bot: it.set.top + it.set.h, kind: uMono})
		case monolithic(it.sp):
			r := it.sp.borderBox()
			c.add(mcUnit{top: r.Y, bot: r.Bottom(), kind: uMono})
		default:
			r := it.sp.borderBox()
			c.pendTop = min(c.pendTop, r.Y)
			c.pendForce = c.pendForce || forcedBreak(it.sp.st.Cols.Before)
			if avoidBreak(it.sp.st.Cols.Inside) {
				c.add(mcUnit{top: r.Y, bot: r.Bottom(), kind: uAvoid})
				c.pendTop = r.Y
			}
			m := len(c.seg().units)
			c.collect(it.sp)
			if m == len(c.seg().units) {
				c.add(mcUnit{top: r.Y, bot: r.Bottom(), kind: uSoft})
			}
			after = forcedBreak(it.sp.st.Cols.After)
			c.pendForce = c.pendForce || after
		}
	}
	r := k.borderBox()
	end := r.Y
	if u := c.seg().units; n < len(u) {
		end = u[len(u)-1].bot
	}
	if n == len(c.seg().units) || r.Bottom() > end+mcEps {
		// Below its rows, it breaks anywhere. A forced break after a
		// spanner at its end goes after it.
		c.pendForce = c.pendForce && !after
		c.add(mcUnit{top: end, bot: r.Bottom(), kind: uSoft})
		c.pendForce = after
	}
	c.seg().end = max(c.seg().end, r.Bottom())
}

const mcEps = 0.01

// columns returns where the columns start when the content of seg is cut
// into columns h high, the least height more that would save a break
// (+Inf if none would), and the number of breaks that break-before,
// break-after or break-inside avoid.
func (s *mcSeg) columns(h float64) ([]float64, float64, int) {
	s.h = h
	start, used := s.start, s.start
	softEnd := s.start // the end of the boxes without content so far
	starts := []float64{s.start}
	need := math.Inf(1)
	bad := 0
	avoidTop, avoidBot := 0.0, 0.0 // the box with break-inside: avoid that is open
	// Empty space breaks at least a pixel apart, into a limited number
	// of columns.
	const maxCols = 1000
	// lim is where the column ends for content up to y: the edges of
	// cloned blocks that it breaks take room at its start and end.
	// A line that text-box-trim trims at the start of a column moves the
	// content up by tr.
	tr := s.startTrim(start)
	lim := func(y float64) float64 {
		if len(s.clones) == 0 {
			return start + h + tr
		}
		return start + h + tr - s.cloneTop(start) - s.cloneBottom(y)
	}
	// step is how far a column of content that breaks anywhere reaches.
	step := func() float64 { return max(lim(start+h)-start, 1) }
	// progress moves a break at y in the edges of a cloned block out of
	// them: a piece of it has at least a pixel of its content, and the
	// last piece more than its bottom edge.
	progress := func(y float64) float64 {
		for _, c := range s.clones {
			if !s.on(c) {
				continue
			}
			if c.top >= start-mcEps && y > c.top+mcEps && y < c.top+c.et+1-mcEps {
				y = min(c.top+c.et+1, c.bot)
			}
			if y > c.bot-c.eb-mcEps && y < c.bot-mcEps {
				y = c.bot
			}
		}
		return y
	}
	newCol := func(y, more float64) {
		starts = append(starts, y)
		start, used = y, y
		tr = s.startTrim(y)
		if more > mcEps {
			need = min(need, more)
		}
		if y > avoidTop+mcEps && y < avoidBot-mcEps {
			bad++
		}
	}
	// lineBreak returns where the break before unit i goes: before an
	// earlier line of its block when orphans and widows ask for it and
	// that can be, and whether they allow it.
	lineBreak := func(i int, u mcUnit) (float64, bool) {
		if u.kind != uLine || u.lines <= 1 || len(starts) == s.discardAt || s.loose {
			return u.breakY, true // what is discarded does not count
		}
		j := u.line
		if u.lines-j < u.widow {
			j = u.lines - u.widow
		}
		if j < u.orphans {
			j = 0
		}
		if j < u.line {
			// Orphans before widows, when the block starts above the
			// column: as many lines as orphans ask stay in it.
			f := u.line
			for f > 0 && s.lineAt(i, f-1).breakY >= start-mcEps {
				f--
			}
			if f > 0 && j-f < u.orphans {
				if j = f + u.orphans; j >= u.line {
					return u.breakY, false
				}
			}
		}
		if j < u.line {
			// Not where break-before or break-after avoid a break:
			// that is worse than orphans or widows.
			if y := s.lineAt(i, j).breakY; y > start+mcEps && !s.avoidAt(y) {
				return y, true
			}
			return u.breakY, false
		}
		return u.breakY, true
	}
	for i := 0; i < len(s.units); i++ {
		u := s.units[i]
		// A line that ends a column may be trimmed at its end.
		bot := u.bot - s.endTrim(u)
		if u.avoid && u.breakY > start+mcEps && (u.breakY >= lim(u.breakY)-mcEps || bot > lim(bot)+mcEps) {
			// break-before or break-after avoids the break before it:
			// it goes before an earlier box that allows it, when it
			// breaks there.
			breaks := u.breakY >= lim(u.breakY)-mcEps || u.kind != uSoft && (u.kind != uAvoid || u.bot-u.breakY <= h+mcEps)
			if j := s.earlierBreak(i, start); breaks && j >= 0 && len(starts) < maxCols {
				// A taller column would save the break when it takes
				// the box, also one without content.
				more := u.bot - lim(u.bot)
				if more <= mcEps {
					more = u.breakY - lim(u.breakY) + mcEps
				}
				newCol(s.units[j].breakY, more)
				i = j - 1
				continue
			}
			if breaks {
				// A taller column that takes the box saves the break.
				if more := u.bot - lim(u.bot); more > mcEps {
					need = min(need, more)
				}
			}
			bad++
		}
		// A box without content or height at the end of the column
		// still fits in it.
		edge := mcEps
		if u.kind == uSoft && u.bot <= u.breakY+mcEps {
			edge = -mcEps
		}
		for u.breakY > start+mcEps && u.breakY >= lim(u.breakY)-edge && len(starts) < maxCols {
			more := u.breakY - lim(u.breakY) + mcEps
			if u.kind != uSoft {
				more = u.bot - lim(u.bot)
			}
			st := step()
			at := progress(max(start+st, min(used, u.breakY)))
			if max(used, softEnd) <= lim(max(used, softEnd))+mcEps && (u.breakY < start+h+st || u.gap) {
				// Only margins or a gap before it: they are truncated.
				at = u.breakY
			}
			if u.kind == uLine && u.breakY < start+h+st {
				if y, ok := lineBreak(i, u); !ok {
					bad++
				} else if y < u.breakY-mcEps {
					at = y
				}
			}
			newCol(at, more)
		}
		if u.forced && u.breakY > start+mcEps {
			// After the breaks that the content before it needs.
			newCol(u.breakY, math.Inf(1))
		}
		if u.kind != uSoft && bot > lim(bot)+mcEps && u.breakY > start+mcEps && (u.kind != uAvoid || u.bot-u.breakY <= h+mcEps) && (u.cbot == 0 || u.cbot > lim(u.cbot)+mcEps) {
			at, ok := lineBreak(i, u)
			if !ok {
				bad++
			}
			newCol(at, bot-lim(bot))
		}
		if u.kind != uSoft && u.bot > lim(u.bot)+mcEps && u.cbot > 0 && u.cbot <= lim(u.cbot)+mcEps {
			// It overflows the column, which a taller one would save.
			need = min(need, u.bot-lim(u.bot))
		}
		if u.kind == uAvoid && u.bot-u.breakY > h+mcEps {
			// Taller than a column, it breaks as its content does.
		} else if u.beside && u.breakY <= start+mcEps && u.bot > lim(u.bot)+mcEps {
			softEnd = max(softEnd, u.bot)
		} else if u.kind != uSoft {
			used = max(used, u.bot)
		} else {
			softEnd = max(softEnd, u.bot)
		}
		if u.kind == uAvoid {
			avoidTop, avoidBot = u.top, u.bot
		}
	}
	for len(starts) < maxCols {
		at := progress(max(start+step(), used))
		if s.end <= at+mcEps {
			break
		}
		newCol(at, s.end-lim(s.end))
	}
	return starts, need, bad
}

// avoidAt tells that break-before or break-after avoid a break at y.
func (s *mcSeg) avoidAt(y float64) bool {
	for _, u := range s.units {
		if u.avoid && math.Abs(u.breakY-y) <= mcEps {
			return true
		}
	}
	return false
}

// lineAt returns the unit of line j of the block of line unit i, which
// the units of floats may be between; the zero unit when it is not in s.
func (s *mcSeg) lineAt(i, j int) mcUnit {
	u := s.units[i]
	is := func(v mcUnit) bool { return v.kind == uLine && v.blk == u.blk && v.line == j }
	if j <= u.line {
		for k := i; k >= 0; k-- {
			if is(s.units[k]) {
				return s.units[k]
			}
		}
	} else {
		for k := i; k < len(s.units); k++ {
			if is(s.units[k]) {
				return s.units[k]
			}
		}
	}
	return mcUnit{}
}

// earlierBreak returns the last unit before unit i that a break may go
// before, after start: one that break-before, break-after, break-inside,
// orphans and widows allow a break before; else -1.
func (s *mcSeg) earlierBreak(i int, start float64) int {
	ok := func(j int) bool {
		u := s.units[j]
		y := u.breakY
		if y <= start+mcEps || u.forced || u.kind == uLine && u.line > 0 && (u.line < u.orphans || u.lines-u.line < u.widow) {
			return false
		}
		for k, v := range s.units {
			if math.Abs(v.breakY-y) <= mcEps && v.avoid || k < j && v.kind == uAvoid && v.top < y-mcEps && v.bot > y+mcEps {
				return false
			}
		}
		return true
	}
	for j := i - 1; j >= 0; j-- {
		if s.units[j].breakY < s.units[i].breakY-mcEps && ok(j) {
			// The first of the units that start there.
			for j > 0 && math.Abs(s.units[j-1].breakY-s.units[j].breakY) <= mcEps {
				j--
			}
			return j
		}
	}
	return -1
}

// from returns the content of s from y on.
func (s *mcSeg) from(y float64) *mcSeg {
	if y <= s.start+mcEps {
		return s
	}
	r := &mcSeg{start: y, end: max(y, s.end), spanner: s.spanner, clones: s.clones, first: s.first, trimEnd: s.trimEnd, over: s.over}
	for _, u := range s.units {
		if u.bot > y+mcEps || u.breakY >= y-mcEps {
			r.units = append(r.units, u)
		}
	}
	return r
}

// misfit returns the first column from first on of the n of a row of
// columns h high that starts with content that does not fit in it, or
// breaks where orphans or widows forbid, but that would fit in a
// fragmentainer fresh high; else -1.
func (s *mcSeg) misfit(starts []float64, n int, h, fresh float64, first int) int {
	for i := first; i < min(n, len(starts)); i++ {
		for k, u := range s.units {
			if u.breakY < starts[i]-mcEps {
				continue
			}
			if i+1 < len(starts) && u.breakY >= starts[i+1]-mcEps {
				if u.kind == uLine && u.line > 0 && !s.avoidBroken(starts[1:i+1]) {
					// The break before it: the lines of its block
					// before and after it. A break in a box with
					// break-inside: avoid before it is worse, and stays.
					if first, last := s.lineAt(k, 0), s.lineAt(k, u.lines-1); first.kind == uLine && last.kind == uLine && first.breakY >= starts[i]-mcEps && (u.line < u.orphans || u.lines-u.line < u.widow) &&
						last.bot-starts[i] <= fresh+mcEps {
						return i
					}
				}
				break
			}
			if u.kind != uSoft && u.breakY <= starts[i]+mcEps && u.bot-starts[i] > h+mcEps && u.bot-starts[i] <= fresh+mcEps {
				return i
			}
		}
	}
	return -1
}

// avoidBroken tells that one of the breaks is in a box with break-inside:
// avoid.
func (s *mcSeg) avoidBroken(breaks []float64) bool {
	for _, u := range s.units {
		if u.kind != uAvoid {
			continue
		}
		for _, y := range breaks {
			if y > u.top+mcEps && y < u.bot-mcEps {
				return true
			}
		}
	}
	return false
}

// filled returns the number of columns that have content.
func (s *mcSeg) filled(starts []float64) int {
	n := 0
	for _, u := range s.units {
		for n < len(starts) && starts[n] <= u.breakY+mcEps {
			n++
		}
		// A box without content fills the columns it goes through.
		for u.kind == uSoft && n < len(starts) && starts[n] < u.bot-mcEps {
			n++
		}
	}
	for n < len(starts) && starts[n] < s.over-mcEps {
		n++
	}
	return n
}

// colPiece is the content between two column breaks, from s on in the
// single column, and how far it moves.
type colPiece struct {
	s      float64
	dx, dy float64
	h      float64 // the height of the column
	span   *Box    // the spanner, if it is one
	te     float64 // the top edges of the cloned blocks it starts in, above s in the column
	trim   float64 // how much text-box-trim trims from its first line, which moves it up
	col    int     // the column in its row
}

// fragCtx is how a multi-column container breaks its content, for the
// multi-column containers in it, which put their rows of columns in its
// columns. In the single column of its content, each column is a
// fragmentainer from where it starts to there plus its height.
type fragCtx struct {
	owner *Box
	frags []fragRange // those known, in order
	top   float64     // where the first one starts when none are known
	h     float64     // the height of the others
	asked []fragAsk   // the answers given
}

type fragRange struct{ top, bot float64 }

type fragAsk struct {
	y float64
	f fragRange
}

// at returns the fragmentainer that content at y is in.
func (c *fragCtx) at(y float64) fragRange {
	f := c.find(c.frags, y)
	c.asked = append(c.asked, fragAsk{y, f})
	return f
}

func (c *fragCtx) find(frags []fragRange, y float64) fragRange {
	top := c.top
	if n := len(frags); n > 0 {
		i := 0
		for j, f := range frags {
			if f.top <= y+mcEps {
				i = j
			}
		}
		f := frags[i]
		if i < n-1 || y < f.bot-mcEps || y <= f.top+mcEps {
			return f
		}
		top = f.bot
	}
	h := max(c.h, 1)
	if k := math.Floor((y - top + mcEps) / h); k > 0 && !math.IsInf(h, 1) {
		top += k * h
	}
	return fragRange{top, top + h}
}

// agrees tells that the answers given hold for the fragmentainers frags.
func (c *fragCtx) agrees(frags []fragRange) bool {
	for _, a := range c.asked {
		f := c.find(frags, a.y)
		if math.Abs(f.top-a.f.top) > mcEps || math.Abs(f.bot-a.f.bot) > mcEps && !(math.IsInf(f.bot, 1) && math.IsInf(a.f.bot, 1)) {
			return false
		}
	}
	return true
}

// fragFor returns the fragmentation of the multi-column container that
// b is in, when it breaks b: b and the boxes between them break.
func (l *layouter) fragFor(b *Box) *fragCtx {
	c := l.frag
	if c == nil || b.isFloat() || b.outOfFlow() || b.isInlineLevel() || clips(b) && scrolls(b) || b.st.ContainSize&2 != 0 {
		return nil
	}
	sp := c.owner.mcol.spanners
	if containsBox(sp, b) {
		return nil
	}
	for p := b.parent; p != c.owner; p = p.parent {
		if p == nil || p.outOfFlow() || monolithic(p) || containsBox(sp, p) {
			return nil
		}
	}
	return c
}

// layoutMulticol lays out a multi-column container, see multicol.
func (l *layouter) layoutMulticol(b *Box, cssH float64, mc *margins, fl *floats) {
	st := b.st
	u := b.w
	gap := columnGap(st, u)
	n, w := columnCount(st, u, gap)
	outer := l.fragFor(b)
	// The height the columns may have: column-height, else that of the
	// container, else its max-height.
	avail := cssH
	cell := st.Display == "table-cell"
	if cell {
		// The height of a cell is the least it gets, and max-height
		// does not apply to it.
		avail = -1
	}
	if avail < 0 {
		avail = math.Inf(1)
		if !st.MaxHeight.Auto && !cell {
			avail = b.clampH(math.Inf(1), b.parentHeight())
		}
	}
	if !st.Cols.Height.Auto {
		avail = max(0, st.Cols.Height.Resolve(0))
	}
	// Multi-column containers in it break at its columns. Where these
	// are follows from their content, which is laid out again until it
	// agrees with them.
	guess := avail
	if outer != nil && math.IsInf(guess, 1) {
		guess = outer.h
	}
	saveMC := *mc
	asked := 0
	if outer != nil {
		asked = len(outer.asked)
	}
	laidOut := false
	// try lays out the content in a single column, with its columns at
	// known and others guess high after them.
	try := func(known []fragRange, guess float64) (*fragCtx, []mcSeg) {
		if laidOut {
			unplaceFloats(b)
			if fl != nil {
				*fl = floats{}
			}
			*mc = saveMC
		}
		laidOut = true
		m := &multicol{n: n, w: w, gap: gap, fullW: u, broken: outer != nil}
		b.mcol = m
		b.w = w
		ctx := &fragCtx{owner: b, frags: known, top: b.y, h: guess}
		saveSpan, saveFrag, saveH := l.spanCtx, l.frag, len(l.spanned)
		l.spanCtx, l.frag = b, ctx
		l.afterSpan = false
		l.layoutFlow(b, cssH, mc, fl, false)
		l.spanCtx, l.frag, l.spanned, l.afterSpan = saveSpan, saveFrag, l.spanned[:saveH], false
		b.w = u
		// Relative positioning moves the boxes after the columns
		// break them.
		relShift(b, -1)
		l.expandRows(b, ctx)
		c := mcCollect{pendTop: math.Inf(1), m: m, l: l, owner: b}
		c.segs = []mcSeg{{start: b.y, end: b.y}}
		c.collect(b)
		// The bottom margin of the last box is in the columns too.
		last := &c.segs[len(c.segs)-1]
		last.end = max(last.end, b.y+b.contentH)
		if (!st.Cols.FillAuto || math.IsInf(avail, 1)) && outer == nil {
			absRoom(b, b, c.segs, math.NaN())
		}
		for i := range c.segs {
			c.segs[i].clones = c.clones
			c.segs[i].first = c.segs[i].start
		}
		return ctx, c.segs
	}
	// settle lays out the content until it agrees with the columns, and
	// tells whether multi-column containers in it break.
	var r mcRows
	settle := func(known []fragRange, guess float64) bool {
		for i := 0; ; i++ {
			ctx, segs := try(known, guess)
			if outer != nil {
				outer.asked = outer.asked[:asked]
			}
			r = l.mcRows(b, b.mcol, segs, cssH, avail, outer)
			if len(ctx.asked) == 0 {
				return false
			}
			if i == 5 || ctx.agrees(r.frags) {
				return true
			}
			known, guess = r.frags, r.lastH
		}
	}
	if settle(nil, guess) && (!st.Cols.FillAuto || math.IsInf(avail, 1)) && outer == nil {
		// The last row of columns is balanced: it gets the lowest
		// height that its content fits in, laid out again for each.
		prefix := r.frags[:len(r.frags)-r.lastN]
		rows := len(b.mcol.sets)
		fits := func(h float64) bool {
			_, segs := try(prefix, h)
			t := l.mcRows(b, b.mcol, segs, cssH, avail, nil)
			return t.lastH <= h+mcEps && len(b.mcol.sets) == rows
		}
		lo, hi := 0.0, r.lastH
		for hi-lo > 0.5 {
			if mid := (lo + hi) / 2; fits(mid) {
				hi = mid
			} else {
				lo = mid
			}
		}
		if h := math.Ceil(lo - mcEps); h < hi-mcEps && fits(h) {
			hi = h // a whole number when it can
		}
		settle(prefix, hi)
	}
	pieces, y := r.pieces, r.y
	b.mcol.pieces = pieces
	if outer != nil {
		b.mcol.outer = outer.owner
	}
	if !math.IsInf(r.discard, 1) {
		l.discardAfter(b, r.discard)
	}
	p := mcPlacer{owner: b, pieces: pieces, atomic: map[*Box]int{}, bySeg: true}
	// The first baseline is the highest of those of the columns of the
	// first row: that of the first line in it, unless a column after
	// it starts higher with a line.
	first := math.Inf(1)
	if b.hasBase && pieces[0].span == nil {
		row := pieces[0].s + pieces[0].dy
		lineBaselines(b, func(y float64) {
			if c := pieces[p.atFrom(0, y)]; c.span == nil && math.Abs(c.s+c.dy-row) <= mcEps {
				first = min(first, y+c.dy)
			}
		})
	}
	p.content(b)
	p.bySeg, p.after = false, 0
	p.markers(b)
	relShift(b, 1)
	// The baselines are those of the first and the last line, or the
	// higher one above.
	if b.hasBase {
		b.baseline += pieces[p.at(b.baseline)].dy
		b.lastBase += pieces[p.at(b.lastBase)].dy
		b.baseline = min(b.baseline, first)
	}
	total := y - b.y
	h := total
	if cssH >= 0 {
		h = cssH
	}
	b.contentH = total
	b.h = b.kwClampH(b.clampH(max(0, h), b.parentHeight()), total)
}

// relShift moves the relatively positioned blocks in the flow in b by
// their offset times sign, but not those in a multi-column container in
// it, whose columns did so already.
func relShift(b *Box, sign float64) {
	for _, k := range b.kids {
		if k.outOfFlow() || k.isFloat() || k.isInlineLevel() {
			continue
		}
		if k.relDY != 0 {
			shift(k, 0, sign*k.relDY)
		}
		if k.mcol == nil && k.fr == nil {
			relShift(k, sign)
		}
	}
}

// lineBaselines calls f with the baselines of the lines in the flow in b.
func lineBaselines(b *Box, f func(y float64)) {
	for _, ln := range b.lines {
		f(ln.baseline)
	}
	for _, k := range b.kids {
		if !k.outOfFlow() && !k.isFloat() && !k.isInlineLevel() {
			lineBaselines(k, f)
		}
	}
}

// mcRows is where the content of a multi-column container goes.
type mcRows struct {
	pieces  []colPiece
	y       float64     // where it ends
	discard float64     // where continue: discard discards the content
	frags   []fragRange // its columns in the single column
	lastH   float64     // the height of the last row
	lastN   int         // and its number of columns
}

// mcRows cuts the content of a multi-column container into rows of
// columns, between the spanners. Those of a container that outer breaks
// go in its fragmentainers.
func (l *layouter) mcRows(b *Box, m *multicol, segs []mcSeg, cssH, avail float64, outer *fragCtx) mcRows {
	st := b.st
	n, w, gap, u := m.n, m.w, m.gap, m.fullW
	colH := !st.Cols.Height.Auto
	// With column-wrap, the columns that do not fit in a row go to the
	// next row, a row gap below it. Rows that are avail high start at
	// slots of avail plus the gap; spanners take room in them too.
	wrap := st.Cols.wraps()
	rowGap := 0.0
	if wrap && st.rowGapSet {
		rowGap = max(0, st.RowGap.Resolve(max(cssH, 0)))
	}
	slotted := wrap && !math.IsInf(avail, 1)
	gridTop := b.y // where the slots start
	// begin returns where something that needs room high starts at y or
	// after it goes, the room there, and whether the end of a
	// fragmentainer of outer limits it.
	begin := func(y, need float64, breaks bool) (float64, float64, bool) {
		for range 1000 {
			fr := fragRange{math.Inf(-1), math.Inf(1)}
			if outer != nil {
				fr = outer.at(y)
				if y > fr.top+mcEps && y >= fr.bot-mcEps {
					y, gridTop = fr.bot, fr.bot
					// The next one may start further down, past the
					// top edge of the container where it clones it.
					if i := slices.Index(outer.frags, fr); i >= 0 && i+1 < len(outer.frags) && st.DecoClone {
						y = max(y, min(outer.frags[i+1].top, y+b.b[0]+b.p[0]))
						gridTop = y
					}
					continue
				}
			}
			room, cut := fr.bot-y, outer != nil
			top := fr.top
			if slotted {
				k := math.Floor((y - gridTop + mcEps) / max(avail+rowGap, 1e-9))
				top = gridTop + k*(avail+rowGap)
				if y > top+mcEps && y >= top+avail-mcEps {
					top += avail + rowGap
				}
				if top >= fr.bot-mcEps {
					// The gap reaches the next fragmentainer.
					y, gridTop = fr.bot, fr.bot
					continue
				}
				y = max(y, top)
				if sr := top + avail - y; sr <= room+mcEps {
					room, cut = sr, false
				} else if y > fr.top+mcEps && y > b.y+mcEps {
					// The slot does not fit in the fragmentainer. The
					// first one is cut there, where the container is.
					y, gridTop = fr.bot, fr.bot
					continue
				}
			}
			if need > room+mcEps {
				switch {
				case cut && y > fr.top+mcEps && !breaks:
					y, gridTop = fr.bot, fr.bot
					continue
				case !cut && slotted && y > top+mcEps && avail+rowGap > 0:
					y = top + avail + rowGap
					continue
				}
			}
			return y, room, cut
		}
		return y, 0, false
	}
	rtl := st.Direction == "rtl"
	colX := func(i int) float64 {
		if rtl {
			return u - w - float64(i)*(w+gap)
		}
		return float64(i) * (w + gap)
	}
	r := mcRows{discard: math.Inf(1)}
	y := b.y
	afterGap := false
	cutRow := false // the last row of columns goes on in the next fragmentainer
	for si := range segs {
		seg := &segs[si]
		last := si == len(segs)-1
		seg.trimStart, seg.trimEnd = si == 0, last
		for from := seg.start; ; {
			s := seg.from(from)
			if st.Clamp.On && st.Clamp.discard {
				s.discardAt = n
			}
			// The room left in the container: column-fill: auto fills the
			// last row of columns.
			room, cut := math.Inf(1), false
			if slotted || outer != nil {
				y, room, cut = begin(y, 0, true)
			}
			if !slotted && !math.IsInf(avail, 1) {
				own := avail
				if !colH {
					own = max(1, avail-(y-b.y))
				}
				if own < room-mcEps {
					room, cut = own, false
				}
			}
			// The content of the row: with column-wrap and no room
			// limit, up to the forced break before the n+1st column, and
			// so with continue: discard, which discards the columns
			// after the row.
			rowEnd := s.end
			byBreaks := wrap && math.IsInf(room, 1) || st.Clamp.On && st.Clamp.discard
			if byBreaks {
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
				return len(starts) <= n || byBreaks && starts[n] >= rowEnd-mcEps
			}
			var h float64
			var starts []float64
			// That of an outer fragmentainer does too, without a height
			// of its own: then the row is as high as its content. With
			// column-fill: balance the last row is balanced in it.
			fill := st.Cols.FillAuto && !math.IsInf(room, 1) && !math.IsInf(avail, 1) && last
			short := st.Cols.FillAuto && !fill && outer != nil && cut && !math.IsInf(room, 1) && last
			fill = fill || short
			if (slotted || outer != nil) && !fill && !math.IsInf(room, 1) {
				// Rows before the last are full, but for those of
				// column-height that column-fill balances: each is
				// balanced, with the content that fills it.
				if starts, _, _ = s.columns(room); len(starts) > n {
					if slotted && outer == nil && !st.Cols.FillAuto {
						rowEnd, byBreaks = starts[n], true
					} else {
						fill = true
					}
				}
			}
			switch {
			case len(s.units) == 0:
				// Only margins.
				h = max(0, s.end-s.start)
				starts = []float64{s.start}
				if slotted || outer != nil {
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
						// What is above the start of the row is not in it.
						h = max(h, u.bot-max(u.top, s.start))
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
				if !endsRow(starts) && !wrap && !cut {
					// Breaks that orphans and widows avoid are better
					// than columns after the last.
					s.loose = true
					if loose, _, _ := s.columns(h); len(loose) < len(starts) {
						starts = loose
					} else {
						s.loose = false
					}
				}
			}
			if st.Clamp.On && st.Clamp.discard && len(starts) > n && math.IsInf(r.discard, 1) {
				r.discard = starts[n]
				starts = starts[:n]
			}
			// The columns that do not fit go to the next row, with
			// column-wrap or in the next fragmentainer.
			more := (wrap || cut) && len(starts) > n
			row := starts
			if more {
				row = starts[:n]
			}
			if cut && len(s.units) > 0 {
				// Content that a next fragmentainer would fit in better
				// goes there: the row ends before its column, or goes
				// there itself, unless that breaks where break-before
				// avoids it.
				fr := outer.at(y)
				fresh := outer.at(fr.bot)
				first := 0
				if y <= fr.top+mcEps || from <= b.y+mcEps && avoidBreak(st.Cols.Before) {
					first = 1
				}
				if i := s.misfit(starts, len(row), h, fresh.bot-fresh.top, first); i == 0 {
					y = fr.bot
					continue
				} else if i > 0 {
					row, more = starts[:i], true
					starts = starts[:i+1]
				}
			}
			set := colSet{top: y, h: h, n: s.filled(row), cols: len(row)}
			if wrap && rowGap > 0 && len(m.sets) > 0 {
				// A row in a slot after the first, or after a row
				// and its gap.
				if slotted {
					k := (y - gridTop) / (avail + rowGap)
					if k > 0.5 && math.Abs(k-math.Round(k))*(avail+rowGap) < mcEps*4 {
						set.gapAbove = rowGap
					}
				} else if afterGap {
					set.gapAbove = rowGap
				}
			}
			afterGap = false
			set.cont, cutRow = cutRow, false
			used := h // the height the row takes
			// A single column of content is as high as that content,
			// also where max-height alone limits the height.
			capped := st.Cols.FillAuto && cssH < 0 && !colH && outer == nil && !wrap
			if (short || capped) && !more && len(row) == 1 {
				used = max(0, min(h, s.end-row[0]))
				set.h = used
			}
			if last && !more {
				switch {
				case cssH >= 0 && !wrap && outer == nil:
					// The last row of columns reaches the bottom of the
					// container, though its content does not when no
					// spanner is before it.
					set.h = max(h, b.y+cssH-y)
					if si > 0 {
						used = set.h
					}
				case slotted && colH:
					// That of column-height.
					set.h = max(h, room)
					used = set.h
				}
			}
			if cut && !math.IsInf(avail, 1) && (len(s.units) > 0 || seg.spanner == nil) {
				// Its columns reach the end of the fragmentainer, unless
				// they are empty before a spanner.
				set.h = max(h, room)
				used = set.h
			}
			m.sets = append(m.sets, set)
			s.h = h
			for _, c := range s.clones {
				if c.sect > 0 && c.top >= s.start-mcEps && c.top < s.start+h*float64(len(row)) {
					// Where it starts tells whether it repeats.
					c.box.repeatOff = !s.on(c)
				}
			}
			ph := h
			if len(s.units) == 0 && last && !more && st.Cols.FillAuto {
				// Empty columns at the end are as high as the row: the
				// absolutely positioned boxes in them fill them.
				ph = max(h, set.h)
			}
			for i, sy := range row {
				// The edges of cloned blocks that the columns break take
				// room at the start and end of the column.
				te, tr := s.cloneTop(sy), s.startTrim(sy)
				bot := sy + h - te + tr
				bot -= s.cloneBottom(bot)
				r.pieces = append(r.pieces, colPiece{s: sy, dx: colX(i), dy: y - sy + te - tr, h: ph, te: te, trim: tr, col: i})
				r.frags = append(r.frags, fragRange{sy, bot})
			}
			r.lastH, r.lastN = h, len(row)
			if !more {
				y += used
				break
			}
			switch {
			case cut:
				y += room
				cutRow = true
			case slotted:
				y += room + rowGap
			default:
				y += h + rowGap
				afterGap = true
			}
			from = starts[len(row)]
		}
		if !math.IsInf(r.discard, 1) {
			break // what follows the overflow columns is discarded too
		}
		if k := seg.spanner; k != nil {
			// From where the content before it ends, with the margin
			// between them, or from its top margin edge when content
			// before it overflows below that. The margins of spanners
			// next to each other collapse: then the content between
			// them is empty and starts where its margin does.
			top := min(seg.end, max(seg.start, k.marginBox().Y))
			sh := k.marginBox().Bottom() - top
			if slotted || outer != nil {
				// In the room left in its slot or fragmentainer, else
				// in the next one.
				y, _, _ = begin(y, sh, !monolithic(k) && !avoidBreak(k.st.Cols.Inside))
			}
			// Forced breaks before and after it break the outer
			// fragmentainer. Those of a spanner at the start or the end
			// of the container go before or after the container: the
			// fragmentainer breaks there, see mcCollect.rows.
			first := si == 0 && len(seg.units) == 0
			end := si == len(segs)-2 && len(segs[si+1].units) == 0
			if outer != nil && forcedBreak(k.st.Cols.Before) && !first {
				if fr := outer.at(y); y > fr.top+mcEps {
					y = fr.bot
				}
			}
			r.pieces = append(r.pieces, colPiece{s: top, dy: y - top, span: k})
			y += sh
			if outer != nil && forcedBreak(k.st.Cols.After) && !end {
				if fr := outer.at(y); y > fr.top+mcEps {
					y = fr.bot
				}
			}
		}
	}
	r.y = y
	return r
}

// mcPlacer moves the content of a multi-column container to its columns.
type mcPlacer struct {
	owner  *Box // the multi-column container
	pieces []colPiece
	atomic map[*Box]int // the piece of the line of an atomic inline
	nested int          // in a multi-column container that it breaks, which placed its content already
	first  int          // the piece of the box whose content it places: content above it goes there too
	// With bySeg, content goes in the row of columns between the
	// spanners it is between in the tree, also where negative margins
	// or overflow put it next to content before or after a spanner in
	// the single column: after is the first piece after the last
	// spanner placed.
	bySeg bool
	after int
	// One more than the last piece that content can go in, 0 for no
	// limit: the content that an overflow clip hides below its edge
	// stays in the piece of that edge.
	stop int
	own  bool // the pieces are those of an absolutely positioned box, see absInColumns
}

// at returns the piece that y of the single column is in.
func (p *mcPlacer) at(y float64) int {
	return p.atFrom(max(p.first, p.after), y)
}

// atFrom returns the piece from lo on that y of the single column is in.
func (p *mcPlacer) atFrom(lo int, y float64) int {
	lo = min(lo, len(p.pieces)-1)
	if p.bySeg && p.pieces[lo].span != nil {
		return lo // in a spanner
	}
	i := lo
	for j := lo; j < len(p.pieces); j++ {
		c := p.pieces[j]
		if p.bySeg && c.span != nil {
			break
		}
		if c.s <= y+mcEps {
			i = j
		}
	}
	if p.stop > lo && i >= p.stop {
		i = p.stop - 1
	}
	return i
}

// spanner returns the piece of spanner k, else -1.
func (p *mcPlacer) spanner(k *Box) int {
	if p.bySeg && k.st.Cols.SpanAll {
		for i, c := range p.pieces {
			if c.span == k {
				return i
			}
		}
	}
	return -1
}

// end returns the piece that the bottom of k, at y, is in: after the
// last spanner in it, if any.
func (p *mcPlacer) end(k *Box, y float64) int {
	if p.bySeg {
		for i := len(p.pieces) - 1; i > p.after; i-- {
			if c := p.pieces[i]; c.span != nil && c.span != k && isInside(c.span, k) {
				return p.atFrom(i+1, y)
			}
		}
	}
	return p.at(y)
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
		if p.staticFlow(k) {
			return
		}
		i := p.at(k.staticY)
		if i > max(p.first, p.after) && math.Abs(p.pieces[i].s-k.staticY) <= mcEps && p.pieces[i-1].span == nil && afterInFlow(k) {
			// At a break, after content in the column before it: it is
			// there, at its end.
			i--
		}
		c := p.pieces[i]
		k.staticX += c.dx
		k.staticR += c.dx
		k.staticY += c.dy
		return
	}
	p.flow(k)
}

// contentEnd returns how far the children in the flow of k, and the
// empty rows of a grid, that start above y reach, without their margins, -Inf
// when it has none: below the end of a column, only those take k with
// them, not margins or gaps that the break truncates.
func contentEnd(k *Box, y float64) float64 {
	e := math.Inf(-1)
	for _, c := range k.kids {
		if r := c.borderBox(); !c.outOfFlow() && r.Y < y-mcEps {
			e = max(e, r.Bottom())
		}
	}
	for _, ln := range k.lines {
		if ln.y < y-mcEps {
			e = max(e, ln.y+ln.h)
		}
	}
	// So do the rows of a grid without items, but not the gaps after
	// them.
	for _, r := range gridRows(k) {
		if r[0] < y-mcEps && !slices.ContainsFunc(k.kids, func(c *Box) bool {
			b := c.borderBox()
			return !c.outOfFlow() && b.Y < r[1]-mcEps && b.Bottom() > r[0]+mcEps
		}) {
			e = max(e, r[1])
		}
	}
	return e
}

// afterInFlow tells that the out-of-flow box k follows a box in the flow
// of its parent, without a forced break after it.
func afterInFlow(k *Box) bool {
	b := k.parent
	if b == nil || b.inlineFC {
		return false
	}
	i := slices.Index(b.kids, k)
	for j := i - 1; j >= 0; j-- {
		if s := b.kids[j]; !s.outOfFlow() {
			return !forcedBreak(s.st.Cols.After)
		}
	}
	return false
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
		if p.nested == 0 {
			// Absolutely positioned boxes that it is the containing
			// block of are laid out in the single column, see
			// absInColumns.
			k.colRects, k.colPieces = slices.Clone(k.spanRects), p.pieces
		}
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
	if p.nested > 0 && len(k.colFrags) > 0 {
		// The columns of an inner multi-column container broke it:
		// each piece moves with the column it is in.
		for i := range k.colFrags {
			f := &k.colFrags[i]
			y := f.top
			if math.IsInf(y, -1) {
				y = r.Y + f.dy
			} else if f.clone {
				y = (f.top + f.bottom) / 2
			}
			c := p.pieces[p.at(y)]
			f.top += c.dy
			f.bottom += c.dy
			f.dx += c.dx
			f.dy += c.dy
		}
		p.rows(k, false)
		p.markers(k)
		p.content(k)
		return
	}
	c0, c1 := p.at(r.Y), p.end(k, max(r.Y, r.Bottom()-2*mcEps))
	if i := p.spanner(k); i >= 0 {
		// A spanner goes in its own piece, and what follows it after it.
		c0, c1 = i, i
		defer func() { p.after = i + 1 }()
	} else if p.nested == 0 && k.st.Transforms != [4]string{} {
		p.transformed(k)
	}
	if monolithic(k) {
		c := p.pieces[c0]
		shift(k, c.dx, c.dy)
		var static func(b *Box)
		static = func(b *Box) {
			for _, d := range b.kids {
				if d.outOfFlow() && p.staticFlow(d) {
					d.staticX -= c.dx
					d.staticR -= c.dx
					d.staticY -= c.dy
				}
				static(d)
			}
		}
		static(k)
		return
	}
	// Its content moves piece by piece: floats in it may reach other
	// columns, even when it does not.
	c := p.pieces[c0]
	p.rows(k, c0 == c1)
	if c0 == c1 {
		moveOwn(k, c.dx, c.dy)
		k.colDX += c.dx
		k.colDY += c.dy
		if end := c.s + c.dy - c.te + c.h; breaksAsBlock(k) && c0+1 < len(p.pieces) && c.span == nil && r.Bottom()+c.dy > end+mcEps && contentEnd(k, math.Inf(1))+c.dy <= end+mcEps {
			// The bottom margin of its last child, truncated at the
			// break, does not take it past the end of the column.
			k.colFrags = append(k.colFrags, colFrag{top: math.Inf(-1), bottom: end})
		}
		if k.floatList != nil {
			k.floatList.minY += c.dy
			for i := range k.floatList.list {
				k.floatList.list[i].r.X += c.dx
				k.floatList.list[i].r.Y += c.dy
			}
		}
	} else {
		// The columns break it: it paints in pieces.
		clone := k.st.DecoClone && k.b[0]+k.p[0]+k.b[2]+k.p[2] > 0
		shift := 0.0 // see below
		for i := c0; i <= c1; i++ {
			c := p.pieces[i]
			if c.span != nil {
				continue
			}
			c.dy += shift
			f := colFrag{top: math.Inf(-1), bottom: math.Inf(1), dx: c.dx, dy: c.dy, brk: math.Inf(1)}
			if i < c1 {
				f.brk = p.pieces[i+1].s + c.dy
			}
			if i > c0 {
				f.top = c.s + c.dy - shift + c.trim
			}
			if n, end := p.pieces[i+min(1, c1-i)], c.s-shift-c.te+c.h; i < c1 && n.span == nil && !clone && c.h > 1 && empty(k) && gridRows(k) == nil && n.s > end+mcEps {
				// Truncated margins after a box of a definite height
				// put the next column further down the single column:
				// what overflows that box without content goes on
				// from the end of this one.
				f.bottom = end + c.dy
				shift = n.s - end
				k.colFrags = append(k.colFrags, f)
				continue
			}
			if i < c1 {
				// A block container fills the column it breaks in.
				f.bottom = p.pieces[i+1].s + c.dy
				// Margins truncated at the break do not take it past
				// that end.
				if end := c.s + c.dy - c.te + c.trim + c.h - p.cloneAround(k, false); (breaksAsBlock(k) || tablePart(k, p.pieces[i+1].s)) && end > f.bottom {
					f.grow, f.bottom = end-f.bottom, end
				} else if e := contentEnd(k, p.pieces[i+1].s); breaksAsBlock(k) && !math.IsInf(e, -1) {
					f.bottom = max(end, min(f.bottom, e+c.dy))
				}
			}
			if clone {
				// Each piece is a whole box, from the top edges of the
				// cloned blocks around it to their bottom edges.
				f.clone = true
				f.top, f.bottom = r.Y+c.dy, r.Bottom()+c.dy
				if i > c0 {
					f.top = c.s + c.dy - c.te + c.trim + p.cloneAround(k, true)
				}
				if i < c1 {
					// To the end of the column, or below it with the
					// content that overflows it.
					f.bottom = max(c.s+c.dy-c.te+c.trim+c.h-p.cloneAround(k, false), p.pieces[i+1].s+c.dy+k.b[2]+k.p[2])
				}
			}
			k.colFrags = append(k.colFrags, f)
		}
		if k.hasBase {
			k.baseline += p.pieces[p.at(k.baseline)].dy
			k.lastBase += p.pieces[p.at(k.lastBase)].dy
		}
	}
	p.markers(k)
	if k.mcol != nil {
		p.nested++
		defer func() { p.nested-- }()
	}
	defer func(first, stop int) { p.first, p.stop = first, stop }(p.first, p.stop)
	p.first = c0
	if bot, ok := blockClipEnd(k); ok {
		p.stop = p.at(bot-2*mcEps) + 1
	}
	if c0 != c1 {
		p.repeat(k, c0, c1)
	}
	p.content(k)
}

// repeat places the copies of the header and footer of table k, which
// the columns break from piece c0 to c1, see repeated: a header above
// the rows in each column after the first, a footer at the end of each
// column before the last.
func (p *mcPlacer) repeat(k *Box, c0, c1 int) {
	cl, ok := repeated(k)
	if !ok || k.repeatOff {
		return
	}
	head, foot, _ := sections(k)
	in := func(y float64) bool { return y > cl.top+mcEps && y < cl.bot-mcEps }
	for i := c0; i <= c1; i++ {
		c := p.pieces[i]
		if c.span != nil {
			continue
		}
		if head != nil && i > c0 && in(c.s) {
			r := head.borderBox()
			h := p.pieces[p.at(r.Y)]
			head.repeats = append(head.repeats, Point{c.dx - h.dx, c.s + c.dy - cl.et - r.Y - h.dy})
		}
		if foot != nil && i < c1 {
			if y := p.pieces[i+1].s; in(y) && math.Abs(cl.bot-cl.eb-y) > mcEps {
				r := foot.borderBox()
				f := p.pieces[p.at(r.Y)]
				end := c.s + c.dy - c.te + c.h
				foot.repeats = append(foot.repeats, Point{c.dx - f.dx, end - r.H - r.Y - f.dy})
			}
		}
	}
}

// empty tells that k has no content in the flow, or lines.
func empty(k *Box) bool {
	for _, c := range k.kids {
		if !c.outOfFlow() {
			return false
		}
	}
	return len(k.lines) == 0
}

// cloneAround returns the top or bottom edges of the blocks with
// box-decoration-break: clone around k in the multi-column container,
// which the columns break where they break k.
func (p *mcPlacer) cloneAround(k *Box, top bool) float64 {
	e := 0.0
	for a := k.parent; a != nil && a != p.owner; a = a.parent {
		if a.st.DecoClone {
			if top {
				e += a.b[0] + a.p[0]
			} else {
				e += a.b[2] + a.p[2]
			}
		}
	}
	return e
}

// staticFlow tells that an absolutely positioned box goes in pieces as
// its containing block, which these columns or those of a multi-column
// container in them break, see absInColumns: its static position stays in
// the single column.
func (p *mcPlacer) staticFlow(k *Box) bool {
	if k.st.Position != "absolute" {
		return false
	}
	cb := absCB(k)
	if cb != nil && cb.kind == kInline && p.nested == 0 {
		// It is laid out where its inline containing block is in the
		// single column, see absInColumns.
		_, pieces, _ := inlineCB(cb, true)
		return pieces != nil
	}
	if cb == nil || !breaksAsBlock(cb) || len(cb.colFrags) == 0 {
		return false
	}
	m := colContext(cb)
	return m != nil && p.owner != nil && isInside(m, p.owner)
}

// markers moves the list marker of k with the line it is on.
func (p *mcPlacer) markers(k *Box) {
	for i := range k.markerOp {
		op := &k.markerOp[i]
		y := op.R.Y + op.R.H/2
		if op.Kind == OpText {
			y = op.Y // the baseline
		}
		c := p.pieces[p.at(y)]
		op.R.X += c.dx
		op.R.Y += c.dy
		op.X += c.dx
		op.Y += c.dy
	}
	if m := k.markerLines; m != nil && len(m.lines) > 0 {
		c := p.pieces[p.at(m.lines[0].baseline)]
		shift(m, c.dx, c.dy)
	}
}

// rows moves the rows of columns of a multi-column container in the
// columns, each with the column it is in, but only down when the box
// moves along, unless they reach another column than the box.
func (p *mcPlacer) rows(k *Box, own bool) {
	if k.mcol == nil {
		return
	}
	base := 0.0
	if own {
		base = p.pieces[p.at(k.borderBox().Y)].dx
	}
	for i := range k.mcol.sets {
		s := &k.mcol.sets[i]
		c := p.pieces[p.at(s.top)]
		s.top += c.dy
		s.dx += c.dx - base
	}
}

// multicolIntrinsic returns the min-content and max-content widths of the
// content box of a multi-column container: those of a column times the
// column count with the gaps when it is given, or those of a
// spanner when wider. A column is as wide as its content, or as
// column-width when that is given: then its min-content width is the
// smaller of the two.
func (l *layouter) multicolIntrinsic(b *Box) (float64, float64) {
	var mn, mx, smn, smx float64
	if b.inlineFC {
		mn, mx = l.inlineIntrinsic(b)
	} else {
		mn, mx, smn, smx = l.columnIntrinsic(b)
	}
	mn, mx = columnsIntrinsic(b.st, mn, mx)
	return max(mn, smn), max(mx, smx)
}

// columnsIntrinsic returns the min-content and max-content widths of a
// multi-column container in style st from those of a column, mn and mx.
func columnsIntrinsic(st *Style, mn, mx float64) (float64, float64) {
	c := &st.Cols
	if !c.Width.Auto {
		cw := c.Width.Resolve(0)
		mn, mx = min(mn, cw), cw
		mn = min(mn, mx)
	}
	if c.Count > 0 {
		n := float64(c.Count)
		g := columnGap(st, 0) * (n - 1)
		mn, mx = mn*n+g, mx*n+g
	}
	return mn, mx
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
// is in the columns of a multi-column container into those columns, in
// pieces as the content there (CSS Fragmentation 3, 4.1 and CSS
// Positioned Layout 3, 3.3): from where it is in their single column,
// also when that block does not break, or ends above it. The columns
// that it reaches below the content are added, see colsTo. One at its
// static position in a block that the columns break is in that single
// column already, see mcPlacer.box.
//
// One whose containing block is an inline box in columns is laid out
// where the fragments of that box are in the single column, and moves to
// the columns in the same way: the containing block of an inline that the
// columns break is one rectangle in the single column, and the box is in
// as many pieces as that rectangle.
func absInColumns(b *Box) {
	cb := absCB(b)
	if cb == nil {
		return
	}
	if cb.kind == kInline {
		if _, pieces, _ := inlineCB(cb, true); pieces != nil {
			m := colContext(cb)
			if m != nil && m.mcol != nil && m.mcol.outer != nil && len(m.mcol.pieces) > 0 && &m.mcol.pieces[0] == &pieces[0] {
				// The columns of the multi-column containers around
				// place those of this one.
				pieces = m.colsTo(flowBottom(b))
			}
			pl := mcPlacer{owner: m, pieces: pieces, atomic: map[*Box]int{}}
			relShift(b, -1)
			pl.flow(b)
			relShift(b, 1)
		}
		return
	}
	if len(cb.colFrags) > 0 && !breaksAsBlock(cb) {
		return
	}
	m := colContext(cb)
	if m == nil || len(m.mcol.pieces) == 0 {
		return
	}
	// The columns moved the containing block, and the box with it. The
	// relative offsets of the boxes between them move the pieces of the
	// box as they do those of the block, after the columns.
	rel := relTo(cb, m)
	shift(b, -cb.colDX, -cb.colDY-rel)
	defer shift(b, 0, rel)
	// So do those of the boxes in it, which the columns break first.
	relShift(b, -1)
	defer relShift(b, 1)
	b.colDX, b.colDY = 0, 0
	// What an overflow clip around it hides below its edge takes no
	// columns, and stays in the column of that edge.
	y, edge := flowBottom(b), math.Inf(1)
	for a := cb; a != nil && a != m; {
		if e, ok := blockClipEnd(a); ok {
			edge = min(edge, e-a.colDY)
		}
		if a.outOfFlow() {
			a = absCB(a)
		} else {
			a = a.parent
		}
	}
	// Its offsets are from the containing block as the columns break
	// it: each piece of it reaches the end of its column, also where
	// content that does not fit there went on in the next one.
	stitched := len(cb.colFrags) > 0 && absFlows(b) && cb.kind != kGrid
	var top, bot, slack float64
	if stitched {
		r := cb.borderBox()
		top, bot = r.Y-rel, r.Bottom()-rel
		slack = stitch(slices.Clone(m.mcol.pieces), top, bot)
		if b.st.Top.Auto {
			// From its bottom, which is lower by that.
			shift(b, 0, slack)
			y += slack
		}
	}
	pl := mcPlacer{owner: m, pieces: m.colsTo(min(y-slack, edge)), atomic: map[*Box]int{}}
	if !math.IsInf(edge, 1) {
		pl.stop = pieceAt(pl.pieces, edge-2*mcEps) + 1
	}
	if stitched {
		stitch(pl.pieces, top, bot)
	}
	if math.IsInf(edge, 1) {
		// Below its containing block, it fills the columns after it,
		// past spanners and rows without room.
		start, want := cb.borderBox().Bottom()-cb.colDY-rel+slack, y-slack
		start = max(start, b.borderBox().Y)
		for range 100 {
			ps := ownColumns(pl.pieces, start)
			n := len(pl.pieces)
			if l := ps[len(ps)-1]; l.s-l.te+l.trim+l.h >= y-mcEps {
				pl.pieces = ps
				break
			} else {
				want += y - (l.s - l.te + l.trim + l.h)
			}
			pl.pieces = m.colsTo(want)
			if stitched {
				stitch(pl.pieces, top, bot)
			}
			if len(pl.pieces) == n {
				pl.pieces = ownColumns(pl.pieces, start)
				break
			}
		}
	}
	if !math.IsInf(edge, 1) {
		pl.flow(b)
		return
	}
	cbot := 0.0
	if !cb.st.Height.Auto && cb.kind == kBlock {
		cbot = cb.borderBox().Bottom() - cb.colDY - rel
	}
	pl.pieces = ownFlow(b, m, pl.pieces, cbot)
	pl.own = true
	pl.flow(b)
}

// relTo returns how far the relative offsets of a and the boxes around
// it in multi-column container m move it down, after the columns.
func relTo(a, m *Box) float64 {
	rel := 0.0
	for a != nil && a != m {
		if a.outOfFlow() {
			a = absCB(a)
		} else {
			rel += a.relDY
			a = a.parent
		}
	}
	return rel
}

// ownColumns returns pieces with those after the one that content
// ending at y is in moved up in the single column to follow each other,
// without spanners and columns without room: an absolutely positioned
// box from y on fills each of them.
func ownColumns(pieces []colPiece, y float64) []colPiece {
	i := pieceAt(pieces, y-2*mcEps)
	out := slices.Clone(pieces[:i+1])
	for _, q := range pieces[i+1:] {
		if q.span != nil || q.h <= mcEps {
			continue
		}
		if a := out[len(out)-1]; a.span == nil {
			top := q.s + q.dy - q.te // where the column starts on the page
			q.s = a.s - a.te + a.trim + a.h
			q.dy, q.te, q.trim = top-q.s, 0, 0
		}
		out = append(out, q)
	}
	return out
}

// absRoom moves the end of the segments of multi-column container m that
// the absolutely positioned boxes in k, which go in its columns, reach
// below their content to their bottom: balancing gives them room in the
// columns (CSS Positioned Layout 3, 3.3). They are laid out later: only
// those of a definite height count, and in those without, the ones in
// them. at is where k starts when it is such a box, else NaN.
func absRoom(m, k *Box, segs []mcSeg, at float64) {
	for _, a := range k.kids {
		if !a.outOfFlow() {
			if (a.kind == kInline || !monolithic(a)) && a.mcol == nil {
				absRoom(m, a, segs, at)
			}
			continue
		}
		if a.st.Position != "absolute" {
			continue
		}
		cb := absCB(a)
		if cb == nil || cb.kind != kInline && !breaksAsBlock(cb) || colContext(cb) != m {
			continue
		}
		static := a.staticY
		if !math.IsNaN(at) {
			// In one that is not laid out yet, at its top.
			static = at
		}
		r := cb.borderBox()
		top, bot := r.Y+cb.b[0], r.Bottom()-cb.b[2] // the padding box
		switch {
		case !math.IsNaN(at) && cb.outOfFlow():
			top, bot = at, at
		case cb.kind == kInline:
			// An empty one is where the box is.
			top, bot = static, static
			if r, _, ok := inlineCB(cb, false); ok {
				top, bot = r.Y, r.Bottom()
			}
		}
		h := a.st.Height
		y, hh := static, -1.0
		switch {
		case !h.Auto && !h.IsPct():
			hh = h.Resolve(0)
		case !a.st.Top.Auto && !a.st.Bottom.Auto:
			hh = bot - top - a.st.Top.Resolve(bot-top) - a.st.Bottom.Resolve(bot-top)
		}
		switch {
		case !a.st.Top.Auto:
			y = top + a.st.Top.Resolve(bot-top)
		case !a.st.Bottom.Auto && hh >= 0:
			y = bot - a.st.Bottom.Resolve(bot-top) - hh
		case !a.st.Bottom.Auto:
			continue
		}
		if hh < 0 {
			// Of the height of its content: the boxes in it count.
			if a.kind == kBlock {
				absRoom(m, a, segs, y)
			}
			continue
		}
		i := 0
		for j := range segs {
			if segs[j].start <= y+mcEps {
				i = j
			}
		}
		segs[i].end = max(segs[i].end, y+hh)
		segs[i].over = max(segs[i].over, y+hh) // the columns it fills have rules
		if monolithic(a) && a.kind == kBlock {
			// It does not break: the columns are as high as it.
			us := segs[i].units
			j := slices.IndexFunc(us, func(u mcUnit) bool { return u.breakY > y+mcEps })
			if j < 0 {
				j = len(us)
			}
			segs[i].units = slices.Insert(us, j, mcUnit{top: y, bot: y + hh, breakY: y, kind: uMono})
		}
	}
}

// ownFlow returns the pieces that absolutely positioned box b breaks
// into, as a flow of its own (CSS Fragmentation 3, 4.1): from the column
// where it starts, between its own lines and boxes, where they fit in
// the columns after that, of multi-column container m. pieces are those
// of the content of m, cbot the bottom of its containing block when that
// has a definite height.
func ownFlow(b, m *Box, pieces []colPiece, cbot float64) []colPiece {
	if monolithic(b) {
		return pieces
	}
	r := b.borderBox()
	i := pieceAt(pieces, r.Y)
	p := pieces[i]
	if p.span != nil || p.te > mcEps || p.h <= 1 {
		return pieces
	}
	c := mcCollect{pendTop: math.Inf(1), m: m.mcol}
	c.segs = []mcSeg{{start: p.s, end: p.s}}
	// Content that overflows it, or its containing block of a definite
	// height, cbot when not 0, goes on from their end.
	if !b.st.Height.Auto || !b.st.Top.Auto && !b.st.Bottom.Auto {
		c.cbot = r.Bottom()
	}
	if cbot > r.Y+mcEps && (c.cbot == 0 || cbot < c.cbot) {
		c.cbot = cbot
	}
	c.collect(b)
	if len(c.segs) > 1 || len(c.clones) > 0 {
		return pieces
	}
	seg := &c.segs[0]
	if !slices.ContainsFunc(seg.units, func(u mcUnit) bool { return u.kind != uSoft }) {
		return pieces // it breaks anywhere, as the content around it
	}
	seg.end = max(seg.end, flowBottom(b))
	starts, _, _ := seg.columns(p.h)
	if len(starts) <= 1 {
		return pieces
	}
	main := m.colsTo(p.s + p.h*float64(len(starts)+1))
	if i+len(starts) > len(main) {
		return pieces
	}
	out := slices.Clone(pieces[:i+1])
	for j, y := range starts[1:] {
		q := main[i+1+j]
		if q.span != nil {
			return pieces
		}
		top := q.s + q.dy - q.te // where the column starts on the page
		out = append(out, colPiece{s: y, dx: q.dx, dy: top - y, h: q.h, col: q.col})
	}
	return out
}

// stitch moves the starts of pieces in the single column, of the content
// of a block from top to bot there and after it, down by the room left
// at the ends of the columns before them in the block, and returns all
// that room: the block fills the columns it breaks in.
func stitch(ps []colPiece, top, bot float64) float64 {
	d := 0.0
	for j := 1; j < len(ps); j++ {
		a, c := ps[j-1], &ps[j]
		if c.s > top+mcEps && c.s <= bot+mcEps && a.span == nil && c.span == nil {
			d += max(0, a.s-a.te+a.h-c.s)
		}
		if c.s > top+mcEps {
			c.s += d
			c.dy -= d
		}
	}
	return d
}

// colContext returns the multi-column container whose columns the
// absolutely positioned boxes that cb is the containing block of go in:
// the one whose content cb is in, also through the inline containing
// blocks of absolutely positioned boxes, unless a box that does not
// break or a spanner is between them. A spanner of one in the columns
// of another is in those.
func colContext(cb *Box) *Box {
	var path []*Box
	for p := cb; p != nil; {
		if p.kind != kInline && monolithic(p) {
			return nil
		}
		path = append(path, p)
		if p.outOfFlow() {
			// It goes in the columns that its containing block is in.
			if p.st.Position != "absolute" {
				return nil
			}
			if p = absCB(p); p == nil {
				return nil
			}
			continue
		}
		a := p.parent
		if a != nil && a.mcol != nil {
			spans := false
			for _, k := range path {
				if k == a.legend {
					return nil
				}
				spans = spans || containsBox(a.mcol.spanners, k)
			}
			if !spans {
				return a
			}
			if a.mcol.outer == nil {
				return nil
			}
			// A spanner of a multi-column container in the columns of
			// another one is in those.
		}
		p = a
	}
	return nil
}

// colsTo returns the pieces of the content of multi-column container b,
// with the columns added after its last one that reach y in its single
// column, each with how far it moves its content on the page: also by
// the columns of the multi-column containers that b is in.
func (b *Box) colsTo(y float64) []colPiece {
	m := b.mcol
	b.addCols(y)
	ps := slices.Clone(m.pieces)
	if m.outer == nil {
		return ps
	}
	for i := range ps {
		top := ps[i].s + ps[i].dy // in the single column of outer
		ops := m.outer.colsTo(top)
		o := ops[pieceAt(ops, top)]
		ps[i].dx += o.dx
		ps[i].dy += o.dy
	}
	return ps
}

// pieceAt returns the last of pieces that starts at or above y.
func pieceAt(pieces []colPiece, y float64) int {
	i := 0
	for j, c := range pieces {
		if c.s <= y+mcEps {
			i = j
		}
	}
	return i
}

// addCols adds columns after the last one of multi-column container b,
// as high as it, until they reach y in its single column: in its row,
// also beyond its column count, or in a new row in the next
// fragmentainer of the multi-column container that b is in.
func (b *Box) addCols(y float64) {
	m := b.mcol
	for range 1000 {
		last := m.pieces[len(m.pieces)-1]
		if last.span != nil || last.h <= mcEps || last.s+last.h >= y-mcEps || len(m.sets) == 0 {
			return
		}
		c := colPiece{s: last.s + last.h, h: last.h, col: last.col + 1}
		top := last.s + last.dy // where the row is
		set := &m.sets[len(m.sets)-1]
		if o := m.outer; o != nil && c.col >= m.n && b.continues(top) {
			// The next fragmentainer of the outer one.
			op := o.mcol.pieces
			i := pieceAt(op, top)
			next := op[i].s + op[i].h
			if i+1 < len(op) {
				next = op[i+1].s
			}
			o.addCols(next + mcEps*2)
			op = o.mcol.pieces
			on := op[pieceAt(op, next)]
			c.col, c.h, top = 0, on.h, next
			// The new row is placed where the columns of o and those
			// that o is in put that fragmentainer.
			ops := o.colsTo(next)
			f := ops[pieceAt(ops, next)]
			m.sets = append(m.sets, colSet{top: next + f.dy, h: c.h, dx: f.dx - b.colDX, n: 1, cols: 1})
		} else {
			set.n, set.cols = max(set.n, c.col+1), max(set.cols, c.col+1)
			set.h = max(set.h, c.h)
		}
		c.dx = b.columnX(c.col)
		c.dy = top - c.s
		m.pieces = append(m.pieces, c)
	}
}

// continues tells that multi-column container b, in the columns of
// another one, goes on after the fragmentainer that y is in: a box of a
// definite height may end in it, and then its columns overflow there.
func (b *Box) continues(y float64) bool {
	if b.st.Height.Auto {
		return true
	}
	op := b.mcol.outer.mcol.pieces
	i := pieceAt(op, y)
	end := op[i].s + op[i].h
	return b.borderBox().Bottom()-b.colDY-b.b[2]-b.p[2] > end+mcEps
}

// columnX returns where column i of multi-column container b is from its
// content box.
func (b *Box) columnX(i int) float64 {
	m := b.mcol
	if b.st.Direction == "rtl" {
		return m.fullW - m.w - float64(i)*(m.w+m.gap)
	}
	return float64(i) * (m.w + m.gap)
}

// absFlows tells that an absolutely positioned box is placed from its
// containing block rather than its static position in the block axis, so
// that it goes in the columns that break that containing block.
func absFlows(b *Box) bool {
	return b.st.Position == "absolute" && !(b.st.Top.Auto && b.st.Bottom.Auto)
}

// absCB returns the box that is the containing block of an absolutely
// or fixed positioned box.
func absCB(b *Box) *Box {
	next := func(p *Box) *Box {
		if p.inlineParent != nil {
			return p.inlineParent // in an inline box
		}
		return cbParent(p)
	}
	fixed := b.st.Position == "fixed" || b.st.fixedIn
	for p := next(b); p != nil; p = next(p) {
		if !fixed && p.st.positioned() || p.containsFixed() {
			if p.relOf != nil && !p.containsFixed() {
				return p.relOf
			}
			return p
		}
	}
	return nil
}

// breaksAsBlock tells that the columns break the absolutely positioned
// boxes that k is the containing block of with it, in pieces as k: block
// containers, and flex and grid containers.
func breaksAsBlock(k *Box) bool {
	return k.kind == kBlock || k.kind == kFlex || k.kind == kGrid
}

// flowBottom returns the bottom of the border box of b or of the content
// that overflows it, which the columns break with it.
func flowBottom(b *Box) float64 {
	y := b.borderBox().Bottom()
	if clips(b) || monolithic(b) && b.kind != kBlock {
		return y
	}
	for _, k := range b.kids {
		if !k.outOfFlow() {
			y = max(y, flowBottom(k))
		}
	}
	return y
}
