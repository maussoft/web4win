package svg

import (
	"image/color"
	"math"
	"reflect"
	"sort"
	"unsafe"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// draw draws the path p with t after its own transform, as DrawTransformed
// of oksvg does, but for this: a gradient is in the user space of the
// element, where oksvg has it in pixels, the points are not rounded to
// 1/64 of a pixel, and a stroke is as wide as the transform makes it in
// each direction.
func (n *scanner) draw(p *oksvg.SvgPath, t rasterx.Matrix2D) {
	m := t.Mult(pathMatrix(p))
	fill, line := pathPaint(p, "fillerColor"), pathPaint(p, "linerColor")
	if fill != nil {
		if c, ok := paintSource(fill, p, p.FillOpacity, m); ok {
			n.Clear()
			n.SetWinding(p.UseNonZeroWinding)
			flattenPath(segmentsOf(p), m, func(x, y float64, k pointKind) { n.add(x, y, k == startPoint) })
			n.SetColor(c)
			n.Draw()
		}
		n.SetWinding(true)
	}
	if line == nil || !(p.LineWidth > 0) {
		return
	}
	c, ok := paintSource(line, p, p.LineOpacity, m)
	if !ok {
		return
	}
	// The stroke is made in a space where it is as wide everywhere, and
	// mapped by the rest of the transform: in pixels for a non-scaling one
	// and where the transform is the same in all directions, else in the
	// user space.
	pre, post := m, rasterx.Identity
	ml, fixedWidth := nonScaling(p.MiterLimit)
	if sc := math.Sqrt(math.Abs(m.A*m.D - m.B*m.C)); !fixedWidth && sc > 0 && !similar(m) {
		pre = rasterx.Identity.Scale(sc, sc)
		post = m.Mult(rasterx.Identity.Scale(1/sc, 1/sc))
	}
	st := strokeStyle{half: p.LineWidth / 2, miter: ml, dash: p.Dash, offset: p.DashOffset}
	switch p.LineJoin {
	case rasterx.Round:
		st.join = joinRound
	case rasterx.Bevel:
		st.join = joinBevel
	case rasterx.MiterClip:
		st.join = joinMiterClip
	}
	if p.LineCap != nil {
		switch reflect.ValueOf(p.LineCap).Pointer() {
		case roundCap:
			st.cap = capRound
		case squareCap:
			st.cap = capSquare
		}
	}
	lines := polylines(segmentsOf(p), pre)
	n.Clear()
	st.stroke(lines, func(x, y float64, move bool) {
		x, y = post.Transform(x, y)
		n.add(x, y, move)
	})
	n.SetColor(c)
	n.Draw()
}

var (
	roundCap  = reflect.ValueOf(rasterx.RoundCap).Pointer()
	squareCap = reflect.ValueOf(rasterx.SquareCap).Pointer()
)

// similar tells whether m only moves, turns, flips and scales by the same
// in all directions.
func similar(m rasterx.Matrix2D) bool {
	e := 1e-6 * (math.Abs(m.A) + math.Abs(m.B) + math.Abs(m.C) + math.Abs(m.D))
	return math.Abs(m.A-m.D) <= e && math.Abs(m.B+m.C) <= e || math.Abs(m.A+m.D) <= e && math.Abs(m.B-m.C) <= e
}

// pathPaint returns the paint of p in the field of that name, a
// color.Color, a rasterx.Gradient or nil for none, which oksvg keeps to
// itself.
func pathPaint(p *oksvg.SvgPath, field string) any {
	f := reflect.ValueOf(&p.PathStyle).Elem().FieldByName(field)
	return *(*any)(unsafe.Pointer(f.UnsafeAddr()))
}

// paintSource returns what SetColor of the scanner takes for a paint of the
// path p at an opacity, whose user space is mapped by m to the pixels, and
// false when it paints nothing.
func paintSource(paint any, p *oksvg.SvgPath, opacity float64, m rasterx.Matrix2D) (any, bool) {
	switch c := paint.(type) {
	case color.Color:
		return rasterx.ApplyOpacity(c, opacity), true
	case rasterx.Gradient:
		return gradientSource(&c, p, opacity, m)
	}
	return nil, false
}

// gradientSource is paintSource for the gradient g.
func gradientSource(g *rasterx.Gradient, p *oksvg.SvgPath, opacity float64, m rasterx.Matrix2D) (any, bool) {
	if len(g.Stops) == 0 {
		return nil, false
	}
	gm := g.Matrix
	if g.Units == rasterx.ObjectBoundingBox {
		b, ok := pathBounds(p, rasterx.Identity)
		if !ok || b[2] <= 0 || b[3] <= 0 {
			// No box to have the units of.
			return nil, false
		}
		gm = rasterx.Matrix2D{A: b[2], D: b[3], E: b[0], F: b[1]}.Mult(gm)
	}
	full := m.Mult(gm)
	stops := append([]rasterx.GradStop(nil), g.Stops...)
	sort.SliceStable(stops, func(i, j int) bool { return stops[i].Offset < stops[j].Offset })
	last := stops[len(stops)-1]
	flat := rasterx.ApplyOpacity(last.StopColor, last.Opacity*opacity)
	if det := full.A*full.D - full.B*full.C; det == 0 || math.IsNaN(det) {
		return nil, false
	}
	inv := full.Invert()
	at := func(xi, yi int) (float64, float64) { return inv.Transform(float64(xi)+0.5, float64(yi)+0.5) }
	if !g.IsRadial {
		x1, y1 := g.Points[0], g.Points[1]
		dx, dy := g.Points[2]-x1, g.Points[3]-y1
		d := dx*dx + dy*dy
		if d == 0 {
			return flat, true
		}
		return rasterx.ColorFunc(func(xi, yi int) color.Color {
			x, y := at(xi, yi)
			return stopColor(stops, g.Spread, ((x-x1)*dx+(y-y1)*dy)/d, opacity)
		}), true
	}
	r := g.Points[4]
	if r <= 0 {
		return flat, true
	}
	// In units of the radius from the centre.
	cx, cy := g.Points[0], g.Points[1]
	fx, fy := (g.Points[2]-cx)/r, (g.Points[3]-cy)/r
	if l := math.Hypot(fx, fy); l > 1-1e-5 {
		// A focus outside the circle is moved to its edge.
		fx, fy = fx/l*(1-1e-5), fy/l*(1-1e-5)
	}
	c := 1 - fx*fx - fy*fy
	return rasterx.ColorFunc(func(xi, yi int) color.Color {
		x, y := at(xi, yi)
		dx, dy := (x-cx)/r-fx, (y-cy)/r-fy
		// The point is at 1/k of the way from the focus to the circle:
		// |f + k d| = 1, so t = 1/k is the positive root of
		// c t² - 2 (f.d) t - d² = 0.
		b := fx*dx + fy*dy
		t := (b + math.Sqrt(b*b+c*(dx*dx+dy*dy))) / c
		return stopColor(stops, g.Spread, t, opacity)
	}), true
}

// stopColor returns the colour at t, with the stops from 0 to 1.
func stopColor(stops []rasterx.GradStop, spread rasterx.SpreadMethod, t, opacity float64) color.Color {
	switch spread {
	case rasterx.RepeatSpread:
		t -= math.Floor(t)
	case rasterx.ReflectSpread:
		t = math.Abs(t - 2*math.Round(t/2))
	}
	last := len(stops) - 1
	if t <= stops[0].Offset && (t < stops[0].Offset || last == 0) {
		return rasterx.ApplyOpacity(stops[0].StopColor, stops[0].Opacity*opacity)
	}
	if t >= stops[last].Offset || math.IsNaN(t) {
		return rasterx.ApplyOpacity(stops[last].StopColor, stops[last].Opacity*opacity)
	}
	i := sort.Search(len(stops), func(i int) bool { return stops[i].Offset > t }) - 1
	a, b := stops[i], stops[i+1]
	k := (t - a.Offset) / (b.Offset - a.Offset)
	r1, g1, b1, _ := a.StopColor.RGBA()
	r2, g2, b2, _ := b.StopColor.RGBA()
	mix := func(x, y uint32) uint8 { return uint8((float64(x)*(1-k) + float64(y)*k) / 256) }
	return rasterx.ApplyOpacity(color.RGBA{mix(r1, r2), mix(g1, g2), mix(b1, b2), 255}, (a.Opacity*(1-k)+b.Opacity*k)*opacity)
}

// segments are those of a path: it calls f with the points of each, as
// pathSegments does, which f can change.
type segments func(f func(pts [][2]float64, close bool))

// segmentsOf returns the segments of the path p in its user space.
func segmentsOf(p *oksvg.SvgPath) segments {
	return func(f func(pts [][2]float64, close bool)) { pathSegments(p.Path, fineUnit(p), f) }
}

// pathSegments calls f with the points of each segment of p: one for the
// start of a subpath, two for a line, three and four for curves, with that
// before it first. The line that closes a subpath, which may have no
// length, has close set.
func pathSegments(p rasterx.Path, unit float64, f func(pts [][2]float64, close bool)) {
	var cur, start [2]float64
	unit *= 64
	pt := func(i int) [2]float64 { return [2]float64{float64(p[i]) / unit, float64(p[i+1]) / unit} }
	for i := 0; i < len(p); {
		switch rasterx.PathCommand(p[i]) {
		case rasterx.PathMoveTo:
			cur = pt(i + 1)
			start = cur
			f([][2]float64{cur}, false)
			i += 3
		case rasterx.PathLineTo:
			f([][2]float64{cur, pt(i + 1)}, false)
			cur = pt(i + 1)
			i += 3
		case rasterx.PathQuadTo:
			f([][2]float64{cur, pt(i + 1), pt(i + 3)}, false)
			cur = pt(i + 3)
			i += 5
		case rasterx.PathCubicTo:
			f([][2]float64{cur, pt(i + 1), pt(i + 3), pt(i + 5)}, false)
			cur = pt(i + 5)
			i += 7
		case rasterx.PathClose:
			f([][2]float64{cur, start}, true)
			cur = start
			i++
		default:
			return
		}
	}
}

// pathBounds returns the bounding box of the path p mapped by m, without its
// stroke: x, y, width and height, and false when it has no points.
func pathBounds(p *oksvg.SvgPath, m rasterx.Matrix2D) ([4]float64, bool) {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	add := func(x, y float64) { x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y) }
	segmentsOf(p)(func(pts [][2]float64, _ bool) {
		for i := range pts {
			pts[i][0], pts[i][1] = m.Transform(pts[i][0], pts[i][1])
		}
		for _, q := range [2][2]float64{pts[0], pts[len(pts)-1]} {
			add(q[0], q[1])
		}
		if len(pts) < 3 {
			return
		}
		// Where the curve turns back on an axis.
		for a := range 2 {
			for _, t := range turns(pts, a) {
				if t > 0 && t < 1 {
					q := curveAt(pts, t)
					add(q[0], q[1])
				}
			}
		}
	})
	return [4]float64{x0, y0, x1 - x0, y1 - y0}, x0 <= x1
}

