package engine

import (
	"math"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// borderShape is a value of border-shape: one shape, whose border is a
// stroke along it as wide as the top border, or two, whose border is
// between them. Each shape is in its geometry box.
type borderShape struct {
	outer, inner *ClipPath
}

// parseBorderShape parses a value of border-shape other than none.
func (s *Style) parseBorderShape(v string) (*borderShape, bool) {
	var shapes []*ClipPath
	for _, w := range css.Fields(v) {
		lw := strings.ToLower(w)
		if clipBoxKW(lw) {
			if len(shapes) == 0 || shapes[len(shapes)-1].box != "" {
				return nil, false
			}
			shapes[len(shapes)-1].box = lw
			continue
		}
		sh, ok := s.parseBasicShape(w)
		if !ok || len(shapes) == 2 {
			return nil, false
		}
		shapes = append(shapes, &ClipPath{shape: sh})
	}
	switch len(shapes) {
	case 1:
		return &borderShape{outer: shapes[0]}, true
	case 2:
		return &borderShape{outer: shapes[0], inner: shapes[1]}, true
	}
	return nil, false
}

// path returns the outline of a shape of a border shape in gm, in its
// geometry box, by default def.
func (cp *ClipPath) path(gm geom, def string) []Point {
	box := cp.box
	if box == "" {
		box = def
	}
	r, _ := gm.refBox(box)
	paths, _ := cp.shape.paths(r)
	if len(paths) == 0 {
		return nil
	}
	return paths[0]
}

// edges returns the outer and the inner edge of the border of a box of
// geometry g with border shape bs, and the shape that backgrounds fill.
func (bs *borderShape) edges(g bgBox) (outer, inner, fill []Point) {
	gm := geom{g: g}
	if bs.inner != nil {
		outer = bs.outer.path(gm, "border-box")
		inner = bs.inner.path(gm, "padding-box")
		return outer, inner, outer
	}
	fill = bs.outer.path(gm, "half-border-box")
	w := g.bw[0]
	if w <= 0 {
		w = max(g.bw[1], g.bw[2], g.bw[3])
	}
	if len(fill) < 3 || w <= 0 {
		return fill, nil, fill
	}
	return offsetPolygon(fill, w/2), offsetPolygon(fill, -w/2), fill
}

// shapeBorders paints the border of a box of geometry g along its border
// shape, in the colour and style of the first side that has a border.
func (p *painter) shapeBorders(st *Style, g bgBox) {
	outer, inner, _ := st.BorderShape.edges(g)
	if len(outer) < 3 || len(inner) < 3 {
		return
	}
	i := 0
	for i < 3 && (g.bw[i] <= 0 || st.BorderStyle[i] == "none" || st.BorderStyle[i] == "hidden") {
		i++
	}
	if st.BorderStyle[i] == "none" || st.BorderStyle[i] == "hidden" || st.BorderColor[i].IsZero() {
		return
	}
	p.emit(Op{Kind: OpPoly, Pts: outer, Hole: inner, Color: st.BorderColor[i], Smooth: true})
}

// borderShapeArea returns the bounds of the border of a box of geometry
// g along its border shape, which can reach out of the border box.
func borderShapeArea(st *Style, g bgBox) Rect {
	outer, _, _ := st.BorderShape.edges(g)
	if len(outer) == 0 {
		return g.r
	}
	x0, y0, x1, y1 := outer[0].X, outer[0].Y, outer[0].X, outer[0].Y
	for _, pt := range outer {
		x0, y0, x1, y1 = min(x0, pt.X), min(y0, pt.Y), max(x1, pt.X), max(y1, pt.Y)
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// inBorderShape clips what is painted after it to the border shape of a
// box of geometry g with style st, if it has one, up to what it returns
// is called: the backgrounds are in the shape, those clipped to the
// border area in the outer edge of the border.
func (p *painter) inBorderShape(st *Style, g bgBox) func() {
	if st == nil || st.BorderShape == nil {
		return func() {}
	}
	outer, _, fill := st.BorderShape.edges(g)
	area := true
	for _, l := range st.Bg.layers() {
		area = area && strings.Contains(l.clip, "border-area")
	}
	if area {
		fill = outer
	}
	p.emit(Op{Kind: OpLayer, Width: 1, Text: "normal", Mask: &Mask{Clips: []MaskClip{{Paths: [][]Point{fill}}}}})
	return func() { p.emit(Op{Kind: OpLayerEnd, Width: 1}) }
}

// offsetPolygon returns a closed polygon moved out by d along the normals
// of its sides, in by a negative d, with mitred corners that are cut off
// where they would reach out more than four times d.
func offsetPolygon(pts []Point, d float64) []Point {
	var ps []Point
	for i, pt := range pts {
		if q := pts[(i+len(pts)-1)%len(pts)]; math.Hypot(pt.X-q.X, pt.Y-q.Y) > 1e-9 {
			ps = append(ps, pt)
		}
	}
	n := len(ps)
	if n < 3 {
		return pts
	}
	area := 0.0
	for i := range ps {
		a, b := ps[i], ps[(i+1)%n]
		area += a.X*b.Y - b.X*a.Y
	}
	// The outward normal of a side from a to b, by the direction the
	// polygon turns in.
	sgn := 1.0
	if area < 0 {
		sgn = -1
	}
	normal := func(a, b Point) Point {
		dx, dy := b.X-a.X, b.Y-a.Y
		l := math.Hypot(dx, dy)
		return Point{sgn * dy / l, -sgn * dx / l}
	}
	var out []Point
	for i := range ps {
		a, b, c := ps[(i+n-1)%n], ps[i], ps[(i+1)%n]
		n1, n2 := normal(a, b), normal(b, c)
		m := Point{n1.X + n2.X, n1.Y + n2.Y}
		ml := math.Hypot(m.X, m.Y)
		cos := 0.0
		if ml > 1e-9 {
			m = Point{m.X / ml, m.Y / ml}
			cos = m.X*n1.X + m.Y*n1.Y
		}
		if cos < 0.25 {
			// Beveled.
			out = append(out, Point{b.X + n1.X*d, b.Y + n1.Y*d}, Point{b.X + n2.X*d, b.Y + n2.Y*d})
			continue
		}
		out = append(out, Point{b.X + m.X*d/cos, b.Y + m.Y*d/cos})
	}
	return out
}
