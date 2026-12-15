package engine

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/maussoft/web4win/internal/css"
)

// Ruby layout (CSS Ruby 1), in the frame of the lines (see writing.go).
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
	ws    []bool // which annotations are intra-level white space
	rtc   bool   // from a ruby text container
	span  bool   // one annotation that spans all the bases
}

type rubySeg struct {
	bases  []rubyBase
	levels []rubyLevel
	rbc    *Box // the ruby base container of the bases, if any
}

// fixRuby pairs the children of ruby container b into columns.
func (bd *builder) fixRuby(b *Box) {
	var out []*Box // the boxes of the closed segments and the white space between them
	cur := &rubySeg{}
	last := 0 // 0: nothing yet, 1: a base, 2: an annotation
	var ws []*Box
	flush := func() {
		if len(cur.bases) > 0 || len(cur.levels) > 0 {
			seg := bd.rubySegment(b, cur)
			if c := cur.rbc; c != nil {
				// The base container stays around the columns, for
				// bidi.
				c.kids = seg
				for _, k := range seg {
					k.parent = c
				}
				seg = []*Box{c}
			}
			out = append(out, seg...)
		}
		cur = &rubySeg{}
	}
	inRBC := false
	// White space next to inline content that is not in a ruby base box is
	// part of the anonymous base around that content, but at the start and
	// the end of the ruby.
	addSpace := func() {
		if n := len(cur.bases); len(ws) > 0 && last == 1 && n > 0 && cur.bases[n-1].anon && len(cur.levels) == 0 && !(cur.rbc != nil && !inRBC) {
			cur.bases[n-1].boxes = append(cur.bases[n-1].boxes, ws...)
			ws = nil
		}
	}
	addBase := func(rb rubyBase) {
		addSpace()
		if rb.anon && len(ws) > 0 {
			rb.boxes, ws = append(ws, rb.boxes...), nil
		}
		if len(cur.levels) > 0 || cur.rbc != nil && !inRBC {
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
		addSpace()
		if rtc {
			ws = nil
			lv := rubyLevel{rtc: true}
			for _, c := range k.kids {
				switch {
				case c.st.Ruby == "ruby-text":
					lv.annos, lv.ws = append(lv.annos, c), append(lv.ws, false)
				case c.kind == kText && c.whitespaceOnly() && len(lv.annos) > 0:
					lv.annos, lv.ws = append(lv.annos, c), append(lv.ws, true)
				}
			}
			for len(lv.ws) > 0 && lv.ws[len(lv.ws)-1] {
				lv.annos, lv.ws = lv.annos[:len(lv.annos)-1], lv.ws[:len(lv.ws)-1]
			}
			if len(lv.annos) == 0 {
				lv.annos, lv.ws, lv.span = []*Box{k}, []bool{false}, true
			}
			cur.levels = append(cur.levels, lv)
		} else if n := len(cur.levels); n > 0 && !cur.levels[n-1].rtc && last == 2 {
			lv := &cur.levels[n-1]
			if len(ws) > 0 {
				// Intra-level white space.
				lv.annos, lv.ws = append(lv.annos, ws[0]), append(lv.ws, true)
			}
			lv.annos, lv.ws = append(lv.annos, k), append(lv.ws, false)
		} else {
			cur.levels = append(cur.levels, rubyLevel{annos: []*Box{k}, ws: []bool{false}})
		}
		ws = nil
		last = 2
	}
	var walk func(kids []*Box)
	walk = func(kids []*Box) {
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
				// A base container starts a segment.
				addSpace()
				if len(cur.bases) > 0 || len(cur.levels) > 0 {
					flush()
					out = append(out, ws...)
				}
				ws, last = nil, 0
				cur.rbc = k
				inRBC = true
				walk(k.kids)
				inRBC = false
			case k.kind == kInline && k.st.Ruby == "ruby-base":
				addBase(rubyBase{boxes: []*Box{k}})
			default:
				addBase(rubyBase{boxes: []*Box{k}, anon: true})
			}
		}
	}
	walk(b.kids)
	flush()
	for _, k := range out {
		k.parent = b
	}
	b.kids = out
}

