package engine

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// CSS Animations, without a clock: a page is drawn once, so each animation
// is shown at one moment. Which one is a matter of policy, as there is no
// script to start an animation and no later frame to show what it hides
// at first:
//
//   - A paused animation is shown as it stands, at the time that its delay
//     gives, as is one that takes so long that it does not visibly move
//     (more than settleTime). But one at its very start that would hide
//     the element, as an entrance that a script starts, has no effect, and
//     when the element is hidden without it as well but shown at its end, where
//     it would stay, it is shown ended.
//   - Another one that ends is shown ended: its last keyframe stays with
//     animation-fill-mode forwards or both, else it has no effect any
//     more. So what fades in is there, and what fades out is gone.
//   - One that repeats for ever, or that scrolling drives, has no moment to
//     prefer. It is at rest, without effect, but for the properties that all its
//     keyframes give the same value. When the element at rest is hidden,
//     as the slides of a slide show are, the keyframe that shows it most
//     is shown.
//
// The values of the keyframes are in the cascade between the normal and
// the important declarations of authors. Between two keyframes the styles
// that both give are interpolated, see blendStyles.

// settleTime is how long an animation may take, in seconds, to be shown
// as it is after it.
const settleTime = 60

// animSpec holds the animation properties of an element, each a list
// that the animations of animation-name take their values from in turn.
type animSpec struct {
	names, durations, delays, timings, iterations, directions, fills, states, composites, timelines []string
}

// list returns the list of the property prop of a, nil when it is none.
func (a *animSpec) list(prop string) *[]string {
	switch prop {
	case "animation-name":
		return &a.names
	case "animation-duration":
		return &a.durations
	case "animation-delay":
		return &a.delays
	case "animation-timing-function":
		return &a.timings
	case "animation-iteration-count":
		return &a.iterations
	case "animation-direction":
		return &a.directions
	case "animation-fill-mode":
		return &a.fills
	case "animation-play-state":
		return &a.states
	case "animation-composition":
		return &a.composites
	case "animation-timeline":
		return &a.timelines
	}
	return nil
}

// animKeywords are the keywords of the animation properties that take
// only those.
// notAnimatable holds the properties besides animation and transition
// whose definition says "Animation type: not animatable": keyframes leave
// them out.
var notAnimatable = map[string]bool{
	"contain": true, "container": true, "container-name": true, "container-type": true,
	"direction": true, "unicode-bidi": true, "will-change": true,
}

var animKeywords = map[string][]string{
	"animation-direction":   {"normal", "reverse", "alternate", "alternate-reverse"},
	"animation-fill-mode":   {"none", "forwards", "backwards", "both"},
	"animation-play-state":  {"running", "paused"},
	"animation-composition": {"replace", "add", "accumulate"},
}

// setAnimation sets an animation property of s, reporting whether prop
// is one.
func (s *Style) setAnimation(prop, v string) bool {
	if !strings.HasPrefix(prop, "animation") || prop != "animation" && (&animSpec{}).list(prop) == nil {
		return false
	}
	var a animSpec // never changed once set: styles share it
	if s.anim != nil {
		a = *s.anim
	}
	if prop == "animation" {
		// The timeline is a longhand that the shorthand resets.
		a = animSpec{}
		for _, one := range css.SplitTop(v, ',') {
			if !a.shorthand(one) {
				return true
			}
		}
		s.anim = &a
		return true
	}
	var out []string
	for _, x := range css.SplitTop(v, ',') {
		x = strings.TrimSpace(x)
		lx, ok := strings.ToLower(x), true
		switch prop {
		case "animation-name":
			lx, ok = css.KeyframesName(x)
		case "animation-duration":
			ok = lx == "auto" || isTime(lx) && !strings.HasPrefix(lx, "-")
		case "animation-delay":
			ok = isTime(lx)
		case "animation-timing-function":
			ok = isEasing(lx)
		case "animation-iteration-count":
			ok = lx == "infinite" || isNumber(lx) && !strings.HasPrefix(lx, "-")
		case "animation-timeline":
			// Scrolling drives nothing here: it is kept to know that time
			// does not either, and @supports does not know it.
			if s.fonts == nil {
				return true
			}
		default:
			ok = slices.Contains(animKeywords[prop], lx)
		}
		if !ok {
			return true
		}
		out = append(out, lx)
	}
	*a.list(prop) = out
	s.anim = &a
	return true
}

