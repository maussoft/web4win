package engine

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// sheetSource is a parsed style sheet with the URL that its relative URLs
// resolve against.
type sheetSource struct {
	sheet *css.Sheet
	base  string
	media string // of the <link> or @import
	ua    bool
	// layerPrefix is the full name of the cascade layer that the sheet
	// is imported into, "" for none; id tells its anonymous layers from
	// those of other sheets. layerOrder are the full names of the layers
	// of all sheets, in the order they are declared.
	layerPrefix string
	id          int
	layerOrder  *[]css.LayerDecl
	owner       *html.Node // the element of the sheet, see sheetSlot
}

// layer returns the full name among all sheets of the cascade layer that
// is named l in the sheet, "" for none.
func (s *sheetSource) layer(l string) string {
	if strings.Contains(l, "\x00") {
		l = strings.ReplaceAll(l, "\x00", "\x00"+strconv.Itoa(s.id)+":")
	}
	switch {
	case s.layerPrefix == "":
		return l
	case l == "":
		return s.layerPrefix
	}
	return s.layerPrefix + "." + l
}

type compiledRule struct {
	ix     *ruleIndex // it is in
	sel    *selector
	spec   specificity
	order  int
	layer  int    // the rank of its cascade layer, see layerRanks
	lname  string // the full name of its cascade layer, "" for none
	decls  []css.Decl
	media  string
	pseudo string                // before, after, first-letter, first-line, marker, before::marker or after::marker
	cq     [][]css.ContainerCond // the conditions of the @container rules it is in
	ua     bool
	base   string
	scope  *scopeRule // the @scope rule it is in, nil for none
	// prox is the scope proximity of a match of a rule in an @scope:
	// one more than the generations between the element and its
	// scoping root; 0 for rules in none.
	prox int
	// multi tells that the rule is in the index under several keys.
	multi bool
	// anc are the hashes of what its ancestors must have, see
	// ancestorHashes.
	anc []uint32
}

// depth is how deep the tree of the rule is in shadow trees, 0 for the
// document: of two rules for an element, the normal declarations of the
// deeper one lose and its important ones win.
func (r *compiledRule) depth() int {
	if r.ix == nil || r.ix.tree == nil {
		return 0
	}
	return r.ix.tree.depth
}

// scopeRule is a compiled @scope rule.
type scopeRule struct {
	start, end []*selector // start is nil for the implicit scoping root
	// root is the implicit scoping root: the parent of the element of
	// the style sheet, nil for the root element. A shadow root stands for
	// its host, see scopeRoots.
	root   *html.Node
	parent *scopeRule
	bad    bool // a selector of its prelude or of an outer one is invalid
}

// ruleIndex finds the rules that may match an element by the id, a class
// or the tag of the rightmost part of their selector.
type ruleIndex struct {
	byID, byClass, byTag map[string][]*compiledRule
	byAttr               map[string][]*compiledRule // by lower case attribute name
	root                 []*compiledRule            // on :root
	other                []*compiledRule
	media                map[string]bool             // results of the media queries used
	keyframes            map[string][]*keyframesRule // the @keyframes rules by name
	layers               []css.LayerDecl             // the declarations of the cascade layers
	rank                 func(string) int
	counterStyles        []counterStyleRule
	ctx                  *selCtx
	// container evaluates the conditions of @container rules for an
	// element, from its parent up; cqUnits tells that a declaration
	// uses a cq unit.
	container  func(conds [][]css.ContainerCond, n *html.Node) bool
	cqUnits    bool
	properties []css.Property          // the @property rules
	registered map[string]css.Property // those that count, see registerProperties
	tree       *shadowTree             // the shadow tree of the rules, nil for the document
	// customMedia are the @custom-media rules by lower case name, the
	// last one of a name counting.
	customMedia map[string]string
	// slotted and parts are the rules of ::slotted() and ::part().
	slotted, parts []*compiledRule
}

// counterStyleRule is an @counter-style rule with the media it is in.
type counterStyleRule struct {
	name, media string
	layer       string // the full name of its cascade layer, "" for none
	decls       []css.Decl
}

