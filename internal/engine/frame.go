package engine

import (
	"path"
	"slices"
	"strings"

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
	return out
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

// paintFrame paints the document of frame box b into its content box cr,
// as its viewport: its canvas and what it draws, clipped to the box.
func (p *painter) paintFrame(b *Box, doc *Document, cr Rect) {
	if cr.W <= 0 || cr.H <= 0 {
		return
	}
	var container *html.Node
	if b.node != nil && (b.node.DataAtom == atom.Iframe || b.node.DataAtom == atom.Frame) {
		container = b.node
	}
	if doc.container != container {
		doc.container, doc.styles = container, nil
	}
	page := doc.Render(p.l.fonts, cr.W, cr.H, p.l.scale)
	p.pushClip(cr)
	defer p.popClip()
	if !page.canvas.IsZero() {
		p.emit(Op{Kind: OpFill, R: cr, Color: page.canvas})
	}
	for _, op := range translateOps(page.Ops, cr.X, cr.Y) {
		p.emit(op)
	}
	if p.allText {
		return
	}
	for _, l := range page.Links {
		l.R = l.R.Translate(cr.X, cr.Y).Intersect(cr)
		if l.R.W > 0 && l.R.H > 0 {
			l.Fixed = p.fixed
			p.page.Links = append(p.page.Links, l)
		}
	}
}

// translateOps returns ops moved by dx, dy: a nested document is laid out
// at the origin.
func translateOps(ops []Op, dx, dy float64) []Op {
	if dx == 0 && dy == 0 {
		return ops
	}
	out := make([]Op, len(ops))
	masks := map[*Mask]*Mask{}
	for i, op := range ops {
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
	}
	return out
}
