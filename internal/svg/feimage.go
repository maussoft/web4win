package svg

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"regexp"
	"strings"

	"github.com/srwiley/rasterx"
)

// Elements that a drawn element can refer to, which the markup an
// feImage draws an element with keeps.
var refTargets = map[string]bool{
	"linearGradient": true, "radialGradient": true, "pattern": true, "clipPath": true,
	"mask": true, "marker": true, "symbol": true,
}

var parAttrRe = regexp.MustCompile(`\spreserveAspectRatio\s*=\s*("[^"]*"|'[^']*')`)

// image draws the image of the feImage n into out: an element of the
// document, drawn in the user space of the filtered element, or an image
// in a data: URL, fitted into the subregion as its preserveAspectRatio
// says. Other images are not loaded: transparent.
func (c *fctx) image(out *fimg, n *xnode, linear bool) {
	href := strings.TrimSpace(n.attrs["href"])
	if href == "" {
		href = strings.TrimSpace(n.attrs["xlink:href"])
	}
	cur := color.RGBA{c.sp.Color.R, c.sp.Color.G, c.sp.Color.B, 255}
	var img *image.RGBA
	if id, ok := strings.CutPrefix(href, "#"); ok {
		img = c.elementImage(n, id, cur)
	} else if doc, frag, ok := dataSVG(href); ok {
		img = c.svgImage(out, n, WithFragment(doc, frag), cur)
	} else {
		img = c.rasterImage(out, n, href)
	}
	if img == nil {
		return
	}
	m := c.newImg(out.r, out.user, false)
	for y := out.r.y0; y < out.r.y1; y++ {
		for x := out.r.x0; x < out.r.x1; x++ {
			if !(image.Point{x, y}).In(img.Rect) {
				continue
			}
			i, j := (y*c.w+x)*4, img.PixOffset(x, y)
			for k := range 4 {
				m.px[i+k] = float32(img.Pix[j+k]) / 255
			}
		}
	}
	c.copyRect(out.px, c.convert(m, linear).px, out.r)
}

// elementImage draws the element with the id as the use element would,
// in the user space of the filtered element, into an image of the
// buffer. What it refers to comes with it; filters on it are left out,
// as they could refer back to this one.
func (c *fctx) elementImage(n *xnode, id string, cur color.RGBA) *image.RGBA {
	root := n
	for root.parent != nil {
		root = root.parent
	}
	el := root.byID(id)
	if el == nil || el.end <= el.start || el.end > len(root.src) || el.name == "svg" {
		return nil
	}
	for p := n; p != nil; p = p.parent {
		if p == el {
			return nil // the filter is in it
		}
	}
	var defs strings.Builder
	var walk func(k *xnode)
	walk = func(k *xnode) {
		for _, x := range k.kids {
			if refTargets[x.name] && x.end > x.start && x.end <= len(root.src) {
				defs.WriteString(root.src[x.start:x.end])
				continue
			}
			walk(x)
		}
	}
	walk(root)
	part := root.src[el.start:el.end]
	part = filterAttrRe.ReplaceAllString(part, "")
	part = strings.ReplaceAll(part, "filter:", "x-filter:")
	src := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="%d" height="%d">`+
		`<defs>%s</defs><g transform="matrix(%g 0 0 %g %g %g)">%s</g></svg>`,
		c.w, c.h, defs.String(), c.sp.A, c.sp.D, c.sp.C, c.sp.F, part)
	img, err := render(src, c.w, c.h, 1, cur, false)
	if err != nil {
		return nil
	}
	return img
}

// svgImage draws the SVG document doc fitted into the subregion of out,
// with the preserveAspectRatio of the feImage n, into an image of the
// buffer.
func (c *fctx) svgImage(out *fimg, n *xnode, doc string, cur color.RGBA) *image.RGBA {
	full := c.sp.pixels(out.user)
	fw, fh := out.user[2]*c.sp.A, out.user[3]*c.sp.D
	if fw <= 0 || fh <= 0 || out.r.empty() {
		return nil
	}
	if par, ok := n.attrs["preserveAspectRatio"]; ok {
		// That of the feImage takes the place of that of the image.
		tag := rootTag(doc)
		i := strings.Index(doc, tag)
		nt := parAttrRe.ReplaceAllString(tag, "")
		nt = strings.Replace(nt, "<svg", `<svg preserveAspectRatio="`+strings.ReplaceAll(par, `"`, "")+`"`, 1)
		doc = doc[:i] + nt + doc[i+len(tag):]
	} else if tag := rootTag(doc); attr(tag, "viewBox") != "" {
		// The image is fitted by its size, as an image element fits it,
		// which takes no account of the preserveAspectRatio of its root:
		// of the same shape as the subregion, it fills it.
		w, h := length(attr(tag, "width")), length(attr(tag, "height"))
		if w > 0 && h > 0 && math.Abs(w/h-fw/fh) < 1e-9*(w/h) {
			i := strings.Index(doc, tag)
			nt := strings.Replace(parAttrRe.ReplaceAllString(tag, ""), "<svg", `<svg preserveAspectRatio="none"`, 1)
			doc = doc[:i] + nt + doc[i+len(tag):]
		}
	}
	part := image.Rect(out.r.x0-full.x0, out.r.y0-full.y0, out.r.x1-full.x0, out.r.y1-full.y0)
	img, err := renderPart(doc, fw, fh, part, c.sp.A, cur, false)
	if err != nil {
		return nil
	}
	img.Rect = img.Rect.Add(image.Pt(out.r.x0, out.r.y0))
	return img
}

// rasterImage draws the raster image in the data: URL href fitted into
// the subregion of out, as an <image> element of that size and the
// preserveAspectRatio of the feImage n draws it, into an image of the
// buffer.
func (c *fctx) rasterImage(out *fimg, n *xnode, href string) *image.RGBA {
	if out.r.empty() {
		return nil
	}
	u := out.user
	attrs := map[string]string{"href": href, "x": fmt.Sprint(u[0]), "y": fmt.Sprint(u[1]),
		"width": fmt.Sprint(u[2]), "height": fmt.Sprint(u[3])}
	if par, ok := n.attrs["preserveAspectRatio"]; ok {
		attrs["preserveAspectRatio"] = par
	}
	x, y, w, h, im := imageElement(attrs, c.sp.VW, c.sp.VH)
	if im == nil || im.img == nil || w <= 0 || h <= 0 {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, c.w, c.h))
	m := rasterx.Matrix2D{A: c.sp.A, D: c.sp.D, E: c.sp.C, F: c.sp.F}.Mult(rasterx.Identity.Translate(x, y).Scale(w, h))
	im.draw(img, m, color.RGBA{})
	return img
}
