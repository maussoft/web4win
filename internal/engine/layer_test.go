package engine

import "testing"

// layerWidth renders a div#t with the style sheet css, and the sheets
// that @import asks for from imports, and returns its width.
func layerWidth(t *testing.T, css string, imports map[string]string, attr string) float64 {
	t.Helper()
	d := ParseString(reset+`<style>`+css+`</style><div id=t `+attr+`></div>`, "http://example.com/page.html")
	for range 4 {
		for _, u := range d.SheetRequests() {
			s, ok := imports[u]
			d.SetSheet(u, s, ok)
		}
	}
	return border(t, d.Render(fakeFonts{}, 400, 300, 1), "t").W
}

func TestLayerOrder(t *testing.T) {
	for _, c := range []struct {
		name, css string
		want      float64
	}{
		{"later layer wins", `@layer a { #t { width: 10px } } @layer b { div { width: 20px } }`, 20},
		{"specificity within a layer", `@layer a { #t { width: 10px } div { width: 20px } }`, 10},
		{"statement sets the order", `@layer b, a; @layer a { div { width: 10px } } @layer b { #t { width: 20px } }`, 10},
		{"unlayered beats layered", `div { width: 10px } @layer a { #t { width: 20px } }`, 10},
		{"anonymous layers", `@layer { #t { width: 10px } } @layer { div { width: 20px } }`, 20},
		{"unlayered beats anonymous", `@layer { #t { width: 10px } } div { width: 30px }`, 30},
		{"nested layer before its parent", `@layer a { div { width: 10px } @layer b { #t { width: 20px } } }`, 10},
		{"dotted name", `@layer a.b { #t { width: 20px } } @layer a { div { width: 10px } }`, 10},
		{"dotted name in order", `@layer a.c, a.b; @layer a.b { div { width: 10px } } @layer a.c { #t { width: 20px } }`, 10},
		{"reopened layer keeps its place", `@layer a { div { width: 10px } } @layer b { div { width: 20px } } @layer a { #t { width: 30px } }`, 20},
		{"layer in media", `@media all { @layer a { div { width: 10px } } } @layer b { div { width: 20px } }`, 20},
		{"important reversed", `@layer a { div { width: 10px !important } } @layer b { div { width: 20px !important } }`, 10},
		{"important layered beats unlayered", `div { width: 10px !important } @layer a { div { width: 20px !important } }`, 20},
		{"layer in media that does not match", `@media (max-width: 100px) { @layer b { } } @layer a { #t { width: 10px } } @layer b { div { width: 20px } }`, 20},
		{"order from the media that match", `@media (max-width: 100px) { @layer b, a; } @media (min-width: 100px) { @layer a, b; } @layer a { #t { width: 10px } } @layer b { div { width: 20px } }`, 20},
		{"invalid name drops the block", `@layer a { div { width: 10px } } @layer b c { div { width: 20px } }`, 10},
		{"keyword is no name", `@layer a { div { width: 10px } } @layer initial { div { width: 20px } }`, 10},
		{"list on a block is invalid", `@layer a { div { width: 10px } } @layer b, c { div { width: 20px } }`, 10},
		{"revert-layer", `@layer a { div { width: 10px } } @layer b { #t { width: 20px; width: revert-layer } }`, 10},
		{"revert-layer twice", `@layer a { div { width: 10px } } @layer b { div { width: revert-layer } } div { width: revert-layer }`, 10},
		{"all: revert-layer", `@layer a { div { width: 10px } } @layer b { div { width: 20px } div { all: revert-layer } }`, 10},
		{"important revert-layer", `@layer a { div { width: 10px } } @layer b { div { width: 30px !important; width: revert-layer !important } } @layer c { div { width: 20px !important } }`, 10},
	} {
		if got := layerWidth(t, c.css, nil, ""); got != c.want {
			t.Errorf("%s: width %v, want %v", c.name, got, c.want)
		}
	}
}

func TestLayerInline(t *testing.T) {
	if got := layerWidth(t, `@layer a { div { width: 10px !important } }`, nil, `style="width: 20px"`); got != 10 {
		t.Errorf("important layered rule against the style attribute: width %v, want 10", got)
	}
	if got := layerWidth(t, `div { width: 10px }`, nil, `style="width: 20px"`); got != 20 {
		t.Errorf("style attribute: width %v, want 20", got)
	}
}

func TestLayerImport(t *testing.T) {
	imports := map[string]string{
		"http://example.com/a.css": `div { width: 10px }`,
		"http://example.com/b.css": `#t { width: 20px } @layer x { #t { width: 40px } }`,
	}
	for _, c := range []struct {
		name, css string
		want      float64
	}{
		{"import into layers", `@import "a.css" layer(b); @import "b.css" layer(a);`, 20},
		{"statement before import", `@layer a, b; @import "a.css" layer(b); @import "b.css" layer(a);`, 10},
		{"statement orders imports", `@layer b, a; @import "a.css" layer(b); @import "b.css" layer(a);`, 20},
		{"anonymous import layer", `@import "b.css" layer; @import "a.css" layer;`, 10},
		{"unlayered import", `@import "a.css"; @layer a { #t { width: 30px } }`, 10},
		{"unlayered beats imported layer", `@import "b.css" layer(a); div { width: 30px }`, 30},
		{"layer in the imported sheet", `@import "b.css" layer(a); @layer a.x { div { width: 50px } }`, 20},
		{"same layer in two sheets", `@import "b.css" layer(a); @layer a { div { width: 50px } }`, 20},
	} {
		if got := layerWidth(t, c.css, imports, ""); got != c.want {
			t.Errorf("%s: width %v, want %v", c.name, got, c.want)
		}
	}
}
