package engine

import (
	"math"
	"slices"
)

// Gap decorations (CSS Gap Decorations 1): the rules in the gaps between
// the tracks of a grid, the items and lines of a flex container and the
// columns and rows of a multi-column container. Each kind of container
// describes its gaps as gapLines, which gapDecorations turns into the
// rectangles of the rules.

// gapLine is a gap of a container. Along it, positions are logical: from
// the start side of the gap; along maps them to the frame of the rules.
type gapLine struct {
	row  bool    // a row gap, with the row-rule properties, else a column gap
	vert bool    // the gap runs vertically in the frame of the rules
	pos  float64 // the middle of the gap across it, in that frame
	w    float64 // the width of the gap
	idx  int     // its place among the gaps of its kind, for the lists of values
	// along maps a position along the gap to the frame of the rules: it
	// is size minus the position when rev.
	rev  bool
	size float64
	off  float64 // added after the mapping
	segs []gapSegment
	// joins[i] is the junction between segs[i] and segs[i+1]; ends are
	// those at the start and end of the gap, nil at the container's edge.
	joins []*gapJoin
	ends  [2]*gapJoin
	snap  bool // the rule is put on whole pixels across the gap
	// short tells that its ends are those of a flex line, which do not
	// reach the edge of a piece where the gap past them is suppressed.
	short bool
	// For a gap between flex items in a row: where the item on its
	// right is, down the frame of the rules.
	item *[2]float64
	brk  string // the used rule-break
	rule gapRuleAt
	// pushed tells that the content after the gap went on in the next
	// column, which suppresses the gap.
	pushed bool
	// gone tells that the gap is not in the piece of a container that
	// columns break, see fragment: it still takes a value of the lists.
	gone bool
}

// gapSegment is a gap segment: the part of a gap between two junctions.
type gapSegment struct {
	s, e  float64
	split bool    // discontiguous: an item lies across it
	occ   [2]bool // the areas on its two sides have items, for rule-visibility-items
	vis   bool    // it may be painted, once rule-visibility-items applies
}

// gapJoin is a junction of a gap: where other gaps cross or meet it.
type gapJoin struct {
	w       float64    // the crossing gap width
	crosses []*gapLine // the gaps that cross there
	lo, hi  float64    // where the gap is, along those (in their positions)
	flanked bool       // items on both sides span the crossing gaps
	abut    bool       // the crossing gaps end at the gap, from either side, and none crosses it
}

// along returns the position in the frame of the rules of x along g.
func (g *gapLine) along(x float64) float64 {
	if g.rev {
		x = g.size - x
	}
	return x + g.off
}

// painted tells whether a painted gap segment of a crossing gap touches
// the junction j, which makes its endpoints junction endpoints.
func (j *gapJoin) painted() bool {
	for _, c := range j.crosses {
		if c.rule.w <= 0 {
			continue
		}
		for _, s := range c.segs {
			if s.vis && s.e >= j.lo-0.01 && s.s <= j.hi+0.01 {
				return true
			}
		}
	}
	return false
}

// crossRuleW is the widest rule of the gaps that cross at j.
func (j *gapJoin) crossRuleW() float64 {
	w := 0.0
	for _, c := range j.crosses {
		w = max(w, c.rule.w)
	}
	return w
}

// Kinds of gap containers, for the normal values.
const (
	gapGrid = iota
	gapFlex
	gapMulticol
)

// gapRect is the rectangle of a rule, with its style.
type gapRect struct {
	r    Rect
	vert bool
	rule gapRuleAt
	row  bool
}

