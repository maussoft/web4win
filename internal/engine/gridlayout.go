package engine

import (
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// ---- contributions ----

// colContribs finds the contributions of the items to the columns.
func (g *gridLayout) colContribs() {
	for _, it := range g.sizing[0] {
		if it.hollow {
			it.minC[0], it.maxC[0] = it.extra(0), it.extra(0)
			continue
		}
		if it.src != nil {
			it.own.itemColContrib(it.src)
			it.minC[0], it.maxC[0] = it.outer(0, it.src.minC[0]), it.outer(0, it.src.maxC[0])
			g.proxyBase(it, 0)
			continue
		}
		g.itemColContrib(it)
	}
	g.addShims(0)
}

// itemColContrib finds what an item of this grid contributes to its
// columns.
func (g *gridLayout) itemColContrib(it *gridItem) {
	// Rows of a fixed size give the item a height to resolve
	// percentages against (§11.1).
	ah := g.ax[1].gaps(it.lo[1], it.hi[1])
	for _, t := range g.span(it, 1) {
		if t.def.max.kind != tLen || t.def.max.len.IsPct() {
			ah = -1
			break
		}
		ah += t.def.max.len.Resolve(0)
	}
	if ah >= 0 && dependsOnHeight(it.b) {
		g.withAreaHeight(it, ah, func() { g.colContrib(it) })
		return
	}
	g.colContrib(it)
}

// colContrib finds what an item contributes to its columns.
func (g *gridLayout) colContrib(it *gridItem) {
	{
		k := it.b
		mn, mx := g.l.intrinsic(k)
		switch w := k.st.Width; {
		case w.Auto && w.Px == -1 && w.Pct == 2:
			mn = mx // width: max-content
		case w.Auto && w.Px == -1 && w.Pct == 1:
			mx = mn
		}
		if mw := k.st.MinWidth; mw.Auto && mw.Px == -1 && mw.Pct == 2 {
			mn = mx // min-width: max-content
		}
		// A scroll container with an aspect ratio contributes its content
		// (css-sizing-4: its size from the ratio is not a minimum).
		scroll := k.st.Overflow != "visible" && k.st.Overflow != "clip"
		if w := ratioWidth(k, k.definiteHeight(-1)); w >= 0 && k.kind != kReplaced {
			if scroll {
				mn, _ = g.l.intrinsicWith(k, func(st *Style) {
					st.Width, st.Height, st.MinHeight, st.MaxHeight = css.Auto, css.Auto, css.Auto, css.Auto
				})
				mn = max(mn, k.bpH())
			} else {
				mn, mx = w+k.bpH(), w+k.bpH()
			}
		}
		m := gridMargin(k.st.Margin[1]) + gridMargin(k.st.Margin[3])
		it.minC[0], it.maxC[0] = mn+m, mx+m
		g.setBaselines(it)
		g.measureBaselines(it, Rect{W: mx + m})
	}
}

// dependsOnHeight tells that the width of a grid item can depend on its
// height: through percentages inside it, its aspect ratio, or as its lines
// are vertical.
func dependsOnHeight(k *Box) bool {
	return orthogonalItem(k) || k.kind != kReplaced && pctHeightsInside(k) || k.aspectRatio() > 0 && k.st.Width.Auto && k.st.Width.Px != -1
}

// ratioWidth returns the content width that the aspect ratio of a box
// with an auto width gives it at content height h, or -1.
func ratioWidth(k *Box, h float64) float64 {
	r := k.aspectRatio()
	// A percentage width is auto for the contributions to the tracks.
	if r <= 0 || h < 0 || !k.st.Width.Auto && !k.st.Width.IsPct() || k.st.Width.Px == -1 {
		return -1
	}
	if k.st.BoxSizing == "border-box" && k.kind != kReplaced {
		return k.clampW(max(0, (h+k.bpV())*r-k.bpH()), -1)
	}
	return k.clampW(h*r, -1)
}

// recontrib finds again what the items whose content depends on their
// height contribute to the columns, now that the rows are known. It
// tells whether that changed.
func (g *gridLayout) recontrib() bool {
	changed := false
	was := make([][2]float64, len(g.sizing[0]))
	for i, it := range g.sizing[0] {
		was[i] = [2]float64{it.minC[0], it.maxC[0]}
		it.minC[0] -= it.colShim
		it.maxC[0] -= it.colShim
		if it.hollow || !dependsOnHeight(it.b) {
			continue
		}
		own, src := g, it
		if it.src != nil {
			// An item of a subgrid, whose rows were sized with it.
			own, src = it.own.c.gridLast, it.src
			if own == nil || own.ax[1] == nil || !orthogonalItem(it.b) {
				continue
			}
		}
		own.withAreaHeight(src, own.areaSize(src, 1), func() {
			own.colContrib(src)
		})
		if it.src != nil {
			it.minC[0], it.maxC[0] = it.outer(0, src.minC[0]), it.outer(0, src.maxC[0])
			g.proxyBase(it, 0)
		}
	}
	g.addShims(0)
	for i, it := range g.sizing[0] {
		if math.Abs(was[i][0]-it.minC[0]) > 0.01 || math.Abs(was[i][1]-it.maxC[0]) > 0.01 {
			changed = true
		}
	}
	return changed
}

// orthogonalItem tells that the lines of a grid item run across those of
// its grid.
func orthogonalItem(k *Box) bool {
	return k.fr != nil && k.fr.orth() && k.kind != kReplaced
}

// withAreaHeight runs f with the height of an item fixed at what its area
// of height ah gives it, when that is definite, for the sizes inside it.
func (g *gridLayout) withAreaHeight(it *gridItem, ah float64, f func()) {
	k := it.b
	st := k.st
	als, _ := g.selfAlign(k, 1)
	hc := -1.0
	switch {
	case !st.Height.Auto && st.Height.IsPct():
		hc = k.contentHeight(st.Height, ah)
	case st.Height.Auto && st.Height.Px != -1 && als == "stretch" && !st.Margin[0].Auto && !st.Margin[2].Auto:
		hc = ah - k.bpV() - gridMargin(st.Margin[0]) - gridMargin(st.Margin[2])
	}
	if fr := k.fr; fr != nil && fr.orth() {
		// Its lines run in the area.
		fr.areaH, fr.fillH = ah, 0
		if hc >= 0 && k.sg == nil {
			fr.fillH = k.clampH(hc, ah)
		}
		clearIntrinsic(k)
		f()
		fr.areaH, fr.fillH = 0, 0
		clearIntrinsic(k)
		return
	}
	if hc < 0 {
		f()
		return
	}
	hc = k.clampH(hc, ah)
	if st.BoxSizing == "border-box" {
		hc += k.bpV()
	}
	cp := *st
	cp.Height = css.Px(hc)
	k.st = &cp
	clearIntrinsic(k)
	f()
	k.st = st
	clearIntrinsic(k)
}

// clearIntrinsic forgets the intrinsic widths of a box and the boxes in
// it.
func clearIntrinsic(b *Box) {
	b.intrDone = false
	for _, k := range b.kids {
		clearIntrinsic(k)
	}
}

// areaSize returns the size of the area of an item in an axis.
func (g *gridLayout) areaSize(it *gridItem, axis int) float64 {
	s := g.ax[axis].gaps(it.lo[axis], it.hi[axis])
	for _, t := range g.span(it, axis) {
		s += t.base
	}
	return max(0, s)
}

// rowContribs lays out the items in their columns, to find what they
// contribute to the rows, and lines up the baselines in each row.
func (g *gridLayout) rowContribs() {
	for _, it := range g.sizing[1] {
		if it.hollow {
			it.minC[1], it.maxC[1] = it.extra(1), it.extra(1)
			continue
		}
		if it.src != nil {
			// An item of a subgrid, laid out in its columns.
			src := it.src
			it.own.layoutItem(src, it.own.areaSize(src, 0), -1)
			mb := src.b.marginBox()
			it.minC[1], it.maxC[1] = it.outer(1, it.own.minHeightContrib(src)), it.outer(1, mb.H)
			it.own.measureBaselines(src, mb)
			g.proxyBase(it, 1)
			continue
		}
		g.layoutItem(it, g.areaSize(it, 0), -1)
		mb := it.b.marginBox()
		it.minC[1], it.maxC[1] = g.minHeightContrib(it), mb.H
		g.measureBaselines(it, mb)
	}
	g.addShims(1)
}

// minHeightContrib returns the min-content contribution of a laid out item
// to the rows: its height, but for an item whose lines run in that axis the
// size that its content can be broken to.
func (g *gridLayout) minHeightContrib(it *gridItem) float64 {
	k := it.b
	h := k.marginBox().H
	if !orthogonalItem(k) || !k.st.Height.Auto || k.st.Height.Px == -1 || k.sg != nil {
		return h
	}
	geo := k.geo()
	mn, _ := g.l.orthInline(k)
	k.setGeo(geo)
	mn = k.clampH(max(0, mn-k.bpV()), -1) + k.bpV() + gridMargin(k.st.Margin[0]) + gridMargin(k.st.Margin[2])
	return min(h, mn)
}

// ---- alignment ----

// selfAlign returns the alignment of an item in an axis, as one of
// stretch, start, end, center, left, right, baseline or last baseline,
// and whether it is safe.
func (g *gridLayout) selfAlign(k *Box, axis int) (string, bool) {
	if k.sg != nil && k.sg.axes[axis] {
		return "stretch", false // a subgrid fills its area in its subgridded axes
	}
	la := logical(g.c, axis)
	v := k.st.Grid.JustifySelf
	if la == 1 {
		v = k.st.AlignSelf
	}
	if v == "" || v == "auto" {
		v = g.c.st.Grid.JustifyItems
		if la == 1 {
			v = g.c.st.AlignItems
		}
	}
	safe := strings.HasPrefix(v, "safe ")
	v = strings.TrimPrefix(strings.TrimPrefix(v, "safe "), "unsafe ")
	switch v {
	case "", "normal", "legacy", "auto":
		// Replaced elements and boxes with an aspect ratio keep their
		// size; form controls stretch, as they have no ratio.
		if k.kind == kReplaced && (k.ctl == CtlNone || k.img != nil) || k.aspectRatio() > 0 {
			return "start", safe
		}
		return "stretch", safe
	case "stretch", "center":
		return v, safe
	case "left", "right":
		// In vertical lines, the sides that they have their left and right
		// on.
		switch {
		case axis == 1 && la == 1:
			return "start", safe
		case axis == 1 && g.c.st.WritingMode == "sideways-lr" && v == "left":
			return "right", safe
		case axis == 1 && g.c.st.WritingMode == "sideways-lr":
			return "left", safe
		}
		return v, safe
	case "start", "flex-start", "self-start":
		if v == "self-start" {
			if own, cont := selfStart(k, g.c, la == 0); own != cont {
				return "end", safe
			}
		}
		return "start", safe
	case "end", "flex-end", "self-end":
		if v == "self-end" {
			if own, cont := selfStart(k, g.c, la == 0); own != cont {
				return "start", safe
			}
		}
		return "end", safe
	case "baseline", "first baseline":
		// An item whose height depends on its row does not take part
		// (§11.5 step 1): it falls back to start.
		if axis == 0 && k.st.Width.IsPct() || axis == 1 && k.st.Height.IsPct() {
			return "start", safe
		}
		return "baseline", safe
	case "last baseline":
		if axis == 0 && k.st.Width.IsPct() || axis == 1 && k.st.Height.IsPct() {
			return "end", safe
		}
		return "last baseline", safe
	case "anchor-center":
		return "center", safe
	}
	return "start", safe
}

// normalAlign tells that an item has normal alignment in an axis.
func (g *gridLayout) normalAlign(k *Box, axis int) bool {
	if k.sg != nil && k.sg.axes[axis] {
		return false
	}
	v, c := k.st.Grid.JustifySelf, g.c.st.Grid.JustifyItems
	if logical(g.c, axis) == 1 {
		v, c = k.st.AlignSelf, g.c.st.AlignItems
	}
	if v == "" || v == "auto" {
		v = c
	}
	switch strings.TrimPrefix(strings.TrimPrefix(v, "safe "), "unsafe ") {
	case "", "normal", "legacy", "auto":
		return true
	}
	return false
}

// layoutItem lays out an item in a grid area of width aw and height ah,
// or -1 when that is not known yet, at the origin.
func (g *gridLayout) layoutItem(it *gridItem, aw, ah float64) {
	l, c, k := g.l, g.c, it.b
	cw, ch := c.w, c.cssHeight
	c.w, c.cssHeight = aw, ah
	defer func() { c.w, c.cssHeight = cw, ch }()
	g.setBaselines(it)
	if k.sg != nil {
		// A subgrid takes its tracks from this layout.
		k.sg.pg, k.sg.pit = g, it
		forgetFlexLayouts(k)
	}
	w, h := g.itemSize(it, aw, ah)
	w += it.grow[0]
	if it.grow[1] > 0 {
		h = it.b.h + it.grow[1]
	}
	l.flexItemLayout(k, c, max(0, w), h, true, false)
}

// itemWidth returns the content width of an item in an area of width
// aw and height ah (or -1).
func (g *gridLayout) itemWidth(it *gridItem, aw, ah float64) float64 {
	c := g.c
	cw, ch := c.w, c.cssHeight
	c.w, c.cssHeight = aw, ah
	defer func() { c.w, c.cssHeight = cw, ch }()
	w, _ := g.itemSize(it, aw, ah)
	return w
}

// itemSize returns the content width of an item in an area of width aw
// and height ah (or -1), and its content height when the area sets it,
// or else -1.
func (g *gridLayout) itemSize(it *gridItem, aw, ah float64) (float64, float64) {
	l, k := g.l, it.b
	st := k.st
	jus, _ := g.selfAlign(k, 0)
	als, _ := g.selfAlign(k, 1)
	if sg := k.sg; sg != nil {
		// A subgrid is stretched in its subgridded axes, whatever its
		// size properties.
		l.resolveEdges(k, aw)
		w, h := -1.0, -1.0
		if sg.axes[0] {
			w = aw - k.mbpH()
		}
		if sg.axes[1] && ah >= 0 {
			h = ah - k.m[0] - k.m[2] - k.bpV()
		}
		if w >= 0 && (h >= 0 || !sg.axes[1]) {
			if h < 0 && als == "stretch" && ah >= 0 && st.Height.Auto && st.Height.Px != -1 && !st.Margin[0].Auto && !st.Margin[2].Auto {
				h = k.clampH(ah-k.m[0]-k.m[2]-k.bpV(), ah)
			}
			return w, h
		}
		if h >= 0 {
			cp := *st
			cp.Height = css.Px(h)
			cp.MinHeight, cp.MaxHeight = css.Px(0), css.Auto
			cp.BoxSizing = "content-box"
			k.st = &cp
			defer func() { k.st = st }()
			w, _ := g.plainSize(it, aw, ah, jus, als)
			return w, h
		}
	}
	return g.plainSize(it, aw, ah, jus, als)
}

// plainSize is itemSize for an item that is not subgridded.
func (g *gridLayout) plainSize(it *gridItem, aw, ah float64, jus, als string) (float64, float64) {
	l, k := g.l, it.b
	st := k.st
	var mn, mx float64
	if k.kind != kReplaced && st.Width.Auto {
		mn, mx = l.intrinsic(k)
	}
	l.resolveEdges(k, aw)
	stretchH := ah >= 0 && als == "stretch" && st.Height.Auto && st.Height.Px != -1 && !st.Margin[0].Auto && !st.Margin[2].Auto
	stretchW := jus == "stretch" && st.Width.Auto && st.Width.Px != -1 && !st.Margin[1].Auto && !st.Margin[3].Auto
	h := -1.0
	if stretchH {
		h = k.clampH(ah-k.m[0]-k.m[2]-k.bpV(), ah)
	}
	// A box with an aspect ratio and normal alignment is sized as a block
	// is (§6.6): it fills the width of its area, unless a height that is
	// known gives it its width through the ratio.
	fillW := k.kind != kReplaced && k.aspectRatio() > 0 && g.normalAlign(k, 0) &&
		st.Width.Auto && st.Width.Px != -1 && !st.Margin[1].Auto && !st.Margin[3].Auto &&
		h < 0 && k.definiteHeight(ah) < 0
	var w float64
	switch {
	case k.kind == kReplaced:
		l.replacedSize(k, aw, ah)
		w = k.w
		r := k.aspectRatio()
		switch {
		case stretchW:
			w = k.clampW(aw-k.mbpH(), aw)
			if h < 0 && r > 0 && st.Height.Auto {
				h = k.clampH(w/r, ah)
			}
		case h >= 0 && r > 0 && st.Width.Auto:
			w = k.clampW(h*r, aw)
		}
	case !st.Width.Auto:
		w = k.clampW(k.contentWidth(st.Width, aw), aw)
	case fillW:
		w = k.clampW(k.transferW(aw-k.mbpH(), ah), aw)
	case !stretchW && ratioWidth(k, max(h, k.definiteHeight(ah))) >= 0:
		w = ratioWidth(k, max(h, k.definiteHeight(ah)))
	case stretchW:
		w = k.clampW(aw-k.mbpH(), aw)
	case st.Width.Px == -1 && st.Width.Pct == 2:
		w = k.clampW(mx-k.bpH(), aw)
	case st.Width.Px == -1 && st.Width.Pct == 1:
		w = k.clampW(mn-k.bpH(), aw)
	default:
		w = k.clampW(min(max(mn, aw-k.m[1]-k.m[3]), mx)-k.bpH(), aw)
	}
	if mw := st.MinWidth; mw.Auto && mw.Px == -1 && k.kind != kReplaced {
		// min-width: min-content or max-content.
		mn, mx := l.intrinsic(k)
		l.resolveEdges(k, aw)
		if mw.Pct == 2 {
			mn = mx
		}
		w = max(w, mn-k.bpH())
	}
	return w, h
}

// placeItem moves a laid out item to its area at x, y (page coordinates)
// of width aw and height ah, aligned in it.
func (g *gridLayout) placeItem(it *gridItem, x, y, aw, ah float64) {
	k := it.b
	st := k.st
	mb := k.marginBox()
	offset := func(free float64, align string, safe, autoA, autoB bool, axis int) float64 {
		switch {
		case autoA && autoB:
			return max(0, free) / 2
		case autoA:
			return max(0, free)
		case autoB:
			return 0
		}
		if free < 0 && safe {
			if g.rev(axis) {
				return free
			}
			return 0
		}
		if b := it.base[axis]; b.kind != noBase && !b.byContent {
			// At the edge where its baseline-sharing group is.
			if b.high {
				return free
			}
			return 0
		}
		return alignOffset(free, align, g.rev(axis))
	}
	jus, safeJ := g.selfAlign(k, 0)
	als, safeA := g.selfAlign(k, 1)
	dx := offset(aw-mb.W, jus, safeJ, st.Margin[3].Auto, st.Margin[1].Auto, 0)
	dy := offset(ah-mb.H, als, safeA, st.Margin[0].Auto, st.Margin[2].Auto, 1)
	shift(k, x+dx-mb.X, y+dy-mb.Y)
}

// alignOffset returns the offset of a box in free room by an alignment
// from selfAlign, where rev reverses the start and end.
func alignOffset(free float64, align string, rev bool) float64 {
	switch align {
	case "center":
		return free / 2
	case "end", "last baseline":
		if rev {
			return 0
		}
		return free
	case "right":
		return free
	case "left":
		return 0
	}
	if rev {
		return free
	}
	return 0
}

// ---- the container ----

// gridKids returns the grid items of a container in order-modified
// document order. With abs, it hands the absolutely positioned children
// to their layout.
func (l *layouter) gridKids(c *Box, abs bool) []*Box {
	var kids []*Box
	for _, k := range c.kids {
		if k.outOfFlow() {
			if abs {
				k.parent = c
				k.staticX, k.staticY = c.x, c.y
				k.staticTop, k.staticRTL, k.staticFlex = nil, false, c
				l.abs = append(l.abs, k)
			}
			continue
		}
		k.parent = c
		kids = append(kids, k)
	}
	sort.SliceStable(kids, func(i, j int) bool { return kids[i].st.Order < kids[j].st.Order })
	return kids
}

// intrPctBase returns what the percentages of the width of c are of
// while its intrinsic sizes are measured: its containing block when
// intrinsicAt knows it, else -1.
func (l *layouter) intrPctBase(c *Box) float64 {
	if l.intrAt == c && l.intrAtW > 0 {
		return l.intrAtW
	}
	return -1
}

// gridIntrinsic returns the min-content and max-content widths of the
// content box of a grid container.
func (l *layouter) gridIntrinsic(c *Box) (float64, float64) {
	var kids []*Box
	if c.st.ContainSize&1 == 0 {
		// With size containment it is sized as if it were empty, its
		// explicit tracks and gaps still counting.
		kids = l.gridKids(c, false)
	}
	g := l.newGridLayout(c, kids, -1, -1)
	g.colContribs()
	if slices.ContainsFunc(g.sizing[0], func(it *gridItem) bool { return orthogonalItem(it.b) }) {
		// What these contribute depends on the rows, which are sized in
		// the columns that they have for now (§12.1).
		g.sizeTracks(0, -1, sizeMaxContent, -1, -1)
		g.position(0, g.ax[0].total())
		g.prepareSubgrids()
		g.rowContribs()
		g.sizeRows(c.definiteHeight(c.parentHeight()), -1, c.parentHeight())
		g.recontrib()
	}
	g.sizeTracks(0, -1, sizeMinContent, -1, -1)
	mn := g.ax[0].total()
	minW, maxW := -1.0, -1.0
	st := c.st
	cbW := l.intrPctBase(c)
	if !st.MaxWidth.Auto && (!st.MaxWidth.IsPct() || cbW > 0) {
		maxW = c.contentWidth(st.MaxWidth, max(cbW, 0))
	}
	if !st.MinWidth.Auto && (!st.MinWidth.IsPct() || cbW > 0) {
		minW = c.contentWidth(st.MinWidth, max(cbW, 0))
	}
	g.sizeTracks(0, -1, sizeMaxContent, minW, maxW)
	return mn, g.ax[0].total()
}

// layoutGrid lays out a grid container whose x, y and w are set. cssH is
// its definite content height or -1.
func (l *layouter) layoutGrid(c *Box, cssH float64) {
	defer dropBaseline(c)
	st := c.st
	if cssH >= 0 && (st.MinHeight.Content() || st.MaxHeight.Content()) {
		// min-height or max-height of min-content or max-content: the
		// height of the content is that of an auto height.
		l.layoutGrid(c, -1)
		cssH = c.kwClampH(cssH, c.h)
	}
	arH := -1.0 // the height from aspect-ratio, as a minimum
	if cssH < 0 && st.AspectRatio > 0 && st.Height.Auto {
		h := c.w / st.AspectRatio
		if st.BoxSizing == "border-box" {
			h = (c.w+c.bpH())/st.AspectRatio - c.bpV()
		}
		h = c.clampH(max(0, h), c.parentHeight())
		if st.MinHeight.Auto && (st.Overflow == "visible" || st.Overflow == "clip") {
			// The content can make it taller: min-height: auto.
			arH = h
		} else {
			cssH = h
		}
	}
	c.cssHeight = cssH
	c.clearBaseline()
	kids := l.gridKids(c, true)
	g := l.newGridLayout(c, kids, c.w, cssH)
	subCols, subRows := g.subgridded(0), g.subgridded(1)
	sizeCols := func() {
		if subCols {
			g.deriveTracks(0)
			return
		}
		g.sizeTracks(0, c.w, sizeDefinite, -1, -1)
		g.position(0, c.w)
	}
	ph := c.parentHeight()
	sizeRows := func() float64 {
		if subRows {
			g.deriveTracks(1)
			if cssH >= 0 {
				return cssH
			}
			return g.ax[1].total()
		}
		g.prepareSubgrids()
		g.rowContribs()
		return g.sizeRows(cssH, arH, ph)
	}
	if !subCols {
		g.colContribs()
	}
	sizeCols()
	h := sizeRows()
	if !subCols && g.recontrib() {
		// Sizes inside the items depend on the heights of their rows: the
		// columns are sized again with what they contribute now (§12.1).
		if !subRows {
			g.ax[1].gap = max(0, g.gapLen(1).Resolve(max(cssH, 0)))
		}
		sizeCols()
		h = sizeRows()
	}
	if !subRows {
		g.position(1, h)
	}
	// Lay out the items in their areas.
	rtl := st.Direction == "rtl"
	area := func(it *gridItem) (x0, y0, x1, y1 float64) {
		x0, x1 = g.edges(0, it.lo[0], it.hi[0])
		y0, y1 = g.edges(1, it.lo[1], it.hi[1])
		return x0, y0, max(x1, x0), max(y1, y0) // the tracks of a subgrid can be negative
	}
	for _, it := range g.items {
		x0, y0, x1, y1 := area(it)
		g.layoutItem(it, x1-x0, y1-y0)
		g.measureBaselines(it, it.b.marginBox())
	}
	shims := g.finalShims([2]bool{subCols, subRows})
	for _, it := range g.items {
		// The room that lines up its content makes an item larger.
		x0, y0, x1, y1 := area(it)
		g.growContent(it, shims[it], x1-x0, y1-y0)
	}
	for _, it := range g.items {
		x0, y0, x1, y1 := area(it)
		px, py := c.x+x0, c.y+y0
		if g.rev(0) {
			px = c.x + c.w - x1
		}
		if g.rev(1) {
			py = c.y + h - y1
		}
		g.placeItem(it, px, py, x1-x0, y1-y0)
	}
	for it, sh := range shims {
		it.shimBy(0, sh[0])
		it.shimBy(1, sh[1])
	}
	for _, it := range g.items {
		x0, x1 := g.edges(0, it.lo[0], it.hi[0])
		y0, y1 := g.edges(1, it.lo[1], it.hi[1])
		dx, dy := relativeOffset(it.b.st, x1-x0, y1-y0, rtl)
		shift(it.b, dx, dy)
	}
	g.containerBaselines()
	g.h = h
	for axis := range 2 {
		g.rowAxis[axis], g.revAxis[axis] = logical(c, axis) == 1, g.rev(axis)
	}
	c.gridLast = g
	c.h = h
}

// sizeRows sizes the rows for a definite content height cssH, or else
// from the content with a minimum height from aspect-ratio arH (or -1),
// and returns the content height.
func (g *gridLayout) sizeRows(cssH, arH, ph float64) float64 {
	c := g.c
	st := c.st
	h := cssH
	if h >= 0 {
		g.sizeTracks(1, h, sizeDefinite, -1, -1)
	} else {
		minH, maxH := -1.0, -1.0
		if !st.MaxHeight.Auto && (!st.MaxHeight.IsPct() || ph >= 0) {
			maxH = c.contentHeight(st.MaxHeight, ph)
		}
		if !st.MinHeight.Auto {
			minH = c.contentHeight(st.MinHeight, max(0, ph))
		}
		if arH >= 0 {
			minH = max(minH, arH)
		}
		g.sizeTracks(1, -1, sizeMaxContent, minH, maxH)
		h = c.clampH(g.ax[1].total(), ph)
		if arH >= 0 {
			h = max(h, arH)
		}
		again := g.gapLen(1).IsPct()
		for _, t := range g.ax[1].tracks {
			again = again || t.def.min.kind == tLen && t.def.min.len.IsPct() ||
				t.def.max.kind == tLen && t.def.max.len.IsPct() || t.def.max.kind == tFr
		}
		if again {
			// Sized again in the height that came out: percentages and
			// flexible tracks resolve against it.
			g.ax[1].gap = max(0, g.gapLen(1).Resolve(h))
			g.sizeTracks(1, h, sizeDefinite, -1, -1)
		} else if free := h - g.ax[1].total(); free > 0 && g.stretchContent(1) {
			// A min-height stretches the auto tracks.
			var autos []*gTrack
			for _, t := range g.ax[1].tracks {
				if t.maxK == tAuto && !t.collapsed {
					autos = append(autos, t)
				}
			}
			for _, t := range autos {
				t.base += free / float64(len(autos))
			}
		}
	}
	return h
}

// gapLen returns the gap between the tracks of a physical axis.
func (g *gridLayout) gapLen(axis int) css.Length {
	if logical(g.c, axis) == 1 {
		return g.c.st.RowGap
	}
	return g.c.st.ColGap
}

// position places the tracks of an axis in a content size, by
// justify-content or align-content.
func (g *gridLayout) position(axis int, size float64) {
	a := g.ax[axis]
	v := g.c.st.Justify
	if logical(g.c, axis) == 1 {
		v = g.c.st.AlignContent
	}
	safe := strings.HasPrefix(v, "safe ")
	v = stripSafe(v)
	n := 0
	for _, t := range a.tracks {
		if !t.collapsed {
			n++
		}
	}
	free := size - a.total()
	var start, between float64
	switch v {
	case "end", "flex-end":
		start = free
	case "center":
		start = free / 2
	case "left", "right":
		if axis == 0 && (v == "right") != g.rev(0) {
			start = free
		}
	case "space-between":
		if free > 0 && n > 1 {
			between = free / float64(n-1)
		}
	case "space-around":
		if free > 0 && n > 0 {
			between = free / float64(n)
			start = between / 2
		}
	case "space-evenly":
		if free > 0 && n > 0 {
			between = free / float64(n+1)
			start = between
		}
	}
	if free < 0 && safe {
		start = 0
	}
	p := start
	first := true
	for _, t := range a.tracks {
		if t.collapsed {
			t.pos = p
			continue
		}
		if !first {
			p += a.gap + between
		}
		first = false
		t.pos = p
		p += t.base
	}
}

// edges returns where the tracks from lo to hi start and end, from the
// start of the content box.
func (g *gridLayout) edges(axis, lo, hi int) (float64, float64) {
	a := g.ax[axis]
	n := len(a.tracks)
	if n == 0 {
		return 0, 0
	}
	var s, e float64
	if lo < n {
		s = a.tracks[lo].pos
	} else {
		s = a.tracks[n-1].pos + a.tracks[n-1].base
	}
	if hi > 0 {
		t := a.tracks[min(hi, n)-1]
		e = t.pos + t.base
	} else {
		e = a.tracks[0].pos
	}
	return s, e
}

// containerBaselines sets the baselines of the container from its items
// (§10.8 of css-grid-1).
func (g *gridLayout) containerBaselines() {
	c := g.c
	if len(g.items) == 0 {
		return
	}
	firstRow, lastRow := math.MaxInt, -1
	for _, it := range g.items {
		firstRow = min(firstRow, it.lo[1])
		lastRow = max(lastRow, it.hi[1])
	}
	pick := func(row int, first bool) *gridItem {
		var best *gridItem
		for _, it := range g.items {
			if first && it.lo[1] != row || !first && it.hi[1] != row {
				continue
			}
			if first && it.base[1].kind == firstBase || !first && it.base[1].kind == lastBase {
				return it
			}
			if best == nil || first && it.lo[0] < best.lo[0] || !first && it.lo[0] >= best.lo[0] {
				best = it
			}
		}
		return best
	}
	base := func(k *Box, first bool) float64 {
		if k.hasBase && k.kind != kReplaced {
			if first {
				return k.baseline
			}
			return k.lastBase
		}
		// A text field lines up the text it shows, on the dominant
		// baseline of the grid, and a box without a baseline its
		// synthesized one, as in a line (see Box.lineBase).
		if y, ok := g.l.fieldBaseline(k); ok {
			y -= c.alphaShift(g.l.font(k.st))
			if c.mirror {
				mb := k.marginBox()
				y = mb.Y + mb.Bottom() - y
			}
			return y
		}
		bb := k.borderBox()
		return bb.Y + c.synthBaseline(bb.H)
	}
	f, ls := pick(firstRow, true), pick(lastRow, false)
	c.baseline, c.lastBase, c.hasBase = base(f.b, true), base(ls.b, false), true
}

// absArea returns the containing block of an absolutely positioned box
// whose containing block the grid container is: its grid area (§9).
func (g *gridLayout) absArea(k *Box) Rect {
	c := g.c
	var r [2][2]float64
	for axis := range 2 {
		a := g.ax[axis]
		size, ps, pe := c.w, c.p[3], c.p[1]
		if axis == 1 {
			size, ps, pe = g.h, c.p[0], c.p[2]
		}
		rev := g.rev(axis)
		if rev {
			ps, pe = pe, ps
		}
		lo, hi := -ps, size+pe
		s, e := g.itemPos(k, axis)
		n := len(a.tracks)
		sl, el := 0, 0
		sAuto, eAuto := true, true
		if !s.auto && !s.span {
			sl, sAuto = a.lineOf(s, true)+a.offset, false
		}
		if !e.auto && !e.span {
			el, eAuto = a.lineOf(e, false)+a.offset, false
		}
		if s.span && !eAuto {
			sl, sAuto = a.spanFrom(el-a.offset, s, false)+a.offset, false
		}
		if e.span && !sAuto {
			el, eAuto = a.spanFrom(sl-a.offset, e, true)+a.offset, false
		}
		if !sAuto && !eAuto && sl > el {
			sl, el = el, sl
		}
		if !sAuto && !eAuto && sl == el {
			eAuto = true // the end line drops out
		}
		if !sAuto && (sl < 0 || sl > n) {
			sAuto = true
		}
		if !eAuto && (el < 0 || el > n) {
			eAuto = true
		}
		if !sAuto {
			lo, _ = g.edges(axis, sl, sl+1)
		}
		if !eAuto {
			_, hi = g.edges(axis, el, el)
		}
		hi = max(hi, lo)
		if rev {
			lo, hi = size-hi, size-lo
		}
		r[axis] = [2]float64{lo, hi}
	}
	return Rect{c.x + r[0][0], c.y + r[1][0], r[0][1] - r[0][0], r[1][1] - r[1][0]}
}

// gridStaticPos returns the static position of the margin box of an
// absolutely positioned child of a grid container, of outer width w or
// height h (-1 when not asked): aligned in the content box, or in its
// grid area when that is its containing block.
func (l *layouter) gridStaticPos(b *Box, w, h float64) (float64, float64) {
	c := b.staticFlex
	g := &gridLayout{l: l, c: c}
	pb := Rect{c.x, c.y, c.w, c.h}
	if r, cb := l.containingBlockOf(b); cb == c && c.gridLast != nil {
		// The grid area is the containing block: it aligns in that.
		pb = r
	}
	x, y := pb.X, pb.Y
	if w >= 0 {
		x += g.staticOffset(b, 0, pb.W-w)
	}
	if h >= 0 {
		y += g.staticOffset(b, 1, pb.H-h)
	}
	return x, y
}

// staticOffset returns the offset of an absolutely positioned child in the
// free room of its static position in an axis.
func (g *gridLayout) staticOffset(b *Box, axis int, free float64) float64 {
	al, safe := g.selfAlign(b, axis)
	if safe && free < 0 {
		al = "start"
	}
	return alignOffset(free, al, g.rev(axis))
}
