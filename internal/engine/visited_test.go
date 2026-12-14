package engine

import (
	"testing"

	"github.com/maussoft/web4win/internal/css"
)

// TestVisitedChanges tells whether links take the colour of visited ones
// in the next layout after the history changed, also those in a frame.
func TestVisitedChanges(t *testing.T) {
	const style = `<style>a{color:#00f}a:visited{color:#f00}</style>`
	d := ParseString(style+`<a id=a href="/a">one</a> <a id=b href="b">two</a><iframe src="/frame"></iframe>`, "http://example.com/dir/")
	history := map[string]bool{"http://example.com/a": true}
	d.Visited = func(u string) bool { return history[u] }
	red, blue := css.Color{R: 255, A: 255}, css.Color{B: 255, A: 255}
	check := func(name string, want map[string]css.Color) {
		t.Helper()
		p := d.Render(fakeFonts{}, 400, 300, 1)
		for _, o := range p.Ops {
			if c, ok := want[o.Text]; ok && o.Kind == OpText {
				if o.Color != c {
					t.Errorf("%s: %s is %v, want %v", name, o.Text, o.Color, c)
				}
				delete(want, o.Text)
			}
		}
		for s := range want {
			t.Errorf("%s: %s is not drawn", name, s)
		}
	}
	check("first", map[string]css.Color{"one": red, "two": blue})
	d.SetFrame("http://example.com/frame", ParseString(style+`<a href="/dir/b">three</a>`, "http://example.com/frame"))
	check("with the frame", map[string]css.Color{"one": red, "two": blue, "three": blue})
	history["http://example.com/dir/b"] = true
	check("visited", map[string]css.Color{"one": red, "two": red, "three": red})
	delete(history, "http://example.com/a")
	check("removed", map[string]css.Color{"one": blue, "two": red, "three": red})
	styles := d.styles
	d.Render(fakeFonts{}, 400, 300, 1)
	for n, ns := range d.styles {
		if styles[n] != ns {
			t.Fatal("the styles are computed again without a change of the history")
		}
	}
}
