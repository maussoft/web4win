package engine

import (
	"math"
	"slices"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
)

// Scroll containers: a box whose overflow is hidden, auto or scroll keeps a
// scroll offset, which moves its content after the layout, as far as it
// overflows. The offset is from where it starts, as scrollLeft and
// scrollTop are, and is kept in the document by element, in CSS pixels,
// so that a layout again keeps it. Scrolling again only moves the boxes
// and paints them anew, see Page.Repaint.

// scroller is a scroll container of a layout.
type scroller struct {
	box    *Box
	lo, hi Point   // how far it scrolls each way from where it starts, in device pixels
	at     Point   // where its content is moved to
	lin    affine  // maps its content frame onto the page, without translation
	parent int     // the scroller it is in, or -1
	scale  float64 // device pixels per CSS pixel
}

// Scroller is a scroll container on the page, which the app scrolls.
type Scroller struct {
	Elem *html.Node
	Doc  *Document // the document it is in
	// R is its scrollport, the padding box, and Clip the part of it that
	// shows; empty when it was not painted.
	R, Clip Rect
	Fixed   bool
	// X, Y is where it is scrolled to, from where it starts, and Min and
	// Max how far it scrolls each way, in device pixels.
	X, Y       float64
	MinX, MaxX float64
	MinY, MaxY float64
	// UserX and UserY tell that the user scrolls it along the axis: its
	// overflow is auto or scroll there, not hidden.
	UserX, UserY bool
	// The scroll bars drawn over it and their thumbs; empty when it has
	// none.
	VBar, VThumb Rect
	HBar, HThumb Rect
	parent       int
	scale        float64
}

// ScrollBy tells whether s moves when scrolled by dx, dy, along the axes
// the user scrolls it in.
func (s *Scroller) ScrollBy(dx, dy float64) bool {
	return s.UserX && (dx < 0 && s.X > s.MinX || dx > 0 && s.X < s.MaxX) ||
		s.UserY && (dy < 0 && s.Y > s.MinY || dy > 0 && s.Y < s.MaxY)
}

// boxScroll returns where the document wants scroll container n
// scrolled to, in CSS pixels.
func (d *Document) boxScroll(n *html.Node) Point { return d.boxScrolls[n] }

// SetBoxScroll scrolls scroll container n, of d or of a document in its
// frames, to x, y in CSS pixels from where it starts, for the next layout
// or Page.Repaint.
func (d *Document) SetBoxScroll(n *html.Node, x, y float64) {
	o := d.ownerOf(n)
	if o.boxScrolls == nil {
		o.boxScrolls = map[*html.Node]Point{}
	}
	o.boxScrolls[n] = Point{x, y}
}

// BoxScroll returns where scroll container n is scrolled to, in CSS
// pixels from where it starts.
func (d *Document) BoxScroll(n *html.Node) (x, y float64) {
	p := d.ownerOf(n).boxScroll(n)
	return p.X, p.Y
}

// scrollBoxes finds the scroll containers of the layout under rb, with
// how far they scroll, and moves their content to where the document
// wants them scrolled to. pageMap maps the frame of the page onto the
// page.
func (l *layouter) scrollBoxes(rb *Box, pageMap affine) []*scroller {
	var out []*scroller
	var walk func(b *Box, parent int)
	walk = func(b *Box, parent int) {
		for _, k := range b.kids {
			p := parent
			// One box of an element scrolls, not also a box in it of
			// the same element.
			same := parent >= 0 && out[parent].box.node == k.node
			if k.node != nil && k.node.Type == html.ElementNode && k.pseudo == "" && !same && scrolls(k) && len(k.colFrags) == 0 && len(k.tfFrags) == 0 {
				s := &scroller{box: k, parent: parent, scale: l.scale}
				s.lo, s.hi, s.lin = scrollRange(k, pageMap)
				p = len(out)
				out = append(out, s)
			}
			walk(k, p)
		}
	}
	walk(rb, -1)
	for _, s := range out {
		s.moveTo(s.wanted(l.doc))
	}
	return out
}

// wanted returns where document d wants s scrolled to, as far as it
// scrolls, in device pixels.
func (s *scroller) wanted(d *Document) Point {
	w := d.boxScroll(s.box.node)
	return Point{
		math.Round(max(s.lo.X, min(w.X*s.scale, s.hi.X))),
		math.Round(max(s.lo.Y, min(w.Y*s.scale, s.hi.Y))),
	}
}

