package script

import (
	"image"
	"image/color"
	"math"
	"slices"

	"github.com/dop251/goja"
	"golang.org/x/image/math/f64"
)

// How the 2D context paints: a shape, subpaths of points on the canvas,
// is rasterized to a coverage mask; its source, a colour, gradient,
// pattern or image, gives each pixel a colour, which is composited on the
// canvas with the global alpha and composite operation, through the clip
// mask, after the shadow.

// coverage rasterizes subpaths, which are closed, with the nonzero or the
// even-odd rule, within bounds b. It returns the rectangle it covers and
// the coverage, 0 to 1, of its pixels, row by row.
func coverage(subs [][]float64, evenOdd bool, b image.Rectangle) (image.Rectangle, []float32) {
	type edge struct {
		x0, y0, x1, y1 float64
		dir            int
	}
	var edges []edge
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, s := range subs {
		n := len(s) / 2
		if n < 2 || slices.ContainsFunc(s, func(f float64) bool { return math.IsNaN(f) || math.IsInf(f, 0) }) {
			continue
		}
		for i := range n {
			x0, y0 := clamp64(s[2*i]), clamp64(s[2*i+1])
			j := (i + 1) % n
			x1, y1 := clamp64(s[2*j]), clamp64(s[2*j+1])
			minX, maxX = min(minX, x0), max(maxX, x0)
			minY, maxY = min(minY, y0), max(maxY, y0)
			if y0 == y1 {
				continue
			}
			if y0 < y1 {
				edges = append(edges, edge{x0, y0, x1, y1, 1})
			} else {
				edges = append(edges, edge{x1, y1, x0, y0, -1})
			}
		}
	}
	if len(edges) == 0 {
		return image.Rectangle{}, nil
	}
	r := image.Rect(int(math.Floor(minX)), int(math.Floor(minY)), int(math.Ceil(maxX))+1, int(math.Ceil(maxY))+1).Intersect(b)
	if r.Empty() {
		return image.Rectangle{}, nil
	}
	slices.SortFunc(edges, func(a, b edge) int {
		if a.y0 < b.y0 {
			return -1
		}
		if a.y0 > b.y0 {
			return 1
		}
		return 0
	})
	const sub = 16 // samples a pixel high
	w := r.Dx()
	cov := make([]float32, w*r.Dy())
	diff := make([]float32, w+2) // the coverage a pixel adds to those after it
	type cross struct {
		x   float64
		dir int
	}
	var active []edge
	var xs []cross
	next := 0
	for py := r.Min.Y; py < r.Max.Y; py++ {
		row := cov[(py-r.Min.Y)*w : (py-r.Min.Y+1)*w]
		clear(diff)
		for k := range sub {
			y := float64(py) + (float64(k)+0.5)/sub
			for next < len(edges) && edges[next].y0 <= y {
				active = append(active, edges[next])
				next++
			}
			active = slices.DeleteFunc(active, func(e edge) bool { return e.y1 <= y })
			xs = xs[:0]
			for _, e := range active {
				if e.y0 > y {
					continue
				}
				xs = append(xs, cross{e.x0 + (y-e.y0)*(e.x1-e.x0)/(e.y1-e.y0), e.dir})
			}
			slices.SortFunc(xs, func(a, b cross) int {
				if a.x < b.x {
					return -1
				}
				if a.x > b.x {
					return 1
				}
				return 0
			})
			wind := 0
			for i := 0; i+1 < len(xs); i++ {
				wind += xs[i].dir
				in := wind != 0
				if evenOdd {
					in = wind%2 != 0
				}
				if !in {
					continue
				}
				span(row, diff, xs[i].x-float64(r.Min.X), xs[i+1].x-float64(r.Min.X), 1.0/sub)
			}
		}
		acc := float32(0)
		for i := range row {
			acc += diff[i]
			row[i] = min(1, row[i]+acc)
		}
	}
	return r, cov
}

