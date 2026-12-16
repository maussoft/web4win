package engine

import (
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html/atom"
)

// tableMaxWidth is the largest width of a table, as in browsers.
const tableMaxWidth = 1e6

// intrinsic returns the min-content and max-content widths of the border
// box of b (without its margins).
// cellWidth is the width of a table cell or column for the table layout:
// a width that adds a length to a percentage counts as auto, as in
// browsers.
func cellWidth(w css.Length) css.Length {
	if w.IsPct() && w.Px != 0 {
		return css.Auto
	}
	return w
}

// cellParent reports whether the containing block of b is a table cell.
func cellParent(b *Box) bool {
	for p := b.parent; p != nil; p = p.parent {
		if p.node == nil && p.pseudo == "" || p.kind == kInline || p.fromInline {
			continue
		}
		return p.st.Display == "table-cell"
	}
	return false
}

func (l *layouter) intrinsic(b *Box) (float64, float64) {
	if b.intrDone {
		return b.minW, b.maxW
	}
	if b.fr != nil {
		mn, mx := l.frameIntrinsic(b)
		b.minW, b.maxW, b.intrDone = mn, mx, true
		return mn, mx
	}
	l.depth++
	defer func() { l.depth-- }()
	if l.depth > 300 {
		return 0, 0
	}
	st := b.st
	p, bw, m := b.p, b.b, b.m
	l.resolveEdges(b, 0)
	if b == l.intrAt && l.intrAtW >= 0 && b.cb == nil {
		b.p[0] = max(0, st.Padding[0].Resolve(l.intrAtW))
		b.p[2] = max(0, st.Padding[2].Resolve(l.intrAtW))
	}
	if b.p != p || b.b != bw || b.m != m {
		// The last layout of a flex item, which the next one may take
		// again, has b with the edges it had: in b or around it.
		for a := b; a != nil; a = a.parent {
			a.flexLast = flexKey{}
		}
	}
	bp := b.bpH()
	var mn, mx float64
	switch {
	case b.kind == kReplaced:
		// A percentage height resolves against the nearest box that is
		// not anonymous, when its height is fixed.
		cbH := -1.0
		if st.Height.IsPct() || st.MinHeight.IsPct() || st.MaxHeight.IsPct() {
			cbH = l.heightBase(b)
			if cellParent(b) {
				// The height of a cell is not known before the widths
				// of the columns are: the percentage is cyclic here.
				cbH = -1
			}
		}
		l.replacedSize(b, -1, cbH)
		mn, mx = b.w, b.w
		if b.fillW && st.Width.Auto && st.Height.Auto && st.ContainSize == 0 && b.node != nil && b.node.DataAtom == atom.Svg {
			// An inline SVG with a ratio and no natural width
			// contributes nothing, as in browsers.
			mn, mx = 0, 0
		}
		// Only in its own inline axis: a percentage block size does not
		// compress it.
		own := b.pst == nil || b.parent == nil || wmOf(b.pst).vertical() == b.parent.inner.vertical()
		if own && (st.Width.IsPct() || st.MaxWidth.IsPct()) || b.fillW && st.Width.Auto && st.Height.Auto {
			// Without a natural width, it is as wide as the line, as
			// with a percentage width.
			mn = 0
		}
	case !st.Width.Auto && !st.Width.IsPct() && st.Width.Px >= 0 && st.Display != "table-cell":
		// The width of a table cell is no limit to its content: the
		// columns take it into account.
		w := b.contentWidth(st.Width, 0)
		mn, mx = w, w
	case b.st.ContainSize&1 != 0 && b.kind == kGrid && st.CISW < 0:
		mn, mx = l.gridIntrinsic(b)
	case b.st.ContainSize&1 != 0 && b.kind != kInline && b.kind != kTable:
		// Size containment: the content does not count.
		w, _ := b.containW()
		mn, mx = w, w
		if b.kind == kBlock && st.Cols.multicol() {
			// That of a column, in the columns.
			mn, mx = columnsIntrinsic(st, w, w)
		}
	case b.kind == kTable:
		mn, mx = l.tableIntrinsic(b)
		mn, mx = mn-bp, mx-bp
		if b.fixedLayout() && st.Width.IsPct() {
			// A fixed table with a percentage width takes all the room
			// it can get, as in browsers: its max-content width is
			// that of the largest table.
			mx = max(mx, tableMaxWidth)
		}
	case b.kind == kFlex && (flexAxesOf(st).row || flexAxesOf(st).wrap):
		mn, mx = l.flexIntrinsic(b)
	case b.kind == kGrid:
		mn, mx = l.gridIntrinsic(b)
	case b.kind == kBlock && st.Cols.multicol():
		mn, mx = l.multicolIntrinsic(b)
	case b.inlineFC:
		mn, mx = l.inlineIntrinsic(b)
	default:
		var leftW, rightW float64 // the floats side by side
		for _, k := range b.kids {
			if k.outOfFlow() {
				continue
			}
			kn, kx := l.intrinsic(k)
			// Percentages of margins are of 0 here.
			m := k.st.Margin[1].Resolve(0) + k.st.Margin[3].Resolve(0)
			mn = max(mn, kn+m)
			if k.isFloat() {
				// A float that clears others goes below them.
				switch k.st.Clear {
				case "left":
					leftW = 0
				case "right":
					rightW = 0
				case "both":
					leftW, rightW = 0, 0
				}
				if k.st.Float == "right" {
					rightW += kx + m
				} else {
					leftW += kx + m
				}
				mx = max(mx, leftW+rightW)
				continue
			}
			leftW, rightW = 0, 0
			mx = max(mx, kx+m)
		}
	}
	if b.rubyCol {
		w, trail := l.rubyColumnWidth(b) // a column does not break
		mn, mx = w+trail, w+trail
	}
	if b.blockRatio() > 0 && st.Width.Auto {
		mn, mx = l.ratioIntrinsic(b, mn, mx)
	}
	mn, mx = l.kwIntrinsic(b, mn, mx)
	if k := st.MinWidth; k.CalcSize() && k.Kw == css.KwNone {
		c := b.calcW(k, 0, 0)
		mn, mx = max(mn, c), max(mx, c)
	}
	// max-width with a length; min-width with percentages of 0.
	if !st.MaxWidth.Auto && !st.MaxWidth.IsPct() {
		c := b.contentWidth(st.MaxWidth, 0)
		mn, mx = min(mn, c), min(mx, c)
	}
	if !st.MinWidth.Auto {
		c := b.contentWidth(st.MinWidth, 0)
		mn, mx = max(mn, c), max(mx, c)
	}
	if b.kind == kTable {
		// A table is never narrower than its content, whatever its
		// max-width.
		tn, _ := l.tableIntrinsic(b)
		mn = max(mn, tn-bp)
	}
	mx = max(mx, mn)
	b.minW, b.maxW, b.intrDone = mn+bp, mx+bp, true
	return b.minW, b.maxW
}

