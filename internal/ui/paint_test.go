//go:build windows

package ui

import (
	"testing"

	"github.com/maussoft/web4win/internal/benchpage"
	"github.com/maussoft/web4win/internal/engine"
)

// BenchmarkPaint measures painting a part of a page, halfway down, as the
// view does. It runs under Wine too:
//
//	GOOS=windows go test -c -o ui.test.exe ./internal/ui
//	xvfb-run -a wine ui.test.exe -test.run '^$' -test.bench Paint
func BenchmarkPaint(b *testing.B) {
	const w, h = 1280, 900
	fonts := newGDIFonts()
	for _, p := range benchpage.Pages() {
		b.Run(p.Name, func(b *testing.B) {
			page := engine.ParseString(p.Src, "https://example.com/page").Render(fonts, w, h, 1)
			screen, _, _ := user32.NewProc("GetDC").Call(0)
			dc, _, _ := procCreateCompatibleDC.Call(screen)
			bmp, _, _ := procCreateCompatibleBitmap.Call(screen, w, h)
			old, _, _ := procSelectObject.Call(dc, bmp)
			images := newImageCache()
			b.ReportAllocs()
			for b.Loop() {
				gp := &gdiPainter{hdc: dc, images: images}
				sy := page.H / 2
				gp.paint(visibleOps(page.Ops, sy, h), 0, sy)
				gp.free()
				procGdiFlush.Call()
			}
			images.clear()
			procSelectObject.Call(dc, old)
			deleteObject(bmp)
			procDeleteDC.Call(dc)
			user32.NewProc("ReleaseDC").Call(0, screen)
		})
	}
}
