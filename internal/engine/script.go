package engine

import (
	"slices"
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

// ElementBox is what the last layout made of an element, for the
// geometry that scripts ask for, in device pixels on the page, or in the
// viewport when Fixed.
type ElementBox struct {
	// Rect is the border box around its fragments, and Frags the border
	// box of each: one for a block, one a line for an inline box.
	Rect  Rect
	Frags []Rect
	// Raw are the Frags without the transforms that they are in.
	Raw   []Rect
	Fixed bool
	// Inline tells that it is a non-replaced inline box, which has no
	// client area.
	Inline bool
	// Border and Padding are the widths of its sides, top, right, bottom
	// and left, as laid out.
	Border, Padding [4]float64
	// ScrollW and ScrollH are the size of its scrolling area: its padding
	// box with the content that overflows it away from its scroll origin.
	ScrollW, ScrollH float64
}

// Moved returns e moved by dx, dy and then scaled down by s, as from
// device pixels on the page to CSS pixels in the viewport.
func (e ElementBox) Moved(dx, dy, s float64) ElementBox {
	m := func(r Rect) Rect { return Rect{(r.X + dx) / s, (r.Y + dy) / s, r.W / s, r.H / s} }
	e.Rect = m(e.Rect)
	e.Frags = slices.Clone(e.Frags)
	for i, r := range e.Frags {
		e.Frags[i] = m(r)
	}
	e.Raw = slices.Clone(e.Raw)
	for i, r := range e.Raw {
		e.Raw[i] = m(r)
	}
	for i := range 4 {
		e.Border[i] /= s
		e.Padding[i] /= s
	}
	e.ScrollW /= s
	e.ScrollH /= s
	return e
}

// ElementBox returns what the last layout made of element n; false when
// it has no box.
func (p *Page) ElementBox(n *html.Node) (ElementBox, bool) {
	i, ok := p.elemIndex[n]
	if !ok {
		return ElementBox{}, false
	}
	e := p.elems[i]
	eb := ElementBox{Rect: e.r, Frags: slices.Clone(e.frags), Fixed: e.fixed}
	if len(eb.Frags) == 0 {
		eb.Frags = []Rect{e.r}
	}
	eb.Raw = slices.Clone(eb.Frags)
	if e.raw != nil {
		eb.Raw = slices.Clone(e.raw)
	}
	if e.box != nil {
		// The transforms that only translate moved the boxes in the
		// layout.
		var tx, ty float64
		for k := e.box; k != nil; k = k.parent {
			dx, dy := translation(k)
			tx, ty = tx+dx, ty+dy
		}
		for i := range eb.Raw {
			eb.Raw[i] = eb.Raw[i].Translate(-tx, -ty)
		}
	}
	if b := e.box; b != nil {
		eb.Inline = b.kind == kInline
		eb.Border, eb.Padding = b.b, b.p
		if b.cb != nil {
			eb.Border = *b.cb
		}
		var at Point
		if i, ok := p.scrIndex[b]; ok {
			at = p.scr[i].at
		}
		eb.ScrollW, eb.ScrollH = scrollArea(b, at)
		if b.kind == kTable {
			// The client area of a table is its border box, as browsers
			// have it.
			eb.ScrollW += eb.Border[1] + eb.Border[3]
			eb.ScrollH += eb.Border[0] + eb.Border[2]
			eb.Border = [4]float64{}
		}
	}
	return eb, true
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

// ElementsAt returns the elements painted at a point, the one painted
// last first, without those that take no hits: visibility not visible,
// pointer-events none; sx, sy is the scroll position.
func (p *Page) ElementsAt(x, y, sx, sy float64) []*html.Node {
	hits := func(r Rect, x, y float64) bool { return r.Contains(x, y) }
	var out []*html.Node
	for i := len(p.elems) - 1; i >= 0; i-- {
		e := &p.elems[i]
		px, py := x+sx, y+sy
		if e.fixed {
			px, py = x, y
		}
		// Rows and row groups take no hits, as in browsers.
		if e.box != nil && (e.box.st.Visibility != "visible" || e.box.st.PointerEvents == "none" || e.box.kind == kRow || e.box.kind == kRowGroup) ||
			e.clip != nil && !hits(*e.clip, px, py) || !hits(e.r, px, py) {
			continue
		}
		in := len(e.frags) <= 1
		for _, f := range e.frags {
			if hits(f, px, py) {
				in = true
				break
			}
		}
		if in {
			out = append(out, e.node)
		}
	}
	return out
}

// elemRect is where an element was painted.
type elemRect struct {
	node  *html.Node
	box   *Box   // its first box, nil in a frame
	r     Rect   // around frags
	frags []Rect // where each of its boxes or fragments was painted
	raw   []Rect // frags without the transforms they are in, when there are
	fixed bool
	clip  *Rect // where it shows, in a frame or a box that clips
}

// placeElement records where a box of an element is painted, see
// ElementRect.
func (p *Page) placeElement(n *html.Node, b *Box, r Rect, fixed bool) {
	if p.elemIndex == nil {
		p.elemIndex = map[*html.Node]int{}
	}
	if i, ok := p.elemIndex[n]; ok {
		e := &p.elems[i]
		if e.fixed == fixed {
			e.r = joinRects(e.r, r)
			e.frags = append(e.frags, r)
		}
		return
	}
	p.elemIndex[n] = len(p.elems)
	p.elems = append(p.elems, elemRect{node: n, box: b, r: r, frags: []Rect{r}, fixed: fixed})
}

// placeElementIn is placeElement for an element that shows in clip only.
func (p *Page) placeElementIn(n *html.Node, b *Box, r Rect, fixed bool, clip Rect) {
	_, was := p.elemIndex[n]
	p.placeElement(n, b, r, fixed)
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
