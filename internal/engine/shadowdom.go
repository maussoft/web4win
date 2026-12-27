package engine

import (
	"strings"

	"github.com/maussoft/web4win/internal/css"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Declarative shadow DOM: a <template shadowrootmode> makes its contents
// the shadow tree of its parent, the shadow host. The shadow root is a
// node of its own, outside the document, whose children are the top of
// the tree. The host is rendered with the shadow tree as its contents,
// where each slot shows the children of the host assigned to it (or its
// own children without any): the flat tree. Each tree is styled by its
// own style sheets, the UA style sheet and those in it, and the host by
// those of its shadow tree too, through :host.

// shadowRootData marks the node of a shadow root.
const shadowRootData = "#shadow-root"

// shadowTree is a shadow tree of the document.
type shadowTree struct {
	host, root *html.Node
	mode       string      // open or closed
	outer      *shadowTree // the tree the host is in, nil for the document
	slots      []*sheetSlot
	index      *ruleIndex
}

func isShadowRoot(n *html.Node) bool {
	return n != nil && n.Type == html.DocumentNode && n.Data == shadowRootData
}

// fragmentData marks the node of a DocumentFragment of scripts.
const fragmentData = "#fragment"

// isRootElement tells that n is the root element of the document.
func isRootElement(n *html.Node) bool {
	return n.Parent != nil && n.Parent.Type == html.DocumentNode && !isShadowRoot(n.Parent) && n.Parent.Data != fragmentData
}

// shadowHostNames are the HTML elements that can be shadow hosts, besides
// custom elements.
var shadowHostNames = map[atom.Atom]bool{
	atom.Article: true, atom.Aside: true, atom.Blockquote: true, atom.Body: true, atom.Div: true, atom.Footer: true,
	atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true, atom.Header: true,
	atom.Main: true, atom.Nav: true, atom.P: true, atom.Section: true, atom.Span: true,
}

// attachShadowRoots makes the shadow trees of the declarative shadow roots
// in n, which is in tree outer: the first template with an open or closed
// shadowrootmode in an element that can host one.
func (d *Document) attachShadowRoots(n *html.Node, outer *shadowTree) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode && c.DataAtom == atom.Template && htmlElement(c) && n.Type == html.ElementNode && htmlElement(n) &&
			(shadowHostNames[n.DataAtom] || n.DataAtom == 0 && strings.Contains(n.Data, "-")) && d.shadows[n] == nil {
			if mode := asciiLower(attrVal(c, "shadowrootmode")); mode == "open" || mode == "closed" {
				t := &shadowTree{host: n, root: &html.Node{Type: html.DocumentNode, Data: shadowRootData}, mode: mode, outer: outer}
				for k := c.FirstChild; k != nil; k = c.FirstChild {
					c.RemoveChild(k)
					t.root.AppendChild(k)
				}
				n.RemoveChild(c)
				if d.shadows == nil {
					d.shadows = map[*html.Node]*shadowTree{}
				}
				d.shadows[n] = t
				d.shadowList = append(d.shadowList, t)
				d.attachShadowRoots(t.root, t)
				c = next
				continue
			}
		}
		if c.Type == html.ElementNode && !(c.DataAtom == atom.Template && htmlElement(c)) {
			d.attachShadowRoots(c, outer)
		}
		c = next
	}
}

// AttachShadowRoots makes the shadow trees of the declarative shadow roots
// in the children of n, a node of the document, as the parser does once
// it parsed a template; f is called with each that it made.
func (d *Document) AttachShadowRoots(n *html.Node, f func(host, root *html.Node, mode string)) {
	before := len(d.shadowList)
	d.attachShadowRoots(n, nil)
	for _, t := range d.shadowList[before:] {
		f(t.host, t.root, t.mode)
	}
}

// ShadowRoots calls f with each shadow host of the document, its shadow
// root and the mode of the root, open or closed.
func (d *Document) ShadowRoots(f func(host, root *html.Node, mode string)) {
	for _, t := range d.shadowList {
		f(t.host, t.root, t.mode)
	}
}

// AttachShadow makes root, a document node with the data "#shadow-root",
// the shadow root of host in mode open or closed, as a script attaches it.
// The host need not be in the document: it renders with its shadow tree
// once it is.
func (d *Document) AttachShadow(host, root *html.Node, mode string) {
	if d.shadows[host] != nil {
		return
	}
	var outer *shadowTree
	top := host
	for top.Parent != nil {
		top = top.Parent
	}
	if top.Data == shadowRootData {
		for _, t := range d.shadowList {
			if t.root == top {
				outer = t
			}
		}
	}
	t := &shadowTree{host: host, root: root, mode: mode, outer: outer}
	if d.shadows == nil {
		d.shadows = map[*html.Node]*shadowTree{}
	}
	d.shadows[host] = t
	d.shadowList = append(d.shadowList, t)
	// The root is empty: it has no slots or style sheets yet, and Changed
	// assigns slots again once scripts fill it.
	d.langMarked = false
	d.index, d.styles = nil, nil
}

