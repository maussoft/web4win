package css

import (
	"math"
	"strconv"
	"strings"
)

// Color is a colour with alpha, not premultiplied.
type Color struct{ R, G, B, A uint8 }

// Transparent is the colour "transparent".
var Transparent = Color{}

// IsZero tells that the colour is fully transparent.
func (c Color) IsZero() bool { return c.A == 0 }

// Over blends c over the opaque colour bg.
func (c Color) Over(bg Color) Color {
	if c.A == 255 {
		return c
	}
	a := uint32(c.A)
	mix := func(f, b uint8) uint8 { return uint8((uint32(f)*a + uint32(b)*(255-a) + 127) / 255) }
	return Color{mix(c.R, bg.R), mix(c.G, bg.G), mix(c.B, bg.B), 255}
}

// ParseColor parses a colour value. currentColor is returned as ok with
// cur set, the caller substitutes the colour property.
func ParseColor(s string) (c Color, cur bool, ok bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "currentcolor" {
		return Color{}, true, true
	}
	if s == "transparent" {
		return Color{}, false, true
	}
	if strings.HasPrefix(s, "#") {
		c, ok := parseHex(s[1:])
		return c, false, ok
	}
	if v, found := namedColors[s]; found {
		return Color{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}, false, true
	}
	if v, found := systemColors[s]; found {
		return Color{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}, false, true
	}
	name, args, isFunc := Func(s)
	if !isFunc {
		return Color{}, false, false
	}
	// light-dark(light, dark): pages are always shown in the light scheme.
	if name == "light-dark" {
		if parts := SplitTop(args, ','); len(parts) == 2 {
			return ParseColor(parts[0])
		}
		return Color{}, false, false
	}
	// Both "rgb(1, 2, 3)" and "rgb(1 2 3 / 50%)".
	var parts []string
	for _, f := range Fields(args) {
		if f != "," {
			parts = append(parts, f)
		}
	}
	alpha := 1.0
	if len(parts) == 5 && parts[3] == "/" {
		parts = append(parts[:3], parts[4])
	}
	if len(parts) == 4 {
		a, ok := Percent(parts[3])
		if !ok {
			return Color{}, false, false
		}
		alpha = a
		parts = parts[:3]
	}
	if len(parts) != 3 {
		return Color{}, false, false
	}
	switch name {
	case "rgb", "rgba":
		var v [3]float64
		// With commas the three are all numbers or all percentages.
		if strings.Contains(args, ",") && strings.HasSuffix(parts[0], "%") != strings.HasSuffix(parts[1], "%") ||
			strings.Contains(args, ",") && strings.HasSuffix(parts[0], "%") != strings.HasSuffix(parts[2], "%") {
			return Color{}, false, false
		}
		for i, p := range parts {
			n, unit, ok := splitNumber(p)
			if !ok {
				return Color{}, false, false
			}
			switch unit {
			case "%":
				v[i] = n * 255 / 100
			case "":
				v[i] = n
			default:
				return Color{}, false, false
			}
		}
		return Color{clamp8(v[0]), clamp8(v[1]), clamp8(v[2]), clamp8(alpha * 255)}, false, true
	case "hsl", "hsla":
		h, unit, ok := splitNumber(parts[0])
		if !ok {
			return Color{}, false, false
		}
		switch unit {
		case "turn":
			h *= 360
		case "rad":
			h *= 180 / math.Pi
		case "grad":
			h *= 0.9
		}
		sat, ok1 := Percent(parts[1])
		lig, ok2 := Percent(parts[2])
		if !ok1 || !ok2 {
			return Color{}, false, false
		}
		if !strings.HasSuffix(parts[1], "%") {
			sat /= 100
		}
		if !strings.HasSuffix(parts[2], "%") {
			lig /= 100
		}
		r, g, b := hslToRGB(h/360, sat, lig)
		return Color{clamp8(r * 255), clamp8(g * 255), clamp8(b * 255), clamp8(alpha * 255)}, false, true
	}
	return Color{}, false, false
}

func clamp8(v float64) uint8 {
	return uint8(math.Round(max(0, min(255, v))))
}

