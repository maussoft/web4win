package engine

import (
	"math"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Nested documents: <iframe>, <frame>, and <object> and <embed> with an
// HTML document. Each is a Document of its own, laid out in the content
// box of its element as its viewport and painted into the display list of
// the page, clipped there at its initial scroll position.
//
// The caller loads them as it loads style sheets: FrameRequests gives the
// URLs, and SetFrame hands in the documents, made as for a page of their
// own. The style sheets, images, fonts and frames that the nested
// documents need are asked for and handed in through the document that
// holds them, as if they were its own.

// maxFrameDepth is how deep frames nest; deeper ones stay empty, which
// also ends a page that holds itself.
const maxFrameDepth = 4

// frameState is what a frame element shows.
type frameState int

const (
	frameNone    frameState = iota // not a frame: an image or the fallback
	framePending                   // a document that is still loading
	frameFailed                    // a document that did not load
	frameLoaded
)

// FrameRequests returns the URLs of the documents of frames that are
// not loaded yet, of this document and the documents in its frames.
func (d *Document) FrameRequests() []string {
	var out []string
	seen := map[string]bool{}
	add := func(u string) {
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	if d.depth >= maxFrameDepth {
		return nil
	}
	walkElements(d.Root, func(n *html.Node) {
		if u, ok := d.frameURL(n); ok && u != "" {
			if _, done := d.frames[u]; !done {
				add(u)
			}
		}
	})
	for _, c := range d.subDocs() {
		for _, u := range c.FrameRequests() {
			add(u)
		}
	}
	return out
}

// SetFrame hands in the document at u that FrameRequests asked for, or nil
// when it did not load. It is made as for a page: parsed with its style
// sheets, or a page that shows an image.
func (d *Document) SetFrame(u string, doc *Document) {
	for _, c := range d.subDocs() {
		c.SetFrame(u, doc)
	}
	if d.frames == nil {
		d.frames = map[string]*Document{}
	}
	if _, done := d.frames[u]; done || d.depth >= maxFrameDepth || !d.wantsFrame(u) {
		return
	}
	for a := d; a != nil; a = a.parent {
		if a == doc {
			return // a document cannot hold itself
		}
	}
	if doc != nil {
		doc.depth = d.depth + 1
		doc.parent = d
	}
	d.frames[u] = doc
	d.styles = nil
}

// wantsFrame tells whether a frame element of d shows the document at u.
func (d *Document) wantsFrame(u string) bool {
	found := false
	walkElements(d.Root, func(n *html.Node) {
		if !found {
			v, ok := d.frameURL(n)
			found = ok && v == u
		}
	})
	return found
}

// subDocs returns the documents in the frames of d.
func (d *Document) subDocs() []*Document {
	var out []*Document
	for _, c := range d.frames {
		if c != nil {
			out = append(out, c)
		}
	}
	for _, c := range d.srcdocs {
		out = append(out, c)
	}
	for _, c := range d.navs {
		out = append(out, c)
	}
	return out
}

// ownerOf returns the document of d or of its frames that n is in; d when
// it is in none.
func (d *Document) ownerOf(n *html.Node) *Document {
	if n == nil || len(d.frames)+len(d.srcdocs)+len(d.navs) == 0 {
		return d
	}
	root := n
	for root.Parent != nil {
		root = root.Parent
	}
	if o := d.findRoot(root, 0); o != nil {
		return o
	}
	return d
}

func (d *Document) findRoot(root *html.Node, depth int) *Document {
	if d.Root == root {
		return d
	}
	if depth > maxFrameDepth {
		return nil
	}
	for _, c := range d.subDocs() {
		if o := c.findRoot(root, depth+1); o != nil {
			return o
		}
	}
	return nil
}

// SetFrameDoc makes frame element el, of d or of a document in its
// frames, show doc in place of the document of its src, as after a link
// in it was followed. It starts at the top.
func (d *Document) SetFrameDoc(el *html.Node, doc *Document) {
	o := d.ownerOf(el)
	for a := o; a != nil; a = a.parent {
		if a == doc {
			return // a document cannot hold itself
		}
	}
	if o.navs == nil {
		o.navs = map[*html.Node]*Document{}
	}
	if doc != nil {
		doc.depth = o.depth + 1
		doc.parent = o
		o.navs[el] = doc
	} else {
		delete(o.navs, el)
	}
	delete(o.frameScroll, el)
	o.styles = nil
}

// FrameDocument returns the document that frame element el shows, or nil
// when it shows none or that is still loading.
func (d *Document) FrameDocument(el *html.Node) *Document {
	if c, state := d.ownerOf(el).frameDoc(el); state == frameLoaded {
		return c
	}
	return nil
}

// FrameElement returns the frame element whose document n is in, or nil
// when n is in d or in no document of d.
func (d *Document) FrameElement(n *html.Node) *html.Node {
	o := d.ownerOf(n)
	if o == d || o.parent == nil {
		return nil
	}
	var found *html.Node
	walkElements(o.parent.Root, func(el *html.Node) {
		if found == nil {
			if c, state := o.parent.frameDoc(el); state == frameLoaded && c == o {
				found = el
			}
		}
	})
	return found
}

// FrameNamed returns the frame element with the name, of d or of the
// documents in its frames, or nil.
func (d *Document) FrameNamed(name string) *html.Node {
	var found *html.Node
	var walk func(x *Document, depth int)
	walk = func(x *Document, depth int) {
		walkElements(x.Root, func(el *html.Node) {
			if found == nil && (el.DataAtom == atom.Iframe || el.DataAtom == atom.Frame || el.DataAtom == atom.Object) && attrVal(el, "name") == name {
				found = el
			}
		})
		if depth < maxFrameDepth {
			for _, c := range x.subDocs() {
				if found == nil {
					walk(c, depth+1)
				}
			}
		}
	}
	if name != "" {
		walk(d, 0)
	}
	return found
}

// FrameView is a frame on the page, which the app scrolls.
type FrameView struct {
	Elem *html.Node // the frame element
	// Doc is the document it shows and Page that document laid out, in
	// its own coordinates.
	Doc  *Document
	Page *Page
	R    Rect // its viewport, the content box of the element
	// Clip is the part of R that shows.
	Clip   Rect
	Fixed  bool
	SX, SY float64 // the scroll position
	MaxX   float64 // how far it scrolls
	MaxY   float64
	// The scroll bars drawn over it and their thumbs, on the page;
	// empty when it has none.
	VBar, VThumb Rect
	HBar, HThumb Rect
	owner        *Document
	scale        float64
}

// ScrollTo scrolls the frame to x, y of its document, in device pixels,
// for the next Render. It reports whether that moves it.
func (f *FrameView) ScrollTo(x, y float64) bool {
	x = math.Max(0, math.Min(x, f.MaxX))
	y = math.Max(0, math.Min(y, f.MaxY))
	if x == f.SX && y == f.SY {
		return false
	}
	f.SX, f.SY = x, y
	if f.owner.frameScroll == nil {
		f.owner.frameScroll = map[*html.Node]Point{}
	}
	f.owner.frameScroll[f.Elem] = Point{x / f.scale, y / f.scale}
	return true
}

// FrameAt returns the innermost frame at a point; sx, sy is the scroll
// position.
func (p *Page) FrameAt(x, y, sx, sy float64) *FrameView {
	for i := len(p.Frames) - 1; i >= 0; i-- {
		f := &p.Frames[i]
		px, py := x+sx, y+sy
		if f.Fixed {
			px, py = x, y
		}
		if f.Clip.Contains(px, py) {
			return f
		}
	}
	return nil
}

// Outer returns the frame that f is in, or nil.
func (p *Page) Outer(f *FrameView) *FrameView {
	for i := len(p.Frames) - 1; i >= 0; i-- {
		o := &p.Frames[i]
		if o.Doc == f.owner && o != f {
			return o
		}
	}
	return nil
}

// frameURL returns the URL of the document that frame element n shows,
// "" for none, and false when n is not one: an <iframe> without srcdoc or
// a <frame> with a src, an <object> or <embed> whose data is an HTML
// document, or that is no image.
func (d *Document) frameURL(n *html.Node) (string, bool) {
	switch n.DataAtom {
	case atom.Iframe:
		if _, ok := getAttr(n, "srcdoc"); ok {
			return "", false
		}
		fallthrough
	case atom.Frame:
		src := strings.TrimSpace(attrVal(n, "src"))
		if src == "" || strings.EqualFold(src, "about:blank") {
			return "", true
		}
		return resolveURL(d.baseURL, src), true
	case atom.Object, atom.Embed:
		data, typ := attrVal(n, "data"), attrVal(n, "type")
		if n.DataAtom == atom.Embed {
			data = attrVal(n, "src")
		}
		if strings.TrimSpace(data) == "" {
			return "", false
		}
		u := resolveURL(d.baseURL, data)
		if htmlType(typ, u) || d.failed[u] && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(typ)), "image/") {
			return u, true
		}
	}
	return "", false
}

