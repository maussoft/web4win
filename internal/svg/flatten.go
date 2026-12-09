package svg

import (
	"math"
	"strconv"
	"strings"
)

// A Subpath is a subpath of path data flattened into lines: its points,
// and whether it is closed.
type Subpath struct {
	Pts    [][2]float64
	Closed bool
}

// curveSteps is the number of lines a curve is flattened into.
const curveSteps = 64

// Flatten returns the subpaths of path data d, as far as it is valid, with
// its curves and arcs flattened into lines. A subpath of a moveto alone
// has one point.
func Flatten(d string) []Subpath {
	f := strings.Fields(CleanPath(d))
	var subs []Subpath
	var x, y, sx, sy, cx, cy float64
	var last byte
	add := func(px, py float64) {
		s := &subs[len(subs)-1]
		s.Pts = append(s.Pts, [2]float64{px, py})
	}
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
		if up != 'M' && (len(subs) == 0 || subs[len(subs)-1].Closed) {
			// A segment after a closepath starts at the start of
			// the closed subpath.
			subs = append(subs, Subpath{Pts: [][2]float64{{x, y}}})
		}
		switch up {
		case 'M':
			x, y = ox+args[0], oy+args[1]
			sx, sy = x, y
			subs = append(subs, Subpath{Pts: [][2]float64{{x, y}}})
		case 'L':
			x, y = ox+args[0], oy+args[1]
			add(x, y)
		case 'H':
			x = ox + args[0]
			add(x, y)
		case 'V':
			y = oy + args[0]
			add(x, y)
		case 'Z':
			x, y = sx, sy
			add(x, y)
			subs[len(subs)-1].Closed = true
		case 'C', 'S', 'Q', 'T':
			var pts [][2]float64
			switch up {
			case 'C':
				pts = [][2]float64{{x, y}, {ox + args[0], oy + args[1]}, {ox + args[2], oy + args[3]}, {ox + args[4], oy + args[5]}}
			case 'S':
				c1x, c1y := x, y
				if last == 'C' || last == 'S' {
					c1x, c1y = 2*x-cx, 2*y-cy
				}
				pts = [][2]float64{{x, y}, {c1x, c1y}, {ox + args[0], oy + args[1]}, {ox + args[2], oy + args[3]}}
			case 'Q':
				pts = [][2]float64{{x, y}, {ox + args[0], oy + args[1]}, {ox + args[2], oy + args[3]}}
			case 'T':
				c1x, c1y := x, y
				if last == 'Q' || last == 'T' {
					c1x, c1y = 2*x-cx, 2*y-cy
				}
				pts = [][2]float64{{x, y}, {c1x, c1y}, {ox + args[0], oy + args[1]}}
			}
			for k := 1; k <= curveSteps; k++ {
				t := float64(k) / curveSteps
				u := 1 - t
				var qx, qy float64
				if len(pts) == 3 {
					qx = u*u*pts[0][0] + 2*u*t*pts[1][0] + t*t*pts[2][0]
					qy = u*u*pts[0][1] + 2*u*t*pts[1][1] + t*t*pts[2][1]
				} else {
					qx = u*u*u*pts[0][0] + 3*u*u*t*pts[1][0] + 3*u*t*t*pts[2][0] + t*t*t*pts[3][0]
					qy = u*u*u*pts[0][1] + 3*u*u*t*pts[1][1] + 3*u*t*t*pts[2][1] + t*t*t*pts[3][1]
				}
				if k == curveSteps {
					qx, qy = pts[len(pts)-1][0], pts[len(pts)-1][1]
				}
				add(qx, qy)
			}
			cx, cy = pts[len(pts)-2][0], pts[len(pts)-2][1]
			x, y = pts[len(pts)-1][0], pts[len(pts)-1][1]
		case 'A':
			ex, ey := ox+args[5], oy+args[6]
			for _, p := range arcPoints(x, y, args[0], args[1], args[2], args[3] != 0, args[4] != 0, ex, ey) {
				add(p[0], p[1])
			}
			x, y = ex, ey
		}
		last = up
	}
	return subs
}

// arcPoints returns the points of an elliptical arc from x0, y0 to x1, y1
// after its start, the last one its end.
func arcPoints(x0, y0, rx, ry, rot float64, large, sweep bool, x1, y1 float64) [][2]float64 {
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 || x0 == x1 && y0 == y1 {
		return [][2]float64{{x1, y1}}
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
	ccx, ccy := cos*cxp-sin*cyp+(x0+x1)/2, sin*cxp+cos*cyp+(y0+y1)/2
	t0 := math.Atan2((y1p-cyp)/ry, (x1p-cxp)/rx)
	t1 := math.Atan2((-y1p-cyp)/ry, (-x1p-cxp)/rx)
	dt := t1 - t0
	if sweep && dt < 0 {
		dt += 2 * math.Pi
	} else if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	}
	n := max(4, int(math.Ceil(math.Abs(dt)/(math.Pi/2)*curveSteps/2)))
	pts := make([][2]float64, 0, n)
	for i := 1; i <= n; i++ {
		t := t0 + dt*float64(i)/float64(n)
		ex, ey := rx*math.Cos(t), ry*math.Sin(t)
		pts = append(pts, [2]float64{ccx + cos*ex - sin*ey, ccy + sin*ex + cos*ey})
	}
	pts[len(pts)-1] = [2]float64{x1, y1}
	return pts
}
