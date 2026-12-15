package engine

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// counterStyle is a counter style of an @counter-style rule, as CSS
// Counter Styles 3 defines it. One that extends a predefined style has
// that style in base, whose algorithm formatCounter has, and no system.
type counterStyle struct {
	system   string // cyclic, fixed, symbolic, alphabetic, numeric, additive, or hebrew, longhand or ethiopic for the complex predefined styles
	base     string
	first    int // of a fixed system
	symbols  []string
	weights  []int // of the additive symbols, greatest first
	negative [2]string
	prefix   string
	suffix   string
	ranges   [][2]int // nil for auto
	pad      int
	padSym   string
	fallback string
	long     *longhand // of the longhand system
	// disclosure is "open" or "closed" for the disclosure styles and
	// those that extend them: their symbol depends on the writing mode.
	disclosure string
}

// predefinedCounterStyles are the counter styles that formatCounter
// knows. The first ones cannot be defined again by @counter-style.
var predefinedCounterStyles = map[string]bool{
	"none": true, "decimal": true, "disc": true, "circle": true, "square": true,
	"disclosure-open": true, "disclosure-closed": true,
	"decimal-leading-zero": true, "lower-roman": true, "upper-roman": true,
	"lower-alpha": true, "lower-latin": true, "upper-alpha": true, "upper-latin": true,
	"armenian": true, "upper-armenian": true, "lower-armenian": true, "georgian": true,
	"lower-greek": true,
}

// fixedCounterStyle tells that @counter-style cannot define name.
func fixedCounterStyle(name string) bool {
	switch strings.ToLower(name) {
	case "none", "decimal", "disc", "circle", "square", "disclosure-open", "disclosure-closed",
		"inherit", "initial", "unset", "default", "revert", "revert-layer":
		return true
	}
	return false
}

// counterStyleName returns the name of a counter style as a property
// names it: a predefined name in lower case, another as written, since
// the names of @counter-style rules are case sensitive.
func counterStyleName(s string) string {
	if l := strings.ToLower(s); predefinedCounterStyles[l] || readyCounterStyles()[l] != nil {
		return l
	}
	return s
}

// predefinedCounterStyle returns a predefined style as a counterStyle,
// for a style that extends it.
func predefinedCounterStyle(name string) *counterStyle {
	if cs := readyCounterStyles()[name]; cs != nil {
		return cs
	}
	if cs := basicCounterStyles()[name]; cs != nil {
		return cs
	}
	cs := &counterStyle{base: name, suffix: ". ", negative: [2]string{"-", ""}, fallback: "decimal"}
	switch name {
	case "disc", "circle", "square", "disclosure-open", "disclosure-closed":
		cs.suffix = " "
	}
	return cs
}

// counterStyle returns the style of the @counter-style rule name, or the
// predefined style of readyCounterStyles; nil when there is none.
func (bd *builder) counterStyle(name string) *counterStyle {
	if bd.csDefs == nil {
		bd.csDefs = map[string][]css.Decl{}
		bd.csDone = map[string]*counterStyle{}
		if ix := bd.d.index; ix != nil {
			// A rule replaces those before it of the same name, and
			// those of earlier cascade layers.
			rules := slices.Clone(ix.counterStyles)
			slices.SortStableFunc(rules, func(a, b counterStyleRule) int {
				return ix.rank(a.layer) - ix.rank(b.layer)
			})
			for _, r := range rules {
				if r.media == "" || ix.media[r.media] {
					bd.csDefs[r.name] = r.decls
				}
			}
		}
	}
	if cs := bd.resolveCounterStyle(name, map[string]bool{}); cs != nil {
		return cs
	}
	if cs := readyCounterStyles()[name]; cs != nil {
		return cs
	}
	if cs, ok := bd.csDone[name]; ok {
		return cs
	}
	cs, _ := symbolsStyle(name)
	bd.csDone[name] = cs
	return cs
}

// symbolsStyle returns the anonymous counter style of a symbols()
// function; ok is false when s is not a valid one.
func symbolsStyle(s string) (cs *counterStyle, ok bool) {
	name, args, isFunc := css.Func(s)
	if !isFunc || !strings.EqualFold(name, "symbols") {
		return nil, false
	}
	f := css.Fields(args)
	cs = &counterStyle{system: "symbolic", negative: [2]string{"-", ""}, suffix: " ", fallback: "decimal"}
	if len(f) > 0 && isIdent(f[0]) {
		switch sys := strings.ToLower(f[0]); sys {
		case "cyclic", "numeric", "alphabetic", "symbolic", "fixed":
			cs.system = sys
			f = f[1:]
		default:
			return nil, false
		}
	}
	for _, x := range f {
		// Only strings: images are not supported.
		if len(x) < 2 || x[0] != '"' && x[0] != '\'' {
			return nil, false
		}
		cs.symbols = append(cs.symbols, css.Unquote(x))
	}
	switch {
	case len(cs.symbols) == 0:
		return nil, false
	case (cs.system == "numeric" || cs.system == "alphabetic") && len(cs.symbols) < 2:
		return nil, false
	}
	cs.first = 1
	return cs, true
}

