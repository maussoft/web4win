package engine

import (
	"math"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html/atom"
)

// Vertical writing modes (CSS Writing Modes 3) are laid out by the same
// code as horizontal ones, in logical coordinates: x runs in the inline
// direction and y in the block direction. Each box is laid out in a
// frame: that of the page, whose writing mode is that of the root, or
// that of a frame root, a box whose writing mode differs from the one of
// the frame it is in (an orthogonal flow, see 7.3), which lays out its
// content in a frame of its own. The styles of the boxes in a frame are
// seen through it (viewStyle): their physical sides and sizes are turned
// into the logical ones of the frame. Its parent sees a frame root as a
// box whose size its own frame gives, see frameLayout.
//
// After layout, toPhysical maps the boxes onto the page and gives them
// back their own styles. The lines stay in the coordinates of their frame,
// and are painted through the transform of their box (lineT), which turns
// the text.

// wmode is the orientation of a writing mode: how a frame in it lies on
// the page.
type wmode uint8

const (
	wmH   wmode = iota // horizontal-tb
	wmRL               // vertical-rl and sideways-rl: turned a quarter clockwise
	wmLR               // vertical-lr: mirrored about the diagonal, its lines turned as in wmRL
	wmSLR              // sideways-lr: turned a quarter counterclockwise
)

// propagateBody gives the root box rb the principal writing mode: the
// writing mode and direction of the body, when the root is an html
// element with one, and neither has containment (8). Only their used
// values on the root change, which its children do not inherit but its
// anonymous boxes have. The text of its inline boxes is set in the writing
// mode of the lines it is in.
func (d *Document) propagateBody(rb *Box) {
	if rb.node == nil || rb.node.DataAtom != atom.Html {
		return
	}
	var body *Style
	for c := rb.node.FirstChild; c != nil; c = c.NextSibling {
		if c.DataAtom == atom.Body {
			if ns := d.styles[c]; ns != nil {
				body = ns.st
			}
			break
		}
	}
	if body == nil || body.Display == "none" || body.contained() || rb.st.contained() ||
		body.WritingMode == rb.st.WritingMode && body.Direction == rb.st.Direction {
		return
	}
	from := rb.st.WritingMode
	var lines func(b *Box)
	lines = func(b *Box) {
		st := *b.st
		st.WritingMode = body.WritingMode
		st.Upright = st.Upright&^uprightVertical | body.Upright&uprightVertical
		b.st = &st
		for _, k := range b.kids {
			if (k.kind == kInline || k.kind == kText) && k.st.WritingMode == from {
				lines(k)
			}
		}
	}
	var set func(b *Box)
	set = func(b *Box) {
		st := *b.st
		st.WritingMode, st.Direction = body.WritingMode, body.Direction
		st.Upright = st.Upright&^uprightVertical | body.Upright&uprightVertical
		b.st = &st
		for _, k := range b.kids {
			if k.node == nil && k.pseudo == "" && k.kind == kBlock {
				set(k)
			} else if (k.kind == kInline || k.kind == kText) && k.st.WritingMode == from {
				lines(k)
			}
		}
	}
	set(rb)
}

// wmOf returns the orientation of the writing mode of a style.
func wmOf(st *Style) wmode {
	switch st.WritingMode {
	case "vertical-rl", "sideways-rl":
		return wmRL
	case "vertical-lr":
		return wmLR
	case "sideways-lr":
		return wmSLR
	}
	return wmH
}

// vertical tells that the lines of k run down the page.
func (k wmode) vertical() bool { return k != wmH }

// linear returns the map of the logical directions of k onto the page.
func (k wmode) linear() affine {
	switch k {
	case wmRL:
		return affine{0, 1, -1, 0, 0, 0}
	case wmLR:
		return affine{0, 1, 1, 0, 0, 0}
	case wmSLR:
		return affine{0, -1, 1, 0, 0, 0}
	}
	return identity
}

// physSideOf returns the physical side ("top", "right", ...) that a
// logical side (block-start, block-end, inline-start or inline-end) is on
// in the writing mode and the direction of s.
func (s *Style) physSideOf(name string) string {
	i := 0
	switch name {
	case "block-end":
		i = 2
	case "inline-start":
		i = 3
	case "inline-end":
		i = 1
	}
	if i != 0 && i != 2 && s.usedDirection() == "rtl" {
		i = 4 - i
	}
	return sideNames[physSide(wmOf(s).linear(), i)]
}

// isIdentity tells that m maps each point onto itself.
func isIdentity(m affine) bool { return m == identity }

// swapsAxes tells that m maps the horizontal axis onto the vertical one.
func swapsAxes(m affine) bool { return math.Abs(m[0]) < 0.5 }

// linearPart returns m without its translation.
func linearPart(m affine) affine { return affine{m[0], m[1], m[2], m[3], 0, 0} }

var sideNormals = [4][2]float64{{0, -1}, {1, 0}, {0, 1}, {-1, 0}}

// physSide returns the side (top, right, bottom, left) that m maps the
// side s onto.
func physSide(m affine, s int) int {
	n := sideNormals[s]
	x, y := m[0]*n[0]+m[2]*n[1], m[1]*n[0]+m[3]*n[1]
	switch {
	case y < -0.5:
		return 0
	case x > 0.5:
		return 1
	case y > 0.5:
		return 2
	}
	return 3
}

// logicalSides returns the values of the sides that m maps the sides of
// phys onto, in the order of the sides before m.
func logicalSides[T any](m affine, phys [4]T) [4]T {
	var out [4]T
	for s := range 4 {
		out[s] = phys[physSide(m, s)]
	}
	return out
}

// physicalSides undoes logicalSides.
func physicalSides[T any](m affine, log [4]T) [4]T {
	var out [4]T
	for s := range 4 {
		out[physSide(m, s)] = log[s]
	}
	return out
}

