package engine

import (
	"math"
	"slices"
	"sort"

	"github.com/maussoft/web4win/internal/css"
)

// ---- the track sizing algorithm ----

func (t *gTrack) intrinsicMin() bool { return t.minK == tAuto || t.minK == tMinC || t.minK == tMaxC }
func (t *gTrack) intrinsicMax() bool {
	return t.maxK == tAuto || t.maxK == tMinC || t.maxK == tMaxC || t.maxK == tFit
}
func (t *gTrack) flexible() bool { return t.maxK == tFr }

// maxContentMax tells that the track has a max-content maximum: auto,
// max-content or fit-content().
func (t *gTrack) maxContentMax() bool { return t.maxK == tAuto || t.maxK == tMaxC || t.maxK == tFit }

// setup resolves the sizing functions of the tracks against the content
// size avail; with -1, percentages count as auto.
func (a *gridAxis) setup(avail float64) {
	for _, t := range a.tracks {
		t.fit, t.fr, t.infGrow = -1, 0, false
		conv := func(f trackFn) (int, float64) {
			switch f.kind {
			case tLen:
				if f.len.IsPct() && avail < 0 {
					return tAuto, 0
				}
				return tLen, max(0, f.len.Resolve(max(avail, 0)))
			case tFit:
				if f.len.IsPct() && avail < 0 {
					return tMaxC, 0
				}
				t.fit = max(0, f.len.Resolve(max(avail, 0)))
				return tFit, 0
			case tFr:
				t.fr = f.fr
			}
			return f.kind, 0
		}
		t.minK, t.minV = conv(t.def.min)
		t.maxK, t.maxV = conv(t.def.max)
		if t.collapsed {
			t.minK, t.maxK, t.minV, t.maxV, t.fr, t.fit = tLen, tLen, 0, 0, 0, -1
		}
	}
}

// gaps returns the room of the gaps between the tracks from lo to hi
// that are not collapsed.
func (a *gridAxis) gaps(lo, hi int) float64 {
	n := 0
	for _, t := range a.tracks[lo:hi] {
		if !t.collapsed {
			n++
		}
	}
	return a.gap * float64(max(0, n-1))
}

// total returns the size of the tracks with their gaps.
func (a *gridAxis) total() float64 {
	s := a.gaps(0, len(a.tracks))
	for _, t := range a.tracks {
		s += t.base
	}
	return s
}

// span returns the tracks of an item.
func (g *gridLayout) span(it *gridItem, axis int) []*gTrack {
	return g.ax[axis].tracks[it.lo[axis]:it.hi[axis]]
}

func (g *gridLayout) crossesFlex(it *gridItem, axis int) bool {
	for _, t := range g.span(it, axis) {
		if t.flexible() {
			return true
		}
	}
	return false
}

// fixedLimit returns the sum of the fixed maximums of the tracks of an
// item with their gaps, or -1 when they are not all fixed. With fit,
// the limits of fit-content() count as fixed.
func (g *gridLayout) fixedLimit(it *gridItem, axis int, fit bool) float64 {
	var s float64
	for _, t := range g.span(it, axis) {
		switch {
		case t.maxK == tLen:
			s += t.maxV
		case t.maxK == tFit && fit:
			s += t.fit
		default:
			return -1
		}
	}
	return s + g.ax[axis].gaps(it.lo[axis], it.hi[axis])
}

// contrib returns a contribution of an item to the size of its tracks.
func (g *gridLayout) contrib(it *gridItem, axis, kind int) float64 {
	switch kind {
	case cMinContent:
		return it.minC[axis]
	case cMaxContent:
		return it.maxC[axis]
	case cMinimum:
		return g.minimum(it, axis)
	}
	c := it.minC[axis]
	if kind == cLimitedMax {
		c = it.maxC[axis]
	}
	if limit := g.fixedLimit(it, axis, true); limit >= 0 {
		c = min(c, limit)
	}
	return max(c, g.minimum(it, axis))
}

