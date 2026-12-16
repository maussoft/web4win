package css

import (
	"math"
	"strings"
)

// MediaEnv describes the screen that media queries are evaluated against.
type MediaEnv struct {
	Width, Height float64 // the viewport in CSS pixels
	Dark          bool    // prefers-color-scheme: dark
	Print         bool    // the print media type instead of screen
	// Custom are the @custom-media rules by lower case name: a media
	// query list, or "true" or "false".
	Custom map[string]string
	depth  int // of custom media in custom media, against cycles
}

// mediaAnd separates the media query lists of nested @media rules and
// sheets in one media string: all of them must match. A semicolon cannot
// be part of a media query list.
const mediaAnd = ";"

// JoinMedia returns the media of a rule with media query list inner that
// is in a rule or sheet with media outer.
func JoinMedia(outer, inner string) string {
	switch {
	case strings.TrimSpace(outer) == "":
		return inner
	case strings.TrimSpace(inner) == "":
		return outer
	}
	return outer + mediaAnd + inner
}

// MatchMedia evaluates a media query list such as
// "screen and (max-width: 600px), print", or lists joined by JoinMedia.
// It follows Media Queries 4: unknown features and other text in
// parentheses are unknown, which a query as a whole takes as false, and
// a query that does not follow the grammar is "not all".
func MatchMedia(q string, env MediaEnv) bool {
	for _, l := range strings.Split(q, mediaAnd) {
		if !matchList(l, env) {
			return false
		}
	}
	return true
}

func matchList(q string, env MediaEnv) bool {
	q = strings.TrimSpace(asciiLower(q))
	if q == "" {
		return true
	}
	for _, one := range SplitTop(q, ',') {
		if matchQuery(strings.TrimSpace(one), env) {
			return true
		}
	}
	return false
}

// tri is a value of the three-valued logic of media queries.
type tri int8

const (
	triFalse tri = iota
	triUnknown
	triTrue
)

func triOf(b bool) tri {
	if b {
		return triTrue
	}
	return triFalse
}

func (a tri) not() tri { return 2 - a }

// mqTokens splits a media query into words and parenthesized groups,
// with a function and its arguments as one token. It reports false when
// the parentheses do not match.
func mqTokens(q string) ([]string, bool) {
	var toks []string
	for i := 0; i < len(q); {
		c := q[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
			i++
			continue
		case c == ')':
			return nil, false
		}
		j := i
		for j < len(q) && !strings.ContainsRune(" \t\n\r\f()", rune(q[j])) {
			j++
		}
		if j < len(q) && q[j] == '(' {
			depth := 0
			for ; j < len(q); j++ {
				if q[j] == '(' {
					depth++
				} else if q[j] == ')' {
					depth--
					if depth == 0 {
						j++
						break
					}
				}
			}
			if depth != 0 {
				return nil, false
			}
		}
		toks = append(toks, q[i:j])
		i = j
	}
	return toks, true
}

func isParens(t string) bool {
	return len(t) >= 2 && t[0] == '(' && t[len(t)-1] == ')'
}

// matchQuery evaluates one media query.
func matchQuery(q string, env MediaEnv) bool {
	toks, ok := mqTokens(q)
	if !ok || len(toks) == 0 {
		return false
	}
	if isParens(toks[0]) || toks[0] == "not" && len(toks) > 1 && isParens(toks[1]) {
		v, ok := mqCondition(toks, true, env)
		return ok && v == triTrue
	}
	not := false
	switch toks[0] {
	case "not":
		not = true
		toks = toks[1:]
	case "only":
		toks = toks[1:]
	}
	if len(toks) == 0 || !isMediaType(toks[0]) {
		return false
	}
	var v tri
	switch toks[0] {
	case "all":
		v = triTrue
	case "screen":
		v = triOf(!env.Print)
	case "print":
		v = triOf(env.Print)
	default:
		v = triFalse
	}
	if len(toks) > 1 {
		if toks[1] != "and" || len(toks) == 2 {
			return false
		}
		c, ok := mqCondition(toks[2:], false, env)
		if !ok {
			return false
		}
		v = min(v, c)
	}
	if not {
		v = v.not()
	}
	return v == triTrue
}

// isMediaType tells whether t can be a media type: an identifier other
// than the keywords of the grammar.
func isMediaType(t string) bool {
	switch t {
	case "only", "not", "and", "or", "layer":
		return false
	}
	return isIdentText(t)
}

func isIdentText(t string) bool {
	if t == "" || t == "-" || t[0] >= '0' && t[0] <= '9' || len(t) > 1 && t[0] == '-' && t[1] >= '0' && t[1] <= '9' {
		return false
	}
	for i := 0; i < len(t); i++ {
		c := t[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c >= 0x80 || c == '\\') {
			return false
		}
	}
	return true
}

