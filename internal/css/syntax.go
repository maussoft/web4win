package css

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/tdewolff/parse/v2"
	tcss "github.com/tdewolff/parse/v2/css"
)

// The parser below follows CSS Syntax Level 3 on the tokens of the
// tokenizer: blocks are matched as the rules say, which is what error
// recovery depends on, and style rules may be nested.

// preprocess filters the input as CSS Syntax says before it is tokenized:
// CR LF, CR and FF become LF, so that a \ before any of them continues a
// string, and NUL becomes U+FFFD, which is a letter of identifiers.
var preprocess = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\f", "\n", "\x00", "\uFFFD")

// tokenize returns the tokens of s without comments. A comment between
// two tokens that would run together, as in 1/**/0px, leaves a space.
func tokenize(s string) []tcss.Token {
	if strings.ContainsAny(s, "\r\f\x00") {
		s = preprocess.Replace(s)
	}
	l := tcss.NewLexer(parse.NewInputString(s))
	var out []tcss.Token
	comment := false
	pos := 0 // of the next token in s: the tokens cover all of it
	for {
		t, data := l.Next()
		pos += len(data)
		if t == tcss.BadURLToken {
			// Only the start of it is the bad url: the rest is
			// tokenized again, see badURLPrefix.
			k := badURLPrefix(data)
			if open := strings.IndexByte(string(data), '(') + 1; k < len(data) && (data[k] == '"' || data[k] == '\'') &&
				strings.TrimSpace(string(data[open:k])) == "" {
				// A quoted URL makes url( a function, whose string
				// may be followed by request URL modifiers.
				t, k = tcss.FunctionToken, open
			}
			pos -= len(data) - k
			data = data[:k]
			l = tcss.NewLexer(parse.NewInputString(s[pos:]))
		}
		switch t {
		case tcss.ErrorToken:
			return out
		case tcss.CommentToken:
			comment = true
			continue
		}
		if comment && len(out) > 0 && wordToken(t) && (wordToken(out[len(out)-1].TokenType) || signToken(out[len(out)-1])) {
			out = append(out, tcss.Token{TokenType: tcss.WhitespaceToken, Data: []byte(" ")})
		}
		comment = false
		data = append([]byte(nil), data...)
		if t == tcss.URLToken && data[len(data)-1] != ')' {
			// Not closed at the end of the sheet.
			if i := strings.IndexByte(string(data), '('); i > 0 && i+1 < len(data) && (data[i+1] == '"' || data[i+1] == '\'') &&
				(len(data) == i+2 || data[len(data)-1] != data[i+1]) {
				data = append(data, data[i+1])
			}
			data = append(data, ')')
		}
		out = append(out, tcss.Token{TokenType: t, Data: data})
	}
}

// badURLPrefix returns the length of the part of the bad url token data
// that is one: "url(" and the characters of an unquoted URL before the one
// that spoils it, such as a quote, "(" or a space. As in CSS 2.1, and
// unlike CSS Syntax 3, which runs the token to the next ")", the rest is
// tokenized as usual and the token opens a block that a ")" closes, so
// that url(foo"bar) leaves a string open and url(() } a parenthesis.
func badURLPrefix(data []byte) int {
	i := strings.IndexByte(string(data), '(') + 1
	if i == 0 {
		return len(data)
	}
	for i < len(data) && (data[i] == ' ' || data[i] == '\t' || data[i] == '\n') {
		i++
	}
	for i < len(data) {
		switch c := data[i]; {
		case c == '"' || c == '\'' || c == '(' || c == ')' || c <= ' ' || c == 0x7F:
			return i
		case c == '\\':
			if i+1 >= len(data) || data[i+1] == '\n' {
				return i
			}
			// An escape: up to six hex digits and a space, or one
			// character.
			j := i + 1
			for j < len(data) && j-i <= 6 && isHex(data[j]) {
				j++
			}
			if j == i+1 {
				j++
			} else if j < len(data) && (data[j] == ' ' || data[j] == '\t' || data[j] == '\n') {
				j++
			}
			i = j
		default:
			i++
		}
	}
	return len(data)
}

func signToken(t tcss.Token) bool {
	return t.TokenType == tcss.DelimToken && (string(t.Data) == "+" || string(t.Data) == "-")
}

func wordToken(t tcss.TokenType) bool {
	switch t {
	case tcss.IdentToken, tcss.NumberToken, tcss.PercentageToken, tcss.DimensionToken, tcss.HashToken, tcss.AtKeywordToken:
		return true
	}
	return false
}

