package engine

import (
	"image"
	"math"
	"slices"
)

// Corner shapes (corner-shape of CSS Borders 4) are superellipses, given
// by a parameter k for each corner: round is 1, squircle 2, bevel 0,
// scoop -1, square infinity and notch minus infinity. The outline of a
// box with shaped corners, and of the edges inside or outside it (the
// padding box, a shadow's spread), is its contour: the corners are
// offset from those of the border box by the inset, along their normals,
// as the reference renderer of the Web Platform Tests does
// (css/css-borders/corner-shape/resources/render-corner-shape.js).

// CornerShapes are the superellipse parameters of the corners of a box:
// top left, top right, bottom right and bottom left.
type CornerShapes [4]float64

// roundCorners are the corners of a box without corner-shape.
var roundCorners = CornerShapes{1, 1, 1, 1}

// cornerShapes returns the corner shapes of a box with style st, or nil
// when all its corners are round.
func (st *Style) cornerShapes() *CornerShapes {
	if st == nil || st.CornerShape == nil || *st.CornerShape == roundCorners {
		return nil
	}
	return st.CornerShape
}

func (a Point) add(b Point) Point     { return Point{a.X + b.X, a.Y + b.Y} }
func (a Point) sub(b Point) Point     { return Point{a.X - b.X, a.Y - b.Y} }
func (a Point) mul(f float64) Point   { return Point{a.X * f, a.Y * f} }
func (a Point) dot(b Point) float64   { return a.X*b.X + a.Y*b.Y }
func (a Point) cross(b Point) float64 { return a.X*b.Y - a.Y*b.X }
func (a Point) perp() Point           { return Point{-a.Y, a.X} }
func (a Point) norm() Point           { return a.mul(1 / max(math.Hypot(a.X, a.Y), 1e-12)) }
func lineCross(a0, a1, b0, b1 Point) (Point, bool) {
	da, db := a1.sub(a0), b1.sub(b0)
	d := da.cross(db)
	if math.Abs(d) < 1e-6 {
		return Point{}, false
	}
	return a0.add(da.mul(b0.sub(a0).cross(db) / d)), true
}

// segmentCross returns where segment a crosses line b, or line a crosses
// segment b.
func segmentCross(a0, a1, b0, b1 Point) (Point, bool) {
	da, db := a1.sub(a0), b1.sub(b0)
	d := da.cross(db)
	if math.Abs(d) < 1e-6 {
		return Point{}, false
	}
	off := b0.sub(a0)
	if s := off.cross(db) / d; s >= 0 && s <= 1 {
		return a0.add(da.mul(s)), true
	}
	if s := off.cross(da) / d; s >= 0 && s <= 1 {
		return b0.add(db.mul(s)), true
	}
	return Point{}, false
}

// outsetRadius returns radius r of a box w by h grown by outset o (shrunk
// when o is negative), with the coverage of the box by its corners: a
// small radius grows less, so that a sharp corner stays sharp.
func outsetRadius(coverage, r, o float64) float64 {
	if r > o || coverage > 1 {
		return r + o
	}
	q := 1 - r/o
	return r + o*(1-q*q*q*(1-coverage*coverage*coverage))
}

// contourPath returns the outline of the border box r with corners of
// radii rad and shapes k, inset by in (top, right, bottom and left;
// negative outward), clockwise.
func contourPath(r Rect, rad Radii, k CornerShapes, in [4]float64) []Point {
	return contour(r, rad, k, in, true)
}

// offsetPath returns the outline of the border box r with corners of
// radii rad and shapes k, offset outward by o along their normals, as an
// outline is: the radii are not those of a shadow's spread.
func offsetPath(r Rect, rad Radii, k CornerShapes, o float64) []Point {
	return contour(r, rad, k, [4]float64{-o, -o, -o, -o}, false)
}

// contour returns the outline of contourPath, or of offsetPath when
// spread is not set.
func contour(r Rect, rad Radii, k CornerShapes, in [4]float64, spread bool) []Point {
	t, cs, ok := cornerCurves(r, rad, k, in, spread)
	if !ok {
		return nil
	}
	// Where the curves of two corners cross, the box is without both.
	for i := range 4 {
		cs[i], cs[(i+1)%4] = cutCrossing(cs[i], cs[(i+1)%4])
	}
	var pts []Point
	for _, c := range cs {
		pts = append(pts, c...)
	}
	return clipToRect(pts, t)
}

