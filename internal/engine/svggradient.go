package engine

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
	xhtml "golang.org/x/net/html"
)

// The renderer knows no gradients that refer to another one, nor ones
// with colours mixed in linear light: both are written out in full.

// svgGradientAttrs are the attributes that a gradient that one refers to
// gives it, when it does not have them itself.
var svgGradientAttrs = []string{"gradientUnits", "gradientTransform", "spreadMethod", "x1", "y1", "x2", "y2", "cx", "cy", "r", "fx", "fy", "fr"}

// linearSteps is the number of stops that stand in for the colours
// between two that are mixed in linear light.
const linearSteps = 16

// gradients returns the gradient g and those it refers to, one through the
// other. One in text is not rendered, and is none.
func (w *svgWriter) gradients(g *xhtml.Node) []svgPatternRef {
	var out []svgPatternRef
	r := svgPatternRef{g, w.ext, w.extURL}
	for r.n != nil && r.n.Namespace == "svg" && (r.n.Data == "linearGradient" || r.n.Data == "radialGradient") {
		if slices.ContainsFunc(out, func(o svgPatternRef) bool { return o.n == r.n }) {
			break
		}
		for a := r.n.Parent; a != nil; a = a.Parent {
			if a.Namespace == "svg" && a.Data == "text" {
				return out
			}
		}
		out = append(out, r)
		href := strings.TrimSpace(attrOf(r.n, "href"))
		if href == "" {
			href = strings.TrimSpace(attrOf(r.n, "xlink:href"))
		}
		var next svgPatternRef
		w.inDoc(r, func() { next.n, next.ext, next.url = w.useRef(href) })
		r = next
	}
	return out
}

// stopsOf returns the gradient among gs that has the stops, the first one
// with any, with a nil element for none.
func stopsOf(gs []svgPatternRef) svgPatternRef {
	for _, g := range gs {
		for k := g.n.FirstChild; k != nil; k = k.NextSibling {
			if k.Type == xhtml.ElementNode && k.Namespace == "svg" && k.Data == "stop" {
				return g
			}
		}
	}
	return svgPatternRef{}
}

// gradientAttrs adds to the attributes attrs of a gradient those that it
// has from the ones it refers to, gs after the first, whose references it
// loses.
func gradientAttrs(attrs [][2]string, gs []svgPatternRef) [][2]string {
	attrs = slices.DeleteFunc(slices.Clone(attrs), func(a [2]string) bool { return a[0] == "href" || a[0] == "xlink:href" })
	if len(gs) < 2 {
		return attrs
	}
	for _, k := range svgGradientAttrs {
		if slices.ContainsFunc(attrs, func(a [2]string) bool { return a[0] == k }) {
			continue
		}
		for _, g := range gs[1:] {
			if v, ok := getAttr(g.n, k); ok {
				if k == "gradientTransform" {
					v = svgTransformAttr(v)
				}
				attrs = append(attrs, [2]string{k, v})
				break
			}
		}
	}
	return attrs
}

// svgFocalRadius returns the focal radius of a radial gradient as a fraction
// of its radius, when its focus is at its centre, from its attributes.
func svgFocalRadius(get func(string) string) float64 {
	fr := get("fr")
	if fr == "" || get("fx") != "" && svgNum(get("fx")) != svgNum(get("cx")) || get("fy") != "" && svgNum(get("fy")) != svgNum(get("cy")) {
		return 0
	}
	f, r := svgFraction(fr), svgFraction(get("r"))
	if r == 0 && get("r") == "" {
		r = 0.5
	}
	if f > 0 && r > 0 && f < r {
		return f / r
	}
	return 0
}

// gradientGeometry returns the attributes attrs of a gradient of that name
// with its geometry in numbers: of the box of what it paints, or of the user
// space whose viewport is vp. The renderer knows no percentages for the first,
// and no defaults of the second.
func (w *svgWriter) gradientGeometry(name string, attrs [][2]string, vp [2]float64, fs float64) [][2]string {
	user := strings.TrimSpace(getAttrOf(attrs, "gradientUnits")) == "userSpaceOnUse"
	set := func(k, def string, base float64) {
		v := strings.TrimSpace(getAttrOf(attrs, k))
		f, ok := 0.0, false
		read := func(v string) {
			if p, pct := strings.CutSuffix(v, "%"); pct {
				var err error
				f, err = strconv.ParseFloat(strings.TrimSpace(p), 64)
				f, ok = f/100*base, err == nil
			} else {
				f, ok = svgUserLength(v, fs)
			}
		}
		if read(v); !ok {
			read(def)
		}
		attrs = setAttr(attrs, k, numStr(f))
	}
	bw, bh, d := 1.0, 1.0, 1.0
	if user {
		bw, bh, d = vp[0], vp[1], math.Hypot(vp[0], vp[1])/math.Sqrt2
	}
	if name == "linearGradient" {
		set("x1", "0%", bw)
		set("y1", "0%", bh)
		set("x2", "100%", bw)
		set("y2", "0%", bh)
		return attrs
	}
	set("cx", "50%", bw)
	set("cy", "50%", bh)
	set("r", "50%", d)
	set("fx", getAttrOf(attrs, "cx"), bw)
	set("fy", getAttrOf(attrs, "cy"), bh)
	return attrs
}