var cornerSigns = [4][2]float64{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}

// physCorner returns the corner (top left, top right, bottom right,
// bottom left) that m maps the corner c onto.
func physCorner(m affine, c int) int {
	n := cornerSigns[c]
	x, y := m[0]*n[0]+m[2]*n[1], m[1]*n[0]+m[3]*n[1]
	for i, s := range cornerSigns {
		if (x > 0) == (s[0] > 0) && (y > 0) == (s[1] > 0) {
			return i
		}
	}
	return c
}

// mapRect returns the rectangle that m maps r onto, for a map that keeps
// rectangles upright.
func mapRect(m affine, r Rect) Rect {
	x0, y0 := m.apply(r.X, r.Y)
	x1, y1 := m.apply(r.X+r.W, r.Y+r.H)
	return Rect{min(x0, x1), min(y0, y1), math.Abs(x1 - x0), math.Abs(y1 - y0)}
}

// fitMap returns the map m moved so that it maps the rectangle of size w
// by h at the origin onto one at the origin.
func fitMap(m affine, w, h float64) affine {
	m = linearPart(m)
	r := mapRect(m, Rect{W: w, H: h})
	m[4], m[5] = -r.X, -r.Y
	return m
}

// quarterTurns returns how many quarter turns clockwise the linear map m
// turns by, and false when it mirrors.
func quarterTurns(m affine) (uint8, bool) {
	switch {
	case m[0] > 0.5 && m[3] > 0.5:
		return 0, true
	case m[1] > 0.5 && m[2] < -0.5:
		return 1, true
	case m[0] < -0.5 && m[3] < -0.5:
		return 2, true
	case m[1] < -0.5 && m[2] > 0.5:
		return 3, true
	}
	return 0, false
}

// viewStyle returns st as a box in a frame whose directions map onto the
// page by m sees it: with the physical sides and sizes as the logical
// ones of the frame.
func viewStyle(st *Style, m affine) *Style {
	if isIdentity(linearPart(m)) {
		return st
	}
	c := *st
	ins := logicalSides(m, [4]css.Length{st.Top, st.Right, st.Bottom, st.Left})
	c.Top, c.Right, c.Bottom, c.Left = ins[0], ins[1], ins[2], ins[3]
	c.Margin = logicalSides(m, st.Margin)
	c.Padding = logicalSides(m, st.Padding)
	c.BorderWidth = logicalSides(m, st.BorderWidth)
	c.BorderStyle = logicalSides(m, st.BorderStyle)
	c.BorderColor = logicalSides(m, st.BorderColor)
	c.borderCur = logicalSides(m, st.borderCur)
	c.borderWidthSet = logicalSides(m, st.borderWidthSet)
	c.computedBorderW = logicalSides(m, st.computedBorderW)
	var trim uint8
	for s := range 4 {
		if st.MarginTrim&(1<<physSide(m, s)) != 0 {
			trim |= 1 << s
		}
	}
	c.MarginTrim = trim
	swap := swapsAxes(m)
	for k := range 4 {
		r := st.Radius[physCorner(m, k)]
		if swap {
			r[0], r[1] = r[1], r[0]
		}
		c.Radius[k] = r
	}
	if st.CornerShape != nil {
		var cs CornerShapes
		for k := range 4 {
			cs[k] = st.CornerShape[physCorner(m, k)]
		}
		c.CornerShape = &cs
	}
	if swap {
		c.Width, c.Height = st.Height, st.Width
		c.MinWidth, c.MinHeight = st.MinHeight, st.MinWidth
		c.MaxWidth, c.MaxHeight = st.MaxHeight, st.MaxWidth
		c.CISW, c.CISH = st.CISH, st.CISW
		if st.AspectRatio > 0 {
			c.AspectRatio = 1 / st.AspectRatio
		}
		c.OvClip.X, c.OvClip.Y = st.OvClip.Y, st.OvClip.X
		c.OvClip.VisX, c.OvClip.VisY = st.OvClip.VisY, st.OvClip.VisX
		c.OvClip.cx, c.OvClip.cy = st.OvClip.cy, st.OvClip.cx
	}
	return &c
}

// frameInfo is what a frame root keeps of its frame.
type frameInfo struct {
	kind  wmode   // the orientation of its own frame
	outer wmode   // and of the frame it is in
	inSt  *Style  // its style as its own frame sees it
	outSt *Style  // and as the frame it is in sees it
	in    Rect    // its border box in its own frame, at its last layout
	inGeo boxGeo  // and its geometry there
	inH   float64 // the height of its content there, as contentH
	// Its first baseline there from the top of its border box and its last
	// one from the bottom, if it has any.
	first, last float64
	hasBase     bool
	// While the intrinsic sizes of a grid item are measured: the height of
	// its grid area and the content height that has it fill that, when they
	// are known and else 0.
	areaH, fillH float64
}

// boxGeo is the geometry of a box.
type boxGeo struct {
	x, y, w, h float64
	m, b, p    [4]float64
}

func (b *Box) geo() boxGeo { return boxGeo{b.x, b.y, b.w, b.h, b.m, b.b, b.p} }

func (b *Box) setGeo(g boxGeo) { b.x, b.y, b.w, b.h, b.m, b.b, b.p = g.x, g.y, g.w, g.h, g.m, g.b, g.p }

// inside gives the frame root b its geometry and style in its own frame,
// for what is laid out in it after its layout, and returns what undoes
// that.
func (b *Box) inside() func() {
	f := b.fr
	if f == nil {
		return func() {}
	}
	g, st := b.geo(), b.st
	b.setGeo(f.inGeo)
	b.st, b.fr = f.inSt, nil
	return func() { b.setGeo(g); b.st, b.fr = st, f }
}