// turns returns where the derivative of the curve of pts is zero on the
// axis a.
func turns(pts [][2]float64, a int) []float64 {
	if len(pts) == 3 {
		d := pts[0][a] - 2*pts[1][a] + pts[2][a]
		if d == 0 {
			return nil
		}
		return []float64{(pts[0][a] - pts[1][a]) / d}
	}
	d0, d1, d2 := pts[1][a]-pts[0][a], pts[2][a]-pts[1][a], pts[3][a]-pts[2][a]
	// d0 (1-t)² + 2 d1 t (1-t) + d2 t² = 0
	qa, qb := d0-2*d1+d2, d1-d0
	if math.Abs(qa) < 1e-12 {
		if qb == 0 {
			return nil
		}
		return []float64{-d0 / (2 * qb)}
	}
	s := qb*qb - qa*d0
	if s < 0 {
		return nil
	}
	s = math.Sqrt(s)
	return []float64{(-qb + s) / qa, (-qb - s) / qa}
}

// curveAt returns the point at t of the quadratic or cubic curve of pts.
func curveAt(pts [][2]float64, t float64) [2]float64 {
	var q [4][2]float64
	n := copy(q[:], pts)
	for ; n > 1; n-- {
		for i := range n - 1 {
			q[i] = [2]float64{q[i][0] + (q[i+1][0]-q[i][0])*t, q[i][1] + (q[i+1][1]-q[i][1])*t}
		}
	}
	return q[0]
}

