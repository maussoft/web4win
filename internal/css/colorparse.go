package css

import (
	"math"
	"strings"
)

// ParseColor parses a colour value. currentColor is returned as ok with
// cur set, the caller substitutes the colour property. cur is also set for
// colours computed from currentColor, as in color-mix(currentColor 50%,
// red), which the caller resolves with ParseColorWith.
func ParseColor(s string) (c Color, cur bool, ok bool) {
	var p colorParser
	c, ok = p.color(s)
	return c, p.usedCur, ok
}

// ParseColorWith parses a colour value with cur as currentColor.
func ParseColorWith(s string, cur Color) (Color, bool) {
	p := colorParser{cur: cur}
	return p.color(s)
}

// colorVal is a colour in one of the colour spaces, before it is mapped
// to sRGB. none marks the missing channels, and alpha (none[3]).
type colorVal struct {
	space string
	c     [3]float64
	a     float64
	none  [4]bool
	// legacy tells that the colour is one of the legacy sRGB forms:
	// a hex or named colour, or rgb(), hsl() or hwb() without missing
	// channels, which gradients mix in sRGB.
	legacy bool
}

type colorParser struct {
	cur     Color
	usedCur bool
}

func (p *colorParser) color(s string) (Color, bool) {
	v, ok := p.parse(s)
	if !ok {
		return Color{}, false
	}
	return v.rgba(), true
}

// rgba maps the colour into sRGB, with missing channels as 0.
func (v colorVal) rgba() Color {
	c := v.c
	for i := range 3 {
		if v.none[i] {
			c[i] = 0
		}
	}
	a := v.a
	if v.none[3] {
		a = 0
	}
	rgb := toSRGB(v.space, c)
	return Color{clamp8(rgb[0] * 255), clamp8(rgb[1] * 255), clamp8(rgb[2] * 255), clamp8(a * 255)}
}

func srgbVal(c Color) colorVal {
	return colorVal{space: "srgb", c: [3]float64{float64(c.R) / 255, float64(c.G) / 255, float64(c.B) / 255}, a: float64(c.A) / 255, legacy: true}
}

// deprecatedColors are the system colours that CSS Color 4 makes the same
// as others.
var deprecatedColors = map[string]string{
	"activeborder": "buttonborder", "activecaption": "canvas", "appworkspace": "canvas",
	"background": "canvas", "buttonhighlight": "buttonface", "buttonshadow": "buttonface",
	"captiontext": "canvastext", "inactiveborder": "buttonborder", "inactivecaption": "canvas",
	"inactivecaptiontext": "graytext", "infobackground": "canvas", "infotext": "canvastext",
	"menu": "canvas", "menutext": "canvastext", "scrollbar": "canvas",
	"threeddarkshadow": "buttonborder", "threedface": "buttonface", "threedhighlight": "buttonborder",
	"threedlightshadow": "buttonborder", "threedshadow": "buttonborder", "window": "canvas",
	"windowframe": "buttonborder", "windowtext": "canvastext",
}

func (p *colorParser) parse(s string) (colorVal, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	switch s {
	case "currentcolor":
		p.usedCur = true
		return srgbVal(p.cur), true
	case "transparent":
		return colorVal{space: "srgb", legacy: true}, true
	}
	if strings.HasPrefix(s, "#") {
		c, ok := parseHex(s[1:])
		return srgbVal(c), ok
	}
	if v, found := namedColors[s]; found {
		return srgbVal(Color{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}), true
	}
	if d, found := deprecatedColors[s]; found {
		s = d
	}
	if v, found := systemColors[s]; found {
		return srgbVal(Color{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}), true
	}
	name, args, isFunc := Func(s)
	if !isFunc {
		return colorVal{}, false
	}
	switch name {
	case "light-dark":
		// Pages are always shown in the light scheme.
		if parts := SplitTop(args, ','); len(parts) == 2 {
			if _, ok := p.parse(parts[1]); !ok {
				return colorVal{}, false
			}
			return p.parse(parts[0])
		}
	case "color-mix":
		return p.mix(args)
	case "contrast-color":
		v, ok := p.parse(args)
		if !ok {
			return colorVal{}, false
		}
		// White or black, whichever contrasts more (as WCAG 2.1 counts).
		c := v.rgba()
		lum := 0.0
		for i, ch := range []uint8{c.R, c.G, c.B} {
			lum += srgbToXYZ[1][i] * srgbLinear(float64(ch)/255)
		}
		if 1.05/(lum+0.05) >= (lum+0.05)/0.05 {
			return colorVal{space: "srgb", c: [3]float64{1, 1, 1}, a: 1, legacy: true}, true
		}
		return colorVal{space: "srgb", a: 1, legacy: true}, true
	case "rgb", "rgba", "hsl", "hsla", "hwb", "lab", "lch", "oklab", "oklch", "color":
		return p.fn(name, args)
	}
	return colorVal{}, false
}

