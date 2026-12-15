package raster

import (
	"fmt"
	"strings"
	"testing"

	"github.com/maussoft/web4win/internal/benchpage"
	"github.com/maussoft/web4win/internal/engine"
)

// BenchmarkRender measures the first render of a page: parsing, the
// cascade, the layout and the display list, with the fonts loaded and the
// widths of the words measured before, as GDI keeps them too. Compare two
// versions with several counts, and by allocations where the machine is
// busy:
//
//	go test ./internal/raster -run '^$' -bench Render -count 5
func BenchmarkRender(b *testing.B) {
	for _, p := range benchpage.Pages() {
		b.Run(p.Name, func(b *testing.B) {
			fonts := &Fonts{}
			b.ReportAllocs()
			for b.Loop() {
				engine.ParseString(p.Src, "https://example.com/page").Render(fonts, 1280, 900, 1)
			}
		})
	}
}

// patternPage is an inline <svg> with a pattern of n by 10 tiles, which are
// clipped one by one, in a document with as much in it again that they do
// not use.
func patternPage(n int) string {
	var rest strings.Builder
	for i := range 200 {
		fmt.Fprintf(&rest, `<path d="M%d 300l5 5l-5 5z" fill="green"/>`, i*5)
	}
	return fmt.Sprintf(`<svg width="1000" height="700"><defs><pattern id="p" width="%d" height="60" patternUnits="userSpaceOnUse">`+
		`<rect width="10" height="10" fill="red"/><circle cx="10" cy="10" r="5"/></pattern></defs>%s<rect width="1000" height="600" fill="url(#p)"/></svg>`,
		1000/n, rest.String())
}

// BenchmarkPattern measures the drawing of an inline <svg> with patterns.
func BenchmarkPattern(b *testing.B) {
	for _, n := range []int{10, 20, 40} {
		src := patternPage(n)
		b.Run(fmt.Sprint(n*10, "tiles"), func(b *testing.B) {
			fonts := &Fonts{}
			b.ReportAllocs()
			for b.Loop() {
				engine.ParseString(src, "https://example.com/page").Render(fonts, 1280, 900, 1)
			}
		})
	}
}

// TestPatternWork checks that the work to draw a pattern grows with the
// number of its tiles, not with the size of the document for each of them,
// which is to its square.
func TestPatternWork(t *testing.T) {
	allocs := func(n int) float64 {
		src := patternPage(n)
		fonts := &Fonts{}
		return testing.AllocsPerRun(1, func() {
			engine.ParseString(src, "https://example.com/page").Render(fonts, 1280, 900, 1)
		})
	}
	few, many := allocs(5), allocs(20)
	if many > 4.5*few {
		t.Errorf("%v allocations for 4 times the tiles of %v", many, few)
	}
}
