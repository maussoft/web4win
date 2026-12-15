package raster

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"sort"

	tsfont "github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/font/opentype/tables"
	"golang.org/x/image/vector"
)

// The color glyphs of version 1 of COLR are graphs of paints: layers,
// glyph outlines that clip what they paint, solid colors, gradients,
// transforms and composition. They are drawn here into an image of
// premultiplied colors, in the space of the font with y up, mapped onto
// the pixels of the face.

// affine2 maps x, y to a*x + c*y + e, b*x + d*y + f.
type affine2 struct{ a, b, c, d, e, f float64 }

func (m affine2) apply(x, y float64) (float64, float64) {
	return m.a*x + m.c*y + m.e, m.b*x + m.d*y + m.f
}

// then returns m applied after n: the map of n, then that of m.
func (m affine2) then(n affine2) affine2 {
	return affine2{
		a: m.a*n.a + m.c*n.b, b: m.b*n.a + m.d*n.b,
		c: m.a*n.c + m.c*n.d, d: m.b*n.c + m.d*n.d,
		e: m.a*n.e + m.c*n.f + m.e, f: m.b*n.e + m.d*n.f + m.f,
	}
}

func (m affine2) invert() (affine2, bool) {
	det := m.a*m.d - m.b*m.c
	if math.Abs(det) < 1e-12 {
		return affine2{}, false
	}
	a, b, c, d := m.d/det, -m.b/det, -m.c/det, m.a/det
	return affine2{a: a, b: b, c: c, d: d, e: -(a*m.e + c*m.f), f: -(b*m.e + d*m.f)}, true
}

// colrLayer is a rectangle of premultiplied colors, 0 to 1.
type colrLayer struct {
	r   image.Rectangle
	pix []float32 // r, g, b, a for each pixel
}

func newColrLayer(r image.Rectangle) *colrLayer {
	return &colrLayer{r: r, pix: make([]float32, 4*r.Dx()*r.Dy())}
}

// over puts l on top of dst, through the coverage mask when it is not nil.
func (dst *colrLayer) over(l *colrLayer, mask *image.Alpha) {
	for i := 0; i < len(dst.pix); i += 4 {
		k := float32(1)
		if mask != nil {
			p := i / 4
			k = float32(mask.Pix[p]) / 255
			if k == 0 {
				continue
			}
		}
		sa := l.pix[i+3] * k
		for j := range 4 {
			dst.pix[i+j] = l.pix[i+j]*k + dst.pix[i+j]*(1-sa)
		}
	}
}

// colrPainter draws the paints of a face onto a layer.
type colrPainter struct {
	f     *tsFace
	text  color.NRGBA // for palette entry 0xFFFF
	layer image.Rectangle
	depth int
}

// drawColorV1 draws the color glyph of version 1 of COLR that p paints
// with its origin at x, y.
func (f *tsFace) drawColorV1(ct *colorTarget, gid tsfont.GID, p tables.PaintTable, x, y int) bool {
	key := colrKey{gid, ct.text, ct.aliased}
	m, ok := f.colrImages[key]
	if !ok {
		m = f.renderColrV1(gid, p, ct.text, ct.aliased)
		if f.colrImages == nil || len(f.colrImages) > 1000 {
			f.colrImages = map[colrKey]*image.RGBA{}
		}
		f.colrImages[key] = m
	}
	if m != nil {
		draw.Draw(ct.dst, m.Rect.Add(image.Pt(x, y)), m, m.Rect.Min, draw.Over)
	}
	return true
}

// colrKey tells the images of color glyphs apart.
type colrKey struct {
	gid     tsfont.GID
	text    color.NRGBA
	aliased bool
}

