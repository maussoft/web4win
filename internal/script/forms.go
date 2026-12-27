package script

import (
	"regexp"
	"sync"

	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The prelude keeps the states of form controls that are not in the tree
// (the selection, custom validity) and works out their validity, see
// forms.js; the values and checkedness that the renderer and the user see
// are kept by the engine. Go tells the prelude when the type of an input
// changes and asks it for the states that pseudo-classes match.

// formStateElement tells that the prelude may know states of n that
// pseudo-classes match.
func formStateElement(n *html.Node) bool {
	if n.Type != html.ElementNode || n.Namespace != "" {
		return false
	}
	switch n.DataAtom {
	case atom.Input, atom.Textarea, atom.Select, atom.Option, atom.Button, atom.Form, atom.Fieldset, atom.Output, atom.Object:
		return true
	}
	_, face := attrOf(n, engine.CEFormAttr)
	return face
}

func attrOf(n *html.Node, k string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == k && a.Namespace == "" {
			return a.Val, true
		}
	}
	return "", false
}

// formState asks the prelude whether n matches the pseudo-class name of a
// state of form controls, see engine.SelectorEnv.FormState.
func (p *Page) formState(n *html.Node, name string) (on, ok bool) {
	if p.closed || !formStateElement(n) {
		return false, false
	}
	if p.formStateFn == nil {
		p.formStateFn = p.callable("__formState")
	}
	v, err := p.formStateFn(goja.Undefined(), p.wrap(n), p.vm.ToValue(name))
	if err != nil {
		panic(err)
	}
	if goja.IsUndefined(v) || goja.IsNull(v) {
		return false, false
	}
	return v.ToBoolean(), true
}

// formAttr follows the change of attribute k in namespace ns of n from
// old, nil when it had none, for the states of form controls.
func (p *Page) formAttr(n *html.Node, k, ns string, old *string) {
	if p.closed || ns != "" || n.Namespace != "" {
		return
	}
	if n.DataAtom == atom.Option && k == "selected" {
		if p.optionFn == nil {
			p.optionFn = p.callable("__optionSelected")
		}
		if _, err := p.optionFn(goja.Undefined(), p.wrap(n)); err != nil {
			panic(err)
		}
		p.values = true
		return
	}
	if n.DataAtom != atom.Input {
		return
	}
	switch k {
	case "checked":
		p.formDoc(n).CheckedAttrChanged(n)
		p.values = true
	case "name", "form":
		p.formDoc(n).RadioGroupChanged(n)
	case "type":
		if p.inputTypeFn == nil {
			p.inputTypeFn = p.callable("__inputType")
		}
		o := goja.Null()
		if old != nil {
			o = p.vm.ToValue(*old)
		}
		if _, err := p.inputTypeFn(goja.Undefined(), p.wrap(n), o); err != nil {
			panic(err)
		}
		p.formDoc(n).RadioGroupChanged(n)
		p.values = true
	}
}

// formInserted follows the insertion of k in a tree: a checked radio
// button in it that became connected or got a form owner unchecks the
// others of its group, and a selected option in a select that allows one
// unselects the others.
func (p *Page) formInserted(k *html.Node) {
	connected := p.connected(k)
	// In reverse tree order: the last of the selected options wins.
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		for c := x.LastChild; c != nil; c = c.PrevSibling {
			walk(c)
		}
		if x.Type == html.ElementNode && x.Namespace == "" {
			switch x.DataAtom {
			case atom.Input:
				if connected || engine.FormOf(x) != nil {
					p.formDoc(x).RadioGroupChanged(x)
				}
			case atom.Option:
				p.formDoc(x).OptionInserted(x)
			}
		}
	}
	walk(k)
}

// patternCache holds the patterns of pattern attributes as Go compiles
// them, nil for those it cannot.
var (
	patternMu    sync.Mutex
	patternCache = map[string]*regexp.Regexp{}
)

// patternMatch matches v against the pattern attribute p, whole, in the
// linear time of Go's regular expressions, so that no pattern makes a
// page hang; ok is false when Go does not take the pattern, which the
// prelude then matches itself.
func patternMatch(p, v string) (match, ok bool) {
	patternMu.Lock()
	re, seen := patternCache[p]
	if !seen {
		re, _ = regexp.Compile(`^(?:` + p + `)$`)
		if len(patternCache) > 200 {
			clear(patternCache)
		}
		patternCache[p] = re
	}
	patternMu.Unlock()
	if re == nil {
		return false, false
	}
	return re.MatchString(v), true
}
