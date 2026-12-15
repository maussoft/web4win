package engine

import (
	"image"
	"math"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// ShapeOutside is a value of shape-outside other than none: a basic shape
// in a reference box, the box itself, or an image whose opaque part is
// the shape.
type ShapeOutside struct {
	shape *basicShape
	box   string // margin-box, border-box, half-border-box, padding-box or content-box, "" for margin-box
	img   BgImage
}

// parseShapeOutside parses a value of shape-outside.
func (s *Style) parseShapeOutside(v, baseURL string) (*ShapeOutside, bool) {
	lv := strings.ToLower(strings.TrimSpace(v))
	if lv == "none" {
		return nil, true
	}
	f := css.Fields(v)
	if len(f) == 0 || len(f) > 2 {
		return nil, false
	}
	if len(f) == 1 {
		name, _, isFn := css.Func(f[0])
		name = strings.ToLower(name)
		if !isFn || name == "url" || strings.HasSuffix(name, "gradient") || name == "image" || name == "image-set" || name == "-webkit-image-set" || name == "cross-fade" {
			if !shapeBoxKW(strings.ToLower(f[0])) {
				im, ok := s.parseBgImage(f[0], baseURL)
				if !ok || im.none() {
					return nil, false
				}
				return &ShapeOutside{img: im}, true
			}
		}
	}
	so := &ShapeOutside{}
	for _, w := range f {
		lw := strings.ToLower(w)
		if shapeBoxKW(lw) {
			if so.box != "" {
				return nil, false
			}
			so.box = lw
			continue
		}
		if so.shape != nil {
			return nil, false
		}
		sh, ok := s.parseBasicShape(w)
		if !ok {
			return nil, false
		}
		so.shape = sh
	}
	return so, true
}

// shapeBoxKW tells whether w is a <shape-box>.
func shapeBoxKW(w string) bool {
	switch w {
	case "margin-box", "border-box", "padding-box", "content-box", "half-border-box":
		return true
	}
	return false
}

// floatShape is the float area of a float with shape-outside, relative to
// the top left of its margin box: a rounded rectangle, a set of line
// segments or the rows of an image, grown by the shape margin. It is
// clipped to the margin box, w by h.
type floatShape struct {
	w, h   float64
	margin float64
	// A rounded rectangle (inset(), circle(), ellipse() and the boxes).
	rect  *Rect
	radii Radii
	// The outline of a polygon or path.
	segs [][2]Point
	// The rows of an image from y0, each of height rowH, with the extent
	// of what is inside the shape in each; lo > hi for an empty row.
	rows     [][2]float64
	y0, rowH float64
	empty    bool // the shape has no area: it takes no room
}

// floatShape returns the float area of the float k, laid out in a
// containing block cbW wide, or nil when it has none.
func (l *layouter) floatShape(k *Box, cbW float64) *floatShape {
	so := k.st.ShapeOutside
	if so == nil {
		return nil
	}
	mb := k.marginBox()
	fs := &floatShape{w: mb.W, h: mb.H}
	fs.margin = max(0, k.st.ShapeMargin.Resolve(cbW))
	p := &painter{l: l}
	gm := geom{g: p.boxGeom(k, k.borderBox()), margin: k.m}
	rel := func(r Rect) Rect { return Rect{r.X - mb.X, r.Y - mb.Y, r.W, r.H} }
	switch {
	case so.shape != nil:
		box := so.box
		if box == "" {
			box = "margin-box"
		}
		ref, _ := gm.refBox(box)
		sh := so.shape
		switch sh.kind {
		case "inset":
			ir, rad, ok := sh.insetRect(ref)
			if !ok {
				fs.empty = true
				return fs
			}
			r := rel(ir)
			fs.rect, fs.radii = &r, rad
		case "circle", "ellipse":
			cx, cy, rx, ry, ok := sh.ellipse(ref)
			if !ok {
				// A shape without area: with a margin, a circle of
				// the margin around its centre.
				if fs.margin <= 0 {
					fs.empty = true
					return fs
				}
				rx, ry = 0, 0
			}
			r := rel(Rect{cx - rx, cy - ry, 2 * rx, 2 * ry})
			fs.rect, fs.radii = &r, Radii{{rx, ry}, {rx, ry}, {rx, ry}, {rx, ry}}
		default:
			paths, _ := sh.paths(ref)
			for _, pts := range paths {
				for i := range pts {
					a, b := pts[i], pts[(i+1)%len(pts)]
					fs.segs = append(fs.segs, [2]Point{{a.X - mb.X, a.Y - mb.Y}, {b.X - mb.X, b.Y - mb.Y}})
				}
			}
			if len(fs.segs) == 0 {
				fs.empty = true
			}
		}
	case !so.img.none():
		// The image is drawn over the content box, as a replaced element
		// of that size would be.
		cr, _ := gm.g.area("content-box")
		if !l.shapeImage(fs, so.img, k.st, rel(cr)) {
			fs.empty = true
		}
	default:
		ref, rad := gm.refBox(so.box)
		r := rel(ref)
		fs.rect, fs.radii = &r, rad
	}
	if fs.rect != nil && fs.margin > 0 {
		// The margin grows the rectangle and its corners, as a shadow's
		// spread does.
		m := fs.margin
		r := *fs.rect
		fs.rect = &Rect{r.X - m, r.Y - m, r.W + 2*m, r.H + 2*m}
		for i := range fs.radii {
			for j := range fs.radii[i] {
				fs.radii[i][j] += m
			}
		}
		fs.margin = 0
	}
	return fs
}

// shapeImage fills in the rows of fs from the image im drawn over r, with
// the pixels whose alpha is above shape-image-threshold inside. It is
// false when the image has not loaded.
func (l *layouter) shapeImage(fs *floatShape, im BgImage, st *Style, r Rect) bool {
	p := &painter{l: l}
	img, si, _, _, ratio, ok := p.bgNatural(&im, st)
	if !ok || r.W <= 0 || r.H <= 0 {
		return false
	}
	out := p.bgRender(im, img, si, r.W, r.H, ratio, st)
	if out == nil {
		return false
	}
	b := out.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return false
	}
	// The image is stretched over r: each of its rows is a band of r.
	sx, sy := r.W/float64(b.Dx()), r.H/float64(b.Dy())
	th := st.ShapeThreshold
	fs.y0, fs.rowH = r.Y, sy
	fs.rows = make([][2]float64, b.Dy())
	any := false
	for y := b.Min.Y; y < b.Max.Y; y++ {
		lo, hi := math.Inf(1), math.Inf(-1)
		for x := b.Min.X; x < b.Max.X; x++ {
			if alphaAt(out, x, y) > th {
				lo = min(lo, float64(x-b.Min.X))
				hi = max(hi, float64(x-b.Min.X+1))
			}
		}
		if lo <= hi {
			any = true
			fs.rows[y-b.Min.Y] = [2]float64{r.X + lo*sx, r.X + hi*sx}
		} else {
			fs.rows[y-b.Min.Y] = [2]float64{1, -1}
		}
	}
	return any
}