// closer returns the token that ends a block opened by t, or 0 when t
// opens none.
func closer(t tcss.TokenType) tcss.TokenType {
	switch t {
	case tcss.LeftBraceToken:
		return tcss.RightBraceToken
	case tcss.LeftBracketToken:
		return tcss.RightBracketToken
	case tcss.LeftParenthesisToken, tcss.FunctionToken, tcss.BadURLToken:
		return tcss.RightParenthesisToken
	}
	return 0
}

type sheetParser struct {
	sh         *Sheet
	toks       []tcss.Token
	group      int
	seenAtRule bool              // an at-rule that @import must come before
	seenBlock  bool              // an at-rule with a block, which @namespace must come before
	layer      string            // the cascade layer of the rules, its names joined by "."
	scope      *Scope            // the @scope rule that the rules are in
	container  [][]ContainerCond // the conditions of the enclosing @container rules
	anonLayers int
}

// addLayers declares the layers whose names, separated by commas, are in
// the prelude of an @layer rule, inside the current layer. It returns the
// full name of the last one; an empty prelude names an anonymous layer.
// A prelude that is not a list of layer names declares none and returns
// false; a block takes at most one name and a statement at least one.
func (p *sheetParser) addLayers(prelude []tcss.Token, block bool, media string) (string, bool) {
	names, ok := layerNames(prelude)
	if !ok || block && len(names) > 1 || !block && len(names) == 0 {
		return "", false
	}
	if len(names) == 0 {
		names = []string{""}
	}
	var full string
	for _, n := range names {
		full = p.declareLayer(n, media)
	}
	return full, true
}

// declareLayer declares the layer n, "" for an anonymous one, inside the
// current layer for media and returns its full name.
func (p *sheetParser) declareLayer(n, media string) string {
	if n == "" {
		p.anonLayers++
		n = fmt.Sprintf("\x00%d", p.anonLayers)
	}
	full := n
	if p.layer != "" {
		full = p.layer + "." + n
	}
	// Each part of a dotted name is a layer of its own.
	for i := len(p.layer); i <= len(full); i++ {
		if i == len(full) || full[i] == '.' && i > len(p.layer) {
			if l := (LayerDecl{full[:i], media}); !slices.Contains(p.sh.Layers, l) {
				p.sh.Layers = append(p.sh.Layers, l)
			}
		}
	}
	return full
}

// layerNames parses a list of layer names separated by commas: each one
// identifiers joined by dots, without white space between them. The
// CSS-wide keywords are not names.
func layerNames(toks []tcss.Token) ([]string, bool) {
	toks = trimSpace(toks)
	if len(toks) == 0 {
		return nil, true
	}
	var names []string
	var cur strings.Builder
	want := true // an identifier
	done := false
	for _, t := range toks {
		switch {
		case t.TokenType == tcss.WhitespaceToken:
			if !want {
				done = true
			}
		case t.TokenType == tcss.CommaToken:
			if want {
				return nil, false
			}
			names = append(names, cur.String())
			cur.Reset()
			want, done = true, false
		case done:
			return nil, false
		case want && t.TokenType == tcss.IdentToken:
			id := Unescape(string(t.Data))
			switch strings.ToLower(id) {
			case "initial", "inherit", "unset", "revert", "revert-layer", "default":
				return nil, false
			}
			cur.WriteString(id)
			want = false
		case !want && t.TokenType == tcss.DelimToken && string(t.Data) == ".":
			cur.WriteByte('.')
			want = true
		default:
			return nil, false
		}
	}
	if want {
		return nil, false
	}
	return append(names, cur.String()), true
}

// skip returns the index after the component value at i, which is a whole
// block when toks[i] opens one; end bounds the search.
func (p *sheetParser) skip(i, end int) int {
	return skipToks(p.toks, i, end)
}

// skipToks returns the index after the component value at i in toks.
func skipToks(toks []tcss.Token, i, end int) int {
	c := closer(toks[i].TokenType)
	if c == 0 {
		return i + 1
	}
	for j := i + 1; j < end; {
		if toks[j].TokenType == c {
			return j + 1
		}
		j = skipToks(toks, j, end)
	}
	return end
}

