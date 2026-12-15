package svg

import (
	"math"
	"strconv"
	"strings"
)

// pathArgs is the number of arguments of each segment of a command of
// path data.
var pathArgs = map[byte]int{'M': 2, 'L': 2, 'H': 1, 'V': 1, 'C': 6, 'S': 4, 'Q': 4, 'T': 2, 'A': 7, 'Z': 0}

// CleanPath returns path data d as far as it is valid, as SVG 2 has it
// drawn up to its first error, with each segment its own command letter
// and the numbers apart.
func CleanPath(d string) string {
	var b strings.Builder
	i := 0
	skip := func(comma bool) {
		for i < len(d) {
			c := d[i]
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || comma && c == ',' {
				i++
				continue
			}
			break
		}
	}
	number := func() (string, bool) {
		j := i
		if j < len(d) && (d[j] == '+' || d[j] == '-') {
			j++
		}
		digits := false
		for j < len(d) && d[j] >= '0' && d[j] <= '9' {
			j++
			digits = true
		}
		if j < len(d) && d[j] == '.' {
			j++
			for j < len(d) && d[j] >= '0' && d[j] <= '9' {
				j++
				digits = true
			}
		}
		if !digits {
			return "", false
		}
		if j < len(d) && (d[j] == 'e' || d[j] == 'E') {
			k := j + 1
			if k < len(d) && (d[k] == '+' || d[k] == '-') {
				k++
			}
			if k < len(d) && d[k] >= '0' && d[k] <= '9' {
				for k < len(d) && d[k] >= '0' && d[k] <= '9' {
					k++
				}
				j = k
			}
		}
		n := d[i:j]
		i = j
		return n, true
	}
	flag := func() (string, bool) {
		if i < len(d) && (d[i] == '0' || d[i] == '1') {
			i++
			return d[i-1 : i], true
		}
		return "", false
	}
	skip(false)
	first := true
	bearing := 0.0
	var cmd byte
	for i < len(d) {
		c := d[i]
		up := c &^ 0x20
		if up == 'B' && !first {
			// The bearing turns what relative commands after it draw.
			i++
			skip(false)
			any := false
			for {
				a, ok := number()
				v, err := strconv.ParseFloat(a, 64)
				if !ok || err != nil {
					break
				}
				if any = true; c == 'B' {
					bearing = 0
				}
				bearing += v
				skip(true)
			}
			if !any {
				break
			}
			cmd = 0
			continue
		}
		if _, ok := pathArgs[up]; ok && (c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			if first && up != 'M' {
				break
			}
			cmd = c
			i++
			skip(false)
			if up == 'Z' {
				b.WriteString(string(c) + " ")
				first = false
				continue
			}
		} else if cmd == 0 || cmd&^0x20 == 'Z' {
			break
		}
		// A segment of cmd: all its arguments, or the data ends here.
		n := pathArgs[cmd&^0x20]
		args := make([]string, 0, n)
		ok := true
		for k := range n {
			if k > 0 {
				skip(true)
			}
			var a string
			if cmd&^0x20 == 'A' && (k == 3 || k == 4) {
				a, ok = flag()
			} else {
				a, ok = number()
			}
			if !ok {
				break
			}
			args = append(args, a)
		}
		if !ok {
			break
		}
		if out, turned := turnSegment(cmd, args, bearing); bearing != 0 {
			b.WriteByte(out)
			args = turned
		} else {
			b.WriteByte(cmd)
		}
		b.WriteString(strings.Join(args, " "))
		b.WriteByte(' ')
		first = false
		// After a moveto, the pairs that follow are linetos.
		if cmd == 'M' {
			cmd = 'L'
		} else if cmd == 'm' {
			cmd = 'l'
		}
		skip(false)
		if i < len(d) && d[i] == ',' {
			i++
			skip(false)
		}
	}
	return strings.TrimSpace(b.String())
}

// turnSegment returns the segment of the command cmd with arguments args
// turned by deg degrees about the current point, when it is relative to
// that.
func turnSegment(cmd byte, args []string, deg float64) (byte, []string) {
	if cmd < 'a' {
		return cmd, args
	}
	v := make([]float64, len(args))
	for i, a := range args {
		v[i], _ = strconv.ParseFloat(a, 64)
	}
	sin, cos := math.Sincos(deg * math.Pi / 180)
	switch cmd {
	case 'h':
		cmd, v = 'l', []float64{v[0], 0}
	case 'v':
		cmd, v = 'l', []float64{0, v[0]}
	}
	i := 0
	if cmd == 'a' {
		v[2] += deg
		i = 5
	}
	for ; i+1 < len(v); i += 2 {
		v[i], v[i+1] = v[i]*cos-v[i+1]*sin, v[i]*sin+v[i+1]*cos
	}
	out := make([]string, len(v))
	for i := range v {
		out[i] = strconv.FormatFloat(math.Round(v[i]*1e9)/1e9, 'f', -1, 64)
	}
	return cmd, out
}