// copyAnimation copies an animation property from p.
func (s *Style) copyAnimation(prop string, p *Style) {
	var a, b animSpec
	if s.anim != nil {
		a = *s.anim
	}
	if p.anim != nil {
		b = *p.anim
	}
	if prop == "animation" {
		a = b
	} else if l := a.list(prop); l != nil {
		*l = *b.list(prop)
	}
	s.anim = &a
}

// shorthand adds one animation of the animation shorthand, and reports
// whether it is valid.
func (a *animSpec) shorthand(v string) bool {
	name, dur, delay, timing, iter, dir, fill, state := "", "0s", "0s", "ease", "1", "normal", "none", "running"
	seen := map[string]bool{}
	times := 0
	for _, f := range css.Fields(v) {
		lf := strings.ToLower(f)
		kind := ""
		switch {
		case isTime(lf):
			if times == 0 {
				dur = lf
			} else {
				delay = lf
			}
			times++
			if times > 2 || times == 1 && strings.HasPrefix(lf, "-") {
				return false
			}
			continue
		case !seen["timing"] && isEasing(lf):
			kind, timing = "timing", lf
		case !seen["iter"] && (lf == "infinite" || isNumber(lf)):
			kind, iter = "iter", lf
		case !seen["dir"] && slices.Contains(animKeywords["animation-direction"], lf):
			kind, dir = "dir", lf
		case !seen["fill"] && slices.Contains(animKeywords["animation-fill-mode"], lf):
			kind, fill = "fill", lf
		case !seen["state"] && slices.Contains(animKeywords["animation-play-state"], lf):
			kind, state = "state", lf
		default:
			n, ok := css.KeyframesName(f)
			if !ok || seen["name"] {
				return false
			}
			kind, name = "name", n
		}
		seen[kind] = true
	}
	a.names = append(a.names, name)
	a.durations = append(a.durations, dur)
	a.delays = append(a.delays, delay)
	a.timings = append(a.timings, timing)
	a.iterations = append(a.iterations, iter)
	a.directions = append(a.directions, dir)
	a.fills = append(a.fills, fill)
	a.states = append(a.states, state)
	return true
}

func isTime(s string) bool {
	_, ok := seconds(s)
	return ok
}

func isNumber(s string) bool {
	d, ok := css.EvalMath(s, nil)
	return ok && d.Unit == ""
}

// seconds parses a <time>.
func seconds(s string) (float64, bool) {
	d, ok := css.EvalMath(s, nil)
	return d.V, ok && d.Unit == "s"
}

// pick returns item i of the list l, repeated as needed, or def.
func pick(l []string, i int, def string) string {
	if len(l) == 0 {
		return def
	}
	return l[i%len(l)]
}

// keyframesRule is an @keyframes rule with the media and the cascade layer
// it is in, and the URL that the relative URLs in it resolve against.
type keyframesRule struct {
	frames             []css.Keyframe
	media, layer, base string
}

// findKeyframes returns the @keyframes rule that the name of an animation
// refers to, nil for none. The name is that of the tree of the rule that
// gives it, of index ix, or of the trees around that.
func (d *Document) findKeyframes(ix *ruleIndex, name string) *keyframesRule {
	for ix != nil {
		var best *keyframesRule
		for _, r := range ix.keyframes[name] {
			if (r.media == "" || ix.media[r.media]) && (best == nil || ix.rank(r.layer) >= ix.rank(best.layer)) {
				best = r
			}
		}
		if best != nil || ix.tree == nil {
			return best
		}
		if ix.tree.outer != nil {
			ix = ix.tree.outer.index
		} else {
			ix = d.index
		}
	}
	return nil
}

