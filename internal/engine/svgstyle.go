package engine

import (
	"fmt"
	"html"
	"maps"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
	xhtml "golang.org/x/net/html"
)

// The SVG renderer reads the attributes of the markup only. Before an
// inline <svg> is drawn its content is written out again with the style
// sheets of the document applied: the properties that the cascade gives
// each element become its attributes, <use> is replaced by what it refers
// to, and nested viewports become groups.

// svgCSSProps are the properties written out as attributes, besides those
// of svgProps.
var svgCSSProps = []string{"opacity", "display", "visibility", "transform", "clip-path", "mask", "filter", "mix-blend-mode", "isolation",
	"width", "height", "font-size", "font-family", "font-weight", "font-style", "overflow", "color"}

// svgWriter writes the markup of an inline <svg> element.
type svgWriter struct {
	d     *Document
	fonts FontSource // of SVG text; nil draws none
	clip  bool       // in a clip path, where only the shapes of text count
	b     strings.Builder
	buf   []*compiledRule
	seen  map[*xhtml.Node]bool
	// The copies of elements that a <use> draws, see shadowed.
	shadows map[*xhtml.Node]*xhtml.Node
	ids     int
	vp      [2]float64 // the size of the viewport, in user units
	st      *Style     // the style of the root, which lengths of CSS are in
	// The properties of SVG that the root inherits, until it is written.
	inherited map[string]string
	unitsOf   *css.Units             // the units of st, once asked for
	fr        float64                // the focal radius of the gradient written, as a fraction of its radius
	defs      strings.Builder        // elements of other files that are referred to
	defIDs    map[*xhtml.Node]string // the ids of those
	// The document of the elements written, when it is an SVG file that a
	// <use> refers to, and its URL; nil and "" for the page.
	ext    *xhtml.Node
	extURL string
	// The element in ext that the page refers to, its :target.
	extTarget *xhtml.Node
	// pending tells that the markup refers to a file not loaded yet.
	pending bool
	anc     *ancestorFilter // of the element whose properties are found
	// For the HTML content of a foreignObject: the elements being
	// written, from the root, the size of the viewport in CSS pixels, how
	// many device pixels one is, how many were drawn, and the links in
	// them, in CSS pixels of the viewport.
	path     []*xhtml.Node
	size     [2]float64
	zoom     float64
	foreigns int
	links    []Link
}

// root returns the root of the document whose elements are written, in
// which their references are looked up.
func (w *svgWriter) root() *xhtml.Node {
	if w.ext != nil {
		return w.ext
	}
	return w.d.Root
}

// base returns the base URL of the references of the elements written.
func (w *svgWriter) base() string {
	if w.ext != nil {
		return w.extURL
	}
	return w.d.baseURL
}

// resolve returns the URL href of an image relative to base.
func (w *svgWriter) resolve(href string) string {
	if w.ext == nil || strings.HasPrefix(strings.ToLower(href), "data:") {
		return href
	}
	return resolveURL(w.extURL, href)
}

// rules returns the style rules for the elements written.
func (w *svgWriter) rules() *ruleIndex {
	if w.ext != nil {
		return w.d.svgRules(w.ext, w.extTarget)
	}
	return w.d.index
}

// enter marks that the content of c is being written, until the function
// it returns is called.
func (w *svgWriter) enter(c *xhtml.Node) func() {
	w.seen[c] = true
	w.path = append(w.path, c)
	return func() {
		delete(w.seen, c)
		w.path = w.path[:len(w.path)-1]
	}
}

// svgEnv is what an element inherits from its parent.
type svgEnv struct {
	color css.Color
	vars  map[string]string
	fs    float64 // the font size in pixels
	miter string  // the stroke-miterlimit
	// The inherited markers (start, mid and end) and stroke width.
	markers [3]string
	stroke  string // the stroke-width
	// The order of the fill, the stroke and the markers.
	paintOrder string
	// The fill and stroke, and those of the context element (the shape
	// of a marker, the <use> of its content) for context-fill and
	// context-stroke.
	fill, strokePaint  string
	opacities          [2]string // the inherited fill-opacity and stroke-opacity
	ctxFill, ctxStroke string
	text               svgTextEnv
	hidden             bool // visibility: hidden or collapse
	// The inherited fill and stroke when they use currentColor, which is
	// the color of each element that inherits them; "" otherwise.
	curPaint [2]string
	// The patterns of the fill and stroke, see pattern, and the
	// bounding boxes they are for when they are of the context element
	// (nil for the element's own); those of the context element.
	patterns    [2]svgPatternRef
	patBoxes    [2]*[4]float64
	ctxPatterns [2]svgPatternRef
	ctxBox      *[4]float64
	// The transforms from the user space to the viewport of the root,
	// in CSS pixels, for what does not scale with them.
	ctm string
}

// svgShapes are the elements that are drawn as one path.
var svgShapes = map[string]bool{"path": true, "rect": true, "circle": true, "ellipse": true, "line": true, "polyline": true, "polygon": true}

// svgMarkup returns the markup of the inline <svg> element n, of style
// st, drawn at vw by vh CSS pixels of zoom device pixels, the links in
// HTML content in it, in CSS pixels, and whether it refers to a file not
// loaded yet.
func (d *Document) svgMarkup(n *xhtml.Node, st *Style, vw, vh, zoom float64, fonts FontSource) (string, []Link, bool) {
	w := &svgWriter{d: d, fonts: fonts, seen: map[*xhtml.Node]bool{}, vp: [2]float64{vw, vh}, st: st, size: [2]float64{vw, vh}, zoom: zoom}
	env := svgEnv{color: css.Color{A: 255}, fs: 16}
	if vb := strings.Fields(strings.ReplaceAll(attrOf(n, "viewBox"), ",", " ")); len(vb) == 4 {
		w.vp = [2]float64{svgNum(vb[2]), svgNum(vb[3])}
		if w.vp[0] > 0 && w.vp[1] > 0 {
			sx, sy := vw/w.vp[0], vh/w.vp[1]
			ox, oy := 0.0, 0.0
			if ax, ay, slice := svgAspect(attrOf(n, "preserveAspectRatio")); ax >= 0 {
				sx = min(sx, sy)
				if slice {
					sx = max(vw/w.vp[0], sy)
				}
				sy = sx
				ox, oy = (vw-w.vp[0]*sx)*ax, (vh-w.vp[1]*sy)*ay
			}
			env.ctm = fmt.Sprintf("translate(%s %s) scale(%s %s) translate(%s %s)", numStr(ox), numStr(oy), numStr(sx), numStr(sy), numStr(-svgNum(vb[0])), numStr(-svgNum(vb[1])))
		}
	}
	if st != nil {
		w.inherited = st.svg
		env.color, env.vars, env.fs = st.Color, st.Vars, st.FontSize/max(st.scale, 1e-9)
		env.hidden = st.Visibility == "hidden" || st.Visibility == "collapse"
	}
	w.element(n, env, true, nil)
	out := w.b.String()
	if w.defs.Len() > 0 {
		// After the start tag of the root.
		if i := strings.IndexByte(out, '>'); i >= 0 {
			out = out[:i+1] + "<defs>" + w.defs.String() + "</defs>" + out[i+1:]
		}
	}
	out = w.withOuterDefs(out, env)
	return out, w.links, w.pending
}

// svgURLRef matches the references of paint servers, filters, clip paths
// and masks.
var svgURLRef = regexp.MustCompile(`url\(\s*["']?#([^)"'\s]+)["']?\s*\)`)

// svgOuterDefs are the elements that content of an inline <svg> may refer
// to in another <svg> of the document.
var svgOuterDefs = map[string]bool{"filter": true, "linearGradient": true, "radialGradient": true, "pattern": true, "clipPath": true, "mask": true, "marker": true}

// withOuterDefs adds to the markup src of an inline <svg> the elements
// outside it that it refers to: an id is of the whole document, so a
// filter or gradient of one <svg> applies in another one.
func (w *svgWriter) withOuterDefs(src string, env svgEnv) string {
	end := strings.LastIndex(src, "</svg>")
	if end < 0 {
		return src
	}
	var defs strings.Builder
	src = w.externalRefs(src, env, &defs)
	end = strings.LastIndex(src, "</svg>")
	have := map[string]bool{}
	for _, m := range svgIDAttr.FindAllStringSubmatch(src, -1) {
		have[html.UnescapeString(m[1])] = true
	}
	todo := src
	for range 16 {
		var found []*xhtml.Node
		for _, m := range svgURLRef.FindAllStringSubmatch(todo, -1) {
			id := html.UnescapeString(m[1])
			if have[id] {
				continue
			}
			have[id] = true
			if ref := elementByID(w.d.Root, id); ref != nil && ref.Namespace == "svg" && svgOuterDefs[ref.Data] {
				found = append(found, ref)
			}
		}
		if len(found) == 0 {
			break
		}
		w.b.Reset()
		for _, ref := range found {
			w.element(ref, env, false, nil)
		}
		todo = w.b.String()
		for _, m := range svgIDAttr.FindAllStringSubmatch(todo, -1) {
			have[html.UnescapeString(m[1])] = true
		}
		defs.WriteString(todo)
	}
	if defs.Len() == 0 {
		return src
	}
	return src[:end] + "<defs>" + defs.String() + "</defs>" + src[end:]
}

// svgExternalRef matches references to elements in other files.
var svgExternalRef = regexp.MustCompile(`url\(\s*(?:&#34;|&#39;|["'])?([^)"'&#\s][^)"'\s]*?#[^)"'&\s]+)(?:&#34;|&#39;|["'])?\s*\)`)

// externalRefs writes the elements in SVG files that src refers to into
// defs, with ids of their own, and returns src referring to those. A
// file that is not loaded yet is asked for, and the reference left.
func (w *svgWriter) externalRefs(src string, env svgEnv, defs *strings.Builder) string {
	done := map[string]string{}
	return svgExternalRef.ReplaceAllStringFunc(src, func(m string) string {
		u := html.UnescapeString(svgExternalRef.FindStringSubmatch(m)[1])
		if id, ok := done[u]; ok {
			return "url(#" + id + ")"
		}
		full := resolveURL(w.d.baseURL, u)
		i := strings.IndexByte(full, '#')
		if i < 0 {
			return m
		}
		var ref *xhtml.Node
		if img := w.d.Images[full[:i]]; img != nil {
			if si, ok := img.(*svg.Image); ok && si.Src != "" {
				ref = elementByID(w.d.svgTree(si.Src), full[i+1:])
			}
		} else if !w.d.failed[full[:i]] {
			w.d.wantImage(full[:i])
			w.pending = true
		}
		if ref == nil || ref.Namespace != "svg" || !svgOuterDefs[ref.Data] {
			return m
		}
		w.ids++
		id := fmt.Sprintf("w4w-ext-%d", w.ids)
		old := w.b.Len()
		w.element(ref, env, false, nil)
		el := w.b.String()[old:]
		w.b.Reset()
		el = svgIDAttr.ReplaceAllString(el, "")
		if j := strings.IndexAny(el, " />"); j > 0 {
			el = el[:j] + ` id="` + id + `"` + el[j:]
		}
		defs.WriteString(el)
		done[u] = id
		return "url(#" + id + ")"
	})
}

// svgIDAttr matches the id attributes of markup.
var svgIDAttr = regexp.MustCompile(`\sid="([^"]*)"`)

