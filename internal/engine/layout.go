package engine

import (
	"image"
	"math"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
	"golang.org/x/net/html/atom"
)

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }
func itoa(i int) string     { return strconv.Itoa(i) }

// layouter holds the state of one layout pass.
type layouter struct {
	lineWrap *Box      // the ::first-line box of the line being finished
	clearCtx *clearCtx // set while clearance is computed
	// The floats that have the style of a ::first-line.
	firstLineDone map[*Box]bool
	quirks        bool    // the document is in quirks mode
	intrAt        *Box    // the box whose intrinsic sizes intrinsicAt measures,
	intrAtW       float64 // in a containing block this wide
	doc           *Document
	fonts         FontSource
	fcache        map[string]Font
	combinedSt    map[*Style]*Style     // see combinedStyle
	markerSts     map[markerKey]*Style  // see markerStyle
	trimFonts     map[trimKey]*trimFont // the fonts of trimmed punctuation, see punctOf
	blanks        map[blankKey]int      // see blankHalf
	restyled      bool                  // the inline content has other styles for a moment, see itemize
	freeItems     [][]item              // the room of items that are done with, see itemize
	posSynth      map[*Style]*Style     // the styles of synthesized super- and subscripts, see positionSynth
	smallCaps     map[*Style]*Style     // the styles of synthesized small capitals, see capsSynth
	vw, vh        float64
	scale         float64
	abs           []*Box  // absolutely positioned boxes, laid out at the end
	inlineLeft    int     // the items that breakLines left for after the clamp point
	balanceEll    float64 // the width of the block ellipsis that balanced lines make room for
	balanceTrial  bool    // lines are laid out to find how to balance them
	root          *Box
	depth         int
	flexStruts    map[*Box]float64   // collapsed flex items: the cross size of their lines
	clamp         *clampCtx          // the line-clamp container whose lines are laid out
	ellLine       bool               // the line being finished has only a block ellipsis, see ellipsisBesideFloats
	spanCtx       *Box               // the multi-column container whose content is laid out, for spanners
	frag          *fragCtx           // how that container breaks its content
	spanned       [][3]float64       // where the spanners laid out so far start, their height with the margin below, and where their border box ends
	afterSpan     bool               // a spanner was the last box laid out, its bottom margin is pending
	measureCell   *Box               // the cell of a table with a height whose rows are measured
	edgeWrap      bool               // itemizing a ruby base or annotation to break it: inline box edges break as their nearest common ancestor allows, see rubyBreaks
	views         map[viewKey]*Style // the styles as frames see them, see view
	pk            wmode              // the orientation of the frame of the page
	edgeW         map[*Box]float64   // what the percentages of the edges of frame roots are of, while laid out
	roomOf        *Box               // the absolutely positioned frame root that is laid out,
	roomW         float64            // and the room for its margin box in its inline axis
	frameH        map[*Box]float64   // the heights of their containing blocks in their own frames, or -1
	pvw, pvh      float64            // the size of the viewport on the page, where vw and vh are that of the frame of the page
	// How far ruby over the first line of a block lowers its baseline
	// under an initial letter raised above it, which takes that room
	// from the lines the letter pushes down, see alignLetter.
	letterUp map[*Box]float64
}

func (l *layouter) font(st *Style) Font {
	if st.FontSize < 0.5 {
		return zeroFont{}
	}
	d := l.doc.fontDesc(st, l.fonts)
	d.Size = math.Round(max(1, st.FontSize))
	mode := st.orientVert()
	if mode != vertNone && d.Web == nil {
		d.Lang = st.fx.lang // which font has the ideographs depends on it
	}
	var buf [256]byte
	k := d.appendKey(buf[:0])
	if mode != vertNone {
		k = append(append(k, '|', 'v', '0'+byte(mode)), d.Lang...)
	}
	f, ok := l.fcache[string(k)]
	if !ok {
		f = l.fonts.Font(d)
		if mode != vertNone {
			vf := &vertFont{Font: f, up: f, mode: mode, em: d.Size}
			if _, ok := f.(SubstitutionChecker); ok || d.Web != nil {
				// With the glyphs of the font for vertical text.
				if d.Web != nil {
					d.Features = l.doc.fontFeatures(st, true)
				} else {
					d.Features = strings.TrimPrefix(d.Features+",vert=1", ",")
				}
				d.Upright = true
				vf.up = l.fonts.Font(d)
			}
			f = vf
		}
		l.fcache[string(k)] = f
	}
	return f
}

// XHeighter is a Font that knows its x-height.
type XHeighter interface {
	XHeight() float64
}

// halfXHeight is half the x-height of the font of st, which
// vertical-align: middle uses; without a known one, a quarter em.
func (l *layouter) halfXHeight(st *Style) float64 {
	if xh, ok := l.font(st).(XHeighter); ok {
		if v := xh.XHeight(); v > 0 {
			return v / 2
		}
	}
	return st.FontSize * 0.25
}

// zeroFont is the font of font-size: 0: its text takes no room and is not
// drawn.
type zeroFont struct{}

func (zeroFont) Ascent() float64        { return 0 }
func (zeroFont) Descent() float64       { return 0 }
func (zeroFont) LineHeight() float64    { return 0 }
func (zeroFont) Width(s string) float64 { return 0 }

// ---- margins ----

// margins collects adjoining vertical margins that collapse into one.
type margins struct {
	pos, neg float64
	waiting  []*Box // boxes whose top is where the margins end
	// Floats placed, on the left and right, where these margins start.
	adjLeft, adjRight bool
	// Those floats, which move with where the margins end.
	floats []pendFloat
}

// pendFloat is a float placed at y while the margins before it were not
// resolved.
type pendFloat struct {
	fl    *floats
	i     int
	y     float64
	in    *Box // the block it is in
	fixed bool // it does not move
}

// pend records the floats from fl.list[n:], placed at y in b.
func (m *margins) pend(fl *floats, n int, y float64, b *Box) {
	m.adjoins(fl.list[n:])
	for i := n; i < len(fl.list); i++ {
		m.floats = append(m.floats, pendFloat{fl: fl, i: i, y: y, in: b})
	}
}

// fix keeps the floats in b where they are: when margins collapse through
// b between its siblings, its top is where it would be with a bottom
// border.
func (m *margins) fix(b *Box) {
	for i := range m.floats {
		if m.floats[i].in == b {
			m.floats[i].fixed = true
		}
	}
}

// settle moves the pending floats to y, where the margins end, and keeps
// them there. A float that went where it was asked goes to y; one that
// went lower, below others, moves with the first.
func (m *margins) settle(y float64) {
	first := math.NaN()
	for _, p := range m.floats {
		if p.fixed || p.i >= len(p.fl.list) {
			continue
		}
		f := &p.fl.list[p.i]
		dy := y - p.y
		if math.IsNaN(first) {
			first = dy
		} else if math.Abs(f.r.Y-p.y) > 0.01 {
			dy = first
		}
		if math.Abs(dy) > 0.01 {
			if f.box != nil {
				shift(f.box, 0, dy)
			}
			f.r.Y += dy
		}
	}
	m.floats = nil
}

// adjoins marks that floats were placed where the margins start.
func (m *margins) adjoins(list []floatBox) {
	for _, f := range list {
		if f.left {
			m.adjLeft = true
		} else {
			m.adjRight = true
		}
	}
}

func (m *margins) add(v float64) {
	if v > 0 {
		m.pos = max(m.pos, v)
	} else {
		m.neg = min(m.neg, v)
	}
}

func (m *margins) val() float64 { return m.pos + m.neg }

// resolve ends the collapsing at y and returns where the content starts.
func (m *margins) resolve(y float64) float64 {
	ny := y + m.val()
	for _, w := range m.waiting {
		// The relative offsets of the empty blocks around it, and its
		// own, move it from there.
		w.y = ny
		for a := w; a != nil && containsBox(m.waiting, a); a = a.parent {
			w.y += a.throughRel
		}
	}
	m.settle(ny)
	*m = margins{}
	return ny
}

// ---- floats ----

type floatBox struct {
	r     Rect // margin box
	left  bool
	box   *Box
	shape *floatShape // the float area of shape-outside, nil for the margin box
}

type floats struct {
	list   []floatBox
	minY   float64 // a float may not be placed above an earlier one
	hasMin bool
}

// space returns the horizontal room between x0 and x1 that floats leave
// for something of height h at y.
func (f *floats) space(y, h, x0, x1 float64) (float64, float64) {
	return f.room(y, h, x0, x1, false)
}

// shaped tells whether a float has shape-outside.
func (f *floats) shaped() bool {
	if f == nil {
		return false
	}
	for _, fb := range f.list {
		if fb.shape != nil {
			return true
		}
	}
	return false
}

// lineSpace is space for a line box: a float with shape-outside leaves
// the room beside its float area, not its margin box.
func (f *floats) lineSpace(y, h, x0, x1 float64) (float64, float64) {
	if !f.shaped() {
		return f.room(y, h, x0, x1, false)
	}
	h = max(h, 0.01)
	for _, fb := range f.list {
		if fb.shape != nil {
			if fb.r.Y < y+h && fb.r.Bottom() > y {
				if lo, hi, ok := fb.shape.extent(y-fb.r.Y, y+h-fb.r.Y); ok {
					if fb.left {
						x0 = max(x0, fb.r.X+hi)
					} else {
						x1 = min(x1, fb.r.X+lo)
					}
				}
			}
			continue
		}
		if fb.r.Y < y+h && fb.r.Bottom() > y && fb.r.H > 0 || fb.r.H == 0 && fb.r.Y > y && fb.r.Y < y+h {
			if fb.left {
				x0 = max(x0, fb.r.Right())
			} else {
				x1 = min(x1, fb.r.X)
			}
		}
	}
	return x0, x1
}

// avoid is space for a box that avoids floats: it does not avoid one with
// an empty margin box.
func (f *floats) avoid(y, h, x0, x1 float64) (float64, float64) {
	return f.room(y, h, x0, x1, true)
}

func (f *floats) room(y, h, x0, x1 float64, skipEmpty bool) (float64, float64) {
	if f == nil {
		return x0, x1
	}
	h = max(h, 0.01)
	for _, fb := range f.list {
		if skipEmpty && fb.r.W <= 0 {
			continue
		}
		// A float without height is in the way of a line across it.
		if fb.r.Y < y+h && fb.r.Bottom() > y && fb.r.H > 0 || fb.r.H == 0 && fb.r.Y > y && fb.r.Y < y+h {
			if fb.left {
				x0 = max(x0, fb.r.Right())
			} else {
				x1 = min(x1, fb.r.X)
			}
		}
	}
	return x0, x1
}

// sides tells whether there are floats on the left and on the right
// between y and y+h, even ones without width.
func (f *floats) sides(y, h float64) (left, right bool) {
	if f == nil {
		return
	}
	h = max(h, 0.01)
	for _, fb := range f.list {
		if fb.r.Y < y+h && fb.r.Bottom() > y && fb.r.H > 0 {
			if fb.left {
				left = true
			} else {
				right = true
			}
		}
	}
	return
}

// lineNextY is nextY for a line of height h that does not fit at y: where
// a float with shape-outside is beside it, the room can change at any y,
// so the line moves down a pixel at a time, or to the end of the float
// area.
func (f *floats) lineNextY(y, h float64) float64 {
	ny := f.nextY(y)
	h = max(h, 0.01)
	for _, fb := range f.list {
		if fb.shape == nil || fb.r.Y >= y+h || fb.r.Bottom() <= y {
			continue
		}
		if _, _, ok := fb.shape.extent(y-fb.r.Y, y+h-fb.r.Y); !ok {
			continue
		}
		if b := fb.r.Y + fb.shape.bottom(); b > y {
			ny = min(ny, b)
		}
		ny = min(ny, math.Floor(y)+1)
	}
	return ny
}

// nextY returns the lowest float bottom below y, or y when there is none.
func (f *floats) nextY(y float64) float64 {
	best := math.Inf(1)
	for _, fb := range f.list {
		if b := fb.r.Bottom(); b > y && b < best {
			best = b
		}
	}
	if math.IsInf(best, 1) {
		return y
	}
	return best
}

func (f *floats) clearY(side string) float64 { return f.clearOf(side, true) }

// clearOf is clearY, without the initial letters unless letters.
func (f *floats) clearOf(side string, letters bool) float64 {
	y := math.Inf(-1)
	if f == nil {
		return y
	}
	for _, fb := range f.list {
		if !letters && fb.isLetter() {
			continue
		}
		if side == "both" || side == "left" && fb.left || side == "right" && !fb.left {
			y = max(y, fb.r.Bottom())
		}
	}
	return y
}

func (f *floats) bottom() float64 { return f.clearY("both") }

// isLetter tells that fb is an initial letter, laid out as a float.
func (fb *floatBox) isLetter() bool {
	return fb.box != nil && fb.box.pseudo == "first-letter" && fb.box.st.InitialLetter[0] > 0
}

// letterClear returns where the float k goes, at top or below the
// initial letters on its side.
func (f *floats) letterClear(k *Box, top float64) float64 {
	for i := range f.list {
		fb := &f.list[i]
		if fb.isLetter() && fb.left == (k.st.Float == "left") {
			top = max(top, fb.r.Bottom())
		}
	}
	return top
}

