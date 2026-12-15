package engine

import (
	"bytes"
	"cmp"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"

	"github.com/srwiley/rasterx"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
)

// The outlines of border shapes are made by the filler and stroker that SVG
// images are drawn with: a shape then has the same edges as the SVG circles
// and strokes that tests compare it with.

// A shapePath is the outline of a shape. It is a pathSink, with the curves and
// arcs as SVG draws them.
type shapePath struct {
	p          svg.Path
	start, pen [2]float64
}

func (c *shapePath) add(pts ...Point) {
	seg := [][2]float64{c.pen}
	for _, p := range pts {
		seg = append(seg, [2]float64{p.X, p.Y})
	}
	c.pen = seg[len(seg)-1]
	c.p = append(c.p, svg.Segment{Pts: seg})
}

func (c *shapePath) moveTo(p Point) {
	c.start = [2]float64{p.X, p.Y}
	c.pen = c.start
	c.p = append(c.p, svg.Segment{Pts: [][2]float64{c.start}})
}

func (c *shapePath) closePath() {
	c.p = append(c.p, svg.Segment{Pts: [][2]float64{c.pen, c.start}, Close: true})
	c.pen = c.start
}

func (c *shapePath) lineTo(p Point)                { c.add(p) }
func (c *shapePath) cubeTo(from, c1, c2, to Point) { c.add(c1, c2, to) }
func (c *shapePath) quadTo(from, c1, to Point)     { c.add(c1, to) }

func (c *shapePath) arcTo(from Point, rx, ry, rot float64, large, sweep bool, to Point) {
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 || from == to {
		c.lineTo(to)
		return
	}
	c.arc(from, rx, ry, rot, large, sweep, to, nil)
}

// arc adds an arc around centre, or the one that SVG gives it when nil.
func (c *shapePath) arc(from Point, rx, ry, rot float64, large, sweep bool, to Point, centre *Point) {
	flag := func(b bool) float64 {
		if b {
			return 1
		}
		return 0
	}
	// rasterx rounds its points to 64ths, so it is given the arc as large as
	// its fixed point numbers have room for, from the origin.
	reach := 4*(rx+ry) + 4*math.Hypot(to.X-from.X, to.Y-from.Y)
	k := math.Exp2(math.Floor(math.Log2((1 << 24) / reach)))
	if !(k > 0) || math.IsInf(k, 0) {
		c.lineTo(to)
		return
	}
	pts := []float64{rx * k, ry * k, rot, flag(large), flag(sweep), (to.X - from.X) * k, (to.Y - from.Y) * k}
	var cx, cy float64
	if centre != nil {
		cx, cy = (centre.X-from.X)*k, (centre.Y-from.Y)*k
	} else {
		cx, cy = rasterx.FindEllipseCenter(&pts[0], &pts[1], rot*math.Pi/180, 0, 0, pts[5], pts[6], !sweep, !large)
	}
	var arc rasterx.Path
	arc.Start(fixed.Point26_6{})
	rasterx.AddArc(pts, cx, cy, 0, 0, &arc)
	for _, s := range (svg.Path{}).AppendPath(arc, k)[1:] {
		for i := range s.Pts {
			s.Pts[i][0] += from.X
			s.Pts[i][1] += from.Y
		}
		c.p = append(c.p, s)
	}
	c.pen = [2]float64{to.X, to.Y}
}

// translated returns the path moved by o.
func (c *shapePath) translated(o Point) svg.Path {
	for _, s := range c.p {
		for i := range s.Pts {
			s.Pts[i][0] += o.X
			s.Pts[i][1] += o.Y
		}
	}
	return c.p
}

// toLines returns polygons as lines of points.
func toLines(polys [][][2]float64) [][]Point {
	out := make([][]Point, len(polys))
	for i, l := range polys {
		out[i] = make([]Point, len(l))
		for k, p := range l {
			out[i][k] = Point{p[0], p[1]}
		}
	}
	return out
}

