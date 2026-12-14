package raster

import (
	"encoding/base64"
	"image/color"
	"strings"
	"testing"

	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
)

// SVG in pages and the painting of transformed boxes, by the colour of
// some of their pixels.
func TestSVGPixels(t *testing.T) {
	white, green, blue, red := color.RGBA{255, 255, 255, 255}, color.RGBA{0, 128, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{255, 0, 0, 255}
	type px struct {
		x, y int
		c    color.RGBA
	}
	for _, c := range []struct {
		name, src string
		want      []px
	}{
		{"HTML in a foreignObject",
			`<svg width=100 height=100><foreignObject x=10 y=10 width=50 height=50 transform="translate(20 0)"><div style="height:20px;background:green"></div></foreignObject></svg>`,
			[]px{{31, 11, green}, {79, 29, green}, {29, 11, white}, {31, 31, white}}},
		{"clip-path shape with unitless numbers is invalid in CSS",
			`<div style="width:50px;height:50px;background:green;clip-path:inset(10)"></div>`,
			[]px{{1, 1, green}}},
		{"scaled box",
			`<div style="width:20px;height:20px;background:green;transform:scale(2);transform-origin:0 0"></div>`,
			[]px{{38, 38, green}, {42, 42, white}}},
		{"turned box",
			`<div style="position:absolute;left:50px;top:0;width:40px;height:10px;background:green;transform:rotate(90deg);transform-origin:0 0"></div>`,
			[]px{{45, 35, green}, {55, 5, white}}},
		{"box turned over in 3D",
			`<div style="width:40px;height:20px;background:linear-gradient(90deg,green 50%,blue 50%);transform:rotateY(180deg)"></div>`,
			[]px{{5, 10, blue}, {35, 10, green}}},
		{"element blends with the page",
			`<div style="background:#00f"><svg width=20 height=20><rect width=20 height=20 fill="#ff0" style="mix-blend-mode:multiply"/></svg>`,
			[]px{{10, 10, color.RGBA{0, 0, 0, 255}}}},
		{"animation at rest",
			`<svg width=20 height=20><rect width=20 height=20 fill=red><set attributeName=fill to=green begin=0s /></rect></svg>`,
			[]px{{10, 10, green}}},
		{"stops of another gradient",
			`<svg width=20 height=20><linearGradient id=a><stop stop-color=green /></linearGradient><linearGradient id=b href=#a /><rect width=20 height=20 fill=url(#b) /></svg>`,
			[]px{{10, 10, green}}},
		{"var() in an attribute",
			`<svg width=20 height=20 style="--c:green"><rect width=20 height=20 fill="var(--c)"/></svg>`,
			[]px{{10, 10, green}}},
		{"calc() in an attribute",
			`<svg width=40 height=20><rect style="width:calc(50% + 10px)" height=20 fill=green /></svg>`,
			[]px{{28, 10, green}, {32, 10, white}}},
		{"percent-encoded id",
			`<svg width=20 height=20><linearGradient id="é"><stop stop-color=green /></linearGradient><rect width=20 height=20 fill="url(#%C3%A9)"/></svg>`,
			[]px{{10, 10, green}}},
		{"use is a tree of its own",
			`<style>g > rect { fill: red } rect { fill: green }</style><svg width=20 height=20><defs><g><rect id=r width=20 height=20 /></g></defs><use href=#r /></svg>`,
			[]px{{10, 10, green}}},
		{"use within itself ends",
			`<svg width=20 height=20><g id=a><rect width=20 height=20 fill=green /><use href=#a /></g></svg>`,
			[]px{{10, 10, green}}},
		{"visible in a hidden group",
			`<svg width=20 height=20><g visibility=hidden><rect width=20 height=20 fill=red /><rect width=10 height=20 fill=green visibility=visible /></g></svg>`,
			[]px{{5, 10, green}, {15, 10, white}}},
		{"stroke-opacity of a group is not that of its shape twice",
			`<svg width=20 height=20><g fill-opacity=0><rect width=20 height=20 fill=green fill-opacity=1 /></g></svg>`,
			[]px{{10, 10, green}}},
		{"viewBox with an error gives no ratio",
			`<svg viewBox="0 0 -1 1" style="display:block;width:50px;background:green"></svg>`,
			[]px{{10, 100, green}}},
		{"small coordinates shown large",
			`<svg width=100 height=100 viewBox="0 0 .01 .01"><rect x=.0025 width=.005 height=.01 fill=green /></svg>`,
			[]px{{26, 50, green}, {73, 50, green}, {23, 50, white}, {76, 50, white}}},
		{"dashes of a circle go clockwise",
			`<svg width=100 height=100><circle cx=50 cy=50 r=40 fill=none stroke=green stroke-width=10 stroke-dasharray="62.8 1000"/></svg>`,
			[]px{{78, 78, green}, {78, 22, white}}},
		{"style sheet of an SVG image",
			`<img src="IMG:<svg xmlns='http://www.w3.org/2000/svg' width='20' height='20'><style>rect { fill: red } svg > rect:first-of-type { fill: green }</style><rect width='20' height='20'/></svg>">`,
			[]px{{10, 10, green}}},
		{"non-scaling stroke in an image",
			`<img width=100 height=100 src="IMG:<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 10 10'><path d='M0 5H10' stroke='red' stroke-width='4' vector-effect='non-scaling-stroke'/></svg>">`,
			[]px{{50, 50, red}, {50, 45, white}, {50, 55, white}}},
	} {
		src := c.src
		if i := strings.Index(src, "IMG:"); i >= 0 {
			j := strings.LastIndex(src, `"`)
			src = src[:i] + "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(src[i+4:j])) + src[j:]
		}
		doc, err := engine.Parse(strings.NewReader("<!doctype html><body style='margin:0'>"+src), "http://test/")
		if err != nil {
			t.Fatal(err)
		}
		fonts := &Fonts{}
		page := doc.Render(fonts, 200, 200, 1)
		for _, u := range doc.ImageRequests() {
			if _, b, ok := strings.Cut(u, ";base64,"); ok {
				data, _ := base64.StdEncoding.DecodeString(b)
				m, err := fetch.DecodeImage(data)
				if err != nil {
					t.Fatalf("%s: %v", c.name, err)
				}
				doc.SetImageData(u, m, data)
			}
			page = doc.Render(fonts, 200, 200, 1)
		}
		img := Paint(page, 200, 200, 0)
		for _, p := range c.want {
			if got := img.RGBAAt(p.x, p.y); got != p.c {
				t.Errorf("%s: %d,%d is %v, want %v", c.name, p.x, p.y, got, p.c)
			}
		}
	}
}

// textLength stretches glyphs, or the room between them.
func TestSVGTextLength(t *testing.T) {
	for _, c := range []struct {
		adjust string
		gaps   bool
	}{{"spacingAndGlyphs", false}, {"spacing", true}} {
		doc, err := engine.Parse(strings.NewReader(`<!doctype html><body style="margin:0"><svg width=200 height=40><text y=30 font-size=30 textLength=180 lengthAdjust=`+c.adjust+`>HHH</text></svg>`), "http://test/")
		if err != nil {
			t.Fatal(err)
		}
		img := Paint(doc.Render(&Fonts{}, 200, 200, 1), 200, 200, 0)
		last, empty, most := 0, 0, 0
		for x := range 200 {
			ink := false
			for y := range 40 {
				ink = ink || img.RGBAAt(x, y).R < 128
			}
			if ink {
				last, most, empty = x, max(most, empty), 0
			} else {
				empty++
			}
		}
		if last < 165 || last > 180 {
			t.Errorf("%s: the text ends at %d, want close to 180", c.adjust, last)
		}
		if (most > 30) != c.gaps {
			t.Errorf("%s: the widest gap is %d", c.adjust, most)
		}
	}
}