// place finds the position of a float with margin box w x h, at or below y.
func (f *floats) place(w, h, y, x0, x1 float64, left bool) (float64, float64) {
	if f.hasMin {
		y = max(y, f.minY)
	}
	f.hasMin = true
	for range 1000 {
		l, r := f.space(y, h, x0, x1)
		// A float wider than the room may stick out of the container,
		// but not into a float on the other side (9.5.1 rule 3 and 7).
		wide := l == x0 && r == x1
		if wide {
			// Floats that take no room do not count.
			fl, fr := math.Inf(-1), math.Inf(1)
			for _, fb := range f.list {
				if fb.r.Y < y+max(h, 0.01) && fb.r.Bottom() > y && fb.r.H > 0 && fb.r.W > 0 {
					if fb.left {
						fl = max(fl, fb.r.Right())
					} else {
						fr = min(fr, fb.r.X)
					}
				}
			}
			wide = left && l+w <= fr+0.01 && math.IsInf(fl, -1) || !left && r-w >= fl-0.01 && math.IsInf(fr, 1)
		}
		if r-l >= w-0.01 || wide {
			f.minY = y
			if left {
				return l, y
			}
			return r - w, y
		}
		ny := f.nextY(y)
		if ny <= y {
			break
		}
		y = ny
	}
	f.minY = y
	if left {
		return x0, y
	}
	return x1 - w, y
}

// ---- box model ----

func (l *layouter) resolveEdges(b *Box, cbW float64) {
	if w, ok := l.edgeW[b]; ok {
		cbW = w // a frame root, see frameLayout
	}
	st := b.st
	b.legendExtra, b.legendOff = 0, 0
	if b.kind == kTable && st.BorderCollapse && b.coll == nil {
		leave := func() {}
		if b.fr != nil {
			leave = b.enterFrame()
		}
		l.collapse(b, tableStructure(b))
		leave()
	}
	cb := b.cb
	if cb != nil && b.kind == kTable && b.fr != nil {
		// Its own frame gives a table its collapsed borders.
		c := physicalSides(b.fr.rel(), *cb)
		cb = &c
	}
	for i := range 4 {
		b.p[i] = max(0, st.Padding[i].Resolve(cbW))
		b.b[i] = st.BorderWidth[i]
		if cb != nil {
			b.b[i] = cb[i]
			if b.kind == kTable {
				b.p[i] = 0 // a table with collapsed borders has no padding
			}
		}
		if st.Margin[i].Auto || b.trim&(1<<i) != 0 {
			b.m[i] = 0
		} else {
			b.m[i] = st.Margin[i].Resolve(cbW)
		}
	}
}

func (b *Box) mbpH() float64 { return b.m[1] + b.m[3] + b.b[1] + b.b[3] + b.p[1] + b.p[3] }
func (b *Box) bpH() float64  { return b.b[1] + b.b[3] + b.p[1] + b.p[3] }
func (b *Box) bpV() float64  { return b.b[0] + b.b[2] + b.p[0] + b.p[2] }

// contentWidth converts a specified width to the width of the content box.
// stretch() gives the size of the margin box.
func (b *Box) contentWidth(l css.Length, cbW float64) float64 {
	if b.room > 0 && l.Kw == css.KwStretch && l.Pct == 100 && l.Px == 0 {
		// The stretch keyword of min-width or max-width, beside floats.
		cbW = b.room - 1
	}
	w := l.Resolve(cbW)
	if l.Kw == css.KwStretch {
		w -= b.m[1] + b.m[3]
	}
	if b.st.BoxSizing == "border-box" || l.Kw == css.KwStretch {
		w -= b.bpH()
	}
	return max(0, w)
}

func (b *Box) contentHeight(l css.Length, cbH float64) float64 {
	h := l.Resolve(cbH)
	switch {
	case l.Kw == css.KwStretch && l.Pct == 100 && l.Px == 0:
		// The stretch keyword of min-height and max-height, which is
		// stretch(100%): the stretch-fit height.
		h -= b.stretchMarginsV()
	case l.Kw == css.KwStretch:
		h -= b.m[0] + b.m[2]
	}
	if b.st.BoxSizing == "border-box" || l.Kw == css.KwStretch {
		h -= b.bpV()
	}
	return max(0, h)
}

// clampW applies min-width and max-width to a content width.
func (b *Box) clampW(w, cbW float64) float64 {
	if !b.st.MaxWidth.Auto && (!b.st.MaxWidth.IsPct() || cbW >= 0) {
		w = min(w, b.contentWidth(b.st.MaxWidth, cbW))
	}
	w = b.kwMaxW(w, cbW)
	if !b.st.MinWidth.Auto && (!b.st.MinWidth.IsPct() || cbW >= 0) {
		w = max(w, b.contentWidth(b.st.MinWidth, cbW))
	} else if k := b.st.MinWidth; k.CalcSize() && k.Kw == css.KwNone {
		// calc-size(auto, ...): of the automatic minimum, 0 here.
		w = max(w, b.calcW(k, 0, cbW))
	}
	return max(0, b.kwMinW(w, cbW))
}

// definiteHeight returns the content height that CSS gives, or -1.
func (b *Box) definiteHeight(cbH float64) float64 {
	h := b.st.Height
	if h.Auto && h.Kw == css.KwStretch && cbH >= 0 {
		// The margin box fills the containing block.
		return b.clampH(b.calcH(h, max(0, cbH-b.stretchMarginsV()-b.bpV()), cbH), cbH)
	}
	if h.Auto || h.IsPct() && cbH < 0 {
		return -1
	}
	// min-height and max-height limit it, also for percentages inside.
	return b.clampH(b.contentHeight(h, cbH), cbH)
}

// stretchMarginsV returns the vertical margins that the stretch-fit
// height of b leaves room for. In block layout, a margin at an edge of
// the parent without border or padding there counts as 0, unless the
// parent is an independent formatting context (css-sizing-4 6.1): it
// would collapse with that of the parent.
func (b *Box) stretchMarginsV() float64 {
	top, bottom := b.m[0], b.m[2]
	if p := b.parent; p != nil && p.kind == kBlock && !b.isFloat() && !b.outOfFlow() && !p.establishesBFC() {
		if p.b[0] == 0 && p.p[0] == 0 {
			top = 0
		}
		if p.b[2] == 0 && p.p[2] == 0 {
			bottom = 0
		}
	}
	return top + bottom
}

func (b *Box) clampH(h, cbH float64) float64 {
	if !b.st.MaxHeight.Auto && (!b.st.MaxHeight.IsPct() || cbH >= 0) {
		h = min(h, b.contentHeight(b.st.MaxHeight, cbH))
	}
	if !b.st.MinHeight.Auto {
		// Percentages of a height that is not known are of 0 (CSS 2 10.7).
		h = max(h, b.contentHeight(b.st.MinHeight, max(0, cbH)))
	} else if k := b.st.MinHeight; k.CalcSize() && k.Kw == css.KwNone {
		h = max(h, b.calcH(k, 0, cbH))
	}
	return max(0, h)
}

// besideEdges returns where the border box of b may go between the floats
// from l0 to r0, in a container from x to x+cbW. Where the floats narrow
// the room, the margin on a side with a float overlaps it, but the border
// box stays clear of it. To fit a box of a given width, the end margin
// without a float gives way when it is positive.
func (l *layouter) besideEdges(b *Box, fl *floats, top, h, l0, r0, x, cbW float64, fit bool) (float64, float64) {
	lb, rb := x+b.m[3], x+cbW-b.m[1]
	if fit && !b.st.Width.Auto {
		// The end margin gives way.
		if b.parent != nil && b.parent.st.Direction == "rtl" {
			lb = x + min(0, b.m[3])
		} else {
			rb = x + cbW - min(0, b.m[1])
		}
	}
	if l0 > x || r0 < x+cbW {
		// A negative margin pulls the box over floats that take room.
		left, right := fl.sides(top, h)
		if left {
			if l0 > x {
				lb = max(l0+min(0, b.m[3]), lb)
			} else {
				lb = max(l0, lb)
			}
		}
		if right {
			if r0 < x+cbW {
				rb = min(r0-min(0, b.m[1]), x+cbW-b.m[1])
			} else {
				rb = min(r0, x+cbW-b.m[1])
			}
		}
	}
	return lb, rb
}

// establishesBFC tells that the box starts a new block formatting context.
func (b *Box) establishesBFC() bool {
	st := b.st
	if st.floats() || st.outOfFlow() || st.ListRoot || clampsLines(b) || b.kind == kBlock && st.Cols.multicol() || b.spanner {
		return true
	}
	if p := b.parent; p != nil && p.pst != nil && b.pst != nil && b.pst.WritingMode != p.pst.WritingMode {
		return true // another writing mode (CSS Writing Modes 3, 3.2)
	}
	// Layout and paint containment make an independent formatting context
	// (CSS Containment 2, 3.3 and 3.5), and so does a size container,
	// though it does not contain its layout (CSS Conditional 5).
	if st.ContainPaint || st.Cols.containLayout || st.containerType != 0 {
		return true
	}
	// So does a block container whose align-content is not normal (CSS
	// Box Alignment 3, 5.1).
	if b.kind == kBlock && st.AlignContent != "" && st.AlignContent != "normal" {
		return true
	}
	// overflow: clip does not make a formatting context (css-overflow-3).
	if st.Overflow != "visible" && st.Overflow != "clip" && !viewportOverflow(b) {
		return true
	}
	switch st.Display {
	case "inline-block", "table-cell", "table-caption", "flow-root", "flex", "inline-flex", "grid", "inline-grid", "table", "inline-table":
		return true
	}
	if b.parent != nil && (b.parent.kind == kFlex || b.parent.kind == kGrid) {
		return true
	}
	return b.isLegend || isButton(b) || b.node != nil && (b.node.DataAtom == atom.Html || b.node.DataAtom == atom.Fieldset)
}

// viewportOverflow tells that the overflow of b is that of the viewport:
// b is the body, the root's overflow is visible, and neither has
// containment (CSS Containment 2, 3).
func viewportOverflow(b *Box) bool {
	p := b.parent
	return b.node != nil && b.node.DataAtom == atom.Body && p != nil && p.node != nil &&
		p.node.DataAtom == atom.Html && p.st.Overflow == "visible" && !b.st.contained() && !p.st.contained()
}

// ---- shifting ----

// shift moves a laid out box and everything in it.
func shift(b *Box, dx, dy float64) {
	if dx == 0 && dy == 0 {
		return
	}
	b.x += dx
	b.y += dy
	b.staticX += dx
	b.staticR += dx
	b.staticY += dy
	b.baseline += dy
	b.lastBase += dy
	if b.fr != nil {
		return // its content is in its own frame, which moves with it
	}
	for _, ln := range b.lines {
		ln.y += dy
		ln.baseline += dy
		for i := range ln.frags {
			fr := &ln.frags[i]
			fr.x += dx
			fr.y += dy
			if fr.kind == fAtomic && fr.box.pseudo == "marker" {
				shift(fr.box, dx, dy) // the image of a marker is in no box
			}
		}
	}
	for i := range b.spanRects {
		b.spanRects[i].X += dx
		b.spanRects[i].Y += dy
	}
	for i := range b.colRects {
		b.colRects[i].X += dx
		b.colRects[i].Y += dy
	}
	for i := range b.atomRects {
		b.atomRects[i].X += dx
		b.atomRects[i].Y += dy
	}
	for i := range b.markerOp {
		op := &b.markerOp[i]
		op.R.X += dx
		op.R.Y += dy
		op.X += dx
		op.Y += dy
	}
	if b.markerLines != nil {
		shift(b.markerLines, dx, dy)
	}
	for i := range b.colFrags {
		b.colFrags[i].top += dy
		b.colFrags[i].bottom += dy
	}
	for i := range b.tfFrags {
		b.tfFrags[i].move(dx, dy)
	}
	if t := b.tfCol; t != nil {
		t.r.X += dx
		t.r.Y += dy
		t.start += dy
		t.end += dy
	}
	if b.mcol != nil {
		for i := range b.mcol.sets {
			b.mcol.sets[i].top += dy
		}
		for i := range b.mcol.pieces {
			b.mcol.pieces[i].s += dy
		}
	}
	if b.floatList != nil {
		b.floatList.minY += dy
		for i := range b.floatList.list {
			b.floatList.list[i].r.X += dx
			b.floatList.list[i].r.Y += dy
		}
	}
	for _, k := range b.kids {
		shift(k, dx, dy)
	}
}

// relativeOffset returns the offset of a relatively positioned box.
func relativeOffset(st *Style, cbW, cbH float64, rtl bool) (float64, float64) {
	if st.Position != "relative" || st.Sticky {
		return 0, 0
	}
	var dx, dy float64
	switch {
	case !st.Left.Auto && !st.Right.Auto && rtl:
		dx = -st.Right.Resolve(cbW) // right wins in a right-to-left block
	case !st.Left.Auto:
		dx = st.Left.Resolve(cbW)
	case !st.Right.Auto:
		dx = -st.Right.Resolve(cbW)
	}
	if !st.Top.Auto {
		if !st.Top.IsPct() || cbH >= 0 {
			dy = st.Top.Resolve(max(cbH, 0))
		}
	} else if !st.Bottom.Auto {
		if !st.Bottom.IsPct() || cbH >= 0 {
			dy = -st.Bottom.Resolve(max(cbH, 0))
		}
	}
	return dx, dy
}

// ---- block layout ----

