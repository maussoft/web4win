package svg

import (
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"math"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// A filtered is an element drawn with the filter property. oksvg draws
// it with the rest, between two marker paths (see marker), and its paths
// are drawn into a layer of their own that is filtered.
type filtered struct {
	filters []*Filter
	hidden  bool // visibility: hidden: only its geometry counts
	clip    bool // clipped by a clipPath, drawn between markers too
	mask    bool // masked by a mask, drawn between markers too
}

// markerBase is the stroke-miterlimit of the marker paths around the
// filtered element i: markerBase+6i before it and markerBase+6i+1 after,
// and around its clip path and mask, +2 and +3, and +4 and +5.
const markerBase = 987654000

// marker returns a path that draws nothing, with the stroke-miterlimit
// m, which marks a place in the paths that oksvg reads.
func marker(m int) string {
	return fmt.Sprintf(`<path d="M0 0L1 0L0 1Z" fill="none" stroke="none" stroke-miterlimit="%d"/>`, m)
}

// Elements whose content is not drawn where it is.
var undrawn = map[string]bool{
	"defs": true, "filter": true, "clipPath": true, "mask": true, "linearGradient": true,
	"radialGradient": true, "pattern": true, "symbol": true, "marker": true, "style": true,
	"title": true, "desc": true, "metadata": true,
}

var (
	filterAttrRe    = regexp.MustCompile(`\sfilter\s*=\s*("[^"]*"|'[^']*')`)
	transformAttrRe = regexp.MustCompile(`\stransform\s*=\s*("[^"]*"|'[^']*')`)
)

// filterElements finds the elements of src drawn with a filter, outside
// those not drawn where they are, and returns src with each wrapped in
// markers, see filtered. A filter that is not found leaves the element
// unfiltered. cur is the colour of currentColor.
func filterElements(src string, cur color.RGBA) (string, []*filtered) {
	if !strings.Contains(src, "filter") {
		return src, nil
	}
	tree := parseTree(src)
	d := xml.NewDecoder(strings.NewReader(src))
	d.Strict = false
	d.AutoClose = xml.HTMLAutoClose
	d.Entity = xml.HTMLEntity
	type open struct {
		name       string
		start, tag int // where the element and the content start
		f          *filtered
		skip       bool // in an element not drawn where it is, or filtered
		// The content of the clipPath and the mask of a filtered element.
		clipSrc, maskSrc string
	}
	var stack []open
	var out []*filtered
	var b strings.Builder
	last := 0
	// The elements of the tree in document order, to find the filters
	// in, as the decoder reads them.
	var order []*xnode
	var walk func(n *xnode)
	walk = func(n *xnode) {
		for _, k := range n.kids {
			order = append(order, k)
			walk(k)
		}
	}
	walk(tree)
	next := 0
	for {
		start := int(d.InputOffset())
		tok, err := d.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			var n *xnode
			if next < len(order) {
				n = order[next]
				next++
			}
			skip := len(stack) > 0 && stack[len(stack)-1].skip
			o := open{name: t.Name.Local, start: start, tag: int(d.InputOffset()), skip: skip || undrawn[t.Name.Local]}
			if !o.skip && n != nil && strings.EqualFold(n.name, t.Name.Local) && !noGeometry(n) {
				if v, ok := n.prop("filter"); ok && v != "" && v != "none" {
					if fs, ok := filtersOf(tree, v, cur); ok {
						o.f = &filtered{filters: fs}
						o.clipSrc, o.maskSrc = refContent(tree, src, n, "clip-path", "clipPath"), refContent(tree, src, n, "mask", "mask")
						o.f.clip, o.f.mask = o.clipSrc != "", o.maskSrc != ""
						if vis, ok := n.prop("visibility"); ok && (vis == "hidden" || vis == "collapse") {
							o.f.hidden = true
						}
						o.skip = true
					}
				}
			}
			stack = append(stack, o)
		case xml.EndElement:
			if len(stack) == 0 {
				continue
			}
			o := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if o.f == nil {
				continue
			}
			end := int(d.InputOffset())
			i := len(out)
			out = append(out, o.f)
			tag := src[o.start:o.tag]
			transform := ""
			if m := transformAttrRe.FindString(tag); m != "" {
				transform = m
			}
			tag = transformAttrRe.ReplaceAllString(filterAttrRe.ReplaceAllString(tag, ""), "")
			tag = strings.ReplaceAll(tag, "filter:", "x-filter:")
			b.WriteString(src[last:o.start])
			b.WriteString("<g" + transform + ">")
			b.WriteString(marker(markerBase + 6*i))
			b.WriteString(tag)
			b.WriteString(src[o.tag:end])
			b.WriteString(marker(markerBase + 6*i + 1))
			if o.f.clip {
				b.WriteString(marker(markerBase + 6*i + 2))
				b.WriteString(`<g fill="black" stroke="none">` + o.clipSrc + "</g>")
				b.WriteString(marker(markerBase + 6*i + 3))
			}
			if o.f.mask {
				b.WriteString(marker(markerBase + 6*i + 4))
				b.WriteString("<g>" + o.maskSrc + "</g>")
				b.WriteString(marker(markerBase + 6*i + 5))
			}
			b.WriteString("</g>")
			last = end
		}
	}
	if len(out) == 0 {
		return src, nil
	}
	b.WriteString(src[last:])
	return b.String(), out
}

