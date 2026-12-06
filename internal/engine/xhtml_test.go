package engine

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestParseXHTML(t *testing.T) {
	src := `<?xml version="1.0"?>
<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-strict.dtd">
<html xmlns="http://www.w3.org/1999/xhtml"><head>
<style type="text/css"><![CDATA[ div { color: green } ]]></style>
</head><body><div id="a"/><p>x&nbsp;<span>y</span></p><table><tr><td>z</td></tr></table></body></html>`
	d, err := ParseXHTML(strings.NewReader(src), "http://x/")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*html.Node{}
	walkElements(d.Root, func(n *html.Node) {
		if byName[n.Data] == nil {
			byName[n.Data] = n
		}
	})
	if s := byName["style"]; s == nil || strings.TrimSpace(s.FirstChild.Data) != "div { color: green }" {
		t.Errorf("the CDATA section is not the text of the style element")
	}
	if div := byName["div"]; div == nil || div.FirstChild != nil {
		t.Errorf("<div/> has content")
	}
	if byName["tbody"] != nil {
		t.Errorf("a tbody was added")
	}
	if p := byName["p"]; p == nil || p.FirstChild.Data != "x " {
		t.Errorf("&nbsp; is not decoded")
	}

	// Not well-formed: parsed as HTML.
	d, err = ParseXHTML(strings.NewReader("<p>a<br>b"), "http://x/")
	if err != nil || d.Root == nil {
		t.Fatalf("fallback to HTML: %v", err)
	}
}