// gapDecorations returns the rules of the gaps of a container of style st
// and of the kind given (CSS Gap Decorations 3), in the order they are
// painted.
func gapDecorations(st *Style, kind int, lines []*gapLine) []gapRect {
	var n [2]int
	for _, g := range lines {
		a := b2i(g.row)
		n[a] = max(n[a], g.idx+1)
	}
	for _, g := range lines {
		a := b2i(g.row)
		g.rule = st.ruleAt(a, g.idx, n[a])
		vis := st.Gaps.Vis[a]
		if vis == "" {
			vis = "all"
			if kind == gapMulticol && !g.row {
				vis = "between"
			}
		}
		if kind == gapFlex {
			vis = "all"
		}
		brk := st.Gaps.Break[a]
		if brk == "" {
			switch {
			case kind == gapFlex, kind == gapMulticol && g.row:
				brk = "none"
			case kind == gapMulticol:
				brk = "intersection"
			default:
				brk = "normal"
			}
		}
		if kind == gapFlex && brk == "normal" {
			brk = "none"
		}
		g.brk = brk
		// With rule-break: none, the rule goes behind the items that
		// span the gap too.
		for i := range g.segs {
			s := &g.segs[i]
			s.vis = (!s.split || brk == "none") && !g.gone
			switch vis {
			case "around":
				s.vis = s.vis && (s.occ[0] || s.occ[1])
			case "between":
				s.vis = s.vis && s.occ[0] && s.occ[1]
			}
		}
	}
	var out []gapRect
	for _, g := range lines {
		if g.rule.w <= 0 || len(g.segs) == 0 || g.gone {
			continue
		}
		a := b2i(g.row)
		first := len(out)
		// add adds the rule of the segments from i to j.
		add := func(i, j int) {
			s, e := g.segs[i].s, g.segs[j].e
			s += g.inset(st, a, i-1, false)
			e -= g.inset(st, a, j, true)
			if e-s <= 0.001 {
				return
			}
			s, e = g.along(s), g.along(e)
			if s > e {
				s, e = e, s
			}
			// Rules on either side of a junction that the crossing gaps
			// only meet, which overlap-join makes overlap there, are
			// painted once.
			if n := len(out); n > first && i > 0 && g.joins[i-1].abut {
				p := &out[n-1]
				ps, pe := p.r.Y, p.r.Bottom()
				if !g.vert {
					ps, pe = p.r.X, p.r.Right()
				}
				if s <= pe && e >= ps {
					s, e = min(s, ps), max(e, pe)
					out = out[:n-1]
				}
			}
			w := g.rule.w
			x := g.pos - w/2
			if g.snap {
				x = math.Round(x)
			}
			r := Rect{x, s, w, e - s}
			if !g.vert {
				r = Rect{s, x, e - s, w}
			}
			out = append(out, gapRect{r: r, vert: g.vert, rule: g.rule, row: g.row})
		}
		for i := 0; i < len(g.segs); i++ {
			if !g.segs[i].vis {
				continue
			}
			j := i
			for j+1 < len(g.segs) && g.segs[j+1].vis {
				k := g.joins[j]
				if g.brk == "intersection" && !k.flanked {
					break
				}
				j++
			}
			add(i, j)
			i = j
		}
	}
	// rule-overlap: the row rules go over the column rules, or the
	// other way.
	over := st.Gaps.Overlap == "column-over-row"
	slices.SortStableFunc(out, func(x, y gapRect) int {
		return b2i(x.row != over) - b2i(y.row != over)
	})
	return out
}

// join returns the junction after segment i of g: one of its ends when
// i is -1 or the last segment.
func (g *gapLine) join(i int) *gapJoin {
	if i < 0 {
		return g.ends[0]
	}
	if i >= len(g.joins) {
		return g.ends[1]
	}
	return g.joins[i]
}

// inset returns how far the endpoint of a rule at the junction after
// segment k (-1 for the start of the gap) moves into the rule, for the
// end of a segment when end (CSS Gap Decorations 3.3).
func (g *gapLine) inset(st *Style, a int, k int, end bool) float64 {
	j := g.join(k)
	w, junction := 0.0, false
	if j != nil {
		// The segment of the gap on the other side of the junction
		// counts too.
		other := k
		if end {
			other = k + 1
		}
		w, junction = j.w, j.painted() || k >= 0 && k+1 < len(g.segs) && g.segs[other].vis
	}
	i := b2i(end)
	if junction {
		i += 2
	}
	v := st.Gaps.Inset[a][i]
	if v.join {
		if !junction {
			return 0
		}
		return -(w/2 + j.crossRuleW()/2)
	}
	return v.l.Resolve(w)
}

