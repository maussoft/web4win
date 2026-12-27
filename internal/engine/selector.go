package engine

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// This file parses and matches selectors as Selectors Level 4 defines
// them, on the nodes of the HTML parser.

// specificity is the (ids, classes, types) triple of a selector.
type specificity [3]int

// Less reports whether a is less specific than b.
func (a specificity) Less(b specificity) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

func (a specificity) add(b specificity) specificity {
	return specificity{a[0] + b[0], a[1] + b[1], a[2] + b[2]}
}

func maxSpec(list []*selector) specificity {
	var m specificity
	for _, s := range list {
		if m.Less(s.spec) {
			m = s.spec
		}
	}
	return m
}

// selCtx is what matching depends on besides the element.
type selCtx struct {
	xml bool // an XML document: names and values are case-sensitive
	// targetCurrent holds the scroll markers that are active, which
	// :target-current matches.
	targetCurrent map[*html.Node]bool
	// target is the element that the fragment of the URL of an SVG image
	// names.
	target *html.Node
	// strict parses as selector() of @supports does: an invalid
	// selector in a forgiving list or an unknown -webkit- pseudo-element
	// makes the selector invalid.
	strict bool
	// scope is the scoping root of the @scope rule whose selectors are
	// matched, which :scope matches; nil for the root element.
	scope *html.Node
	// visited is the visited link that :visited matches, and :link not,
	// while the style of an element is matched for its visited link,
	// the link it is in, see visitedStyle; nil for none.
	visited *html.Node
	// host and shadow are the shadow host and root of the shadow tree
	// whose style sheets the selectors are of, nil for the document.
	// The host is featureless there, see compound.featureless.
	host, shadow *html.Node
	// assigned returns the nodes assigned to a slot of the shadow tree,
	// for :has-slotted, see Document.flatAssigned.
	assigned func(slot *html.Node) []*html.Node
	// checked gives the state of a checkbox or radio button that was
	// changed from that of its checked attribute, for :checked.
	checked func(n *html.Node) (on, ok bool)
	// formState gives the states of form controls that scripts know,
	// see SelectorEnv.FormState.
	formState func(n *html.Node, name string) (on, ok bool)
	// liveLang finds the language of an element for :lang() from its
	// attributes, as scripts change them, instead of the marks of the
	// cascade.
	liveLang bool
}

// selector is a complex selector: compounds joined by combinators.
type selector struct {
	parts  []*compound // left to right
	combs  []byte      // combs[i] joins parts[i] and parts[i+1]: ' ', '>', '+' or '~'
	lead   byte        // in :has(), the combinator before parts[0]
	pseudo string      // the pseudo-element
	// states are the pseudo-classes after the pseudo-element, which the
	// pseudo-element itself must match, as ::scroll-button(*):disabled.
	states []string
	never  bool // matches nothing, as ::before:hover
	spec   specificity
	ctx    *selCtx
	// shadow is 's' for a selector of ::slotted(), whose compounds
	// match the slot and arg the element assigned to it, or 'p' for one
	// of ::part(), whose compounds match the shadow host and which
	// selects the elements of its shadow tree with the part names
	// partNames, matching the pseudo-classes partStates; 0 for others.
	// pseudo is then the pseudo-element of the selected element.
	shadow     byte
	arg        *selector
	partNames  []string
	partStates *compound
}

// ended tells that nothing but pseudo-classes and pseudo-elements can
// follow in the selector: it has a pseudo-element.
func (s *selector) ended() bool { return s.pseudo != "" || s.shadow != 0 }

// scrollPseudo tells that pseudo is a scroll button or marker.
func scrollPseudo(pseudo string) bool {
	return strings.HasPrefix(pseudo, "scroll-button(") || pseudo == "scroll-marker" || pseudo == "column::scroll-marker"
}

// PseudoElement returns the pseudo-element of the selector, if any.
func (s *selector) PseudoElement() string { return s.pseudo }

// Specificity returns the specificity of the selector.
func (s *selector) Specificity() specificity { return s.spec }

// Match reports whether the selector matches element n.
func (s *selector) Match(n *html.Node) bool {
	return s.shadow == 0 && s.matchOrigin(n)
}

// matchOrigin reports whether the compounds of the selector match n: the
// element itself, or the slot or host of ::slotted() or ::part().
func (s *selector) matchOrigin(n *html.Node) bool {
	if s.never || n.Type != html.ElementNode {
		return false
	}
	return s.matchAt(len(s.parts)-1, n, nil)
}

// matchAt matches parts[:i+1] with parts[i] at n. With an anchor, as for
// :has(), parts[0] must stand in relation lead to it.
func (s *selector) matchAt(i int, n, anchor *html.Node) bool {
	if !s.parts[i].match(n, s.ctx) {
		return false
	}
	if i == 0 {
		if anchor == nil {
			return true
		}
		switch s.lead {
		case '>':
			return n.Parent == anchor
		case '+':
			return prevElement(n) == anchor
		case '~':
			for p := prevElement(n); p != nil; p = prevElement(p) {
				if p == anchor {
					return true
				}
			}
			return false
		default:
			for p := n.Parent; p != nil; p = p.Parent {
				if p == anchor {
					return true
				}
			}
			return false
		}
	}
	switch s.combs[i-1] {
	case '>':
		p := s.ctx.parent(n)
		return p != nil && s.matchAt(i-1, p, anchor)
	case '+':
		p := prevElement(n)
		return p != nil && s.matchAt(i-1, p, anchor)
	case '~':
		for p := prevElement(n); p != nil; p = prevElement(p) {
			if s.matchAt(i-1, p, anchor) {
				return true
			}
		}
	default:
		for p := s.ctx.parent(n); p != nil; p = s.ctx.parent(p) {
			if s.matchAt(i-1, p, anchor) {
				return true
			}
		}
	}
	return false
}

// selKey is an index key of a selector: '#' and an id, '.' and a class,
// 't' and a lower case tag, '[' and a lower case attribute name, or ':'
// and root.
type selKey struct {
	kind byte
	name string
}

// keys returns the index keys of the rightmost compound of s, one of which
// an element must have to match it, or nil when it has none.
func (s *selector) keys() []selKey {
	return compoundKeys(s.parts[len(s.parts)-1])
}

func compoundKeys(c *compound) []selKey {
	for _, x := range c.subs {
		if x.kind == '#' {
			return []selKey{{'#', x.name}}
		}
	}
	for _, x := range c.subs {
		if x.kind == '.' {
			return []selKey{{'.', x.name}}
		}
	}
	if c.tag != "" {
		return []selKey{{'t', c.tagLower}}
	}
	// Pages have many rules on attributes alone, as [data-color-mode=dark]
	// [data-kbd-chord], and on :root: only elements with the attribute and
	// the root element need to try them.
	for _, x := range c.subs {
		if x.kind == '[' {
			return []selKey{{'[', asciiLower(x.name)}}
		}
	}
	for _, x := range c.subs {
		if x.kind == ':' && x.name == "root" {
			return []selKey{{':', x.name}}
		}
	}
	// An element matches :is() and :where() when it matches one of their
	// selectors: when each of those has keys, the element has one of them.
	for _, x := range c.subs {
		if x.kind != ':' {
			continue
		}
		switch x.name {
		case "is", "where", "matches", "-webkit-any", "-moz-any":
		default:
			continue
		}
		var keys []selKey
		for _, alt := range x.list {
			if alt.never {
				continue
			}
			ks := alt.keys()
			if ks == nil {
				keys = nil
				break
			}
			for _, k := range ks {
				if !slices.Contains(keys, k) {
					keys = append(keys, k)
				}
			}
		}
		if keys != nil {
			return keys
		}
	}
	return nil
}

