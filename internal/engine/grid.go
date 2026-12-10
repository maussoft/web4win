package engine

import (
	"slices"
	"sort"
	"strings"
)

// Grid layout, after CSS Grid Layout Level 2: the explicit grid, placement
// with auto-placement, and the track sizing algorithm of §11.

// maxGridLine limits the lines that placement can reach.
const maxGridLine = 10000

// gridItem is an item of a grid container while it is laid out.
type gridItem struct {
	b      *Box
	lo, hi [2]int // the lines it is between, per physical axis (see logical)
	// What it contributes to the size of its tracks, per axis, once known.
	minC, maxC, minimum [2]float64
	known               [2]bool
	asc, dsc            float64     // its first baseline from the top of its margin box, and last baseline from the bottom
	shim                float64     // the room above it (first baseline) or below it (last baseline) that aligns it
	baseline            int         // 1 for first baseline alignment in its row, 2 for last baseline
	byContent           bool        // aligned by its align-content: the shim moves its content, not the item
	sub                 *gridLayout // the layout of a subgrid, for the sizing of the tracks
	// An item of a subgrid as an item of this grid (a proxy): src is the
	// item in the layout own of its grid container, and ext the extra
	// margins at the start and end of each axis (§9).
	src    *gridItem
	own    *gridLayout
	ext    [2][2]float64
	gext   [2]float64 // the part of ext for the gaps
	hollow bool       // stands for an empty subgrid: only its extra margins count
	edge   bool       // a copy of an item stretched to an edge of a subgrid, for its margin, border and padding
}

// gTrack is a track while its size is resolved.
type gTrack struct {
	def        gridTrack
	minK, maxK int
	minV, maxV float64 // fixed minimum and maximum
	fr         float64
	fit        float64 // the limit of fit-content(), -1 for none
	base, grow float64
	infGrow    bool // infinitely growable, while sizes are distributed
	collapsed  bool // an empty track of repeat(auto-fit)
	pos        float64
}

// gridAxis is the definition of the columns or rows.
type gridAxis struct {
	explicit  []gridTrack
	auto      []gridTrack
	names     map[string][]int // the lines with each name, of the explicit grid
	fitLo     int              // the tracks of repeat(auto-fit), when fitHi > fitLo
	fitHi     int
	offset    int // the explicit grid starts at this track
	tracks    []*gTrack
	gap       float64
	subgrid   bool                // the tracks are those of the parent grid
	explNames map[string][]int    // the explicit line names, for subgrids
	areaLines map[string][][2]int // the lines around each named area
}

// gridLayout is the state of the layout of a grid container.
type gridLayout struct {
	l       *layouter
	c       *Box
	items   []*gridItem
	sizing  [2][]*gridItem // the items that size the tracks of each axis, see buildSizing
	ax      [2]*gridAxis
	dense   bool
	colFlow bool    // the auto-placement goes down (axis 1) before across
	h       float64 // the content height, once known
}

// The axes of a gridLayout are physical: 0 horizontal and 1 vertical. In
// a vertical writing mode the rows (the block axis) run horizontally and
// the columns (the inline axis) vertically.

// isVert tells that a box has a vertical writing mode that its frame
// does not lay it out in (see writing.go): it is seen as it is.
func isVert(b *Box) bool { return b.st.WritingMode != "" && (b.pst == nil || b.st == b.pst) }

// logical returns the logical axis of a box for a physical axis: 0 for
// the columns (inline axis), 1 for the rows (block axis).
func logical(b *Box, axis int) int {
	if isVert(b) {
		return 1 - axis
	}
	return axis
}

// gridRev tells that the tracks of a grid container run the other way
// in a physical axis: from the right or from the bottom.
func gridRev(b *Box, axis int) bool {
	st := b.st
	rtl := st.Direction == "rtl"
	switch {
	case !isVert(b):
		return axis == 0 && rtl
	case axis == 0:
		return st.WritingMode == "vertical-rl" || st.WritingMode == "sideways-rl"
	}
	return rtl != (st.WritingMode == "sideways-lr")
}

