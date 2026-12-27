package engine

import (
	stdhtml "html"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
	"golang.org/x/net/html"
)

// A Filter is one function of the filter property, see Filter Effects 1.
type Filter struct {
	// Name is blur, brightness, contrast, drop-shadow, grayscale,
	// hue-rotate, invert, opacity, saturate or sepia, or url for a
	// reference to an SVG filter.
	Name string
	// V is the amount; for blur the standard deviation and for
	// drop-shadow the blur radius, in px; for hue-rotate the angle in
	// degrees.
	V     float64
	X, Y  float64   // drop-shadow: the offset
	Color css.Color // drop-shadow
	Cur   bool      // drop-shadow: the color is currentcolor
	// drop-shadow: the color was currentcolor, which taints what an SVG
	// filter after it makes, see Filter Effects 1.
	Tainted bool
	// url: the address, the filter element once found, the box that
	// the filter is for, in page coordinates, and the device pixels per
	// CSS pixel.
	URL   string
	SVG   *svg.Filter
	Box   Rect
	Scale float64
	// url: the bounding box, of the box and what is drawn in it, as
	// transformed children, in page coordinates; zero for Box.
	Bounds Rect
}

// parseFilters parses a value of filter that validFuncList accepts. A
// url() is resolved when the filter is painted, see usedFilters.
func (s *Style) parseFilters(lv string) ([]Filter, bool) {
	if strings.EqualFold(lv, "none") {
		return nil, true
	}
	var out []Filter
	for _, x := range css.Fields(lv) {
		if u := css.URL(x); u != "" {
			out = append(out, Filter{Name: "url", URL: u, Scale: s.scale})
			continue
		}
		name, args, ok := css.Func(x)
		if !ok {
			return nil, true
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
	return out, true
}

// filterURLs resolves the url()s of filters in other files against the
// base URL of the style sheet they are in.
func filterURLs(fs []Filter, baseURL string) []Filter {
	for i := range fs {
		if fs[i].Name == "url" && !strings.HasPrefix(fs[i].URL, "#") {
			fs[i].URL = resolveURL(baseURL, fs[i].URL)
		}
	}
	return fs
}

// usedFilters returns the filters of st with currentcolor resolved.
func usedFilters(st *Style) []Filter {
	if len(st.Filters) == 0 {
		return nil
	}
	fs := slices.Clone(st.Filters)
	for i := range fs {
		if fs[i].Cur {
			fs[i].Color, fs[i].Cur, fs[i].Tainted = st.Color, false, true
		}
		if fs[i].Name == "url" {
			fs[i].Color = st.Color
		}
	}
	return fs
}

// refFilters resolves the references to SVG filters in fs for the box
// ref: when one is not found, the filters are not applied at all.
func (d *Document) refFilters(fs []Filter, ref Rect) []Filter {
	for i := range fs {
		if fs[i].Name != "url" {
			continue
		}
		if fs[i].SVG == nil {
			fs[i].SVG = d.svgFilter(fs[i].URL)
		}
		if fs[i].SVG == nil {
			return nil
		}
		fs[i].Box = ref
	}
	return fs
}

// svgFilter returns the SVG filter element that the url u names, nil
// when there is none, in the document or an SVG file.
func (d *Document) svgFilter(u string) *svg.Filter {
	if i := strings.IndexByte(u, '#'); i > 0 {
		base := u[:i]
		if j := strings.IndexByte(d.URL, '#'); base == d.URL || j >= 0 && base == d.URL[:j] {
			u = u[i:]
		} else {
			return d.fileFilter(base, u[i+1:])
		}
	}
	id, ok := strings.CutPrefix(u, "#")
	if !ok || id == "" || d.Root == nil {
		return nil
	}
	if f, ok := d.filters[id]; ok {
		return f
	}
	var n *html.Node
	var find func(*html.Node)
	find = func(c *html.Node) {
		for ; c != nil && n == nil; c = c.NextSibling {
			if c.Type == html.ElementNode && attrVal(c, "id") == id {
				n = c
				return
			}
			find(c.FirstChild)
		}
	}
	find(d.Root)
	var f *svg.Filter
	if n != nil && n.Data == "filter" && n.Namespace == "svg" {
		// The svg element around it, which it inherits from.
		root := n
		for p := n.Parent; p != nil && p.Namespace == "svg"; p = p.Parent {
			root = p
		}
		var b strings.Builder
		html.Render(&b, root)
		src, pending := d.feImageData(b.String(), d.baseURL)
		f = svg.FindFilter(src, id)
		if pending {
			return f
		}
	}
	if d.filters == nil {
		d.filters = map[string]*svg.Filter{}
	}
	d.filters[id] = f
	return f
}

// fileFilter returns the filter element of the id in the SVG file at u,
// nil when there is none or the file is not loaded yet, which it asks
// for.
func (d *Document) fileFilter(u, id string) *svg.Filter {
	k := d.svgRefKey(u)
	img := d.Images[k]
	if img == nil {
		d.wantImage(k)
		return nil
	}
	si, ok := img.(*svg.Image)
	if !ok || si.Src == "" || id == "" {
		return nil
	}
	key := u + "#" + id
	if f, ok := d.filters[key]; ok {
		return f
	}
	src, pending := d.feImageData(si.Src, u)
	f := svg.FindFilter(src, id)
	if pending {
		return f
	}
	if d.filters == nil {
		d.filters = map[string]*svg.Filter{}
	}
	d.filters[key] = f
	return f
}

var (
	// feImageTagRe matches the start tags of feImage elements, and
	// hrefAttrRe their references.
	feImageTagRe = regexp.MustCompile(`<feImage\b(?:[^>"']|"[^"]*"|'[^']*')*>`)
	hrefAttrRe   = regexp.MustCompile(`(\s(?:xlink:)?href\s*=\s*)("[^"]*"|'[^']*')`)
)

// feImageData returns the markup src of SVG with the images of its
// feImage elements, at URLs relative to base, in data: URLs, the only
// ones that the renderer reads. pending tells that one is not loaded
// yet, which it asks for.
func (d *Document) feImageData(src, base string) (string, bool) {
	pending := false
	out := feImageTagRe.ReplaceAllStringFunc(src, func(tag string) string {
		return hrefAttrRe.ReplaceAllStringFunc(tag, func(a string) string {
			m := hrefAttrRe.FindStringSubmatch(a)
			v := strings.TrimSpace(stdhtml.UnescapeString(m[2][1 : len(m[2])-1]))
			if v == "" || strings.HasPrefix(v, "#") || strings.HasPrefix(strings.ToLower(v), "data:") {
				return a
			}
			u := resolveURL(base, v)
			data := d.svgImageData(u, nil, nil)
			if data == "" {
				pending = pending || !d.failed[u]
				return ""
			}
			return m[1] + `"` + stdhtml.EscapeString(data) + `"`
		})
	})
	return out, pending
}

// FilterMargin returns how far the filters fs reach: how far beyond an
// area they draw, and how far around it they take the pixels from.
func FilterMargin(fs []Filter) int {
	// What an SVG filter takes from far away hardly matters: a layer
	// grows no more than this.
	const most = 2000
	m := 0.0
	for _, f := range fs {
		switch f.Name {
		case "url":
			if r, ok := f.region(); ok {
				m += max(f.Box.X-r.X, f.Box.Y-r.Y, r.X+r.W-f.Box.X-f.Box.W, r.Y+r.H-f.Box.Y-f.Box.H, 0)
			}
		case "blur":
			m += 3 * f.V
		case "drop-shadow":
			m += 1.5*f.V + max(math.Abs(f.X), math.Abs(f.Y))
		}
	}
	return int(math.Ceil(min(m, most)))
}

// FilterRegion returns the part of the page that the references to SVG
// filters in fs draw in, and whether there are any.
func FilterRegion(fs []Filter) (Rect, bool) {
	var out Rect
	found := false
	for _, f := range fs {
		if r, ok := f.region(); ok {
			if found {
				out = out.Union(r)
			} else {
				out, found = r, true
			}
		}
	}
	return out, found
}

// space returns the user space of an SVG filter: a user unit is a CSS
// pixel, from the top left of the box. A pixel of the buffer at (0, 0)
// is at (ox, oy) on the page.
func (f *Filter) space(ox, oy float64, tainted bool) svg.Space {
	sc := f.Scale
	if sc <= 0 {
		sc = 1
	}
	bb := [4]float64{0, 0, f.Box.W / sc, f.Box.H / sc}
	if b := f.Bounds; b.W > 0 && b.H > 0 {
		bb = [4]float64{(b.X - f.Box.X) / sc, (b.Y - f.Box.Y) / sc, b.W / sc, b.H / sc}
	}
	return svg.Space{
		BBox: bb,
		VW:   f.Box.W / sc, VH: f.Box.H / sc,
		A: sc, D: sc, C: f.Box.X - ox, F: f.Box.Y - oy,
		Tainted: tainted, Color: f.Color,
	}
}

// region returns the filter region of a reference to an SVG filter, in
// page coordinates.
func (f *Filter) region() (Rect, bool) {
	if f.Name != "url" || f.SVG == nil {
		return Rect{}, false
	}
	sp := f.space(0, 0, false)
	r := f.SVG.Region(sp)
	return Rect{X: r[0]*sp.A + sp.C, Y: r[1]*sp.D + sp.F, W: r[2] * sp.A, H: r[3] * sp.D}, true
}

// ApplyFilters applies the filters fs in turn to the w by h pixels px:
// premultiplied red, green, blue and alpha, from 0 to 1, of which the
// one at (0, 0) is at (ox, oy) on the page. The colour functions work in
// sRGB, as Filter Effects 1 has them.
func ApplyFilters(px []float32, w, h int, ox, oy float64, fs []Filter) {
	tainted := false
	for _, f := range fs {
		tainted = tainted || f.Tainted
		switch f.Name {
		case "url":
			if f.SVG != nil {
				tainted = f.SVG.Apply(px, w, h, f.space(ox, oy, tainted))
			}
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