// layoutBlockLevel lays out an in-flow block-level box whose margin box
// starts at x and (before collapsing) at y, in a containing block cbW
// wide. It returns the bottom of its border box; the bottom margin stays
// in mc to collapse with what follows.
func (l *layouter) layoutBlockLevel(b *Box, x, y, cbW, cbH float64, mc *margins, fl *floats) float64 {
	if b.fr != nil {
		return l.frameBlock(b, x, y, cbW, cbH, mc, fl)
	}
	cbH = l.measuredCellPct(b, cbH)
	l.resolveEdges(b, cbW)
	b.throughRel = 0
	st := b.st
	// Clearance: when the top border edge would be above the floats
	// to clear, with its margin collapsed with those before it, it goes
	// at their bottom instead. The clearance may be negative.
	if st.Clear != "none" && fl != nil {
		if cy := fl.clearY(st.Clear); !math.IsInf(cy, -1) {
			// The top margin collapses with those of first children
			// before clearance is computed.
			own := margins{}
			own.add(b.m[0])
			if b.kind == kBlock && !b.inlineFC && b.b[0] == 0 && b.p[0] == 0 && !b.establishesBFC() {
				l.clearCtx = &clearCtx{fl: fl, y: y, before: *mc}
				l.adjoiningMargins(b.kids, l.flowWidth(b, cbW), &own)
				l.clearCtx = nil
			}
			hyp := *mc
			hyp.add(own.pos)
			hyp.add(own.neg)
			b.cleared = false
			// With a float adjoining its margins, which would move the
			// float too, it always has clearance.
			adj := mc.adjLeft && st.Clear != "right" || mc.adjRight && st.Clear != "left"
			if y+hyp.val() < cy || adj {
				mc.resolve(y)
				// The border edge goes at the bottom of the floats, with
				// the margins collapsed into it above it.
				y = cy - own.val()
				*mc = margins{}
				b.cleared = true
			}
		}
	}
	bfc := b.establishesBFC()
	if bfc && len(mc.floats) > 0 {
		// A new formatting context that does not fit beside the floats
		// placed before its margin goes below them: they stay where the
		// margins before it end.
		fw := 0.0
		for _, p := range mc.floats {
			if p.i < len(p.fl.list) {
				fw += p.fl.list[p.i].r.W
			}
		}
		w := b.mbpH()
		if !st.Width.Auto {
			w += b.contentWidth(st.Width, cbW)
		}
		if fw+w > cbW+0.01 {
			// Its top margin does not count either: it goes right
			// below them.
			pos := y + mc.val()
			mc.settle(pos)
			mc.resolve(y)
			y = pos - b.m[0]
		}
	}
	mc.add(b.m[0])
	// Width.
	avail := cbW
	ax := x
	if (bfc || b.kind == kReplaced) && fl != nil && len(fl.list) > 0 && b.kind != kTable {
		// The box goes beside the floats over its whole height, when
		// that is known. So does a replaced element.
		top := y + mc.val()
		h := 1.0
		if dh := b.definiteHeight(cbH); dh >= 0 {
			if st.BoxSizing != "border-box" {
				dh += b.bpV()
			}
			h = max(h, dh)
		}
		l0, r0 := fl.avoid(top, h, x, x+cbW)
		// A box of a given width that does not fit there goes down, below
		// floats, until it does.
		// One of auto width needs room for its margins, borders and
		// padding.
		if b.kind != kReplaced {
			// A box that sticks out of its containing block beside the
			// floats, past its end edge or with a negative margin, may
			// run into floats outside it.
			overhang := func(bw float64) bool {
				bx0 := l0 + b.m[3]
				if containerDir(b) == "rtl" {
					bx0 = r0 - b.m[1] - bw
				}
				bx1 := bx0 + bw
				if bx0 >= x-0.01 && bx1 <= x+cbW+0.01 {
					return false
				}
				a0, a1 := fl.avoid(top, h, bx0, bx1)
				return a0 > bx0+0.01 || a1 < bx1-0.01
			}
			// The border box goes between the floats and inside the
			// margins, which may overlap the floats. A right margin
			// without floats on the right gives way when the box is
			// over-constrained.
			need := func() bool {
				lb, rb := l.besideEdges(b, fl, top, h, l0, r0, x, cbW, true)
				bw := b.bpH()
				if !st.Width.Auto {
					// min-width: stretch and max-width: stretch fill the
					// room here.
					b.room = rb - lb + b.m[1] + b.m[3] + 1
					bw += b.clampW(b.contentWidth(st.Width, cbW), cbW)
					b.room = 0
				}
				if bw > rb-lb+0.01 {
					return true
				}
				if st.Width.Auto && b.blockRatio() > 0 && b.definiteHeight(cbH) < 0 {
					// Its height follows from the width it gets here,
					// and the floats beside that height must leave it
					// that width too.
					w := b.clampW(rb-lb-b.bpH(), cbW)
					rh := b.clampH(b.ratioH(w), cbH) + b.bpV()
					l1, r1 := fl.avoid(top, max(1, rh), x, x+cbW)
					lb1, rb1 := l.besideEdges(b, fl, top, max(1, rh), l1, r1, x, cbW, true)
					return rb1-lb1 < rb-lb-0.01
				}
				return false
			}
			wide := func() bool {
				return !st.Width.Auto && overhang(b.bpH()+b.clampW(b.contentWidth(st.Width, cbW), cbW))
			}
			for guard := 0; (need() && (l0 > x || r0 < x+cbW) || wide()) && guard < 100; guard++ {
				ny := fl.nextY(top)
				if ny <= top {
					break
				}
				mc.resolve(y)
				y = ny - b.m[0]
				*mc = margins{}
				mc.add(b.m[0])
				top = ny
				l0, r0 = fl.avoid(top, h, x, x+cbW)
			}
		}
		lb, rb := l.besideEdges(b, fl, top, h, l0, r0, x, cbW, false)
		rb = max(lb, rb)
		ax, avail = lb-b.m[3], rb+b.m[1]-(lb-b.m[3])
	}
	l.blockWidth(b, ax, avail, cbW, cbH)
	if b.kind == kTable {
		// A table goes beside the floats if it fits, else below them.
		if fl != nil && len(fl.list) > 0 {
			// If not, it goes down past the floats until it fits.
			top := y + mc.val()
			moved := false
			for guard := 0; guard < 100; guard++ {
				l0, r0 := fl.avoid(top, 1, x, x+cbW)
				if l0 <= x && r0 >= x+cbW {
					break
				}
				l.layoutTable(b, l0, r0-l0, cbW)
				// Over its whole height, which may reach floats that
				// leave less room.
				for try := 0; try < 3 && b.marginBox().W <= r0-l0+0.01; try++ {
					l.tableRows(b)
					unplaceFloats(b) // they are placed again below
					nl, nr := fl.avoid(top, max(1, b.marginBox().H), x, x+cbW)
					if nr-nl >= r0-l0-0.01 {
						break
					}
					l0, r0 = nl, nr
					l.layoutTable(b, l0, r0-l0, cbW)
				}
				if b.marginBox().W <= r0-l0+0.01 {
					ax, avail = l0, r0-l0
					break
				}
				ny := fl.nextY(top)
				if ny <= top {
					break
				}
				top, moved = ny, true
			}
			if moved {
				mc.resolve(y)
				y = top - b.m[0]
				*mc = margins{}
				mc.add(b.m[0])
			}
		}
		l.layoutTable(b, ax, avail, cbW)
	}
	collapseTop := !bfc && b.b[0] == 0 && b.p[0] == 0 && b.kind == kBlock
	var top float64
	if collapseTop {
		mc.waiting = append(mc.waiting, b)
		b.y = y // provisional
	} else {
		top = mc.resolve(y)
		b.y = top + b.b[0] + b.p[0]
	}
	cbHeight := b.definiteHeight(cbH)
	b.ratioGrow = false
	if ch := l.containHeight(b, cbH); ch >= 0 {
		cbHeight = ch
	} else if rh := b.ratioHeight(cbH); rh >= 0 && b.kind != kFlex && b.kind != kGrid {
		cbHeight, b.ratioGrow = rh, b.ratioGrows()
	}
	switch b.kind {
	case kTable:
		l.tableRows(b)
	case kFlex:
		l.layoutFlex(b, cbHeight)
	case kGrid:
		l.layoutGrid(b, cbHeight)
	case kReplaced:
		b.room = avail + 1
		if b.stretchesWidth() {
			l.replacedSize(b, avail, cbH)
		} else {
			l.replacedSize(b, cbW, cbH)
		}
		b.room = 0
	default:
		var inner *floats
		if bfc {
			inner = &floats{}
			b.floatList = inner
		} else {
			inner = fl
		}
		l.layoutChildren(b, cbHeight, mc, inner, collapseTop)
		// A box beside floats that turns out taller than assumed may
		// reach floats that leave less room: it is laid out again in
		// that room. Where they leave none, it goes down past them.
		for try, moves := 0, 0; bfc && st.Width.Auto && b.kind == kBlock && fl != nil && len(fl.list) > 0 && try < 4 && moves < 100; try++ {
			bt := b.y - b.b[0] - b.p[0]
			bh := max(1, b.h+b.bpV())
			l0, r0 := fl.avoid(bt, bh, x, x+cbW)
			// Its margins may still overlap the floats.
			lb, rb := l.besideEdges(b, fl, bt, bh, l0, r0, x, cbW, false)
			if rb <= lb && avail-b.m[1]-b.m[3] > 0 {
				ny := fl.nextY(bt)
				if ny <= bt {
					break
				}
				l0, r0 = fl.avoid(ny, 1, x, x+cbW)
				lb, rb = l.besideEdges(b, fl, ny, 1, l0, r0, x, cbW, false)
				b.y = ny + b.b[0] + b.p[0]
				try, moves = -1, moves+1
			} else if rb+b.m[1]-(lb-b.m[3]) >= avail-0.01 {
				break
			}
			rb = max(lb, rb)
			ax, avail = lb-b.m[3], rb+b.m[1]-(lb-b.m[3])
			l.blockWidth(b, ax, avail, cbW, cbH)
			unplaceFloats(b)
			inner = &floats{}
			b.floatList = inner
			l.layoutChildren(b, cbHeight, mc, inner, collapseTop)
		}
	}
	if b.kind != kBlock {
		mc.add(b.m[2])
	}
	if b.through {
		// The margins collapsed through an empty box: they are still in
		// mc, and what follows starts where they began.
		b.through = false
		dx, dy := relativeOffset(st, cbW, cbH, containerDir(b) == "rtl")
		b.relDY = dy
		if containsBox(mc.waiting, b) {
			b.throughRel = dy
		}
		if dx != 0 || dy != 0 {
			shift(b, dx, dy)
		}
		return b.throughY
	}
	// Relative positioning.
	dx, dy := relativeOffset(st, cbW, cbH, containerDir(b) == "rtl")
	b.relDY = dy
	if dx != 0 || dy != 0 {
		shift(b, dx, dy)
		return b.y - dy + b.h + b.p[2] + b.b[2]
	}
	return b.y + b.h + b.p[2] + b.b[2]
}

// blockWidth sets the width and the horizontal margins of a block-level
// box in normal flow.
func (l *layouter) blockWidth(b *Box, x, avail, cbW, cbH float64) {
	st := b.st
	if b.kind == kTable {
		return // the table algorithm decides
	}
	var w float64
	autoW := st.Width.Auto
	b.room = avail + 1
	defer func() { b.room = 0 }()
	if widthKeywords(st) && b.kind != kReplaced {
		l.intrinsicAt(b, cbW)
	}
	if b.kind == kReplaced {
		if b.stretchesWidth() {
			l.replacedSize(b, avail, -1) // beside floats, it fills the room between them
		} else {
			l.replacedSize(b, cbW, -1)
		}
		w = b.w
		autoW = false
	} else if autoW {
		w = avail - b.mbpH()
		if st.Width.Content() {
			w = b.kwWidth(st.Width, b.cMinW, b.cMaxW, avail, cbW)
		} else if b.isLegend || isButton(b) || blockJustify(b) != "" && !b.isFloat() {
			// justify-self other than normal and stretch sizes the box
			// to fit its content (CSS Box Alignment 3, 6.1).
			mn, mx := l.intrinsic(b)
			w = min(max(mn, avail-b.m[1]-b.m[3]), mx) - b.bpH()
		} else if b.kind == kGrid && isVert(b) && b.parent != nil && !isVert(b.parent) {
			// A grid container in an orthogonal flow: its width is its
			// block size, which its rows give (CSS Writing Modes 3, 7.3).
			_, mx := l.intrinsic(b)
			w = mx - b.bpH()
		}
		if b.blockRatio() > 0 {
			mn, _ := l.intrinsic(b)
			if st.Width.CalcSize() || st.MinWidth.CalcSize() {
				// calc-size() applies to the size of the content.
				mn, _ = l.contentIntrinsic(b)
			}
			w = b.ratioWidth(w, mn-b.bpH(), cbH)
		}
		if !st.Width.Content() {
			w = b.calcW(st.Width, w, cbW)
		}
		w = b.clampW(w, cbW)
	} else {
		w = b.clampW(b.contentWidth(st.Width, cbW), cbW)
	}
	b.w = max(0, w)
	// Auto margins center the box.
	free := avail - b.w - b.bpH() - b.m[1] - b.m[3]
	switch {
	case st.Margin[3].Auto && st.Margin[1].Auto:
		if free > 0 {
			b.m[3], b.m[1] = free/2, free/2
		}
	case st.Margin[3].Auto:
		b.m[3] = max(0, free)
	case st.Margin[1].Auto:
		b.m[1] = max(0, free)
	case free > 0 && !b.isFloat() && blockJustify(b) != "":
		alignFree(b, blockJustify(b), free)
	case free > 0 && !b.isFloat() && containerAlign(b) != "":
		// Over-constrained in a block with an align attribute of HTML.
		switch containerAlign(b) {
		case "left":
			b.m[1] += free
		case "right":
			b.m[3] += free
		default:
			b.m[3], b.m[1] = b.m[3]+free/2, b.m[1]+free/2
		}
	case containerDir(b) == "rtl" && !b.isFloat():
		// Over-constrained in a right-to-left block: the left margin
		// gives way, so the box is on the right.
		b.m[3] += free
	}
	b.x = x + b.m[3] + b.b[3] + b.p[3]
}

