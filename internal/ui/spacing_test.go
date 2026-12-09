package ui

import (
	"math"
	"slices"
	"testing"

	"github.com/maussoft/web4win/internal/engine"
)

func TestSpacedAdvances(t *testing.T) {
	for _, c := range []struct {
		s       string
		ext     []int32
		frac    float64
		spacing float64
		want    []int32
	}{
		// -0.17px a letter: whole pixels come off where it adds up.
		{"Intelligent", []int32{6, 17, 24, 34, 39, 44, 49, 59, 69, 80, 87}, 0.2, -0.17, []int32{6, 11, 7, 10, 4, 5, 5, 10, 10, 11, 6}},
		// 0.5px a letter: a pixel every other letter, not every one.
		{"abcd", []int32{8, 16, 24, 32}, 0, 0.5, []int32{9, 8, 9, 8}},
		// The second unit of a surrogate pair gets the spacing, a joiner none.
		{"a\U0001F600\u200db", []int32{8, 8, 24, 24, 32}, 0, 2, []int32{10, 0, 18, 0, 10}},
		// A right-to-left run in logical order: the Arabic letters are
		// cursive and get none, the space between them 1.5px.
		{"\u0644\u0627 \u0628", []int32{5, 9, 13, 20}, 0, 1.5, []int32{5, 4, 6, 7}},
	} {
		got := spacedAdvances(c.s, c.ext, c.frac, c.spacing, engine.Spaced)
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: got %v, want %v", c.s, got, c.want)
		}
		// Each glyph is within half a pixel of where the layout put it.
		sum := int32(0)
		for _, d := range got {
			sum += d
		}
		n := 0
		for _, r := range c.s {
			if engine.Spaced(r) {
				n++
			}
		}
		if exact := c.frac + float64(c.ext[len(c.ext)-1]) + c.spacing*float64(n); math.Abs(float64(sum)-exact) > 0.5 {
			t.Errorf("%q: ends at %d, the layout at %.2f", c.s, sum, exact)
		}
	}
}
