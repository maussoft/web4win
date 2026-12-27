package engine

import (
	"fmt"
	"image/color"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
	"golang.org/x/net/html"
)

// The SVG elements that clip-path: url() and mask-image: url() refer to
// are drawn as SVG images of their content, in the user space of the box
// that refers to them: its border box, in CSS pixels.

// clipPathRef returns the clip of an SVG <clipPath> that the URL u refers
// to, for a box of geometry gm with sc device pixels per CSS pixel. It reports false when there is no such
// element, which does not clip.
func (p *painter) clipPathRef(u string, gm geom, sc float64) (MaskClip, bool) {
	n, root := p.svgRef(u)
	if n == nil || n.Data != "clipPath" {
		return MaskClip{}, false
	}
	box, _ := gm.refBox("border-box")
	if c, ok := p.clipPathShape(n, box, sc); ok {
		return c, true
	}
	var b strings.Builder
	q := *p
	q.svgVP = [2]float64{box.W / sc, box.H / sc}
	if strings.EqualFold(attrOf(n, "clipPathUnits"), "objectBoundingBox") {
		q.svgVP = [2]float64{1, 1}
	}
	q.svgChildren(&b, root, n, true, map[*html.Node]bool{n: true})
	content := b.String()
	if r := clipRuleAttr(n, true); r != "" {
		content = "<g" + r + ">" + content + "</g>"
	}
	if strings.EqualFold(attrOf(n, "clipPathUnits"), "objectBoundingBox") {
		content = fmt.Sprintf(`<g transform="matrix(%s 0 0 %s 0 0)">`, ftoa(box.W/sc), ftoa(box.H/sc)) + content + `</g>`
	}
	if t := attrOf(n, "transform"); t != "" {
		// In user units, also when the content is in those of the box.
		content = `<g transform="` + html.EscapeString(t) + `">` + content + `</g>`
	}
	ops := p.svgOps(root, content, box, p.clipArea(box), sc)
	if ops == nil {
		ops = []Op{}
	}
	return MaskClip{Ops: ops}, true
}

// nestedClip returns the URL of the clip path that clips the <clipPath>
// that the URL u refers to, "" for none.
func (p *painter) nestedClip(u string) string {
	n, _ := p.svgRef(u)
	if n == nil || n.Data != "clipPath" {
		return ""
	}
	return css.URL(strings.TrimSpace(svgStyleAttr(n, "clip-path")))
}

// clipPathShape returns the clip of a <clipPath> n that is one plain
// <path> in the user space of the box, as the polygons a path() of
// clip-path gives: drawn the same way, the two clip the same pixels. It
// reports false for other clip paths, which are drawn as SVG images.
func (p *painter) clipPathShape(n *html.Node, box Rect, sc float64) (MaskClip, bool) {
	plain := func(e *html.Node, keys ...string) bool {
		for _, a := range e.Attr {
			switch a.Key {
			case "id", "clip-rule", "clipPathUnits", "fill", "stroke", "fill-rule":
				continue
			}
			if !slices.Contains(keys, a.Key) {
				return false
			}
		}
		return true
	}
	styled := func(e *html.Node) bool {
		if p.l.doc.index == nil {
			return false
		}
		for _, r := range p.l.doc.index.match(e, nil) {
			if !r.ua {
				return true
			}
		}
		return false
	}
	if !plain(n) || styled(n) {
		return MaskClip{}, false
	}
	var path *html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch {
		case c.Type == html.TextNode && strings.TrimSpace(c.Data) == "", c.Type == html.CommentNode:
		case c.Type == html.ElementNode && c.Namespace == "svg" && c.Data == "path" && path == nil:
			path = c
		default:
			return MaskClip{}, false
		}
	}
	if path == nil || !plain(path, "d") || styled(path) {
		return MaskClip{}, false
	}
	cmds, ok := parsePathData(attrOf(path, "d"))
	if !ok || len(cmds) == 0 {
		return MaskClip{}, false
	}
	paths := flattenPath(cmds, Rect{0, 0, box.W / sc, box.H / sc})
	for _, ps := range paths {
		for i, q := range ps {
			ps[i] = Point{box.X + q.X*sc, box.Y + q.Y*sc}
		}
	}
	rule := attrOf(path, "clip-rule")
	if rule == "" {
		rule = attrOf(n, "clip-rule")
	}
	return MaskClip{Paths: paths, EvenOdd: rule == "evenodd"}, true
}

