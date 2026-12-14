package engine

import (
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
)

// elemCtx is the element whose style is computed, for the functions
// that depend on it: attr(), sibling-index() and sibling-count().
type elemCtx struct {
	n   *html.Node
	xml bool
	// used tells that a value took an attribute or the place of the
	// element among its siblings.
	used bool
}

// setUsed sets used; e may be nil.
func (e *elemCtx) setUsed() {
	if e != nil {
		e.used = true
	}
}

// attr finds an attribute in the namespace ns ("" for none) by a name
// that is ASCII case-insensitive for HTML attributes in HTML and exact
// otherwise.
func (e *elemCtx) attr(ns, name string) (string, bool) {
	if e == nil {
		return "", false
	}
	if !e.xml && e.n.Namespace == "" && ns == "" {
		name = asciiLower(name)
	}
	for _, a := range e.n.Attr {
		if a.Key == name && attrNamespace(a) == ns {
			return a.Val, true
		}
	}
	return "", false
}

// siblings returns the index of the element among its sibling elements,
// from 1, and their number.
func (e *elemCtx) siblings() (int, int) {
	if e == nil || e.n.Parent == nil {
		return 1, 1
	}
	idx, n := 1, 0
	for c := e.n.Parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		n++
		if c == e.n {
			idx = n
		}
	}
	return idx, n
}

// resolveTree substitutes sibling-index() and sibling-count().
func resolveTree(v string, e *elemCtx) string {
	lv := asciiLower(v)
	if !strings.Contains(lv, "sibling-") {
		return v
	}
	idx, n := e.siblings()
	for _, f := range []struct {
		name string
		val  int
	}{{"sibling-index()", idx}, {"sibling-count()", n}} {
		for {
			i := strings.Index(asciiLower(v), f.name)
			if i < 0 {
				break
			}
			v = v[:i] + strconv.Itoa(f.val) + v[i+len(f.name):]
		}
	}
	return v
}

// resolveAttrs substitutes the attr() functions in a value (CSS Values 5):
// attr(name type(<color>), fallback). ok is false when the value is
// invalid at computed-value time: an attribute that is missing or does not
// parse as its type, without a fallback.
func resolveAttrs(v string, e *elemCtx) (string, bool) {
	for depth := 0; depth < 32; depth++ {
		i := indexFold(v, "attr(")
		if i < 0 {
			return v, true
		}
		if i > 0 && (isNameByte(v[i-1])) {
			// Part of a longer name: leave it.
			j := strings.IndexByte(v[i:], '(')
			rest, ok := resolveAttrs(v[i+j+1:], e)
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
		r, ok := attrValue(v[i+5:j], e)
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
func attrValue(args string, e *elemCtx) (string, bool) {
	spec, fallback, hasFallback := strings.Cut(args, ",")
	f := css.Fields(strings.TrimSpace(spec))
	if len(f) == 0 || len(f) > 2 {
		return "", false
	}
	// The name may have a namespace: the parser put the URI of its
	// prefix there as a string, "uri"|name. "|name" is in no namespace,
	// and a prefix the sheet did not declare matches nothing.
	name, ns, known := f[0], "", true
	if i := strings.LastIndexByte(name, '|'); i >= 0 {
		prefix := name[:i]
		name = name[i+1:]
		if prefix != "" {
			ns, known = css.Unquote(prefix), prefix[0] == '"' || prefix[0] == '\''
		}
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
	val, found := e.attr(ns, name)
	if !found || !known {
		return fail()
	}
	switch lt := strings.ToLower(typ); {
	case lt == "" || lt == "raw-string":
		// The attribute as a string, as it is.
		return strconv.Quote(val), true
	case strings.HasPrefix(lt, "type("):
		val = strings.TrimSpace(val)
		_, syntax, _ := css.Func(lt)
		if !attrMatches(strings.TrimSpace(syntax), val) {
			return fail()
		}
		return val, true
	default:
		// A unit: the attribute is a number in it.
		val = strings.TrimSpace(val)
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