// mqCondition evaluates a <media-condition>, or with or false a
// <media-condition-without-or>. ok is false when toks are not one.
func mqCondition(toks []string, or bool, env MediaEnv) (tri, bool) {
	if len(toks) == 0 {
		return triFalse, false
	}
	if toks[0] == "not" {
		if len(toks) != 2 {
			return triFalse, false
		}
		v, ok := mqInParens(toks[1], env)
		return v.not(), ok
	}
	v, ok := mqInParens(toks[0], env)
	if !ok {
		return triFalse, false
	}
	op := ""
	for i := 1; i < len(toks); i += 2 {
		kw := toks[i]
		if kw != "and" && (kw != "or" || !or) || op != "" && kw != op || i+1 == len(toks) {
			return triFalse, false
		}
		op = kw
		w, ok := mqInParens(toks[i+1], env)
		if !ok {
			return triFalse, false
		}
		if op == "and" {
			v = min(v, w)
		} else {
			v = max(v, w)
		}
	}
	return v, true
}

// mqInParens evaluates a <media-in-parens>: a condition or a feature in
// parentheses, or anything else in parentheses or a function, which is
// unknown.
func mqInParens(t string, env MediaEnv) (tri, bool) {
	if !isParens(t) {
		if i := strings.IndexByte(t, '('); i > 0 && t[len(t)-1] == ')' {
			return triUnknown, true // a function: general-enclosed
		}
		return triFalse, false
	}
	inner := strings.TrimSpace(t[1 : len(t)-1])
	if strings.HasPrefix(inner, "--") && isIdentText(inner) {
		return mqCustom(inner, env), true
	}
	if toks, ok := mqTokens(inner); ok && len(toks) > 0 && (isParens(toks[0]) || toks[0] == "not") {
		if v, ok := mqCondition(toks, true, env); ok {
			return v, true
		}
	}
	return mqFeature(inner, env), true
}

// mqCustom evaluates the custom media query name, which is false when it
// is not defined or is defined in terms of itself.
func mqCustom(name string, env MediaEnv) tri {
	q, ok := env.Custom[name]
	if !ok || env.depth > 32 {
		return triFalse
	}
	switch asciiLower(strings.TrimSpace(q)) {
	case "true":
		return triTrue
	case "false":
		return triFalse
	}
	env.depth++
	return triOf(matchList(q, env))
}