// noGeometry tells whether n is a shape whose geometry disables its
// rendering, as a rect of no width.
func noGeometry(n *xnode) bool {
	zero := func(names ...string) bool {
		for _, name := range names {
			v, ok := n.attrs[name]
			if !ok || length(v) <= 0 && !strings.HasSuffix(strings.TrimSpace(v), "%") {
				return true
			}
		}
		return false
	}
	switch n.name {
	case "rect", "image":
		return zero("width", "height")
	case "circle":
		return zero("r")
	case "ellipse":
		return zero("rx", "ry")
	case "path":
		return strings.TrimSpace(n.attrs["d"]) == "" || strings.TrimSpace(n.attrs["d"]) == "none"
	case "polygon", "polyline":
		return strings.TrimSpace(n.attrs["points"]) == ""
	}
	return false
}

// refContent returns the markup of the content of the element of the
// kind that the property prop of n refers to, "" when there is none.
func refContent(tree *xnode, src string, n *xnode, prop, kind string) string {
	v, ok := n.prop(prop)
	if !ok {
		return ""
	}
	id, ok := strings.CutPrefix(css.URL(v), "#")
	if !ok {
		return ""
	}
	r := tree.byID(id)
	if r == nil || r.name != kind || r.close <= r.content || r.close > len(src) {
		return ""
	}
	return src[r.content:r.close]
}

// filtersOf returns the filters of a value of the filter property in
// the document tree, and false when one of them is not found or the
// value is wrong.
func filtersOf(tree *xnode, v string, cur color.RGBA) ([]*Filter, bool) {
	var fs []*Filter
	for _, x := range css.Fields(v) {
		if u := css.URL(x); u != "" {
			var f *Filter
			if id, ok := strings.CutPrefix(u, "#"); ok {
				if n := tree.byID(id); n != nil && n.name == "filter" {
					f = newFilter(n)
				}
			} else if doc, id, ok := dataSVG(u); ok {
				f = FindFilter(doc, id)
			}
			if f == nil {
				return nil, false
			}
			fs = append(fs, f)
			continue
		}
		f := shorthandFilter(x, cur)
		if f == nil {
			return nil, false
		}
		fs = append(fs, f)
	}
	return fs, len(fs) > 0
}

