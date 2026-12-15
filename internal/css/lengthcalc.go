package css

import (
	"math"
	"strings"
)

// calcLen is a value inside a math function of lengths: a number when
// num, else a length of px plus pct% of the base. f, when set, gives the
// value for a base instead, for math that is not linear in the base, such
// as min(10px, 50%).
type calcLen struct {
	px, pct float64
	num     bool
	f       func(base float64) float64
	hasPct  bool // a percentage is in it, even when it cancels out
}

func (v calcLen) at(base float64) float64 {
	if v.f != nil {
		return v.f(base)
	}
	return v.px + v.pct*base/100
}

// maxLength is the largest length, which infinity is clamped to.
const maxLength = 33554428

func finite(v float64) float64 {
	switch {
	case math.IsNaN(v):
		return 0
	case v > maxLength:
		return maxLength
	case v < -maxLength:
		return -maxLength
	}
	return v
}

func (v calcLen) length() Length {
	if v.f == nil {
		return Length{Px: finite(v.px), Pct: finite(v.pct), hasPct: v.hasPct}
	}
	f := v.f
	g := func(base float64) float64 { return finite(f(base)) }
	a, b := g(0), g(100)
	return Length{Px: a, Pct: b - a, expr: &lengthExpr{g}, hasPct: v.hasPct}
}

func anyPct(vs []calcLen) bool {
	for _, v := range vs {
		if v.hasPct {
			return true
		}
	}
	return false
}

// nonlinear combines values whose result is not linear in the base.
func nonlinear(num bool, args []calcLen, g func([]float64) float64) calcLen {
	return calcLen{num: num, hasPct: anyPct(args), f: func(base float64) float64 {
		vals := make([]float64, len(args))
		for i, a := range args {
			vals[i] = a.at(base)
		}
		return g(vals)
	}}
}

// evalLength evaluates a math function, such as calc() or min(), of
// lengths, percentages and numbers.
func evalLength(name, args string, u Units) (calcLen, bool) {
	if name == "calc" || name == "-webkit-calc" || name == "-moz-calc" {
		return evalLengthSum(args, u)
	}
	if name == "sin" || name == "cos" || name == "tan" {
		// Of an angle: a number in a length.
		if d, ok := EvalMath(name+"("+args+")", nil); ok && d.Unit == "" {
			return calcLen{px: d.V, num: true}, true
		}
	}
	raw := SplitTop(args, ',')
	strategy := "nearest"
	if name == "round" && len(raw) > 0 {
		switch k := strings.ToLower(strings.TrimSpace(raw[0])); k {
		case "nearest", "up", "down", "to-zero":
			strategy, raw = k, raw[1:]
		}
	}
	var vals []calcLen
	nums := 0
	for _, a := range raw {
		v, ok := evalLengthSum(a, u)
		if !ok {
			return calcLen{}, false
		}
		if v.num {
			nums++
		}
		vals = append(vals, v)
	}
	if len(vals) == 0 {
		return calcLen{}, false
	}
	if nums != 0 && nums != len(vals) {
		return calcLen{}, false // numbers and lengths do not mix here
	}
	linearPx := true
	for _, v := range vals {
		linearPx = linearPx && v.f == nil && v.pct == 0
	}
	unit := "px"
	if nums > 0 {
		unit = ""
	}
	apply := func(xs []float64) (float64, string, bool) {
		ds := make([]Dim, len(xs))
		for i, x := range xs {
			ds[i] = Dim{x, unit}
		}
		r, ok := applyFunc(name, strategy, ds)
		return r.V, r.Unit, ok
	}
	// Check the types once, with the values for a base of 100.
	probe := make([]float64, len(vals))
	for i, v := range vals {
		probe[i] = v.at(100)
	}
	_, ru, ok := apply(probe)
	if !ok || ru != "px" && ru != "" {
		return calcLen{}, false
	}
	isNum := ru == ""
	switch {
	case linearPx:
		xs := make([]float64, len(vals))
		for i, v := range vals {
			xs[i] = v.px
		}
		r, _, _ := apply(xs)
		return calcLen{px: r, num: isNum, hasPct: anyPct(vals)}, true
	}
	return nonlinear(isNum, vals, func(xs []float64) float64 {
		r, _, _ := apply(xs)
		return r
	}), true
}

