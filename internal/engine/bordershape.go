package engine

import (
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/srwiley/rasterx"

	"github.com/maussoft/web4win/internal/css"
)

// borderShape is a value of border-shape: one shape, whose border is a
// stroke along it as wide as the border of the relevant side, or two,
// whose border is between them. Each shape is in its geometry box.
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

// edgeShape is a shape of a border shape in its geometry box: a path,
// which is also an ellipse or a rounded rectangle when ell or rr is set,
// to be moved out or in exactly.
type edgeShape struct {
	path rasterx.Path
	ell  *ellipseArc
	rr   *Rect
	rad  Radii
}

// edge returns a shape of a border shape in gm, in its geometry box, by
// default def. Circles and ellipses are curves, as in SVG.
func (cp *ClipPath) edge(gm geom, def string) edgeShape {
	box := cp.box
	if box == "" {
		box = def
	}
	r, _ := gm.refBox(box)
	switch cp.shape.kind {
	case "circle", "ellipse":
		cx, cy, rx, ry, ok := cp.shape.ellipse(r)
		if !ok {
			return edgeShape{}
		}
		// In the space of the padding box, where an SVG image in its
		// place would draw.
		pad, _ := gm.g.area("padding-box")
		e := &ellipseArc{Point{math.Round(pad.X), math.Round(pad.Y)}, cx, cy, rx, ry}
		return edgeShape{path: e.path(0), ell: e}
	case "inset":
		ir, rad, ok := cp.shape.insetRect(r)
		if !ok {
			return edgeShape{}
		}
		return edgeShape{path: polyPath([][]Point{roundPath(ir, rad)}), rr: &ir, rad: rad}
	}
	if k := cp.shape.kind; (k == "path" || k == "shape") && r.W > 0 && r.H > 0 {
		// Curves and arcs as SVG draws them, from the origin of the box.
		c := &curvePath{}
		walkPath(cp.shape.cmds, r, c)
		return edgeShape{path: translatedPath(c.p, Point{r.X, r.Y})}
	}
	paths, _ := cp.shape.paths(r)
	return edgeShape{path: polyPath(paths)}
}

// grownPath returns the shape moved out by d, in by a negative d.
func (e edgeShape) grownPath(d float64) rasterx.Path {
	switch {
	case d == 0:
		return e.path
	case e.ell != nil:
		return e.ell.path(d)
	case e.rr != nil:
		r := Rect{e.rr.X - d, e.rr.Y - d, e.rr.W + 2*d, e.rr.H + 2*d}
		if r.W <= 0 || r.H <= 0 {
			return nil
		}
		return polyPath([][]Point{roundPath(r, spreadRadii(e.rad, d))})
	}
	var out [][]Point
	for _, poly := range loops(fillLines(e.path)) {
		g := offsetPolygon(poly, d)
		if windingArea([][]Point{append(g, g[0])})*windingArea([][]Point{append(poly, poly[0])}) <= 0 {
			// Moved in so far that nothing is left.
			continue
		}
		out = append(out, g)
	}
	return polyPath(out)
}

// grown returns the shape moved out by d as polylines.
func (e edgeShape) grown(d float64) [][]Point {
	return fillLines(e.grownPath(d))
}

// ellipseArc is an ellipse, drawn in the space whose origin is o.
type ellipseArc struct {
	o              Point
	cx, cy, rx, ry float64
}

// path returns the path of the ellipse grown by d.
func (e *ellipseArc) path(d float64) rasterx.Path {
	if e.rx+d <= 0 || e.ry+d <= 0 {
		return nil
	}
	return ellipsePath(e.o, e.cx, e.cy, e.rx+d, e.ry+d)
}

// shapeGeom is the geometry of the border shape of a box.
type shapeGeom struct {
	// The shape and the width of the stroke along it, or the outer and
	// the inner shape, between which the border is, when two is set.
	shape, inner edgeShape
	two          bool
	w            float64
	color        css.Color
}