// loops joins polylines into closed polygons: a stroker draws its
// outline in pieces, each starting where another ends. A piece whose
// end starts no other is closed as it is.
func loops(lines [][]Point) [][]Point {
	starts := map[Point][]int{}
	for i, l := range lines {
		starts[l[0]] = append(starts[l[0]], i)
	}
	used := make([]bool, len(lines))
	take := func(p Point) int {
		is := starts[p]
		for k, i := range is {
			if !used[i] {
				starts[p] = append(is[:k:k], is[k+1:]...)
				used[i] = true
				return i
			}
		}
		return -1
	}
	var out [][]Point
	for i, l := range lines {
		if used[i] {
			continue
		}
		used[i] = true
		pts := append([]Point{}, l...)
		for range lines {
			end := pts[len(pts)-1]
			if end == pts[0] {
				break
			}
			j := take(end)
			if j < 0 {
				break
			}
			pts = append(pts, lines[j][1:]...)
		}
		if len(pts) > 1 && pts[len(pts)-1] == pts[0] {
			pts = pts[:len(pts)-1]
		}
		if len(pts) >= 3 {
			out = append(out, pts)
		}
	}
	// The largest first, for what takes the bounds of the first.
	slices.SortStableFunc(out, func(a, b []Point) int {
		ra, rb := pointsArea(a), pointsArea(b)
		return cmp.Compare(rb.W*rb.H, ra.W*ra.H)
	})
	return out
}

// fillLines returns the outline of a path filled, with its curves
// flattened, as polylines that end where they start, which a rasterizer
// fills by the nonzero rule.
func fillLines(path svg.Path) [][]Point {
	return toLines(svg.FillLines(path))
}

// strokeLines returns the outline of a stroke w wide along the path, with
// mitred joins, as fillLines does. With dashes, it is dashed: dashes and gaps
// of those lengths in turn. CSS has no limit for the joins. This is that of
// SVG, 4, and a little for corners that are at it but for their rounding to
// pixels, as tests expect.
func strokeLines(path svg.Path, w float64, dashes ...float64) [][]Point {
	if w <= 0 {
		return nil
	}
	return toLines(svg.StrokeLines(path, w, 4.01, dashes))
}

// reversedLines returns polylines that go the other way round.
func reversedLines(lines [][]Point) [][]Point {
	out := make([][]Point, len(lines))
	for i, l := range lines {
		r := make([]Point, len(l))
		for k, p := range l {
			r[len(l)-1-k] = p
		}
		out[len(lines)-1-i] = r
	}
	return out
}

// windingArea returns the signed area that polylines enclose.
func windingArea(lines [][]Point) float64 {
	a := 0.0
	for _, l := range lines {
		for k := 1; k < len(l); k++ {
			a += l[k-1].X*l[k].Y - l[k].X*l[k-1].Y
		}
	}
	return a / 2
}

// polyPath returns a path of the polygons.
func polyPath(polys [][]Point) svg.Path {
	var c shapePath
	for _, poly := range polys {
		if len(poly) < 2 {
			continue
		}
		c.moveTo(poly[0])
		for _, pt := range poly[1:] {
			c.lineTo(pt)
		}
		c.closePath()
	}
	return c.p
}

// ellipsePath returns the path of an ellipse, as SVG draws one.
func ellipsePath(cx, cy, rx, ry float64) svg.Path {
	var c shapePath
	p := Point{cx + rx, cy}
	c.moveTo(p)
	c.arc(p, rx, ry, 0, true, false, p, &Point{cx, cy})
	c.closePath()
	return c.p
}

// linesCoverage returns how much of each pixel of b the polylines cover
// by the nonzero rule, from 0 to 1, row by row.
func linesCoverage(b image.Rectangle, lines [][]Point) []float32 {
	w, h := b.Dx(), b.Dy()
	out := make([]float32, w*h)
	if w <= 0 || h <= 0 || len(lines) == 0 {
		return out
	}
	return maskCoverage(linesRasterizer(b, lines), w, h)
}

// NewRasterizer returns a rasterizer of at least w by h pixels that works
// in floating point, which vector does only above 512 pixels: in fixed
// point it covers the pixels at an edge a little differently, so that an
// edge would not look the same in a small shape as in a large one, nor as in
// an SVG image.
func NewRasterizer(w, h int) *vector.Rasterizer {
	if w <= 512 && h <= 512 {
		if h <= w {
			w = 513
		} else {
			h = 513
		}
	}
	return vector.NewRasterizer(w, h)
}

