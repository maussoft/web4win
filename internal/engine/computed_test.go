package engine

import (
	"testing"

	"golang.org/x/net/html"
)

func TestComputedStyle(t *testing.T) {
	d := ParseString(`<!DOCTYPE html><style>
p { white-space: pre-wrap; color: red; margin: 1em 2px }
p:last-child { z-index: 3; position: relative }
.none { display: none }
#a::before { content: "x" }
</style><body><div id=a><p id=p1>a</p><p id=p2>b</p></div><div class=none><span id=s style="font-weight: bold; float: left">c</span></div>`, "http://x/")
	byID := func(id string) *html.Node {
		var found *html.Node
		walkElements(d.Root, func(n *html.Node) {
			if attrVal(n, "id") == id {
				found = n
			}
		})
		return found
	}
	check := func(id, pseudo, prop, want string) {
		t.Helper()
		cs := d.ComputedStyle(byID(id), pseudo)
		if cs == nil {
			t.Fatalf("no computed style for %s", id)
		}
		if got := cs.Value(prop); got != want {
			t.Errorf("%s%s %s: got %q, want %q", id, pseudo, prop, got, want)
		}
	}
	check("p1", "", "white-space", "pre-wrap")
	check("p1", "", "color", "rgb(255, 0, 0)")
	check("p1", "", "margin-top", "16px")
	check("p1", "", "margin", "16px 2px")
	check("p1", "", "z-index", "auto")
	check("p2", "", "z-index", "3")
	check("p2", "", "position", "relative")
	check("p1", "", "display", "block")
	check("a", "", "background-color", "rgba(0, 0, 0, 0)")
	check("a", "::before", "content", `"x"`)
	check("a", "after", "content", "none")
	check("s", "", "font-weight", "700")
	check("s", "", "display", "block") // floated
	// The last child changes when one is removed.
	p2 := byID("p2")
	p2.Parent.RemoveChild(p2)
	d.Changed(false)
	check("p1", "", "z-index", "3")
	if ComputedNames()[0] == "" || d.ComputedStyle(p2, "") != nil {
		t.Error("names or detached element wrong")
	}
}
