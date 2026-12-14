package engine

import (
	"math"
	"slices"

	"github.com/maussoft/web4win/internal/css"
)

// The collapsing border model: the borders of the cells, rows, row groups,
// columns and the table meet on the lines of the grid, and on each piece
// of a line the strongest border wins. Each box gets half of the border on
// its side of the line as its border width, and the table paints the
// lines.

// cborder is a border on a piece of a grid line.
type cborder struct {
	w     float64
	style string
	color css.Color
	src   int // the kind of box it comes from, srcCell and on
}

var borderRank = map[string]int{
	"double": 8, "solid": 7, "dashed": 6, "dotted": 5, "ridge": 4, "outset": 3, "groove": 2, "inset": 1,
}

// beats reports whether a wins over b: by width, then by style, then by
// the box it comes from; on a full tie the one found first, b, stays.
func (a cborder) beats(b cborder) bool {
	switch {
	case b.style == "hidden":
		return false
	case a.style == "hidden":
		return true
	case a.style == "none" || a.w == 0:
		return false
	case b.style == "none" || b.w == 0:
		return true
	case a.w != b.w:
		return a.w > b.w
	}
	if borderRank[a.style] != borderRank[b.style] {
		return borderRank[a.style] > borderRank[b.style]
	}
	return a.src < b.src
}

// collapsed holds the winning borders of a table: h[r][c] above row r in
// column c (r up to the number of rows), v[r][c] left of column c in row r.
// The rows and columns of the lines are those that are not collapsed:
// rows and cols hold their indexes in the grid of the table.
type collapsed struct {
	h, v       [][]cborder
	rows, cols []int
}

// widest returns the width of the widest border.
func (co *collapsed) widest() float64 {
	var w float64
	for _, lines := range [][][]cborder{co.h, co.v} {
		for _, line := range lines {
			for _, b := range line {
				if b.style != "none" && b.style != "hidden" {
					w = max(w, b.w)
				}
			}
		}
	}
	return w
}

// split divides the width of a border into the part on the top or left
// side of its line and the part on the bottom or right side.
func split(w float64) (before, after float64) {
	after = math.Floor(w / 2)
	return w - after, after
}

// The boxes a border comes from: on a tie of width and style, the first
// of these wins.
const (
	srcCell = iota
	srcRow
	srcGroup
	srcCol
	srcColGroup
	srcTable
)

func sideBorder(st *Style, i, src int) cborder {
	if st == nil {
		return cborder{style: "none"}
	}
	return cborder{w: st.BorderWidth[i], style: st.BorderStyle[i], color: st.BorderColor[i], src: src}
}