// paintGapRules paints the rules of a container, mapped by t into the
// frame of the page.
func (p *painter) paintGapRules(rs []gapRect, t affine) {
	for _, g := range rs {
		side := 3
		if !g.vert {
			side = 0
		}
		side = physSide(linearPart(t), side)
		st := Style{}
		st.BorderStyle[side] = g.rule.st
		st.BorderColor[side] = g.rule.col
		// The styles are those of the collapsing border model: inset is
		// drawn as ridge and outset as groove.
		switch g.rule.st {
		case "inset":
			st.BorderStyle[side] = "ridge"
		case "outset":
			st.BorderStyle[side] = "groove"
		}
		var widths [4]float64
		widths[side] = g.rule.w
		p.borders(&st, mapRect(t, g.r), widths, Radii{})
	}
}

// gapRules paints the gap decorations of a grid or flex container.
func (p *painter) gapRules(b *Box) {
	if b.st.Gaps.Style[0].empty() && b.st.Gaps.Style[1].empty() {
		return
	}
	// The container was laid out in the frame of its lines, see
	// writing.go: so are its rules.
	r, t := Rect{b.x, b.y, b.w, b.h}, identity
	if b.lineT != nil {
		t = *b.lineT
		inv, _ := t.invert()
		r = mapRect(inv, r)
	}
	var lines []*gapLine
	kind := gapGrid
	switch {
	case b.kind == kGrid && b.gridLast != nil:
		lines = b.gridLast.gapLines(r)
	case b.kind == kFlex && b.flexGaps != nil:
		lines, kind = b.flexGaps.gapLines(r), gapFlex
	}
	if len(lines) == 0 {
		return
	}
	if f := p.piece; f != nil && len(b.colFrags) > 0 && b.lineT == nil && b.geoT == nil {
		fragmentGaps(lines, f)
		if kind == gapFlex && !b.st.Height.Auto && math.IsInf(f.brk, 1) {
			keepHeight(lines, b.colFrags, r.H)
		}
	}
	// They are in the overflow clip of the container, with its items.
	if clips(b) {
		p.pushOverflow(paintClip(b))
		defer p.popClip()
	}
	p.paintGapRules(gapDecorations(b.st, kind, lines), t)
}

