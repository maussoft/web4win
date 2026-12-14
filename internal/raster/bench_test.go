package raster

import (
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
