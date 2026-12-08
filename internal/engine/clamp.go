package engine

import (
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/width"
)

// LineClamp holds line-clamp and its longhands max-lines, block-ellipsis
// and continue (css-overflow-4), and -webkit-line-clamp.
type LineClamp struct {
	On       bool   // continue is not auto: the box clamps its lines
	Lines    int    // max-lines, 0 for none: then only its height clamps
	Auto     bool   // max-lines has auto besides a number: its height clamps too
	Ellipsis string // block-ellipsis (inherited): "" for none, else the text
	legacy   bool   // set by -webkit-line-clamp: only for a vertical -webkit-box
	vertical bool   // -webkit-box-orient: vertical
	multicol bool   // a multi-column container, which continue: collapse does not apply to
	discard  bool   // continue: discard, which discards the overflow columns of a multi-column container
}

func (s *Style) setClamp(prop, v, lv string) {
	c := &s.Clamp
	switch prop {
	case "line-clamp":
		if lv == "none" {
			c.On, c.Lines, c.Auto, c.legacy = false, 0, false, false
			c.Ellipsis = ""
			return
		}
		// auto is that of max-lines; a second one is the block-ellipsis.
		lines, auto, ell, ok := 0, false, "\u2026", false
		for _, f := range css.Fields(strings.TrimSpace(v)) {
			if n, isInt := css.Integer(f); isInt && n > 0 && lines == 0 {
				lines, ok = n, true
			} else if strings.EqualFold(f, "auto") && !auto {
				auto, ok = true, true
			} else if e, isEll := parseBlockEllipsis(f); isEll {
				ell, ok = e, true
			} else {
				return
			}
		}
		if ok {
			c.On, c.Lines, c.Auto, c.Ellipsis, c.legacy, c.discard = true, lines, auto && lines > 0, ell, false, false
		}
	case "-webkit-line-clamp":
		if lv == "none" {
			c.On, c.Lines, c.Auto, c.legacy = false, 0, false, false
		} else if n, ok := css.Integer(lv); ok && n > 0 {
			c.On, c.Lines, c.Auto, c.Ellipsis, c.legacy = true, n, false, "\u2026", true
		}
	case "max-lines":
		// <integer [1,∞]> || auto, and none of older drafts.
		lines, auto := 0, false
		for _, f := range strings.Fields(lv) {
			if n, ok := css.Integer(f); ok && n > 0 && lines == 0 {
				lines = n
			} else if (f == "auto" || f == "none") && !auto {
				auto = true
			} else {
				return
			}
		}
		c.Lines, c.Auto = lines, auto && lines > 0
	case "continue":
		switch lv {
		case "auto":
			c.On, c.legacy, c.discard = false, false, false
		case "discard", "collapse":
			c.On, c.legacy, c.discard = true, false, lv == "discard"
		case "-webkit-legacy":
			c.On, c.legacy, c.discard = true, true, false
		}
	case "columns", "column-count", "column-width":
		c.multicol = lv != "auto" && lv != "auto auto"
	case "block-ellipsis":
		if e, ok := parseBlockEllipsis(strings.TrimSpace(v)); ok {
			c.Ellipsis = e
		}
	}
}

func parseBlockEllipsis(v string) (string, bool) {
	switch strings.ToLower(v) {
	case "auto":
		return "\u2026", true
	case "no-ellipsis", "none":
		return "", true
	}
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') {
		return collapseBreaks(css.Unquote(v)), true
	}
	return "", false
}

// collapseBreaks turns each run of forced line breaks and other vertical
// spaces in an ellipsis string into one space, or into nothing between
// East Asian wide characters, as segment breaks are (CSS Text 4.1.3).
func collapseBreaks(s string) string {
	var sb strings.Builder
	brk := false
	var prev rune
	for _, r := range s {
		switch r {
		case '\n', '\r', '\v', '\f', 0x85, 0x2028, 0x2029:
			brk = true
			continue
		}
		if brk && !(r == 0x200b || prev == 0x200b || eastAsianWide(prev) && eastAsianWide(r)) {
			sb.WriteByte(' ')
		}
		brk = false
		sb.WriteRune(r)
		prev = r
	}
	if brk {
		sb.WriteByte(' ')
	}
	return sb.String()
}

