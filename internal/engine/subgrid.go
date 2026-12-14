package engine

import (
	"slices"
)

// Subgrids, after §9 of CSS Grid Layout Level 2: a grid item that is a
// grid container with grid-template-columns or -rows: subgrid takes the
// tracks it spans in that axis from its parent grid, and its items take
// part in the sizing of those tracks.

// subgridInfo is what the placement in its parent grid tells a subgrid.
type subgridInfo struct {
	axes  [2]bool              // the subgridded axes
	span  [2]int               // the tracks it spans in them
	names [2]map[string][]int  // the explicit line names of the parent, by the lines of the subgrid
	areas [2]map[string][2]int // the named areas of the parent that overlap it, clamped to it
	defs  [2][]gridTrack       // the sizing functions of the tracks of the parent
	gap   [2]float64           // the gaps of the parent
	prev  [2]bool              // the tracks of the parent run the other way in an axis, see gridRev
	rev   [2]bool              // the tracks of the subgrid run the other way than those of the parent
	// The layout of the parent and the item of the subgrid in it, that
	// last laid it out.
	pg  *gridLayout
	pit *gridItem
}

// subgridAxes tells in which physical axes a grid item can be a subgrid,
// and returns its track lists. A box that establishes an independent
// formatting context is not a subgrid.
func subgridAxes(k *Box) (axes [2]bool, tls [2]trackList) {
	st := k.st
	if k.kind != kGrid || st.ContainPaint || st.Cols.containLayout || st.containerType != 0 || st.outOfFlow() {
		return axes, tls
	}
	u := st.units()
	for ax, spec := range []string{st.Grid.Cols, st.Grid.Rows} {
		tl, ok := parseTrackList(spec, u)
		if ok && tl.subgrid {
			axes[logical(k, ax)], tls[logical(k, ax)] = true, tl
		}
	}
	return axes, tls
}

// autoSpan returns the span of a subgrid with an automatic span: the
// number of tracks its line names give, at least one.
func autoSpan(tl trackList) int {
	return max(1, len(tl.lineNames(-1))-1)
}

// isSub tells that the axis of the item is subgridded.
func (it *gridItem) isSub(axis int) bool {
	return it.sub != nil && it.b.sg != nil && it.b.sg.axes[axis]
}

// setupSubgrids tells the items that are subgrids what they inherit,
// once they are placed, and builds their layouts for the sizing of the
// tracks.
func (g *gridLayout) setupSubgrids() {
	for _, it := range g.items {
		k := it.b
		k.sg = nil
		axes, _ := subgridAxes(k)
		if !axes[0] && !axes[1] {
			continue
		}
		sg := &subgridInfo{axes: axes, pg: g, pit: it}
		for ax := range 2 {
			sg.prev[ax] = g.rev(ax)
			sg.rev[ax] = gridRev(k, ax) != g.rev(ax)
		}
		for ax := range 2 {
			if !axes[ax] {
				continue
			}
			a := g.ax[ax]
			lo, hi := it.lo[ax], it.hi[ax]
			n := hi - lo
			rev := sg.rev[ax]
			line := func(x int) int {
				if rev {
					return n - (x - lo)
				}
				return x - lo
			}
			sg.span[ax] = n
			sg.gap[ax] = a.gap
			for _, t := range a.tracks[lo:hi] {
				sg.defs[ax] = append(sg.defs[ax], t.def)
			}
			if rev {
				slices.Reverse(sg.defs[ax])
			}
			sg.names[ax] = map[string][]int{}
			for name, lines := range a.explNames {
				for _, x := range lines {
					if x += a.offset; x >= lo && x <= hi {
						addLine(sg.names[ax], name, line(x))
					}
				}
			}
			sg.areas[ax] = map[string][2]int{}
			for name, rs := range a.areaLines {
				for _, r := range rs {
					s, e := r[0]+a.offset, r[1]+a.offset
					if s < hi && e > lo {
						s, e = line(max(s, lo)), line(min(e, hi))
						sg.areas[ax][name] = [2]int{min(s, e), max(s, e)}
					}
				}
			}
		}
		k.sg = sg
		it.sub = g.l.newGridLayout(k, g.l.gridKids(k, false), -1, -1)
	}
}

