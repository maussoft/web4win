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
	var cmd byte
	for i < len(d) {
		c := d[i]
		up := c &^ 0x20
		if up == 'B' && !first {
			// A bearing of 0, which changes nothing, is left out;
			// others are not drawn.
			i++
			skip(false)
			a, ok := number()
			if v, err := strconv.ParseFloat(a, 64); !ok || err != nil || v != 0 {
				break
			}
			skip(false)
			if i < len(d) && d[i] == ',' {
				i++
				skip(false)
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
		b.WriteByte(cmd)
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

// PathLength returns the length of path data d, 0 when it has arcs or is
// not valid.
func PathLength(d string) float64 {
	f := strings.Fields(CleanPath(d))
	var x, y, sx, sy, cx, cy float64 // current, subpath start, last control point
	var last byte
	total := 0.0
	curve := func(pts [][2]float64) {
		// Flattened into 32 lines.
		px, py := pts[0][0], pts[0][1]
		for i := 1; i <= 32; i++ {
			t := float64(i) / 32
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
		if up == 'A' {
			return 0
		}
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