// rev tells that the tracks of the container run the other way in an
// axis, see gridRev.
func (g *gridLayout) rev(axis int) bool { return gridRev(g.c, axis) }

// Sizing modes of the track sizing algorithm.
const (
	sizeDefinite = iota
	sizeMinContent
	sizeMaxContent
)

// Kinds of contributions of an item.
const (
	cMinimum = iota
	cMinContent
	cMaxContent
	cLimitedMin
	cLimitedMax
)

// gridAxisDef builds the explicit grid of a physical axis (0 horizontal,
// 1 vertical) for a container whose content size in it is avail, or -1
// when that is not known, and with a minimum and maximum size (or -1).
func (l *layouter) gridAxisDef(c *Box, axis int, avail, minAvail, maxAvail float64, ga gridAreas) *gridAxis {
	st := c.st
	u := st.units()
	la := logical(c, axis)
	spec, autoSpec := st.Grid.Cols, st.Grid.AutoCols
	gapL, gapSet := st.ColGap, st.colGapSet
	areaN := ga.cols
	if la == 1 {
		spec, autoSpec = st.Grid.Rows, st.Grid.AutoRows
		gapL, gapSet = st.RowGap, st.rowGapSet
		areaN = ga.rows
	}
	a := &gridAxis{names: map[string][]int{}, areaLines: map[string][][2]int{}}
	a.gap = max(0, gapL.Resolve(max(avail, 0)))
	if gapL.IsPct() && avail < 0 {
		a.gap = max(0, gapL.Resolve(0))
	}
	sg := c.sg
	if sg != nil && !sg.axes[axis] {
		sg = nil
	}
	if sg != nil && !gapSet {
		a.gap = sg.gap[axis] // normal: the gaps of the parent
	}
	a.auto = []gridTrack{{trackFn{kind: tAuto}, trackFn{kind: tAuto}}}
	if autoSpec != "" {
		if ts, ok := parseTrackSizes(autoSpec, u); ok {
			a.auto = ts
		}
	}
	tl, _ := parseTrackList(spec, u)
	a.subgrid = sg != nil
	entries := tl.entries
	// The number of repetitions of repeat(auto-fill) and repeat(auto-fit).
	reps := 0
	var rep *autoRepeat
	for _, e := range entries {
		if e.auto != nil {
			rep = e.auto
		}
	}
	if rep != nil {
		base := avail
		if base < 0 {
			base = maxAvail
		}
		if base < 0 {
			base = minAvail
		}
		size := func(t gridTrack) float64 {
			pb := max(base, 0)
			switch {
			case t.max.kind == tLen && (!t.max.len.IsPct() || base >= 0):
				v := t.max.len.Resolve(pb)
				if t.min.kind == tLen && (!t.min.len.IsPct() || base >= 0) {
					v = max(v, t.min.len.Resolve(pb))
				}
				return v
			case t.min.kind == tLen && (!t.min.len.IsPct() || base >= 0):
				return t.min.len.Resolve(pb)
			}
			return 0
		}
		var fixed, repSize float64
		nFixed, nRep := 0, 0
		for _, e := range entries {
			if e.track != nil {
				fixed += size(*e.track)
				nFixed++
			}
		}
		for _, e := range rep.entries {
			if e.track != nil {
				repSize += size(*e.track)
				nRep++
			}
		}
		total := func(n int) float64 {
			tracks := nFixed + n*nRep
			return fixed + float64(n)*repSize + a.gap*float64(tracks-1)
		}
		reps = 1
		switch {
		case repSize+a.gap*float64(nRep) <= 0:
		case avail >= 0 || maxAvail >= 0:
			limit := avail
			if limit < 0 {
				limit = maxAvail
			}
			for reps < maxGridLine && total(reps+1) <= limit+0.001 {
				reps++
			}
		case minAvail >= 0:
			for reps < maxGridLine && total(reps) < minAvail-0.001 {
				reps++
			}
		}
	}
	// Expand the entries into tracks and the names of the lines.
	addNames := func(names []string) {
		line := len(a.explicit)
		for _, n := range names {
			if l := a.names[n]; len(l) == 0 || l[len(l)-1] != line {
				a.names[n] = append(l, line)
			}
		}
	}
	for _, e := range entries {
		switch {
		case e.names != nil:
			addNames(e.names)
		case e.track != nil:
			a.explicit = append(a.explicit, *e.track)
		case e.auto != nil:
			a.fitLo = len(a.explicit)
			for range reps {
				for _, f := range e.auto.entries {
					if f.names != nil {
						addNames(f.names)
					} else {
						a.explicit = append(a.explicit, *f.track)
					}
				}
			}
			if e.auto.fit {
				a.fitHi = len(a.explicit)
			} else {
				a.fitLo = 0
			}
		}
	}
	// Areas add rows and columns that take their size from grid-auto-*.
	for i := len(a.explicit); i < areaN; i++ {
		a.explicit = append(a.explicit, a.auto[(i-len(a.explicit))%len(a.auto)])
	}
	if sg != nil {
		// A subgrid has the tracks it spans, with the names of their
		// lines in the parent and its own.
		n := sg.span[axis]
		a.explicit = sg.defs[axis]
		a.names = map[string][]int{}
		for name, lines := range sg.names[axis] {
			a.names[name] = slices.Clone(lines)
		}
		for i, names := range tl.lineNames(n) {
			if i > n {
				break
			}
			for _, name := range names {
				addLine(a.names, name, i)
			}
		}
		for name, r := range sg.areas[axis] {
			a.areaLines[name] = [][2]int{r}
		}
	} else if tl.subgrid {
		a.explicit = nil // not a subgrid: none
	}
	a.explNames = map[string][]int{}
	for name, lines := range a.names {
		a.explNames[name] = slices.Clone(lines)
	}
	for n, r := range ga.areas {
		s, e := r[1], r[3]
		if la == 1 {
			s, e = r[0], r[2]
		}
		if sg != nil {
			// The lines of a subgrid are only those it spans.
			s, e = min(s, sg.span[axis]), min(e, sg.span[axis])
		}
		a.areaLines[n] = append(a.areaLines[n], [2]int{s, e})
	}
	// Areas name the lines around them, after the other names.
	var areaNames []string
	for n := range a.areaLines {
		areaNames = append(areaNames, n)
	}
	sort.Strings(areaNames)
	for _, n := range areaNames {
		for _, r := range a.areaLines[n] {
			addLine(a.names, n+"-start", r[0])
			addLine(a.names, n+"-end", r[1])
		}
	}
	return a
}