// compound is a compound selector.
type compound struct {
	tag, tagLower string // "" for any
	universal     bool   // has the type selector *
	anyNS         bool
	ns            string // the namespace URI if not anyNS; "" for none
	subs          []simple
}

// simple is an id, class, attribute or pseudo-class selector.
type simple struct {
	kind byte   // '#', '.', '[' or ':'
	name string // the id, class, attribute or pseudo-class
	// Attribute selectors.
	op        byte // 0 for presence, else '=', '~', '|', '^', '$' or '*'
	val       string
	flag      byte // 'i', 's' or 0
	attrAnyNS bool
	attrNS    string
	// Pseudo-classes.
	list []*selector // of :is(), :not(), :has(), :nth-child(of)
	a, b int         // of :nth-*()
	args []string    // of :lang() and :dir()
}

func (c *compound) match(n *html.Node, ctx *selCtx) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if ctx != nil && ctx.host == n {
		return c.featureless(n, ctx) == fMatch
	}
	if c.tag != "" {
		if htmlElement(n) && !ctx.xml {
			if c.tagLower != n.Data {
				return false
			}
		} else if c.tag != localName(n) {
			return false
		}
	}
	if !c.anyNS && elementNS(n) != c.ns {
		return false
	}
	for i := range c.subs {
		if !c.subs[i].match(n, ctx) {
			return false
		}
	}
	return true
}

func htmlElement(n *html.Node) bool { return n.Namespace == "" }

// parent returns the parent element of n for matching: in a shadow tree
// the host is the parent of the elements at its top, and has none.
func (ctx *selCtx) parent(n *html.Node) *html.Node {
	if ctx == nil || ctx.shadow == nil {
		return parentElement(n)
	}
	switch {
	case n == ctx.host:
		return nil
	case n.Parent == ctx.shadow:
		return ctx.host
	}
	return parentElement(n)
}

// elementNS returns the namespace URI of an element.
func elementNS(n *html.Node) string {
	switch n.Namespace {
	case "":
		return nsXHTML
	case "svg":
		return nsSVG
	case "math":
		return nsMath
	case nsNone:
		return ""
	}
	return n.Namespace
}

func attrNamespace(a html.Attribute) string {
	switch a.Namespace {
	case "xml":
		return "http://www.w3.org/XML/1998/namespace"
	case "xlink":
		return "http://www.w3.org/1999/xlink"
	case "xmlns":
		return "http://www.w3.org/2000/xmlns/"
	}
	return a.Namespace
}

func parentElement(n *html.Node) *html.Node {
	if p := n.Parent; p != nil && p.Type == html.ElementNode {
		return p
	}
	return nil
}

func prevElement(n *html.Node) *html.Node {
	for p := n.PrevSibling; p != nil; p = p.PrevSibling {
		if p.Type == html.ElementNode {
			return p
		}
	}
	return nil
}

func nextElement(n *html.Node) *html.Node {
	for p := n.NextSibling; p != nil; p = p.NextSibling {
		if p.Type == html.ElementNode {
			return p
		}
	}
	return nil
}

// caseInsensitiveAttrs are the attributes whose values HTML compares
// without regard to ASCII case in selectors.
var caseInsensitiveAttrs = map[string]bool{}

func init() {
	for _, a := range strings.Fields(`accept accept-charset align alink axis bgcolor charset checked clear codetype color
		compact declare defer dir direction disabled enctype face frame hreflang http-equiv lang language link media method
		multiple nohref noresize noshade nowrap readonly rel rev rules scope scrolling selected shape target text type
		valign valuetype vlink`) {
		caseInsensitiveAttrs[a] = true
	}
}

func (x *simple) match(n *html.Node, ctx *selCtx) bool {
	switch x.kind {
	case '#':
		for _, a := range n.Attr {
			if a.Key == "id" && a.Namespace == "" {
				return a.Val == x.name
			}
		}
		return false
	case '.':
		for _, a := range n.Attr {
			if a.Key == "class" && a.Namespace == "" {
				return hasToken(a.Val, x.name)
			}
		}
		return false
	case '[':
		return x.matchAttr(n, ctx)
	}
	return x.matchPseudo(n, ctx)
}

// hasToken tells whether want is one of the words of v that are
// separated by HTML white space, without splitting v.
func hasToken(v, want string) bool {
	if want == "" {
		return false
	}
	for i := 0; i < len(v); {
		for i < len(v) && isHTMLSpaceByte(v[i]) {
			i++
		}
		j := i
		for j < len(v) && !isHTMLSpaceByte(v[j]) {
			j++
		}
		if j-i == len(want) && v[i:j] == want {
			return true
		}
		i = j
	}
	return false
}

func isHTMLSpaceByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

func isHTMLSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\f' || r == '\r'
}

func (x *simple) matchAttr(n *html.Node, ctx *selCtx) bool {
	name := x.name
	inHTML := htmlElement(n) && !ctx.xml
	if inHTML {
		name = asciiLower(name)
	}
	for _, a := range n.Attr {
		if a.Key != name || a.Key == langAttr {
			continue
		}
		if !x.attrAnyNS && attrNamespace(a) != x.attrNS {
			continue
		}
		if x.op == 0 {
			return true
		}
		ci := x.flag == 'i' || x.flag == 0 && inHTML && caseInsensitiveAttrs[name] && a.Namespace == ""
		v, want := a.Val, x.val
		if ci {
			v, want = asciiLower(v), asciiLower(want)
		}
		var ok bool
		switch x.op {
		case '=':
			ok = v == want
		case '~':
			ok = want != "" && !strings.ContainsAny(want, " \t\n\r\f") && hasToken(v, want)
		case '|':
			ok = v == want || strings.HasPrefix(v, want+"-")
		case '^':
			ok = want != "" && strings.HasPrefix(v, want)
		case '$':
			ok = want != "" && strings.HasSuffix(v, want)
		case '*':
			ok = want != "" && strings.Contains(v, want)
		}
		if ok {
			return true
		}
	}
	return false
}

