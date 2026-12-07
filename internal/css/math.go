package css

import (
	"math"
	"strings"
)

// A Dim is a number with its kind of unit: "" for a plain number, "%",
// "deg" for angles, "px" for lengths, "s" for times, "dppx" for
// resolutions. Units of the same kind are converted to the canonical one.
type Dim struct {
	V    float64
	Unit string
}

// angleUnits and the other tables convert a unit to the canonical one.
var dimUnits = map[string]Dim{
	"deg": {1, "deg"}, "rad": {180 / math.Pi, "deg"}, "grad": {0.9, "deg"}, "turn": {360, "deg"},
	"s": {1, "s"}, "ms": {0.001, "s"},
	"dppx": {1, "dppx"}, "x": {1, "dppx"}, "dpi": {1.0 / 96, "dppx"}, "dpcm": {2.54 / 96, "dppx"},
	"px": {1, "px"}, "in": {96, "px"}, "cm": {96 / 2.54, "px"}, "mm": {96 / 25.4, "px"},
	"q": {96 / 101.6, "px"}, "pt": {96.0 / 72, "px"}, "pc": {16, "px"},
}

// ParseDim parses a number with a unit, converted to the canonical unit
// of its kind. Units it does not know (such as em) are not ok.
func ParseDim(s string) (Dim, bool) {
	n, unit, ok := splitNumber(s)
	if !ok {
		return Dim{}, false
	}
	unit = strings.ToLower(unit)
	if unit == "" || unit == "%" {
		return Dim{n, unit}, true
	}
	if d, ok := dimUnits[unit]; ok {
		return Dim{n * d.V, d.Unit}, true
	}
	return Dim{}, false
}

// IsMathFunc tells that name is one of the math functions of CSS Values.
func IsMathFunc(name string) bool {
	switch name {
	case "calc", "-webkit-calc", "-moz-calc", "min", "max", "clamp", "round", "mod", "rem",
		"sin", "cos", "tan", "asin", "acos", "atan", "atan2", "pow", "sqrt", "hypot",
		"log", "exp", "abs", "sign":
		return true
	}
	return false
}

// EvalMath evaluates a value that may be a number, a dimension or a math
// function such as calc(). idents resolves the keywords that may stand
// for numbers, such as the channels of relative colours; it may be nil.
func EvalMath(s string, idents func(string) (Dim, bool)) (Dim, bool) {
	s = strings.TrimSpace(s)
	if name, args, ok := Func(s); ok {
		if !IsMathFunc(name) {
			return Dim{}, false
		}
		return evalFunc(name, args, idents)
	}
	if d, ok := ParseDim(s); ok {
		return d, true
	}
	return evalIdent(strings.ToLower(s), idents)
}

func evalIdent(s string, idents func(string) (Dim, bool)) (Dim, bool) {
	if idents != nil {
		if d, ok := idents(s); ok {
			return d, true
		}
	}
	return Dim{}, false
}

// mathConst gives the constants of calc(), which are only allowed inside
// a math function.
func mathConst(s string) (Dim, bool) {
	switch s {
	case "pi":
		return Dim{math.Pi, ""}, true
	case "e":
		return Dim{math.E, ""}, true
	case "infinity":
		return Dim{math.Inf(1), ""}, true
	case "-infinity":
		return Dim{math.Inf(-1), ""}, true
	case "nan":
		return Dim{math.NaN(), ""}, true
	}
	return Dim{}, false
}

func evalFunc(name, args string, idents func(string) (Dim, bool)) (Dim, bool) {
	var parts []Dim
	if name != "calc" && name != "-webkit-calc" && name != "-moz-calc" {
		raw := SplitTop(args, ',')
		// round() may start with a rounding strategy.
		strategy := "nearest"
		if name == "round" && len(raw) > 0 {
			switch k := strings.ToLower(strings.TrimSpace(raw[0])); k {
			case "nearest", "up", "down", "to-zero":
				strategy, raw = k, raw[1:]
			}
		}
		for _, a := range raw {
			d, ok := evalSum(a, idents)
			if !ok {
				return Dim{}, false
			}
			parts = append(parts, d)
		}
		return applyFunc(name, strategy, parts)
	}
	return evalSum(args, idents)
}

