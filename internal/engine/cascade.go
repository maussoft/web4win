package engine

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/andybalholm/cascadia"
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
	sel    cascadia.Sel
	spec   cascadia.Specificity
	order  int
	decls  []css.Decl
	media  string
	pseudo string // before, after, first-letter or first-line
	ua     bool
	base   string
}

// ruleIndex finds the rules that may match an element by the id, a class
// or the tag of the rightmost part of their selector.
type ruleIndex struct {
	byID, byClass, byTag map[string][]*compiledRule
	other                []*compiledRule
	media                map[string]bool // results of the media queries used
}

func compileRules(sheets []*sheetSource, xml bool) *ruleIndex {
	ix := &ruleIndex{byID: map[string][]*compiledRule{}, byClass: map[string][]*compiledRule{}, byTag: map[string][]*compiledRule{}, media: map[string]bool{}}
	cache := map[string]cascadia.Sel{}
	order := 0
	invalid := map[string]bool{} // selectors that are not valid CSS
	parseSel := func(text string) cascadia.Sel {
		sel, ok := cache[text]
		if !ok {
			rw := rewriteSelector(text)
			if xml {
				// HTML elements have lower case names, which an XML
				// document compares as they are.
				rw = disableUpperTypes(rw)
			}
			var err error
			sel, err = cascadia.ParseWithPseudoElement(rw)
			if err != nil || badSelector(text) {
				sel = nil
				// Not what cascadia does not know, such as :required
				// or :has(): invalid in CSS too.
				invalid[text] = badSelector(text) || rw != "" && !strings.Contains(err.Error(), "unknown pseudo") &&
					!strings.Contains(text, ":has(") && !strings.Contains(text, " of ")
			}
			cache[text] = sel
		}
		return sel
	}
	for _, src := range sheets {
		// A selector list with an invalid selector is invalid as a whole.
		badGroup := map[int]bool{}
		for i := range src.sheet.Rules {
			r := &src.sheet.Rules[i]
			if len(r.Decls) > 0 && r.Group != 0 && parseSel(r.Selector) == nil && invalid[r.Selector] {
				badGroup[r.Group] = true
			}
		}
		for i := range src.sheet.Rules {
			r := &src.sheet.Rules[i]
			if len(r.Decls) == 0 || badGroup[r.Group] && r.Group != 0 {
				continue
			}
			sel := parseSel(r.Selector)
			if sel == nil {
				continue
			}
			pseudo := sel.PseudoElement()
			if pseudo != "" && pseudo != "before" && pseudo != "after" && pseudo != "first-letter" && pseudo != "first-line" {
				continue
			}
			media := r.Media
			if src.media != "" {
				if media != "" {
					media = src.media + " and " + media
				} else {
					media = src.media
				}
			}
			order++
			cr := &compiledRule{sel: sel, spec: sel.Specificity(), order: order, decls: r.Decls, media: media, pseudo: pseudo, ua: src.ua, base: src.base}
			if media != "" {
				ix.media[media] = false
			}
			kind, key := selectorKey(r.Selector)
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

// badSelector finds what cascadia accepts but CSS does not: an id or a
// class that starts with a digit, such as #1digit.
// validSelector reports whether s is a selector that is understood.
func validSelector(s string) bool {
	if badSelector(s) {
		return false
	}
	_, err := cascadia.ParseWithPseudoElement(rewriteSelector(s))
	return err == nil
}

func badSelector(s string) bool {
	if pseudoInvalid(s) || emptyAttrValueRe.MatchString(s) {
		return true
	}
	if strings.Contains(strings.ReplaceAll(strings.ToLower(s), " ", ""), ":lang()") {
		return true
	}
	var quote byte
	for i := 0; i+1 < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '\\':
			i++
		case c == '#' || c == '.':
			n := s[i+1]
			if n == '-' && i+2 < len(s) {
				n = s[i+2]
			}
			if n >= '0' && n <= '9' {
				return true
			}
		}
	}
	return false
}

// lowerPseudo lower cases the names of pseudo-classes and elements, which
// are case-insensitive: p:FiRSt-cHIlD is p:first-child.
func lowerPseudo(s string) string {
	if !strings.Contains(s, ":") {
		return s
	}
	b := []byte(s)
	var quote byte
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '\\':
			i++
		case c == ':':
			for j := i + 1; j < len(b) && (b[j] == ':' || b[j] == '-' || b[j] == '_' || b[j] >= 'a' && b[j] <= 'z' || b[j] >= 'A' && b[j] <= 'Z' || b[j] >= '0' && b[j] <= '9'); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
				i = j
			}
		}
	}
	return string(b)
}