// buildSizing makes the lists of the items that size the tracks of each
// axis: the items of subgrids in their subgridded axes take the place of
// the subgrids (§12.1).
func (g *gridLayout) buildSizing() {
	for ax := range 2 {
		g.sizing[ax] = nil
		for _, it := range g.items {
			if it.isSub(ax) {
				g.sizing[ax] = append(g.sizing[ax], g.proxies(it, ax)...)
			} else {
				g.sizing[ax] = append(g.sizing[ax], it)
			}
		}
	}
}

// subEdges returns the margin, border and padding of a subgrid at the
// start and end of an axis, the start being on the right or at the bottom
// with rev.
func subEdges(k *Box, axis int, rev bool) (float64, float64) {
	s, e := k.m[3]+k.b[3]+k.p[3], k.m[1]+k.b[1]+k.p[1]
	if axis == 1 {
		s, e = k.m[0]+k.b[0]+k.p[0], k.m[2]+k.b[2]+k.p[2]
	}
	if rev {
		s, e = e, s
	}
	return s, e
}

// proxies returns the items of the subgrid of an item that size the
// tracks of an axis, as items of this grid: in its tracks, with the
// margin, border and padding of the subgrid at its edges and half the
// difference of the gaps between them as extra margins (§9).
func (g *gridLayout) proxies(it *gridItem, axis int) []*gridItem {
	s := it.sub
	k := it.b
	g.l.resolveEdges(k, max(0, g.c.w))
	ms, me := subEdges(k, axis, k.sg.prev[axis])
	n := it.hi[axis] - it.lo[axis]
	d := (s.ax[axis].gap - g.ax[axis].gap) / 2
	rev := k.sg.rev[axis]
	var out []*gridItem
	add := func(sp *gridItem, lo, hi int) {
		p := &gridItem{b: sp.b, src: sp, own: s, ext: sp.ext, hollow: sp.hollow}
		switch {
		case sp.hollow:
			p.src, p.own = nil, nil
		case sp.src != nil:
			p.src, p.own = sp.src, sp.own
		}
		if rev {
			// The lines of the subgrid run the other way.
			lo, hi = n-hi, n-lo
			p.ext[axis][0], p.ext[axis][1] = p.ext[axis][1], p.ext[axis][0]
		}
		p.lo[axis], p.hi[axis] = lo+it.lo[axis], hi+it.lo[axis]
		p.lo[1-axis], p.hi[1-axis] = sp.lo[1-axis], sp.hi[1-axis]
		p.gext = sp.gext
		if lo == 0 {
			p.ext[axis][0] += ms
		} else {
			p.ext[axis][0] += d
			p.gext[axis] += d
		}
		if hi == n {
			p.ext[axis][1] += me
		} else {
			p.ext[axis][1] += d
			p.gext[axis] += d
		}
		out = append(out, p)
	}
	first, last := n, 0
	for _, sp := range s.sizing[axis] {
		add(sp, sp.lo[axis], sp.hi[axis])
		first, last = min(first, sp.lo[axis]), max(last, sp.hi[axis])
	}
	if len(out) == 0 && n == 1 {
		// An empty subgrid still has its margin, border and padding.
		add(&gridItem{b: k, hollow: true}, 0, n)
		return out
	}
	// Empty tracks at the edges take the margin, border and padding there,
	// without the difference of the gaps as there is no item to keep it
	// from.
	edge := func(lo, hi, end int, m float64) {
		add(&gridItem{b: k, hollow: true}, lo, hi)
		p := out[len(out)-1]
		p.ext[axis], p.gext[axis] = [2]float64{}, 0
		p.ext[axis][end] = m
	}
	// at returns the track of the subgrid that is track i of those it
	// spans.
	at := func(i int) int {
		if rev {
			return n - 1 - i
		}
		return i
	}
	lead, trail := first, n-last
	if rev {
		lead, trail = trail, lead
	}
	if lead > 0 && ms != 0 {
		edge(at(0), at(0)+1, 0, ms)
	}
	if trail > 0 && me != 0 {
		edge(at(n-1), at(n-1)+1, 1, me)
	}
	return out
}

