package engine

import (
	"math"
)

// intrinsic returns the min-content and max-content widths of the border
// box of b (without its margins).
func (l *layouter) intrinsic(b *Box) (float64, float64) {
	if b.intrDone {
		return b.minW, b.maxW
	}
	l.depth++
	defer func() { l.depth-- }()
	if l.depth > 300 {
		return 0, 0
	}
	st := b.st
	l.resolveEdges(b, 0)
	bp := b.bpH()
	var mn, mx float64
	switch {
	case b.kind == kReplaced:
		l.replacedSize(b, -1, -1)
		mn, mx = b.w, b.w
		if st.Width.IsPct() || st.MaxWidth.IsPct() {
			mn = 0
		}
	case !st.Width.Auto && !st.Width.IsPct() && st.Width.Px >= 0:
		w := b.contentWidth(st.Width, 0)
		mn, mx = w, w
	case b.kind == kTable:
		mn, mx = l.tableIntrinsic(b)
		mn, mx = mn-bp, mx-bp
	case b.kind == kFlex && (st.FlexDir == "row" || st.FlexDir == "row-reverse"):
		gap := st.ColGap.Px
		n := 0
		for _, k := range b.kids {
			if k.outOfFlow() {
				continue
			}
			kn, kx := l.intrinsic(k)
			m := k.m[1] + k.m[3]
			if st.FlexWrap == "nowrap" || st.FlexWrap == "" {
				mn += kn + m
			} else {
				mn = max(mn, kn+m)
			}
			mx += kx + m
			n++
		}
		if n > 1 {
			mx += gap * float64(n-1)
			if st.FlexWrap == "nowrap" {
				mn += gap * float64(n-1)
			}
		}
	case b.kind == kGrid:
		cols := len(l.gridTracks(b, 1e6))
		gap := st.ColGap.Px
		var sum float64
		for _, k := range b.kids {
			if k.outOfFlow() {
				continue
			}
			kn, kx := l.intrinsic(k)
			m := k.m[1] + k.m[3]
			mn = max(mn, kn+m)
			mx = max(mx, kx+m)
			sum += kx + m
		}
		if cols > 1 {
			mx = min(sum, mx*float64(cols)) + gap*float64(cols-1)
		}
	case b.inlineFC:
		mn, mx = l.inlineIntrinsic(b)
	default:
		var floatsW float64
		for _, k := range b.kids {
			if k.outOfFlow() {
				continue
			}
			kn, kx := l.intrinsic(k)
			m := 0.0
			if !k.st.Margin[1].Auto && !k.st.Margin[1].IsPct() {
				m += k.st.Margin[1].Px
			}
			if !k.st.Margin[3].Auto && !k.st.Margin[3].IsPct() {
				m += k.st.Margin[3].Px
			}
			mn = max(mn, kn+m)
			if k.isFloat() {
				floatsW += kx + m
				mx = max(mx, floatsW)
				continue
			}
			floatsW = 0
			mx = max(mx, kx+m)
		}
	}
	// min-width and max-width with lengths.
	if !st.MaxWidth.Auto && !st.MaxWidth.IsPct() {
		c := b.contentWidth(st.MaxWidth, 0)
		mn, mx = min(mn, c), min(mx, c)
	}
	if !st.MinWidth.Auto && !st.MinWidth.IsPct() {
		c := b.contentWidth(st.MinWidth, 0)
		mn, mx = max(mn, c), max(mx, c)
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
}

func tableStructure(t *Box) *tableGrid {
	g := &tableGrid{}
	var head, body, foot []*Box
	for _, k := range t.kids {
		switch {
		case k.st.Display == "table-caption":
			g.caption = append(g.caption, k)
		case k.kind == kRowGroup:
			switch k.st.Display {
			case "table-header-group":
				head = append(head, k.kids...)
			case "table-footer-group":
				foot = append(foot, k.kids...)
			default:
				body = append(body, k.kids...)
			}
			for _, r := range k.kids {
				r.parent = k
			}
		case k.kind == kRow:
			body = append(body, k)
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
	return g
}

func (t *Box) spacing() float64 {
	if t.st.BorderCollapse {
		return 0
	}
	return t.st.BorderSpacing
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
	for ri := range g.rows {
		for ci, cell := range g.cells[ri] {
			col := g.cols[ri][ci]
			mn, mx := l.intrinsic(cell)
			if cell.st.Width.IsPct() {
				pcts[col] = max(pcts[col], cell.st.Width.Pct)
			} else if !cell.st.Width.Auto {
				w := cell.st.Width.Px
				if cell.st.BoxSizing != "border-box" {
					w += cell.bpH()
				}
				mx = max(mn, w)
				if cell.colSpan == 1 {
					fixed[col] = true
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
		var smin, smax float64
		for c := s.col; c < s.col+s.span; c++ {
			smin += mins[c]
			smax += maxs[c]
		}
		gaps := sp * float64(s.span-1)
		if d := s.mn - gaps - smin; d > 0 {
			for c := s.col; c < s.col+s.span; c++ {
				mins[c] += d / float64(s.span)
			}
		}
		if d := s.mx - gaps - smax; d > 0 {
			for c := s.col; c < s.col+s.span; c++ {
				if smax > 0 {
					maxs[c] += d * maxs[c] / smax
				} else {
					maxs[c] += d / float64(s.span)
				}
			}
		}
	}
	for c := range maxs {
		maxs[c] = max(maxs[c], mins[c])
	}
	return mins, maxs, pcts, fixed
}

func (l *layouter) tableIntrinsic(t *Box) (float64, float64) {
	g := tableStructure(t)
	mins, maxs, _, _ := l.columnWidths(t, g)
	sp := t.spacing()
	var mn, mx float64
	for c := range mins {
		mn += mins[c]
		mx += maxs[c]
	}
	extra := sp*float64(g.ncols+1) + t.bpH()
	if g.ncols == 0 {
		extra = t.bpH()
	}
	for _, c := range g.caption {
		cn, cx := l.intrinsic(c)
		mn, mx = max(mn, cn-extra), max(mx, cx-extra)
	}
	return mn + extra, mx + extra
}

// layoutTable decides the width of a table and of its columns. x is the
// left edge of the room it has and avail its width; the table's margins
// are inside that room.
func (l *layouter) layoutTable(t *Box, x, avail, cbW float64) {
	l.resolveEdges(t, cbW)
	g := tableStructure(t)
	mins, maxs, pcts, fixed := l.columnWidths(t, g)
	sp := t.spacing()
	n := g.ncols
	gaps := sp * float64(n+1)
	if n == 0 {
		gaps = 0
	}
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
	if !t.st.Width.Auto {
		w = t.st.Width.Resolve(cbW)
		if t.st.BoxSizing != "border-box" {
			w += t.bpH()
		}
		w = max(w, sumMin+gaps+t.bpH())
	} else {
		w = min(room, sumMax+gaps+t.bpH())
		// Percentage columns want the table wider.
		var pctSum float64
		for c := range pcts {
			pctSum += pcts[c]
		}
		if pctSum > 0 {
			for c := range pcts {
				if pcts[c] > 0 {
					w = max(w, min(room, maxs[c]*100/pcts[c]))
				}
			}
		}
		w = max(w, sumMin+gaps+t.bpH())
	}
	if !t.st.MaxWidth.Auto {
		w = min(w, max(t.st.MaxWidth.Resolve(cbW), sumMin+gaps+t.bpH()))
	}
	if !t.st.MinWidth.Auto {
		w = max(w, t.st.MinWidth.Resolve(cbW))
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
		f := (remaining - fixedMin) / (fixedMax - fixedMin)
		for c := range widths {
			if pcts[c] == 0 {
				widths[c] = mins[c] + (maxs[c]-mins[c])*f
			}
		}
	default:
		for c := range widths {
			if pcts[c] == 0 {
				widths[c] = mins[c]
			}
		}
	}
	t.w = max(0, w-t.bpH())
	// Center with auto margins.
	free := room - w
	switch {
	case t.st.Margin[1].Auto && t.st.Margin[3].Auto && free > 0:
		t.m[1], t.m[3] = free/2, free/2
	case t.st.Margin[3].Auto && free > 0:
		t.m[3] = free
	}
	t.x = x + t.m[3] + t.b[3] + t.p[3]
	t.colWidths = widths
	t.grid = g
}

// tableRows lays out the captions, rows and cells of a table whose width
// and position are set, and sets its height.
func (l *layouter) tableRows(t *Box) {
	g := t.grid
	if g == nil {
		return
	}
	widths := t.colWidths
	sp := t.spacing()
	y := t.y
	// Captions go above; the table box starts below them. Simplified: a
	// caption is laid out as a block at the top of the content.
	for _, c := range g.caption {
		c.parent = t
		mc := margins{}
		l.layoutBlockLevel(c, t.x, y, t.w, -1, &mc, nil)
		y = c.marginBox().Bottom()
	}
	colX := make([]float64, len(widths)+1)
	colX[0] = t.x + sp
	for c, w := range widths {
		colX[c+1] = colX[c] + w + sp
	}
	cellW := func(col, span int) float64 {
		end := min(col+span, len(widths))
		return colX[end] - colX[col] - sp
	}
	y += sp
	heights := make([]float64, len(g.rows))
	type placedCell struct {
		cell *Box
		row  int
		col  int
	}
	var placed []placedCell
	rowTop := make([]float64, len(g.rows))
	for ri, r := range g.rows {
		r.parent = t
		rowTop[ri] = y
		rh := 0.0
		if !r.st.Height.Auto && !r.st.Height.IsPct() {
			rh = r.st.Height.Px
		}
		for ci, cell := range g.cells[ri] {
			cell.parent = r
			col := g.cols[ri][ci]
			l.resolveEdges(cell, t.w)
			if t.st.BorderCollapse {
				// Adjacent borders overlap: draw half of each.
				for i := range 4 {
					cell.b[i] = math.Ceil(cell.b[i] / 2)
				}
			}
			bw := cellW(col, cell.colSpan)
			cell.w = max(0, bw-cell.bpH())
			cell.x = colX[col] + cell.b[3] + cell.p[3]
			cell.y = y + cell.b[0] + cell.p[0]
			cell.floatList = &floats{}
			mc := margins{}
			cssH := -1.0
			l.layoutChildren(cell, cssH, &mc, cell.floatList, false)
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
			}
			placed = append(placed, placedCell{cell, ri, col})
		}
		heights[ri] = rh
		y += rh + sp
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
		span += sp * float64(last-pc.row)
		if need := pc.cell.h + pc.cell.bpV() - span; need > 0 {
			heights[last] += need
		}
	}
	// Explicit table height.
	if hh := t.definiteHeight(-1); hh >= 0 && len(heights) > 0 {
		total := sp
		for _, h := range heights {
			total += h + sp
		}
		if extra := hh - total; extra > 0 {
			for i := range heights {
				heights[i] += extra / float64(len(heights))
			}
		}
	}
	// Positions of the rows.
	if len(rowTop) > 0 {
		y = rowTop[0]
	}
	for ri := range g.rows {
		rowTop[ri] = y
		y += heights[ri] + sp
	}
	for ri, r := range g.rows {
		r.x, r.y, r.w, r.h = t.x+sp, rowTop[ri], t.w-2*sp, heights[ri]
	}
	// Row groups span their rows.
	for _, k := range t.kids {
		if k.kind != kRowGroup || len(k.kids) == 0 {
			continue
		}
		first, last := k.kids[0], k.kids[len(k.kids)-1]
		k.x, k.y, k.w = t.x+sp, first.y, t.w-2*sp
		k.h = last.y + last.h - first.y
	}
	// Cells: move them to their rows, stretch them and align their content.
	for _, pc := range placed {
		cell := pc.cell
		last := min(pc.row+cell.rowSpan, len(g.rows)) - 1
		top := rowTop[pc.row]
		full := rowTop[last] + heights[last] - top
		oldTop := cell.y - cell.b[0] - cell.p[0]
		shift(cell, 0, top-oldTop)
		content := cell.h
		cell.h = max(content, full-cell.bpV())
		free := cell.h - content
		if free > 0 {
			var dy float64
			switch cell.st.VAlign {
			case "middle":
				dy = free / 2
			case "bottom":
				dy = free
			}
			if dy != 0 {
				for _, k := range cell.kids {
					shift(k, 0, dy)
				}
				for _, ln := range cell.lines {
					ln.y += dy
					ln.baseline += dy
					for i := range ln.frags {
						ln.frags[i].y += dy
					}
				}
				cell.baseline += dy
			}
		}
	}
	end := y
	if len(g.rows) == 0 {
		end = t.y
		if len(g.caption) > 0 {
			end = g.caption[len(g.caption)-1].marginBox().Bottom()
		}
	}
	t.h = max(0, end-t.y)
	if hh := t.definiteHeight(-1); hh >= 0 {
		t.h = max(t.h, hh)
	}
	if len(g.rows) > 0 && len(g.cells[0]) > 0 {
		t.baseline = g.cells[0][0].baseline
		t.hasBase = g.cells[0][0].hasBase
		t.lastBase = t.baseline
	}
}