// cornerCurves returns the box r inset by in, and the curves of its
// corners as contour has them, from the top right one round: a square
// corner is its point. ok is false when nothing is left of the box.
func cornerCurves(r Rect, rad Radii, k CornerShapes, in [4]float64, spread bool) (t Rect, cs [4][]Point, ok bool) {
	t = Rect{r.X + in[3], r.Y + in[0], r.W - in[1] - in[3], r.H - in[0] - in[2]}
	if t.W <= 0 || t.H <= 0 || r.W <= 0 || r.H <= 0 {
		return t, cs, false
	}
	// The insets of the corners, as their radii change.
	var ins [4][2]float64
	side := [4][2]int{{3, 0}, {1, 0}, {1, 2}, {3, 2}}
	for i := range 4 {
		cov := 2 * min(rad[i][0]/r.W, rad[i][1]/r.H)
		for j := range 2 {
			ins[i][j] = in[side[i][j]]
			if spread {
				ins[i][j] = rad[i][j] - outsetRadius(cov, rad[i][j], -in[side[i][j]])
			}
		}
	}
	x0, y0, x1, y1 := t.X, t.Y, t.Right(), t.Bottom()
	cs = [4][]Point{
		cornerCurve(rad[1][1], rad[1][0], ins[1][1], ins[1][0], Point{x1, y0}, Point{-1, 0}, Point{0, 1}, k[1]),
		cornerCurve(rad[2][0], rad[2][1], ins[2][0], ins[2][1], Point{x1, y1}, Point{0, -1}, Point{-1, 0}, k[2]),
		cornerCurve(rad[3][1], rad[3][0], ins[3][1], ins[3][0], Point{x0, y1}, Point{1, 0}, Point{0, -1}, k[3]),
		cornerCurve(rad[0][0], rad[0][1], ins[0][0], ins[0][1], Point{x0, y0}, Point{0, 1}, Point{1, 0}, k[0]),
	}
	for i, o := range []Point{{x1, y0}, {x1, y1}, {x0, y1}, {x0, y0}} {
		if cs[i] == nil {
			cs[i] = []Point{o}
		}
	}
	return t, cs, true
}

// insetCoverage returns how much of each pixel of b, row by row, the
// border box r with corners of radii rad and shapes k covers when inset
// by d along their normals, as an outline is: the inset box without the
// area between each corner's curve and its corner. Those areas may
// overlap, where contour can only cut the curves.
func insetCoverage(b image.Rectangle, r Rect, rad Radii, k CornerShapes, d float64) []float32 {
	t, cs, ok := cornerCurves(r, rad, k, [4]float64{d, d, d, d}, false)
	if !ok {
		return make([]float32, b.Dx()*b.Dy())
	}
	closed := func(pts []Point) [][]Point { return [][]Point{append(slices.Clone(pts), pts[0])} }
	cov := linesCoverage(b, closed(roundPath(t, Radii{})))
	for i, o := range []Point{{t.Right(), t.Y}, {t.Right(), t.Bottom()}, {t.X, t.Bottom()}, {t.X, t.Y}} {
		if len(cs[i]) < 2 {
			continue
		}
		for j, v := range linesCoverage(b, closed(append(slices.Clone(cs[i]), o))) {
			cov[j] *= 1 - v
		}
	}
	return cov
}