// extra returns the extra margins of a proxy in an axis.
func (it *gridItem) extra(axis int) float64 { return it.ext[axis][0] + it.ext[axis][1] }

// outer returns a contribution of a proxy in an axis from that of its
// item, v: with the extra margins for the gaps, which do not make it
// negative, and those for the edges of its subgrids.
func (it *gridItem) outer(axis int, v float64) float64 {
	return max(0, v+it.gext[axis]) + it.extra(axis) - it.gext[axis]
}

// deriveTracks sets the tracks of a subgridded axis from those of the
// parent grid, which are positioned: the gaps of the subgrid center on
// those of the parent, and its margin, border and padding take room
// from its first and last tracks.
func (g *gridLayout) deriveTracks(axis int) {
	sg := g.c.sg
	pg, pit := sg.pg, sg.pit
	pa, a := pg.ax[axis], g.ax[axis]
	ms, me := subEdges(g.c, axis, sg.prev[axis])
	d := (pa.gap - a.gap) / 2
	lo, hi := pit.lo[axis], pit.hi[axis]
	x0, x1 := pg.edges(axis, lo, hi)
	rev := sg.rev[axis]
	for i, t := range a.tracks {
		j := lo + i
		if rev {
			j = hi - 1 - i
		}
		if j >= len(pa.tracks) {
			t.pos, t.base = 0, 0
			continue
		}
		pt := pa.tracks[j]
		s, e := pt.pos, pt.pos+pt.base
		if j == lo {
			s += ms
		} else {
			s -= d
		}
		if j == hi-1 {
			e -= me
		} else {
			e += d
		}
		// The base is negative when the edges or gaps of the subgrid are
		// larger than the track: its lines stay where they are.
		t.pos, t.base = s-(x0+ms), e-s
		if rev {
			// From the start of the subgrid, at the end of its area.
			t.pos = x1 - me - e
		}
		t.collapsed = pt.collapsed
		t.grow = t.base
	}
}

// subgridded tells that an axis of the container is subgridded and its
// parent layout is known.
func (g *gridLayout) subgridded(axis int) bool {
	return g.ax[axis].subgrid && g.c.sg != nil && g.c.sg.pg != nil
}

// prepareSubgrids sizes and positions the columns of the subgrids whose
// rows are subgridded, and of those inside them, for the contributions
// of their items to the rows. The columns of this grid are positioned.
func (g *gridLayout) prepareSubgrids() {
	for _, it := range g.items {
		if !it.isSub(1) {
			continue
		}
		s := it.sub
		k := it.b
		k.sg.pg, k.sg.pit = g, it
		aw := g.areaSize(it, 0)
		g.l.resolveEdges(k, aw)
		if it.isSub(0) {
			k.w = max(0, aw-k.mbpH())
			s.deriveTracks(0)
		} else {
			k.w = max(0, g.itemWidth(it, aw, -1))
			s.colContribs()
			s.sizeTracks(0, k.w, sizeDefinite, -1, -1)
			s.position(0, k.w)
		}
		s.prepareSubgrids()
	}
}

// addLine gives line x the name n, keeping the lines of each name in
// order.
func addLine(names map[string][]int, n string, x int) {
	l := names[n]
	if i, found := slices.BinarySearch(l, x); !found {
		names[n] = slices.Insert(l, i, x)
	}
}