func (bd *builder) resolveCounterStyle(name string, seen map[string]bool) *counterStyle {
	if cs, ok := bd.csDone[name]; ok {
		return cs
	}
	decls, ok := bd.csDefs[name]
	if !ok {
		return nil
	}
	seen[name] = true
	cs := parseCounterStyle(decls, func(base string) *counterStyle {
		if seen[base] || bd.extendsCycle(name) {
			// The styles of a cycle of extends extend decimal.
			base = "decimal"
		}
		if b := bd.resolveCounterStyle(base, seen); b != nil {
			return b
		}
		if predefinedCounterStyles[base] || readyCounterStyles()[base] != nil {
			return predefinedCounterStyle(base)
		}
		return predefinedCounterStyle("decimal")
	})
	bd.csDone[name] = cs
	return cs
}

// extendsCycle tells that the extends systems of the @counter-style
// rules lead from name back to it.
func (bd *builder) extendsCycle(name string) bool {
	extends := func(n string) string {
		base := ""
		for _, d := range bd.csDefs[n] {
			if f := css.Fields(d.Value); d.Prop == "system" && len(f) > 0 {
				base = ""
				if len(f) == 2 && strings.EqualFold(f[0], "extends") && isIdent(f[1]) {
					base = counterStyleName(css.Unescape(f[1]))
				}
			}
		}
		return base
	}
	n := name
	for range len(bd.csDefs) {
		if n = extends(n); n == "" {
			return false
		}
		if n == name {
			return true
		}
	}
	return false
}

