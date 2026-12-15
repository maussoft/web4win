package engine

import (
	"fmt"
	"strings"
	"testing"
)

// The breaks between boxes, with the text and the place of each piece.
func TestBreaksBetweenBoxes(t *testing.T) {
	nw := func(s string) string { return `<span style="white-space:nowrap">` + s + `</span>` }
	for _, c := range []struct{ width, text, want string }{
		// The nearest common ancestor of the characters decides.
		{"10px", nw("屋") + nw("内") + nw("禁煙"), "屋0,0 内0,40 禁煙0,80"},
		{"10px", nw("屋") + "内", "屋0,0 内0,40"},
		{"10px", nw("<b style='white-space:normal'>屋</b><b style='white-space:normal'>内</b>"), "屋0,0 内20,0"},
		// Between ruby bases without annotations.
		{"10px", "<ruby><rb>屋<rb>内</ruby>", "屋0,0 内0,40"},
	} {
		p := ParseString(`<!doctype html><body style="margin:0"><div style="font-size:20px; line-height:40px; width:`+c.width+`">`+c.text+`</div>`, "http://example.com/").Render(cjkFonts{}, 400, 300, 1)
		var got []string
		for _, op := range p.Ops {
			if op.Kind == OpText && strings.TrimSpace(op.Text) != "" {
				got = append(got, fmt.Sprintf("%s%v,%v", strings.TrimSpace(op.Text), op.X, float64(int(op.Y/40))*40))
			}
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s %q: %s, want %s", c.width, c.text, s, c.want)
		}
	}
}

// A float is on the line that it fits on, also when the word after it does
// not, unless the line cannot break between them.
func TestFloatBeforeBreak(t *testing.T) {
	for _, c := range []struct {
		before string
		y      float64
	}{{"a bb ", 0}, {"a bb", 40}} {
		p := ParseString(`<!doctype html><body style="margin:0"><div style="font-size:20px; line-height:40px; width:80px">`+c.before+`<i id=f style="float:right; width:30px; height:10px"></i>ccc</div>`, "http://example.com/").Render(cjkFonts{}, 400, 300, 1)
		if y := byID(t, p, "f").y; y != c.y {
			t.Errorf("after %q: the float is at %v, want %v", c.before, y, c.y)
		}
	}
}

// Punctuation that goes with words is spaced from ideographs in Chinese.
func TestAutospacePunctuation(t *testing.T) {
	for _, c := range []struct {
		lang, text string
		spaced     bool
	}{
		{"zh", "水%水", true},
		{"zh-Hant", "水#水", true},
		{"ja", "水%水", false},
		{"", "水%水", false},
		{"zh", "水/水", false},
		{"zh", "水。水", false},
	} {
		w := func(s string) float64 {
			p := ParseString(`<!doctype html><div id=d lang="`+c.lang+`" style="float:left; font-size:20px; text-autospace:`+s+`">`+c.text+`</div>`, "http://example.com/").Render(cjkFonts{}, 400, 300, 1)
			return byID(t, p, "d").w
		}
		if got := w("normal") > w("no-autospace"); got != c.spaced {
			t.Errorf("%s %q: spaced %v", c.lang, c.text, got)
		}
	}
}