// dataSVG returns the markup of a data: URL of an SVG image, and the
// fragment of the URL.
func dataSVG(u string) (string, string, bool) {
	rest, ok := strings.CutPrefix(u, "data:")
	if !ok {
		return "", "", false
	}
	rest, frag, _ := strings.Cut(rest, "#")
	meta, data, ok := strings.Cut(rest, ",")
	if !ok || !strings.HasPrefix(strings.ToLower(meta), "image/svg+xml") {
		return "", "", false
	}
	if strings.HasSuffix(strings.ToLower(meta), ";base64") {
		b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(data), ""))
		if err != nil {
			return "", "", false
		}
		return string(b), frag, true
	}
	s, err := url.PathUnescape(data)
	if err != nil {
		s = data
	}
	return s, frag, true
}

// shorthandFilter returns a filter function of CSS as the SVG filter
// that Filter Effects 1 says it is the same as, nil when it is not one.
func shorthandFilter(x string, cur color.RGBA) *Filter {
	name, args, ok := css.Func(x)
	if !ok {
		return nil
	}
	name, args = strings.ToLower(name), strings.TrimSpace(args)
	amount := func(def float64) (float64, bool) {
		if args == "" {
			return def, true
		}
		if p, ok := strings.CutSuffix(args, "%"); ok {
			v, err := strconv.ParseFloat(p, 64)
			return v / 100, err == nil && v >= 0
		}
		v, err := strconv.ParseFloat(args, 64)
		return v, err == nil && v >= 0
	}
	num := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
	px := func(s string) (float64, bool) {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 64)
		return v, err == nil && (strings.HasSuffix(s, "px") || v == 0)
	}
	prim := &xnode{attrs: map[string]string{}}
	transfer := func(typ string, kv ...string) {
		prim.name = "feComponentTransfer"
		for _, ch := range []string{"feFuncR", "feFuncG", "feFuncB"} {
			k := &xnode{name: ch, attrs: map[string]string{"type": typ}, parent: prim}
			for i := 0; i+1 < len(kv); i += 2 {
				k.attrs[kv[i]] = kv[i+1]
			}
			prim.kids = append(prim.kids, k)
		}
	}
	switch name {
	case "hue-rotate":
		deg := 0.0
		if args != "" {
			d, ok := css.EvalMath(args, nil)
			if !ok || d.Unit != "deg" && !(d.Unit == "" && d.V == 0) {
				return nil
			}
			deg = d.V
		}
		prim.name, prim.attrs["type"], prim.attrs["values"] = "feColorMatrix", "hueRotate", num(deg)
	case "saturate":
		a, ok := amount(1)
		if !ok {
			return nil
		}
		prim.name, prim.attrs["type"], prim.attrs["values"] = "feColorMatrix", "saturate", num(a)
	case "grayscale", "sepia":
		a, ok := amount(1)
		if !ok {
			return nil
		}
		g := 1 - min(1, a)
		var m []float64
		if name == "grayscale" {
			m = []float64{0.2126 + 0.7874*g, 0.7152 - 0.7152*g, 0.0722 - 0.0722*g, 0, 0,
				0.2126 - 0.2126*g, 0.7152 + 0.2848*g, 0.0722 - 0.0722*g, 0, 0,
				0.2126 - 0.2126*g, 0.7152 - 0.7152*g, 0.0722 + 0.9278*g, 0, 0,
				0, 0, 0, 1, 0}
		} else {
			m = []float64{0.393 + 0.607*g, 0.769 - 0.769*g, 0.189 - 0.189*g, 0, 0,
				0.349 - 0.349*g, 0.686 + 0.314*g, 0.168 - 0.168*g, 0, 0,
				0.272 - 0.272*g, 0.534 - 0.534*g, 0.131 + 0.869*g, 0, 0,
				0, 0, 0, 1, 0}
		}
		var vs []string
		for _, v := range m {
			vs = append(vs, num(v))
		}
		prim.name, prim.attrs["values"] = "feColorMatrix", strings.Join(vs, " ")
	case "invert":
		a, ok := amount(1)
		if !ok {
			return nil
		}
		a = min(1, a)
		transfer("table", "tableValues", num(a)+" "+num(1-a))
	case "brightness":
		a, ok := amount(1)
		if !ok {
			return nil
		}
		transfer("linear", "slope", num(a))
	case "contrast":
		a, ok := amount(1)
		if !ok {
			return nil
		}
		transfer("linear", "slope", num(a), "intercept", num(0.5-0.5*a))
	case "opacity":
		a, ok := amount(1)
		if !ok {
			return nil
		}
		prim.name = "feComponentTransfer"
		prim.kids = []*xnode{{name: "feFuncA", attrs: map[string]string{"type": "table", "tableValues": "0 " + num(min(1, a))}, parent: prim}}
	case "blur":
		v := 0.0
		if args != "" {
			if v, ok = px(args); !ok || v < 0 {
				return nil
			}
		}
		prim.name, prim.attrs["stdDeviation"] = "feGaussianBlur", num(v)
	case "drop-shadow":
		var ls []float64
		col := fmt.Sprintf("#%02x%02x%02x", cur.R, cur.G, cur.B)
		for _, w := range css.Fields(args) {
			if v, ok := px(w); ok {
				ls = append(ls, v)
				continue
			}
			if _, _, ok := css.ParseColor(w); !ok {
				return nil
			}
			col = w
		}
		if len(ls) < 2 || len(ls) > 3 {
			return nil
		}
		prim.name = "feDropShadow"
		prim.attrs["dx"], prim.attrs["dy"], prim.attrs["stdDeviation"] = num(ls[0]), num(ls[1]), "0"
		if len(ls) == 3 {
			prim.attrs["stdDeviation"] = num(ls[2] / 2)
		}
		prim.attrs["flood-color"] = col
	default:
		return nil
	}
	n := &xnode{name: "filter", attrs: map[string]string{
		"filterUnits": "userSpaceOnUse", "x": "-100000", "y": "-100000", "width": "200000", "height": "200000",
		"color-interpolation-filters": "sRGB"}}
	prim.parent = n
	n.kids = []*xnode{prim}
	return newFilter(n)
}

