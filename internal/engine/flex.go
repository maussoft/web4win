package engine

import (
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// flexItem is an item of a flex container while the container is laid
// out. Its sizes are of the content box, unless they say otherwise.
type flexItem struct {
	b                *Box
	base, hypo, main float64 // the flex base size, the hypothetical and the used main size
	minMain, maxMain float64
	frozen           bool
	defBasis         bool    // the flex basis is definite
	target           float64 // while the flexible lengths are resolved
	crossW           float64 // in a column: the width it is laid out at
	defCross         bool    // the cross size is definite
	cross            float64 // the outer cross size
	ascent           float64 // from the outer cross-start edge to the first baseline
	descent          float64 // from the last baseline to the outer cross-end edge
	crossPos         float64 // where the outer cross-start edge goes, physically
	align            string  // align-self: flex-start, flex-end, center, stretch, baseline or last baseline
	safe             bool    // align-self is safe: it does not overflow at the start
	ratioCross       bool    // in a column: its width follows from its main size through its ratio
}

// pctHeightsInside tells that a box has descendants whose heights depend
// on its height.
func pctHeightsInside(b *Box) bool {
	if b.pctInside == 0 {
		b.pctInside = 1
		for _, k := range b.kids {
			st := k.st
			if st.Height.IsPct() || st.MinHeight.IsPct() || st.MaxHeight.IsPct() || st.Basis.IsPct() ||
				st.Top.IsPct() || st.Bottom.IsPct() || k.outOfFlow() || pctHeightsInside(k) {
				b.pctInside = 2
				break
			}
		}
	}
	return b.pctInside == 2
}

// flexKey is what the layout of a flex item depends on, besides its
// content: see flexItemLayout.
type flexKey struct {
	w, h, cw, ch  float64
	hDef, ignoreH bool
	ok            bool
}

// flexSize is the size a layout of a flex item came to: see
// flexItemMeasure. The baselines are from the top of the border box.
type flexSize struct {
	key                flexKey
	h, contentH        float64
	capTop, capBottom  float64
	hasBase            bool
	baseline, lastBase float64
}

// maxFlexSizes is the most sizes a flex item remembers.
const maxFlexSizes = 8

// flexItemMeasure is flexItemLayout for the size of the item only, for a
// caller that lays it out for real afterwards or does not use its
// layout. A layout it measured before is not done again: an item is
// measured and laid out at different sizes by every layout of its
// container, and so are the items inside it, which would otherwise take
// time exponential in how deeply flex containers nest.
func (l *layouter) flexItemMeasure(k, c *Box, w, h float64, hDef, ignoreH bool) flexSize {
	key := flexKey{w, h, c.w, c.cssHeight, hDef, ignoreH, true}
	if k.flexLast != key {
		for _, s := range k.flexSizes {
			if s.key == key {
				return s
			}
		}
	}
	l.flexItemLayout(k, c, w, h, hDef, ignoreH)
	top := k.y - k.p[0] - k.b[0]
	s := flexSize{key, k.h, k.contentH, k.capTop, k.capBottom, k.hasBase, k.baseline - top, k.lastBase - top}
	if len(k.flexSizes) >= maxFlexSizes {
		k.flexSizes = k.flexSizes[1:]
	}
	k.flexSizes = append(k.flexSizes, s)
	return s
}

// forgetFlexLayouts makes the next layout of k as a flex item a new
// one, after something its layout depends on changed.
func forgetFlexLayouts(k *Box) {
	k.flexLast = flexKey{}
	k.flexSizes = nil
}

// flexLine is a line of flex items.
type flexLine struct {
	items          []*flexItem
	cross          float64
	pos            float64 // the cross offset from the cross-start edge
	maxAsc, maxDsc float64 // of the items aligned by their first and last baselines
	strut          float64 // the largest cross size of a collapsed item in it
	firstDsc       float64 // below the first baselines
	lastAsc        float64 // above the last baselines
}

// flexAxes are the directions of a flex container.
type flexAxes struct {
	row      bool
	dirRev   bool // flex-direction is row-reverse or column-reverse
	mainRev  bool // main-start is on the right or at the bottom
	wrap     bool
	wrapRev  bool
	crossRev bool // cross-start is on the right or at the bottom
}

func flexAxesOf(st *Style) flexAxes {
	var a flexAxes
	a.row = st.FlexDir != "column" && st.FlexDir != "column-reverse"
	a.dirRev = strings.HasSuffix(st.FlexDir, "-reverse")
	rtl := st.Direction == "rtl"
	a.mainRev = a.dirRev != (a.row && rtl)
	a.wrap = (st.FlexWrap == "wrap" || st.FlexWrap == "wrap-reverse") && !st.WebkitBox
	a.wrapRev = st.FlexWrap == "wrap-reverse" && !st.WebkitBox
	a.crossRev = a.wrapRev != (!a.row && rtl)
	return a
}

// stripSafe drops the overflow alignment keywords safe and unsafe, and
// turns flow-start and flow-end into their flex-start and flex-end.
func stripSafe(v string) string {
	v = strings.TrimPrefix(strings.TrimPrefix(v, "unsafe "), "safe ")
	switch v {
	case "flow-start":
		return "flex-start"
	case "flow-end":
		return "flex-end"
	}
	return v
}

// flexAlign returns the alignment of a flex item in the cross axis.
func flexAlign(k, c *Box, ax flexAxes) string {
	a := k.st.AlignSelf
	if a == "auto" || a == "" || c.st.WebkitBox {
		a = c.st.AlignItems // a -webkit-box has no align-self
	}
	switch a = stripSafe(a); a {
	case "normal", "", "stretch":
		return "stretch"
	case "first baseline", "baseline":
		return "baseline"
	case "last baseline":
		return a
	case "start", "self-start", "end", "self-end":
		start := a == "start" || a == "self-start"
		if strings.HasPrefix(a, "self-") {
			if own, cont := selfStart(k, c, !ax.row); own != cont {
				// The item's own start is on the other side.
				start = !start
			}
		}
		if start != ax.wrapRev {
			return "flex-start"
		}
		return "flex-end"
	case "center", "flex-start", "flex-end":
		return a
	}
	return "flex-start"
}

// aspectRatio returns the preferred aspect ratio (width / height) of a
// box, or 0.
func (b *Box) aspectRatio() float64 {
	natural := b.kind == kReplaced && b.intrW > 0 && b.intrH > 0 && !b.noRatio
	if b.st.AspectRatio > 0 && (!b.st.AspectAuto || !natural) && !internalTable(b.st.Display) {
		return b.st.AspectRatio
	}
	if natural {
		return b.intrW / b.intrH
	}
	return 0
}

// layoutFlex lays out a flex container whose x, y and w are set, by the
// algorithm of CSS Flexible Box Layout. cssH is its definite content
// height or -1.
func (l *layouter) layoutFlex(c *Box, cssH float64) {
	l.layoutFlexPct(c, cssH, cssH)
}

// layoutFlexPct lays out a flex container with content height cssH, or
// -1, whose percentages of heights resolve against pctH, or not at all
// when that is -1: a flex item can have a height that is not definite.
func (l *layouter) layoutFlexPct(c *Box, cssH, pctH float64) {
	if cssH >= 0 && (c.st.MinHeight.Content() || c.st.MaxHeight.Content()) {
		// min-height or max-height of min-content or max-content: the
		// height of the content is that of an auto height.
		l.layoutFlexPct(c, -1, -1)
		if h := c.kwClampH(cssH, c.h); h != cssH {
			cssH, pctH = h, h
		}
	}
	if cssH < 0 && c.blockRatio() > 0 && c.st.Height.Auto {
		// The height follows from the width through aspect-ratio, and
		// the content may make it taller.
		rh := c.clampH(c.ratioH(c.w), c.parentHeight())
		l.layoutFlexSized(c, rh, rh)
		if c.ratioGrows() {
			if h := c.clampH(contentBottom(c)-c.y, c.parentHeight()); h > rh+0.01 {
				l.layoutFlexSized(c, h, h)
			}
		}
		return
	}
	l.layoutFlexSized(c, cssH, pctH)
}

// contentBottom returns the bottom of the margin boxes of the children of
// b that are in flow.
func contentBottom(b *Box) float64 {
	y := b.y
	for _, k := range b.kids {
		if !k.outOfFlow() {
			y = max(y, k.marginBox().Bottom())
		}
	}
	return y
}

// layoutFlexSized is layoutFlexPct for a height that is settled.
func (l *layouter) layoutFlexSized(c *Box, cssH, pctH float64) {
	defer dropBaseline(c)
	st := c.st
	ax := flexAxesOf(st)
	row := ax.row
	c.cssHeight = pctH
	c.clearBaseline()
	var kids []*Box
	for _, k := range c.kids {
		k.parent = c
		if k.outOfFlow() {
			k.staticX, k.staticY = c.x, c.y
			k.staticTop, k.staticRTL, k.staticFlex = nil, false, c
			l.abs = append(l.abs, k)
			continue
		}
		kids = append(kids, k)
	}
	sort.SliceStable(kids, func(i, j int) bool { return kids[i].st.Order < kids[j].st.Order })
	innerMain, innerCross := c.w, cssH
	pctMain := c.w // what percentages in the main axis resolve against
	gapMain, gapCross := st.ColGap.Resolve(c.w), st.RowGap.Resolve(max(pctH, 0))
	if !row {
		innerMain, innerCross = cssH, c.w
		pctMain = pctH
		gapMain, gapCross = gapCross, gapMain
	}
	items := make([]*flexItem, 0, len(kids))
	for _, k := range kids {
		items = append(items, l.newFlexItem(k, c, ax, pctMain))
	}
	// Collapsed items are struts: in a second round of layout, they take
	// no room in their line, but keep its cross size.
	collapsed := func(it *flexItem) bool { return it.b.st.Visibility == "collapse" }
	anyCollapsed, struts := false, l.flexStruts
	for _, it := range items {
		if collapsed(it) {
			anyCollapsed = true
			if struts != nil {
				it.hypo = 0
			}
		}
	}
	l.flexStruts = nil
	outerMain := func(it *flexItem) float64 {
		k := it.b
		if struts != nil && collapsed(it) {
			return 0
		}
		if row {
			return k.m[1] + k.m[3] + k.bpH()
		}
		return k.m[0] + k.m[2] + k.bpV()
	}

	// Collect the items into lines.
	limit := innerMain
	if limit < 0 {
		limit = math.Inf(1)
		if ph := c.parentHeight(); !st.MaxHeight.Auto && (!st.MaxHeight.IsPct() || ph >= 0) {
			limit = c.contentHeight(st.MaxHeight, ph)
		}
	}
	var lines []*flexLine
	if ax.wrap {
		var cur *flexLine
		used := 0.0
		for _, it := range items {
			w := it.hypo + outerMain(it)
			if cur != nil && len(cur.items) > 0 && used+gapMain+w > limit+0.01 {
				cur = nil
			}
			if cur == nil {
				cur = &flexLine{}
				lines = append(lines, cur)
				used = 0
			} else {
				used += gapMain
			}
			cur.items = append(cur.items, it)
			used += w
		}
	} else if len(items) > 0 {
		lines = []*flexLine{{items: items}}
	}
	if ax.wrap && st.FlexBalance && len(items) > 0 {
		lines = balanceLines(items, lines, limit, gapMain, outerMain, st.FlexLineCount)
	}
	if struts != nil {
		// Past breaking the lines, the collapsed items are left out.
		var kept []*flexItem
		for _, ln := range lines {
			var in []*flexItem
			for _, it := range ln.items {
				if collapsed(it) {
					ln.strut = max(ln.strut, struts[it.b])
				} else {
					in = append(in, it)
				}
			}
			ln.items = in
			kept = append(kept, in...)
		}
		items = kept
	}

	// The main size of a column without a definite height comes from its
	// items.
	mainSize := innerMain
	if mainSize < 0 {
		mainSize = 0
		for _, ln := range lines {
			s := gapMain * float64(max(0, len(ln.items)-1))
			for _, it := range ln.items {
				s += it.hypo + outerMain(it)
			}
			mainSize = max(mainSize, s)
		}
		c.contentH = mainSize
		mainSize = c.clampH(c.calcH(st.Height, mainSize, c.parentHeight()), c.parentHeight())
	}
	for _, ln := range lines {
		resolveFlexible(ln.items, mainSize, gapMain, outerMain)
	}

	// The hypothetical cross sizes: lay out each item at its main size.
	for _, it := range items {
		k := it.b
		if row {
			h := -1.0
			if r := k.aspectRatio(); r > 0 && k.kind != kReplaced && k.st.Height.Auto {
				// The height follows from the width through the ratio.
				h = k.clampH(k.ratioConv(it.main, false), c.cssHeight)
			}
			if it.align == "stretch" {
				// It is laid out again at the cross size of its line.
				it.crossOf(k, l.flexItemMeasure(k, c, it.main, h, true, false))
				continue
			}
			l.flexItemLayout(k, c, it.main, h, true, false)
		} else {
			if it.ratioCross {
				w := k.ratioConv(it.main, true)
				if k.kind != kReplaced && k.st.MinWidth.Auto && k.st.MinWidth.Kw == css.KwNone && k.st.Overflow == "visible" {
					// Not narrower than its content (css-sizing-4 5.1).
					mn, _ := l.intrinsicWith(k, func(st *Style) {
						st.Height, st.MinHeight, st.MaxHeight = css.Auto, css.Auto, css.Auto
					})
					w = max(w, mn-k.bpH())
				}
				it.crossW = k.clampW(w, c.w)
			}
			l.flexItemLayout(k, c, it.crossW, it.main, pctMain >= 0 || it.defBasis, false)
		}
		l.flexItemCross(it, row)
	}

	// The cross sizes of the lines. Items aligned by their baselines need
	// the room above and below them; a baseline can be outside the item.
	for _, ln := range lines {
		other := 0.0
		inf := math.Inf(-1)
		firstAsc, firstDsc, lastAsc, lastDsc := inf, inf, inf, inf
		for _, it := range ln.items {
			switch it.align {
			case "baseline":
				firstAsc = max(firstAsc, it.ascent)
				firstDsc = max(firstDsc, it.cross-it.ascent)
			case "last baseline":
				lastAsc = max(lastAsc, it.cross-it.descent)
				lastDsc = max(lastDsc, it.descent)
			default:
				other = max(other, it.cross)
			}
		}
		ln.maxAsc, ln.maxDsc, ln.firstDsc, ln.lastAsc = firstAsc, lastDsc, firstDsc, lastAsc
		ln.cross = max(other, firstAsc+firstDsc, lastAsc+lastDsc)
		if !ax.wrap {
			if innerCross >= 0 {
				ln.cross = innerCross
			} else if row {
				ln.cross = c.clampH(ln.cross, c.parentHeight())
			}
		}
	}

	for _, ln := range lines {
		ln.cross = max(ln.cross, ln.strut)
	}

	// The cross size of the container.
	total := 0.0
	for i, ln := range lines {
		if i > 0 {
			total += gapCross
		}
		total += ln.cross
	}
	if innerCross < 0 {
		// A row without a definite height.
		c.contentH = total
		innerCross = c.clampH(c.calcH(st.Height, total, c.parentHeight()), c.parentHeight())
	}

	// align-content distributes the free space between the lines.
	start, between := 0.0, gapCross
	if ax.wrap && len(lines) > 0 {
		free := innerCross - total
		n := float64(len(lines))
		ac := stripSafe(st.AlignContent)
		if free < 0 && (strings.HasPrefix(st.AlignContent, "safe ") || ac == "space-around" || ac == "space-evenly") {
			ac = "start" // safe: it overflows at the end only
		}
		switch ac {
		case "start":
			ac = "flex-start"
			if ax.wrapRev {
				ac = "flex-end"
			}
		case "end":
			ac = "flex-end"
			if ax.wrapRev {
				ac = "flex-start"
			}
		}
		switch ac {
		case "flex-end":
			start = free
		case "center":
			start = free / 2
		case "space-between":
			if free > 0 && len(lines) > 1 {
				between += free / (n - 1)
			}
		case "space-around":
			if free > 0 {
				between += free / n
				start = free / n / 2
			} else {
				start = free / 2
			}
		case "space-evenly":
			if free > 0 {
				between += free / (n + 1)
				start = free / (n + 1)
			} else {
				start = free / 2
			}
		case "stretch", "normal", "":
			if free > 0 {
				for _, ln := range lines {
					ln.cross += free / n
				}
			}
		}
	}
	if anyCollapsed && struts == nil {
		// Lay out again, with the collapsed items as struts as wide as
		// their lines, as
		// align-content stretched them.
		m := map[*Box]float64{}
		for _, ln := range lines {
			for _, it := range ln.items {
				if collapsed(it) {
					m[it.b] = ln.cross
				}
			}
		}
		l.flexStruts = m
		l.layoutFlexPct(c, cssH, pctH)
		return
	}
	pos := start
	for _, ln := range lines {
		ln.pos = pos
		pos += ln.cross + between
	}

	// Place the items.
	mainOrigin, crossOrigin := c.x, c.y
	if !row {
		mainOrigin, crossOrigin = c.y, c.x
	}
	justify := stripSafe(st.Justify)
	justify = columnJustify(justify, c, ax)
	switch justify {
	case "normal", "stretch", "":
		justify = "flex-start"
	case "left", "right":
		if (justify == "left") == ax.mainRev {
			justify = "flex-end"
		} else {
			justify = "flex-start"
		}
	case "start", "end":
		if (justify == "start") == ax.dirRev {
			justify = "flex-end"
		} else {
			justify = "flex-start"
		}
	}
	// The gaps between items follow the column-gap in a row and the
	// row-gap in a column, and the rules of those.
	fg := &flexGaps{row: row, mainRow: !row != isVert(c), mainRev: ax.mainRev, crossRev: ax.crossRev, dirRev: ax.dirRev, wrapRev: ax.wrapRev, mainSize: mainSize, crossSize: innerCross}
	c.flexGaps = fg
	for _, ln := range lines {
		fg.lines = append(fg.lines, flexGapLine{pos: ln.pos, cross: ln.cross})
		fgl := &fg.lines[len(fg.lines)-1]
		// The cross axis.
		lineStart := ln.pos
		if ax.crossRev {
			lineStart = innerCross - ln.pos - ln.cross
		}
		for _, it := range ln.items {
			k := it.b
			ks := k.st
			if !row && ax.wrap && it.align != "stretch" && k.kind != kReplaced && !it.ratioCross &&
				ks.Width.Auto && ks.Width.Kw == css.KwNone {
				// It shrinks to fit the line it is in, now that the line
				// has its cross size, and keeps its main size.
				mn, mx := l.intrinsic(k)
				w := k.clampW(min(max(mn, ln.cross-k.m[1]-k.m[3]), mx)-k.bpH(), c.w)
				if math.Abs(w-k.w) > 0.01 {
					l.flexItemLayout(k, c, w, it.main, c.cssHeight >= 0 || it.defBasis, false)
					l.flexItemCross(it, row)
				}
			} else if !row && c.cssHeight >= 0 && it.align != "stretch" && k.kind != kReplaced && !it.ratioCross &&
				ks.Width.Auto && ks.Width.Kw == css.KwNone && pctHeightsInside(k) {
				// Its used main size is definite: the percentage heights
				// inside resolve against it, also for its width.
				mn, mx := l.intrinsicAtHeight(k, it.main)
				w := k.clampW(min(max(mn, ln.cross-k.m[1]-k.m[3]), mx)-k.bpH(), c.w)
				if math.Abs(w-k.w) > 0.01 {
					l.flexItemLayout(k, c, w, it.main, true, false)
					l.flexItemCross(it, row)
				}
			}
			var autoS, autoE bool // physical: top and bottom, or left and right
			if row {
				autoS, autoE = ks.Margin[0].Auto, ks.Margin[2].Auto
			} else {
				autoS, autoE = ks.Margin[3].Auto, ks.Margin[1].Auto
			}
			var off float64 // from the physical start of the line
			if autoS || autoE {
				free := max(0, ln.cross-it.cross)
				var ms, me float64
				switch {
				case autoS && autoE:
					ms, me = free/2, free/2
				case autoS:
					ms = free
				default:
					me = free
				}
				if row {
					k.m[0] += ms
					k.m[2] += me
				} else {
					k.m[3] += ms
					k.m[1] += me
				}
				it.cross += free
			} else {
				if it.align == "stretch" {
					l.flexStretch(it, c, row, ln.cross)
				}
				align := it.align
				if it.safe && ln.cross < it.cross {
					align = "flex-start" // safe: it overflows at the end only
					if ax.wrapRev {
						align = "flex-end"
					}
				}
				switch align {
				case "flex-end":
					off = ln.cross - it.cross
				case "center":
					off = (ln.cross - it.cross) / 2
				case "baseline":
					off = ln.maxAsc - it.ascent
				case "last baseline":
					off = ln.cross - it.cross - (ln.maxDsc - it.descent)
				}
				switch {
				case align == "baseline" && ax.crossRev:
					// Baselines are physical: the group of items that
					// share one goes to the cross-start, at the bottom.
					off += ln.cross - ln.maxAsc - ln.firstDsc
				case align == "last baseline" && ax.crossRev:
					// And those that share a last baseline to the
					// cross-end, at the top.
					off = ln.lastAsc - (it.cross - it.descent)
				case align == "last baseline":
				case ax.crossRev:
					off = ln.cross - off - it.cross
				}
			}
			it.crossPos = crossOrigin + lineStart + off
		}

		// The main axis: auto margins, then justify-content.
		used := gapMain * float64(max(0, len(ln.items)-1))
		autos := 0
		for _, it := range ln.items {
			used += it.main + outerMain(it)
			ks := it.b.st
			if row {
				autos += b2i(ks.Margin[1].Auto) + b2i(ks.Margin[3].Auto)
			} else {
				autos += b2i(ks.Margin[0].Auto) + b2i(ks.Margin[2].Auto)
			}
		}
		free := mainSize - used
		if free > 0 && autos > 0 {
			per := free / float64(autos)
			for _, it := range ln.items {
				k, ks := it.b, it.b.st
				if row {
					if ks.Margin[1].Auto {
						k.m[1] += per
					}
					if ks.Margin[3].Auto {
						k.m[3] += per
					}
				} else {
					if ks.Margin[0].Auto {
						k.m[0] += per
					}
					if ks.Margin[2].Auto {
						k.m[2] += per
					}
				}
			}
			free = 0
		}
		p, gap := 0.0, gapMain
		n := float64(len(ln.items))
		j := justify
		// Safe alignment, which is the fallback of space-around and
		// space-evenly, overflows at the end only.
		if free < 0 && (strings.HasPrefix(st.Justify, "safe ") || j == "space-around" || j == "space-evenly") {
			j = "flex-start"
			if ax.dirRev {
				j = "flex-end"
			}
		}
		switch j {
		case "flex-end":
			p = free
		case "center":
			p = free / 2
		case "space-between":
			if free > 0 && n > 1 {
				gap += free / (n - 1)
			}
		case "space-around":
			if free > 0 {
				gap += free / n
				p = free / n / 2
			} else {
				p = free / 2
			}
		case "space-evenly":
			if free > 0 {
				gap += free / (n + 1)
				p = free / (n + 1)
			} else {
				p = free / 2
			}
		}
		for _, it := range ln.items {
			k := it.b
			size := it.main + outerMain(it)
			m := mainOrigin + p
			if ax.mainRev {
				m = mainOrigin + mainSize - p - size
			}
			fgl.items = append(fgl.items, [2]float64{p, p + size})
			fgl.boxes = append(fgl.boxes, k)
			p += size + gap
			mb := k.marginBox()
			if row {
				shift(k, m-mb.X, it.crossPos-mb.Y)
			} else {
				shift(k, it.crossPos-mb.X, m-mb.Y)
			}
			dx, dy := relativeOffset(k.st, c.w, cssH, st.Direction == "rtl")
			shift(k, dx, dy)
			if row {
				bb := k.borderBox()
				fgl.ys = append(fgl.ys, [2]float64{bb.Y - c.y, bb.Bottom() - c.y})
			}
		}
	}

	// The baseline of the container: that of the items of the first line
	// aligned by their baselines, else of its first item.
	if len(items) > 0 {
		// Of the line that comes first in the block direction, or in
		// a column, in the inline direction.
		fl := lines[0]
		if ax.wrapRev {
			fl = lines[len(lines)-1]
		}
		for i := 0; len(fl.items) == 0; i++ {
			fl = lines[i] // a line of collapsed items only
		}
		first := fl.items[0]
		for _, it := range fl.items {
			if it.align == "baseline" && row {
				first = it
				break
			}
		}
		k := first.b
		if k.hasBase {
			c.baseline = k.baseline
		} else {
			bb := k.borderBox()
			c.baseline = bb.Y + c.synthBaseline(bb.H)
		}
		c.hasBase = true
		c.lastBase = c.baseline
	} else if c.node != nil && editingHost(c.node) {
		// There is a line to edit in.
		lh := st.lineHeightPx(l.font(st).LineHeight())
		innerCross, mainSize = max(innerCross, lh), max(mainSize, lh)
	}

	// The container's height.
	switch {
	case cssH >= 0:
		c.h = cssH
	case row:
		c.h = innerCross
	default:
		c.h = mainSize
	}
	c.h = c.clampH(c.h, c.parentHeight())
}

// flexStaticPos returns the static position of the margin box of an
// absolutely positioned child of a flex container, of outer width w or
// height h (-1 when not asked): where it would be as the sole flex item.
func (l *layouter) flexStaticPos(b *Box, w, h float64) (float64, float64) {
	c := b.staticFlex
	// The containing block in the frame of b, which is that of c inside.
	cb := l.containingBlock(b)
	defer c.inside()()
	if c.kind == kGrid {
		return l.gridStaticPos(b, w, h)
	}
	st := c.st
	ax := flexAxesOf(st)
	// place returns the offset in a room of a box of a size, aligned at
	// flex-start, center or flex-end, in a direction that is reversed or
	// not.
	place := func(room, size float64, align string, rev bool) float64 {
		var o float64
		switch align {
		case "flex-end":
			o = room - size
		case "center":
			o = (room - size) / 2
		}
		if rev {
			o = room - size - o
		}
		return o
	}
	justify := columnJustify(stripSafe(st.Justify), c, ax)
	switch justify {
	case "space-around", "space-evenly":
		justify = "center"
	case "start", "end":
		if (justify == "start") == ax.dirRev {
			justify = "flex-end"
		} else {
			justify = "flex-start"
		}
	case "left", "right":
		if (justify == "left") == ax.mainRev {
			justify = "flex-end"
		} else {
			justify = "flex-start"
		}
	}
	align := flexAlign(b, c, ax)
	if ax.wrap {
		// The sole line is aligned by align-content in the container.
		switch ac := stripSafe(st.AlignContent); ac {
		case "center", "flex-end":
			align = ac
		case "space-around", "space-evenly":
			align = "center"
		case "end":
			align = "flex-end"
			if ax.wrapRev {
				align = "flex-start"
			}
		default:
			align = "flex-start"
			if ac == "start" && ax.wrapRev {
				align = "flex-end"
			}
		}
	}
	if align != "center" && align != "flex-end" {
		align = "flex-start"
	}
	safeJ := strings.HasPrefix(st.Justify, "safe ")
	safeA := strings.HasPrefix(b.st.AlignSelf, "safe ") || (b.st.AlignSelf == "auto" || b.st.AlignSelf == "") && strings.HasPrefix(st.AlignItems, "safe ")
	mainStartRev := ax.mainRev != ax.dirRev // the inline or block start
	crossStartRev := ax.crossRev != ax.wrapRev
	// Safe alignment keeps the box from overflowing its containing block
	// at the start.
	safeX, safeY := safeA, safeA
	if ax.row {
		safeX = safeJ
	} else {
		safeY = safeJ
	}
	x, y := c.x, c.y
	if w >= 0 {
		if ax.row {
			x += place(c.w, w, justify, ax.mainRev)
		} else {
			x += place(c.w, w, align, ax.crossRev)
		}
		if safeX {
			if ax.row && mainStartRev || !ax.row && crossStartRev {
				x = min(x, cb.Right()-w)
			} else {
				x = max(x, cb.X)
			}
		}
	}
	if h >= 0 {
		if ax.row {
			y += place(c.h, h, align, ax.crossRev)
		} else {
			y += place(c.h, h, justify, ax.mainRev)
		}
		if safeY {
			y = max(y, cb.Y)
		}
	}
	return x, y
}

// lineRoom returns the height that an item in c has, -1 when it is not
// definite: in a row with more lines, by flex-line-count, that of a line.
func (c *Box) lineRoom() float64 {
	h, n := c.cssHeight, c.st.FlexLineCount
	if ax := flexAxesOf(c.st); c.kind == kFlex && ax.row && ax.wrap && n > 1 && h >= 0 {
		return max(0, (h-float64(n-1)*c.st.RowGap.Resolve(h))/float64(n))
	}
	return h
}

// columnJustify resolves the left and right of justify-content in a column:
// the main axis is the block axis, which has these sides in a vertical
// writing mode only; else they are the start.
func columnJustify(justify string, c *Box, ax flexAxes) string {
	if ax.row || justify != "left" && justify != "right" {
		return justify
	}
	if c.pst != nil && c.pst.physSideOf("block-end") == justify {
		return "end"
	}
	return "start"
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func clampF(v, lo, hi float64) float64 { return max(lo, min(v, hi)) }

// newFlexItem determines the flex base size, the hypothetical main size
// and the min and max main sizes of a flex item.
func (l *layouter) newFlexItem(k, c *Box, ax flexAxes, pctMain float64) *flexItem {
	ks := k.st
	// Before the edges: these resolve them against 0.
	mn, mx := l.intrinsic(k)
	cmn, cmx := l.contentIntrinsic(k)
	l.resolveEdges(k, c.w)
	it := &flexItem{b: k, maxMain: math.Inf(1)}
	it.align = flexAlign(k, c, ax)
	it.safe = !c.st.WebkitBox && strings.HasPrefix(k.st.AlignSelf, "safe ") || (k.st.AlignSelf == "auto" || k.st.AlignSelf == "") && strings.HasPrefix(c.st.AlignItems, "safe ")
	row := ax.row
	// Stretching needs an auto cross size and no auto margins there.
	var noStretch bool
	if row {
		noStretch = ks.Margin[0].Auto || ks.Margin[2].Auto || !ks.Height.Auto || ks.Height.Px == -1
	} else {
		noStretch = ks.Margin[1].Auto || ks.Margin[3].Auto || !ks.Width.Auto || ks.Width.Px == -1
	}
	if it.align == "stretch" && noStretch {
		it.align = "flex-start"
	}
	stretched := it.align == "stretch" && !ax.wrap
	ratio := k.aspectRatio()
	cbH := c.cssHeight

	// The cross size, when it is definite.
	var cross float64
	if row {
		if d := k.definiteHeight(cbH); d >= 0 {
			cross, it.defCross = d, true
		} else if stretched && cbH >= 0 {
			cross, it.defCross = k.clampH(cbH-k.m[0]-k.m[2]-k.bpV(), cbH), true
		}
	} else {
		switch {
		case !ks.Width.Auto:
			cross, it.defCross = k.clampW(k.contentWidth(ks.Width, c.w), c.w), true
		case stretched:
			cross, it.defCross = k.clampW(c.w-k.mbpH(), c.w), true
		default:
			room := c.w
			if n := c.st.FlexLineCount; ax.wrap && n > 1 {
				// The room of one of n lines.
				room = (room - float64(n-1)*c.st.ColGap.Resolve(c.w)) / float64(n)
			}
			avail := room - k.m[1] - k.m[3]
			switch {
			case k.kind == kReplaced && k.fillW:
				// Without a natural width it fills the room.
				mn, mx = avail, avail
			case k.kind == kReplaced && ratio > 0 && ks.Height.Auto:
				// Its width follows from the height it flexes to: for
				// the flex base size, it is that of its natural size,
				// without its min and max heights.
				saved := k.st
				cp := *saved
				cp.MinHeight, cp.MaxHeight = css.Auto, css.Auto
				k.st = &cp
				l.replacedSize(k, c.w, cbH)
				k.st = saved
				mn, mx = k.w+k.bpH(), k.w+k.bpH()
				it.ratioCross = true
			case k.kind != kReplaced && ratio > 0:
				// Its width follows from the height it flexes to: for
				// the flex base size, it is fit-content, without its
				// min and max heights through the ratio (9.2.3 E).
				mn, mx = l.intrinsicWith(k, func(st *Style) {
					st.MinHeight, st.MaxHeight = css.Auto, css.Auto
				})
				it.ratioCross = true
			}
			cross = k.clampW(min(max(mn, avail), mx)-k.bpH(), c.w)
		}
		it.crossW = cross
	}

	if row && k.fr != nil && k.fr.orth() {
		// Its content has a block size here, in the cross size it gets.
		h := -1.0
		if it.defCross {
			h = cross
		}
		cmn = l.orthContent(k, h, c.w, c.lineRoom())
		cmx = cmn
		l.resolveEdges(k, c.w)
	}

	// The content size in the main axis: the max-content size, which is
	// also the min-content size in a column.
	contentDone, contentMain := false, 0.0
	content := func() float64 {
		if contentDone {
			return contentMain
		}
		contentDone = true
		switch {
		case row && ratio > 0 && it.defCross:
			contentMain = k.ratioConv(cross, true)
		case row && k.kind == kReplaced && ks.Width.Auto && ratio > 0:
			// Its width, within the min and max heights through its
			// ratio, but not its own min and max widths; without a
			// natural width it fills the container.
			saved := k.st
			cp := *saved
			cp.MinWidth, cp.MaxWidth = css.Auto, css.Auto
			k.st = &cp
			l.replacedSize(k, c.w, cbH)
			k.st = saved
			contentMain = k.w
		case row:
			contentMain = cmx - k.bpH()
		case ratio > 0:
			contentMain = k.ratioConv(cross, false)
		default:
			m := l.flexItemMeasure(k, c, cross, -1, false, true)
			contentMain = m.h
			if (k.kind == kBlock || k.kind == kFlex) && k.st.ContainSize&2 == 0 {
				contentMain = m.contentH
			}
		}
		return contentMain
	}

	// The flex base size.
	mainProp := ks.Width
	if !row {
		mainProp = ks.Height
	}
	basis := ks.Basis
	if basis.Auto && basis.Kw == css.KwNone && basis.Px != -1 { // auto, not content
		basis = mainProp
	}
	if basis.IsPct() && pctMain < 0 {
		basis = css.Auto
	}
	// A basis from the content through the ratio is definite too.
	it.defBasis = !basis.Auto || ratio > 0 && it.defCross && k.kind != kReplaced
	switch {
	case row && basis.Content():
		// min-content, max-content or fit-content: of the content, and
		// of the room in the container or the argument.
		it.base = k.kwWidth(basis, cmn, cmx, c.w, c.w)
	case row && basis.Auto && basis.Kw == css.KwStretch:
		it.base = k.kwWidth(basis, cmn, cmx, c.w, c.w)
	case basis.Auto:
		it.base = content()
	case row:
		it.base = k.contentWidth(basis, c.w)
	case k.kind == kTable && ks.Basis.Auto:
		// The height of a table leaves out its captions, which are in
		// the item: the table measures it.
		l.flexItemLayout(k, c, cross, -1, false, false)
		it.base = k.h
	default:
		it.base = k.contentHeight(basis, pctMain)
	}

	// The min and max main sizes.
	minProp := ks.MinWidth
	if row {
		if !ks.MaxWidth.Auto {
			it.maxMain = k.contentWidth(ks.MaxWidth, c.w)
		} else if ks.MaxWidth.Content() {
			it.maxMain = k.kwWidth(ks.MaxWidth, cmn, cmx, c.w, c.w)
		}
		if !ks.MinWidth.Auto {
			it.minMain = k.contentWidth(ks.MinWidth, c.w)
		}
	} else {
		minProp = ks.MinHeight
		if !ks.MaxHeight.Auto && (!ks.MaxHeight.IsPct() || pctMain >= 0) {
			it.maxMain = k.contentHeight(ks.MaxHeight, pctMain)
		} else if ks.MaxHeight.Content() {
			// The min-content and max-content heights are both the
			// height of the content.
			it.maxMain = content()
		}
		if !ks.MinHeight.Auto && (!ks.MinHeight.IsPct() || pctMain >= 0) {
			it.minMain = k.contentHeight(ks.MinHeight, pctMain)
		}
	}
	switch {
	case minProp.Auto && minProp.Px == -1:
		// min-content or max-content: the size of the content.
		switch {
		case !row:
			it.minMain = content()
		case minProp.Kw == css.KwMaxContent:
			it.minMain = max(0, cmx-k.bpH())
		default:
			it.minMain = max(0, cmn-k.bpH())
		}
	case minProp.Auto && (ks.Overflow == "visible" || ks.Overflow == "clip"):
		// The automatic minimum size: the content size suggestion, or the
		// specified size suggestion when that is smaller.
		var s float64
		switch {
		case row && ratio > 0 && it.defCross:
			s = k.ratioConv(cross, true)
			if k.kind != kReplaced {
				// That of a box that is not replaced does not go below
				// its content.
				s = max(s, cmn-k.bpH())
			}
		case row:
			s = cmn - k.bpH()
		case k.fr != nil && k.fr.orth():
			s, _ = l.orthInline(k)
			s = max(0, s-k.bpV())
		default:
			s = content()
			if ratio > 0 && k.kind != kReplaced {
				m := l.flexItemMeasure(k, c, cross, -1, false, true)
				h := m.h
				if (k.kind == kBlock || k.kind == kFlex) && k.st.ContainSize&2 == 0 {
					h = m.contentH
				}
				s = max(s, h)
			}
		}
		if ratio > 0 {
			// The definite min and max cross sizes clamp it through the
			// ratio (4.5).
			if row {
				if !ks.MaxHeight.Auto && (!ks.MaxHeight.IsPct() || cbH >= 0) {
					s = min(s, k.ratioConv(k.contentHeight(ks.MaxHeight, cbH), true))
				}
				if !ks.MinHeight.Auto && (!ks.MinHeight.IsPct() || cbH >= 0) {
					s = max(s, k.ratioConv(k.contentHeight(ks.MinHeight, cbH), true))
				}
			} else {
				if !ks.MaxWidth.Auto {
					s = min(s, k.ratioConv(k.contentWidth(ks.MaxWidth, c.w), false))
				}
				if !ks.MinWidth.Auto {
					s = max(s, k.ratioConv(k.contentWidth(ks.MinWidth, c.w), false))
				}
			}
		}
		s = min(s, it.maxMain)
		if !mainProp.Auto {
			if row {
				s = min(s, k.contentWidth(mainProp, c.w))
			} else if !mainProp.IsPct() || pctMain >= 0 {
				s = min(s, k.contentHeight(mainProp, pctMain))
			}
		}
		it.minMain = max(0, s)
	}
	if minProp.CalcSize() && minProp.Auto {
		// calc-size() of the automatic minimum or the sizing keyword.
		if row {
			it.minMain = k.calcW(minProp, it.minMain, c.w)
		} else {
			it.minMain = k.calcH(minProp, it.minMain, pctMain)
		}
	}
	if k.kind == kTable {
		// A table is never smaller than its content. In a column, its
		// sizes are of the table box, without the captions that are in
		// the item.
		if row {
			it.minMain = max(it.minMain, cmn-k.bpH())
		} else {
			m := l.flexItemMeasure(k, c, cross, -1, false, true)
			if caps := m.capTop + m.capBottom; caps > 0 {
				if !ks.Basis.Auto {
					it.base += caps
				}
				if !minProp.Auto {
					it.minMain += caps
				}
				it.maxMain += caps
			}
			it.minMain = max(it.minMain, m.h)
		}
	}
	it.base = max(0, it.base)
	it.hypo = clampF(it.base, it.minMain, it.maxMain)
	return it
}

// balanceLines divides the items into lines for flex-wrap: balance.
func balanceLines(items []*flexItem, lines []*flexLine, limit, gap float64, outer func(*flexItem) float64, minCount int) []*flexLine {
	size := make([]float64, len(items))
	for i, it := range items {
		size[i] = it.hypo + outer(it)
	}
	ends := balanceSizes(size, limit, gap, minCount)
	if ends == nil {
		return lines
	}
	var out []*flexLine
	i := 0
	for _, j := range ends {
		out = append(out, &flexLine{items: items[i:j]})
		i = j
	}
	return out
}

// balanceSizes divides items of the given outer sizes into lines of
// lengths as similar as possible, for flex-wrap: balance: as many lines
// as wrapping in limit makes, or minCount, with the least sum of squared
// differences between the line lengths and the room. Of equal ones, the
// earlier lines get the most items. It returns where each line ends.
func balanceSizes(size []float64, limit, gap float64, minCount int) []int {
	n := len(size)
	if n == 0 {
		return nil
	}
	size = slices.Clone(size)
	for i := range size {
		size[i] = max(0, size[i])
	}
	// The line count of plain wrapping, with the sizes floored at 0.
	count, used := 0, 0.0
	for i := range n {
		if count == 0 || used+gap+size[i] > limit+0.01 {
			count++
			used = size[i]
		} else {
			used += gap + size[i]
		}
	}
	count = max(count, min(minCount, n))
	room, bounded := limit, !math.IsInf(limit, 1)
	if !bounded {
		// Without a limit, the line lengths are balanced among themselves.
		room = gap * float64(n-count)
		for _, s := range size {
			room += s
		}
		room /= float64(count)
	}
	cost := func(i, j int) float64 { // items i to j-1 on a line
		l := gap * float64(j-i-1)
		for _, s := range size[i:j] {
			l += s
		}
		if bounded && l > room+0.01 && j-i > 1 {
			return math.Inf(1)
		}
		return (room - l) * (room - l)
	}
	// best[k][i]: the least error of the items from i on in k lines.
	best := make([][]float64, count+1)
	for k := range best {
		best[k] = make([]float64, n+1)
		for i := range best[k] {
			best[k][i] = math.Inf(1)
		}
	}
	best[0][n] = 0
	for k := 1; k <= count; k++ {
		for i := n - 1; i >= 0; i-- {
			for j := i + 1; j <= n-k+1; j++ {
				best[k][i] = min(best[k][i], cost(i, j)+best[k-1][j])
			}
		}
	}
	if math.IsInf(best[count][0], 1) {
		return nil
	}
	var ends []int
	i := 0
	for k := count; k >= 1; k-- {
		for j := n - k + 1; j > i; j-- {
			if cost(i, j)+best[k-1][j] <= best[k][i]*(1+1e-9)+1e-6 {
				ends = append(ends, j)
				i = j
				break
			}
		}
	}
	return ends
}

// flexIntrinsic returns the min-content and max-content widths of the
// content box of a row flex container, or of a column that wraps.
func (l *layouter) flexIntrinsic(b *Box) (float64, float64) {
	st := b.st
	ax := flexAxesOf(st)
	var kids []*Box
	for _, k := range b.kids {
		if !k.outOfFlow() {
			kids = append(kids, k)
		}
	}
	sort.SliceStable(kids, func(i, j int) bool { return kids[i].st.Order < kids[j].st.Order })
	if len(kids) == 0 {
		return 0, 0
	}
	if !ax.row {
		return l.flexColumnIntrinsic(b, kids)
	}
	// Collapsed items have no gaps around them.
	shown := 0
	for _, k := range kids {
		if k.st.Visibility != "collapse" {
			shown++
		}
	}
	gap := st.ColGap.Px * float64(max(0, shown-1))
	type item struct {
		minC, maxC       float64 // outer min-content and max-content contributions
		base, minM, maxM float64 // of the content box
		outer            float64 // margins, borders and paddings
		grow, scaled     float64
	}
	items := make([]item, len(kids))
	var minLargest float64
	for i, k := range kids {
		ks := k.st
		if ks.Visibility == "collapse" {
			items[i] = item{maxM: math.Inf(1)} // a strut takes no room
			continue
		}
		kn, kx := l.intrinsic(k)
		cmn, cmx := l.contentIntrinsic(k)
		minSize := kn // the min-content size, for the automatic minimum
		if k.kind != kReplaced && !ks.Width.Auto && !ks.Width.IsPct() && !ks.Width.Content() {
			// The contribution of an item with a width is the larger of
			// the width and the size of its content: a narrow width only
			// holds when the item cannot grow to its content.
			minSize = cmn
			kn, kx = max(kn, cmn), max(kx, cmx)
		}
		m := k.m[1] + k.m[3]
		bp := k.bpH()
		it := item{minC: kn + m, maxC: kx + m, outer: m + bp, grow: ks.Grow, maxM: math.Inf(1)}
		minLargest = max(minLargest, it.minC)
		basis := ks.Basis
		if basis.Auto && basis.Kw == css.KwNone && basis.Px != -1 {
			basis = ks.Width
		}
		if basis.Auto || basis.IsPct() {
			it.base = cmx - bp
		} else {
			it.base = k.contentWidth(basis, 0)
		}
		if r := k.aspectRatio(); r > 0 && ks.Width.Auto {
			// A definite height gives the width through the ratio.
			cross := -1.0
			switch {
			case !ks.Height.Auto && !ks.Height.IsPct() && k.kind != kReplaced:
				cross = k.contentHeight(ks.Height, 0)
			case !ax.wrap && flexAlign(k, b, ax) == "stretch" && ks.Height.Px != -1 &&
				!ks.Margin[0].Auto && !ks.Margin[2].Auto && !st.Height.Auto && !st.Height.IsPct():
				cross = b.contentHeight(st.Height, 0) - k.m[0] - k.m[2] - k.bpV()
			}
			if cross >= 0 {
				w := max(k.ratioConv(cross, true), cmx-bp)
				it.minC, it.maxC = w+bp+m, w+bp+m
				minLargest = max(minLargest, it.minC)
				if basis.Auto || basis.IsPct() {
					it.base = w
				}
			}
		}
		if !ks.MaxWidth.Auto && !ks.MaxWidth.IsPct() {
			it.maxM = k.contentWidth(ks.MaxWidth, 0)
		}
		switch {
		case !ks.MinWidth.Auto && !ks.MinWidth.IsPct():
			it.minM = k.contentWidth(ks.MinWidth, 0)
		case ks.MinWidth.Auto && (ks.Overflow == "visible" || ks.Overflow == "clip"):
			// The automatic minimum size, from the min-content size,
			// which is 0 for an image that a percentage can make
			// smaller.
			s := min(minSize-bp, it.maxM)
			if !ks.Width.Auto && !ks.Width.IsPct() {
				s = min(s, k.contentWidth(ks.Width, 0))
			}
			it.minM = max(0, s)
		}
		if ks.MinWidth.CalcSize() && ks.MinWidth.Auto {
			it.minM = k.calcW(ks.MinWidth, it.minM, 0)
		}
		it.base = max(0, it.base)
		it.scaled = ks.Shrink * it.base
		items[i] = it
	}
	// The sizes of the items at the flex fraction that each wants, from
	// its contribution: the largest one wins.
	size := func(contrib func(item) float64) float64 {
		chosen := math.Inf(-1)
		var sumGrow, sumShrink float64
		for i, it := range items {
			sumGrow += it.grow
			sumShrink += kids[i].st.Shrink
			d := contrib(it) - it.base - it.outer
			var f float64
			switch {
			case d > 0 && it.grow >= 1:
				f = d / it.grow
			case d > 0:
				f = d * it.grow
			case d < 0 && it.scaled > 0:
				f = d / it.scaled
			case d < 0:
				f = math.Inf(-1)
			}
			chosen = max(chosen, f)
		}
		switch {
		case chosen > 0 && sumGrow < 1 && sumGrow > 0:
			chosen /= sumGrow
		case chosen < 0 && sumShrink < 1:
			chosen *= sumShrink
		}
		total := gap
		for _, it := range items {
			s := it.base
			switch {
			case chosen > 0:
				s += it.grow * chosen
			case chosen < 0 && it.scaled > 0 && !math.IsInf(chosen, -1):
				s += it.scaled * chosen
			}
			total += clampF(s, it.minM, it.maxM) + it.outer
		}
		return total
	}
	mx := size(func(it item) float64 { return it.maxC })
	if ax.wrap && st.FlexBalance && st.FlexLineCount > 1 {
		// The longest of the balanced lines.
		sizes := make([]float64, len(items))
		for i, it := range items {
			sizes[i] = it.maxC
		}
		if ends := balanceSizes(sizes, math.Inf(1), st.ColGap.Px, st.FlexLineCount); ends != nil {
			mx, i := 0.0, 0
			for _, j := range ends {
				l := st.ColGap.Px * float64(j-i-1)
				for _, s := range sizes[i:j] {
					l += s
				}
				mx, i = max(mx, l), j
			}
			return minLargest, mx
		}
	}
	mn := minLargest
	if !ax.wrap {
		// Each item at the fraction it wants itself: one that wants
		// none, as an empty one, does not keep the others from
		// shrinking to their contributions, as in browsers.
		mn = gap
		for i, it := range items {
			s := it.base
			switch d := it.minC - it.base - it.outer; {
			case d > 0:
				s += d * min(it.grow, 1)
			case d < 0 && it.scaled > 0:
				s += d * min(kids[i].st.Shrink, 1)
			}
			mn += clampF(s, it.minM, it.maxM) + it.outer
		}
	}
	return mn, mx
}

// flexColumnIntrinsic returns the min-content and max-content widths of
// the content box of a column flex container that wraps: under a
// max-content constraint, its lines are side by side.
func (l *layouter) flexColumnIntrinsic(b *Box, kids []*Box) (float64, float64) {
	st := b.st
	limit := math.Inf(1)
	base := -1.0 // what percentages of heights resolve against
	if st.Height.IsPct() || st.MaxHeight.IsPct() {
		base = l.heightBase(b)
	}
	switch {
	case !st.Height.Auto && (!st.Height.IsPct() || base >= 0):
		limit = b.contentHeight(st.Height, base)
	case !st.MaxHeight.Auto && (!st.MaxHeight.IsPct() || base >= 0):
		limit = b.contentHeight(st.MaxHeight, base)
	}
	gapMain, gapCross := st.RowGap.Px, st.ColGap.Px
	var mn float64
	hs := make([]float64, len(kids))
	ws := make([]float64, len(kids))
	for i, k := range kids {
		ks := k.st
		kn, kx := l.intrinsic(k)
		m := k.m[1] + k.m[3]
		mn = max(mn, kn+m)
		ws[i] = kx + m
		// The hypothetical outer height.
		var h float64
		basis := ks.Basis
		if basis.Auto && basis.Kw == css.KwNone && basis.Px != -1 {
			basis = ks.Height
		}
		if !basis.Auto && !basis.IsPct() {
			h = k.contentHeight(basis, 0)
		} else {
			forgetFlexLayouts(k)
			l.layoutAtomic(k, kx+m, -1)
			h = k.h
		}
		if !ks.MaxHeight.Auto && !ks.MaxHeight.IsPct() {
			h = min(h, k.contentHeight(ks.MaxHeight, 0))
		}
		if !ks.MinHeight.Auto && !ks.MinHeight.IsPct() {
			h = max(h, k.contentHeight(ks.MinHeight, 0))
		}
		hs[i] = h + k.bpV() + k.m[0] + k.m[2]
	}
	// The lines, side by side.
	var ends []int
	if st.FlexBalance {
		ends = balanceSizes(hs, limit, gapMain, st.FlexLineCount)
	}
	if ends == nil {
		used := 0.0
		for i, h := range hs {
			if i > 0 && used+gapMain+h > limit+0.01 {
				ends = append(ends, i)
				used = h
			} else if i > 0 {
				used += gapMain + h
			} else {
				used = h
			}
		}
		ends = append(ends, len(hs))
	}
	if !math.IsInf(limit, 1) {
		// In a container of a definite height, the items of a line grow
		// into the room left in it, and those with an aspect ratio
		// widen with them.
		i := 0
		for _, j := range ends {
			free, grow := limit-gapMain*float64(j-i-1), 0.0
			for n, h := range hs[i:j] {
				free -= h
				grow += kids[i+n].st.Grow
			}
			for n := i; free > 0 && grow > 0 && n < j; n++ {
				k := kids[n]
				ks := k.st
				if k.aspectRatio() <= 0 || !ks.Width.Auto || ks.Width.Px == -1 || ks.Grow == 0 {
					continue
				}
				h := hs[n] - k.bpV() - k.m[0] - k.m[2] + free*ks.Grow/max(grow, 1)
				if !ks.MaxHeight.Auto && !ks.MaxHeight.IsPct() {
					h = min(h, k.contentHeight(ks.MaxHeight, 0))
				}
				ws[n] = max(ws[n], k.clampW(k.ratioConv(h, true), -1)+k.bpH()+k.m[1]+k.m[3])
			}
			i = j
		}
	}
	mx, i := 0.0, 0
	for li, j := range ends {
		if li > 0 {
			mx += gapCross
		}
		w := 0.0
		for _, x := range ws[i:j] {
			w = max(w, x)
		}
		mx, i = mx+w, j
	}
	return mn, mx
}

// contentIntrinsic returns the min-content and max-content widths of the
// border box of b, as intrinsic does, but without its width, min-width and
// max-width: the sizes of its content.
func (l *layouter) contentIntrinsic(b *Box) (float64, float64) {
	st := b.st
	if st.Width.Auto && st.MinWidth.Auto && st.MaxWidth.Auto && !widthKeywords(st) && !st.Width.CalcSize() && !st.MinWidth.CalcSize() {
		return l.intrinsic(b)
	}
	saved, mn0, mx0, done := b.st, b.minW, b.maxW, b.intrDone
	cp := *st
	cp.Width, cp.MinWidth, cp.MaxWidth = css.Auto, css.Auto, css.Auto
	if b.kind == kGrid {
		// The minimum and maximum width give the number of automatic
		// repetitions of the tracks.
		if !st.MinWidth.Content() {
			cp.MinWidth = st.MinWidth
		}
		if !st.MaxWidth.Content() {
			cp.MaxWidth = st.MaxWidth
		}
	}
	b.st, b.intrDone = &cp, false
	w, h := b.w, b.h // the size of a replaced box from its layout
	mn, mx := l.intrinsic(b)
	b.st, b.minW, b.maxW, b.intrDone = saved, mn0, mx0, done
	b.w, b.h = w, h
	return mn, mx
}

// intrinsicWith returns the min-content and max-content widths of the
// border box of b as they are with its style changed by f.
func (l *layouter) intrinsicWith(b *Box, f func(*Style)) (float64, float64) {
	saved, mn0, mx0, done := b.st, b.minW, b.maxW, b.intrDone
	cp := *saved
	f(&cp)
	b.st, b.intrDone = &cp, false
	w, h := b.w, b.h // the size of a replaced box from its layout
	mn, mx := l.intrinsic(b)
	b.st, b.minW, b.maxW, b.intrDone = saved, mn0, mx0, done
	b.w, b.h = w, h
	return mn, mx
}

// intrinsicAtHeight returns the min-content and max-content widths of the
// border box of b as they are with its content height h.
func (l *layouter) intrinsicAtHeight(b *Box, h float64) (float64, float64) {
	if b.st.BoxSizing == "border-box" {
		h += b.bpV()
	}
	saved, mn0, mx0 := b.st, b.minW, b.maxW
	cp := *saved
	cp.Height = css.Px(h)
	b.st = &cp
	clearIntrinsic(b)
	mn, mx := l.intrinsic(b)
	b.st = saved
	clearIntrinsic(b)
	b.minW, b.maxW = mn0, mx0
	return mn, mx
}

// flexItemCross sets the outer cross size of an item that was laid out
// and, in a row, its baselines.
func (l *layouter) flexItemCross(it *flexItem, row bool) {
	k := it.b
	if !row {
		// Baselines across a column are synthesized at the left edges.
		it.cross = k.w + k.bpH() + k.m[1] + k.m[3]
		it.ascent, it.descent = 0, it.cross
		return
	}
	it.cross = k.h + k.bpV() + k.m[0] + k.m[2]
	mb := k.marginBox()
	if k.hasBase && k.kind != kReplaced {
		it.ascent = k.baseline - mb.Y
		it.descent = mb.Bottom() - k.lastBase
	} else {
		// A baseline synthesized from the border box.
		h := mb.H - k.m[0] - k.m[2]
		it.ascent = k.m[0] + k.parent.synthBaseline(h)
		it.descent = mb.H - it.ascent
	}
}

// crossOf is flexItemCross for a row item k from a size it measured.
func (it *flexItem) crossOf(k *Box, s flexSize) {
	bh := s.h + k.bpV()
	it.cross = bh + k.m[0] + k.m[2]
	if s.hasBase && k.kind != kReplaced {
		it.ascent = k.m[0] + s.baseline
		it.descent = bh + k.m[2] - s.lastBase
	} else {
		it.ascent = k.m[0] + k.parent.synthBaseline(bh)
		it.descent = it.cross - it.ascent
	}
}

// flexStretch stretches an item with align-self: stretch to the cross
// size of its line.
func (l *layouter) flexStretch(it *flexItem, c *Box, row bool, lineCross float64) {
	k := it.b
	if row {
		target := k.clampH(lineCross-k.m[0]-k.m[2]-k.bpV(), c.cssHeight)
		l.flexItemLayout(k, c, it.main, target, true, false)
	} else {
		target := k.clampW(lineCross-k.mbpH(), c.w)
		l.flexItemLayout(k, c, target, it.main, c.cssHeight >= 0 || it.defBasis, false)
	}
	l.flexItemCross(it, row)
}

// resolveFlexible resolves the flexible lengths of the items of a line:
// it distributes the free space by flex-grow or flex-shrink, respecting
// min and max sizes.
func resolveFlexible(ln []*flexItem, space, gap float64, outer func(*flexItem) float64) {
	if len(ln) == 0 {
		return
	}
	sum := gap * float64(len(ln)-1)
	for _, it := range ln {
		sum += it.hypo + outer(it)
	}
	grow := sum < space
	factor := func(it *flexItem) float64 {
		if grow {
			return it.b.st.Grow
		}
		return it.b.st.Shrink
	}
	for _, it := range ln {
		it.main = it.hypo
		it.frozen = factor(it) == 0 || grow && it.base > it.hypo || !grow && it.base < it.hypo
	}
	remaining := func() float64 {
		r := space - gap*float64(len(ln)-1)
		for _, it := range ln {
			if it.frozen {
				r -= it.main + outer(it)
			} else {
				r -= it.base + outer(it)
			}
		}
		return r
	}
	initial := remaining()
	for range len(ln) + 1 {
		var sumF, sumScaled float64
		open := false
		for _, it := range ln {
			if !it.frozen {
				open = true
				sumF += factor(it)
				sumScaled += it.b.st.Shrink * it.base
			}
		}
		if !open {
			break
		}
		free := remaining()
		if sumF < 1 {
			if v := initial * sumF; math.Abs(v) < math.Abs(free) {
				free = v
			}
		}
		violation := 0.0
		for _, it := range ln {
			if it.frozen {
				continue
			}
			it.target = it.base
			switch {
			case free == 0:
			case grow:
				it.target += free * (it.b.st.Grow / sumF)
			case sumScaled > 0:
				it.target += free * it.b.st.Shrink * it.base / sumScaled
			}
			it.main = max(0, clampF(it.target, it.minMain, it.maxMain))
			violation += it.main - it.target
		}
		for _, it := range ln {
			if it.frozen {
				continue
			}
			switch {
			case math.Abs(violation) < 1e-9:
				it.frozen = true
			case violation > 0:
				it.frozen = it.main > it.target+1e-9
			default:
				it.frozen = it.main < it.target-1e-9
			}
		}
	}
}

// flexItemLayout lays out a flex item at content width w. h is a forced
// content height or -1, definite when hDef: else percentages of heights
// inside do not resolve against it. With ignoreH, the height property
// does not count either, for the height of the content.
func (l *layouter) flexItemLayout(k, c *Box, w, h float64, hDef, ignoreH bool) {
	if k.fr != nil {
		l.frameLayout(k, w, h, c.w, c.lineRoom())
		if h >= 0 {
			k.h = h
		}
		return
	}
	// An item is laid out several times, and so are the items inside it:
	// the same layout as the last one only moves back to the origin.
	key := flexKey{w, h, c.w, c.cssHeight, hDef, ignoreH, true}
	last := k.flexLast
	if last == key || last.ok && h >= 0 && last.w == w && last.cw == c.w && math.Abs(h-k.h) < 0.01 && !pctHeightsInside(k) {
		// Also a height that the last layout came to, when nothing inside
		// depends on it.
		shift(k, k.m[3]+k.b[3]+k.p[3]-k.x, k.m[0]+k.b[0]+k.p[0]-k.y)
		if h >= 0 {
			k.h = h
		}
		return
	}
	k.flexLast = flexKey{}
	defer func() { k.flexLast = key }()
	unplaceFloats(k) // from an earlier layout of the item
	k.w = max(0, w)
	k.x = k.m[3] + k.b[3] + k.p[3]
	k.y = k.m[0] + k.b[0] + k.p[0]
	cssH, pctH := h, h
	switch {
	case ignoreH || h >= 0 && !hDef:
		pctH = -1
	case h < 0:
		cssH = k.definiteHeight(c.cssHeight)
		pctH = cssH
	}
	if h < 0 && cssH < 0 && k.st.ContainSize&2 != 0 && k.kind != kReplaced && k.kind != kTable && k.kind != kInline {
		// Size containment: the height of the content is that of
		// contain-intrinsic-size.
		cssH = max(0, k.st.CISH)
		if !ignoreH {
			cssH = k.clampH(cssH, c.cssHeight)
		}
		pctH = cssH
	}
	k.lines = nil
	k.spanRects, k.spanSt, k.atomRects = nil, nil, nil
	switch k.kind {
	case kReplaced:
		l.replacedSize(k, c.w, c.cssHeight)
		k.w = max(0, w)
		if r := k.aspectRatio(); r > 0 && k.definiteHeight(c.cssHeight) < 0 {
			k.h = k.clampH(k.ratioConv(k.w, false), c.cssHeight)
		}
	case kFlex:
		l.layoutFlexPct(k, cssH, pctH)
	case kGrid:
		l.layoutGrid(k, cssH)
	case kTable:
		// A table takes the sizes flex layout gives it, as its width and
		// height, and these are not minimums to it on top of that.
		saved := k.st
		cp := *saved
		cp.BoxSizing = "content-box"
		cp.Width, cp.MinWidth, cp.MaxWidth = css.Px(k.w), css.Auto, css.Auto
		switch {
		case h >= 0:
			cp.Height, cp.MinHeight, cp.MaxHeight = css.Px(h), css.Auto, css.Auto
		case ignoreH:
			cp.Height, cp.MinHeight, cp.MaxHeight = css.Auto, css.Auto, css.Auto
		}
		k.st = &cp
		defer func() { k.st = saved }()
		w := k.w
		done := false
		if saved.Width.Auto {
			// An auto width that comes out right lets the table lay out
			// its columns as it would in that room.
			cp.Width = css.Auto
			l.layoutTable(k, 0, w+k.mbpH(), c.w)
			done = math.Abs(k.w-w) < 0.01
			cp.Width = css.Px(w)
		}
		if !done {
			l.layoutTable(k, 0, w+k.mbpH(), c.w)
		}
		k.y = k.m[0] + k.b[0] + k.p[0]
		l.tableRows(k)
		if caps := k.capTop + k.capBottom; h >= 0 && caps > 0 {
			// The height of a table is that of its grid, without the
			// captions.
			cp.Height = css.Px(max(0, h-caps))
			l.layoutTable(k, 0, w+k.mbpH(), c.w)
			k.y = k.m[0] + k.b[0] + k.p[0]
			l.tableRows(k)
		}
	default:
		k.floatList = &floats{}
		mc := margins{}
		k.ratioGrow = false
		if h < 0 && !ignoreH && pctH < 0 && c.kind == kGrid {
			// A grid item of auto height takes it from its aspect ratio,
			// as a block does; a flex container sizes its items itself.
			if rh := k.ratioHeight(c.cssHeight); rh >= 0 {
				pctH, k.ratioGrow = rh, k.ratioGrows()
			}
		}
		l.layoutChildren(k, pctH, &mc, k.floatList, false)
	}
	if h >= 0 && k.kind != kTable { // a table grows to fit its content
		k.h = h
	}
}

// flexCrossLayout lays out a flex item with a given content width (row:
// main size) or, when w is -1, at its own width. h is a forced content
// height or -1.
func (l *layouter) flexCrossLayout(k *Box, c *Box, row bool, w, h float64) {
	if k.fr != nil {
		l.frameLayout(k, w, h, c.w, c.cssHeight)
		return
	}
	l.resolveEdges(k, c.w)
	switch {
	case w >= 0:
		k.w = w
	case !k.st.Width.Auto:
		k.w = k.clampW(k.contentWidth(k.st.Width, c.w), c.w)
	case row:
		_, mx := l.intrinsic(k)
		k.w = k.clampW(mx-k.bpH(), c.w)
	default:
		// In a column, items stretch to the container's width by default.
		align := k.st.AlignSelf
		if align == "auto" || align == "" {
			align = c.st.AlignItems
		}
		align = stripSafe(align)
		if align == "stretch" || align == "normal" || align == "" {
			k.w = k.clampW(c.w-k.mbpH(), c.w)
		} else {
			mn, mx := l.intrinsic(k)
			k.w = k.clampW(min(max(mn, c.w-k.m[1]-k.m[3]), mx)-k.bpH(), c.w)
		}
	}
	k.w = max(0, k.w)
	k.x = k.m[3] + k.b[3] + k.p[3]
	k.y = k.m[0] + k.b[0] + k.p[0]
	cssH := h
	if cssH < 0 {
		ch := c.cssHeight
		if !row {
			ch = -1
		}
		cssH = k.definiteHeight(ch)
	}
	k.lines = nil
	k.spanRects, k.spanSt, k.atomRects = nil, nil, nil
	switch k.kind {
	case kReplaced:
		l.replacedSize(k, c.w, c.cssHeight)
		if w >= 0 {
			k.w = w
		}
		if h >= 0 {
			k.h = h
		}
	case kFlex:
		l.layoutFlex(k, cssH)
	case kGrid:
		l.layoutGrid(k, cssH)
	case kTable:
		l.layoutTable(k, 0, k.w+k.mbpH(), c.w)
		k.y = k.m[0] + k.b[0] + k.p[0]
		l.tableRows(k)
	default:
		k.floatList = &floats{}
		mc := margins{}
		l.layoutChildren(k, cssH, &mc, k.floatList, false)
	}
	if h >= 0 {
		k.h = h
	}
}