// props returns the properties that the cascade gives the element c, by
// name, and its environment for its children.
func (w *svgWriter) props(c *xhtml.Node, env svgEnv) (map[string]string, svgEnv) {
	props := map[string]string{}
	if w.inherited != nil {
		// The root inherits from the elements around it.
		maps.Copy(props, w.inherited)
		w.inherited = nil
	}
	index := w.rules()
	if index == nil {
		return props, env
	}
	if w.anc == nil {
		w.anc = &ancestorFilter{}
	}
	w.anc.at(c)
	w.buf = index.matchIn(c, w.buf, w.anc)
	var inl []css.Decl
	if sa, ok := getAttr(c, "style"); ok && sa != "" {
		inl = css.ParseInline(sa)
	}
	ds := declsFor(w.buf, inl, nil, "", w.base())
	ds = w.d.animateSVG(ds, env.vars, index, func(p string) string {
		v := ""
		for _, m := range ds {
			if m.d.Prop == p && (m.r == nil || !m.r.ua) {
				v, _ = resolveVars(m.d.Value, env.vars, 0)
			}
		}
		if v == "" {
			v, _ = getAttr(c, p)
		}
		if v != "" {
			return strings.TrimSpace(v)
		}
		switch p {
		case "font-size":
			return numStr(env.fs) + "px"
		case "color":
			return svgColorString(env.color)
		case "fill":
			return "black"
		case "transform", "clip-path", "filter", "mask":
			return "none"
		case "opacity", "fill-opacity", "stroke-opacity", "stop-opacity", "flood-opacity", "stroke-width":
			return "1"
		}
		return ""
	})
	vars := env.vars
	copied := false
	for _, m := range ds {
		if m.r != nil && m.r.ua {
			continue
		}
		p := m.d.Prop
		if strings.HasPrefix(p, "--") {
			if !copied {
				vars = make(map[string]string, len(env.vars)+1)
				for k, v := range env.vars {
					vars[k] = v
				}
				copied = true
			}
			vars[p] = m.d.Value
			continue
		}
		if p == "font" {
			// The shorthand resets what came before it.
			maps.DeleteFunc(props, func(l, _ string) bool {
				return l == "line-height" || strings.HasPrefix(l, "font-") && !strings.HasPrefix(l, "font-synthesis")
			})
		}
		props[p] = strings.TrimSpace(m.d.Value)
	}
	if an := svgAnimations(c); an != nil {
		for p, v := range an.vals {
			if _, ok := svgProps[p]; ok || slices.Contains(svgCSSProps, p) {
				if p == "d" {
					v = `path("` + v + `")`
				}
				if p != "transform" {
					props[p] = v
				}
			}
		}
	}
	env.vars = vars
	for p, v := range props {
		if strings.Contains(v, "var(") {
			r, ok := resolveVars(v, vars, 0)
			if !ok {
				delete(props, p)
				continue
			}
			props[p] = strings.TrimSpace(r)
		}
	}
	if v, ok := props["font"]; ok && props["font-size"] == "" {
		parent := &Style{FontFamily: []string{"serif"}, FontWeight: 400, FontSize: env.fs, scale: 1}
		st := parent.inherit()
		st.scale, st.FontSize = 1, -1
		if st.set("font", v, parent, w.base()); st.FontSize >= 0 {
			props["font-size"] = numStr(st.FontSize) + "px"
		}
	}
	for _, a := range c.Attr {
		// So may presentation attributes have them, whose values then
		// are CSS: a length needs a unit, but in quirks mode.
		k := attrName(a)
		if _, ok := props[k]; ok || !strings.Contains(a.Val, "var(") || svgProps[k] == nil && !slices.Contains(svgCSSProps, k) {
			continue
		}
		v, ok := resolveVars(a.Val, vars, 0)
		if v = strings.TrimSpace(v); !ok || svgLengthAttrs[k] && k != "stroke-width" && k != "stroke-dashoffset" && !w.d.Quirks() && !svgLength(v, true) {
			continue
		}
		props[k] = v
	}
	vis, ok := props["visibility"]
	if !ok {
		vis = attrOf(c, "visibility")
	}
	switch strings.ToLower(strings.TrimSpace(vis)) {
	case "hidden", "collapse":
		env.hidden = true
	case "visible":
		env.hidden = false
	}
	env.color = svgOwnColor(c, props, env.color)
	for i, p := range [2]string{"fill", "stroke"} {
		v, ok := props[p]
		if !ok {
			v, ok = getAttr(c, p)
		}
		lv := strings.ToLower(strings.TrimSpace(v))
		switch {
		case !ok || lv == "inherit" || lv == "unset" || lv == "":
			continue
		case strings.Contains(lv, "currentcolor"):
			env.curPaint[i] = v
		default:
			env.curPaint[i] = ""
		}
		env.patterns[i], env.patBoxes[i] = svgPatternRef{}, nil
		switch lv {
		case "context-fill":
			env.patterns[i], env.patBoxes[i] = env.ctxPatterns[0], env.ctxBox
		case "context-stroke":
			env.patterns[i], env.patBoxes[i] = env.ctxPatterns[1], env.ctxBox
		}
		if strings.HasPrefix(lv, "url(") {
			u := strings.TrimSpace(v)
			if j := strings.IndexByte(u, ')'); j >= 0 {
				u = u[:j+1]
			}
			if ref, ext, extURL := w.useRef(css.URL(u)); ref != nil && ref.Namespace == "svg" && ref.Data == "pattern" {
				r := svgPatternRef{ref, ext, extURL}
				if w.pattern(r).drawable() {
					env.patterns[i] = r
				}
			}
		}
	}
	if v, ok := props["font-size"]; ok {
		v = w.viewportLength("font-size", v, env.fs)
		if f, ok := svgUserLength(v, env.fs); ok && !strings.HasSuffix(v, "%") {
			env.fs = f
		} else if p, ok := strings.CutSuffix(v, "%"); ok {
			if f, err := strconv.ParseFloat(p, 64); err == nil {
				env.fs *= f / 100
			}
		}
	}
	return props, env
}

// svgOwnColor returns the color of c, of properties props, that inherits
// the color inherited.
func svgOwnColor(c *xhtml.Node, props map[string]string, inherited css.Color) css.Color {
	// The color presentation attribute is below every rule.
	v, ok := props["color"]
	if !ok {
		v, ok = getAttr(c, "color")
	}
	if ok {
		if col, cur, ok := css.ParseColor(strings.TrimSpace(v)); ok && !cur {
			return col
		}
	}
	return inherited
}

// ownFontSize returns the font size of c, of properties props, whose
// parent has parent.
func (w *svgWriter) ownFontSize(c *xhtml.Node, props map[string]string, parent float64) float64 {
	v, ok := props["font-size"]
	if !ok {
		v = attrOf(c, "font-size")
	}
	v = w.viewportLength("font-size", v, parent)
	if p, ok := strings.CutSuffix(v, "%"); ok {
		if f, err := strconv.ParseFloat(p, 64); err == nil && f >= 0 {
			return parent * f / 100
		}
	} else if f, ok := svgUserLength(v, parent); ok && f >= 0 {
		return f
	}
	return parent
}

// units returns the sizes of the units of lengths in user units, for a
// font size of fs: an inline <svg> is in a page, whose viewport and root
// font its lengths are in, and its text has the font of the <svg>.
func (w *svgWriter) units(fs float64) css.Units {
	if w.st == nil || w.st.scale <= 0 || w.st.FontSize <= 0 {
		return css.Units{Em: fs, Rem: 16, Ex: fs / 2, VW: w.size[0], VH: w.size[1], Scale: 1}
	}
	if w.unitsOf == nil {
		u := w.st.units()
		w.unitsOf = &u
	}
	u, k, f := *w.unitsOf, 1/w.st.scale, fs/w.st.FontSize
	u.Scale, u.Em = 1, fs
	for _, p := range []*float64{&u.Ex, &u.Ch, &u.Ic, &u.Cap, &u.Lh} {
		*p *= f
	}
	for _, p := range []*float64{&u.Rem, &u.Rlh, &u.Rex, &u.Rch, &u.Rcap, &u.Ric, &u.VW, &u.VH, &u.CqW, &u.CqH} {
		*p *= k
	}
	return u
}

// viewportLength returns the length v of the attribute k in user units when
// it is in units of the page, its root font or the font, or it is
// calculated, else v itself.
func (w *svgWriter) viewportLength(k, v string, fs float64) string {
	lv := strings.ToLower(v)
	if (k == "width" || k == "height") && strings.Contains(lv, "calc(") {
		base := w.vp[0]
		if k == "height" {
			base = w.vp[1]
		}
		l, ok := css.ParseLength(v, w.units(fs))
		if !ok || l.Auto {
			return v
		}
		return numStr(l.Resolve(base))
	}
	if strings.Contains(lv, "%") {
		return v
	}
	if !strings.Contains(lv, "(") {
		// Plain numbers and the units that svgUserLength knows.
		u := strings.TrimLeft(lv, " +-0123456789.")
		if u = strings.TrimSpace(u); u == "" || u == "px" || u == "em" || !strings.ContainsAny(u, "vrlhxci") {
			return v
		}
	}
	l, ok := css.ParseLength(v, w.units(fs))
	if !ok || l.Auto || l.IsPct() {
		return v
	}
	return numStr(l.Px)
}

// svgUserLength returns a length in user units, with font size fs for em.
// A percentage or a number is returned as it is, false for neither.
func svgUserLength(v string, fs float64) (float64, bool) {
	v = strings.TrimSpace(strings.ToLower(v))
	unit := strings.TrimLeft(v, "+-0123456789.e")
	// An exponent is a number, as in 1e2; "em" and "ex" are units.
	if strings.HasPrefix(unit, "m") || strings.HasPrefix(unit, "x") {
		if strings.HasSuffix(v[:len(v)-len(unit)], "e") {
			unit = "e" + unit
		}
	}
	num, err := strconv.ParseFloat(v[:len(v)-len(unit)], 64)
	if err != nil {
		return 0, false
	}
	switch unit {
	case "", "px":
		return num, true
	case "em":
		return num * fs, true
	case "ex":
		return num * fs / 2, true
	case "rem":
		return num * 16, true
	case "in":
		return num * 96, true
	case "cm":
		return num * 96 / 2.54, true
	case "mm":
		return num * 96 / 25.4, true
	case "q":
		return num * 96 / 101.6, true
	case "pt":
		return num * 96 / 72, true
	case "pc":
		return num * 16, true
	}
	return 0, false
}

// svgLengthAttrs are the attributes that are lengths, written out in user
// units unless they are percentages.
var svgLengthAttrs = map[string]bool{"x": true, "y": true, "width": true, "height": true, "cx": true, "cy": true,
	"r": true, "rx": true, "ry": true, "x1": true, "y1": true, "x2": true, "y2": true, "stroke-width": true,
	"stroke-dashoffset": true, "font-size": true}

// svgPaintProps are the properties whose currentColor is replaced by the colour. The
// filters taint what flood-color and lighting-color make of it, and read the
// color property themselves.
var svgPaintProps = map[string]bool{"fill": true, "stroke": true, "stop-color": true}

// svgUndrawn are the elements whose content is not drawn where it is, and
// that the renderer would draw.
var svgUndrawn = map[string]bool{"symbol": true, "marker": true, "pattern": true, "script": true, "style": true,
	"metadata": true, "title": true, "desc": true, "view": true, "cursor": true, "font": true, "font-face": true,
	"set": true, "animate": true, "animateTransform": true, "animateMotion": true, "animateColor": true, "mpath": true}

// svgShapeLike are the elements that display: none keeps from being drawn.
var svgShapeLike = map[string]bool{"rect": true, "circle": true, "ellipse": true, "line": true, "polyline": true,
	"polygon": true, "path": true, "g": true, "use": true, "text": true, "svg": true, "image": true, "a": true,
	"switch": true, "foreignObject": true, "tspan": true, "textPath": true}

