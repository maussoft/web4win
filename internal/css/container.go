package css

import (
	"strings"
)

// ContainerCond is one condition of the prelude of a @container rule: a
// container name, a query, or both.
type ContainerCond struct {
	Name  string   // the container name, "" for the nearest container
	query []string // the tokens of the query, as mqTokens splits them; nil for none
	// Axes tells the sizes the query needs the container to have: 1 for
	// the width, 2 for the height, 4 for the inline size and 8 for the
	// block size; 0 for none.
	Axes uint8
}

// ContainerEnv is the query container a condition is evaluated against.
type ContainerEnv struct {
	Width, Height float64 // the size of its content box in CSS pixels
	Vertical      bool    // its writing mode is vertical: its inline size is the height
	// Var returns the computed value of a custom property of the
	// container, false when it has none.
	Var func(name string) (string, bool)
	// Syntax returns the syntax that @property registers a custom
	// property with, "" for none.
	Syntax func(name string) string
	// Initial returns the initial value that it gives it.
	Initial func(name string) string
}

// ParseContainer parses the prelude of a @container rule, a list of
// conditions of which one must match. It reports false for a prelude
// that does not follow the grammar, which makes the rule invalid.
func ParseContainer(prelude string) ([]ContainerCond, bool) {
	var conds []ContainerCond
	for _, one := range SplitTop(prelude, ',') {
		toks, ok := mqTokens(one)
		if !ok || len(toks) == 0 {
			return nil, false
		}
		var c ContainerCond
		if t := toks[0]; !isParens(t) && !strings.Contains(t, "(") {
			switch strings.ToLower(t) {
			case "not":
			case "none", "and", "or", "initial", "inherit", "unset", "default", "revert", "revert-layer":
				return nil, false
			default:
				if !isIdentText(strings.ToLower(t)) {
					return nil, false
				}
				c.Name = Unescape(t)
				toks = toks[1:]
			}
		}
		if len(toks) > 0 {
			axes, ok := cqValid(toks)
			if !ok {
				return nil, false
			}
			c.query, c.Axes = toks, axes
		}
		conds = append(conds, c)
	}
	return conds, len(conds) > 0
}

// cqValid checks that toks are a <container-query> and returns the axes
// of the size features in it.
func cqValid(toks []string) (uint8, bool) {
	if strings.EqualFold(toks[0], "not") {
		if len(toks) != 2 {
			return 0, false
		}
		return cqInParensValid(toks[1])
	}
	axes, ok := cqInParensValid(toks[0])
	if !ok {
		return 0, false
	}
	op := ""
	for i := 1; i < len(toks); i += 2 {
		kw := strings.ToLower(toks[i])
		if kw != "and" && kw != "or" || op != "" && kw != op || i+1 == len(toks) {
			return 0, false
		}
		op = kw
		a, ok := cqInParensValid(toks[i+1])
		if !ok {
			return 0, false
		}
		axes |= a
	}
	return axes, true
}

// cqInParensValid checks a <query-in-parens>: a query or a size feature
// in parentheses, or a function, which style() and the unknown ones are.
func cqInParensValid(t string) (uint8, bool) {
	if !isParens(t) {
		if i := strings.IndexByte(t, '('); i > 0 && t[len(t)-1] == ')' {
			return 0, true
		}
		return 0, false
	}
	inner := strings.TrimSpace(t[1 : len(t)-1])
	if toks, ok := mqTokens(inner); ok && len(toks) > 0 && (isParens(toks[0]) || strings.EqualFold(toks[0], "not")) {
		if a, ok := cqValid(toks); ok {
			return a, true
		}
	}
	return cqFeatureAxes(strings.ToLower(inner)), true
}

// cqFeatureAxes returns the axes of the size feature in inner, 0 for a
// feature that is not one.
func cqFeatureAxes(inner string) uint8 {
	name := cqFeatureName(inner)
	name = strings.TrimPrefix(strings.TrimPrefix(name, "min-"), "max-")
	switch name {
	case "width":
		return 1
	case "height":
		return 2
	case "inline-size":
		return 4
	case "block-size":
		return 8
	case "aspect-ratio", "orientation":
		return 3
	}
	return 0
}

// cqFeatureName returns the name of the feature in inner, in the plain or
// the range form.
func cqFeatureName(inner string) string {
	if strings.ContainsAny(inner, "<>=") {
		for _, f := range strings.FieldsFunc(inner, func(r rune) bool { return strings.ContainsRune(" \t\n<>=", r) }) {
			if isIdentText(f) {
				return f
			}
		}
		return ""
	}
	name, _, _ := strings.Cut(inner, ":")
	return strings.TrimSpace(name)
}

// Match evaluates the query of the condition against a container. A
// condition without a query matches.
func (c ContainerCond) Match(env ContainerEnv) bool {
	if c.query == nil {
		return true
	}
	return cqCondition(c.query, env) == triTrue
}

func cqCondition(toks []string, env ContainerEnv) tri {
	if strings.EqualFold(toks[0], "not") {
		return cqInParens(toks[1], env).not()
	}
	v := cqInParens(toks[0], env)
	for i := 1; i+1 < len(toks); i += 2 {
		w := cqInParens(toks[i+1], env)
		if strings.EqualFold(toks[i], "and") {
			v = min(v, w)
		} else {
			v = max(v, w)
		}
	}
	return v
}

