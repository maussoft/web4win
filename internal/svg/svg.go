// Package svg draws SVG images with oksvg: inline <svg> elements and SVG
// files in <img> and CSS. oksvg handles shapes, paths, groups, transforms,
// strokes and gradients; text, filters, masks and patterns are left out,
// apart from noise filters on rects (see noise).
package svg

import (
	"errors"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/draw"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// The largest image drawn, in pixels per side.
const maxSide = 4096

// Image is an SVG drawn at a higher resolution than its size in CSS
// pixels, so that it stays sharp when the page is scaled.
type Image struct {
	*image.RGBA
	W, H float64 // the size in CSS pixels
	Src  string  // the markup, to draw it again at another size
	// The markup with its env() references, and the linked parameters
	// of the fragment of its URL, see Linked.
	Raw    string
	Params map[string]string
}

// Natural returns the natural width and height of an SVG document in CSS
// pixels, 0 where it has none (no attribute, or a percentage), and its
// natural aspect ratio, 0 when it has none.
func Natural(src string) (w, h, ratio float64) {
	tag := rootTag(src)
	ws, hs := attr(tag, "width"), attr(tag, "height")
	if !strings.HasSuffix(strings.TrimSpace(ws), "%") {
		w = length(ws)
	}
	if !strings.HasSuffix(strings.TrimSpace(hs), "%") {
		h = length(hs)
	}
	if w > 0 && h > 0 {
		ratio = w / h
	} else if vb := viewBox(attr(tag, "viewBox")); vb[2] > 0 && vb[3] > 0 {
		ratio = vb[2] / vb[3]
	}
	return w, h, ratio
}

// NaturalPercent returns the width and height of the svg element when they
// are percentages, or 0.
func NaturalPercent(src string) (wp, hp float64) {
	tag := rootTag(src)
	pct := func(v string) float64 {
		v = strings.TrimSpace(v)
		if !strings.HasSuffix(v, "%") {
			return 0
		}
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64)
		if err != nil || f < 0 {
			return 0
		}
		return f
	}
	return pct(attr(tag, "width")), pct(attr(tag, "height"))
}

// SynthViewBox returns the viewBox that an image without one, drawn at w by
// h, is taken to have, per axis: a positive width or height in pixels,
// or a percentage of the image size; a missing or negative one is the
// image size. There is none (ok false) when either is zero.
func SynthViewBox(src string, w, h float64) (vw, vh float64, ok bool) {
	tag := rootTag(src)
	axis := func(v string, size float64) float64 {
		v = strings.TrimSpace(v)
		if p, isPct := strings.CutSuffix(v, "%"); isPct {
			f, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
			if err != nil || f < 0 {
				return size
			}
			return f / 100 * size
		}
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, "px"), 64)
		if err != nil || f < 0 {
			return size
		}
		return f
	}
	vw, vh = axis(attr(tag, "width"), w), axis(attr(tag, "height"), h)
	return vw, vh, vw > 0 && vh > 0
}

// LogicalSize returns the size in CSS pixels.
func (i *Image) LogicalSize() (float64, float64) { return i.W, i.H }

// scaleRe finds a scale() with one factor.
var scaleRe = regexp.MustCompile(`\bscale\(\s*([-+0-9.eE]+)\s*\)`)

var currentColorRe = regexp.MustCompile(`(?i)currentcolor`)

// contextPaintRe finds context-fill and context-stroke, which oksvg does
// not read: the engine writes them out as the paints of the context
// element, so they are left only in markup drawn as it is, where they
// paint nothing rather than fail the whole image.
var contextPaintRe = regexp.MustCompile(`(?i)\bcontext-(?:fill|stroke)\b`)

// rgbFuncRe finds rgb() and rgba() in any case, which oksvg reads only in
// lower case.
var rgbFuncRe = regexp.MustCompile(`(?i)\brgba?\(`)

// hiddenRe finds the elements that are not drawn where they are, but
// where something refers to them: clip paths and masks, which oksvg
// would draw.
var hiddenRe = regexp.MustCompile(`(?s)<(clipPath|mask)\b(?:[^>]*/>|.*?</(?:clipPath|mask)\s*>)`)

// styleRe finds style sheets.
var styleRe = regexp.MustCompile(`(?s)<style\b.*?</style\s*>`)

// animationRe finds the tags of animations, whose fill is no paint.
var animationRe = regexp.MustCompile(`</?(?:set|animate|animateTransform|animateMotion|animateColor|mpath)\b[^>]*>`)