// blocksValid tells whether the value toks of a property that is not
// custom has a {}-block only as its entire value, but for !important, as
// CSS Syntax says.
func blocksValid(toks []tcss.Token) bool {
	vals, block := 0, false
	for i := 0; i < len(toks); i = skipToks(toks, i, len(toks)) {
		switch t := toks[i]; {
		case t.TokenType == tcss.WhitespaceToken:
		case t.TokenType == tcss.DelimToken && string(t.Data) == "!":
			// !important ends the value.
			rest := trimSpace(toks[i+1:])
			if len(rest) == 1 && isKeyword(rest[0], "important") {
				return !block || vals == 1
			}
			vals++
		default:
			vals++
			if t.TokenType == tcss.LeftBraceToken {
				block = true
			}
		}
	}
	return !block || vals == 1
}

// trimSpace returns toks without white space at the start and end.
func trimSpace(toks []tcss.Token) []tcss.Token {
	for len(toks) > 0 && toks[0].TokenType == tcss.WhitespaceToken {
		toks = toks[1:]
	}
	for len(toks) > 0 && toks[len(toks)-1].TokenType == tcss.WhitespaceToken {
		toks = toks[:len(toks)-1]
	}
	return toks
}

// blockEnd returns the end of the contents of the block that opens at i:
// before its closer, or end when it is not closed.
func (p *sheetParser) blockEnd(i, end int) int {
	j := p.skip(i, end)
	if j <= end && j > i+1 && p.toks[j-1].TokenType == closer(p.toks[i].TokenType) {
		return j - 1
	}
	return j
}

// text is the text of toks[a:b], with each run of white space one space.
func (p *sheetParser) text(a, b int) string {
	var sb strings.Builder
	for _, t := range p.toks[a:b] {
		if t.TokenType == tcss.WhitespaceToken {
			sb.WriteByte(' ')
		} else {
			sb.Write(t.Data)
		}
	}
	return strings.TrimSpace(sb.String())
}

// rules parses a list of rules in toks[a:b], with the media of the
// enclosing @media blocks and the selectors of an enclosing style rule.
func (p *sheetParser) rules(a, b int, top bool, media string, parent []string) {
	for i := a; i < b; {
		switch p.toks[i].TokenType {
		case tcss.WhitespaceToken:
			i++
		case tcss.CDOToken, tcss.CDCToken:
			if top {
				i++
				continue
			}
			i = p.qualified(i, b, media, parent, false)
		case tcss.AtKeywordToken:
			i = p.atRule(i, b, top, media, parent)
		default:
			i = p.qualified(i, b, media, parent, false)
		}
	}
}