// assignSlots assigns the children of each shadow host to the first slot
// of its shadow tree with their slot name, and finds the style sheets of
// the tree.
func (d *Document) assignSlots() {
	d.assigned = nil
	for _, t := range d.shadowList {
		t.slots = nil
		slots := map[string]*html.Node{}
		var walk func(n *html.Node)
		walk = func(n *html.Node) {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type != html.ElementNode {
					continue
				}
				if htmlElement(c) {
					switch c.DataAtom {
					case atom.Slot:
						if name := attrVal(c, "name"); slots[name] == nil {
							slots[name] = c
						}
					case atom.Style:
						if isStyleType(attrVal(c, "type")) {
							t.slots = append(t.slots, &sheetSlot{media: attrVal(c, "media"), base: d.baseURL, loaded: true, sheet: css.Parse(textContent(c)), owner: c})
						}
					case atom.Template:
						continue
					}
				}
				walk(c)
			}
		}
		walk(t.root)
		for c := t.host.FirstChild; c != nil; c = c.NextSibling {
			name := ""
			switch c.Type {
			case html.ElementNode:
				name = attrVal(c, "slot")
			case html.TextNode:
			default:
				continue
			}
			if s := slots[name]; s != nil {
				if d.assigned == nil {
					d.assigned = map[*html.Node][]*html.Node{}
				}
				d.assigned[s] = append(d.assigned[s], c)
			}
		}
	}
}

// flatChildren calls f for each child of n in the flat tree: the top of
// the shadow tree of a host, the nodes assigned to a slot, else the
// children of n.
func (d *Document) flatChildren(n *html.Node, f func(c *html.Node)) {
	if d.shadows != nil {
		if t := d.shadows[n]; t != nil {
			n = t.root
		} else if a, ok := d.assigned[n]; ok {
			for _, c := range a {
				f(c)
			}
			return
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		f(c)
	}
}

// compileShadows compiles the style sheets of the shadow trees, with the
// UA style sheet.
func (d *Document) compileShadows() {
	for _, t := range d.shadowList {
		t.index = compileRules(d.sheetsFrom(t.slots), d.xml)
		t.index.tree = t
		t.index.ctx.host, t.index.ctx.shadow = t.host, t.root
	}
}

// featurelessMatch is how a selector matches a featureless element.
type featurelessMatch int8

const (
	fFail    featurelessMatch = iota // it cannot match the element, also not negated
	fNoMatch                         // it does not match
	fMatch                           // it matches
)

func featurelessOf(b bool) featurelessMatch {
	if b {
		return fMatch
	}
	return fNoMatch
}

// featureless matches c at the shadow host n, which is featureless in its
// shadow tree: only :host, :host() and :host-context() match it, also in
// :is(), :where() and :not(), with :has() beside them. Any other simple
// selector fails, also in :not(), as does a compound without those.
func (c *compound) featureless(n *html.Node, ctx *selCtx) featurelessMatch {
	if c.tag != "" || c.universal {
		return fFail
	}
	res, host := fMatch, false
	for i := range c.subs {
		x := &c.subs[i]
		if x.kind != ':' {
			return fFail
		}
		var r featurelessMatch
		switch x.name {
		case "host", "host-context":
			r, host = featurelessOf(x.matchPseudo(n, ctx)), true
		case "is", "where", "matches", "-webkit-any", "-moz-any", "not":
			r = fFail
			for _, s := range x.list {
				r = max(r, s.featurelessAt(n))
			}
			if x.name == "not" && r != fFail {
				r = fMatch + fNoMatch - r
			}
			host = host || r != fFail
		case "has":
			r = featurelessOf(x.matchPseudo(n, ctx))
		case "scope":
			// The host is the scoping root of an @scope in a style
			// sheet at the top of its shadow tree.
			if ctx.scope != n {
				return fFail
			}
			r, host = fMatch, true
		default:
			return fFail
		}
		if r == fFail {
			return fFail
		}
		res = min(res, r)
	}
	if !host {
		return fFail
	}
	return res
}

// featurelessAt matches s with its last compound at the shadow host n.
// Nothing is around the host in its shadow tree.
func (s *selector) featurelessAt(n *html.Node) featurelessMatch {
	if s.never || s.pseudo != "" {
		return fFail
	}
	r := s.parts[len(s.parts)-1].featureless(n, s.ctx)
	if r == fMatch && len(s.parts) > 1 {
		return fNoMatch
	}
	return r
}

// matchHost matches the arguments of :host() and :host-context() at n,
// as elements of the tree the host is in.
func (ctx *selCtx) matchHost(list []*selector, n *html.Node) bool {
	h, sh := ctx.host, ctx.shadow
	ctx.host, ctx.shadow = nil, nil
	defer func() { ctx.host, ctx.shadow = h, sh }()
	return matchAny(list, n)
}
