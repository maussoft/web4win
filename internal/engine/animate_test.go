package engine

import (
	"math"
	"testing"

	"github.com/maussoft/web4win/internal/css"
)

// TestAnimationPolicy tests at which moment an animation is shown.
func TestAnimationPolicy(t *testing.T) {
	const frames = `@keyframes in{from{opacity:0}to{opacity:1}}
@keyframes out{to{opacity:0}}
@keyframes pulse{50%{opacity:.2}}
@keyframes slide{0%,100%{opacity:0}40%{opacity:.5}60%{opacity:1}}
@keyframes same{from,to{opacity:.3}}
@keyframes half{from{opacity:.2}to{opacity:.6}}`
	for _, c := range []struct {
		name, style string
		want        float64
	}{
		{"fade in, no fill", "animation:in 1s", 1},
		{"fade in, both", "animation:in 1s both", 1},
		{"fade in of a hidden element", "opacity:0;animation:in 1s forwards", 1},
		{"fade in that starts late", "opacity:0;animation:in 1s 5s forwards", 1},
		{"fade in with a long delay", "animation:in 1s 100s both", 1},
		{"slow fade in", "animation:in 1000s both", 1},
		{"paused fade in", "animation:in 1s both paused", 1},
		{"paused fade in of a hidden element", "opacity:0;animation:in 1s both paused", 1},
		{"paused fade in, reversed keyframes", "opacity:0;animation:out 1s both paused reverse", 0},
		{"fade out", "animation:out 1s forwards", 0},
		{"fade out, no fill", "animation:out 1s", 1},
		{"pulse", "animation:pulse 1s infinite", 1},
		{"slide of a hidden element", "opacity:0;animation:slide 9s infinite", 1},
		{"constant", "animation:same 1s infinite", .3},
		{"paused halfway", "animation:half 2s -1s linear paused", .4},
		{"slow halfway", "animation:half 1000s -500s linear", .4},
		{"paused before its start", "animation:half 2s 1s linear paused", 1},
		{"paused before its start, backwards", "animation:half 2s 1s linear backwards paused", .2},
		{"alternate", "animation:half 2s -3.5s linear 2 alternate paused", .3},
		{"reverse", "animation:half 2s -.5s linear reverse paused", .5},
		{"one and a half", "animation:half 2s 1.5 linear forwards", .4},
		{"steps", "animation:half 2s -1.5s steps(2) paused", .4},
		{"steps, start", "animation:half 2s -.5s steps(2,start) paused", .4},
		{"important", "opacity:.7!important;animation:half 1s forwards", .7},
		{"two", "animation:out 1s forwards,half 1s forwards", .6},
		{"no keyframes", "animation:nothing 1s forwards", 1},
		{"not valid", "animation:in 1s forwards;animation:half 1s 2s 3s", 1},
		{"driven by scrolling", "animation:half 1s forwards;animation-timeline:scroll()", 1},
	} {
		st := zoomStyles(t, `<style>`+frames+`</style><div id=a style="`+c.style+`"></div>`)["a"]
		if math.Abs(st.Opacity-c.want) > 1e-6 {
			t.Errorf("%s: opacity is %v, want %v", c.name, st.Opacity, c.want)
		}
	}
}