// atRule parses the at-rule at i and returns the index after it.
func (p *sheetParser) atRule(i, b int, top bool, media string, parent []string) int {
	name := strings.ToLower(Unescape(string(p.toks[i].Data)))
	j := i + 1
	for j < b {
		t := p.toks[j].TokenType
		if t == tcss.SemicolonToken || t == tcss.LeftBraceToken {
			break
		}
		j = p.skip(j, b)
	}
	prelude := p.toks[i+1 : j]
	if j >= b || p.toks[j].TokenType == tcss.SemicolonToken {
		// A statement.
		if name == "@import" && top {
			p.addImport(prelude)
		} else if name == "@layer" {
			p.addLayers(prelude, false, media)
		} else if name == "@custom-media" {
			p.seenAtRule = true
			p.addCustomMedia(prelude)
		} else if name == "@namespace" {
			p.seenAtRule = true
			if top && len(p.sh.Rules) == 0 && !p.seenBlock {
				p.addNamespace(prelude)
			}
		}
		return min(j+1, b)
	}
	if knownAtRule(name) {
		p.seenAtRule, p.seenBlock = true, true
	}
	end := p.blockEnd(j, b)
	next := min(end+1, b)
	in := func(m string) {
		if parent != nil {
			p.block(j+1, end, parent, nil, m)
		} else {
			p.rules(j+1, end, false, m, nil)
		}
	}
	switch name {
	case "@counter-style":
		if parent != nil {
			break // not in a style rule
		}
		var name []tcss.Token
		for _, t := range prelude {
			if t.TokenType != tcss.WhitespaceToken {
				name = append(name, t)
			}
		}
		if len(name) == 1 && name[0].TokenType == tcss.IdentToken {
			cs := CounterStyle{Name: Unescape(string(name[0].Data)), Media: media, Layer: p.layer}
			p.block(j+1, end, nil, func(d Decl) { cs.Decls = append(cs.Decls, d) })
			p.sh.CounterStyles = append(p.sh.CounterStyles, cs)
		}
	case "@media":
		in(JoinMedia(media, p.text(i+1, j)))
	case "@supports":
		if supportsTokens(p.toks[i+1:j], false, p.namespaces()) {
			in(media)
		}
	case "@layer":
		if l, ok := p.addLayers(prelude, true, media); ok {
			outer := p.layer
			p.layer = l
			in(media)
			p.layer = outer
		}
	case "@scope":
		// In a style rule the scope starts at the elements of the rule
		// and & in the prelude stands for them. The block is that of a
		// style rule for the scoping root: its declarations apply to
		// it, and its rules are relative to it.
		if sc, ok := scopePrelude(prelude, parent); ok {
			sc.Parent = p.scope
			p.scope = sc
			p.block(j+1, end, []string{scopeRoot}, nil, media)
			p.scope = sc.Parent
		}
	case "@container":
		if conds, ok := ParseContainer(p.text(i+1, j)); ok {
			outer := p.container
			p.container = append(outer[:len(outer):len(outer)], conds)
			in(media)
			p.container = outer
		}
	case "@document", "@-moz-document":
		in(media)
	case "@property":
		name := strings.TrimSpace(p.text(i+1, j))
		if parent == nil && strings.HasPrefix(name, "--") && !strings.ContainsAny(name, " \t\n") {
			pr := Property{Name: Unescape(name), Media: media, Layer: p.layer}
			inherits := ""
			p.block(j+1, end, nil, func(d Decl) {
				switch d.Prop {
				case "syntax":
					pr.Syntax = strings.Trim(strings.TrimSpace(d.Value), `"'`)
				case "inherits":
					inherits = strings.ToLower(strings.TrimSpace(d.Value))
				case "initial-value":
					pr.Initial, pr.HasInitial = strings.TrimSpace(d.Value), true
				}
			})
			// Only the universal syntax can do without an initial value.
			if pr.Syntax != "" && (inherits == "true" || inherits == "false") && (pr.HasInitial || pr.Syntax == "*") {
				pr.Inherits = inherits == "true"
				p.sh.Properties = append(p.sh.Properties, pr)
			}
		}
	case "@font-feature-values":
		if parent == nil {
			p.featureValues(p.text(i+1, j), j+1, end)
		}
	case "@font-palette-values":
		name := strings.TrimSpace(p.text(i+1, j))
		if parent == nil && strings.HasPrefix(name, "--") && !strings.ContainsAny(name, " \t\n") {
			pv := PaletteValues{Name: Unescape(name)}
			p.block(j+1, end, nil, func(d Decl) { pv.Decls = append(pv.Decls, d) })
			p.sh.PaletteValues = append(p.sh.PaletteValues, pv)
		}
	case "@keyframes", "@-webkit-keyframes":
		if name, ok := KeyframesName(p.text(i+1, j)); ok && name != "" && parent == nil {
			p.sh.Keyframes = append(p.sh.Keyframes, Keyframes{Name: name, Media: media, Layer: p.layer, Frames: p.keyframes(j+1, end)})
		}
	case "@font-face":
		if parent == nil && p.text(i+1, j) == "" {
			ff := FontFace{Media: media, Layer: p.layer}
			p.block(j+1, end, nil, func(d Decl) { ff.Decls = append(ff.Decls, d) })
			p.sh.FontFaces = append(p.sh.FontFaces, ff)
		}
	}
	return next
}

// KeyframesName parses the name of an @keyframes rule, or a name in
// animation-name: an identifier, or a string, which may also be one of the
// words that are none. The name of none is "".
func KeyframesName(v string) (string, bool) {
	toks := trimSpace(tokenize(v))
	if len(toks) != 1 {
		return "", false
	}
	switch toks[0].TokenType {
	case tcss.StringToken:
		s := Unquote(string(toks[0].Data))
		return s, s != ""
	case tcss.IdentToken, tcss.CustomPropertyNameToken:
		s := Unescape(string(toks[0].Data))
		switch strings.ToLower(s) {
		case "none":
			return "", true
		case "initial", "inherit", "unset", "revert", "revert-layer", "revert-rule", "default":
			return "", false
		}
		return s, true
	}
	return "", false
}

