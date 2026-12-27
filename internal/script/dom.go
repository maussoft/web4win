package script

import (
	"encoding/base64"
	"fmt"
	"math"
	"runtime"
	"strings"
	"unicode/utf16"

	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/textenc"
	"github.com/maussoft/web4win/internal/weburl"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// install puts the functions of Go that the prelude builds the DOM with on
// the global object, as __n.
func (p *Page) install() {
	vm := p.vm
	n := vm.NewObject()
	set := func(name string, f func(c goja.FunctionCall) goja.Value) { n.Set(name, f) }
	str := func(c goja.FunctionCall, i int) string {
		a := c.Argument(i)
		if goja.IsUndefined(a) || goja.IsNull(a) {
			return ""
		}
		return a.String()
	}
	arg := func(c goja.FunctionCall, i int) *html.Node { return node(c.Argument(i)) }
	must := func(c goja.FunctionCall, i int) *html.Node {
		x := arg(c, i)
		if x == nil {
			panic(vm.NewTypeError("not a node"))
		}
		return x
	}
	wrap := p.wrap

	// The tree.
	set("doc", func(c goja.FunctionCall) goja.Value { return wrap(p.doc.Root) })
	set("parent", func(c goja.FunctionCall) goja.Value { return wrap(must(c, 0).Parent) })
	set("first", func(c goja.FunctionCall) goja.Value { return wrap(must(c, 0).FirstChild) })
	set("last", func(c goja.FunctionCall) goja.Value { return wrap(must(c, 0).LastChild) })
	set("next", func(c goja.FunctionCall) goja.Value { return wrap(must(c, 0).NextSibling) })
	set("prev", func(c goja.FunctionCall) goja.Value { return wrap(must(c, 0).PrevSibling) })
	set("children", func(c goja.FunctionCall) goja.Value {
		var out []any
		elems := c.Argument(1).ToBoolean()
		for k := must(c, 0).FirstChild; k != nil; k = k.NextSibling {
			if !elems || k.Type == html.ElementNode {
				out = append(out, wrap(k))
			}
		}
		return vm.NewArray(out...)
	})
	set("type", func(c goja.FunctionCall) goja.Value {
		switch must(c, 0).Type {
		case html.ElementNode:
			return vm.ToValue(1)
		case html.TextNode:
			if isCDATA(must(c, 0)) {
				return vm.ToValue(4)
			}
			return vm.ToValue(3)
		case html.CommentNode:
			if isPI(must(c, 0)) {
				return vm.ToValue(7)
			}
			return vm.ToValue(8)
		case html.DocumentNode:
			if p.isDocument(must(c, 0)) {
				return vm.ToValue(9)
			}
			return vm.ToValue(11) // a fragment
		case html.DoctypeNode:
			return vm.ToValue(10)
		}
		return vm.ToValue(0)
	})
	set("name", func(c goja.FunctionCall) goja.Value {
		if x := must(c, 0); isPI(x) {
			return vm.ToValue(piTarget(x))
		}
		return vm.ToValue(must(c, 0).Data)
	})
	set("ns", func(c goja.FunctionCall) goja.Value {
		if ns := elementNS(must(c, 0)); ns != "" {
			return vm.ToValue(ns)
		}
		return goja.Null()
	})
	set("data", func(c goja.FunctionCall) goja.Value { return vm.ToValue(must(c, 0).Data) })
	set("setData", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		if x.Type == html.TextNode || x.Type == html.CommentNode {
			p.replaceData(x, 0, -1, str(c, 1))
		}
		return goja.Undefined()
	})

	// Attributes.
	set("getAttr", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		if i := p.attrByName(x, str(c, 1)); i >= 0 {
			return vm.ToValue(x.Attr[i].Val)
		}
		return goja.Null()
	})
	set("setAttr", func(c goja.FunctionCall) goja.Value {
		x, k, v := must(c, 0), p.attrKey(must(c, 0), str(c, 1)), str(c, 2)
		if !validAttrName(k) || engine.InternalAttr(k) {
			panic(domError(vm, "InvalidCharacterError", "the name of the attribute is not valid"))
		}
		if i := p.attrByName(x, k); i >= 0 {
			p.setAttrAt(x, i, v)
			return goja.Undefined()
		}
		p.noteAttr(x, k, nil)
		keepIs(x, k, "")
		x.Attr = append(x.Attr, html.Attribute{Key: k, Val: v})
		p.attrChanged(x, k, "")
		p.ceAttr(x, k, "", nil)
		return goja.Undefined()
	})
	set("removeAttr", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		if i := p.attrByName(x, str(c, 1)); i >= 0 {
			p.removeAttrAt(x, i)
		}
		return goja.Undefined()
	})
	// The attributes with a namespace: a null namespace is "".
	set("getAttrNS", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		if i := attrByNS(x, str(c, 1), str(c, 2)); i >= 0 {
			return vm.ToValue(x.Attr[i].Val)
		}
		return goja.Null()
	})
	set("setAttrNS", func(c goja.FunctionCall) goja.Value {
		// The namespace, qualified name and value; the name is checked
		// unless a fourth argument is true, when the name is the local
		// name and a fifth argument the prefix, as of an Attr.
		x, uri, qname, v := must(c, 0), str(c, 1), str(c, 2), str(c, 3)
		var ns *string
		if uri != "" {
			ns = &uri
		}
		prefix, local := qname, qname
		if c.Argument(4).ToBoolean() {
			prefix = str(c, 5)
		} else {
			prefix, local = qualifiedName(vm, ns, qname, true)
		}
		if engine.InternalAttr(local) {
			panic(domError(vm, "InvalidCharacterError", "the name of the attribute is not valid"))
		}
		if i := attrByNS(x, uri, local); i >= 0 {
			if c.Argument(4).ToBoolean() {
				x.Attr[i].Namespace = attrNamespace(uri, prefix) // an Attr replaces it
			}
			p.setAttrAt(x, i, v)
			return goja.Undefined()
		}
		p.noteAttrNS(x, local, uri, nil)
		keepIs(x, local, uri)
		x.Attr = append(x.Attr, html.Attribute{Namespace: attrNamespace(uri, prefix), Key: local, Val: v})
		p.attrChanged(x, local, uri)
		p.ceAttr(x, local, uri, nil)
		return goja.Undefined()
	})
	set("removeAttrNS", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		if i := attrByNS(x, str(c, 1), str(c, 2)); i >= 0 {
			p.removeAttrAt(x, i)
		}
		return goja.Undefined()
	})
	set("attrs", func(c goja.FunctionCall) goja.Value {
		// [qualified name, value, namespace, prefix, local name] of
		// each attribute.
		var out []any
		null := func(s string) goja.Value {
			if s == "" {
				return goja.Null()
			}
			return vm.ToValue(s)
		}
		for _, a := range must(c, 0).Attr {
			if !engine.InternalAttr(a.Key) {
				uri, prefix := attrNS(a)
				out = append(out, vm.NewArray(attrQName(a), a.Val, null(uri), null(prefix), a.Key))
			}
		}
		return vm.NewArray(out...)
	})

	// Making and moving nodes.
	set("create", func(c goja.FunctionCall) goja.Value {
		name, ns := str(c, 0), str(c, 1)
		if !validElementName(name) {
			panic(domError(vm, "InvalidCharacterError", "'"+name+"' is not a valid name"))
		}
		e := &html.Node{Type: html.ElementNode}
		switch ns {
		case "http://www.w3.org/2000/svg":
			e.Namespace, e.Data = "svg", name
		case "http://www.w3.org/1998/Math/MathML":
			e.Namespace, e.Data = "math", name
		case "":
			// In an HTML document.
			e.Data = asciiLower(name)
			e.DataAtom = atom.Lookup([]byte(e.Data))
		case "http://www.w3.org/1999/xhtml":
			// In an XHTML document, which keeps the case.
			e.Data = name
			e.DataAtom = atom.Lookup([]byte(e.Data))
		case "null":
			e.Namespace, e.Data = "-", name // no namespace
		default:
			e.Namespace, e.Data = ns, name
		}
		return wrap(e)
	})
	set("createNS", func(c goja.FunctionCall) goja.Value {
		// createElementNS: the name keeps its prefix and its case.
		var ns *string
		if v := c.Argument(0); !goja.IsNull(v) && !goja.IsUndefined(v) && v.String() != "" {
			s := v.String()
			ns = &s
		}
		name := str(c, 1)
		qualifiedName(vm, ns, name, false)
		e := &html.Node{Type: html.ElementNode, Data: name, Namespace: noNamespace}
		if ns != nil {
			switch *ns {
			case nsXHTML:
				e.Namespace, e.DataAtom = "", atom.Lookup([]byte(name))
				if strings.IndexByte(name, ':') >= 0 {
					// With a prefix: the namespace in full tells it from an
					// HTML element whose name has a colon.
					e.Namespace, e.DataAtom = nsXHTML, 0
				}
			case "http://www.w3.org/2000/svg":
				e.Namespace = "svg"
			case "http://www.w3.org/1998/Math/MathML":
				e.Namespace = "math"
			default:
				e.Namespace = *ns
			}
		}
		return wrap(e)
	})
	set("qname", func(c goja.FunctionCall) goja.Value {
		// Checks a namespace and a qualified name; returns the prefix and
		// the local name.
		var ns *string
		if v := c.Argument(0); !goja.IsNull(v) && !goja.IsUndefined(v) && v.String() != "" {
			s := v.String()
			ns = &s
		}
		prefix, local := qualifiedName(vm, ns, str(c, 1), c.Argument(2).ToBoolean())
		if prefix == "" {
			return vm.NewArray(goja.Null(), local)
		}
		return vm.NewArray(prefix, local)
	})
	set("createText", func(c goja.FunctionCall) goja.Value {
		return wrap(&html.Node{Type: html.TextNode, Data: str(c, 0)})
	})
	set("createComment", func(c goja.FunctionCall) goja.Value {
		return wrap(&html.Node{Type: html.CommentNode, Data: str(c, 0)})
	})
	set("createFragment", func(c goja.FunctionCall) goja.Value {
		return wrap(&html.Node{Type: html.DocumentNode, Data: "#fragment"})
	})
	set("insert", func(c goja.FunctionCall) goja.Value {
		parent, x, before := must(c, 0), must(c, 1), arg(c, 2)
		p.insert(parent, x, before)
		return c.Argument(1)
	})
	set("remove", func(c goja.FunctionCall) goja.Value {
		p.detach(must(c, 0))
		return goja.Undefined()
	})
	set("replace", func(c goja.FunctionCall) goja.Value {
		p.replace(must(c, 0), must(c, 1), must(c, 2))
		return c.Argument(2)
	})
	set("replaceAll", func(c goja.FunctionCall) goja.Value {
		p.replaceAll(must(c, 0), arg(c, 1))
		return goja.Undefined()
	})
	set("clone", func(c goja.FunctionCall) goja.Value {
		x := cloneNode(must(c, 0), c.Argument(1).ToBoolean())
		p.copyStarted(must(c, 0), x)
		if src := must(c, 0); p.isDocument(src) {
			// A document: a new one of the same URL and content type.
			x.Data = ""
			u, ctype := p.doc.URL, "text/html"
			if d := p.docs.info[src]; d != nil {
				u, ctype = d.url, d.ctype
			}
			p.newSubdoc(x, u, ctype)
			return wrap(x)
		}
		if d := p.docOf(must(c, 0)); d != p.doc.Root {
			p.setOwner(x, d)
		}
		return wrap(x)
	})
	set("contains", func(c goja.FunctionCall) goja.Value {
		a, b := must(c, 0), arg(c, 1)
		for ; b != nil; b = b.Parent {
			if a == b {
				return vm.ToValue(true)
			}
		}
		return vm.ToValue(false)
	})
	set("hasPrefix", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		return vm.ToValue(x.Namespace != "" && x.Namespace != noNamespace && strings.IndexByte(x.Data, ':') > 0)
	})
	set("inDoc", func(c goja.FunctionCall) goja.Value { return vm.ToValue(p.connected(must(c, 0))) })

	// Text and markup.
	set("text", func(c goja.FunctionCall) goja.Value { return vm.ToValue(textContent(must(c, 0))) })
	set("childText", func(c goja.FunctionCall) goja.Value { return vm.ToValue(childText(must(c, 0))) })
	set("lowerImports", func(c goja.FunctionCall) goja.Value { return vm.ToValue(p.lowerImports(str(c, 0))) })
	set("moving", func(c goja.FunctionCall) goja.Value {
		p.moving += int(c.Argument(0).ToInteger())
		return goja.Undefined()
	})
	// The async of a script element: its force async flag or attribute.
	set("scriptAsync", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		return vm.ToValue(!p.notForceAsync[x] || hasAttr(x, "async"))
	})
	set("setScriptAsync", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		p.setForceAsync(x, false)
		el := p.wrap(x).ToObject(vm)
		name := "removeAttribute"
		if c.Argument(1).ToBoolean() {
			name = "setAttribute"
		}
		f, _ := goja.AssertFunction(el.Get(name))
		if _, err := f(el, vm.ToValue("async"), vm.ToValue("")); err != nil {
			panic(err)
		}
		return goja.Undefined()
	})
	set("setText", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		if x.Type == html.TextNode || x.Type == html.CommentNode {
			p.replaceData(x, 0, -1, str(c, 1))
			return goja.Undefined()
		}
		p.sheetChanged(x, true)
		var added []*html.Node
		if s := str(c, 1); s != "" {
			added = []*html.Node{{Type: html.TextNode, Data: s}}
		}
		p.replaceChildren(x, added)
		p.changedNode(x)
		p.childrenChanged(x)
		return goja.Undefined()
	})
	set("innerHTML", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		if p.xmlDoc(x) {
			s, err := p.serializeXML(x, true, true)
			if err != nil {
				panic(domError(vm, "InvalidStateError", err.Error()))
			}
			return vm.ToValue(s)
		}
		var b strings.Builder
		p.serializeHTML(&b, x, p.scripting(x))
		return vm.ToValue(b.String())
	})
	set("outerHTML", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		if p.xmlDoc(x) {
			s, err := p.serializeXML(x, true, false)
			if err != nil {
				panic(domError(vm, "InvalidStateError", err.Error()))
			}
			return vm.ToValue(s)
		}
		var b strings.Builder
		p.serializeHTMLNode(&b, x, p.scripting(x))
		return vm.ToValue(b.String())
	})
	set("serializeXML", func(c goja.FunctionCall) goja.Value {
		s, _ := p.serializeXML(must(c, 0), false, false)
		return vm.ToValue(s)
	})
	// fragment parses markup for the methods that take it, or throws.
	parseMarkup := func(s string, ctx *html.Node) []*html.Node {
		kids, err := p.fragment(s, ctx)
		if err != nil {
			panic(domError(vm, "SyntaxError", "the markup is not well-formed: "+err.Error()))
		}
		return kids
	}
	set("setInnerHTML", func(c goja.FunctionCall) goja.Value {
		// It returns the nodes parsed, but for the content of a template.
		x := must(c, 0)
		kids := parseMarkup(str(c, 1), x)
		t := p.templateContent(x)
		if t != nil {
			x = t
		}
		p.sheetChanged(x, true)
		p.replaceChildren(x, kids)
		p.changedNode(x)
		p.adopted(kids)
		if t != nil {
			return vm.NewArray()
		}
		return p.nodes(kids)
	})
	set("setOuterHTML", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		parent := x.Parent
		if parent == nil {
			return goja.Undefined()
		}
		if p.isDocument(parent) {
			panic(domError(vm, "NoModificationAllowedError", "the root element cannot be replaced"))
		}
		f := &html.Node{Type: html.DocumentNode, Data: "#fragment"}
		kids := parseMarkup(str(c, 1), parent)
		for _, k := range kids {
			f.AppendChild(k)
		}
		p.replace(parent, f, x)
		return p.nodes(kids)
	})
	// markupFragment parses markup in a context element into a fragment of
	// the document of of. Its scripts run once connected with runScripts,
	// but for one left open at the end.
	markupFragment := func(ctx, of *html.Node, s string, runScripts bool) goja.Value {
		kids := parseMarkup(s, ctx)
		if p.xmlDoc(ctx) {
			kids = stripDocumentElements(kids)
			if runScripts {
				p.markStarted(kids, false)
			}
		} else if runScripts {
			x := unclosedScript(s, kids)
			p.markStarted(kids, false)
			if x != nil {
				p.started[x] = true
			}
		}
		f := &html.Node{Type: html.DocumentNode, Data: "#fragment"}
		for _, k := range kids {
			f.AppendChild(k)
		}
		if d := p.docOf(of); d != p.doc.Root {
			p.setOwner(f, d)
		}
		return wrap(f)
	}
	set("contextualFragment", func(c goja.FunctionCall) goja.Value {
		// createContextualFragment: in the context of an element, the
		// parent of other nodes, or a body.
		ctx := must(c, 0)
		if ctx.Type != html.ElementNode {
			ctx = ctx.Parent
		}
		return markupFragment(p.adjacentContext(ctx, must(c, 0)), must(c, 0), str(c, 1), true)
	})
	set("htmlFragment", func(c goja.FunctionCall) goja.Value {
		// The methods that take HTML: markup parsed in the context of an
		// element.
		return markupFragment(must(c, 0), must(c, 0), str(c, 1), c.Argument(2).ToBoolean())
	})
	set("insertHTML", func(c goja.FunctionCall) goja.Value {
		x, where := must(c, 0), asciiLower(str(c, 1))
		switch where {
		case "beforebegin", "afterbegin", "beforeend", "afterend":
		default:
			panic(domError(vm, "SyntaxError", "insertAdjacentHTML takes beforebegin, afterbegin, beforeend or afterend"))
		}
		ctx := x
		if where == "beforebegin" || where == "afterend" {
			ctx = x.Parent
			if ctx == nil || p.isDocument(ctx) {
				panic(domError(vm, "NoModificationAllowedError", "the element has no parent"))
			}
		}
		kids := parseMarkup(str(c, 2), p.adjacentContext(ctx, x))
		var prev, next *html.Node
		switch where {
		case "beforebegin":
			prev, next = x.PrevSibling, x
		case "afterbegin":
			next = x.FirstChild
		case "beforeend":
			prev = x.LastChild
		case "afterend":
			prev, next = x, x.NextSibling
		}
		p.hush(func() {
			for _, k := range kids {
				switch where {
				case "beforebegin":
					p.insertChild(x.Parent, k, x)
				case "afterbegin":
					p.insertChild(x, k, x.FirstChild)
				case "beforeend":
					p.insertChild(x, k, nil)
				case "afterend":
					p.insertChild(x.Parent, k, x.NextSibling)
				}
			}
			// insertAdjacentHTML keeps their order: afterbegin and afterend
			// insert each before the next one's place, so go again in order.
			if where == "afterbegin" || where == "afterend" {
				for i := len(kids) - 1; i > 0; i-- {
					p.removeChild(kids[i])
				}
				for i := 1; i < len(kids); i++ {
					p.insertChild(kids[i-1].Parent, kids[i], kids[i-1].NextSibling)
				}
			}
		})
		if len(kids) > 0 {
			p.noteChildren(kids[0].Parent, kids, nil, prev, next)
		}
		for _, k := range kids {
			p.sheetChanged(k, true)
		}
		p.changedNode(ctx)
		p.adopted(kids)
		return p.nodes(kids)
	})
	set("templateHost", func(c goja.FunctionCall) goja.Value {
		// The template whose content a fragment is, or null.
		f := must(c, 0)
		for t, content := range p.contents {
			if content == f {
				return wrap(t)
			}
		}
		return goja.Null()
	})
	set("templateContent", func(c goja.FunctionCall) goja.Value {
		return wrap(p.templateContent(must(c, 0)))
	})

	// Finding elements.
	set("query", func(c goja.FunctionCall) goja.Value {
		limit := 0
		if c.Argument(2).ToBoolean() {
			limit = 1
		}
		found, err := engine.QuerySelectorAll(must(c, 0), str(c, 1), limit, p.selectorEnv(must(c, 0)))
		if err != nil {
			panic(domError(vm, "SyntaxError", "'"+str(c, 1)+"' is not a valid selector"))
		}
		if limit == 1 {
			if len(found) == 0 {
				return goja.Null()
			}
			return wrap(found[0])
		}
		out := make([]any, len(found))
		for i, f := range found {
			out[i] = wrap(f)
		}
		return vm.NewArray(out...)
	})
	set("closest", func(c goja.FunctionCall) goja.Value {
		found, err := engine.Closest(must(c, 0), str(c, 1), p.selectorEnv(must(c, 0)))
		if err != nil {
			panic(domError(vm, "SyntaxError", "'"+str(c, 1)+"' is not a valid selector"))
		}
		if found == nil {
			return goja.Null()
		}
		return wrap(found)
	})
	set("matches", func(c goja.FunctionCall) goja.Value {
		ok, err := engine.MatchesSelector(must(c, 0), str(c, 1), p.selectorEnv(must(c, 0)))
		if err != nil {
			panic(domError(vm, "SyntaxError", "'"+str(c, 1)+"' is not a valid selector"))
		}
		return vm.ToValue(ok)
	})
	set("byId", func(c goja.FunctionCall) goja.Value {
		id := str(c, 1)
		var found *html.Node
		var walk func(x *html.Node) bool
		walk = func(x *html.Node) bool {
			for k := x.FirstChild; k != nil; k = k.NextSibling {
				if k.Type == html.ElementNode {
					for _, a := range k.Attr {
						if a.Key == "id" && a.Namespace == "" && a.Val == id {
							found = k
							return true
						}
					}
					if walk(k) {
						return true
					}
				}
			}
			return false
		}
		if id != "" {
			walk(must(c, 0))
		}
		return wrap(found)
	})
	set("elements", func(c goja.FunctionCall) goja.Value {
		// The elements below a node with a qualified name, "*" for all,
		// or the given classes. HTML elements in an HTML document match
		// the name in lowercase.
		x, tag, classes, quirks := must(c, 0), str(c, 1), asciiFields(str(c, 2)), c.Argument(3).ToBoolean()
		lower := asciiLower(tag)
		htmlDoc := !p.xmlDoc(x)
		var out []any
		var walk func(x *html.Node)
		walk = func(x *html.Node) {
			for k := x.FirstChild; k != nil; k = k.NextSibling {
				if k.Type != html.ElementNode {
					continue
				}
				match := tag == "*" || k.Data == tag
				if htmlDoc && (k.Namespace == "" || k.Namespace == nsXHTML) {
					match = tag == "*" || k.Data == lower
				}
				if match && hasClasses(k, classes, quirks) {
					out = append(out, wrap(k))
				}
				walk(k)
			}
		}
		walk(x)
		return vm.NewArray(out...)
	})
	set("elementsNS", func(c goja.FunctionCall) goja.Value {
		// The elements below a node with a namespace and local name,
		// either "*" for any; a null namespace is "".
		x, ns, local := must(c, 0), str(c, 1), str(c, 2)
		var out []any
		var walk func(x *html.Node)
		walk = func(x *html.Node) {
			for k := x.FirstChild; k != nil; k = k.NextSibling {
				if k.Type != html.ElementNode {
					continue
				}
				kl := k.Data
				if i := strings.IndexByte(kl, ':'); i > 0 && k.Namespace != "" && k.Namespace != noNamespace {
					kl = kl[i+1:]
				}
				if (ns == "*" || elementNS(k) == ns) && (local == "*" || kl == local) {
					out = append(out, wrap(k))
				}
				walk(k)
			}
		}
		walk(x)
		return vm.NewArray(out...)
	})

	// Forms.
	set("value", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		if x.DataAtom == atom.Select {
			for _, o := range p.formDoc(x).Options(x) {
				if o.Selected {
					return vm.ToValue(o.Value)
				}
			}
			return vm.ToValue("")
		}
		return vm.ToValue(p.formDoc(x).InputValue(x))
	})
	set("setValue", func(c goja.FunctionCall) goja.Value {
		x, v := must(c, 0), str(c, 1)
		if x.DataAtom == atom.Select {
			idx := -1
			for i, o := range engine.SelectOptions(x) {
				if o.Value == v {
					idx = i
					break
				}
			}
			p.formDoc(x).SelectOption(x, idx)
			p.changedNode(x)
		} else {
			p.formDoc(x).SetValue(x, v)
		}
		p.values = true
		p.changedNode(x)
		return goja.Undefined()
	})
	set("patternMatch", func(c goja.FunctionCall) goja.Value {
		m, ok := patternMatch(str(c, 0), str(c, 1))
		if !ok {
			return goja.Null()
		}
		return vm.ToValue(m)
	})
	set("formEncoding", func(c goja.FunctionCall) goja.Value {
		return vm.ToValue(p.formDoc(must(c, 0)).FormEncoding(must(c, 0)))
	})
	set("valueDirty", func(c goja.FunctionCall) goja.Value {
		return vm.ToValue(p.formDoc(must(c, 0)).ValueIsDirty(must(c, 0)))
	})
	set("clearValue", func(c goja.FunctionCall) goja.Value {
		p.formDoc(must(c, 0)).ClearValue(must(c, 0))
		p.values = true
		p.changedNode(must(c, 0))
		return goja.Undefined()
	})
	set("checkedDirty", func(c goja.FunctionCall) goja.Value {
		return vm.ToValue(p.formDoc(must(c, 0)).CheckedIsDirty(must(c, 0)))
	})
	set("clearChecked", func(c goja.FunctionCall) goja.Value {
		p.formDoc(must(c, 0)).ClearChecked(must(c, 0))
		p.values = true
		p.changedNode(must(c, 0))
		return goja.Undefined()
	})
	set("setCheckedness", func(c goja.FunctionCall) goja.Value {
		// The checkedness without the dirty checkedness flag, as cloning
		// copies it.
		p.formDoc(must(c, 0)).SetCheckedness(must(c, 0), c.Argument(1).ToBoolean())
		p.values = true
		p.changedNode(must(c, 0))
		return goja.Undefined()
	})
	set("optSelected", func(c goja.FunctionCall) goja.Value {
		return vm.ToValue(p.formDoc(must(c, 0)).OptionSelected(must(c, 0)))
	})
	set("setOptSelected", func(c goja.FunctionCall) goja.Value {
		p.formDoc(must(c, 0)).SetOptionSelected(must(c, 0), c.Argument(1).ToBoolean())
		p.values = true
		p.changedNode(must(c, 0))
		return goja.Undefined()
	})
	set("checked", func(c goja.FunctionCall) goja.Value { return vm.ToValue(p.formDoc(must(c, 0)).IsChecked(must(c, 0))) })
	set("setChecked", func(c goja.FunctionCall) goja.Value {
		p.formDoc(must(c, 0)).SetChecked(must(c, 0), c.Argument(1).ToBoolean())
		p.values = true
		p.changedNode(must(c, 0))
		return goja.Undefined()
	})
	set("selectedIndex", func(c goja.FunctionCall) goja.Value {
		for i, o := range p.formDoc(must(c, 0)).Options(must(c, 0)) {
			if o.Selected {
				return vm.ToValue(i)
			}
		}
		return vm.ToValue(-1)
	})
	set("setSelectedIndex", func(c goja.FunctionCall) goja.Value {
		p.formDoc(must(c, 0)).SelectOption(must(c, 0), int(c.Argument(1).ToInteger()))
		p.values = true
		p.changedNode(must(c, 0))
		return goja.Undefined()
	})
	set("options", func(c goja.FunctionCall) goja.Value {
		var out []any
		for _, o := range engine.SelectOptions(must(c, 0)) {
			out = append(out, wrap(o.Node))
		}
		return vm.NewArray(out...)
	})
	set("submit", func(c goja.FunctionCall) goja.Value {
		// The form, its submitter and the entry list that the prelude
		// made, as pairs of strings.
		form, submitter := must(c, 0), arg(c, 1)
		// A file is [name, file name, type, bytes as a string of
		// Latin-1].
		var entries []engine.FormEntry
		if v := c.Argument(2); !goja.IsUndefined(v) && !goja.IsNull(v) {
			entries = []engine.FormEntry{}
			for _, e := range v.Export().([]any) {
				kv := e.([]any)
				fe := engine.FormEntry{Name: fmt.Sprint(kv[0]), Value: fmt.Sprint(kv[1])}
				if len(kv) == 4 {
					fe.File, fe.Type = true, fmt.Sprint(kv[2])
					for _, r := range fmt.Sprint(kv[3]) {
						fe.Data = append(fe.Data, byte(r))
					}
				}
				entries = append(entries, fe)
			}
		}
		d := p.formDoc(form)
		if el := p.formTarget(form, submitter); el != nil {
			// A frame of the page loads what the form sends with GET.
			d.SetEntries(form, entries)
			if s := d.Submit(form, submitter); s != nil {
				if s.Method == "GET" {
					p.navigateFrame(el, s.URL)
				} else {
					p.postFrame(el, fetch.Request{URL: s.URL, Method: s.Method, Body: s.Body, ContentType: s.ContentType})
				}
				return goja.Undefined()
			}
		}
		d.SetEntries(form, entries)
		p.host.Submit(form, submitter)
		return goja.Undefined()
	})
	set("reset", func(c goja.FunctionCall) goja.Value {
		p.formDoc(must(c, 0)).ResetForm(must(c, 0))
		p.values = true
		p.changed()
		return goja.Undefined()
	})
	set("focus", func(c goja.FunctionCall) goja.Value {
		p.host.Focus(arg(c, 0))
		return goja.Undefined()
	})

	// Where things are.
	set("rect", func(c goja.FunctionCall) goja.Value {
		r, ok := p.boxRect(must(c, 0))
		if !ok {
			return goja.Null()
		}
		return vm.NewArray(r.X, r.Y, r.W, r.H)
	})
	set("viewport", func(c goja.FunctionCall) goja.Value {
		w, h, sx, sy := p.host.Viewport()
		return vm.NewArray(w, h, sx, sy)
	})
	set("scrollTo", func(c goja.FunctionCall) goja.Value {
		x, y := c.Argument(0).ToFloat(), c.Argument(1).ToFloat()
		if math.IsNaN(x) {
			x = 0
		}
		if math.IsNaN(y) {
			y = 0
		}
		p.host.ScrollTo(x, y)
		return goja.Undefined()
	})
	set("boxScroll", func(c goja.FunctionCall) goja.Value {
		sh, ok := p.host.(ScrollHost)
		if !ok {
			return goja.Null()
		}
		if p.dirty || p.framesDirty {
			p.flush()
		}
		b, ok := sh.BoxScroll(must(c, 0))
		if !ok {
			return goja.Null()
		}
		return vm.NewArray(b.X, b.Y, b.MinX, b.MinY, b.MaxX, b.MaxY, b.W, b.H)
	})
	set("scrollBox", func(c goja.FunctionCall) goja.Value {
		if sh, ok := p.host.(ScrollHost); ok {
			x, y := c.Argument(1).ToFloat(), c.Argument(2).ToFloat()
			if math.IsNaN(x) {
				x = 0
			}
			if math.IsNaN(y) {
				y = 0
			}
			if p.dirty || p.framesDirty {
				p.flush()
			}
			sh.ScrollBox(must(c, 0), x, y)
		}
		return goja.Undefined()
	})
	set("scrollIntoView", func(c goja.FunctionCall) goja.Value {
		if sh, ok := p.host.(ScrollHost); ok {
			if p.dirty || p.framesDirty {
				p.flush()
			}
			sh.ScrollIntoView(must(c, 0), c.Argument(1).ToBoolean())
		}
		return goja.Undefined()
	})
	set("matchMedia", func(c goja.FunctionCall) goja.Value {
		w, h, _, _ := p.host.Viewport()
		if len(c.Arguments) >= 3 {
			// The viewport of a frame.
			w, h = c.Argument(1).ToFloat(), c.Argument(2).ToFloat()
		}
		return vm.ToValue(css.MatchMedia(str(c, 0), css.MediaEnv{Width: w, Height: h}))
	})

	// The page.
	set("url", func(c goja.FunctionCall) goja.Value { return vm.ToValue(p.doc.URL) })
	set("baseURL", func(c goja.FunctionCall) goja.Value {
		if x := node(c.Argument(0)); x != nil {
			return vm.ToValue(p.baseURLOf(x))
		}
		return vm.ToValue(p.baseURL())
	})
	set("resolve", func(c goja.FunctionCall) goja.Value {
		// Relative to the base URL of the document, with the query in its
		// encoding, or to a base given, in UTF-8 as the URL API does.
		base, enc := p.baseURL(), p.queryEncoder()
		if !goja.IsUndefined(c.Argument(1)) {
			base, enc = str(c, 1), nil
		}
		b, err := weburl.Parse(base, nil)
		if err != nil {
			return goja.Null()
		}
		u, err := weburl.ParseEncoding(str(c, 0), b, enc)
		if err != nil {
			return goja.Null()
		}
		return vm.ToValue(u.String())
	})
	// resolveIn resolves a URL in the document of a node, against its
	// base URL and with the query in its encoding.
	set("resolveIn", func(c goja.FunctionCall) goja.Value {
		base, enc := p.docEnv(must(c, 0))
		b, err := weburl.Parse(base, nil)
		if err != nil {
			return goja.Null()
		}
		u, err := weburl.ParseEncoding(str(c, 1), b, textenc.NewEncoder(enc))
		if err != nil {
			return goja.Null()
		}
		return vm.ToValue(u.String())
	})
	set("charset", func(c goja.FunctionCall) goja.Value {
		_, enc := p.docEnv(must(c, 0))
		return vm.ToValue(enc)
	})
	urlParts := func(u *weburl.URL) goja.Value {
		return object(vm, map[string]any{
			"href": u.String(), "protocol": u.Scheme + ":", "host": u.HostPort(), "hostname": u.Host, "port": u.PortString(),
			"pathname": u.Pathname(), "search": u.Search(), "hash": u.Hash(), "username": u.Username, "password": u.Password,
			"origin": u.Origin(), "query": u.Query,
		})
	}
	// parseURL parses a URL, relative to a base URL if one is given, and
	// returns its parts.
	set("parseURL", func(c goja.FunctionCall) goja.Value {
		var base *weburl.URL
		if !goja.IsUndefined(c.Argument(1)) {
			b, err := weburl.Parse(str(c, 1), nil)
			if err != nil {
				return goja.Null()
			}
			base = b
		}
		u, err := weburl.Parse(str(c, 0), base)
		if err != nil {
			return goja.Null()
		}
		return urlParts(u)
	})
	// urlSet changes a part of a URL as the setter of the URL API by its
	// name does, and returns the parts of the URL then.
	set("urlSet", func(c goja.FunctionCall) goja.Value {
		u, err := weburl.Parse(str(c, 0), nil)
		if err != nil {
			return goja.Null()
		}
		u.Set(str(c, 1), str(c, 2))
		return urlParts(u)
	})
	set("percentDecode", func(c goja.FunctionCall) goja.Value {
		return vm.ToValue(weburl.PercentDecode(str(c, 0)))
	})
	set("parseForm", func(c goja.FunctionCall) goja.Value {
		var out []any
		for _, kv := range weburl.ParseForm(str(c, 0)) {
			out = append(out, []any{kv[0], kv[1]})
		}
		return vm.ToValue(out)
	})
	set("serializeForm", func(c goja.FunctionCall) goja.Value {
		var pairs [][2]string
		if o := c.Argument(0).ToObject(vm); o != nil {
			for _, x := range o.Export().([]any) {
				kv := x.([]any)
				pairs = append(pairs, [2]string{fmt.Sprint(kv[0]), fmt.Sprint(kv[1])})
			}
		}
		return vm.ToValue(weburl.SerializeForm(pairs, nil))
	})
	set("navigate", func(c goja.FunctionCall) goja.Value {
		p.host.Navigate(str(c, 0), c.Argument(1).ToBoolean())
		return goja.Undefined()
	})
	set("open", func(c goja.FunctionCall) goja.Value {
		p.host.Open(str(c, 0))
		return goja.Undefined()
	})
	set("reload", func(c goja.FunctionCall) goja.Value {
		p.host.Reload()
		return goja.Undefined()
	})
	set("go", func(c goja.FunctionCall) goja.Value {
		p.host.Go(int(c.Argument(0).ToInteger()))
		return goja.Undefined()
	})
	set("setURL", func(c goja.FunctionCall) goja.Value {
		p.host.SetURL(str(c, 0))
		p.doc.URL = str(c, 0)
		return goja.Undefined()
	})
	set("alert", func(c goja.FunctionCall) goja.Value {
		p.modal(func() { p.host.Alert(str(c, 0)) })
		return goja.Undefined()
	})
	set("confirm", func(c goja.FunctionCall) goja.Value {
		ok := false
		p.modal(func() { ok = p.host.Confirm(str(c, 0)) })
		return vm.ToValue(ok)
	})
	set("prompt", func(c goja.FunctionCall) goja.Value {
		var v string
		ok := false
		p.modal(func() { v, ok = p.host.Prompt(str(c, 0), str(c, 1)) })
		if !ok {
			return goja.Null()
		}
		return vm.ToValue(v)
	})
	set("log", func(c goja.FunctionCall) goja.Value {
		p.log(str(c, 0), str(c, 1))
		return goja.Undefined()
	})
	set("currentScript", func(c goja.FunctionCall) goja.Value { return wrap(p.current) })
	set("atob", func(c goja.FunctionCall) goja.Value {
		s := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\n' || r == '\f' || r == '\r' {
				return -1
			}
			return r
		}, str(c, 0))
		// The forgiving base64 decode of HTML.
		if len(s)%4 == 0 {
			if strings.HasSuffix(s, "==") {
				s = s[:len(s)-2]
			} else if strings.HasSuffix(s, "=") {
				s = s[:len(s)-1]
			}
		}
		if len(s)%4 == 1 || strings.Contains(s, "=") {
			panic(domError(vm, "InvalidCharacterError", "the string is not valid base64"))
		}
		b, err := base64.RawStdEncoding.DecodeString(s)
		if err != nil {
			panic(domError(vm, "InvalidCharacterError", "the string is not valid base64"))
		}
		r := make([]rune, len(b))
		for i, x := range b {
			r[i] = rune(x)
		}
		return vm.ToValue(string(r))
	})
	set("btoa", func(c goja.FunctionCall) goja.Value {
		s := c.Argument(0).String()
		units := utf16.Encode([]rune(s))
		b := make([]byte, len(units))
		for i, u := range units {
			if u > 255 {
				panic(domError(vm, "InvalidCharacterError", "the string has characters outside Latin1"))
			}
			b[i] = byte(u)
		}
		return vm.ToValue(base64.StdEncoding.EncodeToString(b))
	})

	vm.Set("__userAgent", fetch.UserAgent)
	vm.Set("__platform", map[string]string{"windows": "Win32", "linux": "Linux x86_64", "darwin": "MacIntel"}[runtime.GOOS])
	p.installRanges(n)
	p.installCollections(n)
	p.installCharData(n)
	p.installMutations(n)
	p.installCanvas(n)
	p.installTimers(n)
	p.installNet(n)
	p.installComputed(n)
	p.installDocuments(n)
	p.installCustom(n)
	p.installShadow(n)
	p.installParse(n)
	vm.Set("__n", n)
}

