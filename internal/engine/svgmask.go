package engine

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"image/png"
	"math"
	"slices"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
	xhtml "golang.org/x/net/html"
)

// The mask layers of CSS on an SVG element are written as a <mask> of
// mask-type alpha. Each layer is a mask of its own, of its mask-mode, with
// its image placed and repeated in it as a background is, and its clip box
// as its region: a white rectangle drawn through it is what the layer lets
// through. The layers are composited from the bottom one up: added by
// drawing one over the other, and intersected, subtracted and excluded by
// drawing one through a mask of those below it, or of the inverse of
// those.

// svgMaskLonghand tells whether p is a mask layer property other than the
// shorthand.
func svgMaskLonghand(p string) bool {
	switch strings.TrimPrefix(p, "-webkit-") {
	case "mask-image", "mask-repeat", "mask-position", "mask-position-x", "mask-position-y", "mask-size",
		"mask-origin", "mask-clip", "mask-composite":
		return true
	case "mask-mode":
		return !strings.HasPrefix(p, "-webkit-")
	}
	return false
}

// loneURL tells whether v is one url() and nothing else.
func loneURL(v string) bool {
	g := css.Groups(css.Fields(v))
	return len(g) == 1 && len(g[0]) == 1 && strings.HasPrefix(strings.ToLower(g[0][0]), "url(")
}