// channelScale gives, for each channel of a space, the value of 1% and
// of the number 1 in the channel as colorVal keeps it; a 0 percentage
// marks a hue.
func channelScale(space string) (pct, num [3]float64) {
	switch space {
	case "rgb": // rgb(), not color(srgb)
		return [3]float64{0.01, 0.01, 0.01}, [3]float64{1.0 / 255, 1.0 / 255, 1.0 / 255}
	case "hsl", "hwb":
		return [3]float64{0, 1, 1}, [3]float64{1, 1, 1}
	case "lab":
		return [3]float64{1, 1.25, 1.25}, [3]float64{1, 1, 1}
	case "lch":
		return [3]float64{1, 1.5, 0}, [3]float64{1, 1, 1}
	case "oklab":
		return [3]float64{0.01, 0.004, 0.004}, [3]float64{1, 1, 1}
	case "oklch":
		return [3]float64{0.01, 0.004, 0}, [3]float64{1, 1, 1}
	}
	return [3]float64{0.01, 0.01, 0.01}, [3]float64{1, 1, 1}
}

var channelNames = map[string][3]string{
	"srgb": {"r", "g", "b"}, "hsl": {"h", "s", "l"}, "hwb": {"h", "w", "b"},
	"lab": {"l", "a", "b"}, "lch": {"l", "c", "h"}, "oklab": {"l", "a", "b"}, "oklch": {"l", "c", "h"},
	"xyz": {"x", "y", "z"}, "xyz-d50": {"x", "y", "z"}, "xyz-d65": {"x", "y", "z"},
}

var predefinedSpaces = map[string]bool{
	"srgb": true, "srgb-linear": true, "display-p3": true, "display-p3-linear": true,
	"a98-rgb": true, "prophoto-rgb": true, "rec2020": true, "xyz": true, "xyz-d50": true, "xyz-d65": true,
}

// fn parses the colour functions rgb() to oklch() and color(), with
// their legacy comma syntax and the relative syntax.
func (p *colorParser) fn(name, args string) (colorVal, bool) {
	if parts := SplitTop(args, ','); len(parts) > 1 {
		return legacyColorFn(name, parts)
	}
	f := Fields(args)
	var origin *colorVal
	if len(f) > 1 && f[0] == "from" {
		o, ok := p.parse(f[1])
		if !ok {
			return colorVal{}, false
		}
		origin, f = &o, f[2:]
	}
	space := map[string]string{"rgb": "srgb", "rgba": "srgb", "hsla": "hsl"}[name]
	if space == "" {
		space = name
	}
	if name == "color" {
		if len(f) == 0 || !predefinedSpaces[f[0]] {
			return colorVal{}, false
		}
		space, f = f[0], f[1:]
	}
	if !(len(f) == 3 || len(f) == 5 && f[3] == "/") {
		return colorVal{}, false
	}
	scale := space
	if name != "color" && space == "srgb" {
		scale = "rgb"
	}
	pct, num := channelScale(scale)
	v := colorVal{space: space, a: 1}
	var idents func(string) (Dim, bool)
	if origin != nil {
		o := convertVal(*origin, space)
		names, ok := channelNames[space]
		if !ok {
			names = channelNames["srgb"]
		}
		idents = func(id string) (Dim, bool) {
			if id == "alpha" {
				return Dim{o.a, ""}, true
			}
			for i, n := range names {
				if n == id {
					if o.none[i] {
						return Dim{}, true
					}
					return Dim{o.c[i] / num[i], ""}, true
				}
			}
			return Dim{}, false
		}
	}
	for i := range 3 {
		if f[i] == "none" {
			v.none[i] = true
			continue
		}
		d, ok := EvalMath(f[i], idents)
		if !ok {
			return colorVal{}, false
		}
		switch {
		case d.Unit == "":
			v.c[i] = d.V * num[i]
		case d.Unit == "%" && pct[i] != 0:
			v.c[i] = d.V * pct[i]
		case d.Unit == "deg" && pct[i] == 0:
			v.c[i] = d.V
		default:
			return colorVal{}, false
		}
	}
	if len(f) == 5 {
		if f[4] == "none" {
			v.none[3] = true
		} else {
			a, ok := alphaValue(f[4], idents)
			if !ok {
				return colorVal{}, false
			}
			v.a = a
		}
	} else if origin != nil {
		v.a, v.none[3] = origin.a, origin.none[3]
	}
	v.clampChannels(name != "color")
	v.legacy = origin == nil && (space == "srgb" && name != "color" || space == "hsl" || space == "hwb") && v.none == [4]bool{}
	return v, true
}

