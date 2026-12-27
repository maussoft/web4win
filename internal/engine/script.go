package engine

import (
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// This file has what package script needs of documents and pages: finding
// elements by selector, and laying out again after the tree changed.

// InternalAttr reports whether an attribute is one that the engine puts on
// elements for itself, which scripts do not see.
func InternalAttr(key string) bool { return strings.HasPrefix(key, "-w4w-") }

// XML tells that the document was parsed as XML, as XHTML is.
func (d *Document) XML() bool { return d.xml }

// SetScripting tells the document that scripts run in it: the content of
// its noscript elements is hidden.
func (d *Document) SetScripting() {
	d.scripting = true
	d.hideNoscript()
	d.styles = nil
}

const noscriptAttr = "-w4w-script"

func (d *Document) hideNoscript() {
	walkElements(d.Root, func(n *html.Node) {
		if n.DataAtom == atom.Noscript && n.Namespace == "" && !hasNoscriptAttr(n) {
			n.Attr = append(n.Attr, html.Attribute{Key: noscriptAttr})
		}
	})
}

// noNamespaces are the namespace prefixes declared for the selectors of
// scripts: none, so that a prefix other than * is a syntax error.
var noNamespaces = map[string]string{}

// SelectorEnv is what the selectors of a script see of the document of the
// nodes they match: whether it is XML, where names are case-sensitive, and
// the element that the fragment of its URL names, which :target matches.
type SelectorEnv struct {
	XML    bool
	Target *html.Node
	// FormState gives the states of form controls, as :checked, :valid or
	// :in-range match them, when it knows them (ok); nil to match them by
	// the attributes alone.
	FormState func(n *html.Node, name string) (on, ok bool)
}

// compileSelectors parses a selector list, as querySelector takes it.
func compileSelectors(text string, scope *html.Node, env SelectorEnv) ([]*selector, error) {
	ctx := &selCtx{scope: scope, xml: env.XML, target: env.Target, liveLang: true, formState: env.FormState}
	var list []*selector
	n := 0
	// The input of CSS has U+FFFD in place of NUL, and its white space is
	// only that of ASCII.
	text = strings.ReplaceAll(text, "\x00", "\uFFFD")
	for _, t := range css.SplitTop(closeBlocks(text), ',') {
		s, err := parseSelector(strings.Trim(t, " \t\n\r\f"), noNamespaces, ctx)
		if err != nil {
			return nil, err
		}
		n++
		if s.pseudo != "" {
			continue // a pseudo-element is never an element
		}
		list = append(list, s)
	}
	if n == 0 {
		return nil, errSelector
	}
	return list, nil
}

// closeBlocks closes the strings, brackets and parentheses that are still
// open at the end of text, as CSS does at the end of its input.
func closeBlocks(text string) string {
	var open []byte
	quote := byte(0)
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(':
			open = append(open, ')')
		case c == '[':
			open = append(open, ']')
		case (c == ')' || c == ']') && len(open) > 0 && open[len(open)-1] == c:
			open = open[:len(open)-1]
		}
	}
	if quote == 0 && len(open) == 0 {
		return text
	}
	b := []byte(text)
	if quote != 0 {
		b = append(b, quote)
	}
	for i := len(open) - 1; i >= 0; i-- {
		b = append(b, open[i])
	}
	return string(b)
}

// QuerySelectorAll returns the elements below root that match the selector
// list, in tree order. At most limit are returned when limit > 0.
func QuerySelectorAll(root *html.Node, text string, limit int, env SelectorEnv) ([]*html.Node, error) {
	list, err := compileSelectors(text, root, env)
	if err != nil {
		return nil, err
	}
	var out []*html.Node
	var walk func(n *html.Node) bool
	walk = func(n *html.Node) bool {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if matchAny(list, c) {
				out = append(out, c)
				if limit > 0 && len(out) >= limit {
					return false
				}
			}
			if !(c.Data == "template" && htmlElement(c)) {
				if !walk(c) {
					return false
				}
			}
		}
		return true
	}
	walk(root)
	return out, nil
}

// MatchesSelector reports whether element n matches the selector list.
func MatchesSelector(n *html.Node, text string, env SelectorEnv) (bool, error) {
	list, err := compileSelectors(text, n, env)
	if err != nil {
		return false, err
	}
	return matchAny(list, n), nil
}

