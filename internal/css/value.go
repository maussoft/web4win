package css

import (
	"math"
	"strconv"
	"strings"
)

// Fields splits a value into its components: words, strings and functions
// with their arguments, separated by white space. A comma is a field of
// its own.
func Fields(s string) []string {
	var out []string
	depth := 0
	var quote byte
	start := -1
	flush := func(i int) {
		if start >= 0 {
			out = append(out, s[start:i])
			start = -1
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch {
		case c == '"' || c == '\'':
			if start < 0 {
				start = i
			}
			quote = c
		case c == '(':
			if start < 0 {
				start = i
			}
			depth++
		case c == ')':
			// A function ends its field, even when the next one follows
			// without white space, as in minified "minmax(0,1fr)minmax(0,2fr)".
			if depth--; depth == 0 {
				flush(i + 1)
			}
		case depth > 0:
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
			flush(i)
		case c == ',':
			flush(i)
			out = append(out, ",")
		case c == '/' && (start < 0 || !strings.HasPrefix(strings.ToLower(s[start:i]), "url")):
			flush(i)
			out = append(out, "/")
		default:
			if start < 0 {
				start = i
			}
		}
	}
	flush(len(s))
	return out
}

// Groups splits fields at the commas.
func Groups(fields []string) [][]string {
	var out [][]string
	var cur []string
	for _, f := range fields {
		if f == "," {
			out = append(out, cur)
			cur = nil
			continue
		}
		cur = append(cur, f)
	}
	return append(out, cur)
}

// Func splits "name(args)" into its lower case name and its arguments.
func Func(s string) (name, args string, ok bool) {
	i := strings.IndexByte(s, '(')
	if i <= 0 || !strings.HasSuffix(s, ")") {
		return "", "", false
	}
	return strings.ToLower(s[:i]), s[i+1 : len(s)-1], true
}

// URL returns the address in url(...), or "" when s is not a url.
func URL(s string) string {
	u, _ := URLIntegrity(s)
	return u
}

// URLIntegrity returns the address in url(...) and the metadata of its
// integrity() modifier, "" when it has none. A quoted address may be
// followed by the request URL modifiers of CSS Values 5: cross-origin(),
// integrity() and referrer-policy(). The address is "" when s is not a
// url, or one with a modifier that is not valid.
func URLIntegrity(s string) (string, string) {
	u, m := URLModifiers(s)
	return u, m.Integrity
}

// URLMods are the request URL modifiers of a url(), see URLModifiers.
type URLMods struct {
	CrossOrigin    string // anonymous or use-credentials, "" without
	Integrity      string // the metadata of integrity()
	ReferrerPolicy string
}

// URLModifiers returns the address in url(...) and its request URL
// modifiers, as URLIntegrity does.
func URLModifiers(s string) (string, URLMods) {
	var mods URLMods
	name, args, ok := Func(s)
	if !ok || name != "url" {
		return "", mods
	}
	args = strings.TrimSpace(args)
	if args == "" || args[0] != '"' && args[0] != '\'' {
		return Unquote(args), mods
	}
	f := Fields(args)
	if len(f) <= 1 {
		return Unquote(args), mods
	}
	seen := map[string]bool{}
	var params []string
	for _, m := range f[1:] {
		fn, a, ok := Func(m)
		a = strings.TrimSpace(a)
		if !ok || seen[fn] && fn != "param" {
			return "", URLMods{}
		}
		seen[fn] = true
		switch fn {
		case "param":
			// Linked parameters, which beat those of the fragment:
			// handed on after them, as a fragment directive.
			if !strings.HasPrefix(a, "--") {
				return "", URLMods{}
			}
			params = append(params, "param("+a+")")
		case "cross-origin":
			if a = strings.ToLower(a); a != "anonymous" && a != "use-credentials" {
				return "", URLMods{}
			}
			mods.CrossOrigin = a
		case "integrity":
			if Unquote(a) == a {
				return "", URLMods{} // a string
			}
			mods.Integrity = Unquote(a)
		case "referrer-policy":
			mods.ReferrerPolicy = strings.ToLower(a)
			switch mods.ReferrerPolicy {
			case "no-referrer", "no-referrer-when-downgrade", "same-origin", "origin", "strict-origin",
				"origin-when-cross-origin", "strict-origin-when-cross-origin", "unsafe-url":
			default:
				return "", URLMods{}
			}
		default:
			return "", URLMods{}
		}
	}
	u := Unquote(f[0])
	if len(params) > 0 {
		switch {
		case !strings.Contains(u, "#"):
			u += "#:~:"
		case !strings.Contains(u, ":~:"):
			u += ":~:"
		default:
			u += "&"
		}
		u += strings.Join(params, "&")
	}
	return u, mods
}

// Length is a length that may depend on a percentage base: Px + Pct% of the
// base. calc() with sums of lengths and percentages fits in it too; other
// math, such as min(10px, 50%), has expr, which Px and Pct approximate.
type Length struct {
	Px, Pct float64
	expr    *lengthExpr
	Auto    bool // also "none" for max-width and the like
	hasPct  bool // calc() with percentages, as in calc(10% - 10%)
	// Kw is a sizing keyword, such as min-content, which is also Auto.
	// fit-content() keeps its argument in the rest, see Arg.
	Kw Keyword
	// sz is the calculation of calc-size() with a sizing keyword or auto
	// as its basis, which the rest of the length is; see OfSize.
	sz *sizeCalc
}

// Keyword is a sizing keyword of CSS Box Sizing.
type Keyword uint8

// The sizing keywords.
const (
	KwNone       Keyword = iota
	KwMinContent         // min-content
	KwMaxContent         // max-content
	KwFitContent         // fit-content, or fit-content() with an argument
	KwStretch            // stretch and its prefixed forms
)

// Content tells that the length is min-content, max-content or
// fit-content.
func (l Length) Content() bool {
	return l.Kw == KwMinContent || l.Kw == KwMaxContent || l.Kw == KwFitContent
}

// HasArg tells that the length is fit-content() with an argument.
func (l Length) HasArg() bool { return l.Kw == KwFitContent && l.Px != -1 }

// Arg resolves the argument of fit-content().
func (l Length) Arg(base float64) float64 {
	l.Auto, l.Kw = false, KwNone
	return l.Resolve(base)
}

// ArgIsPct tells that the argument of fit-content() is a percentage.
func (l Length) ArgIsPct() bool {
	l.Auto, l.Kw = false, KwNone
	return l.IsPct()
}

type lengthExpr struct{ f func(base float64) float64 }

// Auto is the length "auto".
var Auto = Length{Auto: true}

// Px returns a length in pixels.
func Px(v float64) Length { return Length{Px: v} }

// Pct returns a percentage.
func Pct(v float64) Length { return Length{Pct: v} }

// ZeroPct returns 0%, which unlike 0 is a percentage: it does not
// resolve against an indefinite size.
func ZeroPct() Length { return Length{hasPct: true} }

// Resolve returns the length in pixels for a percentage base.
func (l Length) Resolve(base float64) float64 {
	if l.Auto {
		return 0
	}
	if l.expr != nil {
		return l.expr.f(base)
	}
	if l.Pct == 0 {
		return l.Px
	}
	return l.Px + l.Pct*base/100
}

// IsPct tells that the length depends on its base.
func (l Length) IsPct() bool { return !l.Auto && (l.Pct != 0 || l.hasPct) }

// IsZero reports whether l is 0 (auto is not).
func (l Length) IsZero() bool { return !l.Auto && l.Pct == 0 && l.Px == 0 }

// Units are the sizes used to turn relative lengths into pixels.
type Units struct {
	Em, Rem, Ex float64
	Ch          float64 // the advance of "0", when ChSet
	ChSet       bool    // without it, ch is half an em
	Ic          float64 // the advance of the ideograph 水, when IcSet
	IcSet       bool    // without it, ic is an em
	Lh, Rlh     float64 // the line height of the element and of the root
	Cap         float64 // the cap height; 0 means 0.7 em
	VW, VH      float64 // the viewport, in pixels
	Vertical    bool    // the writing mode is vertical: the inline axis is the height
	// The content box of the query containers for the cq units, when
	// CqSet; without it the small viewport.
	CqW, CqH      float64
	CqSet         bool
	PctIsEm       bool // for font-size, where % is of the parent font size
	AllowUnitless bool // a plain number is pixels (quirks, HTML attributes)
	// Scale is the number of device pixels per CSS pixel (zoom and DPI),
	// applied to absolute units. 0 means 1.
	Scale float64
	// size is the value of the keyword size in calc-size(), when sizeSet.
	size    float64
	sizeSet bool
	// The ex, ch, cap and ic of the root; 0 for the guesses from Rem.
	Rex, Rch, Rcap, Ric float64
}

func (u Units) scale() float64 {
	if u.Scale == 0 {
		return 1
	}
	return u.Scale
}

// ParseLength parses a length, a percentage or calc(). The keyword auto
// (and none) gives Auto. ok is false for anything else.
func ParseLength(s string, u Units) (Length, bool) {
	s = strings.TrimSpace(s)
	ls := strings.ToLower(s)
	switch ls {
	case "auto", "none":
		return Auto, true
	case "0", "+0", "-0":
		return Length{}, true
	}
	if name, args, ok := Func(ls); ok {
		if !IsMathFunc(name) {
			return Length{}, false
		}
		v, ok := evalLength(name, args, u)
		if !ok || v.num {
			return Length{}, false
		}
		return v.length(), true
	}
	num, unit, ok := splitNumber(ls)
	if !ok {
		return Length{}, false
	}
	sc := u.scale()
	switch unit {
	case "px":
		return Px(num * sc), true
	case "%":
		if u.PctIsEm {
			return Px(num * u.Em / 100), true
		}
		return Pct(num), true
	case "em":
		return Px(num * u.Em), true
	case "rem":
		return Px(num * u.Rem), true
	case "ex":
		return Px(num * u.Ex), true
	case "ch":
		if u.ChSet {
			return Px(num * u.Ch), true
		}
		return Px(num * u.Em * 0.5), true
	case "ic":
		if u.IcSet {
			return Px(num * u.Ic), true
		}
		return Px(num * u.Em), true
	case "cap":
		if u.Cap > 0 {
			return Px(num * u.Cap), true
		}
		return Px(num * u.Em * 0.7), true
	case "lh":
		return Px(num * u.Lh), true
	case "rlh":
		return Px(num * u.Rlh), true
	case "rex":
		return Px(num * orElse(u.Rex, u.Rem*0.5)), true
	case "rch":
		return Px(num * orElse(u.Rch, u.Rem*0.5)), true
	case "rcap":
		return Px(num * orElse(u.Rcap, u.Rem*0.7)), true
	case "ric":
		return Px(num * orElse(u.Ric, u.Rem)), true
	case "pt":
		return Px(num * 96 / 72 * sc), true
	case "pc":
		return Px(num * 16 * sc), true
	case "in":
		return Px(num * 96 * sc), true
	case "cm":
		return Px(num * 96 / 2.54 * sc), true
	case "mm":
		return Px(num * 96 / 25.4 * sc), true
	case "q":
		return Px(num * 96 / 101.6 * sc), true
	case "vw":
		return Px(num * u.VW / 100), true
	case "vh":
		return Px(num * u.VH / 100), true
	case "vmin", "svmin", "lvmin", "dvmin":
		return Px(num * min(u.VW, u.VH) / 100), true
	case "vmax", "svmax", "lvmax", "dvmax":
		return Px(num * max(u.VW, u.VH) / 100), true
	case "svh", "lvh", "dvh":
		return Px(num * u.VH / 100), true
	case "svw", "lvw", "dvw":
		return Px(num * u.VW / 100), true
	case "vb", "svb", "lvb", "dvb":
		if u.Vertical {
			return Px(num * u.VW / 100), true
		}
		return Px(num * u.VH / 100), true
	case "vi", "svi", "lvi", "dvi":
		if u.Vertical {
			return Px(num * u.VH / 100), true
		}
		return Px(num * u.VW / 100), true
	case "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax":
		w, h := u.VW, u.VH
		if u.CqSet {
			w, h = u.CqW, u.CqH
		}
		if u.Vertical && (unit == "cqi" || unit == "cqb") {
			w, h = h, w
		}
		switch unit {
		case "cqw", "cqi":
			return Px(num * w / 100), true
		case "cqh", "cqb":
			return Px(num * h / 100), true
		case "cqmin":
			return Px(num * min(w, h) / 100), true
		}
		return Px(num * max(w, h) / 100), true
	case "":
		if u.AllowUnitless {
			return Px(num * sc), true
		}
	}
	return Length{}, false
}

func calcTokens(s string) []string {
	var toks []string
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n':
			i++
		case c == '(' || c == ')' || c == '*' || c == '/':
			toks = append(toks, string(c))
			i++
		case (c == '+' || c == '-') && (len(toks) == 0 || isOp(toks[len(toks)-1])) && i+1 < len(s) && (isDigit(s[i+1]) || s[i+1] == '.'):
			j := scanWord(s, i+1)
			toks = append(toks, s[i:j])
			i = j
		case c == '+' || c == '-':
			toks = append(toks, string(c))
			i++
		default:
			j := scanWord(s, i)
			if j < len(s) && s[j] == '(' { // a nested function
				depth := 0
				for ; j < len(s); j++ {
					if s[j] == '(' {
						depth++
					} else if s[j] == ')' {
						depth--
						if depth == 0 {
							j++
							break
						}
					}
				}
			}
			if j == i {
				j++
			}
			toks = append(toks, s[i:j])
			i = j
		}
	}
	return toks
}

