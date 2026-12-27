package engine

import (
	"github.com/maussoft/web4win/internal/svg"
	"image"
	"image/draw"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type painter struct {
	l       *layouter
	page    *Page
	ops     *[]Op
	fixed   bool
	clips   []clipArea
	extX    float64
	extY    float64
	linkOf  map[*html.Node]string
	shadow  *Shadow  // the text shadow that temit draws
	allText bool     // collecting the text for background-clip: text
	inText  bool     // painting text and its decorations
	inFrag  bool     // painting a piece of a block that columns break
	piece   *colFrag // that piece
	// pieceUnclipped tells inPieces not to clip each piece to its column.
	pieceUnclipped bool
	tfClip         *Rect // the column of the piece of a transformed box painted, see Box.tfFrags
	fragD          Point // how far the piece painted moved, see inPieces
	// The size of the user space of SVG content that clips or masks a
	// box, which its percentages are of; see svgPct.
	svgVP [2]float64
	// The style of the box that SVG content masks, which a CSS shape
	// of clip-path in it is in.
	svgSt *Style
	// blockPhase tells that the backgrounds of blocks are painted, and
	// deferred holds the block-level frames whose documents paint later,
	// with the inline content.
	blockPhase bool
	// How many times as large what is painted is shown, by the transforms
	// it is in: SVG is drawn at that resolution. 0 is none.
	sharp    float64
	deferred []*Box
	// The root paints in a group of its own, as it is filtered or faded
	// or something in it blends: its background then is in the group,
	// not on the canvas.
	rootGroup bool
	// While the lines of a box in a frame of a writing mode are painted,
	// curT maps them onto the page: the operations from segStart on and
	// the links from segLinks on are mapped when it changes, see setT.
	curT               *affine
	segStart, segLinks int
	// scene is the 3D space that what is painted is in the plane of its
	// box of, see transform.
	scene *scene3D
	// paintCanvas tells that only the background of the canvas is painted,
	// which a transform of the root leaves where it is, and canvasDone
	// that it was.
	paintCanvas, canvasDone bool

	collected *Box // the last box that a plane was collected for
	planes    int  // how many planes are collected, see collect

	// The scroll containers placed, and the scroll bars to draw at the
	// end of the stacking context, see placeScroller.
	scrDone map[int]bool
	bars    []pendingBars
}

// setT maps what was painted since the last call by the transform then,
// and returns it; from now on t applies, nil for none.
func (p *painter) setT(t *affine) *affine {
	old := p.curT
	if old != nil {
		ops := *p.ops
		for i := p.segStart; i < len(ops); i++ {
			mapOp(&ops[i], *old)
		}
		for i := p.segLinks; i < len(p.page.Links); i++ {
			p.page.Links[i].R = mapRect(*old, p.page.Links[i].R)
		}
	}
	p.curT = t
	p.segStart, p.segLinks = len(*p.ops), len(p.page.Links)
	return old
}

func (p *painter) emit(op Op) {
	if p.allText && !p.inText && op.Kind != OpText {
		return // not part of the text
	}
	if op.Kind == OpText {
		if _, ok := op.Font.(zeroFont); ok {
			return
		}
		if f, ok := op.Font.(interface{ ops(Op) []Op }); ok {
			// Vertical text or trimmed punctuation.
			for _, o := range f.ops(op) {
				p.emit(o)
			}
			return
		}
	}
	op.Fixed = p.fixed
	*p.ops = append(*p.ops, op)
}

func (p *painter) extent(r Rect) {
	if p.fixed || r.W <= 0 && r.H <= 0 {
		return
	}
	if p.curT != nil {
		r = mapRect(*p.curT, r)
	}
	if t, ok := p.top(); ok {
		r = r.Intersect(t)
		if r.W <= 0 || r.H <= 0 {
			return // clipped away
		}
	}
	p.extX = max(p.extX, r.Right())
	p.extY = max(p.extY, r.Bottom())
}

// A clipArea is an area that paint is clipped to: r, in the clips around it,
// and the polygon pts in it when there is one, as for rounded corners.
type clipArea struct {
	r   Rect
	pts []Point
}

// top returns the area of the innermost clip, if any.
func (p *painter) top() (Rect, bool) {
	if len(p.clips) == 0 {
		return Rect{}, false
	}
	return p.clips[len(p.clips)-1].r, true
}

func (p *painter) pushClip(r Rect) {
	if t, ok := p.top(); ok && p.curT == nil {
		r = r.Intersect(t)
	}
	p.reclip(clipArea{r: r})
}

// reclip clips to c again, as it was before it was popped.
func (p *painter) reclip(c clipArea) {
	if p.curT != nil {
		// In the frame of the lines: what the clip keeps on the page.
		r := mapRect(*p.curT, c.r)
		if t, ok := p.top(); ok {
			r = r.Intersect(t)
		}
		p.clips = append(p.clips, clipArea{r: r})
		p.emit(Op{Kind: OpClip, R: c.r, Pts: c.pts})
		return
	}
	p.clips = append(p.clips, c)
	p.emit(Op{Kind: OpClip, R: c.r, Pts: c.pts})
}

func (p *painter) popClip() {
	p.clips = p.clips[:len(p.clips)-1]
	p.emit(Op{Kind: OpUnclip})
}

// An overflowArea is the area that the overflow of a box clips to, with
// its corners.
type overflowArea struct {
	r   Rect
	rad Radii
	pts []Point // the outline, when the corners have shapes
}

// pushOverflow clips to the overflow area a.
func (p *painter) pushOverflow(a overflowArea) {
	if a.pts != nil {
		p.pushPathClip(a.r, a.pts)
		return
	}
	p.pushRoundClip(a.r, a.rad)
}

// paintClip is the area that overflow clips to, see clipBox, in the
// pieces that columns break b in.
func paintClip(b *Box) overflowArea {
	if len(b.colFrags) > 1 {
		return piecesClip(b)
	}
	return clipBox(b)
}

// clipBox is the area that overflow clips to: the padding box, which for
// a table is without its captions.
func clipBox(b *Box) overflowArea {
	if b.trackGone {
		return overflowArea{r: Rect{X: b.x, Y: b.y}}
	}
	if b.trackClip && b.st.Overflow == "visible" {
		return overflowArea{r: b.paddingBox()}
	}
	if wrapperClips(b) {
		// Paint containment of a table is of its wrapper box, with the
		// captions (CSS Containment 2, 3.5).
		return overflowArea{r: b.borderBox()}
	}
	r := overflowClip(b)
	if b.legend != nil && b.legend.parent == b {
		// The overflow of a fieldset is that of the box of its content,
		// below the legend: the legend shows. Its corners are those of
		// the border, which is lower: they are left square.
		if top := b.legend.borderBox().Y; top < r.Y {
			r.H += r.Y - top
			r.Y = top
		}
		return overflowArea{r: r}
	}
	bb := b.borderBox()
	if b.kind == kTable {
		// The padding box of the table is without its captions; a clip
		// in x only stays open in y.
		pad, in := b.paddingBox(), inset(b.paddingBox(), b.caps)
		if r.Y >= pad.Y && b.caps[0]+b.caps[2] > 0 {
			y0, y1 := max(r.Y, in.Y), min(r.Bottom(), in.Bottom())
			r.Y, r.H = y0, max(0, y1-y0)
		}
		if r.X >= pad.X && b.caps[1]+b.caps[3] > 0 {
			x0, x1 := max(r.X, in.X), min(r.Right(), in.Right())
			r.X, r.W = x0, max(0, x1-x0)
		}
		bb = inset(bb, b.caps)
	}
	if b.st.BorderShape != nil {
		// The inner border shape clips, as the corners would.
		g := bgBox{r: bb, bw: b.b, pad: b.p, margin: b.m}
		a := overflowArea{r: r, pts: []Point{}}
		if polys := loops(b.st.BorderShape.geometry(b.st, g).innerEdge()); len(polys) > 0 {
			a.pts = polys[0]
		}
		return a
	}
	a := overflowArea{r: r, rad: overflowRadii(b, bb, r)}
	if k := b.st.cornerShapes(); k != nil && !a.rad.zero() {
		// The corners offset from those of the border box.
		in := [4]float64{r.Y - bb.Y, bb.Right() - r.Right(), bb.Bottom() - r.Bottom(), r.X - bb.X}
		if a.pts = contourPath(bb, usedRadii(b.st, bb), *k, in); a.pts == nil {
			a.pts = []Point{}
		}
	}
	return a
}

// overflowRadii returns the corners of the overflow clip r of b, whose
// border box is bb. They are rounded only when it clips along both axes:
// those of the padding box, moved out to the edges of r as the corners of
// a box shadow are by its spread, so that overflow-clip-margin rounds them
// more.
func overflowRadii(b *Box, bb, r Rect) Radii {
	c := b.st.OvClip
	if b.st.Overflow != "visible" && (c.X == "" || c.Y == "") {
		return Radii{}
	}
	in := b.b
	rad := usedRadii(b.st, bb).inset(in)
	if rad.zero() {
		return rad
	}
	pad := Rect{bb.X + in[3], bb.Y + in[0], bb.W - in[1] - in[3], bb.H - in[0] - in[2]}
	top, right, bottom, left := pad.Y-r.Y, r.Right()-pad.Right(), r.Bottom()-pad.Bottom(), pad.X-r.X
	rad = Radii{
		{spreadRadius(rad[0][0], left), spreadRadius(rad[0][1], top)},
		{spreadRadius(rad[1][0], right), spreadRadius(rad[1][1], top)},
		{spreadRadius(rad[2][0], right), spreadRadius(rad[2][1], bottom)},
		{spreadRadius(rad[3][0], left), spreadRadius(rad[3][1], bottom)},
	}
	for i := range rad {
		if rad[i][0] == 0 || rad[i][1] == 0 {
			rad[i] = [2]float64{} // made square along one axis
		}
	}
	return rad
}

func clips(b *Box) bool {
	if b.trackGone || b.trackClip {
		return true
	}
	if b.st.Overflow == "visible" && !b.st.ContainPaint || b.kind == kInline || b.kind == kReplaced || b.kind == kRowGroup || b.kind == kRow {
		return false
	}
	// The overflow of the root element is that of the viewport, and so is
	// the overflow of the body when the root's is visible.
	if b.node != nil {
		switch b.node.DataAtom {
		case atom.Html:
			return false
		case atom.Body:
			if viewportOverflow(b) {
				return false
			}
		}
	}
	return true
}

// sameTransform tells that the transform of b is the same for each of its
// pieces in columns, as a translation is.
func sameTransform(b *Box) bool {
	defer func() { b.tfRef = nil }()
	var m0 matrix4
	for i := range b.tfFrags {
		b.tfRef = &b.tfFrags[i].ref
		m, _ := paintMatrix(b)
		if i > 0 && m != m0 {
			return false
		}
		m0 = m
	}
	return true
}

// stackingContext paints a positioned box (or the root) and its content in
// the CSS painting order.
func (p *painter) stackingContext(b *Box) {
	if len(b.tfFrags) > 0 && b.tfRef == nil && !p.fixed && !sameTransform(b) {
		// Each piece that the columns break it in is transformed on its
		// own, with what is in its column.
		for i := range b.tfFrags {
			f := &b.tfFrags[i]
			b.tfRef, p.tfClip = &f.ref, &f.clip
			p.stackingContext(b)
		}
		b.tfRef, p.tfClip = nil, nil
		return
	}
	// A box after the clamp point of a line-clamp container is not
	// painted, but the positioned boxes in it that are not hidden are,
	// as part of it.
	hidden := b.clamped
	if hidden && !hasShownPositioned(b) {
		return
	}
	oldBars := p.bars
	p.bars = nil
	defer func() { p.bars = oldBars }()
	oldFixed, oldClips := p.fixed, p.clips
	if b.st.Position == "fixed" && !p.fixed {
		// The ops are in viewport coordinates, and the clips of the
		// ancestors do not apply: undo them for now.
		for range p.clips {
			p.emit(Op{Kind: OpUnclip})
		}
		p.fixed, p.clips = true, nil
		defer func() {
			p.fixed = false
			for _, c := range oldClips {
				p.emit(Op{Kind: OpClip, R: c.r, Pts: c.pts})
			}
		}()
	}
	defer func() { p.fixed, p.clips = oldFixed, oldClips }()
	for _, r := range b.flowClips {
		p.pushOverflow(r)
		defer p.popClip()
	}
	if _, ok := rootTransform(b); ok && !p.rootGroup {
		p.paintCanvas = true
		p.background(b)
		p.paintCanvas, p.canvasDone = false, true
	}
	defer p.transform(b)()
	if c := p.tfClip; c != nil {
		p.tfClip = nil
		p.pushClip(*c)
		defer p.popClip()
	}
	if r := b.st.ClipRect; r != nil && b.st.outOfFlow() {
		// clip: rect() offsets are from the top left of the border box;
		// auto is the edge.
		bb := b.borderBox()
		off := func(l css.Length, edge float64) float64 {
			if l.Auto {
				return edge
			}
			return l.Px
		}
		top, right, bottom, left := off(r[0], 0), off(r[1], bb.W), off(r[2], bb.H), off(r[3], 0)
		p.pushClip(Rect{X: bb.X + left, Y: bb.Y + top, W: max(0, right-left), H: max(0, bottom-top)})
		defer p.popClip()
	}
	// It fades with the inlines with opacity that it is in, which are
	// stacking contexts too, though painted with the line.
	for c := b; ; {
		up := c.inlineParent
		if up == nil {
			up = c.parent
		}
		if up == nil || up.kind != kInline || stacks(up) {
			break
		}
		if o := up.st.Opacity; o < 1 {
			p.emit(Op{Kind: OpLayer, Width: o})
			defer p.emit(Op{Kind: OpLayerEnd, Width: o})
		}
		c = up
	}
	// Faded and filtered inside the clips, which apply after.
	gst := b.st
	if b.parent == nil && b.st.Backdropped {
		// Nothing is below the root to filter.
		st := *b.st
		st.Backdropped = false
		gst = &st
	}
	// A positioned inline that is a group paints its lines in it, with
	// what is positioned in it.
	ref, lb := b.borderBox(), lineBlock(b)
	if lb != nil {
		ref = inlineRect(lb, b)
	}
	defer p.group(b, gst, ref)()
	if lb != nil {
		if lb.lineT != nil {
			old := p.setT(nil)
			p.fadedInline(lb, b, false)
			p.setT(old)
		} else {
			p.fadedInline(lb, b, false)
		}
	}
	if !gst.grouped() && blendsIn(b) && (p.scene == nil || p.scene.box != b) {
		// A stacking context is an isolated group: what blends in it
		// blends with its layer only. That of the root has the root's
		// background, but not the white of the canvas below it.
		p.emit(Op{Kind: OpLayer, Width: 1, Isolate: true})
		defer p.emit(Op{Kind: OpLayerEnd, Width: 1})
	}
	if !hidden {
		p.background(b)
	}
	var pos []*Box
	// hoist adds the positioned descendants of a positioned box without a
	// stacking context of its own: they are in this one. cl are the clips
	// of the boxes on the way to them, abs those that clip an absolute
	// one: the clips of the positioned boxes, its containing blocks.
	var hoist func(k *Box, cl, abs []overflowArea, fc *overflowArea)
	withClip := func(cl []overflowArea, k *Box) []overflowArea {
		if !clips(k) {
			return cl
		}
		return append(append([]overflowArea{}, cl...), paintClip(k))
	}
	hoist = func(k *Box, cl, abs []overflowArea, fc *overflowArea) {
		for _, c := range paintOrder(k) {
			cl, fc := floatClip(k, c, cl, fc)
			if stacks(c) {
				// In tree order, which the sort by z-index keeps.
				c.hoisted = true
				switch c.st.Position {
				case "fixed":
					c.flowClips = nil
				case "absolute":
					c.flowClips = abs
				default:
					c.flowClips = cl
				}
				pos = append(pos, c)
				if !ownContext(c) {
					ccl := withClip(c.flowClips, c)
					hoist(c, ccl, ccl, fc)
				}
				continue
			}
			hoist(c, withClip(cl, c), abs, fc)
		}
	}
	// collect finds the positioned descendants; a relatively positioned
	// one keeps the clips of the boxes on the way to it (an absolute one
	// has its containing block above them).
	var collect func(k *Box, cl []overflowArea, fc *overflowArea)
	collect = func(k *Box, cl []overflowArea, fc *overflowArea) {
		for _, c := range paintOrder(k) {
			if c.hoisted && !ownContext(b) && b.parent != nil {
				continue // painted by the stacking context above
			}
			cl, fc := floatClip(k, c, cl, fc)
			if stacks(c) {
				c.flowClips = nil
				if !c.st.outOfFlow() {
					c.flowClips = cl
				}
				pos = append(pos, c)
				if !ownContext(c) {
					ccl := withClip(c.flowClips, c)
					hoist(c, ccl, ccl, fc)
				}
				continue
			}
			collect(c, withClip(cl, c), fc)
		}
	}
	var fc *overflowArea
	if clampsLines(b) {
		fc = clampFloatArea(b)
	}
	collect(b, nil, fc)
	sort.SliceStable(pos, func(i, j int) bool { return zOf(pos[i]) < zOf(pos[j]) })
	clip := clips(b)
	if clip {
		p.pushOverflow(paintClip(b))
	}
	for _, k := range pos {
		if zOf(k) < 0 {
			p.stackingContext(k)
		}
	}
	if hidden {
		for _, k := range pos {
			if zOf(k) >= 0 {
				p.stackingContext(k)
			}
		}
		p.drawBars()
		if clip {
			p.popClip()
		}
		return
	}
	p.flowBlocks(b)
	if t := collapsedTableOf(b); t != nil {
		// A positioned cell, row or row group is painted after its
		// table, and its collapsed borders again over it.
		if clip {
			p.popClip()
		}
		bb, m := b.borderBox(), t.coll.widest()
		p.pushClip(Rect{X: bb.X - m, Y: bb.Y - m, W: bb.W + 2*m, H: bb.H + 2*m})
		p.collapsedBorders(t)
		p.popClip()
		if clip {
			p.pushOverflow(paintClip(b))
		}
	}
	p.flowFloats(b)
	p.flowInline(b)
	for _, k := range pos {
		if zOf(k) >= 0 {
			p.stackingContext(k)
		}
	}
	// Last, the outlines of the boxes in this stacking context, and the
	// scroll bars over the scroll containers in it.
	p.outlines(b)
	p.drawBars()
	if clip {
		p.popClip()
	}
	p.outline(b)
}

// blendsIn tells that a descendant of b has a mix-blend-mode.
func blendsIn(b *Box) bool {
	for _, k := range b.kids {
		if k.st.Blend != "" || blendsIn(k) {
			return true
		}
	}
	return false
}

// hasShownPositioned tells that a positioned box in b is not hidden by
// a line clamp.
func hasShownPositioned(b *Box) bool {
	for _, k := range b.kids {
		if k.st.positioned() && !k.clamped || hasShownPositioned(k) {
			return true
		}
	}
	return false
}

// outlines paints the outlines of the descendants of b in its stacking
// context.
func (p *painter) outlines(b *Box) {
	for _, k := range b.kids {
		if stacks(k) || k.clamped || clipsInline(k) {
			continue // in a stacking context or a group of its own, or painted there
		}
		p.outline(k)
		if clips(k) {
			// Those in a box that clips are clipped with its content.
			p.pushOverflow(paintClip(k))
			p.outlines(k)
			p.popClip()
			continue
		}
		p.outlines(k)
	}
}

// outline paints the outline of b, around its border box or, for an
// inline box, around each of its pieces.
func (p *painter) outline(b *Box) {
	st := b.st
	if st.OutlineStyle == "" || st.OutlineStyle == "none" || st.OutlineW <= 0 || st.Visibility != "visible" || b.kind == kText || b.kind == kBr {
		return
	}
	if st.Display == "table-column" || st.Display == "table-column-group" {
		return // columns have no boxes of their own to outline
	}
	if len(b.colFrags) > 0 && !p.inFrag {
		p.inFrag = true
		p.inPieces(b, func() { p.outline(b) })
		p.inFrag = false
		return
	}
	rects := []Rect{b.borderBox()}
	if b.kind == kInline {
		rects = append(slices.Clip(b.spanRects), b.atomRects...)
	} else if st.OutlineStyle == "auto" && b.kind != kReplaced && st.BorderShape == nil && !clips(b) {
		// An auto outline, a focus ring, goes around what overflows the
		// box too, as in browsers.
		rects[0] = inkUnion(b, rects[0])
	}
	w, o := st.OutlineW, st.OutlineOffset
	if st.OutlineInset {
		o = -w
	}
	os := Style{}
	sty := st.OutlineStyle
	if sty == "auto" {
		sty = "solid"
	}
	os.BorderStyle = [4]string{sty, sty, sty, sty}
	oc := st.outlineColor()
	os.BorderColor = [4]css.Color{oc, oc, oc, oc}
	if st.BorderShape != nil && b.kind != kInline {
		// Along the border shape.
		p.shapeOutline(st, p.boxGeom(b, b.borderBox()), w, o, sty, oc)
		return
	}
	for i, r := range rects {
		os := os
		if b.kind == kInline && len(b.spanSt) == len(b.spanRects) && i < len(b.spanSt) && b.spanSt[i] != nil {
			// On the first line, with the colour of ::first-line.
			c := b.spanSt[i].outlineColor()
			os.BorderColor = [4]css.Color{c, c, c, c}
		}
		if b.kind == kInline && r.W == 0 && r.H == 0 {
			continue // on a line without content
		}
		// The corners follow those of the border box, as a shadow's do
		// its spread.
		var rad Radii
		if b.kind != kInline {
			rad = usedRadii(st, r)
		}
		in := Rect{r.X - o, r.Y - o, r.W + 2*o, r.H + 2*o}
		box := r
		if k := st.cornerShapes(); k != nil && !rad.zero() && sty == "solid" && o+w <= 0 {
			// Shaped corners, inset from those of the border box, which
			// can take the whole box away.
			b := image.Rect(int(math.Floor(box.X)), int(math.Floor(box.Y)), int(math.Ceil(box.Right())), int(math.Ceil(box.Bottom())))
			if t, ok := p.top(); ok {
				b = b.Intersect(image.Rect(int(math.Floor(t.X)), int(math.Floor(t.Y)), int(math.Ceil(t.Right())), int(math.Ceil(t.Bottom()))))
			}
			if b.Empty() || b.Dx()*b.Dy() > 1<<24 {
				continue
			}
			cov := insetCoverage(b, box, rad, *k, -(o + w))
			for i, v := range insetCoverage(b, box, rad, *k, -o) {
				cov[i] *= 1 - v
			}
			p.paintCoverage(b, cov, os.BorderColor[0])
			continue
		}
		if k := st.cornerShapes(); k != nil && !rad.zero() && sty == "solid" {
			// Shaped corners, offset from those of the border box.
			out := offsetPath(r, rad, *k, o+w)
			if len(out) >= 3 {
				op := Op{Kind: OpPoly, Pts: out, Color: os.BorderColor[0], Smooth: true}
				if in.W > 0 && in.H > 0 {
					op.Hole = offsetPath(r, rad, *k, o)
				}
				p.emit(op)
			}
			continue
		}
		// A negative offset leaves the outer edge of the outline at
		// least twice the width apart, in each direction (CSS UI 4, 3.4).
		ox, oy := max(o, -r.W/2), max(o, -r.H/2)
		r = Rect{r.X - ox - w, r.Y - oy - w, r.W + 2*(ox+w), r.H + 2*(oy+w)}
		if r.W <= 0 || r.H <= 0 {
			continue
		}
		// The border box grown by d, its corners grown as those of a
		// shadow, by how much of the box they cover.
		grown := func(d float64) []Point {
			var gr Radii
			for i := range rad {
				cov := 2 * min(rad[i][0]/box.W, rad[i][1]/box.H)
				for j := range rad[i] {
					gr[i][j] = outsetRadius(cov, rad[i][j], d)
				}
			}
			return roundPath(Rect{box.X - d, box.Y - d, box.W + 2*d, box.H + 2*d}, gr)
		}
		if !rad.zero() && (sty == "dashed" || sty == "dotted") && in.W > 0 && in.H > 0 {
			// Dashes along the middle of the ring, from the middle of
			// the right side up, as along an ellipse.
			mid := grown(o + w/2)
			k := 0
			for i, q := range mid {
				if q.X > mid[k].X+1e-9 {
					k = i
				}
			}
			// The right side goes down from mid[k] to the next point.
			next := mid[(k+1)%len(mid)]
			start := Point{mid[k].X, mid[k].Y}
			if math.Abs(next.X-start.X) < 1e-9 {
				start.Y = (start.Y + next.Y) / 2
			}
			mid = append(append([]Point{start}, mid[k+1:]...), mid[:k+1]...)
			slices.Reverse(mid[1:])
			dash := []float64{2 * w, w}
			if sty == "dotted" {
				dash = []float64{w, w}
			}
			p.paintLines(strokeLines(polyPath([][]Point{mid}), w, dash...), os.BorderColor[0])
			continue
		}
		if !rad.zero() && (sty == "solid" || sty == "double") && in.W > 0 && in.H > 0 {
			// A ring from d0 to d1 out of the border box.
			ring := func(d0, d1 float64) {
				p.emit(Op{Kind: OpPoly, Pts: grown(d1), Hole: grown(d0), Color: os.BorderColor[0], Smooth: true})
			}
			if sty == "double" && w >= 3 {
				t := w / 3
				ring(o, o+t)
				ring(o+w-t, o+w)
			} else {
				ring(o, o+w)
			}
			continue
		}
		p.borders(&os, r, [4]float64{w, w, w, w}, Radii{})
	}
}

// stacks tells that a box is painted in the layers of a stacking context:
// when it is positioned, a flex or grid item with a z-index, or has
// opacity, a filter or a transform, which make a stacking context of a box that is not
// positioned too.
func stacks(b *Box) bool {
	return b.layered() || b.st.ownStack() && b.kind != kInline && b.kind != kText && b.kind != kBr
}

// stacks is stacks(b), but the text for background-clip: text counts the
// boxes that only opacity or a filter make a stacking context, as part of
// the flow.
func (p *painter) stacks(b *Box) bool {
	if p.allText {
		return b.layered()
	}
	return stacks(b)
}

// ownContext tells that a positioned box makes a stacking context of its
// own: with a z-index, with opacity, a filter or a transform, or fixed.
func ownContext(b *Box) bool {
	return !b.st.ZAuto || b.st.ownStack() || b.st.Position == "fixed" || b.st.fixedIn
}

func zOf(b *Box) int {
	if b.st.ZAuto || !b.layered() {
		return 0 // z-index applies to positioned boxes and flex and grid items
	}
	return b.st.ZIndex
}

// atomic paints a float or an inline-level block as a unit.
func (p *painter) atomic(b *Box) {
	if b.clamped {
		return
	}
	defer p.group(b, b.st, b.borderBox())()
	p.background(b)
	p.clipped(b, func() {
		p.flowBlocks(b)
		p.flowFloats(b)
		p.flowInline(b)
	})
}

// inLine tells that a child of b is painted with the lines of b: an
// atomic inline in an inline formatting context.
func inLine(b, k *Box) bool {
	return (b.inlineFC || b.kind == kInline) && k.isInlineLevel() && k.atomic()
}

// layered tells that a box is painted in a layer of the stacking context
// of its own: a positioned box, or a flex or grid item with a z-index.
func (b *Box) layered() bool {
	return b.st.positioned() || !b.st.ZAuto && b.parent != nil && (b.parent.kind == kFlex || b.parent.kind == kGrid)
}

// isItem tells that a box is a flex or grid item, which paints as an
// inline block does.
func (b *Box) isItem() bool {
	return b.parent != nil && (b.parent.kind == kFlex || b.parent.kind == kGrid) && !b.outOfFlow()
}

// paintOrder returns the children of b in the order they paint in: that
// of the order property in a flex or grid container, where absolutely
// positioned children have order 0.
func paintOrder(b *Box) []*Box {
	if b.kind != kFlex && b.kind != kGrid {
		return b.kids
	}
	order := func(k *Box) int {
		if k.outOfFlow() {
			return 0
		}
		return k.st.Order
	}
	kids := slices.Clone(b.kids)
	sort.SliceStable(kids, func(i, j int) bool { return order(kids[i]) < order(kids[j]) })
	return kids
}

func (p *painter) flowBlocks(b *Box) {
	if b.kind == kFlex || b.kind == kGrid {
		return // the items paint whole with the inline content
	}
	for _, k := range b.kids {
		if p.stacks(k) || k.isFloat() || inLine(b, k) || k.clamped {
			continue
		}
		if k.kind == kInline || k.kind == kText || k.kind == kBr {
			continue
		}
		if renderedLegend(b, k) {
			// The rendered legend paints whole, under the content of
			// the fieldset, as the border it sits in does.
			p.atomic(k)
			continue
		}
		p.outsideClip(b, k, func() {
			p.blockPhase = true
			p.background(k)
			p.blockPhase = false
			if !hasRenderedLegend(k) {
				p.clipped(k, func() { p.flowBlocks(k) })
			}
		})
		p.repeats(k)
	}
	if b.coll != nil {
		p.collapsedBorders(b)
	}
}

// repeats paints the copies of a table header or footer that columns
// repeat, whole.
func (p *painter) repeats(k *Box) {
	if len(k.repeats) == 0 || p.curT != nil {
		return
	}
	n := len(*p.ops)
	p.atomic(k)
	ops := slices.Clone((*p.ops)[n:])
	*p.ops = (*p.ops)[:n]
	for _, d := range k.repeats {
		*p.ops = append(*p.ops, translateOps(ops, d.X, d.Y)...)
	}
}

// clampFloatArea is the area that the floats of line-clamp container b are
// clipped to: above the block-end edge of its content (css-overflow-4
// 5.3.1).
func clampFloatArea(b *Box) *overflowArea {
	const far = 1e6
	return &overflowArea{r: Rect{-far, -far, 2 * far, b.y + b.h + far}}
}

// floatClip returns the clips of c, a child of k on the way to the
// positioned boxes of a stacking context, and the clip of the floats of
// the line-clamp container that c is in, fc: a float in it is clipped to
// fc, and the boxes in an independent formatting context are not.
func floatClip(k, c *Box, cl []overflowArea, fc *overflowArea) ([]overflowArea, *overflowArea) {
	if clampsLines(k) {
		fc = clampFloatArea(k)
	}
	if fc == nil {
		return cl, nil
	}
	if c.isFloat() {
		return append(append([]overflowArea{}, cl...), *fc), nil
	}
	if c.establishesBFC() || c.outOfFlow() {
		return cl, nil
	}
	return cl, fc
}

func (p *painter) flowFloats(b *Box) {
	if b.kind == kFlex || b.kind == kGrid {
		return // painted whole with the items
	}
	if clampsLines(b) {
		// The floats of a line-clamp container are clipped at the end
		// of its content.
		p.pushOverflow(*clampFloatArea(b))
		defer p.popClip()
	}
	for _, k := range b.kids {
		if p.stacks(k) || inLine(b, k) || k.clamped || renderedLegend(b, k) || hasRenderedLegend(k) {
			continue
		}
		if k.isFloat() {
			p.atomic(k)
			continue
		}
		if k.kind == kInline && k.st.grouped() {
			// The floats in an inline with opacity or a filter fade or
			// are filtered with it. Without floats there is no group,
			// which would filter its backdrop twice.
			if !hasFloats(k) {
				continue
			}
			end := p.group(k, k.st, inlineRect(b, k))
			p.flowFloats(k)
			end()
			continue
		}
		p.outsideClip(b, k, func() {
			p.clipped(k, func() { p.flowFloats(k) })
		})
	}
}

// hasFloats tells whether an inline has floats in it, which flowFloats
// paints.
func hasFloats(b *Box) bool {
	for _, k := range b.kids {
		if k.isFloat() || k.kind == kInline && hasFloats(k) {
			return true
		}
	}
	return false
}

func (p *painter) flowInline(b *Box) {
	if b.kind == kFlex || b.kind == kGrid {
		// The items paint whole, as inline blocks do, in the order of
		// the order property.
		for _, k := range paintOrder(b) {
			if !p.stacks(k) && !k.outOfFlow() {
				p.atomic(k)
			}
		}
		return
	}
	if i := slices.Index(p.deferred, b); i >= 0 {
		p.deferred = slices.Delete(p.deferred, i, i+1)
		p.replaced(b)
	}
	p.lines(b)
	for _, k := range b.kids {
		if p.stacks(k) || k.isFloat() || inLine(b, k) || k.clamped || renderedLegend(b, k) {
			continue
		}
		if k.kind == kInline {
			p.flowInline(k) // only finds blocks inside, which it has none of
			continue
		}
		if hasRenderedLegend(k) {
			// The content of a fieldset with a legend paints whole: the
			// legend, then the rest.
			p.outsideClip(b, k, func() {
				p.clipped(k, func() {
					p.flowBlocks(k)
					p.flowFloats(k)
					p.flowInline(k)
				})
			})
			continue
		}
		p.outsideClip(b, k, func() {
			p.clipped(k, func() { p.flowInline(k) })
		})
	}
}

// hasRenderedLegend tells that b is a fieldset with a rendered legend.
func hasRenderedLegend(b *Box) bool {
	return b.legend != nil && b.legend.parent == b && b.legend.isLegend
}

// wrapperClips tells that b is a table that paint containment clips to
// its wrapper box, captions included, and not overflow to its table box.
func wrapperClips(b *Box) bool {
	return b.kind == kTable && b.st.ContainPaint && b.st.Overflow == "visible" && !b.trackClip
}

// renderedLegend tells that k is the rendered legend of fieldset b.
func renderedLegend(b, k *Box) bool {
	return k.isLegend && b.legend == k
}

// outsideClip paints the child k of b with f. A caption is outside the box
// of its table, and so out of reach of its overflow clip, which is the last
// one when the table clips.
func (p *painter) outsideClip(b, k *Box, f func()) {
	if b.kind != kTable || k.st.Display != "table-caption" || !clips(b) || wrapperClips(b) || len(p.clips) == 0 {
		f()
		return
	}
	top := p.clips[len(p.clips)-1]
	p.popClip()
	f()
	p.reclip(top)
}

// lines paints the line boxes of a block container and its list marker.
func (p *painter) lines(b *Box) {
	if b.lineT != nil {
		old := p.setT(b.lineT)
		defer p.setT(old)
	}
	if b.st.Visibility == "visible" {
		for _, op := range b.markerOp {
			if b.mirror && b.lineT != nil && op.Kind == OpText {
				// About the dominant baseline of its line.
				p.setT(lineMap(b, &line{y: op.Y - b.alphaShift(op.Font)}))
				p.emit(op)
				p.setT(b.lineT)
				continue
			}
			p.emit(op)
		}
		if b.markerLines != nil {
			p.lines(b.markerLines)
		}
	}
	var faded []*Box
	for _, ln := range b.lines {
		if b.lineT != nil {
			p.setT(lineMap(b, ln))
		}
		end := func() {}
		if fls := ln.firstLine; fls != nil && fls.Opacity < 1 && len(ln.frags) > 0 {
			// The opacity of ::first-line fades its line as a group.
			x0, x1 := math.Inf(1), math.Inf(-1)
			for _, fr := range ln.frags {
				x0, x1 = min(x0, fr.x), max(x1, fr.x+fr.w)
			}
			end = p.group(b, &Style{Opacity: fls.Opacity}, Rect{x0, ln.y, x1 - x0, ln.h})
		}
		if fls := ln.firstLine; fls != nil && !fls.BgColor.IsZero() && len(ln.frags) > 0 {
			// The background of ::first-line, behind its content.
			x0, x1 := math.Inf(1), math.Inf(-1)
			for _, fr := range ln.frags {
				x0, x1 = min(x0, fr.x), max(x1, fr.x+fr.w)
			}
			f := p.l.font(fls)
			if x1 > x0 {
				p.emit(Op{Kind: OpFill, R: Rect{x0, ln.baseline + ln.firstShift + b.alphaShift(f) - f.Ascent(), x1 - x0, f.Ascent() + f.Descent()}, Color: fls.BgColor})
			}
		}
		for i := range ln.frags {
			fr := &ln.frags[i]
			if f := fadedInline(b, fr.box); f != nil {
				if !slices.Contains(faded, f) {
					faded = append(faded, f)
				}
				continue
			}
			p.frag(fr, ln)
		}
		end()
	}
	if b.lineT != nil {
		// The groups are on the page, with only the pieces of the lines
		// in their frame.
		p.setT(nil)
	}
	// An inline with opacity or a filter is painted as a group, after
	// the rest; one that is positioned too is painted with its
	// stacking context.
	for _, f := range faded {
		if !stacks(f) {
			p.fadedInline(b, f, true)
		}
	}
}

// fadedInline paints the inline f with opacity or a filter, on the lines
// of the block b, as a group unless it is in one already. The lines on
// which currentcolor differs, as on ::first-line, are groups of their
// own.
func (p *painter) fadedInline(b, f *Box, group bool) {
	cur := slices.ContainsFunc(f.st.Filters, func(x Filter) bool { return x.Cur })
	for i := 0; i < len(b.lines); {
		st := lineStyle(f, b.lines[i])
		j := i + 1
		for ; j < len(b.lines); j++ {
			if s := lineStyle(f, b.lines[j]); st == nil {
				st = s
			} else if cur && s != nil && s.Color != st.Color {
				break
			}
		}
		gst := *f.st
		if st != nil {
			gst.Color = st.Color
		}
		end := func() {}
		if group {
			end = p.group(f, &gst, inlineRect(b, f))
		} else {
			j = len(b.lines)
		}
		for _, ln := range b.lines[i:j] {
			if b.lineT != nil {
				p.setT(lineMap(b, ln))
			}
			for k := range ln.frags {
				if fadedInline(b, ln.frags[k].box) == f {
					p.frag(&ln.frags[k], ln)
				}
			}
		}
		if b.lineT != nil {
			p.setT(nil)
		}
		if j == len(b.lines) && clipsInline(f) {
			// The outlines too are clipped and masked.
			p.outline(f)
			p.outlines(f)
		}
		end()
		i = j
	}
}

// lineBlock returns the block whose lines the positioned inline b with
// opacity or a filter is painted on, as a group of its own; nil when it
// is not one, or is in such an inline that is not positioned.
func lineBlock(b *Box) *Box {
	if b.kind != kInline || !b.st.grouped() {
		return nil
	}
	c := b.parent
	for c != nil && c.kind == kInline {
		c = c.parent
	}
	if c == nil || fadedInline(c, b) != b {
		return nil
	}
	return c
}

// clipsInline tells that b is an inline box with a clip path or a mask,
// which its outlines are painted in.
func clipsInline(b *Box) bool {
	return b.kind == kInline && (b.st.ClipPath != nil || b.st.Mask)
}

// inlineRect returns the box around the fragments of the inline f in
// the block b, on the page.
func inlineRect(b, f *Box) Rect {
	var r Rect
	found := false
	for _, ln := range b.lines {
		for k := range ln.frags {
			fr := &ln.frags[k]
			if fr.kind != fDeco || fr.box != f {
				continue
			}
			fb := Rect{fr.x, fr.y, fr.w, fr.h}
			if b.lineT != nil {
				fb = mapRect(*lineMap(b, ln), fb)
			}
			if found {
				r = r.Union(fb)
			} else {
				r, found = fb, true
			}
		}
	}
	return r
}

// lineStyle returns the style of the inline f on the line ln, as
// ::first-line has it, or nil when it is not on the line.
func lineStyle(f *Box, ln *line) *Style {
	for k := range ln.frags {
		if fr := &ln.frags[k]; fr.kind == fDeco && fr.box == f {
			return fr.st
		}
	}
	return nil
}

// group starts the layer of a box that paints as a group, with its
// opacity, filters, clip path and mask, if it does, and returns what ends it. ref is the
// box that SVG filters are for.
func (p *painter) group(b *Box, st *Style, ref Rect) func() {
	if !st.grouped() {
		return func() {}
	}
	fs := p.l.doc.refFilters(usedFilters(st), ref)
	i := len(*p.ops)
	op := Op{Kind: OpLayer, Width: st.Opacity, Filters: fs, Mask: p.maskOf(b, st), Text: st.Blend}
	if st.Isolated {
		// Unless something else makes it one, it is no backdrop root.
		ist := *st
		ist.Isolated = false
		op.Isolate = !ist.grouped()
	}
	if st.Backdropped && ref.W > 0 && ref.H > 0 {
		bst := *st
		bst.Filters = st.Backdrop
		op.Backdrop = p.l.doc.refFilters(usedFilters(&bst), ref)
		// The backdrop is tainted, as it may show content of other
		// origins: an SVG filter does not displace by it.
		for i := range op.Backdrop {
			op.Backdrop[i].Tainted = true
		}
		op.R = ref
		if rad := usedRadii(st, ref); !rad.zero() {
			op.Pts = roundPath(ref, rad)
			if k := st.cornerShapes(); k != nil {
				op.Pts = contourPath(ref, rad, *k, [4]float64{})
			}
		}
	}
	p.emit(op)
	return func() {
		// The bounding box of SVG filters is that of the box and what
		// is drawn in it, as transformed children; a box of no size, as
		// one whose content is all positioned, is only what is drawn in
		// it, and its user space too.
		drawn := (*p.ops)[min(i+1, len(*p.ops)):]
		if !slices.ContainsFunc(fs, func(f Filter) bool { return f.Name == "url" }) {
			drawn = nil
		}
		r, found := ref, ref.W > 0 && ref.H > 0
		for _, op := range drawn {
			or := op.R
			switch op.Kind {
			case OpFill, OpImage, OpEllipse, OpStroke:
			case OpPoly:
				if len(op.Pts) == 0 {
					continue
				}
				or = Rect{op.Pts[0].X, op.Pts[0].Y, 0, 0}
				for _, pt := range op.Pts[1:] {
					or = or.Union(Rect{pt.X, pt.Y, 0, 0})
				}
			default:
				continue
			}
			if found {
				r = r.Union(or)
			} else {
				r, found = or, true
			}
		}
		for k := range fs {
			switch {
			case !found || fs[k].Name != "url":
			case ref.W > 0 && ref.H > 0:
				fs[k].Bounds = r
			default:
				fs[k].Box = r
			}
		}
		p.emit(Op{Kind: OpLayerEnd, Width: st.Opacity})
	}
}

func (p *painter) frag(fr *frag, ln *line) {
	switch fr.kind {
	case fDeco:
		p.deco(fr, ln)
	case fText:
		p.text(fr)
	case fAtomic:
		if !p.stacks(fr.box) {
			// On the page, not in the frame of the line.
			t := p.setT(nil)
			p.atomic(fr.box)
			p.setT(t)
		}
	}
}

// fadedInline returns the outermost inline with opacity or a filter that
// k is in inside the block b, or nil.
func fadedInline(b, k *Box) *Box {
	var f *Box
	for c := k; c != nil && c != b; c = c.parent {
		if c.kind == kInline && c.st.grouped() {
			f = c
		}
	}
	return f
}

func (p *painter) deco(fr *frag, ln *line) {
	k := fr.box
	r := Rect{fr.x, fr.y, fr.w, fr.h}
	st := fr.st // with what it inherits from ::first-line on the first line
	bw, pad := k.b, k.p
	text := func() []Op { return p.lineTextOps(r, ln) }
	cut := [4]bool{1: !fr.last, 3: !fr.first}
	if t := p.curT; t != nil {
		// In a vertical writing mode the box is painted on the page, with
		// its own sides, images and shadows; only the text is turned.
		defer p.setT(p.setT(nil))
		lr, lin := r, linearPart(*t)
		r = mapRect(*t, r)
		inv, _ := lin.invert()
		st = viewStyle(st, inv)
		bw, pad, cut = physicalSides(lin, bw), physicalSides(lin, pad), physicalSides(lin, cut)
		text = func() []Op {
			ops := p.lineTextOps(lr, ln)
			for i := range ops {
				mapOp(&ops[i], *t)
			}
			return ops
		}
	}
	p.registerInline(k, r)
	if k.st.Visibility != "visible" {
		return
	}
	whole, wholePad := bw, pad
	for s, c := range cut {
		if c {
			bw[s], pad[s] = 0, 0
		}
	}
	// The corners at the edges of the box are rounded: with
	// box-decoration-break: clone, each fragment has them all.
	var radii Radii
	if fr.first || fr.last {
		// Fitted to the fragment without the corners it does not have.
		radii = resolveRadii(st.Radius, r)
		for s, c := range cut {
			if c {
				radii[s], radii[(s+1)%4] = [2]float64{}, [2]float64{}
			}
		}
		radii = fitRadii(radii, r)
	}
	g := bgBox{r: r, bw: bw, pad: pad, radii: radii}
	p.sliceShadows(st, g, cut, false)
	if wr, ok := sliceWhole(st, k, r, cut); ok && hasBgImage(st) {
		// The images of the whole box laid out on one line, cut where
		// the fragment ends.
		wg := bgBox{r: wr, bw: whole, pad: wholePad, radii: fitRadii(resolveRadii(st.Radius, wr), wr)}
		p.pushClip(r)
		p.paintBackground(st, wg, nil, true, text)
		p.popClip()
	} else {
		p.paintBackground(st, g, nil, true, text)
	}
	p.sliceShadows(st, g, cut, true)
	if !p.sliceBorderImage(st, k, r, whole, cut) {
		p.borders(st, r, bw, radii)
	}
	p.extent(r)
}

// hasBgImage tells whether the background of st has an image.
func hasBgImage(st *Style) bool {
	for _, l := range st.Bg.layers() {
		if !l.img.none() {
			return true
		}
	}
	return false
}

// temit emits an operation of text or its decorations, or of its shadow:
// moved and in the colour of p.shadow.
func (p *painter) temit(op Op) {
	if s := p.shadow; s != nil {
		if p.curT != nil {
			// Its offset is on the page, also when the text is turned.
			inv, _ := linearPart(*p.curT).invert()
			sh := *s
			sh.X, sh.Y = inv.apply(s.X, s.Y)
			s = &sh
		}
		op.X, op.Y = op.X+s.X, op.Y+s.Y
		op.R.X, op.R.Y = op.R.X+s.X, op.R.Y+s.Y
		pts := make([]Point, len(op.Pts))
		for i, pt := range op.Pts {
			pts[i] = Point{pt.X + s.X, pt.Y + s.Y}
		}
		op.Pts = pts
		op.Color, op.Mono = s.Color, true
		if op.Kind == OpText && op.Width > 0 {
			op.Stroke = s.Color
		}
	}
	p.emit(op)
}

func (p *painter) text(fr *frag) {
	st := fr.st
	if st.Visibility != "visible" || fr.text == "" {
		return
	}
	if p.allText {
		// The text and its decorations, without shadows.
		defer func(was bool) { p.inText = was }(p.inText)
		p.inText = true
	}
	if len(st.TextShadow) > 0 && p.shadow == nil && !p.allText {
		// The shadows are below the text, the first on top.
		for i := len(st.TextShadow) - 1; i >= 0; i-- {
			sh := st.TextShadow[i]
			if sh.Cur {
				sh.Color = st.Color
			}
			p.shadow = &sh
			if sh.Blur > 0 {
				// Drawn on a layer that is blurred, around the text and
				// its decorations.
				f := fr.font
				m := math.Ceil(1.5*sh.Blur) + f.Ascent()
				sh := sh
				if p.curT != nil {
					inv, _ := linearPart(*p.curT).invert()
					sh.X, sh.Y = inv.apply(sh.X, sh.Y)
				}
				r := Rect{fr.x + sh.X - m, fr.y + sh.Y - f.Ascent() - m, fr.w + 2*m, f.Ascent() + f.Descent() + 2*m}
				p.emit(Op{Kind: OpLayer, Width: 1, Radius: sh.Blur, R: r})
				p.text(fr)
				p.emit(Op{Kind: OpLayerEnd, Width: 1})
				continue
			}
			p.text(fr)
		}
		p.shadow = nil
	}
	// Underlines and overlines are below the text, line-throughs over it.
	p.decorations(fr, decoUnderline|decoOverline)
	for _, op := range textOps(fr) {
		p.temit(op)
	}
	asc, desc := fr.font.Ascent(), fr.font.Descent()
	p.extent(Rect{fr.x, fr.y - asc, fr.w, asc + desc})
	p.emphasis(fr)
	p.decorations(fr, decoLineThrough)
}

// textOps returns the operations that draw the text of fr: each word on
// its own when word-spacing makes the spaces wider than the font's.
func textOps(fr *frag) []Op {
	st := fr.st
	var ops []Op
	text := fr.text
	if st.WordSpacing != 0 && strings.ContainsAny(text, "  ") {
		// Each word on its own: the spaces are wider than the font's.
		x := fr.x
		var ws []float64 // the widths of the ops
		for text != "" {
			i := strings.IndexAny(text, "  ")
			w := text
			if i >= 0 {
				w = text[:i]
			}
			if w != "" {
				ops = append(ops, Op{Kind: OpText, X: x, Y: fr.y - st.posShift, Text: w, Font: fr.font, Color: st.fillColor(), Spacing: st.LetterSpacing, RTL: fr.rtl})
				ws = append(ws, fr.font.Width(w)+st.LetterSpacing*float64(spacedRunes(w)))
				x += ws[len(ws)-1]
			}
			if i < 0 {
				break
			}
			_, n := utf8.DecodeRuneInString(text[i:])
			sp := n
			// Combining marks stay on their space, before the spacing.
			for i+n < len(text) {
				r, m := utf8.DecodeRuneInString(text[i+n:])
				if !isMark(r) {
					break
				}
				n += m
			}
			sw := fr.font.Width(text[i : i+n])
			if n > sp {
				ops = append(ops, Op{Kind: OpText, X: x, Y: fr.y - st.posShift, Text: text[i : i+n], Font: fr.font, Color: st.fillColor(), Spacing: st.LetterSpacing, RTL: fr.rtl})
				ws = append(ws, sw)
			}
			x += sw + st.WordSpacing + st.LetterSpacing
			text = text[i+n:]
		}
		if fr.rtl {
			// Right to left: the first word on the right, with the
			// spacing of a space on its left.
			for k := range ops {
				ops[k].X = fr.x + x - ops[k].X - ws[k]
			}
		}
	} else {
		ops = append(ops, Op{Kind: OpText, X: fr.x, Y: fr.y - st.posShift, Text: text, Font: fr.font, Color: st.fillColor(), Spacing: st.LetterSpacing, RTL: fr.rtl, Ctx: fr.ctx})
	}
	if st.StrokeW > 0 {
		for i := range ops {
			ops[i].Width, ops[i].Stroke = st.StrokeW, st.strokeColor()
		}
	}
	return ops
}

// decorations paints the lines of the kinds in mask that the boxes the
// text is in decorate it with: each with the colour, style, thickness and
// font of its box.
func (p *painter) decorations(fr *frag, mask int) {
	if fr.w <= 0 {
		return
	}
	gaps, gapsDone := [][2]float64(nil), false
	for i, ds := range fr.st.Decos {
		lines := ds.Deco & mask
		if lines == 0 {
			continue
		}
		base, fs := fr.y, ds
		x, w := fr.x, fr.w
		if i < len(fr.decoAt) {
			at := fr.decoAt[i]
			base += at.dy
			fs = at.font
			x, w = x+at.l, w-at.l-at.r
		}
		if w <= 0 {
			continue
		}
		if !gapsDone {
			gaps, gapsDone = p.decoGaps(fr), true
		}
		f := p.l.font(fs)
		asc, desc := f.Ascent(), f.Descent()
		th0 := max(1, math.Round(fs.FontSize/16))
		th := th0
		ulPos, ulThick, fromFont := 0.0, 0.0, false
		if u, ok := f.(Underliner); ok {
			ulPos, ulThick, fromFont = u.Underline()
		}
		switch {
		case ds.decoThickFont && fromFont:
			th = max(1, math.Floor(ulThick+0.01))
		case !ds.DecoThick.Auto:
			th = max(1, math.Floor(ds.DecoThick.Px+0.01))
		}
		line := func(y float64, ink bool) {
			g := gaps
			if ink && skipsInk(fr.st, fr) {
				// The ink of the glyphs the line crosses, and around it as
				// far as the line is thick, up to 13 pixels, as browsers do.
				h := th
				if ds.DecoStyle == "double" || ds.DecoStyle == "wavy" {
					h = 3 * th
				}
				// As in browsers, the line is where it would be on the
				// baseline of the text, which vertical-align may move away
				// from that of the box.
				d, dy := min(th, 13), base-fr.y
				for _, sp := range textInk(fr, y-dy, y-dy+h) {
					g = append(g, [2]float64{sp[0] - d, sp[1] + d})
				}
			}
			for _, pc := range cutGaps(x, x+w, g) {
				p.decoLine(ds, pc[0], y, pc[1]-pc[0], th)
			}
		}
		if fr.st.orientVert() != vertNone {
			// In vertical text the underline is on the left of the text or
			// on the right, and an overline on the other side.
			under, over := lines&decoUnderline != 0, lines&decoOverline != 0
			off := 0.0
			if o := ds.UnderOffset; !o.Auto {
				off = o.Px + o.Pct/100*ds.FontSize
			}
			left, right := math.Round(base+desc), math.Round(base-asc)-(th-th0)
			if ds.underOver() {
				if under {
					line(math.Round(right-off), true)
				}
				if over {
					line(left, true)
				}
			} else {
				if under {
					line(math.Round(left+off), true)
				}
				if over {
					line(right, true)
				}
			}
			lines &^= decoUnderline | decoOverline
		}
		if lines&decoUnderline != 0 {
			// auto: just under the alphabetic baseline, a gap of half
			// the thickness and at least a pixel, as in browsers, not
			// down by the size of the font.
			y := math.Round(base + max(1, math.Ceil(th/2)))
			switch {
			case ds.UnderPos == "under":
				y = math.Round(base + desc)
			case ds.UnderPos == "from-font" && fromFont:
				y = math.Round(base + ulPos)
			}
			if o := ds.UnderOffset; !o.Auto {
				// From the alphabetic baseline, the bottom of the text or
				// where the font puts underlines.
				y = base + o.Px + o.Pct/100*ds.FontSize
				switch {
				case ds.UnderPos == "under":
					y += desc
				case ds.UnderPos == "from-font" && fromFont:
					y += ulPos
				}
				y = math.Round(y)
			}
			line(y, true)
		}
		if lines&decoOverline != 0 {
			// It grows up from the top of the text.
			line(math.Round(base-asc)-(th-th0), true)
		}
		if lines&decoLineThrough != 0 {
			// It grows both ways from its middle.
			line(math.Round(base-asc*0.32+th0/2-th/2), false)
		}
	}
}

// cutGaps returns the pieces of x0 to x1 outside the gaps.
func cutGaps(x0, x1 float64, gaps [][2]float64) [][2]float64 {
	pieces := [][2]float64{{x0, x1}}
	for _, g := range gaps {
		var next [][2]float64
		for _, pc := range pieces {
			if g[1] <= pc[0] || g[0] >= pc[1] {
				next = append(next, pc)
				continue
			}
			if g[0] > pc[0] {
				next = append(next, [2]float64{pc[0], g[0]})
			}
			if g[1] < pc[1] {
				next = append(next, [2]float64{g[1], pc[1]})
			}
		}
		pieces = next
	}
	return pieces
}

// decoLine paints a text decoration line of the style of ds with its top
// left corner at x, y.
func (p *painter) decoLine(ds *Style, x, y, w, th float64) {
	c := ds.DecoColor
	switch ds.DecoStyle {
	case "double":
		p.temit(Op{Kind: OpFill, R: Rect{x, y, w, th}, Color: c})
		p.temit(Op{Kind: OpFill, R: Rect{x, y + 2*th, w, th}, Color: c})
	case "dotted", "dashed":
		on, period := th, 2*th
		if ds.DecoStyle == "dashed" {
			on, period = 3*th, 5*th
		}
		// The pattern is in phase across the pieces of text.
		for g := math.Floor(x/period) * period; g < x+w; g += period {
			if l, r := max(g, x), min(g+on, x+w); r > l {
				p.temit(Op{Kind: OpFill, R: Rect{l, y, r - l, th}, Color: c})
			}
		}
	case "wavy":
		// A zigzag, two thicknesses high, in phase across the pieces of
		// text.
		amp := 2 * th
		step := 2 * th
		at := func(gx float64) Point {
			t := math.Mod(gx/step, 2) // 0 to 1 down, 1 to 2 up
			if t > 1 {
				t = 2 - t
			}
			return Point{gx, y + amp*t}
		}
		pts := []Point{at(x)}
		for g := (math.Floor(x/step) + 1) * step; g < x+w; g += step {
			pts = append(pts, at(g))
		}
		pts = append(pts, at(x+w))
		for i := len(pts) - 1; i >= 0; i-- {
			pts = append(pts, Point{pts[i].X, pts[i].Y + th})
		}
		p.temit(Op{Kind: OpPoly, Pts: pts, Color: c})
	default:
		p.temit(Op{Kind: OpFill, R: Rect{x, y, w, th}, Color: c})
	}
}

// svgLayers paints the layers of the inline <svg> b at r, and records the
// links in it, which t maps from its viewport to the page.
func (p *painter) svgLayers(b *Box, layers []svg.Layer, links []Link, r Rect, t affine) {
	if len(layers) > 1 && (stacks(b) || b.st.ContainPaint) {
		// A stacking context is a group that nothing blends out of.
		p.emit(Op{Kind: OpLayer, Width: 1, Isolate: true})
		defer p.emit(Op{Kind: OpLayerEnd, Width: 1})
	}
	for _, l := range layers {
		op := Op{Kind: OpImage, R: r, Img: l.RGBA}
		if l.Blend == "" {
			p.emit(op)
			continue
		}
		p.emit(Op{Kind: OpLayer, Width: 1, Text: l.Blend})
		p.emit(op)
		p.emit(Op{Kind: OpLayerEnd, Width: 1})
	}
	if b.st.Visibility != "visible" {
		return
	}
	for _, l := range links {
		l.R = mapBounds(t.then(affine{b.st.scale, 0, 0, b.st.scale, 0, 0}), l.R)
		p.addLink(l)
	}
}

// addLink records a link where it shows, inside the clips it is in.
func (p *painter) addLink(l Link) {
	l.Fixed = p.fixed
	if c, ok := p.clipNow(); ok {
		if l.R = l.R.Intersect(c); l.R.W <= 0 || l.R.H <= 0 {
			return
		}
	}
	p.page.Links = append(p.page.Links, l)
}

// clipNow returns the area that paint is clipped to now, on the page,
// false when there is none, or it is not known there.
func (p *painter) clipNow() (Rect, bool) {
	if p.curT != nil {
		return Rect{}, false
	}
	return p.top()
}

// registerInline records the link and the anchor of an inline box.
func (p *painter) registerInline(k *Box, r Rect) {
	if k.node == nil {
		return
	}
	// A box with visibility hidden takes no clicks, but is a target.
	if href := p.linkOf[k.node]; href != "" && k.st.Visibility == "visible" {
		p.addLink(Link{R: r, URL: href, Node: k.node})
	}
	p.anchor(k.node, k, r)
}

// addControl records a form control where it shows, inside the clips it
// is in. A text field shows only when the whole of it does: the field of
// the app goes over it.
func (p *painter) addControl(c Control) {
	if clip, ok := p.clipNow(); ok {
		if c.Kind == CtlText || c.Kind == CtlPassword || c.Kind == CtlTextArea {
			if in := c.Content.Intersect(clip); in.W < c.Content.W-1 || in.H < c.Content.H-1 {
				return
			}
		}
		if c.R = c.R.Intersect(clip); c.R.W <= 0 || c.R.H <= 0 {
			return
		}
	}
	p.page.Controls = append(p.page.Controls, c)
}

func (p *painter) anchor(n *html.Node, b *Box, r Rect) {
	if c, ok := p.clipNow(); ok {
		p.page.placeElementIn(n, b, r, p.fixed, c)
	} else {
		p.page.placeElement(n, b, r, p.fixed)
	}
	if p.fixed {
		return
	}
	y := r.Y
	for _, key := range []string{"id", "name"} {
		if v := attrVal(n, key); v != "" {
			if key == "name" && n.DataAtom != atom.A {
				continue
			}
			if _, ok := p.page.anchors[v]; !ok {
				p.page.anchors[v] = y
				if p.page.anchorNodes == nil {
					p.page.anchorNodes = map[string]*html.Node{}
				}
				p.page.anchorNodes[v] = n
			}
		}
	}
}

// background paints the background and borders of a box, and the content
// of a replaced box.
// emptyCell tells that a table cell has no content: nothing, or only
// collapsible white space.
func emptyCell(b *Box) bool {
	for _, k := range b.kids {
		if k.outOfFlow() {
			continue
		}
		if k.kind != kText || strings.Trim(k.text, " \t\n\r\f") != "" || k.st.preserveSpaces() {
			return false
		}
	}
	return true
}

func (p *painter) background(b *Box) {
	if b.trackGone {
		return
	}
	if b.kind == kInline || b.kind == kText || b.kind == kBr {
		if b.kind == kInline && b.node != nil && b.st.Visibility == "visible" {
			for _, r := range append(slices.Clip(b.spanRects), b.atomRects...) {
				if href := p.linkOf[b.node]; href != "" {
					p.addLink(Link{R: r, URL: href, Node: b.node})
				}
			}
		}
		return
	}
	p.placeScroller(b)
	if b.st.HideEmpty && !b.st.BorderCollapse && b.st.Display == "table-cell" && emptyCell(b) {
		return // empty-cells: hide
	}
	if len(b.colFrags) > 0 && !p.inFrag {
		p.inFrag = true
		p.inPieces(b, func() { p.background(b) })
		if (b.kind == kGrid || b.kind == kFlex) && b.geoT == nil {
			// The gap decorations of each piece may reach out of it.
			p.pieceUnclipped = true
			p.inPieces(b, func() { p.gapRules(b) })
			p.pieceUnclipped = false
		}
		p.inFrag = false
		if b.mcol != nil {
			p.columnRules(b) // they moved with their columns
		}
		return
	}
	plain := false // the background is painted with a border shape
	r := b.borderBox()
	if b.kind == kTable {
		r = inset(r, b.caps)
	}
	// A box with visibility hidden takes no clicks, but is a target. A
	// table is where its captions are too.
	if b.node != nil && b.st.Visibility != "visible" {
		p.anchor(b.node, b, b.borderBox())
	} else if b.node != nil {
		if href := p.linkOf[b.node]; href != "" {
			p.addLink(Link{R: r, URL: href, Node: b.node})
		}
		p.anchor(b.node, b, b.borderBox())
		if b.ctl != CtlNone {
			p.addControl(Control{R: r, Content: Rect{b.x, b.y, b.w, b.h}, Node: b.node, Kind: b.ctl, Fixed: p.fixed,
				Font: p.l.doc.fontDesc(b.st, p.l.fonts), Start: b.startSide(), Thumb: p.thumb(b)})
		}
	}
	p.extent(r)
	if b.st.Visibility != "visible" {
		if b.kind == kReplaced && b.node != nil && b.node.DataAtom == atom.Svg && b.node.FirstChild != nil {
			// What in it is visible, or filtered, is drawn.
			p.replaced(b)
		}
		return
	}
	if b.kind == kRow || b.kind == kRowGroup || b.st.Display == "table-column" || b.st.Display == "table-column-group" {
		// The background of a row, row group or column shows behind its
		// cells, not in the spacing between them.
		g := bgBox{r: r, bw: b.b, pad: b.p}
		if b.kind == kRow {
			p.shadows(b.st, g, false)
		}
		rects, cells := tablePartCells(b)
		for i, c := range rects {
			// Its cells move with the piece of it painted.
			c.X, c.Y = c.X+p.fragD.X, c.Y+p.fragD.Y
			// In the border shape of the cell, if it has one.
			end := func() {}
			if k := cells[i]; k != nil {
				end = p.inBorderShape(k.st, p.boxGeom(k, k.borderBox()))
			}
			p.paintBackground(b.st, g, &c, true, nil)
			end()
		}
		return
	} else {
		var paint *Rect
		color := true
		if b == p.l.root {
			// The root's background covers the canvas, which has its
			// colour already.
			paint = &Rect{0, 0, max(p.l.vw, r.X+r.W+b.m[1]), max(p.l.vh, r.Y+r.H+b.m[2])}
			color = b.st.BgColor.Over(css.Color{R: 255, G: 255, B: 255, A: 255}) != p.page.Background || p.rootGroup
		}
		g := p.boxGeom(b, r)
		if p.paintCanvas {
			p.paintBackground(b.st, g, paint, color, func() []Op { return p.textOps(b) })
			return
		}
		p.shadows(b.st, g, false)
		if b == p.l.root && p.canvasDone {
			// Only the borders are left.
		} else if b.cb == nil && b != p.l.root && plainShape(b.st) {
			// The background with the border, in one, as SVG draws a
			// shape.
			p.shapeBox(b.st, g)
			plain = true
		} else {
			end := p.inBorderShape(b.st, g)
			if in := b.cbInset; b.cb != nil && in != [4]float64{} {
				p.pushClip(inset(r, in))
				p.paintBackground(b.st, g, paint, color, func() []Op { return p.textOps(b) })
				p.popClip()
			} else {
				p.paintBackground(b.st, g, paint, color, func() []Op { return p.textOps(b) })
			}
			end()
		}
		p.shadows(b.st, g, true)
	}
	if b.cb == nil && p.borderImage(b.st, r, b.b) {
		// The border image takes the place of the border styles.
	} else if b.cb == nil && b.legend != nil && b.legend.parent == b {
		p.legendBorders(b, r)
	} else if b.cb == nil && b.st.BorderShape != nil {
		if !plain {
			p.shapeBorders(b.st, p.boxGeom(b, r), false)
		}
	} else if b.cb == nil {
		p.borders(b.st, r, b.b, usedRadii(b.st, r))
	}
	if b.kind == kReplaced {
		if b.frame != nil && p.blockPhase {
			// A block-level frame paints its document with the inline
			// content, over the backgrounds of the blocks after it.
			p.deferred = append(p.deferred, b)
		} else {
			p.replaced(b)
		}
	}
	if b.mcol != nil && len(b.colFrags) == 0 {
		p.columnRules(b)
	}
	if (b.kind == kGrid || b.kind == kFlex) && (!p.inFrag || b.geoT != nil) {
		p.gapRules(b)
	}
}

// legendBorders paints the borders of a fieldset with a rendered legend:
// the block-start border where legendOff puts it, and not behind the
// legend.
func (p *painter) legendBorders(b *Box, r Rect) {
	m, s := b.legendMap(r)
	bw := b.b
	bw[s] -= b.legendExtra
	// The logical size of the border box, and its border.
	w, h := r.W, r.H
	if swapsAxes(m) {
		w, h = h, w
	}
	lb := logicalSides(linearPart(m), b.b)
	top := b.legendOff
	pr := mapRect(m, Rect{0, top, w, h - top})
	// The legend, from the left of the content box.
	x0 := lb[3] + b.p[physSide(linearPart(m), 3)] + b.legendGap[0]
	x1 := x0 - b.legendGap[0] + b.legendGap[1]
	y := max(top+lb[0]-b.legendExtra, b.legendGap[2]) // below the border and the legend
	radii := usedRadii(b.st, pr)
	for _, c := range []Rect{
		{0, top, x0, h - top},
		{x1, top, w - x1, h - top},
		{x0, y, x1 - x0, h - y},
	} {
		if c.W <= 0 || c.H <= 0 {
			continue
		}
		// Its edges rounded, as those of the background of the legend
		// that would cover the border are.
		c = mapRect(m, c)
		cx, cy := math.Round(c.X), math.Round(c.Y)
		p.pushClip(Rect{cx, cy, math.Round(c.Right()) - cx, math.Round(c.Bottom()) - cy})
		p.borders(b.st, pr, bw, radii)
		p.popClip()
	}
}

// legendMap returns the map of the logical directions of fieldset b,
// with the origin at the start of its border box r, onto the page, and
// the physical side of its block-start border, which holds its legend.
func (b *Box) legendMap(r Rect) (affine, int) {
	if b.legendLin == nil {
		return affine{1, 0, 0, 1, r.X, r.Y}, 0
	}
	lin := *b.legendLin
	w, h := r.W, r.H
	if swapsAxes(lin) {
		w, h = h, w
	}
	m := fitMap(lin, w, h)
	m[4] += r.X
	m[5] += r.Y
	return m, physSide(lin, 0)
}

func shade(c css.Color, f float64) css.Color {
	m := func(v uint8) uint8 { return uint8(max(0, min(255, float64(v)*f))) }
	if f > 1 {
		m = func(v uint8) uint8 { return uint8(min(255, float64(v)+(255-float64(v))*(f-1))) }
	}
	return css.Color{R: m(c.R), G: m(c.G), B: m(c.B), A: c.A}
}

// borderShades returns the dark and light colours of 3D borders in c.
func borderShades(c css.Color) (dark, light css.Color) {
	if c.R == 0 && c.G == 0 && c.B == 0 {
		return css.Color{R: 0x40, G: 0x40, B: 0x40, A: c.A}, css.Color{R: 0xa0, G: 0xa0, B: 0xa0, A: c.A}
	}
	return shade(c, 0.6), shade(c, 1.4)
}

// borders paints the four borders of a border box.
func (p *painter) borders(st *Style, r Rect, bw [4]float64, radii Radii) {
	if bw == [4]float64{} {
		return
	}
	if !radii.zero() {
		p.roundBorders(st, r, bw, radii)
		return
	}
	x0, y0, x1, y1 := r.X, r.Y, r.Right(), r.Bottom()
	// The colour of the first side that has a border.
	var c css.Color
	for i := range 4 {
		if bw[i] > 0 {
			c = st.BorderColor[i]
			break
		}
	}
	same := true
	for i := range 4 {
		if bw[i] > 0 && (st.BorderStyle[i] != "solid" || st.BorderColor[i] != c) {
			same = false
		}
	}
	if same {
		// Rectangles do not show seams at the corners.
		if c.IsZero() {
			return
		}
		if bw[0] > 0 {
			p.emit(Op{Kind: OpFill, R: Rect{x0, y0, r.W, bw[0]}, Color: c})
		}
		if bw[2] > 0 {
			p.emit(Op{Kind: OpFill, R: Rect{x0, y1 - bw[2], r.W, bw[2]}, Color: c})
		}
		if bw[3] > 0 {
			p.emit(Op{Kind: OpFill, R: Rect{x0, y0 + bw[0], bw[3], r.H - bw[0] - bw[2]}, Color: c})
		}
		if bw[1] > 0 {
			p.emit(Op{Kind: OpFill, R: Rect{x1 - bw[1], y0 + bw[0], bw[1], r.H - bw[0] - bw[2]}, Color: c})
		}
		return
	}
	// The outer and inner corners of each side.
	quad := func(i int, inset0, inset1 float64) []Point {
		t, rt, bt, lt := bw[0], bw[1], bw[2], bw[3]
		a, b := inset0, inset1 // fraction of the width: from outer (0) to inner (1)
		switch i {
		case 0:
			return []Point{{x0 + lt*a, y0 + t*a}, {x1 - rt*a, y0 + t*a}, {x1 - rt*b, y0 + t*b}, {x0 + lt*b, y0 + t*b}}
		case 1:
			return []Point{{x1 - rt*a, y0 + t*a}, {x1 - rt*a, y1 - bt*a}, {x1 - rt*b, y1 - bt*b}, {x1 - rt*b, y0 + t*b}}
		case 2:
			return []Point{{x1 - rt*a, y1 - bt*a}, {x0 + lt*a, y1 - bt*a}, {x0 + lt*b, y1 - bt*b}, {x1 - rt*b, y1 - bt*b}}
		}
		return []Point{{x0 + lt*a, y1 - bt*a}, {x0 + lt*a, y0 + t*a}, {x0 + lt*b, y0 + t*b}, {x0 + lt*b, y1 - bt*b}}
	}
	for i := range 4 {
		w := bw[i]
		if w <= 0 {
			continue
		}
		c := st.BorderColor[i]
		if c.IsZero() {
			continue
		}
		dark, light := borderShades(c)
		topLeft := i == 0 || i == 3
		switch st.BorderStyle[i] {
		case "dashed", "dotted":
			p.dashes(i, r, bw, c, st.BorderStyle[i] == "dotted")
		case "double":
			if w >= 3 {
				p.emit(Op{Kind: OpPoly, Pts: quad(i, 0, 1.0/3), Color: c})
				p.emit(Op{Kind: OpPoly, Pts: quad(i, 2.0/3, 1), Color: c})
			} else {
				p.emit(Op{Kind: OpPoly, Pts: quad(i, 0, 1), Color: c})
			}
		case "inset", "outset":
			cc := dark
			if topLeft == (st.BorderStyle[i] == "outset") {
				cc = light
			}
			if st.BorderStyle[i] == "inset" && topLeft {
				cc = dark
			}
			p.emit(Op{Kind: OpPoly, Pts: quad(i, 0, 1), Color: cc})
		case "groove", "ridge":
			c1, c2 := dark, light
			if st.BorderStyle[i] == "ridge" {
				c1, c2 = light, dark
			}
			if !topLeft {
				c1, c2 = c2, c1
			}
			p.emit(Op{Kind: OpPoly, Pts: quad(i, 0, 0.5), Color: c1})
			p.emit(Op{Kind: OpPoly, Pts: quad(i, 0.5, 1), Color: c2})
		default:
			p.emit(Op{Kind: OpPoly, Pts: quad(i, 0, 1), Color: c})
		}
	}
}

func (p *painter) dashes(i int, r Rect, bw [4]float64, c css.Color, dotted bool) {
	w := bw[i]
	dash := w * 3
	if dotted {
		dash = w
	}
	// The pattern spans the side from pixel to pixel, so that a side of
	// a fractional length has the dashes of its pixels.
	if i == 0 || i == 2 {
		x0, x1 := math.Round(r.X), math.Round(r.Right())
		r.X, r.W = x0, x1-x0
	} else {
		y0, y1 := math.Round(r.Y), math.Round(r.Bottom())
		r.Y, r.H = y0, y1-y0
	}
	var length float64
	horizontal := i == 0 || i == 2
	if horizontal {
		length = r.W
	} else {
		length = r.H
	}
	n := int(length / (2 * dash))
	if n < 1 {
		n = 1
	}
	step := length / float64(2*n-1)
	if step <= 0 {
		return
	}
	for k := 0; k < 2*n-1; k += 2 {
		off := float64(k) * step
		var dr Rect
		switch i {
		case 0:
			dr = Rect{r.X + off, r.Y, step, w}
		case 2:
			dr = Rect{r.X + off, r.Bottom() - w, step, w}
		case 1:
			dr = Rect{r.Right() - w, r.Y + off, w, step}
		default:
			dr = Rect{r.X, r.Y + off, w, step}
		}
		if dotted && w > 2 {
			p.emit(Op{Kind: OpEllipse, R: dr, Color: c})
		} else {
			p.emit(Op{Kind: OpFill, R: dr, Color: c})
		}
	}
}

// replaced paints the content of an image or a form control.
func (p *painter) replaced(b *Box) {
	if b.isControl() && b.lineT != nil && b.ctl != CtlCheckbox && b.ctl != CtlRadio {
		// A form control is drawn in its frame, see writing.go.
		t, undo := b.controlFrame()
		defer undo()
		defer p.setT(p.setT(t))
	}
	cr := Rect{b.x, b.y, b.w, b.h}
	st := b.st
	// The content is clipped to the content box, but not along an axis
	// whose overflow is visible as given.
	clip := cr
	visX := st.OvClip.VisX && st.OvClip.X == ""
	visY := st.OvClip.VisY && st.OvClip.Y == ""
	if visX {
		clip.X, clip.W = -1e7, 2e7
	}
	if visY {
		clip.Y, clip.H = -1e7, 2e7
	}
	if (b.img != nil || b.frame != nil || b.node != nil && b.node.DataAtom == atom.Svg) && !visX && !visY {
		// An image is clipped to the inner curve of rounded corners.
		g := p.boxGeom(b, b.borderBox())
		if a := clipBox(b); b.st.BorderShape != nil {
			// And to the inner edge of a border shape.
			p.pushPathClip(cr, a.pts)
			defer p.popClip()
		} else if r, rad := g.area("content-box"); !rad.zero() {
			if pts := g.areaPath("content-box"); pts != nil {
				p.pushPathClip(r, pts)
			} else {
				p.pushRoundClip(r, rad)
			}
			defer p.popClip()
		}
	}
	if b.frame != nil {
		p.paintFrame(b.node, b.frame, cr, b.st.scale)
		return
	}
	if b.node != nil && b.node.DataAtom == atom.Frameset {
		p.paintFrameset(b.node, cr, 0)
		return
	}
	if gc, ok := b.img.(*gradientContent); ok {
		if img := p.l.doc.gradientImage(gc.g, cr.W, cr.H, st.Color); img != nil {
			p.emit(Op{Kind: OpImage, R: cr, Img: img})
		}
		return
	}
	if b.img != nil {
		// The natural size in device pixels, 0 where the image has none.
		var nw, nh, ratio float64
		si, _ := b.img.(*svg.Image)
		if si != nil && si.Src != "" {
			nw, nh, ratio = svg.Natural(si.Src)
			nw, nh = nw*b.st.scale, nh*b.st.scale
		} else {
			si = nil
			nw, nh = imageSize(b.img)
			nw, nh = nw*b.st.scale, nh*b.st.scale
			if nw <= 0 || nh <= 0 {
				return
			}
			ratio = nw / nh
		}
		dst := objectRect(st, cr, nw, nh, ratio)
		if st.ObjectViewBox != nil {
			// The view box, a part of the image at its natural size,
			// is its natural size, and it is fitted and placed as the
			// image would be; the image is scaled with it.
			w, h := nw, nh
			switch {
			case w == 0 && h > 0 && ratio > 0:
				w = h * ratio
			case h == 0 && w > 0 && ratio > 0:
				h = w / ratio
			}
			if vb, ok := st.ObjectViewBox.rect(w, h); ok && w > 0 && h > 0 {
				d := objectRect(st, cr, vb.W, vb.H, vb.W/vb.H)
				kx, ky := d.W/vb.W, d.H/vb.H
				dst = Rect{d.X - vb.X*kx, d.Y - vb.Y*ky, w * kx, h * ky}
				ratio = w / h
			}
		}
		if si != nil {
			// Drawn at its size, sharp; without a viewBox it is not
			// scaled. Its edges are snapped to pixels, so that images
			// next to each other meet. An image drawn at its ratio
			// fills the snapped box, as it would the box. The edges are
			// first held to 1/64 pixel, as layout units in browsers are,
			// so that a size a hair below a whole pixel is that pixel.
			snap := func(v float64) float64 { return math.Round(math.Round(v*64) / 64) }
			x0, y0 := snap(dst.X), snap(dst.Y)
			w, h := int(snap(dst.Right())-x0), int(snap(dst.Bottom())-y0)
			fill := false
			if float64(w) != dst.W || float64(h) != dst.H {
				fill = ratio > 0 && dst.H > 0 && math.Abs(dst.W/dst.H/ratio-1) < 1e-6
			}
			if w <= 0 || h <= 0 {
				return
			}
			img := p.l.doc.svgImage(si, w, h, b.st.scale, fill, st.Dark())
			if img == nil {
				return
			}
			r := Rect{x0, y0, float64(w), float64(h)}
			doc, scale, dark := p.l.doc, b.st.scale, st.Dark()
			op := Op{Kind: OpImage, R: r, Img: img, Redraw: func(w2, h2 int) image.Image {
				return doc.svgImage(si, w2, h2, scale*float64(w2)/float64(w), fill, dark)
			}}
			if r.X < math.Round(clip.X) || r.Y < math.Round(clip.Y) || r.Right() > math.Round(clip.Right()) || r.Bottom() > math.Round(clip.Bottom()) {
				p.pushClip(clip)
				p.emit(op)
				p.popClip()
			} else {
				p.emit(op)
			}
			return
		}
		img := b.img
		if b.imgFilters != nil && dst.W > 0 && dst.H > 0 {
			// Filtered at its natural size, with the lengths of the
			// filters scaled from the size it is drawn at.
			k := [2]float64{nw / dst.W, nh / dst.H}
			if b.imgFilt == nil || b.imgScale != k {
				fs := usedFilters(&Style{Filters: b.imgFilters, Color: st.Color})
				b.imgFilt, b.imgScale = filterRaster(b.img, fs, k[0], k[1], false), k
			}
			if img = b.imgFilt; img == nil {
				return
			}
		}
		if dst != cr {
			p.pushClip(clip)
			p.emit(Op{Kind: OpImage, R: dst, Img: img, Pixelated: st.Pixelated})
			p.popClip()
		} else {
			p.emit(Op{Kind: OpImage, R: dst, Img: img, Pixelated: st.Pixelated})
		}
		return
	}
	if b.node != nil && b.node.DataAtom == atom.Svg {
		w, h := int(math.Round(cr.W)), int(math.Round(cr.H))
		m := 0
		vc := replacedClip(b)
		x, y := math.Round(cr.X), math.Round(cr.Y)
		t, transformed := p.svgTransform(b)
		clipX, clipY := vc.X > -1e5, vc.Y > -1e5
		if vc != cr && (!transformed || !clipX && !clipY) {
			// What overflows the viewport shows, as far as half the size
			// of the image around it, or further around a small one, for
			// an image of up to 512 pixels, which costs little; and as far
			// as the overflow clip edge in an axis that clips.
			m = min(max(max(w, h)/2, min(2*max(w, h), (512-max(w, h))/2)), 1024)
			if clipX || clipY {
				out := 0.0
				if clipX {
					out = max(out, cr.X-vc.X, vc.Right()-cr.Right())
				}
				if clipY {
					out = max(out, cr.Y-vc.Y, vc.Bottom()-cr.Bottom())
				}
				m = min(max(m, int(math.Ceil(out))), 1024)
				p.pushClip(vc)
				defer p.popClip()
			}
		}
		if transformed {
			// Transformed, it is drawn in the bounds of its corners, or
			// of what overflows around them.
			fm := float64(m)
			x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
			for _, c := range [4][2]float64{{x - fm, y - fm}, {x + float64(w) + fm, y - fm}, {x - fm, y + float64(h) + fm}, {x + float64(w) + fm, y + float64(h) + fm}} {
				px, py := t.apply(c[0], c[1])
				x0, y0, x1, y1 = min(x0, px), min(y0, py), max(x1, px), max(y1, py)
			}
			x0, y0, x1, y1 = math.Floor(x0), math.Floor(y0), math.Ceil(x1), math.Ceil(y1)
			if w <= 0 || h <= 0 || x1-x0 < 1 || y1-y0 < 1 || x1-x0 > 8192 || y1-y0 > 8192 {
				return
			}
			pre := translation2D(-x0, -y0).then(t).then(translation2D(x, y))
			out := image.Pt(int(x1-x0), int(y1-y0))
			layers, links := p.l.doc.inlineSVGAffine(b.node, w, h, m, &pre, out, m == 0, b.st.scale, st.Color, p.l.fonts)
			p.svgLayers(b, layers, links, Rect{x0, y0, x1 - x0, y1 - y0}, t.then(translation2D(x, y)))
			return
		}
		if k := min(p.sharp, 8); k > 1 && float64(max(w, h)+2*m)*k <= 4096 {
			fm := float64(m)
			r := Rect{x - fm, y - fm, float64(w) + 2*fm, float64(h) + 2*fm}
			pre := affine{k, 0, 0, k, fm * k, fm * k}
			out := image.Pt(int(math.Round(r.W*k)), int(math.Round(r.H*k)))
			layers, links := p.l.doc.inlineSVGAffine(b.node, w, h, m, &pre, out, m == 0, b.st.scale, st.Color, p.l.fonts)
			p.svgLayers(b, layers, links, r, translation2D(x, y))
			return
		}
		layers, links := p.l.doc.inlineSVG(b.node, w, h, m, b.st.scale, st.Color, p.l.fonts)
		fm := float64(m)
		p.svgLayers(b, layers, links, Rect{x - fm, y - fm, float64(w) + 2*fm, float64(h) + 2*fm}, translation2D(x, y))
		return
	}
	f := p.l.font(st)
	textAt := func(s string, x float64, clip Rect) {
		if s == "" {
			return
		}
		y := lineInControl(st, f, clip)
		p.pushClip(clip)
		p.controlText(x, math.Round(y), s, st.Direction == "rtl", f, st.fillColor())
		p.popClip()
	}
	if b.isGauge {
		// A gray track with the filled part, in the content box.
		r := p.snapControl(cr)
		if r.W > 0 && r.H > 0 {
			rad := min(r.H/2, 4*b.st.scale)
			p.emit(Op{Kind: OpFill, R: r, Color: sliderColor(b, 0, css.Color{R: 0xef, G: 0xef, B: 0xef, A: 255}), Radius: rad})
			if b.gauge > 0 {
				w := math.Round(r.W * b.gauge)
				fill := sliderColor(b, 1, b.gaugeColor)
				if st.Direction == "rtl" {
					p.emit(Op{Kind: OpFill, R: Rect{r.Right() - w, r.Y, w, r.H}, Color: fill, Radius: rad})
				} else {
					p.emit(Op{Kind: OpFill, R: Rect{r.X, r.Y, w, r.H}, Color: fill, Radius: rad})
				}
			}
		}
		return
	}
	switch b.ctl {
	case CtlText, CtlPassword:
		text, ts := b.ctlText, st
		if text == "" && b.node != nil {
			if ph := attrVal(b.node, "placeholder"); ph != "" {
				// The placeholder, in the style of ::placeholder.
				text, ts = ph, b.placeholder
				if ts == nil {
					g := *st
					g.Color = css.Color{R: 0x75, G: 0x75, B: 0x75, A: 255}
					ts = &g
				} else if ts.Direction != st.Direction || ts.WritingMode != st.WritingMode || ts.Upright != st.Upright {
					// Its writing mode, direction and text orientation
					// are those of the field.
					g := *ts
					g.Direction, g.WritingMode, g.Upright = st.Direction, st.WritingMode, st.Upright
					ts = &g
				}
			}
		}
		p.fieldLine(b, ts, text, cr)
	case CtlTextArea:
		// The text is in lines in the content box, clipped by the
		// padding box.
		p.pushClip(b.paddingBox())
		p.lines(p.l.textAreaLines(b))
		p.popClip()
	case CtlSelect:
		if !b.selectArrow() {
			textAt(b.ctlText, cr.X, cr)
			break
		}
		textAt(b.ctlText, cr.X+2, Rect{cr.X, cr.Y, cr.W - 16*b.st.scale, cr.H})
		// The arrow.
		s := 4 * b.st.scale
		top, lh := controlLine(st, f, cr)
		cx, cy := cr.Right()-8*b.st.scale, top+lh/2
		p.emit(Op{Kind: OpPoly, Pts: []Point{{cx - s, cy - s/2}, {cx + s, cy - s/2}, {cx, cy + s/2}}, Color: st.Color})
	case CtlCheckbox:
		r := snapRect(b.borderBox())
		if r.W <= 0 || r.H <= 0 {
			break
		}
		if b.isSwitch {
			p.switchControl(b, r)
			break
		}
		if b.node == nil || !p.l.doc.isChecked(b.node) {
			// The native look: a white box with a gray edge, drawn in
			// the border box rounded to whole pixels, wherever it is.
			e := min(b.st.scale, r.W/2, r.H/2)
			p.emit(Op{Kind: OpFill, R: r, Color: css.Color{R: 0x76, G: 0x76, B: 0x76, A: 255}, Radius: 2 * b.st.scale})
			p.emit(Op{Kind: OpFill, R: Rect{r.X + e, r.Y + e, r.W - 2*e, r.H - 2*e}, Color: css.Color{R: 255, G: 255, B: 255, A: 255}, Radius: max(0, 2*b.st.scale-e)})
		} else {
			p.emit(Op{Kind: OpFill, R: r, Color: b.st.accentColor(defaultAccent), Radius: 2 * b.st.scale})
			w := r.W
			pts := []Point{
				{r.X + w*0.18, r.Y + w*0.50}, {r.X + w*0.30, r.Y + w*0.38}, {r.X + w*0.43, r.Y + w*0.52},
				{r.X + w*0.72, r.Y + w*0.22}, {r.X + w*0.84, r.Y + w*0.34}, {r.X + w*0.43, r.Y + w*0.76},
			}
			p.emit(Op{Kind: OpPoly, Pts: pts, Color: css.Color{R: 255, G: 255, B: 255, A: 255}})
		}
	case CtlRadio:
		r := snapRect(b.borderBox())
		if r.W <= 0 || r.H <= 0 {
			break
		}
		if b.node == nil || !p.l.doc.isChecked(b.node) {
			e := min(b.st.scale, r.W/2, r.H/2)
			p.emit(Op{Kind: OpEllipse, R: r, Color: css.Color{R: 0x76, G: 0x76, B: 0x76, A: 255}})
			p.emit(Op{Kind: OpEllipse, R: Rect{r.X + e, r.Y + e, r.W - 2*e, r.H - 2*e}, Color: css.Color{R: 255, G: 255, B: 255, A: 255}})
		} else {
			p.emit(Op{Kind: OpEllipse, R: r, Color: b.st.accentColor(defaultAccent)})
			in := r.W * 0.3
			p.emit(Op{Kind: OpEllipse, R: Rect{r.X + in, r.Y + in, r.W - 2*in, r.H - 2*in}, Color: css.Color{R: 255, G: 255, B: 255, A: 255}})
		}
	case CtlFile:
		x, w := cr.X, 0.0
		if bs := b.fileButton; bs != nil {
			w = p.fileButton(bs, cr)
		}
		if st.Direction != "rtl" {
			x += w
		}
		textAt(b.ctlText, x, Rect{x, cr.Y, cr.W - w, cr.H})
	case CtlRange:
		p.slider(b, p.snapControl(cr))
	}
	if b.node != nil {
		switch b.node.DataAtom {
		case atom.Audio:
			// Its controls; a video without data or a poster shows
			// nothing, its background shows through.
			p.emit(Op{Kind: OpFill, R: cr, Color: css.Color{R: 0x20, G: 0x20, B: 0x20, A: 255}})
		}
	}
}

// inkUnion returns r grown to take in the boxes in flow in b and its
// lines of text, without what is in boxes that clip their overflow.
func inkUnion(b *Box, r Rect) Rect {
	add := func(k Rect) {
		if k.W <= 0 && k.H <= 0 {
			return
		}
		x0, y0 := min(r.X, k.X), min(r.Y, k.Y)
		r = Rect{x0, y0, max(r.Right(), k.Right()) - x0, max(r.Bottom(), k.Bottom()) - y0}
	}
	if b.lineT == nil {
		for _, ln := range b.lines {
			for _, fr := range ln.frags {
				if fr.kind == fText {
					add(Rect{fr.x, ln.y, fr.w, ln.h})
				}
			}
		}
	}
	for _, k := range b.kids {
		if k.kind == kText || k.kind == kBr || k.st.Position == "absolute" || k.st.Position == "fixed" || k.st.Visibility != "visible" {
			continue
		}
		if k.kind == kInline {
			for _, sr := range k.spanRects {
				add(sr)
			}
		} else {
			add(k.borderBox())
		}
		if !clips(k) {
			r = inkUnion(k, r)
		}
	}
	return r
}

// defaultAccent is the accent colour of controls when accent-color is
// auto.
var defaultAccent = css.Color{R: 0x00, G: 0x75, B: 0xff, A: 255}

// switchControl draws a checkbox with the switch attribute in its border
// box r: a rounded track with a round thumb at its inline start when off,
// at its inline end in the accent color when on.
func (p *painter) switchControl(b *Box, r Rect) {
	st := b.st
	on := b.node != nil && p.l.doc.isChecked(b.node)
	alpha := uint8(255)
	if b.node != nil && isDisabled(b.node) {
		alpha = 0x66
	}
	gray := css.Color{R: 0x76, G: 0x76, B: 0x76, A: alpha}
	white := css.Color{R: 255, G: 255, B: 255, A: 255}
	blue := st.accentColor(defaultAccent)
	blue.A = uint8(int(blue.A) * int(alpha) / 255)
	short := min(r.W, r.H)
	e := min(st.scale, short/2)
	if on {
		p.emit(Op{Kind: OpFill, R: r, Color: blue, Radius: short / 2})
	} else {
		p.emit(Op{Kind: OpFill, R: r, Color: gray, Radius: short / 2})
		p.emit(Op{Kind: OpFill, R: Rect{r.X + e, r.Y + e, r.W - 2*e, r.H - 2*e}, Color: white, Radius: max(0, short/2-e)})
	}
	// The thumb, inset in the track.
	in := 2 * e
	d := max(0, short-2*in)
	vertical := st.WritingMode != "" && st.WritingMode != "horizontal-tb"
	// Whether the thumb is at the right or bottom end of the track.
	end := on != (st.Direction == "rtl")
	if st.WritingMode == "sideways-lr" {
		end = !end // its inline start is at the bottom
	}
	x, y := r.X+in, r.Y+in
	if end {
		if vertical {
			y = r.Bottom() - in - d
		} else {
			x = r.Right() - in - d
		}
	}
	thumb := gray
	if on {
		thumb = white
	}
	p.emit(Op{Kind: OpEllipse, R: Rect{x, y, d, d}, Color: thumb})
}

// fileButton draws the button of a file input with content box cr, in the
// style bs of its ::file-selector-button, at the start, and returns how
// much room it takes with its margin.
func (p *painter) fileButton(bs *Style, cr Rect) float64 {
	const label = "Choose file"
	f := p.l.font(bs)
	var pad [4]float64
	for i := range pad {
		pad[i] = bs.Padding[i].Resolve(cr.W)
	}
	bw := bs.BorderWidth
	for i := range bw {
		if bs.BorderStyle[i] == "none" || bs.BorderStyle[i] == "hidden" {
			bw[i] = 0
		}
	}
	rtl := bs.Direction == "rtl"
	w := min(cr.W, f.Width(label)+pad[1]+pad[3]+bw[1]+bw[3])
	r := Rect{cr.X, cr.Y, w, cr.H}
	end := 1
	if rtl {
		r.X, end = cr.Right()-w, 3
	}
	if !bs.BgColor.IsZero() {
		p.emit(Op{Kind: OpFill, R: r, Color: bs.BgColor})
	}
	sides := [4]Rect{{r.X, r.Y, r.W, bw[0]}, {r.Right() - bw[1], r.Y, bw[1], r.H}, {r.X, r.Bottom() - bw[2], r.W, bw[2]}, {r.X, r.Y, bw[3], r.H}}
	for i, s := range sides {
		if bw[i] > 0 && !bs.BorderColor[i].IsZero() {
			p.emit(Op{Kind: OpFill, R: s, Color: bs.BorderColor[i]})
		}
	}
	in := Rect{r.X + bw[3] + pad[3], r.Y + bw[0] + pad[0], r.W - bw[1] - bw[3] - pad[1] - pad[3], r.H - bw[0] - bw[2] - pad[0] - pad[2]}
	p.pushClip(r)
	p.controlText(in.X, math.Round(lineInControl(bs, f, in)), label, rtl, f, bs.fillColor())
	p.popClip()
	return w + max(0, bs.Margin[end].Resolve(cr.W))
}

// fieldLine draws the line of text s of text field b in its content box
// cr, in style st: where text-align puts it when it fits, else from the
// start, with what text-overflow puts at the end unless it has the focus,
// as it is edited then.
func (p *painter) fieldLine(b *Box, st *Style, s string, cr Rect) {
	if s == "" {
		return
	}
	f := p.l.font(st)
	rtl := st.Direction == "rtl"
	indent := st.TextIndent.Resolve(cr.W)
	if st.IndentHanging {
		indent = 0 // the one line is the first
	}
	avail := cr.W - 1 - indent
	w := f.Width(s)
	if w > avail {
		// The text-overflow of the field is that of its placeholder too.
		if ell := overflowMarker(b.st, rtl); ell != "" && (b.node == nil || b.node != p.l.doc.autofocused()) {
			// Whole characters go from the end until the marker fits.
			rs := []rune(s)
			ew := f.Width(ell)
			n := len(rs)
			for n > 0 && f.Width(string(rs[:n]))+ew > avail {
				n--
			}
			s = string(rs[:n]) + ell
			w = f.Width(s)
		}
	}
	x := cr.X + 1 + indent
	switch a := lineAlign(st, rtl); {
	case w > avail:
		if rtl {
			x = cr.Right() - 1 - indent - w
		}
	case a == "center":
		x = cr.X + (cr.W-w)/2
	case (a == "end") != rtl:
		x = cr.Right() - 1 - w
		if rtl {
			x -= indent
		}
	}
	c := st.fillColor()
	if st.Opacity < 1 {
		c.A = uint8(math.Round(float64(c.A) * max(0, st.Opacity)))
	}
	y := lineInControl(b.st, f, cr)
	// A line taller than the content box overflows into the padding,
	// which is in the scrollable area of the field.
	clip := cr
	if pb := b.paddingBox(); pb.H > cr.H {
		clip.Y, clip.H = pb.Y, pb.H
	}
	p.pushClip(clip)
	p.controlText(x, math.Round(y), s, rtl, f, c)
	p.popClip()
}

// controlText draws the text s of a form control from x with its baseline
// at y: its bidi runs in the order they are shown.
func (p *painter) controlText(x, y float64, s string, rtl bool, f Font, c css.Color) {
	for _, r := range visualRuns(s, rtl) {
		p.emit(Op{Kind: OpText, X: x, Y: y, Text: r.text, Font: f, Color: c, RTL: r.rtl})
		x += f.Width(r.text)
	}
}

// lineInControl returns the baseline of the line of text in font f of a
// form control with style st and content box cr, which align-content
// places, in the middle by default.
func lineInControl(st *Style, f Font, cr Rect) float64 {
	top, lh := controlLine(st, f, cr)
	return top + (lh-(f.Ascent()+f.Descent()))/2 + f.Ascent()
}

// fieldBaseline returns the baseline of the text that the text field k
// shows, with ok false when k is no text field: it lines up that text.
func (l *layouter) fieldBaseline(k *Box) (y float64, ok bool) {
	// Under layout containment it has no baseline of its own.
	if k.kind == kReplaced && k.img == nil && k.fr == nil && (k.ctl == CtlText || k.ctl == CtlPassword || k.ctl == CtlRange) && !k.st.Cols.containLayout {
		return lineInControl(k.st, l.font(k.st), Rect{k.x, k.y, k.w, k.h}), true
	}
	return 0, false
}

// controlLine returns the top and the height of the line box of a form
// control, see lineInControl.
func controlLine(st *Style, f Font, cr Rect) (top, h float64) {
	h = st.lineHeightPx(f.LineHeight())
	top = cr.Y + controlShift(st, cr.H-h, true)
	if st.AlignContent == "normal" {
		top = cr.Y + (cr.H-h)/2 // also where the line overflows
	}
	return top, h
}

// snapRect rounds r to whole pixels: its position, and its size apart
// from that, so that it is as large wherever it is.
func snapRect(r Rect) Rect {
	return Rect{math.Round(r.X), math.Round(r.Y), math.Round(r.W), math.Round(r.H)}
}

// links finds the target of every element inside an <a href>.
func linkTargets(d *Document) map[*html.Node]string {
	m := map[*html.Node]string{}
	var walk func(n *html.Node, href string)
	walk = func(n *html.Node, href string) {
		if n.Type == html.ElementNode {
			if (n.DataAtom == atom.A || n.DataAtom == atom.Area) && n.Namespace == "" {
				if h, ok := getAttr(n, "href"); ok {
					href = d.Resolve(h)
				}
			}
			if href != "" {
				m[n] = href
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, href)
		}
	}
	walk(d.Root, "")
	return m
}

// collapsedTableOf returns the table of a cell, row or row group when its
// borders collapse, else nil.
func collapsedTableOf(b *Box) *Box {
	if b.kind != kRow && b.kind != kRowGroup && b.st.Display != "table-cell" {
		return nil
	}
	t := b.parent
	for t != nil && t.kind != kTable {
		t = t.parent
	}
	if t == nil || t.coll == nil || t.grid == nil || t.cb == nil {
		return nil
	}
	return t
}

// tablePartCells returns the border boxes of the cells that start in a
// row, row group, column or column group: its background shows behind
// each of them whole, also where the cell spans other rows or columns.
func tablePartCells(b *Box) ([]Rect, []*Box) {
	t := b.parent
	for t != nil && t.kind != kTable {
		t = t.parent
	}
	if t == nil || t.grid == nil {
		return []Rect{b.borderBox()}, []*Box{nil}
	}
	g := t.grid
	var out []Rect
	var cells []*Box
	for ri, row := range g.rows {
		for ci, c := range g.cells[ri] {
			col := g.cols[ri][ci]
			in := false
			switch {
			case b.kind == kRow:
				in = row == b
			case b.kind == kRowGroup:
				in = row.parent == b
			case col < len(g.colBox):
				in = g.colBox[col] == b || g.colGroup[col] == b
			}
			if in {
				if r := c.borderBox(); r.W > 0 && r.H > 0 {
					// Where the cell would be without the transforms
					// of it and the rows between it and b.
					for k := c; k != nil && k != b && k != t; k = k.parent {
						dx, dy := translation(k)
						r.X, r.Y = r.X-dx, r.Y-dy
					}
					out = append(out, r)
					cells = append(cells, c)
				}
			}
		}
	}
	return out, cells
}

type tileKey struct {
	img    image.Image
	nx, ny int
}

// tiled returns img repeated nx times across and ny times down.
func (d *Document) tiled(img image.Image, nx, ny int) image.Image {
	key := tileKey{img, nx, ny}
	if m, ok := d.tiles[key]; ok {
		return m
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || w*nx*h*ny > 1<<22 {
		return nil
	}
	m := image.NewRGBA(image.Rect(0, 0, w*nx, h*ny))
	for j := range ny {
		for i := range nx {
			draw.Draw(m, image.Rect(i*w, j*h, (i+1)*w, (j+1)*h), img, b.Min, draw.Src)
		}
	}
	if d.tiles == nil || len(d.tiles) > 64 {
		d.tiles = map[tileKey]image.Image{}
	}
	d.tiles[key] = m
	return m
}
