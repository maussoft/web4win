package script

import (
	"github.com/dop251/goja"
	"golang.org/x/net/html"
)

// The prelude keeps the MutationObservers and their records; once one
// observes, Go tells it of each change to the tree, before the change.

func (p *Page) installMutations(n *goja.Object) {
	n.Set("observeMutations", func(c goja.FunctionCall) goja.Value {
		p.observed = true
		return goja.Undefined()
	})
}

// noting tells whether the prelude wants to hear of changes.
func (p *Page) noting() bool { return p.observed && p.quiet == 0 && !p.closed }

// noteChildren tells of nodes added to or removed from parent, between
// prev and next.
func (p *Page) noteChildren(parent *html.Node, added, removed []*html.Node, prev, next *html.Node) {
	if !p.noting() || len(added) == 0 && len(removed) == 0 {
		return
	}
	p.note("childList", parent, p.nodes(added), p.nodes(removed), p.wrap(prev), p.wrap(next), goja.Null(), goja.Null())
}

// noteAttr tells of a change to attribute k of n, which had value old
// (nil when it had none).
func (p *Page) noteAttr(n *html.Node, k string, old *string) {
	if !p.noting() {
		return
	}
	o := goja.Null()
	if old != nil {
		o = p.vm.ToValue(*old)
	}
	p.note("attributes", n, p.vm.NewArray(), p.vm.NewArray(), goja.Null(), goja.Null(), p.vm.ToValue(k), o)
}

// noteData tells of a change to the text of n.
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

func (p *Page) note(typ string, target *html.Node, added, removed, prev, next, name, old goja.Value) {
	if p.mutated == nil {
		p.mutated = p.callable("__mutated")
	}
	if _, err := p.mutated(goja.Undefined(), p.vm.ToValue(typ), p.wrap(target), added, removed, prev, next, name, old); err != nil {
		panic(err)
	}
}

// hush runs f without telling of the single changes it makes; the caller
// tells of them together.
func (p *Page) hush(f func()) {
	p.quiet++
	defer func() { p.quiet-- }()
	f()
}