func cqInParens(t string, env ContainerEnv) tri {
	if !isParens(t) {
		i := strings.IndexByte(t, '(')
		if strings.EqualFold(t[:i], "style") {
			return styleQuery(strings.TrimSpace(t[i+1:len(t)-1]), env)
		}
		return triUnknown
	}
	inner := strings.TrimSpace(t[1 : len(t)-1])
	if toks, ok := mqTokens(inner); ok && len(toks) > 0 && (isParens(toks[0]) || strings.EqualFold(toks[0], "not")) {
		if _, ok := cqValid(toks); ok {
			return cqCondition(toks, env)
		}
	}
	return cqFeature(strings.ToLower(inner), env)
}

// cqFeature evaluates a size feature.
func cqFeature(inner string, env ContainerEnv) tri {
	if cqFeatureAxes(inner) == 0 {
		return triUnknown
	}
	name := cqFeatureName(inner)
	if strings.Contains(strings.TrimPrefix(strings.TrimPrefix(name, "min-"), "max-"), "-device-") {
		return triUnknown
	}
	inline, block := "width", "height"
	if env.Vertical {
		inline, block = block, inline
	}
	inner = strings.NewReplacer("inline-size", inline, "block-size", block).Replace(inner)
	m := MediaEnv{Width: env.Width, Height: env.Height}
	if strings.ContainsAny(inner, "<>=") && strings.Contains(inner, "aspect-ratio") {
		return cqRatioRange(inner, m)
	}
	return mqFeature(inner, m)
}

// cqRatioRange evaluates aspect-ratio in the range form.
func cqRatioRange(s string, env MediaEnv) tri {
	if env.Height == 0 {
		return triUnknown
	}
	have := env.Width / env.Height
	// A ratio can have spaces around its slash.
	for strings.Contains(s, " /") || strings.Contains(s, "/ ") {
		s = strings.ReplaceAll(strings.ReplaceAll(s, " /", "/"), "/ ", "/")
	}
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
			for j < len(s) && !strings.ContainsRune(" \t\n<>=", rune(s[j])) {
				j++
			}
			toks = append(toks, s[i:j])
			i = j
		}
	}
	if len(toks) != 3 && len(toks) != 5 {
		return triUnknown
	}
	result := triTrue
	for k := 0; k+2 < len(toks); k += 2 {
		val := func(t string) (float64, bool) {
			if t == "aspect-ratio" {
				return have, true
			}
			return mqRatio(t)
		}
		a, ok1 := val(toks[k])
		b, ok2 := val(toks[k+2])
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

// styleQuery evaluates the <style-query> in style(): a declaration of a
// custom property, or a condition of them in parentheses.
func styleQuery(s string, env ContainerEnv) tri {
	toks, ok := mqTokens(s)
	if ok && len(toks) > 0 && (isParens(toks[0]) || strings.EqualFold(toks[0], "not")) {
		if strings.EqualFold(toks[0], "not") {
			if len(toks) != 2 || !isParens(toks[1]) {
				return triUnknown
			}
			return styleQuery(strings.TrimSpace(toks[1][1:len(toks[1])-1]), env).not()
		}
		if !isParens(toks[0]) {
			return triUnknown
		}
		v := styleQuery(strings.TrimSpace(toks[0][1:len(toks[0])-1]), env)
		op := ""
		for i := 1; i < len(toks); i += 2 {
			kw := strings.ToLower(toks[i])
			if kw != "and" && kw != "or" || op != "" && kw != op || i+1 == len(toks) || !isParens(toks[i+1]) {
				return triUnknown
			}
			op = kw
			w := styleQuery(strings.TrimSpace(toks[i+1][1:len(toks[i+1])-1]), env)
			if op == "and" {
				v = min(v, w)
			} else {
				v = max(v, w)
			}
		}
		return v
	}
	name, val, hasVal := strings.Cut(s, ":")
	name = strings.TrimSpace(name)
	if !strings.HasPrefix(name, "--") || env.Var == nil {
		return triUnknown
	}
	name = Unescape(name)
	have, set := env.Var(name)
	have = normalizeSpace(have)
	if !hasVal {
		if env.Initial != nil && have != "" && have == normalizeSpace(env.Initial(name)) {
			return triFalse
		}
		return triOf(set && have != "" && !strings.EqualFold(have, "initial"))
	}
	val = normalizeSpace(strings.TrimSuffix(strings.TrimSpace(val), "!important"))
	if set && env.Syntax != nil && env.Syntax(name) == "<color>" {
		// Registered as a color: the computed colors compare.
		a, curA, okA := ParseColor(have)
		b, curB, okB := ParseColor(val)
		if okA && okB && !curA && !curB {
			// A missing channel is not a zero one: a colour with one
			// equals only one with the same missing in the same space.
			va, _ := ParseColorValue(have, Color{})
			vb, _ := ParseColorValue(val, Color{})
			if va.HasMissing() || vb.HasMissing() {
				return triOf(va.v.space == vb.v.space && va.v.none == vb.v.none && a == b)
			}
			return triOf(a == b)
		}
	}
	return triOf(set && have == val)
}

// normalizeSpace makes each run of white space one space and trims it.
func normalizeSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
