package engine

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/svg"
	xhtml "golang.org/x/net/html"
)

// The transforms of SVG elements: the transform attribute, whose syntax is
// that of SVG, and the transform properties of CSS over it. The renderer
// is given one matrix for all of them.

// svgTransformProp tells which of Style.Transforms a property is, -1 when
// it is none.
func svgTransformProp(p string) int {
	switch p {
	case "transform", "-webkit-transform":
		return 0
	case "translate":
		return 1
	case "rotate":
		return 2
	case "scale":
		return 3
	}
	return -1
}

// svgTransformDecl tells whether the value v of the property p is valid,
// when it is one of those that transform an element. Others are not
// checked.
func svgTransformDecl(p, v string) bool {
	st := &Style{scale: 1, FontSize: 16}
	lv := strings.ToLower(v)
	if strings.Contains(lv, "var(") || cssWideKeyword(lv) {
		return true
	}
	if i := svgTransformProp(p); i >= 0 {
		return lv == "none" || validTransform(st, i, lv)
	}
	if p == "transform-origin" {
		_, ok := originPoint(st, lv, Rect{})
		return ok
	}
	return true
}

// svgFuncRe matches a function of the transform attribute, and the commas
// and spaces before it.
var svgFuncRe = regexp.MustCompile(`^[\s,]*([A-Za-z]+)\s*\(([^()]*)\)`)

// svgNumberRe matches a number of it, and what is before it.
var svgNumberRe = regexp.MustCompile(`^(\s*,?\s*)([-+]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][-+]?[0-9]+)?)`)

// parseSVGTransform reads a transform attribute: a list of functions of
// numbers without units, false when it is not that, as it then is none.
func parseSVGTransform(v string) (affine, bool) {
	m := identity
	for v = strings.TrimSpace(v); v != ""; v = strings.TrimSpace(v) {
		f := svgFuncRe.FindStringSubmatch(v)
		if f == nil {
			return identity, false
		}
		v = v[len(f[0]):]
		var n []float64
		args := strings.TrimSpace(f[2])
		for args != "" {
			a := svgNumberRe.FindStringSubmatch(args)
			if a == nil || len(n) == 0 && a[1] != "" {
				return identity, false
			}
			k, err := strconv.ParseFloat(a[2], 64)
			if err != nil {
				return identity, false
			}
			n = append(n, k)
			args = strings.TrimSpace(args[len(a[0]):])
		}
		var t affine
		switch {
		case f[1] == "matrix" && len(n) == 6:
			t = affine(n)
		case f[1] == "translate" && len(n) == 1:
			t = translation2D(n[0], 0)
		case f[1] == "translate" && len(n) == 2:
			t = translation2D(n[0], n[1])
		case f[1] == "scale" && len(n) == 1:
			t = affine{n[0], 0, 0, n[0], 0, 0}
		case f[1] == "scale" && len(n) == 2:
			t = affine{n[0], 0, 0, n[1], 0, 0}
		case f[1] == "rotate" && len(n) == 1:
			t = rotation2D(n[0])
		case f[1] == "rotate" && len(n) == 3:
			t = translation2D(n[1], n[2]).then(rotation2D(n[0])).then(translation2D(-n[1], -n[2]))
		case f[1] == "skewX" && len(n) == 1:
			t = affine{1, 0, math.Tan(n[0] * math.Pi / 180), 1, 0, 0}
		case f[1] == "skewY" && len(n) == 1:
			t = affine{1, math.Tan(n[0] * math.Pi / 180), 0, 1, 0, 0}
		default:
			return identity, false
		}
		m = m.then(t)
	}
	return m, true
}

// svgMatrix writes m as a transform attribute.
func svgMatrix(m affine) string {
	for i, v := range m {
		// The rounding of sines and cosines would take a quarter turn
		// off the pixels.
		if r := math.Round(v); math.Abs(v-r) < 1e-9 {
			m[i] = r
		}
	}
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	return fmt.Sprintf("matrix(%s %s %s %s %s %s)", f(m[0]), f(m[1]), f(m[2]), f(m[3]), f(m[4]), f(m[5]))
}

// svgTransformAttr writes the transform attribute v as a matrix, or as
// nothing when it is not valid.
func svgTransformAttr(v string) string {
	m, ok := parseSVGTransform(v)
	if !ok || m == identity {
		return ""
	}
	return svgMatrix(m)
}

