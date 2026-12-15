//go:build windows

package ui

import (
	"os"
	"reflect"
	"testing"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/engine"
)

// TestPickWeb checks that the families without @font-face rules are kept
// for when GDI does not take the web font, instead of none, which would
// draw the text in the default serif font.
func TestPickWeb(t *testing.T) {
	w := &engine.WebFont{}
	d := engine.FontDesc{
		Family: []string{"open sans", "system-ui", "sans-serif"},
		Web:    [][]*engine.WebFont{{w}, nil, nil},
	}
	got, rest := pickWeb(d)
	if got != w {
		t.Errorf("the web font is %v", got)
	}
	if want := []string{"system-ui", "sans-serif"}; !reflect.DeepEqual(rest, want) {
		t.Errorf("the other families are %q, want %q", rest, want)
	}
	// Not loaded yet.
	d.Web[0] = []*engine.WebFont{}
	if got, rest := pickWeb(d); got != nil || len(rest) != 2 {
		t.Errorf("before loading: %v, %q", got, rest)
	}
	// An installed font first.
	d.Family = []string{"arial", "open sans", "sans-serif"}
	d.Web = [][]*engine.WebFont{nil, {w}, nil}
	if got, rest := pickWeb(d); got != nil || !reflect.DeepEqual(rest, []string{"arial", "sans-serif"}) {
		t.Errorf("after an installed font: %v, %q", got, rest)
	}
}

// TestVariableWebFont checks that GDI draws a variable web font at the
// weight asked for, not at the default one: its bar is a tenth of an em
// wide at 300 and three tenths at 700.
func TestVariableWebFont(t *testing.T) {
	data, err := os.ReadFile("../webfont/testdata/bar-var.ttf")
	if err != nil {
		t.Fatal(err)
	}
	fonts := newGDIFonts()
	w := &engine.WebFont{Data: data, SizeAdjust: 1, Ascent: -1, Descent: -1, LineGap: -1, WeightRange: [2]float64{300, 700}}
	for _, c := range []struct {
		weight int
		width  float64
	}{{300, 20}, {500, 30}, {700, 40}} {
		f := fonts.Font(engine.FontDesc{Family: []string{"bar"}, Web: [][]*engine.WebFont{{w}}, Size: 100, Weight: c.weight})
		if got := f.Width("I"); got != c.width {
			t.Errorf("weight %d: width %v, want %v", c.weight, got, c.width)
		}
		m := paintOps(t, []engine.Op{{Kind: engine.OpText, X: 0, Y: 80, Text: "I", Font: f, Color: css.Color{A: 255}}}, 60, 100)
		ink := 0
		for x := range 60 {
			if m.RGBAAt(x, 50).R < 128 {
				ink++
			}
		}
		if want := int(c.width) - 10; ink < want-1 || ink > want+1 {
			t.Errorf("weight %d: a bar of %d pixels, want %d", c.weight, ink, want)
		}
	}
}
