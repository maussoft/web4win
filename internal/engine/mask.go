package engine

import (
	"math"
	"strings"

	"github.com/maussoft/web4win/internal/svg"
	"golang.org/x/net/html"
)

// Mask is what of a layer shows (see OpLayer), from clip-path and the
// mask properties: the layer is multiplied by the coverage of each clip
// and by the mask its layers make together.
type Mask struct {
	Clips  []MaskClip
	Layers []MaskLayer // the top one first; none for no mask image
}

// MaskClip is a clip of a mask: closed polygons in page coordinates,
// filled by the nonzero or even-odd rule, or, when Ops is not nil, the
// alpha of what those draw. Without either it hides all.
type MaskClip struct {
	Paths   [][]Point
	EvenOdd bool
	Ops     []Op
}

// MaskLayer is a layer of a mask image, which Ops draw: its alpha, or its
// luminance, is the mask. Composite is how it goes with the layers below
// it: add, subtract, intersect or exclude.
type MaskLayer struct {
	Ops       []Op
	Luminance bool
	Composite string
}

// Bounds returns an area in page coordinates outside of which the mask
// hides all, and false when it does not know one.
func (m *Mask) Bounds() (Rect, bool) {
	var r Rect
	have := false
	cut := func(b Rect) {
		if !have {
			r, have = b, true
		} else {
			r = r.Intersect(b)
		}
	}
	for _, c := range m.Clips {
		if c.Ops != nil {
			if b, ok := opsArea(c.Ops); ok {
				cut(b)
			} else {
				cut(Rect{})
			}
			continue
		}
		var pts []Point
		for _, p := range c.Paths {
			pts = append(pts, p...)
		}
		cut(pointsArea(pts))
	}
	if len(m.Layers) > 0 {
		var u Rect
		for i, l := range m.Layers {
			b, ok := opsArea(l.Ops)
			if !ok {
				continue
			}
			if i == 0 || u.W <= 0 && u.H <= 0 {
				u = b
			} else {
				x0, y0 := min(u.X, b.X), min(u.Y, b.Y)
				u = Rect{x0, y0, max(u.Right(), b.Right()) - x0, max(u.Bottom(), b.Bottom()) - y0}
			}
		}
		cut(u)
	}
	return r, have
}

