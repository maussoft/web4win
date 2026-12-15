package engine

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"maps"
	"math"
	"regexp"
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

// svgImage draws the SVG image img at w by h device pixels, for a box
// whose used color scheme is dark when dark is set: the image prefers it.
func (d *Document) svgImage(img *svg.Image, w, h int, scale float64, fill, dark bool) image.Image {
	src := img.Src
	dark = svgDark(src, dark)
	key := svgKey{src: img, w: w, h: h, fill: fill, dark: dark}
	if m, ok := d.svgs[key]; ok {
		return m
	}
	if dark {
		src = darkColors(src)
	}
	var m image.Image
	render := svg.RenderInline
	if fill {
		render = svg.RenderFill
	}
	if rgba, err := render(d.svgImageSource(src, float64(w)/scale, float64(h)/scale, scale), w, h, scale, color.RGBA{A: 255}); err == nil {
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
	dark bool
	m    int
	t    affine      // the transform of an inline <svg>, see inlineSVGAffine
	out  image.Point // and the size it is drawn at
	clip bool
}

// svgLayers are the layers of an inline <svg> as drawn, see
// svg.RenderLayers, and the links in them, in CSS pixels from the top left
// of its viewport.
type svgLayers struct {
	layers []svg.Layer
	links  []Link
}

// schemeRe matches the name of a color scheme, a custom identifier.
var schemeRe = regexp.MustCompile(`^-?[a-z_][a-z0-9_-]*$`)

// parseColorScheme parses a value of color-scheme: normal, or schemes
// with only before or after them. It returns the schemes, "" for normal.
func parseColorScheme(v string) (string, bool) {
	if v == "normal" {
		return "", true
	}
	f := strings.Fields(v)
	only := 0
	for _, w := range f {
		switch {
		case w == "only":
			only++
		case w == "normal" || !schemeRe.MatchString(w):
			return "", false
		}
	}
	if len(f) == 0 || len(f) == only || only > 1 || only == 1 && f[0] != "only" && f[len(f)-1] != "only" {
		return "", false
	}
	return strings.Join(f, " "), true
}

// usedDark tells whether the color schemes of color-scheme make the used
// color scheme dark, where the preferred one is dark when preferDark is
// set: the preferred one if it is listed, else the first one listed.
func usedDark(schemes string, preferDark bool) bool {
	var light, dark bool
	first := ""
	for _, w := range strings.Fields(schemes) {
		if w == "light" || w == "dark" {
			light, dark = light || w == "light", dark || w == "dark"
			if first == "" {
				first = w
			}
		}
	}
	if light && dark {
		return preferDark
	}
	return first == "dark"
}

// Dark tells whether the used color scheme of s is dark. Pages are shown
// in the light scheme, which is preferred.
func (s *Style) Dark() bool { return usedDark(s.ColorScheme, false) }

// svgRootScheme finds the color-scheme in the style of the root element
// of an SVG image.
var svgRootScheme = regexp.MustCompile(`(?is)^[^<]*(?:<[!?][^>]*>[^<]*)*<svg\b[^>]*\bstyle\s*=\s*(?:"[^"]*?|'[^']*?)\bcolor-scheme\s*:\s*([^;"']*)`)

// svgDark tells whether an SVG image is drawn in the dark scheme: as the
// color-scheme of its root element has it, with the dark scheme preferred
// when the box it is drawn for is dark.
func svgDark(src string, preferDark bool) bool {
	m := svgRootScheme.FindStringSubmatch(src)
	if m == nil {
		return false
	}
	sc, ok := parseColorScheme(strings.ToLower(strings.TrimSpace(m[1])))
	return ok && usedDark(sc, preferDark)
}

// darkColors returns the markup with each light-dark() its dark colour.
func darkColors(src string) string {
	var b strings.Builder
	for {
		i := strings.Index(strings.ToLower(src), "light-dark(")
		if i < 0 {
			break
		}
		open := i + len("light-dark(")
		depth, end := 1, -1
		for j := open; j < len(src) && end < 0; j++ {
			switch src[j] {
			case '(':
				depth++
			case ')':
				if depth--; depth == 0 {
					end = j
				}
			}
		}
		parts := css.SplitTop(src[open:max(open, end)], ',')
		if end < 0 || len(parts) != 2 {
			b.WriteString(src[:open])
			src = src[open:]
			continue
		}
		b.WriteString(src[:i] + strings.TrimSpace(parts[1]))
		src = src[end+1:]
	}
	return b.String() + src
}

// inlineSVG draws an inline <svg> element at w by h device pixels, with c
// as its currentColor, and m pixels around it on each side for what
// overflows a viewport whose overflow is visible. It returns nil when it
// cannot be drawn. The images are kept, as a page is painted again on
// every scroll.
func (d *Document) inlineSVG(n *html.Node, w, h, m int, scale float64, c css.Color, fonts FontSource) ([]svg.Layer, []Link) {
	return d.inlineSVGAffine(n, w, h, m, nil, image.Point{}, false, scale, c, fonts)
}

// inlineSVGAffine is inlineSVG for an element whose pixels are mapped by
// t, when it is not nil, into an image of size out. With clip the
// viewport clips its content.
func (d *Document) inlineSVGAffine(n *html.Node, w, h, m int, t *affine, out image.Point, clip bool, scale float64, c css.Color, fonts FontSource) ([]svg.Layer, []Link) {
	key := svgKey{n: n, w: w, h: h, c: c, m: m, out: out, clip: clip}
	if t != nil {
		key.t = *t
	}
	if l, ok := d.svgLayers[key]; ok {
		return l.layers, l.links
	}
	var st *Style
	if ns := d.styles[n]; ns != nil {
		st = ns.st
	}
	zoom := scale
	if t != nil {
		zoom *= math.Sqrt(math.Abs(t[0]*t[3] - t[1]*t[2]))
	}
	src, links, pending := d.svgMarkup(n, st, float64(w)/scale, float64(h)/scale, zoom, fonts)
	part := image.Rect(-m, -m, w+m, h+m)
	if t != nil {
		part = image.Rectangle{Max: out}
	}
	layers, _ := svg.RenderLayers(src, w, h, part, (*[6]float64)(t), clip, scale, color.RGBA{c.R, c.G, c.B, 255})
	if pending {
		// Drawn again when the file it refers to is in.
		return layers, links
	}
	if d.svgLayers == nil || len(d.svgLayers) > 512 {
		d.svgLayers = map[svgKey]svgLayers{}
	}
	d.svgLayers[key] = svgLayers{layers, links}
	return layers, links
}

// maxImageDepth is how deep SVG images in each other are written out.
const maxImageDepth = 8

// svgImageIn returns the data: URL data of an <image> element of w by h user
// units with its markup written out as svgImageSource does.
func (d *Document) svgImageIn(data string, w, h, scale float64) string {
	src, frag, ok := svg.DataSVG(data)
	if !ok || !(w > 0) || !(h > 0) {
		return data
	}
	if frag != "" {
		src = svg.WithTarget(svg.WithFragment(src, frag), frag)
	}
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(d.svgImageSource(src, w, h, scale)))
}

