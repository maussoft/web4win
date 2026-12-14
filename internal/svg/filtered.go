package svg

import (
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"html"
	"image"
	"image/color"
	"math"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// A filtered is an element drawn with the filter or the mix-blend-mode
// property. oksvg draws
// it with the rest, between two marker paths (see marker), and its paths
// are drawn into a layer of their own that is filtered.
type filtered struct {
	filters []*Filter
	hidden  bool // visibility: hidden: only its geometry counts
	clip    bool // clipped by a clipPath
	mask    bool // masked by a mask
	// The content of the clip path and the mask is in the bounding box
	// of the element, as clipPathUnits and maskContentUnits say.
	clipBBox, maskBBox bool
	region             maskRegion // of the mask
	// The markup of the content of the clip path and the mask, drawn
	// on their own with what they refer to of the document doc; depth
	// counts the layers drawn this way, against loops.
	clipSrc, maskSrc string
	doc              *document
	maskAlpha        bool // mask-type: alpha
	depth            int
	// The clip paths and masks being drawn around this one, by their
	// ids between bars: a reference to one of them is ignored.
	clipChain, maskChain string
	opacity              float64 // the group opacity, 1 for none
	// The bounding box that objectBoundingBox units are of, when it is
	// not that of the element: of the element that the clip path it is
	// in clips.
	bbox *[4]float64
	// The markup of a group with effects in it, drawn on its own,
	// without its own effects, as the paths of the group have none.
	inner string
	blend string // its mix-blend-mode, "" for normal
	// It is only clipped by a viewport, which does not isolate it: what
	// blends in it does so with what is below it.
	open bool
}

// maskRegion is the area outside which a mask hides everything.
type maskRegion struct {
	set        bool
	bbox       bool // in fractions of the bounding box, else user units
	x, y, w, h float64
}

// bboxAttr is the attribute of the group of a clip path that is clipped
// itself, with the bounding box of the element clipped by it.
const bboxAttr = "data-w4w-bbox"

// viewAttr is the attribute of a group that is clipped by a viewport.
const viewAttr = "data-w4w-view"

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

// groupElement are the elements whose opacity is that of a group.
var groupElement = map[string]bool{"g": true, "svg": true, "a": true, "switch": true}

var (
	// nestedEffectRe finds effects in the content of a group, and
	// effectAttrRe and effectPropRe those of the group itself.
	nestedEffectRe  = regexp.MustCompile(`\s(clip-path|mask|filter|mix-blend-mode)\s*=|(clip-path|mask|filter|mix-blend-mode)\s*:`)
	effectAttrRe    = regexp.MustCompile(`\s(clip-path|mask|filter|mix-blend-mode|isolation|opacity)\s*=\s*("[^"]*"|'[^']*')`)
	effectPropRe    = regexp.MustCompile(`(?i)(^|;|"|')\s*(clip-path|mask|x-filter|filter|mix-blend-mode|isolation|opacity)\s*:[^;"']*`)
	opacityAttrRe   = regexp.MustCompile(`\sopacity\s*=\s*("[^"]*"|'[^']*')`)
	paintAttrRe     = regexp.MustCompile(`\s(fill|stroke|fill-opacity|stroke-opacity|opacity|stroke-width|stroke-dasharray|fill-rule)\s*=\s*("[^"]*"|'[^']*')`)
	clipRuleAttrRe  = regexp.MustCompile(`\sclip-rule\s*=`)
	filterAttrRe    = regexp.MustCompile(`\sfilter\s*=\s*("[^"]*"|'[^']*')`)
	transformAttrRe = regexp.MustCompile(`\stransform\s*=\s*("[^"]*"|'[^']*')`)
)

// filterElements finds the elements of src drawn with a filter, outside
// those not drawn where they are, and returns src with each wrapped in
// markers, see filtered. A filter that is not found leaves the element
// unfiltered. cur is the colour of currentColor.
func filterElements(src string, cur color.RGBA, depth int) (string, []*filtered) {
	if !strings.Contains(src, "filter") && !strings.Contains(src, "clip-path") && !strings.Contains(src, "mask") && !strings.Contains(src, "opacity") && !strings.Contains(src, "mix-blend-mode") {
		return src, nil
	}
	tree := parseTree(src)
	doc := newDocument(tree)
	chain := "|"
	if m := chainRe.FindStringSubmatch(rootTag(src)); m != nil {
		chain = m[1]
	}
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
		// The attributes that a filtered group inherits, see inherited.
		inherit string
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
				var fs []*Filter
				filter := false
				if v, ok := n.prop("filter"); ok && v != "" && v != "none" {
					fs, filter = filtersOf(tree, v, cur)
				}
				clipSrc, clipBBox, clipID := refContent(tree, src, n, "clip-path", "clipPath", chain)
				maskSrc, maskBBox, maskID := refContent(tree, src, n, "mask", "mask", chain)
				op := 1.0
				if v, ok := n.prop("opacity"); ok && groupElement[n.name] {
					if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && f < 1 {
						op = max(0, f)
					}
				}
				blend := ""
				if v, ok := n.prop("mix-blend-mode"); ok {
					v = strings.ToLower(v)
					if v != "normal" && (BlendModes[v] || v == "plus-lighter" || v == "plus-darker") {
						blend = v
					}
				}
				// A group that is isolated is drawn on its own, for what
				// blends in it.
				isolate := false
				if v, ok := n.prop("isolation"); ok && groupElement[n.name] && strings.EqualFold(strings.TrimSpace(v), "isolate") {
					isolate = strings.Contains(src[n.content:max(n.content, n.close)], "mix-blend-mode")
				}
				if filter || clipSrc != "" || maskSrc != "" || op < 1 || blend != "" || isolate {
					o.f = &filtered{filters: fs, clipBBox: clipBBox, maskBBox: maskBBox, opacity: op, depth: depth, blend: blend,
						clipSrc: clipSrc, maskSrc: maskSrc, doc: doc,
						clipChain: chain + clipID + "|", maskChain: chain + maskID + "|"}
					o.clipSrc, o.maskSrc = clipSrc, maskSrc
					o.f.clip, o.f.mask = o.clipSrc != "", o.maskSrc != ""
					if o.f.mask {
						o.f.region = regionOf(tree, n)
						o.f.maskAlpha = maskType(tree, n) == "alpha"
					}
					if vis, ok := n.prop("visibility"); ok && (vis == "hidden" || vis == "collapse") {
						o.f.hidden = true
					}
					if b, ok := n.attrs[bboxAttr]; ok {
						if v, ok := numbers(b); ok && len(v) == 4 {
							o.f.bbox = &[4]float64{v[0], v[1], v[2], v[3]}
						}
					}
					if _, ok := n.attrs[viewAttr]; ok && !filter && maskSrc == "" && op == 1 && blend == "" && !isolate {
						o.f.open = strings.Contains(src[n.content:max(n.content, n.close)], "mix-blend-mode")
					}
					if groupElement[n.name] {
						o.inherit = inherited(n)
					}
					o.skip = true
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
			if o.f.opacity < 1 {
				// The group is faded as a whole, not each of its paths.
				tag = opacityAttrRe.ReplaceAllString(tag, "")
			}
			if groupElement[o.name] && nestedEffectRe.MatchString(src[o.tag:end]) {
				in := withoutEffects(tag) + src[o.tag:end]
				if n := strings.LastIndex(in, "</"); o.name == "svg" && n > 0 && strings.HasPrefix(tag, "<svg") {
					// Its viewBox maps it already, and would map the
					// layer again.
					in = "<g" + in[len("<svg"):n] + "</g>"
				}
				o.f.inner = "<g" + o.inherit + ">" + in + "</g>"
			}
			b.WriteString(src[last:o.start])
			b.WriteString("<g" + transform + ">")
			b.WriteString(marker(markerBase + 6*i))
			b.WriteString(tag)
			b.WriteString(src[o.tag:end])
			b.WriteString(marker(markerBase + 6*i + 1))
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

// inheritedProps are the properties that an element inherits.
var inheritedProps = []string{"fill", "fill-opacity", "fill-rule", "stroke", "stroke-width", "stroke-opacity",
	"stroke-linecap", "stroke-linejoin", "stroke-miterlimit", "stroke-dasharray", "stroke-dashoffset",
	"clip-rule", "color", "visibility", "font-family", "font-size", "font-weight", "font-style",
	"paint-order", "marker-start", "marker-mid", "marker-end"}

// inherited returns as attributes the properties that the ancestors of
// n give it, for it to be drawn on its own.
func inherited(n *xnode) string {
	var b strings.Builder
	for _, p := range inheritedProps {
		for e := n.parent; e != nil; e = e.parent {
			if v, ok := e.prop(p); ok && v != "" && v != "inherit" {
				b.WriteString(" " + p + `="` + html.EscapeString(v) + `"`)
				break
			}
		}
	}
	return b.String()
}

// withoutEffects returns the start tag of an element without the clip
// path, mask, filter, opacity and blend mode it has, as attributes or in
// its style.
func withoutEffects(tag string) string {
	tag = effectAttrRe.ReplaceAllString(tag, "")
	return effectPropRe.ReplaceAllString(tag, "$1")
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
// kind that the property prop of n refers to, "" when there is none, and
// whether it is in units of the bounding box. The content of a clip path
// counts only for its geometry, filled by its clip-rule.
func refContent(tree *xnode, src string, n *xnode, prop, kind, chain string) (string, bool, string) {
	v, ok := n.prop(prop)
	if !ok {
		return "", false, ""
	}
	id, ok := strings.CutPrefix(css.URL(v), "#")
	if !ok || strings.Contains(chain, "|"+id+"|") {
		return "", false, ""
	}
	r := tree.byID(id)
	if r == nil || r.name != kind || r.close <= r.content || r.close > len(src) {
		return "", false, ""
	}
	content := src[r.content:r.close]
	units := "maskContentUnits"
	if kind == "clipPath" {
		content = clipContent(r, src)
		units = "clipPathUnits"
		content = paintAttrRe.ReplaceAllString(content, "")
		content = clipRuleAttrRe.ReplaceAllString(content, " fill-rule=")
		// The clip-rule of the clip path, which its content inherits.
		if v, ok := r.prop("clip-rule"); ok && (v == "evenodd" || v == "nonzero") {
			content = `<g fill-rule="` + v + `">` + content + "</g>"
		}
	}
	bboxUnits := strings.TrimSpace(r.attrs[units]) == "objectBoundingBox"
	if v, ok := r.prop("clip-path"); ok && kind == "clipPath" && strings.HasPrefix(strings.TrimSpace(v), "url(") {
		// A clip path clipped by another one, whose bounding box is
		// that of the element clipped, filled in where it is drawn. The
		// other one is in the user space of the element, also when
		// this one is in units of its bounding box.
		_, transformed := r.attrs["transform"]
		box := ""
		if !transformed {
			box = ` ` + bboxAttr + `="@"`
		}
		content = `<g clip-path="` + html.EscapeString(v) + `"` + box + `>` + `<g transform="` + bboxFwd + `">` + content + "</g></g>"
		if bboxUnits && !transformed {
			content = `<g transform="` + bboxInv + `">` + content + "</g>"
		}
	}
	if t, ok := r.attrs["transform"]; ok && kind == "clipPath" {
		content = `<g transform="` + html.EscapeString(t) + `">` + content + "</g>"
	}
	if strings.TrimSpace(content) == "" {
		// An empty clip path or mask hides all: it is drawn with
		// nothing in it.
		content = "<g></g>"
	}
	return content, bboxUnits, id
}

// clipContent returns the content of the clipPath r in the markup src
// without the containers in it, which a clip path may not have: groups,
// but for those that a <use> or text was written as (see svgWriter.element).
func clipContent(r *xnode, src string) string {
	var b strings.Builder
	at := r.content
	for _, k := range r.kids {
		if k.start < at || k.end > r.close {
			continue
		}
		_, use := k.attrs["data-w4w-use"]
		_, text := k.attrs["data-w4w-text"]
		if svgContainers[k.name] && !(k.name == "g" && (use || text)) {
			b.WriteString(src[at:k.start])
			at = k.end
		}
	}
	b.WriteString(src[at:r.close])
	return b.String()
}

// svgContainers are the container elements, which a clip path may not
// have.
var svgContainers = map[string]bool{"g": true, "svg": true, "a": true, "switch": true}

// The placeholders of the transforms to and from the bounding box of
// an element, around the clip path of a clip path in its units.
const (
	bboxFwd = "@bbox"
	bboxInv = "@bbox-inverse"
)

// chainRe finds the clip paths and masks that a layer is drawn for, see
// filtered.
var chainRe = regexp.MustCompile(`\sdata-w4w-chain="([^"]*)"`)

// regionOf returns the region of the mask that n refers to.
func regionOf(tree *xnode, n *xnode) maskRegion {
	v, _ := n.prop("mask")
	id, _ := strings.CutPrefix(css.URL(v), "#")
	r := tree.byID(id)
	if r == nil {
		return maskRegion{}
	}
	reg := maskRegion{set: true, bbox: strings.TrimSpace(r.attrs["maskUnits"]) != "userSpaceOnUse", x: -0.1, y: -0.1, w: 1.2, h: 1.2}
	num := func(name string, def float64) float64 {
		v, ok := r.attrs[name]
		if !ok {
			if !reg.bbox {
				return math.NaN()
			}
			return def
		}
		v = strings.TrimSpace(v)
		if p, ok := strings.CutSuffix(v, "%"); ok {
			f, err := strconv.ParseFloat(p, 64)
			if err != nil {
				return def
			}
			if reg.bbox {
				return f / 100
			}
			return math.NaN()
		}
		f := length(v)
		return f
	}
	reg.x, reg.y, reg.w, reg.h = num("x", -0.1), num("y", -0.1), num("width", 1.2), num("height", 1.2)
	if math.IsNaN(reg.x + reg.y + reg.w + reg.h) {
		// Percentages of the viewport, and the defaults in user
		// units, are left out.
		return maskRegion{}
	}
	return reg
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
			} else if doc, id, ok := DataSVG(u); ok {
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

// DataSVG returns the markup of a data: URL of an SVG image, and the
// fragment of the URL.
func DataSVG(u string) (string, string, bool) {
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
// elements fe filtered. vw and vh are the size of the viewport in user
// units.
func drawFiltered(icon *oksvg.SvgIcon, img *image.RGBA, fe []*filtered, vw, vh float64, cur color.RGBA, below *[]Layer) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	main := rasterx.NewDasher(w, h, newScanner(w, h, img))
	paths := icon.SVGPaths
	for i := 0; i < len(paths); i++ {
		p := &paths[i]
		if im := imageOf(p); im != nil {
			im.draw(img, icon.Transform.Mult(pathMatrix(p)), cur)
			continue
		}
		k := markerOf(p)
		if k < 0 || k/6 >= len(fe) {
			p.DrawTransformed(main, 1, icon.Transform)
			continue
		}
		if k%6 != 0 {
			continue
		}
		// The paths of the element, and of its clip path and mask,
		// up to the marker of its end.
		f := fe[k/6]
		g := &filterGroup{f: f, space: pathMatrix(p)}
		part := &g.paths
		j := i + 1
		for ; j < len(paths); j++ {
			q := &paths[j]
			mk := markerOf(q)
			if mk < 0 || mk/6 != k/6 {
				*part = append(*part, q)
				continue
			}
			if mk%6 == 1 {
				break
			}
		}
		i = j
		if !f.open || f.inner == "" || f.hidden {
			g.drawOver(img, icon.Transform, vw, vh, cur, below)
			continue
		}
		var layers []Layer
		top := renderLayer(f.doc, f.inner, icon.Transform.Mult(g.space), w, h, cur, f.depth+1, "|", &layers)
		for _, l := range append(layers, Layer{RGBA: top}) {
			lf := *f
			lf.blend = l.Blend
			lg := &filterGroup{f: &lf, space: g.space, paths: g.paths, src: l.RGBA}
			lg.drawOver(img, icon.Transform, vw, vh, cur, below)
		}
	}
}

// A filterGroup is a filtered element as drawn: its paths, its user
// space, and the paths of its clip path and mask.
type filterGroup struct {
	f     *filtered
	space rasterx.Matrix2D
	paths []*oksvg.SvgPath
	src   *image.RGBA // the element as drawn before its effects, when known
}

// drawOver is draw, but an element that blends becomes a layer when below
// is not nil, and what is drawn so far in img the one before it, see
// RenderLayers.
func (g *filterGroup) drawOver(img *image.RGBA, t rasterx.Matrix2D, vw, vh float64, cur color.RGBA, below *[]Layer) {
	if g.f.blend == "" || below == nil || len(*below) >= 2*maxBlended {
		g.draw(img, t, vw, vh, cur)
		return
	}
	f := *g.f
	f.blend = ""
	top := image.NewRGBA(img.Rect)
	(&filterGroup{f: &f, space: g.space, paths: g.paths, src: g.src}).draw(top, t, vw, vh, cur)
	*below = append(*below, Layer{RGBA: &image.RGBA{Pix: slices.Clone(img.Pix), Stride: img.Stride, Rect: img.Rect}},
		Layer{RGBA: top, Blend: g.f.blend})
	clear(img.Pix)
}

// draw filters the element and draws it over img, through its clip path
// and mask, if any: the coverage of the one, the luminance of the
// other. t is the transform of the icon.
func (g *filterGroup) draw(img *image.RGBA, t rasterx.Matrix2D, vw, vh float64, cur color.RGBA) {
	// The bounding box in the user space of the element.
	inv := g.space.Invert()
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range g.paths {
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
	if g.f.bbox != nil {
		bbox = *g.f.bbox
	}
	dev := t.Mult(g.space)
	sp := Space{BBox: bbox, VW: vw, VH: vh, A: dev.A, D: dev.D, C: dev.E, F: dev.F,
		Color: css.Color{R: cur.R, G: cur.G, B: cur.B, A: 255}}
	// The filters work on their regions, beyond the image too, as far as
	// is reasonable.
	w, h := img.Rect.Dx(), img.Rect.Dy()
	limit := max(w, h, 256)
	var l, tp, r, b int
	for _, f := range g.f.filters {
		pr := sp.pixels(f.Region(sp))
		l, tp = max(l, min(limit, -pr.x0)), max(tp, min(limit, -pr.y0))
		r, b = max(r, min(limit, pr.x1-w)), max(b, min(limit, pr.y1-h))
	}
	if g.bounded() {
		// Without a filter, it is enough to draw where it is.
		if g.f.hidden {
			return
		}
		area := g.area(t).Intersect(image.Rect(0, 0, w, h))
		if area.Empty() {
			return
		}
		l, tp, r, b = -area.Min.X, -area.Min.Y, area.Max.X-w, area.Max.Y-h
	}
	pw, ph := w+l+r, h+tp+b
	moved := rasterx.Identity.Translate(float64(l), float64(tp)).Mult(t)
	sp.C, sp.F = sp.C+float64(l), sp.F+float64(tp)
	layer := func(paths []*oksvg.SvgPath) *image.RGBA {
		m := image.NewRGBA(image.Rect(0, 0, pw, ph))
		d := rasterx.NewDasher(pw, ph, newScanner(pw, ph, m))
		for _, p := range paths {
			if im := imageOf(p); im != nil {
				im.draw(m, moved.Mult(pathMatrix(p)), cur)
				continue
			}
			p.DrawTransformed(d, 1, moved)
		}
		return m
	}
	var src *image.RGBA
	if g.f.hidden {
		src = image.NewRGBA(image.Rect(0, 0, pw, ph))
	} else if g.src != nil {
		src = g.src // has no filters, so no margins
	} else if g.f.inner != "" {
		src = renderLayer(g.f.doc, g.f.inner, moved.Mult(g.space), pw, ph, cur, g.f.depth+1, "|", nil)
	} else {
		src = layer(g.paths)
	}
	px := make([]float32, pw*ph*4)
	for i, v := range src.Pix {
		px[i] = float32(v) / 255
	}
	tainted := false
	for _, f := range g.f.filters {
		sp.Tainted = tainted
		tainted = f.Apply(px, pw, ph, sp)
	}
	// The clip path and the mask are drawn on their own, in the user
	// space of the element or its bounding box.
	content := func(markup string, bboxUnits bool, chain string) *image.RGBA {
		m := moved.Mult(g.space)
		markup = strings.ReplaceAll(markup, bboxAttr+`="@"`, fmt.Sprintf(`%s="%g %g %g %g"`, bboxAttr, bbox[0], bbox[1], bbox[2], bbox[3]))
		fwd, inv := "", ""
		if bboxUnits && bbox[2] > 0 && bbox[3] > 0 {
			fwd = fmt.Sprintf("matrix(%g 0 0 %g %g %g)", bbox[2], bbox[3], bbox[0], bbox[1])
			inv = fmt.Sprintf("matrix(%g 0 0 %g %g %g)", 1/bbox[2], 1/bbox[3], -bbox[0]/bbox[2], -bbox[1]/bbox[3])
		}
		markup = strings.ReplaceAll(markup, `transform="`+bboxInv+`"`, `transform="`+inv+`"`)
		markup = strings.ReplaceAll(markup, `transform="`+bboxFwd+`"`, `transform="`+fwd+`"`)
		if bboxUnits {
			if bbox[2] <= 0 || bbox[3] <= 0 {
				return image.NewRGBA(image.Rect(0, 0, pw, ph))
			}
			sx, sy := bbox[2], bbox[3]
			if k := bboxScale(bbox[2], bbox[3], math.Sqrt(math.Abs(m.A*m.D-m.B*m.C))); k > 1 {
				if big, ok := scaleUnits(markup, k); ok {
					markup, sx, sy = big, sx/k, sy/k
				}
			}
			m = m.Mult(rasterx.Identity.Translate(bbox[0], bbox[1]).Scale(sx, sy))
		} else if k := math.Sqrt(math.Abs(m.A*m.D - m.B*m.C)); k >= 2 && k <= 1e6 {
			// Content in a user space scaled up, as that of a mask in
			// objectBoundingBox units, is as imprecise.
			if big, ok := scaleUnits(markup, k); ok {
				markup, m = big, m.Mult(rasterx.Identity.Scale(1/k, 1/k))
			}
		}
		return renderLayer(g.f.doc, markup, m, pw, ph, cur, g.f.depth+1, chain, nil)
	}
	var clip, mask *image.RGBA
	if g.f.clip {
		clip = content(`<g fill="black" stroke="none">`+g.f.clipSrc+"</g>", g.f.clipBBox, g.f.clipChain)
	}
	if g.f.mask {
		mask = content(g.f.maskSrc, g.f.maskBBox, g.f.maskChain)
		if reg := g.f.region; reg.set {
			x, y, rw, rh := reg.x, reg.y, reg.w, reg.h
			if reg.bbox {
				x, y, rw, rh = bbox[0]+x*bbox[2], bbox[1]+y*bbox[3], rw*bbox[2], rh*bbox[3]
			}
			// The region is a rectangle in the user space of the
			// element: what of the mask is outside it goes.
			m := moved.Mult(g.space)
			area := regionMask(pw, ph, m, x, y, rw, rh)
			for i := 3; i < len(mask.Pix); i += 4 {
				if area[i/4] == 0 {
					mask.Pix[i-3], mask.Pix[i-2], mask.Pix[i-1], mask.Pix[i] = 0, 0, 0, 0
				} else if area[i/4] < 1 {
					a := area[i/4]
					for c := 3; c >= 0; c-- {
						mask.Pix[i-c] = uint8(float32(mask.Pix[i-c]) * a)
					}
				}
			}
		}
	}
	for y := max(0, -tp); y < min(h, ph-tp); y++ {
		for x := max(0, -l); x < min(w, pw-l); x++ {
			i, j := (y*w+x)*4, ((y+tp)*pw+x+l)*4
			k := float32(g.f.opacity)
			if clip != nil {
				k *= float32(clip.Pix[j+3]) / 255
			}
			if mask != nil && g.f.maskAlpha {
				k *= float32(mask.Pix[j+3]) / 255
			} else if mask != nil {
				k *= (0.2125*float32(mask.Pix[j]) + 0.7154*float32(mask.Pix[j+1]) + 0.0721*float32(mask.Pix[j+2])) / 255
			}
			a := px[j+3] * k
			if a <= 0 {
				continue
			}
			if g.f.blend != "" {
				var src [4]float32
				for c := range 4 {
					src[c] = px[j+c] * k
				}
				blendPixel(img.Pix[i:i+4], src, g.f.blend)
				continue
			}
			for c := range 4 {
				v := float64(px[j+c]*k)*255 + float64(img.Pix[i+c])*float64(1-a)
				img.Pix[i+c] = uint8(max(0, min(255, math.Round(v))))
			}
		}
	}
}

// bounded tells whether the element is drawn within the area of its paths:
// no filter spreads it. Percentages in it are of the size of the layer that
// it is drawn in, which has to be that of the image then.
func (g *filterGroup) bounded() bool {
	return len(g.f.filters) == 0 && g.src == nil && !strings.Contains(g.f.inner, "filter") && !g.f.doc.percent
}

// area returns the pixels that the paths of the element can be in, with
// their strokes, for the transform t of the icon.
func (g *filterGroup) area(t rasterx.Matrix2D) image.Rectangle {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range g.paths {
		pad := 0.0
		if imageOf(p) == nil {
			if markerOf(p) >= 0 {
				continue
			}
			// A miter reaches further than half of the width, and the
			// corner of a square cap too.
			pad = p.LineWidth / 2 * max(2, min(p.MiterLimit, 1e6))
		}
		m := t.Mult(pathMatrix(p))
		eachPoint(p.Path, func(x, y float64) {
			x, y = m.Transform(x, y)
			x0, y0, x1, y1 = min(x0, x-pad), min(y0, y-pad), max(x1, x+pad), max(y1, y+pad)
		})
	}
	if !(x0 <= x1 && y0 <= y1) {
		return image.Rectangle{}
	}
	const far = 1 << 20
	at := func(v float64) int { return int(max(-far, min(far, v))) }
	return image.Rect(at(math.Floor(x0))-1, at(math.Floor(y0))-1, at(math.Ceil(x1))+1, at(math.Ceil(y1))+1)
}

// blendPixel blends the premultiplied colour s, in [0, 1], onto the
// pixel d with the blend mode mode, as Compositing and Blending Level 1
// has it: plus-lighter and plus-darker add up the colours or their
// complements, the other modes mix the blend function in where the
// backdrop is opaque.
func blendPixel(d []uint8, s [4]float32, mode string) {
	as, ab := float64(s[3]), float64(d[3])/255
	var cs, cb [3]float64
	for c := range 3 {
		if as > 0 {
			cs[c] = min(1, float64(s[c])/as)
		}
		if ab > 0 {
			cb[c] = min(1, float64(d[c])/255/ab)
		}
	}
	ao := as + ab*(1-as)
	var out [3]float64
	switch mode {
	case "plus-lighter":
		ao = min(1, as+ab)
		for c := range out {
			out[c] = min(ao, as*cs[c]+ab*cb[c])
		}
	case "plus-darker":
		ao = min(1, as+ab)
		for c := range out {
			out[c] = max(0, ao-(as-as*cs[c])-(ab-ab*cb[c]))
		}
	default:
		mix := Blend(mode, cb, cs)
		for c := range out {
			out[c] = as*((1-ab)*cs[c]+ab*mix[c]) + (1-as)*ab*cb[c]
		}
	}
	to8 := func(v float64) uint8 { return uint8(math.Round(max(0, min(1, v)) * 255)) }
	d[0], d[1], d[2], d[3] = to8(out[0]), to8(out[1]), to8(out[2]), to8(ao)
}

// maxLayers is how deep clip paths and masks are drawn in each other.
const maxLayers = 8

// renderLayer draws the markup of the content of a clip path or mask into
// a w by h layer, its user space mapped by m, with what it refers to of
// the document doc around it, not drawn. below is that of
// renderAffine.
func renderLayer(doc *document, markup string, m rasterx.Matrix2D, w, h int, cur color.RGBA, depth int, chain string, below *[]Layer) *image.RGBA {
	if depth > maxLayers || w <= 0 || h <= 0 {
		return image.NewRGBA(image.Rect(0, 0, max(w, 0), max(h, 0)))
	}
	num := func(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }
	src := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="` + strconv.Itoa(w) + `" height="` + strconv.Itoa(h) + `" data-w4w-chain="` + html.EscapeString(chain) + `">` +
		"<defs>" + doc.defs(markup) + "</defs>" +
		`<g transform="matrix(` + num(m.A) + " " + num(m.B) + " " + num(m.C) + " " + num(m.D) + " " + num(m.E) + " " + num(m.F) + `)">` + markup + "</g></svg>"
	img, err := renderAffine(src, float64(w), float64(h), image.Rect(0, 0, w, h), 1, cur, false, depth, nil, below)
	if err != nil {
		return image.NewRGBA(image.Rect(0, 0, w, h))
	}
	return img
}

// maskType returns the mask-type of the mask that n refers to.
func maskType(tree *xnode, n *xnode) string {
	v, _ := n.prop("mask")
	id, _ := strings.CutPrefix(css.URL(v), "#")
	if r := tree.byID(id); r != nil {
		t, _ := r.prop("mask-type")
		return strings.ToLower(t)
	}
	return ""
}

// regionMask returns the coverage of each pixel of a w by h layer by the
// rectangle x, y, rw, rh in a user space that t maps to the layer.
func regionMask(w, h int, t rasterx.Matrix2D, x, y, rw, rh float64) []float32 {
	var pts [][2]float32
	for _, p := range [][2]float64{{x, y}, {x + rw, y}, {x + rw, y + rh}, {x, y + rh}} {
		px, py := t.Transform(p[0], p[1])
		pts = append(pts, [2]float32{float32(px), float32(py)})
	}
	return Coverage([][][2]float32{pts}, w, h, false)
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
