package engine

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/maussoft/web4win/internal/svg"
	xhtml "golang.org/x/net/html"
)

// The renderer draws no patterns: a shape filled or stroked with one is
// drawn without it, and the tiles of the pattern are written around it,
// masked with the fill or the stroke of the shape.

// svgPattern is a pattern element with what it inherits from those its
// href refers to.
type svgPattern struct {
	attr    map[string]string
	content *xhtml.Node // the pattern whose children are drawn, nil for none
}

// svgPatternAttrs are the attributes of a pattern that one refers to
// gives it, when it does not have them itself.
var svgPatternAttrs = []string{"x", "y", "width", "height", "patternUnits", "patternContentUnits", "patternTransform",
	"viewBox", "preserveAspectRatio"}

// svgPatternRef is a pattern element, in the document ext at url, nil
// and "" for the page.
type svgPatternRef struct {
	n, ext *xhtml.Node
	url    string
}

// inDoc runs f with the document of the pattern p as the one whose
// elements are written.
func (w *svgWriter) inDoc(p svgPatternRef, f func()) {
	oldExt, oldURL := w.ext, w.extURL
	w.ext, w.extURL = p.ext, p.url
	f()
	w.ext, w.extURL = oldExt, oldURL
}

// pattern returns the pattern p with what it inherits.
func (w *svgWriter) pattern(p svgPatternRef) (out svgPattern) {
	w.inDoc(p, func() { out = w.patternIn(p.n) })
	return out
}

// patternIn returns the pattern p of the document written with what it
// inherits.
func (w *svgWriter) patternIn(p *xhtml.Node) svgPattern {
	out := svgPattern{attr: map[string]string{}}
	seen := map[*xhtml.Node]bool{}
	for n := p; n != nil && !seen[n] && n.Namespace == "svg" && n.Data == "pattern"; {
		seen[n] = true
		for _, k := range svgPatternAttrs {
			if _, ok := out.attr[k]; ok {
				continue
			}
			// An empty value is not given.
			if v := strings.TrimSpace(attrOf(n, k)); v != "" {
				out.attr[k] = v
			}
		}
		if out.content == nil {
			for k := n.FirstChild; k != nil; k = k.NextSibling {
				if k.Type == xhtml.ElementNode {
					out.content = n
					break
				}
			}
		}
		href := strings.TrimSpace(attrOf(n, "href"))
		if href == "" {
			href = strings.TrimSpace(attrOf(n, "xlink:href"))
		}
		id, ok := strings.CutPrefix(href, "#")
		if !ok {
			break
		}
		n = elementByID(w.root(), id)
		// One in text is not rendered, and gives nothing.
		for a := n; a != nil; a = a.Parent {
			if a.Namespace == "svg" && a.Data == "text" {
				n = nil
				break
			}
		}
	}
	return out
}

// drawable tells that the pattern draws anything: it has content, a size,
// and a transform with an inverse. Else the fallback is drawn, as for a
// gradient that cannot be drawn.
func (p svgPattern) drawable() bool {
	if p.content == nil || svgFraction(p.attr["width"]) <= 0 || svgFraction(p.attr["height"]) <= 0 {
		return false
	}
	if t := p.attr["patternTransform"]; t != "" {
		if det, ok := svg.TransformDet(t); !ok || math.Abs(det) < 1e-12 {
			return false
		}
	}
	return true
}

