package engine

import (
	"image"
	"math"

	"github.com/maussoft/web4win/internal/css"
)

// spreadRadii returns the radii of a shadow made larger by spread s (or
// smaller when s is negative). A small radius grows less, so that a sharp
// corner stays sharp.
func spreadRadii(rad Radii, s float64) Radii {
	out := rad
	for i := range out {
		for j := range 2 {
			out[i][j] = spreadRadius(rad[i][j], s)
		}
	}
	return out
}

// spreadRadius returns radius r made larger by spread s, as spreadRadii
// does for each radius of a shadow.
func spreadRadius(r, s float64) float64 {
	switch {
	case r <= 0:
		return r
	case s < 0:
		return max(0, r+s)
	case r < s:
		q := r/s - 1
		return r + s*(1+q*q*q)
	}
	return r + s
}

// minusRect returns the parts of a outside b.
func minusRect(a, b Rect) []Rect {
	in := a.Intersect(b)
	if in.W <= 0 || in.H <= 0 {
		return []Rect{a}
	}
	var out []Rect
	add := func(r Rect) {
		if r.W > 0 && r.H > 0 {
			out = append(out, r)
		}
	}
	add(Rect{a.X, a.Y, a.W, in.Y - a.Y})
	add(Rect{a.X, in.Bottom(), a.W, a.Bottom() - in.Bottom()})
	add(Rect{a.X, in.Y, in.X - a.X, in.H})
	add(Rect{in.Right(), in.Y, a.Right() - in.Right(), in.H})
	return out
}

// shadows paints the outer shadows of a box (under its background) or the
// inner ones (over it). The first shadow is on top.
func (p *painter) shadows(st *Style, g bgBox, inset bool) {
	for i := len(st.Shadows) - 1; i >= 0; i-- {
		sh := st.Shadows[i]
		if sh.Inset != inset {
			continue
		}
		c := sh.Color
		if sh.Cur {
			c = st.Color
		}
		if c.A == 0 {
			continue
		}
		if st.BorderShape != nil {
			p.shapeShadow(st.BorderShape.geometry(st, g), sh, c)
			continue
		}
		if inset {
			p.innerShadow(sh, c, g)
		} else {
			p.outerShadow(st, sh, c, g)
		}
	}
}

// sliceShadows paints the shadows of a fragment of an inline box. When
// box-decoration-break is slice, they are those of the whole box, cut at
// the ends that are not the box's, the sides in cut.
func (p *painter) sliceShadows(st *Style, g bgBox, cut [4]bool, inset bool) {
	if len(st.Shadows) == 0 {
		return
	}
	if cut == [4]bool{} || st.DecoClone {
		p.shadows(st, g, inset)
		return
	}
	e := 0.0
	for _, sh := range st.Shadows {
		e = max(e, math.Abs(sh.X)+math.Abs(sh.Spread)+2*sh.Blur+1)
	}
	// The sides of the clip are those of the fragment where it is cut,
	// where the box goes on.
	var in, out [4]float64
	for i, c := range cut {
		if c {
			out[i] = e
		} else {
			in[i] = e
		}
	}
	clip := growRect(g.r, in)
	g.r = growRect(g.r, out)
	p.pushClip(clip)
	p.shadows(st, g, inset)
	p.popClip()
}

// growRect returns r with each side moved out by by.
func growRect(r Rect, by [4]float64) Rect {
	return Rect{r.X - by[3], r.Y - by[0], r.W + by[1] + by[3], r.H + by[0] + by[2]}
}

