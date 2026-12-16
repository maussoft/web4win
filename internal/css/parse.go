// Package css parses style sheets into rules and declarations, and parses
// the values of declarations (lengths, colours, lists). It knows nothing
// about the document; matching and the cascade are in package engine.
package css

import (
	"regexp"
	"slices"
	"strings"

	tcss "github.com/tdewolff/parse/v2/css"
)

// Decl is one declaration, "color: red !important".
type Decl struct {
	Prop      string // lower case
	Value     string // as written, without !important
	Important bool
}

// Rule is a style rule with a single selector: a rule with a selector list
// is split into one rule per selector, each with the same declarations.
type Rule struct {
	Selector string
	Group    int    // the rules of one selector list share it
	Media    string // the media query list of the enclosing @media blocks, "" for all
	Layer    string // the full name of its cascade layer, "" when in none
	Scope    *Scope // the innermost @scope rule it is in, nil for none
	// Container are the conditions of the enclosing @container rules,
	// outermost first: one of each must match.
	Container [][]ContainerCond
	Decls     []Decl
}

// Scope is an @scope rule: the selector lists of its scope start and
// end, as written, "" for none, and the @scope rule it is in. Without a
// start the scoping root is the parent of the element that owns the
// style sheet. The selectors of the rules in it are relative to the
// scoping root: those without :scope or & get ":where(:scope) " before
// them.
type Scope struct {
	Start, End string
	Parent     *Scope
}

// Import is an @import of another style sheet.
type Import struct {
	URL   string
	Media string
	// An @import counts only before any rule. Rules is the number of
	// rules before it, which do not count if their selectors are invalid;
	// Late tells that another at-rule came before it.
	Rules int
	Late  bool
	// Layer is the full name of the cascade layer the sheet goes into,
	// "" for none; Layers is the number of layers of the sheet declared
	// before it.
	Layer  string
	Layers int
}

// CounterStyle is an @counter-style rule.
type CounterStyle struct {
	Name  string // as written: the names are case sensitive
	Media string // the media query list of the enclosing @media blocks
	Layer string // the full name of its cascade layer, "" when in none
	Decls []Decl
}

// Sheet is a parsed style sheet.
type Sheet struct {
	Rules         []Rule
	Imports       []Import
	CounterStyles []CounterStyle
	// Namespaces maps the prefixes of @namespace rules to their URI; ""
	// is the default namespace.
	Namespaces map[string]string
	// FontFaces are the @font-face rules, in order.
	FontFaces []FontFace
	// FeatureValues are the @font-feature-values rules, in order.
	FeatureValues []FeatureValues
	// PaletteValues are the @font-palette-values rules, in order.
	PaletteValues []PaletteValues
	// Layers are the declarations of the cascade layers, in order: a
	// layer is declared again only in other media.
	Layers []LayerDecl
	// Properties are the valid @property rules, in order.
	Properties []Property
	// Keyframes are the @keyframes rules, in order.
	Keyframes []Keyframes
	// CustomMedia are the @custom-media rules, in order.
	CustomMedia []CustomMedia
}

// CustomMedia is an @custom-media rule: its name, with the dashes, and
// its media query list, or "true" or "false".
type CustomMedia struct {
	Name, Query string
}

// Property is an @property rule, which registers a custom property: its
// name and descriptors.
type Property struct {
	Name, Syntax string
	Inherits     bool
	Initial      string // initial-value, which HasInitial tells is there
	HasInitial   bool
	Media        string // the media query list of the enclosing @media blocks
	Layer        string // the full name of its cascade layer, "" when in none
}

// Keyframes is an @keyframes rule.
type Keyframes struct {
	Name   string
	Media  string // the media query list of the enclosing @media blocks
	Layer  string // the full name of its cascade layer, "" when in none
	Frames []Keyframe
}

// Keyframe is a keyframe of an @keyframes rule: where it is in the
// animation, from 0 to 1, and its declarations.
type Keyframe struct {
	At    float64
	Decls []Decl
}

// LayerDecl declares a cascade layer: its full name, such as "a.b", and
// the media query list of the @media blocks it is in. Anonymous layers
// have names that start with "\x00".
type LayerDecl struct {
	Name, Media string
}

// PaletteValues is an @font-palette-values rule: its name, a dashed
// identifier, and its descriptors.
type PaletteValues struct {
	Name  string
	Decls []Decl
}

// FeatureValues is an @font-feature-values rule: the families it is for,
// as written, and its blocks, such as @styleset, with the names they
// define as declarations.
type FeatureValues struct {
	Families string
	Layer    string // the full name of its cascade layer, "" when in none
	Blocks   []FeatureBlock
}

// FeatureBlock is a block of an @font-feature-values rule: its type in
// lower case, such as "styleset", and its declarations, whose names are
// case-sensitive.
type FeatureBlock struct {
	Type  string
	Decls []Decl
}

