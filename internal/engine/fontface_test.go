package engine

import (
	"fmt"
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

// featureFonts records the features the fonts are asked for.
type featureFonts struct {
	fakeFonts
	seen map[string]bool
}

func (f featureFonts) Font(d FontDesc) Font {
	f.seen[d.Features] = true
	return f.fakeFonts.Font(d)
}

// The installed fonts, without @font-face rules, get the features of
// font-variant too, such as smcp for small caps.
func TestInstalledFontFeatures(t *testing.T) {
	d := ParseString(`<p style="font-variant: small-caps">Small caps`, "http://example.com/")
	fonts := featureFonts{seen: map[string]bool{}}
	d.Render(fonts, 400, 300, 1)
	for f := range fonts.seen {
		if strings.Contains(f, "smcp=1") {
			return
		}
	}
	t.Errorf("features %v, want smcp=1", fonts.seen)
}

// Small caps that the font does not have are made of capitals, smaller
// for the lower case letters, as on csszengarden.com/202. font: inherit
// inherits them.
func TestSynthesizedSmallCaps(t *testing.T) {
	for _, src := range []string{
		`<p style="font: small-caps 20px serif">Ab cD`,
		`<div style="font: small-caps 20px serif"><p style="font: 0 serif; font: inherit">Ab cD`,
	} {
		p := render(t, src)
		var got []string
		for _, op := range p.Ops {
			if op.Kind == OpText {
				got = append(got, fmt.Sprintf("%s/%v", op.Text, op.Font.(fakeFont).size))
			}
		}
		if s := strings.Join(got, " "); s != "A/20 B/14  /20 C/14 D/20" {
			t.Errorf("%s: %s", src, s)
		}
	}
}