// inFrame gives the frame root b its geometry and style in its own frame
// like inside, for a change of its size there: what it returns sets its
// geometry in the frame it is in from that, with its margin box at (0, 0).
func (b *Box) inFrame() func() {
	f := b.fr
	b.inside()
	return func() {
		b.st, b.fr = f.outSt, f
		b.setOuter(f)
	}
}

// enterFrame gives the frame root b its style in its own frame, to lay it
// out there, and returns what gives it back that of the frame it is in.
func (b *Box) enterFrame() func() {
	f, cb := b.fr, b.cb
	if cb != nil && b.kind != kTable {
		// A cell: the borders that its table gives it.
		c := logicalSides(f.rel(), *cb)
		b.cb = &c
	}
	b.st, b.fr = f.inSt, nil
	return func() {
		b.st, b.fr = f.outSt, f
		if b.kind != kTable {
			b.cb = cb
		}
	}
}

// orth tells that the frame of a frame root is orthogonal to the one it
// is in: its inline axis is the block axis there.
func (f *frameInfo) orth() bool { return (f.kind == wmH) != (f.outer == wmH) }

// rel returns the map of the directions of the frame of f onto those of
// the frame it is in.
func (f *frameInfo) rel() affine {
	inv, _ := f.outer.linear().invert()
	return inv.then(f.kind.linear())
}

// local returns the map of the frame of the frame root b onto the frame
// it is in, from its border box there now.
func (f *frameInfo) local(b *Box) affine {
	ro := b.borderBox()
	m := fitMap(f.rel(), f.in.W, f.in.H)
	return translation2D(ro.X, ro.Y).then(m).then(translation2D(-f.in.X, -f.in.Y))
}

// viewKey identifies a style seen through a frame, see viewStyle.
type viewKey struct {
	st *Style
	k  wmode
}

// view returns st as seen in a frame of orientation k.
func (l *layouter) view(st *Style, k wmode) *Style {
	if k == wmH || st == nil {
		return st
	}
	key := viewKey{st, k}
	if v, ok := l.views[key]; ok {
		return v
	}
	if l.views == nil {
		l.views = map[viewKey]*Style{}
	}
	v := viewStyle(st, k.linear())
	v.viewOf, v.viewK = st, k
	v.Direction = st.usedDirection()
	l.views[key] = v
	return v
}

// canFrame tells that a box in a frame of orientation k can be a frame
// root: a block container, flex or grid container, form control or table that is not
// part of a ruby, nor of a table other than a cell or a caption. A grid container in a horizontal frame lays out
// its tracks in a vertical writing mode itself (see isVert), and so do
// its subgrids.
func canFrame(b *Box, k wmode) bool {
	switch b.kind {
	case kReplaced:
		if !b.isControl() {
			return false // an image has no writing mode of its own
		}
	case kBlock, kFlex, kTable:
	case kGrid:
		if k == wmH {
			return false
		}
	default:
		return false
	}
	if b.parent == nil || b.rubyCol || b.isLegend || b.st.Ruby != "" {
		return false
	}
	switch b.parent.kind {
	case kTable:
		return b.st.Display == "table-caption"
	case kRow:
		return b.kind == kBlock && b.st.Display == "table-cell"
	case kRowGroup:
		return false
	}
	return !internalTable(b.st.Display) && b.st.Display != "table-caption"
}

// setFrames finds the frame roots in b, which is in a frame of
// orientation k, and gives the boxes their styles as their frames see
// them.
func (l *layouter) setFrames(b *Box, k wmode) {
	if b.pst == nil {
		b.pst = b.st
	}
	own := wmOf(b.pst)
	inner := k
	switch {
	case own != k && canFrame(b, k):
		b.fr = &frameInfo{kind: own, outer: k, inSt: l.view(b.pst, own), outSt: l.view(b.pst, k)}
		if c := b.pst.ContainSize; b.fr.orth() && (c == 1 || c == 2) {
			// The containment of its inline size is of its height there.
			st := *b.fr.outSt
			st.ContainSize = 3 - c
			b.fr.outSt = &st
		}
		b.st = b.fr.outSt
		inner = own
	case k == wmLR && (b.kind == kInline || b.kind == kText || b.kind == kBr):
		// The lines of vertical-lr lie as those of vertical-rl: their
		// over side is on the right.
		b.st = l.view(b.pst, wmRL)
	default:
		b.st = l.view(b.pst, k)
		if k.vertical() && b.kind == kReplaced && !b.isControl() && swapsAxes(k.linear()) {
			b.intrW, b.intrH = b.intrH, b.intrW
		}
	}
	// The dominant baseline of vertical text is the central one, but not
	// with text-orientation: sideways (4.2).
	b.central = (inner == wmRL || inner == wmLR) && b.pst.verticalText()
	b.mirror = inner == wmLR
	b.inner = inner
	if b.markerSt != nil {
		b.markerSt = l.view(b.markerSt, inner)
	}
	for _, c := range b.kids {
		l.setFrames(c, inner)
	}
}

