package engine

import (
	"math"
	"testing"

	"github.com/maussoft/web4win/internal/css"
)

func TestParseFilters(t *testing.T) {
	for v, want := range map[string][]Filter{
		"none":                    nil,
		"blur(2px)":               {{Name: "blur", V: 2}},
		"blur()":                  {{Name: "blur"}},
		"grayscale(50%) invert()": {{Name: "grayscale", V: 0.5}, {Name: "invert", V: 1}},
		"hue-rotate(0.5turn)":     {{Name: "hue-rotate", V: 180}},
		"hue-rotate(0)":           {{Name: "hue-rotate"}},
		"drop-shadow(red 1px 2px 3px)": {{Name: "drop-shadow", X: 1, Y: 2, V: 3,
			Color: css.Color{R: 255, A: 255}}},
		"drop-shadow(1px 2px)":  {{Name: "drop-shadow", X: 1, Y: 2, Cur: true}},
		"url(#f) brightness(2)": {{Name: "url"}, {Name: "brightness", V: 2}},
	} {
		s := rootStyle(800, 600, 1)
		s.set("filter", v, s, "")
		if !s.Filtered && v != "none" || len(s.Filters) != len(want) {
			t.Errorf("%s: got %+v, want %+v", v, s.Filters, want)
			continue
		}
		for i, w := range want {
			g := s.Filters[i]
			if math.Abs(g.V-w.V) > 1e-9 || g.Name != w.Name || g.X != w.X || g.Y != w.Y || g.Color != w.Color || g.Cur != w.Cur {
				t.Errorf("%s: got %+v, want %+v", v, g, w)
			}
		}
	}
	for _, v := range []string{"blur(-1px)", "blur(50%)", "opacity(-1)", "drop-shadow(1px)", "drop-shadow(1px red 2px)", "hue-rotate(10)"} {
		s := rootStyle(800, 600, 1)
		s.set("filter", v, s, "")
		if s.Filtered {
			t.Errorf("%s: accepted as %+v", v, s.Filters)
		}
	}
}

func TestApplyFilters(t *testing.T) {
	for _, c := range []struct {
		fs   []Filter
		want [4]float32
	}{
		{[]Filter{{Name: "invert", V: 1}}, [4]float32{0, 0.5, 0.5, 0.5}},
		{[]Filter{{Name: "opacity", V: 0.5}}, [4]float32{0.25, 0, 0, 0.25}},
		{[]Filter{{Name: "brightness", V: 0.5}}, [4]float32{0.25, 0, 0, 0.5}},
		{[]Filter{{Name: "contrast", V: 0}}, [4]float32{0.25, 0.25, 0.25, 0.5}},
		{[]Filter{{Name: "grayscale", V: 1}}, [4]float32{0.1063, 0.1063, 0.1063, 0.5}},
		{[]Filter{{Name: "hue-rotate", V: 360}}, [4]float32{0.5, 0, 0, 0.5}},
	} {
		// Half transparent red, premultiplied.
		got := []float32{0.5, 0, 0, 0.5}
		ApplyFilters(got, 1, 1, 0, 0, c.fs)
		for i := range got {
			if math.Abs(float64(got[i]-c.want[i])) > 1e-3 {
				t.Errorf("%+v: got %v, want %v", c.fs, got, c.want)
				break
			}
		}
	}
}
