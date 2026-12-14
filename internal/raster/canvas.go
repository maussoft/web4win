package raster

import (
	"image"
	"image/draw"
	"math"

	"github.com/maussoft/web4win/internal/engine"
)

// Canvas draws a page for the screen. It keeps the image between calls,
// so that scrolling draws only what came into view.
type Canvas struct {
	img    *image.RGBA
	page   *engine.Page
	sx, sy float64
	moves  bool // what is drawn of the page moves as a whole when it scrolls
}

// Draw draws what a w x h area shows of p when it is scrolled to sx, sy,
// rounded to whole pixels. The image is that of the canvas: the next call
// changes it.
func (c *Canvas) Draw(p *engine.Page, w, h int, sx, sy float64) *image.RGBA {
	sx, sy = math.Round(sx), math.Round(sy)
	w, h = max(w, 0), max(h, 0)
	all := image.Rect(0, 0, w, h)
	if c.img == nil || c.img.Rect != all {
		c.img, c.page = image.NewRGBA(all), nil
	}
	if p != c.page {
		c.page, c.moves = p, movesWhole(p.Ops)
		c.sx, c.sy = sx, sy
		c.paint(all)
		return c.img
	}
	dy := int(sy - c.sy)
	same := sx == c.sx
	c.sx, c.sy = sx, sy
	switch {
	case same && dy == 0:
	case !same || !c.moves || dy >= h || dy <= -h:
		c.paint(all)
	case dy > 0:
		copy(c.img.Pix, c.img.Pix[dy*c.img.Stride:])
		c.paint(image.Rect(0, h-dy, w, h))
	default:
		copy(c.img.Pix[-dy*c.img.Stride:], c.img.Pix[:(h+dy)*c.img.Stride])
		c.paint(image.Rect(0, 0, w, -dy))
	}
	return c.img
}

func (c *Canvas) paint(r image.Rectangle) {
	if r.Empty() {
		return
	}
	dst := c.img.SubImage(r).(*image.RGBA)
	draw.Draw(dst, r, image.NewUniform(rgba(c.page.Background)), image.Point{}, draw.Src)
	paintOps(dst, c.page.Ops, c.sx, c.sy)
}

// movesWhole tells whether ops look the same at each scroll position:
// nothing is fixed to the viewport, and no blur or filter takes pixels
// from outside the part that is drawn.
func movesWhole(ops []engine.Op) bool {
	for i := range ops {
		op := &ops[i]
		if op.Fixed || op.Kind == engine.OpLayer && (op.Radius > 0 || len(op.Filters) > 0 || len(op.Backdrop) > 0) {
			return false
		}
	}
	return true
}