// cornerCurve returns the curve of one corner, from the side before it to
// the side after it, clockwise: the outer corner of the inset edge is
// outer, v3 points from it along the side before and v2 along the side
// after. nil is a square corner.
func cornerCurve(startR, endR, startIn, endIn float64, outer, v3, v2 Point, k float64) []Point {
	if startR <= 0 || endR <= 0 || math.IsInf(k, 1) {
		return nil
	}
	origOuter := outer.sub(v3.mul(endIn)).sub(v2.mul(startIn))
	origStart := origOuter.add(v3.mul(endR))
	origEnd := origOuter.add(v2.mul(startR))

	half := math.Pow(0.5, 1/math.Pow(2, math.Abs(k)))
	if k < 0 {
		half = 1 - half
	}
	cpx := clampF(half/(math.Sqrt2-1)-1/math.Sqrt2, 0, 1)
	diff := clampF(endIn-startIn, -startR, endR)
	if k <= 0 && (diff == -startR || diff == endR) {
		return nil
	}
	scx, ecx := cpx, cpx
	if diff != 0 {
		d := math.Sqrt(startR*startR + endR*endR - diff*diff)
		bnx := endR*diff + startR*d
		bny := -startR*diff + endR*d
		bcx := startR * bny / (startR*bny + endR*bnx)
		if k < 0 {
			scx = bcx * (2 * cpx)
		} else {
			scx = 1 - (1-bcx)*(2*(1-cpx))
		}
		ecx = 2*cpx - scx
	}
	usn := Point{(1 - scx) * startR, scx * endR}.norm()
	uen := Point{ecx * startR, (1 - ecx) * endR}.norm()
	sn := v3.mul(usn.X).add(v2.mul(usn.Y))
	en := v3.mul(uen.X).add(v2.mul(uen.Y))
	aStart := origStart.add(sn.mul(startIn))
	aEnd := origEnd.add(en.mul(endIn))
	sTan := sn.perp().mul(-1)
	eTan := en.perp()

	mStart, mEnd := aStart, aEnd
	if startIn < 0 {
		if p, ok := lineCross(aStart, aStart.add(sTan), outer.add(v3), outer); ok {
			mStart = p
		}
		if k >= 0 {
			aStart = mStart
		}
	}
	if endIn < 0 {
		if p, ok := lineCross(aEnd, aEnd.add(eTan), outer.add(v2), outer); ok {
			mEnd = p
		}
		if k >= 0 {
			aEnd = mEnd
		}
	}
	h := aEnd.sub(aStart).dot(v2)
	aOuter := aEnd.sub(v2.mul(h))
	aCenter := aStart.add(v2.mul(h))
	at := func(x, y float64, c Point) Point {
		return c.add(aEnd.sub(c).mul(x)).add(aStart.sub(c).mul(y))
	}
	// Enough points that the curve looks smooth.
	n := int(clampF(math.Sqrt(max(startR, endR, math.Abs(h)))*4, 8, 64))

	pts := []Point{mStart}
	self, crossed := Point{}, false
	if k < 0 && startIn < 0 && endIn < 0 && (-endIn >= startR || -startIn >= endR) {
		self, crossed = segmentCross(mStart, aStart, mEnd, aEnd)
	}
	switch {
	case crossed:
		pts = append(pts, self)
	case math.IsInf(k, -1):
		pts = append(pts, aCenter)
	case k > 0 || k <= -1:
		e := 2 / math.Pow(2, math.Abs(k))
		c := aCenter
		if k < 0 {
			c = aOuter
		}
		// t = cos² θ: x = t^(1/n) and y = (1-t)^(1/n).
		for i := 0; i <= n; i++ {
			th := math.Pi / 2 * float64(n-i) / float64(n)
			pts = append(pts, at(math.Pow(max(0, math.Cos(th)), e), math.Pow(max(0, math.Sin(th)), e), c))
		}
	case k < 0:
		c, ok := lineCross(aStart, aStart.add(sTan), aEnd, aEnd.add(eTan))
		if !ok {
			c = aStart
		}
		for i := 0; i <= n; i++ {
			th := math.Pi / 2 * float64(n-i) / float64(n)
			pts = append(pts, at(1-math.Sin(th), 1-math.Cos(th), c))
		}
	}
	return append(pts, mEnd)
}

// cornerHull returns the normalized inner hull of a corner of shape k:
// what of the unit square, from the centre of the corner at (0, 0) to the
// corner at (1, 1), the corner can cover.
func cornerHull(k float64) []Point {
	if k >= 0 {
		return []Point{{1, 1}, {1, 0}, {0, 1}}
	}
	h := 1 - math.Pow(0.5, 1/math.Pow(2, -k))
	return []Point{{1, 1}, {1, 0}, {2 * h, 0}, {0, 2 * h}, {0, 1}}
}

// oppositeScale returns the factor that the radii rad of a box r are made
// smaller by, at most 1, so that concave corners do not reach into the
// ones opposite them (the opposite corner scale factor of CSS Borders 4).
func oppositeScale(rad Radii, k CornerShapes, r Rect) float64 {
	concave := false
	for _, v := range k {
		concave = concave || v < 0
	}
	if !concave {
		return 1
	}
	w, h := r.W, r.H
	hull := func(i int, s float64) []Point {
		rw, rh := rad[i][0]*s, rad[i][1]*s
		var start, end, c Point
		switch i {
		case 0:
			start, end, c = Point{0, rh}, Point{rw, 0}, Point{rw, rh}
		case 1:
			start, end, c = Point{w - rw, 0}, Point{w, rh}, Point{w - rw, rh}
		case 2:
			start, end, c = Point{w, h - rh}, Point{w - rw, h}, Point{w - rw, h - rh}
		default:
			start, end, c = Point{rw, h}, Point{0, h - rh}, Point{rw, h - rh}
		}
		var out []Point
		for _, p := range cornerHull(k[i]) {
			out = append(out, c.add(end.sub(c).mul(p.X)).add(start.sub(c).mul(p.Y)))
		}
		return out
	}
	f := 1.0
	for _, pair := range [2][2]int{{0, 2}, {1, 3}} {
		a, b := pair[0], pair[1]
		if rad[a] == [2]float64{} || rad[b] == [2]float64{} || k[a] >= 0 && k[b] >= 0 {
			continue
		}
		if !convexOverlap(hull(a, 1), hull(b, 1)) {
			continue
		}
		lo, hi := 0.0, 1.0
		for range 40 {
			m := (lo + hi) / 2
			if convexOverlap(hull(a, m), hull(b, m)) {
				hi = m
			} else {
				lo = m
			}
		}
		f = min(f, lo)
	}
	return f
}