func compileRules(sheets []*sheetSource, xml bool) *ruleIndex {
	ix := &ruleIndex{byID: map[string][]*compiledRule{}, byClass: map[string][]*compiledRule{}, byTag: map[string][]*compiledRule{}, byAttr: map[string][]*compiledRule{}, media: map[string]bool{}}
	ctx := &selCtx{xml: xml}
	ix.ctx = ctx
	n := 0
	for _, src := range sheets {
		if len(src.sheet.Namespaces) == 0 {
			n += len(src.sheet.Rules)
		}
	}
	shared := make(map[string]*selector, n) // for sheets without namespaces
	order := 0
	for _, s := range sheets {
		if s.layerOrder != nil {
			ix.layers = *s.layerOrder
			break
		}
	}
	for _, l := range ix.layers {
		if l.Media != "" {
			ix.media[l.Media] = false
		}
	}
	for _, src := range sheets {
		cache := shared
		ns := src.sheet.Namespaces
		if len(ns) > 0 {
			cache = map[string]*selector{}
		} else {
			ns = map[string]string{}
		}
		parseSel := func(text string) *selector {
			sel, ok := cache[text]
			if !ok {
				sel, _ = parseSelector(text, ns, ctx)
				cache[text] = sel
			}
			return sel
		}
		for _, c := range src.sheet.CustomMedia {
			if ix.customMedia == nil {
				ix.customMedia = map[string]string{}
			}
			ix.customMedia[strings.ToLower(c.Name)] = c.Query
		}
		for _, p := range src.sheet.Properties {
			p.Media, p.Layer = css.JoinMedia(src.media, p.Media), src.layer(p.Layer)
			if p.Media != "" {
				ix.media[p.Media] = false
			}
			ix.properties = append(ix.properties, p)
		}
		for _, k := range src.sheet.Keyframes {
			r := &keyframesRule{frames: k.Frames, media: css.JoinMedia(src.media, k.Media), layer: src.layer(k.Layer), base: src.base}
			if r.media != "" {
				ix.media[r.media] = false
			}
			if ix.keyframes == nil {
				ix.keyframes = map[string][]*keyframesRule{}
			}
			ix.keyframes[k.Name] = append(ix.keyframes[k.Name], r)
			for _, f := range k.Frames {
				for _, d := range f.Decls {
					ix.cqUnits = ix.cqUnits || hasCQUnit(d.Value)
				}
			}
		}
		for _, r := range src.sheet.CounterStyles {
			if fixedCounterStyle(r.Name) {
				continue
			}
			media := css.JoinMedia(src.media, r.Media)
			if media != "" {
				ix.media[media] = false
			}
			ix.counterStyles = append(ix.counterStyles, counterStyleRule{name: counterStyleName(r.Name), media: media, layer: src.layer(r.Layer), decls: r.Decls})
		}
		scopes := map[*css.Scope]*scopeRule{}
		var compileScope func(sc *css.Scope) *scopeRule
		compileScope = func(sc *css.Scope) *scopeRule {
			if sc == nil {
				return nil
			}
			if c, ok := scopes[sc]; ok {
				return c
			}
			c := &scopeRule{parent: compileScope(sc.Parent)}
			c.bad = c.parent != nil && c.parent.bad
			list := func(text string) []*selector {
				var out []*selector
				for _, t := range css.SplitTop(text, ',') {
					sel := parseSel(strings.TrimSpace(t))
					if sel == nil {
						c.bad = true
					} else if !sel.never && sel.pseudo == "" {
						out = append(out, sel)
					}
				}
				return out
			}
			if sc.Start != "" {
				c.start = list(sc.Start)
			} else if o := src.owner; o != nil && o.Parent != nil && (o.Parent.Type == html.ElementNode || isShadowRoot(o.Parent)) {
				c.root = o.Parent
			}
			if sc.End != "" {
				c.end = list(sc.End)
			}
			scopes[sc] = c
			return c
		}
		// A selector list with an invalid selector is invalid as a whole.
		badGroup := map[int]bool{}
		sels := make([]*selector, len(src.sheet.Rules))
		for i := range src.sheet.Rules {
			r := &src.sheet.Rules[i]
			if len(r.Decls) > 0 {
				sels[i] = parseSel(r.Selector)
				if r.Group != 0 && sels[i] == nil {
					badGroup[r.Group] = true
				}
			}
		}
		for i := range src.sheet.Rules {
			r := &src.sheet.Rules[i]
			if len(r.Decls) == 0 || badGroup[r.Group] && r.Group != 0 {
				continue
			}
			sel := sels[i]
			if sel == nil || sel.never {
				continue
			}
			pseudo := sel.PseudoElement()
			if pseudo != "" && pseudo != "before" && pseudo != "after" && pseudo != "first-letter" && pseudo != "first-line" && pseudo != "marker" &&
				pseudo != "before::marker" && pseudo != "after::marker" && pseudo != "scroll-marker-group" && !scrollPseudo(pseudo) &&
				pseudo != "details-content" && !strings.HasPrefix(pseudo, "details-content::") && pseudo != "placeholder" &&
				!sliderPseudo(pseudo) && pseudo != "file-selector-button" && pseudo != "picker-icon" {
				continue
			}
			media := css.JoinMedia(src.media, r.Media)
			order++
			sc := compileScope(r.Scope)
			if sc != nil && sc.bad {
				continue
			}
			cr := &compiledRule{ix: ix, sel: sel, spec: sel.Specificity(), order: order, lname: src.layer(r.Layer), decls: r.Decls, media: media, pseudo: pseudo, cq: r.Container, ua: src.ua, base: src.base, scope: sc}
			for _, d := range r.Decls {
				ix.cqUnits = ix.cqUnits || hasCQUnit(d.Value)
			}
			if media != "" {
				ix.media[media] = false
			}
			if sel.shadow == 's' {
				ix.slotted = append(ix.slotted, cr)
				continue
			} else if sel.shadow == 'p' {
				ix.parts = append(ix.parts, cr)
				continue
			}
			cr.anc = ancestorHashes(sel)
			keys := sel.keys()
			// A rule under several keys can be found more than once.
			cr.multi = len(keys) > 1
			if keys == nil {
				ix.other = append(ix.other, cr)
			}
			for _, k := range keys {
				switch k.kind {
				case '#':
					ix.byID[k.name] = append(ix.byID[k.name], cr)
				case '.':
					ix.byClass[k.name] = append(ix.byClass[k.name], cr)
				case 't':
					ix.byTag[k.name] = append(ix.byTag[k.name], cr)
				case '[':
					ix.byAttr[k.name] = append(ix.byAttr[k.name], cr)
				case ':':
					ix.root = append(ix.root, cr)
				}
			}
		}
	}
	ix.rankLayers()
	return ix
}

// rankLayers ranks the cascade layers of the rules by the declarations of
// the layers in the media that match.
func (ix *ruleIndex) rankLayers() {
	var names []string
	for _, l := range ix.layers {
		if (l.Media == "" || ix.media[l.Media]) && !slices.Contains(names, l.Name) {
			names = append(names, l.Name)
		}
	}
	ix.rank = layerRanks(names)
	ix.registerProperties()
	for _, rs := range [][]*compiledRule{ix.other, ix.root} {
		for _, r := range rs {
			r.layer = ix.rank(r.lname)
		}
	}
	for _, m := range []map[string][]*compiledRule{ix.byID, ix.byClass, ix.byTag, ix.byAttr} {
		for _, rs := range m {
			for _, r := range rs {
				r.layer = ix.rank(r.lname)
			}
		}
	}
}

// validSelector reports whether s is a selector that is understood.
func validSelector(s string) bool {
	_, err := parseSelector(s, nil, &selCtx{})
	return err == nil
}

// updateMedia evaluates the media queries for a viewport and reports
// whether any result changed.
func (ix *ruleIndex) updateMedia(env css.MediaEnv) bool {
	if ix.customMedia != nil {
		env.Custom = ix.customMedia
	}
	changed := false
	for q, old := range ix.media {
		if v := css.MatchMedia(q, env); v != old {
			ix.media[q] = v
			changed = true
		}
	}
	if changed && len(ix.layers) > 0 {
		ix.rankLayers()
	} else if changed {
		ix.registerProperties()
	}
	return changed
}

type matched struct {
	r         *compiledRule
	important bool
	d         *css.Decl
}

// match returns the rules for an element: those of the element itself and
// those of its ::before and ::after.
func (ix *ruleIndex) match(n *html.Node, buf []*compiledRule) []*compiledRule {
	return ix.matchIn(n, buf, nil)
}