// geometry returns the border shape of a box of geometry g with style st.
func (bs *borderShape) geometry(st *Style, g bgBox) shapeGeom {
	gm := geom{g: g, margin: g.margin}
	// The relevant side: the first of block-start, inline-start,
	// block-end and inline-end with a border style, else block-start.
	order := [4]int{0, 3, 2, 1} // top, left, bottom, right
	switch st.WritingMode {
	case "vertical-rl", "sideways-rl":
		order = [4]int{1, 0, 3, 2}
	case "vertical-lr":
		order = [4]int{3, 0, 1, 2}
	case "sideways-lr":
		order = [4]int{3, 2, 1, 0}
	}
	if st.Direction == "rtl" {
		// The inline sides the other way round.
		order[1], order[3] = order[3], order[1]
	}
	side := order[0]
	for _, i := range order {
		if s := st.BorderStyle[i]; s != "none" && s != "hidden" && s != "" {
			side = i
			break
		}
	}
	sg := shapeGeom{color: st.BorderColor[side], w: g.bw[side]}
	if bs.inner != nil {
		sg.two = true
		sg.shape = bs.outer.edge(gm, "border-box")
		sg.inner = bs.inner.edge(gm, "padding-box")
		return sg
	}
	sg.shape = bs.outer.edge(gm, "half-border-box")
	return sg
}

// innerEdge returns the inner edge of the border, as polylines: the
// inner shape, or the shape moved in by half the stroke.
func (sg shapeGeom) innerEdge() [][]Point {
	return sg.innerGrown(0)
}

// innerGrown returns the inner edge of the border moved out by d.
func (sg shapeGeom) innerGrown(d float64) [][]Point {
	if sg.two {
		return sg.inner.grown(d)
	}
	return sg.shape.grown(d - sg.w/2)
}

// outerGrown returns the outer edge of the border moved out by d.
func (sg shapeGeom) outerGrown(d float64) [][]Point {
	if sg.two {
		return sg.shape.grown(d)
	}
	return sg.shape.grown(d + sg.w/2)
}

// outerBand returns the band from d0 to d1 out of the outer edge of the
// border, as polylines: a stroke along the edge moved out half way.
// With dashes, it is dashed.
func (sg shapeGeom) outerBand(d0, d1 float64, dashes ...float64) [][]Point {
	mid := (d0 + d1) / 2
	if !sg.two {
		mid += sg.w / 2
	}
	if sg.shape.rr != nil && len(dashes) == 0 {
		// Between the rounded rectangles, as outlines of rounded boxes.
		outer, inner := sg.outerGrown(d1), sg.outerGrown(d0)
		if windingArea(outer)*windingArea(inner) > 0 {
			inner = reversedLines(inner)
		}
		return append(outer, inner...)
	}
	return strokeLines(sg.shape.grownPath(mid), d1-d0, dashes...)
}

// shapeOutline paints the outline of a box of geometry g with style st
// and a border shape: along the outer edge of its border, moved out by
// the offset o, w wide, in the style sty and colour c.
func (p *painter) shapeOutline(st *Style, g bgBox, w, o float64, sty string, c css.Color) {
	sg := st.BorderShape.geometry(st, g)
	band := func(d0, d1 float64, c css.Color) {
		if d1 > d0 {
			p.paintLines(sg.outerBand(d0, d1), c)
		}
	}
	dark, light := darker(c), lighter(c)
	if sty == "double" && w < 3 {
		sty = "solid" // too thin for two lines
	}
	switch sty {
	case "double":
		t := w / 3
		band(o, o+t, c)
		band(o+w-t, o+w, c)
	case "groove":
		band(o, o+w/2, light)
		band(o+w/2, o+w, dark)
	case "ridge":
		band(o, o+w/2, dark)
		band(o+w/2, o+w, light)
	case "inset":
		band(o, o+w, dark)
	case "outset":
		band(o, o+w, light)
	case "dashed", "dotted":
		dash := []float64{2 * w, w}
		if sty == "dotted" {
			dash = []float64{w, w}
		}
		p.paintLines(sg.outerBand(o, o+w, dash...), c)
	default:
		band(o, o+w, c)
	}
}