// htmlType tells whether the type attribute of an <object>, or else the
// URL it loads, says the data is an HTML document.
func htmlType(typ, u string) bool {
	typ = strings.ToLower(strings.TrimSpace(typ))
	if typ != "" {
		return typ == "text/html" || typ == "application/xhtml+xml"
	}
	lu := strings.ToLower(u)
	if strings.HasPrefix(lu, "data:") {
		return strings.HasPrefix(lu, "data:text/html") || strings.HasPrefix(lu, "data:application/xhtml+xml")
	}
	if i := strings.IndexAny(lu, "?#"); i >= 0 {
		lu = lu[:i]
	}
	switch path.Ext(lu) {
	case ".html", ".htm", ".xht", ".xhtml":
		return true
	}
	return false
}

// frameDoc returns the document that frame element n shows, with what
// state it is in.
func (d *Document) frameDoc(n *html.Node) (*Document, frameState) {
	if c := d.navs[n]; c != nil && d.depth < maxFrameDepth {
		return c, frameLoaded
	}
	if n.DataAtom == atom.Iframe {
		if s, ok := getAttr(n, "srcdoc"); ok {
			if d.depth >= maxFrameDepth {
				return nil, frameFailed
			}
			if d.srcdocs == nil {
				d.srcdocs = map[*html.Node]*Document{}
			}
			c := d.srcdocs[n]
			if c == nil || c.srcdoc != s {
				root, err := parseHTML([]byte(s))
				if err != nil {
					return nil, frameFailed
				}
				c = newDocumentAt(root, "about:srcdoc", d.baseURL)
				c.srcdoc = s
				c.Charset = "utf-8"
				c.depth, c.parent = d.depth+1, d
				d.srcdocs[n] = c
			}
			return c, frameLoaded
		}
	}
	u, ok := d.frameURL(n)
	switch {
	case !ok:
		return nil, frameNone
	case u == "" || d.depth >= maxFrameDepth:
		return nil, frameFailed
	}
	c, done := d.frames[u]
	switch {
	case !done:
		return nil, framePending
	case c == nil:
		return nil, frameFailed
	}
	return c, frameLoaded
}