var (
	// symbolRe finds the symbol elements, with the id of each.
	symbolRe   = regexp.MustCompile(`(?s)<symbol\b(?:[^>]*/>|.*?</symbol\s*>)`)
	symbolIDRe = regexp.MustCompile(`^<symbol\b[^>]*?\sid\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

// hideSymbols removes the symbols of src that nothing refers to, which
// oksvg would draw; it draws those that a use refers to where they are,
// which stands in for the use.
func hideSymbols(src string) string {
	if !strings.Contains(src, "<symbol") {
		return src
	}
	return symbolRe.ReplaceAllStringFunc(src, func(m string) string {
		if sm := symbolIDRe.FindStringSubmatch(m); sm != nil && strings.Contains(src, "#"+sm[1]+sm[2]) {
			return m
		}
		return ""
	})
}

// IsSVG tells whether data looks like an SVG file: markup with an <svg>
// element or the SVG namespace near its start. That may be in another
// root element, as in a resource document of <use>, which is read as SVG
// whatever its type.
func IsSVG(data []byte) bool {
	head := strings.TrimSpace(string(data[:min(len(data), 1024)]))
	head = strings.TrimPrefix(head, "\ufeff")
	if strings.HasPrefix(head, "<svg") {
		return true
	}
	start := string(data[:min(len(data), 4096)])
	return strings.HasPrefix(head, "<") && (strings.Contains(start, "<svg") || strings.Contains(start, `"http://www.w3.org/2000/svg"`))
}

// Size returns the size of an SVG in CSS pixels: its width and height
// attributes, or the size of its viewBox, or 300 by 150.
func Size(src string) (float64, float64) {
	tag := rootTag(src)
	w := length(attr(tag, "width"))
	h := length(attr(tag, "height"))
	vb := viewBox(attr(tag, "viewBox"))
	switch {
	case w > 0 && h > 0:
	case w > 0 && vb[2] > 0 && vb[3] > 0:
		h = w * vb[3] / vb[2]
	case h > 0 && vb[2] > 0 && vb[3] > 0:
		w = h * vb[2] / vb[3]
	case vb[2] > 0 && vb[3] > 0:
		w, h = vb[2], vb[3]
	default:
		w, h = 300, 150
	}
	return w, h
}

// Decode draws an SVG file at its own size, at scale device pixels per CSS
// pixel, in black where it uses currentColor.
func Decode(data []byte, scale float64) (image.Image, error) {
	m, err := decodeWith(string(data), scale, nil)
	if err != nil {
		return nil, err
	}
	return m, nil
}

// decodeWith is Decode of the markup raw with the linked parameters.
func decodeWith(raw string, scale float64, params map[string]string) (*Image, error) {
	src := WithParams(raw, params)
	w, h := Size(src)
	pw, ph := int(w*scale+0.5), int(h*scale+0.5)
	if pw > maxSide || ph > maxSide {
		f := float64(maxSide) / float64(max(pw, ph))
		pw, ph = int(float64(pw)*f), int(float64(ph)*f)
	}
	img, err := Render(src, pw, ph, color.RGBA{A: 255})
	if err != nil {
		return nil, err
	}
	return &Image{RGBA: img, W: w, H: h, Src: src, Raw: raw, Params: params}, nil
}

// Render draws SVG markup into a w by h image. The viewBox is fitted in,
// centred and with its aspect ratio kept, as preserveAspectRatio's
// default "xMidYMid meet" does. currentColor is cur.
func Render(src string, w, h int, cur color.RGBA) (*image.RGBA, error) {
	return render(src, w, h, 0, cur, false)
}

// RenderInline draws an inline <svg> element into a w by h image. Without
// a viewBox its content is not scaled to the size: a user unit is a CSS
// pixel, of scale device pixels.
func RenderInline(src string, w, h int, scale float64, cur color.RGBA) (*image.RGBA, error) {
	return render(src, w, h, scale, cur, false)
}

// A Layer is a part of an inline <svg> element as drawn, over the parts
// before it.
type Layer struct {
	*image.RGBA
	Blend string // how it blends with what is below it, "" for normal
}

// maxBlended is the number of elements of an image that blend with what
// is below the image; further ones only blend with the image.
const maxBlended = 16

// RenderLayers is RenderInline for the part of the plane around the image
// of w by h, for what overflows its viewport. With t the device pixels are
// mapped by that affine transform (a, b, c, d, e, f) into the part, and
// with clip the viewport clips them. The elements with a mix-blend-mode in
// no group of their own blend with the page below the image too: they come
// as layers.
func RenderLayers(src string, w, h int, part image.Rectangle, t *[6]float64, clip bool, scale float64, cur color.RGBA) ([]Layer, error) {
	var pre *rasterx.Matrix2D
	if t != nil {
		pre = &rasterx.Matrix2D{A: t[0], B: t[1], C: t[2], D: t[3], E: t[4], F: t[5]}
	}
	var out []Layer
	img, err := renderAffine(src, float64(w), float64(h), part, scale, cur, false, 0, pre, &out)
	if err != nil {
		return nil, err
	}
	out = append(out, Layer{RGBA: img})
	if clip && pre != nil {
		for _, l := range out {
			clipQuad(l.RGBA, *pre, float64(w), float64(h))
		}
	}
	return out, nil
}

// clipQuad clears what is outside the rectangle of w by h mapped by m in
// img, and fades its edges by how much of each pixel is in it.
func clipQuad(img *image.RGBA, m rasterx.Matrix2D, w, h float64) {
	inv := m.Invert()
	const n = 4 // samples per pixel on each axis
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			in := 0
			for j := range n {
				for i := range n {
					u, v := inv.Transform(float64(x)+(float64(i)+0.5)/n, float64(y)+(float64(j)+0.5)/n)
					if u >= 0 && u <= w && v >= 0 && v <= h {
						in++
					}
				}
			}
			if in == n*n {
				continue
			}
			o := img.PixOffset(x, y)
			for c := range 4 {
				img.Pix[o+c] = uint8(int(img.Pix[o+c]) * in / (n * n))
			}
		}
	}
}

// RenderFill is RenderInline, but a viewBox is stretched to fill w by h,
// for an image whose size was made to fit its ratio and then rounded.
func RenderFill(src string, w, h int, scale float64, cur color.RGBA) (*image.RGBA, error) {
	return render(src, w, h, scale, cur, true)
}

// RenderFillPart is RenderFill for an image of w by h of which only the
// part is drawn, for an image too large to draw whole.
func RenderFillPart(src string, w, h float64, part image.Rectangle, scale float64, cur color.RGBA) (*image.RGBA, error) {
	return renderPart(src, w, h, part, scale, cur, true)
}

func render(src string, w, h int, units float64, cur color.RGBA, fill bool) (*image.RGBA, error) {
	return renderPart(src, float64(w), float64(h), image.Rect(0, 0, w, h), units, cur, fill)
}

func renderPart(src string, fw, fh float64, part image.Rectangle, units float64, cur color.RGBA, fill bool) (*image.RGBA, error) {
	return renderDepth(src, fw, fh, part, units, cur, fill, 0)
}

// renderDepth is renderPart for a clip path or mask drawn depth layers
// deep, see renderLayer.
func renderDepth(src string, fw, fh float64, part image.Rectangle, units float64, cur color.RGBA, fill bool, depth int) (*image.RGBA, error) {
	return renderAffine(src, fw, fh, part, units, cur, fill, depth, nil, nil)
}

// renderAffine is renderDepth with the pixels of the viewport mapped by
// the affine transform pre, when it is not nil, into the part. With below
// the layers that go below the image returned are added to it, see
// RenderLayers.
func renderAffine(src string, fw, fh float64, part image.Rectangle, units float64, cur color.RGBA, fill bool, depth int, pre *rasterx.Matrix2D, below *[]Layer) (*image.RGBA, error) {
	if fw <= 0 || fh <= 0 || part.Empty() {
		return nil, errors.New("svg: empty size")
	}
	w, h := part.Dx(), part.Dy()
	if w > maxSide || h > maxSide {
		return nil, fmt.Errorf("svg: %dx%d is too large", w, h)
	}
	if f := strings.Fields(strings.ReplaceAll(attr(rootTag(src), "viewBox"), ",", " ")); len(f) == 4 {
		if vb := viewBox(attr(rootTag(src), "viewBox")); vb[2] <= 0 || vb[3] <= 0 {
			// A viewBox of no width or height disables rendering.
			return image.NewRGBA(image.Rect(0, 0, w, h)), nil
		}
	}
	hasImages := strings.Contains(src, "<image")
	if hasImages {
		vw, vh := Size(src)
		if vb := viewBox(attr(rootTag(src), "viewBox")); vb[2] > 0 && vb[3] > 0 {
			vw, vh = vb[2], vb[3]
		}
		src = replaceImages(src, vw, vh)
	}
	hasImages = hasImages || placedRe.MatchString(src)
	src, fe := filterElements(src, cur, depth)
	src = currentColorRe.ReplaceAllString(src, fmt.Sprintf("#%02x%02x%02x", cur.R, cur.G, cur.B))
	src = contextPaintRe.ReplaceAllString(src, "none")
	src = rgbFuncRe.ReplaceAllStringFunc(src, strings.ToLower)
	src = animationRe.ReplaceAllString(src, "")
	src = hideSymbols(hiddenRe.ReplaceAllString(src, ""))
	src = fixPolylines(fixArcs(dashedCircles(src)))
	// oksvg reads scale(s) as scale(s, 0).
	src = scaleRe.ReplaceAllString(src, "scale($1 $1)")
	src = fixColors(src)
	src, grain := noises(src)
	src = gradientFractions(src)
	// Percentages are resolved below, once the viewport is known.
	icon, err := readIcon(pctRe.ReplaceAllString(src, `$1="0"`))
	if err != nil {
		return nil, err
	}
	vb := icon.ViewBox
	var s, ox, oy float64
	sy := 0.0 // the vertical scale, when it differs
	if vb.W <= 0 || vb.H <= 0 {
		// No viewBox: user units are CSS pixels, from the top left. The
		// scale is that of the width or height attribute to the size
		// drawn at.
		tag := rootTag(src)
		s = 1
		if units > 0 {
			s = units
		} else if aw := length(attr(tag, "width")); aw > 0 {
			s = fw / aw
		} else if ah := length(attr(tag, "height")); ah > 0 {
			s = fh / ah
		}
		vb.X, vb.Y = 0, 0
		vb.W, vb.H = fw/s, fh/s
	} else if ax, ay, slice := aspect(attr(rootTag(src), "preserveAspectRatio")); fill || ax < 0 {
		s, sy = fw/vb.W, fh/vb.H
	} else {
		s = min(fw/vb.W, fh/vb.H)
		if slice {
			s = max(fw/vb.W, fh/vb.H)
		}
		ox = (fw - vb.W*s) * ax
		oy = (fh - vb.H*s) * ay
	}
	ox -= float64(part.Min.X)
	oy -= float64(part.Min.Y)
	if sy == 0 {
		sy = s
	}
	if pctRe.MatchString(src) {
		// Percentages are of the viewport, in user units.
		if icon, err = readWithPercents(src, vb.W, vb.H); err != nil {
			return nil, err
		}
	}
	icon.Transform = rasterx.Identity.Translate(ox-vb.X*s, oy-vb.Y*sy).Scale(s, sy)
	preScale := 1.0
	if pre != nil {
		icon.Transform = pre.Mult(icon.Transform)
		preScale = math.Sqrt(math.Abs(pre.A*pre.D - pre.B*pre.C))
	}
	rootScale := 1.0
	if t := attr(rootTag(src), "transform"); t != "" {
		if det, ok := TransformDet(t); ok {
			rootScale = math.Sqrt(math.Abs(det))
		}
	}
	// The size of a CSS pixel, for non-scaling strokes.
	fixed := 1.0 // an image has the pixels it is drawn at
	if v, err := strconv.ParseFloat(attr(rootTag(src), "data-w4w-unit"), 64); err == nil {
		fixed = v // a layer has that of what it is of
	} else if units > 0 {
		// The transform of the root is outside the host coordinate space.
		fixed = units * rootScale
	}
	fixed *= preScale
	for _, f := range fe {
		f.doc.unit = fixed
	}
	// oksvg does not scale the width of lines with the transform, of
	// the image or of the element; a non-scaling stroke keeps its width
	// in CSS pixels.
	for i := range icon.SVGPaths {
		p := &icon.SVGPaths[i]
		k := fixed
		if _, ok := nonScaling(p.MiterLimit); !ok {
			m := pathMatrix(p)
			k = s * preScale * math.Sqrt(math.Abs(m.A*m.D-m.B*m.C))
		}
		p.LineWidth *= k
		p.DashOffset *= k
		for j := range p.Dash {
			p.Dash[j] *= k
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if c, ok := rootBackground(rootTag(src)); ok {
		// The background of the root element is that of the canvas.
		draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	}
	tx, ty := ox-vb.X*s, oy-vb.Y*sy
	for _, n := range grain {
		if !n.over && n.resolve(vb.W, vb.H) {
			n.draw(img, s, sy, tx, ty)
		}
	}
	if len(fe) > 0 || hasImages {
		drawFiltered(icon, img, fe, vb.W, vb.H, cur, below)
	} else {
		n := newScanner(w, h, img)
		for i := range icon.SVGPaths {
			n.draw(&icon.SVGPaths[i], icon.Transform)
		}
	}
	for _, n := range grain {
		if n.over && n.resolve(vb.W, vb.H) {
			n.draw(img, s, sy, tx, ty)
		}
	}
	return img, nil
}

// NonScalingBase marks the stroke-miterlimit of an element with
// vector-effect: non-scaling-stroke: it is NonScalingBase plus a thousand
// times its own.
const NonScalingBase = 876500000

// nonScaling returns the stroke-miterlimit m of a path as it was, and
// whether it marks a non-scaling stroke.
func nonScaling(m float64) (float64, bool) {
	if m >= NonScalingBase && m < markerBase {
		return (m - NonScalingBase) / 1000, true
	}
	return m, false
}

// aspect parses a preserveAspectRatio value: the alignment of the viewBox
// in the viewport as fractions of the room left (ax < 0 for none, which
// stretches it), and whether it slices rather than meets. An invalid
// value is the default, xMidYMid meet.
func aspect(v string) (ax, ay float64, slice bool) {
	f := strings.Fields(v)
	if len(f) > 0 && f[0] == "defer" {
		f = f[1:]
	}
	if len(f) == 0 || len(f) > 2 {
		return 0.5, 0.5, false
	}
	if len(f) == 2 {
		switch f[1] {
		case "slice":
			slice = true
		case "meet":
		default:
			return 0.5, 0.5, false
		}
	}
	if f[0] == "none" {
		return -1, -1, false
	}
	frac := map[string]float64{"Min": 0, "Mid": 0.5, "Max": 1}
	if len(f[0]) == 8 && f[0][0] == 'x' && f[0][4] == 'Y' {
		x, okx := frac[f[0][1:4]]
		y, oky := frac[f[0][5:8]]
		if okx && oky {
			return x, y, slice
		}
	}
	return 0.5, 0.5, false
}

// rootBackground returns the background colour that the style attribute
// of the root tag gives.
func rootBackground(tag string) (color.NRGBA, bool) {
	var bg color.NRGBA
	found := false
	for _, d := range css.ParseInline(attr(tag, "style")) {
		var vals []string
		switch d.Prop {
		case "background-color":
			vals = []string{d.Value}
		case "background":
			vals = css.Fields(d.Value)
		default:
			continue
		}
		bg, found = color.NRGBA{}, d.Prop == "background"
		for _, v := range vals {
			if c, _, ok := css.ParseColor(v); ok {
				bg, found = color.NRGBA{c.R, c.G, c.B, c.A}, true
			}
		}
	}
	return bg, found && bg.A > 0
}

// rootTag returns the start tag of the svg element.
func rootTag(src string) string {
	i := strings.Index(src, "<svg")
	if i < 0 {
		return ""
	}
	j := strings.IndexByte(src[i:], '>')
	if j < 0 {
		return src[i:]
	}
	return src[i : i+j]
}

// attrRe finds the attributes of the root tag that are read. It is made
// once: images are decoded concurrently.
var attrRe = map[string]*regexp.Regexp{}

func init() {
	// The initial stroke-linejoin of SVG is miter, where oksvg bevels,
	// and its stroke-width 1, where oksvg has 2.
	oksvg.DefaultStyle.LineJoin = rasterx.Miter
	oksvg.DefaultStyle.LineWidth = 1
	for _, name := range []string{"width", "height", "viewBox", "preserveAspectRatio", "style", "id", "transform", "cx", "cy", "r", "rx", "ry", "data-w4w-unit"} {
		attrRe[name] = regexp.MustCompile(`\s` + name + `\s*=\s*("([^"]*)"|'([^']*)')`)
	}
}