// fragmentGaps fits the gaps of a container that the columns break to
// its piece f, in the block axis, which runs down the frame of the rules
// (CSS Gap Decorations 1, 3.6). The gaps across that axis that a break
// goes through, or that are the last content before a break or the
// first after it, are suppressed; those along it end at the edges of
// the piece, and reach them where a suppressed gap was.
func fragmentGaps(lines []*gapLine, f *colFrag) {
	lo, hi, end := f.top, f.bottom, min(f.bottom, f.brk)
	for _, g := range lines {
		if !g.vert {
			s, e := g.pos-g.w/2, g.pos+g.w/2
			g.gone = s < lo+mcEps || e > hi+mcEps || e >= end-mcEps || g.pushed
		}
	}
	// suppressed tells that the gaps that cross at j are not in the
	// piece.
	suppressed := func(j *gapJoin) bool {
		for _, c := range j.crosses {
			if !c.gone {
				return false
			}
		}
		return len(j.crosses) > 0
	}
	// in tells that the content from y0 to y1 is in the piece.
	in := func(y [2]float64) bool { return y[1] > lo+mcEps && y[0] < end-mcEps }
	for _, g := range lines {
		if !g.vert {
			continue
		}
		if g.item != nil && !in(*g.item) {
			// A gap between flex items in a row is in the piece with
			// the item on its right, as in browsers.
			g.gone = true
			continue
		}
		// Along the gap, the content of the piece is from k0 to k1,
		// and its edges are at x0 and x1.
		x := func(y float64) float64 {
			if y = y - g.off; g.rev {
				return g.size - y
			}
			return y
		}
		k0, k1, x0, x1 := x(lo), x(end), x(lo), x(hi)
		if g.rev {
			k0, k1, x0, x1 = k1, k0, x1, x0
		}
		// The segments in it, with those next to a junction in it that
		// is not suppressed.
		i, j := -1, -1
		for n, sg := range g.segs {
			e, s := sg.e, sg.s
			if n+1 < len(g.segs) && !suppressed(g.joins[n]) {
				e = g.segs[n+1].s
			}
			if n > 0 && !suppressed(g.joins[n-1]) {
				s = g.segs[n-1].e
			}
			if e > k0+mcEps && s < k1-mcEps {
				if i < 0 {
					i = n
				}
				j = n
			}
		}
		if i < 0 {
			g.gone = true
			continue
		}
		for n := i; n <= j; n++ {
			sg := &g.segs[n]
			sg.s, sg.e = min(max(sg.s, k0), k1), min(max(sg.e, k0), k1)
		}
		if i > 0 {
			g.ends[0] = g.joins[i-1]
		}
		if j+1 < len(g.segs) {
			g.ends[1] = g.joins[j]
		}
		g.segs, g.joins = g.segs[i:j+1], g.joins[i:j]
		first, last := &g.segs[0], &g.segs[len(g.segs)-1]
		if e := g.ends[0]; e != nil && suppressed(e) && !math.IsInf(x0, 0) {
			if g.ends[0] = nil; !g.short {
				first.s = x0
			}
		}
		if e := g.ends[1]; e != nil && suppressed(e) && !math.IsInf(x1, 0) {
			if g.ends[1] = nil; !g.short {
				last.e = x1
			}
		}
	}
}

// keepHeight lets the gaps down a flex container of a definite height
// that reach its end in its last piece go on by what the breaks before
// truncated, as the container keeps its height in browsers, though its
// content moves up.
func keepHeight(lines []*gapLine, frags []colFrag, size float64) {
	lost := 0.0
	for _, f := range frags {
		if !math.IsInf(f.brk, 1) && f.brk > f.bottom {
			lost += f.brk - f.bottom
		}
	}
	if lost <= mcEps {
		return
	}
	for _, g := range lines {
		if !g.vert || g.gone || g.rev || len(g.segs) == 0 {
			continue
		}
		if last := &g.segs[len(g.segs)-1]; math.Abs(last.e-size) <= mcEps && g.ends[1] == nil {
			last.e += lost
		}
	}
}

