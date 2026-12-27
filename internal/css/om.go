package css

import (
	"errors"
	"strconv"
	"strings"

	tcss "github.com/tdewolff/parse/v2/css"
)

// OMRule is a rule as the CSS Object Model has it: the rules of a style
// sheet keep their nesting and order, and the parts of their preludes
// are serialized.
type OMRule struct {
	// Type is style, import, namespace, media, supports, font-face,
	// page, margin, keyframes, keyframe, counter-style, layer-block,
	// layer-statement, container, scope, starting-style, property,
	// font-feature-values, font-palette-values, feature-block or nested
	// (nested declarations).
	Type string
	// Prelude is the selector text of a style rule, the condition of
	// @supports and @container, the name of @keyframes, @counter-style,
	// @property, @font-palette-values, a block of
	// @font-feature-values, a margin rule and a block @layer, the key
	// text of a keyframe, the selector of @page, the families of
	// @font-feature-values, and the prelude of @scope.
	Prelude string
	Media   []string // of @media and @import
	Href    string   // of @import, the URI of @namespace
	Prefix  string   // of @namespace
	// Layer is the layer of @import, HasLayer whether it has one; ""
	// with HasLayer is the anonymous one.
	Layer    string
	HasLayer bool
	Supports string // the supports() condition of @import, "" for none
	Names    []string
	Block    *Block
	Rules    []*OMRule
	Start    string // the scope start of @scope, "" for none
	End      string // the scope end of @scope, "" for none
}

// The contexts that rules are parsed in.
const (
	ctxTop       = iota // the style sheet
	ctxGroup            // a grouping rule outside style rules
	ctxNested           // a style rule, or a grouping rule in one
	ctxKeyframes        // @keyframes
	ctxPage             // @page
	ctxFeatures         // @font-feature-values
)

// Contexts for ParseOMRule.
const (
	OMTop       = ctxTop
	OMGroup     = ctxGroup
	OMNested    = ctxNested
	OMKeyframes = ctxKeyframes
)

// ErrSyntax is the error of a rule that does not parse.
var ErrSyntax = errors.New("css: not a valid rule")

// omParser parses rules for the CSS Object Model.
type omParser struct {
	*sheetParser
	ns map[string]string
}

// ParseOMSheet parses the rules of a style sheet as the CSS Object Model
// has them. Rules that are not valid are dropped, as are @import and
// @namespace rules after the rules they must come before.
func ParseOMSheet(text string) []*OMRule {
	p := &omParser{sheetParser: &sheetParser{toks: tokenize(text)}, ns: map[string]string{}}
	rules := p.list(0, len(p.toks), ctxTop)
	// @import only before other rules than @charset and @layer
	// statements, @namespace only before other rules than those and
	// @import.
	var out []*OMRule
	stage := 0
	for _, r := range rules {
		switch r.Type {
		case "import":
			if stage > 0 {
				continue
			}
		case "namespace":
			if stage > 1 {
				continue
			}
			stage = 1
		case "layer-statement":
			if stage == 0 {
				// Before imports: stays at the first stage, but a
				// namespace after it is fine too.
				out = append(out, r)
				continue
			}
			stage = 2
		default:
			stage = 2
		}
		out = append(out, r)
	}
	return out
}

// ParseOMRule parses the single rule in text for insertRule in the
// context ctx, with the namespace prefixes ns of its sheet.
func ParseOMRule(text string, ctx int, ns map[string]string) (*OMRule, error) {
	if ns == nil {
		ns = map[string]string{}
	}
	p := &omParser{sheetParser: &sheetParser{toks: tokenize(text)}, ns: ns}
	toks := p.toks
	i := 0
	for i < len(toks) && toks[i].TokenType == tcss.WhitespaceToken {
		i++
	}
	if i == len(toks) {
		return nil, ErrSyntax
	}
	var r *OMRule
	var next int
	switch {
	case toks[i].TokenType == tcss.AtKeywordToken:
		r, next = p.atRule(i, len(toks), ctx)
	case ctx == ctxKeyframes:
		r, next = p.keyframe(i, len(toks))
	default:
		r, next = p.qualified(i, len(toks), ctx, false)
	}
	for next < len(toks) && toks[next].TokenType == tcss.WhitespaceToken {
		next++
	}
	if r == nil || next < len(toks) {
		return nil, ErrSyntax
	}
	return r, nil
}