// frameLayout lays out the frame root b with its margin box at (0, 0),
// as layoutAtomic does, in a containing block cbW by cbH (-1 when not
// definite) of the frame it is in. w and h are the width and height of
// its content box there, or -1 for auto: auto sizes come from its frame,
// where the inline size fits the content and the block size is that of
// the content.
func (l *layouter) frameLayout(b *Box, w, h, cbW, cbH float64) {
	f := b.fr
	iw, ih, icW, icH := w, h, cbW, cbH
	if f.orth() {
		iw, ih, icW, icH = h, w, cbH, cbW
	}
	if p := b.parent; f.orth() && p != nil && p.containHeight(p.parentHeight()) >= 0 {
		icW = -1 // the height of its size containment is not definite
	}
	pctW := icW >= 0
	if icW < 0 {
		icW = l.orthogonalRoom(b)
	}
	// Percentages of margins and padding are of the inline size of the
	// containing block, in its own writing mode.
	if l.edgeW == nil {
		l.edgeW, l.frameH = map[*Box]float64{}, map[*Box]float64{}
	}
	l.edgeW[b], l.frameH[b] = max(cbW, 0), icH
	defer func() { delete(l.edgeW, b); delete(l.frameH, b) }()
	st := f.inSt
	leave := b.enterFrame()
	// The intrinsic sizes it keeps are those of the frame it is in.
	outer := [4]float64{b.minW, b.maxW, b.cMinW, b.cMaxW}
	done, cDone := b.intrDone, b.cDone
	b.intrDone, b.cDone = false, false
	defer func() {
		leave()
		b.minW, b.maxW, b.cMinW, b.cMaxW = outer[0], outer[1], outer[2], outer[3]
		b.intrDone, b.cDone = done, cDone
	}()
	if !pctW && b.isItem() && (st.Width.IsPct() || st.MinWidth.IsPct() || st.MaxWidth.IsPct()) {
		// Percentages of the inline size of an item, whose area is not
		// known while it is measured, are auto.
		cp := *st
		for _, p := range []*css.Length{&cp.Width, &cp.MinWidth, &cp.MaxWidth} {
			if p.IsPct() {
				*p = css.Auto
			}
		}
		st = &cp
		b.st = st
	}
	if iw >= 0 || ih >= 0 {
		l.resolveEdges(b, icW)
		cp := *st
		if iw >= 0 {
			cp.Width, cp.MinWidth, cp.MaxWidth = css.Px(iw), css.Auto, css.Auto
			if cp.BoxSizing == "border-box" {
				cp.Width = css.Px(iw + b.bpH())
			}
		}
		if ih >= 0 {
			cp.Height, cp.MinHeight, cp.MaxHeight = css.Px(ih), css.Auto, css.Auto
			if cp.BoxSizing == "border-box" {
				cp.Height = css.Px(ih + b.bpV())
			}
		}
		b.st = &cp
		defer func() { b.st = f.outSt }()
	}
	b.clearBaseline()
	if p := b.parent; p != nil {
		// The height of the parent that percentages inside are of is
		// that of its containing block in the frame.
		ph := p.cssHeight
		p.cssHeight = icH
		defer func() { p.cssHeight = ph }()
	}
	l.layoutAtomic(b, icW, icH)
	b.st = st
	b.setOuter(f)
}

// orthogonalRoom returns the room in the inline axis for the orthogonal
// flow b in a containing block without a definite size there: that of the
// initial containing block, but no more than the size, or else the maximum
// size, of the containing block (whose size is not told while the content
// is measured) and of the nearest scroll container (7.3.1). The containing
// block of a grid item is its area, whose size is not known here.
func (l *layouter) orthogonalRoom(b *Box) float64 {
	vert := b.inner.vertical()
	room := l.pvw
	if vert {
		room = l.pvh
	}
	limit := func(a *Box) {
		if a.inner.vertical() == vert {
			if a.w > 0 {
				room = min(room, a.w) // the axis is its inline axis
			}
			return
		}
		if h := a.definiteHeight(a.parentHeight()); h >= 0 {
			room = min(room, h)
			return
		}
		if m := a.st.MaxHeight; !m.Auto && (!m.IsPct() || a.parentHeight() >= 0) {
			room = min(room, a.clampH(math.Inf(1), a.parentHeight()))
		}
	}
	first := b.parent == nil || b.parent.kind != kGrid
	for a := b.parent; a != nil && a.parent != nil; a = a.parent {
		if a.kind == kInline || a.node == nil && a.pseudo == "" {
			continue
		}
		sc := scrolls(a)
		if first || sc {
			limit(a)
		}
		if sc {
			break
		}
		first = false
	}
	return room
}

// setOuter sets the geometry of the frame root b in the frame it is in,
// from its layout in its own frame, with its margin box at (0, 0).
func (b *Box) setOuter(f *frameInfo) {
	f.in = b.borderBox()
	f.inGeo = b.geo()
	f.inH = b.contentH
	f.first, f.last, f.hasBase = b.baseline-f.in.Y, f.in.Bottom()-b.lastBase, b.hasBase
	rel := f.rel()
	b.m = physicalSides(rel, b.m)
	b.b = physicalSides(rel, b.b)
	b.p = physicalSides(rel, b.p)
	if swapsAxes(rel) {
		b.w, b.h = b.h, b.w
		b.contentH = b.h
	}
	b.x = b.m[3] + b.b[3] + b.p[3]
	b.y = b.m[0] + b.b[0] + b.p[0]
	// Its baselines: those of its frame when they lie the same way, else
	// none of its own (an orthogonal box has its baseline synthesized).
	b.hasBase = false
	b.synthBase = false
}

// frameIntrinsic returns the min-content and max-content widths of the
// frame root b in the frame it is in, as intrinsic does.
func (l *layouter) frameIntrinsic(b *Box) (float64, float64) {
	f := b.fr
	if !f.orth() {
		leave := b.enterFrame()
		b.intrDone = false
		mn, mx := l.intrinsic(b)
		b.intrDone = false
		leave()
		return mn, mx
	}
	// The block size of the content laid out in the room it has (7.3.2).
	h, cbH := -1.0, -1.0
	if f.areaH > 0 {
		cbH = f.areaH
	}
	if f.fillH > 0 {
		h = f.fillH
	}
	l.frameLayout(b, -1, h, -1, cbH)
	w := b.borderBox().W
	return w, w
}

