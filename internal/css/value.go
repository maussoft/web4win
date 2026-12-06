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
	name, args, ok := Func(s)
	if !ok || name != "url" {
		return ""
	}
	return Unquote(strings.TrimSpace(args))
}

// Length is a length that may depend on a percentage base: Px + Pct% of the
// base. calc() with sums of lengths and percentages fits in it too.
type Length struct {
	Px, Pct float64
	Auto    bool // also "none" for max-width and the like
}

// Auto is the length "auto".
var Auto = Length{Auto: true}

// Px returns a length in pixels.
func Px(v float64) Length { return Length{Px: v} }

// Pct returns a percentage.
func Pct(v float64) Length { return Length{Pct: v} }

// Resolve returns the length in pixels for a percentage base.
func (l Length) Resolve(base float64) float64 {
	if l.Auto {
		return 0
	}
	if l.Pct == 0 {
		return l.Px
	}
	return l.Px + l.Pct*base/100
}

// IsPct tells that the length depends on its base.
func (l Length) IsPct() bool { return !l.Auto && l.Pct != 0 }

// IsZero reports whether l is 0 (auto is not).
func (l Length) IsZero() bool { return !l.Auto && l.Pct == 0 && l.Px == 0 }

// Units are the sizes used to turn relative lengths into pixels.
type Units struct {
	Em, Rem, Ex   float64
	Ch            float64 // the width of "0"; 0 means half an em
	VW, VH        float64 // the viewport, in pixels
	PctIsEm       bool    // for font-size, where % is of the parent font size
	AllowUnitless bool    // a plain number is pixels (quirks, HTML attributes)
	// Scale is the number of device pixels per CSS pixel (zoom and DPI),
	// applied to absolute units. 0 means 1.
	Scale float64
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
		switch name {
		case "calc", "-webkit-calc", "-moz-calc":
			return parseCalc(args, u)
		case "min", "max", "clamp":
			// Without a base, pick the pixel part of the arguments.
			var vals []Length
			for _, a := range SplitTop(args, ',') {
				l, ok := ParseLength(a, u)
				if !ok {
					return Length{}, false
				}
				vals = append(vals, l)
			}
			if len(vals) == 0 {
				return Length{}, false
			}
			switch name {
			case "clamp":
				if len(vals) != 3 {
					return Length{}, false
				}
				return vals[1], true
			case "min":
				best := vals[0]
				for _, v := range vals[1:] {
					if v.Pct == 0 && best.Pct == 0 && v.Px < best.Px || best.Pct != 0 && v.Pct == 0 {
						best = v
					}
				}
				return best, true
			default:
				best := vals[0]
				for _, v := range vals[1:] {
					if v.Pct == 0 && best.Pct == 0 && v.Px > best.Px {
						best = v
					}
				}
				return best, true
			}
		}
		return Length{}, false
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
		if u.Ch > 0 {
			return Px(num * u.Ch), true
		}
		return Px(num * u.Em * 0.5), true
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
	case "vmax":
		return Px(num * max(u.VW, u.VH) / 100), true
	case "svh", "lvh", "dvh":
		return Px(num * u.VH / 100), true
	case "svw", "lvw", "dvw":
		return Px(num * u.VW / 100), true
	case "":
		if u.AllowUnitless {
			return Px(num * sc), true
		}
	}
	return Length{}, false
}

// parseCalc handles sums and differences of lengths, and products and
// quotients with plain numbers.
func parseCalc(s string, u Units) (Length, bool) {
	toks := calcTokens(s)
	pos := 0
	var expr func() (Length, bool, bool)
	var term func() (Length, bool, bool)
	var factor func() (Length, bool, bool) // value, isNumber, ok
	factor = func() (Length, bool, bool) {
		if pos >= len(toks) {
			return Length{}, false, false
		}
		t := toks[pos]
		pos++
		if t == "(" {
			v, isNum, ok := expr()
			if !ok || pos >= len(toks) || toks[pos] != ")" {
				return Length{}, false, false
			}
			pos++
			return v, isNum, true
		}
		if strings.HasPrefix(t, "calc(") || strings.HasPrefix(t, "var(") || strings.HasPrefix(t, "min(") || strings.HasPrefix(t, "max(") || strings.HasPrefix(t, "clamp(") {
			l, ok := ParseLength(t, u)
			return l, false, ok
		}
		if n, err := strconv.ParseFloat(t, 64); err == nil {
			return Length{Px: n}, true, true
		}
		l, ok := ParseLength(t, Units{Em: u.Em, Rem: u.Rem, Ex: u.Ex, VW: u.VW, VH: u.VH, PctIsEm: u.PctIsEm, Scale: u.Scale})
		return l, false, ok
	}
	term = func() (Length, bool, bool) {
		v, isNum, ok := factor()
		for ok && pos < len(toks) && (toks[pos] == "*" || toks[pos] == "/") {
			op := toks[pos]
			pos++
			w, wNum, ok2 := factor()
			if !ok2 {
				return Length{}, false, false
			}
			switch {
			case op == "*" && wNum:
				v = Length{Px: v.Px * w.Px, Pct: v.Pct * w.Px}
			case op == "*" && isNum:
				v, isNum = Length{Px: w.Px * v.Px, Pct: w.Pct * v.Px}, false
			case op == "/" && wNum && w.Px != 0:
				v = Length{Px: v.Px / w.Px, Pct: v.Pct / w.Px}
			default:
				return Length{}, false, false
			}
		}
		return v, isNum, ok
	}
	expr = func() (Length, bool, bool) {
		v, isNum, ok := term()
		for ok && pos < len(toks) && (toks[pos] == "+" || toks[pos] == "-") {
			op := toks[pos]
			pos++
			w, _, ok2 := term()
			if !ok2 {
				return Length{}, false, false
			}
			if op == "+" {
				v = Length{Px: v.Px + w.Px, Pct: v.Pct + w.Pct}
			} else {
				v = Length{Px: v.Px - w.Px, Pct: v.Pct - w.Pct}
			}
		}
		return v, isNum, ok
	}
	v, _, ok := expr()
	if !ok || pos != len(toks) {
		return Length{}, false
	}
	return v, true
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

// Number parses a plain number.
func Number(s string) (float64, bool) {
	n, unit, ok := splitNumber(strings.TrimSpace(s))
	return n, ok && unit == ""
}

// Percent parses "50%" as 0.5, or a plain number as itself.
func Percent(s string) (float64, bool) {
	n, unit, ok := splitNumber(strings.TrimSpace(s))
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
