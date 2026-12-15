package engine

import (
	"math"
	"testing"

	"golang.org/x/net/html"
)

func TestDoctypeWithoutSystemID(t *testing.T) {
	// No quirks mode, so <table> closes the <p>.
	for src, closes := range map[string]bool{
		`<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.01//EN"><p><table></table>`:              true,
		`<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.01 Transitional//EN"><p><table></table>`: false,
		`<!DOCTYPE html><p><table></table>`:                                                 true,
		`<p><table></table>`:                                                                false,
	} {
		d := ParseString(src, "http://x/")
		var p *html.Node
		walkElements(d.Root, func(n *html.Node) {
			if n.Data == "p" {
				p = n
			}
		})
		if got := p.FirstChild == nil; got != closes {
			t.Errorf("%s: table closes p = %v, want %v", src, got, closes)
		}
	}
}

// In quirks mode a line with only a <br> has the line height of the
// break, so <br><br> leaves an empty line, as on paulgraham.com.
func TestQuirksEmptyLineOfBreak(t *testing.T) {
	for src, want := range map[string]float64{
		`<body style="margin:0;font:10px/20px serif"><div id=a>a<br><br>b</div>`: 60,
		// The line of the image is as high as the image.
		`<body style="margin:0;font:10px/20px serif"><div id=a><img style="width:10px;height:10px"><br><br>b</div>`: 50,
		`<body style="margin:0;font:10px/20px serif"><div id=a><span style="line-height:5px"><br></span></div>`:     5,
	} {
		p := ParseString(src, "http://x/").Render(fakeFonts{}, 400, 600, 1)
		if a := byID(t, p, "a"); math.Abs(a.h-want) > 1 {
			t.Errorf("%s: height %v, want %v", src, a.h, want)
		}
	}
}

// An abbreviation with a title has a dotted underline, as the HTML
// rendering rules say.
func TestAbbrDotted(t *testing.T) {
	p := render(t, `<abbr id=a title="Cascading Style Sheets">CSS</abbr>`)
	if a := byID(t, p, "a"); a.st.DecoStyle != "dotted" {
		t.Errorf("text-decoration-style %q, want dotted", a.st.DecoStyle)
	}
}