// renderColrV1 returns the image of the color glyph gid, with the origin
// of the glyph at 0, 0, or nil when it paints nothing.
func (f *tsFace) renderColrV1(gid tsfont.GID, p tables.PaintTable, text color.NRGBA, aliased bool) *image.RGBA {
	// Font units to pixels, y down.
	dev := affine2{a: f.scale, d: -f.scale}
	var r image.Rectangle
	if cb, ok := f.face.COLR.ClipList.Search(tables.GlyphID(gid)); ok {
		var x0, y0, x1, y1 float64
		switch b := cb.(type) {
		case tables.ClipBoxFormat1:
			x0, y0, x1, y1 = float64(b.XMin), float64(b.YMin), float64(b.XMax), float64(b.YMax)
		case tables.ClipBoxFormat2:
			x0, y0, x1, y1 = float64(b.XMin), float64(b.YMin), float64(b.XMax), float64(b.YMax)
		}
		r = image.Rect(int(math.Floor(x0*f.scale)), int(math.Floor(-y1*f.scale)), int(math.Ceil(x1*f.scale)), int(math.Ceil(-y0*f.scale)))
	} else {
		// Without a clip box: the em square and the advance, with room
		// around them.
		em := f.size
		adv := float64(f.face.HorizontalAdvance(gid)) * f.scale
		r = image.Rect(int(-em/2), int(-1.5*em), int(math.Ceil(adv+em/2)), int(em))
	}
	if r.Empty() || r.Dx() > 4096 || r.Dy() > 4096 {
		return nil
	}
	cp := &colrPainter{f: f, text: text, layer: r}
	l := newColrLayer(r)
	cp.paint(l, p, dev, aliased)
	out := image.NewRGBA(r)
	for i := 0; i < len(l.pix); i += 4 {
		for j := range 4 {
			out.Pix[i+j] = uint8(math.Round(float64(max(0, min(1, l.pix[i+j]))) * 255))
		}
	}
	return out
}

func f214(v tables.Fixed214) float64 { return float64(v) / (1 << 14) }

