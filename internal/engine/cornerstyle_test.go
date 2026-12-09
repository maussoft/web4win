package engine

import (
	"math"
	"testing"
)

func TestCornerProperties(t *testing.T) {
	px := func(s *Style) [4][2]float64 {
		var out [4][2]float64
		for i, c := range s.Radius {
			out[i] = [2]float64{c[0].Px, c[1].Px}
		}
		return out
	}
	for _, c := range []struct {
		decls [][2]string
		rad   [4][2]float64
		shape CornerShapes
	}{
		{[][2]string{{"border-top-radius", "10px"}}, [4][2]float64{{10, 10}, {10, 10}}, roundCorners},
		{[][2]string{{"border-top-radius", "1px 2px / 3px 4px"}}, [4][2]float64{{1, 3}, {2, 4}}, roundCorners},
		{[][2]string{{"border-left-radius", "1px 2px"}}, [4][2]float64{{1, 1}, {}, {}, {2, 2}}, roundCorners},
		{[][2]string{{"direction", "rtl"}, {"border-start-start-radius", "5px 6px"}}, [4][2]float64{{}, {5, 6}}, roundCorners},
		{[][2]string{{"border-block-end-radius", "1px 2px"}}, [4][2]float64{{}, {}, {2, 2}, {1, 1}}, roundCorners},
		{[][2]string{{"corner-shape", "bevel superellipse(-infinity)"}}, [4][2]float64{}, CornerShapes{0, math.Inf(-1), 0, math.Inf(-1)}},
		{[][2]string{{"corner-shape", "squircle"}, {"corner-top-right-shape", "scoop"}}, [4][2]float64{}, CornerShapes{2, -1, 2, 2}},
		{[][2]string{{"corner", "4px 3px round bevel scoop notch"}}, [4][2]float64{{4, 4}, {3, 3}, {4, 4}, {3, 3}}, CornerShapes{1, 0, -1, math.Inf(-1)}},
		{[][2]string{{"corner-bottom", "notch 7px"}}, [4][2]float64{{}, {}, {7, 7}, {7, 7}}, CornerShapes{1, 1, math.Inf(-1), math.Inf(-1)}},
		{[][2]string{{"corner-shape", "superellipse(x)"}}, [4][2]float64{}, roundCorners},
	} {
		s := rootStyle(800, 600, 1).inherit()
		for _, d := range c.decls {
			s.set(d[0], d[1], s, "")
		}
		shape := roundCorners
		if s.CornerShape != nil {
			shape = *s.CornerShape
		}
		if px(s) != c.rad || shape != c.shape {
			t.Errorf("%v: radii %v and shapes %v, want %v and %v", c.decls, px(s), shape, c.rad, c.shape)
		}
	}
}
