package engine

import (
	"math"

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
}

var borderRank = map[string]int{
	"double": 8, "solid": 7, "dashed": 6, "dotted": 5, "ridge": 4, "outset": 3, "groove": 2, "inset": 1,
}

// beats reports whether a wins over b; on a tie the one found first, b,
// stays.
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
	return borderRank[a.style] > borderRank[b.style]
}

// collapsed holds the winning borders of a table: h[r][c] above row r in
// column c (r up to the number of rows), v[r][c] left of column c in row r.
// The rows and columns of the lines are those that are not collapsed:
// rows and cols hold their indexes in the grid of the table.
type collapsed struct {
	h, v       [][]cborder
	rows, cols []int
}

// split divides the width of a border into the part on the top or left
// side of its line and the part on the bottom or right side.
func split(w float64) (before, after float64) {
	after = math.Floor(w / 2)
	return w - after, after
}

func sideBorder(st *Style, i int) cborder {
	if st == nil {
		return cborder{style: "none"}
	}
	return cborder{w: st.BorderWidth[i], style: st.BorderStyle[i], color: st.BorderColor[i]}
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
	// span returns the rows and columns of the grid of the lines that a
	// cell covers, r0 to r1 and c0 to c1 (exclusive).
	span := func(ri, ci int) (r0, r1, c0, c1 int) {
		cell, col := g.cells[ri][ci], g.cols[ri][ci]
		return rowAt[ri], rowAt[min(ri+cell.rowSpan, len(g.rows))], colAt[min(col, g.ncols)], colAt[min(col+cell.colSpan, g.ncols)]
	}
	nr, nc := len(rows), len(cols)
	// The cell at each slot of the grid.
	owner := make([][]*Box, nr)
	for r := range owner {
		owner[r] = make([]*Box, nc)
	}
	for ri := range g.rows {
		for ci, cell := range g.cells[ri] {
			r0, r1, c0, c1 := span(ri, ci)
			for r := r0; r < r1; r++ {
				for c := c0; c < c1; c++ {
					owner[r][c] = cell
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
			if above != nil && above == below {
				co.h[r][c] = cborder{style: "none"}
				continue
			}
			var cands []cborder
			cands = append(cands, sideBorder(styleOf(above), 2), sideBorder(styleOf(below), 0))
			if r > 0 {
				cands = append(cands, sideBorder(row(r-1).st, 2))
			}
			if r < nr {
				cands = append(cands, sideBorder(row(r).st, 0))
			}
			if r > 0 && (r == nr || group(r) != group(r-1)) {
				cands = append(cands, sideBorder(styleOf(group(r-1)), 2))
			}
			if r < nr && (r == 0 || group(r) != group(r-1)) {
				cands = append(cands, sideBorder(styleOf(group(r)), 0))
			}
			col, grp := colStyle(c)
			if r == 0 {
				cands = append(cands, sideBorder(col, 0), sideBorder(grp, 0), sideBorder(t.st, 0))
			}
			if r == nr {
				cands = append(cands, sideBorder(col, 2), sideBorder(grp, 2), sideBorder(t.st, 2))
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
			if left != nil && left == right {
				co.v[r][c] = cborder{style: "none"}
				continue
			}
			cands := []cborder{sideBorder(styleOf(left), 1), sideBorder(styleOf(right), 3)}
			if c == 0 {
				cands = append(cands, sideBorder(row(r).st, 3), sideBorder(styleOf(group(r)), 3))
			}
			if c == nc {
				cands = append(cands, sideBorder(row(r).st, 1), sideBorder(styleOf(group(r)), 1))
			}
			lcol, lgrp := colStyle(c - 1)
			rcol, rgrp := colStyle(c)
			cands = append(cands, sideBorder(lcol, 1), sideBorder(rcol, 3))
			if c == 0 || c == nc || c < len(cols) && cols[c] < len(g.colGroup) && g.colGroup[cols[c]] != g.colGroup[cols[c-1]] {
				cands = append(cands, sideBorder(lgrp, 1), sideBorder(rgrp, 3))
			}
			if c == 0 {
				cands = append(cands, sideBorder(t.st, 3))
			}
			if c == nc {
				cands = append(cands, sideBorder(t.st, 1))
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
	colX := make([]float64, nc+1)
	for c, gc := range co.cols {
		colX[c], colX[c+1] = t.x+t.colX[gc], t.x+t.colEnd[gc]
	}
	rowY := make([]float64, nr+1)
	for r, ri := range co.rows {
		row := g.rows[ri]
		rowY[r] = row.y
		rowY[r+1] = row.y + row.h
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
	for r := range nr {
		for c := 0; c <= nc; c++ {
			b := co.v[r][c]
			before, _ := split(width(b))
			fill(b, Rect{X: colX[c] - before, Y: rowY[r], W: width(b), H: rowY[r+1] - rowY[r]}, 3)
		}
	}
	for r := 0; r <= nr; r++ {
		for c := range nc {
			b := co.h[r][c]
			before, _ := split(width(b))
			// Over the joints: as wide as the borders between columns
			// there.
			var l, rt float64
			for _, rr := range []int{r - 1, r} {
				if rr >= 0 && rr < nr {
					lb, _ := split(width(co.v[rr][c]))
					_, ra := split(width(co.v[rr][c+1]))
					l, rt = max(l, lb), max(rt, ra)
				}
			}
			fill(b, Rect{X: colX[c] - l, Y: rowY[r] - before, W: colX[c+1] - colX[c] + l + rt, H: width(b)}, 0)
		}
	}
}