// paintFrame paints the document of frame element n into its content box cr,
// as its viewport: its canvas and what it draws, clipped to the box, with
// sc device pixels per CSS pixel, at the scroll position of the frame.
func (p *painter) paintFrame(n *html.Node, doc *Document, cr Rect, sc float64) {
	if cr.W <= 0 || cr.H <= 0 {
		return
	}
	var container *html.Node
	if n != nil && (n.DataAtom == atom.Iframe || n.DataAtom == atom.Frame) {
		container = n
	}
	if doc.container != container {
		doc.container, doc.styles = container, nil
	}
	page := doc.Render(p.l.fonts, cr.W, cr.H, sc)
	owner := p.l.doc
	maxX, maxY := math.Max(0, math.Round(page.W-cr.W)), math.Max(0, math.Round(page.H-cr.H))
	if n != nil && strings.EqualFold(strings.TrimSpace(attrVal(n, "scrolling")), "no") {
		maxX, maxY = 0, 0
	}
	var sx, sy float64
	if s, ok := owner.frameScroll[n]; ok {
		sx = math.Max(0, math.Min(math.Round(s.X*sc), maxX))
		sy = math.Max(0, math.Min(math.Round(s.Y*sc), maxY))
	}
	p.pushClip(cr)
	defer p.popClip()
	if !page.canvas.IsZero() {
		p.emit(Op{Kind: OpFill, R: cr, Color: page.canvas})
	}
	dx, dy := cr.X-sx, cr.Y-sy
	for _, op := range translateFrameOps(page.Ops, dx, dy, cr.X, cr.Y) {
		p.emit(op)
	}
	if p.allText {
		return
	}
	var bars [4]Rect
	if owner.top().FrameScrollbars {
		bars = p.frameBars(cr, page.W, page.H, sx, sy, maxX, maxY, sc)
	}
	clip := cr
	if t, ok := p.top(); ok && p.curT == nil {
		clip = clip.Intersect(t)
	}
	move := func(r Rect, fixed bool) Rect {
		if fixed {
			return r.Translate(cr.X, cr.Y)
		}
		return r.Translate(dx, dy)
	}
	for _, l := range page.Links {
		l.R = move(l.R, l.Fixed).Intersect(clip)
		if l.R.W > 0 && l.R.H > 0 {
			l.Fixed = p.fixed
			p.page.Links = append(p.page.Links, l)
		}
	}
	for _, c := range page.Controls {
		c.R = move(c.R, c.Fixed)
		c.Content = move(c.Content, c.Fixed)
		if c.Kind == CtlText || c.Kind == CtlPassword || c.Kind == CtlTextArea {
			// The field of the app goes over all of it.
			if c.Content.Intersect(clip) != c.Content {
				continue
			}
		}
		c.R = c.R.Intersect(clip)
		if c.R.W > 0 && c.R.H > 0 {
			c.Fixed = p.fixed
			p.page.Controls = append(p.page.Controls, c)
		}
	}
	for _, e := range page.elems {
		if _, ok := p.page.elemIndex[e.node]; ok || e.node == nil {
			continue
		}
		c := clip
		if e.clip != nil {
			c = move(*e.clip, e.fixed).Intersect(clip)
		}
		if p.page.elemIndex == nil {
			p.page.elemIndex = map[*html.Node]int{}
		}
		p.page.elemIndex[e.node] = len(p.page.elems)
		p.page.elems = append(p.page.elems, elemRect{node: e.node, r: move(e.r, e.fixed), frags: []Rect{move(e.r, e.fixed)}, fixed: p.fixed, clip: &c})
	}
	p.page.Frames = append(p.page.Frames, FrameView{Elem: n, Doc: doc, Page: page, R: cr, Clip: clip, Fixed: p.fixed,
		SX: sx, SY: sy, MaxX: maxX, MaxY: maxY, VBar: bars[0], VThumb: bars[1], HBar: bars[2], HThumb: bars[3], owner: owner, scale: sc})
	for _, f := range page.Frames {
		f.R = move(f.R, f.Fixed)
		f.VBar, f.VThumb = move(f.VBar, f.Fixed), move(f.VThumb, f.Fixed)
		f.HBar, f.HThumb = move(f.HBar, f.Fixed), move(f.HThumb, f.Fixed)
		f.Clip = move(f.Clip, f.Fixed).Intersect(clip)
		f.Fixed = p.fixed
		p.page.Frames = append(p.page.Frames, f)
	}
	base := len(p.page.Scrollers)
	for _, s := range page.Scrollers {
		s.R = move(s.R, s.Fixed)
		s.VBar, s.VThumb = move(s.VBar, s.Fixed), move(s.VThumb, s.Fixed)
		s.HBar, s.HThumb = move(s.HBar, s.Fixed), move(s.HThumb, s.Fixed)
		s.Clip = move(s.Clip, s.Fixed).Intersect(clip)
		s.Fixed = p.fixed
		if s.parent >= 0 {
			s.parent += base
		}
		p.page.Scrollers = append(p.page.Scrollers, s)
	}
}