// patternPaints writes the tiles of the patterns that fill and stroke the
// shape c, of attributes attrs, before it, and returns its attributes
// without them, and what writes the tiles of the stroke after it.
func (w *svgWriter) patternPaints(c *xhtml.Node, attrs [][2]string, env svgEnv) ([][2]string, func()) {
	x, y, bw, bh, ok := svgBBox(c.Data, attrs)
	if !ok && c.Data != "path" && c.Data != "polyline" && c.Data != "polygon" {
		return attrs, func() {}
	}
	if !ok {
		var d string
		switch c.Data {
		case "path":
			d = getAttrOf(attrs, "d")
		case "polyline", "polygon":
			d = "M" + getAttrOf(attrs, "points")
		}
		vs := svg.Vertices(d)
		if len(vs) == 0 {
			return attrs, func() {}
		}
		x0, y0, x1, y1 := vs[0].X, vs[0].Y, vs[0].X, vs[0].Y
		for _, v := range vs {
			x0, y0, x1, y1 = min(x0, v.X), min(y0, v.Y), max(x1, v.X), max(y1, v.Y)
		}
		x, y, bw, bh = x0, y0, x1-x0, y1-y0
	}
	bbox := [4]float64{x, y, bw, bh}
	sw := 1.0
	if v := getAttrOf(attrs, "stroke-width"); v != "" {
		sw = svgNum(v)
	} else if env.stroke != "" {
		if f, ok := svgUserLength(env.stroke, env.fs); ok {
			sw = f
		}
	}
	// The group around the shape and its tiles has what applies to
	// them together, as the shape would.
	var outer [][2]string
	effects := false
	for _, k := range []string{"transform", "opacity", "clip-path", "mask", "filter"} {
		if v := strings.TrimSpace(getAttrOf(attrs, k)); v != "" && v != "none" {
			outer = append(outer, [2]string{k, v})
			effects = effects || k != "transform"
		}
	}
	if effects {
		outer = append(outer, [2]string{"data-w4w-bbox", fmt.Sprintf("%s %s %s %s", numStr(x), numStr(y), numStr(bw), numStr(bh))})
	}
	var keep [][2]string
	for _, a := range attrs {
		if !slices.ContainsFunc(outer, func(o [2]string) bool { return o[0] == a[0] }) {
			keep = append(keep, a)
		}
	}
	attrs = keep
	if outer != nil {
		w.open("g", outer)
	}
	tiles := func(i int) {
		p := env.patterns[i]
		if p.n == nil {
			return
		}
		op := getAttrOf(attrs, [2]string{"fill-opacity", "stroke-opacity"}[i])
		box := bbox
		if b := env.patBoxes[i]; b != nil {
			box = *b
		}
		pat := w.pattern(p)
		w.inDoc(p, func() { w.tiles(c, attrs, pat, box, bbox, i == 1, sw, op) })
	}
	if env.patterns[0].n != nil {
		tiles(0)
		attrs = setAttr(attrs, "fill", "none")
	}
	if env.patterns[1].n != nil {
		attrs = setAttr(attrs, "stroke", "none")
	}
	return attrs, func() {
		tiles(1)
		if outer != nil {
			w.b.WriteString("</g>")
		}
	}
}

// svgGeometry are the attributes of the geometry of shapes.
var svgGeometry = map[string]bool{"d": true, "x": true, "y": true, "width": true, "height": true, "rx": true, "ry": true,
	"cx": true, "cy": true, "r": true, "x1": true, "y1": true, "x2": true, "y2": true, "points": true}

// svgStrokeAttrs are the attributes of how a shape is stroked.
var svgStrokeAttrs = map[string]bool{"stroke-width": true, "stroke-linecap": true, "stroke-linejoin": true,
	"stroke-miterlimit": true, "stroke-dasharray": true, "stroke-dashoffset": true}