// eastAsianWide tells that r has the East Asian Width F, W or H and is not
// Hangul, so that a segment break next to another such one goes.
func eastAsianWide(r rune) bool {
	if unicode.Is(unicode.Hangul, r) {
		return false
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianFullwidth, width.EastAsianWide, width.EastAsianHalfwidth:
		return true
	}
	return false
}

func (s *Style) copyClamp(prop string, p *Style) {
	if prop == "block-ellipsis" {
		s.Clamp.Ellipsis = p.Clamp.Ellipsis
		return
	}
	e := s.Clamp.Ellipsis
	s.Clamp = p.Clamp
	if prop != "line-clamp" && prop != "-webkit-line-clamp" {
		s.Clamp.Ellipsis = e
	}
}

// fixClamp applies -webkit-line-clamp only to a -webkit-box with
// -webkit-box-orient: vertical, and makes such a box with a line clamp a
// block container.
func (s *Style) fixClamp() {
	c := &s.Clamp
	if !c.On {
		return
	}
	box := s.WebkitBox && c.vertical
	if c.legacy && !box {
		c.On, c.Lines = false, 0
		return
	}
	if box {
		switch s.Display {
		case "flex":
			s.Display = "flow-root"
		case "inline-flex":
			s.Display = "inline-block"
		}
		s.WebkitBox = false
		s.FlexDir = "row"
	}
}

// clampCtx is the state of a line-clamp container while its content is
// laid out: the lines of its block formatting context count, up to the
// clamp point, and what comes after it is hidden.
type clampCtx struct {
	box          *Box
	left         int              // the lines still allowed, -1 for no limit
	limit        float64          // the height of the content that fits, +Inf for none
	done         bool             // the clamp point is passed
	contentAfter bool             // content follows the clamp point
	last         *line            // the last line before the clamp point, nil when that is a box
	lastBox      *Box             // the block of that line
	overflows    []*Box           // the blocks whose text-overflow waits for the block ellipsis
	heights      map[*Box]float64 // the heights of the blocks in it that have one
}

// startClamp sets up the clamp of a line-clamp container before its
// children are laid out, and suspends the one of a container around an
// independent formatting context. It returns what finishes it.
func (l *layouter) startClamp(b *Box, cssH float64) func() {
	saved := l.clamp
	switch {
	case clampsLines(b):
		unclamp(b)
		// With max-lines auto the height clamps the lines, with a
		// number of lines only they do, and the content overflows the
		// height; with both the one that clamps first does.
		h := math.Inf(1)
		if b.st.Clamp.Lines == 0 || b.st.Clamp.Auto {
			if cssH >= 0 {
				h = cssH
			}
			h = b.clampH(h, b.parentHeight())
		}
		c := &clampCtx{box: b, left: -1, limit: h, heights: map[*Box]float64{}}
		if b.st.Clamp.Lines > 0 {
			c.left = b.st.Clamp.Lines
		}
		l.clamp = c
		return func() {
			l.clamp = saved
			if c.done && c.contentAfter && c.last != nil {
				l.blockEllipsis(c.lastBox, c.last)
			}
			for _, k := range c.overflows {
				l.textOverflow(k)
			}
		}
	case saved != nil && b != saved.box && b.establishesBFC():
		l.clamp = nil
		return func() { l.clamp = saved }
	}
	return func() {}
}

// unclamp clears what an earlier layout hid.
func unclamp(b *Box) {
	b.clamped = false
	for _, k := range b.kids {
		unclamp(k)
	}
}

// hideClamped hides a box after the clamp point, with its content but
// not the absolutely positioned boxes whose containing block is not
// hidden.
func hideClamped(b *Box, posHidden bool) {
	hideFixed(b, posHidden, false)
}