// mqFeature evaluates the media feature in the parentheses of inner:
// unknown when it is not one this engine knows or its value is invalid.
func mqFeature(inner string, env MediaEnv) tri {
	if strings.ContainsAny(inner, "<>=") {
		return matchRange(inner, env)
	}
	name, val, hasVal := strings.Cut(inner, ":")
	name, val = strings.TrimSpace(name), strings.TrimSpace(val)
	if !isIdentText(name) || hasVal && val == "" {
		return triUnknown
	}
	length := func(cmp func(float64) bool) tri {
		if !hasVal {
			return triUnknown
		}
		l, ok := mqLength(val, env)
		if !ok {
			return triUnknown
		}
		return triOf(cmp(l))
	}
	keyword := func(want string, values ...string) tri {
		if !hasVal {
			return triOf(want != "none" && want != "no-preference")
		}
		for _, v := range values {
			if v == val {
				return triOf(v == want)
			}
		}
		return triUnknown
	}
	integer := func(have int) tri {
		if !hasVal {
			return triOf(have != 0)
		}
		n, ok := mqNumber(val)
		if !ok || n != math.Trunc(n) {
			return triUnknown
		}
		return triOf(n == float64(have))
	}
	// A negative value is valid, and compares as any other.
	minInt := func(have int, max bool) tri {
		if !hasVal {
			return triUnknown
		}
		n, ok := mqNumber(val)
		if !ok || n != math.Trunc(n) {
			return triUnknown
		}
		if max {
			return triOf(float64(have) <= n)
		}
		return triOf(float64(have) >= n)
	}
	switch name {
	case "width", "device-width":
		if !hasVal {
			return triOf(env.Width != 0)
		}
		return length(func(l float64) bool { return env.Width == l })
	case "min-width", "min-device-width":
		return length(func(l float64) bool { return env.Width >= l })
	case "max-width", "max-device-width":
		return length(func(l float64) bool { return env.Width <= l })
	case "height", "device-height":
		if !hasVal {
			return triOf(env.Height != 0)
		}
		return length(func(l float64) bool { return env.Height == l })
	case "min-height", "min-device-height":
		return length(func(l float64) bool { return env.Height >= l })
	case "max-height", "max-device-height":
		return length(func(l float64) bool { return env.Height <= l })
	case "aspect-ratio", "min-aspect-ratio", "max-aspect-ratio",
		"device-aspect-ratio", "min-device-aspect-ratio", "max-device-aspect-ratio":
		if !hasVal {
			return triOf(env.Width != 0 && env.Height != 0)
		}
		r, ok := mqRatio(val)
		if !ok || env.Height == 0 {
			return triUnknown
		}
		have := env.Width / env.Height
		switch {
		case strings.HasPrefix(name, "min-"):
			return triOf(have >= r)
		case strings.HasPrefix(name, "max-"):
			return triOf(have <= r)
		}
		return triOf(have == r)
	case "orientation":
		land := env.Width > env.Height
		if !hasVal {
			return triTrue
		}
		switch val {
		case "portrait":
			return triOf(!land)
		case "landscape":
			return triOf(land)
		}
		return triUnknown
	case "prefers-color-scheme":
		switch val {
		case "dark":
			return triOf(env.Dark)
		case "light":
			return triOf(!env.Dark)
		}
		return triUnknown
	case "prefers-reduced-motion":
		// The engine does not animate.
		return keyword("reduce", "reduce", "no-preference")
	case "prefers-reduced-transparency", "prefers-reduced-data":
		return keyword("no-preference", "reduce", "no-preference")
	case "hover", "any-hover":
		return keyword("hover", "none", "hover")
	case "pointer", "any-pointer":
		return keyword("fine", "none", "coarse", "fine")
	case "color":
		if !hasVal {
			return triTrue
		}
		return integer(8)
	case "min-color":
		return minInt(8, false)
	case "max-color":
		return minInt(8, true)
	case "monochrome", "color-index", "grid":
		return integer(0)
	case "min-monochrome", "min-color-index":
		return minInt(0, false)
	case "max-monochrome", "max-color-index":
		return minInt(0, true)
	case "resolution", "min-resolution", "max-resolution",
		"-webkit-device-pixel-ratio", "-webkit-min-device-pixel-ratio", "-webkit-max-device-pixel-ratio",
		"min--moz-device-pixel-ratio", "max--moz-device-pixel-ratio":
		if !hasVal {
			return triOf(name == "resolution")
		}
		pixelRatio := strings.Contains(name, "pixel-ratio")
		var n float64
		var ok bool
		if pixelRatio {
			n, ok = mqNumber(val)
		} else {
			n, ok = mqResolution(val)
		}
		if !ok {
			return triUnknown
		}
		switch {
		case strings.Contains(name, "min-"):
			return triOf(n <= 1)
		case strings.Contains(name, "max-"):
			return triOf(n >= 1)
		}
		return triOf(n == 1)
	case "scan":
		return keyword("progressive", "interlace", "progressive")
	case "update":
		return keyword("fast", "none", "slow", "fast")
	case "overflow-block":
		return keyword("scroll", "none", "scroll", "paged")
	case "overflow-inline":
		return keyword("scroll", "none", "scroll")
	case "color-gamut":
		return keyword("srgb", "srgb", "p3", "rec2020")
	case "dynamic-range", "video-dynamic-range":
		return keyword("standard", "standard", "high")
	case "display-mode":
		return keyword("browser", "fullscreen", "standalone", "minimal-ui", "browser", "picture-in-picture")
	case "scripting":
		return keyword("none", "none", "initial-only", "enabled")
	case "forced-colors":
		return keyword("none", "none", "active")
	case "inverted-colors":
		return keyword("none", "none", "inverted")
	case "prefers-contrast":
		return keyword("no-preference", "no-preference", "less", "more", "custom")
	}
	return triUnknown
}

// mqLength parses the length of a media feature: a dimension, 0, or a
// math function, but no percentage.
func mqLength(s string, env MediaEnv) (float64, bool) {
	if strings.Contains(s, "%") {
		return 0, false
	}
	u := Units{Em: 16, Rem: 16, Ex: 8, VW: env.Width, VH: env.Height}
	l, ok := ParseLength(s, u)
	if !ok || l.Auto || l.Kw != 0 {
		return 0, false
	}
	return l.Px, true
}

// mqRatio parses a <ratio>: a number, or two numbers with a slash, each
// of which can be a math function. A ratio over 0, 0/0 too, is infinite.
func mqRatio(s string) (float64, bool) {
	a, b, slash := cutTop(s, '/')
	n, ok := mqNumber(a)
	if !ok || n < 0 {
		return 0, false
	}
	d := 1.0
	if slash {
		d, ok = mqNumber(b)
		if !ok || d < 0 {
			return 0, false
		}
	}
	if d == 0 {
		return math.Inf(1), true
	}
	return n / d, true
}

