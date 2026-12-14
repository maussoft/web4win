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
