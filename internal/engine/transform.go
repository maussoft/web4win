package engine

import (
	"math"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// affine is a 2D transform (a, b, c, d, e, f): it maps x, y to
// a*x + c*y + e, b*x + d*y + f.
type affine [6]float64

var identity = affine{1, 0, 0, 1, 0, 0}

// then returns the transform that applies n first and then m.
func (m affine) then(n affine) affine {
	return affine{
		m[0]*n[0] + m[2]*n[1], m[1]*n[0] + m[3]*n[1],
		m[0]*n[2] + m[2]*n[3], m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4], m[1]*n[4] + m[3]*n[5] + m[5],
	}
}

// apply maps the point x, y.
func (m affine) apply(x, y float64) (float64, float64) {
	return m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]
}

// invert returns the inverse of m, false when it has none.
func (m affine) invert() (affine, bool) {
	det := m[0]*m[3] - m[1]*m[2]
	if det == 0 || math.IsNaN(det) {
		return identity, false
	}
	a, b, c, d := m[3]/det, -m[1]/det, -m[2]/det, m[0]/det
	return affine{a, b, c, d, -(a*m[4] + c*m[5]), -(b*m[4] + d*m[5])}, true
}

func translation2D(x, y float64) affine { return affine{1, 0, 0, 1, x, y} }

func rotation2D(deg float64) affine {
	s, c := math.Sincos(deg * math.Pi / 180)
	return affine{c, s, -s, c, 0, 0}
}

// boxTransform returns the transform of a box of style st, whose border
// box is bb, in device pixels: its transform, translate, rotate and scale
// about its transform-origin. It returns false when there is none, or it
// is not 2D.
func boxTransform(st *Style, bb Rect) (affine, bool) {
	if st.Transforms == [4]string{} {
		return identity, false
	}
	m := identity
	if v := st.Transforms[1]; v != "" {
		f := css.Fields(v)
		if len(f) < 1 || len(f) > 3 {
			return identity, false
		}
		var t [2]float64
		for i := range min(len(f), 2) {
			l, ok := st.length(f[i])
			if !ok || l.Auto {
				return identity, false
			}
			t[i] = l.Resolve([2]float64{bb.W, bb.H}[i])
		}
		m = m.then(translation2D(t[0], t[1]))
	}
	if v := st.Transforms[2]; v != "" {
		f := css.Fields(v)
		if len(f) == 2 && strings.EqualFold(f[0], "z") {
			f = f[1:]
		}
		a, ok := transformAngle(strings.Join(f, " "))
		if !ok {
			return identity, false
		}
		m = m.then(rotation2D(a))
	}
	if v := st.Transforms[3]; v != "" {
		f := css.Fields(v)
		if len(f) < 1 || len(f) > 3 {
			return identity, false
		}
		var k []float64
		for _, a := range f {
			n, ok := scaleFactor(a)
			if !ok {
				return identity, false
			}
			k = append(k, n)
		}
		if len(k) == 1 {
			k = append(k, k[0])
		}
		m = m.then(affine{k[0], 0, 0, k[1], 0, 0})
	}
	if v := st.Transforms[0]; v != "" {
		t, ok := transformList(st, v, bb)
		if !ok {
			return identity, false
		}
		m = m.then(t)
	}
	ox, oy, ok := transformOrigin(st, bb)
	if !ok {
		return identity, false
	}
	return translation2D(ox, oy).then(m).then(translation2D(-ox, -oy)), true
}

// transformAngle parses an angle of a transform, in degrees: a unitless
// zero is one.
func transformAngle(v string) (float64, bool) {
	v = strings.TrimSpace(v)
	if f, ok := css.Number(v); ok {
		return f, f == 0
	}
	if d, ok := css.EvalMath(v, nil); ok && d.Unit == "deg" {
		return d.V, true
	}
	return 0, false
}

// scaleFactor parses a number or a percentage of a scale.
func scaleFactor(v string) (float64, bool) {
	if f, ok := css.Number(v); ok {
		return f, true
	}
	if p, ok := css.Percent(v); ok {
		return p / 100, true
	}
	return 0, false
}

// matrix4 is a 3D transform, by rows: it maps the column x, y, z, 1.
type matrix4 [4][4]float64

var identity4 = matrix4{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, 0, 0, 1}}