func (x *simple) matchPseudo(n *html.Node, ctx *selCtx) bool {
	if ctx != nil && ctx.formState != nil && formStatePseudo[x.name] {
		if on, ok := ctx.formState(n, x.name); ok {
			return on
		}
	}
	switch x.name {
	case "target":
		return ctx != nil && ctx.target != nil && ctx.target == n
	case "target-current":
		return ctx.targetCurrent[n]
	case "has-slotted":
		if ctx == nil || ctx.assigned == nil || n.DataAtom != atom.Slot || !htmlElement(n) {
			return false
		}
		nodes := ctx.assigned(n)
		if x.list == nil {
			return len(nodes) > 0
		}
		// The selectors match the elements in the tree of the host.
		return ctx.outside(func() bool {
			return slices.ContainsFunc(nodes, func(c *html.Node) bool { return matchAny(x.list, c) })
		})
	case "is", "where", "matches", "-webkit-any", "-moz-any":
		for _, s := range x.list {
			if s.Match(n) {
				return true
			}
		}
		return false
	case "not":
		for _, s := range x.list {
			if s.Match(n) {
				return false
			}
		}
		return true
	case "has":
		// Links count as unvisited in :has().
		if ctx != nil && ctx.visited != nil {
			old := ctx.visited
			ctx.visited = nil
			defer func() { ctx.visited = old }()
		}
		for _, s := range x.list {
			if ctx != nil && ctx.host == n {
				if matchHasIn(s, ctx.shadow) {
					return true
				}
				continue
			}
			if matchHas(s, n) {
				return true
			}
		}
		return false
	case "scope":
		if ctx != nil && ctx.scope != nil {
			return n == ctx.scope
		}
		return isRootElement(n)
	case "root":
		return isRootElement(n)
	case "host":
		return ctx != nil && ctx.host == n && (x.list == nil || ctx.matchHost(x.list, n))
	case "host-context":
		if ctx == nil || ctx.host != n {
			return false
		}
		for a := n; a != nil; a = parentElement(a) {
			if ctx.matchHost(x.list, a) {
				return true
			}
		}
		return false
	case "empty", "blank":
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch c.Type {
			case html.ElementNode:
				return false
			case html.TextNode:
				if x.name == "empty" && c.Data != "" || strings.TrimLeft(c.Data, " \t\n\r\f") != "" {
					return false
				}
			}
		}
		return true
	case "first-child":
		return prevElement(n) == nil
	case "last-child":
		return nextElement(n) == nil
	case "only-child":
		return prevElement(n) == nil && nextElement(n) == nil
	case "first-of-type":
		return nthIndex(n, false, sameType, nil) == 1
	case "last-of-type":
		return nthIndex(n, true, sameType, nil) == 1
	case "only-of-type":
		return nthIndex(n, false, sameType, nil) == 1 && nthIndex(n, true, sameType, nil) == 1
	case "nth-child", "nth-last-child":
		if x.list != nil && !matchAny(x.list, n) {
			return false
		}
		return nthMatch(x.a, x.b, nthIndex(n, x.name == "nth-last-child", nil, x.list))
	case "nth-of-type", "nth-last-of-type":
		return nthMatch(x.a, x.b, nthIndex(n, x.name == "nth-last-of-type", sameType, nil))
	case "lang":
		lang, ok := getAttr(n, langAttr)
		if ctx != nil && ctx.liveLang {
			lang, ok = liveLanguage(n)
		}
		if !ok {
			return false
		}
		for _, r := range x.args {
			if langMatches(r, lang) {
				return true
			}
		}
		return false
	case "heading":
		lv := headingLevel(n)
		if lv == 0 {
			return false
		}
		if x.args == nil {
			return true
		}
		return slices.Contains(x.args, strconv.Itoa(lv))
	case "dir":
		return x.args[0] == directionality(n)
	case "state":
		return hasCustomState(n, x.args[0])
	case "link":
		return isLink(n) && (ctx == nil || ctx.visited != n)
	case "any-link":
		return isLink(n)
	case "visited":
		return ctx != nil && ctx.visited == n
	case "checked":
		if ctx != nil && ctx.checked != nil && isCheckable(n) {
			if on, ok := ctx.checked(n); ok {
				return on
			}
		}
		return isCheckedAttr(n)
	case "default":
		if isCheckedAttr(n) {
			return true
		}
		if isSubmitButton(n) {
			if f := FormOf(n); f != nil {
				var first *html.Node
				walkElements(f, func(o *html.Node) {
					if first == nil && isSubmitButton(o) && FormOf(o) == f {
						first = o
					}
				})
				return first == n
			}
		}
		return false
	case "indeterminate":
		if htmlElement(n) && n.DataAtom == atom.Progress {
			_, ok := getAttr(n, "value")
			return !ok
		}
		return false
	case "disabled":
		return isDisabled(n)
	case "enabled":
		return canBeDisabled(n) && !isDisabled(n)
	case "required", "optional":
		if !requirable(n) {
			return false
		}
		_, ok := getAttr(n, "required")
		return ok == (x.name == "required")
	case "read-write":
		return readWrite(n)
	case "read-only":
		return !readWrite(n)
	case "placeholder-shown":
		if !htmlElement(n) || n.DataAtom != atom.Input && n.DataAtom != atom.Textarea {
			return false
		}
		if _, ok := getAttr(n, "placeholder"); !ok {
			return false
		}
		if n.DataAtom == atom.Textarea {
			return textContent(n) == ""
		}
		return attrVal(n, "value") == ""
	case "open", "closed":
		if !htmlElement(n) || n.DataAtom != atom.Details && n.DataAtom != atom.Dialog {
			return false
		}
		_, ok := getAttr(n, "open")
		return ok == (x.name == "open")
	case "defined":
		return customElementDefined(n)
	}
	// User actions, script and states this engine does not have.
	return false
}

// formStatePseudo are the pseudo-classes of the states of form controls
// that SelectorEnv.FormState may give.
var formStatePseudo = map[string]bool{
	"checked": true, "indeterminate": true, "default": true, "valid": true, "invalid": true, "in-range": true, "out-of-range": true,
	"placeholder-shown": true, "user-valid": true, "user-invalid": true, "required": true, "optional": true, "read-write": true, "read-only": true,
	"autofill": true,
}

// isLink tells that n is a hyperlink: an a or area with an href.
func isLink(n *html.Node) bool {
	if !htmlElement(n) || n.DataAtom != atom.A && n.DataAtom != atom.Area {
		return false
	}
	_, ok := getAttr(n, "href")
	return ok
}

// matchHas matches the relative selector s of :has() at the anchor n.
func matchHas(s *selector, n *html.Node) bool { return matchHasIn(s, n) }

// matchHasIn matches the relative selector s of :has() at the anchor n,
// which is a shadow root for the shadow host, whose children its tree
// has.
func matchHasIn(s *selector, n *html.Node) bool {
	last := len(s.parts) - 1
	var walk func(c *html.Node) bool
	walk = func(c *html.Node) bool {
		for ; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if s.matchAt(last, c, n) || walk(c.FirstChild) {
				return true
			}
		}
		return false
	}
	if s.lead == '+' || s.lead == '~' {
		return walk(n.NextSibling)
	}
	return walk(n.FirstChild)
}

func matchAny(list []*selector, n *html.Node) bool {
	for _, s := range list {
		if s.Match(n) {
			return true
		}
	}
	return false
}

