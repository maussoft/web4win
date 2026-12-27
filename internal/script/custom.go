package script

import (
	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The prelude has the registries of custom elements, their definitions
// and their reactions. Once a custom element is defined, Go tells it of
// the changes that cause reactions: elements that become connected
// (see ceInserted), those that become disconnected (ceRemoved), that move
// to another document (ceAdopted) and the attributes of custom elements
// that change (ceAttr). The custom element state and the is value of an
// element are kept in internal attributes, which :defined reads, see
// engine.CustomElementState.

func (p *Page) installCustom(n *goja.Object) {
	vm := p.vm
	n.Set("ceOn", func(c goja.FunctionCall) goja.Value {
		p.ceOn = true
		return goja.Undefined()
	})
	n.Set("ceState", func(c goja.FunctionCall) goja.Value {
		x := node(c.Argument(0))
		if x == nil || x.Type != html.ElementNode {
			return vm.ToValue("")
		}
		return vm.ToValue(engine.CustomElementState(x))
	})
	n.Set("ceSetState", func(c goja.FunctionCall) goja.Value {
		x := node(c.Argument(0))
		if x == nil || x.Type != html.ElementNode {
			return goja.Undefined()
		}
		s := c.Argument(1).String()
		if engine.CustomElementState(x) != s {
			setInternalAttr(x, engine.CEStateAttr, s)
			p.changedNode(x)
		}
		return goja.Undefined()
	})
	n.Set("ceElements", func(c goja.FunctionCall) goja.Value {
		// The HTML elements that are inclusive descendants of a node, those
		// with a local name when one is given.
		x := node(c.Argument(0))
		if x == nil {
			return vm.NewArray()
		}
		local := c.Argument(1).String()
		all := goja.IsUndefined(c.Argument(1))
		return p.nodes(p.ceElements(x, func(e *html.Node) bool {
			l, ok := engine.HTMLLocalName(e)
			return ok && (all || l == local)
		}))
	})
	n.Set("ceSetStates", func(c goja.FunctionCall) goja.Value {
		// The custom states of an element, each ended by a 0 byte.
		x := node(c.Argument(0))
		if x != nil && x.Type == html.ElementNode {
			setInternalAttr(x, engine.CEStatesAttr, c.Argument(1).String())
			p.changedNode(x)
		}
		return goja.Undefined()
	})
	n.Set("ceSetPrefix", func(c goja.FunctionCall) goja.Value {
		// Gives an HTML element without one a prefix.
		x := node(c.Argument(0))
		if x != nil && x.Type == html.ElementNode && x.Namespace == "" {
			x.Namespace, x.Data, x.DataAtom = nsXHTML, c.Argument(1).String()+":"+x.Data, 0
		}
		return goja.Undefined()
	})
	n.Set("ceSetFormAssociated", func(c goja.FunctionCall) goja.Value {
		// Marks a form-associated custom element; from then on the prelude
		// hears of changes that may change the form owners and disabled
		// states of such elements, see ceForms.
		if x := node(c.Argument(0)); x != nil && x.Type == html.ElementNode {
			setInternalAttr(x, engine.CEFormAttr, "")
			p.ceFaces = true
			p.changedNode(x)
		}
		return goja.Undefined()
	})
	n.Set("ceIs", func(c goja.FunctionCall) goja.Value {
		x := node(c.Argument(0))
		if x == nil || x.Type != html.ElementNode {
			return goja.Null()
		}
		if is, ok := engine.CustomElementIs(x); ok {
			return vm.ToValue(is)
		}
		return goja.Null()
	})
	n.Set("ceSetIs", func(c goja.FunctionCall) goja.Value {
		// The is value that an element is made with, null for none.
		x := node(c.Argument(0))
		if x == nil || x.Type != html.ElementNode {
			return goja.Undefined()
		}
		v := c.Argument(1)
		null := goja.IsNull(v) || goja.IsUndefined(v)
		setInternalAttr(x, engine.CEIsAttr, engine.CEIsValue(v.String(), !null))
		return goja.Undefined()
	})
}

// setInternalAttr sets an attribute that scripts do not see, without
// telling anyone.
func setInternalAttr(n *html.Node, k, v string) {
	for i, a := range n.Attr {
		if a.Key == k && a.Namespace == "" {
			n.Attr[i].Val = v
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: k, Val: v})
}

// keepIs keeps the is value of n, which its is attribute gives until a
// script changes that, before attribute k in namespace ns changes.
func keepIs(n *html.Node, k, ns string) {
	if _, ok := engine.HTMLLocalName(n); k != "is" || ns != "" || !ok {
		return
	}
	for _, a := range n.Attr {
		if a.Key == engine.CEIsAttr {
			return
		}
	}
	setInternalAttr(n, engine.CEIsAttr, engine.CEIsValue(engine.CustomElementIs(n)))
}

// ceElements returns the inclusive descendants of n in tree order that
// keep, not those in the content of templates.
func (p *Page) ceElements(n *html.Node, keep func(x *html.Node) bool) []*html.Node {
	var out []*html.Node
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		if x.Type == html.ElementNode {
			if keep(x) {
				out = append(out, x)
			}
			if x.DataAtom == atom.Template && x.Namespace == "" && p.contents[x] == nil {
				return // its children are its content still, see templateContent
			}
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return out
}

func isCustom(x *html.Node) bool { return engine.CustomElementState(x) == "custom" }

// mayUpgrade tells that x is custom or may become so.
func mayUpgrade(x *html.Node) bool {
	switch engine.CustomElementState(x) {
	case "custom", "undefined":
		return true
	}
	return false
}

// ceCall calls the function of the prelude with the elements.
func (p *Page) ceCall(f *goja.Callable, name string, els []*html.Node, args ...goja.Value) {
	if *f == nil {
		*f = p.callable(name)
	}
	if _, err := (*f)(goja.Undefined(), append([]goja.Value{p.nodes(els)}, args...)...); err != nil {
		panic(err)
	}
}

// ceInserted tells the prelude that k was put in a tree: when that made
// it connected, its custom elements are told so, and the others may be
// upgraded.
func (p *Page) ceInserted(k *html.Node) {
	p.formInserted(k)
	if !p.ceOn || p.closed {
		return
	}
	if p.connected(k) {
		if els := p.ceElements(k, mayUpgrade); len(els) > 0 {
			p.ceCall(&p.ceConnect, "__ceConnect", els)
		}
	}
	p.ceForms()
}

// ceForms tells the prelude that the form owners or the disabled states
// of form-associated custom elements may have changed.
func (p *Page) ceForms() {
	if !p.ceFaces {
		return
	}
	if p.ceFormFn == nil {
		p.ceFormFn = p.callable("__ceForms")
	}
	if _, err := p.ceFormFn(goja.Undefined()); err != nil {
		panic(err)
	}
}

// ceRemoved tells the prelude that x, which was connected, was taken out
// of its tree.
func (p *Page) ceRemoved(x *html.Node) {
	if els := p.ceElements(x, isCustom); len(els) > 0 {
		p.ceCall(&p.ceDisconnect, "__ceDisconnect", els)
	}
	p.ceForms()
}

// ceAdopted tells the prelude that n moved from document old to doc.
func (p *Page) ceAdopted(n, old, doc *html.Node) {
	if !p.ceOn || p.closed || old == doc {
		return
	}
	if els := p.ceElements(n, isCustom); len(els) > 0 {
		p.ceCall(&p.ceAdopt, "__ceAdopt", els, p.wrap(old), p.wrap(doc))
	}
}

// ceAttr tells the prelude that the attribute of n with local name k in
// namespace ns changed from old, nil when it had none.
func (p *Page) ceAttr(n *html.Node, k, ns string, old *string) {
	p.formAttr(n, k, ns, old)
	if !p.ceOn || p.closed {
		return
	}
	if ns == "" && (k == "disabled" || k == "id" || k == "form") {
		defer p.ceForms()
	}
	if !isCustom(n) {
		return
	}
	null := func(s *string) goja.Value {
		if s == nil {
			return goja.Null()
		}
		return p.vm.ToValue(*s)
	}
	var now *string
	if i := attrByNS(n, ns, k); i >= 0 {
		now = &n.Attr[i].Val
	}
	nsv := goja.Null()
	if ns != "" {
		nsv = p.vm.ToValue(ns)
	}
	if p.ceAttrFn == nil {
		p.ceAttrFn = p.callable("__ceAttr")
	}
	if _, err := p.ceAttrFn(goja.Undefined(), p.wrap(n), p.vm.ToValue(k), null(old), null(now), nsv); err != nil {
		panic(err)
	}
}
