package engine

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// Initial letters (CSS Inline Layout 3, 7): the ::first-letter of a block
// with initial-letter is as large as so many lines, sunk into them, and
// the lines beside it make room for it, as they do for a float. It is laid
// out as such a float, at the start of the line: its font is scaled so
// that its cap height reaches from the cap height of the first line to
// the baseline of the line its size counts, and its top margin puts its
// baseline on the baseline of the line it sinks to.

// parseInitialLetter parses normal | <number [1,∞]> <integer [1,∞]> |
// <number [1,∞]> && [ drop | raise ]?, as the size and the sink, which is
// 0 for normal.
func parseInitialLetter(v string) ([2]float64, bool) {
	if v == "normal" {
		return [2]float64{}, true
	}
	f := strings.Fields(v)
	if len(f) == 0 || len(f) > 2 {
		return [2]float64{}, false
	}
	size, sink := 0.0, -1.0
	for _, w := range f {
		switch w {
		case "drop":
			if sink >= 0 {
				return [2]float64{}, false
			}
			sink = 0 // the size, rounded down
			continue
		case "raise":
			if sink >= 0 {
				return [2]float64{}, false
			}
			sink = 1
			continue
		}
		n, err := strconv.ParseFloat(w, 64)
		if err != nil || n < 1 {
			return [2]float64{}, false
		}
		if size == 0 {
			size = n
		} else if sink < 0 && n == float64(int(n)) {
			sink = n
		} else {
			return [2]float64{}, false
		}
	}
	if size == 0 {
		return [2]float64{}, false
	}
	if sink <= 0 {
		sink = max(1, float64(int(size)))
	}
	return [2]float64{size, sink}, true
}

// initialLetter returns the style of the ::first-letter fl of a block
// container with style para, as an initial letter when initial-letter
// makes it one.
func initialLetter(fl, para *Style) *Style {
	if fl.InitialLetter[0] == 0 || fl.floats() || fl.outOfFlow() || para == nil || fl.fonts == nil || para.fonts == nil {
		return fl
	}
	size, sink := fl.InitialLetter[0], fl.InitialLetter[1]
	c := *fl
	s := &c
	pf := para.fonts.font(para)
	lh := para.lineHeightPx(para.normalLineHeightOf(pf))
	pa, pd := pf.Ascent()*para.FontSize/max(1, math.Round(para.FontSize)), pf.Descent()*para.FontSize/max(1, math.Round(para.FontSize))
	capH := para.units().Cap
	// The cap height of the letter, and so its size.
	ratio := s.units().Cap / max(s.FontSize, 0.01)
	if ratio <= 0 {
		return fl
	}
	s.FontSize = ((size-1)*lh + capH) / ratio
	f := s.fonts.font(s)
	scale := s.FontSize / max(1, math.Round(s.FontSize))
	a, d := f.Ascent()*scale, f.Descent()*scale
	s.LineHeight, s.lineFactor, s.lineZero = a+d, 0, a+d == 0
	// The baseline of the line it sinks to, from the top of the first.
	base := (lh-(pa+pd))/2 + pa + (sink-1)*lh
	s.Float = "left"
	if para.usedDirection() == "rtl" {
		s.Float = "right"
	}
	s.Display = "block"
	side := slices.Index(sideNames[:], para.physSideOf("block-start"))
	off := base - a
	if wmOf(para).vertical() && !strings.HasPrefix(para.WritingMode, "sideways") {
		// Upright in vertical lines, it is centred on the lines it
		// spans.
		off = (sink-size)*lh + (size*lh-(a+d))/2
	}
	over := 0.0 // how far it reaches past its size, when it sinks further
	if sink < size {
		// Raised above the first line, it pushes the lines down: a
		// line for each it is raised by, as though they were empty.
		s.letterPush = (size - sink) * lh
	} else if sink > size {
		// It sinks no further than its size, with its cap height on
		// that of the first line, and keeps the lines it sinks to
		// beside it.
		if !wmOf(para).vertical() || strings.HasPrefix(para.WritingMode, "sideways") {
			off = (lh-(pa+pd))/2 + pa - capH - (a - s.units().Cap)
		} else {
			off = (size*lh - (a + d)) / 2
		}
		over = sink*lh - (off + a + d)
	}
	if side >= 0 {
		// Its own margin moves it further.
		if m := s.Margin[side]; !m.Auto && !m.IsPct() {
			off += m.Px
		}
		s.Margin[side] = css.Px(off)
	}
	if end := slices.Index(sideNames[:], para.physSideOf("block-end")); end >= 0 && over > 0 {
		if m := s.Margin[end]; !m.Auto && !m.IsPct() {
			over += m.Px
		}
		s.Margin[end] = css.Px(over)
	}
	return s
}

// blockStyleOf returns the style of the block container that b is in, or
// is.
func blockStyleOf(b *Box) *Style {
	for ; b != nil; b = b.parent {
		if b.kind != kInline {
			return b.st
		}
	}
	return nil
}
