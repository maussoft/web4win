package engine

import (
	"math"
	"strings"
)

// text-box-trim and text-box-edge (CSS Inline Layout 3, 6): a block
// container trims the space above its first formatted line and below its
// last one down to the edges of the text, such as its cap height or its
// alphabetic baseline.

// The values of Style.TextBoxTrim.
const (
	trimStart uint8 = 1 << iota
	trimEnd
)

// The edges of Style.TextBoxEdge; edgeAuto is that of line-fit-edge,
// whose initial value leading trims as text does.
const (
	edgeAuto uint8 = iota
	edgeText
	edgeCap
	edgeEx
	edgeIdeographic
	edgeIdeographicInk
	edgeAlphabetic
)

var overEdges = map[string]uint8{"text": edgeText, "cap": edgeCap, "ex": edgeEx, "ideographic": edgeIdeographic, "ideographic-ink": edgeIdeographicInk}
var underEdges = map[string]uint8{"text": edgeText, "alphabetic": edgeAlphabetic, "ideographic": edgeIdeographic, "ideographic-ink": edgeIdeographicInk}

// parseTextBoxTrim parses none | trim-start | trim-end | trim-both.
func parseTextBoxTrim(v string) (uint8, bool) {
	switch v {
	case "none":
		return 0, true
	case "trim-start":
		return trimStart, true
	case "trim-end":
		return trimEnd, true
	case "trim-both":
		return trimStart | trimEnd, true
	}
	return 0, false
}

// parseTextBoxEdge parses auto | [ text | cap | ex | ideographic |
// ideographic-ink ] [ text | alphabetic | ideographic | ideographic-ink ]?
// One value for both edges: cap and ex go with text.
func parseTextBoxEdge(words []string) ([2]uint8, bool) {
	switch len(words) {
	case 1:
		if words[0] == "auto" {
			return [2]uint8{}, true
		}
		o, ok := overEdges[words[0]]
		if !ok {
			return [2]uint8{}, false
		}
		u := o
		if o == edgeCap || o == edgeEx {
			u = edgeText
		}
		return [2]uint8{o, u}, true
	case 2:
		o, ok1 := overEdges[words[0]]
		u, ok2 := underEdges[words[1]]
		return [2]uint8{o, u}, ok1 && ok2
	}
	return [2]uint8{}, false
}

// setTextBox sets text-box-trim, text-box-edge or their shorthand
// text-box: normal | <text-box-trim> || <text-box-edge>, which trims both
// sides when the trim is left out.
func (s *Style) setTextBox(prop, v string) {
	switch prop {
	case "text-box-trim":
		if t, ok := parseTextBoxTrim(v); ok {
			s.TextBoxTrim = t
		}
		return
	case "text-box-edge":
		if e, ok := parseTextBoxEdge(strings.Fields(v)); ok {
			s.TextBoxEdge = e
		}
		return
	}
	if v == "normal" {
		s.TextBoxTrim, s.TextBoxEdge = 0, [2]uint8{}
		return
	}
	words := strings.Fields(v)
	trim, edge := trimStart|trimEnd, [2]uint8{}
	gotTrim := false
	var rest []string
	for i, w := range words {
		if t, ok := parseTextBoxTrim(w); ok && w != "none" && !gotTrim && (i == 0 || i == len(words)-1) {
			trim, gotTrim = t, true
			continue
		}
		rest = append(rest, w)
	}
	if len(rest) > 0 {
		e, ok := parseTextBoxEdge(rest)
		if !ok {
			return
		}
		edge = e
	} else if !gotTrim {
		return
	}
	s.TextBoxTrim, s.TextBoxEdge = trim, edge
}

// textEdge returns how far the over edge (under false) or the under edge
// of the text of the root inline box with style st is above the baseline
// or below it, by text-box-edge: the alphabetic baseline, which the BASE
// table of the font can put above the origin of its glyphs, or in
// central lines the central baseline, halfway.
func (l *layouter) textEdge(st *Style, under, central bool) float64 {
	e := st.TextBoxEdge[0]
	if under {
		e = st.TextBoxEdge[1]
	}
	f := l.font(st)
	asc, desc := f.Ascent(), f.Descent()
	// How far the origin of the glyphs is below the baseline.
	o := alphaBase(f)
	if central {
		below := math.Floor((asc + desc) / 2)
		o = below - desc
	}
	switch e {
	case edgeCap:
		return st.units().Cap - o
	case edgeEx:
		return st.units().Ex - o
	case edgeAlphabetic:
		return o - alphaBase(f)
	case edgeIdeographic, edgeIdeographicInk:
		// The ideographic em box, centred between the ascent and the
		// descent, but for a BASE table.
		lo, hi := ideoEdges(f, st.FontSize)
		if under {
			return o - lo
		}
		return hi - o
	}
	if under {
		return desc + o
	}
	return asc - o
}