// animRun is an animation of an element.
type animRun struct {
	kf        *keyframesRule
	timing    string
	composite string
	// frac is where it is in its keyframes. Without sampled it repeats for
	// ever and is at rest.
	frac    float64
	sampled bool
	before  bool // before its start, which steps() tell apart
	start   bool // at its start: it may be one that a script starts
	// waits tells that it is paused at its start and stays at its end,
	// which is at end in its keyframes.
	waits bool
	end   float64
}

// animRuns returns the animations of a that have an effect, in order; ix
// is the index of the rule that gives their names.
func (d *Document) animRuns(a *animSpec, ix *ruleIndex) []animRun {
	var out []animRun
	for i, name := range a.names {
		if name == "" {
			continue
		}
		kf := d.findKeyframes(ix, name)
		if kf == nil || len(kf.frames) == 0 {
			continue
		}
		run := animRun{kf: kf, timing: pick(a.timings, i, "ease"), composite: pick(a.composites, i, "replace")}
		dur, _ := seconds(pick(a.durations, i, "0s"))
		delay, _ := seconds(pick(a.delays, i, "0s"))
		iters := 1.0
		if v := pick(a.iterations, i, "1"); v == "infinite" {
			iters = math.Inf(1)
		} else if n, ok := css.EvalMath(v, nil); ok && n.V >= 0 {
			iters = n.V
		}
		active := 0.0
		if dur > 0 && iters > 0 {
			active = dur * iters
		}
		// The time: that of the first frame, or long after that.
		t := 0.0
		if pick(a.states, i, "running") != "paused" {
			switch tl := pick(a.timelines, i, "auto"); {
			case tl == "none":
				continue
			case tl != "auto", math.IsInf(active, 1) && dur <= settleTime && delay <= settleTime:
				out = append(out, run)
				continue
			case delay+active <= settleTime:
				t = math.Inf(1)
			}
		}
		paused := t == 0 && pick(a.states, i, "running") == "paused"
		fill := pick(a.fills, i, "none")
		run.sampled = true
		t -= delay
		var p float64
		switch {
		case t < 0:
			if fill != "backwards" && fill != "both" {
				continue
			}
			run.before = true
		case t >= active:
			if fill != "forwards" && fill != "both" {
				continue
			}
			p = iters
			if math.IsInf(p, 1) {
				p = 1 // of no duration
			}
		default:
			p = t / dur
		}
		run.start = p == 0 && iters > 0
		iter := math.Floor(p)
		run.frac = p - iter
		if t >= active && iters > 0 && run.frac == 0 {
			iter, run.frac = iter-1, 1
		}
		dir := pick(a.directions, i, "normal")
		run.frac = directed(dir, iter, run.frac)
		if run.start && paused && (fill == "forwards" || fill == "both") && iters == math.Floor(iters) {
			run.waits, run.end = true, directed(dir, iters-1, 1)
		}
		out = append(out, run)
	}
	return out
}

// directed returns the progress in the keyframes of an animation of the
// direction dir that is at frac in its iteration iter.
func directed(dir string, iter, frac float64) float64 {
	odd := math.Mod(iter, 2) == 1
	if dir == "reverse" || dir == "alternate" && odd || dir == "alternate-reverse" && !odd {
		return 1 - frac
	}
	return frac
}

// animEffect is what the animations do to a property: the values of the
// keyframes around it, nil for that without the animations, and how far
// it is from the one to the other.
type animEffect struct {
	from, to *matched
	f        float64
}

