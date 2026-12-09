package engine

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// animSpec holds the animation properties of an element, each a list
// that the animations of animation-name take their values from in turn.
// Pages are drawn once, so only paused animations are drawn, as they
// stand: a running one would stay at its start.
type animSpec struct {
	names, durations, delays, timings, iterations, directions, fills, states []string
}

// animatedProps are the properties that are animated: filters, which
// interpolate function by function.
var animatedProps = map[string]bool{"filter": true, "backdrop-filter": true}

// setAnimation sets an animation property of s, reporting whether prop
// is one.
func (s *Style) setAnimation(prop, v string) bool {
	list := func() []string {
		var out []string
		for _, x := range css.SplitTop(v, ',') {
			out = append(out, strings.TrimSpace(x))
		}
		return out
	}
	if s.anim == nil {
		switch prop {
		case "animation", "animation-name", "animation-duration", "animation-delay", "animation-timing-function",
			"animation-iteration-count", "animation-direction", "animation-fill-mode", "animation-play-state":
			s.anim = &animSpec{}
		default:
			return false
		}
	}
	a := s.anim
	switch prop {
	case "animation":
		*a = animSpec{}
		for _, one := range list() {
			a.shorthand(one)
		}
	case "animation-name":
		a.names = list()
	case "animation-duration":
		a.durations = list()
	case "animation-delay":
		a.delays = list()
	case "animation-timing-function":
		a.timings = list()
	case "animation-iteration-count":
		a.iterations = list()
	case "animation-direction":
		a.directions = list()
	case "animation-fill-mode":
		a.fills = list()
	case "animation-play-state":
		a.states = list()
	default:
		return false
	}
	return true
}

// shorthand adds one animation of the animation shorthand.
func (a *animSpec) shorthand(v string) {
	name, dur, delay, timing, iter, dir, fill, state := "none", "0s", "0s", "ease", "1", "normal", "none", "running"
	times := 0
	for _, f := range css.Fields(v) {
		lf := strings.ToLower(f)
		switch {
		case isTime(lf):
			if times == 0 {
				dur = lf
			} else {
				delay = lf
			}
			times++
		case lf == "linear" || lf == "ease" || lf == "ease-in" || lf == "ease-out" || lf == "ease-in-out" ||
			lf == "step-start" || lf == "step-end" || strings.HasPrefix(lf, "cubic-bezier(") || strings.HasPrefix(lf, "steps("):
			timing = lf
		case lf == "infinite" || isNumber(lf):
			iter = lf
		case lf == "normal" || lf == "reverse" || lf == "alternate" || lf == "alternate-reverse":
			dir = lf
		case lf == "forwards" || lf == "backwards" || lf == "both":
			fill = lf
		case lf == "running" || lf == "paused":
			state = lf
		default:
			name = css.Unquote(f)
		}
	}
	a.names = append(a.names, name)
	a.durations = append(a.durations, dur)
	a.delays = append(a.delays, delay)
	a.timings = append(a.timings, timing)
	a.iterations = append(a.iterations, iter)
	a.directions = append(a.directions, dir)
	a.fills = append(a.fills, fill)
	a.states = append(a.states, state)
}

func isTime(s string) bool {
	_, ok := seconds(s)
	return ok
}

