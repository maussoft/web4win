package engine

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

type flexItem struct {
	b              *Box
	basis, main    float64 // content-box main size
	minMain        float64
	maxMain        float64
	cross          float64 // margin-box cross size after layout
	autoMS, autoME bool    // auto margins on the main axis
}

// layoutFlex lays out a flex container whose x, y and w are set. cssH is
// its definite content height or -1.
func (l *layouter) layoutFlex(c *Box, cssH float64) {
	st := c.st
	row := st.FlexDir == "row" || st.FlexDir == "row-reverse" || st.FlexDir == ""
	reverse := strings.HasSuffix(st.FlexDir, "-reverse")
	wrap := st.FlexWrap == "wrap" || st.FlexWrap == "wrap-reverse"
	c.cssHeight = cssH
	c.clearBaseline()
	var items []*flexItem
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
	if reverse {
		for i, j := 0, len(kids)-1; i < j; i, j = i+1, j-1 {
			kids[i], kids[j] = kids[j], kids[i]
		}
	}
	mainSize := c.w
	if !row {
		mainSize = cssH
	}
	gapMain, gapCross := st.ColGap.Resolve(c.w), st.RowGap.Resolve(max(cssH, 0))
	if !row {
		gapMain, gapCross = gapCross, gapMain
	}
	for _, k := range kids {
		l.resolveEdges(k, c.w)
		it := &flexItem{b: k, maxMain: math.Inf(1)}
		ks := k.st
		if row {
			it.autoMS, it.autoME = ks.Margin[3].Auto, ks.Margin[1].Auto
		} else {
			it.autoMS, it.autoME = ks.Margin[0].Auto, ks.Margin[2].Auto
		}
		// The flex base size.
		basis := ks.Basis
		if basis.Auto {
			if row {
				basis = ks.Width
			} else {
				basis = ks.Height
			}
		}
		if basis.IsPct() && mainSize < 0 {
			basis = css.Auto
		}
		mn, mx := l.intrinsic(k)
		if row {
			if !basis.Auto {
				it.basis = k.contentWidth(basis, c.w)
			} else {
				it.basis = mx - k.bpH()
			}
			it.minMain = 0
			if ks.MinWidth.Auto && ks.Overflow == "visible" {
				it.minMain = min(mn-k.bpH(), it.basis)
				if !ks.Width.Auto && !ks.Width.IsPct() {
					it.minMain = min(it.minMain, k.contentWidth(ks.Width, c.w))
				}
			} else if !ks.MinWidth.Auto {
				it.minMain = k.contentWidth(ks.MinWidth, c.w)
			}
			if !ks.MaxWidth.Auto {
				it.maxMain = k.contentWidth(ks.MaxWidth, c.w)
			}
		} else {
			if !basis.Auto {
				it.basis = k.contentHeight(basis, mainSize)
			} else {
				// The content height at the width the item will get.
				l.flexCrossLayout(k, c, row, -1, -1)
				it.basis = k.h
			}
			if !ks.MinHeight.Auto {
				it.minMain = k.contentHeight(ks.MinHeight, max(mainSize, 0))
			}
			if !ks.MaxHeight.Auto && (!ks.MaxHeight.IsPct() || mainSize >= 0) {
				it.maxMain = k.contentHeight(ks.MaxHeight, mainSize)
			}
		}
		it.basis = max(0, it.basis)
		items = append(items, it)
	}
	outer := func(it *flexItem) float64 {
		k := it.b
		if row {
			return k.m[1] + k.m[3] + k.bpH()
		}
		return k.m[0] + k.m[2] + k.bpV()
	}
	// Lines.
	var lines [][]*flexItem
	if wrap && mainSize >= 0 {
		var cur []*flexItem
		used := 0.0
		for _, it := range items {
			w := clampF(it.basis, it.minMain, it.maxMain) + outer(it)
			if len(cur) > 0 && used+gapMain+w > mainSize+0.01 {
				lines = append(lines, cur)
				cur, used = nil, 0
			}
			if len(cur) > 0 {
				used += gapMain
			}
			cur = append(cur, it)
			used += w
		}
		if len(cur) > 0 {
			lines = append(lines, cur)
		}
	} else if len(items) > 0 {
		lines = [][]*flexItem{items}
	}
	// Resolve the flexible lengths of each line.
	for _, ln := range lines {
		space := mainSize
		if space < 0 {
			// A column without a definite height: items keep their size.
			for _, it := range ln {
				it.main = clampF(it.basis, it.minMain, it.maxMain)
			}
			continue
		}
		l.resolveFlexible(ln, space, gapMain, outer)
	}
	// Cross sizes: lay out each item at its main size.
	crossPos := 0.0
	if row {
		crossPos = c.y
	} else {
		crossPos = c.x
	}
	var lineCross []float64
	for _, ln := range lines {
		lc := 0.0
		for _, it := range ln {
			k := it.b
			if row {
				l.flexCrossLayout(k, c, row, it.main, -1)
				it.cross = k.h + k.bpV() + k.m[0] + k.m[2]
			} else {
				l.flexCrossLayout(k, c, row, -1, it.main)
				it.cross = k.w + k.bpH() + k.m[1] + k.m[3]
			}
			lc = max(lc, it.cross)
		}
		lineCross = append(lineCross, lc)
	}
	// A single line in a container with a definite cross size fills it.
	crossSize := cssH
	if !row {
		crossSize = c.w
	}
	if len(lines) == 1 && crossSize >= 0 {
		lineCross[0] = crossSize
	}
	totalCross := 0.0
	for i, lc := range lineCross {
		if i > 0 {
			totalCross += gapCross
		}
		totalCross += lc
	}
	// align-content for several lines.
	if len(lines) > 1 && crossSize > totalCross {
		free := crossSize - totalCross
		switch st.AlignContent {
		case "center":
			crossPos += free / 2
		case "flex-end", "end":
			crossPos += free
		case "space-between":
			gapCross += free / float64(len(lines)-1)
		case "space-around":
			gapCross += free / float64(len(lines))
			crossPos += free / float64(len(lines)) / 2
		case "stretch", "normal", "":
			for i := range lineCross {
				lineCross[i] += free / float64(len(lines))
			}
		}
	}
	// Place the items.
	for li, ln := range lines {
		lc := lineCross[li]
		used := 0.0
		autos := 0
		for i, it := range ln {
			used += it.main + outer(it)
			if i > 0 {
				used += gapMain
			}
			if it.autoMS {
				autos++
			}
			if it.autoME {
				autos++
			}
		}
		free := 0.0
		if mainSize >= 0 {
			free = mainSize - used
		}
		pos := c.x
		if !row {
			pos = c.y
		}
		gap := gapMain
		if free > 0 && autos > 0 {
			per := free / float64(autos)
			for _, it := range ln {
				k := it.b
				if it.autoMS {
					if row {
						k.m[3] += per
					} else {
						k.m[0] += per
					}
				}
				if it.autoME {
					if row {
						k.m[1] += per
					} else {
						k.m[2] += per
					}
				}
			}
			free = 0
		}
		justify := st.Justify
		if reverse {
			switch justify {
			case "flex-start", "start", "normal", "":
				justify = "flex-end"
			case "flex-end", "end":
				justify = "flex-start"
			}
		}
		if free > 0 {
			n := float64(len(ln))
			switch justify {
			case "center":
				pos += free / 2
			case "flex-end", "end", "right":
				pos += free
			case "space-between":
				if len(ln) > 1 {
					gap += free / (n - 1)
				} else if justify == "space-between" {
				}
			case "space-around":
				gap += free / n
				pos += free / n / 2
			case "space-evenly":
				gap += free / (n + 1)
				pos += free / (n + 1)
			}
		} else if free < 0 && (justify == "center") {
			pos += free / 2
		}
		for _, it := range ln {
			k := it.b
			align := k.st.AlignSelf
			if align == "auto" || align == "" || align == "normal" {
				align = st.AlignItems
			}
			if wrap && st.FlexWrap == "wrap-reverse" {
				// not supported: treated as wrap
			}
			// Stretch.
			if (align == "stretch" || align == "normal" || align == "") && it.cross < lc {
				if row && k.st.Height.Auto {
					target := lc - k.m[0] - k.m[2] - k.bpV()
					target = k.clampH(target, cssH)
					if target > k.h {
						k.h = target
					}
					it.cross = k.h + k.bpV() + k.m[0] + k.m[2]
				} else if !row && k.st.Width.Auto {
					target := lc - k.m[1] - k.m[3] - k.bpH()
					target = k.clampW(target, c.w)
					if math.Abs(target-k.w) > 0.01 {
						l.flexCrossLayout(k, c, row, target, it.main)
					}
					it.cross = k.w + k.bpH() + k.m[1] + k.m[3]
				}
			}
			cross := crossPos
			switch align {
			case "center":
				cross += (lc - it.cross) / 2
			case "flex-end", "end", "self-end":
				cross += lc - it.cross
			}
			mb := k.marginBox()
			if row {
				shift(k, pos-mb.X, cross-mb.Y)
				pos += mb.W + gap
			} else {
				shift(k, cross-mb.X, pos-mb.Y)
				pos += mb.H + gap
			}
			dx, dy := relativeOffset(k.st, c.w, cssH, c.st.Direction == "rtl")
			shift(k, dx, dy)
			if !c.hasBase && k.hasBase {
				c.baseline, c.hasBase = k.baseline, true
				c.lastBase = k.lastBase
			}
		}
		crossPos += lc + gapCross
	}
	// The container's height.
	if cssH >= 0 {
		c.h = cssH
	} else if row {
		c.h = max(0, totalCross)
		if len(lines) > 1 {
			c.h = crossPos - gapCross - c.y
		}
	} else {
		h := 0.0
		for _, it := range items {
			h = max(h, it.b.marginBox().Bottom()-c.y)
		}
		c.h = h
	}
	c.h = c.clampH(c.h, c.parentHeight())
}