// gapLines returns the gaps between the tracks of a grid whose content
// box is r.
func (g *gridLayout) gapLines(r Rect) []*gapLine {
	// The tracks that are not collapsed, per physical axis.
	var kept [2][]int
	for axis := range 2 {
		for i, t := range g.ax[axis].tracks {
			if !t.collapsed {
				kept[axis] = append(kept[axis], i)
			}
		}
	}
	var items []*gridItem
	for _, it := range g.items {
		if it.src == nil && !it.hollow {
			items = append(items, it)
		}
	}
	// covers tells that an item covers the tracks from lo to hi (the
	// indices of the tracks, both included) in axis and k in the other.
	covers := func(axis, lo, hi, k int) bool {
		for _, it := range items {
			if it.lo[axis] <= lo && it.hi[axis] > hi && it.lo[1-axis] <= k && it.hi[1-axis] > k {
				return true
			}
		}
		return false
	}
	// spans tells that an item covers track k of axis and spans the
	// cross tracks k0 to k1.
	spans := func(axis, k, k0, k1 int) bool {
		for _, it := range items {
			if it.lo[axis] <= k && it.hi[axis] > k && it.lo[1-axis] <= k0 && it.hi[1-axis] > k1 {
				return true
			}
		}
		return false
	}
	size := [2]float64{r.W, r.H}
	origin := [2]float64{r.X, r.Y}
	var lines [2][]*gapLine // per physical axis of the tracks
	for axis := range 2 {
		a, ks := g.ax[axis], kept[axis]
		other := 1 - axis
		oa, oks := g.ax[other], kept[other]
		if len(oks) == 0 {
			continue
		}
		row := g.rowAxis[axis]
		for n := 0; n+1 < len(ks); n++ {
			i, j := ks[n], ks[n+1]
			lo, hi := a.tracks[i].pos+a.tracks[i].base, a.tracks[j].pos
			mid := (lo + hi) / 2
			if g.revAxis[axis] {
				mid = size[axis] - mid
			}
			gl := &gapLine{row: row, vert: axis == 0, pos: origin[axis] + mid, w: hi - lo, idx: n,
				rev: g.revAxis[other], size: size[other], off: origin[other]}
			for m, k := range oks {
				t := oa.tracks[k]
				gl.segs = append(gl.segs, gapSegment{s: t.pos, e: t.pos + t.base,
					split: covers(axis, i, j, k),
					occ:   [2]bool{covers(axis, i, i, k), covers(axis, j, j, k)}})
				if m+1 < len(oks) {
					k1 := oks[m+1]
					s0, s1 := spans(axis, i, k, k1), spans(axis, j, k, k1)
					gl.joins = append(gl.joins, &gapJoin{w: oa.tracks[k1].pos - (t.pos + t.base),
						lo: lo, hi: hi, flanked: s0 && s1})
				}
			}
			lines[axis] = append(lines[axis], gl)
		}
	}
	// The crossing gaps of each junction.
	for axis := range 2 {
		for _, gl := range lines[axis] {
			for m, j := range gl.joins {
				if m < len(lines[1-axis]) {
					j.crosses = []*gapLine{lines[1-axis][m]}
				}
			}
		}
	}
	return append(lines[0], lines[1]...)
}

// flexGaps is what the layout of a flex container leaves for its gap
// decorations: its lines and the main-axis extents of their items, in
// the order of placement and in logical positions: from the main-start
// and cross-start edges.
type flexGaps struct {
	row               bool // the main axis is horizontal
	mainRow           bool // the gaps between items are row gaps
	mainRev, crossRev bool // main-start and cross-start are on the right or at the bottom
	dirRev, wrapRev   bool // flex-direction and flex-wrap are reversed
	mainSize          float64
	crossSize         float64
	lines             []flexGapLine
}

type flexGapLine struct {
	pos, cross float64      // where the line is in the cross axis
	items      [][2]float64 // where its items are in the main axis
	ys         [][2]float64 // in a row, the tops and bottoms of the items in the content box
	boxes      []*Box
}