// parseCounterStyle makes a counter style of the descriptors of an
// @counter-style rule, nil when the rule is invalid. extends returns the
// style that an extends system names.
func parseCounterStyle(decls []css.Decl, extends func(string) *counterStyle) *counterStyle {
	cs := &counterStyle{system: "symbolic", negative: [2]string{"-", ""}, suffix: ". ", fallback: "decimal"}
	var base string
	var has = map[string]bool{}
	for _, d := range decls {
		v := strings.TrimSpace(d.Value)
		f := css.Fields(v)
		ok := true
		switch d.Prop {
		case "system":
			ok = len(f) >= 1
			if !ok {
				break
			}
			switch sys := strings.ToLower(f[0]); sys {
			case "cyclic", "symbolic", "alphabetic", "numeric", "additive":
				ok = len(f) == 1
				cs.system, base = sys, ""
			case "fixed":
				cs.first = 1
				if len(f) == 2 {
					cs.first, ok = css.DescriptorInteger(f[1])
				} else {
					ok = len(f) == 1
				}
				if ok {
					cs.system, base = sys, ""
				}
			case "extends":
				ok = len(f) == 2 && isIdent(f[1])
				if ok {
					base = counterStyleName(css.Unescape(f[1]))
				}
			default:
				ok = false
			}
		case "symbols":
			var syms []string
			for _, x := range f {
				s, good := counterSymbol(x)
				if !good {
					ok = false
				}
				syms = append(syms, s)
			}
			ok = ok && len(syms) > 0
			if ok {
				cs.symbols = syms
			}
		case "additive-symbols":
			var ws []int
			var syms []string
			for _, g := range css.Groups(f) {
				if len(g) != 2 {
					ok = false
					break
				}
				w, good := nonNegative(g[0])
				s := g[1]
				if !good {
					w, good = nonNegative(g[1])
					s = g[0]
				}
				sym, isSym := counterSymbol(s)
				if !good || !isSym || len(ws) > 0 && w >= ws[len(ws)-1] {
					ok = false
					break
				}
				ws, syms = append(ws, w), append(syms, sym)
			}
			if ok {
				cs.weights, cs.symbols = ws, syms
			}
		case "negative":
			ok = len(f) == 1 || len(f) == 2
			var neg [2]string
			for i, x := range f {
				if i < 2 {
					var good bool
					neg[i], good = counterSymbol(x)
					ok = ok && good
				}
			}
			if ok {
				cs.negative = neg
			}
		case "prefix", "suffix":
			var s string
			ok = len(f) == 1
			if ok {
				s, ok = counterSymbol(f[0])
			}
			if ok && d.Prop == "prefix" {
				cs.prefix = s
			} else if ok {
				cs.suffix = s
			}
		case "range":
			if len(f) == 1 && strings.EqualFold(f[0], "auto") {
				cs.ranges = nil
				break
			}
			var rs [][2]int
			for _, g := range css.Groups(f) {
				if len(g) != 2 {
					ok = false
					break
				}
				var r [2]int
				for i, x := range g {
					switch {
					case strings.EqualFold(x, "infinite") && i == 0:
						r[i] = math.MinInt
					case strings.EqualFold(x, "infinite"):
						r[i] = math.MaxInt
					default:
						n, good := css.DescriptorInteger(x)
						ok = ok && good
						r[i] = n
					}
				}
				if r[0] > r[1] {
					ok = false
				}
				rs = append(rs, r)
			}
			if ok {
				cs.ranges = rs
			}
		case "pad":
			ok = len(f) == 2
			if !ok {
				break
			}
			n, good := nonNegative(f[0])
			s := f[1]
			if !good {
				n, good = nonNegative(f[1])
				s = f[0]
			}
			sym, isSym := counterSymbol(s)
			ok = good && isSym
			if ok {
				cs.pad, cs.padSym = n, sym
			}
		case "fallback":
			ok = len(f) == 1 && isIdent(f[0])
			if ok {
				cs.fallback = counterStyleName(css.Unescape(f[0]))
			}
		default:
			continue
		}
		if ok {
			has[d.Prop] = true
		}
	}
	if base != "" {
		// An extending style has the algorithm of the other one, and
		// what it does not say itself.
		if has["symbols"] || has["additive-symbols"] {
			return nil
		}
		b := extends(base)
		out := *b
		for _, p := range []string{"negative", "prefix", "suffix", "range", "pad", "fallback"} {
			if !has[p] {
				continue
			}
			switch p {
			case "negative":
				out.negative = cs.negative
			case "prefix":
				out.prefix = cs.prefix
			case "suffix":
				out.suffix = cs.suffix
			case "range":
				out.ranges = cs.ranges
			case "pad":
				out.pad, out.padSym = cs.pad, cs.padSym
			case "fallback":
				out.fallback = cs.fallback
			}
		}
		return &out
	}
	switch cs.system {
	case "additive":
		if !has["additive-symbols"] {
			return nil
		}
	case "alphabetic", "numeric":
		if !has["symbols"] || len(cs.symbols) < 2 {
			return nil
		}
	default:
		if !has["symbols"] {
			return nil
		}
	}
	return cs
}

// nonNegative parses a <non-negative-integer>: a math function that
// makes a negative value is clamped to 0.
func nonNegative(s string) (int, bool) {
	n, ok := css.DescriptorInteger(s)
	if !ok {
		return 0, false
	}
	if name, _, isFunc := css.Func(s); isFunc && css.IsMathFunc(name) {
		return max(n, 0), true
	}
	return n, n >= 0
}

// counterSymbol returns the text of a <symbol>: a string or an
// identifier. Images are not supported.
func counterSymbol(s string) (string, bool) {
	if len(s) > 0 && (s[0] == '"' || s[0] == '\'') {
		return css.Unquote(s), true
	}
	if isIdent(s) && !cssWideKeyword(strings.ToLower(s)) {
		return css.Unescape(s), true
	}
	return "", false
}

// formatCounter formats a counter value in a counter style: one of an
// @counter-style rule, or a predefined one.
func (bd *builder) formatCounter(n int, style string) string {
	return bd.counterRepr(n, style, 0)
}

func (bd *builder) counterRepr(n int, style string, depth int) string {
	cs := bd.counterStyle(style)
	if cs == nil {
		return formatCounter(n, style)
	}
	if depth > 10 {
		return strconv.Itoa(n) // a cycle of fallbacks
	}
	if !cs.inRange(n) {
		return bd.counterRepr(n, cs.fallback, depth+1)
	}
	neg := n < 0 && cs.usesNegative()
	v := n
	if neg {
		v = -n
	}
	var s string
	ok := true
	if cs.system == "" {
		s = formatCounter(v, cs.base)
	} else {
		s, ok = cs.generate(v)
	}
	if !ok {
		return bd.counterRepr(n, cs.fallback, depth+1)
	}
	if cs.pad > 0 {
		l := graphemes(s)
		if neg {
			l += graphemes(cs.negative[0]) + graphemes(cs.negative[1])
		}
		if l < cs.pad {
			s = strings.Repeat(cs.padSym, cs.pad-l) + s
		}
	}
	if neg {
		s = cs.negative[0] + s + cs.negative[1]
	}
	if cs.disclosure != "" {
		s = disclosureSymbol(cs.disclosure == "open", bd.csStyle)
	}
	return s
}