// matchIn is match with a filter of the ancestors of n, if not nil.
func (ix *ruleIndex) matchIn(n *html.Node, buf []*compiledRule, anc *ancestorFilter) []*compiledRule {
	buf = buf[:0]
	try := func(rs []*compiledRule) {
		for _, r := range rs {
			if r.media != "" && !ix.media[r.media] {
				continue
			}
			if r.multi && slices.ContainsFunc(buf, func(b *compiledRule) bool { return b.order == r.order }) {
				continue
			}
			// Those of pseudo-elements are checked once the style of
			// the element is known, see filterPseudoContainers.
			if r.cq != nil && r.pseudo == "" && (ix.container == nil || !ix.container(r.cq, n.Parent)) {
				continue
			}
			if anc != nil && !anc.mayMatch(r.anc) {
				continue
			}
			if r.scope != nil {
				if prox, ok := ix.matchScoped(r, n); ok {
					c := *r
					c.prox = prox
					buf = append(buf, &c)
				}
				continue
			}
			if r.sel.Match(n) {
				buf = append(buf, r)
			}
		}
	}
	for _, a := range n.Attr {
		if a.Namespace != "" {
			continue
		}
		switch a.Key {
		case "id":
			if a.Val != "" {
				try(ix.byID[a.Val])
			}
		case "class":
			seen := map[string]bool{}
			for _, c := range strings.Fields(a.Val) {
				if !seen[c] {
					seen[c] = true
					try(ix.byClass[c])
				}
			}
		}
	}
	try(ix.byTag[asciiLower(n.Data)])
	if len(ix.byAttr) > 0 {
		for i, a := range n.Attr {
			k := asciiLower(a.Key)
			if rs := ix.byAttr[k]; rs != nil && !slices.ContainsFunc(n.Attr[:i], func(b html.Attribute) bool { return asciiLower(b.Key) == k }) {
				try(rs)
			}
		}
	}
	if n.Parent != nil && n.Parent.Type == html.DocumentNode {
		try(ix.root)
	}
	try(ix.other)
	return buf
}

// hasCQUnit tells whether a value has a length in a cq unit.
func hasCQUnit(v string) bool {
	for i := strings.Index(v, "cq"); i >= 0; {
		if i > 0 && (v[i-1] >= '0' && v[i-1] <= '9' || v[i-1] == '.') {
			return true
		}
		j := strings.Index(v[i+2:], "cq")
		if j < 0 {
			break
		}
		i += 2 + j
	}
	return false
}

// matchScoped matches a rule in an @scope at n with the nearest scoping
// root that n is in the scope of, and returns the scope proximity.
func (ix *ruleIndex) matchScoped(r *compiledRule, n *html.Node) (int, bool) {
	for _, root := range ix.scopeRoots(r.scope, n) {
		if ix.matchWith(root, n, r.sel) {
			prox := 1
			for p := n; p != root && p != nil; p = ix.ctx.parent(p) {
				prox++
			}
			return prox, true
		}
	}
	return 0, false
}

// matchWith reports whether a selector of list matches n, with root as
// the element that :scope matches.
func (ix *ruleIndex) matchWith(root, n *html.Node, list ...*selector) bool {
	old := ix.ctx.scope
	ix.ctx.scope = root
	defer func() { ix.ctx.scope = old }()
	for _, s := range list {
		if s.matchOrigin(n) {
			return true
		}
	}
	return false
}

// scopeRoots returns the scoping roots of sc whose scope n is in, the
// nearest first: n or ancestors of it that are roots, with no scoping
// limit from n up to them.
func (ix *ruleIndex) scopeRoots(sc *scopeRule, n *html.Node) []*html.Node {
	var out []*html.Node
	for a := n; a != nil && a.Type == html.ElementNode; a = ix.ctx.parent(a) {
		ok := false
		switch {
		case sc.start == nil:
			ok = a == sc.root || isShadowRoot(sc.root) && a == ix.ctx.host || sc.root == nil && ix.ctx.parent(a) == nil
		case sc.parent == nil:
			ok = ix.matchWith(nil, a, sc.start...)
		default:
			for _, pr := range ix.scopeRoots(sc.parent, a) {
				if ix.matchWith(pr, a, sc.start...) {
					ok = true
					break
				}
			}
		}
		if ok && !ix.limited(sc, n, a) {
			out = append(out, a)
		}
	}
	return out
}

// limited reports whether n is past a scoping limit of sc for the
// scoping root root: an element from n up to the root that matches the
// scope end.
func (ix *ruleIndex) limited(sc *scopeRule, n, root *html.Node) bool {
	if sc.end == nil {
		return false
	}
	for e := n; e != nil; e = ix.ctx.parent(e) {
		if ix.matchWith(root, e, sc.end...) {
			return true
		}
		if e == root {
			break
		}
	}
	return false
}

// declsFor sorts the matching declarations into cascade order, lowest
// priority first. pseudo selects the element ("") or a pseudo-element;
// base is the URL that those of the style attribute are relative to.
func declsFor(rules []*compiledRule, inline []css.Decl, hints []css.Decl, pseudo, base string) []matched {
	return declsWhere(rules, inline, hints, pseudo, base, func(r *compiledRule) bool { return r.pseudo == pseudo })
}

// stateDecls sorts the declarations into cascade order for a scroll
// button or marker: a pseudo-element that one of the names in pseudos
// selects, in the states for which state is true.
func stateDecls(rules []*compiledRule, pseudos []string, state func(string) bool, base string) []matched {
	return declsWhere(rules, nil, nil, pseudos[0], base, func(r *compiledRule) bool {
		if !slices.Contains(pseudos, r.pseudo) {
			return false
		}
		for _, s := range r.sel.states {
			if !state(s) {
				return false
			}
		}
		return true
	})
}

// cascadeLevel is the origin and importance of a declaration, from low to
// high precedence: 0 UA, 1 presentational hints, 2 author, 3 inline,
// 4 animations, 5 author important, 6 inline important, 7 UA important.
func cascadeLevel(m matched) int {
	switch {
	case m.r == nil:
		return 0
	case m.r.ua && m.important:
		return 7
	case m.r.ua:
		return 0
	case m.r.order == -1: // hint
		return 1
	case m.r.order == -3: // keyframe
		return 4
	case m.r.order == -2 && m.important: // inline
		return 6
	case m.r.order == -2:
		return 3
	case m.important:
		return 5
	}
	return 2
}

// revertsTo tells that revert-layer in m rolls back to u, which comes
// before it in cascade order: u is in a cascade layer before that of m.
// For an important m those are the normal declarations of the layers
// before its own, not those of the layers after it, whose important
// declarations come before its in cascade order.
func revertsTo(u, m matched) bool {
	lm, lu := cascadeLevel(m), cascadeLevel(u)
	if lm == 5 {
		return lu < 2 || lu == 2 && u.r.layer < m.r.layer
	}
	return cascadeLayer(u) != cascadeLayer(m)
}

// cascadeLayer tells the cascade layer of an author declaration from the
// others: two declarations with the same level and layer are in one.
func cascadeLayer(m matched) [2]int {
	l := cascadeLevel(m)
	if l == 2 || l == 5 {
		return [2]int{l, m.r.layer}
	}
	return [2]int{l, -1}
}

