package engine

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestComputedValues(t *testing.T) {
	d := ParseString(`<!DOCTYPE html><style>:first-child { z-index: 1 } #c:checked { cursor: help } title { text-transform: uppercase }</style>
<title>t</title><p id=p><input type=checkbox id=c>`, "http://example.test/")
	byID := func(id string) *html.Node {
		var found *html.Node
		walkElements(d.Root, func(n *html.Node) {
			if attrVal(n, "id") == id {
				found = n
			}
		})
		return found
	}
	if v := d.ComputedValues(byID("c"), 100, 100)["z-index"]; v != "1" {
		t.Errorf("the first child has z-index %s", v)
	}
	var title *html.Node
	walkElements(d.Root, func(n *html.Node) {
		if n.Data == "title" {
			title = n
		}
	})
	if v := d.ComputedValues(title, 100, 100)["text-transform"]; v != "uppercase" {
		t.Errorf("an element that is not displayed has text-transform %q", v)
	}
	c := byID("c")
	if v := d.ComputedValues(c, 100, 100)["cursor"]; v != "auto" {
		t.Errorf("an unchecked box has cursor %s", v)
	}
	d.SetChecked(c, true)
	d.Changed(false)
	if v := d.ComputedValues(c, 100, 100)["cursor"]; v != "help" {
		t.Errorf("a box checked by a script has cursor %s", v)
	}
}

func TestParseXML(t *testing.T) {
	d, err := ParseXML(strings.NewReader(`<?xml version="1.0"?><root><Item a="1"/></root>`), "http://example.test/a.xml")
	if err != nil {
		t.Fatal(err)
	}
	r := d.Root.FirstChild
	if r.Data != "root" || r.Namespace != nsNone || r.FirstChild.Data != "Item" {
		t.Errorf("the tree is %q in %q", r.Data, r.Namespace)
	}
	if _, err := ParseXML(strings.NewReader("<root>\xbf</root>"), ""); err == nil {
		t.Error("a document that is not UTF-8 parses")
	}
}
