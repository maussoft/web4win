package engine

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html/atom"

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

// boxMatrix returns the transform of a box of style st, whose reference
// box is bb, in device pixels: its translate, rotate, scale and transform
// about its transform-origin. It returns false when there is none.
func boxMatrix(st *Style, bb Rect) (matrix4, bool) {
	return boxMatrixOffset(st, bb, nil)
}

// boxMatrixOffset is boxMatrix with the transform of offset-path, which
// offset returns for the origin, between scale and transform.
func boxMatrixOffset(st *Style, bb Rect, offset func(o [3]float64) (matrix4, bool)) (matrix4, bool) {
	if st.Transforms == [4]string{} && offset == nil {
		return identity4, false
	}
	o, ok := originPoint(st, st.TransformOrigin, bb)
	if !ok {
		o = [3]float64{bb.W / 2, bb.H / 2}
		if st.svgOrigin {
			o = [3]float64{}
		}
	}
	m := identity4
	has := false
	for _, i := range [4]int{1, 2, 3, 0} {
		if i == 0 && offset != nil {
			if t, ok := offset(o); ok {
				m, has = m.then(t), true
			}
		}
		v := st.Transforms[i]
		if v == "" {
			continue
		}
		t, ok := transformValue(st, i, v, bb)
		if !ok {
			return identity4, false
		}
		m, has = m.then(t), true
	}
	if !has {
		return identity4, false
	}
	x, y, z := bb.X+o[0], bb.Y+o[1], o[2]
	return translation3D(x, y, z).then(m).then(translation3D(-x, -y, -z)), true
}

// transformValue returns the transform of the value v of one of the
// properties of Style.Transforms: transform, translate, rotate or scale.
// It returns false when v is not a value of it.
func transformValue(st *Style, prop int, v string, bb Rect) (matrix4, bool) {
	f := css.Fields(v)
	if len(f) == 0 {
		return identity4, false
	}
	switch prop {
	case 1:
		if len(f) > 3 {
			return identity4, false
		}
		var t [3]float64
		for i, a := range f {
			var ok bool
			if t[i], ok = transformLength(st, a, [3]float64{bb.W, bb.H}[i], i < 2); !ok {
				return identity4, false
			}
		}
		return translation3D(t[0], t[1], t[2]), true
	case 2:
		// An axis, by name or as three numbers, before or after the
		// angle.
		axis := [3]float64{0, 0, 1}
		if len(f) == 1 {
			a, ok := transformAngle(f[0])
			return rotation3D(0, 0, 1, a), ok
		}
		ang, rest := f[0], f[1:]
		if _, ok := transformAngle(ang); !ok || len(f) == 4 && !angleUnit(ang) {
			ang, rest = f[len(f)-1], f[:len(f)-1]
		}
		a, ok := transformAngle(ang)
		if !ok {
			return identity4, false
		}
		switch len(rest) {
		case 1:
			i := strings.IndexByte("xyz", (strings.ToLower(rest[0]) + " ")[0])
			if i < 0 || len(rest[0]) != 1 {
				return identity4, false
			}
			axis = [3]float64{}
			axis[i] = 1
		case 3:
			for i, n := range rest {
				if axis[i], ok = css.Number(n); !ok {
					return identity4, false
				}
			}
		default:
			return identity4, false
		}
		return rotation3D(axis[0], axis[1], axis[2], a), true
	case 3:
		if len(f) > 3 {
			return identity4, false
		}
		k := [3]float64{1, 1, 1}
		for i, a := range f {
			n, ok := scaleFactor(a)
			if !ok {
				return identity4, false
			}
			k[i] = n
		}
		if len(f) == 1 {
			k[1] = k[0]
		}
		return matrix4{{k[0], 0, 0, 0}, {0, k[1], 0, 0}, {0, 0, k[2], 0}, {0, 0, 0, 1}}, true
	}
	return transformList(st, v, bb)
}

// validTransform tells whether v is a value of the property prop of
// Style.Transforms other than none.
func validTransform(st *Style, prop int, v string) bool {
	_, ok := transformValue(st, prop, v, Rect{W: 100, H: 100})
	return ok
}

