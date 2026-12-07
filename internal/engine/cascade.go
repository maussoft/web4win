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
}

type compiledRule struct {
	sel    *selector
	spec   specificity
	order  int
	decls  []css.Decl
	media  string
	pseudo string // before, after, first-letter, first-line, marker, before::marker or after::marker
	ua     bool
	base   string
}

// ruleIndex finds the rules that may match an element by the id, a class
// or the tag of the rightmost part of their selector.
type ruleIndex struct {
	byID, byClass, byTag map[string][]*compiledRule
	other                []*compiledRule
	media                map[string]bool // results of the media queries used
	counterStyles        []counterStyleRule
}

// counterStyleRule is an @counter-style rule with the media it is in.
type counterStyleRule struct {
	name, media string
	decls       []css.Decl
}

func compileRules(sheets []*sheetSource, xml bool) *ruleIndex {
	ix := &ruleIndex{byID: map[string][]*compiledRule{}, byClass: map[string][]*compiledRule{}, byTag: map[string][]*compiledRule{}, media: map[string]bool{}}
	ctx := &selCtx{xml: xml}
	shared := map[string]*selector{} // for sheets without namespaces
	order := 0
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
		for _, r := range src.sheet.CounterStyles {
			if fixedCounterStyle(r.Name) {
				continue
			}
			media := joinMediaQuery(src.media, r.Media)
			if media != "" {
				ix.media[media] = false
			}
			ix.counterStyles = append(ix.counterStyles, counterStyleRule{name: counterStyleName(r.Name), media: media, decls: r.Decls})
		}
		// A selector list with an invalid selector is invalid as a whole.
		badGroup := map[int]bool{}
		for i := range src.sheet.Rules {
			r := &src.sheet.Rules[i]
			if len(r.Decls) > 0 && r.Group != 0 && parseSel(r.Selector) == nil {
				badGroup[r.Group] = true
			}
		}
		for i := range src.sheet.Rules {
			r := &src.sheet.Rules[i]
			if len(r.Decls) == 0 || badGroup[r.Group] && r.Group != 0 {
				continue
			}
			sel := parseSel(r.Selector)
			if sel == nil || sel.never {
				continue
			}
			pseudo := sel.PseudoElement()
			if pseudo != "" && pseudo != "before" && pseudo != "after" && pseudo != "first-letter" && pseudo != "first-line" && pseudo != "marker" &&
				pseudo != "before::marker" && pseudo != "after::marker" {
				continue
			}
			media := joinMediaQuery(src.media, r.Media)
			order++
			cr := &compiledRule{sel: sel, spec: sel.Specificity(), order: order, decls: r.Decls, media: media, pseudo: pseudo, ua: src.ua, base: src.base}
			if media != "" {
				ix.media[media] = false
			}
			kind, key := sel.key()
			switch kind {
			case '#':
				ix.byID[key] = append(ix.byID[key], cr)
			case '.':
				ix.byClass[key] = append(ix.byClass[key], cr)
			case 't':
				ix.byTag[key] = append(ix.byTag[key], cr)
			default:
				ix.other = append(ix.other, cr)
			}
		}
	}
	return ix
}

// joinMediaQuery returns the media of a rule in media query list inner
// in a sheet for media outer.
func joinMediaQuery(outer, inner string) string {
	switch {
	case outer == "":
		return inner
	case inner == "":
		return outer
	}
	return outer + " and " + inner
}

// validSelector reports whether s is a selector that is understood.
func validSelector(s string) bool {
	_, err := parseSelector(s, nil, &selCtx{})
	return err == nil
}

