//go:build windows

package ui

import (
	"bytes"
	"image"
	"testing"

	"github.com/maussoft/web4win/internal/engine"
)

// layerPage has all that is drawn in bitmaps of its own.
const layerPage = `<!DOCTYPE html><style>body{margin:0;font:20px sans-serif;background:linear-gradient(90deg,#fff,#48c)}
div{margin:10px;padding:10px}</style>
<div style="mix-blend-mode:multiply;background:#fc8">multiply</div>
<div style="mix-blend-mode:difference;background:#fc8;filter:blur(1px)">difference</div>
<div style="color:#f008;text-shadow:1px 1px 2px #000">half red</div>
<div style="opacity:.5;background:#0808">half green</div>
<div style="backdrop-filter:blur(4px) invert(1);border-radius:20px;background:#fff4">backdrop</div>
<div style="border-radius:20px;overflow:hidden;opacity:.5;background:#00f">
<div style="filter:drop-shadow(3px 3px 2px red);border-radius:9px;overflow:hidden;background:#ff0">in two clips</div></div>
<div style="clip-path:circle(40%);background:red">clipped</div>
<div style="background:#000;border-radius:30px;box-shadow:0 0 20px red;mask-image:linear-gradient(#000,#0000)">masked</div>
<div style="height:600px"></div>`

// TestKeptLayers checks that painting while the page scrolls, with the
// bitmaps and layers of the paints before, gives the same as painting
// without those.
func TestKeptLayers(t *testing.T) {
	const w, h = 500, 300
	page := engine.ParseString(layerPage, "").Render(newGDIFonts(), w, h, 1)
	kept := newImageCache()
	defer kept.clear()
	paint := func(images *imageCache, ops []engine.Op, sx, sy float64) *image.RGBA {
		d, buf := newDIB(w, h)
		defer d.free()
		p := &gdiPainter{hdc: d.dc, images: images}
		p.paint(visibleOps(ops, sy, h), sx, sy)
		p.free()
		procGdiFlush.Call()
		return &image.RGBA{Pix: bytes.Clone(buf), Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	}
	check := func(name string, ops []engine.Op, sx, sy float64) {
		t.Helper()
		fresh := newImageCache()
		defer fresh.clear()
		got, want := paint(kept, ops, sx, sy), paint(fresh, ops, sx, sy)
		for i := range want.Pix {
			if i%4 < 3 && got.Pix[i] != want.Pix[i] {
				t.Errorf("%s: the pixel at %d,%d differs at scroll position %v,%v", name, i/4%w, i/4/w, sx, sy)
				return
			}
		}
	}
	for _, sy := range []float64{0, 40, 95, 96, 200, 40, 0.5, 390, 0} {
		check("scrolled", page.Ops, 0, sy)
	}
	check("to the right", page.Ops, 7, 0)
	n := kept.layers.n
	if n == 0 {
		t.Error("no layers are kept")
	}
	check("again", page.Ops, 7, 0)
	if kept.layers.n != n {
		t.Errorf("%d layers are kept, want still %d", kept.layers.n, n)
	}
	// The same layers with something else in them.
	ops := append([]engine.Op{}, page.Ops...)
	for i := range ops {
		if ops[i].Kind == engine.OpText {
			ops[i].Text = "other"
		}
	}
	check("other text", ops, 7, 0)
	kept.layers.trim()
	check("after trimming", page.Ops, 0, 0)
}

// TestLayerCacheTrim checks that the cache keeps the layers used last.
func TestLayerCacheTrim(t *testing.T) {
	var c layerCache
	defer c.clear()
	ops := []engine.Op{{Kind: engine.OpLayer}}
	first := layerPlace{w: 1, h: 1}
	for i := range maxLayers + 10 {
		d, _ := newDIB(1, 1)
		if d == nil {
			t.Fatal("no bitmap")
		}
		c.add(d, ops, layerPlace{y: float64(i), w: 1, h: 1})
		if c.find(ops, first) == nil {
			t.Fatalf("the first layer is gone after %d", i)
		}
	}
	if c.n > maxLayers || c.find(ops, layerPlace{y: 1, w: 1, h: 1}) != nil || c.find(ops, layerPlace{y: maxLayers, w: 1, h: 1}) == nil {
		t.Errorf("%d layers are kept, not those used last", c.n)
	}
}

// TestSmoothClip checks the corners of a rounded clip: what is below shows
// outside them and halfway through at the edge, and what is in it does not.
func TestSmoothClip(t *testing.T) {
	m := paintPage(t, newGDIFonts(), `<!DOCTYPE html><style>body{margin:0}section{height:200px;background:#00f}
div{width:100px;height:100px;border-radius:50px;overflow:hidden}p{margin:0;height:300px;background:#f00}</style><section><div><p></p></div></section>`, 120, 120)
	for _, c := range []struct {
		x, y int
		r, b uint8
	}{{50, 50, 255, 0}, {1, 1, 0, 255}, {98, 98, 0, 255}, {50, 1, 255, 0}, {50, 101, 0, 255}} {
		if px := m.RGBAAt(c.x, c.y); px.R != c.r || px.B != c.b {
			t.Errorf("%v at %d,%d, want red %d and blue %d", px, c.x, c.y, c.r, c.b)
		}
	}
	mixed := 0
	for x := range 50 {
		if px := m.RGBAAt(x, 14); px.R > 0 && px.B > 0 {
			if mixed++; int(px.R)+int(px.B) < 250 || int(px.R)+int(px.B) > 260 {
				t.Errorf("%v at the edge", px)
			}
		}
	}
	if mixed == 0 {
		t.Error("the edge is not antialiased")
	}
}