// paint draws the paint p onto l, with m mapping its space to pixels.
func (cp *colrPainter) paint(l *colrLayer, p tables.PaintTable, m affine2, aliased bool) {
	cp.depth++
	defer func() { cp.depth-- }()
	if cp.depth > 64 {
		return
	}
	colr := cp.f.face.COLR
	sub := func(q tables.PaintTable, t affine2) { cp.paint(l, q, m.then(t), aliased) }
	rot := func(a float64) affine2 {
		s, c := math.Sincos(a * math.Pi)
		return affine2{a: c, b: s, c: -s, d: c}
	}
	around := func(t affine2, cx, cy int16) affine2 {
		x, y := float64(cx), float64(cy)
		return affine2{a: 1, d: 1, e: x, f: y}.then(t).then(affine2{a: 1, d: 1, e: -x, f: -y})
	}
	skew := func(ax, ay float64) affine2 {
		return affine2{a: 1, b: math.Tan(ay * math.Pi), c: -math.Tan(ax * math.Pi), d: 1}
	}
	switch q := p.(type) {
	case tables.PaintColrLayers:
		layers, err := colr.LayerList.Resolve(q)
		if err != nil {
			return
		}
		for _, c := range layers {
			cp.paint(l, c, m, aliased)
		}
	case tables.PaintSolid:
		cp.fill(l, nil, m, cp.color(q.PaletteIndex, f214(q.Alpha)))
	case tables.PaintVarSolid:
		cp.fill(l, nil, m, cp.color(q.PaletteIndex, f214(q.Alpha)))
	case tables.PaintLinearGradient:
		cp.linear(l, m, q.ColorLine.Extend, stopsOf(q.ColorLine.ColorStops), q.X0, q.Y0, q.X1, q.Y1, q.X2, q.Y2)
	case tables.PaintVarLinearGradient:
		cp.linear(l, m, q.ColorLine.Extend, varStopsOf(q.ColorLine.ColorStops), q.X0, q.Y0, q.X1, q.Y1, q.X2, q.Y2)
	case tables.PaintRadialGradient:
		cp.radial(l, m, q.ColorLine.Extend, stopsOf(q.ColorLine.ColorStops), q.X0, q.Y0, q.Radius0, q.X1, q.Y1, q.Radius1)
	case tables.PaintVarRadialGradient:
		cp.radial(l, m, q.ColorLine.Extend, varStopsOf(q.ColorLine.ColorStops), q.X0, q.Y0, q.Radius0, q.X1, q.Y1, q.Radius1)
	case tables.PaintSweepGradient:
		cp.sweep(l, m, q.ColorLine.Extend, stopsOf(q.ColorLine.ColorStops), q.CenterX, q.CenterY, q.StartAngle, q.EndAngle)
	case tables.PaintVarSweepGradient:
		cp.sweep(l, m, q.ColorLine.Extend, varStopsOf(q.ColorLine.ColorStops), q.CenterX, q.CenterY, q.StartAngle, q.EndAngle)
	case tables.PaintGlyph:
		mask := cp.glyphMask(tsfont.GID(q.GlyphID), m, aliased)
		if mask == nil {
			return
		}
		in := newColrLayer(l.r)
		cp.paint(in, q.Paint, m, aliased)
		l.over(in, mask)
	case tables.PaintColrGlyph:
		if g, ok := colr.Search(tables.GlyphID(q.GlyphID)); ok {
			cp.paint(l, g, m, aliased)
		}
	case tables.PaintTransform:
		t := q.Transform
		sub(q.Paint, affine2{float64(t.Xx), float64(t.Yx), float64(t.Xy), float64(t.Yy), float64(t.Dx), float64(t.Dy)})
	case tables.PaintVarTransform:
		t := q.Transform
		sub(q.Paint, affine2{float64(t.Xx), float64(t.Yx), float64(t.Xy), float64(t.Yy), float64(t.Dx), float64(t.Dy)})
	case tables.PaintTranslate:
		sub(q.Paint, affine2{a: 1, d: 1, e: float64(q.Dx), f: float64(q.Dy)})
	case tables.PaintVarTranslate:
		sub(q.Paint, affine2{a: 1, d: 1, e: float64(q.Dx), f: float64(q.Dy)})
	case tables.PaintScale:
		sub(q.Paint, affine2{a: f214(q.ScaleX), d: f214(q.ScaleY)})
	case tables.PaintVarScale:
		sub(q.Paint, affine2{a: f214(q.ScaleX), d: f214(q.ScaleY)})
	case tables.PaintScaleAroundCenter:
		sub(q.Paint, around(affine2{a: f214(q.ScaleX), d: f214(q.ScaleY)}, q.CenterX, q.CenterY))
	case tables.PaintVarScaleAroundCenter:
		sub(q.Paint, around(affine2{a: f214(q.ScaleX), d: f214(q.ScaleY)}, q.CenterX, q.CenterY))
	case tables.PaintScaleUniform:
		sub(q.Paint, affine2{a: f214(q.Scale), d: f214(q.Scale)})
	case tables.PaintVarScaleUniform:
		sub(q.Paint, affine2{a: f214(q.Scale), d: f214(q.Scale)})
	case tables.PaintScaleUniformAroundCenter:
		sub(q.Paint, around(affine2{a: f214(q.Scale), d: f214(q.Scale)}, q.CenterX, q.CenterY))
	case tables.PaintVarScaleUniformAroundCenter:
		sub(q.Paint, around(affine2{a: f214(q.Scale), d: f214(q.Scale)}, q.CenterX, q.CenterY))
	case tables.PaintRotate:
		sub(q.Paint, rot(f214(q.Angle)))
	case tables.PaintVarRotate:
		sub(q.Paint, rot(f214(q.Angle)))
	case tables.PaintRotateAroundCenter:
		sub(q.Paint, around(rot(f214(q.Angle)), q.CenterX, q.CenterY))
	case tables.PaintVarRotateAroundCenter:
		sub(q.Paint, around(rot(f214(q.Angle)), q.CenterX, q.CenterY))
	case tables.PaintSkew:
		sub(q.Paint, skew(f214(q.XSkewAngle), f214(q.YSkewAngle)))
	case tables.PaintVarSkew:
		sub(q.Paint, skew(f214(q.XSkewAngle), f214(q.YSkewAngle)))
	case tables.PaintSkewAroundCenter:
		sub(q.Paint, around(skew(f214(q.XSkewAngle), f214(q.YSkewAngle)), q.CenterX, q.CenterY))
	case tables.PaintVarSkewAroundCenter:
		sub(q.Paint, around(skew(f214(q.XSkewAngle), f214(q.YSkewAngle)), q.CenterX, q.CenterY))
	case tables.PaintComposite:
		src, dst := newColrLayer(l.r), newColrLayer(l.r)
		cp.paint(src, q.SourcePaint, m, aliased)
		cp.paint(dst, q.BackdropPaint, m, aliased)
		compose(dst, src, q.CompositeMode)
		l.over(dst, nil)
	}
}

