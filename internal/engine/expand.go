package engine

import (
	"cmp"
	"math"
	"slices"

	"github.com/maussoft/web4win/internal/css"
)

// Flex and grid items side by side and the cells of a table row are
// parallel flows: where the columns push content in one of them to the
// next column, the space left at the end of the column is in that item
// only, which grows by it, and so does its row when that makes the item
// taller than the row; the content after the row moves down with it
// (CSS Fragmentation 3, 4.1 and CSS Flexible Box Layout 1, 12). The
// content is laid out in a single column, see layoutMulticol: expandRows
// opens that space in it where the columns that ctx tells of break.

// expandRows grows the rows of parallel flows in the flow of b, the
// multi-column container that ctx is the columns of, where its columns
// push content in an item to the next column.
func (l *layouter) expandRows(b *Box, ctx *fragCtx) {
	if math.IsInf(ctx.h, 1) && len(ctx.frags) == 0 {
		return // one column without end
	}
	l.expandIn(b, b, ctx)
}

func (l *layouter) expandIn(root, b *Box, ctx *fragCtx) {
	if b.kind == kGrid || b.kind == kFlex || b.kind == kRow {
		var items []*Box
		for _, k := range b.kids {
			if !k.outOfFlow() {
				items = append(items, k)
			}
		}
		slices.SortStableFunc(items, func(x, y *Box) int { return cmp.Compare(x.borderBox().Y, y.borderBox().Y) })
		if b.kind == kGrid {
			growIntoGaps(b, items, ctx)
		}
		var rows [][]*Box
		for i := 0; i < len(items); {
			j, bot := i+1, items[i].borderBox().Bottom()
			for j < len(items) && items[j].borderBox().Y < bot-mcEps {
				bot = max(bot, items[j].borderBox().Bottom())
				j++
			}
			rows = append(rows, items[i:j])
			i = j
		}
		column := b.kind == kFlex && !flexAxesOf(b.st).row
		for _, k := range items {
			k.gapTop, k.laneBreak = false, 0
		}
		if column {
			l.expandLanes(root, b, items, ctx)
		}
		for _, row := range rows {
			if (len(row) > 1 || fixedItem(row[0], b)) && !column {
				l.expandRow(root, b, row, ctx)
			}
			for _, k := range row {
				if !monolithic(k) && k.mcol == nil {
					l.expandIn(root, k, ctx)
				}
			}
		}
		return
	}
	if b.inlineFC {
		return
	}
	for _, k := range b.kids {
		if !k.outOfFlow() && !k.isFloat() && !monolithic(k) && k.mcol == nil && !k.st.Cols.SpanAll {
			l.expandIn(root, k, ctx)
		}
	}
}

// growIntoGaps lets the row after a row gap of grid c that a column break
// truncates grow up into the gap where an item spans the gap: the rest of
// that item after the break is in the row (CSS Gap Decorations 1, 3.6).
// The items that start in the row move up to the break, and those
// stretched grow by that.
func growIntoGaps(c *Box, items []*Box, ctx *fragCtx) {
	rows := gridRows(c)
	for i := 1; i < len(rows); i++ {
		end, top := rows[i-1][1], rows[i][0]
		if top <= end+mcEps {
			continue
		}
		spans := false
		for _, k := range items {
			if r := k.marginBox(); r.Y < end-mcEps && r.Bottom() > top+mcEps {
				spans = true
			}
		}
		if !spans {
			continue
		}
		// The break at the start of the gap or in it.
		fr := ctx.at(end)
		at := fr.top
		if at < end-mcEps {
			at = fr.bot
		}
		if at > top-mcEps {
			continue
		}
		d := top - at
		truncated := true
		for _, k := range items {
			if r := k.marginBox(); r.Y < end-mcEps && r.Bottom() > top+mcEps {
				truncated = truncateSubgridGap(k, at) && truncated
			}
		}
		for _, k := range items {
			if y := k.marginBox().Y; y >= top-mcEps && y < rows[i][1]-mcEps {
				truncated = false // they grow the row
			}
		}
		last := rows[len(rows)-1][1]
		for _, k := range items {
			y := k.marginBox().Y
			if truncated {
				// Only subgrids span the gap, which they truncate, and no
				// item starts in the row after it: the rows after it move
				// up, and in a grid of a definite height the items of the
				// last row reach its end.
				if y >= top-mcEps {
					shift(k, 0, -d)
					if !c.st.Height.Auto && math.Abs(k.marginBox().Bottom()+d-last) <= mcEps && stretched(k, c) && !monolithic(k) {
						k.h += d
						forgetFlexLayouts(k)
					}
				}
				continue
			}
			if y < top-mcEps || y >= rows[i][1]-mcEps {
				continue
			}
			shift(k, 0, -d)
			if stretched(k, c) && !monolithic(k) {
				k.h += d
				forgetFlexLayouts(k)
			}
		}
	}
}

