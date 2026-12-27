package script

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The CSS Object Model of the prelude keeps its rule objects in
// JavaScript; the parsing and serialization are those of package css,
// and the declaration blocks are css.Block values that scripts hold.

// installCSSOM adds what the style sheets of scripts need to __n.
func (p *Page) installCSSOM(n *goja.Object) {
	vm := p.vm
	str := func(c goja.FunctionCall, i int) string {
		a := c.Argument(i)
		if goja.IsUndefined(a) || goja.IsNull(a) {
			return ""
		}
		return a.String()
	}
	block := func(c goja.FunctionCall) *css.Block {
		b, _ := c.Argument(0).Export().(*css.Block)
		if b == nil {
			panic(vm.NewTypeError("not a declaration block"))
		}
		return b
	}
	strs := func(ss []string) goja.Value {
		out := make([]any, len(ss))
		for i, s := range ss {
			out[i] = s
		}
		return vm.NewArray(out...)
	}
	nsOf := func(v goja.Value) map[string]string {
		ns := map[string]string{}
		if o, ok := v.(*goja.Object); ok {
			for _, k := range o.Keys() {
				ns[k] = o.Get(k).String()
			}
		}
		return ns
	}
	var ruleObj func(r *css.OMRule) goja.Value
	ruleObj = func(r *css.OMRule) goja.Value {
		o := vm.NewObject()
		o.Set("type", r.Type)
		o.Set("prelude", r.Prelude)
		o.Set("media", strs(r.Media))
		o.Set("href", r.Href)
		o.Set("prefix", r.Prefix)
		o.Set("layer", r.Layer)
		o.Set("hasLayer", r.HasLayer)
		o.Set("supports", r.Supports)
		o.Set("names", strs(r.Names))
		o.Set("start", r.Start)
		o.Set("end", r.End)
		if r.Block != nil {
			o.Set("block", r.Block)
		} else {
			o.Set("block", goja.Null())
		}
		kids := make([]any, len(r.Rules))
		for i, k := range r.Rules {
			kids[i] = ruleObj(k)
		}
		o.Set("rules", vm.NewArray(kids...))
		return o
	}
	n.Set("cssParseSheet", func(c goja.FunctionCall) goja.Value {
		rules := css.ParseOMSheet(str(c, 0))
		out := make([]any, len(rules))
		for i, r := range rules {
			out[i] = ruleObj(r)
		}
		return vm.NewArray(out...)
	})
	n.Set("cssParseRule", func(c goja.FunctionCall) goja.Value {
		r, err := css.ParseOMRule(str(c, 0), int(c.Argument(1).ToInteger()), nsOf(c.Argument(2)))
		if err != nil {
			return goja.Null()
		}
		return ruleObj(r)
	})
	n.Set("cssSelectors", func(c goja.FunctionCall) goja.Value {
		s, ok := css.SerializeSelectors(str(c, 0), nsOf(c.Argument(1)), c.Argument(2).ToBoolean())
		if !ok {
			return goja.Null()
		}
		return vm.ToValue(s)
	})
	n.Set("cssMediaList", func(c goja.FunctionCall) goja.Value { return strs(css.SerializeMediaList(str(c, 0))) })
	n.Set("cssMediaQuery", func(c goja.FunctionCall) goja.Value {
		s, ok := css.SerializeMediaQuery(str(c, 0))
		if !ok {
			return goja.Null()
		}
		return vm.ToValue(s)
	})
	n.Set("cssKeyText", func(c goja.FunctionCall) goja.Value {
		s, ok := css.KeyText(str(c, 0))
		if !ok {
			return goja.Null()
		}
		return vm.ToValue(s)
	})
	n.Set("cssSupports", func(c goja.FunctionCall) goja.Value {
		if len(c.Arguments) >= 2 {
			prop := str(c, 0)
			if prop == "" || strings.TrimSpace(prop) != prop || strings.ContainsAny(prop, ":;(){}[]!") {
				return vm.ToValue(false)
			}
			return vm.ToValue(css.Supports("(" + prop + ": " + str(c, 1) + ")"))
		}
		cond := str(c, 0)
		return vm.ToValue(css.Supports(cond) || css.Supports("("+cond+")"))
	})
	n.Set("cssProperties", func(c goja.FunctionCall) goja.Value {
		seen := map[string]bool{}
		var out []string
		add := func(s string) {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
		for _, k := range engine.ComputedNames() {
			add(k)
		}
		for _, k := range css.ShorthandNames() {
			add(k)
		}
		for _, k := range css.PropertyNames() {
			add(k)
		}
		return strs(out)
	})
	n.Set("cssIsShorthand", func(c goja.FunctionCall) goja.Value { return vm.ToValue(css.IsShorthand(str(c, 0))) })
	n.Set("cssLonghands", func(c goja.FunctionCall) goja.Value { return strs(css.Longhands(str(c, 0))) })
	n.Set("cssShorthandValue", func(c goja.FunctionCall) goja.Value {
		var vals []string
		if o, ok := c.Argument(1).(*goja.Object); ok {
			for i := range int(o.Get("length").ToInteger()) {
				vals = append(vals, o.Get(strconv.Itoa(i)).String())
			}
		}
		v, _ := css.ShorthandValue(str(c, 0), vals)
		return vm.ToValue(v)
	})
	n.Set("cssBlock", func(c goja.FunctionCall) goja.Value {
		b := css.NewBlockOf(str(c, 0), int(c.Argument(1).ToInteger()))
		return vm.ToValue(b)
	})
	n.Set("cssBlockText", func(c goja.FunctionCall) goja.Value { return vm.ToValue(block(c).Text()) })
	n.Set("cssBlockSetText", func(c goja.FunctionCall) goja.Value {
		block(c).SetText(str(c, 1))
		return goja.Undefined()
	})
	n.Set("cssBlockLength", func(c goja.FunctionCall) goja.Value { return vm.ToValue(block(c).Len()) })
	n.Set("cssBlockItem", func(c goja.FunctionCall) goja.Value { return vm.ToValue(block(c).Item(int(c.Argument(1).ToInteger()))) })
	n.Set("cssBlockGet", func(c goja.FunctionCall) goja.Value { return vm.ToValue(block(c).Get(str(c, 1))) })
	n.Set("cssBlockPriority", func(c goja.FunctionCall) goja.Value { return vm.ToValue(block(c).Priority(str(c, 1))) })
	n.Set("cssBlockSet", func(c goja.FunctionCall) goja.Value {
		return vm.ToValue(block(c).Set(str(c, 1), str(c, 2), c.Argument(3).ToBoolean()))
	})
	n.Set("cssBlockRemove", func(c goja.FunctionCall) goja.Value {
		old, changed := block(c).Remove(str(c, 1))
		return vm.NewArray(old, changed)
	})
	// The text of the rules of the sheet of a <style> or <link> as
	// scripts changed them.
	n.Set("cssSheetChanged", func(c goja.FunctionCall) goja.Value {
		x := node(c.Argument(0))
		if x == nil {
			return goja.Undefined()
		}
		eng := p.formDoc(x)
		eng.SetSheetText(x, str(c, 1))
		p.sheetsChanged(eng)
		return goja.Undefined()
	})
	n.Set("cssSheetDisabled", func(c goja.FunctionCall) goja.Value {
		x := node(c.Argument(0))
		if x == nil {
			return goja.Undefined()
		}
		eng := p.formDoc(x)
		eng.SetSheetDisabled(x, c.Argument(1).ToBoolean())
		p.sheetsChanged(eng)
		return goja.Undefined()
	})
	n.Set("cssImportText", func(c goja.FunctionCall) goja.Value {
		x := node(c.Argument(0))
		if x == nil {
			return vm.ToValue("")
		}
		p.restyle()
		return vm.ToValue(p.formDoc(x).ImportText(x, str(c, 1)))
	})
	n.Set("cssAdopted", func(c goja.FunctionCall) goja.Value {
		x := node(c.Argument(0))
		if x == nil {
			return goja.Undefined()
		}
		var sheets []engine.AdoptedSheet
		if o, ok := c.Argument(1).(*goja.Object); ok {
			for i := range int(o.Get("length").ToInteger()) {
				s := o.Get(strconv.Itoa(i)).ToObject(vm)
				sheets = append(sheets, engine.AdoptedSheet{Text: s.Get("text").String(), Base: s.Get("base").String()})
			}
		}
		eng := p.formDoc(x)
		eng.SetAdopted(x, sheets)
		p.sheetsChanged(eng)
		return goja.Undefined()
	})
	n.Set("cssBlockKind", func(c goja.FunctionCall) goja.Value { return vm.ToValue(block(c).Kind()) })
	// The text of the sheet that a <link> loaded, null while it has none.
	n.Set("cssLinkText", func(c goja.FunctionCall) goja.Value {
		x := node(c.Argument(0))
		if x == nil {
			return goja.Null()
		}
		// The sheets of the document as its tree is now: the parser may
		// have put the <link> in since they were last looked at.
		p.restyle()
		text, ok := p.formDoc(x).SheetText(x)
		if !ok {
			return goja.Null()
		}
		return vm.ToValue(text)
	})
}

// styleLoads fires the load events of the <style> elements under n that
// have not had theirs, as their sheets are loaded with the page.
func (p *Page) styleLoads(n *html.Node) {
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && c.DataAtom == atom.Style && c.Namespace == "" {
				p.styleLoaded(c)
			}
			walk(c)
		}
	}
	walk(n)
}

// styleLoaded fires the load event of a <style> once, the style sheet of
// which has no imports to wait for.
func (p *Page) styleLoaded(n *html.Node) {
	if p.styleFired == nil {
		p.styleFired = map[*html.Node]bool{}
	}
	if p.styleFired[n] || !p.inDocument(n) {
		return
	}
	p.styleFired[n] = true
	p.Dispatch(n, "load", nil)
}

// sheetsChanged tells that the style sheets of eng changed.
func (p *Page) sheetsChanged(eng *engine.Document) {
	if eng == p.doc {
		p.sheets = true
		p.changed()
		return
	}
	eng.Changed(true)
}
