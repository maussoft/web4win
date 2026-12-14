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
	if b.parent == nil || b.kind == kInline || b.kind == kText || b.kind == kBr || b.kind == kReplaced && b.node != nil && b.node.DataAtom == atom.Svg {
		return func() {} // an <svg> is drawn through its own
	}
	t, ok := paintTransform(b)
	if !ok {
		return func() {}
	}
	ops, clips, extX, extY := p.ops, p.clips, p.extX, p.extY
	links, controls := len(p.page.Links), len(p.page.Controls)
	sharp := p.sharp
	p.sharp = max(1, sharp) * max(math.Hypot(t[0], t[1]), math.Hypot(t[2], t[3]))
	var sub []Op
	p.ops, p.clips, p.extX, p.extY = &sub, nil, math.Inf(-1), math.Inf(-1)
	return func() {
		right, bottom := p.extX, p.extY
		p.ops, p.clips, p.extX, p.extY = ops, clips, extX, extY
		p.sharp = sharp
		out, ok := p.transformOps(sub, t)
		if !ok {
			t, out = identity, sub
		}
		*p.ops = append(*p.ops, out...)
		bb := b.borderBox()
		if right = max(right, bb.Right()); bottom >= bb.Y || right >= bb.X {
			p.extent(mapBounds(t, Rect{bb.X, bb.Y, right - bb.X, max(bottom, bb.Bottom()) - bb.Y}))
		}
		for i := links; i < len(p.page.Links); i++ {
			p.page.Links[i].R = mapBounds(t, p.page.Links[i].R)
		}
		k := math.Sqrt(math.Abs(t[0]*t[3] - t[1]*t[2]))
		for i := controls; i < len(p.page.Controls); i++ {
			c := &p.page.Controls[i]
			c.R, c.Content = mapBounds(t, c.R), mapBounds(t, c.Content)
			c.Font.Size *= k
		}
	}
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
	dr, ok := p.l.fonts.(OpDrawer)
	if !ok {
		return nil, false
	}
	// The layer that all is in blends with what is below it, or starts
	// with that: it goes around the image, and its box is mapped.
	var out []Op
	if first := ops[0]; first.Kind == OpLayer && first.Radius == 0 && layerEnds(ops) == len(ops)-1 && (first.Text != "" || first.Backdrop != nil) {
		ring := first.Pts
		if ring == nil {
			r := first.R
			ring = []Point{{r.X, r.Y}, {r.Right(), r.Y}, {r.Right(), r.Bottom()}, {r.X, r.Bottom()}}
		}
		outer := scaleOps([]Op{first}, max(kx, ky), 0, 0)[0]
		outer.Filters, outer.Mask, outer.Fixed = nil, nil, p.fixed
		if first.Backdrop != nil {
			outer.R, outer.Pts = mapBounds(t, first.R), nil
			for _, q := range ring {
				x, y := t.apply(q.X, q.Y)
				outer.Pts = append(outer.Pts, Point{x, y})
			}
		}
		out = append(out, outer)
		defer func() {
			if ok {
				mapped = append(mapped, Op{Kind: OpLayerEnd, Width: first.Width, Fixed: p.fixed})
			}
		}()
		first.Width, first.Text, first.Backdrop = 1, "", nil
		ops = slices.Clone(ops)
		ops[0], ops[len(ops)-1].Width = first, 1
	}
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
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	for y := range h {
		for x := range w {
			u, v := inv.apply(float64(x)+0.5, float64(y)+0.5)
			u, v = u-0.5, v-0.5
			if u <= -1 || v <= -1 || u >= float64(sw) || v >= float64(sh) {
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