// hideFixed hides b as hideClamped does; posHidden and fixedHidden tell
// that the containing block of the absolutely positioned and the fixed
// boxes in it is hidden.
func hideFixed(b *Box, posHidden, fixedHidden bool) {
	b.clamped = true
	cb := b.st.containsFixed() && b.kind != kInline
	posHidden = posHidden || b.st.positioned() || cb
	fixedHidden = fixedHidden || cb
	for _, k := range b.kids {
		switch k.st.Position {
		case "fixed":
			if !fixedHidden {
				continue
			}
		case "absolute":
			if !posHidden {
				continue
			}
		}
		hideFixed(k, posHidden, fixedHidden)
	}
}

// bottom is where the ends of the blocks from b up to the clamp container
// are when the content of b ends at y: below their padding, borders and
// bottom margins, of which those that nothing separates collapse. A block
// with a height, or a min or max height that applies, ends there, with
// what overflows it.
func (c *clampCtx) bottom(b *Box, y float64) float64 {
	return c.bottomAfter(b, y, margins{})
}

// bottomAfter is bottom with the margins m after y, which collapse with
// those of the blocks.
func (c *clampCtx) bottomAfter(b *Box, y float64, m margins) float64 {
	for k := b; k != nil && k != c.box; k = k.parent {
		if h, ok := c.heights[k]; ok {
			y, m = k.y+h, margins{}
		} else if h := y + m.val() - k.y; k.node != nil {
			if ch := k.clampH(h, k.parentHeight()); math.Abs(ch-h) > 0.01 {
				y, m = k.y+ch, margins{}
			}
		}
		if pb := k.p[2] + k.b[2]; pb > 0 {
			y, m = y+m.val()+pb, margins{}
		}
		m.add(k.m[2])
	}
	return y + m.val()
}

// clampLine counts a line of the block b; it tells whether the line
// stays, and whether the clamp point is passed with it.
func (l *layouter) clampLine(b *Box, ln *line, rest []item) (keep, stop bool) {
	c := l.clamp
	if c.bottom(b, ln.y+ln.h) > c.box.y+c.limit+0.01 {
		c.done, c.contentAfter = true, true
		return false, true
	}
	c.last, c.lastBox = ln, b
	if c.left > 0 {
		c.left--
		if c.left == 0 {
			c.done = true
			c.contentAfter = itemsHaveContent(rest)
			return true, true
		}
	}
	return true, false
}

func itemsHaveContent(items []item) bool {
	for _, it := range items {
		switch it.kind {
		case itText, itAtomic, itFloat:
			return true
		case itSpace:
			if !it.collapsible {
				return true
			}
		case itOpen:
			k := it.box
			if k.b[1]+k.b[3]+k.p[1]+k.p[3] > 0 || k.m[1] != 0 || k.m[3] != 0 {
				return true
			}
		}
	}
	return false
}

// hideItems hides the inline content after the clamp point; the
// absolutely positioned boxes in it get their static position at y.
func (l *layouter) hideItems(b *Box, items []item, x, y float64, fl *floats) {
	var hiddenIn []*Box // the inline boxes opened after the clamp point
	for _, it := range items {
		switch it.kind {
		case itOpen:
			hiddenIn = append(hiddenIn, it.box)
			hideClamped(it.box, false)
		case itAtomic:
			hideClamped(it.box, false)
		case itFloat:
			if fl != nil {
				fl.list = slices.DeleteFunc(fl.list, func(f floatBox) bool { return f.box == it.box })
			}
			if !it.box.placed {
				// Laid out on its own, for the absolutely positioned
				// boxes in it whose containing block is not hidden.
				it.box.placed = true
				c := l.clamp
				l.clamp = nil
				l.layoutFloat(it.box, b, y, &floats{})
				l.clamp = c
			}
			hideClamped(it.box, false)
		case itAbs:
			if it.box.clamped || containsBox(l.abs, it.box) {
				continue
			}
			if k := it.box; k.parent != nil && k.parent != b && k.parent.kind == kInline {
				k.inlineParent = k.parent
			}
			it.box.parent = b
			it.box.staticX, it.box.staticY = x, y
			it.box.staticR, it.box.staticRTL = b.x+b.w, b.st.Direction == "rtl"
			l.abs = append(l.abs, it.box)
		}
	}
}