// transformLength parses a length of a transform; a percentage, of base,
// only with pct.
func transformLength(st *Style, v string, base float64, pct bool) (float64, bool) {
	l, ok := st.length(v)
	if !ok || l.Auto || !pct && l.Resolve(100) != l.Resolve(0) {
		return 0, false
	}
	return l.Resolve(base), true
}

// lengthTokenRe matches a number with a unit.
var lengthTokenRe = regexp.MustCompile(`(?i)[-+]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:e[-+]?[0-9]+)?[a-z]+`)

// absLengths returns the value v of a property of the style st with its
// lengths in pixels, as what inherits it takes them.
func absLengths(st *Style, v string) string {
	if v == "" {
		return v
	}
	return lengthTokenRe.ReplaceAllStringFunc(v, func(t string) string {
		l, ok := st.length(t)
		if !ok || l.Auto {
			return t // an angle, or in the name of a function
		}
		return strconv.FormatFloat(l.Resolve(0)/max(st.scale, 1e-9), 'f', -1, 64) + "px"
	})
}

// angleUnit tells that v is an angle with a unit, not a bare zero.
func angleUnit(v string) bool {
	_, num := css.Number(v)
	return !num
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
		return p, true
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

// flat returns what m does to the plane z = 0, seen from the front.
func (m matrix4) flat() homography {
	var h homography
	for i, r := range [3]int{0, 1, 3} {
		h[i] = [3]float64{m[r][0], m[r][1], m[r][3]}
	}
	return h
}

// det returns the determinant of m.
func (m matrix4) det() float64 {
	d := 0.0
	for c := range 4 {
		var h homography
		for i := range 3 {
			k := 0
			for j := range 4 {
				if j != c {
					h[i][k] = m[i+1][j]
					k++
				}
			}
		}
		if c%2 == 0 {
			d += m[0][c] * h.det()
		} else {
			d -= m[0][c] * h.det()
		}
	}
	return d
}

// backFacing tells that m turns the back of the plane z = 0 to the
// viewer.
func (m matrix4) backFacing() bool {
	// The sign of how the inverse maps the direction to the viewer.
	return m.flat().det()*m.det() < -1e-12
}

// homography is a projective transform of the plane, by rows: it maps the
// column x, y, 1 to what is to be divided by its last one.
type homography [3][3]float64

func (h homography) det() float64 {
	return h[0][0]*(h[1][1]*h[2][2]-h[1][2]*h[2][1]) - h[0][1]*(h[1][0]*h[2][2]-h[1][2]*h[2][0]) + h[0][2]*(h[1][0]*h[2][1]-h[1][1]*h[2][0])
}

// affine returns h as a 2D transform, false when it is none, as what it
// shows is not all at one distance.
func (h homography) affine() (affine, bool) {
	w := h[2][2]
	if math.Abs(h[2][0]) > 1e-9 || math.Abs(h[2][1]) > 1e-9 || w <= 1e-9 {
		return identity, false
	}
	t := affine{h[0][0] / w, h[1][0] / w, h[0][1] / w, h[1][1] / w, h[0][2] / w, h[1][2] / w}
	for i, v := range t {
		// The rounding of sines and cosines would take a quarter turn
		// off the pixels.
		if r := math.Round(v); math.Abs(v-r) < 1e-9 {
			t[i] = r
		}
	}
	return t, true
}

// apply maps the point x, y; w is what it was divided by, which is not
// above zero behind the viewer.
func (h homography) apply(x, y float64) (px, py, w float64) {
	w = h[2][0]*x + h[2][1]*y + h[2][2]
	return (h[0][0]*x + h[0][1]*y + h[0][2]) / w, (h[1][0]*x + h[1][1]*y + h[1][2]) / w, w
}

// invert returns the inverse of h, up to a factor, false when it has
// none.
func (h homography) invert() (homography, bool) {
	d := h.det()
	if math.Abs(d) < 1e-12 || math.IsNaN(d) || math.IsInf(d, 0) {
		return h, false
	}
	var out homography
	for i := range 3 {
		for j := range 3 {
			a, b, c, e := (j+1)%3, (j+2)%3, (i+1)%3, (i+2)%3
			out[i][j] = (h[a][c]*h[b][e] - h[a][e]*h[b][c]) / d
		}
	}
	return out, true
}

// matrix4 returns the 2D transform m as a 3D one.
func (m affine) matrix4() matrix4 {
	return matrix4{{m[0], m[2], 0, m[4]}, {m[1], m[3], 0, m[5]}, {0, 0, 1, 0}, {0, 0, 0, 1}}
}

func translation3D(x, y, z float64) matrix4 {
	return matrix4{{1, 0, 0, x}, {0, 1, 0, y}, {0, 0, 1, z}, {0, 0, 0, 1}}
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
// property, false when it is not one.
func transformList(st *Style, v string, bb Rect) (matrix4, bool) {
	m := identity4
	for _, f := range css.Fields(v) {
		name, args, ok := css.Func(f)
		if !ok {
			return identity4, false
		}
		var as []string
		for _, g := range css.Groups(css.Fields(args)) {
			as = append(as, strings.Join(g, " "))
		}
		t, ok := transformFunc(st, name, as, bb)
		if !ok {
			return identity4, false
		}
		m = m.then(t)
	}
	return m, true
}

// transformFunc returns the transform of the function name of arguments
// as.
func transformFunc(st *Style, name string, as []string, bb Rect) (matrix4, bool) {
	n := len(as)
	// lengths parses the arguments as lengths, percentages of bases; a
	// base below zero takes none.
	lengths := func(bases ...float64) ([3]float64, bool) {
		var out [3]float64
		if n == 0 || n > len(bases) {
			return out, false
		}
		for i, a := range as {
			var ok bool
			if out[i], ok = transformLength(st, a, bases[i], bases[i] >= 0); !ok {
				return out, false
			}
		}
		return out, true
	}
	nums := func(as []string) ([]float64, bool) {
		var out []float64
		for _, a := range as {
			f, ok := css.Number(a)
			if !ok && strings.HasPrefix(name, "scale") {
				f, ok = scaleFactor(a)
			}
			if !ok {
				return nil, false
			}
			out = append(out, f)
		}
		return out, len(out) > 0
	}
	switch name {
	case "translate", "translate3d":
		l, ok := lengths(bb.W, bb.H, -1)
		return translation3D(l[0], l[1], l[2]), ok && (n == 3) == (name == "translate3d")
	case "translatex":
		l, ok := lengths(bb.W)
		return translation3D(l[0], 0, 0), ok
	case "translatey":
		l, ok := lengths(bb.H)
		return translation3D(0, l[0], 0), ok
	case "translatez":
		l, ok := lengths(-1)
		return translation3D(0, 0, l[0]), ok
	case "perspective":
		m := identity4
		if n == 1 && strings.EqualFold(as[0], "none") {
			return m, true
		}
		l, ok := lengths(-1)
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

// originPoint returns the point that v, a value of transform-origin or
// perspective-origin, is in a box bb, from its top left. It returns false
// when v is not a value of it.
func originPoint(st *Style, v string, bb Rect) (o [3]float64, ok bool) {
	f := css.Fields(v)
	if len(f) == 0 || len(f) > 3 {
		return o, false
	}
	if len(f) == 3 {
		if o[2], ok = transformLength(st, f[2], 0, false); !ok {
			return o, false
		}
		f = f[:2]
	}
	for i := range f {
		f[i] = strings.ToLower(f[i])
	}
	if len(f) == 1 {
		f = append(f, "center")
	}
	vertical := func(s string) bool { return s == "top" || s == "bottom" }
	horizontal := func(s string) bool { return s == "left" || s == "right" }
	if vertical(f[0]) || horizontal(f[1]) {
		// The other way around only as keywords.
		if f[0] != "center" && !vertical(f[0]) || f[1] != "center" && !horizontal(f[1]) {
			return o, false
		}
		f[0], f[1] = f[1], f[0]
	}
	for i, v := range f {
		base := [2]float64{bb.W, bb.H}[i]
		switch {
		case v == "center":
			o[i] = base / 2
		case i == 0 && v == "left", i == 1 && v == "top":
		case i == 0 && v == "right", i == 1 && v == "bottom":
			o[i] = base
		default:
			if o[i], ok = transformLength(st, v, base, true); !ok {
				return o, false
			}
		}
	}
	return o, true
}

// refBox returns the box of b that its transform is of, by its
// transform-box.
func refBox(b *Box, bb Rect) Rect {
	if b.st.TransformBox == "content-box" || b.st.TransformBox == "fill-box" {
		return inset(inset(bb, b.b), b.p)
	}
	return bb
}

// transformed tells that a transform applies to the box b.
func transformable(b *Box) bool {
	return b.kind != kInline && b.kind != kText && b.kind != kBr
}

// paintMatrix returns the transform of the box b in device pixels of the
// page as it is laid out, false when it has none. What layout moved it by
// is taken off, see translations.
func paintMatrix(b *Box) (matrix4, bool) {
	if !transformable(b) {
		return identity4, false
	}
	dx, dy := translation(b)
	bb := b.borderBox()
	if b.tfRef != nil {
		bb = *b.tfRef
	}
	bb.X, bb.Y = bb.X-dx, bb.Y-dy
	rb := refBox(b, bb)
	var offset func(o [3]float64) (matrix4, bool)
	if b.st.Motion != nil && b.motion != nil {
		offset = func(o [3]float64) (matrix4, bool) { return motionOffset(b, rb, o) }
	}
	m, ok := boxMatrixOffset(b.st, rb, offset)
	if !ok {
		return identity4, false
	}
	return m.then(translation3D(-dx, -dy, 0)), true
}

// perspectiveOf returns the perspective that the box b gives its
// children, false when it has none.
func perspectiveOf(b *Box) (matrix4, bool) {
	if b.st.Perspective == "" || !transformable(b) {
		return identity4, false
	}
	return perspective(b.st, b.borderBox())
}

// perspective returns the perspective of the style st for a box bb.
func perspective(st *Style, bb Rect) (matrix4, bool) {
	d, ok := transformLength(st, st.Perspective, 0, false)
	if !ok || d < 0 {
		return identity4, false
	}
	o, ok := originPoint(st, st.PerspectiveOrigin, bb)
	if !ok {
		o = [3]float64{bb.W / 2, bb.H / 2}
	}
	m := identity4
	m[3][2] = -1 / max(d, st.scale)
	x, y := bb.X+o[0], bb.Y+o[1]
	return translation3D(x, y, 0).then(m).then(translation3D(-x, -y, 0)), true
}

// keeps3D tells that the box b has its children in the 3D space that it
// is in itself: transform-style is preserve-3d, and nothing makes it paint
// as one flat group.
func keeps3D(b *Box) bool {
	return b.st.Preserve3D && transformable(b) && !b.st.grouped() && !clips(b) && (b.st.ClipRect == nil || !b.st.outOfFlow())
}

// boxParent returns the parent of b, without the anonymous boxes around
// it, or nil when that is an inline box split around b, which has no
// transforms.
func boxParent(b *Box) *Box {
	k := b.parent
	for k != nil && k.node == nil && k.parent != nil {
		k = k.parent
	}
	if k == nil || b.node == nil || b.node.Parent == nil || k.node == b.node.Parent || k.node == b.node {
		return k
	}
	var split func(a *Box) bool
	split = func(a *Box) bool {
		return slices.ContainsFunc(a.kids, func(c *Box) bool {
			return c.kind == kInline && c.node == b.node.Parent || c.node == nil && split(c)
		})
	}
	if split(k) {
		return nil
	}
	return k
}

// rootTransform returns the transform of the root element, false when it
// has none. The background of the canvas does not have it.
func rootTransform(b *Box) (affine, bool) {
	if !isHTMLRoot(b) {
		return identity, false
	}
	m, ok := paintMatrix(b)
	if !ok {
		return identity, false
	}
	return m.flat().affine()
}

// isHTMLRoot tells that b is the box of the root element of HTML.
func isHTMLRoot(b *Box) bool {
	return b.parent == nil && b.node != nil && b.node.DataAtom == atom.Html
}
