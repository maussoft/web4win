package engine

import (
	"math"
	"testing"

	"github.com/maussoft/web4win/internal/css"
)

// The borders of an inline box in vertical text are on their own sides of
// the page, and the text shadow keeps its offset on the page.
func TestVerticalInlineBox(t *testing.T) {
	for _, wm := range []string{"vertical-rl", "vertical-lr", "sideways-lr"} {
		p := render(t, `<!doctype html><body style="margin:0"><div style="writing-mode:`+wm+`; height:200px">a<span
			style="border:solid red; border-width:1px 2px 3px 4px; border-left-color:blue; border-bottom-color:lime; text-shadow:5px 0 blue">x</span></div>`)
		box := func(c css.Color) Rect {
			for _, op := range p.Ops {
				if op.Kind == OpFill && op.Color == c || op.Kind == OpPoly && op.Color == c {
					r := op.R
					for i, pt := range op.Pts {
						if i == 0 {
							r = Rect{pt.X, pt.Y, 0, 0}
						}
						r = r.Union(Rect{pt.X, pt.Y, 0, 0})
					}
					return r
				}
			}
			return Rect{}
		}
		left, bottom := box(css.Color{B: 255, A: 255}), box(css.Color{G: 255, A: 255})
		if left.W != 4 || left.H < 5 {
			t.Errorf("%s: left border %v", wm, left)
		}
		if bottom.H != 3 || bottom.W < 5 {
			t.Errorf("%s: bottom border %v", wm, bottom)
		}
		var shadow, text *Op
		for i := range p.Ops {
			if op := &p.Ops[i]; op.Kind == OpText && op.Text == "x" {
				if op.Mono {
					shadow = op
				} else {
					text = op
				}
			}
		}
		if shadow == nil || text == nil || math.Abs(shadow.X-text.X-5) > 0.01 || shadow.Y != text.Y {
			t.Errorf("%s: shadow %+v of %+v", wm, shadow, text)
		}
	}
}

// Text against the direction of its letters is marked for platforms that
// order it themselves.
func TestOverrideText(t *testing.T) {
	for _, c := range []struct {
		s    string
		rtl  bool
		want string
	}{
		{"ab 1", false, "ab 1"},
		{"א>ב", true, "א>ב"},
		{"א>", false, "‭א>‬"},
		{"ab", true, "‮ab‬"},
	} {
		if got, ok := OverrideText(c.s, c.rtl); got != c.want || ok != (got != c.s) {
			t.Errorf("%q rtl %v: %q %v", c.s, c.rtl, got, ok)
		}
	}
}