// Closest returns the nearest inclusive ancestor element of n that matches
// the selector list, whose :scope is n, or nil.
func Closest(n *html.Node, text string, env SelectorEnv) (*html.Node, error) {
	list, err := compileSelectors(text, n, env)
	if err != nil {
		return nil, err
	}
	for x := n; x != nil && x.Type == html.ElementNode; x = x.Parent {
		if matchAny(list, x) {
			return x, nil
		}
	}
	return nil, nil
}

// ValidSelector reports whether text is a selector list that scripts can
// query.
func ValidSelector(text string) bool {
	_, err := compileSelectors(text, nil, SelectorEnv{})
	return err == nil
}

// Changed tells the document that its tree changed: the styles of its
// elements and its title are found again in the next Render, and with
// sheets its style sheets too, keeping those that were loaded.
func (d *Document) Changed(sheets bool) {
	if d.scripting {
		d.hideNoscript()
	}
	if !sheets {
		d.Title = ""
		walkElements(d.Root, func(n *html.Node) {
			if d.Title == "" && n.DataAtom == atom.Title && (n.Namespace == "" || n.Parent != nil && n.Parent.Parent == d.Root) {
				d.Title = strings.Join(strings.Fields(textContent(n)), " ")
			}
		})
		d.assignSlots()
		d.langMarked = false
		d.styles = nil
		return
	}
	// The sheets loaded so far are kept by URL for the life of the
	// document: a rescan while the parser has not yet reached a <link>
	// again would otherwise lose what was loaded for it.
	if d.loadedSheets == nil {
		d.loadedSheets = map[string]*sheetSlot{}
	}
	loadedSheets(d.slots, d.loadedSheets)
	d.slots = nil
	d.Title = ""
	if d.origBase != "" {
		d.baseURL = d.origBase
	}
	d.scan()
	reuseSheets(d.slots, d.loadedSheets)
	d.assignSlots()
	d.langMarked = false
	d.index = nil
	d.styles = nil
}

// ElementRect returns the border box of an element in the last layout:
// the box around its fragments for an inline element. fixed tells that it
// is in viewport coordinates. ok is false when it has no box.
func (p *Page) ElementRect(n *html.Node) (r Rect, fixed, ok bool) {
	i, ok := p.elemIndex[n]
	if !ok {
		return Rect{}, false, false
	}
	e := p.elems[i]
	return e.r, e.fixed, true
}

// ElementAt returns the element painted last at a point, the one that
// takes a click there; sx, sy is the scroll position.
func (p *Page) ElementAt(x, y, sx, sy float64) *html.Node {
	for i := len(p.elems) - 1; i >= 0; i-- {
		e := &p.elems[i]
		px, py := x+sx, y+sy
		if e.fixed {
			px, py = x, y
		}
		if e.r.Contains(px, py) && (e.clip == nil || e.clip.Contains(px, py)) {
			return e.node
		}
	}
	return nil
}

// elemRect is where an element was painted.
type elemRect struct {
	node  *html.Node
	r     Rect
	fixed bool
	clip  *Rect // where it shows, in a frame or a box that clips
}

// placeElement records where an element is painted, see ElementRect.
func (p *Page) placeElement(n *html.Node, r Rect, fixed bool) {
	if p.elemIndex == nil {
		p.elemIndex = map[*html.Node]int{}
	}
	if i, ok := p.elemIndex[n]; ok {
		e := &p.elems[i]
		if e.fixed == fixed {
			e.r = joinRects(e.r, r)
		}
		return
	}
	p.elemIndex[n] = len(p.elems)
	p.elems = append(p.elems, elemRect{node: n, r: r, fixed: fixed})
}

// placeElementIn is placeElement for an element that shows in clip only.
func (p *Page) placeElementIn(n *html.Node, r Rect, fixed bool, clip Rect) {
	_, was := p.elemIndex[n]
	p.placeElement(n, r, fixed)
	if !was {
		p.elems[len(p.elems)-1].clip = &clip
	}
}

// joinRects joins two rectangles, of which one may be empty.
func joinRects(a, b Rect) Rect {
	if a.W <= 0 && a.H <= 0 {
		return b
	}
	if b.W <= 0 && b.H <= 0 {
		return a
	}
	return union(a, b)
}

func hasNoscriptAttr(n *html.Node) bool {
	_, ok := getAttr(n, noscriptAttr)
	return ok
}