// svgImageSource returns the markup that the SVG image of markup src is
// drawn with at vw by vh CSS pixels, of scale device pixels. Its text is
// drawn with the fonts of the document, as browsers draw it with the
// fonts of the system: the image is made a document of its own, whose
// <svg> is written out as an inline one is, with its text as glyph
// outlines.
func (d *Document) svgImageSource(src string, vw, vh, scale float64) string {
	if d.fonts == nil || !strings.Contains(src, "<") {
		return src
	}
	sub, ok := d.svgDocs[src]
	if !ok {
		sub, _ = ParseXHTML(strings.NewReader(src), "about:blank")
		if d.svgDocs == nil || len(d.svgDocs) > 64 {
			d.svgDocs = map[string]*Document{}
		}
		d.svgDocs[src] = sub
	}
	if sub == nil || d.imageDepth >= maxImageDepth {
		return src
	}
	sub.fonts, sub.imageDepth = d.fonts, d.imageDepth+1
	var root *html.Node
	for c := sub.Root.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			root = c
			break
		}
	}
	if root == nil || root.Namespace != "svg" || root.Data != "svg" {
		return src
	}
	if id := attrOf(root, svg.TargetAttr); id != "" && sub.target == nil {
		sub.target = elementByID(sub.Root, id)
	}
	if attrOf(root, "viewBox") == "" {
		// An image without a viewBox is given one per axis, of its width
		// and height, which its content is stretched from.
		if w, h, ok := svg.SynthViewBox(src, vw, vh); ok && (w != vw || h != vh) {
			saved := root.Attr
			root.Attr = append(slices.Clone(saved), html.Attribute{Key: "viewBox", Val: "0 0 " + numStr(w) + " " + numStr(h)})
			for i, a := range root.Attr {
				switch a.Key {
				case "preserveAspectRatio":
					root.Attr[i].Val = "none"
				case "width", "height":
					root.Attr[i].Val = "100%"
				}
			}
			if attrOf(root, "preserveAspectRatio") == "" {
				root.Attr = append(root.Attr, html.Attribute{Key: "preserveAspectRatio", Val: "none"})
			}
			defer func() { root.Attr = saved }()
		}
	}
	sub.cascade(d.fonts, vw, vh, 1)
	var st *Style
	if ns := sub.styles[root]; ns != nil {
		st = ns.st
	}
	out, _, _ := sub.svgMarkup(root, st, vw, vh, scale, d.fonts)
	// Its web fonts are only those in data: URLs. A source that fails
	// asks for the next one.
	for range 8 {
		us := sub.FontRequests()
		if len(us) == 0 {
			break
		}
		for _, u := range us {
			_, data, _, ok := svg.DataURL(u)
			if !ok {
				data = nil
			}
			sub.SetFont(u, data)
		}
		sub.cascade(d.fonts, vw, vh, 1)
		if ns := sub.styles[root]; ns != nil {
			st = ns.st
		}
		out, _, _ = sub.svgMarkup(root, st, vw, vh, scale, d.fonts)
	}
	if out == "" {
		return src
	}
	return out
}