func parseHex(h string) (Color, bool) {
	for i := 0; i < len(h); i++ {
		if !isHex(h[i]) {
			return Color{}, false
		}
	}
	x := func(i int) uint8 { return uint8(hexVal(h[i])) }
	switch len(h) {
	case 3:
		return Color{x(0) * 17, x(1) * 17, x(2) * 17, 255}, true
	case 4:
		return Color{x(0) * 17, x(1) * 17, x(2) * 17, x(3) * 17}, true
	case 6, 8:
		v, _ := strconv.ParseUint(h, 16, 32)
		if len(h) == 6 {
			return Color{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}, true
		}
		return Color{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}, true
	}
	return Color{}, false
}

func hslToRGB(h, s, l float64) (float64, float64, float64) {
	h -= math.Floor(h)
	s, l = max(0, min(1, s)), max(0, min(1, l))
	var m2 float64
	if l <= 0.5 {
		m2 = l * (s + 1)
	} else {
		m2 = l + s - l*s
	}
	m1 := l*2 - m2
	hue := func(h float64) float64 {
		if h < 0 {
			h++
		}
		if h > 1 {
			h--
		}
		switch {
		case h*6 < 1:
			return m1 + (m2-m1)*h*6
		case h*2 < 1:
			return m2
		case h*3 < 2:
			return m1 + (m2-m1)*(2.0/3-h)*6
		}
		return m1
	}
	return hue(h + 1.0/3), hue(h), hue(h - 1.0/3)
}

var systemColors = map[string]uint32{
	"canvas": 0xffffff, "canvastext": 0x000000, "linktext": 0x0000ee,
	"visitedtext": 0x551a8b, "activetext": 0xff0000, "buttonface": 0xefefef,
	"buttontext": 0x000000, "buttonborder": 0x767676, "field": 0xffffff,
	"fieldtext": 0x000000, "highlight": 0x0078d7, "highlighttext": 0xffffff,
	"graytext": 0x6d6d6d, "window": 0xffffff, "windowtext": 0x000000,
	"threedface": 0xf0f0f0, "buttonshadow": 0xa0a0a0, "threedshadow": 0xa0a0a0,
	"threedhighlight": 0xffffff, "buttonhighlight": 0xffffff,
	"threeddarkshadow": 0x696969, "threedlightshadow": 0xe3e3e3,
	"windowframe": 0x646464, "infobackground": 0xffffe1, "infotext": 0x000000,
	"menu": 0xf0f0f0, "menutext": 0x000000, "scrollbar": 0xc8c8c8,
	"activeborder": 0xb4b4b4, "inactiveborder": 0xf4f7fc, "appworkspace": 0xababab,
	"background": 0x000000, "activecaption": 0x99b4d1, "inactivecaption": 0xbfcddb,
	"captiontext": 0x000000, "inactivecaptiontext": 0x000000, "mark": 0xffff00,
	"marktext": 0x000000, "accentcolor": 0x0078d7, "accentcolortext": 0xffffff,
}

