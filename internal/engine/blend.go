package engine

import "math"

// BlendModes are the values of <blend-mode>.
var BlendModes = map[string]bool{
	"normal": true, "multiply": true, "screen": true, "overlay": true, "darken": true,
	"lighten": true, "color-dodge": true, "color-burn": true, "hard-light": true,
	"soft-light": true, "difference": true, "exclusion": true, "hue": true,
	"saturation": true, "color": true, "luminosity": true,
}

// Blend returns the blend of the source colour cs with the backdrop
// cb, both not premultiplied and in [0, 1], in a blend mode of
// BlendModes, as Compositing and Blending Level 1 defines them.
func Blend(mode string, cb, cs [3]float64) [3]float64 {
	var out [3]float64
	sep := func(f func(b, s float64) float64) [3]float64 {
		for i := range out {
			out[i] = f(cb[i], cs[i])
		}
		return out
	}
	multiply := func(b, s float64) float64 { return b * s }
	screen := func(b, s float64) float64 { return b + s - b*s }
	hardLight := func(b, s float64) float64 {
		if s <= 0.5 {
			return multiply(b, 2*s)
		}
		return screen(b, 2*s-1)
	}
	switch mode {
	case "multiply":
		return sep(multiply)
	case "screen":
		return sep(screen)
	case "overlay":
		return sep(func(b, s float64) float64 { return hardLight(s, b) })
	case "darken":
		return sep(math.Min)
	case "lighten":
		return sep(math.Max)
	case "color-dodge":
		return sep(func(b, s float64) float64 {
			switch {
			case b == 0:
				return 0
			case s >= 1:
				return 1
			}
			return min(1, b/(1-s))
		})
	case "color-burn":
		return sep(func(b, s float64) float64 {
			switch {
			case b >= 1:
				return 1
			case s <= 0:
				return 0
			}
			return 1 - min(1, (1-b)/s)
		})
	case "hard-light":
		return sep(hardLight)
	case "soft-light":
		return sep(func(b, s float64) float64 {
			if s <= 0.5 {
				return b - (1-2*s)*b*(1-b)
			}
			d := math.Sqrt(b)
			if b <= 0.25 {
				d = ((16*b-12)*b + 4) * b
			}
			return b + (2*s-1)*(d-b)
		})
	case "difference":
		return sep(func(b, s float64) float64 { return math.Abs(b - s) })
	case "exclusion":
		return sep(func(b, s float64) float64 { return b + s - 2*b*s })
	case "hue":
		return setLum(setSat(cs, sat(cb)), lum(cb))
	case "saturation":
		return setLum(setSat(cb, sat(cs)), lum(cb))
	case "color":
		return setLum(cs, lum(cb))
	case "luminosity":
		return setLum(cb, lum(cs))
	}
	return cs
}

func lum(c [3]float64) float64 { return 0.3*c[0] + 0.59*c[1] + 0.11*c[2] }

func clipColor(c [3]float64) [3]float64 {
	l := lum(c)
	n, x := min(c[0], c[1], c[2]), max(c[0], c[1], c[2])
	for i := range c {
		if n < 0 {
			c[i] = l + (c[i]-l)*l/(l-n)
		}
		if x > 1 {
			c[i] = l + (c[i]-l)*(1-l)/(x-l)
		}
	}
	return c
}

func setLum(c [3]float64, l float64) [3]float64 {
	d := l - lum(c)
	return clipColor([3]float64{c[0] + d, c[1] + d, c[2] + d})
}

func sat(c [3]float64) float64 { return max(c[0], c[1], c[2]) - min(c[0], c[1], c[2]) }

func setSat(c [3]float64, s float64) [3]float64 {
	// The largest component becomes s, the smallest 0, and the middle
	// one keeps its place between them.
	lo, mid, hi := 0, 1, 2
	if c[lo] > c[mid] {
		lo, mid = mid, lo
	}
	if c[mid] > c[hi] {
		mid, hi = hi, mid
	}
	if c[lo] > c[mid] {
		lo, mid = mid, lo
	}
	var out [3]float64
	if c[hi] > c[lo] {
		out[mid] = (c[mid] - c[lo]) * s / (c[hi] - c[lo])
		out[hi] = s
	}
	return out
}