// frameCell lays out a table cell that is a frame root, with a border box
// of size w by h in the frame of its table, h being -1 for the height of
// its content, and its margin box at (0, 0). cbW is what its percentages
// are of. Its content is aligned in the block axis of its own frame.
func (l *layouter) frameCell(cell *Box, w, h, cbW float64) {
	f := cell.fr
	l.resolveEdges(cell, cbW)
	cw, ch := max(0, w-cell.bpH()), -1.0
	if h >= 0 {
		ch = max(0, h-cell.bpV())
	}
	// Its inline size is that of the room it has, its block size at first
	// that of its content.
	if f.orth() {
		l.frameLayout(cell, -1, ch, cbW, -1)
	} else {
		l.frameLayout(cell, cw, -1, cbW, -1)
	}
	block := ch
	if f.orth() {
		block = cw
	}
	defer cell.inFrame()()
	content := cell.h
	if !cell.st.Height.Auto {
		content = f.inH
	}
	if block < 0 {
		// Never less than its content, whatever its block size is.
		block = max(cell.h, content)
	}
	free := block - content
	cell.h = block
	if h >= 0 && free > 0 {
		switch cell.st.VAlign {
		case "middle":
			shiftContent(cell, free/2)
		case "bottom":
			shiftContent(cell, free)
		}
	}
}

// orthContent returns the width of the border box of the orthogonal frame
// root b in the frame it is in as its content makes it, whatever its width,
// min-width and max-width: the block size of its content in the height h
// of its content box, or -1 for the one it takes in a containing block cbW
// by cbH (-1 when not definite).
func (l *layouter) orthContent(b *Box, h, cbW, cbH float64) float64 {
	f := b.fr
	saved := f.inSt
	cp := *saved
	cp.Height, cp.MinHeight, cp.MaxHeight = css.Auto, css.Auto, css.Auto
	f.inSt = &cp
	l.frameLayout(b, -1, h, cbW, cbH)
	f.inSt = saved
	return b.borderBox().W
}

// orthInline returns the min-content and max-content heights of the border
// box of the orthogonal frame root b in the frame it is in: its inline
// sizes in its own.
func (l *layouter) orthInline(b *Box) (float64, float64) {
	defer b.enterFrame()()
	mn0, mx0, done := b.minW, b.maxW, b.intrDone
	b.intrDone = false
	mn, mx := l.contentIntrinsic(b)
	b.minW, b.maxW, b.intrDone = mn0, mx0, done
	return mn, mx
}

// selfStart returns the side of the page that b starts on in its own
// writing mode in the axis that is the inline or the block axis of c, and
// the side that c starts on.
func selfStart(b, c *Box, inline bool) (own, cont string) {
	side := "block-start"
	if inline {
		side = "inline-start"
	}
	bst, cst := b.st, c.st
	if b.pst != nil {
		bst = b.pst
	}
	if c.pst != nil {
		cst = c.pst
	}
	cont = cst.physSideOf(side)
	horizontal := func(s string) bool { return s == "left" || s == "right" }
	own = bst.physSideOf("inline-start")
	if horizontal(own) != horizontal(cont) {
		own = bst.physSideOf("block-start")
	}
	return own, cont
}

// frameBlock lays out a frame root in normal flow, as layoutBlockLevel
// does: it is a block that makes a formatting context of its own.
func (l *layouter) frameBlock(b *Box, x, y, cbW, cbH float64, mc *margins, fl *floats) float64 {
	cbH = l.measuredCellPct(b, cbH)
	st := b.st
	w := -1.0
	if !b.fr.orth() && st.Width.Auto && st.Width.Kw == css.KwNone && b.kind != kTable && b.kind != kReplaced {
		// Its inline axis is that of its container: it fills it.
		l.resolveEdges(b, cbW)
		w = b.clampW(max(0, cbW-b.mbpH()), cbW)
	}
	if st.Clear != "none" && fl != nil {
		if cy := fl.clearY(st.Clear); !math.IsInf(cy, -1) && y+mc.val() < cy {
			mc.resolve(y)
			*mc = margins{}
			y = cy
		}
	}
	l.frameLayout(b, w, -1, cbW, cbH)
	if fl != nil && len(fl.list) > 0 {
		x, y, cbW = l.frameBeside(b, x, y, cbW, cbH, w >= 0, mc, fl)
	}
	// Auto margins center it in its container.
	free := cbW - b.marginBox().W
	switch {
	case free <= 0:
	case st.Margin[3].Auto && st.Margin[1].Auto:
		b.m[3], b.m[1] = b.m[3]+free/2, b.m[1]+free/2
	case st.Margin[3].Auto:
		b.m[3] += free
	case st.Margin[1].Auto:
		b.m[1] += free
	case containerDir(b) == "rtl":
		b.m[3] += free
	}
	mc.add(b.m[0])
	top := mc.resolve(y)
	bb := b.borderBox()
	shift(b, x+b.m[3]-bb.X, top-bb.Y)
	mc.add(b.m[2])
	dx, dy := relativeOffset(st, cbW, cbH, containerDir(b) == "rtl")
	shift(b, dx, dy)
	return top + bb.H
}