func alphaValue(s string, idents func(string) (Dim, bool)) (float64, bool) {
	d, ok := EvalMath(s, idents)
	switch {
	case !ok:
		return 0, false
	case d.Unit == "%":
		d.V /= 100
	case d.Unit != "":
		return 0, false
	}
	if math.IsNaN(d.V) {
		d.V = 0
	}
	return max(0, min(1, d.V)), true
}

// clampChannels limits the channels to their ranges, as at parse time;
// rgbFn tells that the colour comes from rgb(), not color(srgb).
func (v *colorVal) clampChannels(rgbFn bool) {
	clampTo := func(i int, lo, hi float64) {
		if math.IsNaN(v.c[i]) {
			v.c[i] = 0
		}
		v.c[i] = max(lo, min(hi, v.c[i]))
	}
	inf := math.Inf(1)
	switch {
	case v.space == "srgb" && rgbFn:
		for i := range 3 {
			clampTo(i, 0, 1)
		}
	case v.space == "hsl":
		clampTo(1, 0, inf)
	case v.space == "lab":
		clampTo(0, 0, 100)
	case v.space == "lch":
		clampTo(0, 0, 100)
		clampTo(1, 0, inf)
	case v.space == "oklab":
		clampTo(0, 0, 1)
	case v.space == "oklch":
		clampTo(0, 0, 1)
		clampTo(1, 0, inf)
	}
	if i := hueIndex(v.space); i >= 0 && (math.IsInf(v.c[i], 0) || math.IsNaN(v.c[i])) {
		v.c[i] = 0
	}
}

// legacyColorFn parses rgb() and hsl() with commas: rgb() has three
// numbers or three percentages, hsl() a hue and two percentages.
func legacyColorFn(name string, parts []string) (colorVal, bool) {
	if len(parts) != 3 && len(parts) != 4 {
		return colorVal{}, false
	}
	v := colorVal{a: 1, legacy: true}
	var d [3]Dim
	for i := range 3 {
		var ok bool
		if d[i], ok = EvalMath(parts[i], nil); !ok {
			return colorVal{}, false
		}
	}
	switch name {
	case "rgb", "rgba":
		v.space = "srgb"
		if d[0].Unit != d[1].Unit || d[0].Unit != d[2].Unit {
			return colorVal{}, false
		}
		for i := range 3 {
			switch d[i].Unit {
			case "":
				v.c[i] = d[i].V / 255
			case "%":
				v.c[i] = d[i].V / 100
			default:
				return colorVal{}, false
			}
		}
	case "hsl", "hsla":
		v.space = "hsl"
		if d[0].Unit != "" && d[0].Unit != "deg" || d[1].Unit != "%" || d[2].Unit != "%" {
			return colorVal{}, false
		}
		v.c = [3]float64{d[0].V, d[1].V, d[2].V}
	default:
		return colorVal{}, false
	}
	if len(parts) == 4 {
		a, ok := alphaValue(parts[3], nil)
		if !ok {
			return colorVal{}, false
		}
		v.a = a
	}
	v.clampChannels(true)
	return v, true
}

// channelKind tells which channels are analogous across spaces, to carry
// missing channels over when a colour is converted.
func channelKind(space string, i int) string {
	switch space {
	case "hsl":
		return [3]string{"hue", "chroma", "light"}[i]
	case "hwb":
		return [3]string{"hue", "", ""}[i]
	case "lab", "oklab":
		return [3]string{"light", "oppa", "oppb"}[i]
	case "lch", "oklch":
		return [3]string{"light", "chroma", "hue"}[i]
	}
	return [3]string{"red", "green", "blue"}[i]
}