// clampBlock handles a child k of a block in a line-clamp container,
// before it is laid out: after the clamp point it is laid out on its own
// and hidden. It tells whether it was.
func (l *layouter) clampBlock(b, k *Box, y, cssH float64, fl *floats) bool {
	c := l.clamp
	if c == nil || !c.done || k.outOfFlow() {
		return false
	}
	if k.node != nil || !k.inlineFC || hasInlineContent(k) {
		c.contentAfter = true
	}
	l.clamp = nil
	tmp := &floats{}
	if fl != nil {
		*tmp = *fl
		tmp.list = slices.Clone(fl.list)
	}
	if k.isFloat() {
		l.layoutFloat(k, b, y, tmp)
	} else {
		l.layoutBlockLevel(k, b.x, y, b.w, cssH, &margins{}, tmp)
	}
	l.clamp = c
	hideClamped(k, false)
	return true
}

// clampAfterBlock checks a child k of b that was laid out from y0, with
// the margins after it, and counted no lines: when it does not fit, or
// its first line did not, the clamp point is before it. It returns where
// the content of b goes on.
func (l *layouter) clampAfterBlock(b, k *Box, y0, y float64, after *margins, linesBefore *line) float64 {
	c := l.clamp
	if c == nil || c.last != linesBefore {
		return y
	}
	if c.done {
		// The clamp point was passed in k, before any of its lines.
		hideClamped(k, false)
		return y0
	}
	// The margins after k, those of the empty blocks that they collapse
	// through included, count.
	if c.bottomAfter(b, y, margins{pos: after.pos, neg: after.neg}) > c.box.y+c.limit+0.01 {
		c.done, c.contentAfter = true, true
		hideClamped(k, false)
		return y0
	}
	c.last, c.lastBox = nil, nil // the last thing before a clamp point here is a box
	return y
}

func (l *layouter) clampLast() *line {
	if l.clamp == nil {
		return nil
	}
	return l.clamp.last
}

// clampsLines tells that b is a line-clamp container.
func clampsLines(b *Box) bool {
	return b.kind == kBlock && b.st.Clamp.On && !b.st.Clamp.multicol && (b.node == nil || b.node.DataAtom != atom.Fieldset) &&
		b.st.Display != "inline" && (b.inlineFC || len(b.kids) > 0)
}

// lineOverflow applies text-overflow to the lines of b, after the block
// ellipsis when b is in a line-clamp container.
func (l *layouter) lineOverflow(b *Box) {
	if c := l.clamp; c != nil {
		c.overflows = append(c.overflows, b)
		return
	}
	l.textOverflow(b)
}

// discardAfter discards the content of multi-column container b from y of
// its single column on, which is in the overflow columns: with continue:
// discard it is not shown. The last line before it gets the block
// ellipsis.
func (l *layouter) discardAfter(b *Box, y float64) {
	var last *line
	var lastBox *Box
	var walk func(k *Box)
	walk = func(k *Box) {
		kept := k.lines[:0]
		for _, ln := range k.lines {
			if ln.y < y-mcEps {
				kept = append(kept, ln)
				last, lastBox = ln, k
				continue
			}
			for _, fr := range ln.frags {
				if fr.kind == fAtomic {
					hideClamped(fr.box, false)
				}
			}
		}
		k.lines = kept
		for _, c := range k.kids {
			if c.kind == kText || c.kind == kInline || c.outOfFlow() || c.clamped {
				continue
			}
			if c.y-c.p[0]-c.b[0] >= y-mcEps {
				hideClamped(c, false)
				continue
			}
			walk(c)
		}
	}
	walk(b)
	if last != nil {
		l.blockEllipsis(lastBox, last)
	}
}
