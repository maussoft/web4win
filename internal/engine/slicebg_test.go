package engine

import "testing"

// With box-decoration-break: slice, the background image of an inline box
// that wraps is placed in the whole box laid out on one line, so one at
// the bottom right shows on the last line only, as on simonwillison.net.
func TestSliceBackgroundImage(t *testing.T) {
	p := render(t, `<div style="width:50px;font:10px/20px monospace"><span id=s style="background:linear-gradient(#000,#000) no-repeat right bottom/10px 10px">aaaa bbbb cccc dddd</span></div>`)
	s := byID(t, p, "s")
	if len(s.spanRects) < 2 {
		t.Fatalf("%d fragments", len(s.spanRects))
	}
	last := s.spanRects[len(s.spanRects)-1]
	n := 0
	for _, op := range p.Ops {
		if op.Kind != OpImage {
			continue
		}
		for _, f := range s.spanRects[:len(s.spanRects)-1] {
			if i := f.Intersect(op.R); i.W > 0 && i.H > 0 {
				t.Errorf("image at %v on fragment %v", op.R, f)
			}
		}
		if op.R.Right() == last.Right() && op.R.Bottom() == last.Bottom() {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d images at the bottom right of %v, want 1", n, last)
	}
}