// top returns the document that holds d, and those that hold it.
func (d *Document) top() *Document {
	for d.parent != nil {
		d = d.parent
	}
	return d
}

// frameBars draws scroll bars over the side and bottom of the viewport r
// of a frame whose document, w by h, does not fit, scrolled to sx, sy of
// at most maxX, maxY. It returns where the vertical bar and its thumb
// are, and the horizontal ones.
func (p *painter) frameBars(r Rect, w, h, sx, sy, maxX, maxY, sc float64) (bars [4]Rect) {
	size := math.Round(frameBar * sc)
	track := css.Color{R: 0xf0, G: 0xf0, B: 0xf0, A: 255}
	thumb := css.Color{R: 0xa8, G: 0xa8, B: 0xa8, A: 255}
	both := maxX > 0 && maxY > 0
	if maxY > 0 && r.W > size*2 {
		th := r.H
		if both {
			th -= size
		}
		bar := Rect{r.X + r.W - size, r.Y, size, th}
		p.emit(Op{Kind: OpFill, R: bar, Color: track})
		l := math.Max(math.Min(size*2, th), math.Round(th*r.H/h))
		y := bar.Y + math.Round((th-l)*sy/maxY)
		p.emit(Op{Kind: OpFill, R: Rect{bar.X + 2*sc, y + 2*sc, size - 4*sc, l - 4*sc}, Color: thumb, Radius: 3 * sc})
		bars[0], bars[1] = bar, Rect{bar.X, y, size, l}
	}
	if maxX > 0 && r.H > size*2 {
		tw := r.W
		if both {
			tw -= size
		}
		bar := Rect{r.X, r.Y + r.H - size, tw, size}
		p.emit(Op{Kind: OpFill, R: bar, Color: track})
		l := math.Max(math.Min(size*2, tw), math.Round(tw*r.W/w))
		x := bar.X + math.Round((tw-l)*sx/maxX)
		p.emit(Op{Kind: OpFill, R: Rect{x + 2*sc, bar.Y + 2*sc, l - 4*sc, size - 4*sc}, Color: thumb, Radius: 3 * sc})
		bars[2], bars[3] = bar, Rect{x, bar.Y, l, size}
	}
	if both {
		p.emit(Op{Kind: OpFill, R: Rect{r.X + r.W - size, r.Y + r.H - size, size, size}, Color: track})
	}
	return bars
}