// domError makes a DOMException.
func domError(vm *goja.Runtime, name, msg string) *goja.Object {
	ctor, ok := goja.AssertConstructor(vm.Get("DOMException"))
	if !ok {
		return vm.NewTypeError(msg)
	}
	o, err := ctor(nil, vm.ToValue(msg), vm.ToValue(name))
	if err != nil {
		return vm.NewTypeError(msg)
	}
	return o
}

// attrKey is the name an attribute is stored under: lower case on HTML
// elements.
// elementNS returns the namespace of an element, "" for none.
func elementNS(n *html.Node) string {
	switch n.Namespace {
	case "":
		return nsXHTML
	case "svg":
		return "http://www.w3.org/2000/svg"
	case "math":
		return "http://www.w3.org/1998/Math/MathML"
	case noNamespace:
		return ""
	}
	return n.Namespace
}

// attrKey returns the name of an attribute as setAttribute takes it:
// lowercase on HTML elements in HTML documents.
func (p *Page) attrKey(n *html.Node, k string) string {
	if n.Namespace == "" || n.Namespace == nsXHTML {
		if d := p.docs.info[p.docOf(n)]; d == nil || !d.xml() {
			return asciiLower(k)
		}
	}
	return k
}

// The namespaces of attributes are kept as the engine has them: "" for
// none, "xml", "xlink" and "xmlns" for these with their usual prefix, or
// the namespace, after the prefix and a NUL when there is one.

