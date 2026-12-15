package engine

import (
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
	xhtml "golang.org/x/net/html"
)

// The HTML content of a foreignObject is laid out as a page of its own,
// as large as the foreignObject, at the resolution it is shown at. It is
// drawn into an image, which the SVG around it draws at its place, as an
// <image>: so it is transformed, clipped, masked, filtered and painted
// over as any other SVG content.

// OpDrawer is a FontSource that draws operations with its fonts, the part
// of the page from (0, 0) to (w, h), into an image that starts out
// transparent. Without it, HTML content in SVG is not drawn.
type OpDrawer interface {
	DrawOps(ops []Op, w, h int) *image.RGBA
}

const (
	// maxForeign is how many foreignObjects are drawn in each other, and
	// maxForeignCount how many in one inline <svg>: a <use> can multiply
	// them.
	maxForeign      = 4
	maxForeignCount = 500
	// maxForeignSide is the largest image of one, in pixels per side.
	maxForeignSide = 4096
)

// svgHintProps are the presentation attributes of SVG elements that HTML
// content in them inherits, or that the box of a foreignObject has.
var svgHintProps = map[string]bool{"color": true, "direction": true, "font-family": true, "font-size": true, "font-style": true,
	"font-variant": true, "font-weight": true, "letter-spacing": true, "overflow": true, "text-decoration": true,
	"visibility": true, "word-spacing": true, "writing-mode": true}

// svgHints returns the presentation attributes of the SVG element c as
// declarations, as hints does for HTML.
func svgHints(c *xhtml.Node) []css.Decl {
	var out []css.Decl
	for _, a := range c.Attr {
		if a.Namespace != "" || !svgHintProps[a.Key] {
			continue
		}
		v := strings.TrimSpace(a.Val)
		if _, ok := css.Number(v); ok && strings.HasSuffix(a.Key, "e") || ok && strings.HasSuffix(a.Key, "-spacing") {
			v += "px" // a length in user units
		}
		out = append(out, css.Decl{Prop: a.Key, Value: v})
	}
	return out
}

// foreignStyles computes the styles of the foreignObject fo and of its
// content, and returns that of its parent: res device pixels are one unit
// of its user space. chain are the elements from the root of the document
// down to it, which are not those around it when a <use> refers to it.
func (d *Document) foreignStyles(chain []*xhtml.Node, fonts FontSource, res float64) (map[*xhtml.Node]*nodeStyle, *Style) {
	if ns := d.styles[parentSVG(chain)]; ns != nil {
		// The zoom of the elements around it is in res already.
		res *= d.styleKey[2] / max(ns.st.scale, 1e-9)
	}
	k := res / max(d.styleKey[2], 1e-9)
	parent := rootStyle(d.styleKey[0]*k, d.styleKey[1]*k, res)
	parent.fonts = newStyleFonts(fonts, d)
	old, states := d.styles, d.layoutStates
	d.styles = map[*xhtml.Node]*nodeStyle{}
	defer func() { d.styles, d.layoutStates = old, states }()
	cx := &cascader{d: d}
	for i, c := range chain {
		cx.anc.at(c)
		cx.alone = i < len(chain)-1
		legend := false
		cx.element(c, parent, i == 0, &legend)
		if cx.alone {
			parent = d.styles[c].st
		}
	}
	return d.styles, parent
}