// compose puts src on dst by the composite mode: the Porter-Duff modes,
// and source over for the blend modes.
func compose(dst, src *colrLayer, mode tables.CompositeMode) {
	for i := 0; i < len(dst.pix); i += 4 {
		sa, da := src.pix[i+3], dst.pix[i+3]
		var fs, fd float32 // the factors of source and destination
		plus := false
		switch mode {
		case tables.CompositeClear:
		case tables.CompositeSrc:
			fs = 1
		case tables.CompositeDest:
			fd = 1
		case tables.CompositeDestOver:
			fs, fd = 1-da, 1
		case tables.CompositeSrcIn:
			fs = da
		case tables.CompositeDestIn:
			fd = sa
		case tables.CompositeSrcOut:
			fs = 1 - da
		case tables.CompositeDestOut:
			fd = 1 - sa
		case tables.CompositeSrcAtop:
			fs, fd = da, 1-sa
		case tables.CompositeDestAtop:
			fs, fd = 1-da, sa
		case tables.CompositeXor:
			fs, fd = 1-da, 1-sa
		case tables.CompositePlus:
			plus = true
		default:
			fs, fd = 1, 1-sa
		}
		for j := range 4 {
			if plus {
				dst.pix[i+j] = min(1, src.pix[i+j]+dst.pix[i+j])
			} else {
				dst.pix[i+j] = src.pix[i+j]*fs + dst.pix[i+j]*fd
			}
		}
	}
}

// glyphMask returns the coverage of the outline of the glyph gid mapped
// by m, over the layer.
func (cp *colrPainter) glyphMask(gid tsfont.GID, m affine2, aliased bool) *image.Alpha {
	out, ok := cp.f.face.GlyphDataOutline(gid)
	if !ok || len(out.Segments) == 0 {
		return nil
	}
	r := cp.layer
	z := vector.NewRasterizer(r.Dx(), r.Dy())
	for _, s := range out.Segments {
		var c [6]float32
		for i, p := range s.ArgsSlice() {
			x, y := m.apply(float64(p.X), float64(p.Y))
			c[2*i], c[2*i+1] = float32(x-float64(r.Min.X)), float32(y-float64(r.Min.Y))
		}
		switch s.Op {
		case ot.SegmentOpMoveTo:
			z.MoveTo(c[0], c[1])
		case ot.SegmentOpLineTo:
			z.LineTo(c[0], c[1])
		case ot.SegmentOpQuadTo:
			z.QuadTo(c[0], c[1], c[2], c[3])
		case ot.SegmentOpCubeTo:
			z.CubeTo(c[0], c[1], c[2], c[3], c[4], c[5])
		}
	}
	z.ClosePath()
	a := image.NewAlpha(image.Rect(0, 0, r.Dx(), r.Dy()))
	z.Draw(a, a.Bounds(), image.Opaque, image.Point{})
	if aliased {
		for i, v := range a.Pix {
			if v >= 128 {
				a.Pix[i] = 255
			} else {
				a.Pix[i] = 0
			}
		}
	}
	return a
}

// color returns the entry i of the palette, premultiplied, with alpha a.
func (cp *colrPainter) color(i uint16, a float64) [4]float32 {
	c := cp.text
	if int(i) < len(cp.f.palette) && i != 0xffff {
		c = cp.f.palette[i]
	}
	k := float64(c.A) / 255 * max(0, min(1, a))
	return [4]float32{float32(float64(c.R) / 255 * k), float32(float64(c.G) / 255 * k), float32(float64(c.B) / 255 * k), float32(k)}
}

// fill paints each pixel of l with the color that at returns for the
// point of the paint space there, or with c when at is nil.
func (cp *colrPainter) fill(l *colrLayer, at func(x, y float64) [4]float32, m affine2, c [4]float32) {
	inv, ok := m.invert()
	if at != nil && !ok {
		return
	}
	w := l.r.Dx()
	for py := l.r.Min.Y; py < l.r.Max.Y; py++ {
		for px := l.r.Min.X; px < l.r.Max.X; px++ {
			v := c
			if at != nil {
				v = at(inv.apply(float64(px)+0.5, float64(py)+0.5))
			}
			i := 4 * ((py-l.r.Min.Y)*w + px - l.r.Min.X)
			sa := v[3]
			for j := range 4 {
				l.pix[i+j] = v[j] + l.pix[i+j]*(1-sa)
			}
		}
	}
}

// colorStop is a stop of a color line.
type colorStop struct {
	at    float64
	index uint16
	alpha float64
}

func stopsOf(s []tables.ColorStop) []colorStop {
	out := make([]colorStop, len(s))
	for i, c := range s {
		out[i] = colorStop{f214(c.StopOffset), c.PaletteIndex, f214(c.Alpha)}
	}
	return out
}

func varStopsOf(s []tables.VarColorStop) []colorStop {
	out := make([]colorStop, len(s))
	for i, c := range s {
		out[i] = colorStop{f214(c.StopOffset), c.PaletteIndex, f214(c.Alpha)}
	}
	return out
}

