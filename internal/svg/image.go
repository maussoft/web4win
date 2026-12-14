package svg

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // the formats of <image> in data: URLs
	_ "image/jpeg"
	_ "image/png"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// An <image> element is drawn by a path that stands in for it: the unit
// square, mapped to the viewport of the image by its transform, with the
// stroke-miterlimit imageBase plus the number of the image in images.
// The renderer draws the image where it finds the path. Only images in
// data: URLs are drawn.
const imageBase = 2e9

// An svgImage is an <image> element as drawn.
type svgImage struct {
	img *image.RGBA // a raster image, premultiplied
	doc string      // an SVG image, with the preserveAspectRatio of the element
	// Where the image is in its viewport, in fractions of its size.
	place [4]float64

	mu     sync.Mutex
	drawn  *image.RGBA // doc drawn at the size it was last drawn at
	dw, dh int
}

// images holds the images of the paths that stand in for them, by their
// number. The numbers are not used again; the map is emptied when it
// grows large.
var images struct {
	sync.Mutex
	m    map[int]*svgImage
	next int
}

func addImage(im *svgImage) int {
	images.Lock()
	defer images.Unlock()
	if images.m == nil || len(images.m) > 2048 {
		images.m = map[int]*svgImage{}
	}
	images.next++
	images.m[images.next] = im
	return images.next
}

// Placed returns the markup that draws the premultiplied image img, whose
// edges are those of the unit square mapped by the transform t.
func Placed(img *image.RGBA, t string) string {
	id := addImage(&svgImage{img: img, place: [4]float64{0, 0, 1, 1}})
	return fmt.Sprintf(`<path d="M0 0L1 0L1 1L0 1Z" transform="%s" fill="none" stroke="none" stroke-miterlimit="%d"/>`, t, int64(imageBase)+int64(id))
}

// imageOf returns the image that the path p stands in for, or nil.
func imageOf(p *oksvg.SvgPath) *svgImage {
	m := p.MiterLimit
	if m <= imageBase || m != math.Trunc(m) {
		return nil
	}
	images.Lock()
	defer images.Unlock()
	return images.m[int(m-imageBase)]
}

var (
	imageElemRe = regexp.MustCompile(`(?s)<image\b((?:[^>"']|"[^"]*"|'[^']*')*?)(?:/>|>.*?</image\s*>)`)
	anyAttrRe   = regexp.MustCompile(`([^\s=/>]+)\s*=\s*("[^"]*"|'[^']*')`)
	// placedRe finds the paths that stand in for images, as in the
	// content of a mask drawn on its own.
	placedRe = regexp.MustCompile(`stroke-miterlimit="2\d{9}"`)
)

// replaceImages replaces each <image> element of src with a group of its
// other attributes, around the path that stands in for it. Percentages
// are of a viewport of vw by vh user units.
func replaceImages(src string, vw, vh float64) string {
	if !strings.Contains(src, "<image") {
		return src
	}
	return imageElemRe.ReplaceAllStringFunc(src, func(m string) string {
		sm := imageElemRe.FindStringSubmatch(m)
		attrs := map[string]string{}
		var keep strings.Builder
		for _, a := range anyAttrRe.FindAllStringSubmatch(sm[1], -1) {
			v := html.UnescapeString(a[2][1 : len(a[2])-1])
			attrs[a[1]] = v
			switch a[1] {
			case "x", "y", "width", "height", "href", "xlink:href", "preserveAspectRatio":
				continue
			}
			keep.WriteString(" " + a[0])
		}
		x, y, w, h, im := imageElement(attrs, vw, vh)
		if im == nil || w <= 0 || h <= 0 {
			return ""
		}
		if v := strings.ToLower(strings.TrimSpace(attrs["visibility"])); v == "hidden" || v == "collapse" {
			return ""
		}
		if strings.EqualFold(strings.TrimSpace(attrs["display"]), "none") {
			return ""
		}
		id := addImage(im)
		return fmt.Sprintf(`<g%s><path d="M0 0L1 0L1 1L0 1Z" transform="translate(%g %g) scale(%g %g)" fill="none" stroke="none" stroke-miterlimit="%d"/></g>`,
			keep.String(), x, y, w, h, int64(imageBase)+int64(id))
	})
}

