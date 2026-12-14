package engine

import (
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// blockEllipsis puts the block-ellipsis of the line-clamp container at the
// end of the last line before the clamp point, which is a line of b.
func (l *layouter) blockEllipsis(b *Box, ln *line) {
	ell := b.st.Clamp.Ellipsis
	if ell == "" {
		return
	}
	rtl := ln.rtl
	edge := ln.x1
	if rtl {
		edge = ln.x0
	}
	if ln.x1 <= ln.x0 {
		edge = b.x + b.w
		if rtl {
			edge = b.x
		}
	}
	l.ellipsize(b, ln, ell, edge, rtl, true)
}

// textOverflow applies text-overflow to the lines of b that overflow its
// content box, when b clips its overflow.
func (l *layouter) textOverflow(b *Box) {
	st := b.st
	if b.node == nil && b.parent != nil && st.TextOverflow == "" {
		st = b.parent.st // the lines of an anonymous block are those of its parent
	}
	if st.TextOverflow == "" || st.Overflow == "visible" || len(b.lines) == 0 {
		return
	}
	for _, ln := range b.lines {
		// The end of the line is that of its bidi paragraph.
		rtl := ln.rtl
		ell := overflowMarker(st, rtl)
		if ell == "" {
			continue
		}
		edge := b.x + b.w
		if rtl {
			edge = b.x
		}
		// The end of the line box, which floats may shorten.
		e := edge
		if ln.x1 > ln.x0 {
			e = ln.x1
			if rtl {
				e = ln.x0
			}
		}
		l.ellipsize(b, ln, ell, e, rtl, false)
	}
}

// overflowMarker returns what text-overflow in st puts at the end of a
// line that overflows, on the right or, when rtl, on the left; "" clips.
// One value is for the end, two are for the left and the right.
func overflowMarker(st *Style, rtl bool) string {
	vals := css.Fields(st.TextOverflow)
	if len(vals) == 0 || len(vals) > 2 {
		return ""
	}
	v := vals[0]
	if len(vals) == 2 && !rtl {
		v = vals[1]
	}
	switch strings.ToLower(v) {
	case "clip":
		return ""
	case "ellipsis":
		return "\u2026"
	}
	if len(v) < 2 || v[0] != '"' && v[0] != '\'' {
		return ""
	}
	return collapseBreaks(css.Unquote(v))
}

// ellipsize ends the line ln of b with the text ell before edge, the end
// of the line on the right or, when rtl, on the left. Content that does
// not fit before it goes: for a block ellipsis (always) up to a soft wrap
// opportunity, else by grapheme. Without always, a line that does not
// overflow edge stays as it is.
func (l *layouter) ellipsize(b *Box, ln *line, ell string, edge float64, rtl, always bool) {
	if always {
		// The block ellipsis replaces that of text-overflow.
		ln.frags = slices.DeleteFunc(slices.Clone(ln.frags), func(fr frag) bool { return fr.ellipsis })
	} else if slices.ContainsFunc(ln.frags, func(fr frag) bool { return fr.ellipsis && !fr.blockEll }) {
		return // done already
	}
	// In mirrored coordinates for rtl, so that the line runs from left
	// to right: s and e are the start and end of a piece.
	m := func(x, w float64) (float64, float64) {
		if rtl {
			return -(x + w), -x
		}
		return x, x + w
	}
	if rtl {
		edge = -edge
	}
	st := b.st
	if ln.firstLine != nil && !always {
		st = ln.firstLine // text-overflow is in ::first-line, a block ellipsis not
	}
	ef := l.font(st)
	ew := l.textWidth(st, ef, ell)
	lx0, lx1 := ln.x0, ln.x1 // the room of the line
	if lx1 <= lx0 {
		lx0, lx1 = b.x, b.x+b.w
	}
	if rtl {
		lx0, lx1 = -lx1, -lx0
	}
	if always && lineAlign(st, rtl) != "" {
		// The line is aligned again with the ellipsis: until then it
		// starts at the start of its room, so that all of it is there
		// for the content.
		s0 := math.Inf(1)
		for _, fr := range ln.frags {
			switch fr.kind {
			case fText, fDeco:
				s, _ := m(fr.x, fr.w)
				s0 = min(s0, s)
			case fAtomic:
				mb := fr.box.marginBox()
				s, _ := m(mb.X, mb.W)
				s0 = min(s0, s)
			}
		}
		if d := lx0 - s0; d < 0 {
			if rtl {
				d = -d
			}
			shiftFrags(ln, d)
		}
	}
	type piece struct {
		i    int // in ln.frags
		s, e float64
	}
	var pcs []piece
	end := 0.0
	for i, fr := range ln.frags {
		var s, e float64
		switch fr.kind {
		case fText:
			s, e = m(fr.x, fr.w)
		case fAtomic:
			mb := fr.box.marginBox()
			s, e = m(mb.X, mb.W)
		default:
			continue
		}
		if fr.kind == fText && fr.blockEll && !always && strings.HasSuffix(b.st.Clamp.Ellipsis, fr.text) {
			// The punctuation at the end of a block ellipsis that hangs
			// does not overflow.
			e -= l.ellipsisHang(fr.st, fr.text)
		}
		pcs = append(pcs, piece{i, s, e})
		if len(pcs) == 1 || e > end {
			end = e
		}
	}
	sort.SliceStable(pcs, func(a, b int) bool { return pcs[a].s < pcs[b].s })
	if !always && (len(pcs) == 0 || end <= edge+0.01) {
		return
	}
	// The ellipsis ends the line: no letter-spacing follows it, and
	// punctuation at the end of a block ellipsis may hang.
	limit := edge - ew + st.LetterSpacing
	if always {
		limit += l.ellipsisHang(st, ell)
	}
	start := edge
	if len(pcs) > 0 {
		start = min(pcs[0].s, edge)
	} else {
		start = ln.x0
		if rtl {
			start = -ln.x1
		}
	}
	// keep tells for a text piece whether its logical start is at its
	// visual start, so that cutting it keeps a prefix.
	prefix := func(fr *frag) bool { return fr.rtl == rtl }
	cut, kept := len(pcs), "" // the piece cut and what stays of it; len(pcs) when none is cut
	cutAt := func(n int, text string) { cut, kept = n, text }
	if len(pcs) > 0 && end > limit+0.01 {
		found := false
		if always {
			// After the last soft wrap opportunity where it fits; the
			// start of the line is one too.
			for n, pc := range pcs {
				fr := &ln.frags[pc.i]
				if fr.kind == fAtomic {
					if pc.e <= limit+0.01 && n+1 < len(pcs) {
						cutAt(n+1, "")
						found = true
					}
					continue
				}
				if fr.st.NoWrap {
					continue
				}
				pre := prefix(fr)
				for j := 0; j < len(fr.text); j++ {
					var t string
					switch {
					case fr.text[j] == ' ' && pre:
						t = strings.TrimRight(fr.text[:j], " ")
					case fr.text[j] == ' ':
						t = strings.TrimLeft(fr.text[j:], " ")
					case slices.Contains(fr.shys, j) && pre:
						// A soft hyphen, which shows a hyphen there.
						t = fr.text[:j] + hyphenChar(fr.st)
					default:
						continue
					}
					if pc.s+l.textWidth(fr.st, fr.font, t) <= limit+0.01 {
						cutAt(n, t)
						found = true
					} else if pre {
						break
					}
				}
			}
			if !found {
				cutAt(0, "") // all of it goes
				found = true
			}
		}
		if !found {
			// By grapheme: the pieces that fit stay, and of the first
			// that does not, the graphemes that fit.
			cutAt(len(pcs), "")
			for n, pc := range pcs {
				if pc.e <= limit+0.01 {
					continue
				}
				fr := &ln.frags[pc.i]
				cutAt(n, "")
				if fr.kind == fText {
					rs := []rune(fr.text)
					var bounds []int
					for i := 0; i < len(rs); i = graphemeEnd(rs, i) {
						bounds = append(bounds, i)
					}
					bounds = append(bounds, len(rs))
					if prefix(fr) {
						for k := len(bounds) - 1; k >= 0; k-- {
							t := string(rs[:bounds[k]])
							if pc.s+l.textWidth(fr.st, fr.font, t) <= limit+0.01 {
								kept = t
								break
							}
						}
					} else {
						for k := 0; k < len(bounds); k++ {
							t := string(rs[bounds[k]:])
							if pc.s+l.textWidth(fr.st, fr.font, t) <= limit+0.01 {
								kept = t
								break
							}
						}
					}
					if kept == "" && n == 0 && !always && len(bounds) > 1 {
						// The first character of the line is clipped
						// rather than ellipsed.
						if prefix(fr) {
							kept = string(rs[:bounds[1]])
						} else {
							kept = string(rs[bounds[len(bounds)-2]:])
						}
					}
				} else if n == 0 && !always {
					cutAt(1, "") // so is a first atomic inline
				}
				break
			}
		}
	}
	// Remove what goes and find where the content now ends.
	drop := map[int]bool{}
	contentEnd := start
	var last *frag // the text that ends the content, if any
	for n, pc := range pcs {
		fr := &ln.frags[pc.i]
		switch {
		case n < cut:
			if pc.e >= contentEnd {
				last = nil
				if fr.kind == fText {
					last = fr
				}
			}
			contentEnd = max(contentEnd, pc.e)
		case n == cut && kept != "":
			w := l.textWidth(fr.st, fr.font, kept)
			fr.text, fr.w = kept, w
			if rtl {
				fr.x = -pc.s - w
			}
			if pc.s+w >= contentEnd {
				last = fr
			}
			contentEnd = max(contentEnd, pc.s+w)
		default:
			drop[pc.i] = true
			if fr.kind == fAtomic {
				hideClamped(fr.box, false)
			}
		}
	}
	// An inline box whose content all stays keeps its end edge, which
	// the ellipsis follows.
	whole := map[int]bool{}
	for i, fr := range ln.frags {
		hasEnd := fr.last // the edge at the end of the line
		if rtl {
			hasEnd = fr.first
		}
		if fr.kind != fDeco || fr.box == nil || !hasEnd || fr.w <= 0 {
			continue
		}
		s, e := m(fr.x, fr.w)
		if s >= contentEnd-0.01 {
			continue
		}
		inside := false
		for n, pc := range pcs {
			if n >= cut && pc.s >= s-0.01 && pc.e <= e+0.01 {
				inside = true
				break
			}
		}
		if !inside {
			whole[i] = true
			mr := fr.box.m[1]
			if rtl {
				mr = fr.box.m[3]
			}
			contentEnd = max(contentEnd, e+mr)
		}
	}
	// text-autospace between the content and the ellipsis.
	if last != nil && last.text != "" && ell != "" {
		rs := []rune(last.text)
		r := rs[len(rs)-1]
		if !prefix(last) {
			r = rs[0]
		}
		if autospaced(autospaceClass(r), autospaceClass([]rune(ell)[0]), st.NoAutospace) {
			contentEnd += l.autospaceItem(st, false, false).w
		}
	}
	frags := ln.frags[:0]
	for i, fr := range ln.frags {
		if drop[i] {
			continue
		}
		if fr.kind == fDeco && !whole[i] {
			s, e := m(fr.x, fr.w)
			if s >= contentEnd-0.01 && fr.w > 0 {
				continue
			}
			if e > contentEnd {
				e, fr.last = contentEnd, false
				if rtl {
					fr.last, fr.first = fr.first, false
					fr.x = -e
				}
				fr.w = e - s
			}
		}
		frags = append(frags, fr)
	}
	ex := contentEnd
	if rtl {
		// Its letter-spacing, on the right, is not at the end of the line.
		ex = -contentEnd - ew + st.LetterSpacing
	}
	var at []decoAt
	for _, ds := range st.Decos {
		at = append(at, decoAt{font: st})
		if ds == st {
			at[len(at)-1].font = ds
		}
	}
	// The ellipsis is a bidi paragraph of its own in the direction of
	// the line: its runs go from left to right.
	for _, r := range visualRuns(ell, rtl) {
		w := l.textWidth(st, ef, r.text)
		frags = append(frags, frag{kind: fText, x: ex, y: ln.baseline + b.alphaShift(ef), w: w, text: r.text, st: st, font: ef, rtl: r.rtl, decoAt: at, ellipsis: true, blockEll: always})
		ex += w
	}
	ln.frags = frags
	if always {
		// The line is aligned again, with the ellipsis.
		lineEnd := contentEnd + ew
		dx := 0.0
		switch lineAlign(st, rtl) {
		case "end":
			dx = lx1 - lineEnd
		case "center":
			dx = ((lx0 + lx1) - (start + lineEnd)) / 2
		}
		if rtl {
			dx = -dx
		}
		if dx != 0 {
			shiftFrags(ln, dx)
		}
	}
}

// ellipsisHang is the width of the punctuation at the end of the block
// ellipsis ell in st that hangs (css-overflow-4 4.2): it does not take
// room in the line.
func (l *layouter) ellipsisHang(st *Style, ell string) float64 {
	it := item{kind: itText, text: ell, st: st, font: l.font(st)}
	return l.endHang(&it, true, true)
}

// lineAlign returns how text-align in st aligns a line: "end", "center",
// or "" at the start.
func lineAlign(st *Style, rtl bool) string {
	switch st.TextAlign {
	case "end", "center":
		return st.TextAlign
	case "right":
		if !rtl {
			return "end"
		}
	case "left":
		if rtl {
			return "end"
		}
	}
	return ""
}

// shiftFrags moves the content of line ln right by dx.
func shiftFrags(ln *line, dx float64) {
	for i := range ln.frags {
		fr := &ln.frags[i]
		if fr.kind == fAtomic {
			shift(fr.box, dx, 0)
		} else {
			fr.x += dx
		}
	}
}