// value writes a value of a property for the renderer.
func svgValue(p, v string, env svgEnv) (string, bool) {
	lv := strings.ToLower(v)
	switch lv {
	case "inherit", "unset", "initial", "revert", "revert-layer", "":
		return "", false
	}
	switch {
	case svgPaintProps[p]:
		if strings.Contains(lv, "currentcolor") {
			return strings.ReplaceAll(strings.ReplaceAll(v, "currentColor", svgColorString(env.color)), "currentcolor", svgColorString(env.color)), true
		}
	case svgLengthAttrs[p]:
		if strings.HasSuffix(v, "%") {
			return v, true
		}
		if f, ok := svgUserLength(v, env.fs); ok {
			return numStr(f), true
		}
		if p == "width" || p == "height" {
			return "", false
		}
	case p == "transform":
		return svgTransform(v), true
	case p == "d":
		if name, args, ok := css.Func(v); ok && strings.EqualFold(name, "path") {
			return css.Unquote(strings.TrimSpace(args)), true
		}
		if lv == "none" {
			return "", true
		}
		return "", false
	}
	return v, true
}

// svgContextPaint returns the paint v of the context element for an
// element in env: its currentColor is that of the element.
func svgContextPaint(v string, env svgEnv) string {
	if strings.Contains(strings.ToLower(v), "currentcolor") {
		v, _ = svgValue("fill", v, env)
	}
	return v
}

// contextPaints returns the fill and stroke that env gives as those of a
// context element, with currentColor as it is written.
func (env svgEnv) contextPaints() (fill, stroke string) {
	fill, stroke = env.fill, env.strokePaint
	if env.curPaint[0] != "" {
		fill = env.curPaint[0]
	}
	if env.curPaint[1] != "" {
		stroke = env.curPaint[1]
	}
	if fill == "" {
		fill = "black"
	}
	return fill, stroke
}