// wrapMisparented wraps each run of ruby bases, annotations and their
// containers among the children of b that are not where they belong (in
// a ruby, or bases in a base container and annotations in an annotation
// container), with the white space between them, in an anonymous ruby
// container.
func (bd *builder) wrapMisparented(b *Box) {
	if b.st.Ruby == "ruby" {
		return
	}
	mis := func(k *Box) bool {
		if k.kind != kInline {
			return false
		}
		switch k.st.Ruby {
		case "ruby-base", "ruby-base-container":
			return b.st.Ruby != "ruby-base-container" || k.st.Ruby != "ruby-base"
		case "ruby-text", "ruby-text-container":
			return b.st.Ruby != "ruby-text-container" || k.st.Ruby != "ruby-text"
		}
		return false
	}
	if !slices.ContainsFunc(b.kids, mis) {
		return
	}
	var out []*Box
	for i := 0; i < len(b.kids); {
		if !mis(b.kids[i]) {
			out = append(out, b.kids[i])
			i++
			continue
		}
		end := i
		for j := i + 1; j < len(b.kids); j++ {
			k := b.kids[j]
			if mis(k) {
				end = j
			} else if k.kind != kText || strings.Trim(k.text, " \t\n\r\f") != "" {
				break
			}
		}
		st := b.st.inherit()
		st.Display, st.Ruby, st.UnicodeBidi = "inline", "ruby", "isolate"
		r := bd.newBox(kInline, nil, st)
		r.parent = b
		for _, k := range b.kids[i : end+1] {
			if k.kind == kText {
				// Preserved breaks in ruby are spaces.
				k.text = strings.ReplaceAll(k.text, "\n", " ")
			}
			k.parent = r
			r.kids = append(r.kids, k)
		}
		bd.fixRuby(r)
		out = append(out, r)
		i = end + 1
	}
	b.kids = out
}

// rubySegment returns the boxes of a segment: its columns, and its bases
// without annotations and the white space between them as they are.
func (bd *builder) rubySegment(ruby *Box, s *rubySeg) []*Box {
	span := -1 // the first level that spans the bases
	nested := true
	for i, lv := range s.levels {
		switch {
		case lv.span && span < 0:
			span = i
		case !lv.span && span >= 0:
			nested = false
		}
	}
	if span >= 0 {
		// A spanning annotation: the bases are one column. With levels
		// that do not span closer to the bases, they are paired with
		// those and that is the base of the column, as in nested ruby.
		inner := &rubySeg{bases: s.bases}
		var annos []*Box
		var levels []rubyLevel
		for i, lv := range s.levels {
			if nested && i < span {
				inner.levels = append(inner.levels, lv)
				continue
			}
			for _, a := range lv.annos {
				annos, levels = append(annos, a), append(levels, lv)
			}
		}
		var base []*Box
		if len(inner.levels) > 0 {
			base = bd.rubySegment(ruby, inner)
		} else {
			for _, b := range s.bases {
				base = append(base, b.boxes...)
			}
		}
		out := bd.rubyColumn(ruby, base, annos, levels)
		if len(inner.levels)%2 == 1 {
			// ruby-position: alternate goes on from the inner levels.
			for _, a := range out[len(out)-1].kids[1:] {
				a.rubyAlt = !a.rubyAlt
			}
		}
		return out
	}
	var out []*Box
	pair := func(boxes []*Box, annos []*Box) {
		for _, a := range annos {
			if a != nil {
				out = append(out, bd.rubyColumn(ruby, boxes, annos, s.levels)...)
				return
			}
		}
		if len(s.levels) > 0 && rubyText(boxes) != "" {
			// A base without annotations in a segment with them is a
			// column of its own too, which the line may break around.
			out = append(out, bd.rubyColumn(ruby, boxes, annos, s.levels)...)
			return
		}
		out = append(out, boxes...)
	}
	if len(s.levels) == 1 {
		// White space in the bases and in the annotations pairs with
		// white space, or else with nothing.
		lv := s.levels[0]
		i, j := 0, 0
		for i < len(s.bases) || j < len(lv.annos) {
			var b *rubyBase
			if i < len(s.bases) {
				b = &s.bases[i]
			}
			aws := j < len(lv.annos) && lv.ws[j]
			switch {
			case b != nil && j < len(lv.annos) && b.ws == aws:
				pair(b.boxes, []*Box{lv.annos[j]})
				i, j = i+1, j+1
			case b != nil && (b.ws || j >= len(lv.annos)):
				pair(b.boxes, []*Box{nil})
				i++
			default:
				pair(nil, []*Box{lv.annos[j]})
				j++
			}
		}
		return out
	}
	// The bases and the annotations of each level, paired by index, and
	// the white space after them, paired with that of the other levels.
	type part struct{ box, ws []*Box }
	split := func(n int, at func(int) ([]*Box, bool)) []part {
		var out []part
		for x := range n {
			boxes, ws := at(x)
			if ws && len(out) > 0 {
				out[len(out)-1].ws = append(out[len(out)-1].ws, boxes...)
			} else {
				out = append(out, part{box: boxes})
			}
		}
		return out
	}
	bases := split(len(s.bases), func(x int) ([]*Box, bool) { return s.bases[x].boxes, s.bases[x].ws })
	n := len(bases)
	levels := make([][]part, len(s.levels))
	for k, lv := range s.levels {
		levels[k] = split(len(lv.annos), func(x int) ([]*Box, bool) { return lv.annos[x : x+1], lv.ws[x] })
		n = max(n, len(levels[k]))
	}
	for i := range n {
		var base part
		if i < len(bases) {
			base = bases[i]
		}
		annos, ws := make([]*Box, len(levels)), make([]*Box, len(levels))
		for k, lv := range levels {
			if i < len(lv) {
				annos[k] = lv[i].box[0]
				if len(lv[i].ws) > 0 {
					ws[k] = lv[i].ws[0]
				}
			}
		}
		pair(base.box, annos)
		pair(base.ws, ws)
	}
	return out
}

