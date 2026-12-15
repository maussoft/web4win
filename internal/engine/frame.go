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

// paintFrame paints the document of frame element n into its content box cr,
// as its viewport: its canvas and what it draws, clipped to the box, with
// sc device pixels per CSS pixel.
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
	gray := css.Color{R: 0xdd, G: 0xdd, B: 0xdd, A: 255}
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
				p.emit(Op{Kind: OpFill, R: Rect{math.Round(x), cell.Y, math.Round(x+border) - math.Round(x), cell.H}, Color: gray})
			}
			x += border
		}
		y += h
		if i < len(hs)-1 && border > 0 {
			p.emit(Op{Kind: OpFill, R: Rect{r.X, math.Round(y), r.W, math.Round(y+border) - math.Round(y)}, Color: gray})
		}
		y += border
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
