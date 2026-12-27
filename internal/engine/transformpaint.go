package engine

import (
	"image"
	"math"
	"slices"

	"golang.org/x/net/html/atom"
)

// A box whose transform does more than translate it is laid out as if it
// had none. What paints it is collected on its own: one that only scales
// and moves scales the operations, with fonts of the size shown, any
// other one is drawn into an image, whose pixels are mapped.

// ScalableFont is a Font that the same font k times as large can be had
// of.
type ScalableFont interface {
	Scaled(k float64) Font
}

// maxTransformed is the largest image of a transformed box, in pixels: a
// larger box is painted without its transform.
const maxTransformed = 16 << 20

// transform paints what follows, up to the call of the function it
// returns, through the transform of the box b, if it has one.
func (p *painter) transform(b *Box) func() {
	if _, ok := rootTransform(b); !ok && b.parent == nil || !transformable(b) {
		return func() {}
	}
	m, has := paintMatrix(b)
	if has && math.Abs(m.det()) < 1e-12 {
		end := p.collect(m, b) // it is flat, and not displayed
		return func() { end() }
	}
	in3D := false
	if par := boxParent(b); par != nil {
		in3D = p.scene != nil && p.scene.box == par
		if pm, ok := perspectiveOf(par); ok {
			m, has = pm.then(m), true
		}
	}
	keeps := keeps3D(b)
	if !has && !in3D && !keeps {
		return func() {}
	}
	if in3D {
		m = p.scene.m.then(m)
	}
	t, flat := m.flat().affine()
	if !in3D && !keeps {
		if b.st.BackHidden && m.backFacing() {
			end := p.collect(m, b)
			return func() { end() }
		}
		if flat {
			if t == identity {
				return func() {}
			}
			if b.kind == kReplaced && b.node != nil && b.node.DataAtom == atom.Svg {
				return func() {} // an <svg> is drawn through its own
			}
		}
		end := p.collect(m, b)
		return func() { p.place(end()) }
	}
	if !keeps {
		// A flat box in the 3D space of its parent.
		old := p.scene
		old.end(p)
		p.scene = nil
		end := p.collect(m, b)
		return func() {
			pl := end()
			p.scene = old
			if !b.st.BackHidden || !m.backFacing() {
				old.add(pl)
			}
			old.begin(p)
		}
	}
	// The space of b: what it paints itself is in its plane, in pieces
	// between the children that have planes of their own.
	old := p.scene
	s := &scene3D{box: b, m: m, hidden: b.st.BackHidden && m.backFacing()}
	if in3D {
		old.end(p)
		s.planes = old.planes
	} else {
		s.planes = &[]plane3D{}
	}
	p.scene = s
	s.begin(p)
	return func() {
		s.end(p)
		p.scene = old
		if in3D {
			old.begin(p)
			return
		}
		for _, pl := range sortPlanes(*s.planes) {
			p.place(pl)
		}
	}
}

// A scene3D is what a box with transform-style: preserve-3d paints: the
// planes of the 3D space that it and the boxes in it are in.
type scene3D struct {
	box    *Box
	m      matrix4 // the plane of box
	hidden bool    // its back is to the viewer, which does not show
	planes *[]plane3D
	finish func() plane3D
	clips  []clipArea // those open between the pieces
}

// begin collects what is painted from now on as a plane, up to end.
func (s *scene3D) begin(p *painter) {
	s.finish = p.collect(s.m, s.box)
	for _, c := range s.clips {
		p.reclip(c)
	}
}

func (s *scene3D) end(p *painter) {
	s.clips = p.clips
	for range s.clips {
		p.emit(Op{Kind: OpUnclip})
	}
	if pl := s.finish(); !s.hidden {
		s.add(pl)
	}
}

func (s *scene3D) add(pl plane3D) {
	if len(pl.ops) > 0 || len(pl.links) > 0 || len(pl.controls) > 0 {
		*s.planes = append(*s.planes, pl)
	}
}

// A plane3D is what is painted in one plane, and where the plane is.
type plane3D struct {
	m             matrix4
	box           *Box
	ops           []Op
	links         []Link
	controls      []Control
	right, bottom float64 // how far it reaches
	// The elements placed in it, see placeElement: from elems on, up to
	// elemsEnd.
	elems, elemsEnd int
}

