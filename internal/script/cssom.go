package script

import (
	"strings"

	"github.com/dop251/goja"
)

// splitRules splits the text of a style sheet into the texts of its rules:
// at-rules that end in a semicolon or a block, and style rules. Comments
// go; what is left after the last rule is not one.
func splitRules(text string) []string {
	var out []string
	var b strings.Builder
	depth := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '/' && i+1 < len(text) && text[i+1] == '*':
			end := strings.Index(text[i+2:], "*/")
			if end < 0 {
				i = len(text)
			} else {
				i += end + 3
			}
			continue
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(text) && text[j] != c && text[j] != '\n' {
				if text[j] == '\\' {
					j++
				}
				j++
			}
			b.WriteString(text[i:min(j+1, len(text))])
			i = j
			continue
		case c == '\\' && i+1 < len(text):
			b.WriteString(text[i : i+2])
			i++
			continue
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth <= 0 {
				b.WriteByte(c)
				if s := strings.TrimSpace(b.String()); s != "}" {
					out = append(out, s)
				}
				b.Reset()
				depth = 0
				continue
			}
		case c == ';' && depth == 0:
			if s := strings.TrimSpace(b.String()); strings.HasPrefix(s, "@") {
				out = append(out, s+";")
			}
			b.Reset()
			continue
		}
		if b.Len() == 0 && (c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f') {
			continue
		}
		b.WriteByte(c)
	}
	return out
}

// installCSSOM adds what the style sheets of scripts need to __n.
func (p *Page) installCSSOM(n *goja.Object) {
	n.Set("cssRules", func(c goja.FunctionCall) goja.Value {
		var out []any
		for _, r := range splitRules(c.Argument(0).String()) {
			out = append(out, r)
		}
		return p.vm.NewArray(out...)
	})
}
