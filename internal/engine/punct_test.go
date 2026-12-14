package engine

import (
	"fmt"
	"strings"
	"testing"
)

// cjkFont is a font of full-width characters, with the ink of brackets in
// one half of them and that of the middle dot in the middle.
type cjkFont struct{ size float64 }

func (f cjkFont) Ascent() float64     { return f.size * 0.8 }
func (f cjkFont) Descent() float64    { return f.size * 0.2 }
func (f cjkFont) LineHeight() float64 { return f.size }
func (f cjkFont) Width(s string) float64 {
	w := 0.0
	for _, r := range s {
		if r < 0x2018 {
			w += f.size / 2
		} else {
			w += f.size
		}
	}
	return w
}

func (f cjkFont) Ink(op Op, y0, y1 float64) [][2]float64 {
	var out [][2]float64
	x := op.X
	for _, r := range op.Text {
		a, b := 0.1, 0.9
		switch punctClass(r) {
		case punctOpen:
			a = 0.6
		case punctClose:
			b = 0.4
		case punctMiddle:
			a, b = 0.4, 0.6
		}
		out = append(out, [2]float64{x + a*f.size, x + b*f.size})
		x += f.Width(string(r))
	}
	return out
}

type cjkFonts struct{}

func (cjkFonts) Font(d FontDesc) Font { return cjkFont{d.Size} }

// text-spacing-trim sets full-width punctuation half-width next to other
// punctuation and at the edges of lines.
func TestTextSpacingTrim(t *testing.T) {
	for _, c := range []struct{ style, text, want string }{
		// The x of each piece of text, by line; a bracket set half-width
		// starts half an em before its place.
		{"", "国（（国", "国（0 （30 国50"},
		{"", "国））国", "国0 ）20 ）国30"},
		{"", "国）（国", "国）0 （30 国50"},
		{"", "国<b>）</b>（国", "国0 ）20 （30 国50"},
		{"", "国<b style='padding-left:1px'>）</b><i style='padding-left:1px'>）</i>国", "国0 ）21 ）42 国62"},
		{"", "国(（国", "国(0 （20 国40"},
		{"", "（国", "（国0"},
		{"text-spacing-trim: trim-start", "（国<br>（国", "（-10 国10 / （-10 国10"},
		{"text-spacing-trim: space-first; width: 50px", "（国国国（国<br>（国", "（国0 / 国国0 / （-10 国10 / （国0"},
		{"width: 50px; text-align: right", "国国）国", "国国0 ）40 / 国30"},
		{"width: 60px; text-align: right", "国国）国", "国国）0 / 国40"},
		{"width: 60px; text-align: right; text-spacing-trim: trim-both", "国国）国", "国国10 ）50 / 国40"},
		{"width: 50px; text-spacing-trim: space-all", "国国）国", "国0 / 国）0 / 国0"},
		{"text-spacing-trim: trim-all", "国）・国", "国0 ）20 ・25 国40"},
		{"text-spacing: none", "国（（国A", "国（（国A0"},
		{"text-spacing: trim-start no-autospace", "（国A", "（-10 国A10"},
		{"text-spacing: trim-start trim-start", "（国", "（国0"},
	} {
		src := `<!doctype html><body style="margin:0"><div style="font-size:20px; ` + c.style + `">` + c.text + `</div>`
		p := ParseString(src, "http://example.com/").Render(cjkFonts{}, 400, 300, 1)
		var sb strings.Builder
		y := 0.0
		for _, op := range p.Ops {
			if op.Kind != OpText {
				continue
			}
			if sb.Len() > 0 {
				if op.Y != y {
					sb.WriteString(" /")
				}
				sb.WriteString(" ")
			}
			y = op.Y
			fmt.Fprintf(&sb, "%s%v", op.Text, op.X)
		}
		if sb.String() != c.want {
			t.Errorf("%s %s: %s, want %s", c.style, c.text, sb.String(), c.want)
		}
	}
}
