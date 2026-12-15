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

// Sizing a grid item to its content resolved a percentage padding in it
// against 0, and the layout of the flex item it is in, taken again from
// before, kept that padding (theguardian.com: the card images).
func TestPercentPaddingInFlexInGrid(t *testing.T) {
	d := ParseString(`<!DOCTYPE html><style>.p{padding-top:50%;position:relative}.p>*{position:absolute;top:0;left:0;width:100%;height:100%}</style>`+
		`<div style="display:grid"><div><div style="display:flex"><div style="width:400px"><div class=p id=p><span id=s></span></div></div></div></div></div>`, "http://x/")
	p := d.Render(fakeFonts{}, 1000, 400, 1)
	pb, s := byID(t, p, "p"), byID(t, p, "s")
	if pb.p[0] != 200 || s.y != 8 || s.h != 200 {
		t.Errorf("padding %v, child at %v height %v, want 200, 8 and 200", pb.p[0], s.y, s.h)
	}
}

// An empty item in a flex row does not keep the text beside it at its
// max-content width in the min-content width of the row
// (theguardian.com: two cards in a row, the second off the page).
func TestFlexMinContentEmptyItem(t *testing.T) {
	d := ParseString(`<!DOCTYPE html><div style="display:flex;width:300px"><div id=a style="display:flex"><div></div><div>aaa bbb ccc ddd eee fff ggg hhh iii jjj kkk lll mmm nnn ooo ppp qqq rrr</div></div></div>`, "http://x/")
	p := d.Render(fakeFonts{}, 1000, 400, 1)
	if a := byID(t, p, "a"); a.w != 300 {
		t.Errorf("width %v, want 300", a.w)
	}
}
