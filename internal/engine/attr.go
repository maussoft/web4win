package engine

import (
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
)

// attrLookup returns how attr() finds the attributes of an element: by
// a name that is ASCII case-insensitive in HTML and exact in XML.
func attrLookup(n *html.Node, xml bool) func(string) (string, bool) {
	if n == nil {
		return nil
	}
	return func(name string) (string, bool) {
		if !xml && n.Namespace == "" {
			name = asciiLower(name)
		}
		for _, a := range n.Attr {
			if a.Key == name && a.Namespace == "" {
				return a.Val, true
			}
		}
		return "", false
	}
}

// resolveAttrs substitutes the attr() functions in a value (CSS Values 5):
// attr(name type(<color>), fallback). ok is false when the value is
// invalid at computed-value time: an attribute that is missing or does not
// parse as its type, without a fallback.
func resolveAttrs(v string, lookup func(string) (string, bool)) (string, bool) {
	for depth := 0; depth < 32; depth++ {
		i := indexFold(v, "attr(")
		if i < 0 {
			return v, true
		}
		if i > 0 && (isNameByte(v[i-1])) {
			// Part of a longer name: leave it.
			j := strings.IndexByte(v[i:], '(')
			rest, ok := resolveAttrs(v[i+j+1:], lookup)
			return v[:i+j+1] + rest, ok
		}
		d, j := 0, i+4
		for ; j < len(v); j++ {
			if v[j] == '(' {
				d++
			} else if v[j] == ')' {
				if d--; d == 0 {
					break
				}
			}
		}
		if j >= len(v) {
			return "", false
		}
		r, ok := attrValue(v[i+5:j], lookup)
		if !ok {
			return "", false
		}
		v = v[:i] + r + v[j+1:]
	}
	return "", false
}

func isNameByte(c byte) bool {
	return c == '-' || c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func indexFold(s, sub string) int {
	return strings.Index(asciiLower(s), sub)
}

// attrValue is the value of attr() with the arguments args.
func attrValue(args string, lookup func(string) (string, bool)) (string, bool) {
	spec, fallback, hasFallback := strings.Cut(args, ",")
	f := css.Fields(strings.TrimSpace(spec))
	if len(f) == 0 || len(f) > 2 || strings.Contains(f[0], "|") {
		return "", false
	}
	typ := ""
	if len(f) == 2 {
		typ = f[1]
	}
	fail := func() (string, bool) {
		if !hasFallback && typ == "" {
			return `""`, true // a string attr() falls back to the empty string
		}
		if !hasFallback {
			return "", false
		}
		return strings.TrimSpace(fallback), true
	}
	if lookup == nil {
		return fail()
	}
	val, found := lookup(f[0])
	if !found {
		return fail()
	}
	val = strings.TrimSpace(val)
	switch lt := strings.ToLower(typ); {
	case lt == "" || lt == "raw-string":
		// The attribute as a string.
		return strconv.Quote(val), true
	case strings.HasPrefix(lt, "type("):
		_, syntax, _ := css.Func(lt)
		if !attrMatches(strings.TrimSpace(syntax), val) {
			return fail()
		}
		return val, true
	default:
		// A unit: the attribute is a number in it.
		if _, ok := css.Number(val); !ok || !validUnit(lt) {
			return fail()
		}
		return val + lt, true
	}
}

func validUnit(u string) bool {
	if u == "%" {
		return true
	}
	if _, ok := css.ParseDim("1" + u); ok {
		return true
	}
	_, ok := css.ParseLength("1"+u, css.Units{Em: 1})
	return ok
}

// attrMatches tells that val is of the type of a type() syntax, which
// may list alternatives with |.
func attrMatches(syntax, val string) bool {
	if syntax == "*" {
		return val != ""
	}
	for _, alt := range strings.Split(syntax, "|") {
		alt = strings.TrimSpace(alt)
		u := css.Units{Em: 1}
		ok := false
		switch alt {
		case "<color>":
			_, _, ok = css.ParseColor(val)
		case "<length>":
			l, k := css.ParseLength(val, u)
			ok = k && !l.Auto && !l.IsPct()
		case "<percentage>":
			ok = strings.HasSuffix(val, "%") && func() bool { _, k := css.Number(strings.TrimSuffix(val, "%")); return k }()
		case "<length-percentage>":
			l, k := css.ParseLength(val, u)
			ok = k && !l.Auto
		case "<number>":
			_, ok = css.Number(val)
		case "<integer>":
			_, ok = css.Integer(val)
		case "<angle>", "<time>", "<resolution>":
			d, k := css.EvalMath(val, nil)
			want := map[string]string{"<angle>": "deg", "<time>": "s", "<resolution>": "dppx"}[alt]
			ok = k && d.Unit == want
		case "<custom-ident>":
			ok = isIdent(val)
		case "<string>":
			ok = len(val) >= 2 && (val[0] == '"' || val[0] == '\'') && val[len(val)-1] == val[0]
		default:
			// A keyword.
			ok = strings.EqualFold(alt, val)
		}
		if ok {
			return true
		}
	}
	return false
}
