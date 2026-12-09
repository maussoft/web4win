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

// transformList returns the transform of the value v of the transform
// property, false when a function of it is not 2D.
func transformList(st *Style, v string, bb Rect) (affine, bool) {
	m := identity
	for _, f := range css.Fields(v) {
		name, args, ok := css.Func(f)
		if !ok {
			return identity, false
		}
		var as []string
		for _, g := range css.Groups(css.Fields(args)) {
			as = append(as, strings.Join(g, " "))
		}
		n := len(as)
		length := func(i int, base float64) (float64, bool) {
			l, ok := st.length(as[i])
			if !ok || l.Auto {
				return 0, false
			}
			return l.Resolve(base), true
		}
		nums := func() ([]float64, bool) {
			var out []float64
			for _, a := range as {
				f, ok := scaleFactor(a)
				if !ok {
					return nil, false
				}
				out = append(out, f)
			}
			return out, true
		}
		var t affine
		switch name {
		case "translate", "translate3d", "translatex", "translatey", "translatez":
			var x, y float64
			ok := true
			switch {
			case name == "translatey" && n == 1:
				y, ok = length(0, bb.H)
			case name == "translatez" && n == 1:
			case (name == "translatex" || name == "translate") && n >= 1 || name == "translate3d" && n == 3:
				x, ok = length(0, bb.W)
				if ok && n > 1 {
					y, ok = length(1, bb.H)
				}
			default:
				ok = false
			}
			if !ok {
				return identity, false
			}
			t = translation2D(x, y)
		case "scale", "scalex", "scaley", "scale3d":
			k, ok := nums()
			if !ok || n == 0 || n > 3 {
				return identity, false
			}
			switch {
			case name == "scalex":
				t = affine{k[0], 0, 0, 1, 0, 0}
			case name == "scaley":
				t = affine{1, 0, 0, k[0], 0, 0}
			case n == 1:
				t = affine{k[0], 0, 0, k[0], 0, 0}
			default:
				t = affine{k[0], 0, 0, k[1], 0, 0}
			}
		case "rotate", "rotatez":
			if n != 1 {
				return identity, false
			}
			a, ok := transformAngle(as[0])
			if !ok {
				return identity, false
			}
			t = rotation2D(a)
		case "skew", "skewx", "skewy":
			var ax, ay float64
			ok := n >= 1 && n <= 2
			if ok {
				ax, ok = transformAngle(as[0])
			}
			if ok && n == 2 {
				ay, ok = transformAngle(as[1])
			}
			if !ok || name != "skew" && n != 1 {
				return identity, false
			}
			if name == "skewy" {
				ax, ay = 0, ax
			}
			t = affine{1, math.Tan(ay * math.Pi / 180), math.Tan(ax * math.Pi / 180), 1, 0, 0}
		case "matrix":
			k, ok := nums()
			if !ok || n != 6 {
				return identity, false
			}
			t = affine{k[0], k[1], k[2], k[3], k[4] * st.scale, k[5] * st.scale}
		default:
			return identity, false
		}
		m = m.then(t)
	}
	return m, true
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

// svgBoxTransform returns the transform of the outer svg element b, in
// device pixels of the page as it is laid out, false when it has none
// or it only translates, which layout did, see translations.
func svgBoxTransform(b *Box) (affine, bool) {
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
