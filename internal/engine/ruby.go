package engine

import "math"

// Ruby layout (CSS Ruby 1), in horizontal writing modes.
//
// The children of a ruby container are paired: each base with the
// annotations of the same index in each level. A base with annotations
// becomes a ruby column, an atomic inline that holds the base as an
// anonymous block and an anonymous block for each annotation. The column
// lines up with the line by the baseline of its base, and its box is that
// of the base: the annotations stick out above or below it, and the line
// grows to hold them. Bases without annotations and the white space
// between segments stay in the ruby container as plain inline content.

// rubyBase is a base of a ruby segment: its boxes, or white space between
// bases.
type rubyBase struct {
	boxes []*Box
	ws    bool // inter-base white space
	anon  bool // inline content that is not in a ruby base box
}

// rubyLevel is a level of annotations of a segment.
type rubyLevel struct {
	annos []*Box
	rtc   bool // from a ruby text container
	span  bool // one annotation that spans all the bases
}

type rubySeg struct {
	bases  []rubyBase
	levels []rubyLevel
}

// fixRuby pairs the children of ruby container b into columns.
func (bd *builder) fixRuby(b *Box) {
	var out []*Box // the boxes of the closed segments and the white space between them
	cur := &rubySeg{}
	last := 0 // 0: nothing yet, 1: a base, 2: an annotation
	var ws []*Box
	flush := func() {
		if len(cur.bases) > 0 || len(cur.levels) > 0 {
			out = append(out, bd.rubySegment(b, cur)...)
		}
		cur = &rubySeg{}
	}
	addBase := func(rb rubyBase) {
		if len(cur.levels) > 0 {
			flush()
			if len(ws) > 0 {
				// White space between segments is content of its own.
				out = append(out, ws...)
			}
		} else if len(ws) > 0 && last == 1 {
			cur.bases = append(cur.bases, rubyBase{boxes: ws, ws: true})
		}
		ws = nil
		if rb.anon && len(cur.bases) > 0 {
			if p := &cur.bases[len(cur.bases)-1]; p.anon {
				p.boxes = append(p.boxes, rb.boxes...)
				last = 1
				return
			}
		}
		cur.bases = append(cur.bases, rb)
		last = 1
	}
	addAnno := func(k *Box, rtc bool) {
		ws = nil
		if rtc {
			lv := rubyLevel{rtc: true}
			for _, c := range k.kids {
				if c.st.Ruby == "ruby-text" {
					lv.annos = append(lv.annos, c)
				}
			}
			if len(lv.annos) == 0 {
				lv.annos, lv.span = []*Box{k}, true
			}
			cur.levels = append(cur.levels, lv)
		} else if n := len(cur.levels); n > 0 && !cur.levels[n-1].rtc {
			cur.levels[n-1].annos = append(cur.levels[n-1].annos, k)
		} else {
			cur.levels = append(cur.levels, rubyLevel{annos: []*Box{k}})
		}
		last = 2
	}
	var walk func(kids []*Box, inRBC bool)
	walk = func(kids []*Box, inRBC bool) {
		for _, k := range kids {
			switch {
			case k.kind == kText && k.whitespaceOnly():
				if last != 0 {
					ws = append(ws, k)
				}
			case k.kind == kInline && k.st.Ruby == "ruby-text":
				addAnno(k, false)
			case k.kind == kInline && k.st.Ruby == "ruby-text-container":
				addAnno(k, true)
			case k.kind == kInline && k.st.Ruby == "ruby-base-container" && !inRBC:
				if len(cur.levels) > 0 {
					addBase(rubyBase{})
					cur.bases = cur.bases[:0]
				}
				walk(k.kids, true)
			case k.kind == kInline && k.st.Ruby == "ruby-base":
				addBase(rubyBase{boxes: []*Box{k}})
			default:
				addBase(rubyBase{boxes: []*Box{k}, anon: true})
			}
		}
	}
	walk(b.kids, false)
	flush()
	for _, k := range out {
		k.parent = b
	}
	b.kids = out
}

// rubySegment returns the boxes of a segment: its columns, and its bases
// without annotations and the white space between them as they are.
func (bd *builder) rubySegment(ruby *Box, s *rubySeg) []*Box {
	span := false
	for _, lv := range s.levels {
		if lv.span {
			span = true
		}
	}
	if span {
		// A spanning annotation: the bases are one column.
		var all []*Box
		for _, b := range s.bases {
			all = append(all, b.boxes...)
		}
		var annos []*Box
		for _, lv := range s.levels {
			annos = append(annos, lv.annos...)
		}
		return []*Box{bd.rubyColumn(ruby, all, annos, s.levels)}
	}
	n := 0
	for _, b := range s.bases {
		if !b.ws {
			n++
		}
	}
	for _, lv := range s.levels {
		n = max(n, len(lv.annos))
	}
	var out []*Box
	i := 0
	emit := func(boxes []*Box) {
		var annos []*Box
		for _, lv := range s.levels {
			if i < len(lv.annos) {
				annos = append(annos, lv.annos[i])
			} else {
				annos = append(annos, nil)
			}
		}
		i++
		has := false
		for _, a := range annos {
			if a != nil {
				has = true
			}
		}
		if !has {
			out = append(out, boxes...)
			return
		}
		out = append(out, bd.rubyColumn(ruby, boxes, annos, s.levels))
	}
	for _, b := range s.bases {
		if b.ws {
			out = append(out, b.boxes...)
			continue
		}
		emit(b.boxes)
	}
	for i < n {
		emit(nil)
	}
	return out
}

