package engine

import (
	"math"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// The properties of CSS Gap Decorations: the rules in the gaps of grid,
// flex and multi-column containers. Each holds a value for the column
// gaps (index 0) and one for the row gaps (index 1).

// GapStyle holds the gap decoration properties. Its zero value is the
// initial one of each.
type GapStyle struct {
	Color   [2]ruleList[gapColor]   // empty for currentcolor
	Style   [2]ruleList[string]     // empty for none; "" in it is none too
	Width   [2]ruleList[css.Length] // empty for medium
	Break   [2]string               // "" for normal, "none" or "intersection"
	Inset   [2][4]gapInset          // cap-start, cap-end, junction-start and junction-end
	Vis     [2]string               // rule-visibility-items: "" for normal, "all", "around" or "between"
	Overlap string                  // "" for row-over-column, or "column-over-row"
}

// ruleList is a list of values for the gaps of a container: lead for the
// first gaps, trail for the last ones, and rep repeated in the gaps
// between them; without an auto repeat, rep is nil and lead repeats.
type ruleList[T any] struct {
	lead, rep, trail []T
}

func (l ruleList[T]) empty() bool { return len(l.lead) == 0 && len(l.rep) == 0 }

// at returns the value of gap i of n (CSS Gap Decorations 4.6), and false
// when the list is empty.
func (l ruleList[T]) at(i, n int) (T, bool) {
	var zero T
	if l.empty() {
		return zero, false
	}
	if l.rep == nil {
		return l.lead[i%len(l.lead)], true
	}
	if i < len(l.lead) {
		return l.lead[i], true
	}
	// The trailing values take the last gaps, of those that the leading
	// ones leave, from the first trailing value.
	if first := max(n-len(l.trail), len(l.lead)); i >= first {
		if k := i - first; k < len(l.trail) {
			return l.trail[k], true
		}
		return zero, false
	}
	return l.rep[(i-len(l.lead))%len(l.rep)], true
}

// gapColor is a colour of a rule, with the value it has when it depends
// on currentcolor.
type gapColor struct {
	c   css.Color
	cur string
}

// gapInset is a value of a rule-inset property: a length or percentage of
// the crossing gap, or overlap-join.
type gapInset struct {
	l    css.Length
	join bool
}

// gapProps are the properties of gap decorations, with the shorthands.
var gapProps = map[string]bool{}

func init() {
	for _, a := range []string{"column-rule", "row-rule", "rule"} {
		for _, p := range []string{"", "-color", "-style", "-width", "-break", "-visibility-items",
			"-inset", "-inset-start", "-inset-end", "-inset-cap", "-inset-junction",
			"-inset-cap-start", "-inset-cap-end", "-inset-junction-start", "-inset-junction-end"} {
			gapProps[a+p] = true
		}
	}
	gapProps["rule-overlap"] = true
}

// gapAxes returns the axes that a gap decoration property sets, and the
// rest of its name.
func gapAxes(prop string) ([]int, string) {
	switch {
	case strings.HasPrefix(prop, "column-rule"):
		return []int{0}, prop[len("column-rule"):]
	case strings.HasPrefix(prop, "row-rule"):
		return []int{1}, prop[len("row-rule"):]
	case strings.HasPrefix(prop, "rule"):
		return []int{0, 1}, prop[len("rule"):]
	}
	return nil, ""
}

// copyGap copies a gap decoration property, or the longhands of a
// shorthand, from p.
func (s *Style) copyGap(prop string, p *Style) {
	g, pg := &s.Gaps, &p.Gaps
	if prop == "rule-overlap" {
		g.Overlap = pg.Overlap
		return
	}
	axes, rest := gapAxes(prop)
	for _, a := range axes {
		switch {
		case rest == "":
			g.Color[a], g.Style[a], g.Width[a] = pg.Color[a], pg.Style[a], pg.Width[a]
		case rest == "-color":
			g.Color[a] = pg.Color[a]
		case rest == "-style":
			g.Style[a] = pg.Style[a]
		case rest == "-width":
			g.Width[a] = pg.Width[a]
		case rest == "-break":
			g.Break[a] = pg.Break[a]
		case rest == "-visibility-items":
			g.Vis[a] = pg.Vis[a]
		default:
			for _, i := range insetIndexes(rest) {
				g.Inset[a][i] = pg.Inset[a][i]
			}
		}
	}
}

// insetIndexes returns the rule-inset longhands that a property of that
// name sets, by their index in GapStyle.Inset.
func insetIndexes(rest string) []int {
	switch rest {
	case "-inset", "-inset-start", "-inset-end", "-inset-cap", "-inset-junction":
		switch rest {
		case "-inset-start":
			return []int{0, 2}
		case "-inset-end":
			return []int{1, 3}
		case "-inset-cap":
			return []int{0, 1}
		case "-inset-junction":
			return []int{2, 3}
		}
		return []int{0, 1, 2, 3}
	case "-inset-cap-start":
		return []int{0}
	case "-inset-cap-end":
		return []int{1}
	case "-inset-junction-start":
		return []int{2}
	case "-inset-junction-end":
		return []int{3}
	}
	return nil
}

// setGap sets a gap decoration property, and ignores a value that is not
// valid.
func (s *Style) setGap(prop, v string) {
	g := &s.Gaps
	lv := strings.ToLower(strings.TrimSpace(v))
	if prop == "rule-overlap" {
		switch lv {
		case "row-over-column":
			g.Overlap = ""
		case "column-over-row":
			g.Overlap = lv
		}
		return
	}
	axes, rest := gapAxes(prop)
	switch rest {
	case "":
		c, st, w, ok := s.parseGapRules(v)
		if !ok {
			return
		}
		for _, a := range axes {
			g.Color[a], g.Style[a], g.Width[a] = c, st, w
		}
	case "-color":
		l, ok := parseRuleList(v, s.gapColor)
		if !ok {
			return
		}
		for _, a := range axes {
			g.Color[a] = l
		}
	case "-style":
		l, ok := parseRuleList(lv, gapStyleValue)
		if !ok {
			return
		}
		for _, a := range axes {
			g.Style[a] = l
		}
	case "-width":
		l, ok := parseRuleList(lv, s.gapWidth)
		if !ok {
			return
		}
		for _, a := range axes {
			g.Width[a] = l
		}
	case "-break":
		switch lv {
		case "normal":
			lv = ""
		case "none", "intersection":
		default:
			return
		}
		for _, a := range axes {
			g.Break[a] = lv
		}
	case "-visibility-items":
		switch lv {
		case "normal":
			lv = ""
		case "all", "around", "between":
		default:
			return
		}
		for _, a := range axes {
			g.Vis[a] = lv
		}
	default:
		vals, ok := s.parseInsets(rest, lv)
		if !ok {
			return
		}
		idx := insetIndexes(rest)
		for _, a := range axes {
			for k, i := range idx {
				g.Inset[a][i] = vals[k]
			}
		}
	}
}

// parseInsets parses the value of a rule-inset property, and returns the
// values of its longhands, in the order of insetIndexes.
func (s *Style) parseInsets(rest, lv string) ([]gapInset, bool) {
	one := func(v string) (gapInset, bool) {
		if v == "overlap-join" {
			return gapInset{join: true}, true
		}
		l, ok := s.length(v)
		if !ok || l.Auto {
			return gapInset{}, false
		}
		return gapInset{l: l}, true
	}
	// pair parses <inset-value> <inset-value>?: a start and an end.
	pair := func(v string) ([]gapInset, bool) {
		f := css.Fields(v)
		if len(f) < 1 || len(f) > 2 {
			return nil, false
		}
		a, ok := one(f[0])
		if !ok {
			return nil, false
		}
		b := a
		if len(f) == 2 {
			if b, ok = one(f[1]); !ok {
				return nil, false
			}
		}
		return []gapInset{a, b}, true
	}
	switch rest {
	case "-inset":
		// cap-start cap-end? [ / junction-start junction-end? ]?
		parts := css.SplitTop(lv, '/')
		if len(parts) > 2 {
			return nil, false
		}
		cp, ok := pair(parts[0])
		if !ok {
			return nil, false
		}
		jp := cp
		if len(parts) == 2 {
			if jp, ok = pair(parts[1]); !ok {
				return nil, false
			}
		}
		return append(cp, jp...), true
	case "-inset-cap", "-inset-junction":
		return pair(lv)
	case "-inset-start", "-inset-end":
		x, ok := one(lv)
		return []gapInset{x, x}, ok
	}
	x, ok := one(lv)
	return []gapInset{x}, ok
}

func gapStyleValue(v string) (string, bool) {
	if !isBorderStyle(v) {
		return "", false
	}
	if v == "none" {
		v = ""
	}
	return v, true
}

func (s *Style) gapWidth(v string) (css.Length, bool) {
	if w := borderWidthKeywords[v]; w > 0 {
		return css.Px(w * s.scale), true
	}
	l, ok := s.length(v)
	if !ok || l.Auto || l.Pct != 0 || negativeLength(l) {
		return css.Length{}, false
	}
	l.Px = max(l.Px, 0)
	return l, true
}

func (s *Style) gapColor(v string) (gapColor, bool) {
	c, cur, ok := css.ParseColor(v)
	if !ok {
		return gapColor{}, false
	}
	g := gapColor{c: c}
	if cur {
		g.cur = strings.TrimSpace(v)
	}
	return g, true
}

// gapRule is a value of the column-rule shorthand: a width, a style and a
// colour, in any order.
type gapRule struct {
	w   css.Length
	st  string
	col gapColor
}

func (s *Style) gapRuleValue(v string) (gapRule, bool) {
	r := gapRule{w: css.Px(3 * s.scale), col: gapColor{cur: "currentcolor"}}
	var seenW, seenS, seenC bool
	for _, x := range css.Fields(v) {
		lx := strings.ToLower(x)
		if st, ok := gapStyleValue(lx); ok && !seenS {
			r.st, seenS = st, true
		} else if w, ok := s.gapWidth(lx); ok && !seenW {
			r.w, seenW = w, true
		} else if c, ok := s.gapColor(x); ok && !seenC {
			r.col, seenC = c, true
		} else {
			return r, false
		}
	}
	return r, seenW || seenS || seenC
}

// parseGapRules parses the value of the column-rule shorthand into the
// lists of its longhands.
func (s *Style) parseGapRules(v string) (ruleList[gapColor], ruleList[string], ruleList[css.Length], bool) {
	l, ok := parseRuleList(v, s.gapRuleValue)
	var c ruleList[gapColor]
	var st ruleList[string]
	var w ruleList[css.Length]
	if !ok {
		return c, st, w, false
	}
	split := func(rs []gapRule, auto bool) ([]gapColor, []string, []css.Length) {
		if rs == nil && !auto {
			return nil, nil, nil
		}
		cs, ss, ws := make([]gapColor, len(rs)), make([]string, len(rs)), make([]css.Length, len(rs))
		for i, r := range rs {
			cs[i], ss[i], ws[i] = r.col, r.st, r.w
		}
		return cs, ss, ws
	}
	c.lead, st.lead, w.lead = split(l.lead, false)
	c.rep, st.rep, w.rep = split(l.rep, l.rep != nil)
	c.trail, st.trail, w.trail = split(l.trail, false)
	return c, st, w, true
}

// parseRuleList parses a comma-separated list of values, each of which
// item parses, with repeat() in it: repeat(n, values) and at most one
// repeat(auto, values).
func parseRuleList[T any](v string, item func(string) (T, bool)) (ruleList[T], bool) {
	var l ruleList[T]
	var vals []T
	auto := false
	for _, part := range css.SplitTop(v, ',') {
		part = strings.TrimSpace(part)
		if part == "" {
			return l, false
		}
		if len(part) > 7 && strings.EqualFold(part[:7], "repeat(") && strings.HasSuffix(part, ")") {
			args := css.SplitTop(part[7:len(part)-1], ',')
			if len(args) < 2 {
				return l, false
			}
			var rs []T
			for _, a := range args[1:] {
				x, ok := item(strings.TrimSpace(a))
				if !ok {
					return l, false
				}
				rs = append(rs, x)
			}
			n := strings.ToLower(strings.TrimSpace(args[0]))
			if n == "auto" {
				if auto {
					return l, false
				}
				auto = true
				l.lead, l.rep, vals = vals, rs, nil
				continue
			}
			k, ok := css.Integer(n)
			if !ok || k < 1 || k > 10000 {
				return l, false
			}
			for range k {
				vals = append(vals, rs...)
			}
			continue
		}
		x, ok := item(part)
		if !ok {
			return l, false
		}
		vals = append(vals, x)
	}
	if auto {
		l.trail = vals
	} else {
		l.lead = vals
	}
	return l, len(l.lead) > 0 || l.rep != nil
}

// gapRuleAt is the rule of a gap: its used width, style and colour.
type gapRuleAt struct {
	w   float64
	st  string
	col css.Color
}

// ruleAt returns the rule of gap i of n of the axis a (0 for the column
// gaps, 1 for the row gaps); w is 0 when there is none to paint.
func (s *Style) ruleAt(a, i, n int) gapRuleAt {
	g := &s.Gaps
	var r gapRuleAt
	r.st, _ = g.Style[a].at(i, n)
	if r.st == "" || r.st == "hidden" {
		return r
	}
	w, ok := g.Width[a].at(i, n)
	if !ok {
		w = css.Px(3 * s.scale)
	}
	// Snapped as a border width.
	r.w = w.Px
	if r.w > 0 && r.w < 1 {
		r.w = 1
	}
	r.w = math.Floor(r.w + 1e-6)
	c, ok := g.Color[a].at(i, n)
	if !ok {
		c.cur = "currentcolor"
	}
	r.col = c.c
	if c.cur != "" {
		r.col, _ = css.ParseColorWith(c.cur, s.Color)
	}
	return r
}