// frameBeside finds where the frame root b, just laid out, goes beside the
// floats in fl: as high as the room between them fits its border box over
// its whole height. One that fills its container is laid out again in that
// room. It returns the left and the width of the room for the margin box,
// and the new y, with what is left of the margins before it in mc.
func (l *layouter) frameBeside(b *Box, x, y, cbW, cbH float64, fills bool, mc *margins, fl *floats) (float64, float64, float64) {
	hyp := *mc
	hyp.add(b.m[0])
	top := y + hyp.val()
	for range 100 {
		bb := b.borderBox()
		h := max(1, bb.H)
		l0, r0 := fl.avoid(top, h, x, x+cbW)
		if l0 <= x && r0 >= x+cbW {
			break
		}
		lb, rb := l.besideEdges(b, fl, top, h, l0, r0, x, cbW, true)
		if fills && rb-lb >= b.bpH() {
			w := b.clampW(rb-lb-b.bpH(), cbW)
			if math.Abs(w-b.w) < 0.01 {
				return lb - b.m[3], y, rb - lb + b.m[1] + b.m[3]
			}
			l.frameLayout(b, w, -1, cbW, cbH)
			if b.borderBox().H <= h+0.01 {
				return lb - b.m[3], y, rb - lb + b.m[1] + b.m[3]
			}
			continue // it is taller there
		}
		if !fills && bb.W <= rb-lb+0.01 {
			return lb - b.m[3], y, rb - lb + b.m[1] + b.m[3]
		}
		ny := fl.nextY(top)
		if ny <= top {
			break
		}
		mc.resolve(y)
		top, y = ny, ny-b.m[0]
		*mc = margins{}
	}
	return x, y, cbW
}

// boxEnds tells where the inline-end and block-end sides of a containing
// block are in a frame.
type boxEnds struct {
	left, top bool // at the left and at the top, else at the right and bottom
	inline    int  // the axis that its inline axis is: 0 horizontal, 1 vertical
}

// absEnds returns where the end sides of the containing block that cbBox
// makes are in the frame that the absolutely positioned box b is in.
func absEnds(b, cbBox *Box) boxEnds {
	st := cbBox.pst
	if st == nil {
		st = cbBox.st
	}
	k := wmH
	if b.parent != nil {
		k = b.parent.inner
	}
	if k == wmH && wmOf(st) == wmH {
		return boxEnds{left: st.Direction == "rtl"}
	}
	var e boxEnds
	for _, name := range []string{"inline-end", "block-end"} {
		for s := range 4 {
			if sideNames[physSide(k.linear(), s)] != st.physSideOf(name) {
				continue
			}
			e.top, e.left = e.top || s == 0, e.left || s == 3
			if name == "inline-end" && s%2 == 0 {
				e.inline = 1
			}
		}
	}
	return e
}

// autoMargins shares the room free in an axis between two auto margins,
// that on the left or top first. In the inline axis of the containing
// block the end margin takes room that is negative.
func (e boxEnds) autoMargins(free float64, axis int) (float64, float64) {
	start := axis == 0 && e.left || axis == 1 && e.top
	switch {
	case free > 0 || axis != e.inline:
		return free / 2, free / 2
	case start:
		return free, 0
	}
	return 0, free
}

// frameAbsolute lays out an absolutely positioned frame root in its
// containing block cb, in the frame it is in. The end sides of cb there
// are ends.
func (l *layouter) frameAbsolute(b *Box, cb Rect, ends boxEnds) {
	st := b.st
	l.resolveEdges(b, cb.W)
	autoL, autoR, autoT, autoB := st.Left.Auto, st.Right.Auto, st.Top.Auto, st.Bottom.Auto
	left, right := st.Left.Resolve(cb.W), st.Right.Resolve(cb.W)
	top, bottom := st.Top.Resolve(cb.H), st.Bottom.Resolve(cb.H)
	w, h := -1.0, -1.0
	if st.Width.Auto && st.Width.Kw == css.KwNone && !autoL && !autoR {
		w = b.clampW(max(0, cb.W-left-right-b.mbpH()), cb.W)
	}
	if st.Height.Auto && st.Height.Kw == css.KwNone && !autoT && !autoB {
		h = b.clampH(max(0, cb.H-top-bottom-b.m[0]-b.m[2]-b.bpV()), cb.H)
	}
	of, room := l.roomOf, l.roomW
	l.roomOf, l.roomW = b, l.absRoom(b, cb, 0)
	if b.fr.orth() {
		l.roomW = l.absRoom(b, cb, 1)
	}
	l.frameLayout(b, w, h, cb.W, cb.H)
	l.roomOf, l.roomW = of, room
	// Auto margins take what is left between the insets.
	autoMargins := func(free float64, axis int, a, z *float64, autoA, autoZ bool) {
		switch {
		case autoA && autoZ:
			*a, *z = ends.autoMargins(free, axis)
		case autoA:
			*a += free
		case autoZ:
			*z += free
		}
	}
	if !autoL && !autoR {
		mb := b.marginBox()
		autoMargins(cb.W-left-right-mb.W, 0, &b.m[3], &b.m[1], st.Margin[3].Auto, st.Margin[1].Auto)
	}
	if !autoT && !autoB {
		mb := b.marginBox()
		autoMargins(cb.H-top-bottom-mb.H, 1, &b.m[0], &b.m[2], st.Margin[0].Auto, st.Margin[2].Auto)
	}
	mb := b.marginBox()
	var x, y float64
	switch {
	case !autoL && (autoR || !ends.left):
		x = cb.X + left
	case !autoR:
		x = cb.Right() - right - mb.W
	case b.staticFlex != nil:
		x, _ = l.flexStaticPos(b, mb.W, -1)
	case b.staticRTL:
		x = b.staticR - mb.W
	default:
		x = b.staticX
	}
	switch {
	case !autoT && (autoB || !ends.top):
		y = cb.Y + top
	case !autoB:
		y = cb.Bottom() - bottom - mb.H
	case b.staticFlex != nil:
		_, y = l.flexStaticPos(b, -1, mb.H)
	default:
		y = b.staticY
		if b.staticTop != nil {
			y = b.staticTop.y
		}
	}
	shift(b, x-mb.X, y-mb.Y)
}

// frameOf returns the frame root whose frame the geometry of b is in, nil
// for the frame of the page.
func frameOf(b *Box) *Box {
	for p := b.parent; p != nil; p = p.parent {
		if p.fr != nil {
			return p
		}
	}
	return nil
}

