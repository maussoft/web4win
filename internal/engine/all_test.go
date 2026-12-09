package engine

import "testing"

func TestAllInherit(t *testing.T) {
	// all: inherit takes display: inline from the span: the divs are on
	// one line.
	d := ParseString(reset+`<style>span > div { all: inherit } i { display: inline-block; width: 10px; height: 10px }</style><div><span><div><i id=t></i></div><div><i id=u></i></div></span></div>`, "http://example.com/page.html")
	p := d.Render(fakeFonts{}, 400, 300, 1)
	if a, b := border(t, p, "t"), border(t, p, "u"); a.Y != b.Y || a.X >= b.X {
		t.Errorf("all: inherit: boxes at %v and %v, want them side by side", a, b)
	}
}