// alphaAt returns the alpha of the pixel at x, y of img, from 0 to 1.
func alphaAt(img image.Image, x, y int) float64 {
	switch m := img.(type) {
	case *image.RGBA:
		return float64(m.Pix[m.PixOffset(x, y)+3]) / 255
	case *image.NRGBA:
		return float64(m.Pix[m.PixOffset(x, y)+3]) / 255
	}
	_, _, _, a := img.At(x, y).RGBA()
	return float64(a) / 0xffff
}

// extent returns the horizontal extent of the float area between y0 and
// y1, relative to the margin box, and false when it has none there.
func (fs *floatShape) extent(y0, y1 float64) (lo, hi float64, ok bool) {
	if fs.empty {
		return 0, 0, false
	}
	y0, y1 = max(y0, 0), min(y1, fs.h)
	if y1 <= y0 {
		return 0, 0, false
	}
	lo, hi = math.Inf(1), math.Inf(-1)
	switch {
	case fs.rect != nil:
		lo, hi = roundRectExtent(*fs.rect, fs.radii, y0, y1)
	case fs.rows != nil:
		lo, hi = fs.rowsExtent(y0, y1)
	default:
		lo, hi = segsExtent(fs.segs, fs.margin, y0, y1)
	}
	lo, hi = max(lo, 0), min(hi, fs.w)
	if lo > hi {
		return 0, 0, false
	}
	return lo, hi, true
}

// roundRectExtent returns the horizontal extent of the rectangle r with
// corners rad between y0 and y1, lo > hi when it has none there.
func roundRectExtent(r Rect, rad Radii, y0, y1 float64) (lo, hi float64) {
	y0, y1 = max(y0, r.Y), min(y1, r.Bottom())
	if y1 <= y0 {
		return 1, -1
	}
	rad = fitRadii(rad, r)
	// The x of a corner of radii rx, ry whose centre is dy above or below
	// the nearest y of the band: how far in from the side it is.
	in := func(rx, ry, dy float64) float64 {
		if rx <= 0 || ry <= 0 || dy <= 0 {
			return 0
		}
		t := min(1, dy/ry)
		return rx - rx*math.Sqrt(1-t*t)
	}
	side := func(top, bot [2]float64) float64 {
		// top and bottom are the radii of the corners of a side.
		ct, cb := r.Y+top[1], r.Bottom()-bot[1]
		if y1 >= ct && y0 <= cb {
			return 0 // the band reaches the straight part
		}
		if y1 < ct {
			return in(top[0], top[1], ct-y1)
		}
		return in(bot[0], bot[1], y0-cb)
	}
	lo = r.X + side(rad[0], rad[3])
	hi = r.Right() - side(rad[1], rad[2])
	return lo, hi
}

