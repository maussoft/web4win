package engine

import (
	"cmp"
	"math"
	"slices"

	"github.com/maussoft/web4win/internal/css"
)

// hasDecoInset tells that text-decoration-inset moves an end of the lines
// of the decorating box s.
func (s *Style) hasDecoInset() bool {
	return !s.DecoInset[0].IsZero() || !s.DecoInset[1].IsZero()
}

// decoInsetPx resolves an inset of text-decoration-inset against the
// inline size base. For auto, it is a small gap that keeps the lines of
// two boxes side by side apart.
func (s *Style) decoInsetPx(l css.Length, base float64) float64 {
	if l.Auto {
		return max(1, math.Round(s.FontSize/16))
	}
	return l.Resolve(base)
}

// decoInsets applies text-decoration-inset to the text of the lines of
// b: it moves the ends of the lines that each decorating box draws in by
// its insets. With box-decoration-break: slice, the start inset is taken
// from the start of the first fragment of the box and the end inset from
// the end of the last one, passing on to the next fragments what one is
// too short for; percentages are of the inline size of the whole box.
// With clone, each fragment has both, of its own inline size.
func (l *layouter) decoInsets(b *Box) {
	type seg struct {
		at   *decoAt
		x, w float64
		line int
	}
	segs := map[*Style][]seg{}
	var order []*Style
	for li, ln := range b.lines {
		for fi := range ln.frags {
			fr := &ln.frags[fi]
			if fr.kind != fText {
				continue
			}
			for i, ds := range fr.st.Decos {
				if i >= len(fr.decoAt) {
					break
				}
				fr.decoAt[i].l, fr.decoAt[i].r = 0, 0
				if !ds.hasDecoInset() {
					continue
				}
				if _, ok := segs[ds]; !ok {
					order = append(order, ds)
				}
				segs[ds] = append(segs[ds], seg{&fr.decoAt[i], fr.x, fr.w, li})
			}
		}
	}
	for _, ds := range order {
		ss := segs[ds]
		rtl := ds.Direction == "rtl"
		// In the order of the content: line by line, and on a line from
		// the start side.
		slices.SortStableFunc(ss, func(a, b seg) int {
			if a.line != b.line {
				return a.line - b.line
			}
			if rtl {
				return cmp.Compare(b.x, a.x)
			}
			return cmp.Compare(a.x, b.x)
		})
		// The inline size of the box on each line, with its padding and
		// borders. That of a block is that of its text on the line.
		sizes := map[int]float64{}
		inline := false
		for li, ln := range b.lines {
			for _, fr := range ln.frags {
				if fr.kind == fDeco && fr.box != nil && fr.box.st.is(ds) {
					inline = true
					sizes[li] += fr.w
				}
			}
		}
		if !inline {
			lo, hi := map[int]float64{}, map[int]float64{}
			for _, sg := range ss {
				if _, ok := lo[sg.line]; !ok {
					lo[sg.line], hi[sg.line] = sg.x, sg.x+sg.w
				}
				lo[sg.line], hi[sg.line] = min(lo[sg.line], sg.x), max(hi[sg.line], sg.x+sg.w)
			}
			for li := range lo {
				sizes[li] = hi[li] - lo[li]
			}
		}
		// apply moves the ends of the line over the pieces of text ss in
		// by the insets: as if the pieces were one line, from which the
		// start inset takes the first part and the end inset the last.
		// The first and the last piece take what lies beyond the ends.
		apply := func(ss []seg, base float64) {
			var total float64
			for _, sg := range ss {
				total += sg.w
			}
			a := ds.decoInsetPx(ds.DecoInset[0], base)
			z := total - ds.decoInsetPx(ds.DecoInset[1], base)
			var c float64
			for k, sg := range ss {
				lo, hi := max(a, c), min(z, c+sg.w)
				if k == 0 && a < c {
					lo = a
				}
				if k == len(ss)-1 && z > c+sg.w {
					hi = z
				}
				start, end := lo-c, c+sg.w-hi
				if hi <= lo {
					start, end = sg.w, 0 // nothing
				}
				if rtl {
					start, end = end, start
				}
				sg.at.l, sg.at.r = start, end
				c += sg.w
			}
		}
		if !ds.DecoClone {
			var base float64
			for _, w := range sizes {
				base += w
			}
			apply(ss, base)
			continue
		}
		for i := 0; i < len(ss); {
			j := i
			for j < len(ss) && ss[j].line == ss[i].line {
				j++
			}
			apply(ss[i:j], sizes[ss[i].line])
			i = j
		}
	}
}