// frameBar is the width of the scroll bars of frames, in CSS pixels.
const frameBar = 12

// translateOps returns ops moved by dx, dy: a nested document is laid out
// at the origin.
func translateOps(ops []Op, dx, dy float64) []Op { return translateFrameOps(ops, dx, dy, dx, dy) }

// translateFrameOps returns ops moved by dx, dy, and those that are fixed
// by fx, fy.
func translateFrameOps(ops []Op, dx, dy, fx, fy float64) []Op {
	if dx == 0 && dy == 0 && fx == 0 && fy == 0 {
		return ops
	}
	out := make([]Op, len(ops))
	masks := map[*Mask]*Mask{}
	for i, op := range ops {
		dx, dy := dx, dy
		if op.Fixed {
			dx, dy = fx, fy
		}
		op.R = op.R.Translate(dx, dy)
		op.X += dx
		op.Y += dy
		op.Pts = translatePts(op.Pts, dx, dy)
		op.Hole = translatePts(op.Hole, dx, dy)
		op.Filters = translateFilters(op.Filters, dx, dy)
		op.Backdrop = translateFilters(op.Backdrop, dx, dy)
		if m := op.Mask; m != nil {
			if masks[m] == nil {
				nm := &Mask{}
				for _, c := range m.Clips {
					nc := MaskClip{EvenOdd: c.EvenOdd, Ops: translateOps(c.Ops, dx, dy)}
					for _, pts := range c.Paths {
						nc.Paths = append(nc.Paths, translatePts(pts, dx, dy))
					}
					nm.Clips = append(nm.Clips, nc)
				}
				for _, l := range m.Layers {
					l.Ops = translateOps(l.Ops, dx, dy)
					nm.Layers = append(nm.Layers, l)
				}
				masks[m] = nm
			}
			op.Mask = masks[m]
		}
		out[i] = op
	}
	return out
}

