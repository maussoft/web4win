package engine

import (
	"fmt"
	"strings"
	"testing"

	"github.com/maussoft/web4win/internal/css"
)

// The characters of vertical text are upright or turned by
// text-orientation, and text-combine-upright sets text in a square of 1em.
// The font of the tests has characters of half an em, and an ascent and
// descent of 1em together, the vertical advance.
func TestVerticalOrientation(t *testing.T) {
	for _, c := range []struct{ style, text, want string }{
		// Each op: text, quarter turns, top.
		{"text-autospace:no-autospace", "水ab。", "水/0/16 ab/1/20 ︒/0/56"},
		{"text-orientation:upright", "ab", "a/0/16 b/0/36"},
		{"text-orientation:upright; letter-spacing:5px", "ab", "a/0/16 b/0/41"},
		{"text-orientation:upright; direction:rtl", "ab", "a/0/16 b/0/36"},
		{"text-orientation:sideways", "ab水", "ab/1/0 水/1/21.25"},
		{"text-combine-upright:all", "1234", "1234/0/16*0.5"},
		{"text-combine-upright:digits 2", "a12b345", "a/1/0 12/0/26 b345/1/30"},
		{"writing-mode:sideways-rl; text-combine-upright:all", "12", "12/1/0"},
	} {
		p := render(t, `<!doctype html><body style="margin:0"><div style="writing-mode:vertical-rl; height:300px; font-size:20px; line-height:1; `+
			c.style+`">`+c.text+`</div>`)
		var got []string
		for _, op := range p.Ops {
			if op.Kind == OpText {
				s := fmt.Sprintf("%s/%d/%v", op.Text, op.Rot, op.Y)
				if op.ScaleX > 0 {
					s += fmt.Sprintf("*%v", op.ScaleX)
				}
				got = append(got, s)
			}
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s %s: %s, want %s", c.style, c.text, s, c.want)
		}
	}
}

// The units ch and vi are along the line.
func TestVerticalUnits(t *testing.T) {
	for _, c := range []struct {
		style string
		want  float64
	}{
		{"", 50},
		{"writing-mode:vertical-rl", 50},
		{"writing-mode:vertical-rl; text-orientation:upright", 100},
	} {
		p := render(t, `<!doctype html><div style="font-size:20px; height:10px; width:5ch; background:lime; `+c.style+`"></div>`)
		for _, op := range p.Ops {
			if op.Kind == OpFill && op.Color == (css.Color{G: 255, A: 255}) && op.R.W != c.want {
				t.Errorf("%s: 5ch is %v, want %v", c.style, op.R.W, c.want)
			}
		}
	}
}

// The underline of vertical text is on its left, in Japanese on its right,
// where the overline is else.
func TestVerticalUnderline(t *testing.T) {
	x := func(attrs string) float64 {
		p := render(t, `<!doctype html><body style="margin:0"><div style="writing-mode:vertical-lr; font-size:20px; line-height:1; text-decoration:underline lime; `+attrs+`>水</div>`)
		for _, op := range p.Ops {
			if op.Kind == OpFill && op.Color == (css.Color{G: 255, A: 255}) {
				return op.R.X
			}
		}
		return -100
	}
	left, right := x(`"`), x(`text-underline-position:right"`)
	if ja := x(`" lang="ja"`); ja != right {
		t.Errorf("underline in Japanese at %v, want %v", ja, right)
	}
	if left > 2 || left < -2 || right < 18 {
		t.Errorf("underlines at %v and %v", left, right)
	}
}
