package engine

import (
	"fmt"
	"strings"
	"testing"

	"unicode/utf8"
)

// fakeFont has fixed metrics: every character is half the size wide.
type fakeFont struct{ size float64 }

func (f fakeFont) Ascent() float64     { return f.size * 0.8 }
func (f fakeFont) Descent() float64    { return f.size * 0.2 }
func (f fakeFont) LineHeight() float64 { return f.size * 1.2 }
func (f fakeFont) Width(s string) float64 {
	return float64(utf8.RuneCountInString(s)) * f.size / 2
}

type fakeFonts struct{}

func (fakeFonts) Font(d FontDesc) Font { return fakeFont{d.Size} }

func dump(b *Box, depth int, sb *strings.Builder) {
	name := "anon"
	if b.node != nil {
		name = b.node.Data
	}
	fmt.Fprintf(sb, "%s%s kind=%d disp=%s x=%.1f y=%.1f w=%.1f h=%.1f lines=%d inl=%v text=%q\n", strings.Repeat("  ", depth), name, b.kind, b.st.Display, b.x, b.y, b.w, b.h, len(b.lines), b.inlineFC, b.text)
	for _, k := range b.kids {
		dump(k, depth+1, sb)
	}
}

func TestDumpTable(t *testing.T) {
	d := ParseString(`<table border=1><tr><td>a<td>bb</table>`, "http://x/")
	p := d.Render(fakeFonts{}, 400, 600, 1)
	var sb strings.Builder
	dump(p.boxes, 0, &sb)
	t.Log(sb.String())
}