// containerDir is the direction of the block that contains b: its
// nearest ancestor that is not anonymous or inline.
func containerDir(b *Box) string {
	for p := b.parent; p != nil; p = p.parent {
		if p.node != nil && p.kind != kInline && !p.fromInline {
			return p.st.Direction
		}
	}
	return ""
}

// blockJustify returns how justify-self places the block-level box b in
// the room that its width leaves in its containing block (CSS Box
// Alignment 3, 6.1): left, right or center, or "" for normal and stretch,
// which leave it at the start. auto takes justify-items of the parent,
// whose legacy keywords are for that.
func blockJustify(b *Box) string {
	if isVert(b) || b.parent == nil || isVert(b.parent) {
		return ""
	}
	v := b.justifySelf()
	rtl := containerDir(b) == "rtl"
	switch v {
	case "self-start", "self-end":
		rtl = b.st.Direction == "rtl"
		v = strings.TrimPrefix(v, "self-")
	case "flex-start", "flex-end":
		v = strings.TrimPrefix(v, "flex-")
	}
	switch v {
	case "left", "right", "center":
		return v
	case "start":
		return map[bool]string{false: "left", true: "right"}[rtl]
	case "end":
		return map[bool]string{false: "right", true: "left"}[rtl]
	}
	return ""
}

// justifySelf returns the justify-self of a block-level box, with auto
// as the justify-items of its parent element when that is a block; an
// anonymous box, or one in an inline, has normal.
func (b *Box) justifySelf() string {
	v := stripSafe(b.st.Grid.JustifySelf)
	if v != "" && v != "auto" {
		return v
	}
	if p := b.parent; p != nil && b.node != nil && p.node != nil && b.node.Parent == p.node && p.kind != kInline && !p.fromInline {
		v = stripSafe(strings.TrimSpace(strings.Replace(b.parent.st.Grid.JustifyItems, "legacy", "", 1)))
	}
	return v
}

// stretchesWidth tells that a replaced box fills the width of its
// containing block: by width: stretch, or as a block-level form control
// that justify-self stretches (CSS Box Alignment 3, 6.1).
func (b *Box) stretchesWidth() bool {
	st := b.st
	if !st.Width.Auto {
		return false
	}
	if st.Width.Kw == css.KwStretch {
		return true
	}
	switch st.Display {
	case "block", "flow-root", "list-item", "block flow", "block flow-root":
	default:
		return false
	}
	return st.Width.Kw == 0 && isWidget(b) && !b.isFloat() && !st.outOfFlow() &&
		b.parent != nil && b.parent.kind == kBlock && !st.Margin[1].Auto && !st.Margin[3].Auto &&
		b.justifySelf() == "stretch"
}

// isWidget tells that b is a form control.
func isWidget(b *Box) bool {
	if b.node == nil {
		return false
	}
	switch b.node.DataAtom {
	case atom.Input, atom.Select, atom.Textarea, atom.Button, atom.Meter, atom.Progress:
		return true
	}
	return false
}

// alignFree puts the room free beside a block-level box into its margins,
// to place it at the left, right or center.
func alignFree(b *Box, how string, free float64) {
	switch how {
	case "left":
		b.m[1] += free
	case "right":
		b.m[3] += free
	default:
		b.m[3], b.m[1] = b.m[3]+free/2, b.m[1]+free/2
	}
}

// containerAlign is how the block that contains b aligns the blocks in
// it, see Style.AlignBlocks.
func containerAlign(b *Box) string {
	for p := b.parent; p != nil; p = p.parent {
		if p.node != nil && p.kind != kInline && !p.fromInline {
			return p.st.AlignBlocks
		}
	}
	return ""
}

// layoutChildren lays out the content of a block container whose x, y and
// w are set, and sets its height. collapseTop tells that the top margin of
// the first child may collapse through the top of b (mc holds the margins
// so far); then b.y is set when that collapsing ends.
func (l *layouter) layoutChildren(b *Box, cssH float64, mc *margins, fl *floats, collapseTop bool) {
	defer dropBaseline(b)
	if b.kind == kBlock && b.st.Cols.multicol() {
		l.layoutMulticol(b, cssH, mc, fl)
		return
	}
	b.mcol = nil
	if c := l.clamp; c != nil && cssH >= 0 && b != c.box {
		c.heights[b] = cssH
	}
	if l.spanCtx != nil && (b.establishesBFC() || b.st.transforms() || b.st.Filtered || b.st.ContainPaint || b.st.Cols.containLayout) {
		// A spanner spans the columns of its own formatting context only.
		save := l.spanCtx
		l.spanCtx = nil
		defer func() { l.spanCtx = save }()
	}
	l.layoutFlow(b, cssH, mc, fl, collapseTop)
}

// dropBaseline forgets the baselines of b when it contains its layout:
// it is aligned as a box without one (CSS Containment 2, 3.2).
func dropBaseline(b *Box) {
	if b.st.Cols.containLayout {
		b.hasBase, b.synthBase = false, false
	}
}

// layoutFlow is layoutChildren for a box that is not a multi-column
// container, or for the content of one in a single column.
func (l *layouter) layoutFlow(b *Box, cssH float64, mc *margins, fl *floats, collapseTop bool) {
	l.depth++
	defer func() { l.depth-- }()
	defer l.startClamp(b, cssH)()
	b.cssHeight = cssH
	spanned := len(l.spanned)
	kidsH := cssH // the height that percentages of the children are of
	if cssH < 0 && b.node == nil && b.pseudo == "" && b.parent != nil && b.kind == kBlock {
		// Percentages skip an anonymous block.
		b.cssHeight = b.parent.cssHeight
		kidsH = b.cssHeight
	} else if cssH < 0 && l.quirks && b.kind == kBlock && !b.st.outOfFlow() && b.st.Display != "table-cell" && b.st.Display != "table-caption" {
		// In quirks mode they skip every block of auto height, up to
		// the viewport.
		if b.parent != nil {
			b.cssHeight = b.parent.cssHeight
		} else {
			b.cssHeight = l.vh
		}
	}
	b.clearBaseline()
	var end float64 // bottom of the content
	inner := margins{}
	cmc := &inner
	if collapseTop {
		cmc = mc
	}
	// switchMargins stops sharing the parent's margins once a child ended
	// the collapsing through the top of b.
	switchMargins := func() {
		if cmc == mc && !containsBox(mc.waiting, b) {
			inner = margins{pos: mc.pos, neg: mc.neg}
			*mc = margins{}
			cmc = &inner
		}
	}
	if b.inlineFC && collapseTop && !hasInlineContent(b) {
		// No lines, only floats perhaps: they go where the margins
		// collapsed so far end, and the margins collapse on.
		oy := b.y
		b.y += mc.val()
		n := 0
		if fl != nil {
			n = len(fl.list)
		}
		l.layoutInline(b, fl)
		if fl != nil && containsBox(mc.waiting, b) {
			mc.pend(fl, n, b.y, b)
		}
		b.y = oy
		end = oy
	} else if b.inlineFC {
		if collapseTop {
			mc.resolve(b.y)
			switchMargins()
		}
		end = l.layoutInline(b, fl)
		l.lineOverflow(b)
		b.hasBase = len(b.lines) > 0
		if b.hasBase {
			b.baseline = b.lineBase(b.lines[0])
			b.lastBase = b.lineBase(b.lines[len(b.lines)-1])
		}
	} else if l.depth > 400 {
		end = b.y
	} else {
		trimMargins(b)
		skip := 0.0 // the room below the legend that the content still keeps
		if b.legend != nil {
			l.placeLegend(b)
			if cssH >= 0 && b.st.ContainSize&2 != 0 && b.legendExtra > cssH {
				// Size containment: the fieldset is as high as without
				// its legend, which takes its room from the height; the
				// content stays below the legend, overflowing.
				skip = b.legendExtra - cssH
				b.legendExtra -= skip
				b.b[0] -= skip
				b.y -= skip
				b.legendOff = min(b.legendOff, b.legendExtra)
			}
			if cssH >= 0 {
				// The legend takes its room past the border from the
				// height, see also the min and max heights below.
				cssH = max(0, cssH-b.legendExtra)
				b.cssHeight = cssH
			}
		}
		y := b.y + skip
		clearedY := math.NaN()
		var after margins
		for _, k := range b.kids {
			k.parent = b
			if k == b.legend {
				continue
			}
			if k.outOfFlow() {
				k.staticX = b.x
				k.staticR, k.staticRTL = b.x+b.w, b.st.Direction == "rtl"
				k.staticY = y + cmc.val()
				k.staticRect = staticBlock
				l.inlineStatic(b, k, fl)
				k.staticTop = nil
				if cmc == mc && containsBox(mc.waiting, b) {
					// Where the content of b starts, which the margins
					// after it may still move.
					k.staticTop = b
				}
				l.abs = append(l.abs, k)
				continue
			}
			if l.clampBlock(b, k, y+cmc.val(), cssH, fl) {
				continue
			}
			if k.isFloat() {
				// While the top of b is not settled, it moves with it.
				n := len(fl.list)
				l.layoutFloat(k, b, y+cmc.val(), fl)
				if cmc == mc && containsBox(mc.waiting, b) {
					mc.pend(fl, n, y+cmc.val(), b)
				}
				continue
			}
			y0, lastLine := y, l.clampLast()
			k.spanner = l.spanCtx != nil && k.st.Cols.SpanAll
			if m := l.spanCtx; k.spanner {
				// A spanner is as wide as the multi-column container, and
				// establishes a block formatting context: the margins of
				// its children do not collapse with its own.
				m.mcol.spanners = append(m.mcol.spanners, k)
				if !l.afterSpan && len(cmc.waiting) == 0 {
					// Its margins do not collapse with those of the
					// content of the columns, only with those of the
					// spanners next to it: the bottom margin of the
					// content before it is truncated where its columns
					// end.
					cmc.resolve(y - cmc.val())
				}
				if fl != nil && fl.bottom() > y+cmc.val() {
					// The floats before it end in the columns before
					// it.
					cmc.resolve(y)
					y = fl.bottom()
				}
				y0 = y
				y = l.layoutBlockLevel(k, m.x, y, m.mcol.fullW, kidsH, cmc, fl)
				l.spanned = append(l.spanned, [3]float64{y0, y - y0 + max(0, k.m[2]), y})
				l.afterSpan = true
			} else {
				if l.afterSpan {
					y = cmc.resolve(y)
					l.afterSpan = false
				}
				n := len(l.spanned)
				y = l.layoutBlockLevel(k, b.x, y, b.w, kidsH, cmc, fl)
				if len(l.spanned) > n {
					// What follows a spanner comes after it, also when
					// the block it is in ends before.
					y = max(y, l.spanned[len(l.spanned)-1][2])
				}
			}
			y = l.clampAfterBlock(b, k, y0, y, cmc, lastLine)
			// An empty child with clearance: its margins, collapsed with
			// those of the empty siblings after it, do not collapse with
			// b's bottom margin, and b contains them, from where the
			// clearance ends.
			switch {
			case k.cleared && (y < k.y || y == k.y && k.h == 0):
				clearedY, after = k.y-k.m[0], margins{}
				after.add(k.m[0])
				after.add(k.m[2])
			case !math.IsNaN(clearedY) && y <= k.y && k.h == 0 && k.kind == kBlock:
				after.add(k.m[0])
				after.add(k.m[2])
			default:
				clearedY = math.NaN()
			}
			switchMargins()
			// The baselines of a block that clips are no lower than its
			// bottom border edge.
			kb, klb := k.baseline, k.lastBase
			if k.kind == kBlock && k.st.Overflow != "visible" {
				bb := k.y + k.h + k.p[2] + k.b[2]
				kb, klb = min(kb, bb), min(klb, bb)
			}
			if !b.hasBase && k.hasBase && !k.synthBase {
				b.baseline, b.hasBase = kb, true
			}
			if k.hasBase && !k.synthBase {
				b.lastBase = klb
			} else if k.kind == kBlock && k.st.Overflow != "visible" && k.node != nil && (k.fr == nil || !k.fr.orth()) {
				// A block that clips without lines has its baseline at
				// its bottom border edge.
				bb := k.y + k.h + k.p[2] + k.b[2]
				if !b.hasBase {
					b.baseline, b.hasBase = bb, true
				}
				b.lastBase = bb
			}
		}
		end = y
		if !math.IsNaN(clearedY) {
			end = max(end, clearedY+after.val())
			*cmc = margins{}
		}
	}
	// The bottom: margins of the last child collapse through when b has
	// no bottom border, padding or height.
	collapseBottom := !b.establishesBFC() && b.b[2] == 0 && b.p[2] == 0 && cssH < 0
	separated := false
	if collapseBottom && math.Abs(b.clampH(end-b.y, b.parentHeight())-(end-b.y)) > 0.01 {
		// min-height or max-height changes the height: the margins of
		// the last child do not collapse through, and do not count.
		collapseBottom, separated = false, true
	}
	// An empty list item still has a line for its marker.
	markerLine := b.st.markerOutside() && len(b.lines) == 0 && end <= b.y && hasMarker(b)
	if cmc == mc && containsBox(mc.waiting, b) {
		// Nothing ended the collapsing: an empty block. Its margins
		// collapse through it when its height is auto or zero.
		through := !b.establishesBFC() && b.b[2] == 0 && b.p[2] == 0 && cssH <= 0 && (b.st.MinHeight.Auto || b.st.MinHeight.IsZero())
		if through && !markerLine {
			if b.parent == nil || !containsBox(mc.waiting, b.parent) {
				mc.fix(b)
			}
			removeBox(&mc.waiting, b)
			b.y = end + mc.val()
			if len(mc.waiting) > 0 {
				// Its top margin collapses with that of its parent: its
				// border edge is that of the parent, once it is known.
				mc.waiting = append(mc.waiting, b)
			}
			b.h = 0
			b.through = true
			b.throughY = end
			mc.add(b.m[2])
			return
		}
		mc.resolve(end)
		end = b.y
		switchMargins()
	}
	if markerLine {
		a, d := l.markerLine(b)
		end = max(end, b.y+a+d)
	}
	if collapseBottom {
		if cmc != mc {
			mc.pos, mc.neg = max(mc.pos, cmc.pos), min(mc.neg, cmc.neg)
		}
	} else {
		if separated && cmc != mc {
			*cmc = margins{}
		}
		end = cmc.resolve(end)
		if cmc != mc {
			*mc = margins{}
		}
	}
	if b.st.TextBoxTrim != 0 {
		in := fl
		if b.establishesBFC() {
			in = b.floatList
		}
		end = l.trimTextBox(b, end, in)
	}
	h := end - b.y
	if b.establishesBFC() && b.floatList != nil && !clampsLines(b) {
		// The floats of a line-clamp container do not make it taller.
		if fb := b.floatList.bottom(); !math.IsInf(fb, -1) {
			h = max(h, fb-b.y)
		}
	}
	content := h
	b.contentH = content
	if cssH >= 0 {
		if b.ratioGrow {
			h = max(b.calcH(b.st.MinHeight, h, b.parentHeight()), cssH)
		} else {
			h = cssH
		}
	} else {
		h = b.calcH(b.st.Height, h, b.parentHeight())
	}
	kwH := content // the min-content and max-content height
	if rh := b.ratioHeight(b.parentHeight()); rh >= 0 {
		kwH = rh
	}
	if b.legend != nil && b.legend.parent == b && b.legendExtra > 0 {
		x := b.legendExtra
		b.h = max(0, b.kwClampH(b.clampH(max(0, h)+x, b.parentHeight()), kwH+x)-x)
	} else {
		b.h = b.kwClampH(b.clampH(max(0, h), b.parentHeight()), kwH)
	}
	if cssH >= 0 && b != l.spanCtx {
		// Its height is that of its pieces in the columns: the
		// spanners in it before it ends take room besides.
		for _, sp := range l.spanned[spanned:] {
			if sp[0] < b.y+b.h-0.01 {
				b.h += sp[1]
			}
		}
	}
	if dy := l.alignContentShift(b, content); dy != 0 && !l.breaks(b) {
		shiftContent(b, dy)
	}
	if b.st.Display == "list-item" || b.st.markerOutside() {
		// The marker goes before the start of the first line, which is
		// beside the floats from before the list item. The floats in its
		// content do not move it.
		rtl := b.st.Direction == "rtl"
		lx := b.x - b.p[3] - b.b[3] // outside the border box
		if rtl {
			lx = b.x + b.w + b.p[1] + b.b[1]
		}
		var outer floats
		if fl != nil && !b.establishesBFC() {
			for _, f := range fl.list {
				if !isInside(f.box, b) {
					outer.list = append(outer.list, f)
				}
			}
		}
		if len(outer.list) > 0 {
			top, h := b.y, b.st.lineHeightPx(l.font(b.st).LineHeight())
			if len(b.lines) > 0 {
				top, h = b.lines[0].y, b.lines[0].h
			}
			// Without a float beside the line the marker stays outside
			// the border box.
			l0, r0 := outer.space(top, max(h, 1), b.x-b.p[3]-b.b[3], b.x+b.w+b.p[1]+b.b[1])
			if rtl {
				lx = r0
			} else {
				lx = l0
			}
		}
		l.marker(b, lx)
	}
	mc.add(b.m[2])
}

