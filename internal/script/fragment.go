package script

import (
	"slices"
	"strings"

	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// fragment runs the fragment parsing algorithm of HTML: markup in the
// context of an element, parsed as HTML or as XML by the document of the
// element. The scripts in it are marked as already started, so that they
// never run. XML that is not well-formed gives an error.
func (p *Page) fragment(s string, ctx *html.Node) ([]*html.Node, error) {
	var kids []*html.Node
	isXML := ctx != nil && p.xmlDoc(ctx)
	if ctx == nil || ctx.Type != html.ElementNode {
		ctx = &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	}
	if isXML {
		var err error
		if kids, err = p.xmlFragment(s, ctx); err != nil {
			return nil, err
		}
	} else {
		kids = p.parseFragment(s, ctx)
	}
	p.markStarted(kids, true)
	return kids, nil
}

// adjacentContext is the context in which createContextualFragment and
// insertAdjacentHTML parse markup: ctx, or a body for an html element of
// an HTML document or a node that is not an element.
func (p *Page) adjacentContext(ctx, of *html.Node) *html.Node {
	if ctx != nil && ctx.Type == html.ElementNode && !(ctx.Namespace == "" && ctx.DataAtom == atom.Html && !p.xmlDoc(ctx)) {
		return ctx
	}
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	if d := p.docOf(of); d != p.doc.Root {
		p.setOwner(body, d)
	}
	return body
}

// markStarted marks the scripts at and below nodes as already started, or
// as not with started false.
func (p *Page) markStarted(nodes []*html.Node, started bool) {
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		if x.Type == html.ElementNode && x.DataAtom == atom.Script && x.Namespace == "" {
			if started {
				p.started[x] = true
			} else {
				delete(p.started, x)
			}
		}
		for k := x.FirstChild; k != nil; k = k.NextSibling {
			walk(k)
		}
	}
	for _, n := range nodes {
		walk(n)
	}
}

// copyStarted copies the already started flags of the scripts at and
// below src to its clone.
func (p *Page) copyStarted(src, clone *html.Node) {
	if p.started[src] && src.Type == html.ElementNode && src.DataAtom == atom.Script {
		p.started[clone] = true
	}
	for a, b := src.FirstChild, clone.FirstChild; a != nil && b != nil; a, b = a.NextSibling, b.NextSibling {
		p.copyStarted(a, b)
	}
}

// unclosedScript returns the script element that markup parsed as HTML
// left open at its end, which the parser marks as already started, or nil.
func unclosedScript(s string, kids []*html.Node) *html.Node {
	z := html.NewTokenizer(strings.NewReader(s))
	open := false
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt == html.StartTagToken || tt == html.EndTagToken {
			if name, _ := z.TagName(); string(name) == "script" {
				open = tt == html.StartTagToken
			}
		}
	}
	if !open {
		return nil
	}
	// The script that is open is the last one.
	var last *html.Node
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		if x.Type == html.ElementNode && x.DataAtom == atom.Script && x.Namespace == "" {
			last = x
		}
		for k := x.FirstChild; k != nil; k = k.NextSibling {
			walk(k)
		}
	}
	for _, k := range kids {
		walk(k)
	}
	return last
}

// inScopeNamespaces returns the namespace prefixes in scope on an element,
// "" for the default namespace, as the DOM locates them.
func inScopeNamespaces(n *html.Node) map[string]string {
	m := map[string]string{}
	for e := n; e != nil && e.Type == html.ElementNode; e = e.Parent {
		ns, prefix, _ := elementParts(e)
		if _, ok := m[prefix]; !ok && (ns != "" || prefix == "") {
			m[prefix] = ns
		}
		for _, a := range e.Attr {
			if a.Namespace != "xmlns" || engine.InternalAttr(a.Key) {
				continue
			}
			prefix := a.Key
			if prefix == "xmlns" {
				prefix = ""
			}
			if _, ok := m[prefix]; !ok {
				m[prefix] = a.Val
			}
		}
	}
	delete(m, "xml")
	delete(m, "xmlns")
	return m
}

// xmlFragment parses markup as XML in the context of an element: in an
// element that declares the namespaces in scope on it.
func (p *Page) xmlFragment(s string, ctx *html.Node) ([]*html.Node, error) {
	m := inScopeNamespaces(ctx)
	prefixes := make([]string, 0, len(m))
	for k := range m {
		prefixes = append(prefixes, k)
	}
	slices.Sort(prefixes)
	var b strings.Builder
	b.WriteString("<fragment")
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", `"`, "&quot;")
	for _, k := range prefixes {
		if k == "" {
			if m[k] != "" {
				b.WriteString(` xmlns="` + esc.Replace(m[k]) + `"`)
			}
			continue
		}
		if m[k] != "" {
			b.WriteString(" xmlns:" + k + `="` + esc.Replace(m[k]) + `"`)
		}
	}
	b.WriteString(">")
	b.WriteString(strings.ToValidUTF8(s, "�"))
	b.WriteString("</fragment>")
	root, err := engine.ParseXMLTree(b.String(), engine.XMLOptions{Prefixes: true})
	if err != nil {
		return nil, err
	}
	var wrapper *html.Node
	for k := root.FirstChild; k != nil; k = k.NextSibling {
		if k.Type == html.ElementNode {
			wrapper = k
		}
	}
	var kids []*html.Node
	for k := wrapper.FirstChild; k != nil; k = wrapper.FirstChild {
		wrapper.RemoveChild(k)
		kids = append(kids, k)
	}
	return kids, nil
}

// stripDocumentElements puts the children of the html, head and body
// elements among nodes in their place, as createContextualFragment does
// with what the XML parser gives.
func stripDocumentElements(nodes []*html.Node) []*html.Node {
	var out []*html.Node
	for _, n := range nodes {
		if n.Type == html.ElementNode && n.Namespace == "" && (n.DataAtom == atom.Html || n.DataAtom == atom.Head || n.DataAtom == atom.Body) {
			var kids []*html.Node
			for k := n.FirstChild; k != nil; k = n.FirstChild {
				n.RemoveChild(k)
				kids = append(kids, k)
			}
			out = append(out, stripDocumentElements(kids)...)
			continue
		}
		out = append(out, n)
	}
	return out
}
