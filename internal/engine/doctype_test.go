package engine

import (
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