var viewRe = regexp.MustCompile(`<view\s[^>]*`)

// WithView returns the markup src as seen through its <view> element with
// the id, which a URL names in its fragment: the root element takes the
// viewBox and preserveAspectRatio of the view. Without such a view, src
// is returned.
func WithView(src, id string) string {
	if id == "" {
		return src
	}
	views := viewRe.FindAllString(src, -1)
	for _, view := range views {
		if attr(view, "id") != id {
			continue
		}
		i := strings.Index(src, "<svg")
		if i < 0 {
			return src
		}
		root := rootTag(src)
		tag, end := strings.CutSuffix(root, "/")
		for _, name := range []string{"viewBox", "preserveAspectRatio"} {
			v := attr(view, name)
			if v == "" {
				continue
			}
			if name == "viewBox" {
				// One that is not valid is as if it were not there.
				if n, ok := numbers(v); !ok || len(n) != 4 || n[2] < 0 || n[3] < 0 {
					continue
				}
			}
			tag = attrRe[name].ReplaceAllLiteralString(tag, "")
			tag += " " + name + `="` + v + `"`
		}
		if end {
			tag += "/"
		}
		return src[:i] + tag + src[i+len(root):]
	}
	return src
}

// View returns the image as seen through its <view> element with the id,
// see WithView: i itself when there is none.
func (i *Image) View(id string) *Image {
	frag, params := splitDirectives(id)
	raw := i.raw()
	src := WithTarget(WithFragment(raw, frag), frag)
	if src == raw && len(params) == 0 || i.RGBA == nil || i.W <= 0 {
		return i
	}
	m, err := decodeWith(src, float64(i.RGBA.Rect.Dx())/i.W, params)
	if err != nil {
		return i
	}
	return m
}