// foreign writes the HTML content of the foreignObject c, with the
// width and height of attrs, as the path that stands in for its image.
// env is its environment and t its own transform with its place.
func (w *svgWriter) foreign(c *xhtml.Node, env svgEnv, width, height float64) {
	dr, ok := w.fonts.(OpDrawer)
	d := w.d
	if !ok || d.index == nil || width <= 0 || height <= 0 || d.foreign >= maxForeign || w.foreigns >= maxForeignCount {
		return
	}
	html := false
	for k := c.FirstChild; k != nil; k = k.NextSibling {
		html = html || k.Type == xhtml.ElementNode || k.Type == xhtml.TextNode && strings.TrimSpace(k.Data) != ""
	}
	if !html {
		return
	}
	for _, o := range d.foreignIn {
		if o == c {
			return // in itself, by a <use>
		}
	}
	// How the user space of the foreignObject maps to the pixels of the
	// viewport, and how many of them a unit is.
	m, ok := w.device(env.ctm)
	if !ok {
		return
	}
	sx, sy := math.Hypot(m[0], m[1]), math.Hypot(m[2], m[3])
	res := max(sx, sy) * w.zoom
	if res <= 0 || math.IsInf(res, 0) || math.IsNaN(res) {
		return
	}
	res = min(res, 64, maxForeignSide/max(width, height))
	w.foreigns++
	d.foreign++
	d.foreignIn = append(d.foreignIn, c)
	wanted := len(d.wanted)
	defer func() {
		d.foreign--
		d.foreignIn = d.foreignIn[:len(d.foreignIn)-1]
		w.pending = w.pending || len(d.wanted) > wanted
	}()

	// The elements around it: those of the document around the root of
	// the SVG, and those written up to here.
	var chain []*xhtml.Node
	if len(w.path) > 0 {
		for p := parentElement(w.path[0]); p != nil; p = parentElement(p) {
			chain = append([]*xhtml.Node{p}, chain...)
		}
	}
	chain = append(chain, w.path...)
	if len(chain) == 0 || chain[len(chain)-1] != c {
		chain = append(chain, c)
	}
	styles, parent := d.foreignStyles(chain, w.fonts, res)
	ns := styles[c]
	if ns == nil || ns.st.Display == "none" {
		return
	}
	// A block container of its size, and a stacking context that its
	// positioned content is placed in; the effects on it are drawn with
	// the SVG.
	st := ns.st.inherit()
	st.Display, st.Position, st.ZAuto, st.Isolated = "block", "relative", false, true
	st.Width, st.Height = css.Px(width*res), css.Px(height*res)
	st.BgColor, st.Bg = ns.st.BgColor, ns.st.Bg
	st.Overflow, st.OvClip = ns.st.Overflow, ns.st.OvClip
	ns.st = st
	ops, links := d.layoutForeign(c, styles, parent, w.fonts, width*res, height*res, res)

	// The image has its pixels where those of the viewport are, when it
	// is only moved and scaled: text and edges stay sharp. It is as large
	// as what is drawn, in and around the viewport.
	fx, fy := 0.0, 0.0
	if m[1] == 0 && m[2] == 0 && m[0] == m[3] && m[0] > 0 {
		ox, oy := m[4]*w.zoom, m[5]*w.zoom
		fx, fy = ox-math.Round(ox), oy-math.Round(oy)
	}
	x0, y0, x1, y1 := OpsBounds(ops, 0, 0)
	if x0 > x1 || y0 > y1 {
		return
	}
	if inv, ok := m.invert(); ok {
		pad := max(w.size[0]/2, w.size[1]/2, 256)
		a := mapBounds(inv, Rect{-pad, -pad, w.size[0] + 2*pad, w.size[1] + 2*pad})
		x0, y0 = max(x0, a.X*res), max(y0, a.Y*res)
		x1, y1 = min(x1, a.Right()*res), min(y1, a.Bottom()*res)
	}
	x0, y0, x1, y1 = math.Floor(x0+fx), math.Floor(y0+fy), math.Ceil(x1+fx), math.Ceil(y1+fy)
	iw, ih := min(x1-x0, maxForeignSide), min(y1-y0, maxForeignSide)
	if !(iw >= 1 && ih >= 1) {
		return
	}
	img := dr.DrawOps(translateOps(ops, fx-x0, fy-y0), int(iw), int(ih))
	if img == nil {
		return
	}
	t := fmt.Sprintf("translate(%.9f %.9f) scale(%.9f %.9f)", (x0-fx)/res, (y0-fy)/res, iw/res, ih/res)
	w.b.WriteString(svg.Placed(img, t))
	for _, l := range links {
		r := l.R
		l.R = mapBounds(m, Rect{r.X / res, r.Y / res, r.W / res, r.H / res})
		l.Fixed = false
		w.links = append(w.links, l)
	}
}

// device returns the transform list ctm as the map from the user space to
// the viewport of the root, in CSS pixels.
func (w *svgWriter) device(ctm string) (affine, bool) {
	if strings.TrimSpace(ctm) == "" {
		return identity, true
	}
	m, ok := svg.TransformMatrix(ctm)
	return affine(m), ok
}

