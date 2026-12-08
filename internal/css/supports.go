package css

import (
	"strings"

	tcss "github.com/tdewolff/parse/v2/css"
)

// The tests of @supports that need the engine, which sets them: whether
// it takes a declaration and a selector, with the namespace prefixes of
// its sheet, and loads a font format and a font technology. Without them
// none is supported.
var (
	SupportsDecl       func(prop, value string) bool
	SupportsSelector   func(sel string, ns map[string]string) bool
	SupportsFontFormat func(format string) bool
	SupportsFontTech   func(tech string) bool
)

// Supports evaluates the condition of @supports, as CSS Conditional 4
// says: a declaration in parentheses is true when the engine takes the
// property with that value, selector(), font-format() and font-tech()
// when it knows the selector, format or technology, and any other
// function or parenthesized text is false. A condition that does not
// follow the grammar, as one that mixes "and" and "or" without
// parentheses, is false as a whole.
func Supports(cond string) bool {
	return supportsTokens(tokenize(cond), false, nil)
}

// supportsEnv holds the namespace prefixes of the sheet of a condition.
type supportsEnv struct{ ns map[string]string }

// supportsTokens evaluates a supports condition in toks. With decl, as in
// the supports() of @import, a bare declaration is one too.
func supportsTokens(toks []tcss.Token, decl bool, ns map[string]string) bool {
	e := supportsEnv{ns}
	toks = trimSpace(toks)
	if decl {
		if v, ok := e.supportsDeclaration(toks); ok {
			return v
		}
	}
	v, ok := e.supportsCondition(toks)
	return ok && v
}

// supportsCondition evaluates a <supports-condition>: it reports false
// for ok when toks are not one.
func (e supportsEnv) supportsCondition(toks []tcss.Token) (v, ok bool) {
	toks = trimSpace(toks)
	if len(toks) == 0 {
		return false, false
	}
	if isKeyword(toks[0], "not") {
		if len(toks) < 2 || toks[1].TokenType != tcss.WhitespaceToken {
			return false, false
		}
		in := trimSpace(toks[1:])
		if len(in) == 0 || skipToks(in, 0, len(in)) != len(in) {
			return false, false
		}
		v, ok := e.supportsInParens(in)
		return !v, ok
	}
	op := ""
	result := false
	for i := 0; ; {
		end := skipToks(toks, i, len(toks))
		v, ok := e.supportsInParens(toks[i:end])
		if !ok {
			return false, false
		}
		switch op {
		case "":
			result = v
		case "and":
			result = result && v
		case "or":
			result = result || v
		}
		// White space, "and" or "or", white space, the next one.
		j := end
		for j < len(toks) && toks[j].TokenType == tcss.WhitespaceToken {
			j++
		}
		if j == len(toks) {
			return result, true
		}
		if j == end || toks[j].TokenType != tcss.IdentToken {
			return false, false
		}
		kw := strings.ToLower(Unescape(string(toks[j].Data)))
		if kw != "and" && kw != "or" || op != "" && kw != op {
			return false, false
		}
		op = kw
		j++
		if j >= len(toks) || toks[j].TokenType != tcss.WhitespaceToken {
			return false, false
		}
		for j < len(toks) && toks[j].TokenType == tcss.WhitespaceToken {
			j++
		}
		if j == len(toks) {
			return false, false
		}
		i = j
	}
}