// moveTo moves the content of s to where it is scrolled to at.
func (s *scroller) moveTo(at Point) {
	dx, dy := at.X-s.at.X, at.Y-s.at.Y
	if dx == 0 && dy == 0 {
		return
	}
	s.at = at
	// The content moves the other way, in its own frame.
	inv, _ := s.lin.invert()
	lx, ly := inv.apply(-dx, -dy)
	scrollContent(s.box, lx, ly)
}

// contentFrame returns the frame root that the content of b is laid out
// in, nil for the page.
func contentFrame(b *Box) *Box {
	if b.fr != nil {
		return b
	}
	return frameOf(b)
}

// scrollRange returns how far scroll container b scrolls each way from
// where it starts, in device pixels on the page, and the map of its content
// frame onto the page without its translation.
func scrollRange(b *Box, pageMap affine) (lo, hi Point, lin affine) {
	outer := pageMap.then(frameToPage(frameOf(b)))
	inner := pageMap.then(frameToPage(contentFrame(b)))
	pad, ext, ok := scrollOverflow(b, outer, inner, Point{})
	if !ok {
		return Point{}, Point{}, linearPart(inner)
	}
	right, bottom := scrollOrigin(b)
	c := b.st.OvClip
	if c.X != "" && c.X != "clip" {
		if right {
			lo.X = math.Round(min(0, ext.X-pad.X))
		} else {
			hi.X = math.Round(max(0, ext.Right()-pad.Right()))
		}
	}
	if c.Y != "" && c.Y != "clip" {
		if bottom {
			lo.Y = math.Round(min(0, ext.Y-pad.Y))
		} else {
			hi.Y = math.Round(max(0, ext.Bottom()-pad.Bottom()))
		}
	}
	return lo, hi, linearPart(inner)
}

// scrollArea returns the size of the scrolling area of box b, its padding
// box with what overflows it on the sides away from its scroll origin, in
// device pixels, after the layout put the boxes on the page; at is where
// it is scrolled to, which moved its content.
func scrollArea(b *Box, at Point) (w, h float64) {
	pad, ext, ok := scrollOverflow(b, identity, identity, at)
	if !ok {
		return pad.W, pad.H
	}
	right, bottom := scrollOrigin(b)
	w, h = ext.Right()-pad.X, ext.Bottom()-pad.Y
	if right {
		w = pad.Right() - ext.X
	}
	if bottom {
		h = pad.Bottom() - ext.Y
	}
	return w, h
}

// scrollOverflow returns the padding box of b and its scrollable overflow
// around it, on the page that outer maps the frame of b onto and inner
// the frame of its content: the boxes in it, and the margin boxes of the
// boxes in its flow with its padding on their sides away from its scroll
// origin. at is where its content was moved to by scrolling. It is false
// when b holds nothing.
func scrollOverflow(b *Box, outer, inner affine, at Point) (pad, ext Rect, ok bool) {
	pad = mapRect(outer, b.paddingBox())
	ext, ok = contentExtent(b)
	if !ok {
		return pad, pad, false
	}
	ext = mapRect(inner, ext).Translate(at.X, at.Y).Union(pad)
	flow, have := flowExtent(b)
	if !have {
		return pad, ext, true
	}
	flow = mapRect(inner, flow).Translate(at.X, at.Y)
	p := physicalSides(linearPart(outer), b.p)
	right, bottom := scrollOrigin(b)
	if right {
		flow.X -= p[3]
		flow.W += p[3]
	} else {
		flow.W += p[1]
	}
	if bottom {
		flow.Y -= p[0]
		flow.H += p[0]
	} else {
		flow.H += p[2]
	}
	return pad, ext.Union(flow), true
}

