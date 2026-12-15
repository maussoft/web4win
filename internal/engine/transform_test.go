package engine

import (
	"math"
	"testing"
)

func TestParseSVGTransform(t *testing.T) {
	for _, c := range []struct {
		v    string
		x, y float64 // where 1, 1 goes
		ok   bool
	}{
		{"", 1, 1, true},
		{"translate(10)", 11, 1, true},
		{"translate(10-20)scale(2)", 12, -18, true},
		{"translate(10 , 5) , rotate(90)", 9, 6, true},
		{"rotate(90 1 1)", 1, 1, true},
		{"matrix(1 0 0 1 1e1 .5)", 11, 1.5, true},
		{"rotate(90 20)", 1, 1, false},
		{"translate(10px)", 1, 1, false},
		{"matrix(50% 0 0 1 0 0)", 1, 1, false},
		{"translate(1,,2)", 1, 1, false},
		{"scale(2) nonsense", 1, 1, false},
	} {
		m, ok := parseSVGTransform(c.v)
		x, y := m.apply(1, 1)
		if ok != c.ok || math.Abs(x-c.x) > 1e-9 || math.Abs(y-c.y) > 1e-9 {
			t.Errorf("%q: %v, %v, %v, want %v, %v, %v", c.v, x, y, ok, c.x, c.y, c.ok)
		}
	}
}

func TestTransformValues(t *testing.T) {
	st := &Style{scale: 1, FontSize: 10}
	for _, c := range []struct {
		prop int
		v    string
		ok   bool
	}{
		{0, "translate(10px, 5%) rotate(0.5turn)", true},
		{0, "translate(10px 5%)", false},
		{0, "translate(10)", false},
		{0, "translatez(5%)", false},
		{0, "rotate(45)", false},
		{0, "matrix(1, 0, 0, 1, 0, 0px)", false},
		{0, "perspective(none) translate3d(0, 0, 1em)", true},
		{1, "10px 5% 2em", true},
		{1, "10px 5% 2%", false},
		{2, "45deg", true},
		{2, "x 45deg", true},
		{2, "45deg 0 1 0", true},
		{2, "0 1 0 45deg", true},
		{2, "1 0 45deg", false},
		{3, "2 50% 1", true},
		{3, "2px", false},
	} {
		if got := validTransform(st, c.prop, c.v); got != c.ok {
			t.Errorf("%d %q: %v", c.prop, c.v, got)
		}
	}
	for v, ok := range map[string]bool{
		"left": true, "top left": true, "left top 3px": true, "center 10%": true, "10% center": true,
		"top 100%": false, "50% left": false, "left right": false, "0 0 10%": false,
	} {
		if _, got := originPoint(st, v, Rect{W: 10, H: 10}); got != ok {
			t.Errorf("origin %q: %v", v, got)
		}
	}
}

// Planes are sorted by their depth, and cut only when they have to be.
func TestSortPlanes(t *testing.T) {
	box := &Box{w: 100, h: 100, st: &Style{}}
	plane := func(m matrix4, x float64) plane3D {
		r := Rect{x, 0, 100, 100}
		return plane3D{m: m, box: box, ops: []Op{{Kind: OpFill, R: r}}}
	}
	about := func(m matrix4) matrix4 { return translation3D(50, 50, 0).then(m).then(translation3D(-50, -50, 0)) }
	for _, c := range []struct {
		name string
		ps   []plane3D
		want []float64 // the left of each, from the back to the front
	}{
		{"by depth", []plane3D{plane(translation3D(0, 0, 2), 1), plane(translation3D(0, 0, 1), 2), plane(translation3D(0, 0, 3), 3)}, []float64{2, 1, 3}},
		{"as they come in one plane", []plane3D{plane(identity4, 1), plane(identity4, 2)}, []float64{1, 2}},
		{"next to each other they are left", []plane3D{plane(translation3D(0, 0, 2), 1), plane(translation3D(0, 0, 1), 200)}, []float64{1, 200}},
		{"through each other", []plane3D{plane(about(rotation3D(0, 1, 0, 45)), 0), plane(about(rotation3D(0, 1, 0, -45)), 0)}, []float64{0, 0, 0}},
	} {
		got := sortPlanes(c.ps)
		if len(got) != len(c.want) {
			t.Errorf("%s: %d planes, want %d", c.name, len(got), len(c.want))
			continue
		}
		for i, pl := range got {
			for _, op := range pl.ops {
				if op.Kind == OpFill && op.R.X != c.want[i] {
					t.Errorf("%s: %v at %d, want %v", c.name, op.R.X, i, c.want[i])
				}
			}
		}
	}
}

func TestHomography(t *testing.T) {
	m := matrix4{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, 0, -0.01, 1}}.then(rotation3D(0, 1, 0, 30))
	h := m.flat()
	inv, ok := h.invert()
	if !ok {
		t.Fatal("no inverse")
	}
	x, y, _ := h.apply(30, 40)
	if x, y, _ = inv.apply(x, y); math.Abs(x-30) > 1e-6 || math.Abs(y-40) > 1e-6 {
		t.Errorf("there and back: %v, %v", x, y)
	}
	if m.backFacing() {
		t.Error("a turn of 30 degrees shows the back")
	}
	if !m.then(rotation3D(1, 0, 0, 180)).backFacing() {
		t.Error("half a turn does not show the back")
	}
}
