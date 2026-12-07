package engine

import (
	"testing"

	"github.com/maussoft/web4win/internal/css"
)

// Parts of Acid2 on their own. The whole test is in package raster.

func TestNegativeClearance(t *testing.T) {
	// The cleared box would be at 13 with its margin collapsed with the
	// others; the float ends at 63, so its border edge goes there, even
	// though that is less than its own margin below the previous block.
	p := render(t, `<body style="margin:0">
		<div id=a style="height:10px;margin-bottom:48px"></div>
		<div style="float:left;width:10px;height:5px"></div>
		<div style="margin:75px 0"><div style="margin-bottom:-72px"></div></div>
		<div id=c style="clear:both;margin-top:60px;height:10px"></div>`)
	wantRect(t, p, "c", 0, 63, 400, 10)
}

func TestFloatInNegativeMargin(t *testing.T) {
	// A float may go above 0 in the box it is laid out in.
	p := render(t, `<body style="margin:0"><div style="padding-top:50px">
		<span id=s style="float:left;margin-top:-12px;height:12px"><em id=e style="float:left;width:20px;height:5px"></em></span></div>`)
	wantRect(t, p, "s", 0, 38, 20, 12)
	wantRect(t, p, "e", 0, 38, 20, 5)
}

func TestFloatInEmptyBlock(t *testing.T) {
	// The margin collapses through the empty div; the float is below it.
	p := render(t, `<body style="margin:0"><div style="margin-top:50px"><span id=f style="float:left;width:10px;height:10px"></span></div>`)
	wantRect(t, p, "f", 0, 50, 10, 10)
}

func TestAbsoluteMinHeightWins(t *testing.T) {
	p := render(t, `<div id=a style="position:absolute;top:0;height:8px;min-height:12px;max-height:2mm"></div>`)
	if r := border(t, p, "a"); r.H != 12 {
		t.Errorf("height %v, want 12", r.H)
	}
}

func TestInvalidBackground(t *testing.T) {
	p := render(t, `<style>#a { background: yellow } #a { background: red pink } #b { background: red url(x.png) no-repeat fixed 1px 0 }</style><div id=a></div><div id=b></div>`)
	if c := byID(t, p, "a").st.BgColor; c != (css.Color{R: 255, G: 255, A: 255}) {
		t.Errorf("a: %v, want yellow", c)
	}
	b := byID(t, p, "b").st
	if l := b.Bg.layers()[0]; b.BgColor != (css.Color{R: 255, A: 255}) || l.attach != "fixed" || l.repeat != [2]string{"no-repeat", "no-repeat"} {
		t.Errorf("b: %v attachment %v repeat %q", b.BgColor, l.attach, l.repeat)
	}
}

func TestFixedPaintsInOrder(t *testing.T) {
	// A fixed box is painted in its place in the stacking order, under a
	// later positioned box, and in viewport coordinates.
	p := render(t, `<body style="margin:0"><div style="position:fixed;top:0;width:10px;height:10px;background:red"></div>
		<div style="position:absolute;top:0;width:10px;height:10px;background:lime"></div>`)
	var fixed, abs = -1, -1
	for i, op := range p.Ops {
		if op.Kind == OpFill && op.Color.R == 255 {
			fixed = i
			if !op.Fixed {
				t.Error("fixed box not in viewport coordinates")
			}
		}
		if op.Kind == OpFill && op.Color.G == 255 && op.Color.R == 0 {
			abs = i
		}
	}
	if fixed < 0 || abs < 0 || fixed > abs {
		t.Errorf("fixed op %d, absolute op %d", fixed, abs)
	}
}