// scrollOrigin tells whether the scroll origin of box b is at its right
// and at its bottom, where its content starts: by its direction and
// writing mode, and the directions of a flex container.
func scrollOrigin(b *Box) (right, bottom bool) {
	st := b.st
	if b.pst != nil {
		st = b.pst
	}
	rtl := st.Direction == "rtl"
	vertical := st.WritingMode != ""
	if vertical {
		right = st.WritingMode == "vertical-rl" || st.WritingMode == "sideways-rl"
		bottom = rtl != (st.WritingMode == "sideways-lr")
	} else {
		right = rtl
	}
	if b.kind == kFlex {
		row := !strings.HasPrefix(st.FlexDir, "column")
		mainVertical := row == vertical
		if strings.HasSuffix(st.FlexDir, "-reverse") {
			if mainVertical {
				bottom = !bottom
			} else {
				right = !right
			}
		}
		if st.FlexWrap == "wrap-reverse" {
			if mainVertical {
				right = !right
			} else {
				bottom = !bottom
			}
		}
	}
	return right, bottom
}

// flowExtent returns the box around the boxes in the flow of b, in its
// content frame: its lines and the margin boxes of its blocks.
func flowExtent(b *Box) (Rect, bool) {
	var flow Rect
	have := false
	add := func(r Rect) {
		if !have {
			flow, have = r, true
		} else {
			flow = flow.Union(r)
		}
	}
	for _, ln := range b.lines {
		r := Rect{X: b.x, Y: ln.y, H: ln.h}
		for _, f := range ln.frags {
			r = r.Union(Rect{f.x, ln.y, f.w, ln.h})
		}
		if b.lineT != nil {
			r = mapRect(*b.lineT, r)
		}
		add(r)
	}
	bfc := b.establishesBFC()
	for _, k := range b.kids {
		if k.clamped || k.kind == kText || k.kind == kInline || k.st.Position == "absolute" || k.st.Position == "fixed" || renderedLegend(b, k) {
			continue
		}
		r := k.marginBox()
		if !bfc {
			// Its margins may collapse through b: those of its blocks
			// are not part of what b holds.
			r.Y, r.H = k.borderBox().Y, k.borderBox().H
		}
		add(r)
	}
	return flow, have
}

// contentExtent returns the box around the content of scroll container
// b, in its content frame: the boxes in it and their lines, without those
// positioned against a box outside it and the legend of a fieldset. It is
// false when it has none.
func contentExtent(b *Box) (Rect, bool) {
	var ext Rect
	have := false
	add := func(r Rect) {
		if r.W <= 0 && r.H <= 0 {
			return
		}
		if !have {
			ext, have = r, true
			return
		}
		ext = ext.Union(r)
	}
	var walk func(k *Box)
	walk = func(k *Box) {
		for _, ln := range k.lines {
			r := Rect{X: k.x, Y: ln.y, H: ln.h}
			if k.lineT != nil && len(ln.frags) > 0 {
				r.X = ln.frags[0].x
			}
			for _, f := range ln.frags {
				if f.kind != fAtomic {
					r = r.Union(Rect{f.x, ln.y, f.w, ln.h})
				}
			}
			if k.lineT != nil {
				r = mapRect(*k.lineT, r)
			}
			add(r)
		}
		for _, c := range k.kids {
			if c.clamped || c.kind == kText || escapes(c, b) || renderedLegend(b, c) {
				continue
			}
			if c.kind != kInline {
				add(c.borderBox())
			}
			if !clips(c) && c.fr == nil {
				walk(c)
			}
		}
	}
	walk(b)
	return ext, have
}

// escapes tells that box k in scroll container s is positioned against a
// box outside it, or the viewport, and so does not scroll with it.
func escapes(k, s *Box) bool {
	if k.st.Position != "absolute" && k.st.Position != "fixed" {
		return false
	}
	for cb := absCB(k); cb != nil; cb = cb.parent {
		if cb == s {
			return false
		}
	}
	return true
}

// scrollContent moves the content of scroll container s by dx, dy in its
// content frame, but not s itself, nor the boxes in it that are
// positioned against a box outside it, nor the legend of a fieldset.
func scrollContent(s *Box, dx, dy float64) {
	x, y, sx, sr, sy := s.x, s.y, s.staticX, s.staticR, s.staticY
	base, last := s.baseline, s.lastBase
	marker := slices.Clone(s.markerOp)
	fr := s.fr
	s.fr = nil
	shift(s, dx, dy)
	s.fr = fr
	s.x, s.y, s.staticX, s.staticR, s.staticY = x, y, sx, sr, sy
	s.baseline, s.lastBase = base, last
	s.markerOp = marker
	if s.markerLines != nil {
		shift(s.markerLines, -dx, -dy)
	}
	var back func(b *Box)
	back = func(b *Box) {
		for _, k := range b.kids {
			if escapes(k, s) || b == s && renderedLegend(s, k) {
				shift(k, -dx, -dy)
				continue
			}
			if k.fr == nil {
				back(k)
			}
		}
	}
	back(s)
}