// placeLegend lays out the rendered legend of fieldset b in its top
// border, which grows to hold it, and moves the content of b below it.
func (l *layouter) placeLegend(b *Box) {
	k := b.legend
	k.parent = b
	b.b[0] -= b.legendExtra
	b.y -= b.legendExtra
	top := b.y - b.p[0] - b.b[0] // of the border box of b
	bt := b.b[0]
	var mc margins
	end := l.layoutBlockLevel(k, b.x, top, b.w, -1, &mc, nil)
	mt, mb := k.m[0], k.m[2]
	hb := k.h + k.bpV()
	kTop := end - hb // its border box, without a relative offset
	// Where its border box goes in the border: centered on it when it is
	// smaller, else at its top margin, but not so high that its margin
	// box ends above the border.
	lb := bt - hb
	if lb > 0 {
		lb /= 2
	}
	pos := max(mt, lb-max(mb, 0))
	space := max(bt, pos+hb+mb)
	shift(k, 0, top+pos-kTop)
	dx, _ := relativeOffset(k.st, b.w, -1, b.st.Direction == "rtl")
	r := k.borderBox()
	b.legendGap = [3]float64{r.X - dx - b.x, r.Right() - dx - b.x, pos + hb + mb}
	// The border is painted centered on the legend, inside that space.
	b.legendOff = max(0, min(pos+hb/2-bt/2, space-bt))
	b.legendExtra = space - bt
	b.b[0] += b.legendExtra
	b.y += b.legendExtra
}

// isInside reports whether box k is in box b.
func isInside(k, b *Box) bool {
	for ; k != nil; k = k.parent {
		if k == b {
			return true
		}
	}
	return false
}

// alignContentShift is how far align-content moves the content of block
// container b down, content high, in its content box. Buttons center
// their content.
func (l *layouter) alignContentShift(b *Box, content float64) float64 {
	free := b.h - content
	if b.ctl != CtlNone && b.ctl != CtlCheckbox && b.ctl != CtlRadio || b.pseudo == "scroll-button" {
		return controlShift(b.st, free, true)
	}
	if b.st.Display == "table-cell" {
		return 0
	}
	return contentShift(b.st.AlignContent, free)
}

// breaks tells that the fragmentation of a multi-column container breaks
// the border box of b. Its content is then not aligned: CSS Box
// Alignment 3 leaves alignment across fragments undefined, and the
// content stays at the start of the first fragment, as when it
// overflows.
func (l *layouter) breaks(b *Box) bool {
	ctx := l.fragFor(b)
	if ctx == nil {
		return false
	}
	bb := b.borderBox()
	return bb.Bottom() > ctx.at(bb.Y).bot+mcEps
}

// contentShift is how far align-content v moves content down in the room
// free that is left of the box.
func contentShift(v string, free float64) float64 {
	unsafe := strings.HasPrefix(v, "unsafe ")
	v = strings.TrimPrefix(strings.TrimPrefix(v, "unsafe "), "safe ")
	if free < 0 && !unsafe {
		return 0 // safe: overflowing content stays at the start
	}
	switch v {
	case "center", "space-around", "space-evenly":
		return free / 2
	case "end", "flex-end", "last baseline":
		return free
	}
	return 0
}

// controlShift returns how far align-content moves the content of a form
// control down in the free room of its content box. Normal centers it,
// or keeps it at the start where center is false, as for a textarea.
func controlShift(st *Style, free float64, center bool) float64 {
	v := st.AlignContent
	unsafe := strings.HasPrefix(v, "unsafe ")
	v = strings.TrimPrefix(strings.TrimPrefix(v, "unsafe "), "safe ")
	if v == "normal" && center {
		v = "center"
	}
	if free < 0 && !unsafe {
		return 0 // safe: overflowing content stays at the start
	}
	switch v {
	case "center", "space-around", "space-evenly":
		return free / 2
	case "end", "flex-end", "last baseline":
		return free
	}
	return 0
}

func hasInlineContent(b *Box) bool {
	if mb := markerBox(b); mb != nil && hasMarker(mb) {
		return true // the marker
	}
	for _, k := range b.kids {
		if k.outOfFlow() || k.isFloat() {
			continue
		}
		if k.kind == kInline {
			// An inline with margins, padding or borders makes the line
			// count, even when empty. Its edges may not be resolved yet.
			st := k.st
			if k.b[1]+k.b[3]+k.p[1]+k.p[3] > 0 || st.BorderWidth[1]+st.BorderWidth[3] > 0 ||
				!st.Padding[1].IsZero() || !st.Padding[3].IsZero() || !st.Margin[1].IsZero() || !st.Margin[3].IsZero() ||
				hasInlineContent(k) {
				return true
			}
			continue
		}
		if !k.whitespaceOnly() {
			return true
		}
	}
	return false
}

// measuredCellPct returns the height that a percentage height of b is of.
// While the rows of a table with a height are measured, that of a scroll
// container or a replaced element in a cell of an auto height is of 0, as
// in browsers: its min-height then counts for the height of the row, not
// its content, which it scrolls or scales to.
func (l *layouter) measuredCellPct(b *Box, cbH float64) float64 {
	c := l.measureCell
	if cbH >= 0 || c == nil || !b.st.Height.IsPct() || b.kind != kReplaced && !scrolls(b) {
		return cbH
	}
	p := b.parent
	for p != nil && p != c && (p.kind == kInline || p.kind == kBlock && p.node == nil && p.pseudo == "") {
		p = p.parent
	}
	if p == c {
		return 0
	}
	return cbH
}

func (b *Box) parentHeight() float64 {
	if b.parent == nil {
		return -1
	}
	return b.parent.cssHeight
}

func containsBox(list []*Box, b *Box) bool {
	for _, x := range list {
		if x == b {
			return true
		}
	}
	return false
}

func removeBox(list *[]*Box, b *Box) {
	out := (*list)[:0]
	for _, x := range *list {
		if x != b {
			out = append(out, x)
		}
	}
	*list = out
}

// layoutFloat places a float whose top is at least y.
func (l *layouter) layoutFloat(k *Box, parent *Box, y float64, fl *floats) {
	k.parent = parent
	l.layoutAtomic(k, parent.w, parent.cssHeight)
	mb := k.marginBox()
	if fl == nil {
		fl = &floats{}
	}
	if k.st.Clear != "none" {
		if cy := fl.clearY(k.st.Clear); !math.IsInf(cy, -1) {
			y = max(y, cy)
		}
	}
	x, ty := fl.place(mb.W, mb.H, y, parent.x, parent.x+parent.w, k.st.Float == "left")
	shift(k, x-mb.X, ty-mb.Y)
	fl.list = append(fl.list, floatBox{r: k.marginBox(), left: k.st.Float == "left", box: k, shape: l.floatShape(k, parent.w)})
	// Relative positioning moves it from where it takes room.
	dx, dy := relativeOffset(k.st, parent.w, parent.cssHeight, parent.st.Direction == "rtl")
	shift(k, dx, dy)
}

// layoutAtomic lays out a box that is placed as a whole (an inline-block,
// a float, a positioned box) with its margin box at (0, 0). Its width is
// its specified width or shrinks to fit.
func (l *layouter) layoutAtomic(b *Box, cbW, cbH float64) {
	if b.fr != nil {
		l.frameLayout(b, -1, -1, cbW, cbH)
		return
	}
	if b.rubyCol {
		b.rubyAtEnd = false // until a line ends with it
		l.layoutRubyColumn(b)
		return
	}
	if !b.outOfFlow() {
		cbH = l.measuredCellPct(b, cbH)
	}
	l.resolveEdges(b, cbW)
	st := b.st
	switch {
	case b.kind == kReplaced:
		l.replacedSize(b, cbW, cbH)
	case b.kind == kTable:
		b.x, b.y = b.m[3]+b.b[3]+b.p[3], b.m[0]+b.b[0]+b.p[0]
		l.layoutTable(b, 0, cbW, cbW) // the room includes the margins
		b.x, b.y = b.m[3]+b.b[3]+b.p[3], b.m[0]+b.b[0]+b.p[0]
		l.tableRows(b)
		return
	case !st.Width.Auto:
		if widthKeywords(st) {
			l.intrinsicAt(b, cbW)
		}
		b.w = b.clampW(b.contentWidth(st.Width, cbW), cbW)
	default:
		mn, mx := l.intrinsicAt(b, cbW)
		avail := cbW - b.m[1] - b.m[3]
		if b == l.roomOf {
			avail = l.roomW - b.m[1] - b.m[3]
		}
		w := min(max(mn, avail), mx) - b.bpH()
		if st.Width.Kw != css.KwNone {
			w = b.kwWidth(st.Width, b.cMinW, b.cMaxW, cbW, cbW)
		}
		if b.blockRatio() > 0 {
			w = b.ratioWidth(w, mn-b.bpH(), cbH)
		}
		b.w = b.clampW(max(0, w), cbW)
	}
	b.x = b.m[3] + b.b[3] + b.p[3]
	b.y = b.m[0] + b.b[0] + b.p[0]
	cssH := b.definiteHeight(cbH)
	b.ratioGrow = false
	if ch := l.containHeight(b, cbH); ch >= 0 {
		cssH = ch
	} else if rh := b.ratioHeight(cbH); rh >= 0 && b.kind != kFlex && b.kind != kGrid {
		cssH, b.ratioGrow = rh, b.ratioGrows()
	}
	switch b.kind {
	case kReplaced:
	case kFlex:
		l.layoutFlex(b, cssH)
	case kGrid:
		l.layoutGrid(b, cssH)
	default:
		b.floatList = &floats{}
		mc := margins{}
		l.layoutChildren(b, cssH, &mc, b.floatList, false)
	}
}