// then returns the transform that applies n first and then m.
func (m matrix4) then(n matrix4) matrix4 {
	var out matrix4
	for i := range 4 {
		for j := range 4 {
			for k := range 4 {
				out[i][j] += m[i][k] * n[k][j]
			}
		}
	}
	return out
}

// flat returns what m does to the plane z = 0, seen from the front, false
// when that is no 2D transform, as it is not seen at one distance.
func (m matrix4) flat() (affine, bool) {
	w := m[3][3]
	if math.Abs(m[3][0]) > 1e-9 || math.Abs(m[3][1]) > 1e-9 || w <= 1e-9 {
		return identity, false
	}
	return affine{m[0][0] / w, m[1][0] / w, m[0][1] / w, m[1][1] / w, m[0][3] / w, m[1][3] / w}, true
}

// matrix4 returns the 2D transform m as a 3D one.
func (m affine) matrix4() matrix4 {
	return matrix4{{m[0], m[2], 0, m[4]}, {m[1], m[3], 0, m[5]}, {0, 0, 1, 0}, {0, 0, 0, 1}}
}

// rotation3D turns by deg about the axis x, y, z.
func rotation3D(x, y, z, deg float64) matrix4 {
	l := math.Sqrt(x*x + y*y + z*z)
	if l == 0 {
		return identity4
	}
	x, y, z = x/l, y/l, z/l
	s, c := math.Sincos(deg * math.Pi / 180)
	k := 1 - c
	return matrix4{
		{x*x*k + c, x*y*k - z*s, x*z*k + y*s, 0},
		{x*y*k + z*s, y*y*k + c, y*z*k - x*s, 0},
		{x*z*k - y*s, y*z*k + x*s, z*z*k + c, 0},
		{0, 0, 0, 1},
	}
}

// transformList returns the transform of the value v of the transform
// property, false when what it shows of the box is not a 2D transform of
// it.
func transformList(st *Style, v string, bb Rect) (affine, bool) {
	m := identity4
	for _, f := range css.Fields(v) {
		name, args, ok := css.Func(f)
		if !ok {
			return identity, false
		}
		var as []string
		for _, g := range css.Groups(css.Fields(args)) {
			as = append(as, strings.Join(g, " "))
		}
		t, ok := transformFunc(st, name, as, bb)
		if !ok {
			return identity, false
		}
		m = m.then(t)
	}
	return m.flat()
}

