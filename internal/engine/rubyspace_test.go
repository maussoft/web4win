package engine

import (
	"fmt"
	"strings"
	"testing"
)

// The spaces at the edges of ruby bases collapse with those around them and
// go at the edges of lines, and segment breaks go between ideographs.
func TestRubySpaces(t *testing.T) {
	for _, c := range []struct{ width, text, want string }{
		// The text and x of each piece of the base level, by line; an
		// ideograph is 20px wide and a letter or space 10px.
		{"300px", "<ruby>\n屋<rt></rt>内<rt></rt>\n禁<rt></rt>\n煙<rt></rt>\n</ruby>\n席", "屋0 内20 禁40 煙60 席80"},
		{"300px", "<ruby>屋<rt></rt> 内<rt></rt></ruby>", "屋0 内30"},
		{"300px", "<ruby>go <rt></rt></ruby>|", "go0 |30"},
		{"300px", "<ruby>go <rt></rt></ruby> |", "go0 |30"},
		{"300px", "a <ruby> go<rt></rt></ruby>|", "a0 go20 |40"},
		{"300px", "a<ruby> go<rt></rt></ruby>|", "a0 go20 |40"},
		{"40px", "a<ruby> go <rt></rt></ruby>to", "a0 go20 / to0"},
		{"30px", "aa<ruby> go <rt></rt></ruby>to", "aa0 / go0 / to0"},
		{"max-content", "<ruby>go <rt></rt></ruby>", "go0"},
		{"300px", "漢\n<b>字</b>\n<i>a</i>", "漢0 字20 a50"},
	} {
		p := ParseString(`<!doctype html><body style="margin:0"><div id=d style="font-size:20px; line-height:40px; width:`+c.width+`">`+c.text+`</div>`, "http://example.com/").Render(cjkFonts{}, 400, 300, 1)
		var sb strings.Builder
		y := -1.0
		for _, op := range p.Ops {
			if op.Kind != OpText || strings.TrimSpace(op.Text) == "" {
				continue
			}
			if y >= 0 && op.Y != y {
				sb.WriteString(" /")
			}
			y = op.Y
			x := op.X + 10*float64(len(op.Text)-len(strings.TrimLeft(op.Text, " ")))
			fmt.Fprintf(&sb, " %s%v", strings.TrimSpace(op.Text), x)
		}
		if got := strings.TrimSpace(sb.String()); got != c.want {
			t.Errorf("%s %q: %s, want %s", c.width, c.text, got, c.want)
		}
		if w := byID(t, p, "d").w; c.width == "max-content" && w != 20 {
			t.Errorf("%q: %v wide, want 20", c.text, w)
		}
	}
}
