package ui

import (
	"math"

	"github.com/maussoft/web4win/internal/engine"
)

// spacedAdvances returns the advance of each UTF-16 unit of s for drawing
// it with letter-spacing, as the lpDx of ExtTextOut. ext holds the
// extents of the font up to and including each unit, as
// GetTextExtentExPoint gives them, and frac is how far the layout put the
// text from the whole pixel it is drawn at.
//
// SetTextCharacterExtra only adds whole pixels, so a letter-spacing such
// as -0.01em rounds to nothing there, while the layout adds it to every
// letter: the drawn words grow past the room they were given and eat the
// spaces between them. Here the spacing is added up and rounded letter by
// letter instead, which puts each glyph where the layout has it.
func spacedAdvances(s string, ext []int32, frac, spacing float64, spaced func(rune) bool) []int32 {
	dx := make([]int32, len(ext))
	j, extra, prev := 0, 0.0, 0.0
	rs := []rune(s)
	for i, r := range rs {
		n := 1
		if r >= 0x10000 {
			n = 2 // a surrogate pair
		}
		for k := 0; k < n && j < len(ext); k++ {
			if k == n-1 && engine.SpacedAt(rs, i, spaced, false) {
				extra += spacing
			}
			end := math.Round(frac + float64(ext[j]) + extra)
			dx[j] = int32(end - prev)
			prev = end
			j++
		}
	}
	return dx
}