// minimum returns the minimum contribution of an item: its outer size at
// its minimum size, which for min-width: auto is its automatic minimum
// size (§6.6).
func (g *gridLayout) minimum(it *gridItem, axis int) float64 {
	if it.hollow {
		return it.extra(axis)
	}
	k := it.b
	st := k.st
	minL := st.MinWidth
	bp := k.bpH()
	m := gridMargin(st.Margin[1]) + gridMargin(st.Margin[3])
	if axis == 1 {
		minL = st.MinHeight
		bp = k.bpV()
		m = gridMargin(st.Margin[0]) + gridMargin(st.Margin[2])
	}
	if minL.Auto && minL.Px == -1 {
		// min-width: min-content or max-content.
		if minL.Pct == 2 {
			return it.maxC[axis]
		}
		return it.minC[axis]
	}
	if !minL.Auto {
		v := minL.Resolve(0)
		if st.BoxSizing == "border-box" {
			return it.outer(axis, max(v, bp)+m)
		}
		return it.outer(axis, v+bp+m)
	}
	if st.Overflow != "visible" && st.Overflow != "clip" {
		return it.outer(axis, bp+m)
	}
	spans := g.span(it, axis)
	autoMin := false
	for _, t := range spans {
		autoMin = autoMin || t.minK == tAuto
		if len(spans) > 1 && t.flexible() {
			return it.outer(axis, bp+m)
		}
	}
	if !autoMin {
		return it.outer(axis, bp+m)
	}
	v := it.minC[axis]
	if limit := g.fixedLimit(it, axis, false); limit >= 0 {
		v = min(v, max(limit, it.outer(axis, bp+m)))
	}
	return v
}

// gridMargin is a margin for contributions: percentages and auto are 0.
func gridMargin(m css.Length) float64 {
	if m.Auto || m.IsPct() {
		return 0
	}
	return m.Px
}

// distribute increases the base sizes, or with growth the growth limits,
// of the tracks of items that are affected, to fit a contribution of the
// items (§11.5.1). beyond picks the tracks that grow past their limits.
// With flex, the space goes to flexible tracks by their flex factors.
func (g *gridLayout) distribute(axis int, items []*gridItem, growth bool, affected func(*gTrack) bool, kind int, beyond func(*gTrack) bool, flex bool) {
	a := g.ax[axis]
	planned := map[*gTrack]float64{}
	var order []*gTrack
	size := func(t *gTrack) float64 {
		if growth && !math.IsInf(t.grow, 1) {
			return t.grow
		}
		return t.base
	}
	for _, it := range items {
		var aff []*gTrack
		space := g.contrib(it, axis, kind) - a.gaps(it.lo[axis], it.hi[axis])
		for _, t := range g.span(it, axis) {
			space -= size(t)
			if affected(t) && !t.collapsed {
				aff = append(aff, t)
			}
		}
		if space <= 0 || len(aff) == 0 {
			continue
		}
		inc := make([]float64, len(aff))
		if flex {
			var sum float64
			for _, t := range aff {
				sum += t.fr
			}
			for i, t := range aff {
				switch {
				case sum >= 1:
					inc[i] = space * t.fr / sum
				case sum > 0:
					inc[i] = space*t.fr + space*(1-sum)/float64(len(aff))
				default:
					inc[i] = space / float64(len(aff))
				}
			}
		} else {
			limit := func(t *gTrack) float64 {
				if !growth {
					l := t.grow
					if t.fit >= 0 {
						l = min(l, max(t.fit, t.base))
					}
					return l
				}
				switch {
				case !math.IsInf(t.grow, 1) && !t.infGrow:
					return t.grow
				case t.fit >= 0:
					return max(t.fit, t.base)
				}
				return math.Inf(1)
			}
			head := make([]float64, len(aff))
			for i, t := range aff {
				head[i] = limit(t) - size(t)
			}
			space = spreadEqually(inc, head, space, nil)
			if space > 1e-9 {
				sel := make([]bool, len(aff))
				some := false
				for i, t := range aff {
					ok := beyond(t)
					if ok && t.maxK == tFit {
						// fit-content() is max-content up to its limit.
						ok = size(t)+inc[i] < t.fit-1e-9
					}
					sel[i] = ok
					some = some || ok
				}
				if !some {
					// A growth limit does not pass the limit of
					// fit-content().
					for i, t := range aff {
						sel[i] = !growth || t.maxK != tFit
					}
				}
				for i := range head {
					head[i] = math.Inf(1)
				}
				spreadEqually(inc, head, space, sel)
			}
		}
		for i, t := range aff {
			if _, ok := planned[t]; !ok {
				order = append(order, t)
			}
			planned[t] = max(planned[t], inc[i])
		}
	}
	for _, t := range order {
		p := planned[t]
		if growth {
			if math.IsInf(t.grow, 1) {
				t.grow = t.base + p
				t.infGrow = true
			} else {
				t.grow += p
			}
		} else {
			t.base += p
		}
	}
}

