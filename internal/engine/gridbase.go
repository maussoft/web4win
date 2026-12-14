package engine

import "slices"

// Baseline alignment in grids, after §9 of CSS Box Alignment 3: the items
// aligned by their baselines in a row, or with justify-self in a column,
// line up with those of their baseline-sharing group. An item has its own
// baselines in its block axis, also in another writing mode than that of
// the grid, and synthesized ones across that.

// The baseline that an item is aligned by in an axis.
const (
	noBase = iota
	firstBase
	lastBase
)

// gridBase is the baseline alignment of a grid item in an axis.
type gridBase struct {
	kind      int     // noBase, firstBase or lastBase
	byContent bool    // aligned by its align-content: the shim moves its content, not the item
	high      bool    // the group is at the right or bottom edge of its tracks, not at the left or top
	dist      float64 // the baseline from that edge of the margin box
}

// blockAxis returns the axis of its grid that the block axis of the item k
// lies in, and whether the blocks in it run to the left or up.
func blockAxis(k *Box) (axis int, rev bool) {
	if k.fr == nil {
		return 1, false
	}
	switch physSide(k.fr.rel(), 0) {
	case 1:
		return 0, true
	case 2:
		return 1, true
	case 3:
		return 0, false
	}
	return 1, false
}

// frameKind returns the orientation of the frame that the items of the box
// c are in.
func (l *layouter) frameKind(c *Box) wmode {
	for ; c != nil; c = c.parent {
		if c.fr != nil {
			return c.fr.kind
		}
	}
	return l.pk
}

// setBaselines finds which baselines the item is aligned by in both axes.
func (g *gridLayout) setBaselines(it *gridItem) {
	k := it.b
	block, brev := blockAxis(k)
	for axis := range 2 {
		b := gridBase{}
		al, _ := g.selfAlign(k, axis)
		switch al {
		case "baseline":
			b.kind = firstBase
		case "last baseline":
			b.kind = lastBase
		default:
			// Baseline content-alignment: the item keeps its own alignment
			// and its content moves in it (CSS Box Alignment 3, 9.3). An
			// item whose size depends on its tracks does not take part.
			size := k.st.Height
			if axis == 0 {
				size = k.st.Width
			}
			if axis == block && k.kind == kBlock && k.ctl == CtlNone && k.sg == nil && !size.IsPct() {
				switch stripSafe(k.st.AlignContent) {
				case "baseline", "first baseline":
					b.kind, b.byContent = firstBase, true
				case "last baseline":
					b.kind, b.byContent = lastBase, true
				}
			}
		}
		if b.kind != noBase {
			// Across its block axis an item takes the direction of the
			// grid.
			rev := g.rev(axis)
			if axis == block {
				rev = brev
			}
			b.high = rev == (b.kind == firstBase)
		}
		it.base[axis] = b
	}
}

// measureBaselines finds the baselines of an item whose margin box is mb:
// as it was last laid out, but for its size.
func (g *gridLayout) measureBaselines(it *gridItem, mb Rect) {
	k := it.b
	block, brev := blockAxis(k)
	for axis := range 2 {
		b := &it.base[axis]
		if b.kind == noBase {
			continue
		}
		size, ms, me := mb.W, k.m[3], k.m[1]
		if axis == 1 {
			size, ms, me = mb.H, k.m[0], k.m[2]
		}
		inner := size - ms - me
		var at float64 // from the left or top edge of the border box
		first, last, ok := k.ownBaselines()
		switch {
		case axis != block || !ok || k.kind == kReplaced:
			at = g.synthBase(k, axis, inner)
		case b.kind == firstBase:
			at = first
		default:
			at = k.ownHeight() - last
		}
		if axis == block && ok && k.kind != kReplaced && brev {
			at = inner - at
		}
		b.dist = ms + at
		if b.high {
			b.dist = size - b.dist
		}
	}
}

// ownHeight returns the height of the border box of b in its own frame.
func (b *Box) ownHeight() float64 {
	if b.fr != nil {
		return b.fr.in.H
	}
	return b.h + b.bpV()
}

// ownBaselines returns the first baseline of b from the top of its border
// box in its own frame, and its last one from the bottom, if it has any.
func (b *Box) ownBaselines() (first, last float64, ok bool) {
	if f := b.fr; f != nil {
		return f.first, f.last, f.hasBase
	}
	bb := b.borderBox()
	return b.baseline - bb.Y, bb.Bottom() - b.lastBase, b.hasBase
}