// convexOverlap reports whether the convex polygons a and b overlap by
// more than touching.
func convexOverlap(a, b []Point) bool {
	for _, poly := range [2][]Point{a, b} {
		for i := range poly {
			e := poly[(i+1)%len(poly)].sub(poly[i])
			n := Point{-e.Y, e.X}
			if n.X == 0 && n.Y == 0 {
				continue
			}
			amin, amax := math.Inf(1), math.Inf(-1)
			for _, p := range a {
				v := n.dot(p)
				amin, amax = min(amin, v), max(amax, v)
			}
			bmin, bmax := math.Inf(1), math.Inf(-1)
			for _, p := range b {
				v := n.dot(p)
				bmin, bmax = min(bmin, v), max(bmax, v)
			}
			eps := 1e-9 * math.Hypot(n.X, n.Y)
			if amax <= bmin+eps || bmax <= amin+eps {
				return false
			}
		}
	}
	return true
}

// cutCrossing cuts the curves a and b of two corners, one after the
// other, where they first cross, if they do: a ends and b starts there.
func cutCrossing(a, b []Point) ([]Point, []Point) {
	for i := len(a) - 1; i > 0; i-- {
		for j := 0; j+1 < len(b); j++ {
			p, ok := segmentsCross(a[i-1], a[i], b[j], b[j+1])
			if !ok {
				continue
			}
			na := append(append([]Point{}, a[:i]...), p)
			nb := append([]Point{p}, b[j+1:]...)
			return na, nb
		}
	}
	return a, b
}

// segmentsCross returns where the segments a and b cross.
func segmentsCross(a0, a1, b0, b1 Point) (Point, bool) {
	da, db := a1.sub(a0), b1.sub(b0)
	d := da.cross(db)
	if math.Abs(d) < 1e-9 {
		return Point{}, false
	}
	off := b0.sub(a0)
	s, u := off.cross(db)/d, off.cross(da)/d
	if s < 0 || s > 1 || u < 0 || u > 1 {
		return Point{}, false
	}
	return a0.add(da.mul(s)), true
}

// clipToRect returns the polygon pts clipped to r.
func clipToRect(pts []Point, r Rect) []Point {
	edges := []struct {
		in    func(Point) bool
		cross func(a, b Point) Point
	}{
		{func(p Point) bool { return p.X >= r.X }, func(a, b Point) Point { return lerpX(a, b, r.X) }},
		{func(p Point) bool { return p.X <= r.Right() }, func(a, b Point) Point { return lerpX(a, b, r.Right()) }},
		{func(p Point) bool { return p.Y >= r.Y }, func(a, b Point) Point { return lerpY(a, b, r.Y) }},
		{func(p Point) bool { return p.Y <= r.Bottom() }, func(a, b Point) Point { return lerpY(a, b, r.Bottom()) }},
	}
	for _, e := range edges {
		if len(pts) == 0 {
			return nil
		}
		var out []Point
		prev := pts[len(pts)-1]
		for _, p := range pts {
			switch {
			case e.in(p) && e.in(prev):
				out = append(out, p)
			case e.in(p):
				out = append(out, e.cross(prev, p), p)
			case e.in(prev):
				out = append(out, e.cross(prev, p))
			}
			prev = p
		}
		pts = out
	}
	return pts
}

func lerpX(a, b Point, x float64) Point {
	return Point{x, a.Y + (b.Y-a.Y)*(x-a.X)/(b.X-a.X)}
}

func lerpY(a, b Point, y float64) Point {
	return Point{a.X + (b.X-a.X)*(y-a.Y)/(b.Y-a.Y), y}
}
