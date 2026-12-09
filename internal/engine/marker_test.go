package engine

import (
	"strings"
	"testing"
)

// TestMarkerRelayout checks that a list item that is laid out more than
// once, as in flex items that grow, keeps one marker.
func TestMarkerRelayout(t *testing.T) {
	for _, outer := range []string{
		`<div>X</div>`,
		`<div style="display:flex;flex-direction:column;height:500px"><div style="flex:1;display:flex;flex-direction:column"><div style="flex:1">X</div></div></div>`,
		`<div style="display:flex;flex-direction:column;min-height:500px"><div style="flex-grow:1">X</div></div>`,
	} {
		p := render(t, strings.Replace(outer, "X", `<ul><li>one two three four five six seven eight nine ten eleven twelve</li><li>two</li></ul>`, 1))
		n := 0
		for _, op := range p.Ops {
			if op.Kind == OpEllipse {
				n++
			}
		}
		if n != 2 {
			t.Errorf("%s: %d markers, want 2", outer, n)
		}
	}
}

// texts returns the texts that p draws, joined by "|".
func texts(p *Page) string {
	var got []string
	for _, op := range p.Ops {
		if op.Kind == OpText {
			got = append(got, op.Text)
		}
	}
	return strings.Join(got, "|")
}

// TestCounterStyles checks the markers and counters of @counter-style
// rules.
func TestCounterStyles(t *testing.T) {
	for _, c := range []struct{ rule, want string }{
		{`system: cyclic; symbols: "*" "+"`, "*. |+. |*. |+. "},
		{`system: fixed 2; symbols: a b; suffix: ")"`, "1)|a)|b)|4)"},
		{`system: symbolic; symbols: x y; prefix: "["; suffix: "]"`, "[x]|[y]|[xx]|[yy]"},
		{`system: alphabetic; symbols: a b`, "a. |b. |aa. |ab. "},
		{`system: numeric; symbols: "0" "1"; pad: 3 "0"`, "001. |010. |011. |100. "},
		{`system: additive; additive-symbols: 2 II, 1 I; suffix: ""`, "I|II|III|IIII"},
		{`system: extends lower-roman; suffix: ""`, "i|ii|iii|iv"},
		{`system: extends disc`, "• |• |• |• "},
		{`system: alphabetic; symbols: a b; range: 2 3`, "1. |b. |aa. |4. "},
		{`system: extends Other`, "1|2|3|4"},
		{`system: extends decimal; symbols: a`, "1. |2. |3. |4. "}, // invalid: decimal
	} {
		p := render(t, `<style>@counter-style My { `+c.rule+` } @counter-style Other { system: extends decimal; suffix: "" }
			ol { list-style: My inside; font: 16px serif }</style><ol><li><li><li><li></ol>`)
		if g := texts(p); g != c.want {
			t.Errorf("%s: markers %q, want %q", c.rule, g, c.want)
		}
	}
	p := render(t, `<style>@counter-style x { system: cyclic; symbols: A B }
		p { counter-increment: n } p::before { content: counter(n, x) "/" counter(n, X) }</style><p><p>`)
	if g := texts(p); g != "A/1|B/2" {
		t.Errorf("counter(): %q, want %q", g, "A/1|B/2")
	}
}

// TestCounterStyleLayers checks that an @counter-style rule in a later
// cascade layer, or in none, replaces one of the same name.
func TestCounterStyleLayers(t *testing.T) {
	for _, c := range []struct{ css, want string }{
		{`@layer b { @counter-style x { system: cyclic; symbols: B } } @layer a { @counter-style x { system: cyclic; symbols: A } }`, "A. "},
		{`@layer a, b; @layer b { @counter-style x { system: cyclic; symbols: B } } @layer a { @counter-style x { system: cyclic; symbols: A } }`, "B. "},
		{`@counter-style x { system: cyclic; symbols: N } @layer a { @counter-style x { system: cyclic; symbols: A } }`, "N. "},
	} {
		p := render(t, `<style>`+c.css+` ol { list-style: x inside; font: 16px serif }</style><ol><li></ol>`)
		if g := texts(p); g != c.want {
			t.Errorf("%s: marker %q, want %q", c.css, g, c.want)
		}
	}
}