// imageElement reads the image of an <image> element of attributes attrs,
// and returns its viewport, in user units.
func imageElement(attrs map[string]string, vw, vh float64) (x, y, w, h float64, im *svgImage) {
	href := strings.TrimSpace(attrs["href"])
	if href == "" {
		href = strings.TrimSpace(attrs["xlink:href"])
	}
	mime, data, frag, ok := dataURL(href)
	if !ok {
		return
	}
	im = &svgImage{place: [4]float64{0, 0, 1, 1}}
	var nw, nh, ratio float64
	doc := ""      // an SVG image
	sized := false // an image of a natural size, placed as preserveAspectRatio says
	if strings.HasPrefix(mime, "image/svg+xml") || IsSVG(data) {
		doc = WithFragment(string(data), frag)
		nw, nh, ratio = Natural(doc)
		if nw > 0 && nh > 0 {
			// The image has a natural size, which its viewBox is
			// stretched to.
			sized = true
			im.doc = imageDoc(doc, "none")
		} else {
			if nw > 0 && ratio > 0 {
				nh = nw / ratio
			} else if nh > 0 && ratio > 0 {
				nw = nh * ratio
			}
			// The viewBox is fitted into the viewport as the
			// preserveAspectRatio of the element says.
			im.doc = imageDoc(doc, attrs["preserveAspectRatio"])
		}
	} else {
		m, _, err := decodeRaster(data)
		if err != nil {
			return 0, 0, 0, 0, nil
		}
		b := m.Bounds()
		rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(rgba, rgba.Rect, m, b.Min, draw.Src)
		im.img = rgba
		nw, nh = float64(b.Dx()), float64(b.Dy())
		ratio = nw / nh
		sized = true
	}
	x, y = userLength(attrs["x"], vw), userLength(attrs["y"], vh)
	ws, hs := strings.TrimSpace(attrs["width"]), strings.TrimSpace(attrs["height"])
	w, h = max(0, userLength(ws, vw)), max(0, userLength(hs, vh))
	autoW, autoH := ws == "" || ws == "auto", hs == "" || hs == "auto"
	switch {
	case autoW && autoH:
		w, h = nw, nh
		if w == 0 && h == 0 {
			w, h = 300, 150
			if ratio > 0 {
				h = w / ratio
			}
		}
	case autoW && ratio > 0:
		w = h * ratio
	case autoW:
		w = nw
	case autoH && ratio > 0:
		h = w / ratio
	case autoH:
		h = nh
	}
	if doc != "" && !sized && nw == 0 && nh == 0 && ratio == 0 && w > 0 && h > 0 {
		if tag := rootTag(doc); tag != "" && attr(tag, "viewBox") == "" {
			// Of no size and without a viewBox, the image is as large
			// as its viewport.
			i := strings.Index(doc, tag)
			doc = doc[:i] + strings.Replace(tag, "<svg", fmt.Sprintf(`<svg viewBox="0 0 %g %g"`, w, h), 1) + doc[i+len(tag):]
			im.doc = imageDoc(doc, attrs["preserveAspectRatio"])
		}
	}
	if sized && nw > 0 && nh > 0 && w > 0 && h > 0 {
		if ax, ay, slice := aspect(attrs["preserveAspectRatio"]); ax >= 0 {
			s := min(w/nw, h/nh)
			if slice {
				s = max(w/nw, h/nh)
			}
			pw, ph := nw*s, nh*s
			im.place = [4]float64{(w - pw) * ax / w, (h - ph) * ay / h, pw / w, ph / h}
		}
	}
	return x, y, w, h, im
}

// userLength parses a length in user units, which may be negative, or a
// percentage of base.
func userLength(s string, base float64) float64 {
	s = strings.TrimSpace(s)
	if p, ok := strings.CutSuffix(s, "%"); ok {
		v, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return 0
		}
		return v / 100 * base
	}
	v, err := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 64)
	if err != nil {
		return 0
	}
	return v
}

// decodeRaster decodes a raster image; the decoders are not all hardened
// against broken files.
func decodeRaster(data []byte) (m image.Image, format string, err error) {
	defer func() {
		if r := recover(); r != nil {
			m, err = nil, fmt.Errorf("broken image: %v", r)
		}
	}()
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 16<<20 {
		return nil, "", fmt.Errorf("svg: image too large")
	}
	return image.Decode(bytes.NewReader(data))
}

// imageDoc returns the markup of an SVG image as an <image> element draws
// it: with a viewBox, of its own size when it has none, and the
// preserveAspectRatio of the element in place of its own.
func imageDoc(doc, par string) string {
	tag := rootTag(doc)
	if tag == "" {
		return doc
	}
	nt := parAttrRe.ReplaceAllString(tag, "")
	add := ` preserveAspectRatio="` + html.EscapeString(par) + `"`
	if par == "" {
		add = ""
	}
	if attr(tag, "viewBox") == "" {
		w, h := Size(doc)
		add += fmt.Sprintf(` viewBox="0 0 %g %g"`, w, h)
	}
	nt = strings.Replace(nt, "<svg", "<svg"+add, 1)
	i := strings.Index(doc, tag)
	return doc[:i] + nt + doc[i+len(tag):]
}