// collect keeps what is painted, up to the call of the function that it
// returns, which returns that: in the plane m, of the box b.
func (p *painter) collect(m matrix4, b *Box) func() plane3D {
	ops, clips, extX, extY := p.ops, p.clips, p.extX, p.extY
	links, controls := p.page.Links, p.page.Controls
	sharp, curT, start, startL := p.sharp, p.curT, p.segStart, p.segLinks
	p.sharp = max(1, sharp) * m.flat().scaleIn(b.borderBox())
	var sub []Op
	p.ops, p.clips, p.extX, p.extY = &sub, nil, math.Inf(-1), math.Inf(-1)
	p.page.Links, p.page.Controls = nil, nil
	p.curT, p.segStart, p.segLinks = nil, 0, 0
	p.collected = b
	p.planes++
	elems := len(p.page.elems)
	return func() plane3D {
		p.planes--
		pl := plane3D{m: m, box: b, ops: sub, links: p.page.Links, controls: p.page.Controls, right: p.extX, bottom: p.extY,
			elems: elems, elemsEnd: len(p.page.elems)}
		p.ops, p.clips, p.extX, p.extY = ops, clips, extX, extY
		p.page.Links, p.page.Controls = links, controls
		p.sharp, p.curT, p.segStart, p.segLinks = sharp, curT, start, startL
		return pl
	}
}

// svgTransform returns the transform that the <svg> b is drawn through,
// false when it has none or it is in the plane collected for it.
func (p *painter) svgTransform(b *Box) (affine, bool) {
	if p.collected == b {
		return identity, false
	}
	m, _ := paintMatrix(b)
	t, ok := m.flat().affine()
	return t, ok && t != identity
}

// scaleIn returns how many times as large h shows what is in r, at most.
func (h homography) scaleIn(r Rect) float64 {
	if t, ok := h.affine(); ok {
		return max(math.Hypot(t[0], t[1]), math.Hypot(t[2], t[3]))
	}
	k := 0.0
	for _, c := range [5][2]float64{{r.X, r.Y}, {r.Right(), r.Y}, {r.X, r.Bottom()}, {r.Right(), r.Bottom()}, {r.X + r.W/2, r.Y + r.H/2}} {
		x0, y0, w := h.apply(c[0], c[1])
		x1, y1, w1 := h.apply(c[0]+0.5, c[1])
		x2, y2, w2 := h.apply(c[0], c[1]+0.5)
		if w > 0 && w1 > 0 && w2 > 0 {
			k = max(k, 2*math.Hypot(x1-x0, y1-y0), 2*math.Hypot(x2-x0, y2-y0))
		}
	}
	return min(k, 4)
}

// place paints the plane pl as it is seen.
func (p *painter) place(pl plane3D) {
	h := pl.m.flat()
	t, flat := h.affine()
	var out []Op
	ok := true
	if l := pl.ops; len(l) > 0 && l[0].Kind == OpLayer && l[0].Width == 0 && layerEnds(l) == len(l)-1 {
		pl.ops = nil // faded away
	}
	if pl.box.tfRef != nil {
		pl.ops = simplifyClips(pl.ops)
	}
	if flat {
		out, ok = p.transformOps(pl.ops, t)
	} else {
		out, ok = p.projectOps(pl.ops, h, pl.box.borderBox())
	}
	if !ok {
		h, t, flat, out = identity4.flat(), identity, true, pl.ops
	}
	bounds := func(r Rect) Rect {
		if flat {
			return mapBounds(t, r)
		}
		r, _ = h.bounds(r)
		return r
	}
	*p.ops = append(*p.ops, out...)
	bb := pl.box.borderBox()
	if right := max(pl.right, bb.Right()); pl.bottom >= bb.Y || right >= bb.X {
		p.extent(bounds(Rect{bb.X, bb.Y, right - bb.X, max(pl.bottom, bb.Bottom()) - bb.Y}))
	}
	for _, l := range pl.links {
		l.R = bounds(l.R)
		p.page.Links = append(p.page.Links, l)
	}
	for i := pl.elems; i < pl.elemsEnd && i < len(p.page.elems); i++ {
		e := &p.page.elems[i]
		if e.raw == nil {
			e.raw = slices.Clone(e.frags)
		}
		e.r = bounds(e.r)
		for j := range e.frags {
			e.frags[j] = bounds(e.frags[j])
		}
		if e.clip != nil {
			c := bounds(*e.clip)
			e.clip = &c
		}
	}
	k := math.Sqrt(math.Abs(t[0]*t[3] - t[1]*t[2]))
	for _, c := range pl.controls {
		if !flat && c.R.W > 0 {
			k = bounds(c.R).W / c.R.W
		}
		c.R, c.Content = bounds(c.R), bounds(c.Content)
		c.Font.Size *= k
		p.page.Controls = append(p.page.Controls, c)
	}
}