// disclosureSymbol returns the triangle of disclosure-open, which points
// to the block end, or of disclosure-closed, which points to the inline
// end.
func disclosureSymbol(open bool, st *Style) string {
	wm, rtl := "", false
	if st != nil {
		wm, rtl = st.WritingMode, st.Direction == "rtl"
	}
	const right, left, down, up = "\u25b8", "\u25c2", "\u25be", "\u25b4"
	switch {
	case open && wm == "":
		return down
	case open && (wm == "vertical-lr" || wm == "sideways-lr"):
		return right
	case open:
		return left
	case wm == "" && rtl:
		return left
	case wm == "":
		return right
	case rtl:
		return up
	}
	return down
}

// usesNegative tells that the style writes a negative value as the
// positive one in the negative symbols.
func (cs *counterStyle) usesNegative() bool {
	switch cs.system {
	case "symbolic", "alphabetic", "numeric", "additive", "longhand", "ethiopic", "hebrew":
		return true
	case "":
		switch cs.base {
		case "decimal", "decimal-leading-zero":
			return true
		}
	}
	return false
}

func (cs *counterStyle) inRange(n int) bool {
	if cs.ranges == nil {
		switch cs.system {
		case "symbolic", "alphabetic":
			return n >= 1
		case "additive":
			return n >= 0
		case "ethiopic":
			return n >= 1
		}
		return true
	}
	for _, r := range cs.ranges {
		if n >= r[0] && n <= r[1] {
			return true
		}
	}
	return false
}

// generate writes a value that is not negative, or one of a cyclic or
// fixed style, in the algorithm of the system.
func (cs *counterStyle) generate(n int) (string, bool) {
	syms := cs.symbols
	l := len(syms)
	switch cs.system {
	case "cyclic":
		return syms[((n-1)%l+l)%l], true
	case "fixed":
		if i := n - cs.first; i >= 0 && i < l {
			return syms[i], true
		}
		return "", false
	case "symbolic":
		if n < 1 {
			return "", false
		}
		if (n+l-1)/l > 1000 {
			return "", false // too long to be of use
		}
		return strings.Repeat(syms[(n-1)%l], (n+l-1)/l), true
	case "alphabetic":
		if n < 1 {
			return "", false
		}
		var out []string
		for ; n > 0; n = (n - 1) / l {
			out = append(out, syms[(n-1)%l])
		}
		return reverseJoin(out), true
	case "numeric":
		if n == 0 {
			return syms[0], true
		}
		var out []string
		for ; n > 0; n /= l {
			out = append(out, syms[n%l])
		}
		return reverseJoin(out), true
	case "hebrew":
		if n < 1 {
			return "", false
		}
		add := *cs
		add.system = "additive"
		s := ""
		if n >= 1000 {
			s, _ = add.generate(n / 1000)
			s += "׳"
		}
		if n%1000 > 0 {
			r, _ := add.generate(n % 1000)
			s += r
		}
		return s, true
	case "longhand":
		return cs.long.format(n), true
	case "ethiopic":
		return ethiopic(n), n >= 1
	case "additive":
		if n == 0 {
			for i, w := range cs.weights {
				if w == 0 {
					return syms[i], true
				}
			}
			return "", false
		}
		var b strings.Builder
		for i, w := range cs.weights {
			if w == 0 {
				break
			}
			for ; n >= w && b.Len() < 1<<16; n -= w {
				b.WriteString(syms[i])
			}
		}
		return b.String(), n == 0
	}
	return "", false
}

// graphemes counts the grapheme clusters of s, as pad does.
func graphemes(s string) int {
	rs := []rune(s)
	n := 0
	for i := 0; i < len(rs); i = graphemeEnd(rs, i) {
		n++
	}
	return n
}

func reverseJoin(s []string) string {
	var b strings.Builder
	for i := len(s) - 1; i >= 0; i-- {
		b.WriteString(s[i])
	}
	return b.String()
}

// customMarker returns the text of the marker of a list item whose
// list-style-type names an @counter-style rule, with its prefix and
// suffix; ok is false for other list items.
func (bd *builder) customMarker(st *Style, n int) (string, bool) {
	cs := bd.counterStyle(st.ListType)
	if cs == nil {
		return "", false
	}
	bd.csStyle = st
	defer func() { bd.csStyle = nil }()
	return cs.prefix + bd.formatCounter(n, st.ListType) + cs.suffix, true
}
