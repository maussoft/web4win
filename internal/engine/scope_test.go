package engine

import "testing"

// scopeWidth renders body, with the style sheet css, and returns the
// width of the element with id t.
func scopeWidth(t *testing.T, css, body string) float64 {
	t.Helper()
	d := ParseString(reset+`<style>`+css+`</style>`+body, "http://example.com/page.html")
	return border(t, d.Render(fakeFonts{}, 400, 300, 1), "t").W
}

func TestScope(t *testing.T) {
	nested := `<div class=a><div class=b><div class=a><div id=t></div></div></div></div>`
	for _, c := range []struct {
		name, css, body string
		want            float64
	}{
		{"in scope", `div { width: 10px } @scope (.a) { div { width: 20px } }`, nested, 20},
		{"out of scope", `div { width: 10px } @scope (.c) { div { width: 20px } }`, nested, 10},
		{"root needs :scope", `div { width: 10px } @scope (#t) { div { width: 20px } }`, nested, 10},
		{":scope", `div { width: 10px } @scope (#t) { :scope { width: 20px } }`, nested, 20},
		{"& is :scope", `div { width: 10px } @scope (#t) { & { width: 20px } }`, nested, 20},
		{"relative selector", `div { width: 10px } @scope (.a) { > div { width: 20px } }`, nested, 20},
		{"relative selector too deep", `div { width: 10px } @scope (.b) { > div { width: 20px } }`, nested, 10},
		{"limit", `div { width: 10px } @scope (.a) to (.b) { div { width: 20px } }`, `<div class=a><div class=b><div id=t></div></div></div>`, 10},
		{"limit below a nearer root", `div { width: 10px } @scope (.a) to (.b) { div { width: 20px } }`, nested, 20},
		{"limit to :scope", `div { width: 10px } @scope (.a) to (:scope) { div { width: 20px } }`, nested, 10},
		{"proximity", `@scope (.b) { div { width: 20px } } @scope (.a) { div { width: 10px } }`, nested, 10},
		{"proximity after order", `@scope (.a) { div { width: 10px } } @scope (.b) { div { width: 20px } }`, nested, 10},
		{"specificity before proximity", `@scope (.b) { div#t { width: 20px } } @scope (.a) { div { width: 10px } }`, nested, 20},
		{"scoped over unscoped", `@scope (.a) { div { width: 20px } } div { width: 10px }`, nested, 20},
		{"nested scope", `div { width: 10px } @scope (.b) { @scope (.a) { div { width: 20px } } }`, nested, 20},
		{"nested scope outside", `div { width: 10px } @scope (.c) { @scope (.a) { div { width: 20px } } }`, nested, 10},
		{"invalid start", `div { width: 10px } @scope (:bogus) { div { width: 20px } }`, nested, 10},
		{"invalid prelude", `div { width: 10px } @scope .a { div { width: 20px } }`, nested, 10},
		{"nested style rule", `div { width: 10px } @scope (.b) { .a { & div { width: 20px } } }`, nested, 20},
		{"declarations on the root", `* { width: 10px } @scope (#t) { width: 20px }`, nested, 20},
		{"declarations after a rule", `* { width: 10px } @scope (#t) { div { width: 30px } width: 20px }`, nested, 20},
		{"in a style rule", `div { width: 10px } .b { @scope (& > .a) { div { width: 20px } } }`, nested, 20},
		{"in a style rule, its elements", `div { width: 10px } .b { @scope { :scope > .a > div { width: 20px } } }`, nested, 20},
		{"in a style rule, outside", `div { width: 10px } .c { @scope { div { width: 20px } } }`, nested, 10},
	} {
		if got := scopeWidth(t, c.css, c.body); got != c.want {
			t.Errorf("%s: width %v, want %v", c.name, got, c.want)
		}
	}
}

func TestScopeImplicit(t *testing.T) {
	d := ParseString(reset+`<div><style>@scope { div { width: 20px } }</style><div id=t></div></div><div id=u></div>`, "http://example.com/page.html")
	p := d.Render(fakeFonts{}, 400, 300, 1)
	if w := border(t, p, "t").W; w != 20 {
		t.Errorf("in the parent of the style element: width %v, want 20", w)
	}
	if w := border(t, p, "u").W; w == 20 {
		t.Errorf("outside the parent of the style element: width %v", w)
	}
}