// nearest is how near to the viewer, as a fraction of the distance of the
// perspective, what is shown can be.
const nearest = 1e-3

// farOut bounds how far around its box a projection is drawn, which grows
// without end close to the viewer.
const farOut = 1536

// corners returns r as a polygon.
func (r Rect) corners() []Point {
	return []Point{{r.X, r.Y}, {r.Right(), r.Y}, {r.Right(), r.Bottom()}, {r.X, r.Bottom()}}
}

// inFront returns the part of the polygon ps that h shows before the
// viewer.
func (h homography) inFront(ps []Point) []Point {
	return cutPolygon(ps, func(q Point) float64 { return h[2][0]*q.X + h[2][1]*q.Y + h[2][2] - nearest })
}

// bounds returns the bounds of r as h shows it, false when it is not seen.
func (h homography) bounds(r Rect) (Rect, bool) {
	ps := h.inFront(r.corners())
	if len(ps) < 3 {
		return Rect{}, false
	}
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, q := range ps {
		x, y, _ := h.apply(q.X, q.Y)
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}, true
}

// cutPolygon returns the part of the convex polygon ps where f, which is
// linear, is not below zero.
func cutPolygon(ps []Point, f func(Point) float64) []Point {
	var out []Point
	for i, a := range ps {
		b := ps[(i+1)%len(ps)]
		fa, fb := f(a), f(b)
		if fa >= 0 {
			out = append(out, a)
		}
		if fa >= 0 != (fb >= 0) {
			t := fa / (fa - fb)
			out = append(out, Point{a.X + (b.X-a.X)*t, a.Y + (b.Y-a.Y)*t})
		}
	}
	return out
}

// projectOps returns the operations that draw ops, of a box bb, as h shows
// them, false when they cannot be.
func (p *painter) projectOps(ops []Op, h homography, bb Rect) ([]Op, bool) {
	inv, ok := h.invert()
	if len(ops) == 0 || !ok {
		return nil, true // nothing is seen of it
	}
	dr, ok := p.l.fonts.(OpDrawer)
	if !ok {
		return nil, false
	}
	ops, start, end := p.outerLayer(ops, 1, func(ps []Point) []Point {
		ps = h.inFront(ps)
		for i, q := range ps {
			ps[i].X, ps[i].Y, _ = h.apply(q.X, q.Y)
		}
		return ps
	})
	none := append(start, end...)
	x0, y0, x1, y1 := OpsBounds(ops, 0, 0)
	if !(x0 < x1) || !(y0 < y1) {
		return none, true
	}
	r, ok := h.bounds(Rect{x0, y0, x1 - x0, y1 - y0})
	if !ok {
		return none, true
	}
	r = r.Intersect(Rect{bb.X - farOut, bb.Y - farOut, min(bb.W, 1000) + 2*farOut, min(bb.H, 1000) + 2*farOut})
	r = Rect{math.Floor(r.X), math.Floor(r.Y), math.Ceil(r.Right()) - math.Floor(r.X), math.Ceil(r.Bottom()) - math.Floor(r.Y)}
	if r.W <= 0 || r.H <= 0 {
		return none, true
	}
	// Only what is seen there is drawn.
	seen := h.inFront(Rect{x0, y0, x1 - x0, y1 - y0}.corners())
	for _, side := range [4][3]float64{{1, 0, -r.X}, {-1, 0, r.Right()}, {0, 1, -r.Y}, {0, -1, r.Bottom()}} {
		seen = cutPolygon(seen, func(q Point) float64 {
			at := func(i int) float64 { return h[i][0]*q.X + h[i][1]*q.Y + h[i][2] }
			return side[0]*at(0) + side[1]*at(1) + side[2]*at(2)
		})
	}
	if len(seen) < 3 {
		return none, true
	}
	sb := polygonBounds(seen)
	for _, o := range ops {
		if o.Kind == OpLayer && o.Filters != nil {
			// With what the filters take from around it.
			m := float64(FilterMargin(o.Filters))
			sb = Rect{sb.X - m, sb.Y - m, sb.W + 2*m, sb.H + 2*m}.Intersect(Rect{x0, y0, x1 - x0, y1 - y0})
		}
	}
	// As large as it is seen, when that is not too large.
	k := max(h.scaleIn(sb), 1)
	k = min(k, math.Sqrt(maxTransformed/2/max(1, sb.W*sb.H)))
	if k != 1 {
		ops = scaleOps(ops, k, 0, 0)
	}
	x0, y0, x1, y1 = math.Floor(sb.X*k)-1, math.Floor(sb.Y*k)-1, math.Ceil(sb.Right()*k)+1, math.Ceil(sb.Bottom()*k)+1
	if !((x1-x0)*(y1-y0) <= maxTransformed) || !(r.W*r.H <= maxTransformed) {
		return nil, false
	}
	img := dr.DrawOps(translateOps(ops, -x0, -y0), int(x1-x0), int(y1-y0))
	if img == nil {
		return nil, false
	}
	// From the pixels of the projection to those of the image. What is
	// behind the viewer does not show.
	out := warpBy(img, int(r.W), int(r.H), func(x, y float64) (float64, float64, bool) {
		u, v, _ := inv.apply(x+r.X, y+r.Y)
		if h[2][0]*u+h[2][1]*v+h[2][2] < nearest {
			return 0, 0, false
		}
		return u*k - x0, v*k - y0, true
	})
	return append(append(start, Op{Kind: OpImage, R: r, Img: out, Fixed: p.fixed}), end...), true
}