// A svgContextGradient is the gradient of the fill or the stroke of a context
// element, which what is painted with context-fill or context-stroke has at
// the same place: it is in the space and for the box of the context element.
type svgContextGradient struct {
	ref svgPatternRef
	// The transforms from the space of the context element to the viewport,
	// and its viewport.
	ctm string
	vp  [2]float64
	box *[4]float64
}

// contextGradients returns the gradients of the fill and stroke of a context
// element, nil for other paints. env is what its content inherits and box its
// bounding box, nil when it is not known.
func (w *svgWriter) contextGradients(env svgEnv, box *[4]float64) [2]*svgContextGradient {
	out := env.grads
	fill, stroke := env.contextPaints()
	for i, v := range [2]string{fill, stroke} {
		v = strings.TrimSpace(v)
		if out[i] != nil || !strings.HasPrefix(strings.ToLower(v), "url(") {
			continue
		}
		if j := strings.IndexByte(v, ')'); j >= 0 {
			v = v[:j+1]
		}
		n, ext, extURL := w.useRef(strings.TrimSpace(css.URL(v)))
		if n != nil && n.Namespace == "svg" && (n.Data == "linearGradient" || n.Data == "radialGradient") {
			out[i] = &svgContextGradient{svgPatternRef{n, ext, extURL}, env.ctm, w.vp, box}
		}
	}
	return out
}

// contextPaint returns the attributes attrs of a shape or text in env with
// the gradients of its context element, if it has any, which it writes for
// the space of the shape.
func (w *svgWriter) contextPaint(attrs [][2]string, env svgEnv) [][2]string {
	for i, g := range env.grads {
		if g == nil {
			continue
		}
		if id := w.contextGradient(g, env.ctm); id != "" {
			attrs = setAttr(slices.Clone(attrs), [2]string{"fill", "stroke"}[i], "url(#"+id+")")
		}
	}
	return attrs
}

// contextGradient writes the gradient g for the user space that ctm maps to
// the viewport and returns its id, "" when it cannot.
func (w *svgWriter) contextGradient(g *svgContextGradient, ctm string) string {
	matrix := func(t string) (affine, bool) {
		if strings.TrimSpace(t) == "" {
			return identity, true
		}
		m, ok := svg.TransformMatrix(t)
		return affine(m), ok
	}
	from, ok1 := matrix(g.ctm)
	to, ok2 := matrix(ctm)
	inv, ok3 := to.invert()
	if !ok1 || !ok2 || !ok3 {
		return ""
	}
	id := ""
	w.inDoc(g.ref, func() {
		grads := w.gradients(g.ref.n)
		if len(grads) == 0 || len(w.stops(g.ref.n)) < 2 {
			return
		}
		env, _ := w.ancestorEnv(g.ref.n)
		props, kenv := w.props(g.ref.n, env)
		attrs := gradientAttrs(w.attrs(g.ref.n, props, env, false), grads)
		get := func(k string) string { return strings.TrimSpace(getAttrOf(attrs, k)) }
		m := inv.then(from)
		if get("gradientUnits") != "userSpaceOnUse" {
			b := g.box
			if b == nil || b[2] <= 0 || b[3] <= 0 {
				return
			}
			m = m.then(affine{b[2], 0, 0, b[3], b[0], b[1]})
		}
		own, ok := matrix(get("gradientTransform"))
		if !ok {
			return
		}
		m = m.then(own)
		// What is left of the rounding of a turn by a right angle is none.
		size := max(math.Abs(m[0]), math.Abs(m[1]), math.Abs(m[2]), math.Abs(m[3]))
		for i := range m {
			if math.Abs(m[i]) < size*1e-12 {
				m[i] = 0
			}
		}
		name := g.ref.n.Data
		out := w.gradientGeometry(name, attrs, g.vp, kenv.fs)
		oldFR := w.fr
		w.fr = 0
		if name == "radialGradient" {
			w.fr = svgFocalRadius(get)
		}
		out = slices.DeleteFunc(slices.Clone(out), func(a [2]string) bool { return a[0] == "id" || a[0] == "fr" })
		w.ids++
		id = fmt.Sprintf("w4w-context-%d", w.ids)
		out = append(out, [2]string{"id", id})
		out = setAttr(out, "gradientUnits", "userSpaceOnUse")
		out = setAttr(out, "gradientTransform", fmt.Sprintf("matrix(%s %s %s %s %s %s)", fullStr(m[0]), fullStr(m[1]), fullStr(m[2]), fullStr(m[3]), fullStr(m[4]), fullStr(m[5])))
		w.open(name, out)
		w.gradientStops(grads, strings.EqualFold(get("color-interpolation"), "linearRGB"), kenv)
		w.b.WriteString("</" + name + ">")
		w.fr = oldFR
	})
	return id
}