// TestAnimationBlend tests what is between two keyframes.
func TestAnimationBlend(t *testing.T) {
	one := func(decls, from, to string) *Style {
		t.Helper()
		return zoomStyles(t, `<style>@keyframes k{from{`+from+`}to{`+to+`}}#a{`+decls+`;animation:k 2s -1s linear paused}</style><div id=a></div>`)["a"]
	}
	const k = 1.5 // device pixels per CSS pixel
	if st := one("font-size:10px", "width:10px;margin:1em", "width:50%;margin:30px"); st.Width.Resolve(100*k) != 30*k || st.Margin[2].Px != 20*k {
		t.Errorf("width %v, margin %v", st.Width.Resolve(100*k), st.Margin[2].Px)
	}
	if st := one("width:40px", "width:20px", ""); st.Width.Px != 30*k {
		t.Errorf("width to the underlying value is %v", st.Width.Px)
	}
	if st := one("", "width:10px", "width:auto"); !st.Width.Auto {
		t.Errorf("width to auto is %v", st.Width)
	}
	if st := one("color:#000;border:2px solid", "color:#000", "color:#640000"); st.Color != (css.Color{R: 50, A: 255}) || st.BorderColor[0] != st.Color {
		t.Errorf("color %v, border %v", st.Color, st.BorderColor[0])
	}
	if st := one("", "visibility:hidden;z-index:1", "visibility:visible;z-index:4"); st.Visibility != "visible" || st.ZIndex != 3 {
		t.Errorf("visibility %v, z-index %v", st.Visibility, st.ZIndex)
	}
	if st := one("", "transform:translateX(10px) rotate(0deg)", "transform:translate(30px,20px) rotate(90deg)"); st.Transforms[0] != "translate(20px, 10px) rotate(45deg)" {
		t.Errorf("transform is %q", st.Transforms[0])
	}
	if st := one("", "transform:none;scale:1", "transform:translateY(20px);scale:3 2"); st.Transforms[0] != "translate(0px, 10px)" || st.Transforms[3] != "2 1.5" {
		t.Errorf("transforms are %q", st.Transforms)
	}
	if st := one("", "transform:rotate(0deg)", "transform:scale(3)"); st.Transforms[0] != "matrix(2, 0, 0, 2, 0, 0)" {
		t.Errorf("transform by matrices is %q", st.Transforms[0])
	}
	if st := one("", "box-shadow:none", "box-shadow:4px 6px #000"); len(st.Shadows) != 1 || st.Shadows[0].X != 2*k || st.Shadows[0].Color.A != 128 {
		t.Errorf("shadows are %v", st.Shadows)
	}
	if st := one("", "--x:10px;width:var(--x)", "--x:30px;width:var(--x)"); st.Width.Px != 30*k {
		t.Errorf("width by a custom property is %v", st.Width.Px)
	}
}

// TestKeyframesCascade tests which @keyframes rule counts and where its
// declarations are in the cascade.
func TestKeyframesCascade(t *testing.T) {
	for _, c := range []struct {
		name, css string
		want      float64
	}{
		{"the last rule", `@keyframes k{to{width:1px}}@keyframes k{to{width:2px}}`, 2},
		{"unlayered over layers", `@keyframes k{to{width:1px}}@layer a{@keyframes k{to{width:2px}}}`, 1},
		{"the last layer", `@layer a,b;@layer b{@keyframes k{to{width:1px}}}@layer a{@keyframes k{to{width:2px}}}`, 1},
		{"media", `@keyframes k{to{width:1px}}@media (min-width:1px){@keyframes k{to{width:2px}}}@media print{@keyframes k{to{width:3px}}}`, 2},
		{"supports", `@supports (width:1px){@keyframes k{to{width:2px}}}@supports (nope:1px){@keyframes k{to{width:3px}}}`, 2},
		{"important in a keyframe", `@keyframes k{to{width:2px;width:3px!important}}`, 2},
		{"important over it", `@keyframes k{to{width:2px}}div{width:9px!important}`, 9},
		{"revert-layer", `@keyframes k{to{width:revert-layer}}div{width:5px}`, 5},
		{"a string", `@keyframes "k"{to{width:2px}}`, 2},
		{"a bad selector", `@keyframes k{to{width:2px}200%,to{width:3px}}`, 2},
	} {
		st := zoomStyles(t, `<style>`+c.css+`div{animation:k 1s forwards}</style><div id=a></div>`)["a"]
		if st.Width.Px != c.want*1.5 {
			t.Errorf("%s: width is %v, want %v", c.name, st.Width.Px/1.5, c.want)
		}
	}
	d := ParseString(`<!DOCTYPE html><style>@keyframes k{to{width:2px}}#a::before{content:"a";animation:k 1s forwards}</style><div id=a>x</div>`, "about:blank")
	d.cascade(fakeFonts{}, 800, 600, 1)
	for n, ns := range d.styles {
		if attrVal(n, "id") == "a" && (ns.before == nil || ns.before.Width.Px != 2) {
			t.Error("::before is not animated")
		}
	}
}