func declsWhere(rules []*compiledRule, inline []css.Decl, hints []css.Decl, pseudo, base string, use func(*compiledRule) bool) []matched {
	var out []matched
	for _, r := range rules {
		if !use(r) {
			continue
		}
		for i := range r.decls {
			out = append(out, matched{r: r, important: r.decls[i].Important, d: &r.decls[i]})
		}
	}
	hintRule := &compiledRule{order: -1}
	inlineRule := &compiledRule{order: -2, base: base}
	if pseudo == "" {
		for i := range hints {
			out = append(out, matched{r: hintRule, d: &hints[i]})
		}
		for i := range inline {
			out = append(out, matched{r: inlineRule, important: inline[i].Important, d: &inline[i]})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		la, lb := cascadeLevel(a), cascadeLevel(b)
		if la != lb {
			return la < lb
		}
		if a.r.order < 0 || b.r.order < 0 {
			return false
		}
		if da, db := a.r.depth(), b.r.depth(); da != db {
			return da > db != (la == 5)
		}
		// Later cascade layers win, and the rules in none; important
		// declarations the other way round.
		if a.r.layer != b.r.layer {
			return a.r.layer < b.r.layer != (la == 5)
		}
		if a.r.spec != b.r.spec {
			return a.r.spec.Less(b.r.spec)
		}
		// The nearer scoping root wins, and rules in an @scope over
		// those in none.
		if a.r.prox != b.r.prox {
			return b.r.prox != 0 && (a.r.prox == 0 || a.r.prox > b.r.prox)
		}
		return a.r.order < b.r.order
	})
	return out
}

// uaPrefix starts the value of a declaration that revert rolls back to
// the value that a shorthand in the UA style sheet gives the property:
// the name of the shorthand and its value follow, split by a NUL.
const uaPrefix = "\x00ua:"

// revertToUA replaces revert in the declarations of authors by the
// declarations of the UA style sheet for the property, the value that the
// cascade rolls back to, and revert-layer by the declarations for it in
// the cascade layers before its own. Without one it stays, which acts as
// unset.
func revertToUA(decls []matched) []matched {
	keyword := func(m matched) string {
		if m.r == nil || m.r.ua {
			return ""
		}
		v := strings.ToLower(strings.TrimSpace(m.d.Value))
		if v == "revert" || v == "revert-layer" {
			return v
		}
		return ""
	}
	if !slices.ContainsFunc(decls, func(m matched) bool { return keyword(m) != "" }) {
		return decls
	}
	// The property, or a longhand of it.
	sets := func(u, m matched) bool {
		return u.d.Prop == m.d.Prop || !strings.HasPrefix(m.d.Prop, "--") && strings.HasPrefix(u.d.Prop, m.d.Prop+"-")
	}
	out := make([]matched, 0, len(decls))
	for _, m := range decls {
		kw := keyword(m)
		if kw == "" {
			out = append(out, m)
			continue
		}
		n := len(out)
		if kw == "revert-layer" {
			for _, u := range out[:n] {
				if revertsTo(u, m) && keyword(u) == "" && sets(u, m) {
					out = append(out, u)
				}
			}
		} else {
			for _, u := range decls {
				if u.r == nil || !u.r.ua || u.important {
					continue
				}
				if sets(u, m) {
					out = append(out, u)
				} else if !strings.HasPrefix(m.d.Prop, "--") && strings.HasPrefix(m.d.Prop, u.d.Prop+"-") {
					// A shorthand of the property: its value for the
					// property, see uaPrefix.
					d := &css.Decl{Prop: m.d.Prop, Value: uaPrefix + u.d.Prop + "\x00" + u.d.Value}
					out = append(out, matched{r: u.r, d: d})
				}
			}
		}
		if len(out) == n {
			out = append(out, m)
		}
	}
	return out
}

// applyAll applies the last declaration of the all shorthand, with a
// CSS-wide keyword: the declarations before it of the properties it
// covers, all but direction, unicode-bidi and custom properties, go; with
// revert those of the UA style sheet stay. It returns what the style
// starts from: "initial" for the initial values, "inherit" for the values
// of the parent, else those inherited where the property inherits.
func applyAll(decls []matched) ([]matched, string) {
	at, kw := -1, ""
	for i, m := range decls {
		if m.d.Prop == "all" {
			at, kw = i, strings.ToLower(strings.TrimSpace(m.d.Value))
		}
	}
	if at < 0 {
		return decls, ""
	}
	switch kw {
	case "initial", "inherit", "unset", "revert", "revert-layer":
	default:
		return decls, ""
	}
	// revert keeps the declarations of the UA style sheet, revert-layer
	// those of the cascade layers before its own.
	out := make([]matched, 0, len(decls))
	for i, m := range decls {
		p := m.d.Prop
		if i > at || p == "direction" || p == "unicode-bidi" || strings.HasPrefix(p, "--") ||
			i < at && kw == "revert" && m.r != nil && m.r.ua ||
			i < at && kw == "revert-layer" && revertsTo(m, decls[at]) {
			out = append(out, m)
		}
	}
	if kw != "initial" && kw != "inherit" {
		kw = ""
	}
	return out, kw
}

