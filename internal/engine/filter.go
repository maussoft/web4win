package engine

import (
	"math"
	"slices"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// A Filter is one function of the filter property, see Filter Effects 1.
type Filter struct {
	// Name is blur, brightness, contrast, drop-shadow, grayscale,
	// hue-rotate, invert, opacity, saturate or sepia.
	Name string
	// V is the amount; for blur the standard deviation and for
	// drop-shadow the blur radius, in px; for hue-rotate the angle in
	// degrees.
	V     float64
	X, Y  float64   // drop-shadow: the offset
	Color css.Color // drop-shadow
	Cur   bool      // drop-shadow: the color is currentcolor
}

// parseFilters parses a value of filter that validFuncList accepts. A
// url() leaves no functions: references to SVG filters are not drawn.
func (s *Style) parseFilters(lv string) ([]Filter, bool) {
	if lv == "none" {
		return nil, true
	}
	var out []Filter
	ref := false
	for _, x := range css.Fields(lv) {
		name, args, ok := css.Func(x)
		if !ok || css.URL(x) != "" {
			ref = true
			continue
		}
		name = strings.ToLower(name)
		args = strings.TrimSpace(args)
		f := Filter{Name: name, V: 1}
		switch name {
		case "blur":
			f.V = 0
			if args != "" {
				px, ok := s.px(args)
				if !ok || px < 0 {
					return nil, false
				}
				f.V = px
			}
		case "hue-rotate":
			f.V = 0
			if args != "" {
				if n, ok := css.Number(args); ok && n == 0 {
					break
				}
				d, ok := css.EvalMath(args, nil)
				if !ok || d.Unit != "deg" {
					return nil, false
				}
				f.V = d.V
			}
		case "drop-shadow":
			f.Cur = true
			var ls []float64
			haveColor, lenDone := false, false
			for _, w := range css.Fields(args) {
				if px, ok := s.px(w); ok {
					if lenDone || len(ls) == 3 {
						return nil, false
					}
					ls = append(ls, px)
					continue
				}
				c, cur, ok := css.ParseColor(w)
				if !ok || haveColor {
					return nil, false
				}
				f.Color, f.Cur, haveColor = c, cur, true
				lenDone = len(ls) > 0
			}
			if len(ls) < 2 || len(ls) == 3 && ls[2] < 0 {
				return nil, false
			}
			f.X, f.Y, f.V = ls[0], ls[1], 0
			if len(ls) == 3 {
				f.V = ls[2]
			}
		default:
			if args != "" {
				d, ok := css.EvalMath(args, nil)
				switch {
				case ok && d.Unit == "%":
					d.V /= 100
				case !ok || d.Unit != "":
					return nil, false
				}
				if d.V < 0 {
					return nil, false
				}
				f.V = d.V
			}
		}
		out = append(out, f)
	}
	if ref {
		return nil, true
	}
	return out, true
}

// usedFilters returns the filters of st with currentcolor resolved.
func usedFilters(st *Style) []Filter {
	if len(st.Filters) == 0 {
		return nil
	}
	fs := slices.Clone(st.Filters)
	for i := range fs {
		if fs[i].Cur {
			fs[i].Color, fs[i].Cur = st.Color, false
		}
	}
	return fs
}

// FilterMargin returns how far the filters fs reach: how far beyond an
// area they draw, and how far around it they take the pixels from.
func FilterMargin(fs []Filter) int {
	m := 0.0
	for _, f := range fs {
		switch f.Name {
		case "blur":
			m += 3 * f.V
		case "drop-shadow":
			m += 1.5*f.V + max(math.Abs(f.X), math.Abs(f.Y))
		}
	}
	return int(math.Ceil(m))
}

// ApplyFilters applies the filters fs in turn to the w by h pixels px:
// premultiplied red, green, blue and alpha, from 0 to 1. The colour
// functions work in sRGB, as Filter Effects 1 has them.
func ApplyFilters(px []float32, w, h int, fs []Filter) {
	for _, f := range fs {
		switch f.Name {
		case "blur":
			blurPixels(px, w, h, 2*f.V)
		case "drop-shadow":
			dropShadow(px, w, h, f)
		case "opacity":
			a := float32(min(1, f.V))
			for i := range px {
				px[i] *= a
			}
		default:
			m, ok := colorMatrix(f)
			if ok {
				eachColor(px, func(c *[3]float64) {
					r, g, b := c[0], c[1], c[2]
					for i := range 3 {
						c[i] = m[i][0]*r + m[i][1]*g + m[i][2]*b + m[i][3]
					}
				})
			}
		}
	}
}

// colorMatrix returns the matrix of a colour filter: each row gives an
// output channel from red, green, blue and a constant.
func colorMatrix(f Filter) ([3][4]float64, bool) {
	a := f.V
	switch f.Name {
	case "brightness":
		return [3][4]float64{{a, 0, 0, 0}, {0, a, 0, 0}, {0, 0, a, 0}}, true
	case "contrast":
		c := 0.5 - 0.5*a
		return [3][4]float64{{a, 0, 0, c}, {0, a, 0, c}, {0, 0, a, c}}, true
	case "invert":
		a = min(1, a)
		return [3][4]float64{{1 - 2*a, 0, 0, a}, {0, 1 - 2*a, 0, a}, {0, 0, 1 - 2*a, a}}, true
	case "grayscale":
		g := 1 - min(1, a)
		return [3][4]float64{
			{0.2126 + 0.7874*g, 0.7152 - 0.7152*g, 0.0722 - 0.0722*g, 0},
			{0.2126 - 0.2126*g, 0.7152 + 0.2848*g, 0.0722 - 0.0722*g, 0},
			{0.2126 - 0.2126*g, 0.7152 - 0.7152*g, 0.0722 + 0.9278*g, 0},
		}, true
	case "sepia":
		g := 1 - min(1, a)
		return [3][4]float64{
			{0.393 + 0.607*g, 0.769 - 0.769*g, 0.189 - 0.189*g, 0},
			{0.349 - 0.349*g, 0.686 + 0.314*g, 0.168 - 0.168*g, 0},
			{0.272 - 0.272*g, 0.534 - 0.534*g, 0.131 + 0.869*g, 0},
		}, true
	case "saturate":
		return [3][4]float64{
			{0.213 + 0.787*a, 0.715 - 0.715*a, 0.072 - 0.072*a, 0},
			{0.213 - 0.213*a, 0.715 + 0.285*a, 0.072 - 0.072*a, 0},
			{0.213 - 0.213*a, 0.715 - 0.715*a, 0.072 + 0.928*a, 0},
		}, true
	case "hue-rotate":
		s, c := math.Sincos(a * math.Pi / 180)
		return [3][4]float64{
			{0.213 + c*0.787 - s*0.213, 0.715 - c*0.715 - s*0.715, 0.072 - c*0.072 + s*0.928, 0},
			{0.213 - c*0.213 + s*0.143, 0.715 + c*0.285 + s*0.140, 0.072 - c*0.072 - s*0.283, 0},
			{0.213 - c*0.213 - s*0.787, 0.715 - c*0.715 + s*0.715, 0.072 + c*0.928 + s*0.072, 0},
		}, true
	}
	return [3][4]float64{}, false
}

// eachColor changes the colour of each pixel that is not transparent
// with f, unpremultiplied, and clamps the result.
func eachColor(px []float32, f func(c *[3]float64)) {
	for i := 0; i+3 < len(px); i += 4 {
		a := float64(px[i+3])
		if a <= 0 {
			continue
		}
		c := [3]float64{float64(px[i]) / a, float64(px[i+1]) / a, float64(px[i+2]) / a}
		f(&c)
		for k := range 3 {
			px[i+k] = float32(max(0, min(1, c[k])) * a)
		}
	}
}

// blurPixels blurs each channel of px as a shadow is by blur radius blur.
func blurPixels(px []float32, w, h int, blur float64) {
	if blur <= 0 || w <= 0 || h <= 0 {
		return
	}
	ch := make([]float32, w*h)
	for c := range 4 {
		for i := range ch {
			ch[i] = px[i*4+c]
		}
		GaussBlur(ch, w, h, blur)
		for i, v := range ch {
			px[i*4+c] = max(0, min(1, v))
		}
	}
	for i := 0; i < len(px); i += 4 {
		for c := range 3 {
			px[i+c] = min(px[i+c], px[i+3])
		}
	}
}

// dropShadow draws the drop shadow f of px under it.
func dropShadow(px []float32, w, h int, f Filter) {
	if w <= 0 || h <= 0 {
		return
	}
	m := make([]float32, w*h)
	dx, dy := int(math.Round(f.X)), int(math.Round(f.Y))
	for y := range h {
		sy := y - dy
		if sy < 0 || sy >= h {
			continue
		}
		for x := range w {
			if sx := x - dx; sx >= 0 && sx < w {
				m[y*w+x] = px[(sy*w+sx)*4+3]
			}
		}
	}
	GaussBlur(m, w, h, f.V)
	ca := float32(f.Color.A) / 255
	col := [3]float32{float32(f.Color.R) / 255, float32(f.Color.G) / 255, float32(f.Color.B) / 255}
	for i, v := range m {
		sa := max(0, min(1, v)) * ca
		p := px[i*4 : i*4+4]
		k := 1 - p[3]
		for c := range 3 {
			p[c] += col[c] * sa * k
		}
		p[3] += sa * k
	}
}
