package engine

import (
	"image"
	"image/color"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
	"golang.org/x/net/html"
)

// imageSize returns the size of an image in CSS pixels: its own for an SVG
// drawn at a higher resolution, else its size in pixels.
func imageSize(img image.Image) (float64, float64) {
	if s, ok := img.(interface{ LogicalSize() (float64, float64) }); ok {
		return s.LogicalSize()
	}
	sz := img.Bounds().Size()
	return float64(sz.X), float64(sz.Y)
}

type svgKey struct {
	n    *html.Node
	w, h int
	c    css.Color
}

// inlineSVG draws an inline <svg> element at w by h device pixels, with c
// as its currentColor. It returns nil when it cannot be drawn. The images
// are kept, as a page is painted again on every scroll.
func (d *Document) inlineSVG(n *html.Node, w, h int, c css.Color) image.Image {
	key := svgKey{n, w, h, c}
	if img, ok := d.svgs[key]; ok {
		return img
	}
	var b strings.Builder
	html.Render(&b, n)
	var img image.Image
	if rgba, err := svg.Render(b.String(), w, h, color.RGBA{c.R, c.G, c.B, 255}); err == nil {
		img = rgba
	}
	if d.svgs == nil || len(d.svgs) > 512 {
		d.svgs = map[svgKey]image.Image{}
	}
	d.svgs[key] = img
	return img
}
