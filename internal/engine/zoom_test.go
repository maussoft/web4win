package engine

import (
	"math"
	"testing"
)

// zoomStyles returns the styles of the elements of a page by id.
func zoomStyles(t *testing.T, src string) map[string]*Style {
	t.Helper()
	d := ParseString("<!DOCTYPE html>"+src, "about:blank")
	d.cascade(fakeFonts{}, 800, 600, 1.5)
	out := map[string]*Style{}
	for n, ns := range d.styles {
		if id := attrVal(n, "id"); id != "" {
			out[id] = ns.st
		}
	}
	return out
}

func TestZoom(t *testing.T) {
	st := zoomStyles(t, `<style>html{font-size:10px} div{width:100px;margin:1em;padding:1rem;border:2px solid;height:10vw}</style>
<div id=a style="font-size:20px;line-height:30px">
<div id=b style="zoom:2;width:50%"><div id=c style="zoom:150%;width:inherit;margin:inherit"></div></div>
<div id=d style="zoom:0"></div><div id=e style="zoom:-1"></div><div id=f style="zoom:normal"></div></div>`)
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-6 {
			t.Errorf("%s is %v, want %v", what, got, want)
		}
	}
	const k = 1.5 // device pixels per CSS pixel
	near("width of a", st["a"].Width.Px, 100*k)
	near("font size of b", st["b"].FontSize, 40*k)
	near("line height of b", st["b"].LineHeight, 60*k)
	near("percentage width of b", st["b"].Width.Pct, 50)
	near("margin of b", st["b"].Margin[0].Px, 40*k)
	near("rem padding of b", st["b"].Padding[0].Px, 20*k)
	near("border of b", st["b"].BorderWidth[0], 4*k)
	near("vw height of b", st["b"].Height.Px, 160)
	near("font size of c", st["c"].FontSize, 60*k)
	near("inherited margin of c", st["c"].Margin[0].Px, 60*k)
	for _, id := range []string{"d", "e", "f"} {
		near("font size of "+id, st[id].FontSize, 20*k)
	}
	if !supportsDecl("zoom", "1.5") || !supportsDecl("zoom", "50%") || supportsDecl("zoom", "2px") {
		t.Error("@supports is wrong about zoom")
	}
}
