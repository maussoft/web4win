package script

import (
	"github.com/dop251/goja"
	"golang.org/x/net/html"
)

// Shadow trees. A shadow root is a document node with the data
// "#shadow-root", as in the engine, which renders the shadow trees that
// the parser and scripts attach: the root has no parent, and the maps of
// the page tie it to its host. Most of the DOM treats it as a fragment.

// shadowRootData marks the node of a shadow root, see engine.
const shadowRootData = "#shadow-root"

// shadowState is what the page knows of the shadow trees.
type shadowState struct {
	roots map[*html.Node]*html.Node // of each host
	hosts map[*html.Node]*html.Node // of each root
	modes map[*html.Node]string     // of each root, open or closed
}

func isShadowRoot(n *html.Node) bool {
	return n != nil && n.Type == html.DocumentNode && n.Data == shadowRootData
}

// addShadow ties root to host.
func (p *Page) addShadow(host, root *html.Node, mode string) {
	s := &p.shadow
	if s.roots == nil {
		s.roots, s.hosts, s.modes = map[*html.Node]*html.Node{}, map[*html.Node]*html.Node{}, map[*html.Node]string{}
	}
	s.roots[host], s.hosts[root], s.modes[root] = root, host, mode
}

// hostOf returns the host of a shadow root, or nil.
func (p *Page) hostOf(root *html.Node) *html.Node { return p.shadow.hosts[root] }

// shadowIncludingRoot returns the root of n, and for the root of a shadow
// tree that of its host, on to the top.
func (p *Page) shadowIncludingRoot(n *html.Node) *html.Node {
	for {
		n = rootOf(n)
		h := p.shadow.hosts[n]
		if h == nil {
			return n
		}
		n = h
	}
}

// hostIncludingContains tells that a is an inclusive ancestor of b, or of
// the host of the shadow root that b is in, on up.
func (p *Page) hostIncludingContains(a, b *html.Node) bool {
	for b != nil {
		if contains(a, b) {
			return true
		}
		b = p.shadow.hosts[rootOf(b)]
	}
	return false
}

// installShadow adds the functions of shadow trees to the object of Go
// functions, and ties the shadow trees that the parser made to their hosts.
func (p *Page) installShadow(n *goja.Object) {
	vm := p.vm
	p.doc.ShadowRoots(func(host, root *html.Node, mode string) { p.addShadow(host, root, mode) })
	must := func(c goja.FunctionCall, i int) *html.Node {
		x := node(c.Argument(i))
		if x == nil {
			panic(vm.NewTypeError("not a node"))
		}
		return x
	}
	n.Set("attachShadow", func(c goja.FunctionCall) goja.Value {
		host, mode := must(c, 0), c.Argument(1).String()
		root := &html.Node{Type: html.DocumentNode, Data: shadowRootData}
		p.addShadow(host, root, mode)
		if d := p.docOf(host); d != p.doc.Root {
			p.setOwner(root, d)
		}
		p.doc.AttachShadow(host, root, mode)
		p.changed()
		return p.wrap(root)
	})
	n.Set("shadowRoot", func(c goja.FunctionCall) goja.Value { return p.wrap(p.shadow.roots[must(c, 0)]) })
	n.Set("shadowHost", func(c goja.FunctionCall) goja.Value { return p.wrap(p.shadow.hosts[must(c, 0)]) })
	n.Set("shadowMode", func(c goja.FunctionCall) goja.Value { return vm.ToValue(p.shadow.modes[must(c, 0)]) })
}