// cssMask writes a <mask> for the mask layers that props give the SVG
// element c of attributes attrs, and returns the value of its mask
// attribute: a url() of it, or none. ok is false when it leaves the mask
// as the attributes have it: for no mask layer properties or the
// shorthand with one url(), and when it cannot write the layers.
func (w *svgWriter) cssMask(c *xhtml.Node, attrs [][2]string, props map[string]string) (string, bool) {
	if w.st == nil || w.clip {
		return "", false
	}
	var long []string
	for p := range props {
		if svgMaskLonghand(p) {
			long = append(long, p)
		}
	}
	short, ok := props["mask"]
	if !ok {
		short, ok = props["-webkit-mask"]
	}
	if len(long) == 0 && (!ok || loneURL(short)) {
		return "", false
	}
	// The presentation attribute first, then the shorthands, then the
	// longhands, the prefixed ones before the others.
	ms := *w.st
	ms.Masks, ms.Mask = MaskLayers{}, false
	base := w.d.baseURL
	if v := attrOf(c, "mask"); v != "" {
		ms.setMask(v, base)
	}
	for _, p := range []string{"-webkit-mask", "mask"} {
		if v, ok := props[p]; ok {
			ms.setMask(v, base)
		}
	}
	slices.SortFunc(long, func(a, b string) int {
		if pa, pb := strings.HasPrefix(a, "-"), strings.HasPrefix(b, "-"); pa != pb {
			if pa {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	for _, p := range long {
		if q, ok := strings.CutPrefix(p, "-webkit-"); ok {
			ms.setMaskList(q, props[p], base, true)
		} else {
			ms.setMaskList(p, props[p], base, false)
		}
	}
	if !ms.Mask {
		return "none", true
	}
	layers := ms.Masks.layers()
	if len(layers) == 1 {
		// One image that fails to load is ignored, as a reference to a
		// mask that is not there is.
		img := layers[0].img
		for img.URL != "" && img.Alt != nil && w.d.failed[img.URL] {
			img = *img.Alt
		}
		if u, _, _ := strings.Cut(img.URL, "#"); u != "" && w.d.failed[u] {
			return "none", true
		}
	}
	if len(layers) == 1 && layers[0].mode == "match-source" {
		// A <mask> on its own is the mask attribute.
		if _, u, ok := w.maskRef(layers[0].img.URL); ok && u != "" {
			return "url(" + u + ")", true
		}
	}
	var fill, stroke [4]float64
	var okF, okS bool
	fill[0], fill[1], fill[2], fill[3], okF = svgShapeBox(c, attrs, false)
	stroke[0], stroke[1], stroke[2], stroke[3], okS = svgShapeBox(c, attrs, true)
	if !okF || !okS {
		return "", false
	}
	view := [4]float64{0, 0, w.vp[0], w.vp[1]}
	box := func(which string) [4]float64 {
		switch which {
		case "view-box":
			return view
		case "fill-box", "content-box", "padding-box":
			return fill
		}
		return stroke
	}
	// As far as the element could be drawn, for what is not clipped.
	x0, y0 := min(fill[0], stroke[0], view[0]), min(fill[1], stroke[1], view[1])
	x1, y1 := max(fill[0]+fill[2], stroke[0]+stroke[2], view[2]), max(fill[1]+fill[3], stroke[1]+stroke[3], view[3])
	m := x1 - x0 + y1 - y0
	big := [4]float64{x0 - m, y0 - m, x1 - x0 + 2*m, y1 - y0 + 2*m}
	draws := make([]func(col string) string, len(layers))
	for i, l := range layers {
		f, ok := w.svgMaskLayer(l, box, big, fill)
		if !ok {
			return "", false
		}
		draws[i] = f
	}
	region := func(r [4]float64) string {
		return fmt.Sprintf(`maskUnits="userSpaceOnUse" x="%s" y="%s" width="%s" height="%s"`, numStr(r[0]), numStr(r[1]), numStr(r[2]), numStr(r[3]))
	}
	// mask writes a mask of what f draws, its luminance over a white
	// background when inverse, for what f does not draw.
	mask := func(f func(col string) string, inverse bool) string {
		w.ids++
		id := fmt.Sprintf("w4w-mask-%d", w.ids)
		if inverse {
			fmt.Fprintf(&w.b, `<mask id="%s" %s mask-type="luminance"><rect x="%s" y="%s" width="%s" height="%s" fill="white"/>%s</mask>`,
				id, region(big), numStr(big[0]), numStr(big[1]), numStr(big[2]), numStr(big[3]), f("black"))
		} else {
			fmt.Fprintf(&w.b, `<mask id="%s" %s mask-type="alpha"><g>%s</g></mask>`, id, region(big), f("white"))
		}
		return id
	}
	through := func(id string, f func(col string) string) func(col string) string {
		return func(col string) string { return `<g mask="url(#` + id + `)">` + f(col) + "</g>" }
	}
	acc := draws[len(draws)-1]
	for i := len(layers) - 2; i >= 0; i-- {
		below, cur := acc, draws[i]
		switch layers[i].composite {
		case "intersect":
			acc = through(mask(below, false), cur)
		case "subtract":
			acc = through(mask(below, true), cur)
		case "exclude":
			a, b := through(mask(below, true), cur), through(mask(cur, true), below)
			acc = func(col string) string { return a(col) + b(col) }
		default:
			acc = func(col string) string { return below(col) + cur(col) }
		}
	}
	return "url(#" + mask(acc, false) + ")", true
}

// maskRef returns the <mask> element that the URL u of a mask layer
// refers to, and u as a mask attribute has it. It is nil for a reference
// to another element of the page or of an SVG file, and for a file not
// loaded yet; ok is false for a URL that is an image.
func (w *svgWriter) maskRef(u string) (n *xhtml.Node, attr string, ok bool) {
	i := strings.IndexByte(u, '#')
	if i < 0 {
		return nil, "", false
	}
	if w.d.isPageURL(u[:i]) {
		n = elementByID(w.root(), u[i+1:])
		attr = u[i:]
	} else {
		img := w.d.Images[u[:i]]
		if img == nil {
			if !w.d.failed[u[:i]] {
				w.d.wantImage(u[:i])
				w.pending = true
				return nil, "", true
			}
			return nil, "", false
		}
		si, isSVG := img.(*svg.Image)
		if !isSVG || si.Src == "" {
			return nil, "", false
		}
		if n = elementByID(w.d.svgTree(si.Src), u[i+1:]); n == nil {
			// A view of the image.
			return nil, "", false
		}
		attr = u
	}
	if n == nil || n.Namespace != "svg" || n.Data != "mask" {
		return nil, "", true
	}
	return n, attr, true
}

// svgMaskLayer writes the mask of the layer l, its boxes from box and as
// far as big when it is not clipped, and returns a function that draws
// what it lets through in a colour. fill is the fill box, which the
// objectBoundingBox units of a <mask> are of. ok is false for an image
// that cannot be drawn this way.
func (w *svgWriter) svgMaskLayer(l maskLayer, box func(string) [4]float64, big, fill [4]float64) (func(col string) string, bool) {
	none := func(string) string { return "" }
	rect := func(r [4]float64, col, mask, extra string) string {
		return fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" fill="%s" mask="url(%s)"%s/>`,
			numStr(r[0]), numStr(r[1]), numStr(r[2]), numStr(r[3]), col, html.EscapeString(mask), extra)
	}
	img := l.img
	for img.URL != "" && img.Alt != nil && w.d.failed[img.URL] {
		img = *img.Alt
	}
	if img.none() {
		return none, true
	}
	if img.Fade != nil || img.Filter != nil {
		return nil, false
	}
	if n, u, ok := w.maskRef(img.URL); ok {
		if n == nil {
			// Not a mask, or not loaded yet: it lets nothing through.
			return none, true
		}
		bbox := fmt.Sprintf(` %s="%s %s %s %s"`, "data-w4w-bbox", numStr(fill[0]), numStr(fill[1]), numStr(fill[2]), numStr(fill[3]))
		return func(col string) string { return rect(big, col, u, bbox) }, true
	}
	sc := w.st.scale
	if sc <= 0 {
		sc = 1
	}
	// The natural size, in device pixels as the lengths of the style are.
	var nw, nh, ratio float64
	src, data := "", ""
	if img.URL != "" {
		m := w.d.image(img.URL, w.st)
		if m == nil {
			w.d.wantImage(img.URL)
			if !w.d.failed[img.URL] {
				w.pending = true
			}
			return none, true
		}
		if si, ok := m.(*svg.Image); ok && si.Src != "" {
			src = si.Src
			nw, nh, ratio = svg.Natural(si.Src)
			switch {
			case nw > 0 && nh > 0 && ratio == 0:
				ratio = nw / nh
			case nw > 0 && nh == 0 && ratio > 0:
				nh = nw / ratio
			case nh > 0 && nw == 0 && ratio > 0:
				nw = nh * ratio
			}
		} else {
			nw, nh = imageSize(m)
			if img.Res > 0 {
				nw, nh = nw/img.Res, nh/img.Res
			}
			if nh > 0 {
				ratio = nw / nh
			}
		}
		nw, nh = nw*sc, nh*sc
		if data = w.d.svgImageData(img.URL, w.st, nil); data == "" {
			return none, true
		}
	}
	scaled := func(r [4]float64) Rect { return Rect{r[0] * sc, r[1] * sc, r[2] * sc, r[3] * sc} }
	area, clip := scaled(box(l.origin)), scaled(box(l.clip))
	if l.clip == "no-clip" {
		clip = scaled(big)
	}
	tw, th, ok := tileSize(l.bgLayer, area, nw, nh, ratio, src)
	if !ok {
		return none, true
	}
	if img.Gradient != nil {
		m := w.d.gradientImage(img.Gradient, tw, th, w.st.Color)
		if m == nil {
			return none, true
		}
		var b bytes.Buffer
		if png.Encode(&b, m) != nil {
			return nil, false
		}
		data = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	}
	x0, sx, nx := tileAxis(l.repeat[0], area.X, area.W, tw, l.pos[0], clip.X, clip.Right())
	y0, sy, ny := tileAxis(l.repeat[1], area.Y, area.H, th, l.pos[1], clip.Y, clip.Bottom())
	if nx*ny > 4000 {
		return nil, false
	}
	// An SVG image of another ratio is placed by its own
	// preserveAspectRatio, any other is stretched.
	par := ` preserveAspectRatio="none"`
	if src != "" && !(ratio > 0 && math.Abs(tw/th/ratio-1) < 1e-6) {
		par = ""
	}
	cr := [4]float64{clip.X / sc, clip.Y / sc, clip.W / sc, clip.H / sc}
	w.ids++
	id := fmt.Sprintf("w4w-mask-%d", w.ids)
	mode := "alpha"
	if l.mode == "luminance" {
		mode = "luminance"
	}
	fmt.Fprintf(&w.b, `<mask id="%s" maskUnits="userSpaceOnUse" x="%s" y="%s" width="%s" height="%s" mask-type="%s"><g>`,
		id, numStr(cr[0]), numStr(cr[1]), numStr(cr[2]), numStr(cr[3]), mode)
	for j := range ny {
		for i := range nx {
			fmt.Fprintf(&w.b, `<image x="%s" y="%s" width="%s" height="%s" href="%s"%s/>`,
				numStr((x0+float64(i)*sx)/sc), numStr((y0+float64(j)*sy)/sc), numStr(tw/sc), numStr(th/sc), data, par)
		}
	}
	w.b.WriteString("</g></mask>")
	return func(col string) string { return rect(cr, col, "#"+id, "") }, true
}
