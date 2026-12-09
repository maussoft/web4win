package svg

import "testing"

func TestScaleUnits(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`<circle cx="0.25" cy=".5" r="0.25"/>`, `<circle cx="25" cy="50" r="25"/>`},
		{`<path d="M0 0L1,1A.5 .5 30 0 1 1 0z"/>`, `<path d="M0 0 L100 100 A50 50 30 0 1 100 0 z"/>`},
		{`<g transform="translate(.1) scale(2) rotate(45 .5 .5)"><polygon points="0,0 1,0 1,1"/></g>`,
			`<g transform="translate(10) scale(2) rotate(45 50 50)"><polygon points="0 0 100 0 100 100"/></g>`},
	} {
		got, ok := scaleUnits(c.in, 100)
		if !ok || got != c.want {
			t.Errorf("scaleUnits(%s) = %s, %v, want %s", c.in, got, ok, c.want)
		}
	}
	for _, in := range []string{`<use href="#a"/>`, `<rect width="50%"/>`, `<rect clip-path="url(#c)"/>`, `<text>a</text>`} {
		if _, ok := scaleUnits(in, 100); ok {
			t.Errorf("scaleUnits(%s) scaled", in)
		}
	}
}
