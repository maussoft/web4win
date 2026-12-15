package engine

import (
	"maps"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// Custom properties registered with @property: they have an initial value,
// may not inherit, take only values of their syntax, and their lengths are
// computed where they are set.

// registerProperties finds the @property rule that counts for each name:
// the last one in the last cascade layer.
func (ix *ruleIndex) registerProperties() {
	ix.registered = nil
	for _, p := range ix.properties {
		if p.Media != "" && !ix.media[p.Media] {
			continue
		}
		if old, ok := ix.registered[p.Name]; ok && ix.rank(old.Layer) > ix.rank(p.Layer) {
			continue
		}
		if ix.registered == nil {
			ix.registered = map[string]css.Property{}
		}
		ix.registered[p.Name] = p
	}
}

// registered returns the custom properties that the document registers.
func (s *Style) registered() map[string]css.Property {
	if s.fonts == nil || s.fonts.doc == nil || s.fonts.doc.index == nil {
		return nil
	}
	return s.fonts.doc.index.registered
}

// inheritVars returns the custom properties that a child inherits from
// vars: the registered ones that do not inherit start at their initial
// value, as do those not set.
func inheritVars(vars map[string]string, reg map[string]css.Property) map[string]string {
	own := false
	for n, p := range reg {
		v, has := vars[n]
		if p.Inherits && has || has == p.HasInitial && v == p.Initial {
			continue
		}
		if !own {
			m := make(map[string]string, len(vars)+len(reg))
			maps.Copy(m, vars)
			vars, own = m, true
		}
		if p.HasInitial {
			vars[n] = p.Initial
		} else {
			delete(vars, n)
		}
	}
	return vars
}

// setVar sets the custom property n of s, whose Vars are its own, to v.
// parent are the custom properties of the parent.
func (s *Style) setVar(n, v string, parent map[string]string, reg map[string]css.Property) {
	p, isReg := reg[n]
	kw := ""
	if len(v) < 16 {
		kw = strings.ToLower(strings.TrimSpace(v))
	}
	if isReg && kw != "inherit" && kw != "initial" {
		// A value that is not of the syntax is as unset.
		if r, ok := resolveVars(v, s.Vars, 0); ok && !validSyntax(p.Syntax, strings.TrimSpace(r)) {
			kw = "unset"
		}
	}
	from := parent
	switch kw {
	case "inherit":
	case "initial":
		from = nil
	case "unset", "revert", "revert-layer":
		if isReg && !p.Inherits {
			from = nil
		}
	default:
		s.Vars[n] = v
		return
	}
	if pv, ok := from[n]; ok {
		s.Vars[n] = pv
	} else if p.HasInitial {
		s.Vars[n] = p.Initial
	} else {
		delete(s.Vars, n)
	}
}

// resolveCustom substitutes the var() references in the custom
// properties that decls set, so that they compute to values without them
// and the children inherit those. A property that refers to one that is
// not set, without a fallback, or that is in a cycle of references, is
// invalid at computed-value time: as unset.
func (s *Style) resolveCustom(decls []matched, parent map[string]string, reg map[string]css.Property) {
	const (
		visiting = 1
		done     = 2
	)
	state := map[string]int{}
	for _, m := range decls {
		if n := m.d.Prop; strings.HasPrefix(n, "--") && strings.Contains(s.Vars[n], "var(") {
			state[n] = 0
		}
	}
	if len(state) == 0 {
		return
	}
	var stack []string
	cyclic := map[string]bool{}
	invalid := func(n string) {
		p, isReg := reg[n]
		if pv, ok := parent[n]; ok && (!isReg || p.Inherits) {
			s.Vars[n] = pv
		} else if isReg && p.HasInitial {
			s.Vars[n] = p.Initial
		} else {
			delete(s.Vars, n)
		}
	}
	var visit func(n string) (string, bool)
	visit = func(n string) (string, bool) {
		st, own := state[n]
		switch {
		case !own || st == done:
			v, ok := s.Vars[n]
			return v, ok && !cyclic[n]
		case st == visiting:
			// A cycle: all the properties in it are invalid.
			for i := len(stack) - 1; i >= 0; i-- {
				cyclic[stack[i]] = true
				if stack[i] == n {
					break
				}
			}
			return "", false
		}
		state[n] = visiting
		stack = append(stack, n)
		r, ok := substituteVars(s.Vars[n], visit, 0)
		stack = stack[:len(stack)-1]
		state[n] = done
		if !ok || cyclic[n] {
			invalid(n)
			return "", false
		}
		// A CSS-wide keyword that substitution gives applies as one.
		if kw := strings.ToLower(strings.TrimSpace(r)); len(kw) < 16 && isWideKeyword(kw) {
			if p, isReg := reg[n]; kw == "initial" || kw != "inherit" && isReg && !p.Inherits {
				if isReg && p.HasInitial {
					s.Vars[n] = p.Initial
				} else {
					delete(s.Vars, n)
				}
			} else if pv, ok := parent[n]; ok {
				s.Vars[n] = pv
			} else if isReg && p.HasInitial {
				s.Vars[n] = p.Initial
			} else {
				delete(s.Vars, n)
			}
			v, ok := s.Vars[n]
			return v, ok
		}
		s.Vars[n] = r
		return r, true
	}
	for _, m := range decls {
		if _, ok := state[m.d.Prop]; ok {
			visit(m.d.Prop)
		}
	}
	for n := range cyclic {
		invalid(n)
	}
}

// substituteVars replaces the var() functions in v by the values that
// lookup gives, or their fallbacks; ok is false when one has neither.
func substituteVars(v string, lookup func(string) (string, bool), depth int) (string, bool) {
	if depth > 32 {
		return "", false
	}
	var b strings.Builder
	for {
		i := strings.Index(v, "var(")
		if i < 0 {
			b.WriteString(v)
			return b.String(), true
		}
		d, j := 0, i+3
		for ; j < len(v); j++ {
			if v[j] == '(' {
				d++
			} else if v[j] == ')' {
				d--
				if d == 0 {
					break
				}
			}
		}
		if j >= len(v) {
			return "", false
		}
		name, fallback, hasFallback := strings.Cut(v[i+4:j], ",")
		val, ok := lookup(css.Unescape(strings.TrimSpace(name)))
		if !ok {
			if !hasFallback {
				return "", false
			}
			if val, ok = substituteVars(strings.TrimSpace(fallback), lookup, depth+1); !ok {
				return "", false
			}
		}
		b.WriteString(v[:i])
		writeSubstituted(&b, val, v[j+1:])
		v = v[j+1:]
	}
}

// writeSubstituted writes the value of a var() after what b has, where
// rest follows it. The tokens of the value stay apart from those around
// it: a space goes between two that would run together.
func writeSubstituted(b *strings.Builder, val, rest string) {
	joins := func(c byte) bool {
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == '-' || c == '_' || c == '.' || c == '%' || c == '\\' || c >= 0x80
	}
	if val == "" {
		return
	}
	if s := b.String(); s != "" && joins(s[len(s)-1]) && joins(val[0]) {
		b.WriteByte(' ')
	}
	b.WriteString(val)
	if rest != "" && joins(val[len(val)-1]) && (joins(rest[0]) || rest[0] == '(') {
		b.WriteByte(' ')
	}
}

// computeVars turns the lengths of the registered custom property n that
// depend on the font into pixels, once the font of s is known.
func (s *Style) computeVars(n string, reg map[string]css.Property) {
	p, ok := reg[n]
	if !ok || p.Syntax != "<length>" && p.Syntax != "<length-percentage>" || s.scale <= 0 {
		return
	}
	v, ok := resolveVars(s.Vars[n], s.Vars, 0)
	if !ok {
		return
	}
	if l, ok := s.length(v); ok && !l.Auto && !l.IsPct() {
		s.Vars[n] = numStr(l.Px/s.scale) + "px"
	}
}

// validSyntax tells whether v is a value of the syntax of @property, as
// far as it is a single type: other syntaxes take any value.
func validSyntax(syntax, v string) bool {
	number := func(units ...string) bool {
		d, ok := css.EvalMath(v, nil)
		if !ok {
			return false
		}
		for _, u := range units {
			if d.Unit == u {
				return true
			}
		}
		return false
	}
	switch strings.TrimSpace(syntax) {
	case "<length>", "<length-percentage>", "<percentage>":
		l, ok := css.ParseLength(v, css.Units{Em: 16, Rem: 16, Ex: 8, VW: 100, VH: 100})
		if !ok || l.Auto {
			return false
		}
		pct := l.IsPct() || strings.Contains(v, "%")
		return syntax == "<length-percentage>" || pct == (syntax == "<percentage>")
	case "<number>":
		return number("")
	case "<integer>":
		_, ok := css.Integer(v)
		return ok || strings.Contains(v, "(") && number("")
	case "<angle>":
		return number("deg")
	case "<time>":
		return number("s")
	case "<color>":
		_, _, ok := css.ParseColor(v)
		return ok
	}
	return true
}

// isWideKeyword reports whether kw, in lower case, is a CSS-wide keyword.
func isWideKeyword(kw string) bool {
	switch kw {
	case "initial", "inherit", "unset", "revert", "revert-layer":
		return true
	}
	return false
}
