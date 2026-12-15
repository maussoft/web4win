package engine

import (
	"math"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// The preferred aspect ratio of boxes that are not replaced, from CSS Box
// Sizing 4.

// blockRatio returns the aspect ratio (width / height) that aspect-ratio
// gives a box that is not replaced, or 0.
func (b *Box) blockRatio() float64 {
	if b.kind == kReplaced || b.kind == kInline || b.kind == kTable || internalTable(b.st.Display) {
		return 0
	}
	return b.st.AspectRatio
}

// internalTable tells that a display makes an internal table box, which
// aspect-ratio does not apply to: a cell, row, column or group of them.
func internalTable(display string) bool {
	return strings.HasPrefix(display, "table-") && display != "table-caption"
}

// ratioOnContent tells that the ratio is of the content box, else it is
// of the border box: aspect-ratio with auto, or box-sizing: content-box.
func (b *Box) ratioOnContent() bool {
	return b.st.AspectAuto || b.st.BoxSizing != "border-box"
}

// ratioW returns the content width that goes with content height h.
func (b *Box) ratioW(h float64) float64 {
	r := b.blockRatio()
	if b.ratioOnContent() {
		return h * r
	}
	return max(0, (h+b.bpV())*r-b.bpH())
}

// ratioH returns the content height that goes with content width w.
func (b *Box) ratioH(w float64) float64 {
	r := b.blockRatio()
	if b.ratioOnContent() {
		return w / r
	}
	return max(0, (w+b.bpH())/r-b.bpV())
}

// transferW limits an automatic content width by min-height and
// max-height, carried over through the ratio. The own min-width and
// max-width apply after it and win.
func (b *Box) transferW(w, cbH float64) float64 {
	st := b.st
	if !st.MaxHeight.Auto && (!st.MaxHeight.IsPct() || cbH >= 0) {
		w = min(w, b.ratioW(b.contentHeight(st.MaxHeight, cbH)))
	}
	if !st.MinHeight.Auto && (!st.MinHeight.IsPct() || cbH >= 0) {
		w = max(w, b.ratioW(b.contentHeight(st.MinHeight, cbH)))
	}
	return w
}

// ratioWidth returns the content width of a box of automatic width with an
// aspect ratio, from w, the width it would have without it, and minC,
// the min-content width of its content box. With a definite height the
// width follows from it, but not below the content when it does not clip;
// else min-height and max-height limit it.
func (b *Box) ratioWidth(w, minC, cbH float64) float64 {
	if h := b.definiteHeight(cbH); h >= 0 {
		w = b.ratioW(h)
		if b.st.MinWidth.Auto && b.st.MinWidth.Kw == css.KwNone && b.st.Overflow == "visible" {
			w = max(w, b.calcW(b.st.MinWidth, minC, -1))
		}
		return w
	}
	return b.transferW(w, cbH)
}

// ratioHeight returns the content height of a block container of auto
// height with an aspect ratio, or -1; the content may still make it
// taller, see ratioGrows.
func (b *Box) ratioHeight(cbH float64) float64 {
	if b.blockRatio() <= 0 || b.definiteHeight(cbH) >= 0 {
		return -1
	}
	return b.clampH(b.calcH(b.st.Height, b.ratioH(b.w), cbH), cbH)
}

// ratioGrows tells that the content may make a box taller than its ratio:
// its automatic minimum height is that of its content.
func (b *Box) ratioGrows() bool {
	return b.st.MinHeight.Auto && b.st.MinHeight.Kw == css.KwNone && b.st.Overflow == "visible"
}

// ratioIntrinsic returns the min-content and max-content widths of the
// content box of a box with an aspect ratio, from those of its content.
func (l *layouter) ratioIntrinsic(b *Box, mn, mx float64) (float64, float64) {
	if h := b.definiteHeight(l.ratioBase(b)); h >= 0 {
		w := b.ratioW(h)
		if b.st.MinWidth.Auto && b.st.MinWidth.Kw == css.KwNone && b.st.Overflow == "visible" {
			w = max(w, b.calcW(b.st.MinWidth, mn, -1))
		}
		return w, w
	}
	return b.transferW(mn, -1), b.transferW(mx, -1)
}

// absRatioHeight returns the content height that an absolutely positioned
// box of auto width with an aspect ratio takes its width from, or -1: a
// definite height, or one that its top and bottom stretch it to when its
// width does not stretch between left and right.
func (l *layouter) absRatioHeight(b *Box, cb Rect) float64 {
	st := b.st
	if h := b.definiteHeight(cb.H); h >= 0 {
		return h
	}
	if !st.Height.Auto && !st.Height.IsPct() || st.Top.Auto || st.Bottom.Auto || !st.Left.Auto && !st.Right.Auto && st.Width.Px != -1 {
		return -1
	}
	h := cb.H - st.Top.Resolve(cb.H) - st.Bottom.Resolve(cb.H) - b.bpV()
	if !st.Margin[0].Auto {
		h -= b.m[0]
	}
	if !st.Margin[2].Auto {
		h -= b.m[2]
	}
	return b.clampH(max(0, h), cb.H)
}

// ---- calc-size() ----

// calcW passes the content width w that the basis of calc-size() in l
// gives, such as auto, through its calculation, whose size is of the box
// that box-sizing names. Without calc-size() it is w.
func (b *Box) calcW(l css.Length, w, cbW float64) float64 {
	if !l.CalcSize() {
		return w
	}
	if b.st.BoxSizing == "border-box" {
		return max(0, l.OfSize(w+b.bpH(), cbW)-b.bpH())
	}
	return max(0, l.OfSize(w, cbW))
}

// calcH is calcW for heights.
func (b *Box) calcH(l css.Length, h, cbH float64) float64 {
	if !l.CalcSize() {
		return h
	}
	if b.st.BoxSizing == "border-box" {
		return max(0, l.OfSize(h+b.bpV(), cbH)-b.bpV())
	}
	return max(0, l.OfSize(h, cbH))
}

// ---- sizing keywords ----

// intrinsicAt returns the intrinsic widths of b, as intrinsic does, with
// the sizes of its content when it has sizing keywords, and then
// resolves its edges again against cbW, which intrinsic resolves them
// against 0 for.
func (l *layouter) intrinsicAt(b *Box, cbW float64) (float64, float64) {
	kw := widthKeywords(b.st)
	fresh := !b.intrDone || kw && !b.cDone
	// Its vertical paddings are of cbW for the percentage heights inside
	// it, also while its content is measured.
	at, atW := l.intrAt, l.intrAtW
	l.intrAt, l.intrAtW = b, cbW
	mn, mx := l.intrinsic(b)
	l.intrAt, l.intrAtW = at, atW
	if kw {
		l.contentSizes(b)
	}
	if fresh {
		l.resolveEdges(b, cbW)
	}
	return mn, mx
}

// widthKeywords tells that the width of b, or its min-width or max-width,
// depends on its content, through a sizing keyword.
func widthKeywords(st *Style) bool {
	return st.Width.Content() || st.MinWidth.Content() || st.MaxWidth.Content()
}

// kwWidth returns the content width that the sizing keyword in k gives a
// box whose border box is from mn (min-content) to mx (max-content) wide,
// with room for its margin box.
func (b *Box) kwWidth(k css.Length, mn, mx, room, cbW float64) float64 {
	return b.calcW(k, b.kwBasisW(k, mn, mx, room, cbW), cbW)
}

// kwBasisW is kwWidth without calc-size().
func (b *Box) kwBasisW(k css.Length, mn, mx, room, cbW float64) float64 {
	bp := b.bpH()
	fill := room - b.m[1] - b.m[3]
	switch k.Kw {
	case css.KwMinContent:
		return mn - bp
	case css.KwMaxContent:
		return mx - bp
	case css.KwStretch:
		return fill - bp
	}
	if k.HasArg() && (!k.ArgIsPct() || cbW >= 0) {
		// The argument is the room for the margin box.
		fill = k.Arg(cbW) - b.m[1] - b.m[3]
	}
	return min(max(mn, fill), mx) - bp
}

// kwMaxW and kwMinW apply max-width and min-width with a sizing keyword
// to a content width, once the sizes of the content of the box are known.
func (b *Box) kwMaxW(w, cbW float64) float64 {
	if k := b.st.MaxWidth; k.Content() && b.cDone {
		w = min(w, b.kwWidth(k, b.cMinW, b.cMaxW, cbW, cbW))
	}
	return w
}

func (b *Box) kwMinW(w, cbW float64) float64 {
	if k := b.st.MinWidth; k.Content() && b.cDone {
		w = max(w, b.kwWidth(k, b.cMinW, b.cMaxW, cbW, cbW))
	}
	return w
}

// contentSizes returns the min-content and max-content widths of the
// border box of b from its content alone, without its width, min-width
// and max-width.
func (l *layouter) contentSizes(b *Box) (float64, float64) {
	if !b.cDone {
		b.cMinW, b.cMaxW = l.contentIntrinsic(b)
		if h := b.definiteHeight(l.ratioBase(b)); h >= 0 && b.blockRatio() > 0 {
			// That of a ratio, which the content does not change.
			b.cMinW = b.ratioW(h) + b.bpH()
			b.cMaxW = b.cMinW
		}
		b.cDone = true
	}
	return b.cMinW, b.cMaxW
}

// kwIntrinsic applies the sizing keywords of the width of a box, and of
// its min-width and max-width, to its min-content and max-content
// widths, of the content box.
func (l *layouter) kwIntrinsic(b *Box, mn, mx float64) (float64, float64) {
	st := b.st
	mx = max(mx, mn)
	switch w := st.Width; {
	case w.Kw == css.KwMinContent:
		mx = mn
	case w.Kw == css.KwMaxContent:
		mn = mx
	case w.HasArg() && !w.ArgIsPct():
		a := w.Arg(0) - b.m[1] - b.m[3] - b.bpH()
		mn = min(max(mn, a), mx)
		mx = mn
	}
	if w := st.Width; w.CalcSize() && w.Kw != css.KwStretch {
		mn, mx = b.calcW(w, mn, 0), b.calcW(w, mx, 0)
	}
	if st.MinWidth.Content() || st.MaxWidth.Content() {
		cmn, cmx := l.contentSizes(b)
		room := math.Inf(1)
		if k := st.MaxWidth; k.Content() {
			lim := b.kwWidth(k, cmn, cmx, room, -1)
			mn, mx = min(mn, lim), min(mx, lim)
		}
		if k := st.MinWidth; k.Content() {
			if k.HasArg() && k.ArgIsPct() {
				// A percentage of a width not known yet is 0 in a
				// minimum: the min-content size.
				room = 0
			}
			lim := b.kwWidth(k, cmn, cmx, room, -1)
			mn, mx = max(mn, lim), max(mx, lim)
		}
	}
	return mn, mx
}

// kwClampH applies min-height and max-height with a sizing keyword to the
// content height h of a box whose content is ch high: they all are the
// height of the content, in a block container.
func (b *Box) kwClampH(h, ch float64) float64 {
	if k := b.st.MaxHeight; k.Content() {
		h = min(h, b.calcH(k, ch, -1))
	}
	if k := b.st.MinHeight; k.Content() {
		h = max(h, b.calcH(k, ch, -1))
	}
	return h
}

// ---- margin-trim ----

// marginTrim parses margin-trim into a bit per side, 1 << the side's
// index in top, right, bottom, left.
func marginTrim(v string) (uint8, bool) {
	sides := map[string]uint8{
		"none": 0, "block": 1<<0 | 1<<2, "inline": 1<<1 | 1<<3,
		"block-start": 1 << 0, "block-end": 1 << 2, "inline-start": 1 << 3, "inline-end": 1 << 1,
	}
	f := css.Fields(v)
	var t uint8
	for _, x := range f {
		bit, ok := sides[x]
		if !ok || len(f) > 1 && (x == "none" || x == "block" || x == "inline") || t&bit != 0 {
			return 0, false
		}
		t |= bit
	}
	return t, len(f) > 0
}

// trimMargins marks the margins of the children of a block container b
// that margin-trim truncates: the top margin of its first in-flow child
// and the bottom one of its last, with the margins that collapse with
// them, through empty children and into first and last children.
func trimMargins(b *Box) {
	for _, k := range b.kids {
		k.trim = 0
	}
	if b.inlineFC || b.st.MarginTrim&(1<<0|1<<2) == 0 {
		return
	}
	var flow []*Box
	for _, k := range b.kids {
		if !k.outOfFlow() && !k.isFloat() {
			flow = append(flow, k)
		}
	}
	if b.st.MarginTrim&(1<<0) != 0 {
		for _, k := range flow {
			trimSide(k, 0)
			if !selfCollapsing(k) {
				break
			}
			trimSide(k, 2)
		}
	}
	if b.st.MarginTrim&(1<<2) != 0 {
		for i := len(flow) - 1; i >= 0; i-- {
			k := flow[i]
			trimSide(k, 2)
			if !selfCollapsing(k) {
				break
			}
			trimSide(k, 0)
		}
	}
}

// trimSide truncates the top (0) or bottom (2) margin of k, and those
// of its first or last children that collapse with it.
func trimSide(k *Box, side int) {
	for k != nil {
		k.trim |= 1 << side
		if k.kind != kBlock || k.inlineFC || k.establishesBFC() || !k.st.Padding[side].IsZero() || k.st.BorderWidth[side] != 0 {
			return
		}
		if side == 2 && !k.st.Height.Auto {
			return
		}
		var next *Box
		for i := range k.kids {
			c := k.kids[i]
			if side == 2 {
				c = k.kids[len(k.kids)-1-i]
			}
			if !c.outOfFlow() && !c.isFloat() {
				next = c
				break
			}
		}
		k = next
	}
}

// selfCollapsing tells, before layout, that the margins of k collapse
// through it: an empty block without a height, borders or padding.
func selfCollapsing(k *Box) bool {
	st := k.st
	if k.kind != kBlock || k.establishesBFC() || !(st.Height.Auto || st.Height.IsZero()) || !(st.MinHeight.Auto || st.MinHeight.IsZero()) {
		return false
	}
	for _, i := range []int{0, 2} {
		if st.BorderWidth[i] != 0 || !st.Padding[i].IsZero() {
			return false
		}
	}
	if k.inlineFC {
		return !hasInlineContent(k)
	}
	for _, c := range k.kids {
		if !c.outOfFlow() && !selfCollapsing(c) {
			return false
		}
	}
	return true
}

// heightBase returns the height that the percentage heights of b resolve
// against before b is laid out, for its intrinsic size, or -1 when it is
// not definite: the content height of its containing block, when that
// follows from heights given in CSS or from the insets of a positioned
// box.
func (l *layouter) heightBase(b *Box) float64 {
	if h, ok := l.frameH[b]; ok {
		return h // a frame root, see frameLayout
	}
	if b.st.Position == "absolute" {
		// The padding box of the nearest positioned ancestor.
		for p := b.parent; p != nil; p = p.parent {
			if p.kind == kInline || !p.st.positioned() && p.parent != nil {
				continue
			}
			if !p.st.positioned() {
				return l.vh // the initial containing block
			}
			base := -1.0
			switch {
			case p.parent == nil:
				base = l.vh
			case p.st.Height.IsPct():
				base = l.heightBase(p)
			}
			if h := p.definiteHeight(base); h >= 0 {
				return h + p.p[0] + p.p[2]
			}
			return -1
		}
	}
	for p := b.parent; p != nil; p = p.parent {
		if p.node == nil && p.pseudo == "" || p.kind == kInline || p.fromInline {
			continue // not a containing block
		}
		st := p.st
		base := -1.0
		switch {
		case p.parent == nil:
			base = l.vh
		case st.Height.IsPct():
			base = l.heightBase(p)
		}
		if h := p.definiteHeight(base); h >= 0 {
			return h
		}
		if st.Height.Auto && p.blockRatio() > 0 && !st.Width.Auto && !st.Width.IsPct() {
			// From its width through its ratio.
			return p.clampH(p.ratioH(p.contentWidth(st.Width, 0)), -1)
		}
		if f := p.parent; f != nil && f.kind == kFlex && st.Height.Auto {
			// A flex item stretched in a row of a definite height, also
			// before the row is laid out.
			fh := f.cssHeight
			if fh < 0 {
				fb := -1.0
				if f.st.Height.IsPct() {
					fb = l.heightBase(f)
				}
				fh = f.definiteHeight(fb)
			}
			if ax := flexAxesOf(f.st); fh >= 0 && ax.row && !ax.wrap && flexAlign(p, f, ax) == "stretch" && !st.Margin[0].Auto && !st.Margin[2].Auto {
				return p.clampH(max(0, fh-p.m[0]-p.m[2]-p.bpV()), fh)
			}
		}
		if (st.Position == "absolute" || st.Position == "fixed") && st.Height.Auto && !st.Top.Auto && !st.Bottom.Auto {
			// Between its insets, in its containing block, which is laid
			// out before it is.
			cb := l.containingBlock(p)
			h := cb.H - st.Top.Resolve(cb.H) - st.Bottom.Resolve(cb.H) - p.bpV()
			for _, i := range []int{0, 2} {
				if !st.Margin[i].Auto {
					h -= st.Margin[i].Resolve(cb.W)
				}
			}
			return p.clampH(max(0, h), cb.H)
		}
		if l.quirks && p.kind == kBlock && st.Height.Auto && !p.st.outOfFlow() && st.Display != "table-cell" {
			continue // in quirks mode, percentages skip blocks of auto height
		}
		return -1
	}
	return -1
}

// ---- size containment ----

// containIntrinsic sets contain-intrinsic-size and its longhands. auto
// with a length remembers the last size, which here is the length.
func (s *Style) containIntrinsic(prop, v string) {
	var sizes []float64
	f := css.Fields(v)
	for i := 0; i < len(f); i++ {
		switch {
		case f[i] == "none":
			sizes = append(sizes, -1)
		case f[i] == "auto" && i+1 < len(f):
			continue
		default:
			l, ok := s.length(f[i])
			if !ok || l.Auto || l.IsPct() || l.Px < 0 {
				return
			}
			sizes = append(sizes, l.Px)
		}
	}
	switch {
	case len(sizes) == 0 || len(sizes) > 2 || len(sizes) == 2 && prop != "contain-intrinsic-size":
		return
	case prop == "contain-intrinsic-size":
		s.CISW, s.CISH = sizes[0], sizes[len(sizes)-1]
	case prop == "contain-intrinsic-width" || prop == "contain-intrinsic-inline-size" && !wmOf(s).vertical() ||
		prop == "contain-intrinsic-block-size" && wmOf(s).vertical():
		s.CISW = sizes[0]
	default:
		s.CISH = sizes[0]
	}
}

// containW returns the content width that a box with size containment
// has for its intrinsic sizes, and whether it has it.
func (b *Box) containW() (float64, bool) {
	if b.st.ContainSize&1 == 0 || b.kind == kInline || b.kind == kTable {
		return 0, false
	}
	return max(0, b.st.CISW), true
}

// containHeight returns the content height of a box of auto height with
// size containment, from contain-intrinsic-size, or -1.
func (b *Box) containHeight(cbH float64) float64 {
	if b.st.ContainSize&2 == 0 || b.kind == kInline || b.kind == kTable || b.kind == kReplaced || b.definiteHeight(cbH) >= 0 {
		return -1
	}
	return b.clampH(max(0, b.st.CISH), cbH)
}

// containHeight returns the content height of b of auto height with size
// containment, or -1, as b.containHeight does; that of a grid container
// without contain-intrinsic-size is the height of its explicit rows and
// gaps, the grid laid out as if it were empty, in its width b.w.
func (l *layouter) containHeight(b *Box, cbH float64) float64 {
	h := b.containHeight(cbH)
	if h < 0 || b.kind != kGrid || b.st.CISH >= 0 {
		return h
	}
	g := l.newGridLayout(b, nil, b.w, -1)
	g.sizeTracks(0, b.w, sizeDefinite, -1, -1)
	g.position(0, b.w)
	return g.sizeRows(-1, -1, cbH)
}

// ratioConv converts a content height to a content width (toW) or back
// through the preferred aspect ratio of b, which aspectRatio gives: that
// of aspect-ratio is of the border box with box-sizing: border-box,
// unless it has auto.
func (b *Box) ratioConv(v float64, toW bool) float64 {
	r := b.aspectRatio()
	st := b.st
	if st.AspectRatio > 0 && r == st.AspectRatio && !st.AspectAuto && st.BoxSizing == "border-box" {
		if toW {
			return max(0, (v+b.bpV())*r-b.bpH())
		}
		return max(0, (v+b.bpH())/r-b.bpV())
	}
	if toW {
		return v * r
	}
	return v / r
}

// ratioBase returns what a percentage height of a box with an aspect
// ratio resolves against for its intrinsic sizes, or -1.
func (l *layouter) ratioBase(b *Box) float64 {
	if b.blockRatio() > 0 && b.st.Height.IsPct() {
		return l.heightBase(b)
	}
	return -1
}

// absStretchRoom returns the room that stretch fills in an absolutely
// positioned box: its containing block between its insets, where an auto
// inset is 0, or the static position when both in an axis are.
func (l *layouter) absStretchRoom(b *Box, cb Rect) (float64, float64) {
	st := b.st
	left, right := st.Left.Resolve(cb.W), st.Right.Resolve(cb.W)
	top, bottom := st.Top.Resolve(cb.H), st.Bottom.Resolve(cb.H)
	if lo, hi, at, ok := b.staticPlace(0); ok && st.Left.Auto && st.Right.Auto {
		left, right = 0, cb.W-staticRoom(lo, hi, at, cb.X, cb.Right())
	} else if st.Left.Auto && st.Right.Auto && b.staticFlex == nil {
		if b.staticRTL {
			right = cb.Right() - b.staticR
		} else {
			left = b.staticX - cb.X
		}
	}
	if lo, hi, at, ok := b.staticPlace(1); ok && st.Top.Auto && st.Bottom.Auto {
		top, bottom = 0, cb.H-staticRoom(lo, hi, at, cb.Y, cb.Bottom())
	} else if st.Top.Auto && st.Bottom.Auto && b.staticFlex == nil {
		y := b.staticY
		if b.staticTop != nil {
			y = b.staticTop.y
		}
		top = y - cb.Y
	}
	return max(0, cb.W-left-right), max(0, cb.H-top-bottom)
}