// convertVal converts a colour to another space, keeping its missing
// channels missing where the other space has analogous ones, and making
// the hue of an achromatic colour missing.
func convertVal(v colorVal, to string) colorVal {
	if v.space == to {
		return v
	}
	c := v.c
	for i := range 3 {
		if v.none[i] {
			c[i] = 0
		}
	}
	r := colorVal{space: to, c: convertColor(v.space, to, c), a: v.a}
	r.none[3] = v.none[3]
	for i := range 3 {
		if !v.none[i] {
			continue
		}
		k := channelKind(v.space, i)
		for j := range 3 {
			if k != "" && channelKind(to, j) == k {
				r.none[j] = true
			}
		}
	}
	switch to {
	case "hsl":
		if r.c[1] < 1e-3 {
			r.none[0] = true
		}
	case "hwb":
		if r.c[1]+r.c[2] >= 100-1e-3 {
			r.none[0] = true
		}
	case "lch":
		if r.c[1] < 0.0015 {
			r.none[2] = true
		}
	case "oklch":
		if r.c[1] < 4e-6 {
			r.none[2] = true
		}
	}
	return r
}

// ParseInterpolation parses a <color-interpolation-method>, the words
// "in", a colour space and for a polar space maybe a hue interpolation
// method and "hue". The hue method is "shorter" when not given.
func ParseInterpolation(f []string) (space, hueMethod string, ok bool) {
	if len(f) < 2 || !strings.EqualFold(f[0], "in") {
		return "", "", false
	}
	space, hueMethod = strings.ToLower(f[1]), "shorter"
	switch {
	case len(f) == 2:
	case len(f) == 4 && strings.EqualFold(f[3], "hue"):
		hueMethod = strings.ToLower(f[2])
		switch hueMethod {
		case "shorter", "longer", "increasing", "decreasing":
		default:
			return "", "", false
		}
		if hueIndex(space) < 0 {
			return "", "", false
		}
	default:
		return "", "", false
	}
	if space == "xyz" {
		space = "xyz-d65"
	}
	if !predefinedSpaces[space] && channelNames[space] == [3]string{} {
		return "", "", false
	}
	return space, hueMethod, true
}

// mix parses color-mix(in space, a p1, b p2).
func (p *colorParser) mix(args string) (colorVal, bool) {
	parts := SplitTop(args, ',')
	space, hueMethod := "oklab", "shorter"
	if f := Fields(parts[0]); len(f) > 0 && f[0] == "in" {
		parts = parts[1:]
		var ok bool
		if space, hueMethod, ok = ParseInterpolation(f); !ok {
			return colorVal{}, false
		}
	}
	// One colour or more, each with an optional percentage.
	n := len(parts)
	if n == 0 {
		return colorVal{}, false
	}
	cols := make([]colorVal, n)
	pcts := make([]float64, n)
	given := make([]bool, n)
	sumGiven, nGiven := 0.0, 0
	for i, part := range parts {
		f := Fields(part)
		if len(f) == 0 || len(f) > 2 {
			return colorVal{}, false
		}
		ci := 0
		if len(f) == 2 {
			d, ok := EvalMath(f[1], nil)
			if !ok || d.Unit != "%" {
				ci = 1
				if d, ok = EvalMath(f[0], nil); !ok || d.Unit != "%" {
					return colorVal{}, false
				}
			}
			if d.V < 0 || d.V > 100 {
				return colorVal{}, false
			}
			pcts[i], given[i] = d.V, true
			sumGiven += d.V
			nGiven++
		}
		c, ok := p.parse(f[ci])
		if !ok {
			return colorVal{}, false
		}
		cols[i] = c
	}
	// The colours without a percentage share what the others leave.
	if nGiven < n {
		each := max(0, 100-sumGiven) / float64(n-nGiven)
		for i := range pcts {
			if !given[i] {
				pcts[i] = each
			}
		}
	}
	sum := 0.0
	for _, v := range pcts {
		sum += v
	}
	if sum == 0 {
		return colorVal{}, false
	}
	mult := min(1, sum/100)
	// Mixed one after the other, each with its share of the colours so
	// far.
	r := convertVal(cols[0], space)
	acc := pcts[0]
	for i := 1; i < n; i++ {
		acc += pcts[i]
		t := 0.0
		if acc > 0 {
			t = pcts[i] / acc
		}
		r = interpolate(r, convertVal(cols[i], space), t, hueMethod)
	}
	r.a *= mult
	r.legacy = false
	return r, true
}

