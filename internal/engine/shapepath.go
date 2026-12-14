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
)

// The outlines of border shapes are made with the filler and stroker of
// rasterx, which SVG images are drawn with too: a shape then has the same
// edges as the SVG circles and strokes that tests compare it with.

// collector is a rasterx.Scanner that keeps the lines drawn to it, as
// polylines: one for each Start.
type collector struct {
	lines [][]fixed.Point26_6
}

func (c *collector) Start(a fixed.Point26_6) {
	c.lines = append(c.lines, []fixed.Point26_6{a})
}

func (c *collector) Line(b fixed.Point26_6) {
	if len(c.lines) == 0 {
		c.Start(b)
		return
	}
	c.lines[len(c.lines)-1] = append(c.lines[len(c.lines)-1], b)
}

func (c *collector) Draw()                              {}
func (c *collector) GetPathExtent() fixed.Rectangle26_6 { return fixed.Rectangle26_6{} }
func (c *collector) SetBounds(w, h int)                 {}
func (c *collector) SetColor(color interface{})         {}
func (c *collector) SetWinding(useNonZeroWinding bool)  {}
func (c *collector) Clear()                             { c.lines = nil }
func (c *collector) SetClip(rect image.Rectangle)       {}
func toFixed(x float64) fixed.Int26_6                   { return fixed.Int26_6(math.Round(x * 64)) }
func fixedPt(x, y float64) fixed.Point26_6              { return fixed.Point26_6{X: toFixed(x), Y: toFixed(y)} }
func fromFixed(p fixed.Point26_6) Point                 { return Point{float64(p.X) / 64, float64(p.Y) / 64} }

// polylines returns the lines drawn, in the order they were drawn, which
// a rasterizer fills by the nonzero rule.
func (c *collector) polylines() [][]Point {
	out := make([][]Point, 0, len(c.lines))
	for _, l := range c.lines {
		if len(l) < 2 {
			continue
		}
		poly := make([]Point, len(l))
		for k, p := range l {
			poly[k] = fromFixed(p)
		}
		out = append(out, poly)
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
// flattened, as polylines; see collector.polylines.
func fillLines(path rasterx.Path) [][]Point {
	c := &collector{}
	f := rasterx.NewFiller(1, 1, c)
	c.Clear()
	path.AddTo(f)
	f.Stop(true)
	return c.polylines()
}

// strokeLines returns the outline of a stroke w wide along the path, with
// mitred joins up to the miter limit of SVG, 4, as polylines; see
// collector.polylines. With dashes, it is dashed: dashes and gaps of
// those lengths in turn.
func strokeLines(path rasterx.Path, w float64, dashes ...float64) [][]Point {
	if w <= 0 {
		return nil
	}
	c := &collector{}
	s := rasterx.NewDasher(1, 1, c)
	s.SetStroke(toFixed(w), 4*64, rasterx.ButtCap, nil, nil, rasterx.Miter, dashes, 0)
	c.Clear()
	path.AddTo(s)
	s.Stop(true)
	return c.polylines()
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
func polyPath(polys [][]Point) rasterx.Path {
	var p rasterx.Path
	for _, poly := range polys {
		if len(poly) < 2 {
			continue
		}
		p.Start(fixedPt(poly[0].X, poly[0].Y))
		for _, pt := range poly[1:] {
			p.Line(fixedPt(pt.X, pt.Y))
		}
		p.Stop(true)
	}
	return p
}

// ellipsePath returns the path of an ellipse, as an SVG ellipse is drawn
// in a user space whose origin is at o, a whole pixel: the curves are
// rounded to the 64th of a pixel there.
func ellipsePath(o Point, cx, cy, rx, ry float64) rasterx.Path {
	var p rasterx.Path
	cx, cy = cx-o.X, cy-o.Y
	x, y := cx+rx, cy
	p.Start(fixedPt(x, y))
	rasterx.AddArc([]float64{rx, ry, 0, 1, 0, x, y}, cx, cy, x, y, &p)
	p.Stop(true)
	return translatedPath(p, o)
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
// edge would not look the same in a small shape as in a large one. It is
// for shadows and the shapes of boxes; the shapes that tests compare with
// SVG are drawn as rasterx draws SVG, at their size.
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
	z := vector.NewRasterizer(b.Dx(), b.Dy())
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
	src := image.NewUniform(color.NRGBA{c.R, c.G, c.B, c.A})
	linesRasterizer(b, lines).Draw(img, img.Bounds(), src, image.Point{})
	p.emit(Op{Kind: OpImage, R: Rect{float64(b.Min.X), float64(b.Min.Y), float64(b.Dx()), float64(b.Dy())}, Img: img})
}

// curvePath is a pathSink that makes a rasterx path of a path, with its
// curves and arcs as SVG draws them, in coordinates from the origin of
// the reference box.
type curvePath struct {
	p rasterx.Path
}

func (c *curvePath) moveTo(p Point) { c.p.Start(fixedPt(p.X, p.Y)) }
func (c *curvePath) lineTo(p Point) { c.p.Line(fixedPt(p.X, p.Y)) }
func (c *curvePath) closePath()     { c.p.Stop(true) }

func (c *curvePath) cubeTo(from, c1, c2, to Point) {
	c.p.CubeBezier(fixedPt(c1.X, c1.Y), fixedPt(c2.X, c2.Y), fixedPt(to.X, to.Y))
}

func (c *curvePath) quadTo(from, c1, to Point) {
	c.p.QuadBezier(fixedPt(c1.X, c1.Y), fixedPt(to.X, to.Y))
}

func (c *curvePath) arcTo(from Point, rx, ry, rot float64, large, sweep bool, to Point) {
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 || from == to {
		c.lineTo(to)
		return
	}
	flag := func(b bool) float64 {
		if b {
			return 1
		}
		return 0
	}
	pts := []float64{rx, ry, rot, flag(large), flag(sweep), to.X, to.Y}
	cx, cy := rasterx.FindEllipseCenter(&pts[0], &pts[1], rot*math.Pi/180, from.X, from.Y, to.X, to.Y, !sweep, !large)
	rasterx.AddArc(pts, cx, cy, from.X, from.Y, &c.p)
}

// translatedPath returns the path moved by o.
func translatedPath(p rasterx.Path, o Point) rasterx.Path {
	if o == (Point{}) {
		return p
	}
	var out rasterx.Path
	p.AddTo(&rasterx.MatrixAdder{M: rasterx.Identity.Translate(o.X, o.Y), Adder: &out})
	return out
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