// attrNS returns the namespace and prefix of an attribute, "" for none.
func attrNS(a html.Attribute) (uri, prefix string) {
	switch a.Namespace {
	case "":
		return "", ""
	case "xml":
		return nsXML, "xml"
	case "xlink":
		return "http://www.w3.org/1999/xlink", "xlink"
	case "xmlns":
		if a.Key == "xmlns" {
			return nsXMLNS, ""
		}
		return nsXMLNS, "xmlns"
	}
	if i := strings.IndexByte(a.Namespace, 0); i >= 0 {
		return a.Namespace[i+1:], a.Namespace[:i]
	}
	return a.Namespace, ""
}

// attrNamespace returns the Namespace of an attribute with a namespace and
// prefix.
func attrNamespace(uri, prefix string) string {
	switch {
	case uri == "":
		return ""
	case uri == nsXML && prefix == "xml":
		return "xml"
	case uri == "http://www.w3.org/1999/xlink" && prefix == "xlink":
		return "xlink"
	case uri == nsXMLNS && prefix == "xmlns":
		return "xmlns"
	case prefix != "":
		return prefix + "\x00" + uri
	}
	return uri
}

// attrQName returns the qualified name of an attribute.
func attrQName(a html.Attribute) string {
	if _, prefix := attrNS(a); prefix != "" {
		return prefix + ":" + a.Key
	}
	return a.Key
}

