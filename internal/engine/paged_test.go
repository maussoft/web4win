package engine

import (
	"testing"
)

func TestBreaks(t *testing.T) {
	src := `<body style="margin:0">
<div id=a style="height:100px"></div>
<div id=b style="height:50px;break-before:page"></div>
<div id=c style="height:50px;page-break-after:always"></div>
<div id=d style="height:80px;break-inside:avoid"></div>
<table style="border-spacing:0"><tr id=r><td style="height:30px;padding:0"></td></tr></table>
<div id=e style="height:40px;break-before:column"></div>
</body>`
	p := render(t, src)
	forced, avoid := p.Breaks()
	b, c, d := border(t, p, "b"), border(t, p, "c"), border(t, p, "d")
	if len(forced) != 2 || !near(forced[0], b.Y) || !near(forced[1], c.Bottom()) {
		t.Errorf("forced %v, want %v and %v", forced, b.Y, c.Bottom())
	}
	has := func(top, bottom float64) bool {
		for _, a := range avoid {
			if near(a[0], top) && near(a[1], bottom) {
				return true
			}
		}
		return false
	}
	if !has(d.Y, d.Bottom()) {
		t.Errorf("avoid %v has no %v", avoid, d)
	}
	if r := border(t, p, "r"); !has(r.Y, r.Bottom()) {
		t.Errorf("avoid %v has no row %v", avoid, r)
	}
}

func TestPrintStyles(t *testing.T) {
	d := ParseString(`<style>p{height:10px} @media print{.s{display:none}} @media screen{.p{display:none}}</style>
<body style="margin:0"><p class=s id=s></p><p class=p id=p></p>`, "http://example.com/")
	shown := func(id string) bool {
		_, _, ok := d.Render(fakeFonts{}, 400, 300, 1).ElementRect(findNode(d.Root, id))
		return ok
	}
	if !shown("s") || shown("p") {
		t.Error("the screen styles do not apply on the screen")
	}
	d.Print = true
	if shown("s") || !shown("p") {
		t.Error("the print styles do not apply in print")
	}
}
