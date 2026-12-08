package ui

import (
	"image"
	"image/draw"
	"math"

	"golang.org/x/image/vector"
)

// figure is a closed polygon in device pixels. Shapes with curves are
// flattened into figures, finely enough that the error stays under a
// tenth of a pixel.
type figure [][2]float64

// arcSteps returns the number of segments for a quarter of a circle of
// radius r.
func arcSteps(r float64) int {
	if r <= 0.5 {
		return 1
	}
	// The sagitta of a segment of angle t is r(1-cos(t/2)).
	t := 2 * math.Acos(1-0.1/r)
	return max(2, min(128, int(math.Ceil(math.Pi/2/t))))
}

// arc adds a quarter of an ellipse around (cx, cy), from angle start
// clockwise on screen, where y points down.
func arc(f figure, cx, cy, rx, ry, start float64) figure {
	n := arcSteps(max(rx, ry))
	for i := 0; i <= n; i++ {
		a := start + float64(i)*math.Pi/2/float64(n)
		f = append(f, [2]float64{cx + math.Cos(a)*rx, cy + math.Sin(a)*ry})
	}
	return f
}

// roundRectFigure returns the rectangle from (x0, y0) to (x1, y1) with
// corners rounded by rad, clockwise.
func roundRectFigure(x0, y0, x1, y1, rad float64) figure {
	rad = min(rad, (x1-x0)/2, (y1-y0)/2)
	if rad <= 0 {
		return figure{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
	}
	var f figure
	f = arc(f, x1-rad, y0+rad, rad, rad, -math.Pi/2)
	f = arc(f, x1-rad, y1-rad, rad, rad, 0)
	f = arc(f, x0+rad, y1-rad, rad, rad, math.Pi/2)
	f = arc(f, x0+rad, y0+rad, rad, rad, math.Pi)
	return f
}

// ellipseFigure returns the ellipse in the rectangle from (x0, y0) to
// (x1, y1), clockwise.
func ellipseFigure(x0, y0, x1, y1 float64) figure {
	cx, cy, rx, ry := (x0+x1)/2, (y0+y1)/2, (x1-x0)/2, (y1-y0)/2
	var f figure
	for q := range 4 {
		f = arc(f, cx, cy, rx, ry, float64(q)*math.Pi/2)
	}
	return f
}

// reversed returns f in the opposite direction, which makes it a hole in
// a figure that goes the other way.
func reversed(f figure) figure {
	r := make(figure, len(f))
	for i, p := range f {
		r[len(f)-1-i] = p
	}
	return r
}

// bounds returns the pixels that f touches.
func (f figure) bounds() image.Rectangle {
	if len(f) == 0 {
		return image.Rectangle{}
	}
	x0, y0, x1, y1 := f[0][0], f[0][1], f[0][0], f[0][1]
	for _, p := range f {
		x0, y0, x1, y1 = min(x0, p[0]), min(y0, p[1]), max(x1, p[0]), max(y1, p[1])
	}
	return image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1)))
}

// clipFigure clips f to the rectangle from (x0, y0) to (x1, y1), which
// keeps what is inside the same and keeps the coordinates small.
func clipFigure(f figure, x0, y0, x1, y1 float64) figure {
	edge := func(f figure, inside func(p [2]float64) bool, cut func(a, b [2]float64) [2]float64) figure {
		if len(f) == 0 {
			return f
		}
		var out figure
		prev := f[len(f)-1]
		for _, p := range f {
			switch {
			case inside(p) && inside(prev):
				out = append(out, p)
			case inside(p):
				out = append(out, cut(prev, p), p)
			case inside(prev):
				out = append(out, cut(prev, p))
			}
			prev = p
		}
		return out
	}
	atX := func(x float64) func(a, b [2]float64) [2]float64 {
		return func(a, b [2]float64) [2]float64 {
			return [2]float64{x, a[1] + (b[1]-a[1])*(x-a[0])/(b[0]-a[0])}
		}
	}
	atY := func(y float64) func(a, b [2]float64) [2]float64 {
		return func(a, b [2]float64) [2]float64 {
			return [2]float64{a[0] + (b[0]-a[0])*(y-a[1])/(b[1]-a[1]), y}
		}
	}
	f = edge(f, func(p [2]float64) bool { return p[0] >= x0 }, atX(x0))
	f = edge(f, func(p [2]float64) bool { return p[0] <= x1 }, atX(x1))
	f = edge(f, func(p [2]float64) bool { return p[1] >= y0 }, atY(y0))
	f = edge(f, func(p [2]float64) bool { return p[1] <= y1 }, atY(y1))
	return f
}

// coverage rasterizes figures with antialiasing. Under the non-zero rule
// a figure in the opposite direction of the first is a hole in it.
type coverage struct {
	z    *vector.Rasterizer
	mask image.Alpha
}

// rasterize returns how much of each pixel of r the figures cover, from
// 0 to 255, in rows of r.Dx() bytes. The result is valid up to the next
// call.
func (c *coverage) rasterize(figs []figure, r image.Rectangle) []byte {
	w, h := r.Dx(), r.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	if c.z == nil {
		c.z = vector.NewRasterizer(w, h)
	} else {
		c.z.Reset(w, h)
	}
	c.z.DrawOp = draw.Src
	ox, oy := float64(r.Min.X), float64(r.Min.Y)
	for _, f := range figs {
		// A pixel of margin, so that no edge lies on the border.
		f = clipFigure(f, ox-1, oy-1, ox+float64(w)+1, oy+float64(h)+1)
		if len(f) < 3 {
			continue
		}
		c.z.MoveTo(float32(f[0][0]-ox), float32(f[0][1]-oy))
		for _, p := range f[1:] {
			c.z.LineTo(float32(p[0]-ox), float32(p[1]-oy))
		}
		c.z.ClosePath()
	}
	if cap(c.mask.Pix) < w*h {
		c.mask.Pix = make([]byte, w*h)
	}
	c.mask.Pix = c.mask.Pix[:w*h]
	c.mask.Stride, c.mask.Rect = w, image.Rect(0, 0, w, h)
	c.z.Draw(&c.mask, c.mask.Rect, image.Opaque, image.Point{})
	return c.mask.Pix
}