// spreadEqually adds space to inc equally, each up to its headroom, for
// the indexes in sel (all when nil), and returns the space left.
func spreadEqually(inc, head []float64, space float64, sel []bool) float64 {
	open := func(i int) bool { return (sel == nil || sel[i]) && head[i]-inc[i] > 1e-9 }
	for range len(inc) + 1 {
		n := 0
		least := math.Inf(1)
		for i := range inc {
			if open(i) {
				n++
				least = min(least, head[i]-inc[i])
			}
		}
		if n == 0 || space <= 1e-9 {
			break
		}
		share := space / float64(n)
		if share <= least {
			for i := range inc {
				if open(i) {
					inc[i] += share
				}
			}
			return 0
		}
		for i := range inc {
			if open(i) {
				inc[i] += least
			}
		}
		space -= least * float64(n)
	}
	return space
}

// sizeTracks runs the track sizing algorithm in an axis, for a content
// size avail (-1 when not definite) in a mode, with the minimum and
// maximum content size of the container (-1 for none).
func (g *gridLayout) sizeTracks(axis int, avail float64, mode int, minSize, maxSize float64) {
	a := g.ax[axis]
	a.setup(avail)
	inf := math.Inf(1)
	for _, t := range a.tracks {
		t.base, t.grow = 0, inf
		if t.minK == tLen {
			t.base = t.minV
		}
		if t.maxK == tLen {
			t.grow = max(t.maxV, t.base)
		}
	}
	// Items in a single track that is not flexible.
	acc := map[*gTrack]float64{}
	var spanning, flexItems []*gridItem
	for _, it := range g.sizing[axis] {
		if g.crossesFlex(it, axis) {
			flexItems = append(flexItems, it)
			continue
		}
		if it.hi[axis]-it.lo[axis] > 1 {
			spanning = append(spanning, it)
			continue
		}
		t := a.tracks[it.lo[axis]]
		switch t.minK {
		case tMinC:
			t.base = max(t.base, it.minC[axis])
		case tMaxC:
			t.base = max(t.base, it.maxC[axis])
		case tAuto:
			switch mode {
			case sizeMinContent:
				t.base = max(t.base, g.contrib(it, axis, cLimitedMin))
			case sizeMaxContent:
				t.base = max(t.base, g.contrib(it, axis, cLimitedMax))
			default:
				t.base = max(t.base, g.contrib(it, axis, cMinimum))
			}
		}
		switch t.maxK {
		case tMinC:
			acc[t] = max(acc[t], it.minC[axis])
		case tMaxC, tAuto, tFit:
			acc[t] = max(acc[t], it.maxC[axis])
		}
	}
	for _, t := range a.tracks {
		if v, ok := acc[t]; ok {
			if t.maxK == tFit {
				v = min(v, t.fit)
			}
			t.grow = v
		}
		t.grow = max(t.grow, t.base)
	}
	// Items that span more tracks, by the number of tracks.
	sort.SliceStable(spanning, func(i, j int) bool {
		return spanning[i].hi[axis]-spanning[i].lo[axis] < spanning[j].hi[axis]-spanning[j].lo[axis]
	})
	minKind := cMinimum
	if mode != sizeDefinite {
		minKind = cLimitedMin
	}
	intrinsicMax := func(t *gTrack) bool { return t.intrinsicMax() }
	maxContentMax := func(t *gTrack) bool { return t.maxContentMax() }
	contentMin := func(t *gTrack) bool { return t.minK == tMinC || t.minK == tMaxC }
	maxContentMin := func(t *gTrack) bool { return t.minK == tMaxC }
	// Under a max-content constraint, auto minimums take the limited
	// max-content contributions.
	underMax := func(t *gTrack) bool { return mode == sizeMaxContent && (t.minK == tAuto || t.minK == tMaxC) }
	intrinsicMin := func(t *gTrack) bool { return t.intrinsicMin() }
	for i := 0; i < len(spanning); {
		j := i
		n := spanning[i].hi[axis] - spanning[i].lo[axis]
		for j < len(spanning) && spanning[j].hi[axis]-spanning[j].lo[axis] == n {
			j++
		}
		group := spanning[i:j]
		g.distribute(axis, group, false, intrinsicMin, minKind, intrinsicMax, false)
		g.distribute(axis, group, false, contentMin, cMinContent, intrinsicMax, false)
		g.distribute(axis, group, false, underMax, cLimitedMax, maxContentMax, false)
		g.distribute(axis, group, false, maxContentMin, cMaxContent, maxContentMax, false)
		for _, t := range a.tracks {
			if !math.IsInf(t.grow, 1) && t.grow < t.base {
				t.grow = t.base
			}
			t.infGrow = false
		}
		g.distribute(axis, group, true, intrinsicMax, cMinContent, intrinsicMax, false)
		g.distribute(axis, group, true, maxContentMax, cMaxContent, maxContentMax, false)
		for _, t := range a.tracks {
			t.infGrow = false
		}
		i = j
	}
	// Items that cross flexible tracks grow those.
	if len(flexItems) > 0 {
		flexAnd := func(f func(*gTrack) bool) func(*gTrack) bool {
			return func(t *gTrack) bool { return t.flexible() && f(t) }
		}
		g.distribute(axis, flexItems, false, flexAnd(intrinsicMin), minKind, intrinsicMax, true)
		g.distribute(axis, flexItems, false, flexAnd(contentMin), cMinContent, intrinsicMax, true)
		g.distribute(axis, flexItems, false, flexAnd(underMax), cLimitedMax, maxContentMax, true)
		g.distribute(axis, flexItems, false, flexAnd(maxContentMin), cMaxContent, maxContentMax, true)
	}
	for _, t := range a.tracks {
		if math.IsInf(t.grow, 1) || t.grow < t.base {
			t.grow = t.base
		}
	}
	// Maximize the tracks.
	switch mode {
	case sizeMaxContent:
		for _, t := range a.tracks {
			t.base = t.grow
		}
	case sizeDefinite:
		if free := avail - a.total(); free > 0 {
			inc := make([]float64, len(a.tracks))
			head := make([]float64, len(a.tracks))
			for i, t := range a.tracks {
				head[i] = t.grow - t.base
			}
			spreadEqually(inc, head, free, nil)
			for i, t := range a.tracks {
				t.base += inc[i]
			}
		}
	}
	// Expand the flexible tracks.
	hasFlex := false
	for _, t := range a.tracks {
		hasFlex = hasFlex || t.flexible()
	}
	if hasFlex && mode != sizeMinContent {
		var fr float64
		if mode == sizeDefinite {
			fr = g.findFr(axis, 0, len(a.tracks), avail)
		} else {
			for _, t := range a.tracks {
				if t.flexible() {
					if t.fr > 1 {
						fr = max(fr, t.base/t.fr)
					} else {
						fr = max(fr, t.base)
					}
				}
			}
			for _, it := range flexItems {
				fr = max(fr, g.findFr(axis, it.lo[axis], it.hi[axis], it.maxC[axis]))
			}
			total := a.total()
			for _, t := range a.tracks {
				if t.flexible() {
					total += max(0, t.fr*fr-t.base)
				}
			}
			if minSize >= 0 && total < minSize {
				fr = g.findFr(axis, 0, len(a.tracks), minSize)
			} else if maxSize >= 0 && total > maxSize {
				fr = g.findFr(axis, 0, len(a.tracks), maxSize)
			}
		}
		for _, t := range a.tracks {
			if t.flexible() {
				t.base = max(t.base, t.fr*fr)
			}
		}
	}
	// Stretch the auto tracks.
	if mode == sizeDefinite && g.stretchContent(axis) {
		var autos []*gTrack
		for _, t := range a.tracks {
			if t.maxK == tAuto && !t.collapsed {
				autos = append(autos, t)
			}
		}
		if free := avail - a.total(); free > 0 && len(autos) > 0 {
			for _, t := range autos {
				t.base += free / float64(len(autos))
			}
		}
	}
}

// findFr finds the size of an fr for the tracks from lo to hi to fill
// space (§11.7.1).
func (g *gridLayout) findFr(axis, lo, hi int, space float64) float64 {
	a := g.ax[axis]
	tracks := a.tracks[lo:hi]
	inflexible := map[*gTrack]bool{}
	for range len(tracks) + 1 {
		left := space - a.gaps(lo, hi)
		var sum float64
		for _, t := range tracks {
			if t.flexible() && !inflexible[t] {
				sum += t.fr
			} else {
				left -= t.base
			}
		}
		fr := max(0, left/max(sum, 1))
		again := false
		for _, t := range tracks {
			if t.flexible() && !inflexible[t] && fr*t.fr < t.base {
				inflexible[t] = true
				again = true
			}
		}
		if !again {
			return fr
		}
	}
	return 0
}

// stretchContent tells that justify-content (columns) or align-content
// (rows) stretches auto tracks.
func (g *gridLayout) stretchContent(axis int) bool {
	v := g.c.st.Justify
	if logical(g.c, axis) == 1 {
		v = g.c.st.AlignContent
	}
	v = stripSafe(v)
	return v == "normal" || v == "stretch" || v == ""
}

var _ = slices.Index[[]int]