// collapse resolves the borders of a table with border-collapse: collapse
// and sets the border widths of the table and its cells. It does nothing
// for other tables or when done before.
func (l *layouter) collapse(t *Box, g *tableGrid) {
	if !t.st.BorderCollapse || t.coll != nil {
		return
	}
	// Collapsed rows and columns have no borders: the grid of the lines
	// is that of the others.
	var rows, cols []int
	rowAt, colAt := make([]int, len(g.rows)+1), make([]int, g.ncols+1)
	for ri := range g.rows {
		rowAt[ri] = len(rows)
		if !g.rowGone[ri] {
			rows = append(rows, ri)
		}
	}
	rowAt[len(g.rows)] = len(rows)
	for c := range g.ncols {
		colAt[c] = len(cols)
		if !g.colGone[c] {
			cols = append(cols, c)
		}
	}
	colAt[g.ncols] = len(cols)
	nr, nc := len(rows), len(cols)
	// The columns of the lines are from left to right: in a right-to-left
	// table the first one is on the right.
	rtl := t.st.Direction == "rtl"
	if rtl {
		slices.Reverse(cols)
	}
	// span returns the rows and columns of the grid of the lines that a
	// cell covers, r0 to r1 and c0 to c1 (exclusive).
	span := func(ri, ci int) (r0, r1, c0, c1 int) {
		cell, col := g.cells[ri][ci], g.cols[ri][ci]
		r0, r1 = rowAt[ri], rowAt[min(ri+cell.rowSpan, len(g.rows))]
		c0, c1 = colAt[min(col, g.ncols)], colAt[min(col+cell.colSpan, g.ncols)]
		if rtl {
			c0, c1 = nc-c1, nc-c0
		}
		return r0, r1, c0, c1
	}
	// The cell at each slot of the grid.
	// The lines inside a cell have no border, also where cells overlap.
	owner := make([][]*Box, nr)
	insideH, insideV := make([][]bool, nr+1), make([][]bool, nr)
	for r := range owner {
		owner[r] = make([]*Box, nc)
		insideV[r] = make([]bool, nc+1)
	}
	for r := range insideH {
		insideH[r] = make([]bool, nc)
	}
	for ri := range g.rows {
		for ci, cell := range g.cells[ri] {
			r0, r1, c0, c1 := span(ri, ci)
			for r := r0; r < r1; r++ {
				for c := c0; c < c1; c++ {
					owner[r][c] = cell
					insideH[r][c] = insideH[r][c] || r > r0
					insideV[r][c] = insideV[r][c] || c > c0
				}
			}
		}
	}
	row := func(r int) *Box { return g.rows[rows[r]] }
	group := func(r int) *Box {
		if p := row(r).parent; p != nil && p.kind == kRowGroup {
			return p
		}
		return nil
	}
	styleOf := func(b *Box) *Style {
		if b == nil {
			return nil
		}
		return b.st
	}
	colStyle := func(c int) (col, grp *Style) {
		if c < 0 || c >= len(cols) || cols[c] >= len(g.colBox) {
			return nil, nil
		}
		return styleOf(g.colBox[cols[c]]), styleOf(g.colGroup[cols[c]])
	}
	groupAt := func(c int) *Box {
		if c < 0 || c >= len(cols) || cols[c] >= len(g.colGroup) {
			return nil
		}
		return g.colGroup[cols[c]]
	}
	pick := func(cands ...cborder) cborder {
		best := cborder{style: "none"}
		for _, c := range cands {
			if c.beats(best) {
				best = c
			}
		}
		return best
	}
	co := &collapsed{h: make([][]cborder, nr+1), v: make([][]cborder, nr), rows: rows, cols: cols}
	for r := 0; r <= nr; r++ {
		co.h[r] = make([]cborder, nc)
		for c := range nc {
			var above, below *Box
			if r > 0 {
				above = owner[r-1][c]
			}
			if r < nr {
				below = owner[r][c]
			}
			if insideH[r][c] {
				co.h[r][c] = cborder{style: "none"}
				continue
			}
			var cands []cborder
			cands = append(cands, sideBorder(styleOf(above), 2, srcCell), sideBorder(styleOf(below), 0, srcCell))
			if r > 0 {
				cands = append(cands, sideBorder(row(r-1).st, 2, srcRow))
			}
			if r < nr {
				cands = append(cands, sideBorder(row(r).st, 0, srcRow))
			}
			if r > 0 && (r == nr || group(r) != group(r-1)) {
				cands = append(cands, sideBorder(styleOf(group(r-1)), 2, srcGroup))
			}
			if r < nr && (r == 0 || group(r) != group(r-1)) {
				cands = append(cands, sideBorder(styleOf(group(r)), 0, srcGroup))
			}
			col, grp := colStyle(c)
			if r == 0 {
				cands = append(cands, sideBorder(col, 0, srcCol), sideBorder(grp, 0, srcColGroup), sideBorder(t.st, 0, srcTable))
			}
			if r == nr {
				cands = append(cands, sideBorder(col, 2, srcCol), sideBorder(grp, 2, srcColGroup), sideBorder(t.st, 2, srcTable))
			}
			co.h[r][c] = pick(cands...)
		}
	}
	for r := range nr {
		co.v[r] = make([]cborder, nc+1)
		for c := 0; c <= nc; c++ {
			var left, right *Box
			if c > 0 {
				left = owner[r][c-1]
			}
			if c < nc {
				right = owner[r][c]
			}
			if insideV[r][c] {
				co.v[r][c] = cborder{style: "none"}
				continue
			}
			// On a tie the cell on the left wins, on the right in a
			// right-to-left table.
			cands := []cborder{sideBorder(styleOf(left), 1, srcCell), sideBorder(styleOf(right), 3, srcCell)}
			if rtl {
				cands[0], cands[1] = cands[1], cands[0]
			}
			if c == 0 {
				cands = append(cands, sideBorder(row(r).st, 3, srcRow), sideBorder(styleOf(group(r)), 3, srcGroup))
			}
			if c == nc {
				cands = append(cands, sideBorder(row(r).st, 1, srcRow), sideBorder(styleOf(group(r)), 1, srcGroup))
			}
			lcol, lgrp := colStyle(c - 1)
			rcol, rgrp := colStyle(c)
			cands = append(cands, sideBorder(lcol, 1, srcCol), sideBorder(rcol, 3, srcCol))
			if c == 0 || c == nc || groupAt(c) != groupAt(c-1) {
				cands = append(cands, sideBorder(lgrp, 1, srcColGroup), sideBorder(rgrp, 3, srcColGroup))
			}
			if c == 0 {
				cands = append(cands, sideBorder(t.st, 3, srcTable))
			}
			if c == nc {
				cands = append(cands, sideBorder(t.st, 1, srcTable))
			}
			co.v[r][c] = pick(cands...)
		}
	}
	t.coll = co
	width := func(b cborder) float64 {
		if b.style == "none" || b.style == "hidden" {
			return 0
		}
		return b.w
	}
	// The table's border is the outer half of the borders of the first
	// row (top), of the last (bottom) and the widest of those of all rows
	// (left, right), as in CSS Tables 3.
	var tb [4]float64
	if nr > 0 && nc > 0 {
		for c := range nc {
			b, _ := split(width(co.h[0][c]))
			tb[0] = max(tb[0], b)
			_, a := split(width(co.h[nr][c]))
			tb[2] = max(tb[2], a)
		}
		for r := range nr {
			b, _ := split(width(co.v[r][0]))
			tb[3] = max(tb[3], b)
			_, a := split(width(co.v[r][nc]))
			tb[1] = max(tb[1], a)
		}
	}
	t.cb = &tb
	for ri := range g.rows {
		for ci, cell := range g.cells[ri] {
			r0, r1, c0, c1 := span(ri, ci)
			var cb [4]float64
			if r0 == r1 || c0 == c1 {
				// In collapsed rows or columns only.
				cell.cb = &cb
				continue
			}
			for c := c0; c < c1; c++ {
				_, a := split(width(co.h[r0][c]))
				cb[0] = max(cb[0], a)
				b, _ := split(width(co.h[r1][c]))
				cb[2] = max(cb[2], b)
			}
			for r := r0; r < r1; r++ {
				_, a := split(width(co.v[r][c0]))
				cb[3] = max(cb[3], a)
				b, _ := split(width(co.v[r][c1]))
				cb[1] = max(cb[1], b)
			}
			cell.cb = &cb
		}
	}
	// At the left and right edges of the table a column is as wide as the
	// widest half border of its cells there: a cell with a narrower one
	// paints its own background inside that room, not over the borders
	// of the others, as in WebKit. Row and column backgrounds fill it.
	var edge [2]float64
	at := func(f func(cell *Box, side int)) {
		for ri := range g.rows {
			for ci, cell := range g.cells[ri] {
				r0, r1, c0, c1 := span(ri, ci)
				if r0 == r1 || c0 == c1 {
					continue
				}
				if c0 == 0 {
					f(cell, 0)
				}
				if c1 == nc {
					f(cell, 1)
				}
			}
		}
	}
	at(func(cell *Box, side int) { edge[side] = max(edge[side], cell.cb[3-2*side]) })
	at(func(cell *Box, side int) { cell.cbInset[3-2*side] = edge[side] - cell.cb[3-2*side] })
}