// truncateSubgridGap drops the part of the row gap of subgrid k after a
// column break at y that goes through it, as a subgrid truncates its own
// gaps: its rows and items after the gap move up, and it gets shorter.
// Where an item of it spans the gap, its row grows into it instead, see
// growIntoGaps.
func truncateSubgridGap(k *Box, at float64) bool {
	g := k.gridLast
	if k.kind != kGrid || g == nil || !g.ax[1].subgrid || !g.rowAxis[1] || g.revAxis[1] || k.lineT != nil {
		return false
	}
	rows := gridRows(k)
	i := 1
	for i < len(rows) && !(rows[i-1][1] <= at+mcEps && rows[i][0] > at+mcEps) {
		i++
	}
	if i == len(rows) {
		return false
	}
	y0, y := rows[i-1][1], rows[i][0]
	d := y - at
	for _, c := range k.kids {
		if r := c.marginBox(); !c.outOfFlow() && r.Y < y0-mcEps && r.Bottom() > y+mcEps {
			return false
		}
	}
	for i := range g.ax[1].tracks {
		if t := g.ax[1].tracks[i]; k.y+t.pos >= y-mcEps {
			t.pos -= d
		}
	}
	for _, c := range k.kids {
		if !c.outOfFlow() && c.marginBox().Y >= y-mcEps {
			shift(c, 0, -d)
		}
	}
	k.h -= d
	k.contentH -= d
	return true
}

// expandRow grows the row of items of container c where the columns push
// content in them to the next column.
func (l *layouter) expandRow(root, c *Box, row []*Box, ctx *fragCtx) {
	top, bot := math.Inf(1), math.Inf(-1)
	for _, k := range row {
		top, bot = min(top, k.borderBox().Y), max(bot, k.marginBox().Bottom())
	}
	endC := marginEnd(c)
	// The items that fill the row in the block axis, which grow with it.
	var fill []*Box
	for _, k := range row {
		if math.Abs(k.marginBox().Bottom()-bot) <= mcEps || stretched(k, c) {
			fill = append(fill, k)
		}
	}
	grew := false
	for _, k := range row {
		grew = l.pushIn(root, c, k, top, ctx) || grew
	}
	if !grew {
		return
	}
	end := bot
	for _, k := range row {
		end = max(end, k.marginBox().Bottom())
	}
	if end <= bot+mcEps {
		return
	}
	for _, k := range fill {
		if k.st.Height.Auto && !monolithic(k) {
			k.h += max(0, end-k.marginBox().Bottom())
			forgetFlexLayouts(k)
		}
	}
	openGap(root, bot, end-bot, c, row, endC)
}

// fixedItem tells that item k of c does not grow where the columns push
// its content: it has a definite height, or is stretched to a row that
// does not grow, as one of a container of a definite height, or one that
// its content overflows already.
func fixedItem(k, c *Box) bool {
	if monolithic(k) {
		return false
	}
	if c.kind == kFlex && !flexAxesOf(c.st).row {
		// The height of an item of a column is its main size: it grows
		// with its content, unless its height gives it, or it is not
		// that of its content.
		b := k.st.Basis
		byHeight := b.Auto && b.Kw == css.KwNone && b.Px != -1 && !k.st.Height.Auto
		// In a column of a definite height, one that may shrink below it
		// does not grow either.
		least := k.h
		switch {
		case !k.st.MinHeight.Auto:
			least = k.st.MinHeight.Resolve(c.cssHeight)
		case !k.st.Height.Auto && !k.st.Height.IsPct():
			least = min(k.h, k.st.Height.Px)
		}
		shrinks := !c.st.Height.Auto && k.st.Shrink > 0 && least < k.h-mcEps
		return byHeight || shrinks || marginEnd(k) > k.y+k.h+mcEps
	}
	if !k.st.Height.Auto && k.kind != kRow {
		return true
	}
	// The lines of a multi-line flex container are as high as their
	// items, also in a container of a definite height.
	definite := !c.st.Height.Auto && (c.kind != kFlex || !flexAxesOf(c.st).wrap)
	return stretched(k, c) && (definite || marginEnd(k) > k.y+k.h+mcEps)
}

