package svg

import "testing"

// A layer gets only what its markup refers to, in the groups it is in.
func TestDocumentDefs(t *testing.T) {
	doc := newDocument(parseTree(`<svg><defs><g fill="red"><linearGradient id="a" href="#b"/><rect id="x"/></g>` +
		`<linearGradient id="b"><stop/></linearGradient></defs><g id="c"><path id="d"/></g><path id="e" d="M0 0"/></svg>`))
	const a, b = `<g fill="red"><linearGradient id="a" href="#b"/></g>`, `<linearGradient id="b"><stop/></linearGradient>`
	for _, c := range []struct{ markup, want string }{
		{`<path fill="#abc"/>`, ""},
		{`<path fill="url(#b)"/>`, b},
		{`<path fill="url(&quot;#b&quot;)"/>`, b},
		{`<path style='fill: url( "#a" )'/>`, a + b},
		{`<use href="#d"/><use href="#c"/>`, `<g id="c"><path id="d"/></g>`},
		{`<use href="#d"/>`, `<g id="c"><path id="d"/></g>`},
	} {
		if got := doc.defs(c.markup); got != c.want {
			t.Errorf("%s: %q, want %q", c.markup, got, c.want)
		}
	}
}