// pointsArea returns the bounds of points.
func pointsArea(pts []Point) Rect {
	if len(pts) == 0 {
		return Rect{}
	}
	x0, y0, x1, y1 := pts[0].X, pts[0].Y, pts[0].X, pts[0].Y
	for _, p := range pts {
		x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// opsArea returns the bounds of what operations draw, as far as their
// rectangles and points tell, and false for text, which they do not.
func opsArea(ops []Op) (Rect, bool) {
	var pts []Point
	for _, o := range ops {
		switch o.Kind {
		case OpFill, OpImage, OpEllipse, OpStroke:
			pts = append(pts, Point{o.R.X, o.R.Y}, Point{o.R.Right(), o.R.Bottom()})
		case OpPoly:
			pts = append(pts, o.Pts...)
			for _, m := range o.More {
				pts = append(pts, m...)
			}
		case OpText:
			return Rect{}, false
		case OpLayer:
			if len(o.Filters) > 0 {
				return Rect{}, false
			}
		}
	}
	return pointsArea(pts), true
}

// Coverage returns the mask in the w by h pixels at (x0, y0) of the
// canvas that the page is drawn on scrolled by (sx, sy): a value from 0
// to 1 for each pixel, a row after the other. paint draws operations into
// the same pixels, as premultiplied red, green, blue and alpha from 0 to
// 1.
func (m *Mask) Coverage(x0, y0, w, h int, sx, sy float64, paint func(ops []Op) []float32) []float32 {
	out := make([]float32, w*h)
	for i := range out {
		out[i] = 1
	}
	for _, c := range m.Clips {
		var cov []float32
		if c.Ops != nil {
			px := paint(c.Ops)
			cov = make([]float32, w*h)
			for i := range cov {
				cov[i] = px[i*4+3]
			}
		} else {
			cov = pathCoverage(c.Paths, c.EvenOdd, x0, y0, w, h, sx, sy)
		}
		for i := range out {
			out[i] *= cov[i]
		}
	}
	if len(m.Layers) == 0 {
		return out
	}
	var acc []float32
	for i := len(m.Layers) - 1; i >= 0; i-- {
		l := m.Layers[i]
		v := make([]float32, w*h)
		if len(l.Ops) > 0 {
			px := paint(l.Ops)
			for k := range v {
				if l.Luminance {
					v[k] = min(1, 0.2125*px[k*4]+0.7154*px[k*4+1]+0.0721*px[k*4+2])
				} else {
					v[k] = px[k*4+3]
				}
			}
		}
		if acc == nil {
			acc = v
			continue
		}
		for k, s := range v {
			d := acc[k]
			switch l.Composite {
			case "subtract":
				acc[k] = s * (1 - d)
			case "intersect":
				acc[k] = s * d
			case "exclude":
				acc[k] = s*(1-d) + d*(1-s)
			default:
				acc[k] = s + d*(1-s)
			}
		}
	}
	for i := range out {
		out[i] *= acc[i]
	}
	return out
}

// pathCoverage returns the coverage of the closed polygons paths in the w
// by h pixels at (x0, y0) of a canvas scrolled by (sx, sy). They are
// rasterized from the top left pixel of their bounds, as path() of the
// test painter does, which gives the same pixels.
func pathCoverage(paths [][]Point, evenOdd bool, x0, y0, w, h int, sx, sy float64) []float32 {
	out := make([]float32, w*h)
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range paths {
		for _, pt := range p {
			minX, minY = min(minX, pt.X-sx), min(minY, pt.Y-sy)
			maxX, maxY = max(maxX, pt.X-sx), max(maxY, pt.Y-sy)
		}
	}
	if minX > maxX {
		return out
	}
	// The bounds, in the area.
	bx0, by0 := max(int(math.Floor(minX)), x0), max(int(math.Floor(minY)), y0)
	bx1, by1 := min(int(math.Ceil(maxX)), x0+w), min(int(math.Ceil(maxY)), y0+h)
	if bx0 >= bx1 || by0 >= by1 {
		return out
	}
	ox, oy := math.Floor(minX), math.Floor(minY)
	if bx0 > int(ox) {
		// Starting left of the area, edges further left still count.
		ox = float64(bx0)
	}
	if by0 > int(oy) {
		oy = float64(by0)
	}
	bw, bh := bx1-int(ox), by1-int(oy)
	q := make([][][2]float32, len(paths))
	for i, p := range paths {
		q[i] = make([][2]float32, len(p))
		for j, pt := range p {
			q[i][j] = [2]float32{float32(pt.X - sx - ox), float32(pt.Y - sy - oy)}
		}
	}
	cov := svg.Coverage(q, bw, bh, evenOdd)
	for y := by0; y < by1; y++ {
		for x := bx0; x < bx1; x++ {
			out[(y-y0)*w+x-x0] = cov[(y-int(oy))*bw+x-int(ox)]
		}
	}
	return out
}

// maskOf returns the mask of a box with style st that paints as a group,
// or nil. For an inline box the reference boxes are those of the box
// around all its fragments.
func (p *painter) maskOf(b *Box, st *Style) *Mask {
	if st.ClipPath == nil && !st.Mask {
		return nil
	}
	if b == nil {
		return nil
	}
	var gm geom
	// The mask of an inline box is painted as if its fragments were on
	// one line, one after the other: pieces are their boxes there, each
	// clipped to its fragment.
	var pieces []maskPiece
	if b.kind == kInline {
		if len(b.spanRects) == 0 {
			return nil
		}
		// The clip path is of the first fragment.
		r := b.spanRects[0]
		gm = geom{g: bgBox{r: r, bw: b.b, pad: b.p, radii: usedRadii(st, r), shape: st.cornerShapes()}, margin: b.m}
		total := 0.0
		for _, s := range b.spanRects {
			total += s.W
		}
		x := 0.0
		for _, s := range b.spanRects {
			v := Rect{s.X - x, s.Y, total, s.H}
			pieces = append(pieces, maskPiece{geom{g: bgBox{r: v, bw: b.b, pad: b.p}, margin: b.m}, &s})
			x += s.W
		}
	} else {
		gm = geom{g: p.boxGeom(b, b.borderBox()), margin: b.m}
		pieces = []maskPiece{{gm, nil}}
	}
	m := &Mask{}
	if cp := st.ClipPath; cp != nil {
		switch {
		case cp.url != "":
			// A clip path can itself be clipped, by another one.
			for u := cp.url; u != "" && len(m.Clips) < 8; u = p.nestedClip(u) {
				c, ok := p.clipPathRef(u, gm, st.scale)
				if !ok {
					break
				}
				m.Clips = append(m.Clips, c)
			}
		case cp.shape != nil:
			box := cp.box
			if box == "" {
				box = "border-box"
			}
			r, _ := gm.refBox(box)
			paths, eo := cp.shape.paths(r)
			m.Clips = append(m.Clips, MaskClip{Paths: paths, EvenOdd: eo})
		default:
			m.Clips = append(m.Clips, MaskClip{Paths: [][]Point{gm.refPath(cp.box)}})
		}
	}
	if st.Mask {
		for _, l := range st.Masks.layers() {
			m.Layers = append(m.Layers, p.maskLayer(st, l, pieces))
		}
	}
	if len(m.Clips) == 0 && len(m.Layers) == 0 {
		return nil
	}
	return m
}

// cssBox returns the CSS box that a geometry box of SVG stands for.
func cssBox(which string) string {
	switch which {
	case "fill-box":
		return "content-box"
	case "stroke-box", "view-box":
		return "border-box"
	}
	return which
}

// maskPiece is the geometry of a box that a mask is painted for, and the
// area that it is clipped to, if any.
type maskPiece struct {
	gm   geom
	clip *Rect
}

// maskLayer returns the layer l of the mask of a box with style st, in
// its pieces.
func (p *painter) maskLayer(st *Style, l maskLayer, pieces []maskPiece) MaskLayer {
	ml := MaskLayer{Composite: l.composite, Luminance: l.mode == "luminance"}
	if l.img.none() {
		return ml
	}
	if u := l.img.URL; strings.Contains(u, "#") {
		n, root := p.svgRef(u)
		if n != nil && n.Data == "mask" {
			ml.Ops = p.svgMaskOps(st, root, n, pieces[0].gm)
			if l.mode == "match-source" {
				ml.Luminance = !strings.EqualFold(svgStyleAttr(n, "mask-type"), "alpha")
			}
			return ml
		}
		if p.sameDoc(u) {
			// Not a mask, which masks all away.
			return ml
		}
	}
	ops := []Op{}
	q := *p
	q.ops = &ops
	q.clips = nil
	noClip := l.clip == "no-clip"
	l.origin, l.clip = cssBox(l.origin), cssBox(l.clip)
	for _, pc := range pieces {
		g := pc.gm.g
		pr, prad := g.area(l.clip)
		if noClip {
			// Not clipped: as far as the box could reach on the screen.
			r := g.r
			pr, prad = Rect{r.X - p.l.vw, r.Y - p.l.vh, r.W + 2*p.l.vw, r.H + 2*p.l.vh}, Radii{}
		}
		if pc.clip != nil && !noClip {
			pr = pr.Intersect(*pc.clip)
		}
		q.bgLayer(st, l.bgLayer, g, pr, prad)
	}
	ml.Ops = ops
	return ml
}

// sameDoc tells whether the URL u is of the page itself, with a fragment.
func (p *painter) sameDoc(u string) bool {
	i := strings.IndexByte(u, '#')
	if i < 0 {
		return false
	}
	return p.l.doc.isPageURL(u[:i])
}

// isPageURL tells whether the URL u, without its fragment, is that of
// the document.
func (d *Document) isPageURL(u string) bool {
	if j := strings.IndexByte(d.URL, '#'); j >= 0 {
		return u == d.URL[:j]
	}
	return u == d.URL || u == d.baseURL || u == ""
}

// svgStyleAttr returns a presentation attribute of an SVG element, or the
// property in its style attribute, which wins.
func svgStyleAttr(n *html.Node, name string) string {
	v := ""
	for _, a := range n.Attr {
		if a.Key == name {
			v = a.Val
		}
	}
	for _, a := range n.Attr {
		if a.Key != "style" {
			continue
		}
		for _, d := range strings.Split(a.Val, ";") {
			if k, val, ok := strings.Cut(d, ":"); ok && strings.EqualFold(strings.TrimSpace(k), name) {
				v = strings.TrimSpace(val)
			}
		}
	}
	return strings.TrimSpace(v)
}