// localName is the local name of an element: the name of one in a
// namespace other than HTML can have a prefix.
func localName(n *html.Node) string {
	if n.Namespace != "" && n.Namespace != nsNone {
		if i := strings.IndexByte(n.Data, ':'); i > 0 {
			return n.Data[i+1:]
		}
	}
	return n.Data
}

func sameType(a, b *html.Node) bool { return a.Data == b.Data && a.Namespace == b.Namespace }

// nthIndex returns the 1-based position of n among its element siblings,
// from the end if last, counting those of the same type if same is set
// or those that match of.
func nthIndex(n *html.Node, last bool, same func(a, b *html.Node) bool, of []*selector) int {
	i := 1
	step := prevElement
	if last {
		step = nextElement
	}
	for p := step(n); p != nil; p = step(p) {
		switch {
		case same != nil:
			if same(p, n) {
				i++
			}
		case of != nil:
			if matchAny(of, p) {
				i++
			}
		default:
			i++
		}
	}
	return i
}

// nthMatch reports whether i is a*k+b for some k >= 0.
func nthMatch(a, b, i int) bool {
	if a == 0 {
		return i == b
	}
	d := i - b
	return d/a >= 0 && d%a == 0
}

// langMatches matches a language range against a language tag by the
// extended filtering of RFC 4647; both are lower case.
func langMatches(rng, tag string) bool {
	if rng == "*" {
		return tag != ""
	}
	r := strings.Split(rng, "-")
	t := strings.Split(tag, "-")
	if r[0] != "*" && r[0] != t[0] {
		return false
	}
	ri, ti := 1, 1
	for ri < len(r) {
		switch {
		case r[ri] == "*":
			ri++
		case ti >= len(t):
			return false
		case r[ri] == t[ti]:
			ri++
			ti++
		case len(t[ti]) == 1:
			return false
		default:
			ti++
		}
	}
	return true
}

// directionality returns the directionality of an element, "ltr" or
// "rtl", as HTML defines it.
func directionality(n *html.Node) string {
	for ; n != nil && n.Type == html.ElementNode; n = n.Parent {
		v, ok := getAttr(n, "dir")
		if !htmlElement(n) {
			v, ok = "", false
		}
		v = asciiLower(strings.TrimSpace(v))
		switch {
		case v == "ltr" || v == "rtl":
			return v
		case v == "auto" || !ok && n.DataAtom == atom.Bdi:
			if n.DataAtom == atom.Textarea || n.DataAtom == atom.Input {
				val := attrVal(n, "value")
				if n.DataAtom == atom.Textarea {
					val = textContent(n)
				}
				if d := strongDirection(val); d != "" {
					return d
				}
				return "ltr"
			}
			if d := autoDirection(n); d != "" {
				return d
			}
			return "ltr"
		}
	}
	return "ltr"
}

// autoDirection returns the direction of the first strong character in
// the text of n, skipping elements with a direction of their own.
func autoDirection(n *html.Node) string {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case html.TextNode:
			if d := strongDirection(c.Data); d != "" {
				return d
			}
		case html.ElementNode:
			if htmlElement(c) {
				switch c.DataAtom {
				case atom.Bdi, atom.Script, atom.Style, atom.Textarea:
					continue
				}
				if v, ok := getAttr(c, "dir"); ok {
					switch asciiLower(strings.TrimSpace(v)) {
					case "ltr", "rtl", "auto":
						continue
					}
				}
			}
			if d := autoDirection(c); d != "" {
				return d
			}
		}
	}
	return ""
}

// strongDirection returns the direction of the first strong character
// of s, or "".
func strongDirection(s string) string {
	for _, r := range s {
		switch {
		case r == 0x200f || r == 0x61c: // the right-to-left and Arabic letter marks
			return "rtl"
		case r == 0x200e: // the left-to-right mark
			return "ltr"
		case unicode.In(r, unicode.Hebrew, unicode.Arabic, unicode.Syriac, unicode.Thaana, unicode.Nko, unicode.Samaritan, unicode.Mandaic) ||
			r >= 0xFB1D && r <= 0xFDFF || r >= 0xFE70 && r <= 0xFEFF:
			if unicode.IsLetter(r) {
				return "rtl"
			}
		case unicode.IsLetter(r):
			return "ltr"
		}
	}
	return ""
}

func isCheckedAttr(n *html.Node) bool {
	if !htmlElement(n) {
		return false
	}
	switch n.DataAtom {
	case atom.Input:
		t := asciiLower(attrVal(n, "type"))
		if t != "checkbox" && t != "radio" {
			return false
		}
		_, ok := getAttr(n, "checked")
		return ok
	case atom.Option:
		_, ok := getAttr(n, "selected")
		return ok
	}
	return false
}

func isSubmitButton(n *html.Node) bool {
	if !htmlElement(n) {
		return false
	}
	t := asciiLower(strings.TrimSpace(attrVal(n, "type")))
	switch n.DataAtom {
	case atom.Button:
		return t == "submit" || t != "reset" && t != "button"
	case atom.Input:
		return t == "submit" || t == "image"
	}
	return false
}

func canBeDisabled(n *html.Node) bool {
	if _, face := getAttr(n, CEFormAttr); face {
		return true
	}
	if !htmlElement(n) {
		return false
	}
	switch n.DataAtom {
	case atom.Button, atom.Input, atom.Select, atom.Textarea, atom.Optgroup, atom.Option, atom.Fieldset:
		return true
	}
	return false
}

// isDisabled tells whether a form control is disabled, by its attribute
// or by that of a fieldset or optgroup around it.
func isDisabled(n *html.Node) bool {
	if !canBeDisabled(n) {
		return false
	}
	if _, ok := getAttr(n, "disabled"); ok {
		return true
	}
	switch n.DataAtom {
	case atom.Optgroup, atom.Option:
		// In a disabled optgroup of its select, or a disabled select, but
		// not in an option.
		group := n.DataAtom == atom.Optgroup
		for p := n.Parent; p != nil && p.Type == html.ElementNode && htmlElement(p); p = p.Parent {
			switch p.DataAtom {
			case atom.Option, atom.Hr, atom.Datalist:
				return false
			case atom.Select:
				return isDisabled(p)
			case atom.Optgroup:
				if group {
					return false // an optgroup in an optgroup is not of the select
				}
				if !group {
					if _, ok := getAttr(p, "disabled"); ok {
						return true
					}
					group = true
				}
			}
		}
		return false
	}
	// In a disabled fieldset, outside its first legend.
	child := n
	for p := n.Parent; p != nil && p.Type == html.ElementNode; child, p = p, p.Parent {
		if p.DataAtom != atom.Fieldset || !htmlElement(p) {
			continue
		}
		if _, ok := getAttr(p, "disabled"); !ok {
			continue
		}
		var legend *html.Node
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && c.DataAtom == atom.Legend {
				legend = c
				break
			}
		}
		if legend == nil || child != legend {
			return true
		}
	}
	return false
}