// TestRegisteredProperties tests @property.
func TestRegisteredProperties(t *testing.T) {
	st := zoomStyles(t, `<style>
@property --len{syntax:"<length>";inherits:false;initial-value:7px}
@property --inh{syntax:"<length>";inherits:true;initial-value:3px}
@property --bad{syntax:"<length>";inherits:false}
@layer a,b;
@layer b{@property --lay{syntax:"*";inherits:false;initial-value:4px}}
@layer a{@property --lay{syntax:"*";inherits:false;initial-value:5px}}
@media print{@property --med{syntax:"*";inherits:false;initial-value:5px}}
@keyframes k{from{--len:10px}to{--len:30px}}
div{width:var(--len);height:var(--inh);min-width:var(--lay);min-height:var(--med,2px);max-width:var(--bad,8px)}
#b{--len:20px;--inh:2em;font-size:20px}#c{font-size:10px}#d{--len:red}#e{animation:k 2s -1s linear paused}
</style><div id=a></div><div id=b><div id=c></div></div><div id=d></div><div id=e></div>`)
	const k = 1.5
	a, b, c := st["a"], st["b"], st["c"]
	if a.Width.Px != 7*k || a.Height.Px != 3*k || a.MinWidth.Px != 4*k || a.MinHeight.Px != 2*k || a.MaxWidth.Px != 8*k {
		t.Errorf("initial values: %v %v %v %v %v", a.Width, a.Height, a.MinWidth, a.MinHeight, a.MaxWidth)
	}
	if b.Width.Px != 20*k || b.Height.Px != 40*k {
		t.Errorf("set: %v %v", b.Width, b.Height)
	}
	if c.Width.Px != 7*k || c.Height.Px != 40*k {
		t.Errorf("inherited: %v %v", c.Width, c.Height)
	}
	if w := st["d"].Width.Px; w != 7*k {
		t.Errorf("not of the syntax: %v", w)
	}
	if w := st["e"].Width.Px; w != 20*k {
		t.Errorf("animated: %v", w)
	}
}

func TestEasing(t *testing.T) {
	for _, c := range []struct {
		f       string
		p, want float64
	}{
		{"linear", .3, .3}, {"ease-in-out", .5, .5}, {"cubic-bezier(0,1,1,0)", .5, .5},
		{"steps(4)", .6, .5}, {"steps(4,jump-both)", .6, .6}, {"steps(3,jump-none)", .5, .5}, {"step-start", 0, 1}, {"step-end", .99, 0},
		{"linear(0,.5 20%,1)", .2, .5}, {"linear(0,1,0)", .75, .5},
	} {
		if !isEasing(c.f) {
			t.Errorf("%s is not valid", c.f)
		}
		if got := easing(c.f, c.p, false); math.Abs(got-c.want) > 1e-6 {
			t.Errorf("%s at %v is %v, want %v", c.f, c.p, got, c.want)
		}
	}
	for _, f := range []string{"cubic-bezier(2,0,0,0)", "cubic-bezier(0,0,0)", "steps(0)", "steps(1,jump-none)", "steps(2,middle)", "fast"} {
		if isEasing(f) {
			t.Errorf("%s is valid", f)
		}
	}
}

func TestSupportsAnimation(t *testing.T) {
	for _, c := range []struct {
		prop, v string
		want    bool
	}{
		{"animation", "k 1s", true}, {"animation-name", "none", true}, {"animation-duration", "1s", true}, {"animation-duration", "-1s", false},
		{"animation-timeline", "scroll()", false}, {"animation-composition", "add", true}, {"animation-fill-mode", "never", false},
	} {
		if got := supportsDecl(c.prop, c.v); got != c.want {
			t.Errorf("@supports (%s: %s) is %v", c.prop, c.v, got)
		}
	}
}