// darker and lighter return the shades of a colour of a 3D outline along
// a border shape, as browsers make them.
func darker(c css.Color) css.Color {
	if c.R == 0 && c.G == 0 && c.B == 0 {
		return css.Color{R: 0x54, G: 0x54, B: 0x54, A: c.A}
	}
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	v := max(r, g, b)
	k := max(0, (v-0.33)/v) * math.Nextafter(256, 0)
	return css.Color{R: uint8(r * k), G: uint8(g * k), B: uint8(b * k), A: c.A}
}

func lighter(c css.Color) css.Color {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	v := max(r, g, b)
	if v == 0 {
		return css.Color{R: 0x54, G: 0x54, B: 0x54, A: c.A}
	}
	k := min(1, v+0.33) / v * math.Nextafter(256, 0)
	return css.Color{R: uint8(r * k), G: uint8(g * k), B: uint8(b * k), A: c.A}
}

// shapeShadow paints a shadow of a box with border shape sg: outside the
// outer edge, cast by what is inside it, or inside the inner edge, cast by
// what is outside it.
func (p *painter) shapeShadow(sg shapeGeom, sh Shadow, c css.Color) {
	var shape, clip [][]Point
	if sh.Inset {
		shape, clip = sg.innerGrown(-sh.Spread), sg.innerEdge()
	} else {
		shape, clip = sg.outerGrown(sh.Spread), sg.outer()
	}
	for _, l := range shape {
		for i := range l {
			l[i].X += sh.X
			l[i].Y += sh.Y
		}
	}
	var b image.Rectangle
	if sh.Inset {
		b = linesBounds(clip)
	} else {
		ext := int(math.Ceil(sh.Blur * 1.5))
		b = linesBounds(shape).Inset(-ext)
	}
	if b.Empty() || b.Dx()*b.Dy() > 1<<23 {
		return
	}
	sigma := sh.Blur / 2
	ext := 0
	if sigma >= 0.25 {
		ext = int(math.Ceil(sigma * 3))
	}
	m := linesCoverage(b.Inset(-ext), shape)
	cm := linesCoverage(b, clip)
	p.emitShadow(b, shadowPixels(b, m, sigma, sh.Inset, cm, !sh.Inset, c))
}

// fill returns the area that the backgrounds fill, as polylines: in the
// shape, or in the inner shape.
func (sg shapeGeom) fill() [][]Point {
	if sg.two {
		return sg.inner.grown(0)
	}
	return sg.shape.grown(0)
}

// border returns the area of the border, as polylines.
func (sg shapeGeom) border() [][]Point {
	if !sg.two && sg.shape.rr == nil {
		return strokeLines(sg.shape.path, sg.w)
	}
	// Between two shapes, or the edges of a stroke along a rounded
	// rectangle, as the borders of rounded boxes.
	outer, inner := sg.outerGrown(0), sg.innerEdge()
	if len(outer) == 0 {
		return nil
	}
	if windingArea(outer)*windingArea(inner) > 0 {
		inner = reversedLines(inner)
	}
	return append(outer, inner...)
}

// outer returns the area inside the outer edge of the border, as
// polylines.
func (sg shapeGeom) outer() [][]Point {
	fill := sg.shape.grown(0)
	if sg.two || sg.w <= 0 {
		return fill
	}
	// The shape and the stroke, both the same way round.
	stroke := sg.border()
	if windingArea(fill)*windingArea(stroke) < 0 {
		fill = reversedLines(fill)
	}
	return append(fill, stroke...)
}