func clampF(v, lo, hi float64) float64 { return max(lo, min(v, hi)) }

// resolveFlexible distributes the free space of a line by flex-grow or
// flex-shrink, respecting min and max sizes.
func (l *layouter) resolveFlexible(ln []*flexItem, space, gap float64, outer func(*flexItem) float64) {
	sum := gap * float64(len(ln)-1)
	for _, it := range ln {
		sum += it.basis + outer(it)
	}
	grow := sum < space
	frozen := make([]bool, len(ln))
	for i, it := range ln {
		it.main = it.basis
		f := it.b.st.Grow
		if !grow {
			f = it.b.st.Shrink
		}
		if f == 0 {
			frozen[i] = true
			it.main = clampF(it.basis, it.minMain, it.maxMain)
		}
	}
	for range 10 {
		used := gap * float64(len(ln)-1)
		var factors float64
		for i, it := range ln {
			if frozen[i] {
				used += it.main + outer(it)
			} else {
				used += it.basis + outer(it)
				if grow {
					factors += it.b.st.Grow
				} else {
					factors += it.b.st.Shrink * it.basis
				}
			}
		}
		free := space - used
		if factors == 0 {
			break
		}
		if grow && factors < 1 {
			free *= factors
		}
		violation := 0.0
		for i, it := range ln {
			if frozen[i] {
				continue
			}
			var target float64
			if grow {
				target = it.basis + free*it.b.st.Grow/factors
			} else {
				target = it.basis + free*it.b.st.Shrink*it.basis/factors
			}
			c := clampF(target, it.minMain, it.maxMain)
			violation += c - target
			it.main = c
		}
		done := true
		for i, it := range ln {
			if frozen[i] {
				continue
			}
			if violation > 0 && it.main == it.minMain || violation < 0 && it.main == it.maxMain || violation == 0 {
				frozen[i] = true
			} else {
				done = false
			}
		}
		if violation == 0 || done {
			break
		}
	}
	for _, it := range ln {
		it.main = max(0, it.main)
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