// ParseOMKeyframe parses a keyframe rule for appendRule.
func ParseOMKeyframe(text string) (*OMRule, error) { return ParseOMRule(text, ctxKeyframes, nil) }

// list parses the rules in toks[a:b].
func (p *omParser) list(a, b, ctx int) []*OMRule {
	var out []*OMRule
	for i := a; i < b; {
		switch p.toks[i].TokenType {
		case tcss.WhitespaceToken:
			i++
			continue
		case tcss.CDOToken, tcss.CDCToken:
			if ctx == ctxTop {
				i++
				continue
			}
		case tcss.AtKeywordToken:
			r, next := p.atRule(i, b, ctx)
			if r != nil {
				out = append(out, r)
			}
			i = next
			continue
		}
		var r *OMRule
		if ctx == ctxKeyframes {
			r, i = p.keyframe(i, b)
		} else {
			r, i = p.qualified(i, b, ctx, false)
		}
		if r != nil {
			out = append(out, r)
		}
	}
	return out
}

// contents parses the contents of the block of a style rule, or of a
// grouping rule in one, in toks[a:b]: its declarations up to the first
// rule, and its rules, with the declarations after a rule in nested
// declarations rules. With wrap the first declarations are one as well.
func (p *omParser) contents(a, b int, wrap bool) (*Block, []*OMRule) {
	decls := &Block{}
	var rules []*OMRule
	var cur *Block // the nested declarations being filled
	if wrap {
		decls = nil
	}
	add := func(d Decl) {
		if cur == nil && (len(rules) > 0 || decls == nil) {
			cur = &Block{}
			rules = append(rules, &OMRule{Type: "nested", Block: cur})
		}
		if cur != nil {
			cur.addParsed(d)
		} else {
			decls.addParsed(d)
		}
	}
	for i := a; i < b; {
		switch p.toks[i].TokenType {
		case tcss.WhitespaceToken, tcss.SemicolonToken:
			i++
			continue
		case tcss.AtKeywordToken:
			r, next := p.atRule(i, b, ctxNested)
			if r != nil {
				rules = append(rules, r)
				cur = nil
			}
			i = next
			continue
		}
		// A declaration, else a nested style rule.
		j := i
		for j < b && p.toks[j].TokenType != tcss.SemicolonToken {
			j = p.skip(j, b)
		}
		if p.toks[i].TokenType == tcss.IdentToken {
			if d, ok := p.omDecl(i, j); ok {
				add(d)
				i = j
				continue
			} else if !p.ruleLike(i, j) {
				i = j
				continue
			}
		}
		r, next := p.qualified(i, b, ctxNested, true)
		if r != nil {
			rules = append(rules, r)
			cur = nil
		}
		i = next
	}
	if decls == nil {
		decls = &Block{}
	}
	if cur != nil && cur.Len() == 0 {
		// Only declarations that were dropped.
		rules = rules[:len(rules)-1]
	}
	for k := 0; k < len(rules); k++ {
		if rules[k].Type == "nested" && rules[k].Block.Len() == 0 {
			rules = append(rules[:k], rules[k+1:]...)
			k--
		}
	}
	return decls, rules
}

// ruleLike tells whether toks[a:b], which do not make a declaration,
// hold a {}-block and so may be a nested rule.
func (p *omParser) ruleLike(a, b int) bool {
	for k := a; k < b; k = p.skip(k, b) {
		if p.toks[k].TokenType == tcss.LeftBraceToken {
			return true
		}
	}
	// No block before the ";": could end at a block after the end.
	return false
}

// qualified parses the style rule at i and returns it, nil when it is not
// valid, and the index after it. A nested one ends at a ";" too.
func (p *omParser) qualified(i, b, ctx int, nested bool) (*OMRule, int) {
	j := i
	for j < b {
		t := p.toks[j].TokenType
		if t == tcss.LeftBraceToken {
			break
		}
		if nested && t == tcss.SemicolonToken {
			return nil, j + 1
		}
		j = p.skip(j, b)
	}
	if j >= b {
		return nil, b
	}
	end := p.blockEnd(j, b)
	next := min(end+1, b)
	sel, ok := SerializeSelectors(tokensText(p.toks[i:j]), p.ns, ctx == ctxNested)
	if !ok {
		return nil, next
	}
	r := &OMRule{Type: "style", Prelude: sel}
	r.Block, r.Rules = p.contents(j+1, end, false)
	return r, next
}