// rubyColumn makes the column of a base and its annotations, one per
// level, nil where a level has none.
// The floats in it come first, out of the column: they float in the line
// the ruby is in.
func (bd *builder) rubyColumn(ruby *Box, base, annos []*Box, levels []rubyLevel) []*Box {
	var fl []*Box
	base = hoistFloats(base, &fl)
	for _, a := range annos {
		if a != nil {
			a.kids = hoistFloats(a.kids, &fl)
		}
	}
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
	bst.TextIndent = css.Px(0)
	bb := bd.newBox(kBlock, nil, bst)
	bb.inlineFC = true
	baseText := rubyRawText(base)
	col.rubyLone = loneSpace(base)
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
		if !levels[i].rtc {
			// ruby-position applies to the annotation container, which
			// an annotation without one gets anonymously from the ruby.
			ast.RubyPos = ruby.st.RubyPos
		}
		ast.TextAlign, ast.TextAlignLast = rubyTextAlign(a.st.RubyAlign), ""
		ast.TextIndent = css.Px(0)
		// The margins of the annotation across the line keep it from the
		// base and the line next to it.
		s := 0
		if a.st.WritingMode != "" && a.st.WritingMode != "horizontal-tb" {
			s = 1
		}
		ast.Padding[s], ast.Padding[s+2] = a.st.Margin[s], a.st.Margin[s+2]
		ab := bd.newBox(kBlock, nil, ast)
		ab.inlineFC = true
		ab.kids = []*Box{a}
		if t := rubyRawText(ab.kids); a.st.Visibility == "collapse" || strings.Trim(t, " \t\n\r\f") != "" && t == baseText && !strings.Contains(t, "￼") && len(annos) == 1 {
			// A collapsed annotation is there, but empty, and so is
			// one that is the same as its base.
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
			if t := rubyRawText(ab.kids); len(annos) == 1 && !strings.Contains(t, "￼") && strings.Trim(t, " \t\n\r\f") != "" && t == strings.TrimRight(baseText, " \t\n\r\f") && baseText != t && bb.st.WSCollapse == "" {
				// The same as its base but for collapsible white space
				// at the end of the base, which goes at the end of a
				// line: then it is hidden there.
				ab.rubyEndHide = ab.kids
			}
		}
		ab.rubyLone = loneSpace(ab.kids)
		ab.parent = col
		// Where alternate puts it: over, under, over, ...
		ab.rubyAlt = !over
		over = !over
		col.kids = append(col.kids, ab)
	}
	return append(fl, col)
}

