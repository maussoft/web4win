package engine

import (
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// ColumnStyle holds the properties of CSS Multi-column Layout, and the
// break properties of CSS Fragmentation.
type ColumnStyle struct {
	Count    int        // column-count, 0 for auto
	Width    css.Length // column-width, Auto for auto
	Height   css.Length // column-height, Auto for auto
	Wrap     string     // column-wrap: "" for auto, "nowrap" or "wrap"
	FillAuto bool       // column-fill: auto, else balance
	SpanAll  bool       // column-span: all
	// break-before, break-after and break-inside, "" for auto.
	Before, After, Inside string
	Orphans, Widows       int  // 0 for the initial 2
	containLayout         bool // contain: layout, which spanners do not span out of
}

// multicol tells that the style makes a block container a multi-column
// container.
func (c *ColumnStyle) multicol() bool {
	return c.Count > 0 || !c.Width.Auto || !c.Height.Auto
}

// wraps tells that the columns that do not fit in a row go to a new row
// below it: column-wrap: auto wraps when column-height is given.
func (c *ColumnStyle) wraps() bool {
	return c.Wrap == "wrap" || c.Wrap == "" && !c.Height.Auto
}

func (s *Style) setColumns(prop, lv string) {
	c := &s.Cols
	width := func(v string) (css.Length, bool) {
		if v == "auto" {
			return css.Auto, true
		}
		l, ok := s.length(v)
		if !ok || l.Auto || l.Pct != 0 || negativeLength(l) {
			return css.Length{}, false
		}
		return l, true
	}
	count := func(v string) (int, bool) {
		if v == "auto" {
			return 0, true
		}
		n, ok := css.Integer(v)
		return n, ok && n > 0
	}
	switch prop {
	case "column-count":
		if n, ok := count(lv); ok {
			c.Count = n
			s.Clamp.multicol = lv != "auto"
		}
	case "column-width":
		if l, ok := width(lv); ok {
			c.Width = l
			s.Clamp.multicol = lv != "auto"
		}
	case "column-height":
		if l, ok := width(lv); ok {
			c.Height = l
		}
	case "column-wrap":
		switch lv {
		case "auto":
			c.Wrap = ""
		case "nowrap", "wrap":
			c.Wrap = lv
		}
	case "columns":
		// <column-width> || <column-count> [ / <column-height> ]?
		height := css.Auto
		if i := strings.IndexByte(lv, '/'); i >= 0 {
			hv := strings.TrimSpace(lv[i+1:])
			if len(css.Fields(hv)) != 1 {
				return
			}
			l, ok := width(hv)
			if !ok {
				return
			}
			height, lv = l, lv[:i]
		}
		f := css.Fields(lv)
		if len(f) == 0 || len(f) > 2 {
			return
		}
		n, w := 0, css.Auto
		var haveN, haveW bool
		for _, x := range f {
			switch {
			case x == "auto":
			case !haveN && isInteger(x) && x != "0":
				// A 0 is not a column count but a column width.
				v, ok := count(x)
				if !ok {
					return
				}
				n, haveN = v, true
			case !haveW:
				l, ok := width(x)
				if !ok {
					return
				}
				w, haveW = l, true
			default:
				return
			}
		}
		c.Count, c.Width, c.Height = n, w, height
		s.Clamp.multicol = haveN || haveW || !height.Auto
	case "orphans", "widows":
		if n, ok := css.Integer(lv); ok && n > 0 {
			if prop == "orphans" {
				c.Orphans = n
			} else {
				c.Widows = n
			}
		}
	case "column-fill":
		switch lv {
		case "auto":
			c.FillAuto = true
		case "balance", "balance-all":
			c.FillAuto = false
		}
	case "column-span":
		switch lv {
		case "all":
			c.SpanAll = true
		case "none":
			c.SpanAll = false
		}
	case "break-before", "break-after", "break-inside",
		"page-break-before", "page-break-after", "page-break-inside",
		"-webkit-column-break-before", "-webkit-column-break-after", "-webkit-column-break-inside":
		if !validBreak(prop, lv) {
			return
		}
		v := lv
		switch {
		case v == "auto":
			v = ""
		case v == "always" && strings.HasPrefix(prop, "page-"):
			v = "page" // the legacy properties are aliases
		case v == "always" && strings.HasPrefix(prop, "-webkit-"):
			v = "column"
		case v == "avoid" && strings.HasPrefix(prop, "-webkit-"):
			v = "avoid-column"
		}
		switch {
		case strings.HasSuffix(prop, "-before"):
			c.Before = v
		case strings.HasSuffix(prop, "-after"):
			c.After = v
		default:
			c.Inside = v
		}
	}
}

// validBreak tells whether v is a value of the break property prop.
func validBreak(prop, v string) bool {
	inside := strings.HasSuffix(prop, "-inside")
	switch {
	case strings.HasPrefix(prop, "page-") && inside:
		return v == "auto" || v == "avoid"
	case strings.HasPrefix(prop, "page-"):
		return v == "auto" || v == "always" || v == "avoid" || v == "left" || v == "right"
	case strings.HasPrefix(prop, "-webkit-"):
		return v == "auto" || v == "always" || v == "avoid"
	}
	switch v {
	case "auto", "avoid", "avoid-page", "avoid-column", "avoid-region":
		return true
	case "always", "all", "page", "left", "right", "recto", "verso", "column", "region":
		return !inside
	}
	return false
}

func isInteger(v string) bool {
	_, ok := css.Integer(v)
	return ok
}

func (s *Style) copyColumns(prop string, p *Style) {
	c, pc := &s.Cols, &p.Cols
	switch prop {
	case "columns":
		c.Count, c.Width, c.Height = pc.Count, pc.Width, pc.Height
	case "column-height":
		c.Height = pc.Height
	case "column-wrap":
		c.Wrap = pc.Wrap
	case "column-count":
		c.Count = pc.Count
	case "column-width":
		c.Width = pc.Width
	case "orphans":
		c.Orphans = pc.Orphans
	case "widows":
		c.Widows = pc.Widows
	case "column-fill":
		c.FillAuto = pc.FillAuto
	case "column-span":
		c.SpanAll = pc.SpanAll
	case "break-before", "page-break-before", "-webkit-column-break-before":
		c.Before = pc.Before
	case "break-after", "page-break-after", "-webkit-column-break-after":
		c.After = pc.After
	case "break-inside", "page-break-inside", "-webkit-column-break-inside":
		c.Inside = pc.Inside
	}
}

// forcedBreak tells that a break-before or break-after value forces a
// break between columns. Page breaks do not: there are no pages.
func forcedBreak(v string) bool {
	switch v {
	case "column", "always", "all":
		return true
	}
	return false
}

// avoidBreak tells that break-inside keeps the box in one column.
func avoidBreak(v string) bool {
	return v == "avoid" || v == "avoid-column"
}

// ---- painting ----

// inPieces paints a block that columns break: each piece in its column.
func (p *painter) inPieces(b *Box, paint func()) {
	defer func() { p.fragD = Point{} }()
	const far = 1e7
	for _, f := range b.colFrags {
		if f.clone {
			// A whole box of its own.
			y, h := b.y, b.h
			b.x, b.y = b.x+f.dx, f.top+b.b[0]+b.p[0]
			b.h = max(0, f.bottom-f.top-b.b[0]-b.p[0]-b.b[2]-b.p[2])
			p.fragD = Point{f.dx, b.y - y}
			paint()
			b.x, b.y, b.h = b.x-f.dx, y, h
			continue
		}
		top, bottom := max(f.top, -far), min(f.bottom, far)
		clip := Rect{-far, top, 2 * far, bottom - top}
		dx, dy := f.dx, f.dy
		// A piece that the column breaks reaches its end, with the
		// bottom border and padding below it.
		grow := 0.0
		if f.grow > 0 {
			grow = f.grow + b.p[2] + b.b[2]
		}
		// In a vertical writing mode the pieces are in the frame of
		// the box, which maps onto the page by geoT.
		end := 2
		if t := b.geoT; t != nil {
			clip = mapRect(*t, clip)
			dx, dy = linearPart(*t).apply(f.dx, f.dy)
			end = physSide(*t, 2)
			grow = f.grow
			if grow > 0 {
				grow += b.p[end] + b.b[end]
			}
		}
		if !p.pieceUnclipped {
			p.pushClip(clip)
		}
		b.x, b.y = b.x+dx, b.y+dy
		growBox(b, end, grow)
		p.piece = &f
		p.fragD = Point{dx, dy}
		paint()
		p.piece = nil
		growBox(b, end, -grow)
		b.x, b.y = b.x-dx, b.y-dy
		if !p.pieceUnclipped {
			p.popClip()
		}
	}
}

// growBox makes the content box of b longer by d at its side s.
func growBox(b *Box, s int, d float64) {
	switch s {
	case 0:
		b.y, b.h = b.y-d, b.h+d
	case 1:
		b.w += d
	case 2:
		b.h += d
	default:
		b.x, b.w = b.x-d, b.w+d
	}
}

// columnRules paints the rules in the gaps between the columns of a
// multi-column container, and between its rows of columns.
func (p *painter) columnRules(b *Box) {
	if b.st.Gaps.Style[0].empty() && b.st.Gaps.Style[1].empty() {
		return
	}
	// The columns are in the frame of the lines.
	x0, t := b.x, identity
	if b.lineT != nil {
		t = *b.lineT
		inv, _ := t.invert()
		x0 = mapRect(inv, Rect{b.x, b.y, b.w, b.h}).X
	}
	p.paintGapRules(gapDecorations(b.st, gapMulticol, b.mcol.gapLines(x0, b.st)), t)
}

// gapLines returns the gaps between the columns, and between the rows of
// columns that column-wrap makes, for a container of style st whose
// content box starts at x0. A gap between columns goes down through the rows of
// columns below each other, the row gaps and the spanners between them.
func (m *multicol) gapLines(x0 float64, st *Style) []*gapLine {
	rtl := st.Direction == "rtl"
	// Each row of columns has the gaps of the row with the most columns,
	// and of column-count, when given.
	full := 0
	if st.Cols.Count > 0 {
		full = m.n
	}
	for _, s := range m.sets {
		full = max(full, s.cols)
	}
	var out []*gapLine
	var cols []*gapLine // the column gaps of the rows of columns so far
	var last *colSet
	rowIdx := 0
	// colX is where the gap after column i is, along a row gap.
	colX := func(i int) float64 { return float64(i+1)*(m.w+m.gap) - m.gap }
	for si := range m.sets {
		s := &m.sets[si]
		if s.h <= 0 {
			continue
		}
		left := x0 + s.dx
		if last != nil && (s.dx != last.dx || s.top < last.top+last.h-mcEps) {
			// Rows of columns elsewhere, in another fragmentainer. The
			// row gap that its break suppressed takes a value of the
			// lists still, unless the row goes on there.
			if !s.cont && st.Cols.wraps() {
				rowIdx++
			}
			cols, last = nil, nil
		}
		var row *gapLine
		if last != nil && s.gapAbove > 0 {
			row = &gapLine{row: true, pos: s.top - s.gapAbove/2, idx: rowIdx, snap: true,
				rev: rtl, size: m.fullW, off: left}
			rowIdx++
			out = append(out, row)
		}
		n := full
		for i := 1; i < n; i++ {
			if i > len(cols) {
				// In the middle of the gap.
				x := left + float64(i)*(m.w+m.gap) - m.gap/2
				if rtl {
					x = left + m.fullW - float64(i)*(m.w+m.gap) + m.gap/2
				}
				cols = append(cols, &gapLine{vert: true, pos: x, idx: i - 1, snap: true})
				out = append(out, cols[i-1])
			}
			g := cols[i-1]
			if len(g.segs) > 0 {
				prev := g.segs[len(g.segs)-1].e
				if row != nil {
					// The row gap crosses it.
					g.joins = append(g.joins, &gapJoin{w: s.gapAbove, crosses: []*gapLine{row}, lo: colX(i - 1), hi: colX(i-1) + m.gap})
				} else {
					// What is between, as a spanner, lies across it, unless
					// it is beside the container, between overflow columns.
					in := colX(i-1)+m.gap/2 < m.fullW
					g.joins = append(g.joins, &gapJoin{flanked: true})
					g.segs = append(g.segs, gapSegment{s: prev, e: s.top, split: in, occ: [2]bool{in, in}})
					g.joins = append(g.joins, &gapJoin{flanked: true})
				}
			}
			g.segs = append(g.segs, gapSegment{s: s.top, e: s.top + s.h, occ: [2]bool{i-1 < s.n, i < s.n}})
		}
		if row != nil {
			// The row gap is crossed by the column gaps, which end at it
			// from above and below.
			x := 0.0
			// The columns above and below that have content.
			occ := func(k int) [2]bool { return [2]bool{k < last.n, k < s.n} }
			for i := 1; i < n && i <= len(cols); i++ {
				row.segs = append(row.segs, gapSegment{s: x, e: colX(i - 1), occ: occ(i - 1)})
				row.joins = append(row.joins, &gapJoin{w: m.gap, crosses: []*gapLine{cols[i-1]}, lo: s.top - s.gapAbove, hi: s.top, abut: true})
				x = colX(i-1) + m.gap
			}
			row.segs = append(row.segs, gapSegment{s: x, e: m.fullW, occ: occ(len(row.segs))})
		}
		last = s
	}
	return out
}

// clipped paints what paint does in the overflow clip of b, if any; that
// of a block that columns break is in pieces too.
func (p *painter) clipped(b *Box, paint func()) {
	if !clips(b) {
		paint()
		return
	}
	a := clipBox(b)
	if len(b.colFrags) == 0 {
		p.pushOverflow(a)
		paint()
		p.popClip()
		return
	}
	for _, r := range fragClips(b, a.r) {
		p.pushClip(r)
		paint()
		p.popClip()
	}
}

// fragClips returns the overflow clip r of b in each piece that columns
// break b in. The pieces are clipped square: the rounded corners are
// those of the whole box, and would be at its ends only.
func fragClips(b *Box, r Rect) []Rect {
	var out []Rect
	for _, f := range b.colFrags {
		c := Rect{r.X + f.dx, r.Y + f.dy, r.W, r.H}
		top, bottom := max(c.Y, f.top), min(c.Bottom(), f.bottom)
		out = append(out, Rect{c.X, top, c.W, max(0, bottom-top)})
	}
	return out
}

// piecesClip returns the overflow clip of b, which columns break, as one
// area for the boxes in it that are painted later: the union of its
// pieces, each within reach of the box.
func piecesClip(b *Box) overflowArea {
	const reach = 4000
	a := clipBox(b)
	bb := b.borderBox()
	var rs []Rect
	for _, r := range fragClips(b, a.r) {
		x0, x1 := max(r.X, bb.X-reach), min(r.Right(), bb.Right()+reach)
		y0, y1 := max(r.Y, bb.Y-reach), min(r.Bottom(), bb.Bottom()+reach)
		if x1 > x0 && y1 > y0 {
			rs = append(rs, Rect{x0, y0, x1 - x0, y1 - y0})
		}
	}
	// Pieces in others add nothing.
	inside := func(r, o Rect) bool {
		return r.X >= o.X && r.Y >= o.Y && r.Right() <= o.Right() && r.Bottom() <= o.Bottom()
	}
	var keep []Rect
	for i, r := range rs {
		in := false
		for j, o := range rs {
			if j != i && inside(r, o) && (!inside(o, r) || j < i) {
				in = true
				break
			}
		}
		if !in {
			keep = append(keep, r)
		}
	}
	switch len(keep) {
	case 0:
		return overflowArea{r: Rect{X: bb.X, Y: bb.Y}}
	case 1:
		return overflowArea{r: keep[0]}
	}
	u := keep[0]
	var pts []Point
	for i, r := range keep {
		u = u.Union(r)
		// Each piece is a loop of its own, from and back to the start
		// of the first: the way there and back adds nothing.
		pts = append(pts, Point{r.X, r.Y}, Point{r.Right(), r.Y}, Point{r.Right(), r.Bottom()}, Point{r.X, r.Bottom()}, Point{r.X, r.Y})
		if i > 0 {
			pts = append(pts, pts[0])
		}
	}
	return overflowArea{r: u, pts: pts}
}
