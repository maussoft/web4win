package svg

import (
	"math"
	"strconv"
	"strings"
)

// A Vertex is a point of a path where a marker goes: its position and the
// direction of the path there, in degrees.
type Vertex struct {
	X, Y, Angle float64
}

// Vertices returns the vertices of path data d, for markers: the first,
// those in between and the last. The direction at a vertex between two
// segments is halfway between them.
func Vertices(d string) []Vertex {
	type seg struct {
		x0, y0, x1, y1 float64 // start and end
		a0, a1         float64 // direction at the start and at the end
		first, close   bool    // starts a subpath; closes one
	}
	f := strings.Fields(CleanPath(d))
	var segs []seg
	var x, y, sx, sy, cx, cy float64
	var last byte
	newSub := true
	subStart := 0 // the index in segs where the subpath starts
	dir := func(x0, y0, x1, y1 float64) (float64, bool) {
		if x0 == x1 && y0 == y1 {
			return 0, false
		}
		return math.Atan2(y1-y0, x1-x0) * 180 / math.Pi, true
	}
	// tangent returns the direction from the first point of pts that is
	// not the same as p, as a curve leaves p towards them.
	tangent := func(px, py float64, pts ...[2]float64) float64 {
		for _, q := range pts {
			if a, ok := dir(px, py, q[0], q[1]); ok {
				return a
			}
		}
		return 0
	}
	var verts []Vertex
	type sub struct{ from, to int }
	var subs []sub
	for i := 0; i < len(f); {
		cmd := f[i][0]
		up := cmd &^ 0x20
		rel := cmd != up
		n := pathArgs[up]
		if i+n-1 >= len(f) && n > 0 {
			break
		}
		args := make([]float64, n)
		for k := range n {
			s := f[i+k]
			if k == 0 {
				s = s[1:]
			}
			args[k], _ = strconv.ParseFloat(s, 64)
		}
		i += max(n, 1)
		ox, oy := 0.0, 0.0
		if rel {
			ox, oy = x, y
		}
		var s seg
		switch up {
		case 'M':
			x, y = ox+args[0], oy+args[1]
			sx, sy = x, y
			newSub = true
			last = up
			continue
		case 'L', 'H', 'V':
			nx, ny := ox+args[0], oy+args[min(1, n-1)]
			if up == 'H' {
				ny = y
			} else if up == 'V' {
				nx, ny = x, oy+args[0]
			}
			a, _ := dir(x, y, nx, ny)
			s = seg{x0: x, y0: y, x1: nx, y1: ny, a0: a, a1: a}
		case 'C', 'S', 'Q', 'T':
			var c1, c2, e [2]float64
			switch up {
			case 'C':
				c1, c2, e = [2]float64{ox + args[0], oy + args[1]}, [2]float64{ox + args[2], oy + args[3]}, [2]float64{ox + args[4], oy + args[5]}
			case 'S':
				c1 = [2]float64{x, y}
				if last == 'C' || last == 'S' {
					c1 = [2]float64{2*x - cx, 2*y - cy}
				}
				c2, e = [2]float64{ox + args[0], oy + args[1]}, [2]float64{ox + args[2], oy + args[3]}
			case 'Q':
				c1 = [2]float64{ox + args[0], oy + args[1]}
				c2, e = c1, [2]float64{ox + args[2], oy + args[3]}
			case 'T':
				c1 = [2]float64{x, y}
				if last == 'Q' || last == 'T' {
					c1 = [2]float64{2*x - cx, 2*y - cy}
				}
				c2, e = c1, [2]float64{ox + args[0], oy + args[1]}
			}
			s = seg{x0: x, y0: y, x1: e[0], y1: e[1]}
			s.a0 = tangent(x, y, c1, c2, e)
			s.a1 = tangent(e[0], e[1], c2, c1, [2]float64{x, y}) + 180
			cx, cy = c2[0], c2[1]
		case 'A':
			e := [2]float64{ox + args[5], oy + args[6]}
			s = seg{x0: x, y0: y, x1: e[0], y1: e[1]}
			s.a0, s.a1 = arcTangents(x, y, args[0], args[1], args[2], args[3] != 0, args[4] != 0, e[0], e[1])
		case 'Z':
			a, ok := dir(x, y, sx, sy)
			s = seg{x0: x, y0: y, x1: sx, y1: sy, a0: a, a1: a, close: true}
			if !ok && len(segs) > subStart {
				// A closing segment of no length goes the way of the
				// one before it.
				s.a0, s.a1 = segs[len(segs)-1].a1, segs[len(segs)-1].a1
			}
		}
		if newSub {
			s.first = true
			subStart = len(segs)
			subs = append(subs, sub{from: len(segs)})
			newSub = false
		}
		segs = append(segs, s)
		subs[len(subs)-1].to = len(segs)
		x, y = s.x1, s.y1
		if up == 'Z' {
			newSub = true
			// A moveto may follow, or a segment from the start.
		}
		last = up
	}
	bisect := func(in, out float64) float64 {
		d := math.Mod(out-in+540, 360) - 180
		return in + d/2
	}
	for _, sb := range subs {
		ss := segs[sb.from:sb.to]
		closed := ss[len(ss)-1].close
		for k, s := range ss {
			a := s.a0
			if k > 0 {
				a = bisect(ss[k-1].a1, s.a0)
			} else if closed {
				a = bisect(ss[len(ss)-1].a1, s.a0)
			}
			verts = append(verts, Vertex{X: s.x0, Y: s.y0, Angle: a})
		}
		e := ss[len(ss)-1]
		a := e.a1
		if closed {
			a = bisect(e.a1, ss[0].a0)
		}
		verts = append(verts, Vertex{X: e.x1, Y: e.y1, Angle: a})
	}
	return verts
}

// arcTangents returns the direction of an elliptical arc at its start
// and end, in degrees.
func arcTangents(x0, y0, rx, ry, rot float64, large, sweep bool, x1, y1 float64) (float64, float64) {
	chord := math.Atan2(y1-y0, x1-x0) * 180 / math.Pi
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 || x0 == x1 && y0 == y1 {
		return chord, chord
	}
	phi := rot * math.Pi / 180
	cos, sin := math.Cos(phi), math.Sin(phi)
	dx, dy := (x0-x1)/2, (y0-y1)/2
	x1p, y1p := cos*dx+sin*dy, -sin*dx+cos*dy
	if l := x1p*x1p/(rx*rx) + y1p*y1p/(ry*ry); l > 1 {
		rx, ry = rx*math.Sqrt(l), ry*math.Sqrt(l)
	}
	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	k := 0.0
	if den != 0 && num > 0 {
		k = math.Sqrt(num / den)
	}
	if large == sweep {
		k = -k
	}
	cxp, cyp := k*rx*y1p/ry, -k*ry*x1p/rx
	// The angles of the start and end on the ellipse.
	t0 := math.Atan2((y1p-cyp)/ry, (x1p-cxp)/rx)
	t1 := math.Atan2((-y1p-cyp)/ry, (-x1p-cxp)/rx)
	tan := func(t float64) float64 {
		// The derivative of the point at t, rotated by phi.
		dx, dy := -rx*math.Sin(t), ry*math.Cos(t)
		if !sweep {
			dx, dy = -dx, -dy
		}
		return math.Atan2(sin*dx+cos*dy, cos*dx-sin*dy) * 180 / math.Pi
	}
	return tan(t0), tan(t1)
}