// pushIn moves the content of item k of c down where the columns that
// ctx tells of push it to the next column, but not at top, the start of
// its row, and tells whether it did.
func (l *layouter) pushIn(root, c, k *Box, top float64, ctx *fragCtx) bool {
	if monolithic(k) {
		return false
	}
	sub := &mcCollect{segs: []mcSeg{{start: top, end: top}}, pendTop: math.Inf(1), m: root.mcol, l: l, owner: root}
	sub.child(c, k)
	if len(sub.segs) > 1 {
		return false
	}
	units := sub.segs[0].units
	slices.SortStableFunc(units, func(x, y mcUnit) int { return cmp.Compare(x.breakY, y.breakY) })
	d := 0.0 // how far the content moved so far
	for _, u := range units {
		if u.kind == uSoft {
			continue
		}
		at, t, e := u.breakY+d, u.top+d, u.bot+d
		if at <= top+mcEps {
			// At the start of the row, which breaks as a whole there.
			continue
		}
		fr := ctx.at(t)
		if at <= fr.top+mcEps || e <= fr.bot+mcEps || e-at > fr.bot-fr.top+mcEps && u.kind == uAvoid {
			continue
		}
		push := fr.bot - at
		if push <= mcEps {
			continue
		}
		if at <= k.borderBox().Y+mcEps {
			// Its content goes on in the next column, not it.
			k.gapTop = true
		}
		h, before, fixed := k.h, marginEnd(k), fixedItem(k, c)
		openGap(k, at, push, nil, nil, 0)
		if fixed {
			k.h = h
		} else if k.h == h {
			// An item that its height does not fix, whatever that is.
			g := max(0, marginEnd(k)-max(k.y+k.h, before))
			k.h += g
			k.contentH += g
		}
		d += push
	}
	return d > 0
}

