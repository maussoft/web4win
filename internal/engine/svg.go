package engine

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"maps"
	"slices"
	"strings"

	"image/color"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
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

// setNatural sets the intrinsic size of a replaced box b with the image
// img, at sc device pixels per CSS pixel. An SVG image may lack a natural
// width, height or ratio: a missing width fills the line (see
// replacedSize), a missing height is 150px unless the ratio gives it.
// With object-view-box the view box gives the natural size.
func setNatural(b *Box, img image.Image, sc float64) {
	si, ok := img.(*svg.Image)
	if !ok || si.Src == "" {
		iw, ih := imageSize(img)
		b.intrW, b.intrH = iw*sc, ih*sc
		if vb := b.st.ObjectViewBox; vb != nil && iw > 0 && ih > 0 {
			if r, ok := vb.rect(b.intrW, b.intrH); ok {
				b.intrW, b.intrH = r.W, r.H
			}
		}
		return
	}
	w, h, ratio := svg.Natural(si.Src)
	switch {
	case w == 0 && h > 0 && ratio > 0:
		w = h * ratio
	case h == 0 && w > 0 && ratio > 0:
		h = w / ratio
	}
	if vb := b.st.ObjectViewBox; vb != nil && w > 0 && h > 0 {
		// object-view-box makes a part of the image its natural size.
		if r, ok := vb.rect(w*sc, h*sc); ok {
			w, h = r.W/sc, r.H/sc
			ratio = w / h
		}
	}
	b.noRatio = ratio == 0
	if w == 0 {
		// With a ratio it fills the line; without, an <img> has the
		// default size and an <object> fills the line (it is 100% wide).
		b.fillW = ratio > 0 || b.node == nil || b.node.DataAtom != atom.Img
		w = 300
	}
	if h == 0 {
		h = 150
		if ratio > 0 {
			h = w / ratio
		}
	}
	b.intrW, b.intrH = w*sc, h*sc
}

// svgImage draws the SVG image img at w by h device pixels.
func (d *Document) svgImage(img *svg.Image, w, h int, scale float64, fill bool) image.Image {
	key := svgKey{src: img, w: w, h: h, fill: fill}
	if m, ok := d.svgs[key]; ok {
		return m
	}
	var m image.Image
	render := svg.RenderInline
	if fill {
		render = svg.RenderFill
	}
	if rgba, err := render(img.Src, w, h, scale, color.RGBA{A: 255}); err == nil {
		m = rgba
	}
	if d.svgs == nil || len(d.svgs) > 512 {
		d.svgs = map[svgKey]image.Image{}
	}
	d.svgs[key] = m
	return m
}

// svgImageData returns the image at the URL href of an SVG <image> as a
// data: URL, for the renderer, which reads no other: "" when it is not
// loaded yet, which asks for it, or failed. An SVG image gets the linked
// parameters params.
func (d *Document) svgImageData(href string, st *Style, params map[string]string) string {
	if href == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(href), "data:") {
		return href
	}
	u := resolveURL(d.baseURL, href)
	if d.Images[u] == nil {
		d.wantImage(u)
		return ""
	}
	// image-orientation of the svg element applies to its images.
	img := d.image(u, st)
	key := u
	if img != d.Images[u] {
		key += "\x00unoriented"
	}
	for _, k := range slices.Sorted(maps.Keys(params)) {
		key += "\x00" + k + ":" + params[k]
	}
	if m, ok := d.svgData[key]; ok {
		return m
	}
	var out string
	if si, ok := img.(*svg.Image); ok && si.Src != "" {
		src := si.LinkedSrc(params)
		out = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(src))
		if _, frag, ok := strings.Cut(u, "#"); ok {
			out += "#" + frag
		}
	} else {
		var b bytes.Buffer
		if err := png.Encode(&b, img); err == nil {
			out = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
		}
	}
	if d.svgData == nil {
		d.svgData = map[string]string{}
	}
	d.svgData[key] = out
	return out
}

type svgKey struct {
	src  *svg.Image
	n    *html.Node
	w, h int
	c    css.Color
	fill bool
	m    int
	t    affine      // the transform of an inline <svg>, see inlineSVGAffine
	out  image.Point // and the size it is drawn at
	clip bool
}

// inlineSVG draws an inline <svg> element at w by h device pixels, with c
// as its currentColor, and m pixels around it on each side for what
// overflows a viewport whose overflow is visible. It returns nil when it
// cannot be drawn. The images are kept, as a page is painted again on
// every scroll.
func (d *Document) inlineSVG(n *html.Node, w, h, m int, scale float64, c css.Color, fonts FontSource) image.Image {
	return d.inlineSVGAffine(n, w, h, m, nil, image.Point{}, false, scale, c, fonts)
}

// inlineSVGAffine is inlineSVG for an element whose pixels are mapped by
// t, when it is not nil, into an image of size out. With clip the
// viewport clips its content.
func (d *Document) inlineSVGAffine(n *html.Node, w, h, m int, t *affine, out image.Point, clip bool, scale float64, c css.Color, fonts FontSource) image.Image {
	key := svgKey{n: n, w: w, h: h, c: c, m: m, out: out, clip: clip}
	if t != nil {
		key.t = *t
	}
	if img, ok := d.svgs[key]; ok {
		return img
	}
	var st *Style
	if ns := d.styles[n]; ns != nil {
		st = ns.st
	}
	src, pending := d.svgMarkup(n, st, float64(w)/scale, float64(h)/scale, fonts)
	var img image.Image
	cur := color.RGBA{c.R, c.G, c.B, 255}
	if t != nil {
		if rgba, err := svg.RenderInlineAffine(src, w, h, *t, out, clip, scale, cur); err == nil {
			img = rgba
		}
	} else if m > 0 {
		if rgba, err := svg.RenderInlinePart(src, w, h, image.Rect(-m, -m, w+m, h+m), scale, cur); err == nil {
			img = rgba
		}
	} else if rgba, err := svg.RenderInline(src, w, h, scale, cur); err == nil {
		img = rgba
	}
	if pending {
		// Drawn again when the file it refers to is in.
		return img
	}
	if d.svgs == nil || len(d.svgs) > 512 {
		d.svgs = map[svgKey]image.Image{}
	}
	d.svgs[key] = img
	return img
}