// span adds the coverage a of the span from a to b to a row: the pixels
// that it covers in part to row, the ones after those to diff.
func span(row, diff []float32, x0, x1 float64, a float32) {
	w := float64(len(row))
	x0, x1 = max(0, x0), min(w, x1)
	if x1 <= x0 {
		return
	}
	i0, i1 := int(x0), int(x1)
	if i0 == i1 {
		row[i0] += a * float32(x1-x0)
		return
	}
	row[i0] += a * float32(float64(i0+1)-x0)
	diff[i0+1] += a
	diff[i1] -= a
	if i1 < len(row) {
		row[i1] += a * float32(x1-float64(i1))
	}
}

func clamp64(v float64) float64 { return max(-1e6, min(1e6, v)) }

// source gives the colours of a paint, premultiplied, 0 to 1.
type source interface {
	at(x, y float64) [4]float64 // at the centre of a pixel, on the canvas
}

type solid [4]float64

func (s solid) at(x, y float64) [4]float64 { return s }

// stop is a colour stop of a gradient, its colour premultiplied.
type stop struct {
	off float64
	c   [4]float64
}

// gradient is a linear, radial or conic gradient, of points in user
// space, which inv maps the canvas to.
type gradient struct {
	kind  string
	p     []float64
	stops []stop
	inv   f64.Aff3
}

func (g *gradient) at(x, y float64) [4]float64 {
	u, v := apply(g.inv, x, y)
	p := g.p
	var t float64
	switch g.kind {
	case "linear":
		dx, dy := p[2]-p[0], p[3]-p[1]
		l := dx*dx + dy*dy
		if l == 0 {
			return [4]float64{}
		}
		t = ((u-p[0])*dx + (v-p[1])*dy) / l
	case "radial":
		var ok bool
		if t, ok = radialT(p, u, v); !ok {
			return [4]float64{}
		}
	case "conic":
		a := math.Atan2(v-p[2], u-p[1]) - p[0]
		t = a / (2 * math.Pi)
		t -= math.Floor(t)
	}
	return g.color(t)
}

// radialT returns the largest ω of the cone of two circles that passes
// through u, v with a radius that is not negative.
func radialT(p []float64, u, v float64) (float64, bool) {
	x0, y0, r0, x1, y1, r1 := p[0], p[1], p[2], p[3], p[4], p[5]
	cdx, cdy, dr := x1-x0, y1-y0, r1-r0
	pdx, pdy := u-x0, v-y0
	a := cdx*cdx + cdy*cdy - dr*dr
	b := pdx*cdx + pdy*cdy + r0*dr
	c := pdx*pdx + pdy*pdy - r0*r0
	if math.Abs(a) < 1e-9 {
		if b == 0 {
			return 0, false
		}
		t := c / (2 * b)
		return t, r0+t*dr >= 0
	}
	disc := b*b - a*c
	if disc < 0 {
		return 0, false
	}
	sq := math.Sqrt(disc)
	hi, lo := (b+sq)/a, (b-sq)/a
	if hi < lo {
		hi, lo = lo, hi
	}
	for _, t := range [2]float64{hi, lo} {
		if r0+t*dr >= 0 {
			return t, true
		}
	}
	return 0, false
}

func (g *gradient) color(t float64) [4]float64 {
	s := g.stops
	if len(s) == 0 {
		return [4]float64{}
	}
	if t <= s[0].off {
		return s[0].c
	}
	for i := 1; i < len(s); i++ {
		if t < s[i].off {
			a, b := s[i-1], s[i]
			f := (t - a.off) / (b.off - a.off)
			var c [4]float64
			for j := range c {
				c[j] = a.c[j] + (b.c[j]-a.c[j])*f
			}
			return c
		}
	}
	return s[len(s)-1].c
}

// pixels is an image to sample: a pattern, or what drawImage draws.
type pixels struct {
	img        *image.RGBA
	r          image.Rectangle // the part to sample
	repX, repY bool
	smooth     bool
	inv        f64.Aff3 // from the canvas to the pixels of img
}

func (s *pixels) at(x, y float64) [4]float64 {
	u, v := apply(s.inv, x, y)
	if !s.smooth {
		return s.texel(int(math.Floor(u)), int(math.Floor(v)), false)
	}
	u, v = u-0.5, v-0.5
	x0, y0 := math.Floor(u), math.Floor(v)
	fx, fy := u-x0, v-y0
	i, j := int(x0), int(y0)
	a, b := s.texel(i, j, true), s.texel(i+1, j, true)
	c, d := s.texel(i, j+1, true), s.texel(i+1, j+1, true)
	var out [4]float64
	for k := range out {
		out[k] = (a[k]*(1-fx)+b[k]*fx)*(1-fy) + (c[k]*(1-fx)+d[k]*fx)*fy
	}
	return out
}