// computeStyle computes the style of an element (or pseudo-element) from
// its sorted declarations.
func computeStyle(decls []matched, parent *Style, elem *elemCtx) *Style {
	decls = revertToUA(decls)
	decls, from := applyAll(decls)
	start := func() *Style {
		s := parent.inherit()
		switch from {
		case "initial":
			s = initialStyle(parent)
			s.Direction = parent.Direction // all leaves direction out
		case "inherit":
			// Every property of the parent but unicode-bidi, which all
			// leaves out.
			c := *parent
			c.UnicodeBidi, c.initial = s.UnicodeBidi, false
			s = &c
		}
		return s
	}
	s := start()
	s.elem = elem
	defer func() { s.elem = nil }()
	// Custom properties first, then the font size and family (em and ch
	// units depend on them), then the colour (currentColor), then the rest.
	vars, reg := false, s.registered()
	if reg != nil {
		s.Vars = inheritVars(s.Vars, reg)
	}
	for _, m := range decls {
		if strings.HasPrefix(m.d.Prop, "--") {
			if !vars {
				nv := make(map[string]string, len(s.Vars)+4)
				for k, v := range s.Vars {
					nv[k] = v
				}
				s.Vars, vars = nv, true
			}
			s.setVar(m.d.Prop, m.d.Value, parent.Vars, reg)
		}
	}
	if vars {
		s.resolveCustom(decls, parent.Vars, reg)
	}
	base := func(m matched) string {
		if m.r != nil {
			return m.r.base
		}
		return ""
	}
	// The zoom, which all the lengths after it are multiplied by.
	for _, m := range decls {
		if m.d.Prop == "zoom" {
			s.set("zoom", m.d.Value, parent, "")
		}
	}
	if s.Zoom != 1 {
		z, v := s.Zoom, s.Vars
		parent = parent.zoomed(z)
		s = start()
		s.elem, s.Zoom, s.Vars = elem, z, v
	}
	// The axes of the text, which ch, ic, vi and vb are along.
	for _, m := range decls {
		if m.d.Prop == "writing-mode" || m.d.Prop == "text-orientation" {
			s.set(m.d.Prop, m.d.Value, parent, base(m))
		}
	}
	// The math depth, which font-size: math scales by, and the math
	// style of the children, which their math-depth: auto-add follows.
	for _, m := range decls {
		if m.d.Prop == "math-style" || m.d.Prop == "math-depth" {
			s.set(m.d.Prop, m.d.Value, parent, base(m))
		}
	}
	// The font first, which the font-relative units depend on: with web
	// fonts the weight, style and width choose the face too.
	for _, m := range decls {
		if m.d.Prop == "font-size" || m.d.Prop == "font" || fontFirst[m.d.Prop] {
			s.set(m.d.Prop, m.d.Value, parent, base(m))
		}
	}
	s.monoSize()
	// The line height, which the lh unit depends on, unless the font
	// shorthand after it sets it.
	lastFont := -1
	for i, m := range decls {
		if m.d.Prop == "font" {
			lastFont = i
		}
	}
	for i, m := range decls {
		if m.d.Prop == "line-height" && i > lastFont {
			s.set(m.d.Prop, m.d.Value, parent, base(m))
		}
	}
	if reg != nil && vars {
		for _, m := range decls {
			if strings.HasPrefix(m.d.Prop, "--") {
				s.computeVars(m.d.Prop, reg)
			}
		}
	}
	// The colour scheme, which light-dark() picks by, then the colour and
	// the direction, which the logical properties map to physical sides by.
	for _, m := range decls {
		if m.d.Prop == "color-scheme" {
			s.set(m.d.Prop, m.d.Value, parent, base(m))
		}
	}
	for _, m := range decls {
		if m.d.Prop == "color" || m.d.Prop == "direction" {
			s.set(m.d.Prop, m.d.Value, parent, base(m))
		}
	}
	// The font shorthand was set first: the longhands it sets count only
	// when they come after it.
	for i, m := range decls {
		switch {
		case m.d.Prop == "zoom" || m.d.Prop == "writing-mode" || m.d.Prop == "text-orientation" || m.d.Prop == "math-style" || m.d.Prop == "math-depth" || m.d.Prop == "font-size" || m.d.Prop == "font" || fontFirst[m.d.Prop] || m.d.Prop == "line-height" || m.d.Prop == "color" || m.d.Prop == "color-scheme" || m.d.Prop == "direction" || strings.HasPrefix(m.d.Prop, "--"):
		case i < lastFont && fontLonghand[m.d.Prop]:
		default:
			s.set(m.d.Prop, m.d.Value, parent, base(m))
		}
	}
	s.spacingPct()
	s.fixClamp()
	return s
}

// fontFirst are the properties besides font-size and the font shorthand
// that are set before the others, in their order.
var fontFirst = map[string]bool{
	"font-family": true, "font-weight": true, "font-style": true, "font-stretch": true, "font-width": true, "font-size-adjust": true,
}

var fontLonghand = map[string]bool{
	"font-family": true, "font-weight": true, "font-style": true, "font-variant": true,
	"font-variant-caps": true, "font-stretch": true, "line-height": true,
}

