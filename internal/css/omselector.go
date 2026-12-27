package css

import (
	"strconv"
	"strings"

	tcss "github.com/tdewolff/parse/v2/css"
)

// ValidSelectorList reports whether text is a valid selector list of a
// style rule with the namespace prefixes ns; nested allows relative
// selectors and &, as in a rule nested in another. Set by the engine.
var ValidSelectorList func(text string, ns map[string]string, nested bool) bool

// SerializeSelectors returns the selector list text as the CSS Object
// Model serializes it, or ok false when it is not valid.
func SerializeSelectors(text string, ns map[string]string, nested bool) (string, bool) {
	toks := trimSpace(tokenize(text))
	if len(toks) == 0 || ValidSelectorList == nil || !ValidSelectorList(tokensText(toks), ns, nested) {
		return "", false
	}
	env := &selEnv{ns: ns}
	env.def, env.hasDef = ns[""]
	return serializeSelectorList(toks, env), true
}

// selEnv holds the namespace prefixes of the sheet of a selector, and its
// default namespace if it has one.
type selEnv struct {
	ns     map[string]string
	def    string
	hasDef bool
}

// selectorPseudoElements are the pseudo-elements that may be written with
// one colon.
var legacyPseudoElements = map[string]bool{"before": true, "after": true, "first-line": true, "first-letter": true}

func serializeSelectorList(toks []tcss.Token, env *selEnv) string {
	var parts []string
	start := 0
	for i := 0; i <= len(toks); {
		if i == len(toks) || toks[i].TokenType == tcss.CommaToken {
			parts = append(parts, serializeComplex(trimSpace(toks[start:i]), env))
			start = i + 1
			i++
			continue
		}
		i = skipToks(toks, i, len(toks))
	}
	return strings.Join(parts, ", ")
}

func isCombinator(t tcss.Token) bool {
	if t.TokenType == tcss.ColumnToken {
		return true
	}
	if t.TokenType != tcss.DelimToken {
		return false
	}
	switch string(t.Data) {
	case ">", "+", "~":
		return true
	}
	return false
}