// requirable tells whether the required attribute applies to n.
func requirable(n *html.Node) bool {
	if !htmlElement(n) {
		return false
	}
	switch n.DataAtom {
	case atom.Select, atom.Textarea:
		return true
	case atom.Input:
		switch asciiLower(strings.TrimSpace(attrVal(n, "type"))) {
		case "hidden", "range", "color", "submit", "image", "reset", "button":
			return false
		}
		return true
	}
	return false
}

// readWrite tells whether n matches :read-write: a text control that is
// not read-only or disabled, or an editable element.
func readWrite(n *html.Node) bool {
	if !htmlElement(n) {
		return false
	}
	switch n.DataAtom {
	case atom.Input:
		switch asciiLower(strings.TrimSpace(attrVal(n, "type"))) {
		case "", "text", "search", "url", "tel", "email", "password", "date", "month", "week", "time", "datetime-local", "number":
		default:
			return false
		}
		fallthrough
	case atom.Textarea:
		_, ro := getAttr(n, "readonly")
		return !ro && !isDisabled(n)
	}
	for p := n; p != nil && p.Type == html.ElementNode; p = p.Parent {
		if v, ok := getAttr(p, "contenteditable"); ok {
			switch asciiLower(v) {
			case "", "true", "plaintext-only":
				return true
			case "false":
				return false
			}
		}
	}
	return false
}

// Parsing.

var errSelector = errors.New("invalid selector")

// parseSelector parses a complex selector. ns maps the namespace prefixes
// of the style sheet to their URI, "" the default namespace; with a nil
// ns any prefix is accepted.
func parseSelector(text string, ns map[string]string, ctx *selCtx) (*selector, error) {
	p := &selParser{s: text, ns: ns, ctx: ctx}
	s := p.complex(false, false)
	if p.err || p.i < len(p.s) {
		return nil, errSelector
	}
	return s, nil
}

type selParser struct {
	s   string
	i   int
	ns  map[string]string
	ctx *selCtx
	err bool
	// inHas is set in the argument of :has(), where another :has() is
	// not valid.
	inHas bool
}

func (p *selParser) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

func (p *selParser) peekAt(k int) byte {
	if p.i+k < len(p.s) {
		return p.s[p.i+k]
	}
	return 0
}

// ws skips white space and comments and reports whether there was any
// white space.
func (p *selParser) ws() bool {
	any := false
	for p.i < len(p.s) {
		switch c := p.s[p.i]; {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
			p.i++
			any = true
		case c == '/' && p.peekAt(1) == '*':
			end := strings.Index(p.s[p.i+2:], "*/")
			if end < 0 {
				p.i = len(p.s)
			} else {
				p.i += end + 4
			}
		default:
			return any
		}
	}
	return any
}

func isNameStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c >= 0x80
}

func isNameChar(c byte) bool {
	return isNameStart(c) || c >= '0' && c <= '9' || c == '-'
}

func (p *selParser) validEscape(k int) bool {
	return p.peekAt(k) == '\\' && p.peekAt(k+1) != '\n' && p.peekAt(k+1) != '\r' && p.peekAt(k+1) != '\f'
}

// identStart reports whether an identifier starts at the position.
func (p *selParser) identStart() bool {
	c := p.peek()
	switch {
	case c == '-':
		n := p.peekAt(1)
		return isNameStart(n) || n == '-' || p.validEscape(1)
	case isNameStart(c):
		return true
	case c == '\\':
		return p.validEscape(0)
	}
	return false
}

// name reads name characters and escapes.
func (p *selParser) name() string {
	// Without escapes, the name is a part of the text.
	start := p.i
	for p.i < len(p.s) && isNameChar(p.s[p.i]) {
		p.i++
	}
	if !p.validEscape(0) {
		return p.s[start:p.i]
	}
	var b strings.Builder
	b.WriteString(p.s[start:p.i])
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case isNameChar(c):
			b.WriteByte(c)
			p.i++
		case p.validEscape(0):
			p.i++
			b.WriteRune(p.escape())
		default:
			return b.String()
		}
	}
	return b.String()
}

// escape reads an escape after its backslash.
func (p *selParser) escape() rune {
	if p.i >= len(p.s) {
		return utf8.RuneError
	}
	h := 0
	for h < 6 && p.i+h < len(p.s) && isHex(p.s[p.i+h]) {
		h++
	}
	if h == 0 {
		r, size := utf8.DecodeRuneInString(p.s[p.i:])
		p.i += size
		return r
	}
	v, _ := strconv.ParseUint(p.s[p.i:p.i+h], 16, 32)
	p.i += h
	if c := p.peek(); c == ' ' || c == '\t' || c == '\n' || c == '\f' {
		p.i++
	} else if c == '\r' {
		p.i++
		if p.peek() == '\n' {
			p.i++
		}
	}
	if v == 0 || v > 0x10FFFF || v >= 0xD800 && v <= 0xDFFF {
		return utf8.RuneError
	}
	return rune(v)
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func (p *selParser) ident() (string, bool) {
	if !p.identStart() {
		return "", false
	}
	return p.name(), true
}

// str reads a quoted string.
func (p *selParser) str() (string, bool) {
	q := p.peek()
	if q != '"' && q != '\'' {
		return "", false
	}
	p.i++
	var b strings.Builder
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case c == q:
			p.i++
			return b.String(), true
		case c == '\n':
			return "", false
		case c == '\\':
			p.i++
			if p.peek() == '\n' {
				p.i++
			} else if p.i < len(p.s) {
				b.WriteRune(p.escape())
			}
		default:
			b.WriteByte(c)
			p.i++
		}
	}
	return b.String(), true // closed by the end
}

func (p *selParser) fail() *selector {
	p.err = true
	return nil
}

func atSelectorEnd(c byte) bool { return c == 0 || c == ',' || c == ')' }

// complex parses a complex selector, a relative one if relative is set.
// inner is set in the argument of a pseudo-class.
func (p *selParser) complex(relative, inner bool) *selector {
	s := &selector{ctx: p.ctx, lead: ' '}
	p.ws()
	if relative {
		if c := p.peek(); c == '>' || c == '+' || c == '~' {
			s.lead = c
			p.i++
			p.ws()
		}
	}
	var untyped []*compound // the compounds without a type selector
	for {
		typed := p.peek() == '*' || p.peek() == '|' || p.identStart()
		c := p.compound(s, inner)
		if c == nil {
			return p.fail()
		}
		s.parts = append(s.parts, c)
		if !typed {
			untyped = append(untyped, c)
		}
		space := p.ws()
		if atSelectorEnd(p.peek()) {
			break
		}
		if s.ended() {
			return p.fail() // nothing comes after a pseudo-element
		}
		switch c := p.peek(); c {
		case '>', '+', '~':
			s.combs = append(s.combs, c)
			p.i++
			p.ws()
		default:
			if !space {
				return p.fail()
			}
			s.combs = append(s.combs, ' ')
		}
	}
	if uri, ok := p.ns[""]; ok && inner {
		// In the arguments of pseudo-classes the default namespace
		// applies to the compounds other than the subject.
		for _, c := range untyped {
			if c != s.parts[len(s.parts)-1] {
				c.anyNS, c.ns = false, uri
			}
		}
	}
	return s
}