// hints returns the presentational attributes of an element as CSS;
// container is the frame element that shows the document, if any.
func hints(n *html.Node, u css.Units, container *html.Node) []css.Decl {
	var d []css.Decl
	add := func(p, v string) { d = append(d, css.Decl{Prop: p, Value: v}) }
	addColor := func(p, v string) {
		if c, ok := legacyColor(v); ok {
			add(p, c)
		}
	}
	length := func(v string) (string, bool) {
		v = strings.TrimSpace(v)
		if v == "" {
			return "", false
		}
		if strings.HasSuffix(v, "%") {
			return v, true
		}
		if l, ok := css.ParseLength(v, css.Units{AllowUnitless: true}); ok && !l.Auto {
			return strings.TrimRight(strings.TrimRight(v, "px"), " ") + "px", true
		}
		return "", false
	}
	attr := func(k string) (string, bool) {
		for _, a := range n.Attr {
			if a.Key == k && a.Namespace == "" {
				return a.Val, true
			}
		}
		return "", false
	}
	switch n.DataAtom {
	case atom.Body:
		if v, ok := attr("bgcolor"); ok {
			addColor("background-color", v)
		}
		if v, ok := attr("text"); ok {
			addColor("color", v)
		}
		if v, ok := attr("background"); ok {
			add("background-image", "url("+v+")")
		}
		// Each side from the first of these attributes that is there,
		// of the body or of the frame that shows the document. As in
		// browsers, leftmargin and topmargin also give the opposite
		// side when it has no attribute of its own.
		for _, side := range [][4]string{{"top", "marginheight", "topmargin", ""}, {"right", "marginwidth", "rightmargin", "leftmargin"}, {"bottom", "marginheight", "bottommargin", "topmargin"}, {"left", "marginwidth", "leftmargin", ""}} {
			v, ok := attr(side[1])
			if !ok {
				v, ok = attr(side[2])
			}
			if !ok && side[3] != "" {
				v, ok = attr(side[3])
			}
			if !ok && container != nil {
				v, ok = getAttr(container, side[1])
			}
			if ok {
				if l, ok := length(v); ok {
					add("margin-"+side[0], l)
				}
			}
		}
	case atom.Font:
		if v, ok := attr("color"); ok {
			addColor("color", v)
		}
		if v, ok := attr("face"); ok {
			add("font-family", v)
		}
		if v, ok := attr("size"); ok {
			v = strings.TrimSpace(v)
			n := 3
			if len(v) > 0 {
				num := 0
				for _, c := range strings.TrimLeft(v, "+-") {
					if c < '0' || c > '9' {
						break
					}
					num = num*10 + int(c-'0')
				}
				switch v[0] {
				case '+':
					n = 3 + num
				case '-':
					n = 3 - num
				default:
					n = num
				}
			}
			n = max(1, min(7, n))
			add("font-size", []string{"", "x-small", "small", "medium", "large", "x-large", "xx-large", "xxx-large"}[n])
		}
	case atom.Img, atom.Object, atom.Embed, atom.Iframe, atom.Video, atom.Input, atom.Svg:
		image := n.DataAtom != atom.Input || strings.EqualFold(strings.TrimSpace(attrVal(n, "type")), "image")
		if !image {
			break
		}
		if v, ok := attr("width"); ok {
			if l, ok := htmlDimension(v, false); ok {
				add("width", l)
			}
		}
		if v, ok := attr("height"); ok {
			if l, ok := htmlDimension(v, false); ok {
				add("height", l)
			}
		}
		if n.DataAtom == atom.Img && strings.TrimSpace(attrVal(n, "src")) != "" || n.DataAtom == atom.Video || n.DataAtom == atom.Input {
			// Both as numbers give the ratio, for as long as there is
			// no natural one; not that of an img without an image to
			// show, as in browsers.
			w, wok := attr("width")
			h, hok := attr("height")
			if wok && hok {
				w, wok = htmlDimension(w, false)
				h, hok = htmlDimension(h, false)
				if wok && hok && !strings.HasSuffix(w, "%") && !strings.HasSuffix(h, "%") {
					add("aspect-ratio", "auto "+strings.TrimSuffix(w, "px")+" / "+strings.TrimSuffix(h, "px"))
				}
			}
		}
		if n.DataAtom == atom.Svg {
			// The transform attribute of an outer svg element moves its
			// box, as the transform property does.
			if v, ok := attr("transform"); ok {
				if t, ok := cssTransformOfSVG(v); ok {
					add("transform", t)
				}
			}
		}
		if n.DataAtom == atom.Video || n.DataAtom == atom.Svg {
			break
		}
		if v, ok := attr("align"); ok {
			switch asciiLower(strings.TrimSpace(v)) {
			case "left", "right":
				add("float", asciiLower(strings.TrimSpace(v)))
			case "top":
				add("vertical-align", "top")
			case "baseline":
				add("vertical-align", "baseline")
			case "texttop":
				add("vertical-align", "text-top")
			case "absmiddle", "abscenter", "center", "middle":
				add("vertical-align", "middle")
			case "bottom":
				add("vertical-align", "bottom")
			}
		}
		if n.DataAtom == atom.Iframe {
			if v, ok := attr("frameborder"); ok {
				if num, ok := parseHTMLInt(v); !ok || num == 0 {
					add("border-width", "0")
				}
			}
			break
		}
		if v, ok := attr("hspace"); ok && n.DataAtom != atom.Iframe {
			if l, ok := htmlDimension(v, false); ok {
				add("margin-left", l)
				add("margin-right", l)
			}
		}
		if v, ok := attr("vspace"); ok {
			if l, ok := htmlDimension(v, false); ok {
				add("margin-top", l)
				add("margin-bottom", l)
			}
		}
		if v, ok := attr("border"); ok && n.DataAtom != atom.Embed {
			if num, ok := htmlNonNegative(v); ok && num > 0 {
				add("border-width", strconv.Itoa(num)+"px")
				add("border-style", "solid")
			}
		}
	case atom.Div:
		if v, ok := attr("align"); ok {
			switch asciiLower(strings.TrimSpace(v)) {
			case "center", "middle":
				add("text-align", "-webkit-center")
			case "left":
				add("text-align", "-webkit-left")
			case "right":
				add("text-align", "-webkit-right")
			case "justify":
				add("text-align", "-web4win-justify")
			}
		}
	case atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		if v, ok := attr("align"); ok {
			switch v = asciiLower(strings.TrimSpace(v)); v {
			case "left", "right", "center", "justify":
				add("text-align", v)
			}
		}
	case atom.Caption:
		if v, ok := attr("align"); ok && strings.EqualFold(strings.TrimSpace(v), "bottom") {
			add("caption-side", "bottom")
		}
	case atom.Col:
		if v, ok := attr("width"); ok {
			if l, ok := htmlDimension(v, false); ok {
				add("width", l)
			}
		}
	case atom.Table:
		tableHints(n, attr, add)
	case atom.Thead, atom.Tbody, atom.Tfoot, atom.Tr, atom.Td, atom.Th:
		cell := n.DataAtom == atom.Td || n.DataAtom == atom.Th
		if v, ok := attr("width"); ok && cell {
			if l, ok := htmlDimension(v, true); ok {
				add("width", l)
			}
		}
		if v, ok := attr("height"); ok {
			if l, ok := htmlDimension(v, cell); ok {
				add("height", l)
			}
		}
		if v, ok := attr("bgcolor"); ok {
			addColor("background-color", v)
		}
		if v, ok := attr("background"); ok && v != "" {
			add("background-image", "url("+v+")")
		}
		if v, ok := attr("align"); ok {
			// The text, and the blocks inside.
			switch asciiLower(strings.TrimSpace(v)) {
			case "center", "middle":
				add("text-align", "-webkit-center")
			case "absmiddle":
				add("text-align", "center")
			case "left":
				add("text-align", "-webkit-left")
			case "right":
				add("text-align", "-webkit-right")
			case "justify":
				add("text-align", "-web4win-justify")
			}
		}
		if v, ok := attr("valign"); ok {
			switch v = asciiLower(strings.TrimSpace(v)); v {
			case "top", "middle", "bottom", "baseline":
				add("vertical-align", v)
			}
		}
		t, group := rowTable(n)
		if t == nil {
			break
		}
		rules := asciiLower(strings.TrimSpace(attrVal(t, "rules")))
		if cell {
			if _, ok := attr("nowrap"); ok {
				add("white-space", "nowrap")
			}
			if v, ok := getAttr(t, "cellpadding"); ok {
				if num, ok := htmlNonNegative(v); ok {
					add("padding", strconv.Itoa(num)+"px")
				}
			}
			if v, ok := getAttr(t, "border"); ok {
				if num, ok := htmlNonNegative(v); !ok || num != 0 {
					add("border-width", "1px")
					add("border-style", "inset")
				}
			}
			switch rules {
			case "none", "groups", "rows":
				add("border-width", "1px")
				add("border-style", "none")
			case "cols":
				add("border-width", "1px")
				add("border-block-style", "none")
				add("border-inline-style", "solid")
			case "all":
				add("border-width", "1px")
				add("border-style", "solid")
			}
		} else if n.DataAtom == atom.Tr && rules == "rows" || n.DataAtom != atom.Tr && !group && rules == "groups" {
			add("border-block-width", "1px")
			add("border-block-style", "solid")
		}
	case atom.Colgroup:
		if p := n.Parent; p != nil && p.DataAtom == atom.Table && strings.EqualFold(strings.TrimSpace(attrVal(p, "rules")), "groups") {
			add("border-inline-width", "1px")
			add("border-inline-style", "solid")
		}
	case atom.Hr:
		if v, ok := attr("align"); ok {
			switch asciiLower(strings.TrimSpace(v)) {
			case "left":
				add("margin-left", "0")
				add("margin-right", "auto")
			case "right":
				add("margin-left", "auto")
				add("margin-right", "0")
			case "center":
				add("margin-left", "auto")
				add("margin-right", "auto")
			}
		}
		_, color := attr("color")
		_, noshade := attr("noshade")
		if color || noshade {
			add("border-style", "solid")
		}
		if v, ok := attr("size"); ok {
			if num, ok := htmlNonNegative(v); ok {
				switch {
				case color || noshade:
					add("border-width", fmtFloat(float64(num)/2)+"px")
				case num == 1:
					add("border-bottom-width", "0")
				case num > 1:
					add("height", strconv.Itoa(num-2)+"px")
				}
			}
		}
		if v, ok := attr("width"); ok {
			if l, ok := htmlDimension(v, false); ok {
				add("width", l)
			}
		}
		if v, ok := attr("color"); ok {
			addColor("color", v)
		}
	case atom.Br:
		if v, ok := attr("clear"); ok {
			switch v = asciiLower(strings.TrimSpace(v)); v {
			case "left", "right":
				add("clear", v)
			case "all", "both":
				add("clear", "both")
			}
		}
	case atom.Ol, atom.Ul, atom.Li:
		// The list-item counter of HTML: start and reversed reset it,
		// value sets it.
		_, reversed := attr("reversed")
		reversed = reversed && n.DataAtom == atom.Ol
		start, hasStart := 0, false
		if v, ok := attr("start"); ok && n.DataAtom == atom.Ol {
			start, hasStart = parseHTMLInt(v)
		}
		switch {
		case reversed && hasStart:
			add("counter-reset", "reversed(list-item) "+strconv.Itoa(start+1))
		case reversed:
			add("counter-reset", "reversed(list-item)")
		case hasStart:
			add("counter-reset", "list-item "+strconv.Itoa(start-1))
		}
		if v, ok := attr("value"); ok && n.DataAtom == atom.Li {
			if num, ok := parseHTMLInt(v); ok {
				add("counter-set", "list-item "+strconv.Itoa(num))
			}
		}
		// The numbering types of ol and li match case-sensitively, the
		// bullets of ul and li not.
		if v, ok := attr("type"); ok {
			if n.DataAtom != atom.Ul {
				switch v {
				case "1":
					add("list-style-type", "decimal")
				case "a":
					add("list-style-type", "lower-alpha")
				case "A":
					add("list-style-type", "upper-alpha")
				case "i":
					add("list-style-type", "lower-roman")
				case "I":
					add("list-style-type", "upper-roman")
				}
			}
			if n.DataAtom != atom.Ol {
				switch v = asciiLower(v); v {
				case "disc", "circle", "square", "none":
					add("list-style-type", v)
				}
			}
		}
	}
	if n.DataAtom == atom.Select {
		if v, ok := attr("size"); ok {
			if num, ok := css.Number(v); ok && num > 1 {
				add("height", fmtFloat(num*16+4)+"px")
			}
		}
	}
	return d
}

