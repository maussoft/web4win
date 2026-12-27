package engine

import (
	"slices"
	"strings"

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
	depth      int // the number of trees around it: 1 in the document
}

// treeDepth returns how deep a tree whose host is in outer is.
func treeDepth(outer *shadowTree) int {
	if outer == nil {
		return 1
	}
	return outer.depth + 1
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
				t := &shadowTree{host: n, root: &html.Node{Type: html.DocumentNode, Data: shadowRootData}, mode: mode, outer: outer, depth: treeDepth(outer)}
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
	t := &shadowTree{host: host, root: root, mode: mode, outer: outer, depth: treeDepth(outer)}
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
	d.assigned, d.slotOf, d.slotTree = nil, nil, nil
	// The sheets of <link> and @import that were loaded stay.
	loaded := map[string]*sheetSlot{}
	loadedSheets(d.slots, loaded)
	for _, t := range d.shadowList {
		loadedSheets(t.slots, loaded)
	}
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
							s := &sheetSlot{media: attrVal(c, "media"), base: d.baseURL, loaded: true, sheet: d.styleSheet(c), owner: c}
							d.addImports(s)
							t.slots = append(t.slots, s)
						}
					case atom.Link:
						if s := d.linkSheet(c); s != nil {
							t.slots = append(t.slots, s)
						}
					case atom.Template:
						continue
					}
				}
				walk(c)
			}
		}
		walk(t.root)
		reuseSheets(t.slots, loaded)
		t.slots = append(t.slots, d.adoptedSlots(t.root)...)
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
					d.slotOf = map[*html.Node]*html.Node{}
					d.slotTree = map[*html.Node]*shadowTree{}
				}
				d.assigned[s] = append(d.assigned[s], c)
				d.slotOf[c], d.slotTree[s] = s, t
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
		t.index.ctx.assigned = d.flatAssigned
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
	if s.never || s.ended() {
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

// matchShadowPseudos adds to buf the rules of ::slotted() and ::part()
// that select element c, which is in tree (nil for the document).
//
// ::slotted() selects the elements assigned to a slot of the shadow tree
// of the rule, also through slots that are assigned to other slots.
// ::part() selects the elements with the part name in the shadow tree of
// a host that the rule matches: the names of their part attribute, and
// for the trees around it those that exportparts attributes of the hosts
// map them to. The rule is in the tree the host is in, or in the shadow
// tree itself, through :host.
func (d *Document) matchShadowPseudos(c *html.Node, tree *shadowTree, buf []*compiledRule) []*compiledRule {
	for s := d.slotOf[c]; s != nil; s = d.slotOf[s] {
		if t := d.slotTree[s]; t != nil && t.index != nil {
			buf = t.index.matchShadowRules(t.index.slotted, s, c, nil, buf)
		}
	}
	if tree == nil {
		return buf
	}
	names := strings.Fields(attrVal(c, "part"))
	for t := tree; t != nil && len(names) > 0; t = t.outer {
		ix := d.index
		if t.outer != nil {
			ix = t.outer.index
		}
		if ix != nil {
			buf = ix.matchShadowRules(ix.parts, t.host, c, names, buf)
		}
		if t.index != nil {
			buf = t.index.matchShadowRules(t.index.parts, t.host, c, names, buf)
		}
		names = exportParts(t.host, names)
	}
	return buf
}

// matchShadowRules adds to buf the rules of rs, of ::slotted() or
// ::part(), whose compounds match origin, the slot or shadow host, and
// that select e, with the part names names.
func (ix *ruleIndex) matchShadowRules(rs []*compiledRule, origin, e *html.Node, names []string, buf []*compiledRule) []*compiledRule {
	for _, r := range rs {
		if r.ua || r.media != "" && !ix.media[r.media] {
			continue
		}
		if r.cq != nil && r.pseudo == "" && (ix.container == nil || !ix.container(r.cq, e.Parent)) {
			continue
		}
		s := r.sel
		if s.shadow == 'p' && slices.ContainsFunc(s.partNames, func(p string) bool { return !slices.Contains(names, p) }) {
			continue
		}
		if !ix.ctx.outside(func() bool { return s.matchSelected(e) }) {
			continue
		}
		if r.scope != nil {
			if prox, ok := ix.matchScoped(r, origin); ok {
				c := *r
				c.prox = prox
				buf = append(buf, &c)
			}
			continue
		}
		if s.matchOrigin(origin) {
			buf = append(buf, r)
		}
	}
	return buf
}

// matchSelected matches the argument of ::slotted() or the pseudo-classes
// after ::part() at the element e that they select.
func (s *selector) matchSelected(e *html.Node) bool {
	if s.shadow == 's' {
		return s.arg.Match(e)
	}
	return s.partStates == nil || s.partStates.match(e, s.ctx)
}

// outside calls f with the selectors matching outside the shadow tree of
// ctx, as elements of other trees.
func (ctx *selCtx) outside(f func() bool) bool {
	h, sh := ctx.host, ctx.shadow
	ctx.host, ctx.shadow = nil, nil
	defer func() { ctx.host, ctx.shadow = h, sh }()
	return f()
}

// exportParts maps the part names names of the shadow tree of host to
// those of the tree around it, as the exportparts attribute of the host
// gives them: a list of names, or of an inner and an outer name split by
// a colon, split by commas.
func exportParts(host *html.Node, names []string) []string {
	v, ok := getAttr(host, "exportparts")
	if !ok {
		return nil
	}
	var out []string
	for _, item := range strings.Split(v, ",") {
		inner, outer, pair := strings.Cut(item, ":")
		inner, outer = strings.TrimSpace(inner), strings.TrimSpace(outer)
		if !pair {
			outer = inner
		}
		if inner == "" || outer == "" || strings.ContainsAny(inner+outer, " \t\n\r\f") {
			continue
		}
		if slices.Contains(names, inner) && !slices.Contains(out, outer) {
			out = append(out, outer)
		}
	}
	return out
}

// flatAssigned returns the nodes assigned to slot, with those of the
// slots among them in their place: their assigned nodes, or without any
// their own children.
func (d *Document) flatAssigned(slot *html.Node) []*html.Node {
	var out []*html.Node
	var add func(nodes []*html.Node, depth int)
	add = func(nodes []*html.Node, depth int) {
		for _, c := range nodes {
			if c.Type == html.ElementNode && c.DataAtom == atom.Slot && htmlElement(c) && depth < 16 {
				if a, ok := d.assigned[c]; ok {
					add(a, depth+1)
				} else {
					var kids []*html.Node
					for k := c.FirstChild; k != nil; k = k.NextSibling {
						if k.Type == html.ElementNode || k.Type == html.TextNode {
							kids = append(kids, k)
						}
					}
					add(kids, depth+1)
				}
				continue
			}
			out = append(out, c)
		}
	}
	add(d.assigned[slot], 0)
	return out
}
