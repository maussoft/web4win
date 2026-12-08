package engine

import (
	"strconv"
	"strings"
)

// TextFit is the text-fit property: how the font size of the lines of a
// block container scales to fill them.
type TextFit struct {
	Mode  uint8   // fitNone, fitGrow or fitShrink
	Lines uint8   // fitConsistent, fitPerLine or fitPerLineAll
	Limit float64 // the largest factor of grow, the smallest of shrink; 0 for none
}

const (
	fitNone = iota
	fitGrow
	fitShrink
)

const (
	fitConsistent = iota
	fitPerLine
	fitPerLineAll
)

// parseTextFit parses [ none | grow | shrink ] [ consistent | per-line |
// per-line-all ]? <percentage>?
func parseTextFit(v string) (TextFit, bool) {
	var t TextFit
	f := strings.Fields(v)
	if len(f) == 0 || len(f) > 3 {
		return t, false
	}
	switch f[0] {
	case "none":
	case "grow":
		t.Mode = fitGrow
	case "shrink":
		t.Mode = fitShrink
	default:
		return t, false
	}
	f = f[1:]
	if len(f) > 0 {
		if n, ok := map[string]uint8{"consistent": fitConsistent, "per-line": fitPerLine, "per-line-all": fitPerLineAll}[f[0]]; ok {
			t.Lines = n
			f = f[1:]
		}
	}
	if len(f) > 0 {
		p, ok := strings.CutSuffix(f[0], "%")
		n, err := strconv.ParseFloat(p, 64)
		if !ok || err != nil || n < 0 || len(f) > 1 {
			return t, false
		}
		n /= 100
		if t.Mode == fitGrow && n >= 1 || t.Mode == fitShrink && n <= 1 {
			t.Limit = n
		}
	}
	return t, true
}

// fitState is the text-fit of a block in breakLines.
type fitState struct {
	fit     TextFit
	collect bool    // the first pass of consistent: it finds the smallest factor
	least   float64 // that factor; 0 while no line has one
	fixed   float64 // the factor of every line in the second pass of consistent
	twice   []item  // the items with twice the font size
	twiceFL []item  // those of the first line, with ::first-line
}

// scaledStyle returns a copy of st with the used font size scaled by s,
// and the spacing that is a percentage of it.
func scaledStyle(st *Style, s float64) *Style {
	c := *st
	c.FontSize *= s
	if c.spacingPct&1 != 0 {
		c.LetterSpacing *= s
	}
	if c.spacingPct&2 != 0 {
		c.WordSpacing *= s
	}
	return &c
}

// scaleInline gives b and its inline content font sizes scaled by s, and
// returns what undoes that.
func scaleInline(b *Box, s float64) func() {
	saved := map[*Box]*Style{}
	var walk func(k *Box)
	walk = func(k *Box) {
		saved[k] = k.st
		k.st = scaledStyle(k.st, s)
		for _, c := range k.kids {
			if c.kind == kInline || c.kind == kText || c.kind == kBr {
				walk(c)
			}
		}
	}
	walk(b)
	return func() {
		for k, st := range saved {
			k.st = st
		}
	}
}

// fitItems makes the items of b with the font sizes scaled by s: those of
// the first line when fls is its ::first-line style, else of the others.
func (l *layouter) fitItems(b *Box, fls *Style, s float64) []item {
	restore := scaleInline(b, s)
	defer restore()
	if fls != nil {
		return l.firstLineItems(b, scaledStyle(fls, s))
	}
	items := l.itemize(b, false)
	items, _ = l.bidiItems(b, items)
	return items
}

// fitWidth is the width of the line li of items, without the white space
// that hangs or collapses at its end. ref gives the widths of tabs.
func fitWidth(items, ref []item, li []int) float64 {
	end := len(li)
	for end > 0 {
		it := &items[li[end-1]]
		if it.kind == itClose || it.kind == itOpen || it.kind == itAbs || it.kind == itFloat || it.kind == itBreak || it.collapsible || it.hang != 0 {
			end--
			continue
		}
		break
	}
	w := 0.0
	for _, k := range li[:end] {
		it := &items[k]
		switch {
		case it.kind == itFloat || it.kind == itAbs || it.kind == itBreak:
		case it.tab:
			w += ref[k].w
		default:
			w += it.w
		}
	}
	return w
}

// lineFactor returns the factor that makes the scalable parts of the line
// li fill the room avail, within the limits of text-fit, or 0 when the
// line has nothing to scale. end tells that the line ends the block or
// a forced break; fls is the style of ::first-line on the first line.
func (l *layouter) lineFactor(fs *fitState, b *Box, items []item, li []int, avail float64, end bool, fls *Style) float64 {
	if fs.fit.Lines == fitPerLine && end {
		return 0
	}
	twice := &fs.twice
	if fls != nil {
		twice = &fs.twiceFL
	}
	if *twice == nil {
		*twice = l.fitItems(b, fls, 2)
	}
	if len(*twice) != len(items) {
		return 0
	}
	w1, w2 := fitWidth(items, items, li), fitWidth(*twice, items, li)
	a := w2 - w1 // the scalable width at the normal size
	if a < 0.01 {
		return 0
	}
	f := (avail - (w1 - a)) / a
	switch fs.fit.Mode {
	case fitGrow:
		f = max(f, 1)
		if fs.fit.Limit > 0 {
			f = min(f, fs.fit.Limit)
		}
	case fitShrink:
		f = min(f, 1)
		f = max(f, fs.fit.Limit, 0.01)
	}
	return f
}

// textFit returns the text-fit state of b, or nil when its lines do not
// scale: also when floats beside them could change their room.
func textFit(b *Box, fl *floats) *fitState {
	t := b.st.TextFit
	if t.Mode == fitNone {
		return nil
	}
	if fl != nil && len(fl.list) > 0 {
		return nil
	}
	return &fitState{fit: t}
}