// supportsInParens evaluates a <supports-in-parens>, which is the one
// component value in toks: a condition or a declaration in parentheses,
// a supports function, or anything else in parentheses or a function,
// which is false.
func (e supportsEnv) supportsInParens(toks []tcss.Token) (v, ok bool) {
	if len(toks) == 0 {
		return false, false
	}
	t := toks[0]
	n := len(toks)
	closed := n >= 2 && toks[n-1].TokenType == tcss.RightParenthesisToken
	inner := toks[1:]
	if closed {
		inner = toks[1 : n-1]
	}
	switch t.TokenType {
	case tcss.LeftParenthesisToken:
		if v, ok := e.supportsCondition(inner); ok {
			return v, true
		}
		if v, ok := e.supportsDeclaration(trimSpace(inner)); ok {
			return v, true
		}
		return false, true // general-enclosed
	case tcss.FunctionToken:
		arg := trimSpace(inner)
		switch strings.ToLower(Unescape(string(t.Data))) {
		case "selector(":
			return SupportsSelector != nil && len(arg) > 0 && SupportsSelector(tokensText(arg), e.ns), true
		case "font-format(":
			return len(arg) == 1 && arg[0].TokenType == tcss.IdentToken && SupportsFontFormat != nil &&
				SupportsFontFormat(strings.ToLower(Unescape(string(arg[0].Data)))), true
		case "at-rule(":
			// CSS Conditional 5: an at-rule this parser knows.
			if len(arg) != 1 || arg[0].TokenType != tcss.AtKeywordToken {
				return false, true
			}
			name := strings.ToLower(Unescape(string(arg[0].Data)))
			return knownAtRule(name) || name == "@import", true
		case "font-tech(":
			return len(arg) == 1 && arg[0].TokenType == tcss.IdentToken && SupportsFontTech != nil &&
				SupportsFontTech(strings.ToLower(Unescape(string(arg[0].Data)))), true
		}
		return false, true // general-enclosed
	}
	return false, false
}

// supportsDeclaration evaluates a declaration in toks, which reports
// false for ok when toks are not one.
func (e supportsEnv) supportsDeclaration(toks []tcss.Token) (v, ok bool) {
	if len(toks) < 2 || toks[0].TokenType != tcss.IdentToken && toks[0].TokenType != tcss.CustomPropertyNameToken {
		return false, false
	}
	j := 1
	for j < len(toks) && toks[j].TokenType == tcss.WhitespaceToken {
		j++
	}
	if j >= len(toks) || toks[j].TokenType != tcss.ColonToken {
		return false, false
	}
	val := toks[j+1:]
	block := false
	for i := 0; i < len(val); i = skipToks(val, i, len(val)) {
		switch val[i].TokenType {
		case tcss.SemicolonToken, tcss.RightParenthesisToken, tcss.RightBracketToken, tcss.RightBraceToken:
			return false, true // not a single declaration
		case tcss.LeftBraceToken:
			block = true
		}
	}
	d, valid := decl(toks[0].Data, val)
	if !valid {
		return false, true
	}
	if strings.HasPrefix(d.Prop, "--") {
		// Any value but one with a "!" outside blocks, other than that
		// of !important, as <declaration-value> says.
		bangs := 0
		for i := 0; i < len(val); i = skipToks(val, i, len(val)) {
			if val[i].TokenType == tcss.DelimToken && string(val[i].Data) == "!" {
				bangs++
			}
		}
		if d.Important {
			bangs--
		}
		return bangs == 0, true
	}
	if block {
		return false, true
	}
	if e.ns != nil && !e.attrPrefixes(val) {
		return false, true
	}
	return d.Value != "" && SupportsDecl != nil && SupportsDecl(d.Prop, d.Value), true
}

func isKeyword(t tcss.Token, kw string) bool {
	return t.TokenType == tcss.IdentToken && strings.EqualFold(Unescape(string(t.Data)), kw)
}

// attrPrefixes tells whether the namespace prefixes in the attr()
// functions of toks, as in attr(x|href), are declared.
func (e supportsEnv) attrPrefixes(toks []tcss.Token) bool {
	for i, t := range toks {
		if t.TokenType != tcss.FunctionToken || !strings.EqualFold(Unescape(string(t.Data)), "attr(") {
			continue
		}
		args := trimSpace(toks[i+1:])
		if len(args) >= 2 && args[0].TokenType == tcss.IdentToken && args[1].TokenType == tcss.DelimToken && string(args[1].Data) == "|" {
			if _, ok := e.ns[Unescape(string(args[0].Data))]; !ok {
				return false
			}
		}
	}
	return true
}