// texel returns pixel i, j of the part, repeated as it repeats; near
// takes the nearest pixel of the part when it does not.
func (s *pixels) texel(i, j int, near bool) [4]float64 {
	r := s.r
	w, h := r.Dx(), r.Dy()
	if w <= 0 || h <= 0 {
		return [4]float64{}
	}
	i, j = i-r.Min.X, j-r.Min.Y
	if s.repX {
		i = ((i % w) + w) % w
	}
	if s.repY {
		j = ((j % h) + h) % h
	}
	if i < 0 || i >= w || j < 0 || j >= h {
		if !near || s.repX && s.repY {
			return [4]float64{}
		}
		// Within half a pixel of the edge of a part that does not repeat.
		if i < -1 || i > w || j < -1 || j > h {
			return [4]float64{}
		}
		i, j = max(0, min(w-1, i)), max(0, min(h-1, j))
	}
	o := s.img.PixOffset(r.Min.X+i, r.Min.Y+j)
	p := s.img.Pix[o : o+4 : o+4]
	return [4]float64{float64(p[0]) / 255, float64(p[1]) / 255, float64(p[2]) / 255, float64(p[3]) / 255}
}

func apply(m f64.Aff3, x, y float64) (float64, float64) {
	return m[0]*x + m[1]*y + m[2], m[3]*x + m[4]*y + m[5]
}

// toRGBA returns img as an *image.RGBA, the image itself when it is one.
func toRGBA(img image.Image) *image.RGBA {
	if r, ok := img.(*image.RGBA); ok {
		return r
	}
	b := img.Bounds()
	out := image.NewRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			out.Set(x, y, img.At(x, y))
		}
	}
	return out
}

// paintState is what of the state of the context painting takes.
type paintState struct {
	alpha  float64
	op     string
	clip   []float32 // the clip mask over the canvas, nil for none
	shadow [4]float64
	blur   float64
	offX   float64
	offY   float64
}

// boundedOps leave the canvas as it is where the source is transparent;
// the others change all of it.
var boundedOps = map[string]bool{
	"source-over": true, "source-atop": true, "destination-over": true, "destination-out": true, "lighter": true, "xor": true,
	"multiply": true, "screen": true, "overlay": true, "darken": true, "lighten": true, "color-dodge": true, "color-burn": true,
	"hard-light": true, "soft-light": true, "difference": true, "exclusion": true, "hue": true, "saturation": true, "color": true,
	"luminosity": true, "plus-lighter": true,
}

// compositeOps are the operations globalCompositeOperation takes.
var compositeOps = func() map[string]bool {
	m := map[string]bool{"source-in": true, "source-out": true, "destination-in": true, "destination-atop": true, "copy": true}
	for k := range boundedOps {
		if k != "plus-lighter" {
			m[k] = true
		}
	}
	return m
}()

// paintShape paints the coverage cov of rectangle r with src on dst.
func paintShape(dst *image.RGBA, r image.Rectangle, cov []float32, src source, st *paintState) {
	if st.shadow[3] > 0 && (st.blur > 0 || st.offX != 0 || st.offY != 0) {
		paintShadow(dst, r, cov, src, st)
	}
	composite(dst, r, func(x, y int) [4]float64 {
		c := cov[(y-r.Min.Y)*r.Dx()+x-r.Min.X]
		if c == 0 {
			return [4]float64{}
		}
		s := src.at(float64(x)+0.5, float64(y)+0.5)
		k := float64(c) * st.alpha
		return [4]float64{s[0] * k, s[1] * k, s[2] * k, s[3] * k}
	}, st)
}