// expandLanes moves the items of column flex container c down where the
// columns push them, or content in them, to the next column: each line
// of items is a flow of its own. The container grows with the longest.
func (l *layouter) expandLanes(root, c *Box, items []*Box, ctx *fragCtx) {
	var lanes [][]*Box
	for _, k := range items {
		r := k.borderBox()
		i := slices.IndexFunc(lanes, func(lane []*Box) bool {
			q := lane[0].borderBox()
			return q.X < r.Right()-mcEps && r.X < q.Right()-mcEps
		})
		if i < 0 {
			lanes = append(lanes, nil)
			i = len(lanes) - 1
		}
		lanes[i] = append(lanes[i], k)
	}
	top, bot := c.y, math.Inf(-1)
	for _, k := range items {
		bot = max(bot, k.marginBox().Bottom())
	}
	endC := marginEnd(c)
	end := bot
	for _, lane := range lanes {
		d := 0.0  // how far the items moved so far
		up := 0.0 // and up, by truncated gaps
		for i, k := range lane {
			if d > 0 {
				shift(k, 0, d)
			}
			if up < 0 {
				moveFlexItem(c, k, up)
			}
			r := k.borderBox()
			if i > 0 && len(lanes) > 1 {
				// A gap before it that a column break truncates is
				// truncated in its line only.
				pb, y := lane[i-1].marginBox().Bottom(), k.marginBox().Y
				fr := ctx.at(pb)
				at := fr.top
				if at < pb-mcEps {
					at = fr.bot
				}
				if y > pb+mcEps && at < y-mcEps {
					moveFlexItem(c, k, at-y)
					up += at - y
					r = k.borderBox()
				}
			}
			if i > 0 && len(lanes) > 1 && (forcedBreak(k.st.Cols.Before) || forcedBreak(lane[i-1].st.Cols.After)) {
				// A forced break between them breaks their line only,
				// not the others, see mcCollect.parallel.
				if fr := ctx.at(r.Y); r.Y > fr.top+mcEps && lane[i-1].marginBox().Bottom() > fr.top+mcEps {
					shift(k, 0, fr.bot-r.Y)
					d += fr.bot - r.Y
					r = k.borderBox()
				}
				k.laneBreak |= 1
				lane[i-1].laneBreak |= 2
			}
			if i > 0 && len(lanes) > 1 && (avoidBreak(k.st.Cols.Before) || avoidBreak(lane[i-1].st.Cols.After)) {
				// Where a column breaks their line between them, which
				// break-before or break-after avoid, the items that
				// they keep with it go to the next column with it.
				if fr := ctx.at(r.Y); r.Y > top+mcEps && math.Abs(r.Y-fr.top) <= mcEps {
					j := i - 1
					for j > 0 && (avoidBreak(lane[j].st.Cols.Before) || avoidBreak(lane[j-1].st.Cols.After)) {
						j--
					}
					if y := lane[j].borderBox().Y; y > top+mcEps && y < fr.top-mcEps && y > fr.top-(fr.bot-fr.top) {
						for _, a := range lane[j:i] {
							shift(a, 0, fr.top-y)
						}
						shift(k, 0, fr.top-y)
						d += fr.top - y
						r = k.borderBox()
					}
				}
			}
			if !monolithic(k) && !avoidBreak(k.st.Cols.Inside) {
				b := k.marginBox().Bottom()
				l.pushIn(root, c, k, top, ctx)
				d += k.marginBox().Bottom() - b
				continue
			}
			if r.Y <= top+mcEps {
				continue
			}
			fr := ctx.at(r.Y)
			if r.Y <= fr.top+mcEps || r.Bottom() <= fr.bot+mcEps || r.H > fr.bot-fr.top+mcEps {
				continue
			}
			// It goes to the next column, with the items before it that
			// break-before and break-after keep with it.
			j := i
			for j > 0 && (avoidBreak(lane[j].st.Cols.Before) || avoidBreak(lane[j-1].st.Cols.After)) && lane[j-1].borderBox().Y > max(top, fr.top)+mcEps {
				j--
			}
			push := fr.bot - lane[j].borderBox().Y
			if r.Bottom()+push > fr.bot+fr.bot-fr.top+mcEps {
				j, push = i, fr.bot-r.Y
			}
			for _, a := range lane[j : i+1] {
				shift(a, 0, push)
			}
			d += push
		}
		if len(lane) > 0 {
			end = max(end, lane[len(lane)-1].marginBox().Bottom())
		}
	}
	if end > bot+mcEps {
		openGap(root, bot, end-bot, c, items, endC)
	}
}

// moveFlexItem moves item k of flex container c down by dy, and its place
// for the gap decorations of c with it.
func moveFlexItem(c, k *Box, dy float64) {
	shift(k, 0, dy)
	if f := c.flexGaps; f != nil && !f.row {
		if f.mainRev {
			dy = -dy
		}
		for li := range f.lines {
			ln := &f.lines[li]
			if i := slices.Index(ln.boxes, k); i >= 0 && i < len(ln.items) {
				ln.items[i][0] += dy
				ln.items[i][1] += dy
			}
		}
	}
}

// stretched tells that item k of flex or grid container c is stretched
// in the block axis.
func stretched(k, c *Box) bool {
	if !k.st.Height.Auto || k.st.Margin[0].Auto || k.st.Margin[2].Auto {
		return false
	}
	if c.kind == kRow {
		return true // a cell fills its row
	}
	if c.kind == kFlex {
		ax := flexAxesOf(c.st)
		return ax.row && flexAlign(k, c, ax) == "stretch"
	}
	a := stripSafe(k.st.AlignSelf)
	if a == "auto" || a == "" {
		a = stripSafe(c.st.AlignItems)
	}
	return a == "" || a == "normal" || a == "stretch"
}