func isOp(t string) bool { return t == "+" || t == "-" || t == "*" || t == "/" || t == "(" }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func scanWord(s string, i int) int {
	for i < len(s) && !strings.ContainsRune(" \t\n()*/", rune(s[i])) && !(i > 0 && (s[i] == '+' || s[i] == '-') && !isExp(s, i)) {
		i++
	}
	return i
}

// isExp tells that the sign at s[i] belongs to an exponent (1e-3) or a
// name (sans-serif), not to an operator.
func isExp(s string, i int) bool {
	p := s[i-1]
	return p == 'e' || p == 'E' || p >= 'a' && p <= 'z' && p != 'e' || p == '-'
}

// splitNumber splits "12.5px" into 12.5 and "px".
func splitNumber(s string) (float64, string, bool) {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := false
	for i < len(s) && isDigit(s[i]) {
		i++
		digits = true
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && isDigit(s[i]) {
			i++
			digits = true
		}
	}
	if !digits {
		return 0, "", false
	}
	if i+1 < len(s) && (s[i] == 'e' || s[i] == 'E') && (isDigit(s[i+1]) || (s[i+1] == '-' || s[i+1] == '+') && i+2 < len(s) && isDigit(s[i+2])) {
		i += 2
		for i < len(s) && isDigit(s[i]) {
			i++
		}
	}
	n, err := strconv.ParseFloat(s[:i], 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, "", false
	}
	return n, s[i:], true
}