// layoutForeign lays out the foreignObject c, of styles styles, w by h
// device pixels large, at res of them per unit of its user space, and
// returns what paints it and the links in it.
func (d *Document) layoutForeign(c *xhtml.Node, styles map[*xhtml.Node]*nodeStyle, parent *Style, fonts FontSource, w, h, res float64) ([]Op, []Link) {
	old := d.styles
	d.styles = styles
	defer func() { d.styles = old }()
	root := parent.inherit()
	root.Display = "block"
	// It is the containing block of fixed boxes too.
	bd := &builder{d: d, styles: styles, transformed: 1}
	bd.buildCounting(c, root)
	bd.transformed = 1
	rb := bd.newBox(kBlock, nil, root)
	rb.kids = bd.build(c, root)
	for _, k := range rb.kids {
		k.parent = rb
	}
	l := &layouter{doc: d, fonts: fonts, fcache: map[string]Font{}, vw: w, vh: h, pvw: w, pvh: h, scale: res, root: rb, quirks: d.Quirks()}
	pk := wmOf(rb.st)
	l.setFrames(rb, pk)
	if swapsAxes(pk.linear()) {
		l.vw, l.vh = h, w
	}
	pageMap := fitMap(pk.linear(), l.vw, l.vh)
	rb.floatList = &floats{}
	l.layoutBlockLevel(rb, 0, 0, l.vw, l.vh, &margins{}, rb.floatList)
	for i := 0; i < len(l.abs) && i < 100000; i++ {
		b := l.abs[i]
		if b.placed {
			continue
		}
		b.placed = true
		l.layoutAbsolute(b)
		absInColumns(b)
		tfAbs(b)
	}
	l.stickyOffsets(rb)
	translations(rb)
	l.vw, l.vh = w, h
	l.toPhysical(rb, pageMap)
	page := &Page{Doc: d, anchors: map[string]float64{}}
	p := &painter{l: l, page: page, linkOf: linkTargets(d)}
	p.ops = &page.Ops
	p.stackingContext(rb)
	return page.Ops, page.Links
}

// OpsBounds returns the area that ops draw in, scrolled by (sx, sy), with
// what the filters of the layers in them add.
func OpsBounds(ops []Op, sx, sy float64) (x0, y0, x1, y1 float64) {
	x0, y0, x1, y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	add := func(x, y float64) {
		x0, y0, x1, y1 = min(x0, x-sx), min(y0, y-sy), max(x1, x-sx), max(y1, y-sy)
	}
	// The layers with filters that are open, with the area before them.
	type layer struct {
		fs             []Filter
		x0, y0, x1, y1 float64
	}
	var open []layer
	for _, o := range ops {
		switch o.Kind {
		case OpLayer:
			open = append(open, layer{o.Filters, x0, y0, x1, y1})
			if o.Filters != nil {
				x0, y0, x1, y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
			}
		case OpLayerEnd:
			if len(open) == 0 {
				continue
			}
			l := open[len(open)-1]
			if open = open[:len(open)-1]; l.fs == nil {
				continue
			}
			m := float64(FilterMargin(l.fs))
			x0, y0, x1, y1 = min(l.x0, x0-m), min(l.y0, y0-m), max(l.x1, x1+m), max(l.y1, y1+m)
			if r, ok := FilterRegion(l.fs); ok {
				add(r.X, r.Y)
				add(r.Right(), r.Bottom())
			}
		case OpFill, OpImage, OpEllipse, OpStroke, OpMask:
			add(o.R.X, o.R.Y)
			add(o.R.X+o.R.W, o.R.Y+o.R.H)
		case OpPoly:
			for _, pt := range o.Pts {
				add(pt.X, pt.Y)
			}
			for _, m := range o.More {
				for _, pt := range m {
					add(pt.X, pt.Y)
				}
			}
		case OpText:
			if o.Font != nil {
				// With room for glyphs that reach out of their advance.
				pad := o.Font.Ascent() + o.Font.Descent() + o.Width
				w := o.Font.Width(o.Text) + o.Spacing*float64(len([]rune(o.Text)))
				if o.Rot%4 != 0 {
					// Turned about its origin, any way.
					add(o.X-w-pad, o.Y-w-pad)
					add(o.X+w+pad, o.Y+w+pad)
					continue
				}
				add(o.X-pad, o.Y-pad)
				add(o.X+w+pad, o.Y+pad)
			}
		}
	}
	return
}

// parentSVG returns the outermost element of the SVG that the last one of
// chain, elements from the root of the document down, is in.
func parentSVG(chain []*xhtml.Node) *xhtml.Node {
	i := len(chain) - 1
	for i > 0 && chain[i-1].Namespace == "svg" {
		i--
	}
	return chain[i]
}