// composite composites the colours that at gives, premultiplied, within
// r, with the operation and clip of st; outside r the source is
// transparent.
func composite(dst *image.RGBA, r image.Rectangle, at func(x, y int) [4]float64, st *paintState) {
	b := dst.Bounds()
	area := r.Intersect(b)
	if !boundedOps[st.op] {
		area = b
	}
	w := b.Dx()
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			clip := 1.0
			if st.clip != nil {
				if clip = float64(st.clip[(y-b.Min.Y)*w+x-b.Min.X]); clip == 0 {
					continue
				}
			}
			var s [4]float64
			if (image.Point{x, y}).In(r) {
				s = at(x, y)
			}
			o := dst.PixOffset(x, y)
			p := dst.Pix[o : o+4 : o+4]
			d := [4]float64{float64(p[0]) / 255, float64(p[1]) / 255, float64(p[2]) / 255, float64(p[3]) / 255}
			if s[3] == 0 && boundedOps[st.op] {
				continue
			}
			out := blend(st.op, s, d)
			for k := range out {
				v := d[k] + (out[k]-d[k])*clip
				p[k] = uint8(max(0, min(255, math.Round(v*255))))
			}
			// Premultiplied colours are not above their alpha.
			p[0], p[1], p[2] = min(p[0], p[3]), min(p[1], p[3]), min(p[2], p[3])
		}
	}
}

// blend composites s on d, both premultiplied, by op.
func blend(op string, s, d [4]float64) [4]float64 {
	sa, da := s[3], d[3]
	var fs, fd float64 // the factors of Porter and Duff
	switch op {
	case "copy":
		return s
	case "source-in":
		fs, fd = da, 0
	case "source-out":
		fs, fd = 1-da, 0
	case "source-atop":
		fs, fd = da, 1-sa
	case "destination-over":
		fs, fd = 1-da, 1
	case "destination-in":
		fs, fd = 0, sa
	case "destination-out":
		fs, fd = 0, 1-sa
	case "destination-atop":
		fs, fd = 1-da, sa
	case "xor":
		fs, fd = 1-da, 1-sa
	case "lighter", "plus-lighter":
		return [4]float64{min(1, s[0]+d[0]), min(1, s[1]+d[1]), min(1, s[2]+d[2]), min(1, sa+da)}
	case "source-over", "":
		fs, fd = 1, 1-sa
	default:
		// A blend mode: the colour blends where both are, then source-over.
		var out [4]float64
		var cs, cd [3]float64
		for k := range 3 {
			if sa > 0 {
				cs[k] = s[k] / sa
			}
			if da > 0 {
				cd[k] = d[k] / da
			}
		}
		bl := blendColors(op, cs, cd)
		for k := range 3 {
			out[k] = s[k]*(1-da) + d[k]*(1-sa) + sa*da*bl[k]
		}
		out[3] = sa + da*(1-sa)
		return out
	}
	return [4]float64{s[0]*fs + d[0]*fd, s[1]*fs + d[1]*fd, s[2]*fs + d[2]*fd, sa*fs + da*fd}
}

// blendColors is the blend mode op of colours that are not premultiplied.
func blendColors(op string, s, d [3]float64) [3]float64 {
	var out [3]float64
	switch op {
	case "hue":
		return setLum(setSat(s, sat(d)), lum(d))
	case "saturation":
		return setLum(setSat(d, sat(s)), lum(d))
	case "color":
		return setLum(s, lum(d))
	case "luminosity":
		return setLum(d, lum(s))
	}
	for k := range 3 {
		cs, cb := s[k], d[k]
		var v float64
		switch op {
		case "multiply":
			v = cs * cb
		case "screen":
			v = cs + cb - cs*cb
		case "overlay":
			v = hardLight(cb, cs)
		case "darken":
			v = min(cs, cb)
		case "lighten":
			v = max(cs, cb)
		case "color-dodge":
			switch {
			case cb == 0:
				v = 0
			case cs >= 1:
				v = 1
			default:
				v = min(1, cb/(1-cs))
			}
		case "color-burn":
			switch {
			case cb >= 1:
				v = 1
			case cs <= 0:
				v = 0
			default:
				v = 1 - min(1, (1-cb)/cs)
			}
		case "hard-light":
			v = hardLight(cs, cb)
		case "soft-light":
			if cs <= 0.5 {
				v = cb - (1-2*cs)*cb*(1-cb)
			} else {
				dd := math.Sqrt(cb)
				if cb <= 0.25 {
					dd = ((16*cb-12)*cb + 4) * cb
				}
				v = cb + (2*cs-1)*(dd-cb)
			}
		case "difference":
			v = math.Abs(cs - cb)
		case "exclusion":
			v = cs + cb - 2*cs*cb
		default:
			v = cs
		}
		out[k] = v
	}
	return out
}

