package css

import "strings"

// MediaEnv describes the screen that media queries are evaluated against.
type MediaEnv struct {
	Width, Height float64 // the viewport in CSS pixels
	Dark          bool    // prefers-color-scheme: dark
}

// MatchMedia evaluates a media query list such as
// "screen and (max-width: 600px), print". Unknown features are false.
func MatchMedia(q string, env MediaEnv) bool {
	q = strings.TrimSpace(strings.ToLower(q))
	if q == "" || q == "all" {
		return true
	}
	for _, one := range SplitTop(q, ',') {
		if matchOne(strings.TrimSpace(one), env) {
			return true
		}
	}
	return false
}

func matchOne(q string, env MediaEnv) bool {
	not := false
	if strings.HasPrefix(q, "not ") {
		not, q = true, strings.TrimSpace(q[4:])
	}
	q = strings.TrimPrefix(q, "only ")
	ok := true
	for _, part := range splitAnd(q) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !matchPart(part, env) {
			ok = false
			break
		}
	}
	return ok != not
}

// splitAnd splits at " and " outside parentheses.
func splitAnd(q string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(q); i++ {
		switch q[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ' ':
			if depth == 0 && strings.HasPrefix(q[i:], " and ") {
				parts = append(parts, q[start:i])
				start = i + 5
				i += 4
			}
		}
	}
	return append(parts, q[start:])
}

func matchPart(p string, env MediaEnv) bool {
	switch p {
	case "screen", "all":
		return true
	case "print", "speech", "tv", "projection", "handheld", "aural", "braille", "embossed", "tty":
		return false
	}
	if !strings.HasPrefix(p, "(") || !strings.HasSuffix(p, ")") {
		return false
	}
	inner := strings.TrimSpace(p[1 : len(p)-1])
	if strings.HasPrefix(inner, "not ") {
		return !matchPart("("+strings.TrimSpace(inner[4:])+")", env)
	}
	if strings.Contains(inner, " or ") {
		for _, o := range strings.Split(inner, " or ") {
			o = strings.TrimSpace(o)
			if !strings.HasPrefix(o, "(") {
				o = "(" + o + ")"
			}
			if matchPart(o, env) {
				return true
			}
		}
		return false
	}
	if strings.HasPrefix(inner, "(") { // ((a) and (b))
		for _, a := range splitAnd(inner) {
			if !matchPart(strings.TrimSpace(a), env) {
				return false
			}
		}
		return true
	}
	// Range syntax: (width >= 600px), (400px <= width <= 700px).
	for _, op := range []string{">=", "<=", ">", "<"} {
		if strings.Contains(inner, op) {
			return matchRange(inner, env)
		}
	}
	name, val, hasVal := strings.Cut(inner, ":")
	name, val = strings.TrimSpace(name), strings.TrimSpace(val)
	u := Units{Em: 16, Rem: 16, Ex: 8, VW: env.Width, VH: env.Height}
	px := func() float64 {
		l, _ := ParseLength(val, u)
		return l.Px
	}
	switch name {
	case "min-width":
		return env.Width >= px()
	case "max-width":
		return env.Width <= px()
	case "width":
		return !hasVal || env.Width == px()
	case "min-height":
		return env.Height >= px()
	case "max-height":
		return env.Height <= px()
	case "height":
		return !hasVal || env.Height == px()
	case "min-device-width":
		return env.Width >= px()
	case "max-device-width":
		return env.Width <= px()
	case "orientation":
		if val == "portrait" {
			return env.Height >= env.Width
		}
		return env.Width > env.Height
	case "prefers-color-scheme":
		return (val == "dark") == env.Dark
	case "prefers-reduced-motion":
		return val == "reduce"
	case "hover", "any-hover":
		return !hasVal || val == "hover"
	case "pointer", "any-pointer":
		return !hasVal || val == "fine"
	case "color":
		return true
	case "min-resolution", "-webkit-min-device-pixel-ratio", "min--moz-device-pixel-ratio":
		n, unit, _ := splitNumber(val)
		switch unit {
		case "dppx", "x", "":
			return n <= 1
		case "dpi":
			return n <= 96
		}
		return false
	case "max-resolution", "-webkit-max-device-pixel-ratio":
		return true
	case "scripting":
		return val == "none"
	case "forced-colors", "inverted-colors", "prefers-contrast":
		return val == "none" || val == "no-preference"
	}
	return false
}

func matchRange(s string, env MediaEnv) bool {
	u := Units{Em: 16, Rem: 16, Ex: 8, VW: env.Width, VH: env.Height}
	// Tokenize into operands and operators.
	var toks []string
	i := 0
	for i < len(s) {
		switch {
		case s[i] == ' ':
			i++
		case strings.HasPrefix(s[i:], ">=") || strings.HasPrefix(s[i:], "<="):
			toks = append(toks, s[i:i+2])
			i += 2
		case s[i] == '<' || s[i] == '>' || s[i] == '=':
			toks = append(toks, s[i:i+1])
			i++
		default:
			j := i
			for j < len(s) && !strings.ContainsRune(" <>=", rune(s[j])) {
				j++
			}
			toks = append(toks, s[i:j])
			i = j
		}
	}
	val := func(t string) (float64, bool) {
		switch t {
		case "width":
			return env.Width, true
		case "height":
			return env.Height, true
		}
		l, ok := ParseLength(t, u)
		return l.Px, ok
	}
	for k := 0; k+2 < len(toks); k += 2 {
		a, ok1 := val(toks[k])
		b, ok2 := val(toks[k+2])
		if !ok1 || !ok2 {
			return false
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
		}
		if !r {
			return false
		}
	}
	return len(toks) >= 3
}