// colorLine returns the color at t of the stops, extended by ext.
func (cp *colrPainter) colorLine(stops []colorStop, ext tables.Extend) func(t float64) [4]float32 {
	sort.SliceStable(stops, func(i, j int) bool { return stops[i].at < stops[j].at })
	cs := make([][4]float32, len(stops))
	for i, s := range stops {
		cs[i] = cp.color(s.index, s.alpha)
	}
	return func(t float64) [4]float32 {
		if len(stops) == 0 {
			return [4]float32{}
		}
		lo, hi := stops[0].at, stops[len(stops)-1].at
		if hi > lo {
			switch ext {
			case tables.ExtendRepeat:
				t = lo + math.Mod(math.Mod(t-lo, hi-lo)+(hi-lo), hi-lo)
			case tables.ExtendReflect:
				p := math.Mod(math.Mod(t-lo, 2*(hi-lo))+2*(hi-lo), 2*(hi-lo))
				if p > hi-lo {
					p = 2*(hi-lo) - p
				}
				t = lo + p
			}
		}
		if t <= lo {
			return cs[0]
		}
		for i := 1; i < len(stops); i++ {
			if t <= stops[i].at {
				d := stops[i].at - stops[i-1].at
				if d <= 0 {
					return cs[i]
				}
				k := float32((t - stops[i-1].at) / d)
				var v [4]float32
				for j := range 4 {
					v[j] = cs[i-1][j]*(1-k) + cs[i][j]*k
				}
				return v
			}
		}
		return cs[len(cs)-1]
	}
}

func (cp *colrPainter) linear(l *colrLayer, m affine2, ext tables.Extend, stops []colorStop, x0, y0, x1, y1, x2, y2 int16) {
	line := cp.colorLine(stops, ext)
	px0, py0 := float64(x0), float64(y0)
	// The gradient runs from p0 to p3, the projection of p1 onto the
	// line through p0 at right angles to p0p2.
	dx, dy := float64(x1)-px0, float64(y1)-py0
	nx, ny := -(float64(y2) - py0), float64(x2)-px0
	if n := nx*nx + ny*ny; n > 0 {
		k := (dx*nx + dy*ny) / n
		dx, dy = nx*k, ny*k
	}
	d := dx*dx + dy*dy
	if d == 0 {
		return
	}
	cp.fill(l, func(x, y float64) [4]float32 {
		return line(((x-px0)*dx + (y-py0)*dy) / d)
	}, m, [4]float32{})
}

func (cp *colrPainter) radial(l *colrLayer, m affine2, ext tables.Extend, stops []colorStop, x0, y0 int16, r0 uint16, x1, y1 int16, r1 uint16) {
	line := cp.colorLine(stops, ext)
	cx, cy, cr := float64(x0), float64(y0), float64(r0)
	dx, dy, dr := float64(x1)-cx, float64(y1)-cy, float64(r1)-cr
	a := dx*dx + dy*dy - dr*dr
	cp.fill(l, func(x, y float64) [4]float32 {
		// The largest t for which the circle of t, with a radius of 0
		// or more, passes through the point.
		px, py := x-cx, y-cy
		b := px*dx + py*dy + cr*dr
		c := px*px + py*py - cr*cr
		var t float64
		if math.Abs(a) < 1e-9 {
			if b == 0 {
				return [4]float32{}
			}
			t = c / (2 * b)
		} else {
			disc := b*b - a*c
			if disc < 0 {
				return [4]float32{}
			}
			s := math.Sqrt(disc)
			t = (b + s) / a
			if cr+t*dr < 0 {
				t = (b - s) / a
			}
		}
		if cr+t*dr < 0 {
			return [4]float32{}
		}
		return line(t)
	}, m, [4]float32{})
}

func (cp *colrPainter) sweep(l *colrLayer, m affine2, ext tables.Extend, stops []colorStop, cx, cy int16, start, end tables.Fixed214) {
	line := cp.colorLine(stops, ext)
	a0, a1 := (f214(start)+1)*180, (f214(end)+1)*180
	if a1 == a0 {
		return
	}
	cp.fill(l, func(x, y float64) [4]float32 {
		a := math.Atan2(y-float64(cy), x-float64(cx)) * 180 / math.Pi
		if a < 0 {
			a += 360
		}
		return line((a - a0) / (a1 - a0))
	}, m, [4]float32{})
}
