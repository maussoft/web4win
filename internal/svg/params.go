package svg

import (
	"net/url"
	"strings"
)

// Linked parameters (CSS Linked Parameters): a page hands an SVG image
// values for its env(--name, fallback) references, by the link-parameters
// property, a param() modifier of url() or a :~:param() fragment
// directive.

// Param is one param() of a list: a custom property name, the type in
// angle brackets if one was given, and the value.
type Param struct {
	Name, Type, Value string
}

// ParseParams reads a list of param() functions, separated by commas,
// spaces or & as in a fragment. In each, the value follows the name (and
// type) after a colon or a comma. The functions that are not one are left
// out.
func ParseParams(s string) []Param {
	var out []Param
	for {
		i := strings.Index(strings.ToLower(s), "param(")
		if i < 0 {
			return out
		}
		s = s[i+len("param("):]
		end := closeParen(s)
		if end < 0 {
			return out
		}
		body := strings.TrimSpace(s[:end])
		s = s[end+1:]
		j := strings.IndexAny(body, ":,")
		if j < 0 {
			continue
		}
		head, value := strings.TrimSpace(body[:j]), strings.TrimSpace(body[j+1:])
		name, typ := head, ""
		if k := strings.IndexByte(head, '<'); k >= 0 {
			name, typ = strings.TrimSpace(head[:k]), strings.TrimSpace(head[k:])
		}
		if !strings.HasPrefix(name, "--") || len(name) < 3 || strings.ContainsAny(name, " \t\n") {
			continue
		}
		out = append(out, Param{Name: name, Type: typ, Value: value})
	}
}

// closeParen returns the index of the parenthesis that closes the one
// before s, or -1.
func closeParen(s string) int {
	depth := 0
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
		case c == '(':
			depth++
		case c == ')':
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return -1
}

// splitDirectives splits a fragment into the fragment and the parameters
// of its :~: directives.
func splitDirectives(frag string) (string, map[string]string) {
	i := strings.Index(frag, ":~:")
	if i < 0 {
		return frag, nil
	}
	params := map[string]string{}
	dir := frag[i+3:]
	if d, err := url.PathUnescape(dir); err == nil {
		dir = d
	}
	for _, p := range ParseParams(dir) {
		params[p.Name] = p.Value
	}
	return frag[:i], params
}

// WithParams replaces the env() references of the markup src that name a
// custom property by the value in params, else by their fallback, else
// by nothing.
func WithParams(src string, params map[string]string) string {
	if !strings.Contains(src, "env(") {
		return src
	}
	var b strings.Builder
	for {
		i := strings.Index(src, "env(")
		if i < 0 {
			b.WriteString(src)
			return b.String()
		}
		// Only env( as a function of its own, not the end of a name.
		if i > 0 && (isNameByte(src[i-1])) {
			b.WriteString(src[:i+4])
			src = src[i+4:]
			continue
		}
		rest := src[i+4:]
		end := closeParen(rest)
		if end < 0 {
			b.WriteString(src)
			return b.String()
		}
		body := rest[:end]
		name, fallback, hasFallback := strings.Cut(body, ",")
		name = strings.TrimSpace(name)
		if !strings.HasPrefix(name, "--") {
			// Another environment variable, such as safe-area-inset-top.
			b.WriteString(src[:i+4+end+1])
			src = rest[end+1:]
			continue
		}
		b.WriteString(src[:i])
		if v, ok := params[name]; ok {
			b.WriteString(v)
		} else if hasFallback {
			b.WriteString(WithParams(strings.TrimSpace(fallback), params))
		}
		src = rest[end+1:]
	}
}

func isNameByte(c byte) bool {
	return c == '-' || c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// Linked returns the image drawn with linked parameters besides those
// of the fragment of its URL: under, of the link-parameters property of
// the element that shows it, count less than those, over, of a param()
// modifier of url(), more. It returns i when they change nothing.
func (i *Image) Linked(under, over map[string]string) *Image {
	if len(under) == 0 && len(over) == 0 || i.RGBA == nil || i.W <= 0 || i.Src == "" {
		return i
	}
	raw := i.raw()
	merged := map[string]string{}
	for _, m := range []map[string]string{under, i.Params, over} {
		for k, v := range m {
			merged[k] = v
		}
	}
	if WithParams(raw, merged) == i.Src {
		return i
	}
	m, err := decodeWith(raw, float64(i.RGBA.Rect.Dx())/i.W, merged)
	if err != nil {
		return i
	}
	m.Params = i.Params
	return m
}

// LinkedSrc returns the markup of the image with the linked parameters
// under, which those of the fragment of its URL override.
func (i *Image) LinkedSrc(under map[string]string) string {
	if len(under) == 0 {
		return i.Src
	}
	merged := map[string]string{}
	for _, m := range []map[string]string{under, i.Params} {
		for k, v := range m {
			merged[k] = v
		}
	}
	return WithParams(i.raw(), merged)
}

// raw returns the markup with its env() references.
func (i *Image) raw() string {
	if i.Raw != "" {
		return i.Raw
	}
	return i.Src
}