// unstick moves the sticky boxes under b back to where the layout put
// them, before stickyOffsets moves them again.
func unstick(b *Box) {
	for i := len(b.kids) - 1; i >= 0; i-- {
		k := b.kids[i]
		unstick(k)
		if k.stuck != (Point{}) {
			shift(k, -k.stuck.X, -k.stuck.Y)
			k.stuck = Point{}
		}
	}
}

// scrollers returns the scroll containers of the page, without where they
// were painted.
func (pg *Page) setScrollers(list []*scroller) {
	pg.scr = list
	pg.Scrollers = make([]Scroller, len(list))
	pg.scrIndex = make(map[*Box]int, len(list))
	for i, s := range list {
		c := s.box.st.OvClip
		pg.scrIndex[s.box] = i
		pg.Scrollers[i] = Scroller{Elem: s.box.node, Doc: pg.Doc, X: s.at.X, Y: s.at.Y, MinX: s.lo.X, MaxX: s.hi.X, MinY: s.lo.Y, MaxY: s.hi.Y,
			UserX: c.X == "auto" || c.X == "scroll", UserY: c.Y == "auto" || c.Y == "scroll", parent: s.parent, scale: s.scale}
	}
}

// pendingBars are the scroll bars of a scroller, drawn over what the
// stacking context it is in paints.
type pendingBars struct {
	clip  Rect
	clips bool
	ops   []Op
}

// placeScroller records where scroll container b is painted, and draws
// its scroll bars when the app wants them, at the end of the stacking
// context.
func (p *painter) placeScroller(b *Box) {
	i, ok := p.page.scrIndex[b]
	if !ok || p.allText || p.curT != nil || p.scrDone[i] {
		return
	}
	if p.scrDone == nil {
		p.scrDone = map[int]bool{}
	}
	p.scrDone[i] = true
	s := &p.page.Scrollers[i]
	r := b.paddingBox()
	clip, clips := p.top()
	if p.planes == 0 {
		s.R, s.Clip, s.Fixed = r, r, p.fixed
		if clips {
			s.Clip = r.Intersect(clip)
		}
	}
	if !p.l.doc.top().FrameScrollbars || b.st.NoScrollbar {
		return
	}
	var bars [4]Rect
	pb := pendingBars{clip: clip, clips: clips}
	pb.ops, bars = scrollBars(r, s, p.l.scale)
	if len(pb.ops) == 0 {
		return
	}
	if p.planes == 0 {
		s.VBar, s.VThumb, s.HBar, s.HThumb = bars[0], bars[1], bars[2], bars[3]
	}
	p.bars = append(p.bars, pb)
}

// drawBars draws the scroll bars of the scrollers painted in the
// stacking context.
func (p *painter) drawBars() {
	for _, pb := range p.bars {
		if pb.clips {
			p.emit(Op{Kind: OpClip, R: pb.clip})
		}
		for _, op := range pb.ops {
			p.emit(op)
		}
		if pb.clips {
			p.emit(Op{Kind: OpUnclip})
		}
	}
	p.bars = nil
}

// boxBar is the width of the scroll bars of scroll containers, in CSS
// pixels; they go over the content, not beside it.
const boxBar = 10