// collapsedBorders paints the borders of a table with collapsed borders:
// those between rows over those between columns.
func (p *painter) collapsedBorders(t *Box) {
	co, g := t.coll, t.grid
	if co == nil || g == nil || t.st.Visibility != "visible" {
		return
	}
	nr, nc := len(co.rows), len(co.cols)
	if nr == 0 || nc == 0 || len(co.h) != nr+1 || len(co.h[0]) != nc || len(t.colX) < g.ncols {
		return
	}
	// The lines are those of the frame of the table, where the rows run
	// down, and are mapped onto the page.
	toPage, toFrame := identity, identity
	if t.lineT != nil {
		toPage = *t.lineT
		toFrame, _ = toPage.invert()
	}
	box := mapRect(toFrame, Rect{t.x, t.y, t.w, t.h})
	colX := make([]float64, nc+1)
	for c, gc := range co.cols {
		colX[c], colX[c+1] = box.X+t.colX[gc], box.X+t.colEnd[gc]
		if t.st.Direction == "rtl" {
			// Mirrored, as the cells are.
			colX[c], colX[c+1] = box.Right()-t.colEnd[gc], box.Right()-t.colX[gc]
		}
	}
	rowY := make([]float64, nr+1)
	for r, ri := range co.rows {
		row := g.rows[ri]
		rr := mapRect(toFrame, Rect{row.x, row.y, row.w, row.h})
		rowY[r], rowY[r+1] = rr.Y, rr.Bottom()
	}
	width := func(b cborder) float64 {
		if b.style == "none" || b.style == "hidden" {
			return 0
		}
		return b.w
	}
	// fill paints a piece of a line as the top border (side 0) or the
	// left border (side 3) of the rectangle r, in its style.
	fill := func(b cborder, r Rect, side int) {
		if width(b) <= 0 || r.W <= 0 || r.H <= 0 || b.color.IsZero() {
			return
		}
		r, side = mapRect(toPage, r), physSide(toPage, side)
		if b.style == "solid" {
			p.emit(Op{Kind: OpFill, R: r, Color: b.color})
			return
		}
		st := &Style{}
		st.BorderStyle[side], st.BorderColor[side] = b.style, b.color
		// In the collapsing border model, inset is drawn as ridge and
		// outset as groove.
		switch b.style {
		case "inset":
			st.BorderStyle[side] = "ridge"
		case "outset":
			st.BorderStyle[side] = "groove"
		}
		var bw [4]float64
		bw[side] = width(b)
		p.borders(st, r, bw, Radii{})
	}
	// A joint, where the lines meet, is as wide as the borders between
	// columns there and as high as those between rows; the strongest of
	// those borders paints it, the first one on a tie.
	type joint struct {
		l, r, t, b float64 // its extent from the point where the lines meet
		win        *cborder
	}
	joints := make([][]joint, nr+1)
	for r := range joints {
		joints[r] = make([]joint, nc+1)
		for c := range joints[r] {
			j := &joints[r][c]
			var cands []*cborder
			for _, cc := range []int{c - 1, c} {
				if cc >= 0 && cc < nc {
					b := &co.h[r][cc]
					before, after := split(width(*b))
					j.t, j.b = max(j.t, before), max(j.b, after)
					cands = append(cands, b)
				}
			}
			for _, rr := range []int{r - 1, r} {
				if rr >= 0 && rr < nr {
					b := &co.v[rr][c]
					before, after := split(width(*b))
					j.l, j.r = max(j.l, before), max(j.r, after)
					cands = append(cands, b)
				}
			}
			for _, b := range cands {
				if j.win == nil || b.beats(*j.win) {
					j.win = b
				}
			}
		}
	}
	for r := range nr {
		for c := 0; c <= nc; c++ {
			b := &co.v[r][c]
			before, _ := split(width(*b))
			y0, y1 := rowY[r]+joints[r][c].b, rowY[r+1]-joints[r+1][c].t
			if joints[r][c].win == b {
				y0 = rowY[r] - joints[r][c].t
			}
			if joints[r+1][c].win == b {
				y1 = rowY[r+1] + joints[r+1][c].b
			}
			fill(*b, Rect{X: colX[c] - before, Y: y0, W: width(*b), H: y1 - y0}, 3)
		}
	}
	for r := 0; r <= nr; r++ {
		for c := range nc {
			b := &co.h[r][c]
			before, _ := split(width(*b))
			x0, x1 := colX[c]+joints[r][c].r, colX[c+1]-joints[r][c+1].l
			if joints[r][c].win == b {
				x0 = colX[c] - joints[r][c].l
			}
			if joints[r][c+1].win == b {
				x1 = colX[c+1] + joints[r][c+1].r
			}
			fill(*b, Rect{X: x0, Y: rowY[r] - before, W: x1 - x0, H: width(*b)}, 0)
		}
	}
}