// keyframes parses the keyframes of the @keyframes rule whose block is in
// toks[a:b]. One with a selector that is not valid is dropped.
func (p *sheetParser) keyframes(a, b int) []Keyframe {
	var kfs []Keyframe
	for i := a; i < b; {
		j := i
		for j < b && p.toks[j].TokenType != tcss.LeftBraceToken {
			j = p.skip(j, b)
		}
		if j >= b {
			break
		}
		end := p.blockEnd(j, b)
		var decls []Decl
		p.block(j+1, end, nil, func(d Decl) {
			if !d.Important {
				decls = append(decls, d)
			}
		})
		var ats []float64
		for _, sel := range strings.Split(p.text(i, j), ",") {
			switch sel = strings.ToLower(strings.TrimSpace(sel)); sel {
			case "from":
				ats = append(ats, 0)
			case "to":
				ats = append(ats, 1)
			default:
				v, ok := strings.CutSuffix(sel, "%")
				f, err := strconv.ParseFloat(v, 64)
				if !ok || err != nil || !(f >= 0 && f <= 100) {
					ats = append(ats, -1)
					continue
				}
				ats = append(ats, f/100)
			}
		}
		if !slices.Contains(ats, -1) {
			for _, at := range ats {
				kfs = append(kfs, Keyframe{At: at, Decls: decls})
			}
		}
		i = min(end+1, b)
	}
	return kfs
}

// featureValues adds the @font-feature-values rule for families whose
// block is in toks[a:b].
func (p *sheetParser) featureValues(families string, a, b int) {
	fv := FeatureValues{Families: families, Layer: p.layer}
	for i := a; i < b; {
		if p.toks[i].TokenType != tcss.AtKeywordToken {
			i++
			continue
		}
		name := strings.ToLower(strings.TrimPrefix(Unescape(string(p.toks[i].Data)), "@"))
		j := i + 1
		for j < b && p.toks[j].TokenType != tcss.LeftBraceToken && p.toks[j].TokenType != tcss.SemicolonToken {
			j = p.skip(j, b)
		}
		if j >= b || p.toks[j].TokenType == tcss.SemicolonToken {
			i = j + 1
			continue
		}
		end := p.blockEnd(j, b)
		fb := FeatureBlock{Type: name}
		// Declarations of case-sensitive names.
		for k := j + 1; k < end; {
			if t := p.toks[k].TokenType; t == tcss.WhitespaceToken || t == tcss.SemicolonToken {
				k++
				continue
			}
			if p.toks[k].TokenType != tcss.IdentToken {
				k = p.skipStatement(k, end)
				continue
			}
			n := Unescape(string(p.toks[k].Data))
			c := k + 1
			for c < end && p.toks[c].TokenType == tcss.WhitespaceToken {
				c++
			}
			stop := p.skipStatement(k, end)
			if c < end && p.toks[c].TokenType == tcss.ColonToken {
				v := c + 1
				e := v
				for e < stop && p.toks[e].TokenType != tcss.SemicolonToken {
					e++
				}
				fb.Decls = append(fb.Decls, Decl{Prop: n, Value: p.text(v, e)})
			}
			k = stop
		}
		fv.Blocks = append(fv.Blocks, fb)
		i = min(end+1, b)
	}
	p.sh.FeatureValues = append(p.sh.FeatureValues, fv)
}

// addNamespace adds the namespace of an @namespace rule: an optional
// prefix, then a string or url().
func (p *sheetParser) addNamespace(prelude []tcss.Token) {
	var toks []tcss.Token
	for _, t := range prelude {
		if t.TokenType != tcss.WhitespaceToken {
			toks = append(toks, t)
		}
	}
	prefix := ""
	if len(toks) == 2 && toks[0].TokenType == tcss.IdentToken {
		prefix = Unescape(string(toks[0].Data))
		toks = toks[1:]
	}
	if len(toks) != 1 {
		return
	}
	var uri string
	switch toks[0].TokenType {
	case tcss.StringToken, tcss.URLToken:
		uri = urlTokenValue(string(toks[0].Data))
	default:
		return
	}
	if p.sh.Namespaces == nil {
		p.sh.Namespaces = map[string]string{}
	}
	p.sh.Namespaces[prefix] = uri
}