// interpolate mixes two colours of one space with premultiplied alpha.
func interpolate(a, b colorVal, t float64, hueMethod string) colorVal {
	r := colorVal{space: a.space}
	for i := range 4 {
		if a.none[i] && !b.none[i] {
			if i == 3 {
				a.a = b.a
			} else {
				a.c[i] = b.c[i]
			}
		} else if b.none[i] && !a.none[i] {
			if i == 3 {
				b.a = a.a
			} else {
				b.c[i] = a.c[i]
			}
		}
		r.none[i] = a.none[i] && b.none[i]
	}
	if r.none[3] {
		a.a, b.a = 1, 1
	}
	h := hueIndex(a.space)
	if h >= 0 && !r.none[h] {
		x, y := math.Mod(a.c[h], 360), math.Mod(b.c[h], 360)
		if x < 0 {
			x += 360
		}
		if y < 0 {
			y += 360
		}
		d := y - x
		switch hueMethod {
		case "shorter":
			if d > 180 {
				x += 360
			} else if d < -180 {
				y += 360
			}
		case "longer":
			if d > 0 && d < 180 {
				x += 360
			} else if d > -180 && d <= 0 {
				y += 360
			}
		case "increasing":
			if d < 0 {
				y += 360
			}
		case "decreasing":
			if d > 0 {
				x += 360
			}
		}
		a.c[h], b.c[h] = x, y
	}
	r.a = a.a*(1-t) + b.a*t
	for i := range 3 {
		if i == h {
			r.c[i] = math.Mod(a.c[i]*(1-t)+b.c[i]*t, 360)
			continue
		}
		r.c[i] = a.c[i]*a.a*(1-t) + b.c[i]*b.a*t
		if r.a != 0 {
			r.c[i] /= r.a
		}
	}
	if r.none[3] {
		r.a = 0
	}
	return r
}

// ColorValue is a colour as written, in its own colour space and with
// its missing channels, for mixing in another space.
type ColorValue struct{ v colorVal }

// ParseColorValue parses a colour value with cur as currentColor.
func ParseColorValue(s string, cur Color) (ColorValue, bool) {
	p := colorParser{cur: cur}
	v, ok := p.parse(s)
	return ColorValue{v}, ok
}

// ColorValueOf is the sRGB colour c as a ColorValue, a legacy colour.
func ColorValueOf(c Color) ColorValue { return ColorValue{srgbVal(c)} }

// Legacy tells that the colour is in one of the legacy sRGB forms: hex,
// named, rgb(), hsl() or hwb() without missing channels.
func (c ColorValue) Legacy() bool { return c.v.legacy }

// RGBA maps the colour into sRGB.
func (c ColorValue) RGBA() Color { return c.v.rgba() }

// HasMissing tells that a channel or the alpha of the colour is missing.
func (c ColorValue) HasMissing() bool { return c.v.none != [4]bool{} }

// Valid tells that the colour is set: the zero ColorValue is not.
func (c ColorValue) Valid() bool { return c.v.space != "" }

// ColorRamp returns the colour a fraction t of the way from a to b,
// mixed in space with the hue interpolation method, as in a gradient:
// red, green, blue and alpha from 0 to 1, mapped into sRGB, the colour
// premultiplied by the alpha.
func ColorRamp(a, b ColorValue, space, hueMethod string) func(t float64) [4]float64 {
	x, y := convertVal(a.v, space), convertVal(b.v, space)
	return func(t float64) [4]float64 {
		v := interpolate(x, y, t, hueMethod)
		c := v.c
		for i := range 3 {
			if v.none[i] {
				c[i] = 0
			}
		}
		al := v.a
		if v.none[3] {
			al = 0
		}
		al = max(0, min(1, al))
		rgb := toSRGB(v.space, c)
		return [4]float64{rgb[0] * al, rgb[1] * al, rgb[2] * al, al}
	}
}