// keyframe parses the keyframe at i.
func (p *omParser) keyframe(i, b int) (*OMRule, int) {
	j := i
	for j < b && p.toks[j].TokenType != tcss.LeftBraceToken {
		j = p.skip(j, b)
	}
	if j >= b {
		return nil, b
	}
	end := p.blockEnd(j, b)
	next := min(end+1, b)
	key, ok := KeyText(tokensText(p.toks[i:j]))
	if !ok {
		return nil, next
	}
	blk := &Block{}
	for _, d := range p.omDecls(j+1, end) {
		if !d.Important {
			blk.addParsed(d)
		}
	}
	return &OMRule{Type: "keyframe", Prelude: key, Block: blk}, next
}

// KeyText returns the key text of a keyframe as the CSS Object Model
// serializes it: percentages, from as 0% and to as 100%.
func KeyText(s string) (string, bool) {
	var out []string
	for _, k := range strings.Split(s, ",") {
		toks := trimSpace(tokenize(k))
		if len(toks) != 1 {
			return "", false
		}
		switch t := toks[0]; {
		case isKeyword(t, "from"):
			out = append(out, "0%")
		case isKeyword(t, "to"):
			out = append(out, "100%")
		case t.TokenType == tcss.PercentageToken:
			f, err := strconv.ParseFloat(strings.TrimSuffix(string(t.Data), "%"), 64)
			if err != nil || f < 0 || f > 100 {
				return "", false
			}
			out = append(out, SerializeNumber(f)+"%")
		default:
			return "", false
		}
	}
	return strings.Join(out, ", "), true
}

// descriptors parses a block of descriptors, which are kept with their
// values normalized.
func (p *omParser) descriptors(a, b int) *Block {
	blk := &Block{descriptors: true}
	for _, d := range p.omDecls(a, b) {
		blk.addParsed(d)
	}
	return blk
}

// preludeText is the text of a prelude with white space runs as one space.
func (p *omParser) preludeText(a, b int) string {
	return p.text(a, b)
}