// tableHints adds the presentational hints of the attributes of a table.
func tableHints(n *html.Node, attr func(string) (string, bool), add func(p, v string)) {
	addColor := func(p, v string) {
		if c, ok := legacyColor(v); ok {
			add(p, c)
		}
	}
	if v, ok := attr("width"); ok {
		if l, ok := htmlDimension(v, true); ok {
			add("width", l)
		}
	}
	if v, ok := attr("height"); ok {
		if l, ok := htmlDimension(v, false); ok {
			add("height", l)
		}
	}
	if v, ok := attr("cellspacing"); ok {
		if num, ok := htmlNonNegative(v); ok {
			add("border-spacing", strconv.Itoa(num)+"px")
		}
	}
	if v, ok := attr("bgcolor"); ok {
		addColor("background-color", v)
	}
	if v, ok := attr("background"); ok && v != "" {
		add("background-image", "url("+v+")")
	}
	if v, ok := attr("bordercolor"); ok {
		addColor("border-color", v)
	}
	if v, ok := attr("align"); ok {
		switch asciiLower(strings.TrimSpace(v)) {
		case "left":
			add("float", "left")
		case "right":
			add("float", "right")
		case "center":
			add("margin-inline", "auto")
		}
	}
	switch v, _ := attr("rules"); asciiLower(strings.TrimSpace(v)) {
	case "none", "groups", "rows", "cols", "all":
		add("border-style", "hidden")
		add("border-collapse", "collapse")
	}
	if v, ok := attr("border"); ok {
		num, ok := htmlNonNegative(v)
		if !ok {
			num = 1
		}
		add("border-width", strconv.Itoa(num)+"px")
		if num != 0 {
			add("border-style", "outset")
		}
	}
	if v, ok := attr("frame"); ok {
		style := map[string]string{
			"void": "hidden", "above": "outset hidden hidden hidden", "below": "hidden hidden outset hidden",
			"hsides": "outset hidden outset hidden", "lhs": "hidden hidden hidden outset", "rhs": "hidden outset hidden hidden",
			"vsides": "hidden outset", "box": "outset", "border": "outset",
		}[asciiLower(strings.TrimSpace(v))]
		if style != "" {
			add("border-style", style)
		}
	}
}

// rowTable returns the table of a row group, row or cell, if it is in one
// as the parser makes them, and whether the element is in a row group.
func rowTable(n *html.Node) (*html.Node, bool) {
	p := n.Parent
	if n.DataAtom == atom.Td || n.DataAtom == atom.Th {
		if p == nil || p.DataAtom != atom.Tr {
			return nil, false
		}
		n, p = p, p.Parent
	}
	if n.DataAtom == atom.Tr && p != nil && (p.DataAtom == atom.Thead || p.DataAtom == atom.Tbody || p.DataAtom == atom.Tfoot) {
		n, p = p, p.Parent
		if p != nil && p.DataAtom == atom.Table {
			return p, true
		}
		return nil, false
	}
	if p != nil && p.DataAtom == atom.Table {
		return p, false
	}
	return nil, false
}

// htmlNonNegative parses an attribute by the rules for parsing
// non-negative integers of HTML.
func htmlNonNegative(v string) (int, bool) {
	n, ok := parseHTMLInt(v)
	return n, ok && n >= 0
}

