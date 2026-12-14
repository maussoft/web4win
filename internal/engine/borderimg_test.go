package engine

import "testing"

func TestBorderImageShorthand(t *testing.T) {
	for v, ok := range map[string]bool{
		"url(a.png)":                        true,
		"url(a.png) 30":                     true,
		"url(a.png) 30 fill round":          true,
		"round url(a.png) fill 10 20%":      true,
		"url(a.png) 30 / 10px":              true,
		"url(a.png) 30 / 1 2 auto 10%":      true,
		"url(a.png) 30 / / 5px":             true,
		"url(a.png) 30 / 10px / 1 2px":      true,
		"linear-gradient(red, blue) 1 fill": true,
		"none":                              true,
		"repeat space":                      true,
		"url(a.png) / 10px":                 false,
		"url(a.png) 30 /":                   false,
		"url(a.png) 30 / 10px / 10%":        false,
		"url(a.png) -1":                     false,
		"url(a.png) 30 fill fill":           false,
		"url(a.png) url(b.png)":             false,
		"url(a.png) round round round":      false,
		"url(a.png) 10px":                   false,
	} {
		s := rootStyle(800, 600, 1).inherit()
		s.BorderImg = &BorderImage{Repeat: [2]string{"x", "x"}}
		s.set("border-image", v, s, "http://h/")
		if got := s.BorderImg.Repeat != [2]string{"x", "x"}; got != ok {
			t.Errorf("%s: valid %v, want %v", v, got, ok)
		}
	}
	s := rootStyle(800, 600, 1).inherit()
	s.set("border-image", "url(a.png) 10% 20 fill / 2 auto / 3px space round", s, "http://h/")
	bi := s.BorderImg
	if bi.Source.URL != "http://h/a.png" || !bi.Fill || bi.Slice[0].L.Pct != 10 || !bi.Slice[1].Num || bi.Slice[1].N != 20 ||
		!bi.Width[0].Num || bi.Width[0].N != 2 || !bi.Width[1].Auto || bi.Outset[2].L.Px != 3 || bi.Repeat != [2]string{"space", "round"} {
		t.Errorf("got %+v", bi)
	}
}

func TestBorderImageTiles(t *testing.T) {
	for _, c := range []struct {
		rep         string
		n, t        float64
		first, size float64
		step        float64
		count       int
	}{
		{"stretch", 100, 30, 0, 100, 100, 1},
		{"round", 100, 30, 0, 100.0 / 3, 100.0 / 3, 3},
		{"round", 10, 30, 0, 10, 10, 1},
		{"repeat", 100, 30, -25, 30, 30, 5},
		{"space", 100, 30, 2.5, 30, 32.5, 3},
		{"space", 20, 30, 0, 30, 30, 0},
	} {
		first, size, step, count := biTiles(c.rep, 0, c.n, c.t)
		if count != c.count || count > 0 && (abs(first-c.first) > 1e-9 || abs(size-c.size) > 1e-9 || abs(step-c.step) > 1e-9) {
			t.Errorf("%s %v/%v: got %v %v %v %d", c.rep, c.n, c.t, first, size, step, count)
		}
	}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