// effects returns the effects of the runs by property, and the properties
// in order; ds are the declarations under them.
func effects(runs []animRun, ds []matched) ([]string, map[string]animEffect) {
	var order []string
	out := map[string]animEffect{}
	for _, run := range runs {
		type frame struct {
			at     float64
			d      *matched
			timing string
		}
		frames := map[string][]frame{}
		var props []string
		kfs := slices.Clone(run.kf.frames)
		slices.SortStableFunc(kfs, func(a, b css.Keyframe) int {
			switch {
			case a.At < b.At:
				return -1
			case a.At > b.At:
				return 1
			}
			return 0
		})
		rule := &compiledRule{order: -3, base: run.kf.base}
		for _, k := range kfs {
			timing := run.timing
			for _, d := range k.Decls {
				if d.Prop == "animation-timing-function" && isEasing(strings.ToLower(d.Value)) {
					timing = strings.ToLower(d.Value)
				}
			}
			for i := range k.Decls {
				d := &k.Decls[i]
				if strings.HasPrefix(d.Prop, "animation") || strings.HasPrefix(d.Prop, "transition") || notAnimatable[d.Prop] {
					continue
				}
				fs := frames[d.Prop]
				if fs == nil {
					props = append(props, d.Prop)
				}
				fr := frame{k.At, &matched{r: rule, d: d}, timing}
				if n := len(fs); n > 0 && fs[n-1].at == k.At {
					fs[n-1] = fr
				} else {
					fs = append(fs, fr)
				}
				frames[d.Prop] = fs
			}
		}
		// The longhands of a shorthand in the same rule go over it: they
		// have the longer names.
		slices.SortStableFunc(props, func(a, b string) int {
			return strings.Count(a, "-") - strings.Count(b, "-")
		})
		for _, p := range props {
			fs := frames[p]
			if fs[0].at > 0 {
				fs = append([]frame{{0, nil, run.timing}}, fs...)
			}
			if fs[len(fs)-1].at < 1 {
				fs = append(fs, frame{1, nil, run.timing})
			}
			var e animEffect
			if run.sampled {
				i := 0
				for i+2 < len(fs) && fs[i+1].at <= run.frac {
					i++
				}
				e.from, e.to = fs[i].d, fs[i+1].d
				e.f = easing(fs[i].timing, (run.frac-fs[i].at)/(fs[i+1].at-fs[i].at), run.before)
			} else {
				// At rest, but for what does not change.
				e.from, e.to = fs[0].d, fs[0].d
				if slices.ContainsFunc(fs, func(f frame) bool { return f.d == nil || fs[0].d == nil || f.d.d.Value != fs[0].d.d.Value }) {
					continue
				}
			}
			switch e.f {
			case 0:
				e.to = e.from
			case 1:
				e.from, e.f = e.to, 0
			}
			old, ok := out[p]
			if ok {
				order = slices.DeleteFunc(order, func(q string) bool { return q == p })
			}
			order = append(order, p)
			if p == "transform" && run.composite != "replace" {
				var under *matched
				if old.f == 0 {
					under = old.from
				}
				e.from, e.to = onTop(e.from, ds, under), onTop(e.to, ds, under)
			}
			out[p] = e
		}
	}
	return order, out
}

// underKeyframes returns the sorted declarations ds with those of
// keyframes over the normal ones.
func underKeyframes(ds, kfs []matched) []matched {
	if len(kfs) == 0 {
		return ds
	}
	i := slices.IndexFunc(ds, func(m matched) bool { return cascadeLevel(m) > 4 })
	if i < 0 {
		i = len(ds)
	}
	return slices.Concat(ds[:i], kfs, ds[i:])
}

// hidden tells that nothing of an element of style s is seen.
func (s *Style) hidden() bool {
	return s.Opacity <= 0.01 || s.Visibility != "visible" || s.Display == "none"
}

// animIndex returns the index of the rule that sets the property
// animation-name of an element by the declarations ds, ix for those of
// its own tree.
func animIndex(ds []matched, ix *ruleIndex) *ruleIndex {
	for i := len(ds) - 1; i >= 0; i-- {
		if p := ds[i].d.Prop; p == "animation" || p == "animation-name" {
			if r := ds[i].r; r != nil && r.ix != nil {
				return r.ix
			}
			break
		}
	}
	return ix
}