// rubyColumn makes the column of a base and its annotations, one per
// level, nil where a level has none.
func (bd *builder) rubyColumn(ruby *Box, base, annos []*Box, levels []rubyLevel) *Box {
	cst := ruby.st.inherit()
	cst.Display = "inline-block"
	col := bd.newBox(kBlock, nil, cst)
	col.rubyCol = true
	bst := ruby.st.inherit()
	bst.Display, bst.NoWrap = "block", true
	if len(base) == 1 && base[0].st.Ruby == "ruby-base" {
		bst.RubyAlign = base[0].st.RubyAlign
	}
	bst.TextAlign, bst.TextAlignLast = rubyTextAlign(bst.RubyAlign), ""
	bb := bd.newBox(kBlock, nil, bst)
	bb.inlineFC = true
	if len(base) == 0 {
		// An empty base still has the height of a line.
		t := bd.newBox(kText, nil, textStyle(bst))
		t.text = "​"
		base = []*Box{t}
	}
	bb.kids = base
	for _, k := range base {
		k.parent = bb
	}
	bb.parent = col
	col.kids = []*Box{bb}
	over := true
	for i, a := range annos {
		if a == nil {
			continue
		}
		ast := a.st.inherit()
		ast.Display = "block"
		ast.TextAlign, ast.TextAlignLast = rubyTextAlign(a.st.RubyAlign), ""
		// The vertical margins of the annotation keep it from the base
		// and the line next to it.
		ast.Padding[0], ast.Padding[2] = a.st.Margin[0], a.st.Margin[2]
		ab := bd.newBox(kBlock, nil, ast)
		ab.inlineFC = true
		ab.kids = []*Box{a}
		if a.st.Visibility == "collapse" {
			// A collapsed annotation is there, but empty.
			ab.kids = nil
		} else if levels[i].span && levels[i].rtc {
			// The container itself is the annotation; its inline
			// content goes in it as it is.
			ab.kids = a.kids
			for _, k := range a.kids {
				k.parent = ab
			}
		} else {
			a.parent = ab
		}
		ab.parent = col
		switch a.st.RubyPos {
		case "under":
			ab.rubyUnder = true
		case "":
			// alternate: over, under, over, ...
			ab.rubyUnder = !over
		}
		over = !over
		col.kids = append(col.kids, ab)
	}
	return col
}

// rubyTextAlign is the text-align that lines up the content of a base or
// annotation as ruby-align says.
func rubyTextAlign(a string) string {
	switch a {
	case "start":
		return "start"
	case "center":
		return "center"
	case "space-between":
		return "ruby-between"
	}
	return "ruby-around"
}

// layoutRubyColumn lays out ruby column c: the base and the annotations as
// wide as the widest of them, the annotations over or under the base.
func (l *layouter) layoutRubyColumn(c *Box) {
	l.resolveEdges(c, 0)
	_, w := l.intrinsic(c)
	c.w = w
	c.x = c.m[3] + c.b[3] + c.p[3]
	c.y = c.m[0] + c.b[0] + c.p[0]
	c.floatList = &floats{}
	mc := margins{}
	l.layoutChildren(c, -1, &mc, c.floatList, false)
	base := c.kids[0]
	shift(base, 0, c.y-base.y)
	c.h = base.h
	c.hasBase, c.baseline, c.lastBase = base.hasBase, base.baseline, base.lastBase
	top, bottom := rubyBaseEdges(l, base)
	over, under := top, bottom
	for _, a := range c.kids[1:] {
		mb := a.marginBox()
		if a.rubyUnder {
			shift(a, 0, under-mb.Y)
			under += mb.H
		} else {
			over -= mb.H
			shift(a, 0, over-mb.Y)
		}
	}
	c.rubyOver = min(0, over-c.y)
	c.rubyBelow = max(0, under-(c.y+c.h))
}

// rubyBaseEdges returns the top and the bottom of the content area of the
// text of a base, which its annotations go above and below.
func rubyBaseEdges(l *layouter, base *Box) (float64, float64) {
	top, bottom := math.Inf(1), math.Inf(-1)
	for _, ln := range base.lines {
		for _, fr := range ln.frags {
			if fr.kind != fText || fr.font == nil {
				continue
			}
			top = min(top, fr.y-fr.font.Ascent())
			bottom = max(bottom, fr.y+fr.font.Descent())
		}
	}
	if math.IsInf(top, 1) {
		f := l.font(base.st)
		bl := base.y
		if len(base.lines) > 0 {
			bl = base.lines[0].baseline
		}
		return bl - f.Ascent(), bl + f.Descent()
	}
	return top, bottom
}