// scrollBars returns the ops of the scroll bars of s, whose scrollport is
// r, along the axes that the user scrolls it in and that overflow, with
// where the vertical bar and its thumb are, and the horizontal ones.
func scrollBars(r Rect, s *Scroller, sc float64) (ops []Op, bars [4]Rect) {
	size := math.Round(boxBar * sc)
	color := css.Color{R: 0x60, G: 0x60, B: 0x60, A: 0xb0}
	edge := css.Color{R: 0xff, G: 0xff, B: 0xff, A: 0x90}
	v := s.UserY && s.MaxY > s.MinY && r.W > size*2 && r.H > size*2
	h := s.UserX && s.MaxX > s.MinX && r.W > size*2 && r.H > size*2
	thumb := func(t Rect) {
		in := math.Round(2 * sc)
		t = Rect{t.X + in, t.Y + in, t.W - 2*in, t.H - 2*in}
		rad := min(t.W, t.H) / 2
		ops = append(ops, Op{Kind: OpFill, R: Rect{t.X - 1, t.Y - 1, t.W + 2, t.H + 2}, Color: edge, Radius: rad + 1},
			Op{Kind: OpFill, R: t, Color: color, Radius: rad})
	}
	minLen := math.Round(24 * sc)
	if v {
		th := r.H
		if h {
			th -= size
		}
		bar := Rect{r.Right() - size, r.Y, size, th}
		l := max(min(minLen, th), math.Round(th*r.H/(r.H+s.MaxY-s.MinY)))
		y := bar.Y + math.Round((th-l)*(s.Y-s.MinY)/(s.MaxY-s.MinY))
		bars[0], bars[1] = bar, Rect{bar.X, y, size, l}
		thumb(bars[1])
	}
	if h {
		tw := r.W
		if v {
			tw -= size
		}
		bar := Rect{r.X, r.Bottom() - size, tw, size}
		l := max(min(minLen, tw), math.Round(tw*r.W/(r.W+s.MaxX-s.MinX)))
		x := bar.X + math.Round((tw-l)*(s.X-s.MinX)/(s.MaxX-s.MinX))
		bars[2], bars[3] = bar, Rect{x, bar.Y, l, size}
		thumb(bars[3])
	}
	return ops, bars
}

// ScrollerAt returns the innermost scroll container of document d at a
// point that shows; sx, sy is the scroll position of the page.
func (pg *Page) ScrollerAt(x, y, sx, sy float64, d *Document) *Scroller {
	for i := len(pg.Scrollers) - 1; i >= 0; i-- {
		s := &pg.Scrollers[i]
		px, py := x+sx, y+sy
		if s.Fixed {
			px, py = x, y
		}
		if s.Doc == d && s.Clip.Contains(px, py) {
			return s
		}
	}
	return nil
}

// OuterScroller returns the scroll container that s is in, or nil.
func (pg *Page) OuterScroller(s *Scroller) *Scroller {
	if s.parent < 0 || s.parent >= len(pg.Scrollers) {
		return nil
	}
	return &pg.Scrollers[s.parent]
}

// ScrollerOf returns the scroll container of element n, or nil.
func (pg *Page) ScrollerOf(n *html.Node) *Scroller {
	for i := range pg.Scrollers {
		if pg.Scrollers[i].Elem == n {
			return &pg.Scrollers[i]
		}
	}
	return nil
}

// ScrollTo scrolls s to x, y in device pixels from where it starts, as far
// as it goes, for the next Page.Repaint or layout. It reports whether that
// moves it.
func (s *Scroller) ScrollTo(x, y float64) bool {
	x = math.Round(max(s.MinX, min(x, s.MaxX)))
	y = math.Round(max(s.MinY, min(y, s.MaxY)))
	if x == s.X && y == s.Y {
		return false
	}
	s.X, s.Y = x, y
	s.Doc.SetBoxScroll(s.Elem, x/s.scale, y/s.scale)
	return true
}

// Scale returns the number of device pixels per CSS pixel of s.
func (s *Scroller) Scale() float64 { return s.scale }

// Repaint paints the page again with the scroll containers scrolled to
// where their documents want them, without laying it out again. It
// returns nil when it cannot, and the page is to be laid out again; the
// page that it returns takes the boxes of pg, which is not to be
// repainted again.
func (pg *Page) Repaint() *Page {
	if pg.l == nil || !pg.plain {
		return nil
	}
	l, rb := pg.l, pg.boxes
	pg.l = nil
	unstick(rb)
	for _, s := range pg.scr {
		s.moveTo(s.wanted(l.doc))
	}
	l.stickyOffsets(rb)
	np := &Page{Doc: pg.Doc, anchors: map[string]float64{}, Background: pg.Background, canvas: pg.canvas, plain: true}
	np.setScrollers(pg.scr)
	l.doc.paintPage(l, rb, np, pg.rootGroup)
	return np
}

// plainLayout tells that the boxes under b are all in the frame of the
// page, which is that of the screen: Repaint moves them as they are.
func plainLayout(b *Box) bool {
	if b.fr != nil || b.lineT != nil {
		return false
	}
	for _, k := range b.kids {
		if !plainLayout(k) {
			return false
		}
	}
	return true
}