// trimTextBox trims the first formatted line of block container b at its
// start and its last one at its end, by text-box-trim, and returns how
// much higher its content is at its end, which is end before. The
// floats in fl move with the content: those after the last line also
// with its end, as the content after it starts higher.
func (l *layouter) trimTextBox(b *Box, end float64, fl *floats) float64 {
	moveFloats := func(owner *Box, t float64, after float64) {
		if fl == nil {
			return
		}
		for i := range fl.list {
			fb := &fl.list[i]
			if fb.box == nil || !isInside(fb.box, owner) || fb.r.Y < after-0.01 {
				continue
			}
			fb.r.Y -= t
			if after > math.Inf(-1) {
				// The content moved without it.
				shift(fb.box, 0, -t)
			}
		}
	}
	if b.st.TextBoxTrim&trimStart != 0 {
		// A line is trimmed once, by the innermost box.
		if ln, owner, path := firstFormattedLine(b); ln != nil && ln.trimmed&trimStart == 0 {
			// The root inline box of the line has the style of
			// ::first-line.
			st := rootLineStyle(owner, ln)
			t := owner.lineBase(ln) - ln.y - l.textEdge(st, owner.mirror, owner.central)
			if owner.mirror {
				t = ln.y + ln.h - owner.lineBase(ln) - l.textEdge(st, true, owner.central)
			}
			if trimUp(b, path, t, true) {
				ln.trimmed |= trimStart
				end -= t
				moveFloats(owner, t, math.Inf(-1))
			}
		}
	}
	if b.st.TextBoxTrim&trimEnd != 0 {
		if ln, owner, path := lastFormattedLine(b); ln != nil && ln.trimmed&trimEnd == 0 {
			st := rootLineStyle(owner, ln)
			t := ln.y + ln.h - owner.lineBase(ln) - l.textEdge(st, !owner.mirror, owner.central)
			if owner.mirror {
				t = owner.lineBase(ln) - ln.y - l.textEdge(st, false, owner.central)
			}
			if ln.cleared {
				// A line break clears floats after the line: the
				// content ends below them all the same.
				bottom := ln.y + ln.h
				t = max(bottom, ln.clearY) - max(bottom-t, ln.clearY)
			}
			if bottom := ln.y + ln.h; trimUp(b, path, t, false) {
				ln.trimmed |= trimEnd
				end -= t
				if !owner.mirror {
					moveFloats(owner, t, bottom)
				}
			}
		}
	}
	return end
}

// trimUp trims t from the content of the block containers of path, from
// b's child down to the box with the line: at the start, it moves the
// content of that box up, and with it what follows in the others. Each
// box of an auto height is t lower. It tells that the content of b ends t
// higher.
func trimUp(b *Box, path []*Box, t float64, start bool) bool {
	if len(path) == 0 {
		if start {
			shiftContent(b, -t)
		}
		return true
	}
	owner := path[len(path)-1]
	if start {
		shiftContent(owner, -t)
		// All of the content moves, and with it the baselines.
		for _, k := range append([]*Box{b}, path[:len(path)-1]...) {
			k.baseline -= t
			k.lastBase -= t
		}
	}
	for i := len(path) - 1; i >= 0; i-- {
		k := path[i]
		if !k.st.Height.Auto {
			return false
		}
		k.h -= t
		parent := b
		if i > 0 {
			parent = path[i-1]
		}
		after := false
		for _, s := range parent.kids {
			if after && !s.outOfFlow() {
				shift(s, 0, -t)
			}
			after = after || s == k
		}
	}
	return true
}

// firstFormattedLine returns the first line of block container b, in it
// or in its first child that is a block container, down to the box that
// has it, with the boxes in between: none when a border, padding or a
// block without lines comes first.
func firstFormattedLine(b *Box) (*line, *Box, []*Box) {
	var path []*Box
	for {
		if b.inlineFC {
			if len(b.lines) == 0 {
				return nil, nil, nil
			}
			return b.lines[0], b, path
		}
		var next *Box
		for _, k := range b.kids {
			if !k.outOfFlow() && !k.isFloat() && !emptyAnon(k) {
				next = k
				break
			}
		}
		if next == nil || next.kind != kBlock || next.fr != nil || next.b[0]+next.p[0] > 0 {
			return nil, nil, nil
		}
		path = append(path, next)
		b = next
	}
}

// emptyAnon tells that k is an anonymous block without lines around a
// piece of an inline box that a block in it splits: white space before
// or after the block, which a block in an inline formatting context
// would not have a line for.
func emptyAnon(k *Box) bool {
	if k.node != nil || k.pseudo != "" || k.kind != kBlock || !k.inlineFC || len(k.lines) > 0 || k.h != 0 {
		return false
	}
	for _, c := range k.kids {
		if c.kind == kInline && (c.noStart || c.noEnd) {
			return true
		}
	}
	return false
}

// lastFormattedLine is firstFormattedLine for the last line.
func lastFormattedLine(b *Box) (*line, *Box, []*Box) {
	var path []*Box
	for {
		if b.inlineFC {
			if len(b.lines) == 0 {
				return nil, nil, nil
			}
			return b.lines[len(b.lines)-1], b, path
		}
		var next *Box
		for i := len(b.kids) - 1; i >= 0; i-- {
			if k := b.kids[i]; !k.outOfFlow() && !k.isFloat() && !emptyAnon(k) {
				next = k
				break
			}
		}
		if next == nil || next.kind != kBlock || next.fr != nil || next.b[2]+next.p[2] > 0 {
			return nil, nil, nil
		}
		path = append(path, next)
		b = next
	}
}

// rootLineStyle returns the style of the root inline box of line ln of b:
// that of ::first-line on the first line, with the font size that
// text-fit scales the line to.
func rootLineStyle(b *Box, ln *line) *Style {
	st := b.st
	if ln.firstLine != nil {
		st = ln.firstLine
	}
	if b.st.TextFit.Mode == fitNone {
		return st
	}
	for _, fr := range ln.frags {
		if fr.kind == fText && fr.st != nil {
			from := b.st // the text is in the root inline box
			if fr.box != nil {
				from = fr.box.st
			}
			if s := fr.st.FontSize / max(from.FontSize, 0.01); s != 1 {
				return scaledStyle(st, s)
			}
			break
		}
	}
	return st
}