// rewriteSelector maps selectors cascadia does not know to ones it does.
func rewriteSelector(s string) string {
	s = lowerPseudo(s)
	if strings.Contains(s, ":is(") || strings.Contains(s, ":where(") || strings.Contains(s, ":-webkit-any(") || strings.Contains(s, ":-moz-any(") || strings.Contains(s, ":matches(") {
		// :is(a, b) has no equivalent in cascadia; :is(a) is a itself.
		for _, f := range []string{":is(", ":where(", ":-webkit-any(", ":-moz-any(", ":matches("} {
			for {
				i := strings.Index(s, f)
				if i < 0 {
					break
				}
				j, depth := i+len(f), 1
				for ; j < len(s) && depth > 0; j++ {
					if s[j] == '(' {
						depth++
					} else if s[j] == ')' {
						depth--
					}
				}
				inner := s[i+len(f) : j-1]
				if strings.Contains(inner, ",") {
					return "" // not supported
				}
				s = s[:i] + inner + s[j:]
			}
		}
	}
	s = rewriteLang(s)
	if strings.Contains(s, "~=") {
		// [a~=""], or a value with white space, matches nothing.
		s = emptyIncludesRe.ReplaceAllString(s, ":not(*)")
	}
	if strings.Contains(s, "=") {
		s = caseAttrRe.ReplaceAllString(s, "[$1$2$3 i]")
	}
	s = strings.ReplaceAll(s, ":focus-visible", ":focus")
	s = strings.ReplaceAll(s, ":focus-within", ":focus")
	s = strings.ReplaceAll(s, ":any-link", ":link")
	s = strings.ReplaceAll(s, ":-moz-focusring", ":focus")
	return s
}

