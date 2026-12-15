package engine

import (
	"math"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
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
	// An animateMotion along a path (of an <mpath> or its path
	// attribute), which leaves the element at the fraction motionAt of
	// its length, see svgWriter.motionAlong.
	motionPath *xhtml.Node
	motionAt   float64
}

// svgAnimations returns what the animations that are children of c leave,
// nil when there are none. With at, they are taken at that time in
// seconds, as a temporal media fragment starts the document there, not
// at rest.
func svgAnimations(c *xhtml.Node, at *float64) *svgAnimated {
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
		if k.Data == "animateMotion" && motionHasPath(k) {
			// The path over values, from, to and by.
			if at != nil {
				continue
			}
			if at, ok := motionRest(k); ok {
				if out == nil {
					out = &svgAnimated{vals: map[string]string{}}
				}
				out.motion, out.motionPath, out.motionAt = "", k, at
			}
			continue
		}
		var v string
		var ok bool
		if at != nil {
			v, ok = animValueAt(k, *at)
		} else {
			v, ok = restValue(k)
		}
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
				out.motion, out.motionPath = "translate("+f[0]+" "+f[1]+")", nil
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

// animRest is how the animation element a is left: started tells whether
// it is known to start, forever whether it then runs without end, and
// frozen whether it ends holding its last value.
func animRest(a *xhtml.Node) (started, forever, frozen bool) {
	begin := strings.TrimSpace(attrOf(a, "begin"))
	for _, b := range strings.Split(begin, ";") {
		b = strings.TrimSpace(b)
		if b == "" && begin == "" || b != "" && strings.Trim(b, "+-.0123456789:hmins") == "" {
			started = true
		}
	}
	if attrOf(a, "repeatCount") == "indefinite" || attrOf(a, "repeatDur") == "indefinite" {
		return started, true, false
	}
	// A dur of 0 or one that is missing is indefinite: a set goes on, the
	// other ones do not get anywhere.
	dur := strings.TrimSpace(attrOf(a, "dur"))
	simple := strings.ContainsAny(dur, "123456789")
	frozen = attrOf(a, "fill") == "freeze" && (simple || a.Data == "set") || a.Data == "set" && !simple && attrOf(a, "end") == ""
	return started, false, frozen
}

// animList returns the list in the attribute k of a, split at semicolons,
// nil when it has none.
func animList(a *xhtml.Node, k string) []string {
	v := strings.TrimRight(strings.TrimSpace(attrOf(a, k)), ";")
	if v == "" {
		return nil
	}
	vs := strings.Split(v, ";")
	for i := range vs {
		vs[i] = strings.TrimSpace(vs[i])
	}
	return vs
}

// same tells whether all of vs are the same.
func same(vs []string) bool {
	for _, v := range vs {
		if v != vs[0] {
			return false
		}
	}
	return len(vs) > 0
}

// restValue returns the value that the animation element a leaves, false
// when it does not last or is not known to start. One that runs without
// end leaves a value only when all its values are the same.
func restValue(a *xhtml.Node) (string, bool) {
	started, forever, frozen := animRest(a)
	if !started {
		return "", false
	}
	if forever {
		if vs := animList(a, "values"); a.Data != "set" && same(vs) && len(animList(a, "keyPoints")) == 0 {
			return vs[0], true
		}
		return "", false
	}
	if !frozen {
		return "", false
	}
	if a.Data == "set" {
		return getAttr(a, "to")
	}
	if vs := animList(a, "values"); vs != nil {
		return vs[len(vs)-1], true
	}
	return getAttr(a, "to")
}

// motionHasPath tells whether the animateMotion element a moves along a
// path: that of an <mpath> child or of its path attribute.
func motionHasPath(a *xhtml.Node) bool {
	for k := a.FirstChild; k != nil; k = k.NextSibling {
		if k.Type == xhtml.ElementNode && k.Namespace == "svg" && k.Data == "mpath" {
			return true
		}
	}
	return strings.TrimSpace(attrOf(a, "path")) != ""
}

// motionRest returns the fraction of the length of its path at which the
// animateMotion element a leaves the element, false when that is not
// known: the last of its keyPoints or the end when it is frozen, the
// keyPoint when it runs without end at the same one.
func motionRest(a *xhtml.Node) (float64, bool) {
	started, forever, frozen := animRest(a)
	if !started {
		return 0, false
	}
	kp := animList(a, "keyPoints")
	switch {
	case forever && same(kp):
	case !forever && frozen:
		if kp == nil {
			return 1, true
		}
	default:
		return 0, false
	}
	f, err := strconv.ParseFloat(kp[len(kp)-1], 64)
	if err != nil || f < 0 || f > 1 {
		return 0, false
	}
	return f, true
}

// motionAlong returns the transform that the animateMotion element a
// gives at the fraction at of the length of its path, "" when it has
// none. The transform of an <mpath> target does not count.
func (w *svgWriter) motionAlong(a *xhtml.Node, at float64, env svgEnv) string {
	var d string
	for k := a.FirstChild; k != nil; k = k.NextSibling {
		if k.Type != xhtml.ElementNode || k.Namespace != "svg" || k.Data != "mpath" {
			continue
		}
		href := attrOf(k, "href")
		if href == "" {
			href = attrOf(k, "xlink:href")
		}
		ref, ext, extURL := w.useRef(strings.TrimSpace(href))
		if ref == nil || ref.Namespace != "svg" || ref.Data != "path" {
			return ""
		}
		oldExt, oldURL := w.ext, w.extURL
		w.ext, w.extURL = ext, extURL
		rprops, renv := w.props(ref, env)
		d = svgShapeD(ref.Data, w.attrs(ref, rprops, renv, false))
		w.ext, w.extURL = oldExt, oldURL
		break
	}
	if d == "" {
		d = svg.CleanPath(attrOf(a, "path"))
	}
	p := newSVGTextPath(svg.Flatten(d), false)
	if len(p.segs) == 0 {
		return ""
	}
	s := min(at*p.total, p.total)
	g, _ := p.seg(s)
	x, y, angle := g.place(s, 0)
	t := "translate(" + numStr(x) + " " + numStr(y) + ")"
	switch r := strings.TrimSpace(attrOf(a, "rotate")); r {
	case "auto":
	case "auto-reverse":
		angle += 180
	default:
		angle = svgNum(r)
	}
	if angle != 0 {
		t += " rotate(" + numStr(angle) + ")"
	}
	return t
}

// parseClock reads a SMIL clock value in seconds: a full or partial clock
// value or a timecount with h, min, s or ms.
func parseClock(v string) (float64, bool) {
	v = strings.TrimSpace(v)
	if strings.Contains(v, ":") {
		secs := 0.0
		parts := strings.Split(v, ":")
		if len(parts) > 3 {
			return 0, false
		}
		for _, p := range parts {
			f, err := strconv.ParseFloat(p, 64)
			if err != nil || f < 0 {
				return 0, false
			}
			secs = secs*60 + f
		}
		return secs, true
	}
	k := 1.0
	for _, u := range []struct {
		suffix string
		k      float64
	}{{"ms", 0.001}, {"min", 60}, {"h", 3600}, {"s", 1}} {
		if n, ok := strings.CutSuffix(v, u.suffix); ok {
			v, k = n, u.k
			break
		}
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f * k, true
}

// animValueAt returns the value that the animation element a gives at
// the time t in seconds, false when it has no effect then or that is not
// known: before it begins, after it ends without freezing, or between
// values that it interpolates.
func animValueAt(a *xhtml.Node, t float64) (string, bool) {
	// The last begin, of those that are offsets, by t.
	begin, started := 0.0, false
	if bs := attrOf(a, "begin"); strings.TrimSpace(bs) == "" {
		started = t >= 0
	} else {
		for _, b := range strings.Split(bs, ";") {
			if f, ok := parseClock(b); ok && f <= t && (!started || f > begin) {
				begin, started = f, true
			}
		}
	}
	if !started {
		return "", false
	}
	dur := math.Inf(1)
	if f, ok := parseClock(attrOf(a, "dur")); ok && f > 0 {
		dur = f
	}
	active := dur
	rc, rd := strings.TrimSpace(attrOf(a, "repeatCount")), strings.TrimSpace(attrOf(a, "repeatDur"))
	if rc != "" || rd != "" {
		active = math.Inf(1)
		if f, err := strconv.ParseFloat(rc, 64); err == nil && f > 0 && rc != "indefinite" {
			active = dur * f
		}
		if f, ok := parseClock(rd); ok && rd != "indefinite" {
			if rc == "" || rc == "indefinite" {
				active = f
			} else {
				active = min(active, f)
			}
		}
	}
	if e := attrOf(a, "end"); e != "" {
		for _, x := range strings.Split(e, ";") {
			if f, ok := parseClock(x); ok && f >= begin {
				active = min(active, f-begin)
			}
		}
	}
	if t >= begin+active {
		if attrOf(a, "fill") != "freeze" {
			return "", false
		}
		if a.Data == "set" {
			return getAttr(a, "to")
		}
		if vs := animList(a, "values"); vs != nil {
			return vs[len(vs)-1], true
		}
		return getAttr(a, "to")
	}
	// Active: a set sets its value, the others are known only where
	// they start or where all their values are the same.
	if a.Data == "set" {
		return getAttr(a, "to")
	}
	vs := animList(a, "values")
	if same(vs) {
		return vs[0], true
	}
	st := t - begin
	if !math.IsInf(dur, 1) {
		st = math.Mod(st, dur)
	}
	if st == 0 && len(animList(a, "keyPoints")) == 0 {
		if vs != nil {
			return vs[0], true
		}
		return getAttr(a, "from")
	}
	return "", false
}
