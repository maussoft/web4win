package css

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	tcss "github.com/tdewolff/parse/v2/css"
)

// The CSS Object Model serializes the values of declarations in a
// canonical form: numbers without a plus sign, leading or trailing
// zeros, units in lower case, strings and URLs in double quotes, sRGB
// colours as rgb() or rgba(), a comma followed by one space and other
// white space as one space.

// SerializeNumber returns the shortest form of v with at most six
// significant digits, as browsers serialize numbers.
func SerializeNumber(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	if v == math.Trunc(v) && math.Abs(v) < 1e15 {
		if v == 0 {
			return "0"
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	r, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 6, 64), 64)
	if r == 0 {
		return "0"
	}
	return strconv.FormatFloat(r, 'f', -1, 64)
}

// SerializeString returns s as a CSS string in double quotes.
func SerializeString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == 0:
			b.WriteRune(0xFFFD)
		case r < 0x20 || r == 0x7F:
			b.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// SerializeIdent returns s as a CSS identifier, escaped where it must be,
// as CSS.escape does.
func SerializeIdent(s string) string {
	var b strings.Builder
	first := true
	for i, r := range s {
		switch {
		case r == 0:
			b.WriteRune(0xFFFD)
		case r >= 1 && r <= 0x1F || r == 0x7F:
			b.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
		case first && r >= '0' && r <= '9':
			b.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
		case i == 1 && s[0] == '-' && r >= '0' && r <= '9':
			b.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
		case first && r == '-' && len(s) == 1:
			b.WriteString("\\-")
		case r >= 0x80 || r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			b.WriteRune(r)
		default:
			b.WriteByte('\\')
			b.WriteRune(r)
		}
		first = false
	}
	return b.String()
}

// splitDimension splits the text of a dimension token into its number and
// unit.
func splitDimension(d string) (num, unit string) {
	i := 0
	if i < len(d) && (d[i] == '+' || d[i] == '-') {
		i++
	}
	for i < len(d) && (d[i] >= '0' && d[i] <= '9' || d[i] == '.') {
		i++
	}
	if i < len(d) && (d[i] == 'e' || d[i] == 'E') {
		j := i + 1
		if j < len(d) && (d[j] == '+' || d[j] == '-') {
			j++
		}
		if j < len(d) && d[j] >= '0' && d[j] <= '9' {
			for j < len(d) && d[j] >= '0' && d[j] <= '9' {
				j++
			}
			i = j
		}
	}
	return d[:i], d[i:]
}

func serializeNumberText(s string) string {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return s
	}
	return SerializeNumber(v)
}

// SerializeColorText returns the canonical form of a colour that is
// written as a hex colour or with rgb(), rgba(), hsl(), hsla() or hwb():
// rgb() or rgba(), as for sRGB colours; ok is false for other text.
func SerializeColorText(s string) (string, bool) {
	l := strings.ToLower(s)
	switch {
	case strings.HasPrefix(l, "#"), strings.HasPrefix(l, "rgb"), strings.HasPrefix(l, "hsl"), strings.HasPrefix(l, "hwb("):
	default:
		return "", false
	}
	if strings.Contains(l, "var(") || strings.Contains(l, "attr(") || strings.Contains(l, "from ") || strings.Contains(l, "none") || strings.Contains(l, "calc(") {
		return "", false
	}
	c, cur, ok := ParseColor(s)
	if !ok || cur {
		return "", false
	}
	return SerializeColor(c), true
}

// SerializeColor returns c as rgb() or rgba(), with the alpha rounded as
// browsers do: to two decimals when that gives the same byte, else three.
func SerializeColor(c Color) string {
	rgb := strconv.Itoa(int(c.R)) + ", " + strconv.Itoa(int(c.G)) + ", " + strconv.Itoa(int(c.B))
	if c.A == 255 {
		return "rgb(" + rgb + ")"
	}
	return "rgba(" + rgb + ", " + SerializeAlpha(c.A) + ")"
}

// SerializeAlpha returns an alpha byte as a number from 0 to 1.
func SerializeAlpha(a uint8) string {
	v := math.Round(float64(a)/255*100) / 100
	if uint8(math.Round(v*255)) != a {
		v = math.Round(float64(a)/255*1000) / 1000
	}
	return SerializeNumber(v)
}

// NormalizeValue returns the value of a declaration of prop as the CSS
// Object Model serializes it. The values of custom properties and values
// with var() stay as written, without the white space at their ends.
func NormalizeValue(prop, v string) string {
	v = strings.TrimSpace(v)
	lv := strings.ToLower(v)
	if strings.HasPrefix(prop, "--") || strings.Contains(lv, "var(") || strings.Contains(lv, "attr(") {
		return v
	}
	s := normalizeTokens(trimSpace(tokenize(v)))
	switch prop {
	case "font-family":
		s = normalizeFamilies(s)
	case "content", "counter-reset", "counter-increment", "counter-set":
		s = strings.ReplaceAll(s, ", decimal)", ")")
	}
	if takesColor(prop) {
		s = lowerSystemColors(s)
	}
	return s
}

// takesColor reports whether the values of prop may hold colors.
func takesColor(prop string) bool {
	if strings.Contains(prop, "color") || strings.HasPrefix(prop, "border") || strings.HasPrefix(prop, "outline") {
		return true
	}
	switch prop {
	case "background", "fill", "stroke", "box-shadow", "text-shadow", "text-decoration", "column-rule", "text-emphasis":
		return true
	}
	return false
}

