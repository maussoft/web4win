package engine

import (
	"strings"

	"github.com/maussoft/web4win/internal/css"
	xhtml "golang.org/x/net/html"
)

// SVG is drawn once, as the animations in it leave it: those that set or
// freeze a value at a time that is known apply it. Running ones, and
// those that an event starts, leave the element as it is.

// svgAnimated are the values that the animations in the element c give
// its attributes and properties.
type svgAnimated struct {
	vals   map[string]string
	motion string // the transform of animateMotion, after its own
}

// svgAnimations returns what the animations that are children of c leave,
// nil when there are none.
func svgAnimations(c *xhtml.Node) *svgAnimated {
	var out *svgAnimated
	for k := c.FirstChild; k != nil; k = k.NextSibling {
		if k.Type != xhtml.ElementNode || k.Namespace != "svg" {
			continue
		}
		switch k.Data {
		case "set", "animate", "animateTransform", "animateMotion":
		default:
			continue
		}
		v, ok := restValue(k)
		if !ok {
			continue
		}
		if out == nil {
			out = &svgAnimated{vals: map[string]string{}}
		}
		name := strings.TrimSpace(attrOf(k, "attributeName"))
		switch k.Data {
		case "animateMotion":
			if f := strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }); len(f) == 2 {
				out.motion = "translate(" + f[0] + " " + f[1] + ")"
			}
			continue
		case "animateTransform":
			t := strings.TrimSpace(attrOf(k, "type"))
			if t == "" {
				t = "translate"
			}
			switch t {
			case "translate", "scale", "rotate", "skewX", "skewY":
			default:
				continue
			}
			v = t + "(" + v + ")"
			if attrOf(k, "additive") == "sum" {
				base, ok := out.vals["transform"]
				if !ok {
					base = attrOf(c, "transform")
				}
				v = strings.TrimSpace(base + " " + v)
			}
			name = "transform"
		default:
			// No references, which would load files, nor what is no
			// attribute to animate.
			switch name {
			case "", "href", "xlink:href", "style", "id", "transform":
				continue
			}
			if strings.Contains(v, "(") && css.URL(v) != "" && !strings.HasPrefix(css.URL(v), "#") {
				continue
			}
		}
		out.vals[name] = v
	}
	return out
}

// restValue returns the value that the animation element a leaves, false
// when it does not last or is not known to start.
func restValue(a *xhtml.Node) (string, bool) {
	start := false
	begin := strings.TrimSpace(attrOf(a, "begin"))
	for _, b := range strings.Split(begin, ";") {
		b = strings.TrimSpace(b)
		if b == "" && begin == "" || b != "" && strings.Trim(b, "+-.0123456789:hmins") == "" {
			start = true
		}
	}
	if !start || attrOf(a, "repeatCount") == "indefinite" || attrOf(a, "repeatDur") == "indefinite" {
		return "", false
	}
	// A dur of 0 or one that is missing is indefinite: a set goes on, the
	// other ones do not get anywhere.
	dur := strings.TrimSpace(attrOf(a, "dur"))
	simple := strings.ContainsAny(dur, "123456789")
	if !(attrOf(a, "fill") == "freeze" && (simple || a.Data == "set") || a.Data == "set" && !simple && attrOf(a, "end") == "") {
		return "", false
	}
	if a.Data == "set" {
		return getAttr(a, "to")
	}
	if v := attrOf(a, "values"); v != "" {
		vs := strings.Split(strings.TrimRight(strings.TrimSpace(v), ";"), ";")
		return strings.TrimSpace(vs[len(vs)-1]), true
	}
	return getAttr(a, "to")
}
