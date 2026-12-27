package script

import (
	"slices"

	"github.com/dop251/goja"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// syncNames puts the elements with an id, and forms, images, embeds and
// objects with a name, on the window as globals.
func (p *Page) syncNames() {
	p.namesStale = false
	var names []name
	seen := map[string]bool{}
	frames := 0
	add := func(k string, n *html.Node) {
		if k != "" && !seen[k] {
			seen[k] = true
			names = append(names, name{k, n})
		}
	}
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		for k := x.FirstChild; k != nil; k = k.NextSibling {
			if k.Type != html.ElementNode || k.DataAtom == atom.Template && k.Namespace == "" {
				continue
			}
			add(attrVal(k, "id"), k)
			if k.Namespace == "" {
				switch k.DataAtom {
				case atom.Iframe, atom.Frame:
					frames++
				case atom.Object:
					if f := p.docs.frames[k]; f != nil && f.doc != nil {
						frames++
					}
				}
				switch k.DataAtom {
				case atom.Form, atom.Img, atom.Embed, atom.Object:
					add(attrVal(k, "name"), k)
				}
			}
			walk(k)
		}
	}
	walk(p.doc.Root)
	if frames != p.frameCount {
		// The window's indices, see __frameCount.
		p.frameCount = frames
		if _, err := p.callable("__frameCount")(goja.Undefined(), p.vm.ToValue(frames)); err != nil {
			panic(err)
		}
	}
	if slices.Equal(names, p.names) {
		return
	}
	p.names = names
	keys, els := make([]any, len(names)), make([]any, len(names))
	for i, n := range names {
		keys[i], els[i] = n.key, p.wrap(n.n)
	}
	if p.named == nil {
		p.named = p.callable("__named")
	}
	if _, err := p.named(goja.Undefined(), p.vm.NewArray(keys...), p.vm.NewArray(els...)); err != nil {
		panic(err)
	}
}

// name is a global of an element.
type name struct {
	key string
	n   *html.Node
}