// transformOps returns the operations that draw ops mapped by t, false
// when they cannot be.
func (p *painter) transformOps(ops []Op, t affine) (mapped []Op, ok bool) {
	kx, ky := math.Hypot(t[0], t[1]), math.Hypot(t[2], t[3])
	if len(ops) == 0 || math.Abs(t[0]*t[3]-t[1]*t[2]) < 1e-9 {
		return nil, true // nothing is seen of it
	}
	if t[1] == 0 && t[2] == 0 && t[0] > 0 && math.Abs(t[0]-t[3]) < 1e-9 {
		return scaleOps(ops, t[0], t[4], t[5]), true
	}
	if op, ok := mapFill(ops, t); ok {
		return []Op{op}, true
	}
	dr, ok := p.l.fonts.(OpDrawer)
	if !ok {
		return nil, false
	}
	var out, end []Op
	ops, out, end = p.outerLayer(ops, max(kx, ky), func(ps []Point) []Point {
		mapped := make([]Point, len(ps))
		for i, q := range ps {
			mapped[i].X, mapped[i].Y = t.apply(q.X, q.Y)
		}
		return mapped
	})
	defer func() {
		if ok {
			mapped = append(mapped, end...)
		}
	}()
	k := max(kx, ky)
	ops = scaleOps(ops, k, 0, 0)
	x0, y0, x1, y1 := OpsBounds(ops, 0, 0)
	if x0 > x1 || y0 > y1 {
		return out, true
	}
	x0, y0, x1, y1 = math.Floor(x0), math.Floor(y0), math.Ceil(x1), math.Ceil(y1)
	m := t.then(affine{1 / k, 0, 0, 1 / k, x0 / k, y0 / k})
	r := mapBounds(m, Rect{0, 0, x1 - x0, y1 - y0})
	r = Rect{math.Floor(r.X), math.Floor(r.Y), math.Ceil(r.Right()) - math.Floor(r.X), math.Ceil(r.Bottom()) - math.Floor(r.Y)}
	if !((x1-x0)*(y1-y0) <= maxTransformed) || !(r.W*r.H <= maxTransformed) {
		return nil, false
	}
	if x1-x0 < 1 || y1-y0 < 1 {
		return out, true
	}
	img := dr.DrawOps(translateOps(ops, -x0, -y0), int(x1-x0), int(y1-y0))
	if img == nil {
		return nil, false
	}
	return append(out, Op{Kind: OpImage, R: r, Img: warp(img, translation2D(-r.X, -r.Y).then(m), int(r.W), int(r.H)), Fixed: p.fixed}), true
}

// mapFill returns the operation that fills what the only one of ops fills,
// mapped by t, with sharper edges than an image of it has. It returns
// false when there is more to draw: the edges of fills next to each other
// would let through what is below them.
func mapFill(ops []Op, t affine) (Op, bool) {
	if len(ops) != 1 {
		return Op{}, false
	}
	op := ops[0]
	if op.Kind == OpFill && op.Radius == 0 {
		op.Kind, op.Pts = OpPoly, op.R.corners()
	}
	if op.Kind != OpPoly {
		return Op{}, false
	}
	to := func(ps []Point) []Point {
		if ps == nil {
			return nil
		}
		out := make([]Point, len(ps))
		for i, q := range ps {
			out[i].X, out[i].Y = t.apply(q.X, q.Y)
		}
		return out
	}
	op.Pts, op.Hole = to(op.Pts), to(op.Hole)
	var more [][]Point
	for _, m := range op.More {
		more = append(more, to(m))
	}
	op.More, op.Smooth = more, true
	op.R = polygonBounds(op.Pts)
	return op, true
}