// ---- absolute positioning ----

func (l *layouter) containingBlock(b *Box) Rect {
	r, cbBox := l.containingBlockOf(b)
	return l.cbInFrame(r, cbBox, b)
}

// containingBlockOf returns the containing block of the positioned box b
// and the box that makes it, nil for the viewport or the initial
// containing block.
func (l *layouter) containingBlockOf(b *Box) (Rect, *Box) {
	next := func(p *Box) *Box {
		if p.inlineParent != nil {
			return p.inlineParent // a float in an inline
		}
		return cbParent(p)
	}
	fixed := b.st.Position == "fixed" || b.st.fixedIn
	for p := next(b); p != nil; p = next(p) {
		if !fixed && p.st.positioned() || p.containsFixed() {
			if p.relOf != nil && !p.containsFixed() {
				p = p.relOf
			}
			if p.kind == kGrid && p.gridLast != nil {
				return p.gridLast.absArea(b), p // its grid area
			}
			if p.kind == kInline {
				if r, _, ok := inlineCB(p, absFlows(b)); ok {
					return r, p
				}
				continue
			}
			return p.paddingBox(), p
		}
	}
	return Rect{0, 0, l.vw, l.vh}, nil
}

// cbParent returns the parent of b in the chain of containing blocks: a
// spanner is in its multi-column container, not in the boxes between
// them.
func cbParent(b *Box) *Box {
	if b.st.Cols.SpanAll {
		for p := b.parent; p != nil; p = p.parent {
			if p.mcol != nil && containsBox(p.mcol.spanners, b) {
				return p
			}
		}
	}
	return b.parent
}

