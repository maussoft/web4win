package engine

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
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