func hardLight(cs, cb float64) float64 {
	if cs <= 0.5 {
		return cb * 2 * cs
	}
	return cb + (2*cs - 1) - cb*(2*cs-1)
}

func lum(c [3]float64) float64 { return 0.3*c[0] + 0.59*c[1] + 0.11*c[2] }

func setLum(c [3]float64, l float64) [3]float64 {
	d := l - lum(c)
	c = [3]float64{c[0] + d, c[1] + d, c[2] + d}
	l = lum(c)
	n, x := min(c[0], c[1], c[2]), max(c[0], c[1], c[2])
	for k := range c {
		if n < 0 && l != n {
			c[k] = l + (c[k]-l)*l/(l-n)
		}
		if x > 1 && x != l {
			c[k] = l + (c[k]-l)*(1-l)/(x-l)
		}
	}
	return c
}

func sat(c [3]float64) float64 { return max(c[0], c[1], c[2]) - min(c[0], c[1], c[2]) }

func setSat(c [3]float64, s float64) [3]float64 {
	n, x := min(c[0], c[1], c[2]), max(c[0], c[1], c[2])
	var out [3]float64
	if x > n {
		for k := range c {
			out[k] = (c[k] - n) * s / (x - n)
		}
	}
	return out
}

// paintShadow paints the shadow of the coverage cov of r with src.
func paintShadow(dst *image.RGBA, r image.Rectangle, cov []float32, src source, st *paintState) {
	sigma := st.blur / 2
	pad := int(math.Ceil(3 * sigma))
	ox, oy := int(math.Round(st.offX)), int(math.Round(st.offY))
	sr := r.Inset(-pad).Add(image.Pt(ox, oy))
	if !sr.Overlaps(dst.Bounds()) && boundedOps[st.op] {
		return
	}
	w, h := sr.Dx(), sr.Dy()
	if w*h > 1<<24 {
		return
	}
	a := make([]float64, w*h)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := cov[(y-r.Min.Y)*r.Dx()+x-r.Min.X]
			if c == 0 {
				continue
			}
			a[(y+oy-sr.Min.Y)*w+x+ox-sr.Min.X] = float64(c) * src.at(float64(x)+0.5, float64(y)+0.5)[3]
		}
	}
	if sigma > 0 {
		blurAlpha(a, w, h, sigma)
	}
	sh := st.shadow
	composite(dst, sr, func(x, y int) [4]float64 {
		k := a[(y-sr.Min.Y)*w+x-sr.Min.X] * st.alpha
		return [4]float64{sh[0] * k, sh[1] * k, sh[2] * k, sh[3] * k}
	}, st)
}

// blurAlpha blurs an alpha mask of w by h with three box blurs, which
// come close to a Gaussian blur of deviation sigma.
func blurAlpha(a []float64, w, h int, sigma float64) {
	d := int(math.Floor(sigma*3*math.Sqrt(2*math.Pi)/4 + 0.5))
	if d < 1 {
		return
	}
	tmp := make([]float64, max(w, h))
	box := func(get func(i int) float64, set func(i int, v float64), n, lo, hi int) {
		for i := range n {
			tmp[i] = get(i)
		}
		sum := 0.0
		for i := -lo; i < hi; i++ {
			if i >= 0 && i < n {
				sum += tmp[i]
			}
		}
		for i := range n {
			set(i, sum/float64(d))
			if j := i - lo; j >= 0 && j < n {
				sum -= tmp[j]
			}
			if j := i + hi; j >= 0 && j < n {
				sum += tmp[j]
			}
		}
	}
	// Three passes each way: odd sizes centred, even ones one way then the other.
	passes := [3][2]int{{d / 2, d - d/2}, {d - d/2, d / 2}, {d / 2, d - d/2}}
	if d%2 == 1 {
		passes = [3][2]int{{d / 2, d/2 + 1}, {d / 2, d/2 + 1}, {d / 2, d/2 + 1}}
	}
	for _, ps := range passes {
		for y := range h {
			row := a[y*w : (y+1)*w]
			box(func(i int) float64 { return row[i] }, func(i int, v float64) { row[i] = v }, w, ps[0], ps[1])
		}
	}
	for _, ps := range passes {
		for x := range w {
			box(func(i int) float64 { return a[i*w+x] }, func(i int, v float64) { a[i*w+x] = v }, h, ps[0], ps[1])
		}
	}
}