// htmlFloat parses an attribute by the rules for parsing floating-point
// number values of HTML.
func htmlFloat(v string) (float64, bool) {
	v = strings.TrimLeft(v, " \t\n\f\r")
	i := 0
	if i < len(v) && (v[i] == '-' || v[i] == '+') {
		i++
	}
	digits := func() int {
		j := i
		for i < len(v) && v[i] >= '0' && v[i] <= '9' {
			i++
		}
		return i - j
	}
	n := digits()
	if i < len(v) && v[i] == '.' && i+1 < len(v) && v[i+1] >= '0' && v[i+1] <= '9' {
		i++
		n += digits()
	}
	if n == 0 {
		return 0, false
	}
	if i < len(v) && (v[i] == 'e' || v[i] == 'E') {
		j := i
		i++
		if i < len(v) && (v[i] == '-' || v[i] == '+') {
			i++
		}
		if digits() == 0 {
			i = j
		}
	}
	f, err := strconv.ParseFloat(v[:i], 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

// htmlDimension parses an attribute by the rules for parsing dimension
// values of HTML, as a length in px or a percentage. With nonzero, zero is
// an error.
func htmlDimension(v string, nonzero bool) (string, bool) {
	v = strings.TrimLeft(v, " \t\n\f\r")
	i := 0
	for i < len(v) && v[i] >= '0' && v[i] <= '9' {
		i++
	}
	if i == 0 {
		return "", false
	}
	if i < len(v) && v[i] == '.' {
		j := i + 1
		for j < len(v) && v[j] >= '0' && v[j] <= '9' {
			j++
		}
		if j > i+1 {
			i = j
		}
	}
	f, err := strconv.ParseFloat(v[:i], 64)
	if err != nil || nonzero && f == 0 {
		return "", false
	}
	if i < len(v) && v[i] == '%' {
		return fmtFloat(f) + "%", true
	}
	return fmtFloat(f) + "px", true
}

func fmtFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func ancestorTable(n *html.Node) *html.Node {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.DataAtom == atom.Table {
			return p
		}
	}
	return nil
}

func getAttr(n *html.Node, k string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == k && a.Namespace == "" {
			return a.Val, true
		}
	}
	return "", false
}

func attrVal(n *html.Node, k string) string {
	v, _ := getAttr(n, k)
	return v
}

// legacyColor parses colours the way old HTML attributes allow: also
// without the # and with odd lengths. An empty value and transparent
// are not colours.
func legacyColor(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" || strings.EqualFold(v, "transparent") {
		return "", false
	}
	if _, _, ok := css.ParseColor(v); ok {
		return v, true
	}
	h := strings.TrimPrefix(v, "#")
	ok := len(h) > 0
	for _, c := range h {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			ok = false
		}
	}
	if ok && (len(h) == 3 || len(h) == 6) {
		return "#" + h, true
	}
	// The legacy algorithm: pad to a multiple of 3, take 2 digits of each.
	var b []byte
	for _, c := range []byte(h) {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			c = '0'
		}
		b = append(b, c)
	}
	for len(b) == 0 || len(b)%3 != 0 {
		b = append(b, '0')
	}
	n := len(b) / 3
	part := func(i int) string {
		p := b[i*n : (i+1)*n]
		if len(p) > 8 {
			p = p[len(p)-8:]
		}
		for len(p) > 2 && p[0] == '0' {
			p = p[1:]
		}
		if len(p) > 2 {
			p = p[:2]
		}
		for len(p) < 2 {
			p = append([]byte{'0'}, p...)
		}
		return string(p)
	}
	return "#" + part(0) + part(1) + part(2), true
}

// langAttr is the attribute that holds the language of each element, as
// markLanguages sets it; :lang() is matched against it.
const langAttr = "-w4w-lang"

// asciiLower lowers ASCII letters only.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// markLanguages gives each element langAttr: the language of the nearest
// element, itself included, with a lang or xml:lang attribute.
func markLanguages(n *html.Node, lang string) {
	if n.Type == html.DocumentNode && lang == "" {
		lang = metaLanguage(n)
	}
	if n.Type == html.ElementNode {
		for _, a := range n.Attr {
			if a.Key == "lang" && (a.Namespace == "" || a.Namespace == "xml") || a.Key == "xml:lang" {
				lang = asciiLower(strings.TrimSpace(a.Val))
				if a.Namespace == "xml" || a.Key == "xml:lang" {
					break // xml:lang wins
				}
			}
		}
		n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Key == langAttr })
		// Not on SVG or MathML, which is drawn from its attributes.
		if lang != "" && n.Namespace == "" {
			n.Attr = append(n.Attr, html.Attribute{Key: langAttr, Val: lang})
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		markLanguages(c, lang)
	}
}

// liveLanguage finds the language of n as markLanguages does, from the
// attributes of n and its ancestors and the <meta> of the document.
func liveLanguage(n *html.Node) (string, bool) {
	if n.Namespace != "" {
		return "", false
	}
	for e := n; e != nil; e = e.Parent {
		if e.Type == html.DocumentNode {
			if lang := metaLanguage(e); lang != "" {
				return lang, true
			}
			break
		}
		found, lang := false, ""
		for _, a := range e.Attr {
			if a.Key == "lang" && (a.Namespace == "" || a.Namespace == "xml") || a.Key == "xml:lang" {
				found, lang = true, asciiLower(strings.TrimSpace(a.Val))
				if a.Namespace == "xml" || a.Key == "xml:lang" {
					break // xml:lang wins
				}
			}
		}
		if found {
			return lang, lang != ""
		}
	}
	return "", false
}

// metaLanguage is the language that a <meta http-equiv=content-language>
// gives the document, if one language.
func metaLanguage(n *html.Node) string {
	if n.Type == html.ElementNode && n.DataAtom == atom.Meta {
		if v, ok := getAttr(n, "http-equiv"); ok && strings.EqualFold(strings.TrimSpace(v), "content-language") {
			if c, ok := getAttr(n, "content"); ok && !strings.Contains(c, ",") {
				return asciiLower(strings.TrimSpace(c))
			}
		}
	}
	if n.Type == html.ElementNode && n.DataAtom == atom.Body {
		return ""
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if l := metaLanguage(c); l != "" {
			return l
		}
	}
	return ""
}

// parseHTMLInt parses an integer as HTML does: after white space, an
// optional sign and digits, ignoring what follows.
func parseHTMLInt(v string) (int, bool) {
	v = strings.TrimLeft(v, " \t\n\f\r")
	i := 0
	if i < len(v) && (v[i] == '-' || v[i] == '+') {
		i++
	}
	j := i
	for j < len(v) && v[j] >= '0' && v[j] <= '9' {
		j++
	}
	if j == i {
		return 0, false
	}
	n, err := strconv.Atoi(v[:j])
	if err != nil {
		return 0, false
	}
	return n, true
}