// serializeComplex serializes a complex selector: its compound selectors
// joined by combinators with a space on each side.
func serializeComplex(toks []tcss.Token, env *selEnv) string {
	var b strings.Builder
	space := false
	i := 0
	for i < len(toks) {
		t := toks[i]
		switch {
		case t.TokenType == tcss.WhitespaceToken:
			space = true
			i++
			continue
		case isCombinator(t):
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.Write(t.Data)
			b.WriteByte(' ')
			space = false
			i++
			for i < len(toks) && toks[i].TokenType == tcss.WhitespaceToken {
				i++
			}
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		j := i
		for j < len(toks) && toks[j].TokenType != tcss.WhitespaceToken && !isCombinator(toks[j]) {
			j = skipToks(toks, j, len(toks))
		}
		b.WriteString(serializeCompound(toks[i:j], env))
		i = j
	}
	return b.String()
}

// serializeCompound serializes a compound selector.
func serializeCompound(toks []tcss.Token, env *selEnv) string {
	var b strings.Builder
	i := 0
	// The type selector, with its namespace prefix.
	isName := func(k int) bool {
		return k < len(toks) && (toks[k].TokenType == tcss.IdentToken || toks[k].TokenType == tcss.DelimToken && string(toks[k].Data) == "*")
	}
	isBar := func(k int) bool {
		return k < len(toks) && toks[k].TokenType == tcss.DelimToken && string(toks[k].Data) == "|"
	}
	name := func(t tcss.Token) string {
		if t.TokenType == tcss.DelimToken {
			return "*"
		}
		return SerializeIdent(Unescape(string(t.Data)))
	}
	prefix, elem, hasPrefix := "", "", false
	switch {
	case isName(0) && isBar(1) && isName(2):
		prefix, elem, hasPrefix = name(toks[0]), name(toks[2]), true
		i = 3
	case isBar(0) && isName(1):
		elem, hasPrefix = name(toks[1]), true
		i = 2
	case isName(0):
		elem = name(toks[0])
		i = 1
	}
	more := i < len(toks)
	if hasPrefix && prefix == "*" && !env.hasDef {
		hasPrefix = false
	}
	if hasPrefix && prefix != "*" && prefix != "" && env.hasDef {
		// A prefix of the default namespace is left out.
		if uri, ok := env.ns[Unescape(string(toks[0].Data))]; ok && uri == env.def {
			hasPrefix = false
		}
	}
	switch {
	case hasPrefix:
		b.WriteString(prefix + "|" + elem)
	case elem == "*" && more:
	default:
		b.WriteString(elem)
	}
	for i < len(toks) {
		t := toks[i]
		switch {
		case t.TokenType == tcss.HashToken:
			b.WriteString("#" + SerializeIdent(Unescape(string(t.Data[1:]))))
			i++
		case t.TokenType == tcss.DelimToken && string(t.Data) == "." && i+1 < len(toks):
			b.WriteString("." + SerializeIdent(Unescape(string(toks[i+1].Data))))
			i += 2
		case t.TokenType == tcss.LeftBracketToken:
			end := skipToks(toks, i, len(toks))
			b.WriteString(serializeAttr(trimSpace(toks[i+1 : end-1])))
			i = end
		case t.TokenType == tcss.ColonToken:
			elemColon := i+1 < len(toks) && toks[i+1].TokenType == tcss.ColonToken
			if elemColon {
				i++
			}
			if i+1 >= len(toks) {
				i++
				continue
			}
			n := toks[i+1]
			if n.TokenType == tcss.FunctionToken {
				fname := strings.ToLower(Unescape(strings.TrimSuffix(string(n.Data), "(")))
				end := skipToks(toks, i+1, len(toks))
				args := trimSpace(toks[i+2 : max(i+2, end-1)])
				if elemColon {
					b.WriteString("::")
				} else {
					b.WriteString(":")
				}
				b.WriteString(fname + "(" + serializePseudoArgs(fname, args, env) + ")")
				i = end
				continue
			}
			pname := strings.ToLower(Unescape(string(n.Data)))
			if elemColon || legacyPseudoElements[pname] {
				b.WriteString("::")
			} else {
				b.WriteString(":")
			}
			b.WriteString(SerializeIdent(pname))
			i += 2
		default:
			b.Write(t.Data)
			i++
		}
	}
	return b.String()
}

// serializeAttr serializes the inside of an attribute selector.
func serializeAttr(toks []tcss.Token) string {
	var parts []tcss.Token
	for _, t := range toks {
		if t.TokenType != tcss.WhitespaceToken {
			parts = append(parts, t)
		}
	}
	var b strings.Builder
	b.WriteByte('[')
	k := 0
	isBar := func(k int) bool {
		return k < len(parts) && parts[k].TokenType == tcss.DelimToken && string(parts[k].Data) == "|"
	}
	name := func(t tcss.Token) string {
		if t.TokenType == tcss.DelimToken {
			return string(t.Data)
		}
		return SerializeIdent(Unescape(string(t.Data)))
	}
	switch {
	case len(parts) >= 3 && isBar(1) && parts[2].TokenType == tcss.IdentToken:
		b.WriteString(name(parts[0]) + "|" + name(parts[2]))
		k = 3
	case len(parts) >= 2 && isBar(0):
		b.WriteString(name(parts[1]))
		k = 2
	case len(parts) >= 1:
		b.WriteString(name(parts[0]))
		k = 1
	}
	if k < len(parts) {
		op := string(parts[k].Data)
		k++
		if op != "=" && k < len(parts) && parts[k].TokenType == tcss.DelimToken && string(parts[k].Data) == "=" {
			op += "="
			k++
		}
		b.WriteString(op)
		if k < len(parts) {
			v := parts[k]
			if v.TokenType == tcss.StringToken {
				b.WriteString(SerializeString(Unquote(string(v.Data))))
			} else {
				b.WriteString(SerializeString(Unescape(string(v.Data))))
			}
			k++
		}
		if k < len(parts) {
			b.WriteString(" " + strings.ToLower(string(parts[k].Data)))
		}
	}
	b.WriteByte(']')
	return b.String()
}

// serializePseudoArgs serializes the argument of a functional pseudo-class
// or pseudo-element.
func serializePseudoArgs(name string, args []tcss.Token, env *selEnv) string {
	switch name {
	case "not", "is", "where", "matches", "any", "has", "host", "host-context", "slotted", "current", "past", "future", "-webkit-any":
		return serializeSelectorList(args, env)
	case "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type", "nth-col", "nth-last-col":
		// An+B, then "of" and a selector list.
		k := len(args)
		for j, t := range args {
			if isKeyword(t, "of") {
				k = j
				break
			}
		}
		s := serializeAnB(tokensText(args[:k]))
		if k < len(args) {
			s += " of " + serializeSelectorList(trimSpace(args[k+1:]), env)
		}
		return s
	}
	return normalizeSelectorTokens(args)
}

// normalizeSelectorTokens serializes the tokens of an argument that is
// not a selector, with each run of white space one space.
func normalizeSelectorTokens(toks []tcss.Token) string {
	var b strings.Builder
	space := false
	for _, t := range toks {
		switch t.TokenType {
		case tcss.WhitespaceToken:
			space = true
			continue
		case tcss.CommaToken:
			b.WriteString(", ")
			space = false
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		switch t.TokenType {
		case tcss.IdentToken:
			b.WriteString(SerializeIdent(Unescape(string(t.Data))))
		case tcss.StringToken:
			b.WriteString(SerializeString(Unquote(string(t.Data))))
		default:
			b.Write(t.Data)
		}
	}
	return b.String()
}

// serializeAnB returns the canonical form of An+B.
func serializeAnB(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), ""))
	switch s {
	case "odd":
		return "2n+1"
	case "even":
		return "2n"
	}
	a, b := 0, 0
	if i := strings.IndexByte(s, 'n'); i >= 0 {
		as := s[:i]
		switch as {
		case "", "+":
			a = 1
		case "-":
			a = -1
		default:
			v, err := strconv.Atoi(strings.TrimPrefix(as, "+"))
			if err != nil {
				return s
			}
			a = v
		}
		if rest := s[i+1:]; rest != "" {
			v, err := strconv.Atoi(strings.TrimPrefix(rest, "+"))
			if err != nil {
				return s
			}
			b = v
		}
	} else {
		v, err := strconv.Atoi(strings.TrimPrefix(s, "+"))
		if err != nil {
			return s
		}
		return strconv.Itoa(v)
	}
	var out string
	switch a {
	case 0:
		return strconv.Itoa(b)
	case 1:
		out = "n"
	case -1:
		out = "-n"
	default:
		out = strconv.Itoa(a) + "n"
	}
	switch {
	case b > 0:
		out += "+" + strconv.Itoa(b)
	case b < 0:
		out += strconv.Itoa(b)
	}
	return out
}
