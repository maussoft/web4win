package engine

import (
	"strings"
	"testing"
)

func TestBlockifyFlexItem(t *testing.T) {
	d := ParseString(`<style>.b{display:flex}.a{display:inline-flex}</style><div class=b><a class=a href=x>Try</a></div>`, "http://x/")
	p := d.Render(fakeFonts{}, 400, 600, 1)
	var sb strings.Builder
	p.Dump(&sb)
	if !strings.Contains(sb.String(), "a.a [flex") {
		t.Fatal(sb.String())
	}
}

func TestBlockifyThroughContents(t *testing.T) {
	d := ParseString(`<style>.b{display:flex}.c{display:contents}.a{display:inline-flex}</style><div class=b><div class=c><a class=a href=x>Try</a></div></div>`, "http://x/")
	p := d.Render(fakeFonts{}, 400, 600, 1)
	var sb strings.Builder
	p.Dump(&sb)
	if !strings.Contains(sb.String(), "a.a [flex") {
		t.Fatal(sb.String())
	}
}