// addCustomMedia adds the @custom-media rule with prelude: a dashed
// name, then a media query list or true or false.
func (p *sheetParser) addCustomMedia(prelude []tcss.Token) {
	toks := trimSpace(prelude)
	if len(toks) < 2 || toks[0].TokenType != tcss.CustomPropertyNameToken && toks[0].TokenType != tcss.IdentToken {
		return
	}
	name := Unescape(string(toks[0].Data))
	if !strings.HasPrefix(name, "--") || toks[1].TokenType != tcss.WhitespaceToken {
		return
	}
	q := strings.TrimSpace(tokensText(toks[1:]))
	if q == "" {
		return
	}
	p.sh.CustomMedia = append(p.sh.CustomMedia, CustomMedia{Name: name, Query: q})
}

// namespaces returns the namespace prefixes declared so far, none
// rather than nil.
func (p *sheetParser) namespaces() map[string]string {
	if p.sh == nil || p.sh.Namespaces == nil {
		return map[string]string{}
	}
	return p.sh.Namespaces
}

func knownAtRule(name string) bool {
	switch name {
	case "@media", "@supports", "@font-face", "@page", "@keyframes", "@-webkit-keyframes", "@layer", "@container",
		"@scope", "@document", "@-moz-document", "@counter-style", "@property", "@font-feature-values", "@font-palette-values", "@namespace":
		return true
	}
	return false
}

// qualified parses the style rule at i and returns the index after it.
// A nested one ends at a ";" too, which drops it.
func (p *sheetParser) qualified(i, b int, media string, parent []string, nested bool) int {
	j := i
	for j < b {
		t := p.toks[j].TokenType
		if t == tcss.LeftBraceToken {
			break
		}
		if nested && t == tcss.SemicolonToken {
			return j + 1
		}
		j = p.skip(j, b)
	}
	if j >= b {
		return b // no block: dropped
	}
	end := p.blockEnd(j, b)
	sels := selectorList(p.text(i, j), parent)
	p.styleRule(j+1, end, sels, media)
	return min(end+1, b)
}

// selectorList splits the selector list of a rule, nested in one with the
// selectors parent if that is not nil; nil if it is not valid.
func selectorList(text string, parent []string) []string {
	var sels []string
	for _, sel := range SplitTop(text, ',') {
		sel = strings.TrimSpace(sel)
		if sel == "" {
			return nil // an empty selector spoils the list
		}
		sels = append(sels, sel)
	}
	if parent != nil {
		sels = nestSelectors(parent, sels)
	}
	return sels
}

// scopePrelude parses the prelude of an @scope rule: an optional scope
// start and an optional scope end after "to", each a selector list in
// parentheses. In a style rule with the selectors parent, & in them
// stands for the parent rule's elements, and the start defaults to them.
func scopePrelude(toks []tcss.Token, parent []string) (*Scope, bool) {
	toks = trimSpace(toks)
	sc := &Scope{}
	// list returns the text of the selector list in the parentheses at
	// toks[0] and the tokens after them.
	list := func(toks []tcss.Token) (string, []tcss.Token, bool) {
		if len(toks) == 0 || toks[0].TokenType != tcss.LeftParenthesisToken {
			return "", nil, false
		}
		k := skipToks(toks, 0, len(toks))
		if toks[k-1].TokenType != tcss.RightParenthesisToken || k < 3 {
			return "", nil, false
		}
		text := strings.TrimSpace(tokensText(toks[1 : k-1]))
		if text == "" {
			return "", nil, false
		}
		if parent != nil {
			text = strings.ReplaceAll(text, "&", ":is("+strings.Join(parent, ", ")+")")
		}
		return text, trimSpace(toks[k:]), true
	}
	if len(toks) > 0 && toks[0].TokenType == tcss.LeftParenthesisToken {
		var ok bool
		if sc.Start, toks, ok = list(toks); !ok {
			return nil, false
		}
	}
	if len(toks) > 0 {
		if toks[0].TokenType != tcss.IdentToken || !strings.EqualFold(string(toks[0].Data), "to") {
			return nil, false
		}
		var ok bool
		if sc.End, toks, ok = list(trimSpace(toks[1:])); !ok || len(toks) > 0 {
			return nil, false
		}
		sc.End = strings.Join(scopeRelative(selectorList(sc.End, nil)), ", ")
	}
	if sc.Start == "" && parent != nil {
		sc.Start = strings.Join(parent, ", ")
	}
	return sc, true
}

// scopeRoot is the selector of the declarations directly in an @scope
// rule, and the parent of its rules, see nestSelectors.
const scopeRoot = ":where(:scope)"