// lineOf resolves a line that is not a span to its index, where 0 is the
// first line of the explicit grid. start tells that it is a start line.
func (a *gridAxis) lineOf(p gridPos, start bool) int {
	nLines := len(a.explicit) + 1
	if p.name == "" {
		if p.n > 0 {
			return p.n - 1
		}
		return nLines + p.n
	}
	n := p.n
	if n == 0 {
		suffix := "-end"
		if start {
			suffix = "-start"
		}
		if l := a.names[p.name+suffix]; len(l) > 0 {
			return l[0]
		}
		n = 1
	}
	list := a.names[p.name]
	if n > 0 {
		if n <= len(list) {
			return list[n-1]
		}
		// Lines past the explicit grid all have the name.
		return nLines - 1 + n - len(list)
	}
	if -n <= len(list) {
		return list[len(list)+n]
	}
	return -(-n - len(list))
}

// spanFrom resolves a span from line s, forward or backward.
func (a *gridAxis) spanFrom(s int, p gridPos, forward bool) int {
	n := max(1, p.n)
	if p.name == "" {
		if forward {
			return s + n
		}
		return s - n
	}
	list := a.names[p.name]
	nLines := len(a.explicit) + 1
	cnt := 0
	if forward {
		for _, x := range list {
			if x > s {
				if cnt++; cnt == n {
					return x
				}
			}
		}
		return max(s, nLines-1) + n - cnt
	}
	for i := len(list) - 1; i >= 0; i-- {
		if list[i] < s {
			if cnt++; cnt == n {
				return list[i]
			}
		}
	}
	return min(s, 0) - (n - cnt)
}