func translatePts(pts []Point, dx, dy float64) []Point {
	if pts == nil {
		return nil
	}
	out := make([]Point, len(pts))
	for i, p := range pts {
		out[i] = Point{p.X + dx, p.Y + dy}
	}
	return out
}

func translateFilters(fs []Filter, dx, dy float64) []Filter {
	if fs == nil {
		return nil
	}
	out := slices.Clone(fs)
	for i := range out {
		out[i].Box = out[i].Box.Translate(dx, dy)
		if out[i].Bounds.W > 0 && out[i].Bounds.H > 0 {
			out[i].Bounds = out[i].Bounds.Translate(dx, dy)
		}
	}
	return out
}

// frameBorder is the width of the borders between the frames of a
// frameset, in CSS pixels, when its frameborder attribute does not turn
// them off.
const frameBorder = 6

// paintFrameset paints frameset n in r: its frames and nested framesets
// in the grid of its rows and cols attributes, with the borders between
// them.
func (p *painter) paintFrameset(n *html.Node, r Rect, depth int) {
	if depth > maxFrameDepth || r.W <= 0 || r.H <= 0 {
		return
	}
	rows := parseDimensionList(attrVal(n, "rows"))
	cols := parseDimensionList(attrVal(n, "cols"))
	border := frameBorder * p.l.scale
	switch fb := strings.ToLower(strings.TrimSpace(attrVal(n, "frameborder"))); {
	case fb == "0" || fb == "no":
		border = 0
	default:
		if v, ok := htmlNonNegative(attrVal(n, "border")); ok {
			border = float64(v) * p.l.scale
		}
	}
	hs := dimensionPixels(rows, r.H-border*float64(len(rows)-1))
	ws := dimensionPixels(cols, r.W-border*float64(len(cols)-1))
	var kids []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && (c.DataAtom == atom.Frame || c.DataAtom == atom.Frameset) {
			kids = append(kids, c)
		}
	}
	fill := css.Color{R: 208, G: 208, B: 208, A: 255}
	if v, ok := legacyColor(attrVal(n, "bordercolor")); ok {
		if c, _, ok := css.ParseColor(v); ok {
			fill = c
		}
	}
	y := r.Y
	for i, h := range hs {
		x := r.X
		for j, w := range ws {
			cell := Rect{math.Round(x), math.Round(y), math.Round(x+w) - math.Round(x), math.Round(y+h) - math.Round(y)}
			if k := i*len(ws) + j; k < len(kids) {
				c := kids[k]
				if c.DataAtom == atom.Frameset {
					p.paintFrameset(c, cell, depth+1)
				} else if doc, state := p.l.doc.frameDoc(c); state == frameLoaded {
					p.paintFrame(c, doc, cell, p.l.scale)
				}
			}
			x += w
			if j < len(ws)-1 && border > 0 {
				p.frameBorder(Rect{math.Round(x), cell.Y, math.Round(x+border) - math.Round(x), cell.H}, fill, true)
			}
			x += border
		}
		y += h
		if i < len(hs)-1 && border > 0 {
			p.frameBorder(Rect{r.X, math.Round(y), r.W, math.Round(y+border) - math.Round(y)}, fill, false)
		}
		y += border
	}
}