// scopeRelative makes the selectors of a rule in an @scope relative to
// the scoping root: a selector without :scope or & is of a descendant of
// it, or stands in the relation of its leading combinator to it.
func scopeRelative(sels []string) []string {
	out := make([]string, len(sels))
	for i, s := range sels {
		if strings.Contains(s, "&") || strings.Contains(strings.ToLower(s), ":scope") {
			out[i] = s
		} else {
			out[i] = ":where(:scope) " + s
		}
	}
	return out
}

// styleRule adds the rule with the declarations in toks[a:b] for sels,
// and the rules nested in it.
func (p *sheetParser) styleRule(a, b int, sels []string, media string) {
	if len(sels) == 0 {
		return
	}
	p.block(a, b, sels, nil, media)
}

// block parses the contents of a style rule: declarations, and nested
// rules if sels is not nil. Declarations go to add, or to new rules for
// sels in media.
func (p *sheetParser) block(a, b int, sels []string, add func(Decl), media ...string) {
	m := ""
	if len(media) > 0 {
		m = media[0]
	}
	var idx []int // the rules for sels that the declarations go to
	if add == nil {
		newRules := func() {
			p.group++
			for _, sel := range sels {
				idx = append(idx, len(p.sh.Rules))
				p.sh.Rules = append(p.sh.Rules, Rule{Selector: sel, Group: p.group, Media: m, Layer: p.layer, Scope: p.scope, Container: p.container})
			}
		}
		// The rules are there even without declarations: they count
		// for the place of an @import. Those of the declarations of an
		// @scope only come with declarations.
		if len(sels) != 1 || sels[0] != scopeRoot {
			newRules()
		}
		add = func(d Decl) {
			if idx == nil {
				newRules()
			}
			for _, k := range idx {
				p.sh.Rules[k].Decls = append(p.sh.Rules[k].Decls, d)
			}
		}
	}
	for i := a; i < b; {
		t := p.toks[i].TokenType
		switch {
		case t == tcss.WhitespaceToken || t == tcss.SemicolonToken:
			i++
		case t == tcss.AtKeywordToken:
			if sels == nil {
				i = p.atRule(i, b, false, m, []string{}) // skipped
				continue
			}
			// Declarations after a nested rule form rules of their own,
			// which come later in the order.
			idx = nil
			i = p.atRule(i, b, false, m, sels)
		case t == tcss.IdentToken || t == tcss.CustomPropertyNameToken:
			if j, ok := p.declaration(i, b, add); ok {
				i = j
				continue
			}
			if sels == nil {
				i = p.skipStatement(i, b)
				continue
			}
			idx = nil
			i = p.qualified(i, b, m, sels, true)
		default:
			if sels == nil {
				i = p.skipStatement(i, b)
				continue
			}
			idx = nil
			i = p.qualified(i, b, m, sels, true)
		}
	}
}

// skipStatement returns the index after the ";" that ends the statement
// at i.
func (p *sheetParser) skipStatement(i, b int) int {
	for i < b {
		if p.toks[i].TokenType == tcss.SemicolonToken {
			return i + 1
		}
		i = p.skip(i, b)
	}
	return b
}

// declaration parses the declaration at i, an identifier. It reports
// false when it is not one: no colon, or a block in the value of a
// property that is not custom.
func (p *sheetParser) declaration(i, b int, add func(Decl)) (int, bool) {
	j := i + 1
	for j < b && p.toks[j].TokenType == tcss.WhitespaceToken {
		j++
	}
	if j >= b || p.toks[j].TokenType != tcss.ColonToken {
		return i, false
	}
	start := j + 1
	end := start
	for end < b && p.toks[end].TokenType != tcss.SemicolonToken {
		end = p.skip(end, b)
	}
	name := p.toks[i].Data
	val := p.toks[start:end]
	if !strings.HasPrefix(string(name), "--") && !blocksValid(val) {
		return i, false
	}
	if p.sh != nil && len(p.sh.Namespaces) > 0 {
		val = p.attrNamespaces(val)
	}
	if d, ok := decl(name, val); ok {
		add(d)
	}
	return min(end+1, b), true
}