// dataURL returns the media type, the data and the fragment of a data:
// URL.
func dataURL(u string) (mime string, data []byte, frag string, ok bool) {
	rest, ok := strings.CutPrefix(u, "data:")
	if !ok {
		return "", nil, "", false
	}
	rest, frag, _ = strings.Cut(rest, "#")
	meta, d, ok := strings.Cut(rest, ",")
	if !ok {
		return "", nil, "", false
	}
	meta = strings.ToLower(strings.TrimSpace(meta))
	if strings.HasSuffix(meta, ";base64") {
		b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(d), ""))
		if err != nil {
			b, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(strings.Join(strings.Fields(d), ""), "="))
			if err != nil {
				return "", nil, "", false
			}
		}
		return meta, b, frag, true
	}
	s, err := url.PathUnescape(d)
	if err != nil {
		s = d
	}
	return meta, []byte(s), frag, true
}

// draw draws the image into dst, its viewport, the unit square, mapped
// to the pixels of dst by m.
func (im *svgImage) draw(dst *image.RGBA, m rasterx.Matrix2D, cur color.RGBA) {
	src := im.img
	place := im.place
	if src == nil {
		// The SVG image is drawn at its size in pixels.
		w := int(math.Round(math.Hypot(m.A, m.B) * place[2]))
		h := int(math.Round(math.Hypot(m.C, m.D) * place[3]))
		if w <= 0 || h <= 0 || w > maxSide || h > maxSide {
			return
		}
		im.mu.Lock()
		if im.drawn == nil || im.dw != w || im.dh != h {
			im.drawn, _ = Render(im.doc, w, h, cur)
			im.dw, im.dh = w, h
		}
		src = im.drawn
		im.mu.Unlock()
		if src == nil {
			return
		}
	}
	// The part of the viewport that the image covers.
	u0, v0 := max(0, place[0]), max(0, place[1])
	u1, v1 := min(1, place[0]+place[2]), min(1, place[1]+place[3])
	if u1 <= u0 || v1 <= v0 || place[2] <= 0 || place[3] <= 0 {
		return
	}
	var poly [][2]float32
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range [][2]float64{{u0, v0}, {u1, v0}, {u1, v1}, {u0, v1}} {
		x, y := m.Transform(p[0], p[1])
		poly = append(poly, [2]float32{float32(x), float32(y)})
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	b := dst.Rect
	r := image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1))).Intersect(b)
	if r.Empty() {
		return
	}
	for i := range poly {
		poly[i][0] -= float32(r.Min.X)
		poly[i][1] -= float32(r.Min.Y)
	}
	cov := Coverage([][][2]float32{poly}, r.Dx(), r.Dy(), false)
	inv := m.Invert()
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	for py := r.Min.Y; py < r.Max.Y; py++ {
		for px := r.Min.X; px < r.Max.X; px++ {
			k := cov[(py-r.Min.Y)*r.Dx()+px-r.Min.X]
			if k <= 0 {
				continue
			}
			u, v := inv.Transform(float64(px)+0.5, float64(py)+0.5)
			sx := (u-place[0])/place[2]*float64(sw) - 0.5
			sy := (v-place[1])/place[3]*float64(sh) - 0.5
			c := bilinear(src, sx, sy)
			a := float64(c[3]) * float64(k)
			if a <= 0 {
				continue
			}
			i := dst.PixOffset(px, py)
			for ch := range 4 {
				v := c[ch]*float64(k) + float64(dst.Pix[i+ch])*(1-a/255)
				dst.Pix[i+ch] = uint8(max(0, min(255, math.Round(v))))
			}
		}
	}
}

// bilinear samples the premultiplied image m at x, y, in pixels from the
// centre of its first pixel, clamped to its edges.
func bilinear(m *image.RGBA, x, y float64) [4]float64 {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	x = max(0, min(float64(w-1), x))
	y = max(0, min(float64(h-1), y))
	ix, iy := int(x), int(y)
	fx, fy := x-float64(ix), y-float64(iy)
	ix1, iy1 := min(ix+1, w-1), min(iy+1, h-1)
	var out [4]float64
	p := func(px, py int) []uint8 {
		i := (py)*m.Stride + px*4
		return m.Pix[i : i+4]
	}
	a, b, c, d := p(ix, iy), p(ix1, iy), p(ix, iy1), p(ix1, iy1)
	for k := range 4 {
		top := float64(a[k])*(1-fx) + float64(b[k])*fx
		bot := float64(c[k])*(1-fx) + float64(d[k])*fx
		out[k] = top*(1-fy) + bot*fy
	}
	return out
}
