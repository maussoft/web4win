//go:build windows

package ui

import (
	"math"
	"strings"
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
	for _, p := range append(benchpage.Pages(), effectPages()...) {
		b.Run(p.Name, func(b *testing.B) {
			page := engine.ParseString(p.Src, "https://example.com/page").Render(fonts, w, h, 1)
			screen, _, _ := user32.NewProc("GetDC").Call(0)
			dc, _, _ := procCreateCompatibleDC.Call(screen)
			bmp, _, _ := procCreateCompatibleBitmap.Call(screen, w, h)
			old, _, _ := procSelectObject.Call(dc, bmp)
			images := newImageCache()
			b.ReportAllocs()
			for n := 0; b.Loop(); n++ {
				gp := &gdiPainter{hdc: dc, images: images}
				sy := page.H / 2
				if strings.HasPrefix(p.Name, "Scroll") {
					sy = math.Floor(sy) + float64(n%10)*40
				}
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

// effectPages returns pages with a lot of one effect that is drawn in a
// bitmap of its own. Those whose name starts with Scroll are scrolled
// between the paints.
func effectPages() []benchpage.Page {
	page := func(name, style string) benchpage.Page {
		var b strings.Builder
		b.WriteString(`<!DOCTYPE html><style>body{margin:0;font:14px sans-serif;background:#eef}
.c{float:left;width:280px;height:180px;margin:15px;padding:5px;box-sizing:border-box;background:linear-gradient(#fff,#8ac)}` + style + `</style>`)
		for range 120 {
			b.WriteString(`<div class=c><h3>A card</h3><p>With some text in it, over a few lines, so that there is something to draw.</p></div>`)
		}
		return benchpage.Page{Name: name, Src: b.String()}
	}
	return []benchpage.Page{
		page("ScrollClip", `.c{border-radius:12px;overflow:hidden}`),
		page("ScrollBlur", `.c{filter:blur(2px)}`),
		page("ScrollDropShadow", `.c{filter:drop-shadow(0 4px 6px #0008);border-radius:8px}`),
		page("ScrollTextShadow", `h3,p{text-shadow:1px 2px 4px #0008}`),
		page("ScrollMask", `.c{mask-image:linear-gradient(#000,#0000)}`),
		page("ScrollOpacity", `.c{opacity:.6}`),
	}
}