// outerLayer takes the layer that all of ops is in off them when it blends
// with what is below it, or starts with that: it goes around the image of
// ops instead, as its start and end. Its box is mapped by to, and what
// filters it is scaled by k.
func (p *painter) outerLayer(ops []Op, k float64, to func([]Point) []Point) (in, start, end []Op) {
	first := ops[0]
	if first.Kind != OpLayer || first.Radius != 0 || layerEnds(ops) != len(ops)-1 || first.Text == "" && first.Backdrop == nil {
		return ops, nil, nil
	}
	ring := first.Pts
	if ring == nil {
		ring = first.R.corners()
	}
	outer := scaleOps([]Op{first}, k, 0, 0)[0]
	outer.Filters, outer.Mask, outer.Fixed = nil, nil, p.fixed
	if first.Backdrop != nil {
		outer.Pts = to(ring)
		outer.R = polygonBounds(outer.Pts)
	}
	start = []Op{outer}
	end = []Op{{Kind: OpLayerEnd, Width: first.Width, Fixed: p.fixed}}
	first.Width, first.Text, first.Backdrop = 1, "", nil
	ops = slices.Clone(ops)
	ops[0], ops[len(ops)-1].Width = first, 1
	return ops, start, end
}

// layerEnds returns the index of the end of the layer that ops start
// with.
func layerEnds(ops []Op) int {
	n := 0
	for i := range ops {
		switch ops[i].Kind {
		case OpLayer:
			n++
		case OpLayerEnd:
			if n--; n == 0 {
				return i
			}
		}
	}
	return len(ops)
}