// clipArea returns the area that a clip or mask of SVG content is drawn
// in for a box r: the box with as much room around it again, in which
// the content of the box and its shadows are, mostly.
func (p *painter) clipArea(r Rect) Rect {
	return Rect{math.Floor(r.X - r.W - 50), math.Floor(r.Y - r.H - 50), math.Ceil(r.W*3 + 100), math.Ceil(r.H*3 + 100)}
}

// svgMaskOps returns the operations that draw an SVG <mask> for a box of
// style st and geometry gm.
func (p *painter) svgMaskOps(st *Style, root, n *html.Node, gm geom) []Op {
	box, _ := gm.refBox("border-box")
	sc := st.scale
	bw, bh := box.W/sc, box.H/sc
	// The mask region, by default 10% larger than the box on each side.
	userSpace := strings.EqualFold(attrOf(n, "maskUnits"), "userSpaceOnUse")
	reg := func(name string, def float64, of float64) float64 {
		v := attrOf(n, name)
		if v == "" {
			return def * of
		}
		if strings.HasSuffix(v, "%") {
			f, _ := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64)
			return f / 100 * of
		}
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, "px"), 64)
		if err != nil {
			return def * of
		}
		if userSpace {
			return f
		}
		return f * of
	}
	rx, ry := reg("x", -0.1, bw), reg("y", -0.1, bh)
	rw, rh := reg("width", 1.2, bw), reg("height", 1.2, bh)
	region := Rect{box.X + rx*sc, box.Y + ry*sc, rw * sc, rh * sc}
	var b strings.Builder
	q := *p
	q.svgVP, q.svgSt = [2]float64{bw, bh}, st
	if strings.EqualFold(attrOf(n, "maskContentUnits"), "objectBoundingBox") {
		q.svgVP = [2]float64{1, 1}
	}
	q.svgChildren(&b, root, n, false, map[*html.Node]bool{n: true})
	content := b.String()
	if strings.EqualFold(attrOf(n, "maskContentUnits"), "objectBoundingBox") {
		content = fmt.Sprintf(`<g transform="matrix(%s 0 0 %s 0 0)">`, ftoa(bw), ftoa(bh)) + content + `</g>`
	}
	area := p.clipArea(box).Intersect(region)
	area = Rect{math.Floor(area.X), math.Floor(area.Y), math.Ceil(area.W), math.Ceil(area.H)}
	if area.W <= 0 || area.H <= 0 {
		return []Op{}
	}
	ops := p.svgOps(root, content, box, area, sc)
	if ops == nil {
		return []Op{}
	}
	return append(append([]Op{{Kind: OpClip, R: region, Fixed: p.fixed}}, ops...), Op{Kind: OpUnclip, Fixed: p.fixed})
}

