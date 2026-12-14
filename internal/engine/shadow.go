package engine

import (
	"image"
	"math"
	"slices"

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
// the ends that are not the box's.
func (p *painter) sliceShadows(st *Style, g bgBox, first, last bool, inset bool) {
	if len(st.Shadows) == 0 {
		return
	}
	if first && last || st.DecoClone {
		p.shadows(st, g, inset)
		return
	}
	e := 0.0
	for _, sh := range st.Shadows {
		e = max(e, math.Abs(sh.X)+math.Abs(sh.Spread)+2*sh.Blur+1)
	}
	o := g.r
	clip := Rect{o.X - e, o.Y - e, o.W + 2*e, o.H + 2*e}
	if !first {
		g.r.X, g.r.W = g.r.X-e, g.r.W+e
		clip.X, clip.W = o.X, clip.Right()-o.X
	}
	if !last {
		g.r.W += e
		clip.W = o.Right() - clip.X
	}
	p.pushClip(clip)
	p.shadows(st, g, inset)
	p.popClip()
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
	if spts != nil || cpts != nil {
		p.emitShadow(b, shadowDraw(b, shape, srad, spts, blur, invert, clip, crad, cpts, clipOut, c))
		return
	}
	// The boxes of a page often have the same shadow: it is drawn once for
	// those of a size, at the same place within a pixel.
	ox, oy := float64(b.Min.X), float64(b.Min.Y)
	key := shadowKey{b.Dx(), b.Dy(), shape.Translate(-ox, -oy), clip.Translate(-ox, -oy), srad, crad, blur, invert, clipOut, c}
	d := p.l.doc
	img, ok := d.shadowImgs[key]
	if !ok {
		if key.w*key.h > 1<<18 {
			img = shadowSliced(key)
		} else {
			img = shadowDraw(b, shape, srad, nil, blur, invert, clip, crad, nil, clipOut, c)
		}
		if d.shadowImgs == nil || len(d.shadowImgs) > 256 {
			d.shadowImgs = map[shadowKey]*image.RGBA{}
		}
		d.shadowImgs[key] = img
	}
	p.emitShadow(b, img)
}

// shadowKey is what a shadow drawn by shadowImage depends on: the size of
// the image, and the rest relative to its top left corner.
type shadowKey struct {
	w, h            int
	shape, clip     Rect
	srad, crad      Radii
	blur            float64
	invert, clipOut bool
	c               css.Color
}

// shadowSliced draws the shadow k, or returns nil when nothing of it shows.
// Along the straight edges of a large box all rows or columns of the
// shadow are the same: a box without most of them is drawn, and the row
// and column in the middle are repeated. A few pixels may round to one
// step of 255 more or less than when all of it is drawn.
func shadowSliced(k shadowKey) *image.RGBA {
	reach := 0 // how far the blur reaches
	if k.blur/2 >= 0.25 {
		reach = int(math.Ceil(k.blur/2*3)) + 3
	}
	// span returns a row or column after which n others are the same, for
	// the range of the shape and the clip and their corners there.
	span := func(size int, s0, s1, sr0, sr1, c0, c1, cr0, cr1 float64) (at, n int) {
		lo := max(0, int(math.Ceil(max(s0+max(0, sr0), 0)))+reach, int(math.Ceil(c0+max(0, cr0))))
		hi := min(size, int(math.Floor(min(s1-max(0, sr1), float64(size))))-reach, int(math.Floor(c1-max(0, cr1))))
		if n = hi - lo - 3; n < 16 {
			return 0, 0
		}
		return lo + 1, n
	}
	s, c, sr, cr := k.shape, k.clip, k.srad, k.crad
	x, nx := span(k.w, s.X, s.Right(), max(sr[0][0], sr[3][0]), max(sr[1][0], sr[2][0]), c.X, c.Right(), max(cr[0][0], cr[3][0]), max(cr[1][0], cr[2][0]))
	y, ny := span(k.h, s.Y, s.Bottom(), max(sr[0][1], sr[1][1]), max(sr[2][1], sr[3][1]), c.Y, c.Bottom(), max(cr[0][1], cr[1][1]), max(cr[2][1], cr[3][1]))
	s.W, s.H, c.W, c.H = s.W-float64(nx), s.H-float64(ny), c.W-float64(nx), c.H-float64(ny)
	small := shadowDraw(image.Rect(0, 0, k.w-nx, k.h-ny), s, sr, nil, k.blur, k.invert, c, cr, nil, k.clipOut, k.c)
	if small == nil || nx == 0 && ny == 0 {
		return small
	}
	img := image.NewRGBA(image.Rect(0, 0, k.w, k.h))
	for i := range k.h {
		dst := img.Pix[i*img.Stride:][:img.Stride]
		if i > y && i <= y+ny {
			copy(dst, img.Pix[y*img.Stride:][:img.Stride])
			continue
		}
		j := i
		if i > y+ny {
			j -= ny
		}
		src := small.Pix[j*small.Stride:][:small.Stride]
		copy(dst, src[:(x+1)*4])
		if px := src[x*4:][:4]; px[3] != 0 {
			for q := x + 1; q <= x+nx; q++ {
				copy(dst[q*4:], px)
			}
		}
		copy(dst[(x+1+nx)*4:], src[(x+1)*4:])
	}
	return img
}

// shadowDraw draws the shadow of shadowImage, or returns nil when nothing
// of it shows.
func shadowDraw(b image.Rectangle, shape Rect, srad Radii, spts []Point, blur float64, invert bool, clip Rect, crad Radii, cpts []Point, clipOut bool, c css.Color) *image.RGBA {
	sigma := blur / 2
	ext := 0
	if sigma >= 0.25 {
		ext = int(math.Ceil(sigma * 3))
	}
	m := coverage(b.Inset(-ext), shape, srad, spts)
	cm := coverage(b, clip, crad, cpts)
	return shadowPixels(b, m, sigma, invert, cm, clipOut, c)
}

// emitShadow paints img in the pixels b, if not nil.
func (p *painter) emitShadow(b image.Rectangle, img *image.RGBA) {
	if img != nil {
		p.emit(Op{Kind: OpImage, R: Rect{float64(b.Min.X), float64(b.Min.Y), float64(b.Dx()), float64(b.Dy())}, Img: img})
	}
}

// shadowPixels returns a shadow in the pixels b as an image, or nil when
// nothing of it shows: m is the coverage of the shape in b and as far
// around it as a blur of sigma reaches, cm that of the clip in b. See
// shadowImage.
func shadowPixels(b image.Rectangle, m []float32, sigma float64, invert bool, cm []float32, clipOut bool, c css.Color) *image.RGBA {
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
		ms := m[(y+ext)*e.Dx()+ext:][:b.Dx()]
		pix := img.Pix[y*img.Stride:][:img.Stride]
		for x, k := range cm[y*b.Dx():][:b.Dx()] {
			if clipOut {
				k = 1 - k
			}
			if k == 0 {
				continue
			}
			v := ms[x]
			if invert {
				v = 1 - v
			}
			al := max(0, min(1, float64(v*k))) * a
			if al < 0.5 {
				continue
			}
			any = true
			px := pix[x*4:][:4]
			px[0] = uint8(float64(c.R)*al/255 + 0.5)
			px[1] = uint8(float64(c.G)*al/255 + 0.5)
			px[2] = uint8(float64(c.B)*al/255 + 0.5)
			px[3] = uint8(al + 0.5)
		}
	}
	if !any {
		return nil
	}
	return img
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
	if pts == nil {
		// The rows between the corners are the same: one is drawn.
		lo := max(b.Min.Y, int(math.Ceil(r.Y+max(0, rad[0][1], rad[1][1])))+1)
		hi := min(b.Max.Y, int(math.Floor(r.Bottom()-max(0, rad[2][1], rad[3][1])))-1)
		if n := hi - lo - 1; n >= 8 {
			b.Max.Y -= n
			r.H -= float64(n)
			part := coverageRound(b, r, rad)
			at := (lo - b.Min.Y) * w
			copy(out, part[:at+w])
			for i := range n {
				copy(out[at+(i+1)*w:], part[at:at+w])
			}
			copy(out[at+(n+1)*w:], part[at+w:])
			return out
		}
		return coverageRound(b, r, rad)
	}
	return coveragePath(b, pts)
}