// PathLength returns the length of path data d, 0 when it has arcs or is
// not valid.
func PathLength(d string) float64 {
	f := strings.Fields(CleanPath(d))
	var x, y, sx, sy, cx, cy float64 // current, subpath start, last control point
	var last byte
	total := 0.0
	curve := func(pts [][2]float64) {
		// Flattened into 256 lines.
		px, py := pts[0][0], pts[0][1]
		for i := 1; i <= 256; i++ {
			t := float64(i) / 256
			var qx, qy float64
			if len(pts) == 3 {
				u := 1 - t
				qx = u*u*pts[0][0] + 2*u*t*pts[1][0] + t*t*pts[2][0]
				qy = u*u*pts[0][1] + 2*u*t*pts[1][1] + t*t*pts[2][1]
			} else {
				u := 1 - t
				qx = u*u*u*pts[0][0] + 3*u*u*t*pts[1][0] + 3*u*t*t*pts[2][0] + t*t*t*pts[3][0]
				qy = u*u*u*pts[0][1] + 3*u*u*t*pts[1][1] + 3*u*t*t*pts[2][1] + t*t*t*pts[3][1]
			}
			total += math.Hypot(qx-px, qy-py)
			px, py = qx, qy
		}
	}
	for i := 0; i < len(f); {
		cmd := f[i][0]
		up := cmd &^ 0x20
		rel := cmd != up
		n := pathArgs[up]
		args := make([]float64, n)
		if i+n-1 >= len(f) {
			return 0
		}
		for k := range n {
			s := f[i+k]
			if k == 0 {
				s = s[1:]
			}
			v, err := strconv.ParseFloat(s, 64)
			if err != nil {
				return 0
			}
			args[k] = v
		}
		i += max(n, 1)
		ox, oy := 0.0, 0.0
		if rel {
			ox, oy = x, y
		}
		switch up {
		case 'M':
			x, y = ox+args[0], oy+args[1]
			sx, sy = x, y
		case 'L':
			nx, ny := ox+args[0], oy+args[1]
			total += math.Hypot(nx-x, ny-y)
			x, y = nx, ny
		case 'H':
			nx := ox + args[0]
			total += math.Abs(nx - x)
			x = nx
		case 'V':
			ny := oy + args[0]
			total += math.Abs(ny - y)
			y = ny
		case 'Z':
			total += math.Hypot(sx-x, sy-y)
			x, y = sx, sy
		case 'A':
			nx, ny := ox+args[5], oy+args[6]
			total += arcLength(x, y, args[0], args[1], args[2], args[3] != 0, args[4] != 0, nx, ny)
			x, y = nx, ny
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
			curve(pts)
			cx, cy = pts[len(pts)-2][0], pts[len(pts)-2][1]
			x, y = pts[len(pts)-1][0], pts[len(pts)-1][1]
		}
		last = up
	}
	return total
}

// arcLength returns the length of the elliptical arc from x1, y1 to x2,
// y2 with radii rx and ry turned by phi degrees, and the large-arc and
// sweep flags, from its centre (SVG 2, B.2.4), flattened.
func arcLength(x1, y1, rx, ry, phi float64, large, sweep bool, x2, y2 float64) float64 {
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 {
		return math.Hypot(x2-x1, y2-y1)
	}
	if x1 == x2 && y1 == y2 {
		return 0
	}
	sin, cos := math.Sincos(phi * math.Pi / 180)
	dx, dy := (x1-x2)/2, (y1-y2)/2
	px, py := cos*dx+sin*dy, -sin*dx+cos*dy
	// Radii too small are scaled up.
	if l := px*px/(rx*rx) + py*py/(ry*ry); l > 1 {
		rx, ry = rx*math.Sqrt(l), ry*math.Sqrt(l)
	}
	num := rx*rx*ry*ry - rx*rx*py*py - ry*ry*px*px
	den := rx*rx*py*py + ry*ry*px*px
	k := 0.0
	if den > 0 && num > 0 {
		k = math.Sqrt(num / den)
	}
	if large == sweep {
		k = -k
	}
	cx, cy := k*rx*py/ry, -k*ry*px/rx
	angle := func(ux, uy, vx, vy float64) float64 {
		return math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
	}
	t1 := angle(1, 0, (px-cx)/rx, (py-cy)/ry)
	dt := angle((px-cx)/rx, (py-cy)/ry, (-px-cx)/rx, (-py-cy)/ry)
	if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	} else if sweep && dt < 0 {
		dt += 2 * math.Pi
	}
	const n = 1024
	total := 0.0
	qx, qy := rx*math.Cos(t1), ry*math.Sin(t1)
	for i := 1; i <= n; i++ {
		t := t1 + dt*float64(i)/n
		ex, ey := rx*math.Cos(t), ry*math.Sin(t)
		total += math.Hypot(ex-qx, ey-qy)
		qx, qy = ex, ey
	}
	return total
}
