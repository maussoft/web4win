package engine

import (
	"math"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// relTableParts moves the relatively positioned row groups, rows and
// cells of the table t, with what is in them.
func relTableParts(t, b *Box) {
	for _, k := range b.kids {
		switch {
		case k.kind == kRowGroup || k.kind == kRow:
			relTableParts(t, k)
		case k.st.Display != "table-cell":
			continue
		}
		// Percentages of the height are of the height set on the table
		// part around.
		cbH := -1.0
		if h := b.st.Height; !h.Auto && !h.IsPct() {
			cbH = b.contentHeight(h, -1)
		}
		if dx, dy := relativeOffset(k.st, t.w, cbH, t.st.Direction == "rtl"); dx != 0 || dy != 0 {
			shift(k, dx, dy)
		}
	}
}

// stickyOffsets moves the boxes with position: sticky in b to where the
// page shows them before it scrolls: in their scrollport, inset by their
// top, right, bottom and left, as far as their containing block allows.
func (l *layouter) stickyOffsets(b *Box) {
	for _, k := range b.kids {
		if k.st.Sticky && k.kind != kInline && k.kind != kText {
			l.stick(k)
		}
		l.stickyOffsets(k)
	}
}

func (l *layouter) stick(b *Box) {
	port := l.cbInFrame(Rect{0, 0, l.vw, l.vh}, nil, b)
	for a := b.parent; a != nil; a = a.parent {
		if scrolls(a) {
			port = l.cbInFrame(a.paddingBox(), a, b)
			break
		}
	}
	cbBox := b.parent
	for cbBox != nil && cbBox.kind == kInline {
		cbBox = cbBox.parent
	}
	if cbBox == nil {
		return
	}
	cb := l.cbInFrame(Rect{cbBox.x, cbBox.y, cbBox.w, cbBox.h}, cbBox, b)
	st := b.st
	bb := b.borderBox()
	var dx, dy float64
	if !st.Top.Auto {
		if lim := port.Y + st.Top.Resolve(port.H); bb.Y < lim {
			dy = max(0, min(lim-bb.Y, cb.Bottom()-bb.Bottom()-b.m[2]))
		}
	}
	if !st.Bottom.Auto && dy == 0 {
		if lim := port.Bottom() - st.Bottom.Resolve(port.H); bb.Bottom() > lim {
			dy = min(0, max(lim-bb.Bottom(), cb.Y-bb.Y+b.m[0]))
		}
	}
	if !st.Left.Auto {
		if lim := port.X + st.Left.Resolve(port.W); bb.X < lim {
			dx = max(0, min(lim-bb.X, cb.Right()-bb.Right()-b.m[1]))
		}
	}
	if !st.Right.Auto && dx == 0 {
		if lim := port.Right() - st.Right.Resolve(port.W); bb.Right() > lim {
			dx = min(0, max(lim-bb.Right(), cb.X-bb.X+b.m[3]))
		}
	}
	if dx != 0 || dy != 0 {
		shift(b, dx, dy)
	}
	b.stuck = Point{dx, dy}
}

// scrolls tells that a box is a scroll container: it clips its overflow
// and may scroll it. That of the root and the body is the viewport's.
func scrolls(b *Box) bool {
	switch b.st.Overflow {
	case "hidden", "auto", "scroll", "overlay":
	default:
		return false
	}
	return clips(b)
}

// inlineStatic gives an absolutely positioned box that was inline-level,
// among the blocks of b, the static position of an empty line there:
// beside the floats, aligned by text-align.
func (l *layouter) inlineStatic(b, k *Box, fl *floats) {
	if !k.st.inlineOrigin {
		return
	}
	x0, x1 := b.x, b.x+b.w
	if fl != nil {
		x0, x1 = fl.space(k.staticY, max(1, b.st.lineHeightPx(l.font(b.st).LineHeight())), x0, x1)
	}
	rtl := b.st.Direction == "rtl"
	var at float64
	switch b.st.TextAlign {
	case "center":
		at = (x0 + x1) / 2
	case "right":
		at = x1
	case "left":
		at = x0
	case "end":
		at = x1
		if rtl {
			at = x0
		}
	default:
		at = x0
		if rtl {
			at = x1
		}
	}
	if rtl {
		k.staticR = at
	} else {
		k.staticX = at
	}
	k.staticRect, k.staticLineH = staticLine, max(1, b.st.lineHeightPx(l.font(b.st).LineHeight()))
}

// The kinds of static-position rectangle, see Box.staticRect.
const (
	staticNone = iota
	staticBlock
	staticLine
)

// staticPlace returns the static-position rectangle of the absolutely
// positioned box b in an axis, from lo to hi, and where in it the
// self-alignment of b puts its margin box: at 0 the start of the box is
// at lo, at 1 its end at hi, at .5 it is centered (CSS Position 3,
// 3.5.1 and 3.5.3). The alignment is in the static-position containing
// block, with justify-self auto as the parent's justify-items but
// align-self auto as normal, as align-items does not apply in block
// layout (as in browsers), normal as start, stretch and baselines as
// their fallbacks, and without overflow alignment. ok is false when b has
// no such rectangle, or a flex or grid container sets its static
// position.
func (b *Box) staticPlace(axis int) (lo, hi, at float64, ok bool) {
	if b.staticRect == staticNone || b.staticFlex != nil {
		return 0, 0, 0, false
	}
	if axis == 1 {
		lo, hi = b.staticY, b.staticY
		if b.staticTop != nil {
			lo, hi = b.staticTop.y, b.staticTop.y
		} else if b.staticRect == staticLine {
			hi += b.staticLineH
		}
		switch absAlignValue(b, b.st.AlignSelf, false, 1) {
		case "center":
			return lo, hi, .5, true
		case "end":
			return lo, hi, 1, true
		}
		return lo, hi, 0, true
	}
	rtl := b.staticRTL
	lo, hi = b.staticX, b.staticR
	if b.staticRect == staticLine {
		if rtl {
			lo = hi
		} else {
			hi = lo
		}
	}
	switch absAlignValue(b, b.justifySelf(), rtl, 0) {
	case "center":
		at = .5
	case "end":
		at = 1
		if rtl {
			at = 0
		}
	case "right":
		at = 1
	case "left":
		at = 0
	default:
		if rtl {
			at = 1
		}
	}
	return lo, hi, at, true
}

// staticRoom returns the room that a margin box has from where
// staticPlace aligns it in the rectangle lo to hi at at, up to the edges
// start and end of its containing block: to the far edge, or twice to
// the nearer one when centered.
func staticRoom(lo, hi, at, start, end float64) float64 {
	switch at {
	case 0:
		return end - lo
	case 1:
		return hi - start
	}
	c := (lo + hi) / 2
	return 2 * max(0, min(c-start, end-c))
}

// parseTranslate returns the offsets of a transform made of translations
// only, or nil.
func (s *Style) parseTranslate(v string) *[2][]css.Length {
	if v == "none" || v == "" {
		return nil
	}
	var sum [2][]css.Length
	for v = strings.TrimSpace(v); v != ""; v = strings.TrimSpace(v) {
		open := strings.IndexByte(v, '(')
		end := strings.IndexByte(v, ')')
		if open < 0 || end < open {
			return nil
		}
		name, args := strings.TrimSpace(v[:open]), strings.Split(v[open+1:end], ",")
		v = v[end+1:]
		var ls []css.Length
		for _, a := range args {
			l, ok := s.length(strings.TrimSpace(a))
			if !ok || l.Auto {
				return nil
			}
			ls = append(ls, l)
		}
		switch {
		case name == "translatex" && len(ls) == 1:
			sum[0] = append(sum[0], ls[0])
		case name == "translatey" && len(ls) == 1:
			sum[1] = append(sum[1], ls[0])
		case name == "translate" && (len(ls) == 1 || len(ls) == 2), name == "translate3d" && len(ls) == 3:
			sum[0] = append(sum[0], ls[0])
			if len(ls) > 1 {
				sum[1] = append(sum[1], ls[1])
			}
		case name == "translatez" && len(ls) == 1:
		default:
			return nil
		}
	}
	return &sum
}

// translations moves the boxes whose transform only translates them,
// with everything in them, after layout: it changes how they look only.
func translations(b *Box) {
	for _, k := range b.kids {
		if dx, dy := frameTranslation(k); dx != 0 || dy != 0 {
			shift(k, dx, dy)
		}
		translations(k)
	}
}

// frameTranslation is translation during layout, in the frame that k is
// in.
func frameTranslation(k *Box) (dx, dy float64) {
	m := k.inner.linear() // of the root
	if k.parent != nil {
		m = k.parent.inner.linear()
	}
	bb := k.borderBox()
	if swapsAxes(m) {
		bb.W, bb.H = bb.H, bb.W
	}
	inv, _ := m.invert()
	return inv.apply(translationOf(k, bb))
}

// translation returns how far the transform of k moves it, when it only
// translates it.
func translation(k *Box) (dx, dy float64) { return translationOf(k, k.borderBox()) }

func translationOf(k *Box, bb Rect) (dx, dy float64) {
	t := k.st.Translate
	// The background of the canvas does not move with the root.
	if t == nil || isHTMLRoot(k) || k.st.TransformBox == "content-box" || k.st.TransformBox == "fill-box" || k.kind == kInline || k.kind == kText || k.kind == kBr {
		return 0, 0
	}
	for _, l := range t[0] {
		dx += l.Resolve(bb.W)
	}
	for _, l := range t[1] {
		dy += l.Resolve(bb.H)
	}
	return dx, dy
}

// inlineCB returns the containing block that a positioned inline box
// makes: from the start of its first fragment to the end of its last,
// and from the top of the highest to the bottom of the lowest, inside the
// borders. An inline split around blocks counts all its pieces. With
// single, the fragments of an inline that columns break are taken where
// they are in the single column, with the columns that place them; see
// absInColumns.
func inlineCB(p *Box, single bool) (Rect, []colPiece, bool) {
	var rects []Rect
	var pieces []colPiece
	add := func(k *Box) {
		rs := k.spanRects
		if single && len(k.colPieces) > 0 && len(k.colRects) == len(k.spanRects) {
			rs, pieces = k.colRects, k.colPieces
		}
		for i, r := range rs {
			// The empty piece after a block in it is not a fragment.
			if s := k.spanRects[i]; k.noStart && s.W == 0 && s.H == 0 && k != p {
				continue
			}
			rects = append(rects, r)
		}
	}
	root := p.parent
	for root != nil && (root.kind == kInline || root.node == nil) && root.parent != nil {
		root = root.parent
	}
	var walk func(b *Box)
	walk = func(b *Box) {
		for _, k := range b.kids {
			if k.kind == kInline && k.node == p.node && p.node != nil || k == p {
				add(k)
				continue
			}
			if r := k.relOf; r != nil && r.node == p.node && p.node != nil {
				// The lines of a block in it are fragments of it too.
				for _, ln := range k.lines {
					x0, x1 := math.Inf(1), math.Inf(-1)
					for _, f := range ln.frags {
						x0, x1 = min(x0, f.x), max(x1, f.x+f.w)
					}
					if x0 <= x1 {
						rects = append(rects, Rect{x0, ln.y, x1 - x0, ln.h})
					}
				}
				continue
			}
			if k.kind == kInline || k.node == nil && k.kind == kBlock {
				walk(k)
			}
		}
	}
	if root != nil && p.node != nil {
		walk(root)
	} else {
		add(p)
	}
	if len(rects) == 0 {
		return Rect{}, nil, false
	}
	// A fragment that bidi reordering splits on its line counts whole.
	first, last := rects[0], rects[len(rects)-1]
	for _, r := range rects[1:] {
		if r.Y != first.Y || r.H != first.H {
			break
		}
		first = union(first, r)
	}
	for i := len(rects) - 2; i >= 0 && rects[i].Y == last.Y && rects[i].H == last.H; i-- {
		last = union(last, rects[i])
	}
	top, bottom := first.Y, first.Bottom()
	for _, r := range rects {
		top, bottom = min(top, r.Y), max(bottom, r.Bottom())
	}
	left, right := first.X, last.Right()
	if containerDir(p) == "rtl" {
		// The direction of the lines decides, as in browsers, not that
		// of the inline.
		left, right = last.X, first.Right()
	}
	if right < left {
		left, right = right, left
	}
	// The padding edges: inside the borders of the first and last
	// fragments.
	left, right = left+p.b[3], max(left+p.b[3], right-p.b[1])
	top, bottom = top+p.b[0], max(top+p.b[0], bottom-p.b[2])
	return Rect{left, top, right - left, bottom - top}, pieces, true
}