func union(a, b Rect) Rect {
	x0, y0 := min(a.X, b.X), min(a.Y, b.Y)
	x1, y1 := max(a.Right(), b.Right()), max(a.Bottom(), b.Bottom())
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// absSelfAlign returns how justify-self (axis 0) or align-self (axis 1)
// aligns an absolutely positioned box in the room between its insets, as
// start, end, center, left or right, or "" when it stretches (normal,
// stretch, auto). A box that does not stretch has its fit-content size
// there (CSS Position 3, 4.1 and CSS Box Alignment 3, 6.1). Baseline
// alignment falls back to start or end.
func absSelfAlign(b *Box, cbRTL bool, axis int) string {
	v := b.st.Grid.JustifySelf
	if axis == 1 {
		v = b.st.AlignSelf
	}
	return absAlignValue(b, v, cbRTL, axis)
}

// absAlignValue is absSelfAlign for the value v, in a containing block
// that is right-to-left when cbRTL.
func absAlignValue(b *Box, v string, cbRTL bool, axis int) string {
	switch v = stripSafe(v); v {
	case "center", "anchor-center":
		return "center"
	case "start", "flex-start", "baseline", "first baseline":
		return "start"
	case "end", "flex-end", "last baseline":
		return "end"
	case "self-start", "self-end":
		if axis == 0 && b.st.Direction == "rtl" != cbRTL {
			if v == "self-start" {
				return "end"
			}
			return "start"
		}
		return strings.TrimPrefix(v, "self-")
	case "left", "right":
		if axis == 1 {
			return "start"
		}
		return v
	}
	return ""
}

// absRoom returns the room that the margin box of the absolutely
// positioned box b has in the containing block cb, between its insets or
// from its static position on, horizontally (axis 0) or vertically (1).
func (l *layouter) absRoom(b *Box, cb Rect, axis int) float64 {
	st := b.st
	start, size, at, rtl := cb.X, cb.W, b.staticX, b.staticRTL
	a, z := st.Left, st.Right
	if axis == 1 {
		start, size, at, rtl = cb.Y, cb.H, b.staticY, false
		if b.staticTop != nil {
			at = b.staticTop.y
		}
		a, z = st.Top, st.Bottom
	}
	end := start + size
	switch {
	case !a.Auto && !z.Auto:
		return size - a.Resolve(size) - z.Resolve(size)
	case !a.Auto:
		return size - a.Resolve(size)
	case !z.Auto:
		return size - z.Resolve(size)
	}
	if lo, hi, at, ok := b.staticPlace(axis); ok {
		return staticRoom(lo, hi, at, start, end)
	}
	switch {
	case b.staticFlex != nil:
		// The room from where the alignment puts the box (CSS Box
		// Alignment 3, 5.1): to the far edge of the containing block, or
		// twice to the nearer one when centered.
		pos := func(size float64) float64 {
			if axis == 1 {
				_, y := l.flexStaticPos(b, -1, size)
				return y
			}
			x, _ := l.flexStaticPos(b, size, -1)
			return x
		}
		p0 := pos(0)
		switch k := p0 - pos(1); {
		case k > 0.75:
			return p0 - start
		case k > 0.25:
			return 2 * min(p0-start, end-p0)
		}
		return end - p0
	case rtl:
		return b.staticR - start // right is the static position (CSS 2 10.3.7)
	}
	return end - at
}

func (l *layouter) layoutAbsolute(b *Box) {
	cb, cbBox := l.containingBlockOf(b)
	cb = l.cbInFrame(cb, cbBox, b)
	if cbBox == nil {
		cbBox = l.root
	}
	// Over-constrained, the end sides of the containing block give way.
	ends := absEnds(b, cbBox)
	if b.fr != nil {
		l.frameAbsolute(b, cb, ends)
		return
	}
	cbRTL := ends.left
	st := b.st
	// The static position moves with the relatively positioned inline
	// boxes the box is in.
	for p := b.inlineParent; p != nil && p.kind == kInline && b.parent != nil; p = p.parent {
		dx, dy := relativeOffset(p.st, b.parent.w, b.parent.cssHeight, b.parent.st.Direction == "rtl")
		b.staticX += dx
		b.staticR += dx
		if b.parent.mirror {
			dy = -dy // in the line
		}
		b.staticY += dy
	}
	l.resolveEdges(b, cb.W)
	autoL, autoR := st.Left.Auto, st.Right.Auto
	left, right := st.Left.Resolve(cb.W), st.Right.Resolve(cb.W)
	if widthKeywords(st) {
		l.intrinsicAt(b, cb.W)
	}
	// Width.
	var w float64
	ratioH := -1.0 // a height that the width follows from through aspect-ratio
	if b.blockRatio() > 0 && st.Width.Auto {
		ratioH = l.absRatioHeight(b, cb)
	}
	roomW, roomH := l.absStretchRoom(b, cb)
	alignX, alignY := absSelfAlign(b, cbRTL, 0), absSelfAlign(b, cbRTL, 1)
	switch {
	case b.kind == kReplaced:
		if st.Width.Auto && st.Width.Kw == css.KwStretch || st.Height.Auto && st.Height.Kw == css.KwStretch {
			l.replacedSize(b, roomW, roomH)
		} else {
			l.replacedSize(b, cb.W, cb.H)
		}
		if (b.ctl != CtlNone && b.ctl != CtlCheckbox && b.ctl != CtlRadio || b.isGauge) && b.img == nil {
			// A form control stretches between insets, like a block,
			// where its size is auto.
			if st.Width.Auto && st.Width.Kw == 0 && !autoL && !autoR {
				b.w = max(0, b.clampW(cb.W-left-right-b.mbpH(), cb.W))
			}
			if st.Height.Auto && st.Height.Kw == 0 && !st.Top.Auto && !st.Bottom.Auto {
				h := cb.H - st.Top.Resolve(cb.H) - st.Bottom.Resolve(cb.H) - b.m[0] - b.m[2] - b.bpV()
				b.h = max(0, b.clampH(h, cb.H))
			}
		}
		w = b.w
	case b.kind == kTable:
		// The table algorithm sizes the table in the room the insets
		// leave; it is not stretched.
		room := cb.W
		switch {
		case !autoL && !autoR:
			room = cb.W - left - right
		case !autoL:
			room = cb.W - left
		case !autoR:
			room = cb.W - right
		case b.staticFlex != nil:
		case b.staticRect != staticNone:
			room = l.absRoom(b, cb, 0)
		case b.staticRTL:
			room = b.staticR - cb.X
		default:
			room = cb.Right() - b.staticX
		}
		// Never more than the containing block has.
		l.layoutTable(b, 0, min(room, cb.W), cb.W)
		w = b.w
		l.resolveEdges(b, cb.W) // its margins are worked out below
	case !st.Width.Auto:
		w = b.clampW(b.contentWidth(st.Width, cb.W), cb.W)
	case st.Width.Kw == css.KwStretch:
		w = b.clampW(roomW-b.mbpH(), cb.W)
	case ratioH >= 0:
		mn, _ := l.intrinsic(b)
		w = b.ratioW(ratioH)
		if st.MinWidth.Auto && st.Overflow == "visible" {
			w = max(w, mn-b.bpH())
		}
		w = b.clampW(w, cb.W)
	case !autoL && !autoR && !st.Width.Content() && alignX == "":
		w = cb.W - left - right - b.mbpH()
		if b.blockRatio() > 0 {
			w = b.transferW(w, cb.H)
		}
		w = b.clampW(w, cb.W)
	default:
		mn, mx := l.intrinsic(b)
		avail := l.absRoom(b, cb, 0) - b.m[1] - b.m[3]
		w = min(max(mn, avail), mx) - b.bpH()
		if st.Width.Content() {
			w = b.kwWidth(st.Width, b.cMinW, b.cMaxW, avail+b.m[1]+b.m[3], cb.W)
		}
		if b.blockRatio() > 0 {
			w = b.transferW(w, cb.H)
		}
		w = b.clampW(w, cb.W)
	}
	b.w = max(0, w)
	// Horizontal position.
	var x float64
	switch {
	case !autoL && !autoR && st.Margin[1].Auto && st.Margin[3].Auto:
		b.m[3], b.m[1] = ends.autoMargins(cb.W-left-right-b.w-b.bpH(), 0)
		x = cb.X + left
	case !autoL && !autoR && st.Margin[1].Auto != st.Margin[3].Auto:
		// One auto margin: it takes what is left, even when negative.
		free := cb.W - left - right - b.w - b.bpH() - b.m[1] - b.m[3]
		if st.Margin[3].Auto {
			b.m[3] = free
		} else {
			b.m[1] = free
		}
		x = cb.X + left
	case !autoL && !autoR && alignX != "" && !st.Margin[1].Auto && !st.Margin[3].Auto:
		// Aligned by justify-self between the insets.
		x = cb.X + left + alignOffset(cb.W-left-right-b.w-b.mbpH(), alignX, cbRTL)
	case !autoL && !autoR && cbRTL:
		// Over-constrained: left gives way in a right-to-left block.
		x = cb.Right() - right - b.w - b.mbpH()
	case !autoL:
		x = cb.X + left
	case !autoR:
		x = cb.Right() - right - b.w - b.mbpH()
	case b.staticFlex != nil:
		x, _ = l.flexStaticPos(b, b.w+b.mbpH(), -1)
	case b.staticRect != staticNone:
		lo, hi, at, _ := b.staticPlace(0)
		x = lo + at*(hi-lo-b.w-b.mbpH())
	case b.staticRTL:
		x = b.staticR - b.w - b.mbpH()
	default:
		x = b.staticX
	}
	// Height and vertical position.
	autoT, autoB := st.Top.Auto, st.Bottom.Auto
	top, bottom := st.Top.Resolve(cb.H), st.Bottom.Resolve(cb.H)
	cssH := b.definiteHeight(cb.H)
	b.ratioGrow = false
	// Size containment sets the height of the contents, not the one
	// that the insets give.
	insetH := !autoT && !autoB && b.kind != kReplaced && b.kind != kTable && !st.Height.Content() && alignY == ""
	if ratioH >= 0 {
		cssH = ratioH
	} else if ch := l.containHeight(b, cb.H); ch >= 0 && !insetH {
		cssH = ch
	} else if rh := b.ratioHeight(cb.H); rh >= 0 && b.kind != kFlex && b.kind != kGrid {
		cssH, b.ratioGrow = rh, b.ratioGrows()
	}
	if st.Height.Auto && st.Height.Kw == css.KwStretch && b.kind != kReplaced {
		cssH = b.clampH(max(0, roomH-b.m[0]-b.m[2]-b.bpV()), cb.H)
	}
	if cssH < 0 && !autoT && !autoB && b.kind != kReplaced && b.kind != kTable && !st.Height.Content() && alignY == "" {
		// Auto margins are 0 here; when max-height limits the height,
		// they take the rest below.
		cssH = max(0, cb.H-top-bottom-b.m[0]-b.m[2]-b.bpV())
	}
	if cssH >= 0 && !autoT && !autoB && st.Margin[0].Auto && st.Margin[2].Auto && b.kind != kReplaced {
		// Auto margins center the box between top and bottom, also when
		// that makes them negative.
		b.m[0], b.m[2] = ends.autoMargins(cb.H-top-bottom-b.clampH(cssH, cb.H)-b.bpV(), 1)
	} else if cssH >= 0 && !autoT && !autoB && st.Margin[0].Auto != st.Margin[2].Auto && b.kind != kReplaced {
		// One auto margin takes what is left.
		free := cb.H - top - bottom - b.clampH(cssH, cb.H) - b.bpV() - b.m[0] - b.m[2]
		if st.Margin[0].Auto {
			b.m[0] = free
		} else {
			b.m[2] = free
		}
	}
	b.x = x + b.m[3] + b.b[3] + b.p[3]
	b.y = b.m[0] + b.b[0] + b.p[0]
	switch b.kind {
	case kReplaced:
	case kTable:
		// The table lays out its own edges, in the room of its margin
		// box at x, but keeps the vertical margins found here.
		mt, mb := b.m[0], b.m[2]
		l.layoutTable(b, x, b.w+b.mbpH(), cb.W)
		l.tableRows(b)
		b.m[0], b.m[2] = mt, mb
	case kFlex:
		l.layoutFlex(b, cssH)
	case kGrid:
		l.layoutGrid(b, cssH)
	default:
		b.floatList = &floats{}
		mc := margins{}
		l.layoutChildren(b, cssH, &mc, b.floatList, false)
	}
	if cssH >= 0 && b.kind != kReplaced && !b.ratioGrow {
		b.h = b.clampH(cssH, cb.H)
		if b.kind == kBlock {
			b.h = b.kwClampH(b.h, b.contentH)
		}
	}
	if (cssH < 0 || b.kind == kReplaced) && !autoT && !autoB && (st.Margin[0].Auto || st.Margin[2].Auto) {
		// A height from the content or a replaced element: auto margins
		// take what is left between top and bottom, now that it is known.
		free := cb.H - top - bottom - b.h - b.bpV() - b.m[0] - b.m[2]
		switch {
		case st.Margin[0].Auto && st.Margin[2].Auto:
			b.m[0], b.m[2] = ends.autoMargins(free, 1)
		case st.Margin[0].Auto:
			b.m[0] = free
		default:
			b.m[2] = free
		}
	}
	mb := b.marginBox()
	var y float64
	switch {
	case !autoT && !autoB && alignY != "" && !st.Margin[0].Auto && !st.Margin[2].Auto:
		// Aligned by align-self between the insets.
		y = cb.Y + top + alignOffset(cb.H-top-bottom-mb.H, alignY, ends.top)
	case !autoT && (autoB || !ends.top || st.Margin[0].Auto || st.Margin[2].Auto):
		y = cb.Y + top
	case !autoB:
		y = cb.Bottom() - bottom - mb.H
	case b.staticFlex != nil:
		_, y = l.flexStaticPos(b, -1, mb.H)
	case b.staticRect != staticNone:
		lo, hi, at, _ := b.staticPlace(1)
		y = lo + at*(hi-lo-mb.H)
	default:
		y = b.staticY
		if b.staticTop != nil {
			y = b.staticTop.y
		}
	}
	shift(b, 0, y-mb.Y)
}

// ---- replaced elements ----

// isAudio reports whether b is an audio element, whose controls do not
// take an aspect-ratio, as in browsers.
func (b *Box) isAudio() bool { return b.node != nil && b.node.DataAtom == atom.Audio }

// compressible reports whether b is a form control whose min-content
// contribution a percentage size can compress: one that is not like a
// button (CSS Sizing 3, 5.2.2).
func (b *Box) compressible() bool {
	if b.kind != kReplaced || b.img != nil {
		return false
	}
	switch b.ctl {
	case CtlText, CtlPassword, CtlRange, CtlTextArea, CtlSelect, CtlCheckbox, CtlRadio:
		return true
	}
	return b.isGauge
}

// replacedSize sets the content size of a replaced element.
func (l *layouter) replacedSize(b *Box, cbW, cbH float64) {
	st := b.st
	iw, ih := b.intrW, b.intrH
	noRatio := b.noRatio
	if st.ContainSize != 0 {
		// Size containment: the natural size is that of
		// contain-intrinsic-size, without a ratio.
		iw, ih, noRatio = max(0, st.CISW), max(0, st.CISH), true
		if st.ContainSize&2 == 0 {
			ih = b.intrH
		}
	}
	if b.ctl != CtlNone && b.img == nil {
		f := l.font(st)
		switch b.ctl {
		case CtlText, CtlPassword, CtlRange:
			// The content box: as wide as the size attribute says,
			// and a line high.
			iw, ih = b.intrW, f.LineHeight()
			noRatio = true
		case CtlTextArea:
			// The content box, of its columns and rows of its line
			// height.
			if st.ContainSize&2 == 0 {
				ih = b.intrH * st.lineHeightPx(f.LineHeight())
			}
			noRatio = true
		case CtlSelect, CtlCheckbox, CtlRadio:
			// These sizes are of the border box. A form control has a
			// natural size, not a ratio.
			if b.ctl == CtlSelect {
				arrow := 28 * st.scale
				if !b.selectArrow() {
					// Without its ::picker-icon, the text and its padding.
					arrow = b.bpH()
				}
				iw, ih = f.Width(b.imgURL)+arrow, st.lineHeightPx(f.LineHeight())+4*st.scale
				if st.ContainSize&1 != 0 {
					// Size containment: as wide as without options.
					iw = max(0, st.CISW) + arrow
				}
				if st.AppearanceNone {
					// Without its native look its content box is a
					// line high.
					ih = st.lineHeightPx(f.LineHeight()) + b.bpV()
				}
			}
			iw, ih = max(0, iw-b.bpH()), max(0, ih-b.bpV())
			noRatio = true
		}
	}
	ratio := 0.0
	if iw > 0 && ih > 0 && !noRatio {
		ratio = iw / ih
	}
	// aspect-ratio replaces the natural ratio, unless it has auto and
	// there is one. Without auto, it is of the box that box-sizing names.
	onBorder := false
	if st.AspectRatio > 0 && (!st.AspectAuto || ratio == 0) && !b.isAudio() {
		ratio = st.AspectRatio
		onBorder = !st.AspectAuto && st.BoxSizing == "border-box"
	}
	hOf := func(w float64) float64 {
		if onBorder {
			return max(0, (w+b.bpH())/ratio-b.bpV())
		}
		return w / ratio
	}
	wOf := func(h float64) float64 {
		if onBorder {
			return max(0, (h+b.bpV())*ratio-b.bpH())
		}
		return h * ratio
	}
	var w, h float64
	wSet := !st.Width.Auto && (!st.Width.IsPct() || cbW >= 0) || b.stretchesWidth() && cbW >= 0
	hSet := !st.Height.Auto && (!st.Height.IsPct() || cbH >= 0) || st.Height.Kw == css.KwStretch && cbH >= 0
	// stretch fills the containing block with the margin box.
	specW := func() float64 {
		if b.stretchesWidth() {
			return max(0, cbW-b.m[1]-b.m[3]-b.bpH())
		}
		return b.contentWidth(st.Width, cbW)
	}
	specH := func() float64 {
		if st.Height.Auto && st.Height.Kw == css.KwStretch {
			return max(0, cbH-b.m[0]-b.m[2]-b.bpV())
		}
		return b.contentHeight(st.Height, cbH)
	}
	switch {
	case wSet && hSet:
		w, h = specW(), specH()
	case !wSet && !hSet && b.fillW && cbW >= 0:
		// As a block would: the width of the containing block.
		w = max(0, cbW-b.m[1]-b.m[3]-b.bpH())
		if ratio > 0 {
			h = hOf(w)
		} else {
			h = ih
		}
	case wSet:
		w = specW()
		if ratio > 0 {
			h = hOf(w)
		} else {
			h = ih
		}
	case hSet:
		h = specH()
		if ratio > 0 {
			w = wOf(h)
			if b.ctl == CtlSelect && st.MinWidth.Auto && st.MinWidth.Kw == css.KwNone && !st.MinWidth.CalcSize() {
				// The automatic minimum of a box with aspect-ratio:
				// no narrower than its content.
				w = max(w, iw)
			}
		} else {
			w = iw
		}
	default:
		w, h = iw, ih
		if st.AspectRatio > 0 && ratio == st.AspectRatio && b.ctl == CtlNone {
			// The natural size takes the ratio that aspect-ratio gives.
			if iw > 0 {
				h = hOf(iw)
			} else if ih > 0 {
				w = wOf(ih)
			}
		}
	}
	// The min-content and max-content sizes, for min and max sizes with
	// sizing keywords: those of an auto size.
	b.cMinW, b.cDone = iw, true
	if hSet && ratio > 0 {
		b.cMinW = wOf(h)
	}
	b.cMinW += b.bpH()
	b.cMaxW = b.cMinW
	if b.compressible() && st.Width.IsPct() {
		// A percentage width of a form control is of 0 for its
		// min-content size (CSS Sizing 3, 5.2.2).
		b.cMinW = b.contentWidth(st.Width, 0) + b.bpH()
	}
	autoH := func(w float64) float64 {
		switch {
		case wSet && ratio > 0:
			return hOf(w)
		case ratio > 0 && ratio == st.AspectRatio && iw > 0 && !b.fillW && b.ctl == CtlNone:
			// The natural width with the ratio of aspect-ratio, as the
			// natural size is above.
			return hOf(iw)
		}
		return ih
	}
	// min/max keep the ratio where they can.
	cw := b.clampW(w, cbW)
	if cw != w && ratio > 0 && !hSet {
		h = hOf(cw)
	}
	w = cw
	ch := b.kwClampH(b.clampH(h, cbH), autoH(w))
	if ch != h && ratio > 0 && !wSet {
		w = b.clampW(wOf(ch), cbW)
	}
	b.w, b.h = max(0, w), max(0, ch)
	for _, k := range b.kids {
		if k.outOfFlow() {
			// The absolutely positioned descendants of a list box, at
			// the start of its content box.
			k.parent = b
			k.staticX, k.staticR, k.staticY = b.x, b.x+b.w, b.y
			k.staticRTL, k.staticRect = st.Direction == "rtl", staticNone
			l.abs = append(l.abs, k)
		}
	}
	if b.ctl == CtlSelect && st.AppearanceBase && b.img == nil {
		// The base look of a select has min-inline-size
		// calc-size(auto, max(size, 24px)) and min-block-size
		// calc-size(auto, max(size, 24px, 1lh)), on its border box.
		if st.MinWidth.Auto && st.MinWidth.Kw == css.KwNone && !st.MinWidth.CalcSize() {
			b.w = max(b.w, 24*st.scale-b.bpH())
		}
		if st.MinHeight.Auto && st.MinHeight.Kw == css.KwNone && !st.MinHeight.CalcSize() {
			lh := st.lineHeightPx(l.font(st).LineHeight())
			b.h = max(b.h, max(24*st.scale, lh)-b.bpV())
		}
	}
}

// selectArrow tells whether a select shows its arrow: with its native
// look always, with its base look when its ::picker-icon is shown.
func (b *Box) selectArrow() bool {
	return !b.st.AppearanceBase || b.pickerIcon == nil || b.pickerIcon.Display != "none"
}

// ---- list markers ----

func romanize(n int, upper bool) string {
	if n <= 0 || n >= 4000 {
		return strconv.Itoa(n)
	}
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"m", "cm", "d", "cd", "c", "xc", "l", "xl", "x", "ix", "v", "iv", "i"}
	out := ""
	for i, v := range vals {
		for n >= v {
			out += syms[i]
			n -= v
		}
	}
	if upper {
		b := []byte(out)
		for i := range b {
			b[i] -= 32
		}
		return string(b)
	}
	return out
}

func alpha(n int, upper bool) string {
	if n <= 0 {
		return strconv.Itoa(n)
	}
	s := ""
	for n > 0 {
		n--
		c := byte('a' + n%26)
		if upper {
			c -= 32
		}
		s = string(c) + s
		n /= 26
	}
	return s
}

// markerText returns the text of a list marker, or "" for a bullet shape.
func markerText(st *Style, n int) (string, bool) {
	switch st.ListType {
	case "none":
		return "", false
	case "disc", "circle", "square", "disclosure-closed", "disclosure-open":
		return "", true
	case "decimal":
		return strconv.Itoa(n) + ". ", true
	case "decimal-leading-zero":
		if n < 10 && n >= 0 {
			return "0" + strconv.Itoa(n) + ". ", true
		}
		return strconv.Itoa(n) + ". ", true
	case "lower-roman":
		return romanize(n, false) + ". ", true
	case "upper-roman":
		return romanize(n, true) + ". ", true
	case "lower-alpha", "lower-latin":
		return alpha(n, false) + ". ", true
	case "upper-alpha", "upper-latin":
		return alpha(n, true) + ". ", true
	}
	if len(st.ListType) > 1 && (st.ListType[0] == '"' || st.ListType[0] == '\'') {
		return css.Unquote(st.ListType), true
	}
	return formatCounter(n, st.ListType) + ". ", true
}