// hoistFloats returns the boxes without the floats in them, in them or in
// their inline boxes, which it adds to fl.
func hoistFloats(boxes []*Box, fl *[]*Box) []*Box {
	var out []*Box
	for _, k := range boxes {
		switch {
		case k.isFloat():
			*fl = append(*fl, k)
			continue
		case k.kind == kInline:
			k.kids = hoistFloats(k.kids, fl)
		}
		out = append(out, k)
	}
	return out
}

// rubyText returns the text of the boxes, without collapsible white space
// at either end.
func rubyText(boxes []*Box) string {
	return strings.Trim(rubyRawText(boxes), " \t\n\r\f")
}

// rubyRawText returns the text of the boxes, with an object replacement
// character for each box that is not text.
func rubyRawText(boxes []*Box) string {
	var sb strings.Builder
	var walk func(ks []*Box)
	walk = func(ks []*Box) {
		for _, k := range ks {
			switch k.kind {
			case kText:
				sb.WriteString(k.text)
			case kInline:
				walk(k.kids)
			default:
				sb.WriteString("￼")
			}
		}
	}
	walk(boxes)
	return sb.String()
}

// loneSpace keeps the white space of a base or annotation that has only
// white space as a space, which a line of its own would drop. It reports
// whether that is collapsible.
func loneSpace(boxes []*Box) bool {
	var texts []*Box
	var walk func(ks []*Box) bool
	walk = func(ks []*Box) bool {
		for _, k := range ks {
			switch {
			case k.kind == kText && k.whitespaceOnly():
				texts = append(texts, k)
			case k.kind == kInline:
				if !walk(k.kids) {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	if !walk(boxes) || len(texts) == 0 {
		return false
	}
	lone := !texts[0].st.preserveSpaces()
	for i, t := range texts {
		t.text = ""
		if i == 0 {
			st := *t.st
			st.WSCollapse = "preserve"
			t.st, t.text = &st, " "
		}
	}
	return lone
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
	w, trail := l.rubyColumnWidth(c)
	// The letter-spacing after the base is outside the column, which
	// the annotations are centred in.
	c.w, c.m[1] = w, trail
	c.x = c.m[3] + c.b[3] + c.p[3]
	c.y = c.m[0] + c.b[0] + c.p[0]
	c.floatList = &floats{}
	mc := margins{}
	for _, a := range c.kids[1:] {
		if a.rubyEndHide != nil {
			a.kids = a.rubyEndHide
			if c.rubyAtEnd {
				a.kids = nil
			}
		}
	}
	l.layoutChildren(c, -1, &mc, c.floatList, false)
	base := c.kids[0]
	shift(base, 0, c.y-base.y)
	if !base.hasBase {
		// An empty base still has the height of a line.
		f := l.font(base.st)
		a, d := base.fontExtent(f)
		lh := base.st.lineHeightPx(f.LineHeight())
		base.h = lh
		base.baseline = base.y + (lh-(a+d))/2 + a
		base.lastBase, base.hasBase = base.baseline, true
	}
	c.h = base.h
	c.hasBase, c.baseline, c.lastBase = base.hasBase, base.baseline, base.lastBase
	top, bottom := rubyBaseEdges(l, base)
	over, under := top, bottom
	for _, a := range c.kids[1:] {
		mb := a.marginBox()
		// ruby-position, which can be that of ::first-line.
		if a.st.RubyPos == "under" || a.st.RubyPos == "" && a.rubyAlt {
			shift(a, 0, under-mb.Y)
			under += mb.H
		} else {
			over -= mb.H
			shift(a, 0, over-mb.Y)
		}
	}
	emphOutside(base, over, under)
	c.rubyReach = [2]float64{over - c.y, under - (c.y + c.h)}
	c.rubyOver = min(0, over-c.y)
	c.rubyBelow = max(0, under-(c.y+c.h))
}

// emphOutside puts the emphasis marks of the text of base, also in ruby
// nested in it, outside its annotations, which reach up to over and down
// to under.
func emphOutside(base *Box, over, under float64) {
	for _, ln := range base.lines {
		for i := range ln.frags {
			fr := &ln.frags[i]
			if fr.kind == fAtomic && fr.box != nil && fr.box.rubyCol {
				emphOutside(fr.box.kids[0], over, under)
				continue
			}
			if fr.kind != fText || fr.font == nil || fr.st.EmphStyle == "" {
				continue
			}
			if emphUnder(fr.st) {
				fr.emphOut = max(fr.emphOut, under-(fr.y+fr.font.Descent()))
			} else {
				fr.emphOut = max(fr.emphOut, fr.y-fr.font.Ascent()-over)
			}
		}
	}
}

// rubyColumnWidth returns the width of ruby column c, that of its widest
// part (whose intrinsic width leaves out the letter-spacing after its
// last letter), and that letter-spacing of its base.
func (l *layouter) rubyColumnWidth(c *Box) (w, trail float64) {
	for _, k := range c.kids {
		_, mx := l.intrinsic(k)
		w = max(w, mx)
	}
	return w, trailingSpacing(c.kids[0])
}

// trailingSpacing returns the letter-spacing after the last letter of
// the inline content of b.
func trailingSpacing(b *Box) float64 {
	for i := len(b.kids) - 1; i >= 0; i-- {
		k := b.kids[i]
		switch {
		case k.kind == kText && !k.whitespaceOnly():
			return k.st.LetterSpacing
		case k.kind == kText || k.outOfFlow() || k.isFloat():
		case k.kind == kInline:
			if len(k.kids) > 0 {
				return trailingSpacing(k)
			}
		default:
			return 0
		}
	}
	return 0
}

// rubyBaseEdges returns the top and the bottom of the content area of the
// text of a base, which its annotations go above and below, and of the
// annotations of the ruby nested in it.
func rubyBaseEdges(l *layouter, base *Box) (float64, float64) {
	top, bottom := math.Inf(1), math.Inf(-1)
	for _, ln := range base.lines {
		for _, fr := range ln.frags {
			if fr.kind == fAtomic && fr.box != nil && fr.box.rubyCol {
				c := fr.box
				t, b := rubyBaseEdges(l, c.kids[0])
				top = min(top, t, c.y+c.rubyReach[0])
				bottom = max(bottom, b, c.y+c.h+c.rubyReach[1])
				continue
			}
			if fr.kind != fText || fr.font == nil {
				continue
			}
			top = min(top, fr.y-fr.font.Ascent())
			bottom = max(bottom, fr.y+fr.font.Descent())
		}
	}
	if math.IsInf(top, 1) {
		f := l.font(base.st)
		bl := base.baseline
		if len(base.lines) > 0 {
			bl = base.lines[0].baseline
		}
		a, d := base.fontExtent(f)
		return bl - a, bl + d
	}
	return top, bottom
}

// Breaking within bases (CSS Ruby 1 3.4.2): a ruby column that does not
// fit in its line breaks where its base may break and where each of its
// annotations may, into two columns. The annotations break where the
// part before is the closest to the part of the base before.

// rubyBreak is where the content of a base or an annotation may break: x
// from its start, without the white space there, after the text box at,
// at byte off of its text, or after the box at when off is -1.
type rubyBreak struct {
	x   float64
	at  *Box
	off int
}

// rubyBreaks returns where the content of block b of a ruby column may
// break, and its width.
func (l *layouter) rubyBreaks(b *Box) ([]rubyBreak, float64) {
	// The base or annotation itself wraps as the ruby does.
	st, edge := b.st, l.edgeWrap
	ns := *st
	ns.NoWrap = b.parent.st.NoWrap
	b.st, l.edgeWrap = &ns, true
	items := l.itemize(b, true)
	b.st, l.edgeWrap = st, edge
	var out []rubyBreak
	x, solid := 0.0, 0.0
	count := map[*Box]int{}    // the characters of each text box so far
	more := func(n int) bool { // there is content after item n
		for _, it := range items[n+1:] {
			if it.kind == itAtomic || it.kind == itText && strings.TrimFunc(it.text, isWS) != "" {
				return true
			}
		}
		return false
	}
	for n, it := range items {
		x += it.w
		if it.kind == itAtomic || it.kind == itText || it.kind == itSpace && !it.collapsible {
			solid = x
		}
		if it.src != nil {
			for _, r := range it.text {
				if !isWS(r) {
					count[it.src]++
				}
			}
		}
		if !it.breakAfter || !more(n) {
			continue
		}
		switch {
		case it.src != nil:
			out = append(out, rubyBreak{solid, it.src, textOffset(it.src.text, count[it.src])})
		case it.kind == itAtomic || it.kind == itClose:
			out = append(out, rubyBreak{solid, it.box, -1})
		}
	}
	return out, x
}

// textOffset returns the byte offset in s after its first n characters
// other than white space and soft hyphens.
func textOffset(s string, n int) int {
	if n == 0 {
		return 0
	}
	for i, r := range s {
		if isWS(r) || r == 0xad {
			continue
		}
		if n--; n == 0 {
			return i + utf8.RuneLen(r)
		}
	}
	return len(s)
}

// breakRubyColumn breaks ruby column c, laid out, into two columns whose
// first fits in room, at the last place where it does; with force, at
// the first place when it fits nowhere. It returns nil when c cannot
// break.
func (l *layouter) breakRubyColumn(c *Box, room float64, force bool) (*Box, *Box) {
	bbs, bw := l.rubyBreaks(c.kids[0])
	if len(bbs) == 0 || bw <= 0 {
		return nil, nil
	}
	type anno struct {
		bs []rubyBreak
		w  float64
	}
	annos := make([]anno, len(c.kids)-1)
	for i, a := range c.kids[1:] {
		if len(a.kids) == 0 {
			continue
		}
		annos[i].bs, annos[i].w = l.rubyBreaks(a)
		if len(annos[i].bs) == 0 {
			return nil, nil
		}
	}
	for n := len(bbs) - 1; n >= 0; n-- {
		cut := bbs[n]
		cuts := make([]*rubyBreak, len(annos))
		est := cut.x
		for i, a := range annos {
			// The annotation breaks closest to the same part of it.
			target := cut.x / bw * a.w
			for k := range a.bs {
				if cuts[i] == nil || math.Abs(a.bs[k].x-target) < math.Abs(cuts[i].x-target) {
					cuts[i] = &a.bs[k]
				}
			}
			if cuts[i] != nil {
				est = max(est, cuts[i].x)
			}
		}
		last := n == 0 && force
		if est > room+0.01 && !last {
			continue
		}
		h, r := splitRubyColumn(c, cut, cuts)
		l.layoutRubyColumn(h)
		if h.marginBox().W > room+0.01 && !last {
			continue
		}
		l.layoutRubyColumn(r)
		return h, r
	}
	return nil, nil
}

// splitRubyColumn splits ruby column c into two, with its base broken at
// cut and each annotation at cuts, or empty in both where it is nil.
func splitRubyColumn(c *Box, cut rubyBreak, cuts []*rubyBreak) (*Box, *Box) {
	h, r := rubyShell(c), rubyShell(c)
	h.rubyWS[0], r.rubyWS[1] = c.rubyWS[0], c.rubyWS[1]
	h.rubyKeep, r.rubyKeep = h.rubyWS, r.rubyWS
	for i, k := range c.kids {
		hk, rk := rubyShell(k), rubyShell(k)
		at := &cut
		if i > 0 {
			at = cuts[i-1]
		}
		if at != nil {
			hk.kids, rk.kids, _ = splitBoxes(k.kids, at.at, at.off)
			for _, x := range hk.kids {
				x.parent = hk
			}
			for _, x := range rk.kids {
				x.parent = rk
			}
		}
		hk.parent, rk.parent = h, r
		h.kids, r.kids = append(h.kids, hk), append(r.kids, rk)
	}
	return h, r
}

// splitBoxes splits the inline content kids after the box at, or at byte
// off of its text when it is a text box: the inline boxes that the break
// is in are split in two, the first without its end edge and the second
// without its start edge.
func splitBoxes(kids []*Box, at *Box, off int) (head, rest []*Box, ok bool) {
	for i, k := range kids {
		var hk, rk *Box
		switch {
		case k == at && (off < 0 || off >= len(k.text)):
			return slices.Clone(kids[:i+1]), slices.Clone(kids[i+1:]), true
		case k == at && off == 0:
			return slices.Clone(kids[:i]), slices.Clone(kids[i:]), true
		case k == at:
			hk, rk = rubyShell(k), rubyShell(k)
			hk.text, rk.text = k.text[:off], k.text[off:]
		case k.kind == kInline:
			h, r, ok := splitBoxes(k.kids, at, off)
			if !ok {
				continue
			}
			hk, rk = rubyShell(k), rubyShell(k)
			hk.kids, rk.kids = h, r
			hk.noEnd, rk.noStart = true, true
			for _, x := range h {
				x.parent = hk
			}
			for _, x := range r {
				x.parent = rk
			}
		default:
			continue
		}
		head = append(slices.Clone(kids[:i]), hk)
		rest = append([]*Box{rk}, kids[i+1:]...)
		return head, rest, true
	}
	return nil, nil, false
}

// rubyShell returns a box like k, without content and layout.
func rubyShell(k *Box) *Box {
	return &Box{kind: k.kind, node: k.node, st: k.st, text: k.text, textOf: k.textOf, pseudo: k.pseudo,
		inlineFC: k.inlineFC, rubyCol: k.rubyCol, rubyLone: k.rubyLone, rubyAlt: k.rubyAlt, noStart: k.noStart, noEnd: k.noEnd,
		cssHeight: -1, colSpan: 1, rowSpan: 1}
}

// splitRubyItem breaks the ruby column of item i of a line, which has
// room for it, as breakRubyColumn does, into an item for each piece. The
// items of the lines after the first, later, get them too.
func (l *layouter) splitRubyItem(items, later *[]item, i int, room float64, force, rtl bool) bool {
	it := (*items)[i]
	h, r := l.breakRubyColumn(it.box, room, force)
	if h == nil {
		return false
	}
	hi, ri := it, it
	hi.box, hi.w, hi.breakAfter = h, h.marginBox().W, true
	ri.box, ri.w = r, r.marginBox().W
	prepOverhang(&hi, rtl)
	prepOverhang(&ri, rtl)
	if *later != nil && len(*later) == len(*items) {
		(*later)[i] = hi
		*later = slices.Insert(*later, i+1, ri)
	}
	(*items)[i] = hi
	*items = slices.Insert(*items, i+1, ri)
	return true
}

// splitRubyBack breaks the last ruby column of the line li that is after
// its last break opportunity at, which overflows avail, so that the line
// can end with its first piece. It returns the index in li of that piece,
// or -1 when there is no such column or it does not break.
func (l *layouter) splitRubyBack(items, later *[]item, li []int, at int, stack []*Box, avail float64, rtl bool) int {
	for j := len(li) - 1; j > at; j-- {
		it := &(*items)[li[j]]
		if it.kind != itAtomic || !it.box.rubyCol {
			continue
		}
		w, ends := 0.0, 0.0
		for _, k := range stack {
			w += k.cloneOpen
			ends += k.cloneClose
		}
		for _, n := range li[:j] {
			p := &(*items)[n]
			w += p.w
			switch p.kind {
			case itOpen:
				ends += p.box.cloneClose
			case itClose:
				ends -= p.box.cloneClose
			}
		}
		if l.splitRubyItem(items, later, li[j], avail-w-ends, false, rtl) {
			return j
		}
		return -1
	}
	return -1
}