// animatedStyle is computeStyle with the animations of the element or
// pseudo-element that the declarations are of, in the tree of index ix.
func (d *Document) animatedStyle(ds []matched, parent *Style, elem *elemCtx, ix *ruleIndex) *Style {
	rest := computeStyle(ds, parent, elem)
	if rest.anim == nil || len(rest.anim.names) == 0 {
		return rest
	}
	runs := d.animRuns(rest.anim, animIndex(ds, ix))
	if len(runs) == 0 {
		return rest
	}
	show := func(runs []animRun) *Style { return applyEffects(ds, rest, parent, elem, runs) }
	st := show(runs)
	if !st.hidden() {
		return st
	}
	if !rest.hidden() {
		if kept := slices.DeleteFunc(slices.Clone(runs), func(r animRun) bool { return r.start }); len(kept) < len(runs) {
			runs = kept
			if st = show(runs); !st.hidden() {
				return st
			}
		}
	}
	for i, r := range runs {
		if r.waits {
			try := slices.Clone(runs)
			try[i].frac, try[i].before = r.end, false
			if s := show(try); !s.hidden() {
				return s
			}
		}
		if r.sampled {
			continue
		}
		// Of what repeats, the keyframe that shows the element most.
		try := slices.Clone(runs)
		try[i].sampled = true
		for _, k := range r.kf.frames {
			try[i].frac = k.At
			if s := show(try); !s.hidden() && (st.hidden() || s.Opacity > st.Opacity) {
				st = s
			}
		}
	}
	return st
}

// applyEffects computes the style of the declarations ds with the effects
// of the runs; rest is the style without them.
func applyEffects(ds []matched, rest, parent *Style, elem *elemCtx, runs []animRun) *Style {
	order, effs := effects(runs, ds)
	if len(order) == 0 {
		return rest
	}
	// What is at a keyframe, or between two that can be told by their
	// text, is a declaration like any other.
	var exact []matched
	type pair struct {
		from, to []matched
		f        float64
	}
	var pairs []pair
	reg := rest.registered()
	for _, p := range order {
		e := effs[p]
		if strings.HasPrefix(p, "--") {
			if m := blendVar(p, e, rest, reg); m != nil {
				exact = append(exact, *m)
			}
			continue
		}
		if e.f == 0 {
			if e.from != nil {
				exact = append(exact, *e.from)
			}
			continue
		}
		i := slices.IndexFunc(pairs, func(q pair) bool { return q.f == e.f })
		if i < 0 {
			i = len(pairs)
			pairs = append(pairs, pair{f: e.f})
		}
		if e.from != nil {
			pairs[i].from = append(pairs[i].from, *e.from)
		}
		if e.to != nil {
			pairs[i].to = append(pairs[i].to, *e.to)
		}
	}
	st := computeStyle(underKeyframes(ds, exact), parent, elem)
	if len(pairs) == 0 {
		return st
	}
	st.settle()
	base := *st
	for _, q := range pairs {
		a := computeStyle(underKeyframes(ds, slices.Concat(exact, q.from)), parent, elem)
		b := computeStyle(underKeyframes(ds, slices.Concat(exact, q.to)), parent, elem)
		a.settle()
		b.settle()
		blendStyles(st, &base, a, b, q.f)
	}
	return st
}

// onTop returns the declaration m of transform in a keyframe of an
// animation that adds to what is under it: the effect under, or else the
// declarations ds. Accumulating is done as adding, which is the same for what
// moves things.
func onTop(m *matched, ds []matched, under *matched) *matched {
	if m == nil || !strings.Contains(m.d.Value, "(") {
		return m
	}
	if under == nil {
		for i := range ds {
			if ds[i].d.Prop == "transform" && cascadeLevel(ds[i]) < 4 {
				under = &ds[i]
			}
		}
	}
	if under == nil || !strings.Contains(under.d.Value, "(") {
		return m
	}
	d := *m.d
	d.Value = under.d.Value + " " + d.Value
	return &matched{r: m.r, d: &d}
}