// lowerSystemColors writes the system colors of the normalized value s in
// lower case.
func lowerSystemColors(s string) string {
	var b strings.Builder
	for _, t := range tokenize(s) {
		d := string(t.Data)
		if t.TokenType == tcss.IdentToken {
			if l := asciiLower(d); systemColors[l] != 0 || l == "canvastext" || l == "buttontext" {
				d = l
			}
		}
		b.WriteString(d)
	}
	return b.String()
}

// normalizeTokens serializes toks as NormalizeValue does.
func normalizeTokens(toks []tcss.Token) string {
	var b strings.Builder
	space := false // white space before the next token
	last := tcss.ErrorToken
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		d := string(t.Data)
		switch t.TokenType {
		case tcss.WhitespaceToken:
			space = true
			continue
		case tcss.CommaToken:
			b.WriteString(", ")
			space, last = false, t.TokenType
			continue
		case tcss.RightParenthesisToken, tcss.RightBracketToken:
			b.WriteString(d)
			space, last = false, t.TokenType
			continue
		}
		if t.TokenType == tcss.DelimToken && d == "/" {
			if last != tcss.CommaToken && last != tcss.LeftParenthesisToken && last != tcss.FunctionToken && b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString("/ ")
			space, last = false, tcss.CommaToken
			continue
		}
		if space && b.Len() > 0 && last != tcss.CommaToken && last != tcss.LeftParenthesisToken && last != tcss.FunctionToken && last != tcss.LeftBracketToken {
			b.WriteByte(' ')
		}
		space = false
		last = t.TokenType
		switch t.TokenType {
		case tcss.NumberToken:
			b.WriteString(serializeNumberText(d))
		case tcss.PercentageToken:
			b.WriteString(serializeNumberText(strings.TrimSuffix(d, "%")) + "%")
		case tcss.DimensionToken:
			num, unit := splitDimension(d)
			u := Unescape(unit)
			if plainName(u) {
				u = strings.ToLower(u)
			} else {
				u = unit
			}
			b.WriteString(serializeNumberText(num) + u)
		case tcss.StringToken:
			b.WriteString(SerializeString(Unquote(d)))
		case tcss.URLToken:
			b.WriteString("url(" + SerializeString(urlTokenValue(d)) + ")")
		case tcss.HashToken:
			if s, ok := SerializeColorText(d); ok {
				b.WriteString(s)
			} else {
				b.WriteString(d)
			}
		case tcss.FunctionToken:
			name := strings.ToLower(Unescape(strings.TrimSuffix(d, "(")))
			end := skipToks(toks, i, len(toks))
			if name == "url" || name == "src" {
				// A quoted URL: url("x" modifiers).
				b.WriteString(name + "(" + normalizeTokens(trimSpace(toks[i+1:max(i+1, end-1)])) + ")")
				i = end - 1
				last = tcss.RightParenthesisToken
				continue
			}
			if s, ok := SerializeColorText(tokensText(toks[i:end])); ok {
				b.WriteString(s)
				i = end - 1
				last = tcss.RightParenthesisToken
				continue
			}
			b.WriteString(name + "(")
		case tcss.IdentToken:
			u := Unescape(d)
			if plainName(u) && !strings.HasPrefix(u, "--") {
				b.WriteString(u)
			} else {
				b.WriteString(SerializeIdent(u))
			}
		default:
			b.WriteString(d)
		}
	}
	return b.String()
}

// genericFamilies are the keywords of font-family that a quoted name is not.
var genericFamilies = map[string]bool{
	"serif": true, "sans-serif": true, "cursive": true, "fantasy": true, "monospace": true, "system-ui": true,
	"emoji": true, "math": true, "fangsong": true, "ui-serif": true, "ui-sans-serif": true, "ui-monospace": true,
	"ui-rounded": true, "generic": true, "initial": true, "inherit": true, "unset": true, "default": true,
	"revert": true, "revert-layer": true, "revert-rule": true,
}

// normalizeFamilies writes the quoted names of a font-family list without
// quotes when they are made of identifiers that are not keywords.
func normalizeFamilies(s string) string {
	parts := SplitTop(s, ',')
	for i, p := range parts {
		p = strings.TrimSpace(p)
		parts[i] = p
		if len(p) < 2 || p[0] != '"' {
			continue
		}
		name := Unquote(p)
		words := strings.Split(name, " ")
		ok := name != ""
		for _, w := range words {
			if w == "" || SerializeIdent(w) != w || genericFamilies[strings.ToLower(w)] && len(words) == 1 {
				ok = false
			}
		}
		if ok {
			parts[i] = name
		}
	}
	return strings.Join(parts, ", ")
}

// IsIdent reports whether s, without escapes, is an identifier.
func IsIdent(s string) bool {
	if s == "" || s == "-" {
		return false
	}
	t := strings.TrimPrefix(s, "-")
	if t != "" && (t[0] >= '0' && t[0] <= '9') {
		return false
	}
	for _, r := range s {
		if !isIdentRune(r) {
			return false
		}
	}
	return true
}

// isASCIIIdentStart tells whether r starts an identifier.
func isIdentRune(r rune) bool {
	return r >= 0x80 || r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

var _ = utf8.RuneLen
