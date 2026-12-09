package engine

import (
	"strings"
	"testing"
)

// localFakeFonts has every local font.
type localFakeFonts struct{ fakeFonts }

func (localFakeFonts) HasLocal(string) bool { return true }

// TestFontFaceLayers checks that an @font-face rule in a later cascade
// layer, or in none, is tried before the others for the same family.
func TestFontFaceLayers(t *testing.T) {
	for _, c := range []struct{ css, want string }{
		{`@layer a, b; @layer b { @font-face { font-family: F; src: local(B) } } @layer a { @font-face { font-family: F; src: local(A) } }`, "B"},
		{`@font-face { font-family: F; src: local(N) } @layer a { @font-face { font-family: F; src: local(A) } }`, "N"},
		{`@font-face { font-family: F; src: local(M) } @font-face { font-family: F; src: local(N) }`, "N"},
	} {
		d := ParseString(`<style>`+c.css+`</style><p>x`, "http://example.com/")
		fonts := localFakeFonts{}
		d.Render(fonts, 400, 300, 1)
		out, ok := d.webFamily("F", fontQuery{weight: 400, stretch: 100}, [2]bool{}, fonts)
		if !ok || len(out) != 2 || !strings.EqualFold(out[0].Local, c.want) {
			t.Errorf("%s: %d faces, first %q, want %s", c.css, len(out), out[0].Local, c.want)
		}
	}
}