// compound parses a compound selector of s and adds its specificity.
func (p *selParser) compound(s *selector, inner bool) *compound {
	c := &compound{anyNS: true}
	empty := true
	// A type selector, with a namespace.
	if p.peek() == '*' || p.peek() == '|' || p.identStart() {
		var prefix, local string
		hasPrefix := false
		if p.peek() == '|' {
			hasPrefix = true
			p.i++
		} else {
			if p.peek() == '*' {
				p.i++
				local = "*"
			} else {
				local, _ = p.ident()
			}
			if p.peek() == '|' && p.peekAt(1) != '=' {
				hasPrefix, prefix = true, local
				p.i++
			}
		}
		if hasPrefix {
			if p.peek() == '*' {
				p.i++
				local = "*"
			} else if l, ok := p.ident(); ok {
				local = l
			} else {
				p.fail()
				return nil
			}
			switch prefix {
			case "*":
			case "":
				c.anyNS, c.ns = false, ""
			default:
				if p.ns != nil {
					uri, ok := p.ns[prefix]
					if !ok {
						p.fail()
						return nil
					}
					c.anyNS, c.ns = false, uri
				}
			}
		} else if uri, ok := p.ns[""]; ok {
			c.anyNS, c.ns = false, uri
		}
		if local != "*" {
			c.tag, c.tagLower = local, asciiLower(local)
			s.spec[2]++
		} else {
			c.universal = true
		}
		empty = false
	} else if uri, ok := p.ns[""]; ok && !inner {
		// The default namespace applies without a type selector too,
		// outside the arguments of pseudo-classes.
		c.anyNS, c.ns = false, uri
	}
	for {
		switch p.peek() {
		case '#':
			if s.ended() {
				p.fail()
				return nil
			}
			p.i++
			if !p.identStart() {
				p.fail()
				return nil
			}
			c.subs = append(c.subs, simple{kind: '#', name: p.name()})
			s.spec[0]++
		case '.':
			if s.ended() {
				p.fail()
				return nil
			}
			p.i++
			name, ok := p.ident()
			if !ok {
				p.fail()
				return nil
			}
			c.subs = append(c.subs, simple{kind: '.', name: name})
			s.spec[1]++
		case '[':
			if s.ended() {
				p.fail()
				return nil
			}
			p.i++
			x, ok := p.attr()
			if !ok {
				p.fail()
				return nil
			}
			c.subs = append(c.subs, x)
			s.spec[1]++
		case '&':
			// Outside a nested rule, & is :scope.
			p.i++
			c.subs = append(c.subs, simple{kind: ':', name: "scope"})
			s.spec[1]++
		case ':':
			if !p.pseudo(s, c, inner) {
				p.fail()
				return nil
			}
		default:
			if empty && len(c.subs) == 0 && !s.ended() {
				return nil
			}
			return c
		}
		empty = false
	}
}

// attr parses an attribute selector after its [.
func (p *selParser) attr() (simple, bool) {
	x := simple{kind: '[', attrNS: ""}
	p.ws()
	var prefix string
	hasPrefix := false
	if p.peek() == '|' {
		hasPrefix = true
		p.i++
	} else if p.peek() == '*' && p.peekAt(1) == '|' {
		hasPrefix, prefix = true, "*"
		p.i += 2
	}
	name, ok := p.ident()
	if !ok {
		return x, false
	}
	if !hasPrefix && p.peek() == '|' && p.peekAt(1) != '=' {
		p.i++
		hasPrefix, prefix = true, name
		if name, ok = p.ident(); !ok {
			return x, false
		}
	}
	x.name = name
	if hasPrefix {
		switch prefix {
		case "*":
			x.attrAnyNS = true
		case "":
		default:
			if p.ns == nil {
				x.attrAnyNS = true
			} else if uri, ok := p.ns[prefix]; ok {
				x.attrNS = uri
			} else {
				return x, false
			}
		}
	}
	p.ws()
	if p.peek() == ']' {
		p.i++
		return x, true
	}
	switch c := p.peek(); c {
	case '=':
		x.op = '='
		p.i++
	case '~', '|', '^', '$', '*':
		if p.peekAt(1) != '=' {
			return x, false
		}
		x.op = c
		p.i += 2
	default:
		return x, false
	}
	p.ws()
	if v, ok := p.str(); ok {
		x.val = v
	} else if v, ok := p.ident(); ok {
		x.val = v
	} else {
		return x, false
	}
	p.ws()
	if p.identStart() {
		f, _ := p.ident()
		switch asciiLower(f) {
		case "i":
			x.flag = 'i'
		case "s":
			x.flag = 's'
		default:
			return x, false
		}
		p.ws()
	}
	if p.peek() != ']' {
		return x, false
	}
	p.i++
	return x, true
}

// The pseudo-classes and elements that are known, by kind.
var (
	plainPseudoClasses = map[string]bool{}
	funcPseudoClasses  = map[string]bool{}
	pseudoElements     = map[string]bool{}
	funcPseudoElements = map[string]bool{}
)

func init() {
	for _, p := range strings.Fields(`active any-link autofill blank checked closed current default defined disabled
		empty enabled first first-child first-of-type focus focus-visible focus-within fullscreen future host hover
		heading in-range indeterminate invalid last-child last-of-type left link local-link modal muted only-child only-of-type
		open optional out-of-range past paused picture-in-picture placeholder-shown playing popover-open read-only
		read-write required right root scope has-slotted seeking stalled buffering target target-current target-within user-invalid user-valid valid
		visited volume-locked -moz-focusring -webkit-autofill -moz-placeholder -moz-ui-invalid -moz-any-link`) {
		plainPseudoClasses[p] = true
	}
	for _, p := range strings.Fields(`not is where matches -webkit-any -moz-any has nth-child nth-last-child nth-of-type
		nth-last-of-type nth-col nth-last-col lang dir heading host host-context has-slotted state current`) {
		funcPseudoClasses[p] = true
	}
	for _, p := range strings.Fields(`before after first-letter first-line marker placeholder selection backdrop
		file-selector-button slider-track slider-fill slider-thumb cue grammar-error spelling-error target-text details-content checkmark picker-icon
		scroll-marker scroll-marker-group column view-transition -moz-selection -moz-focus-inner -moz-placeholder
		-moz-range-thumb -moz-range-track -moz-range-progress -moz-color-swatch -moz-list-bullet -ms-clear -ms-reveal
		-ms-expand -ms-input-placeholder -webkit-slider-thumb -webkit-slider-runnable-track -webkit-inner-spin-button
		-webkit-outer-spin-button -webkit-search-cancel-button -webkit-search-decoration -webkit-input-placeholder
		-webkit-file-upload-button -webkit-details-marker -webkit-scrollbar -webkit-scrollbar-thumb -webkit-scrollbar-track
		-webkit-scrollbar-button -webkit-scrollbar-corner -webkit-scrollbar-track-piece -webkit-resizer
		-webkit-color-swatch -webkit-color-swatch-wrapper -webkit-progress-bar -webkit-progress-value
		-webkit-meter-bar -webkit-meter-optimum-value -webkit-meter-suboptimum-value -webkit-meter-even-less-good-value`) {
		pseudoElements[p] = true
	}
	for _, p := range strings.Fields(`part slotted highlight cue picker view-transition-group view-transition-image-pair
		view-transition-old view-transition-new scroll-button`) {
		funcPseudoElements[p] = true
	}
}

