package script

import (
	"strings"

	"github.com/dop251/goja"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The prelude keeps the MutationObservers, their registrations and their
// records; once one observes, Go tells it of each change to the tree: the
// records to queue (see noteChildren, noteAttr and noteData) and the nodes
// taken out of their parent (see noteRemoving), which stay observed for a
// while.

func (p *Page) installMutations(n *goja.Object) {
	n.Set("observeMutations", func(c goja.FunctionCall) goja.Value {
		p.observed = true
		return goja.Undefined()
	})
}

// noting tells whether the prelude wants to hear of changes.
func (p *Page) noting() bool { return p.observed && p.quiet == 0 && !p.closed }

// noteChildren queues a record of nodes added to or removed from parent,
// between prev and next.
func (p *Page) noteChildren(parent *html.Node, added, removed []*html.Node, prev, next *html.Node) {
	if !p.noting() || len(added) == 0 && len(removed) == 0 {
		return
	}
	p.note("childList", parent, p.nodes(added), p.nodes(removed), p.wrap(prev), p.wrap(next), goja.Null(), goja.Null())
}

// noteRemoving tells that x is taken out of parent: who observes the
// subtree of parent keeps observing x until the observers are notified.
// This is so also when the change itself is not told, see hush.
func (p *Page) noteRemoving(parent, x *html.Node) {
	if !p.observed || p.closed {
		return
	}
	if p.removing == nil {
		p.removing = p.callable("__removing")
	}
	if _, err := p.removing(goja.Undefined(), p.wrap(parent), p.wrap(x)); err != nil {
		panic(err)
	}
}

// noteAttr queues a record of a change to attribute k of n, which had
// value old (nil when it had none).
func (p *Page) noteAttr(n *html.Node, k string, old *string) { p.noteAttrNS(n, k, "", old) }

// noteAttrNS queues a record of a change to the attribute of n with local
// name k in namespace ns, "" for none.
func (p *Page) noteAttrNS(n *html.Node, k, ns string, old *string) {
	if ns == "" && strings.HasPrefix(k, "on") && n.Namespace == "" && (n.DataAtom == atom.Body || n.DataAtom == atom.Frameset) {
		// The handler of the window, see __handlerAttr.
		if p.handlerAttr == nil {
			p.handlerAttr = p.callable("__handlerAttr")
		}
		if _, err := p.handlerAttr(goja.Undefined(), p.wrap(n), p.vm.ToValue(k[2:])); err != nil {
			panic(err)
		}
	}
	if !p.noting() {
		return
	}
	o := goja.Null()
	if old != nil {
		o = p.vm.ToValue(*old)
	}
	var nsv goja.Value = goja.Null()
	if ns != "" {
		nsv = p.vm.ToValue(ns)
	}
	p.note("attributes", n, p.vm.NewArray(), p.vm.NewArray(), goja.Null(), goja.Null(), p.vm.ToValue(k), o, nsv)
}

// noteData queues a record of a change to the text of n.
func (p *Page) noteData(n *html.Node) {
	if !p.noting() {
		return
	}
	p.note("characterData", n, p.vm.NewArray(), p.vm.NewArray(), goja.Null(), goja.Null(), goja.Null(), p.vm.ToValue(n.Data))
}

func (p *Page) nodes(ns []*html.Node) goja.Value {
	vs := make([]any, len(ns))
	for i, n := range ns {
		vs[i] = p.wrap(n)
	}
	return p.vm.NewArray(vs...)
}

func (p *Page) note(typ string, target *html.Node, added, removed, prev, next, name, old goja.Value, ns ...goja.Value) {
	if p.mutated == nil {
		p.mutated = p.callable("__mutated")
	}
	if _, err := p.mutated(goja.Undefined(), append([]goja.Value{p.vm.ToValue(typ), p.wrap(target), added, removed, prev, next, name, old}, ns...)...); err != nil {
		panic(err)
	}
}

// hush runs f without queuing records for the single changes it makes;
// the caller queues one for them together.
func (p *Page) hush(f func()) {
	p.quiet++
	defer func() { p.quiet-- }()
	f()
}