// place resolves the placement of an item in an axis: its lines when they
// are definite, or else the span it needs.
func (a *gridAxis) place(start, end gridPos, autoSpan int) (lo, hi int, definite bool, span int) {
	if start.span && end.span {
		end = gridPos{auto: true}
	}
	sDef := !start.auto && !start.span
	eDef := !end.auto && !end.span
	clamp := func(v int) int { return max(-maxGridLine, min(v, maxGridLine)) }
	switch {
	case sDef && eDef:
		lo, hi = a.lineOf(start, true), a.lineOf(end, false)
		if lo > hi {
			lo, hi = hi, lo
		}
		if lo == hi {
			hi = lo + 1
		}
	case sDef:
		lo = a.lineOf(start, true)
		if end.span {
			hi = a.spanFrom(lo, end, true)
		} else {
			hi = lo + autoSpan
		}
	case eDef:
		hi = a.lineOf(end, false)
		if start.span {
			lo = a.spanFrom(hi, start, false)
		} else {
			lo = hi - autoSpan
		}
	default:
		span = autoSpan
		if start.span && start.name == "" {
			span = start.n
		} else if end.span && end.name == "" {
			span = end.n
		}
		return 0, 0, false, max(1, min(span, maxGridLine))
	}
	lo, hi = clamp(lo), clamp(hi)
	if hi <= lo {
		hi = lo + 1
	}
	return lo, hi, true, hi - lo
}

// clamp clamps a grid area to the explicit grid of a subgrid (§9).
func (a *gridAxis) clamp(lo, hi int) (int, int) {
	n := len(a.explicit)
	switch {
	case hi <= 0:
		return 0, 1
	case lo >= n:
		return n - 1, n
	}
	return max(lo, 0), min(hi, n)
}

// itemPos returns the placement properties of an item in a physical axis
// of the grid.
func (g *gridLayout) itemPos(k *Box, axis int) (gridPos, gridPos) {
	s, e := k.st.Grid.ColStart, k.st.Grid.ColEnd
	if logical(g.c, axis) == 1 {
		s, e = k.st.Grid.RowStart, k.st.Grid.RowEnd
	}
	ps, ok := parseGridPos(s)
	if s == "" || !ok {
		ps = gridPos{auto: true}
	}
	pe, ok := parseGridPos(e)
	if e == "" || !ok {
		pe = gridPos{auto: true}
	}
	return ps, pe
}

// newGridLayout builds the grid of a container and places its items, for
// content sizes w and h, or -1 when not known.
func (l *layouter) newGridLayout(c *Box, kids []*Box, w, h float64) *gridLayout {
	st := c.st
	g := &gridLayout{l: l, c: c}
	ga, _ := parseAreas(st.Grid.Areas)
	if st.Grid.Areas == "" {
		ga = gridAreas{}
	}
	minW, maxW, minH, maxH := -1.0, -1.0, -1.0, -1.0
	if w < 0 {
		cbW := l.intrPctBase(c)
		if !st.MaxWidth.Auto && (!st.MaxWidth.IsPct() || cbW > 0) {
			maxW = c.contentWidth(st.MaxWidth, max(cbW, 0))
		}
		if !st.MinWidth.Auto && (!st.MinWidth.IsPct() || cbW > 0) {
			minW = c.contentWidth(st.MinWidth, max(cbW, 0))
		}
		// Through aspect-ratio, min-height and max-height limit the
		// width too.
		if r := st.AspectRatio; r > 0 {
			ph := pctBaseHeight(c)
			if minW < 0 && !st.MinHeight.Auto && (!st.MinHeight.IsPct() || ph >= 0) {
				minW = c.contentHeight(st.MinHeight, ph) * r
			}
			if maxW < 0 && !st.MaxHeight.Auto && (!st.MaxHeight.IsPct() || ph >= 0) {
				maxW = c.contentHeight(st.MaxHeight, ph) * r
			}
		}
	}
	if h < 0 {
		ph := c.parentHeight()
		if !st.MaxHeight.Auto && (!st.MaxHeight.IsPct() || ph >= 0) {
			maxH = c.contentHeight(st.MaxHeight, ph)
		}
		if !st.MinHeight.Auto && (!st.MinHeight.IsPct() || ph >= 0) {
			minH = c.contentHeight(st.MinHeight, ph)
		}
	}
	g.ax[0] = l.gridAxisDef(c, 0, w, minW, maxW, ga)
	g.ax[1] = l.gridAxisDef(c, 1, h, minH, maxH, ga)
	flow := strings.Fields(st.Grid.AutoFlow)
	g.colFlow = (len(flow) > 0 && flow[0] == "column") != isVert(c)
	g.dense = strings.Contains(st.Grid.AutoFlow, "dense")
	g.place(kids)
	g.setupSubgrids()
	g.buildSizing()
	return g
}