// Number parses a number, also one computed by a math function.
func Number(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if d, ok := mathValue(s); ok {
		// A math function is clamped to a finite number, NaN to 0.
		v := d.V
		switch {
		case math.IsNaN(v):
			v = 0
		case math.IsInf(v, 0):
			v = math.Copysign(math.MaxFloat64, v)
		}
		return v, d.Unit == ""
	}
	n, unit, ok := splitNumber(s)
	return n, ok && unit == ""
}

// Integer parses an integer; a math function is rounded to one.
func Integer(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if d, ok := mathValue(s); ok {
		if d.Unit != "" {
			return 0, false
		}
		return int(max(math.MinInt32, min(math.MaxInt32, math.Floor(d.V+0.5)))), true
	}
	n, err := strconv.Atoi(strings.TrimPrefix(s, "+"))
	return n, err == nil
}

// DescriptorInteger parses an integer in a descriptor of an at-rule,
// where the font-relative units of a math function take the initial
// font: 1em is 16px.
func DescriptorInteger(s string) (int, bool) {
	s = strings.TrimSpace(s)
	name, _, ok := Func(s)
	if !ok || !IsMathFunc(name) {
		return Integer(s)
	}
	d, ok := EvalMath(s, initialFontUnits)
	if !ok || d.Unit != "" {
		return 0, false
	}
	if math.IsNaN(d.V) {
		d.V = 0
	}
	return int(max(math.MinInt32, min(math.MaxInt32, math.Floor(d.V+0.5)))), true
}

