package script

import "github.com/dop251/goja"

// The live collections of the DOM, HTMLCollection and NodeList, are made
// in prelude.js: they find their nodes again when a tree has changed since
// they last did. treeVersion tells them: it goes up with each change to
// the children or attributes of a node, in any tree of the page.

func (p *Page) installCollections(n *goja.Object) {
	n.Set("version", func(goja.FunctionCall) goja.Value { return p.vm.ToValue(p.treeVersion) })
}
