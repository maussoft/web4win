package engine

import (
	"image"
	"strings"
	"testing"
)

func TestBlockifyFlexItem(t *testing.T) {
	d := ParseString(`<style>.b{display:flex}.a{display:inline-flex}</style><div class=b><a class=a href=x>Try</a></div>`, "http://x/")
	p := d.Render(fakeFonts{}, 400, 600, 1)
	var sb strings.Builder
	p.Dump(&sb)
	if !strings.Contains(sb.String(), "a.a [flex") {
		t.Fatal(sb.String())
	}
}

func TestBlockifyThroughContents(t *testing.T) {
	d := ParseString(`<style>.b{display:flex}.c{display:contents}.a{display:inline-flex}</style><div class=b><div class=c><a class=a href=x>Try</a></div></div>`, "http://x/")
	p := d.Render(fakeFonts{}, 400, 600, 1)
	var sb strings.Builder
	p.Dump(&sb)
	if !strings.Contains(sb.String(), "a.a [flex") {
		t.Fatal(sb.String())
	}
}

// Measuring the content size of an image in a flex row inside a grid
// left it at its natural size for the layout that came after.
func TestFlexImageInGridKeepsWidth(t *testing.T) {
	d := ParseString(`<div style="display:grid;align-items:center"><div style="display:flex"><img src="i.png" style="width:16px"></div></div>`, "http://x/")
	d.SetImage("http://x/i.png", image.NewRGBA(image.Rect(0, 0, 64, 64)))
	p := d.Render(fakeFonts{}, 400, 600, 1)
	var sb strings.Builder
	p.Dump(&sb)
	if !strings.Contains(sb.String(), "img [block static] 8,8 16x16") {
		t.Fatal(sb.String())
	}
}

// flex: 1 has a basis of 0%, which in a column of indefinite height is
// the content size: the item does not collapse when its minimum is 0.
func TestFlexOneInAutoColumn(t *testing.T) {
	d := ParseString(`<div style="display:flex;flex-direction:column"><div style="flex:1;overflow:hidden">x<br>y</div></div>`, "http://x/")
	p := d.Render(fakeFonts{}, 400, 600, 1)
	var sb strings.Builder
	p.Dump(&sb)
	if !strings.Contains(sb.String(), "div [block static] 8,8 384x38") {
		t.Fatal(sb.String())
	}
}
