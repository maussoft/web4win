package css

import (
	"strings"
	"testing"
)

func TestLayers(t *testing.T) {
	sh := Parse(`@layer a, b.c;
@import "x.css" layer(d);
@layer { p { color: red } }
@layer b { @layer e { p { color: blue } } }
@layer f g { p { color: green } }
@layer h, i { p { color: green } }
@layer unset;
@media print { @layer j; }
div { color: black }`)
	var names []string
	for _, l := range sh.Layers {
		names = append(names, l.Name+"/"+l.Media)
	}
	if got, want := strings.Join(names, " "), "a/ b/ b.c/ \x001/ b.e/ j/print"; got != want {
		t.Errorf("layers %q, want %q", got, want)
	}
	if len(sh.Imports) != 1 || sh.Imports[0].Layer != "d" || sh.Imports[0].Layers != 3 {
		t.Errorf("import %+v, want layer d after 3 layers", sh.Imports)
	}
	var rules []string
	for _, r := range sh.Rules {
		rules = append(rules, r.Selector+"@"+r.Layer)
	}
	if got, want := strings.Join(rules, " "), "p@\x001 p@b.e div@"; got != want {
		t.Errorf("rules %q, want %q", got, want)
	}
	for _, pre := range []string{`layer(a b)`, `layer(a,b)`, `layer(inherit)`, `layer()`} {
		if sh := Parse(`@import "x.css" ` + pre + `;`); len(sh.Imports) != 0 {
			t.Errorf("@import with %s is valid", pre)
		}
	}
	if sh := Parse(`@import "x.css" layer;`); len(sh.Imports) != 1 || sh.Imports[0].Layer != "\x001" {
		t.Errorf("anonymous import layer %+v", sh.Imports)
	}
}