// pseudo parses a pseudo-class or element at the ':'.
func (p *selParser) pseudo(s *selector, c *compound, inner bool) bool {
	p.i++
	double := p.peek() == ':'
	if double {
		p.i++
	}
	name, ok := p.ident()
	if !ok {
		return false
	}
	name = asciiLower(name)
	fn := p.peek() == '('
	if fn {
		p.i++
	}
	legacy := !double && (name == "before" || name == "after" || name == "first-letter" || name == "first-line")
	if double || legacy {
		if double && !fn && name == "marker" && (s.pseudo == "before" || s.pseudo == "after") && !inner {
			// The marker of a ::before or ::after that is a list item.
			s.pseudo += "::marker"
			s.spec[2]++
			return true
		}
		if double && !fn && s.pseudo == "details-content" && !inner &&
			(name == "before" || name == "after" || name == "first-letter" || name == "first-line") {
			// The ::details-content of a details is tree-abiding, like an
			// element.
			s.pseudo += "::" + name
			s.spec[2]++
			return true
		}
		if double && !fn && name == "scroll-marker" && s.pseudo == "column" && !inner {
			// The scroll marker of each column of a multi-column container.
			s.pseudo += "::scroll-marker"
			s.spec[2]++
			return true
		}
		if double && !fn && s.shadow != 0 && s.pseudo == "" && !inner && shadowSubPseudo(s.shadow, name) {
			// The pseudo-element of the element that ::part() or
			// ::slotted() selects.
			s.pseudo = name
			s.spec[2]++
			return true
		}
		if inner || s.ended() {
			return false
		}
		switch {
		case fn && (name == "slotted" || name == "part"):
			args, ok := p.args()
			return ok && p.shadowPseudo(s, name, args)
		case fn && name == "scroll-button":
			args, ok := p.args()
			arg := asciiLower(strings.Trim(args, " \t\n\r\f"))
			switch arg {
			case "*", "up", "down", "left", "right", "block-start", "block-end", "inline-start", "inline-end":
			default:
				return false
			}
			if !ok {
				return false
			}
			s.pseudo = name + "(" + arg + ")"
			s.spec[2]++
			return true
		case fn && funcPseudoElements[name]:
			if _, ok := p.args(); !ok {
				return false
			}
		case fn:
			return false
		case !pseudoElements[name] && (!strings.HasPrefix(name, "-webkit-") || p.ctx != nil && p.ctx.strict):
			return false
		}
		s.pseudo = name
		s.spec[2]++
		return true
	}
	if s.shadow != 0 && s.pseudo == "" {
		switch {
		case s.shadow == 's' || name == "has" || structuralPseudo(name):
			// Nothing follows ::slotted(), and ::part() takes only
			// the pseudo-classes of the element by itself.
			return false
		}
		if s.partStates == nil {
			s.partStates = &compound{anyNS: true}
		}
		c = s.partStates
	} else if s.pseudo != "" {
		if scrollPseudo(s.pseudo) && !fn {
			// The states of a scroll button or marker, which are known.
			switch name {
			case "enabled", "disabled", "target-current":
				s.states = append(s.states, name)
				s.spec[1]++
				return true
			}
		}
		// Only user actions may follow a pseudo-element; they never match.
		switch name {
		case "hover", "active", "focus", "focus-visible", "focus-within":
			s.never = true
			return !fn
		}
		return false
	}
	if !fn {
		if !plainPseudoClasses[name] {
			return false
		}
		c.subs = append(c.subs, simple{kind: ':', name: name})
		s.spec[1]++
		return true
	}
	if !funcPseudoClasses[name] {
		return false
	}
	args, ok := p.args()
	if !ok {
		return false
	}
	x := simple{kind: ':', name: name}
	sub := &selParser{s: args, ns: p.ns, ctx: p.ctx, inHas: p.inHas}
	switch name {
	case "is", "where", "matches", "-webkit-any", "-moz-any":
		// A forgiving list: what is not valid is left out.
		for _, a := range splitTopLevel(args) {
			sp := &selParser{s: a, ns: p.ns, ctx: p.ctx, inHas: p.inHas}
			if sel := sp.complex(false, true); !sp.err && sp.i == len(sp.s) && sel != nil {
				x.list = append(x.list, sel)
			} else if p.ctx != nil && p.ctx.strict {
				return false
			}
		}
		if x.list == nil {
			x.list = []*selector{}
		}
		if name != "where" {
			s.spec = s.spec.add(maxSpec(x.list))
		}
	case "has-slotted":
		x.list = sub.list(false)
		if x.list == nil {
			return false
		}
		s.spec[1]++
	case "not", "has":
		if name == "has" {
			if p.inHas {
				return false
			}
			sub.inHas = true
		}
		x.list = sub.list(name == "has")
		if x.list == nil {
			return false
		}
		s.spec = s.spec.add(maxSpec(x.list))
	case "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type", "nth-col", "nth-last-col":
		anb, of := args, ""
		if i := strings.Index(asciiLower(args), "of"); i >= 0 && (name == "nth-child" || name == "nth-last-child") {
			anb, of = args[:i], args[i+2:]
			if strings.TrimRight(anb, " \t\n\r\f") == anb || of == "" || isNameChar(of[0]) || of[0] == '\\' {
				return false
			}
		}
		a, b, ok := parseNth(anb)
		if !ok {
			return false
		}
		x.a, x.b = a, b
		if of != "" {
			sp := &selParser{s: of, ns: p.ns, ctx: p.ctx, inHas: p.inHas}
			x.list = sp.list(false)
			if x.list == nil {
				return false
			}
			s.spec = s.spec.add(maxSpec(x.list))
		}
		s.spec[1]++
		if name == "nth-col" || name == "nth-last-col" {
			x.name = "never"
		}
	case "lang":
		for _, a := range splitTopLevel(args) {
			sp := &selParser{s: a}
			sp.ws()
			v, ok := sp.str()
			if !ok {
				if v, ok = sp.ident(); !ok {
					return false
				}
			}
			sp.ws()
			if sp.i < len(sp.s) {
				return false
			}
			x.args = append(x.args, asciiLower(v))
		}
		s.spec[1]++
	case "heading":
		// The levels, a list of integers.
		for _, a := range splitTopLevel(args) {
			v, err := strconv.Atoi(strings.Trim(a, " \t\n\r\f"))
			if err != nil {
				return false
			}
			x.args = append(x.args, strconv.Itoa(v))
		}
		s.spec[1]++
	case "dir":
		sub.ws()
		v, ok := sub.ident()
		sub.ws()
		if !ok || sub.i < len(sub.s) {
			return false
		}
		x.args = []string{asciiLower(v)}
		s.spec[1]++
	case "state":
		// A custom state of a custom element, see CEStatesAttr.
		sub.ws()
		v, ok := sub.ident()
		sub.ws()
		if !ok || sub.i < len(sub.s) {
			return false
		}
		x.args = []string{v}
		s.spec[1]++
	case "host", "host-context":
		// A compound selector, matched in the tree the host is in.
		sel := sub.complex(false, true)
		if sub.err || sub.i < len(sub.s) || sel == nil || len(sel.parts) != 1 || sel.ended() {
			return false
		}
		x.list = []*selector{sel}
		s.spec = s.spec.add(sel.spec)
		s.spec[1]++
	default:
		// :host() and the like, which match nothing here.
		x.name = "never"
		s.spec[1]++
	}
	c.subs = append(c.subs, x)
	return true
}