// coverageRound is coverage of r with its corners drawn as a whole.
func coverageRound(b image.Rectangle, r Rect, rad Radii) []float32 {
	return coveragePath(b, roundPath(r, rad))
}

// coveragePath is coverage of the outline pts.
func coveragePath(b image.Rectangle, pts []Point) []float32 {
	w, h := b.Dx(), b.Dy()
	z := NewRasterizer(w, h)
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
		blurRows(m, tmp, w, h, r)
		blurColumns(tmp, m, w, h, r)
	}
}

// blurRows blurs the rows of the w by h values src into dst with a box
// 2r+1 wide.
func blurRows(src, dst []float32, w, h, r int) {
	inv := 1 / float32(2*r+1)
	for y := range h {
		in, out := src[y*w:(y+1)*w], dst[y*w:(y+1)*w]
		if y > 0 && slices.Equal(in, src[(y-1)*w:y*w]) {
			copy(out, dst[(y-1)*w:y*w]) // as between the corners of a box
			continue
		}
		var sum float32
		for _, v := range in[:min(r, w)] {
			sum += v
		}
		for x := range out {
			if j := x + r; j < w {
				sum += in[j]
			}
			if j := x - r - 1; j >= 0 {
				sum -= in[j]
			}
			out[x] = sum * inv
		}
	}
}

// blurColumns blurs the columns of the w by h values src into dst with a
// box 2r+1 high. It goes row by row, which is faster than column by
// column: the values of a row are next to each other.
func blurColumns(src, dst []float32, w, h, r int) {
	inv := 1 / float32(2*r+1)
	sums := make([]float32, w)
	add := func(y int) {
		for x, v := range src[y*w : (y+1)*w] {
			sums[x] += v
		}
	}
	for y := range min(r, h) {
		add(y)
	}
	for y := range h {
		if y+r < h {
			add(y + r)
		}
		if j := y - r - 1; j >= 0 {
			for x, v := range src[j*w : (j+1)*w] {
				sums[x] -= v
			}
		}
		out := dst[y*w : (y+1)*w]
		for x, v := range sums {
			out[x] = v * inv
		}
	}
}
