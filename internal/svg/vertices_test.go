package svg

import (
	"math"
	"testing"
)

func TestVertices(t *testing.T) {
	for _, c := range []struct {
		d    string
		want []Vertex
	}{
		{"M0 0L10 0L10 10", []Vertex{{0, 0, 0}, {10, 0, 45}, {10, 10, 90}}},
		{"M0 0h10v10z", []Vertex{{0, 0, -67.5}, {10, 0, 45}, {10, 10, 157.5}, {0, 0, -67.5}}},
		{"M0 0C10 0 10 0 10 10", []Vertex{{0, 0, 0}, {10, 10, 90}}},
		{"M0 0A5 5 0 0 1 10 0", []Vertex{{0, 0, -90}, {10, 0, 90}}},
	} {
		got := Vertices(c.d)
		ok := len(got) == len(c.want)
		for i := 0; ok && i < len(got); i++ {
			g, w := got[i], c.want[i]
			da := math.Mod(g.Angle-w.Angle+720, 360)
			ok = math.Abs(g.X-w.X) < 1e-9 && math.Abs(g.Y-w.Y) < 1e-9 && (da < 1e-6 || da > 360-1e-6)
		}
		if !ok {
			t.Errorf("Vertices(%q) = %v, want %v", c.d, got, c.want)
		}
	}
}
