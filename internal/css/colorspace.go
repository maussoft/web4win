package css

import "math"

// The colour spaces of CSS Color 4, as in its sample code: each converts
// to and from CIE XYZ with the D65 white point.

type mat3 [3][3]float64

func (m mat3) mul(v [3]float64) [3]float64 {
	var r [3]float64
	for i := range 3 {
		r[i] = m[i][0]*v[0] + m[i][1]*v[1] + m[i][2]*v[2]
	}
	return r
}

func (m mat3) inverse() mat3 {
	a := m
	det := a[0][0]*(a[1][1]*a[2][2]-a[1][2]*a[2][1]) -
		a[0][1]*(a[1][0]*a[2][2]-a[1][2]*a[2][0]) +
		a[0][2]*(a[1][0]*a[2][1]-a[1][1]*a[2][0])
	var r mat3
	r[0][0] = (a[1][1]*a[2][2] - a[1][2]*a[2][1]) / det
	r[0][1] = (a[0][2]*a[2][1] - a[0][1]*a[2][2]) / det
	r[0][2] = (a[0][1]*a[1][2] - a[0][2]*a[1][1]) / det
	r[1][0] = (a[1][2]*a[2][0] - a[1][0]*a[2][2]) / det
	r[1][1] = (a[0][0]*a[2][2] - a[0][2]*a[2][0]) / det
	r[1][2] = (a[0][2]*a[1][0] - a[0][0]*a[1][2]) / det
	r[2][0] = (a[1][0]*a[2][1] - a[1][1]*a[2][0]) / det
	r[2][1] = (a[0][1]*a[2][0] - a[0][0]*a[2][1]) / det
	r[2][2] = (a[0][0]*a[1][1] - a[0][1]*a[1][0]) / det
	return r
}

var (
	srgbToXYZ = mat3{
		{506752.0 / 1228815, 87881.0 / 245763, 12673.0 / 70218},
		{87098.0 / 409605, 175762.0 / 245763, 12673.0 / 175545},
		{7918.0 / 409605, 87881.0 / 737289, 1001167.0 / 1053270},
	}
	p3ToXYZ = mat3{
		{608311.0 / 1250200, 189793.0 / 714400, 198249.0 / 1000160},
		{35783.0 / 156275, 247089.0 / 357200, 198249.0 / 2500400},
		{0, 32229.0 / 714400, 5220557.0 / 5000800},
	}
	a98ToXYZ = mat3{
		{573536.0 / 994567, 263643.0 / 1420810, 187206.0 / 994567},
		{591459.0 / 1989134, 6239551.0 / 9945670, 374412.0 / 4972835},
		{53769.0 / 1989134, 351524.0 / 4972835, 4929758.0 / 4972835},
	}
	rec2020ToXYZ = mat3{
		{63426534.0 / 99577255, 20160776.0 / 139408157, 47086771.0 / 278816314},
		{26158966.0 / 99577255, 472592308.0 / 697040785, 8267143.0 / 139408157},
		{0, 19567812.0 / 697040785, 295819943.0 / 278816314},
	}
	// ProPhoto has the D50 white point.
	prophotoToXYZ50 = mat3{
		{0.79776664490064230, 0.13518129740053308, 0.03134773412839220},
		{0.28807482881940130, 0.71183523424187300, 0.00008993693872564},
		{0, 0, 0.82510460251046020},
	}
	// Bradford chromatic adaptation.
	d65ToD50 = mat3{
		{1.0479297925449969, 0.022946870601609652, -0.05019226628920524},
		{0.02962780877005599, 0.9904344267538799, -0.017073799063418826},
		{-0.009243040646204504, 0.015055191490298152, 0.7518742814281371},
	}
	xyzToLMS = mat3{
		{0.8190224379967030, 0.3619062600528904, -0.1288737815209879},
		{0.0329836539323885, 0.9292868615863434, 0.0361446663506424},
		{0.0481771893596242, 0.2642395317527308, 0.6335478284694309},
	}
	lmsToOklab = mat3{
		{0.2104542683093140, 0.7936177747023054, -0.0040720430116193},
		{1.9779985324311684, -2.4285922420485799, 0.4505937096174110},
		{0.0259040424655478, 0.7827717124575296, -0.8086757549230774},
	}
	xyzToSRGB       = srgbToXYZ.inverse()
	xyzToP3         = p3ToXYZ.inverse()
	xyzToA98        = a98ToXYZ.inverse()
	xyzToRec2020    = rec2020ToXYZ.inverse()
	xyz50ToProphoto = prophotoToXYZ50.inverse()
	d50ToD65        = d65ToD50.inverse()
	lmsToXYZ        = xyzToLMS.inverse()
	oklabToLMS      = lmsToOklab.inverse()

	whiteD50 = [3]float64{0.3457 / 0.3585, 1, (1 - 0.3457 - 0.3585) / 0.3585}
)