// marker makes the marker of a list item, outside its box at the
// baseline of its first line.
func (l *layouter) marker(b *Box, lx float64) {
	// A box can be laid out more than once, as flex and grid items are:
	// the marker of the last layout replaces the earlier ones.
	old := b.markerLines
	b.markerOp, b.markerLines = b.markerOp[:0], nil
	st, text, shape, ok := listMarker(b)
	if !hasMarker(b) || b.st.ListPos == "inside" {
		return // an inside marker is laid out with the first line
	}
	f := l.font(st)
	if b.st.Direction == "rtl" {
		// In a right-to-left list item the marker is on the right of
		// lx, the right edge: it is made as on the left, then mirrored.
		n0 := len(b.markerOp)
		defer func() {
			for i := n0; i < len(b.markerOp); i++ {
				op := &b.markerOp[i]
				switch op.Kind {
				case OpText:
					// Text is placed from lx on already.
				case OpPoly:
					for j := range op.Pts {
						op.Pts[j].X = 2*lx - op.Pts[j].X
					}
				default:
					op.R.X = 2*lx - op.R.X - op.R.W
				}
			}
		}()
	}
	a, d := l.markerLine(b)
	base := b.y + a
	if b.mirror {
		base = b.y + d
	}
	if b.hasBase {
		base = b.baseline
	} else if fb := firstBaseline(b); fb != 0 {
		base = fb
	}
	if b.mirror {
		// The shapes are placed in the line, which lies upside down in
		// the frame. Text is mirrored when it is painted.
		n0, dom := len(b.markerOp), base
		defer func() {
			for i := n0; i < len(b.markerOp); i++ {
				op := &b.markerOp[i]
				op.R.Y = 2*dom - op.R.Y - op.R.H
				for j := range op.Pts {
					op.Pts[j].Y = 2*dom - op.Pts[j].Y
				}
			}
		}()
	}
	base += b.alphaShift(f)
	if imageMarker(b, st) {
		if img, w, h := l.markerImage(st); img != nil {
			x := lx - w
			if b.markerKind == markerNormal {
				x -= 7 * st.scale // the gap browsers leave after the image of list-style-image
			}
			b.markerOp = append(b.markerOp, Op{Kind: OpImage, R: Rect{x, base - h, w, h}, Img: img})
			return
		}
		if !ok {
			return
		}
	}
	if shape {
		// A bullet shape.
		sz := max(3, math.Round(st.FontSize*0.33))
		x := lx - st.FontSize*0.5 - sz - st.FontSize*0.35
		y := base - f.Ascent()*0.45 - sz/2
		r := Rect{x, y, sz, sz}
		switch b.st.ListType {
		case "disclosure-closed", "disclosure-open":
			t := math.Round(st.FontSize * 0.5)
			x, y := lx-st.FontSize*0.5-t, base-f.Ascent()*0.4-t/2
			pts := []Point{{x, y}, {x + t, y + t/2}, {x, y + t}} // pointing right
			if b.st.ListType == "disclosure-open" {
				pts = []Point{{x, y}, {x + t, y}, {x + t/2, y + t}} // pointing down
			}
			b.markerOp = append(b.markerOp, Op{Kind: OpPoly, Pts: pts, Color: st.fillColor()})
		case "circle":
			b.markerOp = append(b.markerOp, Op{Kind: OpEllipse, R: r, Color: st.fillColor(), Width: max(1, sz/6)})
		case "square":
			b.markerOp = append(b.markerOp, Op{Kind: OpFill, R: r, Color: st.fillColor()})
		default:
			b.markerOp = append(b.markerOp, Op{Kind: OpEllipse, R: r, Color: st.fillColor()})
		}
		return
	}
	tst := l.markerStyle(st, b.markerSt == nil, 1)
	if b.lineT == nil && !plainMarker(tst, text) {
		l.outsideMarker(b, old, st, text, base-b.alphaShift(f), lx)
		return
	}
	// Plain text is drawn as it is, which is quicker.
	base -= b.alphaShift(f)
	f = l.font(tst)
	base += b.alphaShift(f)
	// The marker is an isolate: its text is ordered on its own, and goes
	// before the start of the line, which is on the right in a
	// right-to-left list item.
	runs := visualRuns(text, st.Direction == "rtl")
	x := lx
	if b.st.Direction != "rtl" {
		for _, r := range runs {
			x -= f.Width(r.text)
		}
	}
	for _, r := range runs {
		b.markerOp = append(b.markerOp, Op{Kind: OpText, X: x, Y: base, Text: r.text, Font: f, Color: st.fillColor(), RTL: r.rtl})
		x += f.Width(r.text)
	}
}

// plainMarker tells that the text of a marker in style st looks the same
// drawn as it is as laid out on a line: it is printable ASCII, and no
// property changes its spacing, case or look.
func plainMarker(st *Style, text string) bool {
	for i := range len(text) {
		if text[i] < ' ' || text[i] > '~' {
			return false
		}
	}
	return st.LetterSpacing == 0 && st.WordSpacing == 0 && st.TextTransform == "" && st.WordSpaceTransform == "" &&
		len(st.TextShadow) == 0 && st.DecoAll == 0 && st.StrokeW == 0 && st.Upright == 0 &&
		(st.fx.variant[1] == "" || st.fx.variant[1] == "normal") && (st.fx.variant[5] == "" || st.fx.variant[5] == "normal")
}

// outsideMarker lays out the text of the outside marker of list item b
// on a line of its own, as an inside marker starts a line, so that all
// the text properties of ::marker apply. The line ends at lx, or starts
// there in a right-to-left list item, with its baseline at base. The line
// of an earlier layout, old, is moved when it has the same text in the
// same style st.
func (l *layouter) outsideMarker(b, old *Box, st *Style, text string, base, lx float64) {
	bst := l.markerStyle(b.st, false, 2)
	m := old
	if m == nil || m.st != bst || m.markerSt != st || m.text != text {
		m = &Box{kind: kBlock, st: bst, parent: b, markerOf: b, inlineFC: true, cssHeight: -1, colSpan: 1, rowSpan: 1, w: 1e6,
			markerSt: st, text: text}
		// Its baseline is that of the item: central in vertical text.
		m.central, m.inner, m.mirror = b.central, b.inner, b.mirror
		l.layoutInline(m, nil)
	}
	if len(m.lines) == 0 {
		return
	}
	x0, x1 := math.Inf(1), math.Inf(-1)
	for _, ln := range m.lines {
		for _, fr := range ln.frags {
			x0, x1 = min(x0, fr.x), max(x1, fr.x+fr.w)
		}
	}
	if x0 > x1 {
		return
	}
	dx := lx - x1
	if b.st.Direction == "rtl" {
		dx = lx - x0
	}
	shift(m, dx, base-m.lineBase(m.lines[0]))
	b.markerLines = m
}

// markerLine returns the height above and below the baseline of the line
// of the outside marker of list item b when b has no lines of its own:
// the strut of b and the marker, an image on the baseline or text.
func (l *layouter) markerLine(b *Box) (above, below float64) {
	half := func(st *Style) (float64, float64) {
		f := l.font(st)
		a, d := b.fontExtent(f)
		hl := (st.lineHeightPx(f.LineHeight()) - (a + d)) / 2
		return a + hl, d + hl
	}
	above, below = half(b.st)
	st, _, _, ok := listMarker(b)
	if imageMarker(b, st) {
		if img, _, h := l.markerImage(st); img != nil {
			return max(above, h), below
		}
	}
	if ok && st != b.st {
		a, d := half(st)
		above, below = max(above, a), max(below, d)
	}
	return above, below
}

// markerImage returns the image of list-style-image with style st and its
// size in device pixels, or nil while it is not loaded. An image without
// a natural size, as a gradient, is sized to fit a square of 1em.
func (l *layouter) markerImage(st *Style) (image.Image, float64, float64) {
	em := st.FontSize
	if g := st.ListGradient; g != nil {
		return l.doc.gradientImage(g, em, em, st.Color), em, em
	}
	img := l.doc.image(st.ListImage, st)
	if img == nil {
		l.doc.wantImage(st.ListImage)
		return nil, 0, 0
	}
	si, ok := img.(*svg.Image)
	if !ok || si.Src == "" {
		w, h := imageSize(img)
		res := st.ListRes
		if res <= 0 {
			res = 1
		}
		return img, w * st.scale / res, h * st.scale / res
	}
	w, h, ratio := svg.Natural(si.Src)
	w, h = w*st.scale, h*st.scale
	switch {
	case w > 0 && h > 0:
	case w > 0:
		h = em
		if ratio > 0 {
			h = w / ratio
		}
	case h > 0:
		w = em
		if ratio > 0 {
			w = h * ratio
		}
	case ratio > 0:
		w, h = min(em, em*ratio), min(em, em/ratio)
	default:
		w, h = em, em
	}
	if m := l.doc.svgImage(si, int(math.Round(w)), int(math.Round(h)), st.scale, true, st.Dark()); m != nil {
		return m, w, h
	}
	return nil, 0, 0
}

// markerKind tells how the content of ::marker makes the marker.
type markerKind int8

const (
	markerNormal  markerKind = iota // from list-style
	markerContent                   // the text of markerStr
	markerImage                     // the image of content, in the ListImage of markerSt
	markerNone                      // no marker
)

// listMarker returns the style of the marker of list item b and its text,
// "" with shape true for a bullet shape; ok is false without one.
func listMarker(b *Box) (st *Style, text string, shape, ok bool) {
	st = b.st
	if b.markerSt != nil {
		st = b.markerSt
	}
	switch b.markerKind {
	case markerNone, markerImage:
		return st, "", false, false
	case markerContent:
		return st, b.markerStr, false, true
	}
	if b.markerCustom {
		return st, b.markerStr, false, true
	}
	text, ok = markerText(b.st, b.listNumber)
	lt := b.st.ListType
	str := lt != "" && (lt[0] == '"' || lt[0] == '\'')
	return st, text, ok && text == "" && !str, ok
}

// hasMarker reports whether a list item has a marker.
func hasMarker(b *Box) bool {
	st, _, _, ok := listMarker(b)
	return ok || imageMarker(b, st)
}

// imageMarker tells that the marker of list item b, with style st, is an
// image: that of list-style-image, or that of the content of ::marker.
func imageMarker(b *Box, st *Style) bool {
	return (b.markerKind == markerNormal || b.markerKind == markerImage) && (st.ListImage != "" || st.ListGradient != nil)
}

func firstBaseline(b *Box) float64 {
	if len(b.lines) > 0 {
		return b.lineBase(b.lines[0])
	}
	for _, k := range b.kids {
		if k.outOfFlow() || k.isFloat() {
			continue
		}
		if fb := firstBaseline(k); fb != 0 {
			return fb
		}
	}
	return 0
}

// unplaceFloats marks the floats in b as not placed, for b to be laid out
// again.
func unplaceFloats(b *Box) {
	for _, c := range b.kids {
		if c.isFloat() {
			c.placed = false
		}
		unplaceFloats(c)
	}
}

// clearCtx is where clearance is being computed: the floats, and the
// position and margins before the box.
type clearCtx struct {
	fl     *floats
	y      float64
	before margins
}

// flowWidth returns the content width of a block in normal flow in a
// containing block cbW wide, before it is laid out: the width that the
// percentages of its children resolve against.
func (l *layouter) flowWidth(b *Box, cbW float64) float64 {
	l.blockWidth(b, 0, cbW, cbW, -1)
	w := b.w
	l.resolveEdges(b, cbW) // blockWidth gives auto margins their size
	return w
}

// adjoiningMargins adds to m the top margins of the boxes in kids that
// collapse with it before any content: those of the first in-flow box and
// of its first children, and both margins of empty boxes on the way.
func (l *layouter) adjoiningMargins(kids []*Box, cbW float64, m *margins) bool {
	for _, k := range kids {
		if k.outOfFlow() || k.isFloat() {
			continue
		}
		if k.kind == kTable && k.st.Clear == "none" {
			// Its top margin collapses too, but nothing goes through it.
			l.resolveEdges(k, cbW)
			m.add(k.m[0])
			return false
		}
		if k.kind != kBlock {
			return false
		}
		if k.st.Clear != "none" {
			// Its margins adjoin only when it has no clearance, which
			// is known while clearance is computed.
			c := l.clearCtx
			if c == nil {
				return false
			}
			if cy := c.fl.clearY(k.st.Clear); !math.IsInf(cy, -1) {
				l.resolveEdges(k, cbW)
				tmp := *m
				tmp.add(k.m[0])
				if !k.inlineFC && k.b[0] == 0 && k.p[0] == 0 && !k.establishesBFC() {
					l.adjoiningMargins(k.kids, l.flowWidth(k, cbW), &tmp)
				}
				all := c.before
				all.add(tmp.pos)
				all.add(tmp.neg)
				if c.y+all.val() < cy {
					return false
				}
			}
		}
		l.resolveEdges(k, cbW)
		m.add(k.m[0])
		if k.b[0] != 0 || k.p[0] != 0 || k.establishesBFC() {
			return false
		}
		empty := k.inlineFC && !hasInlineContent(k) && len(k.kids) == 0 || !k.inlineFC && len(k.kids) == 0
		if !empty {
			if k.inlineFC || !l.adjoiningMargins(k.kids, l.flowWidth(k, cbW), m) {
				return false
			}
		}
		// Through an empty box.
		if !k.st.Height.Auto || !(k.st.MinHeight.Auto || k.st.MinHeight.IsZero()) || k.b[2] != 0 || k.p[2] != 0 {
			return false
		}
		m.add(k.m[2])
	}
	return true
}