// openGap moves the content of k from y on down by d, and returns how
// much taller k grows by that: an auto-height box grows to its content,
// one of a definite height lets it overflow. The content that it moves
// further down after a child of it that grows moves by that growth.
// With target, the gap is in that box, after its children in skip,
// whose content ended at end before.
func openGap(k *Box, y, d float64, target *Box, skip []*Box, end float64) float64 {
	// The layouts that flex items keep are not those of k any more.
	forgetFlexLayouts(k)
	before := marginEnd(k)
	if k == target {
		before = end
	}
	in := func(c *Box) bool {
		if target != nil {
			return c == target || isInside(target, c)
		}
		r := c.borderBox()
		return r.Y < y-mcEps && r.Bottom() > y+mcEps && c.mcol == nil
	}
	s, found := 0.0, false
	var inside []*Box
	if k != target {
		for _, c := range k.kids {
			if c.outOfFlow() || containsBox(skip, c) || !in(c) {
				continue
			}
			inside = append(inside, c)
			s, found = max(s, openGap(c, y, d, target, skip, end)), true
		}
	}
	if !found {
		s = d
	}
	if s > mcEps {
		for _, ln := range k.lines {
			if ln.y >= y-mcEps {
				ln.y += s
				ln.baseline += s
				for i := range ln.frags {
					ln.frags[i].y += s
				}
			}
		}
		// What follows the box with the gap in the tree moves with it,
		// also when a negative margin puts it higher.
		after := false
		for _, c := range k.kids {
			if containsBox(inside, c) {
				after = target != nil
				continue
			}
			if containsBox(skip, c) {
				continue
			}
			switch {
			case after && !c.outOfFlow() && !c.isFloat() && c.kind != kInline && c.kind != kText && c.kind != kBr:
				shift(c, 0, s)
			case c.outOfFlow():
				if c.st.Top.Auto && c.st.Bottom.Auto && c.staticY >= y-mcEps {
					shift(c, 0, s)
				}
			case c.kind == kInline:
				gapInline(c, y, s)
			case c.kind == kText || c.kind == kBr:
				if c.y >= y-mcEps {
					moveOwn(c, 0, s)
				}
			default:
				if c.borderBox().Y >= y-mcEps {
					shift(c, 0, s)
				}
			}
		}
		if k.floatList != nil {
			for i := range k.floatList.list {
				if r := &k.floatList.list[i].r; r.Y >= y-mcEps {
					r.Y += s
				}
			}
		}
	}
	if k.mcol != nil {
		// The multi-column container, whose height follows from its
		// columns.
		k.contentH += s
		return s
	}
	if !k.st.Height.Auto && k.kind != kRow && k.kind != kRowGroup || k.st.ContainSize&2 != 0 {
		return 0
	}
	g := max(0, marginEnd(k)-max(k.y+k.h, before))
	k.h += g
	k.contentH += g
	return g
}

// marginEnd returns how far the content in the flow of k reaches: the
// margin boxes of its children and its lines.
func marginEnd(k *Box) float64 {
	e := k.y
	for _, c := range k.kids {
		if !c.outOfFlow() && c.kind != kText && c.kind != kInline && c.kind != kBr {
			e = max(e, c.marginBox().Bottom())
		}
	}
	for _, ln := range k.lines {
		e = max(e, ln.y+ln.h)
	}
	return e
}

// gapInline moves what is in the inline box b from y on down by s.
func gapInline(b *Box, y, s float64) {
	for i := range b.spanRects {
		if r := &b.spanRects[i]; r.Y >= y-mcEps {
			r.Y += s
		}
	}
	for i := range b.atomRects {
		if r := &b.atomRects[i]; r.Y >= y-mcEps {
			r.Y += s
		}
	}
	for _, c := range b.kids {
		switch {
		case c.outOfFlow():
			if c.st.Top.Auto && c.st.Bottom.Auto && c.staticY >= y-mcEps {
				shift(c, 0, s)
			}
		case c.kind == kInline:
			gapInline(c, y, s)
		case c.kind == kText || c.kind == kBr:
			if c.y >= y-mcEps {
				moveOwn(c, 0, s)
			}
		default:
			if c.borderBox().Y >= y-mcEps {
				shift(c, 0, s)
			}
		}
	}
}

// tablePart tells that k is a table, row group or row, which fills the
// column that breaks it at y as a block does, when its rows start above y.
func tablePart(k *Box, y float64) bool {
	if k.kind == kTable {
		return k.borderBox().Y+k.capTop+k.b[0] < y-mcEps
	}
	return k.kind == kRowGroup || k.kind == kRow
}