func isNumber(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

// seconds parses a <time>.
func seconds(s string) (float64, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	mul := 1.0
	switch {
	case strings.HasSuffix(s, "ms"):
		s, mul = s[:len(s)-2], 0.001
	case strings.HasSuffix(s, "s"):
		s = s[:len(s)-1]
	default:
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v * mul, err == nil
}

// pick returns item i of the list l, repeated as needed, or def.
func pick(l []string, i int, def string) string {
	if len(l) == 0 {
		return def
	}
	return strings.ToLower(l[i%len(l)])
}

// keyframesIn returns the @keyframes rules of the sheets by name, the
// later ones winning.
func keyframesIn(sheets []*sheetSource) map[string][]css.Keyframe {
	out := map[string][]css.Keyframe{}
	for _, s := range sheets {
		for name, kfs := range s.sheet.Keyframes {
			out[name] = kfs
		}
	}
	return out
}

// animate applies the paused animations of s, as they stand at their
// time: for each animated property, the keyframes around it are
// interpolated.
func (ix *ruleIndex) animate(s, parent *Style) {
	a := s.anim
	if a == nil || len(ix.keyframes) == 0 {
		return
	}
	for i, name := range a.names {
		kfs, ok := ix.keyframes[name]
		if !ok || pick(a.states, i, "running") != "paused" {
			continue
		}
		dur, _ := seconds(pick(a.durations, i, "0s"))
		delay, _ := seconds(pick(a.delays, i, "0s"))
		iters := 1.0
		if v := pick(a.iterations, i, "1"); v == "infinite" {
			iters = math.Inf(1)
		} else if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 {
			iters = f
		}
		fill := pick(a.fills, i, "none")
		// The time is 0: the animation is -delay into its active
		// interval.
		t := -delay
		var p float64
		switch {
		case t < 0:
			if fill != "backwards" && fill != "both" {
				continue
			}
			p = 0
		case dur <= 0 || t >= dur*iters:
			if fill != "forwards" && fill != "both" {
				continue
			}
			p = iters
		default:
			p = t / dur
		}
		iter := math.Floor(p)
		frac := p - iter
		if p == iters && iters > 0 && frac == 0 {
			iter, frac = iters-1, 1
		}
		switch pick(a.directions, i, "normal") {
		case "reverse":
			frac = 1 - frac
		case "alternate":
			if int(iter)%2 == 1 {
				frac = 1 - frac
			}
		case "alternate-reverse":
			if int(iter)%2 == 0 {
				frac = 1 - frac
			}
		}
		frac = timing(pick(a.timings, i, "ease"), frac)
		for prop := range animatedProps {
			s.animateProp(prop, kfs, frac, parent)
		}
	}
}

// timing returns the output progress of the easing function f at p.
func timing(f string, p float64) float64 {
	bezier := func(x1, y1, x2, y2 float64) float64 {
		// Solve x(t) = p by bisection, then return y(t).
		lo, hi := 0.0, 1.0
		at := func(a, b, t float64) float64 {
			return 3*a*t*(1-t)*(1-t) + 3*b*t*t*(1-t) + t*t*t
		}
		for range 50 {
			m := (lo + hi) / 2
			if at(x1, x2, m) < p {
				lo = m
			} else {
				hi = m
			}
		}
		return at(y1, y2, (lo+hi)/2)
	}
	switch {
	case f == "linear":
		return p
	case f == "ease":
		return bezier(0.25, 0.1, 0.25, 1)
	case f == "ease-in":
		return bezier(0.42, 0, 1, 1)
	case f == "ease-out":
		return bezier(0, 0, 0.58, 1)
	case f == "ease-in-out":
		return bezier(0.42, 0, 0.58, 1)
	case f == "step-start":
		return math.Ceil(p)
	case f == "step-end":
		return math.Floor(p)
	case strings.HasPrefix(f, "cubic-bezier("):
		var v []float64
		for _, x := range css.SplitTop(strings.TrimSuffix(strings.TrimPrefix(f, "cubic-bezier("), ")"), ',') {
			n, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
			if err != nil {
				return p
			}
			v = append(v, n)
		}
		if len(v) == 4 && v[0] >= 0 && v[0] <= 1 && v[2] >= 0 && v[2] <= 1 {
			return bezier(v[0], v[1], v[2], v[3])
		}
	}
	return p
}

// animateProp sets the property prop of s to its value at the progress
// p between the keyframes kfs, which take the value of s where they do
// not set it.
func (s *Style) animateProp(prop string, kfs []css.Keyframe, p float64, parent *Style) {
	type frame struct {
		at float64
		v  string
	}
	var frames []frame
	for _, k := range kfs {
		for _, d := range k.Decls {
			if d.Prop == prop {
				frames = append(frames, frame{k.At, d.Value})
			}
		}
	}
	if len(frames) == 0 {
		return
	}
	slices.SortStableFunc(frames, func(a, b frame) int {
		switch {
		case a.at < b.at:
			return -1
		case a.at > b.at:
			return 1
		}
		return 0
	})
	own := s.filterValue(prop)
	if frames[0].at > 0 {
		frames = append([]frame{{0, own}}, frames...)
	}
	if frames[len(frames)-1].at < 1 {
		frames = append(frames, frame{1, own})
	}
	from, to := frames[0], frames[len(frames)-1]
	for k := 0; k+1 < len(frames); k++ {
		if p >= frames[k].at && p <= frames[k+1].at {
			from, to = frames[k], frames[k+1]
			break
		}
	}
	f := 0.0
	if to.at > from.at {
		f = (p - from.at) / (to.at - from.at)
	}
	a, okA := s.filterList(prop, from.v)
	b, okB := s.filterList(prop, to.v)
	if !okA || !okB {
		return
	}
	out, ok := interpolateFilters(a, b, f)
	if !ok {
		// Not interpolable: the one or the other.
		out = a
		if f >= 0.5 {
			out = b
		}
	}
	switch prop {
	case "filter":
		s.Filtered, s.Filters = len(out) > 0, out
	case "backdrop-filter":
		s.Backdropped, s.Backdrop = len(out) > 0, out
	}
}

// filterValue returns a value that stands for the filters of prop of s
// as they are, for keyframes that do not set it.
func (s *Style) filterValue(prop string) string {
	if prop == "backdrop-filter" && !s.Backdropped || prop == "filter" && !s.Filtered {
		return "none"
	}
	return "\x00own"
}

// filterList parses a value of filter in a keyframe, with the filters of
// s itself for "\x00own".
func (s *Style) filterList(prop, v string) ([]Filter, bool) {
	if v == "\x00own" {
		if prop == "backdrop-filter" {
			return s.Backdrop, true
		}
		return s.Filters, true
	}
	lv := strings.ToLower(strings.TrimSpace(v))
	if !validFuncList(lv, filterFuncs, true) {
		return nil, false
	}
	fs, ok := s.parseFilters(strings.TrimSpace(v))
	if !ok {
		return nil, false
	}
	for i := range fs {
		if fs[i].Cur {
			fs[i].Color, fs[i].Cur = s.Color, false
		}
	}
	return fs, true
}

// neutral returns the filter function of the name that does nothing, as
// the lists of filters are padded with to interpolate.
func neutral(f Filter) Filter {
	n := Filter{Name: f.Name}
	switch f.Name {
	case "brightness", "contrast", "opacity", "saturate":
		n.V = 1
	case "drop-shadow":
		n.Color = css.Color{}
	}
	return n
}

// interpolateFilters interpolates the lists of filter functions a and b
// at f, as Filter Effects 1 does: function by function, the shorter list
// padded with functions that do nothing. It reports false when the
// functions do not match.
func interpolateFilters(a, b []Filter, f float64) ([]Filter, bool) {
	n := max(len(a), len(b))
	var out []Filter
	for i := range n {
		var x, y Filter
		switch {
		case i < len(a) && i < len(b):
			x, y = a[i], b[i]
		case i < len(a):
			x = a[i]
			y = neutral(x)
		default:
			y = b[i]
			x = neutral(y)
		}
		if x.Name != y.Name || x.Name == "url" {
			return nil, false
		}
		lerp := func(p, q float64) float64 { return p + (q-p)*f }
		c := x
		c.V = lerp(x.V, y.V)
		c.X, c.Y = lerp(x.X, y.X), lerp(x.Y, y.Y)
		if x.Name == "drop-shadow" {
			c.Color = lerpColor(x.Color, y.Color, f)
		}
		out = append(out, c)
	}
	return out, true
}

// lerpColor interpolates two colours, premultiplied.
func lerpColor(a, b css.Color, f float64) css.Color {
	aa, ba := float64(a.A)/255, float64(b.A)/255
	alpha := aa + (ba-aa)*f
	if alpha <= 0 {
		return css.Color{}
	}
	ch := func(p, q uint8) uint8 {
		v := (float64(p)*aa + (float64(q)*ba-float64(p)*aa)*f) / alpha
		return uint8(max(0, min(255, math.Round(v))))
	}
	return css.Color{R: ch(a.R, b.R), G: ch(a.G, b.G), B: ch(a.B, b.B), A: uint8(math.Round(alpha * 255))}
}