// attrByName returns the index of the first attribute of n with a
// qualified name, or -1.
func (p *Page) attrByName(n *html.Node, k string) int {
	k = p.attrKey(n, k)
	for i, a := range n.Attr {
		if (a.Namespace == "" && a.Key == k || a.Namespace != "" && attrQName(a) == k) && !engine.InternalAttr(a.Key) {
			return i
		}
	}
	return -1
}

// attrByNS returns the index of the attribute of n with a namespace, ""
// for none, and a local name, or -1.
func attrByNS(n *html.Node, uri, local string) int {
	for i, a := range n.Attr {
		if a.Key == local && !engine.InternalAttr(a.Key) {
			if u, _ := attrNS(a); u == uri {
				return i
			}
		}
	}
	return -1
}

// setAttrAt changes the value of attribute i of n.
func (p *Page) setAttrAt(n *html.Node, i int, v string) {
	k := n.Attr[i].Key
	uri, _ := attrNS(n.Attr[i])
	old := n.Attr[i].Val
	p.noteAttrNS(n, k, uri, &old)
	keepIs(n, k, uri)
	if n.Attr[i].Val != v {
		n.Attr[i].Val = v
		p.attrChanged(n, k, uri)
	} else if n.DataAtom == atom.Iframe && n.Namespace == "" && uri == "" && (k == "src" || k == "srcdoc") && p.inDocument(n) {
		// Setting the source of an iframe loads it again, also when it
		// stays the same.
		p.attrChanged(n, k, uri)
	}
	p.ceAttr(n, k, uri, &old)
}