// transformFunc returns the transform of the function name of arguments
// as.
func transformFunc(st *Style, name string, as []string, bb Rect) (matrix4, bool) {
	n := len(as)
	// lengths parses the arguments as lengths, percentages of bases.
	lengths := func(bases ...float64) ([3]float64, bool) {
		var out [3]float64
		if n == 0 || n > len(bases) {
			return out, false
		}
		for i, a := range as {
			l, ok := st.length(a)
			if !ok || l.Auto {
				return out, false
			}
			out[i] = l.Resolve(bases[i])
		}
		return out, true
	}
	move := func(x, y, z float64) matrix4 {
		return matrix4{{1, 0, 0, x}, {0, 1, 0, y}, {0, 0, 1, z}, {0, 0, 0, 1}}
	}
	nums := func(as []string) ([]float64, bool) {
		var out []float64
		for _, a := range as {
			f, ok := scaleFactor(a)
			if !ok {
				return nil, false
			}
			out = append(out, f)
		}
		return out, len(out) > 0
	}
	switch name {
	case "translate", "translate3d":
		l, ok := lengths(bb.W, bb.H, 0)
		return move(l[0], l[1], l[2]), ok && (n == 3) == (name == "translate3d")
	case "translatex":
		l, ok := lengths(bb.W)
		return move(l[0], 0, 0), ok
	case "translatey":
		l, ok := lengths(bb.H)
		return move(0, l[0], 0), ok
	case "translatez":
		l, ok := lengths(0)
		return move(0, 0, l[0]), ok
	case "perspective":
		m := identity4
		if n == 1 && strings.EqualFold(as[0], "none") {
			return m, true
		}
		l, ok := lengths(0)
		m[3][2] = -1 / max(l[0], st.scale)
		return m, ok && l[0] >= 0
	case "scale", "scalex", "scaley", "scalez", "scale3d":
		k, ok := nums(as)
		if !ok || name != "scale" && name != "scale3d" && n != 1 || name == "scale" && n > 2 || name == "scale3d" && n != 3 {
			return identity4, false
		}
		x, y, z := 1.0, 1.0, 1.0
		switch name {
		case "scalex":
			x = k[0]
		case "scaley":
			y = k[0]
		case "scalez":
			z = k[0]
		case "scale3d":
			x, y, z = k[0], k[1], k[2]
		default:
			x, y = k[0], k[len(k)-1]
		}
		return matrix4{{x, 0, 0, 0}, {0, y, 0, 0}, {0, 0, z, 0}, {0, 0, 0, 1}}, true
	case "rotate", "rotatez", "rotatex", "rotatey", "rotate3d":
		axis := []float64{0, 0, 1}
		ok := n == 1
		switch name {
		case "rotatex":
			axis = []float64{1, 0, 0}
		case "rotatey":
			axis = []float64{0, 1, 0}
		case "rotate3d":
			if n != 4 {
				return identity4, false
			}
			axis, ok = nums(as[:3])
		}
		if !ok {
			return identity4, false
		}
		a, ok := transformAngle(as[n-1])
		return rotation3D(axis[0], axis[1], axis[2], a), ok
	case "skew", "skewx", "skewy":
		if n < 1 || n > 2 || name != "skew" && n != 1 {
			return identity4, false
		}
		ax, ok := transformAngle(as[0])
		ay := 0.0
		if ok && n == 2 {
			ay, ok = transformAngle(as[1])
		}
		if name == "skewy" {
			ax, ay = 0, ax
		}
		return affine{1, math.Tan(ay * math.Pi / 180), math.Tan(ax * math.Pi / 180), 1, 0, 0}.matrix4(), ok
	case "matrix":
		k, ok := nums(as)
		if !ok || n != 6 {
			return identity4, false
		}
		return affine{k[0], k[1], k[2], k[3], k[4] * st.scale, k[5] * st.scale}.matrix4(), true
	case "matrix3d":
		k, ok := nums(as)
		if !ok || n != 16 {
			return identity4, false
		}
		var m matrix4
		for i := range 4 {
			for j := range 4 {
				m[i][j] = k[j*4+i]
			}
			if i < 3 {
				m[i][3] *= st.scale
				m[3][i] /= st.scale
			}
		}
		return m, true
	}
	return identity4, false
}

// transformOrigin returns the point of the page that the transform of a
// box of style st with border box bb is about.
func transformOrigin(st *Style, bb Rect) (float64, float64, bool) {
	f := css.Fields(st.TransformOrigin)
	if len(f) == 0 {
		return bb.X + bb.W/2, bb.Y + bb.H/2, true
	}
	if len(f) > 3 {
		return 0, 0, false
	}
	f = f[:min(len(f), 2)]
	if len(f) == 1 {
		f = append(f, "center")
	}
	vertical := func(s string) bool { return s == "top" || s == "bottom" }
	horizontal := func(s string) bool { return s == "left" || s == "right" }
	if vertical(f[0]) || horizontal(f[1]) {
		f[0], f[1] = f[1], f[0]
	}
	var o [2]float64
	for i, v := range f {
		base := [2]float64{bb.W, bb.H}[i]
		switch v {
		case "left", "top":
			o[i] = 0
		case "center":
			o[i] = base / 2
		case "right", "bottom":
			o[i] = base
		default:
			l, ok := st.length(v)
			if !ok || l.Auto {
				return 0, 0, false
			}
			o[i] = l.Resolve(base)
		}
	}
	return bb.X + o[0], bb.Y + o[1], true
}

// paintTransform returns the transform that the box b is painted with, in
// device pixels of the page as it is laid out, false when it has none
// or it only translates, which layout did, see translations.
func paintTransform(b *Box) (affine, bool) {
	dx, dy := translation(b)
	bb := b.borderBox()
	bb.X, bb.Y = bb.X-dx, bb.Y-dy
	t, ok := boxTransform(b.st, bb)
	if !ok {
		return identity, false
	}
	t = t.then(translation2D(-dx, -dy))
	for i, v := range identity {
		if math.Abs(t[i]-v) > 1e-9 {
			return t, true
		}
	}
	return identity, false
}
