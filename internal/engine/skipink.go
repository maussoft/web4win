package engine

import "strings"

// Inker is a Font that tells where its glyphs have ink, for
// text-decoration-skip-ink.
type Inker interface {
	// Ink returns the spans from left to right, in page coordinates,
	// where the glyphs that the OpText op draws have ink between the
	// heights y0 and y1.
	Ink(op Op, y0, y1 float64) [][2]float64
}

// Underliner is a Font that knows where its underlines go: pos below the
// baseline down to the top of the line, thick thick, in pixels; ok tells
// that the font has these metrics.
type Underliner interface {
	Underline() (pos, thick float64, ok bool)
}

// skipsInk tells that the underlines and overlines of the decorating box
// ds skip the ink of the glyphs of fr: for text-decoration-skip-ink: all,
// or for auto unless the text is Chinese, Japanese or Korean, where lines
// under the text are as good as punctuation.
func skipsInk(ds *Style, fr *frag) bool {
	switch ds.SkipInk {
	case "none":
		return false
	case "all":
		return true
	}
	return !strings.ContainsFunc(fr.text, isCJK)
}

// textInk returns where the glyphs of fr have ink between the heights y0
// and y1.
func textInk(fr *frag, y0, y1 float64) [][2]float64 {
	var out [][2]float64
	for _, op := range textOps(fr) {
		if in, ok := op.Font.(Inker); ok {
			out = append(out, in.Ink(op, y0, y1)...)
		}
	}
	return out
}