// gapLines returns the gaps of a flex container whose content box is r:
// those between the items of each line, and those between the lines.
// Along a gap, positions go from the start side that the writing mode
// gives it, which the reversals of flex-direction and flex-wrap do not
// change.
func (f *flexGaps) gapLines(r Rect) []*gapLine {
	mainO, crossO := r.X, r.Y
	if !f.row {
		mainO, crossO = r.Y, r.X
	}
	phys := func(x, size float64, rev bool) float64 {
		if rev {
			return size - x
		}
		return x
	}
	// The positions along the axes from their start sides in the
	// writing mode, and whether those are on the right or at the bottom.
	along := func(lo, hi, size float64, rev bool) (float64, float64) {
		if rev {
			return size - hi, size - lo
		}
		return lo, hi
	}
	alongMain := func(lo, hi float64) (float64, float64) { return along(lo, hi, f.mainSize, f.dirRev) }
	alongCross := func(lo, hi float64) (float64, float64) { return along(lo, hi, f.crossSize, f.wrapRev) }
	mainWM := f.mainRev != f.dirRev
	crossWM := f.crossRev != f.wrapRev
	var mainGaps [][]*gapLine // per line
	var crossGaps []*gapLine  // between the lines
	idx := 0
	for li, ln := range f.lines {
		var gs []*gapLine
		for i := 0; i+1 < len(ln.items); i++ {
			lo, hi := ln.items[i][1], ln.items[i+1][0]
			g := &gapLine{row: f.mainRow, vert: f.row, pos: mainO + phys((lo+hi)/2, f.mainSize, f.mainRev), w: hi - lo, idx: idx,
				rev: crossWM, size: f.crossSize, off: crossO, short: true}
			idx++
			s, e := alongCross(ln.pos, ln.pos+ln.cross)
			g.segs = []gapSegment{{s: s, e: e}}
			k := i + 1
			if f.mainRev {
				k = i
			}
			if len(ln.ys) == len(ln.items) {
				g.item = &[2]float64{r.Y + ln.ys[k][0], r.Y + ln.ys[k][1]}
			}
			if !f.row && k < len(ln.boxes) && ln.boxes[k].gapTop {
				// The columns pushed the content of the item below it
				// to the next column: it is the last content before
				// the break.
				g.pushed = true
			}
			gs = append(gs, g)
		}
		mainGaps = append(mainGaps, gs)
		if li+1 < len(f.lines) {
			nx := f.lines[li+1]
			lo, hi := ln.pos+ln.cross, nx.pos
			g := &gapLine{row: !f.mainRow, vert: !f.row, pos: crossO + phys((lo+hi)/2, f.crossSize, f.crossRev), w: hi - lo, idx: li,
				rev: mainWM, size: f.mainSize, off: mainO}
			crossGaps = append(crossGaps, g)
		}
	}
	// The gaps between items end at the gaps between the lines, which
	// meet them along the extent of the gap between the items.
	for li, gs := range mainGaps {
		ln := f.lines[li]
		for i, g := range gs {
			lo, hi := alongMain(ln.items[i][1], ln.items[i+1][0])
			var ends [2]*gapJoin
			if li > 0 {
				p := f.lines[li-1]
				ends[0] = &gapJoin{w: ln.pos - (p.pos + p.cross), crosses: []*gapLine{crossGaps[li-1]}, lo: lo, hi: hi}
			}
			if li+1 < len(f.lines) {
				ends[1] = &gapJoin{w: f.lines[li+1].pos - (ln.pos + ln.cross), crosses: []*gapLine{crossGaps[li]}, lo: lo, hi: hi}
			}
			if f.wrapRev {
				ends[0], ends[1] = ends[1], ends[0]
			}
			g.ends = ends
		}
	}
	// The gaps between lines are crossed by those between the items of
	// the lines on either side.
	for li, cg := range crossGaps {
		type iv struct {
			lo, hi float64
			gs     []*gapLine
		}
		var ivs []iv
		for _, l := range []int{li, li + 1} {
			ln := f.lines[l]
			for i := 0; i+1 < len(ln.items); i++ {
				lo, hi := alongMain(ln.items[i][1], ln.items[i+1][0])
				ivs = append(ivs, iv{lo, hi, []*gapLine{mainGaps[l][i]}})
			}
		}
		slices.SortFunc(ivs, func(a, b iv) int { return cmpF(a.lo, b.lo) })
		var merged []iv
		for _, v := range ivs {
			if n := len(merged); n > 0 && v.lo <= merged[n-1].hi+0.01 {
				merged[n-1].hi = max(merged[n-1].hi, v.hi)
				merged[n-1].gs = append(merged[n-1].gs, v.gs...)
				continue
			}
			merged = append(merged, v)
		}
		ln, nx := f.lines[li], f.lines[li+1]
		lo, hi := alongCross(ln.pos+ln.cross, nx.pos)
		p := 0.0
		for _, m := range merged {
			cg.segs = append(cg.segs, gapSegment{s: p, e: max(p, m.lo)})
			cg.joins = append(cg.joins, &gapJoin{w: m.hi - m.lo, crosses: m.gs, lo: lo, hi: hi, abut: true})
			p = m.hi
		}
		cg.segs = append(cg.segs, gapSegment{s: p, e: max(p, f.mainSize)})
	}
	out := crossGaps
	for _, gs := range mainGaps {
		out = append(out, gs...)
	}
	return out
}

func cmpF(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