// svgOps returns the operations that draw the SVG content, in the user
// space of a box r, in the area a, with sc device pixels per unit.
func (p *painter) svgOps(root *html.Node, content string, r, a Rect, sc float64) []Op {
	a = Rect{math.Floor(a.X), math.Floor(a.Y), math.Ceil(a.W), math.Ceil(a.H)}
	w, h := int(a.W), int(a.H)
	if w <= 0 || h <= 0 || w > 4096 || h > 4096 {
		return nil
	}
	src := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="%s %s %s %s" preserveAspectRatio="none">%s%s</svg>`,
		ftoa((a.X-r.X)/sc), ftoa((a.Y-r.Y)/sc), ftoa(a.W/sc), ftoa(a.H/sc), svgDefs(root), content)
	img, err := svg.RenderFill(src, w, h, sc, color.RGBA{A: 255})
	if err != nil || img == nil {
		return nil
	}
	return []Op{{Kind: OpImage, R: a, Img: img, Fixed: p.fixed}}
}

// svgDefs returns the gradients and patterns of the document root,
// which content drawn by svgOps may refer to.
func svgDefs(root *html.Node) string {
	var b strings.Builder
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && c.Namespace == "svg" {
				switch c.Data {
				case "linearGradient", "radialGradient", "pattern":
					html.Render(&b, c)
					continue
				}
			}
			walk(c)
		}
	}
	if root != nil {
		walk(root)
	}
	if b.Len() == 0 {
		return ""
	}
	return "<defs>" + b.String() + "</defs>"
}

// svgChildren writes the children of the SVG element n. For a clip path
// only their shapes count: they are filled black, by their clip-rule, and
// not stroked. A <use> is replaced by what it refers to; seen keeps the
// elements on the way, against loops.
func (p *painter) svgChildren(b *strings.Builder, root, n *html.Node, clip bool, seen map[*html.Node]bool) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		p.svgElement(b, root, c, clip, seen)
	}
}

func (p *painter) svgElement(b *strings.Builder, root, c *html.Node, clip bool, seen map[*html.Node]bool) {
	if seen[c] || strings.EqualFold(svgStyleAttr(c, "display"), "none") {
		return
	}
	switch c.Data {
	case "use":
		href := attrOf(c, "href")
		if href == "" {
			href = attrOf(c, "xlink:href")
		}
		ref := elementByID(root, strings.TrimPrefix(href, "#"))
		if ref == nil || !strings.HasPrefix(href, "#") {
			return
		}
		x, _ := strconv.ParseFloat(strings.TrimSuffix(attrOf(c, "x"), "px"), 64)
		y, _ := strconv.ParseFloat(strings.TrimSuffix(attrOf(c, "y"), "px"), 64)
		t := attrOf(c, "transform")
		fmt.Fprintf(b, `<g transform="%s translate(%s %s)"%s>`, html.EscapeString(t), ftoa(x), ftoa(y), clipRuleAttr(c, clip))
		seen[c] = true
		p.svgElement(b, root, ref, clip, seen)
		delete(seen, c)
		b.WriteString("</g>")
		return
	case "title", "desc", "metadata", "script", "style", "linearGradient", "radialGradient", "pattern", "clipPath", "mask", "filter":
		return
	}
	if !clip {
		seen[c] = true
		defer delete(seen, c)
		var tag strings.Builder
		tag.WriteString("<" + c.Data)
		for _, a := range c.Attr {
			v := p.svgPct(a.Key, a.Val)
			if a.Key == "clip-path" && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(v)), "url(") {
				// A CSS shape, as a <clipPath> before the element.
				if v = p.svgClipShape(b, c, v); v == "" {
					continue
				}
			}
			fmt.Fprintf(&tag, ` %s="%s"`, attrName(a), html.EscapeString(v))
		}
		b.WriteString(tag.String() + ">")
		for k := c.FirstChild; k != nil; k = k.NextSibling {
			if k.Type == html.TextNode {
				b.WriteString(html.EscapeString(k.Data))
			} else if k.Type == html.ElementNode {
				p.svgElement(b, root, k, clip, seen)
			}
		}
		b.WriteString("</" + c.Data + ">")
		return
	}
	switch c.Data {
	case "rect", "circle", "ellipse", "path", "polygon", "polyline", "line", "g":
	case "text":
		b.WriteString(p.l.doc.svgTextMarkup(c, p.l.fonts, p.svgVP, true))
		return
	default:
		return // what is not a shape is not drawn
	}
	if v := svgStyleAttr(c, "visibility"); v == "hidden" || v == "collapse" {
		if c.Data != "g" {
			return
		}
	}
	seen[c] = true
	defer delete(seen, c)
	b.WriteString("<" + c.Data)
	for _, a := range c.Attr {
		switch a.Key {
		case "fill", "stroke", "style", "opacity", "fill-opacity", "stroke-width", "fill-rule", "clip-rule", "class", "id", "filter", "mask", "clip-path":
			continue
		}
		fmt.Fprintf(b, ` %s="%s"`, attrName(a), html.EscapeString(p.svgPct(a.Key, a.Val)))
	}
	// Geometry given in the style attribute, as CSS properties.
	for _, prop := range []string{"x", "y", "width", "height", "cx", "cy", "r", "rx", "ry", "d", "transform"} {
		if v := styleProp(c, prop); v != "" {
			fmt.Fprintf(b, ` %s="%s"`, prop, html.EscapeString(strings.TrimSuffix(css.Unquote(v), "px")))
		}
	}
	b.WriteString(` fill="#000" stroke="none"` + clipRuleAttr(c, true) + ">")
	if c.Data == "g" {
		p.svgChildren(b, root, c, true, seen)
	}
	b.WriteString("</" + c.Data + ">")
}

// svgClipShape writes a <clipPath> for the CSS shape v of clip-path on
// the SVG element c to b, and returns the url() that refers to it; ""
// when it cannot.
func (p *painter) svgClipShape(b *strings.Builder, c *html.Node, v string) string {
	if p.svgSt == nil {
		return ""
	}
	var attrs [][2]string
	for _, a := range c.Attr {
		attrs = append(attrs, [2]string{attrName(a), p.svgPct(a.Key, a.Val)})
	}
	// The ids are told apart by where they are in the markup.
	w := &svgWriter{d: p.l.doc, st: p.svgSt, vp: p.svgVP, ids: 1e6 + b.Len()}
	u := w.clipShape(c, attrs, v)
	b.WriteString(w.b.String())
	return u
}

// clipRuleAttr returns the fill-rule attribute for the clip-rule of an
// element of a clip path, if it has one.
func clipRuleAttr(c *html.Node, clip bool) string {
	if !clip {
		return ""
	}
	if r := svgStyleAttr(c, "clip-rule"); r == "evenodd" || r == "nonzero" {
		return ` fill-rule="` + r + `"`
	}
	return ""
}

// styleProp returns a property in the style attribute of an element only.
func styleProp(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key != "style" {
			continue
		}
		v := ""
		for _, d := range strings.Split(a.Val, ";") {
			if k, val, ok := strings.Cut(d, ":"); ok && strings.EqualFold(strings.TrimSpace(k), name) {
				v = strings.TrimSpace(val)
			}
		}
		return v
	}
	return ""
}

// attrName returns the name of an attribute as SVG has it.
func attrName(a html.Attribute) string {
	if a.Namespace != "" {
		switch a.Namespace {
		case "xlink", "http://www.w3.org/1999/xlink":
			return "xlink:" + a.Key
		}
	}
	return a.Key
}

// attrOf returns an attribute of an element, or "".
func attrOf(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name || a.Namespace != "" && "xlink:"+a.Key == name {
			return a.Val
		}
	}
	return ""
}

// svgRef returns the SVG element that the URL u refers to by its
// fragment, in the page or in an SVG file, and the root of its document;
// nil when there is none, or the file is not loaded yet.
func (p *painter) svgRef(u string) (n, root *html.Node) {
	i := strings.IndexByte(u, '#')
	if i < 0 {
		return nil, nil
	}
	id := u[i+1:]
	d := p.l.doc
	if p.sameDoc(u) {
		return elementByID(d.Root, id), d.Root
	}
	k := d.svgRefKey(u)
	img := d.Images[k]
	if img == nil {
		d.wantImage(k)
		return nil, nil
	}
	si, ok := img.(*svg.Image)
	if !ok || si.Src == "" {
		return nil, nil
	}
	root = d.svgTree(si.Src)
	return elementByID(root, id), root
}

// svgTree returns the elements of the markup of an SVG file, parsed once.
func (d *Document) svgTree(src string) *html.Node {
	if t, ok := d.svgTrees[src]; ok {
		return t
	}
	root := &html.Node{Type: html.DocumentNode}
	sub, err := ParseXHTML(strings.NewReader(src), "about:blank")
	if err == nil {
		root = sub.Root
		// Markup that is no XML is in the body of a page.
		var el *html.Node
		walkElements(root, func(n *html.Node) {
			if el == nil && n.Namespace == "svg" && n.Data == "svg" {
				el = n
			}
		})
		if el != nil && el.Parent != root {
			el.Parent.RemoveChild(el)
			for root.FirstChild != nil {
				root.RemoveChild(root.FirstChild)
			}
			root.AppendChild(el)
		}
	}
	if d.svgTrees == nil {
		d.svgTrees = map[string]*html.Node{}
		d.svgFiles = map[*html.Node]*Document{}
	}
	d.svgTrees[src], d.svgFiles[root] = root, sub
	return root
}

// svgRules returns the style rules of the SVG file of which svgTree
// returned root: its elements have those, not those of the page. target is
// its element that is referred to.
func (d *Document) svgRules(root, target *html.Node) *ruleIndex {
	sub := d.svgFiles[root]
	if sub == nil {
		return nil
	}
	if sub.index == nil {
		sub.cascade(d.fonts, d.mediaEnv.Width, d.mediaEnv.Height, 1)
	}
	if sub.index != nil {
		sub.index.ctx.target = target
	}
	return sub.index
}

// svgPct resolves a percentage in an attribute of a length of SVG content
// that clips or masks a box: of the width or height of its user space,
// svgVP, or of the diagonal for a radius.
func (p *painter) svgPct(name, v string) string {
	t := strings.TrimSpace(v)
	if !strings.HasSuffix(t, "%") || p.svgVP == [2]float64{} {
		return v
	}
	f, err := strconv.ParseFloat(strings.TrimSuffix(t, "%"), 64)
	if err != nil {
		return v
	}
	w, h := p.svgVP[0], p.svgVP[1]
	switch name {
	case "x", "cx", "width", "x1", "x2", "rx":
		return ftoa(f / 100 * w)
	case "y", "cy", "height", "y1", "y2", "ry":
		return ftoa(f / 100 * h)
	case "r":
		return ftoa(f / 100 * math.Hypot(w, h) / math.Sqrt2)
	}
	return v
}
