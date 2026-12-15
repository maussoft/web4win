package raster

import (
	"image/color"
	"strings"
	"testing"

	"github.com/maussoft/web4win/internal/engine"
)

// Boxes in 3D, by the colour of some of their pixels.
func TestTransformPixels(t *testing.T) {
	white, green, blue, red := color.RGBA{255, 255, 255, 255}, color.RGBA{0, 128, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{255, 0, 0, 255}
	type px struct {
		x, y int
		c    color.RGBA
	}
	const sheet = `<style>body{margin:0} div{width:100px;height:100px} .a{position:absolute;left:0;top:0}
		.green{background:green} .blue{background:blue} .red{background:red} .keep{transform-style:preserve-3d}</style>`
	for _, c := range []struct {
		name, src string
		want      []px
	}{
		{"half as large twice as far",
			`<div style="perspective:100px"><div class=green style="transform:translateZ(-100px)"></div></div>`,
			[]px{{20, 50, white}, {30, 50, green}, {70, 50, green}, {80, 50, white}}},
		{"perspective-origin",
			`<div style="perspective:100px;perspective-origin:0 0"><div class=green style="transform:translateZ(-100px)"></div></div>`,
			[]px{{2, 2, green}, {48, 48, green}, {52, 52, white}}},
		{"the near side of a turned box is taller",
			`<div style="perspective:200px;margin-top:50px"><div class=green style="transform:rotateY(60deg)"></div></div>`,
			[]px{{32, 45, green}, {68, 54, white}, {66, 100, green}}},
		{"perspective of a page that is scrolled far",
			`<div style="perspective:100px"><div class=green style="transform:translateZ(-100px)"></div></div><div style="height:9000px"></div>
			<div style="perspective:200px"><div class=green style="transform:rotateY(30deg)"></div></div>`,
			[]px{{30, 50, green}}},
		{"what is behind the viewer does not show",
			`<div style="perspective:100px"><div class=red style="transform:translateZ(150px)"></div></div>`,
			[]px{{50, 50, white}, {10, 10, white}}},
		{"the back is hidden",
			`<div class=red style="backface-visibility:hidden;transform:rotateY(180deg)"></div>`,
			[]px{{50, 50, white}}},
		{"two turns show the front",
			`<div class=keep style="transform:rotateY(180deg)"><div class=green style="backface-visibility:hidden;transform:rotateY(180deg)"></div></div>`,
			[]px{{50, 50, green}}},
		{"a flat parent does not turn its children over",
			`<div style="transform:rotateY(180deg)"><div class=green style="backface-visibility:hidden"></div></div>`,
			[]px{{50, 50, green}}},
		{"the nearest is in front",
			`<div class=keep><div class="a green" style="transform:translateZ(10px)"></div><div class="a red" style="transform:translateZ(5px)"></div></div>`,
			[]px{{50, 50, green}}},
		{"opacity makes the space flat",
			`<div class=keep style="opacity:0.999"><div class="a red" style="transform:translateZ(10px)"></div><div class="a green" style="transform:translateZ(5px)"></div></div>`,
			[]px{{50, 50, green}}},
		{"planes that cross are cut",
			`<div class=keep><div class="a green" style="transform:rotateY(45deg)"></div><div class="a blue" style="transform:rotateY(-45deg)"></div></div>`,
			[]px{{30, 50, green}, {70, 50, blue}}},
		{"a matrix without an inverse shows nothing",
			`<div class=red style="transform:scale3d(1,1,0)"></div>`,
			[]px{{50, 50, white}}},
		{"an invalid transform leaves the one before it",
			`<div class=green style="transform:translateX(50px);transform:matrix(1,0,0,1,10px,0)"></div>`,
			[]px{{40, 50, white}, {140, 50, green}}},
		{"percentages of scale()",
			`<div class=green style="transform:scale(50%,100%);transform-origin:0 0"></div>`,
			[]px{{48, 98, green}, {52, 50, white}}},
		{"inherited lengths are those of the parent",
			`<div style="font-size:10px;transform:translateX(2em)"><div class=green style="font-size:50px;transform:inherit"></div></div>`,
			[]px{{38, 50, white}, {42, 50, green}, {138, 50, green}, {142, 50, white}}},
		{"the content box turns about its own center",
			`<div class=green style="width:20px;height:20px;border-left:40px solid blue;transform:rotate(180deg);transform-box:content-box"></div>`,
			[]px{{45, 10, green}, {70, 10, blue}, {30, 10, white}}},
		{"translate property after the box of an <svg> shape",
			`<svg width=100 height=100><rect width=20 height=20 fill=green transform="scale(2)" style="translate:50%"/></svg>`,
			[]px{{48, 10, white}, {52, 38, green}, {88, 38, green}}},
		{"transform attribute with units is none",
			`<svg width=100 height=100><rect width=20 height=20 fill=green transform="translate(50px 0)"/></svg>`,
			[]px{{10, 10, green}, {60, 10, white}}},
		{"the canvas stays where it is",
			`<style>html{background:linear-gradient(green 50%,blue 50%);height:100px;transform:translateY(50px)}</style><div class=red style="height:10px"></div>`,
			[]px{{50, 10, green}, {50, 55, red}, {50, 70, blue}}},
	} {
		doc, err := engine.Parse(strings.NewReader("<!DOCTYPE html>"+sheet+c.src), "about:blank")
		if err != nil {
			t.Fatal(err)
		}
		img := Paint(doc.Render(&Fonts{}, 200, 200, 1), 200, 200, 0)
		for _, p := range c.want {
			if got := img.RGBAAt(p.x, p.y); got != p.c {
				t.Errorf("%s: %d,%d is %v, want %v", c.name, p.x, p.y, got, p.c)
			}
		}
		if strings.Contains(c.name, "scrolled far") {
			page := doc.Render(&Fonts{}, 200, 200, 1)
			if got := Paint(page, 200, 200, 9100).RGBAAt(50, 50); got != green {
				t.Errorf("%s: %v, want %v", c.name, got, green)
			}
		}
	}
}

// A link in a turned box is where it is seen.
func TestTransformLink(t *testing.T) {
	doc, err := engine.Parse(strings.NewReader(`<!DOCTYPE html><body style="margin:0"><div style="width:100px;perspective:100px">
		<a href="#x" style="display:block;height:100px;transform:translateZ(-100px)">x</a></div>`), "about:blank")
	if err != nil {
		t.Fatal(err)
	}
	page := doc.Render(&Fonts{}, 200, 200, 1)
	if len(page.Links) == 0 {
		t.Fatal("no links")
	}
	r := page.Links[0].R
	if r.X < 24 || r.Y < 24 || r.Right() > 76 || r.Bottom() > 76 {
		t.Errorf("the link is at %v", r)
	}
}
