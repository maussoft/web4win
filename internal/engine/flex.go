package engine

import (
	"math"
	"slices"
	"sort"
	"strconv"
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

// flexLine is a line of flex items.
type flexLine struct {
	items          []*flexItem
	cross          float64
	pos            float64 // the cross offset from the cross-start edge
	maxAsc, maxDsc float64 // of the items aligned by their first and last baselines
	strut          float64 // the largest cross size of a collapsed item in it
	firstDsc       float64 // below the first baselines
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
	if a == "auto" || a == "" {
		a = c.st.AlignItems
	}
	switch a = stripSafe(a); a {
	case "normal", "", "stretch":
		return "stretch"
	case "first baseline", "baseline":
		return "baseline"
	case "last baseline":
		return a
	case "start", "self-start":
		if ax.wrapRev {
			return "flex-end"
		}
		return "flex-start"
	case "end", "self-end":
		if ax.wrapRev {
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
	if b.st.AspectRatio > 0 {
		return b.st.AspectRatio
	}
	if b.kind == kReplaced && b.intrW > 0 && b.intrH > 0 && !b.noRatio {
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
	st := c.st
	if cssH < 0 && st.AspectRatio > 0 && st.Height.Auto {
		// The height follows from the width through aspect-ratio.
		h := c.w / st.AspectRatio
		if st.BoxSizing == "border-box" {
			h = (c.w+c.bpH())/st.AspectRatio - c.bpV()
		}
		cssH = c.clampH(max(0, h), c.parentHeight())
		pctH = cssH
	}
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
		mainSize = c.clampH(mainSize, c.parentHeight())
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
				h = k.clampH(it.main/r, c.cssHeight)
			}
			l.flexItemLayout(k, c, it.main, h, true, false)
		} else {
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
		ln.maxAsc, ln.maxDsc, ln.firstDsc = firstAsc, lastDsc, firstDsc
		ln.cross = max(other, firstAsc+firstDsc, lastAsc+lastDsc)
		if !ax.wrap {
			if innerCross >= 0 {
				ln.cross = innerCross
			} else if row {
				ln.cross = c.clampH(ln.cross, c.parentHeight())
			}
		}
	}

	if anyCollapsed && struts == nil {
		// Lay out again, with the collapsed items as struts as wide as
		// their lines.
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
		innerCross = c.clampH(total, c.parentHeight())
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
	if !row && (justify == "left" || justify == "right") {
		justify = "start" // left and right are in the inline axis
	}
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
	for _, ln := range lines {
		// The cross axis.
		lineStart := ln.pos
		if ax.crossRev {
			lineStart = innerCross - ln.pos - ln.cross
		}
		for _, it := range ln.items {
			k := it.b
			ks := k.st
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
			p += size + gap
			mb := k.marginBox()
			if row {
				shift(k, m-mb.X, it.crossPos-mb.Y)
			} else {
				shift(k, it.crossPos-mb.X, m-mb.Y)
			}
			dx, dy := relativeOffset(k.st, c.w, cssH, st.Direction == "rtl")
			shift(k, dx, dy)
		}
	}

	// The baseline of the container: that of the items of the first line
	// aligned by their baselines, else of its first item.
	if len(items) > 0 {
		// Of the line that comes first in the block direction.
		fl := lines[0]
		if row && ax.wrapRev {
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
			c.baseline = bb.Bottom()
		}
		c.hasBase = true
		c.lastBase = c.baseline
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
	justify := stripSafe(st.Justify)
	if !ax.row && (justify == "left" || justify == "right") {
		justify = "start"
	}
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
	cb := l.containingBlock(b)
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
	it.safe = strings.HasPrefix(k.st.AlignSelf, "safe ") || (k.st.AlignSelf == "auto" || k.st.AlignSelf == "") && strings.HasPrefix(c.st.AlignItems, "safe ")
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
			if k.kind == kReplaced && k.fillW {
				// Without a natural width it fills the room.
				mn, mx = avail, avail
			}
			cross = k.clampW(min(max(mn, avail), mx)-k.bpH(), c.w)
		}
		it.crossW = cross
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
			contentMain = cross * ratio
		case row:
			contentMain = cmx - k.bpH()
		case ratio > 0:
			contentMain = cross / ratio
		default:
			l.flexItemLayout(k, c, cross, -1, false, true)
			contentMain = k.h
			if k.kind == kBlock || k.kind == kFlex {
				contentMain = k.contentH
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
	if basis.Auto && basis.Px != -1 { // auto, not content
		basis = mainProp
	}
	if basis.IsPct() && pctMain < 0 {
		basis = css.Auto
	}
	it.defBasis = !basis.Auto
	switch {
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
		}
		if !ks.MinWidth.Auto {
			it.minMain = k.contentWidth(ks.MinWidth, c.w)
		}
	} else {
		minProp = ks.MinHeight
		if !ks.MaxHeight.Auto && (!ks.MaxHeight.IsPct() || pctMain >= 0) {
			it.maxMain = k.contentHeight(ks.MaxHeight, pctMain)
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
		case minProp.Pct == 2:
			it.minMain = max(0, cmx-k.bpH())
		default:
			it.minMain = max(0, cmn-k.bpH())
		}
	case minProp.Auto && (ks.Overflow == "visible" || ks.Overflow == "clip"):
		// The automatic minimum size: the content size suggestion, or the
		// specified size suggestion when that is smaller.
		var s float64
		switch {
		case row && ratio > 0 && it.defCross && k.kind == kReplaced:
			s = cross * ratio
		case row:
			s = cmn - k.bpH()
		default:
			s = content()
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
	gap := st.ColGap.Px * float64(len(kids)-1)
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
		_, cmx := l.contentIntrinsic(k)
		m := k.m[1] + k.m[3]
		bp := k.bpH()
		it := item{minC: kn + m, maxC: kx + m, outer: m + bp, grow: ks.Grow, maxM: math.Inf(1)}
		minLargest = max(minLargest, it.minC)
		basis := ks.Basis
		if basis.Auto && basis.Px != -1 {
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
				w := max(cross*r, cmx-bp)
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
			// The automatic minimum size, from the min-content
			// contribution, which is 0 for an image that a percentage
			// can make smaller.
			s := min(kn-bp, it.maxM)
			if !ks.Width.Auto && !ks.Width.IsPct() {
				s = min(s, k.contentWidth(ks.Width, 0))
			}
			it.minM = max(0, s)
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
		mn = size(func(it item) float64 { return it.minC })
	}
	return mn, mx
}

// flexColumnIntrinsic returns the min-content and max-content widths of
// the content box of a column flex container that wraps: under a
// max-content constraint, its lines are side by side.
func (l *layouter) flexColumnIntrinsic(b *Box, kids []*Box) (float64, float64) {
	st := b.st
	limit := math.Inf(1)
	switch {
	case !st.Height.Auto && !st.Height.IsPct():
		limit = b.contentHeight(st.Height, 0)
	case !st.MaxHeight.Auto && !st.MaxHeight.IsPct():
		limit = b.contentHeight(st.MaxHeight, 0)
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
		if basis.Auto && basis.Px != -1 {
			basis = ks.Height
		}
		if !basis.Auto && !basis.IsPct() {
			h = k.contentHeight(basis, 0)
		} else {
			k.flexLast = flexKey{}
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
	if st.Width.Auto && st.MinWidth.Auto && st.MaxWidth.Auto {
		return l.intrinsic(b)
	}
	saved, mn0, mx0, done := b.st, b.minW, b.maxW, b.intrDone
	cp := *st
	cp.Width, cp.MinWidth, cp.MaxWidth = css.Auto, css.Auto, css.Auto
	b.st, b.intrDone = &cp, false
	mn, mx := l.intrinsic(b)
	b.st, b.minW, b.maxW, b.intrDone = saved, mn0, mx0, done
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
		it.ascent = mb.H - k.m[2]
		it.descent = k.m[2]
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
				it.target += free * it.b.st.Grow / sumF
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
	k.lines = nil
	k.spanRects = nil
	switch k.kind {
	case kReplaced:
		l.replacedSize(k, c.w, c.cssHeight)
		k.w = max(0, w)
		if r := k.aspectRatio(); r > 0 && k.definiteHeight(c.cssHeight) < 0 {
			k.h = k.clampH(k.w/r, c.cssHeight)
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
			cp.Height = css.Auto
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
		l.layoutChildren(k, pctH, &mc, k.floatList, false)
	}
	if h >= 0 {
		k.h = h
	}
}

// flexCrossLayout lays out a flex item with a given content width (row:
// main size) or, when w is -1, at its own width. h is a forced content
// height or -1.
func (l *layouter) flexCrossLayout(k *Box, c *Box, row bool, w, h float64) {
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
	k.spanRects = nil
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

// ---- grid ----

// gridTracks returns the widths of the columns of a grid container with
// content width w.
func (l *layouter) gridTracks(c *Box, w float64) []float64 {
	spec := strings.TrimSpace(c.st.GridCols)
	if spec == "" || spec == "none" {
		return []float64{w}
	}
	gap := c.st.ColGap.Resolve(w)
	type track struct {
		px, fr float64
		auto   bool
		minPx  float64
	}
	var tracks []track
	var parse func(f []string)
	u := c.st.units()
	one := func(x string) track {
		lx := strings.ToLower(x)
		if strings.HasSuffix(lx, "fr") {
			n, _ := strconv.ParseFloat(strings.TrimSuffix(lx, "fr"), 64)
			return track{fr: n}
		}
		if name, args, ok := css.Func(lx); ok && name == "minmax" {
			parts := css.SplitTop(args, ',')
			if len(parts) == 2 {
				lo, hi := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
				t := track{}
				if lv, ok := css.ParseLength(lo, u); ok && !lv.Auto {
					t.minPx = lv.Resolve(w)
				}
				if strings.HasSuffix(hi, "fr") {
					t.fr, _ = strconv.ParseFloat(strings.TrimSuffix(hi, "fr"), 64)
				} else if hv, ok := css.ParseLength(hi, u); ok && !hv.Auto {
					t.px = hv.Resolve(w)
				} else {
					t.auto = true
				}
				return t
			}
		}
		if lv, ok := css.ParseLength(lx, u); ok && !lv.Auto {
			return track{px: lv.Resolve(w)}
		}
		return track{auto: true}
	}
	parse = func(f []string) {
		for _, x := range f {
			if strings.HasPrefix(x, "[") {
				continue
			}
			if name, args, ok := css.Func(x); ok && name == "repeat" {
				parts := css.SplitTop(args, ',')
				if len(parts) != 2 {
					continue
				}
				cnt := strings.TrimSpace(parts[0])
				inner := css.Fields(strings.TrimSpace(parts[1]))
				n, err := strconv.Atoi(cnt)
				if err != nil {
					// auto-fill / auto-fit: as many as fit.
					var minSize float64
					for _, y := range inner {
						t := one(y)
						minSize += max(t.minPx, t.px) + gap
					}
					if minSize <= gap {
						n = 1
					} else {
						n = max(1, int((w+gap)/minSize))
					}
				}
				for range min(n, 1000) {
					parse(inner)
				}
				continue
			}
			tracks = append(tracks, one(x))
		}
	}
	parse(css.Fields(spec))
	if len(tracks) == 0 {
		return []float64{w}
	}
	// An auto track is as wide as the widest content in it (max-content),
	// and shrinks towards its narrowest (min-content) when space is short.
	// Only items that span one column count.
	autoMin := make([]float64, len(tracks))
	autoMax := make([]float64, len(tracks))
	hasAuto := false
	for _, t := range tracks {
		hasAuto = hasAuto || t.auto
	}
	if hasAuto && w < 1e5 {
		col := 0
		for _, k := range c.kids {
			if k.outOfFlow() {
				continue
			}
			span := 1
			gc := strings.TrimSpace(k.st.GridColumn)
			switch {
			case strings.Contains(gc, "span"):
				f := strings.Fields(strings.ReplaceAll(gc, "/", " "))
				for i, x := range f {
					if x == "span" && i+1 < len(f) {
						span, _ = strconv.Atoi(f[i+1])
					}
				}
			case strings.HasSuffix(strings.ReplaceAll(gc, " ", ""), "/-1"):
				span = len(tracks)
			}
			span = max(1, min(span, len(tracks)))
			if col+span > len(tracks) {
				col = 0
			}
			if span == 1 && tracks[col].auto {
				kn, kx := l.intrinsic(k)
				m := 0.0
				for _, e := range []css.Length{k.st.Margin[1], k.st.Margin[3]} {
					if !e.Auto {
						m += e.Resolve(w)
					}
				}
				autoMin[col] = max(autoMin[col], kn+m)
				autoMax[col] = max(autoMax[col], kx+m)
			}
			col = (col + span) % len(tracks)
		}
	}
	base := func(i int) float64 {
		b := max(tracks[i].px, tracks[i].minPx)
		if tracks[i].auto && tracks[i].fr == 0 {
			b = max(b, autoMax[i])
		}
		return b
	}
	used := gap * float64(len(tracks)-1)
	var frs float64
	autos := 0
	for i, t := range tracks {
		used += base(i)
		frs += t.fr
		if t.auto && t.fr == 0 {
			autos++
		}
	}
	out := make([]float64, len(tracks))
	for i := range tracks {
		out[i] = base(i)
	}
	if used > w {
		// Too wide: shrink the auto tracks towards their min-content.
		var room float64
		for i, t := range tracks {
			if t.auto && t.fr == 0 {
				room += out[i] - max(t.minPx, autoMin[i])
			}
		}
		if room > 0 {
			k := min(1, (used-w)/room)
			for i, t := range tracks {
				if t.auto && t.fr == 0 {
					out[i] -= (out[i] - max(t.minPx, autoMin[i])) * k
				}
			}
			used -= room * k
		}
	}
	free := max(0, w-used)
	for i, t := range tracks {
		switch {
		case t.fr > 0 && frs > 0:
			out[i] = max(out[i], t.minPx+free*t.fr/frs)
		case t.auto && frs == 0 && autos > 0:
			out[i] += free / float64(autos)
		}
	}
	return out
}

// layoutGrid places the children of a grid container in its columns, row
// by row.
func (l *layouter) layoutGrid(c *Box, cssH float64) {
	c.cssHeight = cssH
	c.clearBaseline()
	cols := l.gridTracks(c, c.w)
	gapX := c.st.ColGap.Resolve(c.w)
	gapY := c.st.RowGap.Resolve(max(cssH, 0))
	colX := make([]float64, len(cols)+1)
	colX[0] = c.x
	for i, w := range cols {
		colX[i+1] = colX[i] + w + gapX
	}
	var kids []*Box
	for _, k := range c.kids {
		k.parent = c
		if k.outOfFlow() {
			k.staticX, k.staticY = c.x, c.y
			l.abs = append(l.abs, k)
			continue
		}
		kids = append(kids, k)
	}
	sort.SliceStable(kids, func(i, j int) bool { return kids[i].st.Order < kids[j].st.Order })
	// Items are placed row by row. An item with grid-row: span n takes its
	// columns in the next n-1 rows as well; busy counts, per column, the
	// rows it is still taken, including the current one.
	type tall struct {
		k    *Box
		y    float64
		left int // rows left, including the current one
	}
	var talls []*tall
	busy := make([]int, len(cols))
	y := c.y
	col := 0
	var rowItems []*Box
	rowH := 0.0
	stretch := func(k *Box, h float64) {
		align := k.st.AlignSelf
		if align == "auto" || align == "" {
			align = c.st.AlignItems
		}
		align = stripSafe(align)
		mb := k.marginBox()
		if (align == "stretch" || align == "normal" || align == "") && k.st.Height.Auto && mb.H < h {
			k.h += h - mb.H
		} else if align == "center" {
			shift(k, 0, (h-mb.H)/2)
		} else if align == "end" || align == "flex-end" {
			shift(k, 0, h-mb.H)
		}
	}
	flush := func() {
		for _, t := range talls {
			if t.left == 1 {
				rowH = max(rowH, t.k.marginBox().H-(y-t.y))
			}
		}
		for _, k := range rowItems {
			stretch(k, rowH)
		}
		rest := talls[:0]
		for _, t := range talls {
			if t.left--; t.left == 0 {
				stretch(t.k, y+rowH-t.y)
			} else {
				rest = append(rest, t)
			}
		}
		if len(rowItems) > 0 || len(talls) > 0 {
			y += rowH + gapY
		}
		talls = rest
		for i := range busy {
			busy[i] = max(0, busy[i]-1)
		}
		rowItems, rowH, col = nil, 0, 0
	}
	spanOf := func(v string) int {
		f := strings.Fields(strings.ReplaceAll(v, "/", " "))
		for i, x := range f {
			if x == "span" && i+1 < len(f) {
				n, _ := strconv.Atoi(f[i+1])
				return n
			}
		}
		return 1
	}
	// free reports whether span columns from col on are not taken.
	free := func(col, span int) bool {
		if col+span > len(cols) {
			return false
		}
		for i := col; i < col+span; i++ {
			if busy[i] > 0 {
				return false
			}
		}
		return true
	}
	for _, k := range kids {
		span := 1
		gc := strings.TrimSpace(k.st.GridColumn)
		switch {
		case strings.Contains(gc, "span"):
			span = spanOf(gc)
		case strings.HasSuffix(strings.ReplaceAll(gc, " ", ""), "/-1"):
			span = len(cols)
		}
		span = max(1, min(span, len(cols)))
		rows := 1
		if strings.Contains(k.st.GridRow, "span") {
			rows = max(1, min(spanOf(k.st.GridRow), 1000))
		}
		for tries := 0; !free(col, span); {
			if col+span < len(cols) {
				col++
				continue
			}
			// No room left in this row. A row that stays empty is skipped
			// as long as tall items above take its columns; give up after
			// that, rather than loop.
			if len(rowItems) == 0 && len(talls) == 0 {
				if tries++; tries > 1 {
					break
				}
			}
			flush()
		}
		w := colX[col+span] - colX[col] - gapX
		// The containing block of a grid item is its grid area, so its
		// percentages (width:100% on an image) refer to the area's width.
		cw := c.w
		c.w = w
		l.resolveEdges(k, c.w)
		l.flexCrossLayout(k, c, true, -1, -1)
		if k.st.Width.Auto {
			l.flexCrossLayout(k, c, true, max(0, w-k.mbpH()), -1)
		}
		c.w = cw
		mb := k.marginBox()
		shift(k, colX[col]-mb.X, y-mb.Y)
		if rows > 1 {
			talls = append(talls, &tall{k: k, y: y, left: rows})
			for i := col; i < col+span; i++ {
				busy[i] = rows
			}
		} else {
			rowH = max(rowH, mb.H)
			rowItems = append(rowItems, k)
		}
		if !c.hasBase && k.hasBase {
			c.baseline, c.hasBase, c.lastBase = k.baseline, true, k.lastBase
		}
		col += span
	}
	for len(rowItems) > 0 || len(talls) > 0 {
		flush()
	}
	h := y - c.y
	if len(kids) > 0 {
		h -= gapY
	}
	if cssH >= 0 {
		h = cssH
	}
	c.h = c.clampH(max(0, h), c.parentHeight())
}