// shapeBorders paints the border of a box of geometry g along its border
// shape, in the colour of the relevant side: a stroke as wide as its
// border, or the area between the two shapes, whatever the border style.
// With asPolys it is drawn as polygons rather than an image, to clip to.
func (p *painter) shapeBorders(st *Style, g bgBox, asPolys bool) {
	sg := st.BorderShape.geometry(st, g)
	if sg.color.A == 0 || !sg.two && sg.w <= 0 {
		return
	}
	lines := sg.border()
	if !asPolys {
		p.paintLines(lines, sg.color)
		return
	}
	if polys := loops(lines); len(polys) > 0 {
		p.emit(Op{Kind: OpPoly, Pts: polys[0], More: polys[1:], Color: sg.color, Smooth: true})
	}
}

// plainShape tells whether a box with style st has a border shape and
// only a background colour, in the border box, without inset shadows or
// a border image: the background and the border are then drawn together,
// as SVG draws a shape that is filled and stroked.
func plainShape(st *Style) bool {
	if st.BorderShape == nil || st.BgColor.A == 0 || st.Bg.hasImage() || st.BorderImg != nil && !st.BorderImg.Source.none() {
		return false
	}
	if ls := st.Bg.layers(); ls[len(ls)-1].clip != "border-box" {
		return false
	}
	for _, sh := range st.Shadows {
		if sh.Inset {
			return false
		}
	}
	return true
}

// shapeBox paints the background colour and the border of a box of
// geometry g with style st along its border shape, as one image.
func (p *painter) shapeBox(st *Style, g bgBox) {
	sg := st.BorderShape.geometry(st, g)
	fill := sg.fill()
	var border [][]Point
	if sg.color.A > 0 && (sg.two || sg.w > 0) {
		border = sg.border()
	}
	b := linesBounds(fill).Union(linesBounds(border))
	if t, ok := p.top(); ok {
		b = b.Intersect(image.Rect(int(math.Floor(t.X)), int(math.Floor(t.Y)), int(math.Ceil(t.Right())), int(math.Ceil(t.Bottom()))))
	}
	if b.Empty() || b.Dx()*b.Dy() > 1<<24 {
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for _, part := range []struct {
		lines [][]Point
		c     css.Color
	}{{fill, st.BgColor}, {border, sg.color}} {
		if len(part.lines) > 0 && part.c.A > 0 {
			src := image.NewUniform(color.NRGBA{part.c.R, part.c.G, part.c.B, part.c.A})
			linesRasterizer(b, part.lines).Draw(img, img.Bounds(), src, image.Point{})
		}
	}
	p.emit(Op{Kind: OpImage, R: Rect{float64(b.Min.X), float64(b.Min.Y), float64(b.Dx()), float64(b.Dy())}, Img: img})
}

// borderShapeArea returns the bounds of the border of a box of geometry
// g along its border shape, which can reach out of the border box.
func borderShapeArea(st *Style, g bgBox) Rect {
	var pts []Point
	for _, l := range st.BorderShape.geometry(st, g).outer() {
		pts = append(pts, l...)
	}
	if len(pts) == 0 {
		return g.r
	}
	return pointsArea(pts)
}

// inBorderShape clips what is painted after it to the border shape of a
// box of geometry g with style st, if it has one, up to what it returns
// is called: the backgrounds are in the shape, or in the inner shape;
// those clipped to the border area in the outer edge of the border.
func (p *painter) inBorderShape(st *Style, g bgBox) func() {
	if st == nil || st.BorderShape == nil {
		return func() {}
	}
	sg := st.BorderShape.geometry(st, g)
	area := true
	for _, l := range st.Bg.layers() {
		area = area && strings.Contains(l.clip, "border-area")
	}
	lines := sg.fill()
	if area {
		lines = sg.outer()
	}
	p.emit(Op{Kind: OpLayer, Width: 1, Text: "normal", Mask: &Mask{Clips: []MaskClip{{Paths: loops(lines)}}}})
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