// mapBounds returns the bounds of r mapped by t.
func mapBounds(t affine, r Rect) Rect {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, c := range [4][2]float64{{r.X, r.Y}, {r.Right(), r.Y}, {r.X, r.Bottom()}, {r.Right(), r.Bottom()}} {
		x, y := t.apply(c[0], c[1])
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// warp returns the w by h image that the premultiplied image src mapped
// by m gives, transparent around it.
func warp(src *image.RGBA, m affine, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	inv, ok := m.invert()
	if !ok {
		return dst
	}
	return warpBy(src, w, h, func(x, y float64) (float64, float64, bool) {
		u, v := inv.apply(x, y)
		return u, v, true
	})
}

// warpBy returns the w by h image whose points are those of src that at
// returns for them, transparent where it returns false.
func warpBy(src *image.RGBA, w, h int, at func(x, y float64) (u, v float64, ok bool)) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	for y := range h {
		for x := range w {
			u, v, ok := at(float64(x)+0.5, float64(y)+0.5)
			u, v = u-0.5, v-0.5
			if !ok || u <= -1 || v <= -1 || u >= float64(sw) || v >= float64(sh) {
				continue
			}
			fu, fv := math.Floor(u), math.Floor(v)
			ix, iy := int(fu), int(fv)
			fu, fv = u-fu, v-fv
			var c [4]float64
			for j := range 2 {
				for i := range 2 {
					px, py := ix+i, iy+j
					if px < 0 || py < 0 || px >= sw || py >= sh {
						continue
					}
					k := (1 - fu + float64(i)*(2*fu-1)) * (1 - fv + float64(j)*(2*fv-1))
					if k < 1e-9 {
						continue
					}
					o := py*src.Stride + px*4
					for n := range c {
						c[n] += k * float64(src.Pix[o+n])
					}
				}
			}
			o := y*dst.Stride + x*4
			for n := range c {
				dst.Pix[o+n] = uint8(math.Round(min(255, c[n])))
			}
		}
	}
	return dst
}

// scaleOps returns ops scaled by k about the origin of the page and then
// moved by dx, dy.
func scaleOps(ops []Op, k, dx, dy float64) []Op {
	t := affine{k, 0, 0, k, dx, dy}
	pts := func(ps []Point) []Point {
		if ps == nil {
			return nil
		}
		out := make([]Point, len(ps))
		for i, q := range ps {
			out[i] = Point{q.X*k + dx, q.Y*k + dy}
		}
		return out
	}
	lists := func(ls [][]Point) [][]Point {
		var out [][]Point
		for _, l := range ls {
			out = append(out, pts(l))
		}
		return out
	}
	filters := func(fs []Filter) []Filter {
		if fs == nil {
			return nil
		}
		out := make([]Filter, len(fs))
		for i, f := range fs {
			if f.Name == "blur" || f.Name == "drop-shadow" {
				f.V *= k
			}
			f.X, f.Y = f.X*k, f.Y*k
			f.Box = mapRect(t, f.Box)
			if f.Bounds.W > 0 && f.Bounds.H > 0 {
				f.Bounds = mapRect(t, f.Bounds)
			}
			if f.Scale <= 0 {
				f.Scale = 1
			}
			f.Scale *= k
			out[i] = f
		}
		return out
	}
	fonts := map[Font]Font{}
	masks := map[*Mask]*Mask{}
	out := make([]Op, len(ops))
	for i, op := range ops {
		op.R = mapRect(t, op.R)
		if op.Kind == OpImage && op.Redraw != nil && k != 1 {
			// Drawn again at its new size, in the pixels it covers.
			x0, y0 := math.Round(op.R.X), math.Round(op.R.Y)
			w, h := int(math.Round(op.R.Right())-x0), int(math.Round(op.R.Bottom())-y0)
			if w > 0 && h > 0 && w*h <= maxTransformed {
				if img := op.Redraw(w, h); img != nil {
					op.R, op.Img = Rect{x0, y0, float64(w), float64(h)}, img
				}
			}
		}
		op.X, op.Y = op.X*k+dx, op.Y*k+dy
		op.Pts, op.Hole, op.More = pts(op.Pts), pts(op.Hole), lists(op.More)
		op.Radius *= k
		op.Spacing *= k
		if op.Kind != OpLayer && op.Kind != OpLayerEnd {
			op.Width *= k // else it is the opacity
		}
		if f := op.Font; f != nil && k != 1 {
			if fonts[f] == nil {
				fonts[f] = f
				if s, ok := f.(ScalableFont); ok {
					fonts[f] = s.Scaled(k)
				}
			}
			op.Font = fonts[f]
		}
		op.Filters, op.Backdrop = filters(op.Filters), filters(op.Backdrop)
		if m := op.Mask; m != nil {
			if masks[m] == nil {
				nm := &Mask{}
				for _, c := range m.Clips {
					nc := MaskClip{EvenOdd: c.EvenOdd, Paths: lists(c.Paths)}
					if c.Ops != nil {
						nc.Ops = scaleOps(c.Ops, k, dx, dy)
					}
					nm.Clips = append(nm.Clips, nc)
				}
				for _, l := range m.Layers {
					l.Ops = scaleOps(l.Ops, k, dx, dy)
					nm.Layers = append(nm.Layers, l)
				}
				masks[m] = nm
			}
			op.Mask = masks[m]
		}
		out[i] = op
	}
	return out
}

// simplifyClips drops from ops the fills of rectangles that the clips
// around them hide, and the clips that only cut such fills, which are
// cut instead: what a column of a transformed box that the columns break
// paints is then often a single fill, which maps with sharp edges.
func simplifyClips(ops []Op) []Op {
	out, _ := clipRun(ops, 0, Rect{-1e9, -1e9, 2e9, 2e9})
	return out
}

// clipRun simplifies ops from i on, in a clip to r, up to the OpUnclip
// that ends it, and returns them and where that is.
func clipRun(ops []Op, i int, r Rect) ([]Op, int) {
	var out []Op
	for ; i < len(ops); i++ {
		op := ops[i]
		switch {
		case op.Kind == OpUnclip:
			return out, i
		case op.Kind == OpClip && op.Pts == nil && op.Radius == 0:
			in, j := clipRun(ops, i+1, op.R.Intersect(r))
			i = j
			plain := true
			for _, o := range in {
				plain = plain && o.Kind == OpFill && o.Radius == 0
			}
			if !plain {
				out = append(out, op)
				out = append(out, in...)
				out = append(out, Op{Kind: OpUnclip})
				continue
			}
			for _, o := range in {
				o.R = o.R.Intersect(op.R)
				out = append(out, o)
			}
		case op.Kind == OpFill && op.Radius == 0:
			if c := op.R.Intersect(r); c.W > 0 && c.H > 0 {
				out = append(out, op)
			}
		default:
			out = append(out, op)
		}
	}
	return out, i
}