// TargetAttr is the attribute of the root element with the id of the
// element that the fragment of the URL of the image names.
const TargetAttr = "data-w4w-target"

// WithTarget puts the element that the fragment frag names, for what a
// style sheet in src shows with :target.
func WithTarget(src, frag string) string {
	if frag == "" || !strings.Contains(src, ":target") {
		return src
	}
	if f, err := url.PathUnescape(frag); err == nil {
		frag = f
	}
	return setRootAttr(src, TargetAttr, frag)
}

func attr(tag, name string) string {
	m := attrRe[name].FindStringSubmatch(tag)
	if m == nil {
		return ""
	}
	return m[2] + m[3]
}

// length parses a width or height in CSS pixels, of px or another
// absolute unit, or of em at 16px; percentages and other units count as
// unknown (0).
func length(s string) float64 {
	s = strings.ToLower(strings.TrimSpace(s))
	f := 1.0
	for _, u := range lengthUnits {
		if t, ok := strings.CutSuffix(s, u.name); ok {
			s, f = t, u.px
			break
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v * f
}

// lengthUnits are the units length reads, in CSS pixels; rem before em.
var lengthUnits = []struct {
	name string
	px   float64
}{{"px", 1}, {"pt", 96.0 / 72}, {"pc", 16}, {"in", 96}, {"cm", 96 / 2.54}, {"mm", 96 / 25.4},
	{"q", 96 / 101.6}, {"rem", 16}, {"em", 16}}

func viewBox(s string) [4]float64 {
	var out [4]float64
	f := strings.Fields(strings.ReplaceAll(s, ",", " "))
	if len(f) != 4 {
		return out
	}
	for i, x := range f {
		out[i], _ = strconv.ParseFloat(x, 64)
	}
	return out
}

// pctRe finds a length attribute in percent.
var pctRe = regexp.MustCompile(`(\s(x|y|width|height|cx|cy|r|rx|ry|fx|fy|x1|x2|y1|y2|stroke-width))\s*=\s*["']([-+0-9.eE]+)%["']`)

// readWithPercents reads src with the percentages of the elements in it
// resolved against a viewport of vw by vh user units.
func readWithPercents(src string, vw, vh float64) (*oksvg.SvgIcon, error) {
	i := strings.Index(src, "<svg")
	if i < 0 {
		return nil, errors.New("svg: no svg element")
	}
	j := strings.IndexByte(src[i:], '>')
	if j < 0 {
		return nil, errors.New("svg: no svg element")
	}
	head, body := src[:i+j+1], src[i+j+1:]
	body = pctRe.ReplaceAllStringFunc(body, func(m string) string {
		sm := pctRe.FindStringSubmatch(m)
		v, err := strconv.ParseFloat(sm[3], 64)
		if err != nil {
			return m
		}
		base := math.Hypot(vw, vh) / math.Sqrt2
		switch sm[2] {
		case "x", "width", "cx", "fx", "rx", "x1", "x2":
			base = vw
		case "y", "height", "cy", "fy", "ry", "y1", "y2":
			base = vh
		}
		return sm[1] + `="` + strconv.FormatFloat(v*base/100, 'f', -1, 64) + `"`
	})
	return readIcon(head + body)
}

var (
	gradientRe   = regexp.MustCompile(`(?s)<(?:linear|radial)Gradient\b(?:[^>]*/>|.*?</(?:linear|radial)Gradient\s*>)`)
	gradientIDRe = regexp.MustCompile(`^<[^>]*\sid\s*=\s*["']([^"']*)["']`)
	rootOpenRe   = regexp.MustCompile(`<svg\b[^>]*[^/]>|<svg>`)
)

// gradientsFirst moves the gradients in src to its start: oksvg gives those
// in an element with a transform that transform, knows them only after where
// they are, and takes the last of those with the same id.
func gradientsFirst(src string) string {
	at := rootOpenRe.FindStringIndex(src)
	if at == nil || !strings.Contains(src, "Gradient") {
		return src
	}
	var first strings.Builder
	ids := map[string]bool{}
	rest := gradientRe.ReplaceAllStringFunc(src[at[1]:], func(g string) string {
		if m := gradientIDRe.FindStringSubmatch(g); m != nil && !ids[m[1]] {
			ids[m[1]] = true
			first.WriteString(g)
		}
		return ""
	})
	return src[:at[1]] + first.String() + rest
}

// readIcon reads SVG markup with oksvg, with the fill rules it leaves out.
func readIcon(src string) (*oksvg.SvgIcon, error) {
	src = fineShapes(markFillRules(gradientsFirst(src)))
	icon, err := oksvg.ReadIconStream(strings.NewReader(src), oksvg.IgnoreErrorMode)
	if err != nil && strings.Contains(src, "<style") {
		// It knows only the simplest style sheets.
		icon, err = oksvg.ReadIconStream(strings.NewReader(styleRe.ReplaceAllString(src, "")), oksvg.IgnoreErrorMode)
	}
	if err != nil {
		return nil, err
	}
	readFillRules(icon)
	return icon, nil
}

var (
	colorAttrRe = regexp.MustCompile(`(\s(?:fill|stroke|stop-color)\s*=\s*)("[^"]*"|'[^']*')`)
	colorPropRe = regexp.MustCompile(`([;\s"'{](?:fill|stroke|stop-color)\s*:\s*)([^;"'}]+)`)
)

// pointsRe finds the points of the lines and polygons.
var pointsRe = regexp.MustCompile(`\spoints\s*=\s*("[^"]*"|'[^']*')`)

// fixPolylines repeats the last point of those of two, which oksvg does
// not draw.
func fixPolylines(src string) string {
	return pointsRe.ReplaceAllStringFunc(src, func(m string) string {
		i := strings.IndexAny(m, `"'`)
		v, ok := numbers(m[i+1 : len(m)-1])
		if !ok || len(v) != 4 {
			return m
		}
		return fmt.Sprintf("%s%s %g %g%s", m[:i+1], m[i+1:len(m)-1], v[2], v[3], m[len(m)-1:])
	})
}

// fixColors writes the colours of fills, strokes and gradient stops in
// src that oksvg does not read, as rgb() with percentages, rgba() or hsl(),
// as hexadecimal ones with an opacity, and transparent as none.
func fixColors(src string) string {
	if !strings.Contains(src, "(") && !strings.Contains(strings.ToLower(src), "transparent") {
		return src
	}
	// A translucent colour is the opaque one with the opacity of its
	// fill, stroke or stop, unless the file sets those opacities itself.
	ownOpacity := strings.Contains(src, "-opacity")
	hex := func(v string) (string, float64, bool) {
		v = strings.TrimSpace(v)
		lv := strings.ToLower(v)
		if lv == "transparent" {
			return "none", 1, true
		}
		if !strings.Contains(v, "(") || strings.HasPrefix(lv, "url(") {
			return "", 1, false
		}
		c, cur, ok := css.ParseColor(v)
		if !ok || cur || c.A != 255 && ownOpacity {
			return "", 1, false
		}
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B), float64(c.A) / 255, true
	}
	opacityOf := func(prop string) string {
		prop = strings.TrimSpace(prop)
		if p, ok := strings.CutSuffix(prop, "-color"); ok {
			return p + "-opacity"
		}
		return prop + "-opacity"
	}
	src = colorAttrRe.ReplaceAllStringFunc(src, func(m string) string {
		sm := colorAttrRe.FindStringSubmatch(m)
		q := sm[2][:1]
		h, a, ok := hex(sm[2][1 : len(sm[2])-1])
		if !ok {
			return m
		}
		out := sm[1] + q + h + q
		if a < 1 {
			name := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(sm[1]), "="))
			out += fmt.Sprintf(" %s=%s%g%s", opacityOf(name), q, a, q)
		}
		return out
	})
	return colorPropRe.ReplaceAllStringFunc(src, func(m string) string {
		sm := colorPropRe.FindStringSubmatch(m)
		h, a, ok := hex(sm[2])
		if !ok {
			return m
		}
		out := sm[1] + h
		if a < 1 {
			name := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(sm[1][1:]), ":"))
			out += fmt.Sprintf(";%s:%g", opacityOf(name), a)
		}
		return out
	})
}

