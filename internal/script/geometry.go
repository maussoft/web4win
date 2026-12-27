package script

import (
	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/net/html"
)

// installGeometry adds what the CSSOM View module of the prelude needs of
// the layout: the boxes of elements and what is at a point.
func (p *Page) installGeometry(n *goja.Object) {
	vm := p.vm
	rect := func(r engine.Rect) goja.Value { return vm.NewArray(r.X, r.Y, r.W, r.H) }
	sides := func(s [4]float64) goja.Value { return vm.NewArray(s[0], s[1], s[2], s[3]) }
	// box returns the boxes of an element, in CSS pixels in the viewport:
	// r around its fragments, f each fragment, w each fragment without
	// the transforms it is in, b and p its border and
	// padding widths, i whether it is an inline box, sw and sh the size of
	// its scrolling area; null when it has none.
	n.Set("box", func(c goja.FunctionCall) goja.Value {
		x := node(c.Argument(0))
		if x == nil || x.Type != html.ElementNode {
			return goja.Null()
		}
		if p.dirty || p.framesDirty {
			p.flush() // laid out first
		}
		bh, ok := p.host.(BoxHost)
		if !ok || p.subdocOf(x) != nil {
			r, ok := p.boxRect(x)
			if !ok {
				return goja.Null()
			}
			o := vm.NewObject()
			o.Set("r", rect(r))
			o.Set("f", vm.NewArray(rect(r)))
			o.Set("w", vm.NewArray(rect(r)))
			o.Set("b", sides([4]float64{}))
			o.Set("p", sides([4]float64{}))
			o.Set("i", false)
			o.Set("sw", r.W)
			o.Set("sh", r.H)
			return o
		}
		b, ok := bh.Box(x)
		if !ok {
			return goja.Null()
		}
		frags := make([]any, len(b.Frags))
		for i, f := range b.Frags {
			frags[i] = rect(f)
		}
		raw := make([]any, len(b.Raw))
		for i, f := range b.Raw {
			raw[i] = rect(f)
		}
		o := vm.NewObject()
		o.Set("r", rect(b.Rect))
		o.Set("f", vm.NewArray(frags...))
		o.Set("w", vm.NewArray(raw...))
		o.Set("b", sides(b.Border))
		o.Set("p", sides(b.Padding))
		o.Set("i", b.Inline)
		o.Set("sw", b.ScrollW)
		o.Set("sh", b.ScrollH)
		return o
	})
	// elementsAt returns the elements at a point of the viewport, the
	// topmost first.
	n.Set("elementsAt", func(c goja.FunctionCall) goja.Value {
		bh, ok := p.host.(BoxHost)
		if !ok {
			return vm.NewArray()
		}
		if p.dirty || p.framesDirty {
			p.flush()
		}
		var out []any
		for _, e := range bh.ElementsAt(c.Argument(0).ToFloat(), c.Argument(1).ToFloat()) {
			out = append(out, p.wrap(e))
		}
		return vm.NewArray(out...)
	})
	// pageSize returns the size of the page laid out, in CSS pixels.
	n.Set("pageSize", func(c goja.FunctionCall) goja.Value {
		if p.dirty || p.framesDirty {
			p.flush()
		}
		if bh, ok := p.host.(BoxHost); ok {
			w, h := bh.PageSize()
			return vm.NewArray(w, h)
		}
		w, h, _, _ := p.host.Viewport()
		return vm.NewArray(w, h)
	})
}

// boxRect returns the border box of element x in the viewport, in CSS
// pixels, laid out first.
func (p *Page) boxRect(x *html.Node) (engine.Rect, bool) {
	if p.dirty || p.framesDirty {
		p.flush()
	}
	if d := p.subdocOf(x); d != nil {
		if d.frame == nil || d.eng == nil || p.doc.FrameDocument(d.frame) != d.eng {
			return p.subRect(d, x)
		}
		// A frame that the page shows: its host knows.
		if x, y, w, h, ok := p.host.Rect(x); ok {
			return engine.Rect{X: x, Y: y, W: w, H: h}, true
		}
		return p.subRect(d, x)
	}
	x0, y0, w, h, ok := p.host.Rect(x)
	return engine.Rect{X: x0, Y: y0, W: w, H: h}, ok
}
