package script

import (
	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/engine"
)

// installComputed adds what getComputedStyle needs: the computed values of
// the engine.
func (p *Page) installComputed(n *goja.Object) {
	vm := p.vm
	style := func(c goja.FunctionCall) *engine.ComputedStyle {
		x := node(c.Argument(0))
		if x == nil {
			return nil
		}
		p.restyle()
		pseudo := ""
		if a := c.Argument(1); !goja.IsUndefined(a) && !goja.IsNull(a) {
			pseudo = a.String()
		}
		return p.doc.ComputedStyle(x, pseudo)
	}
	n.Set("computed", func(c goja.FunctionCall) goja.Value {
		cs := style(c)
		if cs == nil {
			return goja.Null()
		}
		return vm.ToValue(cs.Value(c.Argument(2).String()))
	})
	// containsFixed tells that an element is the containing block of
	// fixed boxes, see engine.ComputedStyle.ContainsFixed.
	n.Set("containsFixed", func(c goja.FunctionCall) goja.Value {
		cs := style(c)
		return vm.ToValue(cs != nil && cs.ContainsFixed())
	})
	// zoom is the zoom of an element, its own factor.
	n.Set("zoom", func(c goja.FunctionCall) goja.Value {
		cs := style(c)
		if cs == nil {
			return vm.ToValue(1)
		}
		return vm.ToValue(cs.Zoom())
	})
	n.Set("computedNames", func(c goja.FunctionCall) goja.Value {
		cs := style(c)
		if cs == nil {
			return vm.NewArray()
		}
		var out []any
		for _, k := range engine.ComputedNames() {
			out = append(out, k)
		}
		for _, k := range cs.Vars() {
			out = append(out, k)
		}
		return vm.NewArray(out...)
	})
}

// restyle tells the document of the changes to its tree so far, so that
// its styles are those of the tree as it is now.
func (p *Page) restyle() {
	if p.dirty && !p.restyled {
		p.doc.Changed(p.sheets)
		p.sheets = false
		p.restyled = true
	}
}