// frameBorder paints a border between frames in r, as browsers do: filled,
// with a gray line at its start and a black one at its end when it is wide
// enough.
func (p *painter) frameBorder(r Rect, fill css.Color, vertical bool) {
	p.emit(Op{Kind: OpFill, R: r, Color: fill})
	px := math.Max(1, math.Round(p.l.scale))
	if vertical && r.W >= 3*px {
		p.emit(Op{Kind: OpFill, R: Rect{r.X, r.Y, px, r.H}, Color: css.Color{R: 170, G: 170, B: 170, A: 255}})
		p.emit(Op{Kind: OpFill, R: Rect{r.X + r.W - px, r.Y, px, r.H}, Color: css.Color{A: 255}})
	} else if !vertical && r.H >= 3*px {
		p.emit(Op{Kind: OpFill, R: Rect{r.X, r.Y, r.W, px}, Color: css.Color{R: 170, G: 170, B: 170, A: 255}})
		p.emit(Op{Kind: OpFill, R: Rect{r.X, r.Y + r.H - px, r.W, px}, Color: css.Color{A: 255}})
	}
}

// dimension is an item of a list of dimensions: a length in pixels, a
// percentage, or a share of what is left (relative).
type dimension struct {
	v    float64
	unit byte // 0 for pixels, '%' or '*'
}

// parseDimensionList parses the rows or cols of a frameset by the rules
// of HTML for a list of dimensions; one relative 1* when empty.
func parseDimensionList(s string) []dimension {
	s = strings.TrimRight(s, ",")
	if strings.TrimSpace(s) == "" {
		return []dimension{{1, '*'}}
	}
	var out []dimension
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		i := 0
		for i < len(part) && (part[i] >= '0' && part[i] <= '9') {
			i++
		}
		v, _ := strconv.ParseFloat(part[:i], 64)
		if i < len(part) && part[i] == '.' {
			j := i + 1
			for j < len(part) && (part[j] >= '0' && part[j] <= '9' || part[j] == ' ') {
				j++
			}
			if f, err := strconv.ParseFloat("0."+strings.ReplaceAll(part[i+1:j], " ", ""), 64); err == nil {
				v += f
			}
			i = j
		}
		d := dimension{v: v}
		rest := strings.TrimSpace(part[i:])
		switch {
		case strings.HasPrefix(rest, "%"):
			d.unit = '%'
		case strings.HasPrefix(rest, "*"):
			d.unit = '*'
			if i == 0 {
				d.v = 1
			}
		}
		out = append(out, d)
	}
	return out
}

// dimensionPixels turns a list of dimensions into sizes that fill
// avail: the lengths first, then the percentages, each scaled down to
// what is left when they do not fit, and the rest shared by the relative
// ones, or else given to the others in proportion.
func dimensionPixels(ds []dimension, avail float64) []float64 {
	avail = max(avail, 0)
	out := make([]float64, len(ds))
	var abs, pct, rel float64
	for i, d := range ds {
		switch d.unit {
		case 0:
			out[i] = d.v
			abs += d.v
		case '%':
			out[i] = d.v * avail / 100
			pct += out[i]
		case '*':
			rel += d.v
		}
	}
	scale := func(unit byte, total, room float64) {
		for i, d := range ds {
			if d.unit == unit {
				if total > 0 {
					out[i] = out[i] * room / total
				} else {
					out[i] = 0
				}
			}
		}
	}
	left := avail
	if abs > left {
		scale(0, abs, left)
		scale('%', 1, 0)
		left, pct = 0, 0
	} else {
		left -= abs
	}
	if pct > left {
		scale('%', pct, left)
		left = 0
	} else {
		left -= pct
	}
	if rel > 0 {
		for i, d := range ds {
			if d.unit == '*' {
				out[i] = d.v * left / rel
			}
		}
	} else if left > 0 {
		// No relative ones take the rest: the others grow.
		if pct > 0 {
			scale('%', pct, pct+left)
		} else if abs > 0 {
			scale(0, abs, abs+left)
		}
	}
	return out
}