// removeAttrAt removes attribute i of n.
func (p *Page) removeAttrAt(n *html.Node, i int) {
	k := n.Attr[i].Key
	uri, _ := attrNS(n.Attr[i])
	old := n.Attr[i].Val
	p.noteAttrNS(n, k, uri, &old)
	keepIs(n, k, uri)
	n.Attr = append(n.Attr[:i], n.Attr[i+1:]...)
	p.attrChanged(n, k, uri)
	p.ceAttr(n, k, uri, &old)
}

// hasClasses reports whether n has the classes, ASCII case-insensitively
// in quirks mode.
func hasClasses(n *html.Node, want []string, quirks bool) bool {
	if len(want) == 0 {
		return true
	}
	have := ""
	for _, a := range n.Attr {
		if a.Key == "class" && a.Namespace == "" {
			have = a.Val
		}
	}
	fields := asciiFields(have)
	for _, w := range want {
		found := false
		for _, f := range fields {
			if f == w || quirks && asciiLower(f) == asciiLower(w) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func defaultPort(scheme string) string {
	switch scheme {
	case "http", "ws":
		return "80"
	case "https", "wss":
		return "443"
	}
	return ""
}

// textContent joins the text below n.
func textContent(n *html.Node) string {
	switch n.Type {
	case html.TextNode, html.CommentNode:
		return n.Data
	}
	var b strings.Builder
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		for k := x.FirstChild; k != nil; k = k.NextSibling {
			if k.Type == html.TextNode {
				b.WriteString(k.Data)
			} else if k.Type == html.ElementNode {
				walk(k)
			}
		}
	}
	walk(n)
	return b.String()
}

// templateContent returns the content of a <template>, a fragment, or nil
// for other nodes. The parser leaves the content in the element: it moves
// to the fragment the first time.
func (p *Page) templateContent(n *html.Node) *html.Node {
	if n.Type != html.ElementNode || n.DataAtom != atom.Template || n.Namespace != "" {
		return nil
	}
	if f := p.contents[n]; f != nil {
		return f
	}
	f := &html.Node{Type: html.DocumentNode, Data: "#fragment"}
	for k := n.FirstChild; k != nil; k = n.FirstChild {
		p.removeChild(k)
		f.AppendChild(k)
	}
	p.contents[n] = f
	return f
}

func cloneNode(n *html.Node, deep bool) *html.Node {
	c := &html.Node{Type: n.Type, DataAtom: n.DataAtom, Data: n.Data, Namespace: n.Namespace}
	for _, a := range n.Attr {
		if !engine.InternalAttr(a.Key) || a.Key == engine.CEIsAttr { // a clone has the is value of n
			c.Attr = append(c.Attr, a)
		}
	}
	if n.Type == html.DocumentNode {
		c.Data = "#fragment"
	}
	if deep {
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			c.AppendChild(cloneNode(k, true))
		}
	}
	return c
}

// parseFragment parses markup in the context of an element.
func (p *Page) parseFragment(s string, ctx *html.Node) []*html.Node {
	if ctx == nil || ctx.Type != html.ElementNode {
		ctx = &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	} else {
		// The parser takes the context by its local name, with the atom
		// of that name.
		_, _, local := elementParts(ctx)
		c := &html.Node{Type: html.ElementNode, Data: local, DataAtom: atom.Lookup([]byte(local)), Namespace: ctx.Namespace}
		switch c.Namespace {
		case nsXHTML:
			c.Namespace = ""
		case "":
		case "svg", "math":
			if c.DataAtom == atom.Template || c.DataAtom == atom.Form {
				// The parser takes these as HTML elements by their atom.
				c.Data, c.DataAtom = "x", 0
			}
		default:
			// Other namespaces have no elements that the parser knows.
			c.Data, c.DataAtom = "x", 0
		}
		ctx = c
	}
	kids, err := engine.ParseHTMLFragment(s, ctx, true)
	if err != nil {
		return nil
	}
	return kids
}

// replaceChildren puts kids, which have no parent, in n in place of its
// children, with one record.
func (p *Page) replaceChildren(n *html.Node, kids []*html.Node) {
	var removed []*html.Node
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		removed = append(removed, k)
	}
	p.hush(func() {
		p.removeChildren(n)
		for _, k := range kids {
			p.insertChild(n, k, nil)
		}
	})
	p.noteChildren(n, kids, removed, nil, nil)
}