var namedColors = map[string]uint32{
	"aliceblue": 0xf0f8ff, "antiquewhite": 0xfaebd7, "aqua": 0x00ffff, "aquamarine": 0x7fffd4,
	"azure": 0xf0ffff, "beige": 0xf5f5dc, "bisque": 0xffe4c4, "black": 0x000000,
	"blanchedalmond": 0xffebcd, "blue": 0x0000ff, "blueviolet": 0x8a2be2, "brown": 0xa52a2a,
	"burlywood": 0xdeb887, "cadetblue": 0x5f9ea0, "chartreuse": 0x7fff00, "chocolate": 0xd2691e,
	"coral": 0xff7f50, "cornflowerblue": 0x6495ed, "cornsilk": 0xfff8dc, "crimson": 0xdc143c,
	"cyan": 0x00ffff, "darkblue": 0x00008b, "darkcyan": 0x008b8b, "darkgoldenrod": 0xb8860b,
	"darkgray": 0xa9a9a9, "darkgreen": 0x006400, "darkgrey": 0xa9a9a9, "darkkhaki": 0xbdb76b,
	"darkmagenta": 0x8b008b, "darkolivegreen": 0x556b2f, "darkorange": 0xff8c00, "darkorchid": 0x9932cc,
	"darkred": 0x8b0000, "darksalmon": 0xe9967a, "darkseagreen": 0x8fbc8f, "darkslateblue": 0x483d8b,
	"darkslategray": 0x2f4f4f, "darkslategrey": 0x2f4f4f, "darkturquoise": 0x00ced1, "darkviolet": 0x9400d3,
	"deeppink": 0xff1493, "deepskyblue": 0x00bfff, "dimgray": 0x696969, "dimgrey": 0x696969,
	"dodgerblue": 0x1e90ff, "firebrick": 0xb22222, "floralwhite": 0xfffaf0, "forestgreen": 0x228b22,
	"fuchsia": 0xff00ff, "gainsboro": 0xdcdcdc, "ghostwhite": 0xf8f8ff, "gold": 0xffd700,
	"goldenrod": 0xdaa520, "gray": 0x808080, "green": 0x008000, "greenyellow": 0xadff2f,
	"grey": 0x808080, "honeydew": 0xf0fff0, "hotpink": 0xff69b4, "indianred": 0xcd5c5c,
	"indigo": 0x4b0082, "ivory": 0xfffff0, "khaki": 0xf0e68c, "lavender": 0xe6e6fa,
	"lavenderblush": 0xfff0f5, "lawngreen": 0x7cfc00, "lemonchiffon": 0xfffacd, "lightblue": 0xadd8e6,
	"lightcoral": 0xf08080, "lightcyan": 0xe0ffff, "lightgoldenrodyellow": 0xfafad2, "lightgray": 0xd3d3d3,
	"lightgreen": 0x90ee90, "lightgrey": 0xd3d3d3, "lightpink": 0xffb6c1, "lightsalmon": 0xffa07a,
	"lightseagreen": 0x20b2aa, "lightskyblue": 0x87cefa, "lightslategray": 0x778899, "lightslategrey": 0x778899,
	"lightsteelblue": 0xb0c4de, "lightyellow": 0xffffe0, "lime": 0x00ff00, "limegreen": 0x32cd32,
	"linen": 0xfaf0e6, "magenta": 0xff00ff, "maroon": 0x800000, "mediumaquamarine": 0x66cdaa,
	"mediumblue": 0x0000cd, "mediumorchid": 0xba55d3, "mediumpurple": 0x9370db, "mediumseagreen": 0x3cb371,
	"mediumslateblue": 0x7b68ee, "mediumspringgreen": 0x00fa9a, "mediumturquoise": 0x48d1cc, "mediumvioletred": 0xc71585,
	"midnightblue": 0x191970, "mintcream": 0xf5fffa, "mistyrose": 0xffe4e1, "moccasin": 0xffe4b5,
	"navajowhite": 0xffdead, "navy": 0x000080, "oldlace": 0xfdf5e6, "olive": 0x808000,
	"olivedrab": 0x6b8e23, "orange": 0xffa500, "orangered": 0xff4500, "orchid": 0xda70d6,
	"palegoldenrod": 0xeee8aa, "palegreen": 0x98fb98, "paleturquoise": 0xafeeee, "palevioletred": 0xdb7093,
	"papayawhip": 0xffefd5, "peachpuff": 0xffdab9, "peru": 0xcd853f, "pink": 0xffc0cb,
	"plum": 0xdda0dd, "powderblue": 0xb0e0e6, "purple": 0x800080, "rebeccapurple": 0x663399,
	"red": 0xff0000, "rosybrown": 0xbc8f8f, "royalblue": 0x4169e1, "saddlebrown": 0x8b4513,
	"salmon": 0xfa8072, "sandybrown": 0xf4a460, "seagreen": 0x2e8b57, "seashell": 0xfff5ee,
	"sienna": 0xa0522d, "silver": 0xc0c0c0, "skyblue": 0x87ceeb, "slateblue": 0x6a5acd,
	"slategray": 0x708090, "slategrey": 0x708090, "snow": 0xfffafa, "springgreen": 0x00ff7f,
	"steelblue": 0x4682b4, "tan": 0xd2b48c, "teal": 0x008080, "thistle": 0xd8bfd8,
	"tomato": 0xff6347, "turquoise": 0x40e0d0, "violet": 0xee82ee, "wheat": 0xf5deb3,
	"white": 0xffffff, "whitesmoke": 0xf5f5f5, "yellow": 0xffff00, "yellowgreen": 0x9acd32,
}