// atRule parses the at-rule at i in the context ctx and returns it, nil
// when it is not valid there, and the index after it.
func (p *omParser) atRule(i, b, ctx int) (*OMRule, int) {
	name := strings.ToLower(Unescape(string(p.toks[i].Data)))
	j := i + 1
	for j < b {
		t := p.toks[j].TokenType
		if t == tcss.SemicolonToken || t == tcss.LeftBraceToken {
			break
		}
		if ctx == ctxNested && t == tcss.RightBraceToken {
			break
		}
		j = p.skip(j, b)
	}
	prelude := trimSpace(p.toks[i+1 : j])
	if j >= b || p.toks[j].TokenType != tcss.LeftBraceToken {
		next := min(j+1, b)
		if j < b && p.toks[j].TokenType == tcss.RightBraceToken {
			next = j
		}
		switch {
		case name == "@import" && ctx == ctxTop:
			return p.importRule(prelude), next
		case name == "@namespace" && ctx == ctxTop:
			return p.namespaceRule(prelude), next
		case name == "@layer" && ctx != ctxKeyframes && ctx != ctxPage:
			names, ok := layerNames(prelude)
			if !ok || len(names) == 0 {
				return nil, next
			}
			return &OMRule{Type: "layer-statement", Names: names}, next
		}
		return nil, next
	}
	end := p.blockEnd(j, b)
	next := min(end+1, b)
	pre := p.preludeText(i+1, j)
	group := func(r *OMRule) *OMRule {
		if ctx == ctxNested {
			var decls *Block
			decls, r.Rules = p.contents(j+1, end, true)
			_ = decls
		} else {
			r.Rules = p.list(j+1, end, ctxGroup)
		}
		return r
	}
	if ctx == ctxPage {
		if marginRules[name] {
			return &OMRule{Type: "margin", Prelude: name[1:], Block: p.pageBlock(j+1, end)}, next
		}
		return nil, next
	}
	if ctx == ctxFeatures {
		switch name {
		case "@stylistic", "@historical-forms", "@styleset", "@character-variant", "@swash", "@ornaments", "@annotation":
			return &OMRule{Type: "feature-block", Prelude: name[1:], Block: p.descriptors(j+1, end)}, next
		}
		return nil, next
	}
	switch name {
	case "@media":
		return group(&OMRule{Type: "media", Media: SerializeMediaList(tokensText(prelude))}), next
	case "@supports":
		e := supportsEnv{p.ns}
		if _, ok := e.supportsCondition(prelude); !ok {
			return nil, next
		}
		return group(&OMRule{Type: "supports", Prelude: serializeCondition(prelude)}), next
	case "@container":
		if _, ok := ParseContainer(pre); !ok {
			return nil, next
		}
		return group(&OMRule{Type: "container", Prelude: serializeCondition(prelude)}), next
	case "@layer":
		names, ok := layerNames(prelude)
		if !ok || len(names) > 1 {
			return nil, next
		}
		n := ""
		if len(names) == 1 {
			n = names[0]
		}
		return group(&OMRule{Type: "layer-block", Prelude: n}), next
	case "@starting-style":
		if len(prelude) != 0 {
			return nil, next
		}
		return group(&OMRule{Type: "starting-style"}), next
	case "@scope":
		r, ok := p.scopeRule(prelude, ctx)
		if !ok {
			return nil, next
		}
		if ctx == ctxNested {
			_, r.Rules = p.contents(j+1, end, true)
		} else {
			blk, rules := p.contents(j+1, end, true)
			_ = blk
			r.Rules = rules
		}
		return r, next
	}
	if ctx == ctxNested {
		return nil, next
	}
	switch name {
	case "@font-face":
		if len(prelude) != 0 {
			return nil, next
		}
		return &OMRule{Type: "font-face", Block: p.descriptors(j+1, end)}, next
	case "@page":
		sel, ok := pageSelector(prelude)
		if !ok {
			return nil, next
		}
		r := &OMRule{Type: "page", Prelude: sel}
		r.Block, r.Rules = p.pageContents(j+1, end)
		return r, next
	case "@keyframes", "@-webkit-keyframes":
		kn, ok := KeyframesName(pre)
		if !ok || kn == "" && !isStringPrelude(prelude) {
			if !(ok && len(prelude) == 1 && prelude[0].TokenType == tcss.StringToken) {
				return nil, next
			}
		}
		if len(prelude) == 1 && prelude[0].TokenType == tcss.StringToken {
			kn = Unquote(string(prelude[0].Data))
		}
		return &OMRule{Type: "keyframes", Prelude: kn, Rules: p.list(j+1, end, ctxKeyframes)}, next
	case "@counter-style":
		if len(prelude) != 1 || prelude[0].TokenType != tcss.IdentToken {
			return nil, next
		}
		n := Unescape(string(prelude[0].Data))
		switch strings.ToLower(n) {
		case "none", "initial", "inherit", "unset", "revert", "revert-layer", "default":
			return nil, next
		case "decimal", "disc", "square", "circle", "disclosure-open", "disclosure-closed":
			n = strings.ToLower(n)
		}
		return &OMRule{Type: "counter-style", Prelude: n, Block: p.descriptors(j+1, end)}, next
	case "@property":
		if len(prelude) != 1 || !strings.HasPrefix(Unescape(string(prelude[0].Data)), "--") {
			return nil, next
		}
		return &OMRule{Type: "property", Prelude: Unescape(string(prelude[0].Data)), Block: p.descriptors(j+1, end)}, next
	case "@font-palette-values":
		if len(prelude) != 1 || !strings.HasPrefix(Unescape(string(prelude[0].Data)), "--") {
			return nil, next
		}
		return &OMRule{Type: "font-palette-values", Prelude: Unescape(string(prelude[0].Data)), Block: p.descriptors(j+1, end)}, next
	case "@font-feature-values":
		if len(prelude) == 0 {
			return nil, next
		}
		r := &OMRule{Type: "font-feature-values", Prelude: normalizeTokens(prelude)}
		r.Rules = p.list(j+1, end, ctxFeatures)
		return r, next
	}
	return nil, next
}

func isStringPrelude(toks []tcss.Token) bool {
	return len(toks) == 1 && toks[0].TokenType == tcss.StringToken
}

