package engine

import (
	"math"
	"testing"
)

func TestShapeOutsideLines(t *testing.T) {
	// A circle of radius 60 from the border box: a line 24px high at the
	// top is beside its part at y=24, 48px from the centre, and the next
	// beside the middle.
	p := render(t, reset+`<style>.c{width:200px;line-height:0} .s{float:left;shape-outside:border-box;border-radius:50%;width:40px;height:40px;padding:20px;border:20px solid green}
	.b{display:inline-block;width:60px}</style><div class=c><div class=s></div><div class=b id=a style="height:24px"></div><div class=b id=b style="height:36px"></div></div>`)
	wantRect(t, p, "a", 108, 0, 60, 24)
	wantRect(t, p, "b", 120, 24, 60, 36)
	// Floats beside each other keep their margin boxes; a line that does
	// not fit beside the shape goes below where the shape ends, not the
	// margin box.
	p = render(t, reset+`<style>.c{width:200px;line-height:0} .s{float:left;shape-outside:content-box;width:50px;height:20px;margin-bottom:30px}
	.b{display:inline-block;height:10px}</style><div class=c><div class=s id=f1></div><div class=s id=f2></div><div class=b id=a style="width:150px"></div></div>`)
	wantRect(t, p, "f2", 50, 0, 50, 20)
	wantRect(t, p, "a", 0, 20, 150, 10)
}

func TestShapeExtents(t *testing.T) {
	// A square from 0 to 10 grown by 5: beside its top edge, a band
	// ending 3px above it reaches 4px out from its corners.
	sq := [][2]Point{{{0, 0}, {10, 0}}, {{10, 0}, {10, 10}}, {{10, 10}, {0, 10}}, {{0, 10}, {0, 0}}}
	lo, hi := segsExtent(sq, 5, -10, -3)
	if math.Abs(lo+4) > 1e-9 || math.Abs(hi-14) > 1e-9 {
		t.Errorf("square grown by 5 above it: %v..%v, want -4..14", lo, hi)
	}
	if lo, hi := segsExtent(sq, 5, -10, -5); lo <= hi {
		t.Errorf("square grown by 5, 5px above it: %v..%v, want nothing", lo, hi)
	}
	// A diagonal edge that ends 1px above the band reaches farthest
	// from its end.
	diag := [][2]Point{{{0, 0}, {10, 10}}}
	_, hi = segsExtent(diag, 2, 11, 20)
	if want := 10 + math.Sqrt(3); math.Abs(hi-want) > 1e-9 {
		t.Errorf("diagonal above the band: hi %v, want %v", hi, want)
	}
	// Below the band it runs away to the right: the farthest point is
	// not from an end.
	_, hi = segsExtent(diag, 2, -10, -1)
	if want := 2*math.Sqrt2 - 1; math.Abs(hi-want) > 1e-9 {
		t.Errorf("diagonal below the band: hi %v, want %v", hi, want)
	}
	// A circle as a rounded rectangle.
	lo, hi = roundRectExtent(Rect{0, 0, 100, 100}, Radii{{50, 50}, {50, 50}, {50, 50}, {50, 50}}, 0, 20)
	if want := 50 - math.Sqrt(50*50-30*30); math.Abs(lo-want) > 1e-9 || math.Abs(hi-(100-want)) > 1e-9 {
		t.Errorf("circle top band: %v..%v, want %v..%v", lo, hi, want, 100-want)
	}
}