// paintOf reads the source of a paint from JavaScript: an array of r, g,
// b, a in 0-255, or an object of a gradient, pattern or image.
func (p *Page) paintOf(v goja.Value) source {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	if isArray(v) {
		col := rgba(v)
		a := float64(col.A) / 255
		return solid{float64(col.R) / 255 * a, float64(col.G) / 255 * a, float64(col.B) / 255 * a, a}
	}
	o := v.ToObject(p.vm)
	inv, ok := affine(numbers(o.Get("inv")))
	if !ok {
		return nil
	}
	switch kind := o.Get("kind").String(); kind {
	case "linear", "radial", "conic":
		g := &gradient{kind: kind, p: numbers(o.Get("p")), inv: inv}
		if len(g.p) < map[string]int{"linear": 4, "radial": 6, "conic": 3}[kind] {
			return nil
		}
		for _, s := range subpaths(o.Get("stops")) {
			if len(s) == 5 {
				a := max(0, min(255, s[4])) / 255
				g.stops = append(g.stops, stop{s[0], [4]float64{s[1] / 255 * a, s[2] / 255 * a, s[3] / 255 * a, a}})
			}
		}
		slices.SortStableFunc(g.stops, func(a, b stop) int {
			if a.off < b.off {
				return -1
			}
			if a.off > b.off {
				return 1
			}
			return 0
		})
		return g
	case "pattern", "image":
		n := node(o.Get("node"))
		if n == nil {
			return nil
		}
		img := p.imageOf(n)
		if img == nil {
			return nil
		}
		s := &pixels{img: p.rgbaOf(img), inv: inv, smooth: o.Get("smooth").ToBoolean()}
		s.r = s.img.Bounds()
		// The matrix is of the pixels from the corner of the image.
		s.inv[2] += float64(s.r.Min.X)
		s.inv[5] += float64(s.r.Min.Y)
		if kind == "image" {
			if r := numbers(o.Get("r")); len(r) == 4 {
				s.r = image.Rect(int(math.Floor(r[0])), int(math.Floor(r[1])), int(math.Ceil(r[0]+r[2])), int(math.Ceil(r[1]+r[3]))).Add(s.r.Min).Intersect(s.r)
			}
			return s
		}
		rep := o.Get("rep").String()
		s.repX = rep == "repeat" || rep == "repeat-x"
		s.repY = rep == "repeat" || rep == "repeat-y"
		return s
	}
	return nil
}

// rgbaOf returns img as an *image.RGBA, keeping those it made for the
// images of the document.
func (p *Page) rgbaOf(img image.Image) *image.RGBA {
	if r, ok := img.(*image.RGBA); ok {
		return r
	}
	if r := p.rgbas[img]; r != nil {
		return r
	}
	if p.rgbas == nil || len(p.rgbas) >= 16 {
		p.rgbas = map[image.Image]*image.RGBA{}
	}
	r := toRGBA(img)
	p.rgbas[img] = r
	return r
}

func isArray(v goja.Value) bool {
	o, ok := v.(*goja.Object)
	return ok && o.ClassName() == "Array"
}

// affine makes the matrix of a, b, c, d, e, f.
func affine(m []float64) (f64.Aff3, bool) {
	if len(m) != 6 || slices.ContainsFunc(m, func(f float64) bool { return math.IsNaN(f) || math.IsInf(f, 0) }) {
		return f64.Aff3{}, false
	}
	return f64.Aff3{m[0], m[2], m[4], m[1], m[3], m[5]}, true
}

// premul converts a colour to premultiplied values of 0 to 1.
func premul(c color.NRGBA) [4]float64 {
	a := float64(c.A) / 255
	return [4]float64{float64(c.R) / 255 * a, float64(c.G) / 255 * a, float64(c.B) / 255 * a, a}
}