// shadowSubPseudo tells that the pseudo-element name can follow
// ::slotted() (shadow 's') or ::part() ('p').
func shadowSubPseudo(shadow byte, name string) bool {
	switch name {
	case "before", "after", "marker", "placeholder", "file-selector-button", "details-content":
		return true
	case "first-line", "first-letter", "selection":
		return shadow == 'p'
	}
	return false
}

// structuralPseudo tells that the pseudo-class name matches by the tree
// around the element.
func structuralPseudo(name string) bool {
	switch name {
	case "root", "empty", "first-child", "last-child", "only-child", "first-of-type", "last-of-type", "only-of-type",
		"nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type", "nth-col", "nth-last-col", "host", "host-context", "scope":
		return true
	}
	return false
}

// shadowPseudo parses the arguments of ::slotted(), a compound selector,
// or of ::part(), part names.
func (p *selParser) shadowPseudo(s *selector, name, args string) bool {
	if name == "slotted" {
		sub := &selParser{s: args, ns: p.ns, ctx: p.ctx}
		sel := sub.complex(false, true)
		if sub.err || sub.i < len(sub.s) || sel == nil || len(sel.parts) != 1 || sel.ended() {
			return false
		}
		s.shadow, s.arg = 's', sel
		s.spec = s.spec.add(sel.spec)
		s.spec[2]++
		return true
	}
	sub := &selParser{s: args}
	sub.ws()
	for sub.i < len(sub.s) {
		v, ok := sub.ident()
		if !ok {
			return false
		}
		s.partNames = append(s.partNames, v)
		sub.ws()
	}
	if len(s.partNames) == 0 {
		return false
	}
	s.shadow = 'p'
	s.spec[2]++
	return true
}

// list parses a selector list that must be valid as a whole.
func (p *selParser) list(relative bool) []*selector {
	var out []*selector
	for _, a := range splitTopLevel(p.s) {
		sp := &selParser{s: a, ns: p.ns, ctx: p.ctx, inHas: p.inHas}
		sel := sp.complex(relative, true)
		if sp.err || sp.i < len(sp.s) || sel == nil {
			return nil
		}
		out = append(out, sel)
	}
	return out
}

// args returns the text up to the matching ')' and skips it.
func (p *selParser) args() (string, bool) {
	start := p.i
	depth := 1
	for p.i < len(p.s) {
		switch c := p.s[p.i]; c {
		case '\\':
			p.i += 2
			continue
		case '"', '\'':
			if _, ok := p.str(); !ok {
				return "", false
			}
			continue
		case '(', '[':
			depth++
		case ')', ']':
			depth--
			if depth == 0 {
				p.i++
				return p.s[start : p.i-1], true
			}
		}
		p.i++
	}
	return p.s[start:], true // closed by the end
}

// splitTopLevel splits s at the commas outside brackets and strings.
func splitTopLevel(s string) []string {
	var out []string
	depth, start := 0, 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(' || c == '[':
			depth++
		case c == ')' || c == ']':
			depth--
		case c == ',' && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// parseNth parses the An+B of :nth-child() and the like.
func parseNth(s string) (a, b int, ok bool) {
	s = strings.Trim(s, " \t\n\r\f")
	switch asciiLower(s) {
	case "odd":
		return 2, 1, true
	case "even":
		return 2, 0, true
	case "":
		return 0, 0, false
	}
	i := 0
	sign := 1
	if s[0] == '+' || s[0] == '-' {
		if s[0] == '-' {
			sign = -1
		}
		i++
	}
	digits := func() (int, bool) {
		j := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == j {
			return 0, false
		}
		v, err := strconv.Atoi(s[j:i])
		return v, err == nil
	}
	v, hasDigits := digits()
	if i < len(s) && (s[i] == 'n' || s[i] == 'N') {
		i++
		if !hasDigits {
			v = 1
		}
		a = sign * v
		for i < len(s) && strings.IndexByte(" \t\n\r\f", s[i]) >= 0 {
			i++
		}
		if i == len(s) {
			return a, 0, true
		}
		if s[i] != '+' && s[i] != '-' {
			return 0, 0, false
		}
		bs := 1
		if s[i] == '-' {
			bs = -1
		}
		i++
		for i < len(s) && strings.IndexByte(" \t\n\r\f", s[i]) >= 0 {
			i++
		}
		bv, ok := digits()
		if !ok || i != len(s) {
			return 0, 0, false
		}
		return a, bs * bv, true
	}
	if !hasDigits || i != len(s) {
		return 0, 0, false
	}
	return 0, sign * v, true
}

// headingLevel returns the heading level of n, from 1 to 9: that of an h1
// to h6 element plus its heading offset, or 0 when it is no heading.
func headingLevel(n *html.Node) int {
	if !htmlElement(n) {
		return 0
	}
	var base int
	switch n.DataAtom {
	case atom.H1:
		base = 1
	case atom.H2:
		base = 2
	case atom.H3:
		base = 3
	case atom.H4:
		base = 4
	case atom.H5:
		base = 5
	case atom.H6:
		base = 6
	default:
		return 0
	}
	return min(base+headingOffset(n), 9)
}

// headingOffset returns the heading offset of n: the sum of the
// headingoffset attributes of n and its ancestors up to one with the
// headingreset attribute, at most 8.
func headingOffset(n *html.Node) int {
	off := 0
	for a := n; a != nil && a.Type == html.ElementNode; a = a.Parent {
		if v, ok := htmlNonNegative(attrVal(a, "headingoffset")); ok && htmlElement(a) {
			off += min(v, 8)
		}
		if _, ok := getAttr(a, "headingreset"); ok && htmlElement(a) || off >= 8 {
			break
		}
	}
	return min(off, 8)
}

// editingHost tells that the contenteditable attribute of n makes it
// editable.
func editingHost(n *html.Node) bool {
	v, ok := getAttr(n, "contenteditable")
	return ok && asciiLower(v) != "false" && htmlElement(n)
}
