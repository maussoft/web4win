package engine

import "testing"

func TestOffsetProperties(t *testing.T) {
	s := rootStyle(800, 600, 1).inherit()
	s.set("offset", "left top ray(45deg sides contain) 20px reverse 30deg / 10px 20%", s, "")
	m := s.Motion
	if m == nil || m.ray == nil || m.ray.angle != 45 || m.ray.size != "sides" || !m.ray.contain {
		t.Fatalf("offset path: %+v", m)
	}
	if !s.OffsetPos.Set || s.OffsetPos.X.Pct != 0 || s.OffsetDistance.Px != 20 {
		t.Errorf("offset position and distance: %+v %+v", s.OffsetPos, s.OffsetDistance)
	}
	if r := s.OffsetRotate; r.Fixed || !r.Reverse || r.Angle != 30 {
		t.Errorf("offset rotate: %+v", r)
	}
	if a := s.OffsetAnchor; !a.Set || a.X.Px != 10 || a.Y.Pct != 20 {
		t.Errorf("offset anchor: %+v", a)
	}
	for v, ok := range map[string]bool{
		"ray(10deg)":                          true,
		"ray(10deg at 10px 20px) padding-box": true,
		"circle(10px) content-box":            true,
		"url(#p) border-box":                  true,
		"ray()":                               false,
		"ray(10deg 20deg)":                    false,
		"border-box padding-box":              false,
	} {
		s := rootStyle(800, 600, 1).inherit()
		s.set("offset-path", v, s, "")
		if got := s.Motion != nil; got != ok {
			t.Errorf("offset-path: %s: valid %v, want %v", v, got, ok)
		}
	}
	// A box with offset-path is transformed: it makes a stacking context.
	if !s.transforms() {
		t.Error("offset-path does not transform")
	}
}

func TestMotionPathAt(t *testing.T) {
	mp := motionPath{pts: []Point{{0, 0}, {10, 0}, {10, 10}}}
	if p, d := mp.at(15); p != (Point{10, 5}) || d != 90 {
		t.Errorf("at 15: %v %v", p, d)
	}
	e := ellipsePoints(0, 0, 100, 50)
	// A quarter of the way from the right, clockwise: the bottom, going left.
	p, d := e.at(e.length() / 4)
	if p.Y < 49.99 || d < 179.99 && d > -179.99 {
		t.Errorf("ellipse at a quarter: %v %v", p, d)
	}
}
