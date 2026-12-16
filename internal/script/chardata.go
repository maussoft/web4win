package script

import (
	"github.com/dop251/goja"
	"golang.org/x/net/html"
)

// CDATA sections and processing instructions, which the HTML parser never
// makes, are kept in nodes of html as the nodes they are most like: a CDATA
// section is a text node, a processing instruction a comment, each marked
// in its Namespace, which those nodes do not use otherwise. The target of a
// processing instruction is its one attribute. So they are character data
// to ranges and the rest, the engine shows a CDATA section as text and
// skips a processing instruction as it does a comment.

const (
	cdataMark = "#cdata-section"
	piMark    = "#processing-instruction"
)

func isCDATA(n *html.Node) bool { return n.Type == html.TextNode && n.Namespace == cdataMark }
func isPI(n *html.Node) bool    { return n.Type == html.CommentNode && n.Namespace == piMark }

// piTarget is the target of processing instruction n.
func piTarget(n *html.Node) string {
	if len(n.Attr) > 0 {
		return n.Attr[0].Val
	}
	return ""
}

// renderPI writes processing instruction n as HTML serializes it.
func renderPI(n *html.Node) string { return "<?" + piTarget(n) + " " + n.Data + ">" }

func (p *Page) installCharData(n *goja.Object) {
	vm := p.vm
	n.Set("createCDATA", func(c goja.FunctionCall) goja.Value {
		return p.wrap(&html.Node{Type: html.TextNode, Namespace: cdataMark, Data: c.Argument(0).String()})
	})
	n.Set("createPI", func(c goja.FunctionCall) goja.Value {
		return p.wrap(&html.Node{Type: html.CommentNode, Namespace: piMark, Data: c.Argument(1).String(),
			Attr: []html.Attribute{{Key: "target", Val: c.Argument(0).String()}}})
	})
	n.Set("piTarget", func(c goja.FunctionCall) goja.Value {
		x := node(c.Argument(0))
		if x == nil || !isPI(x) {
			return goja.Null()
		}
		return vm.ToValue(piTarget(x))
	})
}
