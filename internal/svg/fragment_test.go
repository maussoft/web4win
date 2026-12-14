package svg

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

// A spatial media fragment is a viewBox, and the size of the image stays.
func TestWithFragmentXYWH(t *testing.T) {
	src := `<svg width="40" height="20"><rect width="20" height="20" fill="red"/></svg>`
	for _, c := range []struct{ frag, viewBox string }{
		{"xywh=20,0,20,20", "20 0 20 20"},
		{"xywh=percent:50,0,50,100", "20 0 20 20"},
		{"xywh=30,10,20,20", "30 10 10 10"}, // clamped
		{"xywh=0,0,0,10", ""},
		{"xywh=50,0,10,10", ""}, // outside
		{"xywh=a,0,10,10", ""},
	} {
		out := WithFragment(src, c.frag)
		if got := attr(rootTag(out), "viewBox"); got != c.viewBox {
			t.Errorf("%s: viewBox %q, want %q", c.frag, got, c.viewBox)
		}
		if w, h := Size(out); w != 40 || h != 20 {
			t.Errorf("%s: size %vx%v", c.frag, w, h)
		}
	}
}

func TestEmpty(t *testing.T) {
	for src, want := range map[string]bool{
		`<svg width="0" height="10">`:   true,
		`<svg width="10" height="0px">`: true,
		`<svg width="0%">`:              false,
		`<svg>`:                         false,
	} {
		if Empty(src) != want {
			t.Errorf("Empty(%s) != %v", src, want)
		}
	}
}

// Elements that blend with the page come as layers of their own, up to a
// number of them.
func TestRenderLayers(t *testing.T) {
	rect := `<rect width="10" height="10" fill="red" mix-blend-mode="multiply"/>`
	for n, want := range map[int]int{0: 1, 1: 2, 3 * maxBlended: maxBlended + 1} {
		src := `<svg width="10" height="10">` + strings.Repeat(rect, n) + `</svg>`
		ls, err := RenderLayers(src, 10, 10, image.Rect(0, 0, 10, 10), nil, false, 1, color.RGBA{A: 255})
		if err != nil {
			t.Fatal(err)
		}
		blended := 0
		for _, l := range ls {
			if l.Blend == "multiply" {
				blended++
			}
		}
		if blended > maxBlended || n == 0 && blended != 0 || n == 1 && blended != 1 || len(ls) > 2*want {
			t.Errorf("%d elements: %d layers, %d blended", n, len(ls), blended)
		}
	}
}

// A style sheet that oksvg cannot read does not break the image.
func TestRenderStyleSheet(t *testing.T) {
	src := `<svg width="10" height="10"><defs><style>@font-face { src: url("data:font/ttf;base64,AAAA") } @media { a { b: c } }</style></defs><rect width="10" height="10" fill="red"/></svg>`
	img, err := Render(src, 10, 10, color.RGBA{A: 255})
	if err != nil {
		t.Fatal(err)
	}
	if c := img.RGBAAt(5, 5); c.R != 255 {
		t.Errorf("%v", c)
	}
}