var marginRules = map[string]bool{
	"@top-left-corner": true, "@top-left": true, "@top-center": true, "@top-right": true, "@top-right-corner": true,
	"@bottom-left-corner": true, "@bottom-left": true, "@bottom-center": true, "@bottom-right": true, "@bottom-right-corner": true,
	"@left-top": true, "@left-middle": true, "@left-bottom": true, "@right-top": true, "@right-middle": true, "@right-bottom": true,
}

// pageDescriptors are the descriptors of @page that are not properties.
var pageDescriptors = map[string]bool{"size": true, "marks": true, "bleed": true, "page-orientation": true}

// pageBlock parses the declarations of a page or margin rule.
func (p *omParser) pageBlock(a, b int) *Block {
	blk := &Block{page: true}
	for _, d := range p.omDecls(a, b) {
		blk.addParsed(d)
	}
	return blk
}

// pageContents parses the block of @page: declarations and margin rules.
func (p *omParser) pageContents(a, b int) (*Block, []*OMRule) {
	blk := &Block{page: true}
	var rules []*OMRule
	for i := a; i < b; {
		switch p.toks[i].TokenType {
		case tcss.WhitespaceToken, tcss.SemicolonToken:
			i++
			continue
		case tcss.AtKeywordToken:
			r, next := p.atRule(i, b, ctxPage)
			if r != nil {
				rules = append(rules, r)
			}
			i = next
			continue
		}
		j := i
		for j < b && p.toks[j].TokenType != tcss.SemicolonToken {
			j = p.skip(j, b)
		}
		if d, ok := p.omDecl(i, j); ok {
			blk.addParsed(d)
		}
		i = j
	}
	return blk, rules
}

// pageSelector serializes the selector list of @page: each an optional
// name and pseudo-classes, :first, :left, :right or :blank.
func pageSelector(toks []tcss.Token) (string, bool) {
	if len(toks) == 0 {
		return "", true
	}
	var out []string
	for _, part := range strings.Split(tokensText(toks), ",") {
		ts := trimSpace(tokenize(part))
		if len(ts) == 0 {
			return "", false
		}
		var b strings.Builder
		k := 0
		if ts[0].TokenType == tcss.IdentToken {
			b.WriteString(SerializeIdent(Unescape(string(ts[0].Data))))
			k = 1
		}
		for k < len(ts) {
			if ts[k].TokenType != tcss.ColonToken || k+1 >= len(ts) || ts[k+1].TokenType != tcss.IdentToken {
				return "", false
			}
			ps := strings.ToLower(Unescape(string(ts[k+1].Data)))
			switch ps {
			case "first", "left", "right", "blank":
			default:
				return "", false
			}
			b.WriteString(":" + ps)
			k += 2
		}
		out = append(out, b.String())
	}
	return strings.Join(out, ", "), true
}

// serializeCondition serializes the condition of @supports or
// @container: the tokens, each run of white space one space, with none
// after "(" or before ")".
func serializeCondition(toks []tcss.Token) string {
	var b strings.Builder
	space := false
	for _, t := range toks {
		switch t.TokenType {
		case tcss.WhitespaceToken:
			space = true
			continue
		case tcss.RightParenthesisToken:
			b.WriteByte(')')
			space = false
			continue
		}
		if space && b.Len() > 0 {
			last := b.String()[b.Len()-1]
			if last != '(' {
				b.WriteByte(' ')
			}
		}
		space = false
		if t.TokenType == tcss.IdentToken {
			s := Unescape(string(t.Data))
			switch strings.ToLower(s) {
			case "and", "or", "not":
				s = strings.ToLower(s)
			}
			b.WriteString(s)
			continue
		}
		b.Write(t.Data)
	}
	return b.String()
}