// evalLengthSum evaluates the expression in calc().
func evalLengthSum(s string, u Units) (calcLen, bool) {
	toks := calcTokens(strings.TrimSpace(s))
	if len(toks) == 0 {
		return calcLen{}, false
	}
	nu := u
	nu.AllowUnitless = false
	pos := 0
	var sum, factor func() (calcLen, bool)
	factor = func() (calcLen, bool) {
		if pos >= len(toks) {
			return calcLen{}, false
		}
		t := toks[pos]
		pos++
		switch t {
		case "(":
			v, ok := sum()
			if !ok || pos >= len(toks) || toks[pos] != ")" {
				return calcLen{}, false
			}
			pos++
			return v, true
		case "-", "+":
			v, ok := factor()
			if t == "-" {
				v = scale(v, -1)
			}
			return v, ok
		}
		if name, args, ok := Func(t); ok {
			if !IsMathFunc(name) {
				return calcLen{}, false
			}
			return evalLength(name, args, u)
		}
		if n, unit, ok := splitNumber(t); ok && unit == "" {
			return calcLen{px: n, num: true}, true
		}
		if u.sizeSet && strings.EqualFold(t, "size") {
			return calcLen{px: u.size}, true
		}
		if d, ok := mathConst(strings.ToLower(t)); ok {
			return calcLen{px: d.V, num: true}, true
		}
		if strings.HasPrefix(t, "-") {
			if d, ok := mathConst(strings.ToLower(t[1:])); ok {
				return calcLen{px: -d.V, num: true}, true
			}
		}
		l, ok := ParseLength(t, nu)
		if !ok || l.Auto {
			return calcLen{}, false
		}
		return calcLen{px: l.Px, pct: l.Pct, hasPct: l.IsPct() || strings.HasSuffix(t, "%") && !u.PctIsEm}, true
	}
	product := func() (calcLen, bool) {
		v, ok := factor()
		for ok && pos < len(toks) && (toks[pos] == "*" || toks[pos] == "/") {
			op := toks[pos]
			pos++
			w, ok2 := factor()
			if !ok2 {
				return calcLen{}, false
			}
			switch {
			case op == "*" && (v.num || w.num):
				if !v.num {
					v, w = w, v
				}
				// v is a number now.
				if v.f == nil {
					v = scale(w, v.px)
				} else {
					v = nonlinear(w.num, []calcLen{v, w}, func(x []float64) float64 { return x[0] * x[1] })
				}
			case op == "/" && w.num:
				if w.f == nil {
					v = scale(v, 1/w.px)
				} else {
					v = nonlinear(v.num, []calcLen{v, w}, func(x []float64) float64 { return x[0] / x[1] })
				}
			case op == "/" && !v.num:
				// A length over a length is a number.
				if v.f == nil && w.f == nil && v.pct == 0 && w.pct == 0 {
					v = calcLen{px: v.px / w.px, num: true}
				} else {
					v = nonlinear(true, []calcLen{v, w}, func(x []float64) float64 { return x[0] / x[1] })
				}
			default:
				return calcLen{}, false
			}
		}
		return v, ok
	}
	sum = func() (calcLen, bool) {
		v, ok := product()
		for ok && pos < len(toks) && (toks[pos] == "+" || toks[pos] == "-") {
			op := toks[pos]
			pos++
			w, ok2 := product()
			if !ok2 || w.num != v.num {
				return calcLen{}, false
			}
			if op == "-" {
				w = scale(w, -1)
			}
			if v.f == nil && w.f == nil {
				v = calcLen{px: v.px + w.px, pct: v.pct + w.pct, num: v.num, hasPct: v.hasPct || w.hasPct}
			} else {
				v = nonlinear(v.num, []calcLen{v, w}, func(x []float64) float64 { return x[0] + x[1] })
			}
		}
		return v, ok
	}
	v, ok := sum()
	if !ok || pos != len(toks) {
		return calcLen{}, false
	}
	return v, true
}

func scale(v calcLen, k float64) calcLen {
	if v.f != nil {
		f := v.f
		return calcLen{num: v.num, hasPct: v.hasPct, f: func(base float64) float64 { return f(base) * k }}
	}
	return calcLen{px: v.px * k, pct: v.pct * k, num: v.num, hasPct: v.hasPct}
}