// updateMedia evaluates the media queries for a viewport and reports
// whether any result changed.
func (ix *ruleIndex) updateMedia(env css.MediaEnv) bool {
	changed := false
	for q, old := range ix.media {
		if v := css.MatchMedia(q, env); v != old {
			ix.media[q] = v
			changed = true
		}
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
	buf = buf[:0]
	try := func(rs []*compiledRule) {
		for _, r := range rs {
			if r.media != "" && !ix.media[r.media] {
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
	try(ix.other)
	return buf
}

// declsFor sorts the matching declarations into cascade order, lowest
// priority first. pseudo selects the element ("") or a pseudo-element;
// base is the URL that those of the style attribute are relative to.
func declsFor(rules []*compiledRule, inline []css.Decl, hints []css.Decl, pseudo, base string) []matched {
	var out []matched
	for _, r := range rules {
		if r.pseudo != pseudo {
			continue
		}
		for i := range r.decls {
			out = append(out, matched{r: r, important: r.decls[i].Important, d: &r.decls[i]})
		}
	}
	level := func(m matched) int {
		// 0 UA, 1 presentational hints, 2 author, 3 inline, 4 author important, 5 inline important
		if m.r == nil {
			return 0
		}
		if m.r.ua {
			if m.important {
				return 6
			}
			return 0
		}
		if m.r.order == -1 { // hint
			return 1
		}
		if m.r.order == -2 { // inline
			if m.important {
				return 5
			}
			return 3
		}
		if m.important {
			return 4
		}
		return 2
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
		la, lb := level(a), level(b)
		if la != lb {
			return la < lb
		}
		if a.r.order < 0 || b.r.order < 0 {
			return false
		}
		if a.r.spec != b.r.spec {
			return a.r.spec.Less(b.r.spec)
		}
		return a.r.order < b.r.order
	})
	return out
}

// revertToUA replaces revert and revert-layer in the declarations of
// authors by the declarations of the UA style sheet for the property, the
// value that the cascade rolls back to. Without one it stays, which acts
// as unset.
func revertToUA(decls []matched) []matched {
	reverts := func(m matched) bool {
		if m.r == nil || m.r.ua {
			return false
		}
		v := strings.ToLower(strings.TrimSpace(m.d.Value))
		return v == "revert" || v == "revert-layer"
	}
	if !slices.ContainsFunc(decls, reverts) {
		return decls
	}
	out := make([]matched, 0, len(decls))
	for _, m := range decls {
		if !reverts(m) {
			out = append(out, m)
			continue
		}
		n := len(out)
		for _, u := range decls {
			if u.r != nil && u.r.ua && !u.important && u.d.Prop == m.d.Prop {
				out = append(out, u)
			}
		}
		if len(out) == n {
			out = append(out, m)
		}
	}
	return out
}

// computeStyle computes the style of an element (or pseudo-element) from
// its sorted declarations.
func computeStyle(decls []matched, parent *Style, elem *elemCtx) *Style {
	decls = revertToUA(decls)
	s := parent.inherit()
	s.elem = elem
	defer func() { s.elem = nil }()
	// Custom properties first, then the font size and family (em and ch
	// units depend on them), then the colour (currentColor), then the rest.
	vars := false
	for _, m := range decls {
		if strings.HasPrefix(m.d.Prop, "--") {
			if !vars {
				nv := make(map[string]string, len(s.Vars)+4)
				for k, v := range s.Vars {
					nv[k] = v
				}
				s.Vars, vars = nv, true
			}
			s.Vars[m.d.Prop] = m.d.Value
		}
	}
	base := func(m matched) string {
		if m.r != nil {
			return m.r.base
		}
		return ""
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
	// The colour and the direction, which the logical properties map
	// to physical sides by.
	for _, m := range decls {
		if m.d.Prop == "color" || m.d.Prop == "direction" {
			s.set(m.d.Prop, m.d.Value, parent, base(m))
		}
	}
	// The font shorthand was set first: the longhands it sets count only
	// when they come after it.
	for i, m := range decls {
		switch {
		case m.d.Prop == "font-size" || m.d.Prop == "font" || fontFirst[m.d.Prop] || m.d.Prop == "line-height" || m.d.Prop == "color" || m.d.Prop == "direction" || strings.HasPrefix(m.d.Prop, "--"):
		case i < lastFont && fontLonghand[m.d.Prop]:
		default:
			s.set(m.d.Prop, m.d.Value, parent, base(m))
		}
	}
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

// hints returns the presentational attributes of an element as CSS.
func hints(n *html.Node, u css.Units) []css.Decl {
	var d []css.Decl
	add := func(p, v string) { d = append(d, css.Decl{Prop: p, Value: v}) }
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
			add("background-color", legacyColor(v))
		}
		if v, ok := attr("text"); ok {
			add("color", legacyColor(v))
		}
		if v, ok := attr("background"); ok {
			add("background-image", "url("+v+")")
		}
		for _, side := range [][2]string{{"marginwidth", "left"}, {"leftmargin", "left"}, {"marginheight", "top"}, {"topmargin", "top"}} {
			if v, ok := attr(side[0]); ok {
				if l, ok := length(v); ok {
					add("margin-"+side[1], l)
					if side[1] == "left" {
						add("margin-right", l)
					} else {
						add("margin-bottom", l)
					}
				}
			}
		}
	case atom.Font:
		if v, ok := attr("color"); ok {
			add("color", legacyColor(v))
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
	case atom.Table, atom.Td, atom.Th, atom.Tr, atom.Img, atom.Hr, atom.Div, atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Iframe, atom.Col, atom.Tbody, atom.Thead, atom.Tfoot, atom.Caption, atom.Object, atom.Embed, atom.Video, atom.Input, atom.Svg, atom.Legend:
		if v, ok := attr("width"); ok && n.DataAtom != atom.Tr && n.DataAtom != atom.Div && n.DataAtom != atom.P {
			if l, ok := length(v); ok {
				if n.DataAtom == atom.Input {
					if t, _ := attr("type"); t != "image" {
						break
					}
				}
				add("width", l)
			}
		}
		if v, ok := attr("height"); ok && n.DataAtom != atom.Div && n.DataAtom != atom.P {
			if l, ok := length(v); ok {
				add("height", l)
			}
		}
		if v, ok := attr("bgcolor"); ok {
			add("background-color", legacyColor(v))
		}
		if v, ok := attr("background"); ok {
			add("background-image", "url("+v+")")
		}
		if v, ok := attr("align"); ok {
			v = strings.ToLower(strings.TrimSpace(v))
			switch n.DataAtom {
			case atom.Img, atom.Object, atom.Embed, atom.Iframe, atom.Input:
				switch v {
				case "left", "right":
					add("float", v)
				case "middle", "absmiddle", "center":
					add("vertical-align", "middle")
				case "top", "texttop":
					add("vertical-align", "top")
				case "bottom", "baseline", "absbottom":
					add("vertical-align", "baseline")
				}
			case atom.Table:
				switch v {
				case "left", "right":
					add("float", v)
				case "center":
					add("margin-left", "auto")
					add("margin-right", "auto")
				}
			case atom.Hr:
				switch v {
				case "left":
					add("margin-left", "0")
				case "right":
					add("margin-right", "0")
				}
			case atom.Caption, atom.Legend:
			default:
				switch v {
				case "center", "middle":
					add("text-align", "center")
				case "left", "right", "justify":
					add("text-align", v)
				}
			}
		}
		if v, ok := attr("valign"); ok {
			v = strings.ToLower(strings.TrimSpace(v))
			switch v {
			case "top", "middle", "bottom", "baseline":
				add("vertical-align", v)
			}
		}
		if n.DataAtom == atom.Td || n.DataAtom == atom.Th {
			if _, ok := attr("nowrap"); ok {
				add("white-space", "nowrap")
			}
			if t := ancestorTable(n); t != nil {
				if v, ok := getAttr(t, "cellpadding"); ok {
					if l, ok := length(v); ok {
						add("padding", l)
					}
				}
				if v, ok := getAttr(t, "border"); ok && v != "0" {
					add("border", "1px inset gray")
				}
				// The rules between the cells, as in HTML.
				switch v, _ := getAttr(t, "rules"); asciiLower(strings.TrimSpace(v)) {
				case "all":
					add("border", "1px solid")
				case "rows":
					add("border-block", "1px solid")
				case "cols":
					add("border-inline", "1px solid")
				}
			}
		}
		if n.DataAtom == atom.Table {
			switch v, _ := attr("rules"); asciiLower(strings.TrimSpace(v)) {
			case "none", "groups", "rows", "cols", "all":
				add("border-style", "hidden")
				add("border-collapse", "collapse")
			}
			if v, ok := attr("cellspacing"); ok {
				if l, ok := length(v); ok {
					add("border-spacing", l)
				}
			}
			if v, ok := attr("border"); ok {
				w := strings.TrimSpace(v)
				if w == "" {
					w = "1"
				}
				if l, ok := length(w); ok && l != "0px" {
					add("border", l+" outset gray")
				}
			}
		}
		if n.DataAtom == atom.Img || n.DataAtom == atom.Object {
			if v, ok := attr("hspace"); ok {
				if l, ok := length(v); ok {
					add("margin-left", l)
					add("margin-right", l)
				}
			}
			if v, ok := attr("vspace"); ok {
				if l, ok := length(v); ok {
					add("margin-top", l)
					add("margin-bottom", l)
				}
			}
			if v, ok := attr("border"); ok {
				if l, ok := length(v); ok {
					add("border", l+" solid")
				}
			}
		}
		if n.DataAtom == atom.Hr {
			if v, ok := attr("size"); ok {
				if l, ok := length(v); ok {
					add("height", l)
				}
			}
			if _, ok := attr("noshade"); ok {
				add("border-style", "solid")
				add("background-color", "gray")
			}
			if v, ok := attr("color"); ok {
				add("border-color", legacyColor(v))
				add("background-color", legacyColor(v))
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
	// The rules between the groups and the rows of a table, as in HTML.
	if t := n.Parent; t != nil && t.DataAtom == atom.Table {
		rules, _ := getAttr(t, "rules")
		switch rules = asciiLower(strings.TrimSpace(rules)); {
		case rules == "groups" && (n.DataAtom == atom.Thead || n.DataAtom == atom.Tbody || n.DataAtom == atom.Tfoot):
			add("border-block", "1px solid")
		case rules == "groups" && n.DataAtom == atom.Colgroup:
			add("border-inline", "1px solid")
		case rules == "rows" && n.DataAtom == atom.Tr:
			add("border-block", "1px solid")
		}
	}
	if p := n.Parent; n.DataAtom == atom.Tr && p != nil && p.Parent != nil && p.Parent.DataAtom == atom.Table {
		if v, _ := getAttr(p.Parent, "rules"); asciiLower(strings.TrimSpace(v)) == "rows" {
			add("border-block", "1px solid")
		}
	}
	if n.DataAtom == atom.Input {
		if v, ok := attr("size"); ok {
			if num, ok := css.Number(v); ok && num > 0 {
				add("width", fmtFloat(num*7)+"px")
			}
		}
	}
	if n.DataAtom == atom.Textarea {
		if v, ok := attr("cols"); ok {
			if num, ok := css.Number(v); ok && num > 0 {
				add("width", fmtFloat(num*8)+"px")
			}
		}
		if v, ok := attr("rows"); ok {
			if num, ok := css.Number(v); ok && num > 0 {
				add("height", fmtFloat(num*16)+"px")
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
// without the # and with odd lengths.
func legacyColor(v string) string {
	v = strings.TrimSpace(v)
	if _, _, ok := css.ParseColor(v); ok {
		return v
	}
	h := strings.TrimPrefix(v, "#")
	ok := len(h) > 0
	for _, c := range h {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			ok = false
		}
	}
	if ok && (len(h) == 3 || len(h) == 6) {
		return "#" + h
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
	return "#" + part(0) + part(1) + part(2)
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