// A pointKind is what a point of a flattened path is: the start of a
// subpath, the end of a segment, in a curve, or the start again of a
// subpath that is closed.
type pointKind int

const (
	startPoint pointKind = iota
	linePoint
	curvePoint
	closePoint
)

// flattenPath calls f with the points of the path p mapped by m, its
// curves as lines that stay within 1/100 of a pixel of them.
func flattenPath(p segments, m rasterx.Matrix2D, f func(x, y float64, k pointKind)) {
	p(func(pts [][2]float64, end bool) {
		for i := range pts {
			pts[i][0], pts[i][1] = m.Transform(pts[i][0], pts[i][1])
		}
		if len(pts) > 2 {
			dev := 0.0
			for i := 0; i+2 < len(pts); i++ {
				dev = max(dev, math.Hypot(pts[i][0]-2*pts[i+1][0]+pts[i+2][0], pts[i][1]-2*pts[i+1][1]+pts[i+2][1]))
			}
			// The distance of a line to a quadratic curve is a quarter of
			// dev over the square of the number of lines, and to a cubic
			// one at most three quarters.
			k := 0.25
			if len(pts) == 4 {
				k = 0.75
			}
			n := int(min(1000, math.Ceil(math.Sqrt(k*dev/0.01))))
			for i := 1; i < n; i++ {
				q := curveAt(pts, float64(i)/float64(n))
				f(q[0], q[1], curvePoint)
			}
		}
		k := linePoint
		if end {
			k = closePoint
		} else if len(pts) == 1 {
			k = startPoint
		}
		f(pts[len(pts)-1][0], pts[len(pts)-1][1], k)
	})
}

// polylines returns the path p mapped by m, flattened, a polyline for each
// subpath.
func polylines(p segments, m rasterx.Matrix2D) []polyline {
	var lines []polyline
	var cur polyline
	flush := func() {
		if len(cur.pts) > 1 {
			lines = append(lines, cur)
		}
		cur = polyline{}
	}
	flattenPath(p, m, func(x, y float64, k pointKind) {
		switch k {
		case startPoint:
			flush()
			cur.pts = append(cur.pts, strokePoint{x: x, y: y})
		case closePoint:
			cur.closed = true
			cur.pts = append(cur.pts, strokePoint{x: x, y: y})
			flush()
			// What follows goes on from the start of the subpath.
			cur.pts = append(cur.pts, strokePoint{x: x, y: y})
		default:
			cur.pts = append(cur.pts, strokePoint{x, y, k == curvePoint})
		}
	})
	flush()
	return lines
}