func (p *Page) removeChildren(n *html.Node) {
	for k := n.FirstChild; k != nil; k = n.FirstChild {
		p.removeChild(k)
	}
}

// insert puts x in parent before before, or last.
func (p *Page) insert(parent, x, before *html.Node) {
	p.checkInsert(parent, x, before)
	if before == x {
		before = x.NextSibling
	}
	kids, prev := p.insertNodes(parent, x, before)
	p.noteChildren(parent, kids, nil, prev, before)
	p.insertedNodes(parent, kids)
}

// replace puts x in parent in place of child, as replaceChild does.
func (p *Page) replace(parent, x, child *html.Node) {
	p.checkReplace(parent, x, child)
	next, prev := child.NextSibling, child.PrevSibling
	if next == x {
		next = x.NextSibling
	}
	if prev == x {
		prev = x.PrevSibling
	}
	if x.Parent != nil && x.Type != html.DocumentNode {
		p.detach(x) // with a record of its own
	}
	var removed []*html.Node
	if child.Parent != nil {
		removed = []*html.Node{child}
		p.hush(func() { p.detach(child) })
	}
	kids, _ := p.insertNodes(parent, x, next)
	p.noteChildren(parent, kids, removed, prev, next)
	p.insertedNodes(parent, kids)
}

// replaceAll puts x, nil for nothing, in parent in place of all its
// children, as replaceChildren does.
func (p *Page) replaceAll(parent, x *html.Node) {
	if x != nil {
		p.checkReplaceAll(parent, x)
	}
	var removed, added []*html.Node
	for k := parent.FirstChild; k != nil; k = k.NextSibling {
		removed = append(removed, k)
	}
	if x != nil && isFragment(x) {
		for k := x.FirstChild; k != nil; k = k.NextSibling {
			added = append(added, k)
		}
	} else if x != nil {
		added = []*html.Node{x}
	}
	p.hush(func() {
		for k := parent.FirstChild; k != nil; k = parent.FirstChild {
			p.detach(k)
		}
	})
	if x != nil {
		p.insertNodes(parent, x, nil)
	}
	p.noteChildren(parent, added, removed, nil, nil)
	p.insertedNodes(parent, added)
	p.changedNode(parent)
}

