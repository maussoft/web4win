package css

import "strings"

// calc-size() of CSS Values 5: calc-size(<basis>, <calc-sum>), where the
// keyword size in the sum is the size that the basis gives.

// sizeCalc is the calculation of calc-size(): the size for the size of
// the basis and a percentage base.
type sizeCalc struct {
	f func(size, base float64) float64
}

// CalcSize tells that the length is calc-size() with a basis that is a
// sizing keyword or auto, whose size the layout finds; see OfSize.
func (l Length) CalcSize() bool { return l.sz != nil }

// OfSize returns the size that calc-size() makes of the size of its basis,
// with base for percentages. Without calc-size() it is size.
func (l Length) OfSize(size, base float64) float64 {
	if l.sz == nil {
		return size
	}
	return finite(l.sz.f(size, base))
}

// SplitCalcSize tells that s is calc-size(), and returns its arguments.
func SplitCalcSize(s string) (basis, sum string, ok bool) {
	name, args, isFn := Func(strings.TrimSpace(s))
	if !isFn || name != "calc-size" {
		return "", "", false
	}
	parts := SplitTop(args, ',')
	if len(parts) != 2 {
		return "", "", false
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), true
}

// CalcSizeSum parses the calculation of calc-size(). With noSize, for the
// basis any, the keyword size is not valid in it. f gives its value for
// the size of the basis and a percentage base.
func CalcSizeSum(s string, u Units, noSize bool) (f func(size, base float64) float64, ok bool) {
	u.size, u.sizeSet = 0, !noSize
	v, ok := evalLengthSum(s, u)
	if !ok || v.num {
		return nil, false
	}
	return func(size, base float64) float64 {
		w := u
		w.size = size
		v, _ := evalLengthSum(s, w)
		return v.at(base)
	}, true
}

// WithCalcSize returns calc-size() with the basis b and the calculation f.
// When b is a length or a percentage, so is the result. Else b is a sizing
// keyword or auto, which the layout resolves and passes through f, see
// OfSize.
func WithCalcSize(b Length, f func(size, base float64) float64) Length {
	if b.Auto {
		if b.sz != nil {
			inner, outer := b.sz.f, f
			f = func(size, base float64) float64 { return outer(inner(size, base), base) }
		}
		b.sz = &sizeCalc{f}
		return b
	}
	g := func(base float64) float64 { return finite(f(b.Resolve(base), base)) }
	lo, hi := g(0), g(100)
	return Length{Px: lo, Pct: hi - lo, expr: &lengthExpr{g}, hasPct: b.IsPct() || hi != lo}
}