// selectorKey returns the best index key of the rightmost compound
// selector: '#' and an id, '.' and a class, 't' and a tag, or 0.
func selectorKey(sel string) (byte, string) {
	if strings.ContainsAny(sel, `\`) {
		return 0, ""
	}
	// Strip brackets and parentheses, then find the last compound.
	var b strings.Builder
	depth := 0
	for i := 0; i < len(sel); i++ {
		c := sel[i]
		switch c {
		case '[', '(':
			depth++
		case ']', ')':
			depth--
		default:
			if depth == 0 {
				b.WriteByte(c)
			}
		}
	}
	s := strings.TrimSpace(b.String())
	last := strings.LastIndexAny(s, " >+~")
	comp := s[last+1:]
	if i := strings.Index(comp, "::"); i >= 0 {
		comp = comp[:i]
	}
	ident := func(i int) string {
		j := i
		for j < len(comp) && (comp[j] == '-' || comp[j] == '_' || comp[j] >= '0' && comp[j] <= '9' || comp[j] >= 'a' && comp[j] <= 'z' || comp[j] >= 'A' && comp[j] <= 'Z' || comp[j] >= 0x80) {
			j++
		}
		return comp[i:j]
	}
	if i := strings.IndexByte(comp, '#'); i >= 0 {
		if id := ident(i + 1); id != "" {
			return '#', id
		}
	}
	if i := strings.IndexByte(comp, '.'); i >= 0 {
		if c := ident(i + 1); c != "" {
			return '.', c
		}
	}
	if t := ident(0); t != "" && !strings.Contains(t, "|") {
		return 't', strings.ToLower(t)
	}
	return 0, ""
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
	try(ix.byTag[n.Data])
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

// computeStyle computes the style of an element (or pseudo-element) from
// its sorted declarations.
func computeStyle(decls []matched, parent *Style) *Style {
	s := parent.inherit()
	// Custom properties first, then the font size (em units depend on
	// it), then the colour (currentColor), then the rest.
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
	for _, m := range decls {
		if m.d.Prop == "font-size" || m.d.Prop == "font" {
			s.set(m.d.Prop, m.d.Value, parent, base(m))
		}
	}
	for _, m := range decls {
		if m.d.Prop == "color" {
			s.set(m.d.Prop, m.d.Value, parent, base(m))
		}
	}
	// The font shorthand was set first: the longhands it sets count only
	// when they come after it.
	lastFont := -1
	for i, m := range decls {
		if m.d.Prop == "font" {
			lastFont = i
		}
	}
	for i, m := range decls {
		switch {
		case m.d.Prop == "font-size" || m.d.Prop == "font" || m.d.Prop == "color" || strings.HasPrefix(m.d.Prop, "--"):
		case i < lastFont && fontLonghand[m.d.Prop]:
		default:
			s.set(m.d.Prop, m.d.Value, parent, base(m))
		}
	}
	return s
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
				} else if v, ok := getAttr(t, "rules"); ok && v != "none" {
					add("border", "1px solid gray")
				}
			}
		}
		if n.DataAtom == atom.Table {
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
		if v, ok := attr("type"); ok {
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
			case "disc", "circle", "square", "none":
				add("list-style-type", v)
			}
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

// rewriteLang turns :lang(x) into a match on langAttr. Languages are
// compared without regard to ASCII case.
func rewriteLang(s string) string {
	for {
		i := strings.Index(s, ":lang(")
		if i < 0 {
			return s
		}
		j := strings.IndexByte(s[i:], ')')
		if j < 0 {
			return s
		}
		arg := strings.TrimSpace(css.Unescape(s[i+6 : i+j]))
		arg = strings.Trim(arg, `"'`)
		if arg == "" && !strings.ContainsAny(s[i+6:i+j], `"'`) {
			return "" // :lang() needs an argument
		}
		s = s[:i] + "[" + langAttr + "|=" + strconv.Quote(asciiLower(arg)) + "]" + s[i+j+1:]
	}
}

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

// knownPseudo holds the pseudo-classes and elements that are valid CSS;
// a selector with another one is invalid.
var knownPseudo = map[string]bool{}

func init() {
	for _, p := range strings.Fields(`active any-link autofill blank checked current default defined dir disabled empty enabled
		first first-child first-of-type focus focus-visible focus-within fullscreen future has host hover in-range indeterminate
		invalid is lang last-child last-of-type left link local-link matches modal not nth-child nth-col nth-last-child nth-last-col
		nth-last-of-type nth-of-type only-child only-of-type optional out-of-range past paused placeholder-shown playing
		popover-open read-only read-write required right root scope target target-within user-invalid user-valid valid visited
		where open closed state contains -webkit-any -moz-any -moz-focusring -webkit-autofill -moz-placeholder -ms-input-placeholder
		after before first-letter first-line placeholder selection marker backdrop file-selector-button cue part slotted
		grammar-error spelling-error target-text highlight view-transition -webkit-scrollbar -webkit-scrollbar-thumb
		-webkit-scrollbar-track -webkit-scrollbar-corner -webkit-scrollbar-button -webkit-scrollbar-track-piece
		-webkit-input-placeholder -webkit-inner-spin-button -webkit-outer-spin-button -webkit-search-cancel-button
		-webkit-search-decoration -webkit-details-marker -webkit-file-upload-button -moz-selection -moz-focus-inner
		-moz-range-thumb -moz-range-track -webkit-slider-thumb -webkit-slider-runnable-track -ms-clear -ms-reveal -ms-expand`) {
		knownPseudo[p] = true
	}
}

