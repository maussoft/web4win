package engine

import "math"

// The planes of a 3D space are painted from the back to the front, as the
// viewer sees them. Planes that go through each other, or that overlap in
// a circle, are cut where they cross.

// maxPlanes is how many planes are put in order; more are painted as they
// come.
const maxPlanes = 500

// A facet is a part of a plane in view.
type facet struct {
	pl    *plane3D
	order int
	pts   []Point // in the plane
	cut   bool    // it is not all of the plane
	seen  []Point // as the viewer sees it
	// The depth of what is seen at x, y is depth[0]*x + depth[1]*y +
	// depth[2], more nearer to the viewer.
	depth [3]float64
	edge  bool // it is seen from the side: there is nothing to see
}

// newFacet returns the part pts of the plane pl.
func newFacet(pl *plane3D, order int, pts []Point) facet {
	f := facet{pl: pl, order: order, pts: pts}
	h := pl.m.flat()
	for _, q := range pts {
		x, y, _ := h.apply(q.X, q.Y)
		f.seen = append(f.seen, Point{x, y})
	}
	if math.Abs(area(f.seen)) < 1e-3 {
		f.edge = true
		return f
	}
	// The depth over w is linear in what is seen: it is that of the row
	// of the depth of the matrix, as a function of x/w and y/w.
	inv, ok := h.invert()
	if !ok {
		f.edge = true
		return f
	}
	z := [3]float64{pl.m[2][0], pl.m[2][1], pl.m[2][3]}
	for j := range 3 {
		for i := range 3 {
			f.depth[j] += z[i] * inv[i][j]
		}
	}
	return f
}

func (f *facet) at(q Point) float64 { return f.depth[0]*q.X + f.depth[1]*q.Y + f.depth[2] }

// area returns the area of a polygon, with a sign for its direction.
func area(ps []Point) float64 {
	a := 0.0
	for i, p := range ps {
		q := ps[(i+1)%len(ps)]
		a += p.X*q.Y - q.X*p.Y
	}
	return a / 2
}

// common returns the part of the convex polygon a that is in b.
func common(a, b []Point) []Point {
	if area(b) < 0 {
		r := make([]Point, len(b))
		for i, q := range b {
			r[len(b)-1-i] = q
		}
		b = r
	}
	for i, p := range b {
		q := b[(i+1)%len(b)]
		a = cutPolygon(a, func(r Point) float64 { return (q.X-p.X)*(r.Y-p.Y) - (q.Y-p.Y)*(r.X-p.X) })
		if len(a) < 3 {
			return nil
		}
	}
	return a
}

// sameDepth is how far two planes can be apart that are taken for one.
const sameDepth = 0.01

// compare tells which of a and b is in front where both are seen: 1 for
// a, -1 for b, 0 for neither, as they are in the same plane or not over
// each other; crossing when that is not the same everywhere.
func compare(a, b *facet) (front int, crossing bool) {
	if a.edge || b.edge {
		return 0, false
	}
	ps := common(a.seen, b.seen)
	if len(ps) < 3 || math.Abs(area(ps)) < 0.5 {
		return 0, false
	}
	lo, hi := 0.0, 0.0
	for _, q := range ps {
		d := a.at(q) - b.at(q)
		lo, hi = min(lo, d), max(hi, d)
	}
	switch {
	case lo < -sameDepth && hi > sameDepth:
		return 0, true
	case hi > sameDepth:
		return 1, false
	case lo < -sameDepth:
		return -1, false
	}
	return 0, false
}