// importRule parses the prelude of @import: a URL, then optionally
// layer or layer(name), supports(condition) and a media query list.
func (p *omParser) importRule(toks []tcss.Token) *OMRule {
	if len(toks) == 0 {
		return nil
	}
	r := &OMRule{Type: "import"}
	switch toks[0].TokenType {
	case tcss.StringToken, tcss.URLToken:
		r.Href = urlTokenValue(string(toks[0].Data))
	case tcss.FunctionToken:
		if !strings.EqualFold(string(toks[0].Data), "url(") {
			return nil
		}
		end := skipToks(toks, 0, len(toks))
		in := trimSpace(toks[1 : end-1])
		if len(in) != 1 || in[0].TokenType != tcss.StringToken {
			return nil
		}
		r.Href = Unquote(string(in[0].Data))
		toks = append([]tcss.Token{{TokenType: tcss.URLToken, Data: []byte("url()")}}, toks[end:]...)
	default:
		return nil
	}
	rest := trimSpace(toks[1:])
	if len(rest) > 0 && isKeyword(rest[0], "layer") {
		r.HasLayer = true
		rest = trimSpace(rest[1:])
	} else if len(rest) > 0 && rest[0].TokenType == tcss.FunctionToken && strings.EqualFold(Unescape(string(rest[0].Data)), "layer(") {
		end := skipToks(rest, 0, len(rest))
		names, ok := layerNames(rest[1 : end-1])
		if !ok || len(names) != 1 {
			// Not a layer: the rest is a media query list.
			r.Media = SerializeMediaList(tokensText(rest))
			return r
		}
		r.Layer, r.HasLayer = names[0], true
		rest = trimSpace(rest[end:])
	}
	if len(rest) > 0 && rest[0].TokenType == tcss.FunctionToken && strings.EqualFold(Unescape(string(rest[0].Data)), "supports(") {
		end := skipToks(rest, 0, len(rest))
		in := trimSpace(rest[1 : end-1])
		e := supportsEnv{p.ns}
		if _, ok := e.supportsDeclaration(in); ok {
			r.Supports = serializeCondition(in)
		} else if _, ok := e.supportsCondition(in); ok {
			r.Supports = serializeCondition(in)
		} else {
			return nil
		}
		rest = trimSpace(rest[end:])
	}
	r.Media = SerializeMediaList(tokensText(rest))
	return r
}

// namespaceRule parses the prelude of @namespace: an optional prefix and
// a string or URL.
func (p *omParser) namespaceRule(toks []tcss.Token) *OMRule {
	var ts []tcss.Token
	for _, t := range toks {
		if t.TokenType != tcss.WhitespaceToken {
			ts = append(ts, t)
		}
	}
	r := &OMRule{Type: "namespace"}
	if len(ts) == 2 && ts[0].TokenType == tcss.IdentToken {
		r.Prefix = Unescape(string(ts[0].Data))
		ts = ts[1:]
	}
	if len(ts) != 1 || ts[0].TokenType != tcss.StringToken && ts[0].TokenType != tcss.URLToken {
		return nil
	}
	r.Href = urlTokenValue(string(ts[0].Data))
	p.ns[r.Prefix] = r.Href
	return r
}

// scopeRule parses the prelude of @scope.
func (p *omParser) scopeRule(toks []tcss.Token, ctx int) (*OMRule, bool) {
	r := &OMRule{Type: "scope"}
	k := 0
	sel := func() (string, bool) {
		if k >= len(toks) || toks[k].TokenType != tcss.LeftParenthesisToken {
			return "", false
		}
		end := skipToks(toks, k, len(toks))
		in := trimSpace(toks[k+1 : end-1])
		k = end
		for k < len(toks) && toks[k].TokenType == tcss.WhitespaceToken {
			k++
		}
		return SerializeSelectors(tokensText(in), p.ns, true)
	}
	if k < len(toks) && toks[k].TokenType == tcss.LeftParenthesisToken {
		s, ok := sel()
		if !ok {
			return nil, false
		}
		r.Start = s
	}
	if k < len(toks) && isKeyword(toks[k], "to") {
		k++
		for k < len(toks) && toks[k].TokenType == tcss.WhitespaceToken {
			k++
		}
		s, ok := sel()
		if !ok {
			return nil, false
		}
		r.End = s
	}
	if k < len(toks) {
		return nil, false
	}
	switch {
	case r.Start != "" && r.End != "":
		r.Prelude = "(" + r.Start + ") to (" + r.End + ")"
	case r.Start != "":
		r.Prelude = "(" + r.Start + ")"
	case r.End != "":
		r.Prelude = "to (" + r.End + ")"
	}
	return r, true
}

// SheetNamespaces returns the namespace prefixes that the @namespace rules
// among rules declare.
func SheetNamespaces(rules []*OMRule) map[string]string {
	ns := map[string]string{}
	for _, r := range rules {
		if r.Type == "namespace" {
			ns[r.Prefix] = r.Href
		}
	}
	return ns
}