// outerShadow paints a shadow outside the border box.
func (p *painter) outerShadow(st *Style, sh Shadow, c css.Color, g bgBox) {
	s := sh.Spread
	shape := Rect{g.r.X + sh.X - s, g.r.Y + sh.Y - s, g.r.W + 2*s, g.r.H + 2*s}
	if shape.W <= 0 || shape.H <= 0 {
		return
	}
	rad := spreadRadii(g.radii, s)
	if !g.radii.zero() {
		// A radius in percent is of the shadow, so that a circle stays one.
		pr := usedRadii(st, Rect{0, 0, shape.W, shape.H})
		for i, c := range st.Radius {
			for j := range 2 {
				if c[j].Pct != 0 {
					rad[i][j] = pr[i][j]
				}
			}
		}
	}
	if sh.Blur <= 0 && rad.zero() && g.radii.zero() {
		for _, r := range minusRect(shape, g.r) {
			p.emit(Op{Kind: OpFill, R: r, Color: c})
		}
		return
	}
	var spts, cpts []Point
	if g.shape != nil && !g.radii.zero() {
		// The corners offset from those of the border box by the spread.
		moved := Rect{g.r.X + sh.X, g.r.Y + sh.Y, g.r.W, g.r.H}
		spts = contourPath(moved, g.radii, *g.shape, [4]float64{-s, -s, -s, -s})
		cpts = contourPath(g.r, g.radii, *g.shape, [4]float64{})
	}
	ext := math.Ceil(sh.Blur * 1.5)
	b := image.Rect(int(math.Floor(shape.X-ext)), int(math.Floor(shape.Y-ext)), int(math.Ceil(shape.Right()+ext)), int(math.Ceil(shape.Bottom()+ext)))
	p.shadowImage(b, shape, rad, spts, sh.Blur, false, g.r, g.radii, cpts, true, c)
}

// innerShadow paints a shadow inside the padding box.
func (p *painter) innerShadow(sh Shadow, c css.Color, g bgBox) {
	pad, prad := g.area("padding-box")
	if pad.W <= 0 || pad.H <= 0 {
		return
	}
	s := sh.Spread
	hole := Rect{pad.X + sh.X + s, pad.Y + sh.Y + s, pad.W - 2*s, pad.H - 2*s}
	hrad := spreadRadii(prad, -s)
	if sh.Blur <= 0 && prad.zero() {
		if hole.W <= 0 || hole.H <= 0 {
			p.emit(Op{Kind: OpFill, R: pad, Color: c})
			return
		}
		if hrad.zero() {
			for _, r := range minusRect(pad, hole) {
				p.emit(Op{Kind: OpFill, R: r.Intersect(pad), Color: c})
			}
			return
		}
	}
	var hpts, ppts []Point
	if g.shape != nil && !g.radii.zero() {
		// The corners offset from those of the border box by the border
		// and the spread.
		moved := Rect{g.r.X + sh.X, g.r.Y + sh.Y, g.r.W, g.r.H}
		bw := g.bw
		hpts = contourPath(moved, g.radii, *g.shape, [4]float64{bw[0] + s, bw[1] + s, bw[2] + s, bw[3] + s})
		ppts = g.areaPath("padding-box")
		if hpts == nil {
			hpts = []Point{}
		}
	}
	b := image.Rect(int(math.Floor(pad.X)), int(math.Floor(pad.Y)), int(math.Ceil(pad.Right())), int(math.Ceil(pad.Bottom())))
	p.shadowImage(b, hole, hrad, hpts, sh.Blur, true, pad, prad, ppts, false, c)
}

// shadowImage paints a shadow in the pixels b as an image: the shape with
// its corners, blurred, or what is outside the shape when invert is set;
// kept to the inside of clip, or to its outside when clipOut is set.
// The outlines spts and cpts, when not nil, take the place of the shape
// and the clip with their corners.
func (p *painter) shadowImage(b image.Rectangle, shape Rect, srad Radii, spts []Point, blur float64, invert bool, clip Rect, crad Radii, cpts []Point, clipOut bool, c css.Color) {
	if b.Empty() || b.Dx()*b.Dy() > 1<<23 {
		return
	}
	sigma := blur / 2
	ext := 0
	if sigma >= 0.25 {
		ext = int(math.Ceil(sigma * 3))
	}
	e := b.Inset(-ext)
	m := coverage(e, shape, srad, spts)
	cm := coverage(b, clip, crad, cpts)
	p.shadowPixels(b, m, sigma, invert, cm, clipOut, c)
}

// shadowPixels paints a shadow in the pixels b as an image: m is the
// coverage of the shape in b and as far around it as a blur of sigma
// reaches, cm that of the clip in b. See shadowImage.
func (p *painter) shadowPixels(b image.Rectangle, m []float32, sigma float64, invert bool, cm []float32, clipOut bool, c css.Color) {
	ext := 0
	if sigma >= 0.25 {
		ext = int(math.Ceil(sigma * 3))
	}
	e := b.Inset(-ext)
	if ext > 0 {
		gaussBlur(m, e.Dx(), e.Dy(), sigma)
	}
	a := float64(c.A)
	img := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	any := false
	for y := range b.Dy() {
		for x := range b.Dx() {
			v := m[(y+ext)*e.Dx()+x+ext]
			if invert {
				v = 1 - v
			}
			k := cm[y*b.Dx()+x]
			if clipOut {
				k = 1 - k
			}
			al := max(0, min(1, float64(v*k))) * a
			if al < 0.5 {
				continue
			}
			any = true
			i := y*img.Stride + x*4
			img.Pix[i] = uint8(float64(c.R)*al/255 + 0.5)
			img.Pix[i+1] = uint8(float64(c.G)*al/255 + 0.5)
			img.Pix[i+2] = uint8(float64(c.B)*al/255 + 0.5)
			img.Pix[i+3] = uint8(al + 0.5)
		}
	}
	if any {
		p.emit(Op{Kind: OpImage, R: Rect{float64(b.Min.X), float64(b.Min.Y), float64(b.Dx()), float64(b.Dy())}, Img: img})
	}
}

