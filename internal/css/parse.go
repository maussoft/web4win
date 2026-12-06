// Package css parses style sheets into rules and declarations, and parses
// the values of declarations (lengths, colours, lists). It knows nothing
// about the document; matching and the cascade are in package engine.
package css

import (
	"io"
	"regexp"
	"strings"

	"github.com/tdewolff/parse/v2"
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
	Media    string // the media query list of the enclosing @media blocks, "" for all
	Decls    []Decl
}

// Import is an @import of another style sheet.
type Import struct {
	URL   string
	Media string
}

// Sheet is a parsed style sheet.
type Sheet struct {
	Rules   []Rule
	Imports []Import
}

var importantRe = regexp.MustCompile(`(?i)\s*!\s*important\s*$`)

func tokensText(toks []tcss.Token) string {
	var b strings.Builder
	for _, t := range toks {
		b.Write(t.Data)
	}
	return b.String()
}

func decl(prop []byte, toks []tcss.Token) (Decl, bool) {
	v := strings.TrimSpace(tokensText(toks))
	d := Decl{Prop: strings.ToLower(string(prop))}
	if strings.HasPrefix(d.Prop, "--") {
		d.Prop = string(prop) // custom properties are case sensitive
	}
	if loc := importantRe.FindStringIndex(v); loc != nil {
		d.Important = true
		v = v[:loc[0]]
	}
	d.Value = v
	// A "!" other than that of !important makes the declaration invalid.
	bangs := 0
	for _, t := range toks {
		if t.TokenType == tcss.DelimToken && string(t.Data) == "!" {
			bangs++
		}
	}
	if d.Important {
		bangs--
	}
	if bangs > 0 && !strings.HasPrefix(d.Prop, "--") {
		return d, false
	}
	return d, d.Prop != ""
}

// ParseInline parses the declarations of a style attribute.
func ParseInline(s string) []Decl {
	p := tcss.NewParser(parse.NewInputString(s), true)
	var decls []Decl
	for {
		gt, _, data := p.Next()
		switch gt {
		case tcss.ErrorGrammar:
			if p.Err() == io.EOF {
				return decls
			}
		case tcss.DeclarationGrammar, tcss.CustomPropertyGrammar:
			if d, ok := decl(data, p.Values()); ok {
				decls = append(decls, d)
			}
		}
	}
}

// Parse parses a style sheet. Errors are skipped as the CSS rules say:
// a bad declaration or rule is dropped and parsing goes on after it.
func Parse(s string) *Sheet {
	sh := &Sheet{}
	p := tcss.NewParser(parse.NewInputString(s), false)
	// Each open at-rule block is either a @media/@supports block, whose
	// rules count (with its media), or another one whose content is skipped.
	type block struct {
		media string
		skip  bool
	}
	var stack []block
	curMedia := func() (string, bool) {
		var parts []string
		for _, b := range stack {
			if b.skip {
				return "", true
			}
			if b.media != "" {
				parts = append(parts, b.media)
			}
		}
		return strings.Join(parts, " and "), false
	}
	var cur []int // indices of the rules of the open ruleset
	for {
		gt, _, data := p.Next()
		switch gt {
		case tcss.ErrorGrammar:
			if p.Err() == io.EOF {
				return sh
			}
		case tcss.AtRuleGrammar:
			if strings.EqualFold(string(data), "@import") {
				vals := p.Values()
				var im Import
				var rest []tcss.Token
				for i, t := range vals {
					switch t.TokenType {
					case tcss.URLToken:
						im.URL = urlTokenValue(string(t.Data))
					case tcss.StringToken:
						if im.URL == "" {
							im.URL = Unquote(string(t.Data))
						}
					case tcss.FunctionToken:
						if strings.EqualFold(string(t.Data), "url(") {
							for _, u := range vals[i+1:] {
								if u.TokenType == tcss.StringToken {
									im.URL = Unquote(string(u.Data))
									break
								}
							}
						}
					default:
						if im.URL != "" {
							rest = append(rest, t)
						}
					}
				}
				im.Media = strings.TrimSpace(tokensText(rest))
				if strings.HasSuffix(im.Media, ")") && strings.Count(im.Media, "(") < strings.Count(im.Media, ")") {
					im.Media = strings.TrimSpace(strings.TrimSuffix(im.Media, ")"))
				}
				if im.URL != "" {
					sh.Imports = append(sh.Imports, im)
				}
			}
		case tcss.BeginAtRuleGrammar:
			name := strings.ToLower(string(data))
			switch name {
			case "@media":
				stack = append(stack, block{media: strings.TrimSpace(tokensText(p.Values()))})
			case "@supports":
				stack = append(stack, block{skip: !Supports(tokensText(p.Values()))})
			case "@layer", "@document", "@-moz-document":
				stack = append(stack, block{})
			case "@container", "@scope":
				// The tokenizer does not parse the block of these as rules,
				// it gives its raw tokens: parse those as a sheet of their
				// own. Their rules apply whatever the size of the container.
				var b strings.Builder
				for {
					gt, _, data := p.Next()
					if gt == tcss.EndAtRuleGrammar || gt == tcss.ErrorGrammar {
						break
					}
					b.Write(data)
				}
				media, skip := curMedia()
				if skip {
					break
				}
				inner := Parse(b.String())
				for _, r := range inner.Rules {
					if media != "" {
						if r.Media != "" {
							r.Media = media + " and " + r.Media
						} else {
							r.Media = media
						}
					}
					sh.Rules = append(sh.Rules, r)
				}
			default:
				stack = append(stack, block{skip: true})
			}
		case tcss.EndAtRuleGrammar:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case tcss.BeginRulesetGrammar:
			cur = cur[:0]
			media, skip := curMedia()
			if skip {
				cur = append(cur, -1)
				continue
			}
			for _, sel := range SplitTop(tokensText(p.Values()), ',') {
				sel = strings.TrimSpace(sel)
				if sel != "" {
					cur = append(cur, len(sh.Rules))
					sh.Rules = append(sh.Rules, Rule{Selector: sel, Media: media})
				}
			}
		case tcss.DeclarationGrammar, tcss.CustomPropertyGrammar:
			d, ok := decl(data, p.Values())
			if !ok {
				continue
			}
			for _, i := range cur {
				if i >= 0 {
					sh.Rules[i].Decls = append(sh.Rules[i].Decls, d)
				}
			}
		case tcss.EndRulesetGrammar:
			cur = cur[:0]
		}
	}
}

func urlTokenValue(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 5 && strings.EqualFold(s[:4], "url(") && strings.HasSuffix(s, ")") {
		s = strings.TrimSpace(s[4 : len(s)-1])
	}
	return Unquote(s)
}

// Supports evaluates the condition of @supports roughly: a declaration
// test is true when the property is one this engine knows. "not" flips it.
func Supports(cond string) bool {
	c := strings.ToLower(strings.TrimSpace(cond))
	if strings.HasPrefix(c, "not ") || strings.HasPrefix(c, "not(") {
		return false
	}
	if strings.Contains(c, "selector(") {
		return false
	}
	for _, p := range []string{"display:grid", "display: grid", "-webkit-", "-moz-", "backdrop-filter", "container", "aspect-ratio", "mask", "position:sticky", "position: sticky", "has(", "color-mix", "lab(", "oklch", "subgrid", "text-wrap"} {
		if strings.Contains(c, p) {
			return false
		}
	}
	return true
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
		s = s[1:]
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