// sortPlanes returns the planes ps in the order to paint them in, in
// pieces where they go through each other.
func sortPlanes(ps []plane3D) []plane3D {
	if len(ps) < 2 || len(ps) > maxPlanes {
		return ps
	}
	var fs []facet
	for i := range ps {
		x0, y0, x1, y1 := OpsBounds(ps[i].ops, 0, 0)
		r := ps[i].box.borderBox()
		if x0 < x1 && y0 < y1 {
			r = Rect{x0, y0, x1 - x0, y1 - y0}
		}
		pts := ps[i].m.flat().inFront(r.corners())
		if len(pts) < 3 {
			continue
		}
		fs = append(fs, newFacet(&ps[i], i, pts))
	}
	sorted, ok := sortFacets(fs)
	if !ok {
		sorted = splitFacets(fs, 0)
	}
	var out []plane3D
	for i, f := range sorted {
		pl := *f.pl
		if f.cut {
			b := polygonBounds(f.pts)
			pl.ops = append(append([]Op{{Kind: OpClip, R: b, Pts: f.pts}}, pl.ops...), Op{Kind: OpUnclip})
			for _, g := range sorted[:i] {
				if g.pl == f.pl {
					pl.links, pl.controls = nil, nil // the first piece has them
				}
			}
		}
		out = append(out, pl)
	}
	return out
}

// polygonBounds returns the bounds of a polygon.
func polygonBounds(ps []Point) Rect {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, q := range ps {
		x0, y0, x1, y1 = min(x0, q.X), min(y0, q.Y), max(x1, q.X), max(y1, q.Y)
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// sortFacets puts the facets in an order in which each is after those
// behind it, and in the order they came in otherwise. It returns false
// when there is none, as some go through each other or overlap in a
// circle.
func sortFacets(fs []facet) ([]facet, bool) {
	n := len(fs)
	behind := make([][]int, n) // the facets in front of each
	waits := make([]int, n)
	for i := range fs {
		for j := i + 1; j < n; j++ {
			front, crossing := compare(&fs[i], &fs[j])
			if crossing {
				return nil, false
			}
			a, b := i, j // a is painted before b
			if front > 0 {
				a, b = j, i
			} else if front == 0 && !sameScreen(&fs[i], &fs[j]) {
				continue
			}
			behind[a] = append(behind[a], b)
			waits[b]++
		}
	}
	done := make([]bool, n)
	var out []facet
	for len(out) < n {
		k := -1
		for i := range fs {
			if !done[i] && waits[i] == 0 {
				k = i
				break
			}
		}
		if k < 0 {
			return nil, false
		}
		done[k] = true
		out = append(out, fs[k])
		for _, j := range behind[k] {
			waits[j]--
		}
	}
	return out, true
}

// sameScreen tells that what is seen of a and b overlaps.
func sameScreen(a, b *facet) bool {
	return !a.edge && !b.edge && len(common(a.seen, b.seen)) >= 3
}

// splitFacets puts the facets in order by cutting them along the planes
// of each other: those behind the first one, it and those in its plane,
// and those in front.
func splitFacets(fs []facet, depth int) []facet {
	if len(fs) < 2 {
		return fs
	}
	if sorted, ok := sortFacets(fs); ok || depth > 64 {
		if !ok {
			return fs
		}
		return sorted
	}
	r := &fs[0]
	if r.edge {
		return append([]facet{*r}, splitFacets(fs[1:], depth+1)...)
	}
	var back, front []facet
	same := []facet{*r}
	for i := range fs[1:] {
		f := fs[i+1]
		if f.edge {
			same = append(same, f)
			continue
		}
		// How far each corner is before the plane of r, times w, which
		// makes it linear in the plane of f.
		m := f.pl.m
		d := func(q Point) float64 {
			at := func(r int) float64 { return m[r][0]*q.X + m[r][1]*q.Y + m[r][3] }
			return at(2) - r.depth[0]*at(0) - r.depth[1]*at(1) - r.depth[2]*at(3)
		}
		lo, hi := 0.0, 0.0
		for _, q := range f.pts {
			lo, hi = min(lo, d(q)), max(hi, d(q))
		}
		switch {
		case lo >= -sameDepth && hi <= sameDepth:
			same = append(same, f)
		case lo >= -sameDepth:
			front = append(front, f)
		case hi <= sameDepth:
			back = append(back, f)
		default:
			a, b := newFacet(f.pl, f.order, cutPolygon(f.pts, d)), newFacet(f.pl, f.order, cutPolygon(f.pts, func(q Point) float64 { return -d(q) }))
			a.cut, b.cut = true, true
			front, back = append(front, a), append(back, b)
		}
	}
	out := splitFacets(back, depth+1)
	out = append(out, same...)
	return append(out, splitFacets(front, depth+1)...)
}