// initialFontUnits resolves a length in a font-relative unit against the
// initial font of 16px, for EvalMath.
func initialFontUnits(s string) (Dim, bool) {
	n, unit, ok := splitNumber(s)
	if !ok {
		return Dim{}, false
	}
	f, ok := map[string]float64{"em": 16, "rem": 16, "ex": 8, "rex": 8, "ch": 8, "rch": 8,
		"cap": 11.2, "rcap": 11.2, "ic": 16, "ric": 16, "lh": 19.2, "rlh": 19.2}[strings.ToLower(unit)]
	if !ok {
		return Dim{}, false
	}
	return Dim{n * f, "px"}, true
}

// mathValue evaluates s when it is a math function such as calc().
func mathValue(s string) (Dim, bool) {
	name, _, ok := Func(s)
	if !ok || !IsMathFunc(name) {
		return Dim{}, false
	}
	d, ok := EvalMath(s, nil)
	if !ok {
		return Dim{Unit: "invalid"}, true
	}
	if math.IsNaN(d.V) {
		d.V = 0
	}
	return d, true
}

// Percent parses "50%" as 0.5, or a plain number as itself.
func Percent(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if d, ok := mathValue(s); ok {
		switch d.Unit {
		case "%":
			return d.V / 100, true
		case "":
			return d.V, true
		}
		return 0, false
	}
	n, unit, ok := splitNumber(s)
	if !ok {
		return 0, false
	}
	switch unit {
	case "%":
		return n / 100, true
	case "":
		return n, true
	}
	return 0, false
}