// tiles writes the tiles of the pattern p for the bounding box bbox over
// the shape c, of attributes attrs and bounding box area, masked with its
// fill, or with its stroke of width sw, and faded by the opacity op of
// that.
func (w *svgWriter) tiles(c *xhtml.Node, attrs [][2]string, p svgPattern, bbox, area [4]float64, stroke bool, sw float64, op string) {
	if p.content == nil || w.seen[p.content] {
		return
	}
	bboxUnits := p.attr["patternUnits"] != "userSpaceOnUse"
	length := func(k string, base, bboxBase, def float64) float64 {
		v, ok := p.attr[k]
		if !ok {
			return def
		}
		if bboxUnits {
			return svgFraction(v) * bboxBase
		}
		if f, ok := strings.CutSuffix(v, "%"); ok {
			return svgNum(f) / 100 * base
		}
		if f, ok := svgUserLength(v, 16); ok {
			return f
		}
		return def
	}
	tx := length("x", w.vp[0], bbox[2], 0)
	ty := length("y", w.vp[1], bbox[3], 0)
	tw := length("width", w.vp[0], bbox[2], 0)
	th := length("height", w.vp[1], bbox[3], 0)
	if bboxUnits {
		tx, ty = tx+bbox[0], ty+bbox[1]
	}
	if tw <= 0 || th <= 0 || math.IsNaN(tw+th+tx+ty) {
		return
	}
	// The transform of the content in the tile.
	content := ""
	if vb := strings.Fields(strings.ReplaceAll(p.attr["viewBox"], ",", " ")); len(vb) == 4 {
		var v [4]float64
		for i := range v {
			v[i] = svgNum(vb[i])
		}
		if v[2] <= 0 || v[3] <= 0 {
			return
		}
		sx, sy := tw/v[2], th/v[3]
		ox, oy := 0.0, 0.0
		if ax, ay, slice := svgAspect(p.attr["preserveAspectRatio"]); ax >= 0 {
			s := min(sx, sy)
			if slice {
				s = max(sx, sy)
			}
			sx, sy = s, s
			ox, oy = (tw-v[2]*s)*ax, (th-v[3]*s)*ay
		}
		content = fmt.Sprintf("translate(%s %s) scale(%s %s) translate(%s %s)", numStr(ox), numStr(oy), numStr(sx), numStr(sy), numStr(-v[0]), numStr(-v[1]))
	} else if p.attr["patternContentUnits"] == "objectBoundingBox" {
		if bbox[2] <= 0 || bbox[3] <= 0 {
			return
		}
		content = fmt.Sprintf("scale(%s %s)", numStr(bbox[2]), numStr(bbox[3]))
	}
	pt := identity
	if t := p.attr["patternTransform"]; t != "" {
		m, ok := svg.TransformMatrix(t)
		if !ok {
			return
		}
		pt = affine(m)
	}
	inv, ok := pt.invert()
	if !ok {
		return
	}
	// The tiles over the box of the shape, with its stroke, in the
	// space of the pattern.
	pad := 0.0
	if stroke {
		pad = sw * 4
	}
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, q := range [4][2]float64{{area[0] - pad, area[1] - pad}, {area[0] + area[2] + pad, area[1] - pad},
		{area[0] - pad, area[1] + area[3] + pad}, {area[0] + area[2] + pad, area[1] + area[3] + pad}} {
		px, py := inv.apply(q[0], q[1])
		x0, y0, x1, y1 = min(x0, px), min(y0, py), max(x1, px), max(y1, py)
	}
	i0, i1 := math.Floor((x0-tx)/tw), math.Ceil((x1-tx)/tw)
	j0, j1 := math.Floor((y0-ty)/th), math.Ceil((y1-ty)/th)
	if (i1-i0)*(j1-j0) > 4096 {
		return
	}
	// The mask of the fill or the stroke.
	w.ids++
	mask := fmt.Sprintf("w4w-pattern-mask-%d", w.ids)
	fmt.Fprintf(&w.b, `<mask id="%s" maskUnits="userSpaceOnUse" x="%s" y="%s" width="%s" height="%s">`, mask,
		numStr(area[0]-pad-1), numStr(area[1]-pad-1), numStr(area[2]+2*pad+2), numStr(area[3]+2*pad+2))
	var shape [][2]string
	for _, a := range attrs {
		if svgGeometry[a[0]] || a[0] == "fill-rule" || stroke && svgStrokeAttrs[a[0]] {
			shape = append(shape, a)
		}
	}
	if stroke {
		shape = append(shape, [2]string{"fill", "none"}, [2]string{"stroke", "white"})
		if getAttrOf(shape, "stroke-width") == "" {
			shape = append(shape, [2]string{"stroke-width", numStr(sw)})
		}
	} else {
		shape = append(shape, [2]string{"fill", "white"}, [2]string{"stroke", "none"})
	}
	if op != "" {
		// The opacity of the fill or stroke is that of the mask.
		shape = append(shape, [2]string{[2]string{"fill-opacity", "stroke-opacity"}[b2i(stroke)], op})
	}
	w.open(c.Data, shape)
	w.b.WriteString("</" + c.Data + "></mask>")
	// The content of a tile, clipped to it unless its overflow is
	// visible.
	clip := ""
	if ov := strings.ToLower(strings.TrimSpace(attrOf(p.content, "overflow"))); ov != "visible" && ov != "auto" {
		w.ids++
		clip = fmt.Sprintf("w4w-pattern-tile-%d", w.ids)
		fmt.Fprintf(&w.b, `<clipPath id="%s"><rect width="%s" height="%s"/></clipPath>`, clip, numStr(tw), numStr(th))
	}
	env, inherited := w.ancestorEnv(p.content)
	props, kenv := w.props(p.content, env)
	var g [][2]string
	for i := 0; i < len(svgInheritedPaint); i += 2 {
		g = append(g, [2]string{svgInheritedPaint[i], inherited[svgInheritedPaint[i]]})
	}
	for _, a := range w.attrs(p.content, props, env, false) {
		switch a[0] {
		case "x", "y", "width", "height", "patternUnits", "patternContentUnits", "patternTransform", "viewBox",
			"preserveAspectRatio", "href", "xlink:href", "id", "transform", "overflow", "display", "clip-path", "mask",
			"filter", "opacity":
			continue
		}
		g = setAttr(g, a[0], a[1])
	}
	if content != "" {
		g = append(g, [2]string{"transform", content})
	}
	old := w.b.Len()
	w.seen[p.content] = true
	w.open("g", g)
	w.children(p.content, kenv)
	w.b.WriteString("</g>")
	delete(w.seen, p.content)
	all := w.b.String()
	tile := all[old:]
	w.b.Reset()
	w.b.WriteString(all[:old])
	w.open("g", [][2]string{{"mask", "url(#" + mask + ")"}})
	for j := j0; j < j1; j++ {
		for i := i0; i < i1; i++ {
			at := pt.then(translation2D(tx+i*tw, ty+j*th))
			fmt.Fprintf(&w.b, `<g transform="matrix(%s %s %s %s %s %s)">`, numStr(at[0]), numStr(at[1]), numStr(at[2]), numStr(at[3]), numStr(at[4]), numStr(at[5]))
			if clip != "" {
				fmt.Fprintf(&w.b, `<g clip-path="url(#%s)">`, clip)
			}
			w.b.WriteString(tile)
			if clip != "" {
				w.b.WriteString("</g>")
			}
			w.b.WriteString("</g>")
		}
	}
	w.b.WriteString("</g>")
}