// markerOf returns the number of the marker path p, see marker, or -1.
func markerOf(p *oksvg.SvgPath) int {
	m := p.MiterLimit
	if m < markerBase || m != math.Trunc(m) {
		return -1
	}
	return int(m - markerBase)
}

// pathMatrix returns the transform of the path p, which oksvg keeps to
// itself.
func pathMatrix(p *oksvg.SvgPath) rasterx.Matrix2D {
	v := reflect.ValueOf(&p.PathStyle).Elem().FieldByName("mAdder").FieldByName("M")
	if !v.IsValid() {
		return rasterx.Identity
	}
	return rasterx.Matrix2D{A: v.Field(0).Float(), B: v.Field(1).Float(), C: v.Field(2).Float(),
		D: v.Field(3).Float(), E: v.Field(4).Float(), F: v.Field(5).Float()}
}

// drawFiltered draws the paths of icon into img, those of the filtered
// elements fe filtered. t is the transform of the icon, and vw and vh
// the size of the viewport in user units.
func drawFiltered(icon *oksvg.SvgIcon, img *image.RGBA, fe []*filtered, vw, vh float64, cur color.RGBA) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	dasher := func(m *image.RGBA) *rasterx.Dasher { return rasterx.NewDasher(w, h, newScanner(w, h, m)) }
	main := dasher(img)
	// The filtered element being drawn: what is drawn of it, its paths,
	// its user space, and what clips and masks it.
	var in *filtered
	var layer, clip, mask *image.RGBA
	var target *rasterx.Dasher
	var group []*oksvg.SvgPath
	var space rasterx.Matrix2D
	part := 0 // 0 the element, 1 the clip path, 2 the mask
	done := func() {
		applyFiltered(img, layer, clip, mask, in, group, space, icon.Transform, vw, vh, cur)
		in, layer, clip, mask, target = nil, nil, nil, nil, nil
	}
	for i := range icon.SVGPaths {
		p := &icon.SVGPaths[i]
		k := markerOf(p)
		if k < 0 || k/6 >= len(fe) {
			switch {
			case in == nil:
				p.DrawTransformed(main, 1, icon.Transform)
			case target != nil:
				if part == 0 {
					group = append(group, p)
					if in.hidden {
						continue
					}
				}
				p.DrawTransformed(target, 1, icon.Transform)
			}
			continue
		}
		f := fe[k/6]
		switch k % 6 {
		case 0:
			in, part = f, 0
			layer = image.NewRGBA(img.Rect)
			target, group, space = dasher(layer), nil, pathMatrix(p)
		case 2:
			part, clip = 1, image.NewRGBA(img.Rect)
			target = dasher(clip)
		case 4:
			part, mask = 2, image.NewRGBA(img.Rect)
			target = dasher(mask)
		default:
			if in != f {
				continue
			}
			target = nil
			if k%6 == 5 || k%6 == 3 && !f.mask || k%6 == 1 && !f.clip && !f.mask {
				done()
			}
		}
	}
}