// pseudoInvalid reports whether a selector has a pseudo-class or element
// that does not exist, or a pseudo-element that is not at its end.
func pseudoInvalid(s string) bool {
	var quote byte
	depth := 0
	seenElement := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '\\':
			i++
		case c == '(' || c == '[':
			depth++
		case c == ')' || c == ']':
			depth--
		case seenElement && depth == 0 && (c == ' ' || c == '>' || c == '+' || c == '~' || c == '.' || c == '#' || c == '[' ||
			c == '*' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'):
			if c != ' ' || strings.TrimSpace(s[i:]) != "" {
				return true // something after a pseudo-element
			}
		case c == ':':
			double := i+1 < len(s) && s[i+1] == ':'
			j := i + 1
			if double {
				j++
			}
			k := j
			for k < len(s) && (s[k] == '-' || s[k] == '_' || s[k] >= 'a' && s[k] <= 'z' || s[k] >= 'A' && s[k] <= 'Z' || s[k] >= '0' && s[k] <= '9') {
				k++
			}
			name := strings.ToLower(s[j:k])
			if name == "" || !knownPseudo[name] && !strings.HasPrefix(name, "-webkit-") {
				return true
			}
			if depth == 0 {
				switch name {
				case "before", "after", "first-line", "first-letter", "marker", "placeholder", "selection", "backdrop":
					seenElement = true
				}
				if double {
					seenElement = true
				}
			}
			i = k - 1
		}
	}
	return false
}

// caseAttrRe matches an attribute selector on an attribute whose value
// HTML compares without regard to case, such as lang or type.
var caseAttrRe = regexp.MustCompile(`\[\s*((?i:accept|accept-charset|align|alink|axis|bgcolor|charset|checked|clear|codetype|color|compact|declare|defer|dir|direction|disabled|enctype|face|frame|hreflang|http-equiv|lang|language|link|media|method|multiple|nohref|noresize|noshade|nowrap|readonly|rel|rev|rules|scope|scrolling|selected|shape|target|text|type|valign|valuetype|vlink)\s*[~|^$*]?=\s*)("[^"]*"|'[^']*'|[-_a-zA-Z0-9]+)(\s*)\]`)

// emptyAttrValueRe matches an attribute selector without a value, as in
// [title=].
var emptyAttrValueRe = regexp.MustCompile(`\[[^\]"']*=\s*\]`)

// emptyIncludesRe matches [a~=v] where v is empty or has white space.
var emptyIncludesRe = regexp.MustCompile(`\[\s*[-_a-zA-Z0-9]+\s*~=\s*("[^"]*\s[^"]*"|'[^']*\s[^']*'|""|'')\s*\]`)

// disableUpperTypes makes type selectors with an upper case letter match
// nothing, leaving attribute selectors and strings alone.
func disableUpperTypes(s string) string {
	var b strings.Builder
	start, depth := 0, 0
	var quote byte
	flush := func(i int) {
		b.WriteString(upperTypeRe.ReplaceAllString(s[start:i], "$1:not(*)"))
		start = i
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '\\':
			i++
		case depth > 0:
			if c == '"' || c == '\'' {
				quote = c
			} else if c == ']' {
				depth--
				if depth == 0 {
					b.WriteString(s[start : i+1])
					start = i + 1
				}
			}
		case c == '[':
			flush(i)
			depth++
		}
	}
	if depth > 0 {
		b.WriteString(s[start:])
	} else {
		flush(len(s))
	}
	return b.String()
}

// upperTypeRe matches a type selector with an upper case letter.
var upperTypeRe = regexp.MustCompile(`(^|[\s>+~(,])([a-z][-_a-zA-Z0-9]*[A-Z][-_a-zA-Z0-9]*|[A-Z][-_a-zA-Z0-9]*)`)