// attrNamespaces puts the URI of the namespace that a prefix in the
// attr() functions of toks stands for in its place, as a string:
// attr(svg|x) becomes attr("http://www.w3.org/2000/svg"|x). The prefixes
// are those of the @namespace rules of this sheet, which the value does
// not carry along. A prefix that is not declared stays, and matches no
// attribute.
func (p *sheetParser) attrNamespaces(toks []tcss.Token) []tcss.Token {
	var out []tcss.Token
	for i, t := range toks {
		if t.TokenType != tcss.IdentToken || i+2 >= len(toks) || toks[i+1].TokenType != tcss.DelimToken || string(toks[i+1].Data) != "|" ||
			toks[i+2].TokenType != tcss.IdentToken {
			continue
		}
		k := i - 1
		for k >= 0 && toks[k].TokenType == tcss.WhitespaceToken {
			k--
		}
		if k < 0 || toks[k].TokenType != tcss.FunctionToken || !strings.EqualFold(Unescape(string(toks[k].Data)), "attr(") {
			continue
		}
		uri, ok := p.sh.Namespaces[Unescape(string(t.Data))]
		if !ok {
			continue
		}
		if out == nil {
			out = append([]tcss.Token(nil), toks...)
		}
		q := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\a `).Replace(uri)
		out[i] = tcss.Token{TokenType: tcss.StringToken, Data: []byte(`"` + q + `"`)}
	}
	if out == nil {
		return toks
	}
	return out
}

// addImport adds the @import with the prelude toks.
func (p *sheetParser) addImport(vals []tcss.Token) {
	var im Import
	var rest []tcss.Token
	// The first token must be the URL: a url() or a string.
	for len(vals) > 0 && vals[0].TokenType == tcss.WhitespaceToken {
		vals = vals[1:]
	}
	if len(vals) == 0 || vals[0].TokenType != tcss.URLToken && vals[0].TokenType != tcss.StringToken &&
		!(vals[0].TokenType == tcss.FunctionToken && strings.EqualFold(string(vals[0].Data), "url(")) {
		return
	}
	skipTo := 0
	for i, t := range vals {
		if i < skipTo {
			continue
		}
		switch {
		case i == 0 && t.TokenType == tcss.URLToken:
			im.URL = urlTokenValue(string(t.Data))
		case i == 0 && t.TokenType == tcss.StringToken:
			im.URL = Unquote(string(t.Data))
		case i == 0 && t.TokenType == tcss.FunctionToken:
			for k, u := range vals[1:] {
				if u.TokenType == tcss.StringToken && im.URL == "" {
					im.URL = Unquote(string(u.Data))
				}
				if u.TokenType == tcss.RightParenthesisToken {
					skipTo = k + 2
					break
				}
			}
		default:
			rest = append(rest, t)
		}
	}
	if im.URL == "" {
		return
	}
	// The media query list may follow a layer and a supports()
	// condition (CSS Cascade 5); a condition that fails drops the
	// @import, as does a layer() without a valid name.
	rest = trimSpace(rest)
	layer, inLayer := "", false
	if len(rest) > 0 && rest[0].TokenType == tcss.IdentToken && strings.EqualFold(Unescape(string(rest[0].Data)), "layer") {
		inLayer = true
		rest = trimSpace(rest[1:])
	} else if len(rest) > 0 && rest[0].TokenType == tcss.FunctionToken && strings.EqualFold(Unescape(string(rest[0].Data)), "layer(") {
		end := skipToks(rest, 0, len(rest))
		arg := rest[1:end]
		if n := len(arg); n > 0 && arg[n-1].TokenType == tcss.RightParenthesisToken {
			arg = arg[:n-1]
		}
		names, ok := layerNames(arg)
		if !ok || len(names) != 1 {
			return
		}
		layer, inLayer = names[0], true
		rest = trimSpace(rest[end:])
	}
	if len(rest) > 0 && rest[0].TokenType == tcss.FunctionToken && strings.EqualFold(Unescape(string(rest[0].Data)), "supports(") {
		end := skipToks(rest, 0, len(rest))
		cond := rest[1:end]
		if n := len(cond); n > 0 && cond[n-1].TokenType == tcss.RightParenthesisToken {
			cond = cond[:n-1]
		}
		if !supportsTokens(cond, true, p.namespaces()) {
			return
		}
		rest = rest[end:]
	}
	im.Rules, im.Late = len(p.sh.Rules), p.seenAtRule
	im.Layers = len(p.sh.Layers)
	if inLayer {
		if layer == "" {
			p.anonLayers++
			layer = fmt.Sprintf("\x00%d", p.anonLayers)
		}
		im.Layer = layer
	}
	im.Media = strings.TrimSpace(tokensText(rest))
	p.sh.Imports = append(p.sh.Imports, im)
}