// coverage returns how much of each pixel of b is inside r with corners
// rad, from 0 to 1, row by row; or inside the outline pts, when it is not
// nil.
func coverage(b image.Rectangle, r Rect, rad Radii, pts []Point) []float32 {
	w, h := b.Dx(), b.Dy()
	out := make([]float32, w*h)
	if r.W <= 0 || r.H <= 0 || pts != nil && len(pts) < 3 {
		return out
	}
	if pts == nil && rad.zero() {
		// Exact for a rectangle: the overlap of each pixel.
		ox, oy := float64(b.Min.X), float64(b.Min.Y)
		cov := func(i int, lo, hi float64) float32 {
			return float32(max(0, min(float64(i+1), hi)-max(float64(i), lo)))
		}
		xs := make([]float32, w)
		for x := range w {
			xs[x] = cov(x, r.X-ox, r.Right()-ox)
		}
		for y := range h {
			cy := cov(y, r.Y-oy, r.Bottom()-oy)
			if cy == 0 {
				continue
			}
			for x := range w {
				out[y*w+x] = xs[x] * cy
			}
		}
		return out
	}
	z := NewRasterizer(w, h)
	if pts == nil {
		pts = roundPath(r, rad)
	}
	ox, oy := float64(b.Min.X), float64(b.Min.Y)
	z.MoveTo(float32(pts[0].X-ox), float32(pts[0].Y-oy))
	for _, pt := range pts[1:] {
		z.LineTo(float32(pt.X-ox), float32(pt.Y-oy))
	}
	z.ClosePath()
	return maskCoverage(z, w, h)
}

// gaussBlur blurs the w by h values in m, approximating a Gaussian blur of
// standard deviation sigma with three box blurs.
// GaussBlur blurs the w by h values m as a shadow is by blur radius
// blur: with a Gaussian of half that as its standard deviation.
func GaussBlur(m []float32, w, h int, blur float64) {
	if sigma := blur / 2; sigma >= 0.25 {
		gaussBlur(m, w, h, sigma)
	}
}

func gaussBlur(m []float32, w, h int, sigma float64) {
	// The sizes of the boxes, as in "Fast Almost-Gaussian Filtering".
	n := 3.0
	wIdeal := math.Sqrt(12*sigma*sigma/n + 1)
	wl := int(math.Floor(wIdeal))
	if wl%2 == 0 {
		wl--
	}
	wu := wl + 2
	mIdeal := (12*sigma*sigma - n*float64(wl*wl) - 4*n*float64(wl) - 3*n) / (-4*float64(wl) - 4)
	mm := int(math.Round(mIdeal))
	tmp := make([]float32, len(m))
	for i := range 3 {
		size := wu
		if i < mm {
			size = wl
		}
		r := (size - 1) / 2
		if r <= 0 {
			continue
		}
		boxBlur(m, tmp, w, h, r, 1, w)
		boxBlur(tmp, m, h, w, r, w, 1)
	}
}

// boxBlur blurs lines of src into dst with a box 2r+1 wide: n lines of
// length values each, the values step apart and the lines stride apart.
func boxBlur(src, dst []float32, length, n, r, step, stride int) {
	inv := 1 / float32(2*r+1)
	for line := range n {
		base := line * stride
		var sum float32
		for i := -r - 1; i < r; i++ {
			if i >= 0 && i < length {
				sum += src[base+i*step]
			}
		}
		for i := range length {
			if j := i + r; j < length {
				sum += src[base+j*step]
			}
			if j := i - r - 1; j >= 0 {
				sum -= src[base+j*step]
			}
			dst[base+i*step] = sum * inv
		}
	}
}