// cutTop cuts s around the first sep outside parentheses.
func cutTop(s string, sep byte) (before, after string, found bool) {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		case sep:
			if depth == 0 {
				return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:]), true
			}
		}
	}
	return strings.TrimSpace(s), "", false
}

// mqNumber parses a number, or a math function that gives one; the
// font-relative units in it are those of the initial font.
func mqNumber(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if n, unit, ok := splitNumber(s); ok && unit == "" && len(s) > 0 {
		return n, true
	}
	// A percentage has nothing to resolve against.
	if name, _, ok := Func(s); ok && IsMathFunc(name) && !strings.Contains(s, "%") {
		if d, ok := EvalMath(s, initialFontUnits); ok && d.Unit == "" && !math.IsNaN(d.V) {
			return d.V, true
		}
	}
	return 0, false
}

// mqResolution parses a <resolution> in dppx.
func mqResolution(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	n, unit, ok := splitNumber(s)
	if !ok {
		if name, _, isFunc := Func(s); isFunc && IsMathFunc(name) && !strings.Contains(s, "%") {
			var d Dim
			if d, ok = EvalMath(s, initialFontUnits); ok {
				n, unit = d.V, d.Unit
			}
		}
	}
	if !ok {
		return 0, false
	}
	switch unit {
	case "dppx", "x":
		return n, true
	case "dpi":
		return n / 96, true
	case "dpcm":
		return n * 2.54 / 96, true
	}
	return 0, false
}

// matchRange evaluates the range form of a feature, such as
// (width >= 600px) or (400px <= width <= 700px).
func matchRange(s string, env MediaEnv) tri {
	var toks []string
	for i := 0; i < len(s); {
		switch {
		case s[i] == ' ' || s[i] == '\t' || s[i] == '\n':
			i++
		case strings.HasPrefix(s[i:], ">=") || strings.HasPrefix(s[i:], "<="):
			toks = append(toks, s[i:i+2])
			i += 2
		case s[i] == '<' || s[i] == '>' || s[i] == '=':
			toks = append(toks, s[i:i+1])
			i++
		default:
			j := i
			depth := 0
			for j < len(s) && (depth > 0 || !strings.ContainsRune(" \t\n<>=", rune(s[j]))) {
				switch s[j] {
				case '(':
					depth++
				case ')':
					depth--
				}
				j++
			}
			toks = append(toks, s[i:j])
			i = j
		}
	}
	// A ratio with spaces around its slash is one value.
	for i := 1; i+1 < len(toks); i++ {
		if toks[i] == "/" {
			toks = append(append(toks[:i-1:i-1], toks[i-1]+"/"+toks[i+1]), toks[i+2:]...)
			i--
		}
	}
	if len(toks) != 3 && len(toks) != 5 {
		return triUnknown
	}
	// The feature is the middle of five, or one side of three.
	feat := 0
	switch {
	case len(toks) == 5:
		feat = 2
	case isIdentText(toks[0]):
		feat = 0
	default:
		feat = 2
	}
	var have float64
	parse := func(s string) (float64, bool) { return mqLength(s, env) }
	switch toks[feat] {
	case "width", "device-width":
		have = env.Width
	case "height", "device-height":
		have = env.Height
	case "aspect-ratio", "device-aspect-ratio":
		if env.Height == 0 {
			return triUnknown
		}
		have, parse = env.Width/env.Height, mqRatio
	case "resolution":
		have, parse = 1, mqResolution
	default:
		return triUnknown
	}
	val := func(k int) (float64, bool) {
		if k == feat {
			return have, true
		}
		return parse(toks[k])
	}
	if len(toks) == 5 {
		// Both operators point the same way.
		lt := func(o string) bool { return o == "<" || o == "<=" }
		gt := func(o string) bool { return o == ">" || o == ">=" }
		if !(lt(toks[1]) && lt(toks[3]) || gt(toks[1]) && gt(toks[3])) {
			return triUnknown
		}
	}
	result := triTrue
	for k := 0; k+2 < len(toks); k += 2 {
		a, ok1 := val(k)
		b, ok2 := val(k + 2)
		if !ok1 || !ok2 {
			return triUnknown
		}
		var r bool
		switch toks[k+1] {
		case "<":
			r = a < b
		case "<=":
			r = a <= b
		case ">":
			r = a > b
		case ">=":
			r = a >= b
		case "=":
			r = a == b
		default:
			return triUnknown
		}
		if !r {
			result = triFalse
		}
	}
	return result
}

// asciiLower lowers the case of the ASCII letters of s only, as CSS
// matches keywords: İ does not become i.
func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}