// synthBase returns where the baseline synthesized from the border box of
// the item k is in an axis, from its left or top edge, where the box is of
// the given size: in the middle for vertical text, else at the side that is
// under its lines. Across its block axis, horizontal text is taken as
// vertical and the other way around.
func (g *gridLayout) synthBase(k *Box, axis int, size float64) float64 {
	low := 3
	if axis == 1 {
		low = 0
	}
	low = physSide(g.l.frameKind(g.c).linear(), low)
	under := 2
	if low == 1 || low == 3 {
		st := k.pst
		if st == nil {
			st = k.st
		}
		switch {
		case st.WritingMode == "sideways-lr":
			under = 1
		case st.WritingMode != "sideways-rl" && st.Upright&uprightSideways == 0:
			return size / 2
		default:
			under = 3
		}
	}
	if low == under {
		return 0
	}
	return size
}

// baselineShims finds, per baseline-sharing group in an axis, the room that
// lines up the baselines of the items, and passes it to set.
func (g *gridLayout) baselineShims(axis int, items []*gridItem, set func(*gridItem, float64)) {
	type group struct {
		line int
		high bool
	}
	of := func(it *gridItem) group {
		high := it.base[axis].high
		if high != g.rev(axis) {
			return group{it.hi[axis], high}
		}
		return group{it.lo[axis], high}
	}
	most := map[group]float64{}
	for _, it := range items {
		if b := it.base[axis]; b.kind != noBase {
			gr := of(it)
			m, ok := most[gr]
			if !ok || b.dist > m {
				most[gr] = b.dist
			}
		}
	}
	for _, it := range items {
		if b := it.base[axis]; b.kind != noBase {
			set(it, most[of(it)]-b.dist)
		}
	}
}

// shimBy moves an item aligned by its baselines in an axis, or its content
// when aligned by align-content, by shim away from the edge that its group
// is at.
func (it *gridItem) shimBy(axis int, shim float64) {
	b := it.base[axis]
	switch {
	case b.kind == noBase:
	case b.byContent:
		if b.kind == lastBase {
			shim = -shim
		}
		shiftContent(it.b, shim)
	default:
		if b.high {
			shim = -shim
		}
		if axis == 0 {
			shift(it.b, shim, 0)
		} else {
			shift(it.b, 0, shim)
		}
	}
}

// proxyBase gives a proxy the baseline of the item of a subgrid that it
// stands for, with its extra margins.
func (g *gridLayout) proxyBase(it *gridItem, axis int) {
	it.base[axis] = it.src.base[axis]
	if it.edge {
		it.base[axis] = gridBase{}
		return
	}
	end := 0
	if it.base[axis].high != g.rev(axis) {
		end = 1
	}
	it.base[axis].dist += it.ext[axis][end]
}

// addShims adds the room that lines up the baselines in an axis to what
// the items contribute to the tracks.
func (g *gridLayout) addShims(axis int) {
	if axis == 0 {
		for _, it := range g.sizing[0] {
			it.colShim = 0
		}
	}
	g.baselineShims(axis, g.sizing[axis], func(it *gridItem, shim float64) {
		if axis == 0 {
			it.colShim = shim
		}
		it.minC[axis] += shim
		it.maxC[axis] += shim
		if it.src != nil {
			// The subgrid lines it up the same, see layoutGrid.
			it.src.b.sgShim[axis] = shim
		}
	})
}

// finalShims returns the room that lines up the baselines of the laid out
// items in both axes, of which sub tells which are subgridded: there the
// items line up with those of the grid that sizes the tracks.
func (g *gridLayout) finalShims(sub [2]bool) map[*gridItem][2]float64 {
	out := map[*gridItem][2]float64{}
	for axis := range 2 {
		if sub[axis] {
			for _, it := range g.items {
				if it.base[axis].kind != noBase {
					s := out[it]
					s[axis] = it.b.sgShim[axis]
					out[it] = s
				}
			}
			continue
		}
		// With those of subgrids in its tracks, as they were measured.
		items := slices.Clip(g.items)
		for _, it := range g.sizing[axis] {
			if it.src != nil {
				items = append(items, it)
			}
		}
		g.baselineShims(axis, items, func(it *gridItem, shim float64) {
			if it.src == nil {
				s := out[it]
				s[axis] = shim
				out[it] = s
			}
		})
	}
	return out
}

// growContent lays out an item whose content is aligned by its baselines
// again, with the room for that added to its size in its block axis, when
// the content gives it that size. The area of the item is aw by ah.
func (g *gridLayout) growContent(it *gridItem, shim [2]float64, aw, ah float64) {
	for axis := range 2 {
		if !it.base[axis].byContent || shim[axis] < 0.01 {
			continue
		}
		size := it.b.st.Width
		if axis == 1 {
			size = it.b.st.Height
		}
		if al, _ := g.selfAlign(it.b, axis); al == "stretch" || !size.Auto {
			continue
		}
		it.grow[axis] = shim[axis]
		g.layoutItem(it, aw, ah)
		it.grow[axis] = 0
	}
}