// sameKind tells that all the arguments have the same unit, which the
// comparison functions need.
func sameKind(ds []Dim) bool {
	for _, d := range ds[1:] {
		if d.Unit != ds[0].Unit {
			return false
		}
	}
	return true
}

func applyFunc(name, strategy string, a []Dim) (Dim, bool) {
	if len(a) == 0 {
		return Dim{}, false
	}
	one := func(f func(float64) float64) (Dim, bool) {
		if len(a) != 1 {
			return Dim{}, false
		}
		return Dim{f(a[0].V), a[0].Unit}, true
	}
	// The trigonometric functions take numbers (radians) or angles.
	rad := func(d Dim) (float64, bool) {
		switch d.Unit {
		case "":
			return d.V, true
		case "deg":
			return d.V * math.Pi / 180, true
		}
		return 0, false
	}
	switch name {
	case "min", "max":
		if !sameKind(a) {
			return Dim{}, false
		}
		r := a[0]
		for _, d := range a[1:] {
			if math.IsNaN(d.V) || name == "min" && d.V < r.V || name == "max" && d.V > r.V {
				r = d
			}
		}
		return r, true
	case "clamp":
		if len(a) != 3 || !sameKind(a) {
			return Dim{}, false
		}
		return Dim{math.Max(a[0].V, math.Min(a[1].V, a[2].V)), a[0].Unit}, true
	case "abs":
		return one(math.Abs)
	case "sign":
		if len(a) != 1 {
			return Dim{}, false
		}
		v := a[0].V
		switch {
		case v > 0:
			v = 1
		case v < 0:
			v = -1
		}
		return Dim{v, ""}, true
	case "sqrt", "exp":
		if len(a) != 1 || a[0].Unit != "" {
			return Dim{}, false
		}
		if name == "sqrt" {
			return one(math.Sqrt)
		}
		return one(math.Exp)
	case "log":
		if len(a) > 2 || !sameKind(a) || a[0].Unit != "" {
			return Dim{}, false
		}
		v := math.Log(a[0].V)
		if len(a) == 2 {
			v /= math.Log(a[1].V)
		}
		return Dim{v, ""}, true
	case "pow":
		if len(a) != 2 || a[0].Unit != "" || a[1].Unit != "" {
			return Dim{}, false
		}
		return Dim{math.Pow(a[0].V, a[1].V), ""}, true
	case "hypot":
		if !sameKind(a) {
			return Dim{}, false
		}
		var s float64
		for _, d := range a {
			s += d.V * d.V
		}
		return Dim{math.Sqrt(s), a[0].Unit}, true
	case "sin", "cos", "tan":
		if len(a) != 1 {
			return Dim{}, false
		}
		r, ok := rad(a[0])
		if !ok {
			return Dim{}, false
		}
		f := map[string]func(float64) float64{"sin": math.Sin, "cos": math.Cos, "tan": math.Tan}[name]
		return Dim{f(r), ""}, true
	case "asin", "acos", "atan":
		if len(a) != 1 || a[0].Unit != "" {
			return Dim{}, false
		}
		f := map[string]func(float64) float64{"asin": math.Asin, "acos": math.Acos, "atan": math.Atan}[name]
		return Dim{f(a[0].V) * 180 / math.Pi, "deg"}, true
	case "atan2":
		if len(a) != 2 || !sameKind(a) {
			return Dim{}, false
		}
		return Dim{math.Atan2(a[0].V, a[1].V) * 180 / math.Pi, "deg"}, true
	case "mod", "rem":
		if len(a) != 2 || !sameKind(a) {
			return Dim{}, false
		}
		x, y := a[0].V, a[1].V
		if y == 0 || math.IsInf(x, 0) {
			return Dim{math.NaN(), a[0].Unit}, true
		}
		r := math.Mod(x, y)
		if name == "mod" && r != 0 && (r < 0) != (y < 0) {
			if math.IsInf(y, 0) {
				return Dim{math.NaN(), a[0].Unit}, true
			}
			r += y
		}
		return Dim{r, a[0].Unit}, true
	case "round":
		if len(a) == 1 {
			if a[0].Unit != "" {
				return Dim{}, false
			}
			a = append(a, Dim{1, ""})
		}
		if len(a) != 2 || !sameKind(a) {
			return Dim{}, false
		}
		x, y := a[0].V, math.Abs(a[1].V)
		if y == 0 {
			return Dim{math.NaN(), a[0].Unit}, true
		}
		if math.IsInf(y, 0) {
			switch {
			case math.IsInf(x, 0):
				return Dim{math.NaN(), a[0].Unit}, true
			case strategy == "up" && x > 0:
				return Dim{math.Inf(1), a[0].Unit}, true
			case strategy == "down" && x < 0:
				return Dim{math.Inf(-1), a[0].Unit}, true
			}
			return Dim{math.Copysign(0, x), a[0].Unit}, true
		}
		var v float64
		switch strategy {
		case "up":
			v = math.Ceil(x/y) * y
		case "down":
			v = math.Floor(x/y) * y
		case "to-zero":
			v = math.Trunc(x/y) * y
		default:
			v = math.Floor(x/y+0.5) * y
		}
		return Dim{v, a[0].Unit}, true
	}
	return Dim{}, false
}