// blendVar returns the declaration of the custom property p with the
// effect e on the style rest, nil for none. Only registered properties are
// interpolated: others swap halfway.
func blendVar(p string, e animEffect, rest *Style, reg map[string]css.Property) *matched {
	if e.f == 0 {
		return e.from
	}
	value := func(m *matched) string {
		v := rest.Vars[p]
		if m != nil && !strings.EqualFold(strings.TrimSpace(m.d.Value), "revert-layer") {
			v = m.d.Value
		}
		if r, ok := resolveVars(v, rest.Vars, 0); ok {
			v = r
		}
		return strings.TrimSpace(v)
	}
	a, b := value(e.from), value(e.to)
	v, ok := "", false
	if r, isReg := reg[p]; isReg && r.Syntax != "*" {
		v, ok = interpolateValue(a, b, e.f)
	}
	if !ok {
		if v = a; e.f >= 0.5 {
			v = b
		}
	}
	return &matched{r: &compiledRule{order: -3}, d: &css.Decl{Prop: p, Value: v}}
}

// animateSVG returns the declarations ds of the element c of an SVG with
// those that its animations give, with the custom properties vars. under
// returns the value of a property without them, "" when it is not known.
func (d *Document) animateSVG(ds []matched, vars map[string]string, ix *ruleIndex, under func(string) string) []matched {
	if !slices.ContainsFunc(ds, func(m matched) bool { return m.d.Prop == "animation" || m.d.Prop == "animation-name" }) {
		return ds
	}
	st := &Style{Vars: vars, fonts: &styleFonts{}}
	for _, m := range ds {
		if strings.HasPrefix(m.d.Prop, "animation") {
			st.set(m.d.Prop, m.d.Value, &Style{}, "")
		}
	}
	if st.anim == nil {
		return ds
	}
	show := func(runs []animRun) (out []matched, hidden bool) {
		order, effs := effects(runs, ds)
		for _, p := range order {
			e := effs[p]
			if e.f != 0 && !strings.HasPrefix(p, "--") {
				value := func(m *matched) string {
					if m == nil || strings.EqualFold(m.d.Value, "revert-layer") {
						return under(p)
					}
					v, _ := resolveVars(m.d.Value, vars, 0)
					return strings.TrimSpace(v)
				}
				a, b := value(e.from), value(e.to)
				v, ok := "", false
				if p == "transform" {
					v, ok = interpolateTransforms(&Style{scale: 1, FontSize: 16}, a, b, e.f)
				} else {
					v, ok = interpolateValue(a, b, e.f)
				}
				if !ok {
					if v = a; e.f >= 0.5 {
						v = b
					}
				}
				if v == "" {
					continue
				}
				e = animEffect{from: &matched{r: &compiledRule{order: -3}, d: &css.Decl{Prop: p, Value: v}}}
			}
			if e.from == nil {
				continue
			}
			v := strings.ToLower(e.from.d.Value)
			hidden = hidden || p == "opacity" && svgAlpha(v) && svgFraction(v) <= 0.01 || p == "visibility" && v == "hidden" || p == "display" && v == "none"
			out = append(out, *e.from)
		}
		return out, hidden
	}
	runs := d.animRuns(st.anim, animIndex(ds, ix))
	kfs, hidden := show(runs)
	if hidden {
		kfs, _ = show(slices.DeleteFunc(runs, func(r animRun) bool { return r.start }))
	}
	return underKeyframes(ds, kfs)
}

// isEasing tells whether f, in lower case, is an easing function.
func isEasing(f string) bool {
	switch f {
	case "linear", "ease", "ease-in", "ease-out", "ease-in-out", "step-start", "step-end":
		return true
	}
	name, args, ok := css.Func(f)
	if !ok {
		return false
	}
	as := css.SplitTop(args, ',')
	switch name {
	case "cubic-bezier":
		for i, a := range as {
			d, ok := css.EvalMath(a, nil)
			if !ok || d.Unit != "" || i%2 == 0 && (d.V < 0 || d.V > 1) {
				return false
			}
		}
		return len(as) == 4
	case "steps":
		n, ok := css.Integer(strings.TrimSpace(as[0]))
		if !ok || n < 1 || len(as) > 2 {
			return false
		}
		if len(as) == 2 {
			switch strings.TrimSpace(as[1]) {
			case "start", "jump-start", "end", "jump-end", "jump-both":
			case "jump-none":
				return n > 1
			default:
				return false
			}
		}
		return true
	case "linear":
		return len(as) > 1
	}
	return false
}