// frameToPage returns the map of the frame of the frame root f (nil for
// the page) onto the frame of the page.
func frameToPage(f *Box) affine {
	if f == nil {
		return identity
	}
	return frameToPage(frameOf(f)).then(f.fr.local(f))
}

// cbInFrame returns the containing block r that cbBox makes (nil for the
// initial one) in the frame of b.
func (l *layouter) cbInFrame(r Rect, cbBox, b *Box) Rect {
	var from *Box
	if cbBox != nil {
		from = frameOf(cbBox)
		if cbBox.kind == kGrid && cbBox.gridLast != nil && cbBox.fr != nil {
			from = cbBox // its grid area, in its own frame
		}
	}
	to := frameOf(b)
	if from == to {
		return r
	}
	inv, _ := frameToPage(to).invert()
	return mapRect(inv.then(frameToPage(from)), r)
}

// toPhysical maps the geometry of b and the boxes in it onto the page,
// where t maps the frame b is in, and gives the boxes their own styles.
func (l *layouter) toPhysical(b *Box, t affine) {
	inner := t
	if b.fr != nil {
		inner = t.then(b.fr.local(b))
	}
	if !isIdentity(t) {
		physGeometry(b, t)
	}
	if b.kind == kTable {
		b.caps = physicalSides(linearPart(inner), [4]float64{b.capTop, 0, b.capBottom, 0})
	}
	if !isIdentity(inner) {
		m := inner
		b.lineT = &m
		mirrorAtomics(b, inner)
	}
	if b.markerLines != nil {
		// The line of an outside marker lies as those of b.
		b.markerLines.lineT = b.lineT
	}
	b.legendLin = nil
	if b.legend != nil && !isIdentity(linearPart(inner)) {
		lin := linearPart(inner)
		b.legendLin = &lin
	}
	for _, k := range b.kids {
		l.toPhysical(k, inner)
	}
	if b.pst != nil && b.kind != kInline && b.kind != kText && b.kind != kBr {
		b.st = b.pst
	}
}

// physGeometry maps the geometry of b onto the page by t.
func physGeometry(b *Box, t affine) {
	for i := range b.spanRects {
		b.spanRects[i] = mapRect(t, b.spanRects[i])
	}
	for i := range b.atomRects {
		b.atomRects[i] = mapRect(t, b.atomRects[i])
	}
	for i := range b.colRects {
		b.colRects[i] = mapRect(t, b.colRects[i])
	}
	if b.kind == kInline || b.kind == kText || b.kind == kBr {
		return // painted with the lines, in their frame
	}
	bb := mapRect(t, b.borderBox())
	lin := linearPart(t)
	if len(b.colFrags) > 0 {
		tt := t
		b.geoT = &tt
	}
	b.m = physicalSides(lin, b.m)
	b.b = physicalSides(lin, b.b)
	b.p = physicalSides(lin, b.p)
	if b.cb != nil {
		c := physicalSides(lin, *b.cb)
		b.cb = &c
		b.cbInset = physicalSides(lin, b.cbInset)
	}
	b.x, b.y = bb.X+b.b[3]+b.p[3], bb.Y+b.b[0]+b.p[0]
	b.w, b.h = bb.W-b.bpH(), bb.H-b.bpV()
	if b.kind == kReplaced && !b.isControl() && swapsAxes(lin) {
		b.intrW, b.intrH = b.intrH, b.intrW
	}
}

// mirrors tells that the linear map m mirrors.
func mirrors(m affine) bool { return m[0]*m[3]-m[1]*m[2] < 0 }

// lineMap returns the map of the line ln of b onto the page. In a frame
// that mirrors, as that of vertical-lr, the line is mirrored about its
// middle first: its over side is on the right, as in vertical-rl.
func lineMap(b *Box, ln *line) *affine {
	t := *b.lineT
	if !mirrors(t) {
		return b.lineT
	}
	c := ln.y + ln.h/2
	m := t.then(affine{1, 0, 0, -1, 0, 2 * c})
	return &m
}

// mirrorAtomics moves the atomic inlines in the lines of b to where the
// lines are mirrored, see lineMap, with the rectangles that the inline
// boxes keep of their fragments and of the atomic inlines in them; t maps
// the lines onto the page.
func mirrorAtomics(b *Box, t affine) {
	if !mirrors(t) {
		return
	}
	for _, ln := range b.lines {
		c := ln.y + ln.h/2
		// mirror finds r in rs and mirrors it.
		mirror := func(rs []Rect, r Rect) {
			for i, s := range rs {
				if math.Abs(s.X-r.X) < 0.01 && math.Abs(s.Y-r.Y) < 0.01 && math.Abs(s.W-r.W) < 0.01 && math.Abs(s.H-r.H) < 0.01 {
					rs[i].Y = 2*c - s.Y - s.H
					return
				}
			}
		}
		for i := range ln.frags {
			fr := &ln.frags[i]
			if fr.box == nil {
				continue
			}
			if fr.kind == fDeco {
				mirror(fr.box.spanRects, Rect{fr.x, fr.y, fr.w, fr.h})
			}
			if fr.kind != fAtomic {
				continue
			}
			for k := fr.box.parent; k != nil && k != b; k = k.parent {
				mirror(k.atomRects, fr.box.borderBox())
			}
			mb := fr.box.marginBox()
			shift(fr.box, 0, 2*c-2*mb.Y-mb.H)
			if fr.box.rubyCol {
				// Its annotations are on the other side of its base.
				m := fr.box.marginBox()
				for _, k := range fr.box.kids {
					r := k.marginBox()
					shift(k, 0, 2*m.Y+m.H-2*r.Y-r.H)
				}
			}
		}
	}
}

