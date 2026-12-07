package engine

import (
	"math"
	"testing"
)

func TestCalcSize(t *testing.T) {
	cases := []struct {
		style string
		w, h  float64
	}{
		{"width: calc-size(auto, size - 100px); height: 10px", 300, 10},
		{"width: calc-size(auto, size / 2); height: calc-size(auto, size + 5px)", 200, 24.2},
		{"width: calc-size(any, 50px); height: calc-size(20px, size * 2)", 50, 40},
		{"width: calc-size(50%, size + 10px)", 210, 19.2},
		{"width: calc-size(min-content, size + 1px)", 9, 19.2},
		{"width: calc-size(max-content, size); height: calc-size(stretch, size - 280px)", 8, 20},
		{"width: calc-size(calc-size(min-content, size * 2), size + 1px)", 17, 19.2},
		{"width: calc-size(auto, size - 100px); box-sizing: border-box; padding: 10px", 280, 19.2},
		{"width: 100px; min-width: calc-size(auto, size + 20px)", 100, 19.2},
		{"width: 100px; min-width: calc-size(any, 120px)", 120, 19.2},
		// Not valid.
		{"width: 100px; width: calc-size(none, size)", 100, 19.2},
		{"width: 100px; width: calc-size(any, size)", 100, 19.2},
		{"width: 100px; width: calc(size)", 100, 19.2},
		{"width: 100px; width: calc-size(auto)", 100, 19.2},
		{"max-width: calc-size(auto, size - 100px)", 400, 19.2},
	}
	for _, c := range cases {
		p := render(t, `<body style="margin: 0"><div style="height: 300px"><div id=x style="`+c.style+`">x</div></div>`)
		x := byID(t, p, "x")
		if math.Abs(x.w-c.w) > 0.01 || math.Abs(x.h-c.h) > 0.01 {
			t.Errorf("%s: got %.2fx%.2f, want %.2fx%.2f", c.style, x.w, x.h, c.w, c.h)
		}
	}
}