func signPow(v, p float64) float64 {
	return math.Copysign(math.Pow(math.Abs(v), p), v)
}

func srgbLinear(v float64) float64 {
	if a := math.Abs(v); a > 0.04045 {
		return math.Copysign(math.Pow((a+0.055)/1.055, 2.4), v)
	}
	return v / 12.92
}

func srgbGamma(v float64) float64 {
	if a := math.Abs(v); a > 0.0031308 {
		return math.Copysign(1.055*math.Pow(a, 1/2.4)-0.055, v)
	}
	return 12.92 * v
}

func prophotoLinear(v float64) float64 {
	if math.Abs(v) <= 16.0/512 {
		return v / 16
	}
	return signPow(v, 1.8)
}

func prophotoGamma(v float64) float64 {
	if math.Abs(v) >= 1.0/512 {
		return signPow(v, 1/1.8)
	}
	return 16 * v
}

func each(v [3]float64, f func(float64) float64) [3]float64 {
	return [3]float64{f(v[0]), f(v[1]), f(v[2])}
}

// polar spaces have a hue as their third channel (hsl and hwb their first).
func hueIndex(space string) int {
	switch space {
	case "hsl", "hwb":
		return 0
	case "lch", "oklch":
		return 2
	}
	return -1
}

// toXYZ converts the channels of a colour in space to XYZ D65.
func toXYZ(space string, c [3]float64) [3]float64 {
	switch space {
	case "srgb":
		return srgbToXYZ.mul(each(c, srgbLinear))
	case "srgb-linear":
		return srgbToXYZ.mul(c)
	case "display-p3":
		return p3ToXYZ.mul(each(c, srgbLinear))
	case "display-p3-linear":
		return p3ToXYZ.mul(c)
	case "a98-rgb":
		return a98ToXYZ.mul(each(c, func(v float64) float64 { return signPow(v, 563.0/256) }))
	case "rec2020":
		return rec2020ToXYZ.mul(each(c, func(v float64) float64 { return signPow(v, 2.4) }))
	case "prophoto-rgb":
		return d50ToD65.mul(prophotoToXYZ50.mul(each(c, prophotoLinear)))
	case "xyz-d50":
		return d50ToD65.mul(c)
	case "xyz-d65", "xyz":
		return c
	case "hsl":
		r, g, b := hslToRGB(c[0]/360, c[1]/100, c[2]/100)
		return toXYZ("srgb", [3]float64{r, g, b})
	case "hwb":
		return toXYZ("srgb", hwbToRGB(c[0], c[1]/100, c[2]/100))
	case "lab":
		return d50ToD65.mul(labToXYZ50(c))
	case "lch":
		return toXYZ("lab", polarToRect(c))
	case "oklab":
		lms := oklabToLMS.mul(c)
		return lmsToXYZ.mul(each(lms, func(v float64) float64 { return v * v * v }))
	case "oklch":
		return toXYZ("oklab", polarToRect(c))
	}
	return c
}