// rowsExtent returns the horizontal extent of the rows of an image shape
// between y0 and y1, grown by the margin.
func (fs *floatShape) rowsExtent(y0, y1 float64) (lo, hi float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	m := fs.margin
	i0 := max(0, int(math.Floor((y0-m-fs.y0)/fs.rowH)))
	i1 := min(len(fs.rows)-1, int(math.Ceil((y1+m-fs.y0)/fs.rowH)))
	for i := i0; i <= i1; i++ {
		row := fs.rows[i]
		if row[0] > row[1] {
			continue
		}
		ry0 := fs.y0 + float64(i)*fs.rowH
		ry1 := ry0 + fs.rowH
		d := 0.0
		switch {
		case ry1 <= y0:
			d = y0 - ry1
		case ry0 >= y1:
			d = ry0 - y1
		}
		if m == 0 && (ry1 <= y0 || ry0 >= y1) || d > m {
			continue
		}
		reach := math.Sqrt(m*m - d*d)
		lo, hi = min(lo, row[0]-reach), max(hi, row[1]+reach)
	}
	return lo, hi
}

// segsExtent returns the horizontal extent between y0 and y1 of the
// outline segs grown by the margin m: of all points within m of it.
func segsExtent(segs [][2]Point, m, y0, y1 float64) (lo, hi float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	add := func(x, r float64) {
		lo, hi = min(lo, x-r), max(hi, x+r)
	}
	for _, s := range segs {
		a, b := s[0], s[1]
		if a.Y > b.Y {
			a, b = b, a
		}
		if b.Y < y0-m || a.Y > y1+m {
			continue
		}
		if b.Y == a.Y {
			d := max(0, y0-a.Y, a.Y-y1)
			if d <= m && (m > 0 || a.Y > y0 && a.Y < y1) {
				r := math.Sqrt(m*m - d*d)
				add(min(a.X, b.X), r)
				add(max(a.X, b.X), r)
			}
			continue
		}
		xAt := func(y float64) float64 { return a.X + (b.X-a.X)*(y-a.Y)/(b.Y-a.Y) }
		// The part in the band.
		if c0, c1 := max(a.Y, y0), min(b.Y, y1); c0 < c1 {
			add(xAt(c0), m)
			add(xAt(c1), m)
		}
		if m <= 0 {
			continue
		}
		slope := (b.X - a.X) / (b.Y - a.Y) // dx/dy
		// The parts above and below the band, t from its edge: the
		// largest x+sqrt(m²-t²) and smallest x-sqrt(m²-t²) are where
		// the derivative is 0, or at an end.
		part := func(edge, dir float64) {
			// y = edge + dir*t, for t in [t0, t1].
			ya, yb := a.Y, b.Y
			t0, t1 := (ya-edge)*dir, (yb-edge)*dir
			if t0 > t1 {
				t0, t1 = t1, t0
			}
			t0, t1 = max(t0, 0), min(t1, m)
			if t0 > t1 {
				return
			}
			q := slope * dir // dx/dt
			at := func(t float64) (float64, float64) {
				x := xAt(edge + dir*t)
				return x, math.Sqrt(max(0, m*m-t*t))
			}
			tMax, tMin := 0.0, 0.0
			if q > 0 {
				tMax = m * q / math.Sqrt(1+q*q)
			} else if q < 0 {
				tMin = m * -q / math.Sqrt(1+q*q)
			}
			x, r := at(min(max(tMax, t0), t1))
			hi = max(hi, x+r)
			x, r = at(min(max(tMin, t0), t1))
			lo = min(lo, x-r)
		}
		part(y0, -1)
		part(y1, 1)
	}
	return lo, hi
}

// bottom returns where the float area ends, relative to the margin box.
func (fs *floatShape) bottom() float64 {
	b := 0.0
	switch {
	case fs.empty:
	case fs.rect != nil:
		b = fs.rect.Bottom()
	case fs.rows != nil:
		for i := len(fs.rows) - 1; i >= 0; i-- {
			if fs.rows[i][0] <= fs.rows[i][1] {
				b = fs.y0 + float64(i+1)*fs.rowH + fs.margin
				break
			}
		}
	default:
		b = math.Inf(-1)
		for _, s := range fs.segs {
			b = max(b, s[0].Y, s[1].Y)
		}
		b += fs.margin
	}
	return min(max(b, 0), fs.h)
}