// maskCoverage draws z into a mask of its whole size and returns how much
// of each of its top left w by h pixels is covered, row by row.
func maskCoverage(z *vector.Rasterizer, w, h int) []float32 {
	m := image.NewAlpha(z.Bounds())
	z.Draw(m, m.Bounds(), image.Opaque, image.Point{})
	out := make([]float32, w*h)
	var last []uint8
	for y := range h {
		row := m.Pix[y*m.Stride : y*m.Stride+w]
		if bytes.Equal(row, last) {
			copy(out[y*w:(y+1)*w], out[(y-1)*w:]) // as between the corners of a box
			continue
		}
		last = row
		for x, v := range row {
			if v != 0 {
				out[y*w+x] = float32(v) / 255
			}
		}
	}
	return out
}

// linesRasterizer returns a rasterizer of the pixels b with the polylines.
func linesRasterizer(b image.Rectangle, lines [][]Point) *vector.Rasterizer {
	z := NewRasterizer(b.Dx(), b.Dy())
	ox, oy := float64(b.Min.X), float64(b.Min.Y)
	for _, pts := range lines {
		z.MoveTo(float32(pts[0].X-ox), float32(pts[0].Y-oy))
		for _, pt := range pts[1:] {
			z.LineTo(float32(pt.X-ox), float32(pt.Y-oy))
		}
	}
	return z
}

// linesBounds returns the pixels that polylines reach into.
func linesBounds(lines [][]Point) image.Rectangle {
	var b image.Rectangle
	for _, l := range lines {
		r := pointsArea(l)
		b = b.Union(image.Rect(int(math.Floor(r.X)), int(math.Floor(r.Y)), int(math.Ceil(r.Right())), int(math.Ceil(r.Bottom()))))
	}
	return b
}

// paintLines paints the area of polylines, filled by the nonzero rule, in
// colour c, as an image: drawn as SVG draws a shape, to a layer of its
// own that is then drawn on the page.
func (p *painter) paintLines(lines [][]Point, c css.Color) {
	b := linesBounds(lines)
	if t, ok := p.top(); ok {
		b = b.Intersect(image.Rect(int(math.Floor(t.X)), int(math.Floor(t.Y)), int(math.Ceil(t.Right())), int(math.Ceil(t.Bottom()))))
	}
	if b.Empty() || c.A == 0 || b.Dx()*b.Dy() > 1<<24 {
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	drawLines(img, b.Min, lines, color.NRGBA{c.R, c.G, c.B, c.A})
	p.emit(Op{Kind: OpImage, R: Rect{float64(b.Min.X), float64(b.Min.Y), float64(b.Dx()), float64(b.Dy())}, Img: img})
}

// drawLines fills polylines by the nonzero rule in colour c in img, whose
// top left is at o.
func drawLines(img *image.RGBA, o image.Point, lines [][]Point, c color.Color) {
	polys := make([][][2]float64, len(lines))
	for i, l := range lines {
		polys[i] = make([][2]float64, len(l))
		for k, p := range l {
			polys[i][k] = [2]float64{p.X, p.Y}
		}
	}
	svg.DrawLines(img, float64(o.X), float64(o.Y), polys, c)
}

// paintCoverage paints colour c over the pixels b by their coverage cov,
// row by row, as an image, as paintLines does.
func (p *painter) paintCoverage(b image.Rectangle, cov []float32, c css.Color) {
	if b.Empty() || c.A == 0 || !slices.ContainsFunc(cov, func(v float32) bool { return v > 0 }) {
		return
	}
	m := image.NewAlpha(image.Rect(0, 0, b.Dx(), b.Dy()))
	for i, v := range cov {
		m.Pix[i] = uint8(max(0, min(1, v))*255 + 0.5)
	}
	img := image.NewRGBA(m.Rect)
	draw.DrawMask(img, img.Rect, image.NewUniform(color.NRGBA{c.R, c.G, c.B, c.A}), image.Point{}, m, image.Point{}, draw.Over)
	p.emit(Op{Kind: OpImage, R: Rect{float64(b.Min.X), float64(b.Min.Y), float64(b.Dx()), float64(b.Dy())}, Img: img})
}
