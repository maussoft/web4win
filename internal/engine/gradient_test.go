package engine

import (
	"image"
	"image/color"
	"testing"
)

func TestConicGradient(t *testing.T) {
	s := &Style{}
	at := func(m image.Image, x, y int) color.NRGBA {
		return m.(*image.NRGBA).NRGBAAt(x, y)
	}
	red, green, blue, black := color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 128, 0, 255},
		color.NRGBA{0, 0, 255, 255}, color.NRGBA{0, 0, 0, 255}
	for _, tc := range []struct {
		args string
		w, h int
		want [4]color.NRGBA // top left, top right, bottom right, bottom left
	}{
		{"red 0 25%, green 25% 50%, blue 50% 75%, black 75% 100%", 200, 200,
			[4]color.NRGBA{black, red, green, blue}},
		{"from 90deg, red 0 25%, green 25% 50%, blue 50% 75%, black 75%", 200, 200,
			[4]color.NRGBA{blue, black, red, green}},
		{"from -0.25turn at 50% 50% in oklab, red 0 90deg, green 0 calc(90deg + 25%), blue 0 270deg, black 0", 200, 200,
			[4]color.NRGBA{red, green, blue, black}},
		{"at 25% 25%, red 0 25%, green 25% 50%, blue 50% 75%, black 75% 100%", 200, 200,
			[4]color.NRGBA{black, red, green, blue}},
	} {
		g := s.parseGradient("conic-gradient", tc.args)
		if g == nil || g.Conic == nil {
			t.Errorf("conic-gradient(%s) does not parse", tc.args)
			continue
		}
		m := conicImage(g, float64(tc.w), float64(tc.h))
		got := [4]color.NRGBA{at(m, 10, 10), at(m, tc.w-10, 10), at(m, tc.w-10, tc.h-10), at(m, 10, tc.h-10)}
		if got != tc.want {
			t.Errorf("conic-gradient(%s): corners %v, want %v", tc.args, got, tc.want)
		}
	}
	for _, bad := range []string{"from 10px, red, blue", "at 10deg, red, blue", "red, 50%", "red, 10%, 20%, blue"} {
		if s.parseGradient("conic-gradient", bad) != nil {
			t.Errorf("conic-gradient(%s) parses", bad)
		}
	}
}

func TestGradientHint(t *testing.T) {
	g := (&Style{}).parseGradient("linear-gradient", "black, 25%, white")
	if g == nil {
		t.Fatal("linear-gradient(black, 25%, white) does not parse")
	}
	colorAt := stopColors(g, 100, 0)
	// Half way between the colours at the hint, and sqrt(1/2) of the way
	// half way along.
	if c := colorAt(25); c.R < 127 || c.R > 128 {
		t.Errorf("at the hint: %v, want grey", c)
	}
	if c := colorAt(50); c.R < 179 || c.R > 181 {
		t.Errorf("at 50%%: %v, want 180", c)
	}
}