// insertNodes puts x, or the children of fragment x, in parent before
// before, with no record for parent: a fragment tells that it lost its
// children, a node that it left its parent. It returns the nodes put in and
// the one they follow.
func (p *Page) insertNodes(parent, x, before *html.Node) (kids []*html.Node, prev *html.Node) {
	if x.Type == html.DocumentNode {
		p.hush(func() {
			for k := x.FirstChild; k != nil; k = x.FirstChild {
				p.removeChild(k)
				kids = append(kids, k)
			}
		})
		p.noteChildren(x, nil, kids, nil, nil)
	} else {
		if x.Parent != nil {
			p.changedNode(x.Parent)
			p.removeChild(x)
		}
		kids = []*html.Node{x}
	}
	prev = parent.LastChild
	if before != nil {
		prev = before.PrevSibling
	}
	p.hush(func() {
		for _, k := range kids {
			p.insertChild(parent, k, before)
		}
	})
	return kids, prev
}

// insertedNodes does what follows once kids are put in parent: the style
// sheets change, and their scripts run.
func (p *Page) insertedNodes(parent *html.Node, kids []*html.Node) {
	if p.inDocument(parent) {
		for _, k := range kids {
			p.sheetChanged(k, true)
		}
	}
	p.changedNode(parent)
	p.childrenChanged(parent)
	p.adopted(kids)
}