// svgColorString writes a colour for the renderer.
func svgColorString(c css.Color) string {
	if c.A == 255 {
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	return fmt.Sprintf("rgba(%d,%d,%d,%s)", c.R, c.G, c.B, numStr(float64(c.A)/255))
}

// unitlessRe matches a number without a unit between the arguments of a
// function.
var unitlessRe = regexp.MustCompile(`([\s(,])([-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?)([\s,)])`)

// svgShapeLengths gives the numbers in a basic shape of a clip-path
// attribute, which may be lengths in user units, the unit that the
// property needs.
func svgShapeLengths(v string) string {
	lv := strings.ToLower(v)
	if !strings.Contains(v, "(") || strings.Contains(lv, "url(") || strings.Contains(lv, "path(") || strings.Contains(lv, "shape(") {
		return v
	}
	// Twice, as numbers next to each other share the space between them.
	for range 2 {
		v = unitlessRe.ReplaceAllString(v, "${1}${2}px${3}")
	}
	return v
}

// svgTransform writes a CSS transform as an SVG one: without units, and
// the one-axis functions as two-axis ones.
func svgTransform(v string) string {
	if strings.EqualFold(strings.TrimSpace(v), "none") {
		return ""
	}
	var b strings.Builder
	for _, f := range css.Fields(v) {
		name, args, ok := css.Func(f)
		if !ok {
			return v
		}
		var nums []string
		for _, a := range strings.FieldsFunc(args, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
			la := strings.ToLower(a)
			switch {
			case strings.HasSuffix(la, "deg"):
				a = strings.TrimSuffix(la, "deg")
			case strings.HasSuffix(la, "grad"):
				g, _ := strconv.ParseFloat(strings.TrimSuffix(la, "grad"), 64)
				a = numStr(g * 0.9)
			case strings.HasSuffix(la, "rad"):
				r, _ := strconv.ParseFloat(strings.TrimSuffix(la, "rad"), 64)
				a = numStr(r * 180 / math.Pi)
			case strings.HasSuffix(la, "turn"):
				t, _ := strconv.ParseFloat(strings.TrimSuffix(la, "turn"), 64)
				a = numStr(t * 360)
			default:
				if l, ok := svgUserLength(a, 16); ok {
					a = numStr(l)
				}
			}
			nums = append(nums, a)
		}
		switch strings.ToLower(name) {
		case "translatex":
			name, nums = "translate", append(nums, "0")
		case "translatey":
			name, nums = "translate", append([]string{"0"}, nums...)
		case "scalex":
			name, nums = "scale", append(nums, "1")
		case "scaley":
			name, nums = "scale", append([]string{"1"}, nums...)
		case "skew":
			if len(nums) > 0 {
				name, nums = "skewX", nums[:1]
			}
		}
		fmt.Fprintf(&b, "%s(%s) ", name, strings.Join(nums, " "))
	}
	return strings.TrimSpace(b.String())
}

// attrs returns the attributes of c with the properties of the cascade
// over them, in the order of c, the others after.
func (w *svgWriter) attrs(c *xhtml.Node, props map[string]string, env svgEnv, root bool) [][2]string {
	// currentColor is the color of c itself.
	parent := env.color
	env.color = svgOwnColor(c, props, env.color)
	var out [][2]string
	set := map[string]int{}
	add := func(k, v string) {
		if i, ok := set[k]; ok {
			out[i][1] = v
			return
		}
		set[k] = len(out)
		out = append(out, [2]string{k, v})
	}
	own := c.Attr
	parentFS := env.fs
	fs := w.ownFontSize(c, props, env.fs)
	if an := svgAnimations(c); an != nil && !root {
		// What is animated replaces the attribute.
		own = slices.Clone(own)
		for k, v := range an.vals {
			own = slices.DeleteFunc(own, func(a xhtml.Attribute) bool { return attrName(a) == k })
			own = append(own, xhtml.Attribute{Key: k, Val: v})
		}
		if an.motion != "" {
			t := strings.TrimSpace(attrOf(&xhtml.Node{Attr: own}, "transform") + " " + an.motion)
			own = slices.DeleteFunc(own, func(a xhtml.Attribute) bool { return attrName(a) == "transform" })
			own = append(own, xhtml.Attribute{Key: "transform", Val: t})
		}
	}
	for _, a := range own {
		k := attrName(a)
		if k == "style" && !root || k == "class" || k == "marker" {
			continue
		}
		v := a.Val
		if root && k == "transform" {
			// The transform of the root moves its CSS box, see hints.
			continue
		}
		if root && k == "style" {
			v = withoutBox(v, c.Parent != nil && c.Parent.Type == xhtml.ElementNode)
		}
		if k == "clip-path" {
			v = svgShapeLengths(v)
		}
		if !root && k != "style" {
			if strings.Contains(v, "var(") && (svgProps[k] != nil || slices.Contains(svgCSSProps, k)) {
				continue // see props
			}
			if svgLengthAttrs[k] && k != "font-size" {
				v = w.viewportLength(k, v, fs)
				env.fs = fs
			}
			if vv, ok := svgValue(k, v, env); ok {
				v = vv
			} else if svgLengthAttrs[k] || svgPaintProps[k] {
				continue
			}
		}
		env.fs = parentFS
		add(k, v)
	}
	keys := make([]string, 0, len(props))
	for p := range props {
		keys = append(keys, p)
	}
	slices.Sort(keys)
	for _, p := range keys {
		v := props[p]
		if _, ok := svgProps[p]; !ok && !slices.Contains(svgCSSProps, p) {
			continue
		}
		if root && (p == "width" || p == "height" || p == "transform" || p == "display") {
			continue
		}
		if (p == "width" || p == "height") && !slices.Contains([]string{"rect", "image", "foreignObject"}, c.Data) {
			continue
		}
		if svgLengthAttrs[p] && p != "font-size" {
			v = w.viewportLength(p, v, fs)
			env.fs = fs
		}
		if vv, ok := svgValue(p, v, env); ok {
			add(p, vv)
		}
		env.fs = parentFS
	}
	if v := props["will-change"]; v != "" {
		// What it names makes a group of the element, as having it would.
		for _, f := range strings.Split(strings.ToLower(v), ",") {
			switch strings.TrimSpace(f) {
			case "filter", "opacity", "mask", "clip-path", "mix-blend-mode", "isolation":
				add("isolation", "isolate")
			}
		}
	}
	// A fill or stroke inherited with currentColor is in the color of c.
	if !root && env.color != parent {
		for i, p := range [2]string{"fill", "stroke"} {
			if _, ok := set[p]; !ok && env.curPaint[i] != "" {
				if v, ok := svgValue(p, env.curPaint[i], env); ok {
					add(p, v)
				}
			}
		}
	}
	// Percentages of the lengths of shapes are of the viewport.
	switch c.Data {
	case "rect", "circle", "ellipse", "line", "image", "use", "foreignObject":
		for i, a := range out {
			v := strings.TrimSpace(a[1])
			if !svgLengthAttrs[a[0]] || !strings.HasSuffix(v, "%") && !strings.Contains(strings.ToLower(v), "calc(") {
				continue
			}
			base := math.Hypot(w.vp[0], w.vp[1]) / math.Sqrt2
			switch a[0] {
			case "x", "width", "cx", "rx", "x1", "x2":
				base = w.vp[0]
			case "y", "height", "cy", "ry", "y1", "y2":
				base = w.vp[1]
			}
			u := w.units(fs)
			u.AllowUnitless = true
			l, ok := css.ParseLength(v, u)
			if !ok || l.Auto {
				continue
			}
			out[i][1] = numStr(l.Resolve(base))
		}
	}
	// A negative size is an error, and the shape is not drawn.
	switch c.Data {
	case "rect", "circle", "ellipse":
		neg := 0
		for i, a := range out {
			switch a[0] {
			case "width", "height", "r", "rx", "ry":
				if f, ok := svgUserLength(a[1], env.fs); ok && f < 0 {
					if a[0] == "rx" || a[0] == "ry" {
						// A negative radius of an ellipse or a
						// rectangle is auto, the other one.
						if c.Data != "circle" {
							neg++
							out[i][1] = "auto"
						}
						continue
					}
					return append(out, [2]string{"display", "none"})
				}
			}
		}
	}
	// Strokes in percent are of the diagonal of the viewport, and
	// dashes are scaled by the author's length of the path.
	diag := math.Hypot(w.vp[0], w.vp[1]) / math.Sqrt2
	dashLen := func(v string) (float64, bool) {
		v = strings.TrimSpace(v)
		if p, ok := strings.CutSuffix(v, "%"); ok {
			f, err := strconv.ParseFloat(p, 64)
			return f / 100 * diag, err == nil
		}
		return svgUserLength(v, env.fs)
	}
	// The author's length of the path: the path-length property over the
	// pathLength attribute. Zero scales the dashes infinitely.
	k, solid := 1.0, false
	plv, fromCSS := props["path-length"]
	has := fromCSS
	if !has {
		plv, has = getAttr(c, "pathLength")
	}
	if has && svgShapes[c.Data] {
		var pl float64
		var err error
		if fromCSS {
			var ok bool
			if pl, ok = svgUserLength(plv, env.fs); !ok {
				err = strconv.ErrSyntax
			}
		} else {
			pl, err = strconv.ParseFloat(strings.TrimSpace(plv), 64)
		}
		switch {
		case err != nil:
		case pl > 0:
			if l := svgShapeLength(c.Data, out); l > 0 {
				k = l / pl
			}
		case pl == 0:
			solid = true
		}
	}
	for i, a := range out {
		switch a[0] {
		case "stroke-width":
			if f, ok := dashLen(a[1]); ok {
				out[i][1] = numStr(f)
			}
		case "stroke-dashoffset":
			if f, ok := dashLen(a[1]); ok {
				out[i][1] = numStr(f * k)
			}
		case "stroke-dasharray":
			if strings.EqualFold(strings.TrimSpace(a[1]), "none") {
				continue
			}
			if solid {
				out[i][1] = "none"
				continue
			}
			var ds []string
			for _, f := range strings.FieldsFunc(a[1], func(r rune) bool { return r == ',' || r == ' ' }) {
				d, ok := dashLen(f)
				if !ok {
					ds = nil
					break
				}
				ds = append(ds, numStr(d*k))
			}
			if ds != nil {
				out[i][1] = strings.Join(ds, " ")
			}
		case "d":
			out[i][1] = svg.CleanPath(a[1])
		}
	}
	for i, a := range out {
		switch a[0] {
		case "fill", "stroke":
			switch strings.ToLower(strings.TrimSpace(a[1])) {
			case "context-fill":
				out[i][1] = svgContextPaint(env.ctxFill, env)
			case "context-stroke":
				out[i][1] = svgContextPaint(env.ctxStroke, env)
			default:
				out[i][1] = w.paint(a[1])
			}
			if out[i][1] == "" {
				out[i][1] = "none"
			}
		case "clip-path":
			if v := strings.TrimSpace(a[1]); v != "none" && !strings.HasPrefix(strings.ToLower(v), "url(") && !root {
				out[i][1] = w.clipShape(c, out, v)
			}
		}
	}
	if !root {
		if v, ok := w.cssMask(c, out, props); ok {
			out = setAttr(out, "mask", v)
		}
	}
	if c.Data == "text" || c.Data == "tspan" || c.Data == "textPath" {
		// Text shadows take the alpha of the fill, which is split off
		// here as it was written; shapes get theirs in open.
		out = svgSplitAlpha(out)
	}
	// The renderer knows a non-scaling stroke by its miter limit, see
	// svg.NonScalingBase. vector-effect is not inherited.
	if i, ok := set["vector-effect"]; ok && strings.EqualFold(strings.TrimSpace(out[i][1]), "non-scaling-stroke") && (svgShapes[c.Data] || c.Data == "text" || c.Data == "tspan" || c.Data == "textPath") {
		ml := 4.0
		if j, ok := set["stroke-miterlimit"]; ok {
			if f, err := strconv.ParseFloat(strings.TrimSpace(out[j][1]), 64); err == nil && f >= 1 {
				ml = f
			}
		} else if v := env.miter; v != "" {
			if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 1 {
				ml = f
			}
		}
		k := len(out)
		if j, ok := set["stroke-miterlimit"]; ok {
			k = j
		} else {
			out = append(out, [2]string{"stroke-miterlimit", ""})
		}
		out[k][1] = numStr(svg.NonScalingBase + ml*1000)
	}
	// A transform turns about its origin.
	if t, ok := set["transform"]; ok && out[t][1] != "" && !root {
		if v := props["transform"]; strings.Contains(v, "%") {
			if _, _, bw, bh, ok := w.refBox(c, out, props["transform-box"]); ok {
				out[t][1] = svgTransform(transformPct(v, bw, bh))
			}
		}
		origin := props["transform-origin"]
		if origin == "" {
			origin = attrOf(c, "transform-origin")
		}
		if ox, oy, ok := w.origin(c, out, origin, props["transform-box"]); ok && (ox != 0 || oy != 0) {
			out[t][1] = fmt.Sprintf("translate(%s %s) %s translate(%s %s)", numStr(ox), numStr(oy), out[t][1], numStr(-ox), numStr(-oy))
		}
	}
	return out
}

func (w *svgWriter) open(name string, attrs [][2]string) {
	attrs = opaquePaints(attrs)
	w.b.WriteString("<" + name)
	for _, a := range attrs {
		fmt.Fprintf(&w.b, ` %s="%s"`, a[0], html.EscapeString(a[1]))
	}
	w.b.WriteString(">")
}

// opaquePaints returns attrs with translucent colours of fill, stroke and
// stop-color made opaque, and their alpha in fill-opacity, stroke-opacity
// and stop-opacity, which the renderer reads where it does not read rgba().
func opaquePaints(attrs [][2]string) [][2]string {
	var out [][2]string
	for i, a := range attrs {
		op := map[string]string{"fill": "fill-opacity", "stroke": "stroke-opacity", "stop-color": "stop-opacity"}[a[0]]
		if op == "" || !strings.Contains(a[1], "(") {
			continue
		}
		c, cur, ok := css.ParseColor(strings.TrimSpace(a[1]))
		if !ok || cur || c.A == 255 {
			continue
		}
		if out == nil {
			out = append([][2]string{}, attrs...)
		}
		out[i][1] = fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
		alpha := float64(c.A) / 255
		found := false
		for j := range out {
			if out[j][0] == op {
				v, pct := strings.CutSuffix(strings.TrimSpace(out[j][1]), "%")
				if f, err := strconv.ParseFloat(v, 64); err == nil {
					if pct {
						f /= 100
					}
					alpha *= min(1, max(0, f))
				}
				out[j][1] = numStr(alpha)
				found = true
			}
		}
		if !found {
			out = append(out, [2]string{op, numStr(alpha)})
		}
	}
	if out == nil {
		return attrs
	}
	return out
}

// inheritPaint keeps the fill-opacity and stroke-opacity of containers in
// kenv and gives them to the shapes and the text in them: the renderer
// would multiply those of an element with the inherited ones. env is the
// environment of the element, of attributes attrs.
func inheritPaint(name string, attrs [][2]string, env svgEnv, kenv *svgEnv) [][2]string {
	for i, k := range [2]string{"fill-opacity", "stroke-opacity"} {
		j := slices.IndexFunc(attrs, func(a [2]string) bool { return a[0] == k })
		switch name {
		case "g", "a", "switch", "use", "svg":
			if j >= 0 {
				kenv.opacities[i] = attrs[j][1]
				attrs = slices.Delete(attrs, j, j+1)
			}
		case "text", "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
			if j < 0 && env.opacities[i] != "" {
				attrs = append(attrs, [2]string{k, env.opacities[i]})
			}
		}
	}
	return attrs
}

// inheritColors does the same for a translucent fill and stroke of
// containers, whose alpha the renderer takes for an opacity.
func inheritColors(name string, attrs [][2]string, env svgEnv) [][2]string {
	translucent := func(v string) bool {
		c, cur, ok := css.ParseColor(strings.TrimSpace(v))
		return ok && !cur && c.A < 255
	}
	for i, k := range [2]string{"fill", "stroke"} {
		j := slices.IndexFunc(attrs, func(a [2]string) bool { return a[0] == k })
		switch {
		case name == "g" || name == "a" || name == "switch" || name == "use":
			if j >= 0 && translucent(attrs[j][1]) {
				attrs = slices.Delete(attrs, j, j+1)
			}
		case svgShapes[name] || name == "text":
			if v := [2]string{env.fill, env.strokePaint}[i]; j < 0 && translucent(v) {
				attrs = append(attrs, [2]string{k, v})
			}
		}
	}
	return attrs
}

// element writes the element c. extra are attributes it gets besides its
// own, from a <use>.
func (w *svgWriter) element(c *xhtml.Node, env svgEnv, root bool, extra [][2]string) {
	if c.Namespace != "svg" && !root {
		return
	}
	if w.seen[c] {
		return
	}
	if svgUndrawn[c.Data] {
		return
	}
	props, kenv := w.props(c, env)
	if !root && svgShapeLike[c.Data] && strings.EqualFold(props["display"], "none") {
		return
	}
	if !root && strings.EqualFold(attrOf(c, "display"), "none") && svgShapeLike[c.Data] {
		if _, ok := props["display"]; !ok {
			return
		}
	}
	if !root && strings.EqualFold(props["display"], "contents") && svgShapeLike[c.Data] {
		// A container is unboxed: its content is drawn as if it were
		// not there. Other elements are not drawn.
		switch c.Data {
		case "g", "svg", "a", "switch":
			defer w.enter(c)()
			w.open("g", svgInherited(w.attrs(c, props, env, false)))
			w.children(c, kenv)
			w.b.WriteString("</g>")
		case "use":
			delete(props, "display")
			for _, p := range []string{"opacity", "filter", "clip-path", "mask", "transform"} {
				delete(props, p)
			}
			var keep []xhtml.Attribute
			for _, a := range c.Attr {
				switch attrName(a) {
				case "x", "y", "width", "height", "href", "xlink:href":
					keep = append(keep, a)
				}
			}
			u := *c
			u.Attr = keep
			defer w.enter(c)()
			w.element(&u, env, false, extra)
		}
		return
	}
	hiddenFiltered := false
	if kenv.hidden && (svgShapes[c.Data] || c.Data == "image") {
		// A hidden element is not drawn, but the result of its filter
		// is, which knows it from the attribute.
		f, ok := props["filter"]
		if !ok {
			f = attrOf(c, "filter")
		}
		if f = strings.TrimSpace(f); f == "" || strings.EqualFold(f, "none") {
			return
		}
		hiddenFiltered = true
	}
	defer w.enter(c)()
	attrs := w.attrs(c, props, env, root)
	if t := getAttrOf(attrs, "transform"); t != "" && !root {
		kenv.ctm = strings.TrimSpace(kenv.ctm + " " + t)
	}
	kenv.fs = svgFontSize(attrs, props, env.fs, kenv.fs)
	kenv.text = w.textEnv(c, props, attrs, kenv)
	if !svgShapes[c.Data] && c.Data != "image" {
		// Known from env: what is visible in a hidden element is drawn.
		attrs = slices.DeleteFunc(attrs, func(a [2]string) bool { return a[0] == "visibility" })
	}
	if hiddenFiltered {
		attrs = setAttr(attrs, "visibility", "hidden")
	}
	attrs = inheritPaint(c.Data, attrs, env, &kenv)
	for _, a := range attrs {
		switch a[0] {
		case "stroke-miterlimit":
			if !strings.HasPrefix(a[1], "8765") {
				kenv.miter = a[1]
			}
		case "paint-order":
			kenv.paintOrder = a[1]
		case "stroke-width":
			kenv.stroke = a[1]
		case "fill":
			kenv.fill = a[1]
		case "stroke":
			kenv.strokePaint = a[1]
		case "marker":
			kenv.markers = [3]string{a[1], a[1], a[1]}
		case "marker-start":
			kenv.markers[0] = a[1]
		case "marker-mid":
			kenv.markers[1] = a[1]
		case "marker-end":
			kenv.markers[2] = a[1]
		}
	}
	attrs = inheritColors(c.Data, attrs, env)
	if root && attrOf(c, "viewBox") == "" && w.vp[0] > 0 && w.vp[1] > 0 {
		// Without a viewBox the content is not scaled to the size of
		// the box: the renderer takes the width and height for one.
		attrs = setAttr(setAttr(attrs, "width", numStr(w.vp[0])), "height", numStr(w.vp[1]))
	}
	get := func(k string) string {
		for _, a := range attrs {
			if a[0] == k {
				return a[1]
			}
		}
		return ""
	}
	if svgShapes[c.Data] && get("display") == "none" {
		return
	}
	drop := func(keys ...string) [][2]string {
		var out [][2]string
		for _, a := range attrs {
			if !slices.Contains(keys, a[0]) {
				out = append(out, a)
			}
		}
		return out
	}
	for _, e := range extra {
		attrs = append(attrs, e)
	}
	switch {
	case c.Data == "foreignObject":
		if !svgConditionsPass(c) {
			return
		}
		x, y, fw, fh := svgNum(get("x")), svgNum(get("y")), svgNum(get("width")), svgNum(get("height"))
		at := fmt.Sprintf(" translate(%s %s)", numStr(x), numStr(y))
		g := drop("x", "y", "width", "height", "id", "visibility")
		if _, ok := w.fonts.(OpDrawer); ok {
			// Its box is the one it is clipped and masked in, whatever
			// its content; its place is in the user space of those.
			w.open("g", setAttr(g, "data-w4w-bbox", fmt.Sprintf("%s %s %s %s", numStr(x), numStr(y), numStr(fw), numStr(fh))))
			w.open("g", [][2]string{{"transform", strings.TrimSpace(at)}})
			kenv.ctm = strings.TrimSpace(kenv.ctm + at)
			w.foreign(c, kenv, fw, fh)
			w.b.WriteString("</g></g>")
			return
		}
		// Without HTML only its SVG content is drawn, at its place.
		w.open("g", setAttr(g, "transform", strings.TrimSpace(get("transform")+at)))
		for k := c.FirstChild; k != nil; k = k.NextSibling {
			if k.Type == xhtml.ElementNode && k.Namespace == "svg" && k.Data == "svg" {
				w.viewport(k, kenv, nil)
			}
		}
		w.b.WriteString("</g>")
		return
	case c.Data == "use":
		href := attrOf(c, "href")
		if href == "" {
			href = attrOf(c, "xlink:href")
		}
		ref, ext, extURL := w.useRef(strings.TrimSpace(href))
		if ref == nil || ref.Namespace != "svg" {
			return
		}
		defer func(e *xhtml.Node, u string, t *xhtml.Node) { w.ext, w.extURL, w.extTarget = e, u, t }(w.ext, w.extURL, w.extTarget)
		if ext != w.ext {
			w.extTarget = ref
		}
		w.ext, w.extURL = ext, extURL
		x, y := svgNum(get("x")), svgNum(get("y"))
		g := drop("x", "y", "width", "height", "href", "xlink:href", "id")
		t := strings.TrimSpace(get("transform") + fmt.Sprintf(" translate(%s %s)", numStr(x), numStr(y)))
		g = setAttr(setAttr(g, "transform", t), "data-w4w-use", "")
		kenv.ctm = strings.TrimSpace(kenv.ctm + fmt.Sprintf(" translate(%s %s)", numStr(x), numStr(y)))
		w.open("g", g)
		var sub [][2]string
		if ref.Data == "symbol" || ref.Data == "svg" {
			if v := get("width"); v != "" {
				sub = append(sub, [2]string{"width", v})
			}
			if v := get("height"); v != "" {
				sub = append(sub, [2]string{"height", v})
			}
		}
		kenv.ctxFill, kenv.ctxStroke = kenv.contextPaints()
		kenv.ctxPatterns, kenv.ctxBox = kenv.patterns, nil
		if kenv.patterns != [2]svgPatternRef{} {
			var ra [][2]string
			for _, a := range ref.Attr {
				ra = append(ra, [2]string{attrName(a), a.Val})
			}
			if x, y, bw, bh, ok := svgShapeBox(ref, ra, false); ok {
				kenv.ctxBox = &[4]float64{x, y, bw, bh}
			}
		}
		if w.seen[ref] {
			w.b.WriteString("</g>")
			return
		}
		w.seen[ref] = true
		defer delete(w.seen, ref)
		if c := w.shadowed(ref); w.extTarget == ref {
			ref, w.extTarget = c, c
		} else {
			ref = c
		}
		if ref.Data == "symbol" {
			w.viewport(ref, kenv, sub)
		} else {
			w.element(ref, kenv, false, sub)
		}
		w.b.WriteString("</g>")
		return
	case c.Data == "text":
		if svgConditionsPass(c) {
			w.text(c, attrs, kenv)
		}
		return
	case c.Data == "image":
		// The renderer draws images in data: URLs: another image is
		// written as one once it is loaded.
		href := strings.TrimSpace(attrOf(c, "href"))
		if href == "" {
			href = strings.TrimSpace(attrOf(c, "xlink:href"))
		}
		href = w.resolve(href)
		data := w.d.svgImageData(href, w.st, w.linkParams(props, kenv))
		if data == "" {
			return
		}
		if iw, ih := svgNum(get("width")), svgNum(get("height")); !strings.Contains(get("width")+get("height"), "%") {
			data = w.d.svgImageIn(data, iw, ih, 1)
		}
		attrs = setAttr(drop("href", "xlink:href"), "href", data)
		w.open("image", attrs)
		w.b.WriteString("</image>")
		return
	case c.Data == "feImage":
		// So is the image of an feImage; one of an element stays.
		href := strings.TrimSpace(attrOf(c, "href"))
		if href == "" {
			href = strings.TrimSpace(attrOf(c, "xlink:href"))
		}
		if href != "" && !strings.HasPrefix(href, "#") {
			href = w.resolve(href)
			attrs = drop("href", "xlink:href")
			if data := w.d.svgImageData(href, w.st, w.linkParams(props, kenv)); data != "" {
				attrs = append(attrs, [2]string{"href", data})
			} else if !w.d.failed[resolveURL(w.d.baseURL, href)] {
				w.pending = true
			}
		}
		w.open(c.Data, attrs)
		w.children(c, kenv)
		w.b.WriteString("</" + c.Data + ">")
		return
	case c.Data == "svg" && !root:
		w.viewport(c, env, extra)
		return
	case c.Data == "switch":
		w.open("g", drop("requiredExtensions", "requiredFeatures", "systemLanguage"))
		for k := c.FirstChild; k != nil; k = k.NextSibling {
			if k.Type == xhtml.ElementNode && k.Namespace == "svg" && svgConditionsPass(k) {
				w.element(k, kenv, false, nil)
				break
			}
		}
		w.b.WriteString("</g>")
		return
	}
	if !root && !svgOuterDefs[c.Data] && !svgConditionsPass(c) {
		return
	}
	if c.Data == "ellipse" || c.Data == "rect" {
		// An auto radius, also one not given, is the other one.
		rx, ry := strings.TrimSpace(get("rx")), strings.TrimSpace(get("ry"))
		auto := func(v string) bool { return v == "auto" || v == "" }
		if auto(rx) && !auto(ry) {
			attrs = setAttr(attrs, "rx", ry)
		}
		if auto(ry) && !auto(rx) {
			attrs = setAttr(attrs, "ry", rx)
		}
		if c.Data == "rect" && auto(rx) && auto(ry) && (rx != "" || ry != "") {
			// Both auto: square corners.
			attrs = setAttr(setAttr(attrs, "rx", "0"), "ry", "0")
		}
	}
	name := c.Data
	if name == "a" {
		name = "g"
	}
	// oksvg has no focal radius: with the focus at the centre it is
	// the same as stops moved out by fr.
	oldFR := w.fr
	w.fr = 0
	var grads []svgPatternRef
	switch name {
	case "linearGradient", "radialGradient":
		grads = w.gradients(c)
		attrs = gradientAttrs(attrs, grads)
		if name == "linearGradient" {
			break
		}
		fr, r := get("fr"), get("r")
		if fr != "" && (get("fx") == "" || svgNum(get("fx")) == svgNum(get("cx"))) && (get("fy") == "" || svgNum(get("fy")) == svgNum(get("cy"))) {
			f, r := svgFraction(fr), svgFraction(r)
			if r == 0 && get("r") == "" {
				r = 0.5
			}
			if f > 0 && r > 0 && f < r {
				w.fr = f / r
			}
		}
		attrs = slices.DeleteFunc(attrs, func(a [2]string) bool { return a[0] == "fr" })
	case "stop":
		if oldFR > 0 {
			attrs = setAttr(attrs, "offset", numStr(oldFR+min(1, max(0, svgFraction(get("offset"))))*(1-oldFR)))
		}
	}
	shapeAttrs, after := attrs, func() {}
	order := svgPaintSteps(kenv.paintOrder)
	if order[0] == "markers" {
		w.markers(c, shapeAttrs, kenv)
	}
	if svgShapes[name] && !w.clip && kenv.patterns != [2]svgPatternRef{} {
		attrs, after = w.patternPaints(c, attrs, kenv)
	}
	if fill := slices.Index(order, "fill"); svgShapes[name] && (order[(fill+1)%3] != "stroke" || fill == 2) {
		// The stroke is not right over the fill: the shape is drawn
		// twice, for each of them.
		noID := slices.DeleteFunc(slices.Clone(attrs), func(a [2]string) bool { return a[0] == "id" })
		for i, o := range order {
			switch o {
			case "fill":
				w.open(name, setAttr(slices.Clone(attrs), "stroke", "none"))
				w.b.WriteString("</" + name + ">")
			case "stroke":
				w.open(name, setAttr(setAttr(slices.Clone(noID), "fill", "none"), "marker", "none"))
				w.b.WriteString("</" + name + ">")
			case "markers":
				if i == 1 {
					w.markers(c, shapeAttrs, kenv)
				}
			}
		}
		w.fr = oldFR
	} else {
		w.open(name, attrs)
		oldClip := w.clip
		if name == "clipPath" {
			w.clip = true
		}
		if len(grads) > 0 {
			w.gradientStops(grads, strings.EqualFold(get("color-interpolation"), "linearRGB"), kenv)
		} else {
			w.children(c, kenv)
		}
		w.clip = oldClip
		w.fr = oldFR
		w.b.WriteString("</" + name + ">")
	}
	after()
	if order[2] == "markers" {
		w.markers(c, shapeAttrs, kenv)
	}
}

// svgPaintSteps returns the order of fill, stroke and markers that the
// value v of paint-order gives: those it names first.
func svgPaintSteps(v string) []string {
	var out []string
	for _, p := range append(strings.Fields(strings.ToLower(v)), "fill", "stroke", "markers") {
		switch p {
		case "fill", "stroke", "markers":
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// markers writes the markers of the shape c, of attributes attrs, at its
// vertices.
func (w *svgWriter) markers(c *xhtml.Node, attrs [][2]string, env svgEnv) {
	switch c.Data {
	case "path", "line", "polyline", "polygon":
	default:
		return
	}
	if env.markers == [3]string{} {
		return
	}
	get := func(k string) string {
		for _, a := range attrs {
			if a[0] == k {
				return a[1]
			}
		}
		return ""
	}
	var d string
	switch c.Data {
	case "path":
		d = get("d")
	case "line":
		d = fmt.Sprintf("M%s %s L%s %s", numStr(svgNum(get("x1"))), numStr(svgNum(get("y1"))), numStr(svgNum(get("x2"))), numStr(svgNum(get("y2"))))
	default:
		d = "M" + get("points")
		if c.Data == "polygon" {
			d += "z"
		}
	}
	vs := svg.Vertices(d)
	if len(vs) == 0 {
		return
	}
	sw := 1.0
	if env.stroke != "" {
		if f, ok := svgUserLength(env.stroke, env.fs); ok {
			sw = f
		}
	}
	// The markers are in the user space of the shape, after its
	// transform.
	if t := strings.TrimSpace(get("transform")); t != "" {
		w.open("g", [][2]string{{"transform", t}})
		defer w.b.WriteString("</g>")
	}
	// A non-scaling stroke is as wide in the viewport of the root,
	// whatever the transforms.
	if strings.EqualFold(strings.TrimSpace(get("vector-effect")), "non-scaling-stroke") && env.ctm != "" {
		if det, ok := svg.TransformDet(env.ctm); ok && det != 0 {
			sw /= math.Sqrt(math.Abs(det))
		}
	}
	// The markers are clipped and masked with the shape, in units of its
	// bounding box, which they do not change.
	var effects [][2]string
	for _, a := range attrs {
		if (a[0] == "clip-path" || a[0] == "mask") && strings.TrimSpace(a[1]) != "none" {
			effects = append(effects, a)
		}
	}
	if len(effects) > 0 {
		x0, y0, x1, y1 := vs[0].X, vs[0].Y, vs[0].X, vs[0].Y
		for _, v := range vs {
			x0, y0, x1, y1 = min(x0, v.X), min(y0, v.Y), max(x1, v.X), max(y1, v.Y)
		}
		if x, y, bw, bh, ok := svgBBox(c.Data, attrs); ok {
			x0, y0, x1, y1 = x, y, x+bw, y+bh
		}
		effects = append(effects, [2]string{"data-w4w-bbox", fmt.Sprintf("%s %s %s %s", numStr(x0), numStr(y0), numStr(x1-x0), numStr(y1-y0))})
		w.open("g", effects)
		defer w.b.WriteString("</g>")
	}
	for i, v := range vs {
		which := 1
		if i == 0 {
			which = 0
		} else if i == len(vs)-1 {
			which = 2
		}
		ref := env.markers[which]
		m, ext, extURL := w.markerRef(strings.TrimSpace(css.URL(ref)))
		if m == nil || m.Namespace != "svg" || m.Data != "marker" || w.seen[m] {
			continue
		}
		oldExt, oldURL := w.ext, w.extURL
		w.ext, w.extURL = ext, extURL
		w.marker(m, v, sw, i == 0, env)
		w.ext, w.extURL = oldExt, oldURL
	}
}

// marker writes the marker m at the vertex v of a shape whose stroke is
// sw wide.
func (w *svgWriter) marker(m *xhtml.Node, v svg.Vertex, sw float64, start bool, shape svgEnv) {
	// The marker inherits from its own ancestors, not from the shape.
	env, inherited := w.ancestorEnv(m)
	env.ctxFill, env.ctxStroke = shape.contextPaints()
	props, kenv := w.props(m, env)
	kenv.markers = [3]string{}
	attrs := w.attrs(m, props, env, false)
	get := func(k string) string {
		for _, a := range attrs {
			if a[0] == k {
				return strings.TrimSpace(a[1])
			}
		}
		return ""
	}
	mw, mh := 3.0, 3.0
	if s := get("markerWidth"); s != "" {
		mw = svgNum(s)
	}
	if s := get("markerHeight"); s != "" {
		mh = svgNum(s)
	}
	if mw <= 0 || mh <= 0 {
		return
	}
	angle := 0.0
	switch o := get("orient"); o {
	case "auto":
		angle = v.Angle
	case "auto-start-reverse":
		angle = v.Angle
		if start {
			angle += 180
		}
	default:
		if a, ok := strings.CutSuffix(o, "deg"); ok {
			o = a
		}
		if f, err := strconv.ParseFloat(o, 64); err == nil {
			angle = f
		} else if f, ok := parseAngle(o); ok {
			angle = f
		}
	}
	t := fmt.Sprintf("translate(%s %s) rotate(%s)", numStr(v.X), numStr(v.Y), numStr(angle))
	if get("markerUnits") != "userSpaceOnUse" {
		t += fmt.Sprintf(" scale(%s)", numStr(sw))
	}
	// The viewBox of the marker in its viewport of markerWidth by
	// markerHeight, and refX and refY at the vertex.
	sx, sy, ox, oy := 1.0, 1.0, 0.0, 0.0
	vbx, vby := 0.0, 0.0
	if vb := strings.Fields(strings.ReplaceAll(get("viewBox"), ",", " ")); len(vb) == 4 {
		var b [4]float64
		for i := range b {
			b[i] = svgNum(vb[i])
		}
		if b[2] <= 0 || b[3] <= 0 {
			return
		}
		sx, sy = mw/b[2], mh/b[3]
		ax, ay, slice := svgAspect(get("preserveAspectRatio"))
		if ax >= 0 {
			s := min(sx, sy)
			if slice {
				s = max(sx, sy)
			}
			sx, sy = s, s
			ox, oy = (mw-b[2]*s)*ax, (mh-b[3]*s)*ay
		}
		vbx, vby = b[0], b[1]
	}
	rx, ry := svgNum(get("refX")), svgNum(get("refY"))
	// The point of the viewport that refX and refY map to.
	px, py := ox+(rx-vbx)*sx, oy+(ry-vby)*sy
	t += fmt.Sprintf(" translate(%s %s)", numStr(-px), numStr(-py))
	var outer [][2]string
	outer = append(outer, [2]string{"transform", t})
	if ov := strings.ToLower(get("overflow")); ov != "visible" && ov != "auto" {
		w.ids++
		id := fmt.Sprintf("w4w-marker-%d", w.ids)
		fmt.Fprintf(&w.b, `<clipPath id="%s"><rect x="0" y="0" width="%s" height="%s" transform="%s"/></clipPath>`, id, numStr(mw), numStr(mh), html.EscapeString(t))
		w.open("g", [][2]string{{"clip-path", "url(#" + id + ")"}, {"data-w4w-view", "1"}})
		defer w.b.WriteString("</g>")
	}
	var g [][2]string
	for i := 0; i < len(svgInheritedPaint); i += 2 {
		g = append(g, [2]string{svgInheritedPaint[i], inherited[svgInheritedPaint[i]]})
	}
	for _, a := range attrs {
		switch a[0] {
		case "markerWidth", "markerHeight", "viewBox", "preserveAspectRatio", "refX", "refY", "orient", "markerUnits",
			"id", "transform", "overflow", "display", "clip-path", "mask", "filter", "opacity":
			continue
		}
		g = append(g, a)
	}
	w.open("g", outer)
	g = setAttr(g, "transform", "")
	w.open("g", setAttr(g, "transform", fmt.Sprintf("translate(%s %s) scale(%s %s) translate(%s %s)", numStr(ox), numStr(oy), numStr(sx), numStr(sy), numStr(-vbx), numStr(-vby))))
	leave := w.enter(m)
	w.children(m, kenv)
	leave()
	w.b.WriteString("</g></g>")
}

// svgInheritedPaint are the properties that an element drawn elsewhere
// than where it is, as a marker or pattern, inherits from its own
// ancestors, with their initial values.
var svgInheritedPaint = []string{"fill", "black", "stroke", "none", "stroke-width", "1", "stroke-linecap", "butt",
	"stroke-linejoin", "miter", "stroke-miterlimit", "4", "fill-rule", "nonzero"}

// ancestorEnv returns the environment that the ancestors of n give it,
// and the values of svgInheritedPaint that they set, or else the initial
// ones, which go on the group that n is drawn as.
func (w *svgWriter) ancestorEnv(n *xhtml.Node) (svgEnv, map[string]string) {
	env := svgEnv{color: css.Color{A: 255}, fs: 16}
	if w.st != nil {
		env.color, env.vars, env.fs = w.st.Color, w.st.Vars, w.st.FontSize/max(w.st.scale, 1e-9)
	}
	inherited := map[string]string{}
	for i := 0; i < len(svgInheritedPaint); i += 2 {
		inherited[svgInheritedPaint[i]] = svgInheritedPaint[i+1]
	}
	var chain []*xhtml.Node
	for a := n.Parent; a != nil && a.Type == xhtml.ElementNode && a.Namespace == "svg"; a = a.Parent {
		chain = append(chain, a)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		a := chain[i]
		props, kenv := w.props(a, env)
		for _, kv := range w.attrs(a, props, env, false) {
			if _, ok := inherited[kv[0]]; ok {
				inherited[kv[0]] = kv[1]
			}
		}
		env = kenv
	}
	return env, inherited
}

// linkParams returns the linked parameters of the element of properties
// props, whose content inherits env, for an image it refers to: those of
// its link-parameters, else those of the root.
func (w *svgWriter) linkParams(props map[string]string, env svgEnv) map[string]string {
	if v := strings.TrimSpace(props["link-parameters"]); v != "" && !strings.EqualFold(v, "none") {
		return linkParams(v, env.color)
	}
	return nil
}

// svgFraction parses a number or a percentage as a fraction.
func svgFraction(v string) float64 {
	v = strings.TrimSpace(v)
	if p, ok := strings.CutSuffix(v, "%"); ok {
		f, _ := strconv.ParseFloat(p, 64)
		return f / 100
	}
	return svgNum(v)
}

// children writes the content of c.
func (w *svgWriter) children(c *xhtml.Node, env svgEnv) {
	for k := c.FirstChild; k != nil; k = k.NextSibling {
		switch k.Type {
		case xhtml.TextNode:
			w.b.WriteString(html.EscapeString(k.Data))
		case xhtml.ElementNode:
			w.element(k, env, false, nil)
		}
	}
}

// viewport writes a nested <svg> or a <symbol> that a <use> refers to as
// a group, with the transform of its viewBox. extra has the width and
// height of the <use>.
func (w *svgWriter) viewport(c *xhtml.Node, env svgEnv, extra [][2]string) {
	props, kenv := w.props(c, env)
	if strings.EqualFold(props["display"], "none") {
		return
	}
	defer w.enter(c)()
	attrs := w.attrs(c, props, env, false)
	attrs = append(attrs, extra...)
	attrs = inheritPaint("svg", attrs, env, &kenv)
	for _, a := range attrs {
		switch a[0] {
		case "fill":
			kenv.fill = a[1]
		case "stroke":
			kenv.strokePaint = a[1]
		}
	}
	attrs = inheritColors("g", attrs, env)
	get := func(k string) string {
		v := ""
		for _, a := range attrs {
			if a[0] == k {
				v = a[1]
			}
		}
		return v
	}
	vw, vh := w.vp[0], w.vp[1]
	dim := func(k string, base float64) float64 {
		v := strings.TrimSpace(get(k))
		if v == "" || v == "auto" {
			v = "100%"
		}
		if p, ok := strings.CutSuffix(v, "%"); ok {
			f, _ := strconv.ParseFloat(p, 64)
			return f / 100 * base
		}
		return svgNum(v)
	}
	x, y := svgNum(get("x")), svgNum(get("y"))
	if c.Data == "symbol" {
		x, y = 0, 0
	}
	width, height := dim("width", vw), dim("height", vh)
	t := fmt.Sprintf("translate(%s %s)", numStr(x), numStr(y))
	if vb := strings.Fields(strings.ReplaceAll(get("viewBox"), ",", " ")); len(vb) == 4 {
		var v [4]float64
		for i := range v {
			v[i] = svgNum(vb[i])
		}
		if v[2] <= 0 || v[3] <= 0 {
			return
		}
		sx, sy := width/v[2], height/v[3]
		ax, ay, slice := svgAspect(get("preserveAspectRatio"))
		ox, oy := 0.0, 0.0
		if ax >= 0 {
			s := min(sx, sy)
			if slice {
				s = max(sx, sy)
			}
			sx, sy = s, s
			ox, oy = (width-v[2]*s)*ax, (height-v[3]*s)*ay
		}
		t += fmt.Sprintf(" translate(%s %s) scale(%s %s) translate(%s %s)", numStr(ox), numStr(oy), numStr(sx), numStr(sy), numStr(-v[0]), numStr(-v[1]))
	}
	var g [][2]string
	for _, a := range attrs {
		switch a[0] {
		case "x", "y", "width", "height", "viewBox", "preserveAspectRatio", "id", "transform", "overflow", "xmlns", "xmlns:xlink", "display":
			continue
		}
		g = append(g, a)
	}
	if strings.EqualFold(get("display"), "none") || width <= 0 || height <= 0 {
		return
	}
	// The viewport clips, unless its overflow is visible.
	var outer [][2]string
	if tr := get("transform"); tr != "" {
		outer = append(outer, [2]string{"transform", tr})
	}
	ov := strings.ToLower(get("overflow"))
	if ov != "visible" {
		w.ids++
		id := fmt.Sprintf("w4w-viewport-%d", w.ids)
		fmt.Fprintf(&w.b, `<clipPath id="%s"><rect x="%s" y="%s" width="%s" height="%s"/></clipPath>`, id, numStr(x), numStr(y), numStr(width), numStr(height))
		outer = append(outer, [2]string{"clip-path", "url(#" + id + ")"}, [2]string{"data-w4w-view", "1"})
	}
	if len(outer) > 0 {
		w.open("g", outer)
		defer w.b.WriteString("</g>")
	}
	w.open("g", setAttr(g, "transform", t))
	kenv.ctm = strings.TrimSpace(strings.Join([]string{kenv.ctm, get("transform"), t}, " "))
	old := w.vp
	if vb := strings.Fields(strings.ReplaceAll(get("viewBox"), ",", " ")); len(vb) == 4 {
		w.vp = [2]float64{svgNum(vb[2]), svgNum(vb[3])}
	} else {
		w.vp = [2]float64{width, height}
	}
	w.children(c, kenv)
	w.vp = old
	w.b.WriteString("</g>")
}

// svgConditionsPass tells whether the conditional processing attributes
// of c let it be drawn.
func svgConditionsPass(c *xhtml.Node) bool {
	if v, ok := getAttr(c, "requiredExtensions"); ok {
		// The one known is XHTML, in a foreignObject.
		exts := strings.Fields(v)
		for _, e := range exts {
			if e != nsXHTML {
				return false
			}
		}
		if len(exts) == 0 {
			return false
		}
	}
	if v, ok := getAttr(c, "systemLanguage"); ok {
		for _, l := range strings.Split(v, ",") {
			l = strings.ToLower(strings.TrimSpace(l))
			if l == "en" || strings.HasPrefix(l, "en-") {
				return true
			}
		}
		return false
	}
	return true
}

// svgAspect parses preserveAspectRatio: the alignment as fractions, ax < 0
// for none, and whether it slices.
func svgAspect(v string) (ax, ay float64, slice bool) {
	f := strings.Fields(v)
	if len(f) == 0 {
		return 0.5, 0.5, false
	}
	slice = len(f) > 1 && f[1] == "slice"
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
	return 0.5, 0.5, slice
}

// svgNum parses a number of user units, 0 when it is not one.
func svgNum(v string) float64 {
	f, ok := svgUserLength(v, 16)
	if !ok {
		return 0
	}
	return f
}

// getAttrOf returns an attribute in a list of them, "" if it is not there.
func getAttrOf(attrs [][2]string, k string) string {
	for _, a := range attrs {
		if a[0] == k {
			return a[1]
		}
	}
	return ""
}

// setAttr sets an attribute in a list of them.
func setAttr(attrs [][2]string, k, v string) [][2]string {
	for i := range attrs {
		if attrs[i][0] == k {
			attrs[i][1] = v
			return attrs
		}
	}
	return append(attrs, [2]string{k, v})
}

// numStr writes a number of user units in full.
func numStr(f float64) string { return strconv.FormatFloat(math.Round(f*1e6)/1e6, 'f', -1, 64) }

// refBox returns the reference box of the transform of c with the
// transform-box given: the viewport, or the bounding box of a shape.
func (w *svgWriter) refBox(c *xhtml.Node, attrs [][2]string, box string) (x, y, bw, bh float64, ok bool) {
	if strings.TrimSpace(strings.ToLower(box)) == "fill-box" {
		return svgBBox(c.Data, attrs)
	}
	return 0, 0, w.vp[0], w.vp[1], true
}

// transformPct returns the transform v with the percentages that its
// translations have of a box of bw by bh as lengths.
func transformPct(v string, bw, bh float64) string {
	var out []string
	for _, f := range css.Fields(v) {
		name, args, ok := css.Func(f)
		if !ok || !strings.HasPrefix(name, "translate") {
			out = append(out, f)
			continue
		}
		as := css.SplitTop(args, ',')
		for i, a := range as {
			base := bw
			if i == 1 || name == "translatey" {
				base = bh
			}
			if l, ok := css.ParseLength(strings.TrimSpace(a), css.Units{Em: 16, Rem: 16, Ex: 8}); ok && l.IsPct() {
				as[i] = numStr(l.Resolve(base)) + "px"
			}
		}
		out = append(out, name+"("+strings.Join(as, ",")+")")
	}
	return strings.Join(out, " ")
}

// origin returns the point that the transform of c turns about, from its
// transform-origin and transform-box; attrs are its attributes.
func (w *svgWriter) origin(c *xhtml.Node, attrs [][2]string, origin, box string) (float64, float64, bool) {
	origin = strings.ToLower(strings.TrimSpace(origin))
	if origin == "" {
		return 0, 0, false
	}
	bx, by, bw, bh, ok := w.refBox(c, attrs, box)
	if !ok {
		return 0, 0, false
	}
	f := strings.Fields(origin)
	if len(f) == 1 {
		switch f[0] {
		case "top", "bottom":
			f = []string{"center", f[0]}
		default:
			f = append(f, "center")
		}
	}
	if f[0] == "top" || f[0] == "bottom" || f[1] == "left" || f[1] == "right" {
		f[0], f[1] = f[1], f[0]
	}
	val := func(v string, base float64) (float64, bool) {
		switch v {
		case "left", "top":
			return 0, true
		case "center":
			return base / 2, true
		case "right", "bottom":
			return base, true
		}
		if p, ok := strings.CutSuffix(v, "%"); ok {
			f, err := strconv.ParseFloat(p, 64)
			return f / 100 * base, err == nil
		}
		return svgUserLength(v, 16)
	}
	x, okx := val(f[0], bw)
	y, oky := val(f[1], bh)
	return bx + x, by + y, okx && oky
}

// svgShapeLength returns the length of the outline of a basic shape, 0
// when it is not one.
func svgShapeLength(name string, attrs [][2]string) float64 {
	get := func(k string) float64 {
		for _, a := range attrs {
			if a[0] == k {
				return svgNum(a[1])
			}
		}
		return 0
	}
	switch name {
	case "path":
		for _, a := range attrs {
			if a[0] == "d" {
				return svg.PathLength(a[1])
			}
		}
	case "polygon", "polyline":
		for _, a := range attrs {
			if a[0] == "points" {
				d := "M" + a[1]
				if name == "polygon" {
					d += "z"
				}
				return svg.PathLength(d)
			}
		}
	case "line":
		return math.Hypot(get("x2")-get("x1"), get("y2")-get("y1"))
	case "rect":
		return 2 * (get("width") + get("height"))
	case "circle":
		return 2 * math.Pi * get("r")
	case "ellipse":
		a, b := get("rx"), get("ry")
		h := (a - b) * (a - b) / ((a + b) * (a + b))
		return math.Pi * (a + b) * (1 + 3*h/(10+math.Sqrt(4-3*h)))
	}
	return 0
}

// paint returns a value of fill or stroke as the renderer reads it: a
// reference to a gradient that is there, else the fallback colour after it,
// or none.
func (w *svgWriter) paint(v string) string {
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(strings.ToLower(v), "url(") {
		return v
	}
	fallback := ""
	u := css.URL(v)
	if i := strings.IndexByte(v, ')'); i >= 0 {
		u, fallback = css.URL(v[:i+1]), strings.TrimSpace(v[i+1:])
	}
	u = strings.TrimSpace(u)
	var ref *xhtml.Node
	id, local := strings.CutPrefix(u, "#")
	if local {
		if ref = svgByFragment(w.root(), id); ref != nil {
			id = attrOf(ref, "id")
		}
	} else if u != "" {
		// In another file: written into the definitions with an id of
		// its own.
		r, ext, extURL := w.useRef(u)
		if r != nil && (r.Data == "linearGradient" || r.Data == "radialGradient") {
			if id = w.extDef(r, ext, extURL); id != "" {
				ref = r
				oldExt, oldURL := w.ext, w.extURL
				w.ext, w.extURL = ext, extURL
				defer func() { w.ext, w.extURL = oldExt, oldURL }()
			}
		}
	}
	if ref != nil || local {
		if ref != nil {
			// A gradient that cannot be drawn, as its transform has no
			// inverse, is as if it were not there.
			if t := strings.TrimSpace(attrOf(ref, "gradientTransform")); t != "" {
				if det, ok := svg.TransformDet(t); ok && math.Abs(det) < 1e-12 {
					ref = nil
				}
			}
		}
		if ref != nil && ref.Namespace == "svg" && (ref.Data == "linearGradient" || ref.Data == "radialGradient") {
			// oksvg draws nothing for a gradient of one stop, which is
			// the colour of that stop; without stops it is none.
			stops := w.stops(ref)
			switch len(stops) {
			case 0:
				return "none"
			case 1:
				col := stops[0].color
				if col == "" {
					col = "black"
				}
				if c, cur, ok := css.ParseColor(col); ok && !cur {
					if op := stops[0].opacity; op != "" {
						if f, err := strconv.ParseFloat(strings.TrimSpace(op), 64); err == nil {
							c.A = uint8(math.Round(float64(c.A) * min(1, max(0, f))))
						}
					}
					return svgColorString(c)
				}
			}
			return "url(#" + id + ")"
		}
	}
	if fallback == "" {
		return "none"
	}
	return fallback
}

// svgStrokeBox are the reference boxes of clip-path that are the stroke
// box of an SVG element, which has no CSS boxes: also the default,
// border-box.
var svgStrokeBox = map[string]bool{"": true, "stroke-box": true, "border-box": true, "margin-box": true}

// svgShapeBox returns the fill box of the SVG element c of attributes
// attrs, or its stroke box: of a group, that of its content.
func svgShapeBox(c *xhtml.Node, attrs [][2]string, stroke bool) (x, y, w, h float64, ok bool) {
	if c.Data == "g" {
		// The union of the boxes of the children, in the user space of
		// the group: of those moved by a translation only.
		x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for k := c.FirstChild; k != nil; k = k.NextSibling {
			if k.Type != xhtml.ElementNode || k.Namespace != "svg" {
				continue
			}
			var ka [][2]string
			for _, a := range k.Attr {
				ka = append(ka, [2]string{attrName(a), a.Val})
			}
			kx, ky, kw, kh, ok := svgShapeBox(k, ka, stroke)
			if !ok {
				return 0, 0, 0, 0, false
			}
			if t := strings.TrimSpace(attrOf(k, "transform")); t != "" {
				m := translateRe.FindStringSubmatch(t)
				if m == nil {
					return 0, 0, 0, 0, false
				}
				f := strings.Fields(strings.ReplaceAll(m[1], ",", " "))
				kx += svgNum(f[0])
				if len(f) > 1 {
					ky += svgNum(f[1])
				}
			}
			x0, y0, x1, y1 = min(x0, kx), min(y0, ky), max(x1, kx+kw), max(y1, ky+kh)
		}
		if x0 > x1 {
			return 0, 0, 0, 0, false
		}
		return x0, y0, x1 - x0, y1 - y0, true
	}
	if x, y, w, h, ok = svgBBox(c.Data, attrs); !ok || !stroke || c.Data == "line" {
		return x, y, w, h, ok
	}
	// The stroke reaches half its width out of the fill box of a
	// rectangle or an ellipse, also at the corners of a rectangle.
	paint, sw := "none", 1.0
	for _, a := range attrs {
		switch a[0] {
		case "stroke":
			paint = strings.TrimSpace(a[1])
		case "stroke-width":
			if f, ok := svgUserLength(a[1], 16); ok && !strings.HasSuffix(a[1], "%") {
				sw = f
			}
		}
	}
	if paint != "none" && paint != "" && sw > 0 {
		x, y, w, h = x-sw/2, y-sw/2, w+sw, h+sw
	}
	return x, y, w, h, true
}

// translateRe matches a transform that is one translation.
var translateRe = regexp.MustCompile(`^translate\(\s*([-+0-9.eE]+(?:[\s,]+[-+0-9.eE]+)?)\s*\)$`)

// svgBBox returns the bounding box of a shape of attributes attrs, false
// when it is not a shape whose box is known.
func svgBBox(name string, attrs [][2]string) (x, y, w, h float64, ok bool) {
	get := func(k string) float64 {
		for _, a := range attrs {
			if a[0] == k {
				return svgNum(a[1])
			}
		}
		return 0
	}
	switch name {
	case "rect", "image", "foreignObject":
		return get("x"), get("y"), get("width"), get("height"), true
	case "circle":
		r := get("r")
		return get("cx") - r, get("cy") - r, 2 * r, 2 * r, true
	case "ellipse":
		rx, ry := get("rx"), get("ry")
		return get("cx") - rx, get("cy") - ry, 2 * rx, 2 * ry, true
	case "line":
		x1, y1, x2, y2 := get("x1"), get("y1"), get("x2"), get("y2")
		return min(x1, x2), min(y1, y2), math.Abs(x2 - x1), math.Abs(y2 - y1), true
	case "path", "polyline", "polygon":
		x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, s := range svg.Flatten(svgShapeD(name, attrs)) {
			for _, p := range s.Pts {
				x0, y0, x1, y1 = min(x0, p[0]), min(y0, p[1]), max(x1, p[0]), max(y1, p[1])
			}
		}
		if x0 > x1 {
			return 0, 0, 0, 0, false
		}
		return x0, y0, x1 - x0, y1 - y0, true
	}
	return 0, 0, 0, 0, false
}

// clipShape writes a clipPath for a basic shape v of clip-path on an
// element with attributes attrs, and returns the url() of it; "" when it
// cannot be drawn.
func (w *svgWriter) clipShape(c *xhtml.Node, attrs [][2]string, v string) string {
	st := w.st
	if st == nil {
		return ""
	}
	cp, ok := st.parseClipPath(v, w.d.baseURL)
	if !ok || cp == nil || cp.url != "" {
		return ""
	}
	var x, y, bw, bh float64
	if cp.box == "view-box" {
		bw, bh = w.vp[0], w.vp[1]
	} else if x, y, bw, bh, ok = svgShapeBox(c, attrs, svgStrokeBox[cp.box]); !ok {
		return ""
	}
	w.ids++
	id := fmt.Sprintf("w4w-clip-%d", w.ids)
	if cp.shape == nil {
		fmt.Fprintf(&w.b, `<clipPath id="%s"><rect x="%s" y="%s" width="%s" height="%s"/></clipPath>`, id, numStr(x), numStr(y), numStr(bw), numStr(bh))
		return "url(#" + id + ")"
	}
	sc := st.scale
	if sc <= 0 {
		sc = 1
	}
	if k := cp.shape.kind; k == "circle" || k == "ellipse" {
		// As an <ellipse>, drawn as the renderer draws those.
		cx, cy, rx, ry, ok := cp.shape.ellipse(Rect{x * sc, y * sc, bw * sc, bh * sc})
		if !ok {
			fmt.Fprintf(&w.b, `<clipPath id="%s"></clipPath>`, id)
		} else {
			fmt.Fprintf(&w.b, `<clipPath id="%s"><ellipse cx="%s" cy="%s" rx="%s" ry="%s"/></clipPath>`, id, numStr(cx/sc), numStr(cy/sc), numStr(rx/sc), numStr(ry/sc))
		}
		return "url(#" + id + ")"
	}
	polys, evenOdd := cp.shape.paths(Rect{x * sc, y * sc, bw * sc, bh * sc})
	var d strings.Builder
	for _, poly := range polys {
		for i, p := range poly {
			if i == 0 {
				d.WriteString("M")
			} else {
				d.WriteString("L")
			}
			fmt.Fprintf(&d, "%s %s ", numStr(p.X/sc), numStr(p.Y/sc))
		}
		d.WriteString("Z ")
	}
	rule := "nonzero"
	if evenOdd {
		rule = "evenodd"
	}
	fmt.Fprintf(&w.b, `<clipPath id="%s"><path d="%s" clip-rule="%s"/></clipPath>`, id, strings.TrimSpace(d.String()), rule)
	return "url(#" + id + ")"
}

type svgStop struct{ color, opacity string }

// stops returns the stops of the gradient g, or of the one it refers to
// with href when it has none.
func (w *svgWriter) stops(g *xhtml.Node) (out []svgStop) {
	r := stopsOf(w.gradients(g))
	if r.n == nil {
		return nil
	}
	w.inDoc(r, func() {
		for k := r.n.FirstChild; k != nil; k = k.NextSibling {
			if k.Type != xhtml.ElementNode || k.Namespace != "svg" || k.Data != "stop" {
				continue
			}
			props, _ := w.props(k, svgEnv{color: css.Color{A: 255}, fs: 16})
			st := svgStop{color: attrOf(k, "stop-color"), opacity: attrOf(k, "stop-opacity")}
			if v, ok := props["stop-color"]; ok {
				st.color = v
			}
			if v, ok := props["stop-opacity"]; ok {
				st.opacity = v
			}
			out = append(out, st)
		}
	})
	return out
}

// cssTransformOfSVG reads the transform attribute of an outer svg element,
// in the SVG syntax or the CSS one, as a CSS transform: lengths without a
// unit are pixels, angles without one degrees, and rotate() about a point
// turns about it. It returns false for a value that is neither.
func cssTransformOfSVG(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" || strings.EqualFold(v, "none") {
		return "none", v != ""
	}
	unit := func(a, u string) string {
		if _, err := strconv.ParseFloat(a, 64); err == nil {
			return a + u
		}
		return a
	}
	var out []string
	rest := v
	for rest = strings.TrimLeft(rest, " \t\r\n,"); rest != ""; rest = strings.TrimLeft(rest, " \t\r\n,") {
		open := strings.IndexByte(rest, '(')
		end := strings.IndexByte(rest, ')')
		if open <= 0 || end < open {
			return "", false
		}
		name := strings.ToLower(strings.TrimSpace(rest[:open]))
		args := strings.FieldsFunc(rest[open+1:end], func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\r' || r == '\n' })
		rest = rest[end+1:]
		n := len(args)
		switch name {
		case "matrix":
			if n != 6 {
				return "", false
			}
			out = append(out, "matrix("+strings.Join(args, ",")+")")
		case "translate":
			if n < 1 || n > 2 {
				return "", false
			}
			y := "0"
			if n == 2 {
				y = args[1]
			}
			out = append(out, "translate("+unit(args[0], "px")+","+unit(y, "px")+")")
		case "translatex", "translatey":
			if n != 1 {
				return "", false
			}
			out = append(out, name+"("+unit(args[0], "px")+")")
		case "scale", "scalex", "scaley":
			if n < 1 || n > 2 || name != "scale" && n != 1 {
				return "", false
			}
			out = append(out, name+"("+strings.Join(args, ",")+")")
		case "rotate":
			switch n {
			case 1:
				out = append(out, "rotate("+unit(args[0], "deg")+")")
			case 3:
				cx, cy := unit(args[1], "px"), unit(args[2], "px")
				out = append(out, "translate("+cx+","+cy+")", "rotate("+unit(args[0], "deg")+")", "translate(calc(-1 * "+cx+"),calc(-1 * "+cy+"))")
			default:
				return "", false
			}
		case "skewx", "skewy", "skew":
			if n < 1 || n > 2 || name != "skew" && n != 1 {
				return "", false
			}
			for i := range args {
				args[i] = unit(args[i], "deg")
			}
			out = append(out, name+"("+strings.Join(args, ",")+")")
		default:
			return "", false
		}
	}
	return strings.Join(out, " "), len(out) > 0
}

// withoutBox returns a style attribute without the declarations that the
// CSS box of an outer svg element has: its transform, and for an inline
// one its background, which the page paints.
func withoutBox(style string, inline bool) string {
	var b strings.Builder
	for _, d := range css.ParseInline(style) {
		switch strings.ToLower(d.Prop) {
		case "transform", "translate", "rotate", "scale", "transform-origin", "transform-box":
			continue
		case "background", "background-color", "background-image":
			if inline {
				continue
			}
		}
		b.WriteString(d.Prop + ":" + d.Value)
		if d.Important {
			b.WriteString(" !important")
		}
		b.WriteString(";")
	}
	return b.String()
}

// svgByFragment returns the element that the fragment frag of a URL names:
// by its id as it is written, or else with its percent escapes decoded.
func svgByFragment(root *xhtml.Node, frag string) *xhtml.Node {
	n := elementByID(root, frag)
	if n == nil && strings.Contains(frag, "%") {
		if id, err := url.PathUnescape(frag); err == nil {
			n = elementByID(root, id)
		}
	}
	return n
}

// shadowed returns a copy of the element ref for a <use> to draw, in a tree
// of its own: the elements around ref where it is count for no selector.
func (w *svgWriter) shadowed(ref *xhtml.Node) *xhtml.Node {
	if c := w.shadows[ref]; c != nil {
		return c
	}
	var clone func(n *xhtml.Node) *xhtml.Node
	clone = func(n *xhtml.Node) *xhtml.Node {
		c := &xhtml.Node{Type: n.Type, DataAtom: n.DataAtom, Data: n.Data, Namespace: n.Namespace, Attr: n.Attr}
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			c.AppendChild(clone(k))
		}
		return c
	}
	c := clone(ref)
	(&xhtml.Node{Type: xhtml.ElementNode, Data: "#shadow-root"}).AppendChild(c)
	if w.shadows == nil {
		w.shadows = map[*xhtml.Node]*xhtml.Node{}
	}
	w.shadows[ref] = c
	return c
}

// markerRef is useRef for the marker at u, which may be in a data: URL.
func (w *svgWriter) markerRef(u string) (ref, ext *xhtml.Node, extURL string) {
	src, id, ok := svg.DataSVG(u)
	if !ok || id == "" {
		return w.useRef(u)
	}
	ext = w.d.svgTree(src)
	return elementByID(ext, id), ext, u
}

// useRef returns the element that the href of a <use> refers to: in the
// document written, or in an SVG file, which is loaded as an image is,
// with the root and the URL of that file. Without a fragment the root
// element of the file is meant.
func (w *svgWriter) useRef(href string) (ref, ext *xhtml.Node, extURL string) {
	if href == "" || href == "#" || strings.HasPrefix(strings.ToLower(href), "data:") {
		// As in browsers, <use> loads no data: URLs.
		return nil, nil, ""
	}
	base, id, _ := strings.Cut(href, "#")
	if base == "" {
		return svgByFragment(w.root(), id), w.ext, w.extURL
	}
	u := resolveURL(w.base(), base)
	if i := strings.IndexByte(u, '#'); i >= 0 {
		u = u[:i]
	}
	if u == w.extURL && w.ext != nil {
		ext = w.ext
	} else if w.ext == nil && w.d.isPageURL(u) {
		ext = nil
	} else {
		img := w.d.Images[u]
		if img == nil {
			w.d.wantImage(u)
			return nil, nil, ""
		}
		si, ok := img.(*svg.Image)
		if !ok || si.Src == "" {
			return nil, nil, ""
		}
		ext, extURL = w.d.svgTree(si.Src), u
	}
	r := ext
	if r == nil {
		r = w.d.Root
	}
	if id != "" {
		return svgByFragment(r, id), ext, extURL
	}
	for c := r.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xhtml.ElementNode {
			return c, ext, extURL
		}
	}
	return nil, nil, ""
}

// extDef writes the element ref of the file ext at extURL into the
// definitions, once, and returns the id it has there.
func (w *svgWriter) extDef(ref, ext *xhtml.Node, extURL string) string {
	if id, ok := w.defIDs[ref]; ok {
		return id
	}
	w.ids++
	id := fmt.Sprintf("w4w-ext-%d", w.ids)
	if w.defIDs == nil {
		w.defIDs = map[*xhtml.Node]string{}
	}
	w.defIDs[ref] = id
	oldExt, oldURL := w.ext, w.extURL
	w.ext, w.extURL = ext, extURL
	start := w.b.Len()
	w.element(ref, svgEnv{color: css.Color{A: 255}, fs: 16}, false, nil)
	el := w.b.String()[start:]
	w.ext, w.extURL = oldExt, oldURL
	// Taken out of the output again, into the definitions.
	written := w.b.String()[:start]
	w.b.Reset()
	w.b.WriteString(written)
	if own := attrOf(ref, "id"); own != "" {
		el = strings.Replace(el, `id="`+html.EscapeString(own)+`"`, `id="`+id+`"`, 1)
	} else {
		el = strings.Replace(el, ">", ` id="`+id+`">`, 1)
	}
	w.defs.WriteString(el)
	return id
}