// fromXYZ converts XYZ D65 to the channels of space.
func fromXYZ(space string, x [3]float64) [3]float64 {
	switch space {
	case "srgb":
		return each(xyzToSRGB.mul(x), srgbGamma)
	case "srgb-linear":
		return xyzToSRGB.mul(x)
	case "display-p3":
		return each(xyzToP3.mul(x), srgbGamma)
	case "display-p3-linear":
		return xyzToP3.mul(x)
	case "a98-rgb":
		return each(xyzToA98.mul(x), func(v float64) float64 { return signPow(v, 256.0/563) })
	case "rec2020":
		return each(xyzToRec2020.mul(x), func(v float64) float64 { return signPow(v, 1/2.4) })
	case "prophoto-rgb":
		return each(xyz50ToProphoto.mul(d65ToD50.mul(x)), prophotoGamma)
	case "xyz-d50":
		return d65ToD50.mul(x)
	case "xyz-d65", "xyz":
		return x
	case "hsl":
		return rgbToHSL(fromXYZ("srgb", x))
	case "hwb":
		return rgbToHWB(fromXYZ("srgb", x))
	case "lab":
		return xyz50ToLab(d65ToD50.mul(x))
	case "lch":
		return rectToPolar(fromXYZ("lab", x))
	case "oklab":
		lms := xyzToLMS.mul(x)
		return lmsToOklab.mul(each(lms, math.Cbrt))
	case "oklch":
		return rectToPolar(fromXYZ("oklab", x))
	}
	return x
}

const (
	labK = 24389.0 / 27
	labE = 216.0 / 24389
)

func labToXYZ50(c [3]float64) [3]float64 {
	l, a, b := c[0], c[1], c[2]
	f1 := (l + 16) / 116
	f0 := a/500 + f1
	f2 := f1 - b/200
	var x [3]float64
	if f0*f0*f0 > labE {
		x[0] = f0 * f0 * f0
	} else {
		x[0] = (116*f0 - 16) / labK
	}
	if l > labK*labE {
		x[1] = f1 * f1 * f1
	} else {
		x[1] = l / labK
	}
	if f2*f2*f2 > labE {
		x[2] = f2 * f2 * f2
	} else {
		x[2] = (116*f2 - 16) / labK
	}
	return [3]float64{x[0] * whiteD50[0], x[1] * whiteD50[1], x[2] * whiteD50[2]}
}

func xyz50ToLab(x [3]float64) [3]float64 {
	var f [3]float64
	for i := range 3 {
		v := x[i] / whiteD50[i]
		if v > labE {
			f[i] = math.Cbrt(v)
		} else {
			f[i] = (labK*v + 16) / 116
		}
	}
	return [3]float64{116*f[1] - 16, 500 * (f[0] - f[1]), 200 * (f[1] - f[2])}
}

func polarToRect(c [3]float64) [3]float64 {
	h := c[2] * math.Pi / 180
	return [3]float64{c[0], c[1] * math.Cos(h), c[1] * math.Sin(h)}
}

func rectToPolar(c [3]float64) [3]float64 {
	h := math.Atan2(c[2], c[1]) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return [3]float64{c[0], math.Hypot(c[1], c[2]), h}
}

func hwbToRGB(h, w, b float64) [3]float64 {
	if w+b >= 1 {
		g := w / (w + b)
		return [3]float64{g, g, g}
	}
	r, g, bl := hslToRGB(h/360, 1, 0.5)
	f := func(v float64) float64 { return v*(1-w-b) + w }
	return [3]float64{f(r), f(g), f(bl)}
}