// transformOf returns the transform of the element c, which has the
// transform attribute attr, the properties props and the other attributes
// attrs: "" when it has none. motion is a transform after its own.
func (w *svgWriter) transformOf(c *xhtml.Node, attr, motion string, props map[string]string, attrs [][2]string, env svgEnv) string {
	st := &Style{scale: 1, FontSize: env.fs, svgOrigin: true, vw: w.size[0], vh: w.size[1]}
	for p, v := range props {
		i := svgTransformProp(p)
		if lv := strings.ToLower(v); i >= 0 && validTransform(st, i, lv) {
			st.Transforms[i] = lv
		}
	}
	if v, ok := props["transform"]; (!ok || cssWideKeyword(strings.ToLower(v))) && attr != "" {
		// The attribute is below every rule, in the syntax of SVG.
		if m := svgTransformAttr(attr); m != "" {
			st.Transforms[0] = strings.ReplaceAll(m, " ", ",")
		}
	}
	mm := identity
	if motion != "" {
		mm, _ = parseSVGTransform(motion)
	}
	// offset-path, its path in the user space of the element.
	for _, p := range []string{"offset", "offset-path", "offset-distance", "offset-position", "offset-anchor", "offset-rotate"} {
		if v, ok := props[p]; ok {
			st.setOffset(p, v, w.base())
		}
	}
	if st.Motion != nil && st.Motion.url != "" {
		st.Motion = nil // of SVG shapes in other elements: not done
	}
	if st.Transforms == [4]string{} && st.Motion == nil {
		if mm == identity {
			return ""
		}
		return svgMatrix(mm)
	}
	origin := props["transform-origin"]
	if origin == "" {
		// As an attribute it may have numbers without units.
		f := strings.Fields(strings.ToLower(strings.ReplaceAll(attrOf(c, "transform-origin"), ",", " ")))
		for i, v := range f {
			if _, err := strconv.ParseFloat(v, 64); err == nil {
				f[i] += "px"
			}
		}
		origin = strings.Join(f, " ")
	}
	st.TransformOrigin = strings.ToLower(origin)
	box := Rect{W: w.vp[0], H: w.vp[1]}
	switch b := strings.ToLower(props["transform-box"]); b {
	case "fill-box", "content-box", "stroke-box", "border-box":
		// A stroke that does not scale is only known after the
		// transform: then it is the fill box.
		stroke := (b == "stroke-box" || b == "border-box") && !w.nonScaling(c, props, env)
		x, y, bw, bh, ok := svgShapeBox(c, attrs, stroke)
		if !ok {
			x, y, bw, bh = 0, 0, 0, 0
		}
		box = Rect{x, y, bw, bh}
	}
	var offset func(o [3]float64) (matrix4, bool)
	if st.Motion != nil {
		mb := &Box{st: st, motion: &motionCB{icb: Rect{W: w.vp[0], H: w.vp[1]}, user: true}}
		offset = func(o [3]float64) (matrix4, bool) { return motionOffset(mb, box, o) }
	}
	m, ok := boxMatrixOffset(st, box, offset)
	if !ok {
		return ""
	}
	if pm, ok := w.rootPerspective(c, env); ok {
		m = pm.then(m)
	}
	t, ok := m.flat().affine()
	if !ok {
		return ""
	}
	if t = t.then(mm); t == identity {
		return ""
	}
	return svgMatrix(t)
}

// nonScaling tells that the element c, of properties props, or one in it
// has a stroke that does not scale.
func (w *svgWriter) nonScaling(c *xhtml.Node, props map[string]string, env svgEnv) bool {
	v, ok := props["vector-effect"]
	if !ok {
		v = attrOf(c, "vector-effect")
	}
	if strings.EqualFold(strings.TrimSpace(v), "non-scaling-stroke") {
		return true
	}
	for k := c.FirstChild; k != nil; k = k.NextSibling {
		if k.Type != xhtml.ElementNode || k.Namespace != "svg" {
			continue
		}
		if kp, _ := w.props(k, env); w.nonScaling(k, kp, env) {
			return true
		}
	}
	return false
}

// rootPerspective returns the perspective that the outer svg element gives
// its child c, in the user space of c, false when it gives none.
func (w *svgWriter) rootPerspective(c *xhtml.Node, env svgEnv) (matrix4, bool) {
	p := c.Parent
	if w.st == nil || w.st.Perspective == "" || w.ext != nil || p == nil || p.Data != "svg" || p.Parent != nil && p.Parent.Namespace == "svg" {
		return identity4, false
	}
	st := *w.st
	sc := max(st.scale, 1e-9)
	m, ok := perspective(&st, Rect{W: w.size[0] * sc, H: w.size[1] * sc})
	if !ok {
		return identity4, false
	}
	// From device pixels to those of CSS, and through the viewBox.
	view := affine{sc, 0, 0, sc, 0, 0}
	if v, ok := svg.TransformMatrix(env.ctm); ok && env.ctm != "" {
		view = view.then(affine(v))
	}
	inv, ok := view.invert()
	if !ok {
		return identity4, false
	}
	// The depth is in CSS pixels, also in a viewBox.
	from, to := view.matrix4(), inv.matrix4()
	from[2][2], to[2][2] = sc, 1/sc
	return to.then(m).then(from), true
}