// fullStr writes a number of a matrix, which numStr would round, to 12
// digits.
func fullStr(f float64) string {
	if f == 0 {
		return "0"
	}
	k := math.Pow(10, 11-math.Floor(math.Log10(math.Abs(f))))
	return strconv.FormatFloat(math.Round(f*k)/k, 'f', -1, 64)
}

// gradientStops writes the stops of the gradient gs[0], which may be those
// of one it refers to, in env.
func (w *svgWriter) gradientStops(gs []svgPatternRef, linear bool, env svgEnv) {
	g := stopsOf(gs)
	if g.n == nil {
		return
	}
	if g.n != gs[0].n {
		w.inDoc(g, func() { env, _ = w.ancestorEnv(g.n) })
	}
	start := w.b.Len()
	w.inDoc(g, func() {
		for k := g.n.FirstChild; k != nil; k = k.NextSibling {
			if k.Type == xhtml.ElementNode && k.Data == "stop" {
				w.element(k, env, false, nil)
			}
		}
	})
	if !linear {
		return
	}
	all := w.b.String()
	out, ok := linearStops(all[start:])
	if !ok {
		return
	}
	w.b.Reset()
	w.b.WriteString(all[:start])
	w.b.WriteString(out)
}

// linearStops returns the stops in the markup src, as element writes them,
// with ones in between whose colours are mixed in linear light.
func linearStops(src string) (string, bool) {
	root, err := ParseXHTML(strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg">`+src+"</svg>"), "about:blank")
	if err != nil {
		return "", false
	}
	type stop struct {
		at float64
		c  [4]float64 // linear, and the alpha
	}
	toLinear := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.04045 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	toSRGB := func(f float64) int {
		if f <= 0.0031308 {
			f *= 12.92
		} else {
			f = 1.055*math.Pow(f, 1/2.4) - 0.055
		}
		return int(math.Round(max(0, min(1, f)) * 255))
	}
	var stops []stop
	walkElements(root.Root, func(n *xhtml.Node) {
		if n.Data != "stop" {
			return
		}
		c, _, ok := css.ParseColor(strings.TrimSpace(attrOf(n, "stop-color")))
		if !ok {
			c = css.Color{A: 255}
		}
		a := float64(c.A) / 255
		if f, err := strconv.ParseFloat(strings.TrimSpace(attrOf(n, "stop-opacity")), 64); err == nil {
			a *= max(0, min(1, f))
		}
		at := max(0, min(1, svgFraction(attrOf(n, "offset"))))
		if len(stops) > 0 {
			at = max(at, stops[len(stops)-1].at)
		}
		stops = append(stops, stop{at, [4]float64{toLinear(c.R), toLinear(c.G), toLinear(c.B), a}})
	})
	if len(stops) < 2 || len(stops) > 256 {
		return "", false
	}
	var b strings.Builder
	write := func(s stop) {
		fmt.Fprintf(&b, `<stop offset="%s" stop-color="#%02x%02x%02x" stop-opacity="%s"></stop>`, numStr(s.at), toSRGB(s.c[0]), toSRGB(s.c[1]), toSRGB(s.c[2]), numStr(s.c[3]))
	}
	for i, s := range stops {
		write(s)
		if i+1 == len(stops) || stops[i+1].at == s.at {
			continue
		}
		for k := 1; k < linearSteps; k++ {
			f := float64(k) / linearSteps
			m := stop{at: s.at + (stops[i+1].at-s.at)*f}
			for j := range m.c {
				m.c[j] = s.c[j] + (stops[i+1].c[j]-s.c[j])*f
			}
			write(m)
		}
	}
	return b.String(), true
}