// applyFiltered filters the layer of a filtered element f, of the paths
// group in the user space m, and draws it over img, through the clip and
// the mask, if any: the coverage of the one, the luminance of the other.
func applyFiltered(img, layer, clip, mask *image.RGBA, f *filtered, group []*oksvg.SvgPath, m, t rasterx.Matrix2D, vw, vh float64, cur color.RGBA) {
	// The bounding box in the user space of the element.
	inv := m.Invert()
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range group {
		pm := inv.Mult(pathMatrix(p))
		eachPoint(p.Path, func(x, y float64) {
			x, y = pm.Transform(x, y)
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
		})
	}
	var bbox [4]float64
	if x0 <= x1 {
		bbox = [4]float64{x0, y0, x1 - x0, y1 - y0}
	}
	dev := t.Mult(m)
	sp := Space{BBox: bbox, VW: vw, VH: vh, A: dev.A, D: dev.D, C: dev.E, F: dev.F,
		Color: css.Color{R: cur.R, G: cur.G, B: cur.B, A: 255}}
	w, h := layer.Rect.Dx(), layer.Rect.Dy()
	px := make([]float32, w*h*4)
	for i, v := range layer.Pix[:w*h*4] {
		px[i] = float32(v) / 255
	}
	for _, flt := range f.filters {
		flt.Apply(px, w, h, sp)
	}
	for i := 0; i+3 < len(px); i += 4 {
		if clip != nil {
			for c, a := 0, float32(clip.Pix[i+3])/255; c < 4; c++ {
				px[i+c] *= a
			}
		}
		if mask != nil {
			l := (0.2125*float32(mask.Pix[i]) + 0.7154*float32(mask.Pix[i+1]) + 0.0721*float32(mask.Pix[i+2])) / 255
			for c := range 4 {
				px[i+c] *= l
			}
		}
		a := px[i+3]
		if a <= 0 {
			continue
		}
		k := 1 - a
		for c := range 4 {
			v := float64(px[i+c])*255 + float64(img.Pix[i+c])*float64(k)
			img.Pix[i+c] = uint8(max(0, min(255, math.Round(v))))
		}
	}
}

// eachPoint calls f with each point of the path p, control points too.
func eachPoint(p rasterx.Path, f func(x, y float64)) {
	for i := 0; i < len(p); {
		n := 0
		switch rasterx.PathCommand(p[i]) {
		case rasterx.PathMoveTo, rasterx.PathLineTo:
			n = 1
		case rasterx.PathQuadTo:
			n = 2
		case rasterx.PathCubicTo:
			n = 3
		case rasterx.PathClose:
			i++
			continue
		default:
			return
		}
		for k := range n {
			f(float64(p[i+1+2*k])/64, float64(p[i+2+2*k])/64)
		}
		i += 1 + 2*n
	}
}