// childrenChanged runs a script in the document that had no text when its
// children change, as the children changed steps of the script element do.
func (p *Page) childrenChanged(n *html.Node) {
	if isScript(n) && !p.started[n] && p.moving == 0 && p.inDocument(n) {
		p.inserted(n)
	}
}

// adopted runs the scripts that came into the document, and loads the
// frames.
func (p *Page) adopted(kids []*html.Node) {
	p.adoptKids(kids)
	for _, k := range kids {
		main := p.inDocument(k)
		if !main && !p.inFrameDoc(k) {
			continue
		}
		var walk func(x *html.Node)
		walk = func(x *html.Node) {
			if main && isScript(x) && p.moving == 0 {
				p.inserted(x)
			}
			if x.Type == html.ElementNode && x.DataAtom == atom.Style && x.Namespace == "" {
				p.post(func() { p.styleLoaded(x) })
			}
			if _, ok := p.frameURL(x); ok {
				p.loadFrame(x)
			}
			for c := x.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(k)
	}
}

func (p *Page) inDocument(n *html.Node) bool {
	for ; n != nil; n = n.Parent {
		if n == p.doc.Root {
			return true
		}
	}
	return false
}

// changedNode marks that n changed, if it is in the document.
func (p *Page) changedNode(n *html.Node) {
	p.treeVersion++
	if p.inDocument(n) {
		p.changed()
	} else {
		p.subdocChanged(n)
	}
}

// attrChanged marks an attribute of n changed, with its namespace. Those
// with one do not do what the attribute of the name in no namespace does.
func (p *Page) attrChanged(n *html.Node, key, uri string) {
	if uri != "" {
		if isScript(n) && n.Namespace == "svg" && key == "href" && hasScriptSrc(n) && p.inDocument(n) {
			p.inserted(n) // an SVG script gets a source
		}
		p.changedNode(n)
		return
	}
	if n.DataAtom == atom.Input && (key == "value" || key == "checked") && n.Namespace == "" {
		p.values = true
	}
	p.sheetChanged(n, false)
	if n.DataAtom == atom.Script && key == "async" && n.Namespace == "" {
		p.setForceAsync(n, false)
	}
	if isScript(n) && (key == "src" && n.Namespace == "" || key == "href" && n.Namespace == "svg") && hasScriptSrc(n) && p.inDocument(n) {
		p.inserted(n) // a script without a source gets one
	}
	if c := p.canvases[n]; c != nil && (key == "width" || key == "height") {
		// A new size clears it.
		c.img = nil
		c = p.canvasOf(n)
		c.dirty = true
	}
	if _, ok := p.frameURL(n); ok && (key == "src" || key == "data" || key == "srcdoc") && p.inDocument(n) {
		if f := p.docs.frames[n]; f != nil {
			f.nav = "" // the attributes say what it shows again
		}
		p.loadFrame(n)
	}
	p.changedNode(n)
}

// object makes a plain object of JavaScript.
func object(vm *goja.Runtime, fields map[string]any) goja.Value {
	o := vm.NewObject()
	for k, v := range fields {
		o.Set(k, v)
	}
	return o
}

// sheetChanged notes that a style sheet changed when n is a <style> or
// <link>, or with below one of them is below it.
func (p *Page) sheetChanged(n *html.Node, below bool) {
	if p.sheets || n == nil {
		return
	}
	var walk func(x *html.Node) bool
	walk = func(x *html.Node) bool {
		if x.Type == html.ElementNode && x.Namespace == "" && (x.DataAtom == atom.Style || x.DataAtom == atom.Link) {
			return true
		}
		if below {
			for c := x.FirstChild; c != nil; c = c.NextSibling {
				if walk(c) {
					return true
				}
			}
		}
		return false
	}
	p.sheets = walk(n)
}

// encoding returns the name of the encoding of the document, as the
// Encoding Standard has it.
func (p *Page) encoding() string {
	return encodingName(p.doc.Charset)
}

// encodingName returns the name of the encoding with a label, UTF-8 for
// none.
func encodingName(label string) string {
	if name, ok := textenc.Lookup(label); ok {
		return name
	}
	return "UTF-8"
}

// queryEncoder encodes the queries of URLs in the encoding of the
// document; nil for UTF-8.
func (p *Page) queryEncoder() textenc.Encoder {
	return textenc.NewEncoder(p.encoding())
}

// docEnv returns the base URL and the encoding of the document that n
// belongs to.
func (p *Page) docEnv(n *html.Node) (string, string) {
	d := p.docOf(n)
	if d == p.doc.Root {
		return p.baseURL(), p.encoding()
	}
	sd := p.docs.info[d]
	if sd == nil {
		return "about:blank", "UTF-8"
	}
	enc := "UTF-8"
	if sd.eng != nil && sd.frame != nil {
		enc = encodingName(sd.eng.Charset)
	}
	fallback := sd.url
	if fallback == "" || fallback == "about:blank" {
		// A document of a script or an empty frame: that of the page.
		fallback = p.baseURL()
	}
	return findBase(d, fallback, textenc.NewEncoder(enc)), enc
}

// baseURL returns the base URL of the document: the href of its first
// <base> with one, resolved against the URL of the document, else that
// URL. The <base> may change, so it is looked for again after changes.
func (p *Page) baseURL() string {
	if p.baseVersion == p.treeVersion+1 {
		return p.base
	}
	fallback := p.doc.URL
	if strings.HasPrefix(fallback, "about:") {
		// about:blank and srcdoc documents have the base URL of their
		// creator, which the document was given.
		fallback = p.doc.BaseURL()
	}
	p.base, p.baseVersion = findBase(p.doc.Root, fallback, p.queryEncoder()), p.treeVersion+1
	return p.base
}

// findBase returns the base URL of the document root: the href of its
// first <base> with one, resolved against fallback, else fallback.
func findBase(root *html.Node, fallback string, enc textenc.Encoder) string {
	base := fallback
	var walk func(n *html.Node) bool
	walk = func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.DataAtom == atom.Base && n.Namespace == "" {
			for _, a := range n.Attr {
				if a.Key == "href" && a.Namespace == "" {
					if b, err := weburl.Parse(fallback, nil); err == nil {
						if u, err := weburl.ParseEncoding(a.Val, b, enc); err == nil {
							base = u.String()
						}
					}
					return true
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if walk(c) {
				return true
			}
		}
		return false
	}
	walk(root)
	return base
}