// easing returns the output progress of the easing function f at p; before
// tells that the animation has not begun.
func easing(f string, p float64, before bool) float64 {
	bezier := func(x1, y1, x2, y2 float64) float64 {
		if p <= 0 || p >= 1 {
			return min(max(p, 0), 1)
		}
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
	steps := func(n float64, jump string) float64 {
		k := math.Floor(p*n + 1e-9)
		start := jump == "start" || jump == "jump-start" || jump == "jump-both"
		if start {
			k++
		}
		if before && math.Mod(p*n, 1) == 0 {
			k--
		}
		jumps := n
		switch jump {
		case "jump-both":
			jumps++
		case "jump-none":
			jumps--
		}
		return min(max(k, 0), jumps) / jumps
	}
	switch f {
	case "linear":
		return p
	case "ease":
		return bezier(0.25, 0.1, 0.25, 1)
	case "ease-in":
		return bezier(0.42, 0, 1, 1)
	case "ease-out":
		return bezier(0, 0, 0.58, 1)
	case "ease-in-out":
		return bezier(0.42, 0, 0.58, 1)
	case "step-start":
		return steps(1, "start")
	case "step-end":
		return steps(1, "end")
	}
	name, args, _ := css.Func(f)
	as := css.SplitTop(args, ',')
	for i := range as {
		as[i] = strings.TrimSpace(as[i])
	}
	switch name {
	case "cubic-bezier":
		var v [4]float64
		for i := range min(len(as), 4) {
			d, _ := css.EvalMath(as[i], nil)
			v[i] = d.V
		}
		return bezier(v[0], v[1], v[2], v[3])
	case "steps":
		n, _ := css.Integer(as[0])
		jump := "end"
		if len(as) > 1 {
			jump = as[1]
		}
		return steps(float64(max(n, 1)), jump)
	case "linear":
		return linearEasing(as, p)
	}
	return p
}

// linearEasing returns the output of linear() with the stops as at p.
func linearEasing(as []string, p float64) float64 {
	type stop struct{ x, y float64 }
	var stops []stop
	for _, a := range as {
		y, xs := math.NaN(), []float64{}
		for _, w := range css.Fields(a) {
			if v, ok := css.Percent(w); ok && strings.HasSuffix(w, "%") {
				xs = append(xs, v)
			} else if v, err := strconv.ParseFloat(w, 64); err == nil {
				y = v
			}
		}
		if math.IsNaN(y) {
			return p
		}
		if len(xs) == 0 {
			xs = []float64{math.NaN()}
		}
		for _, x := range xs {
			stops = append(stops, stop{x, y})
		}
	}
	n := len(stops)
	if n < 2 {
		return p
	}
	if math.IsNaN(stops[0].x) {
		stops[0].x = 0
	}
	if math.IsNaN(stops[n-1].x) {
		stops[n-1].x = max(1, stops[0].x)
	}
	for i := 1; i < n; i++ {
		if math.IsNaN(stops[i].x) {
			j := i
			for math.IsNaN(stops[j].x) {
				j++
			}
			stops[i].x = stops[i-1].x + (stops[j].x-stops[i-1].x)/float64(j-i+1)
		}
		stops[i].x = max(stops[i].x, stops[i-1].x)
	}
	i := 0
	for i+2 < n && stops[i+1].x <= p {
		i++
	}
	a, b := stops[i], stops[i+1]
	if a.x == b.x {
		return b.y
	}
	return a.y + (b.y-a.y)*(p-a.x)/(b.x-a.x)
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