// evalSum evaluates a calc sum: products and quotients joined by + and -.
func evalSum(s string, idents func(string) (Dim, bool)) (Dim, bool) {
	toks := calcTokens(strings.TrimSpace(s))
	if len(toks) == 0 {
		return Dim{}, false
	}
	pos := 0
	var sum func() (Dim, bool)
	var factor func() (Dim, bool)
	factor = func() (Dim, bool) {
		if pos >= len(toks) {
			return Dim{}, false
		}
		t := toks[pos]
		pos++
		if t == "-" || t == "+" { // a sign before a name or a function
			v, ok := factor()
			if t == "-" {
				v.V = -v.V
			}
			return v, ok
		}
		if t == "(" {
			v, ok := sum()
			if !ok || pos >= len(toks) || toks[pos] != ")" {
				return Dim{}, false
			}
			pos++
			return v, true
		}
		if name, args, ok := Func(t); ok {
			if !IsMathFunc(name) {
				return Dim{}, false
			}
			return evalFunc(name, args, idents)
		}
		if d, ok := ParseDim(t); ok {
			return d, true
		}
		lt := strings.ToLower(t)
		if d, ok := mathConst(lt); ok {
			return d, true
		}
		neg := false
		if strings.HasPrefix(lt, "-") {
			neg, lt = true, lt[1:]
		}
		if d, ok := evalIdent(lt, idents); ok {
			if neg {
				d.V = -d.V
			}
			return d, true
		}
		if d, ok := mathConst(lt); ok && neg {
			d.V = -d.V
			return d, true
		}
		return Dim{}, false
	}
	product := func() (Dim, bool) {
		v, ok := factor()
		for ok && pos < len(toks) && (toks[pos] == "*" || toks[pos] == "/") {
			op := toks[pos]
			pos++
			w, ok2 := factor()
			if !ok2 {
				return Dim{}, false
			}
			switch {
			case op == "*" && w.Unit == "":
				v.V *= w.V
			case op == "*" && v.Unit == "":
				v = Dim{v.V * w.V, w.Unit}
			case op == "/" && w.Unit == "":
				v.V /= w.V
			case op == "/" && w.Unit == v.Unit:
				v = Dim{v.V / w.V, ""}
			default:
				return Dim{}, false
			}
		}
		return v, ok
	}
	sum = func() (Dim, bool) {
		v, ok := product()
		for ok && pos < len(toks) && (toks[pos] == "+" || toks[pos] == "-") {
			op := toks[pos]
			pos++
			w, ok2 := product()
			if !ok2 || w.Unit != v.Unit {
				return Dim{}, false
			}
			if op == "+" {
				v.V += w.V
			} else {
				v.V -= w.V
			}
		}
		return v, ok
	}
	v, ok := sum()
	if !ok || pos != len(toks) {
		return Dim{}, false
	}
	return v, true
}