// FontFace is an @font-face rule: its descriptors, the media query list
// of the @media blocks it is in and its cascade layer.
type FontFace struct {
	Decls []Decl
	Media string
	Layer string // the full name of its cascade layer, "" when in none
}

var importantRe = regexp.MustCompile(`(?i)\s*!\s*important\s*$`)

func tokensText(toks []tcss.Token) string {
	var b strings.Builder
	for _, t := range toks {
		b.Write(t.Data)
	}
	return b.String()
}

// valueText is the text of the tokens of a value, with the escapes in
// identifiers resolved: \72 ed is red.
func valueText(toks []tcss.Token) string {
	var b strings.Builder
	for _, t := range toks {
		if t.TokenType == tcss.URLToken || t.TokenType == tcss.FunctionToken {
			// The name may be escaped and in any case: \55 Rl( is url(.
			d := string(t.Data)
			if i := strings.IndexByte(d, '('); i > 0 && strings.EqualFold(Unescape(d[:i]), "url") {
				b.WriteString("url" + d[i:])
				continue
			}
		}
		if (t.TokenType == tcss.IdentToken || t.TokenType == tcss.FunctionToken) && strings.Contains(string(t.Data), `\`) {
			// Only when it gives a plain name: an escaped space or
			// other separator stays part of the identifier.
			if u := Unescape(string(t.Data)); plainName(strings.TrimSuffix(u, "(")) {
				b.WriteString(u)
				continue
			}
		}
		b.Write(t.Data)
	}
	// A function or parenthesis left open at the end of the sheet is
	// closed there.
	open := 0
	for _, t := range toks {
		switch t.TokenType {
		case tcss.FunctionToken, tcss.LeftParenthesisToken, tcss.BadURLToken:
			open++
		case tcss.RightParenthesisToken:
			open--
		}
	}
	for ; open > 0; open-- {
		b.WriteByte(')')
	}
	return b.String()
}

// plainName reports whether s is made of letters, digits, - and _ only.
func plainName(s string) bool {
	for _, r := range s {
		if !(r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r >= 0x80 && r != 0xFFFD) {
			return false
		}
	}
	return s != ""
}

// webkitAliases are the properties whose names with -webkit- before them
// are other names for them, as the Compatibility Standard lists them.
var webkitAliases = map[string]bool{
	"align-content": true, "align-items": true, "align-self": true, "animation": true, "animation-delay": true,
	"animation-direction": true, "animation-duration": true, "animation-fill-mode": true,
	"animation-iteration-count": true, "animation-name": true, "animation-play-state": true,
	"animation-timing-function": true, "backface-visibility": true, "background-clip": true,
	"background-origin": true, "background-size": true, "border-bottom-left-radius": true,
	"border-bottom-right-radius": true, "border-top-left-radius": true, "border-top-right-radius": true,
	"border-radius": true, "box-shadow": true, "box-sizing": true, "filter": true, "flex": true,
	"flex-basis": true, "flex-direction": true, "flex-flow": true, "flex-grow": true, "flex-shrink": true,
	"flex-wrap": true, "justify-content": true, "order": true, "perspective": true, "perspective-origin": true,
	"transform": true, "transform-origin": true, "transform-style": true, "transition": true,
	"transition-delay": true, "transition-duration": true, "transition-property": true,
	"transition-timing-function": true,
}

// Unprefix returns the property that the name prop, in lower case, is for.
func Unprefix(prop string) string {
	if p, ok := strings.CutPrefix(prop, "-webkit-"); ok && webkitAliases[p] {
		return p
	}
	return prop
}

func decl(prop []byte, toks []tcss.Token) (Decl, bool) {
	name := Unescape(string(prop))
	d := Decl{Prop: Unprefix(strings.ToLower(name))}
	if strings.HasPrefix(d.Prop, "--") {
		d.Prop = name // custom properties are case sensitive
	}
	if d.Prop == "--" || !validVars(toks) {
		return d, false
	}
	toks = lowerVars(toks)
	v := strings.TrimSpace(tokensText(toks))
	if !strings.HasPrefix(d.Prop, "--") {
		v = strings.TrimSpace(valueText(toks))
	}
	if loc := importantRe.FindStringIndex(v); loc != nil {
		d.Important = true
		v = v[:loc[0]]
	}
	d.Value = v
	// A "!" other than that of !important makes the declaration invalid,
	// as does a string or url() that is not closed.
	// A custom property takes a "!" in a block or function, as
	// <declaration-value> says, but no unmatched closing bracket.
	bangs, top := 0, 0
	depth := 0
	for _, t := range toks {
		switch t.TokenType {
		case tcss.BadStringToken, tcss.BadURLToken:
			return d, false
		case tcss.FunctionToken, tcss.LeftParenthesisToken, tcss.LeftBracketToken, tcss.LeftBraceToken:
			depth++
		case tcss.RightParenthesisToken, tcss.RightBracketToken, tcss.RightBraceToken:
			if depth == 0 {
				return d, false
			}
			depth--
		case tcss.DelimToken:
			if string(t.Data) == "!" {
				bangs++
				if depth == 0 {
					top++
				}
			}
		}
	}
	if d.Important {
		bangs--
		top--
	}
	if strings.HasPrefix(d.Prop, "--") || strings.Contains(v, "var(") {
		// Any tokens, the grammar is checked when var() is substituted.
		bangs = top
	}
	if bangs > 0 {
		return d, false
	}
	return d, d.Prop != ""
}

// validVars tells whether the var() functions in toks are valid: their
// name and fallback have no ";" or "!" outside the blocks and functions
// in them. The name is checked when it is substituted.
func validVars(toks []tcss.Token) bool {
	for i, t := range toks {
		if t.TokenType != tcss.FunctionToken || !strings.EqualFold(string(t.Data), "var(") {
			continue
		}
		end := skipToks(toks, i, len(toks))
		if toks[end-1].TokenType == tcss.RightParenthesisToken {
			end--
		}
		for k := i + 1; k < end; k = skipToks(toks, k, end) {
			switch {
			case toks[k].TokenType == tcss.SemicolonToken,
				toks[k].TokenType == tcss.DelimToken && string(toks[k].Data) == "!":
				return false
			}
		}
	}
	return true
}

// lowerVars returns toks with the var() functions named in lower case,
// as the engine looks for them.
func lowerVars(toks []tcss.Token) []tcss.Token {
	var out []tcss.Token
	for i, t := range toks {
		if t.TokenType == tcss.FunctionToken && string(t.Data) != "var(" && strings.EqualFold(string(t.Data), "var(") {
			if out == nil {
				out = slices.Clone(toks)
			}
			out[i].Data = []byte("var(")
		}
	}
	if out == nil {
		return toks
	}
	return out
}

// ParseInline parses the declarations of a style attribute.
func ParseInline(s string) []Decl {
	var decls []Decl
	p := &sheetParser{toks: tokenize(s)}
	p.block(0, len(p.toks), nil, func(d Decl) { decls = append(decls, d) })
	return decls
}

// Parse parses a style sheet. Errors are skipped as the CSS rules say:
// a bad declaration or rule is dropped and parsing goes on after it.
func Parse(s string) *Sheet {
	p := &sheetParser{sh: &Sheet{}, toks: tokenize(s)}
	p.rules(0, len(p.toks), true, "", nil)
	return p.sh
}

// nestSelectors makes the selectors of a rule nested in one with the
// selectors outer: & stands for an outer selector, and without it the
// rule is for descendants.
func nestSelectors(outer, inner []string) []string {
	var out []string
	for _, o := range outer {
		if o == scopeRoot {
			// The rules of an @scope, relative to its root.
			out = append(out, scopeRelative(inner)...)
			continue
		}
		for _, in := range inner {
			if strings.Contains(in, "&") {
				out = append(out, strings.ReplaceAll(in, "&", ":is("+o+")"))
			} else {
				out = append(out, o+" "+in)
			}
		}
	}
	return out
}

func urlTokenValue(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 5 && strings.EqualFold(s[:4], "url(") && strings.HasSuffix(s, ")") {
		s = strings.TrimSpace(s[4 : len(s)-1])
	}
	return Unquote(s)
}

// SplitTop splits s at sep where it is not inside brackets, parentheses or
// quotes.
func SplitTop(s string, sep byte) []string {
	var parts []string
	depth, start := 0, 0
	var quote byte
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
		case c == sep && depth == 0:
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	return append(parts, s[start:])
}

// Unquote removes the quotes around a CSS string and resolves its escapes.
func Unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	} else if len(s) >= 1 && (s[0] == '"' || s[0] == '\'') {
		// Not closed at the end of the sheet; a \ there is dropped.
		s = strings.TrimSuffix(s[1:], `\`)
	}
	return Unescape(s)
}

// Unescape resolves CSS escapes: \" and hex escapes such as \201C.
func Unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			b.WriteByte(c)
			continue
		}
		i++
		j := i
		var r rune
		for j < len(s) && j-i < 6 && isHex(s[j]) {
			r = r*16 + rune(hexVal(s[j]))
			j++
		}
		if j > i {
			if r == 0 || r > 0x10FFFF {
				r = 0xFFFD
			}
			b.WriteRune(r)
			if j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n') {
				j++
			}
			i = j - 1
			continue
		}
		if s[i] == '\n' {
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	default:
		return int(c-'A') + 10
	}
}