// pathDataRe finds the d attribute of an element, with its value.
var pathDataRe = regexp.MustCompile(`(\sd\s*=\s*)("[^"]*"|'[^']*')`)

// fixArcs rewrites the arcs in the path data of src for oksvg, which
// draws every arc of an arc command with the parameters of its first
// (an octicon has "a1 1 0 1 0 0-2 1 1 0 0 0 0 2") and does not read flags
// without a separator ("a1 1 0 010 2"): each arc gets its own command
// letter and the numbers are separated by spaces.
func fixArcs(src string) string {
	return pathDataRe.ReplaceAllStringFunc(src, func(m string) string {
		sm := pathDataRe.FindStringSubmatch(m)
		q := sm[2][:1]
		d := sm[2][1 : len(sm[2])-1]
		if !strings.ContainsAny(d, "aA") {
			return m
		}
		return sm[1] + q + fixPathArcs(d) + q
	})
}

// dashedCircles writes the circles and ellipses of markup with dashes as
// paths that go clockwise from the right, as dashes do; oksvg draws them
// the other way round.
func dashedCircles(src string) string {
	if !strings.Contains(src, "stroke-dasharray") {
		return src
	}
	return roundRe.ReplaceAllStringFunc(src, func(el string) string {
		tag := el[:strings.IndexByte(el, '>')]
		if tag == el[:len(el)-1] && !strings.HasSuffix(tag, "/") {
			return el // with content, left to oksvg
		}
		tag = strings.TrimSuffix(tag, "/") + ">"
		get := func(k string) float64 {
			f, _ := strconv.ParseFloat(strings.TrimSpace(attr(tag, k)), 64)
			return f
		}
		for _, k := range []string{"cx", "cy", "r", "rx", "ry"} {
			if v := strings.TrimSpace(attr(tag, k)); v != "" {
				if _, err := strconv.ParseFloat(v, 64); err != nil {
					return el
				}
			}
		}
		rx, ry := get("r"), get("r")
		if strings.HasPrefix(tag, "<ellipse") {
			rx, ry = get("rx"), get("ry")
		}
		if rx <= 0 || ry <= 0 {
			return el
		}
		num := func(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
		cx, cy := get("cx"), get("cy")
		arc := func(x, y float64) string {
			return " A " + num(rx) + " " + num(ry) + " 0 0 1 " + num(x) + " " + num(y)
		}
		d := "M " + num(cx+rx) + " " + num(cy) + arc(cx-rx, cy) + arc(cx+rx, cy) + " Z"
		return `<path d="` + d + `"` + strings.TrimSuffix(roundAttrRe.ReplaceAllString(tag[strings.IndexAny(tag, " \t\r\n"):], ""), ">") + "/>"
	})
}

var (
	roundRe     = regexp.MustCompile(`<(?:circle|ellipse)\s[^>]*>(?:\s*</(?:circle|ellipse)\s*>)?`)
	roundAttrRe = regexp.MustCompile(`\s(?:cx|cy|r|rx|ry)\s*=\s*(?:"[^"]*"|'[^']*')`)
)

// fixPathArcs gives each arc of path data d its own command letter.
func fixPathArcs(d string) string {
	var b strings.Builder
	i := 0
	skip := func() {
		for i < len(d) && (d[i] == ' ' || d[i] == ',' || d[i] == '\t' || d[i] == '\n' || d[i] == '\r' || d[i] == '\f') {
			i++
		}
	}
	// number scans a number at i and returns it, "" when there is none.
	number := func() string {
		skip()
		j := i
		if j < len(d) && (d[j] == '+' || d[j] == '-') {
			j++
		}
		digits := false
		for j < len(d) && d[j] >= '0' && d[j] <= '9' {
			j++
			digits = true
		}
		if j < len(d) && d[j] == '.' {
			j++
			for j < len(d) && d[j] >= '0' && d[j] <= '9' {
				j++
				digits = true
			}
		}
		if !digits {
			return ""
		}
		if j < len(d) && (d[j] == 'e' || d[j] == 'E') {
			k := j + 1
			if k < len(d) && (d[k] == '+' || d[k] == '-') {
				k++
			}
			if k < len(d) && d[k] >= '0' && d[k] <= '9' {
				for k < len(d) && d[k] >= '0' && d[k] <= '9' {
					k++
				}
				j = k
			}
		}
		n := d[i:j]
		i = j
		return n
	}
	flag := func() string {
		skip()
		if i < len(d) && (d[i] == '0' || d[i] == '1') {
			i++
			return d[i-1 : i]
		}
		return ""
	}
	for i < len(d) {
		c := d[i]
		if c != 'a' && c != 'A' {
			b.WriteByte(c)
			i++
			continue
		}
		i++
		arcs := 0
		for ; ; arcs++ {
			start := i
			rx, ry, rot := number(), number(), number()
			large, sweep := flag(), flag()
			x, y := number(), number()
			if rx == "" || ry == "" || rot == "" || large == "" || sweep == "" || x == "" || y == "" {
				// Not a whole arc: leave the rest as it was.
				i = start
				if arcs == 0 {
					b.WriteByte(c)
				}
				break
			}
			fmt.Fprintf(&b, "%c%s %s %s %s %s %s %s", c, rx, ry, rot, large, sweep, x, y)
		}
	}
	return b.String()
}

// TransformDet returns the determinant of the SVG transform list t, false
// when it cannot be read.
func TransformDet(t string) (float64, bool) {
	m, ok := TransformMatrix(t)
	return m[0]*m[3] - m[1]*m[2], ok
}

// TransformMatrix returns the SVG transform list t as a matrix (a, b, c,
// d, e, f), false when it cannot be read.
func TransformMatrix(t string) ([6]float64, bool) {
	ri, err := readIcon(`<svg><g transform="` + html.EscapeString(scaleRe.ReplaceAllString(t, "scale($1 $1)")) + `"><path d="M0 0L1 1"/></g></svg>`)
	if err != nil || len(ri.SVGPaths) == 0 {
		return [6]float64{}, false
	}
	m := pathMatrix(&ri.SVGPaths[0])
	return [6]float64{m.A, m.B, m.C, m.D, m.E, m.F}, true
}