func rgbToHSL(c [3]float64) [3]float64 {
	r, g, b := c[0], c[1], c[2]
	mx, mn := max(r, g, b), min(r, g, b)
	l := (mx + mn) / 2
	d := mx - mn
	var h, s float64
	if d != 0 {
		if l != 0 && l != 1 {
			s = (mx - l) / min(l, 1-l)
		}
		switch mx {
		case r:
			h = (g-b)/d + 0
			if g < b {
				h += 6
			}
		case g:
			h = (b-r)/d + 2
		default:
			h = (r-g)/d + 4
		}
		h *= 60
	}
	// A negative saturation is the same colour with the opposite hue.
	if s < 0 {
		h += 180
		s = -s
	}
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	return [3]float64{h, s * 100, l * 100}
}

// rgbToHWB converts sRGB to HWB.
func rgbToHWB(rgb [3]float64) [3]float64 {
	h := rgbToHSL(rgb)
	w := min(rgb[0], rgb[1], rgb[2])
	b := 1 - max(rgb[0], rgb[1], rgb[2])
	return [3]float64{h[0], w * 100, b * 100}
}

// convertColor converts the channels of a colour from one space to
// another.
func convertColor(from, to string, c [3]float64) [3]float64 {
	if from == to || from == "xyz" && to == "xyz-d65" || from == "xyz-d65" && to == "xyz" {
		return c
	}
	if from == "hsl" && to == "srgb" {
		r, g, b := hslToRGB(c[0]/360, c[1]/100, c[2]/100)
		return [3]float64{r, g, b}
	}
	if from == "hwb" && to == "srgb" {
		return hwbToRGB(c[0], c[1]/100, c[2]/100)
	}
	// Between the forms of sRGB directly, so that grays keep a hue of
	// 0 and no rounding errors of XYZ.
	if from == "srgb" || from == "hsl" || from == "hwb" {
		switch to {
		case "hsl":
			return rgbToHSL(convertColor(from, "srgb", c))
		case "hwb":
			return rgbToHWB(convertColor(from, "srgb", c))
		}
	}
	return fromXYZ(to, toXYZ(from, c))
}

// toSRGB maps a colour into the sRGB gamut with the gamut mapping of CSS
// Color 4: lower the chroma in OKLCh until clipping changes it little.
func toSRGB(space string, c [3]float64) [3]float64 {
	rgb := convertColor(space, "srgb", c)
	const eps = 0.000001
	in := func(v [3]float64) bool {
		for _, x := range v {
			if x < -eps || x > 1+eps || math.IsNaN(x) {
				return false
			}
		}
		return true
	}
	clip := func(v [3]float64) [3]float64 {
		return each(v, func(x float64) float64 { return max(0, min(1, x)) })
	}
	if in(rgb) {
		return clip(rgb)
	}
	lch := convertColor(space, "oklch", c)
	// At the ends of lightness sRGB has no room for chroma: white and
	// black. So close to them that the room is far below what 8 bits
	// show, the same: the search below would stop up to the JND away.
	if lch[0] >= 1-10*eps {
		return [3]float64{1, 1, 1}
	}
	if lch[0] <= 10*eps {
		return [3]float64{0, 0, 0}
	}
	deltaE := func(a, b [3]float64) float64 {
		x := convertColor("srgb", "oklab", a)
		y := convertColor("oklch", "oklab", b)
		return math.Sqrt((x[0]-y[0])*(x[0]-y[0]) + (x[1]-y[1])*(x[1]-y[1]) + (x[2]-y[2])*(x[2]-y[2]))
	}
	const jnd, epsilon = 0.02, 0.0001
	cur := lch
	clipped := clip(convertColor("oklch", "srgb", cur))
	if deltaE(clipped, cur) < jnd {
		return clipped
	}
	lo, hi, loIn := 0.0, cur[1], true
	for hi-lo > epsilon {
		cur[1] = (lo + hi) / 2
		rgb := convertColor("oklch", "srgb", cur)
		if loIn && in(rgb) {
			lo = cur[1]
			continue
		}
		clipped = clip(rgb)
		e := deltaE(clipped, cur)
		if e < jnd {
			if jnd-e < epsilon {
				return clipped
			}
			loIn = false
			lo = cur[1]
		} else {
			hi = cur[1]
		}
	}
	return clipped
}