// tableGrid finds the rows and the cells of a table and where each cell
// is in the grid of columns.
type tableGrid struct {
	rows    []*Box
	cells   [][]*Box // per row
	cols    [][]int  // column of each cell, per row
	ncols   int
	caption []*Box
	colW    []css.Length // the width of each column from col elements, auto if none

	colBox, colGroup []*Box // the col and colgroup of each column, or nil

	// merged columns have no cell that starts in them and no width of a
	// length above 0: they take no room, not even border spacing.
	merged []bool

	// The rows and columns with visibility: collapse.
	rowGone, colGone []bool
}

// gaps is the total horizontal border spacing of a table: the spacing
// around and between the columns that are not merged.
func (g *tableGrid) gaps(sp float64) float64 {
	n := 0
	for c := range g.ncols {
		if !g.merged[c] {
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sp * float64(n+1)
}

// addColumn adds the columns of a col or colgroup element.
func (g *tableGrid) addColumn(k *Box) { g.addColumnIn(k, nil) }

func (g *tableGrid) addColumnIn(k, group *Box) {
	span := 1
	if k.node != nil {
		if v, err := strconv.Atoi(strings.TrimSpace(attrVal(k.node, "span"))); err == nil && v > 1 {
			span = min(v, 1000)
		}
	}
	if k.st.Display == "table-column-group" {
		has := false
		for _, c := range k.kids {
			if c.st.Display == "table-column" {
				g.addColumnIn(c, k)
				has = true
			}
		}
		if has {
			return
		}
	}
	col := k
	if k.st.Display == "table-column-group" {
		group, col = k, nil
	}
	w := k.st.Width
	if mn := k.st.MinWidth; w.Auto && !mn.Auto && !mn.IsPct() && mn.Px > 0 {
		w = mn
	} else if !w.Auto && !w.IsPct() {
		// min-width and max-width in px limit the width.
		if mx := k.st.MaxWidth; !mx.Auto && !mx.IsPct() && mx.Px < w.Px {
			w.Px = mx.Px
		}
		if mn := k.st.MinWidth; !mn.Auto && !mn.IsPct() && mn.Px > w.Px {
			w.Px = mn.Px
		}
	}
	for range span {
		g.colW = append(g.colW, w)
		g.colBox = append(g.colBox, col)
		g.colGroup = append(g.colGroup, group)
	}
}

func tableStructure(t *Box) *tableGrid {
	g := &tableGrid{}
	var head, body, foot []*Box
	// Only the first header and footer groups repeat at the top and the
	// bottom; later ones are body groups where they are.
	var hasHead, hasFoot bool
	for _, k := range t.kids {
		switch {
		case k.st.Display == "table-caption":
			g.caption = append(g.caption, k)
		case k.kind == kRowGroup:
			switch {
			case k.st.Display == "table-header-group" && !hasHead:
				head, hasHead = slices.Clone(k.kids), true
			case k.st.Display == "table-footer-group" && !hasFoot:
				foot, hasFoot = slices.Clone(k.kids), true
			default:
				body = append(body, k.kids...)
			}
			for _, r := range k.kids {
				r.parent = k
			}
		case k.kind == kRow:
			body = append(body, k)
		case k.st.Display == "table-column" || k.st.Display == "table-column-group":
			g.addColumn(k)
		}
	}
	g.rows = append(append(head, body...), foot...)
	occupied := map[[2]int]bool{}
	for ri, r := range g.rows {
		var cells []*Box
		var cols []int
		c := 0
		for _, cell := range r.kids {
			if cell.outOfFlow() {
				continue
			}
			for occupied[[2]int{ri, c}] {
				c++
			}
			// A cell spans no further than the end of its row group;
			// rowspan="0" of HTML spans to there.
			n := 1
			for ri+n < len(g.rows) && g.rows[ri+n].parent == r.parent {
				n++
			}
			if cell.rowSpan == 0 || cell.rowSpan > n {
				cell.rowSpan = n
			}
			cells = append(cells, cell)
			cols = append(cols, c)
			for dr := range min(cell.rowSpan, len(g.rows)-ri) {
				for dc := range cell.colSpan {
					occupied[[2]int{ri + dr, c + dc}] = true
				}
			}
			c += cell.colSpan
			g.ncols = max(g.ncols, c)
		}
		g.cells = append(g.cells, cells)
		g.cols = append(g.cols, cols)
	}
	for k := range occupied {
		g.ncols = max(g.ncols, k[1]+1)
	}
	g.ncols = max(g.ncols, len(g.colW))
	g.merged = make([]bool, g.ncols)
	for c := range g.merged {
		g.merged[c] = true
		if c < len(g.colW) {
			if w := cellWidth(g.colW[c]); !w.Auto && !w.IsPct() && w.Px > 0 {
				g.merged[c] = false
			}
		}
	}
	for _, cols := range g.cols {
		for _, c := range cols {
			g.merged[c] = false
		}
	}
	// Rows and columns with visibility: collapse count for the widths of
	// the columns and the heights of the rows, and are then taken out.
	g.rowGone = make([]bool, len(g.rows))
	for ri, r := range g.rows {
		g.rowGone[ri] = r.st.Visibility == "collapse"
	}
	g.colGone = make([]bool, g.ncols)
	for c := range min(g.ncols, len(g.colBox)) {
		k := g.colBox[c]
		if k == nil {
			k = g.colGroup[c]
		}
		g.colGone[c] = k != nil && k.st.Visibility == "collapse"
	}
	return g
}

// collapsedW is the width the collapsed columns and their border spacing
// take out of a table with the column widths.
func (g *tableGrid) collapsedW(widths []float64, sp float64) float64 {
	var w float64
	for c := range min(len(widths), len(g.colGone)) {
		if g.colGone[c] {
			w += widths[c]
			if !g.merged[c] {
				w += sp
			}
		}
	}
	return w
}

// visibleSpan returns the first and last of the n tracks from i on that
// are not collapsed, or -1 when all are.
func visibleSpan(gone []bool, i, n int) (first, last int) {
	first, last = -1, -1
	for k := i; k < min(i+n, len(gone)); k++ {
		if !gone[k] {
			if first < 0 {
				first = k
			}
			last = k
		}
	}
	return first, last
}

func (t *Box) spacing() float64 {
	if t.st.BorderCollapse {
		return 0
	}
	return t.st.BorderSpacing
}

// spacingV is the vertical border spacing.
func (t *Box) spacingV() float64 {
	if t.st.BorderCollapse {
		return 0
	}
	return t.st.BorderSpacingV
}

// columnWidths returns the min and max width of every column, and the
// columns with a percentage width.
func (l *layouter) columnWidths(t *Box, g *tableGrid) (mins, maxs, pcts []float64, fixed []bool) {
	mins = make([]float64, g.ncols)
	fixed = make([]bool, g.ncols)
	maxs = make([]float64, g.ncols)
	pcts = make([]float64, g.ncols)
	sp := t.spacing()
	type spanning struct {
		col, span int
		mn, mx    float64
	}
	var spans []spanning
	for c, w := range g.colW {
		switch w = cellWidth(w); {
		case w.Auto:
		case w.IsPct():
			pcts[c] = w.Pct
		default:
			// A column with a length as width is at least that wide.
			mins[c], maxs[c], fixed[c] = w.Px, w.Px, true
		}
	}
	for ri := range g.rows {
		for ci, cell := range g.cells[ri] {
			col := g.cols[ri][ci]
			mn, mx := l.intrinsic(cell)
			if cw := cellWidth(cell.st.Width); cw.IsPct() {
				pcts[col] = max(pcts[col], cw.Pct)
			} else if !cw.Auto {
				w := cell.cellBorderW(cell.st.Width, 0)
				if mw := cell.st.MaxWidth; !mw.Auto && !mw.IsPct() {
					w = min(w, cell.cellBorderW(mw, 0)) // max-width limits the width
				}
				mx = max(mn, w)
				if cell.colSpan == 1 {
					fixed[col] = true
				}
			} else if cell.colSpan == 1 && col < len(g.colW) {
				if w := cellWidth(g.colW[col]); !w.Auto && !w.IsPct() {
					mx = mn // the width of the column's col element holds
				}
			}
			if cell.colSpan == 1 {
				mins[col] = max(mins[col], mn)
				maxs[col] = max(maxs[col], mx)
			} else {
				spans = append(spans, spanning{col, min(cell.colSpan, g.ncols-col), mn, mx})
			}
		}
	}
	for _, s := range spans {
		// The merged columns of a span get none of its width.
		cols := make([]int, 0, s.span)
		for c := s.col; c < s.col+s.span; c++ {
			if !g.merged[c] {
				cols = append(cols, c)
			}
		}
		if len(cols) == 0 {
			continue
		}
		gaps := sp * float64(len(cols)-1)
		// The max-content width goes to the columns without a width when
		// there are any, in proportion to their max-content widths.
		var smin, smax float64
		for _, c := range cols {
			smin += mins[c]
			smax += maxs[c]
		}
		if d := s.mx - gaps - smax; d > 0 {
			growBy(maxs, d, cols, func(c int) bool { return !fixed[c] }, maxs)
		}
		// The min-content width first grows the columns towards their
		// max-content widths, then as the max-content width.
		if d := s.mn - gaps - smin; d > 0 {
			var room float64
			for _, c := range cols {
				room += max(0, maxs[c]-mins[c])
			}
			if room > 0 {
				k := min(d, room) / room
				for _, c := range cols {
					mins[c] += max(0, maxs[c]-mins[c]) * k
				}
				d -= min(d, room)
			}
			if d > 0 {
				growBy(mins, d, cols, func(c int) bool { return !fixed[c] }, maxs)
			}
		}
	}
	for c := range maxs {
		maxs[c] = max(maxs[c], mins[c])
	}
	return mins, maxs, pcts, fixed
}

// growBy adds d to the widths of the columns cols: of those that want it,
// when there are any, and in proportion to their weights, or evenly when
// those are all 0.
func growBy(widths []float64, d float64, cols []int, want func(int) bool, weights []float64) {
	var to []int
	for _, c := range cols {
		if want(c) {
			to = append(to, c)
		}
	}
	if len(to) == 0 {
		to = cols
	}
	var sum float64
	for _, c := range to {
		sum += weights[c]
	}
	for _, c := range to {
		if sum > 0 {
			widths[c] += d * weights[c] / sum
		} else {
			widths[c] += d / float64(len(to))
		}
	}
}

func (l *layouter) tableIntrinsic(t *Box) (float64, float64) {
	g := tableStructure(t)
	l.collapse(t, g)
	mins, maxs, _, _ := l.columnWidths(t, g)
	sp := t.spacing()
	var mn, mx float64
	for c := range mins {
		mn += mins[c]
		mx += maxs[c]
	}
	extra := g.gaps(sp) + t.bpH()
	for _, c := range g.caption {
		// The caption with its margins.
		cn, cx := l.intrinsic(c)
		l.resolveEdges(c, 0)
		m := c.m[1] + c.m[3]
		mn, mx = max(mn, cn+m-extra), max(mx, cx+m-extra)
	}
	return mn + extra, mx + extra
}

// layoutTable decides the width of a table and of its columns. x is the
// left edge of the room it has and avail its width; the table's margins
// are inside that room.
func (l *layouter) layoutTable(t *Box, x, avail, cbW float64) {
	defer dropBaseline(t)
	g := tableStructure(t)
	l.collapse(t, g)
	l.resolveEdges(t, cbW)
	mins, maxs, pcts, fixed := l.columnWidths(t, g)
	sp := t.spacing()
	n := g.ncols
	gaps := g.gaps(sp)
	var sumMin, sumMax float64
	for c := range mins {
		sumMin += mins[c]
		sumMax += maxs[c]
	}
	for _, c := range g.caption {
		cn, _ := l.intrinsic(c)
		sumMin = max(sumMin, cn-gaps-t.bpH())
	}
	room := avail - t.m[1] - t.m[3]
	var w float64 // the border box
	specW, hasW := t.tableWidth(cbW, room)
	if hasW && t.fixedLayout() {
		w, widths := l.fixedColumns(t, g, specW, cbW)
		l.placeTable(t, g, x, room, w, widths)
		return
	}
	switch k := t.st.Width; {
	case hasW:
		w = max(specW, sumMin+gaps+t.bpH())
	case k.Kw == css.KwMinContent && !k.CalcSize():
		w = sumMin + gaps + t.bpH()
	case k.Kw == css.KwMaxContent && !k.CalcSize():
		w = max(sumMax, sumMin) + gaps + t.bpH()
	default:
		w = min(room, sumMax+gaps+t.bpH())
		// Percentage columns want the table wider: as wide as each
		// needs for its content to be its percentage, and as wide as
		// the other columns need for their content to fit in the
		// percentage left over.
		var pctSum, otherMax float64
		for c := range pcts {
			pctSum += pcts[c]
			if pcts[c] == 0 {
				otherMax += maxs[c]
			}
		}
		if pctSum > 0 {
			for c := range pcts {
				if pcts[c] > 0 {
					w = max(w, min(room, maxs[c]*100/pcts[c]))
				}
			}
			if otherMax > 0 {
				if pctSum < 100 {
					w = max(w, min(room, otherMax*100/(100-pctSum)+gaps+t.bpH()))
				} else {
					w = max(w, room)
				}
			}
		}
		w = max(w, sumMin+gaps+t.bpH())
	}
	if !t.st.MaxWidth.Auto {
		w = min(w, max(t.borderBoxW(t.st.MaxWidth, cbW), sumMin+gaps+t.bpH()))
	}
	if !t.st.MinWidth.Auto {
		w = max(w, t.borderBoxW(t.st.MinWidth, cbW))
	}
	inner := w - gaps - t.bpH()
	widths := make([]float64, n)
	// Percentage columns first.
	remaining := inner
	fixedMin, fixedMax := 0.0, 0.0
	for c := range widths {
		if pcts[c] > 0 {
			widths[c] = max(mins[c], pcts[c]*inner/100)
			remaining -= widths[c]
		} else {
			fixedMin += mins[c]
			fixedMax += maxs[c]
		}
	}
	if remaining < fixedMin {
		// The percentage columns give up room, down to their minimums,
		// for the others to have theirs.
		var over float64
		for c := range widths {
			if pcts[c] > 0 {
				over += widths[c] - mins[c]
			}
		}
		if over > 0 {
			k := min(1, (fixedMin-remaining)/over)
			for c := range widths {
				if pcts[c] > 0 {
					d := (widths[c] - mins[c]) * k
					widths[c] -= d
					remaining += d
				}
			}
		}
	}
	switch {
	case remaining >= fixedMax:
		// The room left goes to the columns without a width, in
		// proportion to their widest content; when every column has a
		// width, to all of them.
		extra := remaining - fixedMax
		grow := func(c int) bool { return pcts[c] == 0 && !fixed[c] }
		any := false
		for c := range widths {
			any = any || grow(c)
		}
		if !any {
			grow = func(c int) bool { return pcts[c] == 0 }
		}
		var cnt int
		var growMax float64
		for c := range widths {
			if grow(c) {
				cnt++
				growMax += maxs[c]
			}
		}
		for c := range widths {
			if pcts[c] > 0 {
				continue
			}
			widths[c] = maxs[c]
			if !grow(c) {
				continue
			}
			if growMax > 0 {
				widths[c] += extra * maxs[c] / growMax
			} else if cnt > 0 {
				widths[c] += extra / float64(cnt)
			}
		}
	case remaining > fixedMin:
		// The columns with a width grow to it first, then the others
		// towards their max-content widths.
		var specRoom float64
		for c := range widths {
			if pcts[c] == 0 && fixed[c] {
				specRoom += maxs[c] - mins[c]
			}
		}
		free := remaining - fixedMin
		fSpec, fAuto := 1.0, 0.0
		if free < specRoom {
			fSpec = free / specRoom
		} else if autoRoom := fixedMax - fixedMin - specRoom; autoRoom > 0 {
			fAuto = (free - specRoom) / autoRoom
		}
		for c := range widths {
			switch {
			case pcts[c] > 0:
			case fixed[c]:
				widths[c] = mins[c] + (maxs[c]-mins[c])*fSpec
			default:
				widths[c] = mins[c] + (maxs[c]-mins[c])*fAuto
			}
		}
	default:
		for c := range widths {
			if pcts[c] == 0 {
				widths[c] = mins[c]
			}
		}
	}
	l.placeTable(t, g, x, room, w, widths)
}

// tableWidth returns the width of the border box of a table from its
// width property, where room is the width it has, if it has one.
func (t *Box) tableWidth(cbW, room float64) (float64, bool) {
	switch {
	case !t.st.Width.Auto:
		return t.borderBoxW(t.st.Width, cbW), true
	case t.st.Width.Kw == css.KwStretch:
		return max(0, room), true
	}
	return 0, false
}

// borderBoxW resolves a width, min-width or max-width of a table to the
// width of its border box.
func (t *Box) borderBoxW(l css.Length, cbW float64) float64 {
	w := l.Resolve(cbW)
	if l.Kw == css.KwStretch {
		// stretch(): the size of the margin box.
		return max(0, w-t.m[1]-t.m[3])
	}
	if t.st.BoxSizing != "border-box" {
		w += t.bpH()
	}
	return w
}

// cellBorderW resolves a width or max-width of a table cell to the width
// of its border box. Margins do not apply to cells, so stretch() gives the
// border box.
func (cell *Box) cellBorderW(l css.Length, cbW float64) float64 {
	w := l.Resolve(cbW)
	if cell.st.BoxSizing != "border-box" && l.Kw != css.KwStretch {
		w += cell.bpH()
	}
	return w
}

// fixedLayout reports whether a table has the fixed table layout, which
// needs a width other than auto.
func (t *Box) fixedLayout() bool {
	return t.st.TableLayout == "fixed" && (!t.st.Width.Auto || t.st.Width.Kw == css.KwStretch)
}

// fixedColumns gives the columns of a table with table-layout: fixed and
// the border box width w their widths from the col elements and the cells
// of the first row; the other columns share the room left. It returns the
// width of the table's border box, which grows when the columns need more.
func (l *layouter) fixedColumns(t *Box, g *tableGrid, w, cbW float64) (float64, []float64) {
	n := g.ncols
	gaps := g.gaps(t.spacing())
	if !t.st.MaxWidth.Auto {
		w = min(w, t.borderBoxW(t.st.MaxWidth, cbW))
	}
	if !t.st.MinWidth.Auto {
		w = max(w, t.borderBoxW(t.st.MinWidth, cbW))
	}
	inner := max(0, w-gaps-t.bpH())
	widths := make([]float64, n)
	set := make([]bool, n)
	for c, cw := range g.colW {
		if cw = cellWidth(cw); !cw.Auto {
			widths[c], set[c] = max(0, cw.Resolve(inner)), true
		}
	}
	if len(g.rows) > 0 {
		for ci, cell := range g.cells[0] {
			col := g.cols[0][ci]
			if cellWidth(cell.st.Width).Auto || col >= n || set[col] {
				continue
			}
			l.resolveEdges(cell, inner)
			cw := cell.cellBorderW(cell.st.Width, inner)
			span := min(cell.colSpan, n-col)
			for c := col; c < col+span; c++ {
				if !set[c] {
					widths[c], set[c] = max(0, cw/float64(span)), true
				}
			}
		}
	}
	var sum float64
	unset := 0
	for c := range widths {
		sum += widths[c]
		if !set[c] {
			unset++
		}
	}
	switch {
	case unset > 0:
		each := max(0, inner-sum) / float64(unset)
		for c := range widths {
			if !set[c] {
				widths[c] = each
			}
		}
		sum += each * float64(unset)
	case sum < inner && n > 0:
		for c := range widths {
			if sum > 0 {
				widths[c] += (inner - sum) * widths[c] / sum
			} else {
				widths[c] = inner / float64(n)
			}
		}
		sum = inner
	}
	return max(w, sum+gaps+t.bpH()), widths
}

// placeTable sets the width and position of a table with the border box
// width w and the column widths.
func (l *layouter) placeTable(t *Box, g *tableGrid, x, room, w float64, widths []float64) {
	// Collapsed columns take their room out of the table.
	w -= g.collapsedW(widths, t.spacing())
	t.w = max(0, w-t.bpH())
	// Center with auto margins.
	free := room - w
	switch {
	case t.st.Margin[1].Auto && t.st.Margin[3].Auto && free > 0:
		t.m[1], t.m[3] = free/2, free/2
	case t.st.Margin[3].Auto && free > 0:
		t.m[3] = free
	case t.st.Margin[1].Auto || free <= 0 || t.isFloat():
	case blockJustify(t) != "":
		alignFree(t, blockJustify(t), free)
	case containerAlign(t) != "":
		// Over-constrained in a block with an align attribute of HTML
		// or <center>, as for other blocks.
		switch containerAlign(t) {
		case "left":
			t.m[1] += free
		case "right":
			t.m[3] += free
		default:
			t.m[3], t.m[1] = t.m[3]+free/2, t.m[1]+free/2
		}
	}
	t.x = x + t.m[3] + t.b[3] + t.p[3]
	t.colWidths = widths
	t.grid = g
}

// tableRows lays out the captions, rows and cells of a table whose width
// and position are set, and sets its height.
func (l *layouter) tableRows(t *Box) {
	defer dropBaseline(t)
	g := t.grid
	if g == nil {
		return
	}
	// Absolutely positioned children of the table, its row groups and
	// rows: their static position is the top left of the table.
	var queue func(b *Box)
	queue = func(b *Box) {
		for _, k := range b.kids {
			switch {
			case k.outOfFlow():
				k.parent = b
				k.staticX, k.staticY = t.x, t.y
				k.staticRect = staticNone
				l.abs = append(l.abs, k)
			case k.kind == kRowGroup || k.kind == kRow:
				queue(k)
			}
		}
	}
	queue(t)
	widths := t.colWidths
	sp := t.spacing()
	y := t.y
	// Captions are outside the table box, above or below it, as wide as
	// its border box.
	capX, capW := t.x-t.p[3]-t.b[3], t.w+t.bpH()
	captions := func(bottom bool, y float64) float64 {
		for _, c := range g.caption {
			if c.st.CaptionBottom != bottom {
				continue
			}
			c.parent = t
			mc := margins{}
			l.layoutBlockLevel(c, capX, y, capW, -1, &mc, nil)
			y = c.marginBox().Bottom()
		}
		return y
	}
	top := t.y - t.p[0] - t.b[0]
	t.capTop = captions(false, top) - top
	y += t.capTop
	// The left and right edges of the columns; merged columns have no
	// spacing before them. The cells are laid out in the columns as if
	// none were collapsed, then moved to the visible ones, vX and vEnd,
	// where collapsed columns take no room.
	colX, colEnd := make([]float64, len(widths)), make([]float64, len(widths))
	vX, vEnd := make([]float64, len(widths)), make([]float64, len(widths))
	pos, vpos := t.x, t.x
	for c, w := range widths {
		gone := c < len(g.colGone) && g.colGone[c]
		if !g.merged[c] {
			pos += sp
			if !gone {
				vpos += sp
			}
		}
		colX[c], vX[c] = pos, vpos
		pos += w
		if !gone {
			vpos += w
		}
		colEnd[c], vEnd[c] = pos, vpos
	}
	// For painting: from the left of the content box, which may move.
	t.colX, t.colEnd = make([]float64, len(vX)), make([]float64, len(vX))
	for c := range vX {
		t.colX[c], t.colEnd[c] = vX[c]-t.x, vEnd[c]-t.x
	}
	cellW := func(col, span int) float64 {
		end := min(col+span, len(widths))
		return colEnd[end-1] - colX[col]
	}
	spV := t.spacingV()
	y += spV
	fixedLayout := t.fixedLayout()
	heights := make([]float64, len(g.rows))
	fixed := make([]bool, len(g.rows)) // the row or a cell in it has a height
	type placedCell struct {
		cell *Box
		row  int
		col  int
	}
	var placed []placedCell
	rowTop := make([]float64, len(g.rows))
	rowBases := make([]float64, len(g.rows))
	// A table with a height, even one that is not known, restricts the
	// height of its cells, as browsers call it: see measuredCellPct.
	restricted := !t.st.Height.Auto
	saveMeasure := l.measureCell
	defer func() { l.measureCell = saveMeasure }()
	for ri, r := range g.rows {
		if r.parent == nil || r.parent.kind != kRowGroup {
			r.parent = t
		}
		rowTop[ri] = y
		rh := 0.0
		if !r.st.Height.Auto && !r.st.Height.IsPct() {
			rh = r.st.Height.Px
			fixed[ri] = true
		}
		for ci, cell := range g.cells[ri] {
			cell.parent = r
			col := g.cols[ri][ci]
			// Percentages are of the width of the table inside its outer
			// border spacing.
			l.resolveEdges(cell, max(0, t.w-2*sp))
			bw := cellW(col, cell.colSpan)
			if over := cell.bpH() - bw; fixedLayout && over > 0 && cell.p[1]+cell.p[3] > 0 {
				// A column narrower than the padding (in fixed layout):
				// the cell stays in its column.
				f := max(0, 1-over/(cell.p[1]+cell.p[3]))
				cell.p[1], cell.p[3] = cell.p[1]*f, cell.p[3]*f
			}
			cell.w = max(0, bw-cell.bpH())
			cell.x = colX[col] + cell.b[3] + cell.p[3]
			cell.y = y + cell.b[0] + cell.p[0]
			cell.floatList = &floats{}
			mc := margins{}
			cssH := -1.0
			if cell.fr == nil && !cell.st.Height.Auto && !cell.st.Height.IsPct() {
				// Percentages inside resolve against the height of the
				// cell; the content may still make it taller.
				cssH = cell.st.Height.Px
				if cell.st.BoxSizing == "border-box" {
					cssH = max(0, cssH-cell.bpV())
				}
			}
			l.measureCell = nil
			if cell.fr != nil {
				x := cell.borderBox().X
				l.frameCell(cell, bw, -1, max(0, t.w-2*sp))
				bb := cell.borderBox()
				shift(cell, x-bb.X, y-bb.Y)
				cell.w = max(0, bw-cell.bpH())
			} else {
				if restricted && cssH < 0 {
					l.measureCell = cell
				}
				l.layoutChildren(cell, cssH, &mc, cell.floatList, false)
			}
			l.measureCell = nil
			if cssH >= 0 {
				cell.h = cell.contentH
			}
			ch := cell.h + cell.bpV()
			if !cell.st.Height.Auto && !cell.st.Height.IsPct() {
				hh := cell.st.Height.Px
				if cell.st.BoxSizing != "border-box" {
					hh += cell.bpV()
				}
				ch = max(ch, hh)
			}
			if cell.rowSpan == 1 {
				rh = max(rh, ch)
				fixed[ri] = fixed[ri] || !cell.st.Height.Auto && !cell.st.Height.IsPct()
			}
			placed = append(placed, placedCell{cell, ri, col})
		}
		// Cells aligned on the baseline: their first lines line up, which
		// may make the row taller.
		rowBase := -1.0
		for _, cell := range g.cells[ri] {
			if isBaselineCell(cell) {
				rowBase = max(rowBase, cellBaseline(cell))
			}
		}
		rowBases[ri] = rowBase
		if rowBase >= 0 {
			for _, cell := range g.cells[ri] {
				if !isBaselineCell(cell) {
					continue
				}
				if dy := rowBase - cellBaseline(cell); dy > 0 {
					shiftContent(cell, dy)
					cell.h += dy
				}
				if cell.rowSpan == 1 {
					rh = max(rh, cell.h+cell.bpV())
				}
			}
		}
		heights[ri] = rh
		y += rh + spV
	}
	// Cells that span rows make the last of their rows taller if needed.
	for _, pc := range placed {
		if pc.cell.rowSpan <= 1 {
			continue
		}
		last := min(pc.row+pc.cell.rowSpan, len(g.rows)) - 1
		span := 0.0
		for r := pc.row; r <= last; r++ {
			span += heights[r]
		}
		span += spV * float64(last-pc.row)
		if need := pc.cell.h + pc.cell.bpV() - span; need > 0 {
			heights[last] += need
		}
	}
	// Collapsed rows take no room, nor border spacing.
	for ri := range heights {
		if g.rowGone[ri] {
			heights[ri] = 0
		}
	}
	// Explicit table height.
	// min-height and max-height apply to it, but the rows are never
	// shorter than their content.
	// A percentage is of the height of the block the table is in.
	cbH := -1.0
	if p := t.parent; p != nil && p.kind == kBlock && !t.outOfFlow() {
		cbH = p.cssHeight
	}
	hh := t.definiteHeight(cbH)
	if r := t.st.AspectRatio; hh < 0 && r > 0 && t.st.Height.Auto {
		// aspect-ratio gives it the height that goes with its width, as
		// a minimum, as the rows are never shorter than their content.
		if t.ratioOnContent() {
			hh = t.w / r
		} else {
			hh = max(0, (t.w+t.bpH())/r-t.bpV())
		}
	}
	definite := hh >= 0
	if hh >= 0 || !t.st.MinHeight.Auto {
		hh = t.clampH(max(hh, 0), cbH)
	}
	if visible := slices.Index(g.rowGone, false) >= 0; hh >= 0 && visible {
		// The extra height goes to the rows of an auto height, or when
		// there are none, to all rows.
		total := spV
		n, auto := 0, 0
		for ri, h := range heights {
			if !g.rowGone[ri] {
				total += h + spV
				n++
				if !fixed[ri] {
					auto++
				}
			}
		}
		if extra := hh - total; extra > 0 {
			// In proportion to their heights, when not all are empty.
			sum := 0.0
			for i, h := range heights {
				if !g.rowGone[i] && (auto == 0 || !fixed[i]) {
					sum += h
				}
			}
			for i := range heights {
				switch {
				case g.rowGone[i]:
				case auto > 0 && fixed[i]:
				case sum > 0:
					heights[i] += extra * heights[i] / sum
				case auto == 0:
					heights[i] += extra / float64(n)
				default:
					heights[i] += extra / float64(auto)
				}
			}
		}
	}
	// Positions of the rows.
	if len(rowTop) > 0 {
		y = rowTop[0]
	}
	for ri := range g.rows {
		rowTop[ri] = y
		if !g.rowGone[ri] {
			y += heights[ri] + spV
		}
	}
	for ri, r := range g.rows {
		r.x, r.y, r.w, r.h = t.x+sp, rowTop[ri], t.w-2*sp, heights[ri]
	}
	// Row groups span their rows.
	for _, k := range t.kids {
		if k.kind != kRowGroup || len(k.kids) == 0 {
			continue
		}
		// Collapsed rows are not laid out.
		var first, last *Box
		for _, r := range k.kids {
			if r.kind == kRow && r.st.Visibility != "collapse" {
				if first == nil {
					first = r
				}
				last = r
			}
		}
		if first == nil {
			continue
		}
		k.x, k.y, k.w = t.x+sp, first.y, t.w-2*sp
		k.h = last.y + last.h - first.y
	}
	// Columns and column groups span their columns, over all the rows.
	if len(g.rows) > 0 {
		top := rowTop[0]
		bottom := rowTop[len(g.rows)-1] + heights[len(g.rows)-1]
		seen := map[*Box]bool{}
		for c := range min(len(widths), len(g.colBox)) {
			for _, k := range []*Box{g.colBox[c], g.colGroup[c]} {
				if k == nil {
					continue
				}
				if !seen[k] {
					seen[k] = true
					k.x, k.y, k.w, k.h = vX[c], top, 0, bottom-top
				}
				k.w = vEnd[c] - k.x
			}
		}
	}
	rtl := t.st.Direction == "rtl"
	mirror := func(k *Box) {
		// In a right-to-left table the first column is on the right.
		bb := k.borderBox()
		shift(k, 2*t.x+t.w-2*bb.X-bb.W, 0)
	}
	if rtl {
		done := map[*Box]bool{}
		for _, k := range append(append([]*Box{}, g.colBox...), g.colGroup...) {
			if k != nil && !done[k] {
				done[k] = true
				mirror(k)
			}
		}
	}
	// Cells: move them to their rows, stretch them and align their content.
	for _, pc := range placed {
		cell := pc.cell
		// A cell in collapsed rows or columns only is not drawn; one that
		// spans some of them is cut to the others, and its content
		// clipped.
		fr, lr := visibleSpan(g.rowGone, pc.row, cell.rowSpan)
		fc, lc := visibleSpan(g.colGone, pc.col, cell.colSpan)
		cell.trackGone = fr != pc.row || fc < 0
		if cell.trackGone {
			cell.w, cell.h = 0, 0
			continue
		}
		last := min(pc.row+cell.rowSpan, len(g.rows)) - 1
		cut := slices.Contains(g.rowGone[pc.row:last+1], true) ||
			slices.Contains(g.colGone[pc.col:min(pc.col+cell.colSpan, len(g.colGone))], true)
		cell.trackClip = cut
		// The content stays where it was against the first visible
		// column, but for the border spacing of collapsed columns.
		lead := 0.0
		for c := pc.col; c < fc; c++ {
			lead += widths[c]
		}
		shift(cell, vX[fc]-lead-colX[pc.col], 0)
		if cut {
			cell.x = vX[fc] + cell.b[3] + cell.p[3]
			cell.w = max(0, vEnd[lc]-vX[fc]-cell.bpH())
		}
		if rtl {
			mirror(cell)
		}
		top := rowTop[pc.row]
		full := rowTop[lr] + heights[lr] - top
		oldTop := cell.y - cell.b[0] - cell.p[0]
		shift(cell, 0, top-oldTop)
		if cell.fr != nil {
			// Its content is laid out again in the height of its rows.
			bb := cell.borderBox()
			l.frameCell(cell, bb.W, full, max(0, t.w-2*sp))
			shift(cell, bb.X-cell.borderBox().X, top-cell.borderBox().Y)
			continue
		}
		if definite && pctHeightInside(cell) {
			// In a table of a known height, percentage heights in the
			// cells are of the heights of their rows, as in browsers:
			// now that those are known, the content is laid out again.
			// Elsewhere they are of the height of the cell when it has
			// one, else they do not apply.
			mc := margins{}
			cell.floatList = &floats{}
			l.layoutChildren(cell, max(0, full-cell.bpV()), &mc, cell.floatList, false)
			cell.h = cell.contentH
			if base := rowBases[pc.row]; base >= 0 && isBaselineCell(cell) {
				if dy := base - cellBaseline(cell); dy > 0 {
					shiftContent(cell, dy)
					cell.h += dy
				}
			}
		}
		content := cell.h
		cell.h = max(content, full-cell.bpV())
		if cut {
			cell.h = max(0, full-cell.bpV())
		}
		free := cell.h - content
		var dy float64
		switch {
		case cell.st.AlignContent != "normal" && cell.st.AlignContent != "":
			// align-content in place of vertical-align (CSS Box
			// Alignment 3, 5.1), also when the content overflows.
			dy = contentShift(cell.st.AlignContent, free)
		case free <= 0:
		case cell.st.VAlign == "middle":
			dy = free / 2
		case cell.st.VAlign == "bottom":
			dy = free
		}
		if dy != 0 {
			shiftContent(cell, dy)
		}
	}
	end := y
	if len(g.rows) == 0 {
		end = t.y + t.capTop
	}
	if hh >= 0 {
		end = max(end, t.y+t.capTop+hh)
	}
	below := end + t.p[2] + t.b[2]
	t.capBottom = captions(true, below) - below
	t.h = max(0, end-t.y+t.capBottom)
	// The baseline of a row: that of its cells aligned on it (CSS 2.1
	// 17.5.3, CSS Tables 3), else with aligned false the one synthesized
	// from the content box of the lowest of its cells (CSS Box Alignment
	// 3, 9.1): its bottom, or its middle for the central baseline.
	rowBaseline := func(ri int) (base float64, aligned, ok bool) {
		if rb := rowBases[ri]; rb >= 0 {
			for _, c := range g.cells[ri] {
				if c != nil && isBaselineCell(c) {
					if !c.hasBase {
						return c.y + c.h, true, true // contains its layout
					}
					return c.baseline, true, true
				}
			}
		}
		var low *Box
		for _, c := range g.cells[ri] {
			if c != nil && (low == nil || c.y+c.h > low.y+low.h) {
				low = c
			}
		}
		if low == nil {
			return 0, false, false
		}
		return low.y + t.synthBaseline(low.h), false, true
	}
	if len(g.rows) > 0 && len(g.cells[0]) > 0 {
		// The first baseline is that of the first row, the last one
		// that of the last row with cells.
		var aligned bool
		t.baseline, aligned, t.hasBase = rowBaseline(0)
		t.synthBase = !aligned
		t.lastBase = t.baseline
		for ri := len(g.rows) - 1; ri > 0; ri-- {
			if base, _, ok := rowBaseline(ri); ok {
				t.lastBase = base
				break
			}
		}
	}
	relTableParts(t, t)
}

// pctHeightInside reports whether a box in the content of a cell has a
// height, min-height or max-height that is a percentage of the cell.
func pctHeightInside(b *Box) bool {
	for _, k := range b.kids {
		if k.kind == kText || k.outOfFlow() {
			continue
		}
		st := k.st
		if st.Height.IsPct() || st.MinHeight.IsPct() || st.MaxHeight.IsPct() {
			return true
		}
		// Percentages skip anonymous blocks, and inline boxes do not
		// take them.
		if k.kind == kInline || k.kind == kBlock && k.node == nil && k.pseudo == "" {
			if pctHeightInside(k) {
				return true
			}
		}
	}
	return false
}

// isBaselineCell reports whether a cell is aligned on the baseline of its
// row: one with a line in it, or one that contains its layout, which has
// its baseline at the bottom of its content box.
func isBaselineCell(cell *Box) bool {
	if !cell.hasBase && !cell.st.Cols.containLayout {
		return false // no line: it stays at the top, as in browsers
	}
	switch cell.st.VAlign {
	case "", "baseline":
		return true
	}
	return false
}

// cellBaseline is the distance from the top of a cell's border box to the
// baseline of its first line, or to the bottom of its content box when it
// has none.
func cellBaseline(cell *Box) float64 {
	top := cell.y - cell.p[0] - cell.b[0]
	if cell.hasBase {
		return cell.baseline - top
	}
	return cell.y + cell.h - top
}

// shiftContent moves the content of a block container down by dy.
func shiftContent(b *Box, dy float64) {
	for _, k := range b.kids {
		shift(k, 0, dy)
	}
	for _, ln := range b.lines {
		ln.y += dy
		ln.baseline += dy
		for i := range ln.frags {
			ln.frags[i].y += dy
		}
	}
	b.baseline += dy
	b.lastBase += dy
}