// pctBaseHeight returns the height that percentage heights of b resolve
// against, or -1, also when its parent is not laid out yet, as when the
// intrinsic size of b is asked for first.
func pctBaseHeight(b *Box) float64 {
	p := b.parent
	if p == nil || b.outOfFlow() {
		return b.parentHeight()
	}
	if p.cssHeight >= 0 || p.kind != kBlock {
		return p.cssHeight
	}
	return p.definiteHeight(pctBaseHeight(p))
}

// place places the items in the grid, by §8.5 of the specification.
func (g *gridLayout) place(kids []*Box) {
	major, minor := 1, 0 // rows, then columns
	if g.colFlow {
		major, minor = 0, 1
	}
	type pending struct {
		it   *gridItem
		def  [2]bool
		span [2]int
	}
	var all []*pending
	for _, k := range kids {
		it := &gridItem{b: k}
		p := &pending{it: it}
		axes, tls := subgridAxes(k)
		for ax := range 2 {
			s, e := g.itemPos(k, ax)
			as := 1
			if axes[ax] {
				as = autoSpan(tls[ax])
			}
			lo, hi, def, span := g.ax[ax].place(s, e, as)
			if a := g.ax[ax]; a.subgrid {
				// A subgrid has no implicit tracks: the areas are clamped
				// to its explicit grid.
				lo, hi = a.clamp(lo, hi)
				span = min(span, len(a.explicit))
			}
			it.lo[ax], it.hi[ax], p.def[ax], p.span[ax] = lo, hi, def, span
		}
		g.items = append(g.items, it)
		all = append(all, p)
	}
	occupied := map[[2]int]bool{}
	occupy := func(it *gridItem) {
		for i := it.lo[0]; i < it.hi[0]; i++ {
			for j := it.lo[1]; j < it.hi[1]; j++ {
				occupied[[2]int{i, j}] = true
			}
		}
	}
	free := func(lo, hi [2]int) bool {
		for i := lo[0]; i < hi[0]; i++ {
			for j := lo[1]; j < hi[1]; j++ {
				if occupied[[2]int{i, j}] {
					return false
				}
			}
		}
		return true
	}
	// The bounds of the grid so far.
	var lo, hi [2]int
	for ax := range 2 {
		hi[ax] = len(g.ax[ax].explicit)
	}
	for _, p := range all {
		for ax := range 2 {
			if p.def[ax] {
				lo[ax] = min(lo[ax], p.it.lo[ax])
				hi[ax] = max(hi[ax], p.it.hi[ax])
			}
		}
	}
	// 1. Items with a definite position in both axes.
	for _, p := range all {
		if p.def[0] && p.def[1] {
			occupy(p.it)
		}
	}
	// 2. Items locked to a row (or column, in a column flow).
	cursors := map[int]int{}
	for _, p := range all {
		if !p.def[major] || p.def[minor] {
			continue
		}
		it := p.it
		m := lo[minor]
		if c, ok := cursors[it.lo[major]]; ok && !g.dense {
			m = c
		}
		for {
			var a, b [2]int
			a[major], b[major] = it.lo[major], it.hi[major]
			a[minor], b[minor] = m, m+p.span[minor]
			if free(a, b) || m > maxGridLine {
				break
			}
			m++
		}
		it.lo[minor], it.hi[minor] = m, m+p.span[minor]
		p.def[minor] = true
		occupy(it)
		cursors[it.lo[major]] = it.hi[minor]
		hi[minor] = max(hi[minor], it.hi[minor])
	}
	// 3. The columns of the implicit grid fit the widest auto item.
	for _, p := range all {
		if !p.def[minor] {
			hi[minor] = max(hi[minor], lo[minor]+p.span[minor])
		}
	}
	// 4. The other items.
	curM, curm := lo[major], lo[minor]
	for _, p := range all {
		if p.def[major] && p.def[minor] {
			continue
		}
		it := p.it
		if p.def[minor] {
			// A definite column, an auto row.
			if g.dense {
				curM = lo[major]
			} else if it.lo[minor] < curm {
				curM++
			}
			curm = it.lo[minor]
			for {
				var a, b [2]int
				a[major], b[major] = curM, curM+p.span[major]
				a[minor], b[minor] = it.lo[minor], it.hi[minor]
				if free(a, b) || curM > maxGridLine {
					break
				}
				curM++
			}
			it.lo[major], it.hi[major] = curM, curM+p.span[major]
		} else {
			if g.dense {
				curM, curm = lo[major], lo[minor]
			}
			for {
				if curm+p.span[minor] > hi[minor] {
					curM++
					curm = lo[minor]
					continue
				}
				var a, b [2]int
				a[major], b[major] = curM, curM+p.span[major]
				a[minor], b[minor] = curm, curm+p.span[minor]
				if free(a, b) || curM > maxGridLine {
					break
				}
				curm++
			}
			it.lo[major], it.hi[major] = curM, curM+p.span[major]
			it.lo[minor], it.hi[minor] = curm, curm+p.span[minor]
		}
		occupy(it)
		hi[major] = max(hi[major], it.hi[major])
		hi[minor] = max(hi[minor], it.hi[minor])
	}
	// The tracks: the implicit ones before and after the explicit grid
	// take their sizes from grid-auto-rows and -columns.
	for ax := range 2 {
		a := g.ax[ax]
		if a.subgrid {
			// Auto-placed items too stay in the explicit grid.
			for _, it := range g.items {
				it.lo[ax], it.hi[ax] = a.clamp(it.lo[ax], it.hi[ax])
			}
			lo[ax], hi[ax] = 0, len(a.explicit)
		}
		for _, it := range g.items {
			lo[ax] = min(lo[ax], it.lo[ax])
			hi[ax] = max(hi[ax], it.hi[ax])
		}
		a.offset = -lo[ax]
		n := hi[ax] - lo[ax]
		a.tracks = make([]*gTrack, n)
		for i := range n {
			j := i - a.offset
			var t gridTrack
			switch {
			case j >= 0 && j < len(a.explicit):
				t = a.explicit[j]
			case j >= len(a.explicit):
				t = a.auto[(j-len(a.explicit))%len(a.auto)]
			default:
				L := len(a.auto)
				t = a.auto[((j%L)+L)%L]
			}
			a.tracks[i] = &gTrack{def: t, fit: -1}
			tr := a.tracks[i]
			if a.fitHi > a.fitLo && j >= a.fitLo && j < a.fitHi {
				tr.collapsed = true
			}
		}
		for _, it := range g.items {
			it.lo[ax] += a.offset
			it.hi[ax] += a.offset
			for i := it.lo[ax]; i < it.hi[ax]; i++ {
				a.tracks[i].collapsed = false
			}
		}
	}
}