// verticalText tells that the style sets its text in vertical typographic
// mode: the writing mode is vertical-rl or vertical-lr, and
// text-orientation is not sideways. In a vertical frame (see Box.central)
// the dominant baseline is then the central one. The y of a text fragment
// is that of the alphabetic baseline of its turned text all the same; the
// central line is alphaShift of its font above that.
func (s *Style) verticalText() bool {
	return s.Upright&(uprightVertical|uprightSideways) == uprightVertical
}

// fontExtent returns how far the font f reaches above and below the
// dominant baseline of the lines of b: the alphabetic baseline, which
// the BASE table of the font can put above the origin of its glyphs, or
// the central one, halfway.
func (b *Box) fontExtent(f Font) (above, below float64) {
	a, d := f.Ascent(), f.Descent()
	if b.central {
		below = math.Floor((a + d) / 2)
		return a + d - below, below
	}
	r := alphaBase(f)
	return a - r, d + r
}

// alphaShift returns how far the origin of the glyphs of the font f,
// on its alphabetic baseline but for a BASE table that says otherwise,
// is below the dominant baseline of the lines of b.
func (b *Box) alphaShift(f Font) float64 {
	above, _ := b.fontExtent(f)
	return f.Ascent() - above
}

// Baseliner is a Font whose first available font has a BASE table:
// Baseline returns where its baseline of the OpenType tag ("romn",
// "hang", "ideo", "idtp", "math") is above the origin of its glyphs.
type Baseliner interface {
	Baseline(tag string) (float64, bool)
}

// fontBaseline returns the baseline tag of the BASE table of f.
func fontBaseline(f Font, tag string) (float64, bool) {
	if bf, ok := f.(Baseliner); ok {
		return bf.Baseline(tag)
	}
	return 0, false
}

// alphaBase returns how far the alphabetic baseline of f is above the
// origin of its glyphs: 0, but for a BASE table that says otherwise.
func alphaBase(f Font) float64 {
	v, _ := fontBaseline(f, "romn")
	return v
}

// ideoEdges returns the ideographic under and over baselines of the font
// f of size em above the origin of its glyphs: those of its BASE table,
// else the em box centered between its ascent and descent.
func ideoEdges(f Font, em float64) (under, over float64) {
	u, okU := fontBaseline(f, "ideo")
	o, okO := fontBaseline(f, "idtp")
	switch {
	case okU && okO:
		return u, o
	case okU:
		return u, u + em
	case okO:
		return o - em, o
	}
	mid := (f.Ascent() - f.Descent()) / 2
	return mid - em/2, mid + em/2
}

// baselinePos returns how far the baseline which of alignment-baseline
// ("hanging", "ideographic", "mathematical" or "central") of the font f
// of size em is above the dominant baseline of the lines of b (CSS
// Inline Layout 3, 4.1): from the BASE table of the font, else
// synthesized from its ascent and em box.
func (b *Box) baselinePos(f Font, em float64, which string) float64 {
	origin := -b.alphaShift(f)
	tag := func(t string, synth float64) float64 {
		if v, ok := fontBaseline(f, t); ok {
			return origin + v
		}
		return origin + synth
	}
	under, over := ideoEdges(f, em)
	switch which {
	case "ideographic":
		return origin + under
	case "central":
		return origin + (under+over)/2
	case "hanging":
		return tag("hang", 0.8*f.Ascent())
	case "mathematical":
		return tag("math", f.Ascent()/2)
	}
	return 0
}

// fromLine returns r, in the coordinates of the line ln of b, in those of
// the frame of b.
func (b *Box) fromLine(ln *line, r Rect) Rect {
	if b.mirror {
		r.Y = 2*ln.y + ln.h - r.Y - r.H
	}
	return r
}

// synthBaseline returns where the baseline synthesized from a box of
// height h in the frame of b is, from its top there: the line-under side
// or, for the central baseline, the middle.
func (b *Box) synthBaseline(h float64) float64 {
	switch {
	case b.central:
		return h / 2
	case b.mirror:
		return 0
	}
	return h
}

// lineBase returns the baseline of the line ln of b in the frame of b,
// where the lines of a frame that mirrors lie upside down.
func (b *Box) lineBase(ln *line) float64 {
	if b.mirror {
		return 2*ln.y + ln.h - ln.baseline
	}
	return ln.baseline
}

// usedDirection is the direction, but ltr in text that text-orientation
// sets upright (5.1).
func (s *Style) usedDirection() string {
	if s.Upright&uprightOrient != 0 && s.verticalText() {
		return "ltr"
	}
	return s.Direction
}

// is tells that s is the style d, or d as a frame sees it.
func (s *Style) is(d *Style) bool { return s == d || d != nil && s.viewOf == d }

// mapOp maps an operation drawn in a frame onto the page by t.
func mapOp(op *Op, t affine) {
	op.R = mapRect(t, op.R)
	mapPts := func(pts []Point) []Point {
		if pts == nil {
			return nil
		}
		out := make([]Point, len(pts))
		for i, p := range pts {
			x, y := t.apply(p.X, p.Y)
			out[i] = Point{x, y}
		}
		return out
	}
	op.Pts, op.Hole = mapPts(op.Pts), mapPts(op.Hole)
	if op.More != nil {
		more := make([][]Point, len(op.More))
		for i, m := range op.More {
			more[i] = mapPts(m)
		}
		op.More = more
	}
	if op.Kind == OpText {
		op.X, op.Y = t.apply(op.X, op.Y)
		if q, ok := quarterTurns(linearPart(t)); ok {
			op.Rot = (op.Rot + q) % 4
		}
	}
}

// inset returns r without the widths w at its sides.
func inset(r Rect, w [4]float64) Rect {
	return Rect{r.X + w[3], r.Y + w[0], r.W - w[1] - w[3], r.H - w[0] - w[2]}
}