// orElse returns v, or else when v is 0.
func orElse(v, els float64) float64 {
	if v == 0 {
		return els
	}
	return v
}

// Scale returns the length with its pixels, not its percentages,
// multiplied by k.
func (l Length) Scale(k float64) Length {
	if l.Auto && l.Kw != KwFitContent {
		return l
	}
	if !l.HasArg() && l.Kw == KwFitContent {
		return l // the Px of a keyword marks it
	}
	l.Px *= k
	if l.expr != nil {
		f := l.expr.f
		l.expr = &lengthExpr{func(base float64) float64 { return k * f(base/k) }}
	}
	return l
}

// Lerp interpolates between two lengths, ok when that is possible: both
// are lengths or percentages, or they are the same keyword.
func Lerp(a, b Length, f float64) (l Length, ok bool) {
	if a.Auto || b.Auto || a.Kw != b.Kw || a.sz != nil || b.sz != nil {
		same := a.Auto == b.Auto && a.Kw == b.Kw && a.Px == b.Px && a.Pct == b.Pct && a.sz == b.sz
		return a, same
	}
	l = Length{Px: a.Px + (b.Px-a.Px)*f, Pct: a.Pct + (b.Pct-a.Pct)*f, hasPct: a.hasPct || b.hasPct, Kw: a.Kw}
	if a.expr != nil || b.expr != nil {
		g := func(base float64) float64 {
			p := a.Resolve(base)
			return p + (b.Resolve(base)-p)*f
		}
		l.Px, l.expr = g(0), &lengthExpr{g}
		l.Pct = g(100) - l.Px
	}
	return l, true
}
