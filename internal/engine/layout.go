package engine

import (
	"math"
	"strconv"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html/atom"
)

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }
func itoa(i int) string     { return strconv.Itoa(i) }

// layouter holds the state of one layout pass.
type layouter struct {
	doc    *Document
	fonts  FontSource
	fcache map[string]Font
	vw, vh float64
	scale  float64
	abs    []*Box // absolutely positioned boxes, laid out at the end
	root   *Box
	depth  int
}

func (l *layouter) font(st *Style) Font {
	d := FontDesc{Family: st.FontFamily, Size: math.Round(max(1, st.FontSize)), Weight: st.FontWeight, Italic: st.Italic}
	k := d.key()
	f, ok := l.fcache[k]
	if !ok {
		f = l.fonts.Font(d)
		l.fcache[k] = f
	}
	return f
}

// ---- margins ----

// margins collects adjoining vertical margins that collapse into one.
type margins struct {
	pos, neg float64
	waiting  []*Box // boxes whose top is where the margins end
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
		w.y = ny
	}
	*m = margins{}
	return ny
}

// ---- floats ----

type floatBox struct {
	r    Rect // margin box
	left bool
}

type floats struct {
	list   []floatBox
	minY   float64 // a float may not be placed above an earlier one
	hasMin bool
}

// space returns the horizontal room between x0 and x1 that floats leave
// for something of height h at y.
func (f *floats) space(y, h, x0, x1 float64) (float64, float64) {
	if f == nil {
		return x0, x1
	}
	h = max(h, 0.01)
	for _, fb := range f.list {
		if fb.r.Y < y+h && fb.r.Bottom() > y && fb.r.H > 0 {
			if fb.left {
				x0 = max(x0, fb.r.Right())
			} else {
				x1 = min(x1, fb.r.X)
			}
		}
	}
	return x0, x1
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

func (f *floats) clearY(side string) float64 {
	y := math.Inf(-1)
	if f == nil {
		return y
	}
	for _, fb := range f.list {
		if side == "both" || side == "left" && fb.left || side == "right" && !fb.left {
			y = max(y, fb.r.Bottom())
		}
	}
	return y
}

func (f *floats) bottom() float64 { return f.clearY("both") }

// place finds the position of a float with margin box w x h, at or below y.
func (f *floats) place(w, h, y, x0, x1 float64, left bool) (float64, float64) {
	if f.hasMin {
		y = max(y, f.minY)
	}
	f.hasMin = true
	for range 1000 {
		l, r := f.space(y, h, x0, x1)
		if r-l >= w-0.01 || l == x0 && r == x1 {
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
	st := b.st
	for i := range 4 {
		b.p[i] = max(0, st.Padding[i].Resolve(cbW))
		b.b[i] = st.BorderWidth[i]
		if st.Margin[i].Auto {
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
func (b *Box) contentWidth(l css.Length, cbW float64) float64 {
	w := l.Resolve(cbW)
	if b.st.BoxSizing == "border-box" {
		w -= b.bpH()
	}
	return max(0, w)
}

func (b *Box) contentHeight(l css.Length, cbH float64) float64 {
	h := l.Resolve(cbH)
	if b.st.BoxSizing == "border-box" {
		h -= b.bpV()
	}
	return max(0, h)
}

// clampW applies min-width and max-width to a content width.
func (b *Box) clampW(w, cbW float64) float64 {
	if !b.st.MaxWidth.Auto && (!b.st.MaxWidth.IsPct() || cbW >= 0) {
		w = min(w, b.contentWidth(b.st.MaxWidth, cbW))
	}
	if !b.st.MinWidth.Auto && (!b.st.MinWidth.IsPct() || cbW >= 0) {
		w = max(w, b.contentWidth(b.st.MinWidth, cbW))
	}
	return max(0, w)
}

// definiteHeight returns the content height that CSS gives, or -1.
func (b *Box) definiteHeight(cbH float64) float64 {
	h := b.st.Height
	if h.Auto || h.IsPct() && cbH < 0 {
		return -1
	}
	return b.contentHeight(h, cbH)
}

func (b *Box) clampH(h, cbH float64) float64 {
	if !b.st.MaxHeight.Auto && (!b.st.MaxHeight.IsPct() || cbH >= 0) {
		h = min(h, b.contentHeight(b.st.MaxHeight, cbH))
	}
	if !b.st.MinHeight.Auto && (!b.st.MinHeight.IsPct() || cbH >= 0) {
		h = max(h, b.contentHeight(b.st.MinHeight, cbH))
	}
	return max(0, h)
}

// establishesBFC tells that the box starts a new block formatting context.
func (b *Box) establishesBFC() bool {
	st := b.st
	if st.floats() || st.outOfFlow() || st.Overflow != "visible" {
		return true
	}
	switch st.Display {
	case "inline-block", "table-cell", "table-caption", "flow-root", "flex", "inline-flex", "grid", "table", "inline-table":
		return true
	}
	if b.parent != nil && (b.parent.kind == kFlex || b.parent.kind == kGrid) {
		return true
	}
	return b.node != nil && (b.node.DataAtom == atom.Html || b.node.DataAtom == atom.Button || b.node.DataAtom == atom.Fieldset)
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
	b.staticY += dy
	b.baseline += dy
	b.lastBase += dy
	for _, ln := range b.lines {
		ln.y += dy
		ln.baseline += dy
		for i := range ln.frags {
			ln.frags[i].x += dx
			ln.frags[i].y += dy
		}
	}
	for i := range b.spanRects {
		b.spanRects[i].X += dx
		b.spanRects[i].Y += dy
	}
	for i := range b.markerOp {
		op := &b.markerOp[i]
		op.R.X += dx
		op.R.Y += dy
		op.X += dx
		op.Y += dy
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
func relativeOffset(st *Style, cbW, cbH float64) (float64, float64) {
	if st.Position != "relative" {
		return 0, 0
	}
	var dx, dy float64
	if !st.Left.Auto {
		dx = st.Left.Resolve(cbW)
	} else if !st.Right.Auto {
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
	l.resolveEdges(b, cbW)
	st := b.st
	// Clearance: when the top border edge would be above the floats
	// to clear, with its margin collapsed with those before it, it goes
	// at their bottom instead. The clearance may be negative.
	if st.Clear != "none" && fl != nil {
		if cy := fl.clearY(st.Clear); !math.IsInf(cy, -1) {
			hyp := *mc
			hyp.add(b.m[0])
			if y+hyp.val() < cy {
				mc.resolve(y)
				y = cy - b.m[0]
				*mc = margins{}
			}
		}
	}
	mc.add(b.m[0])
	bfc := b.establishesBFC()
	// Width.
	avail := cbW
	ax := x
	if bfc && fl != nil && len(fl.list) > 0 && b.kind != kTable {
		top := y + mc.val()
		l0, r0 := fl.space(top, 1, x, x+cbW)
		ax, avail = l0, r0-l0
	}
	l.blockWidth(b, ax, avail, cbW)
	if b.kind == kTable {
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
	switch b.kind {
	case kTable:
		l.tableRows(b)
	case kFlex:
		l.layoutFlex(b, cbHeight)
	case kGrid:
		l.layoutGrid(b, cbHeight)
	case kReplaced:
		l.replacedSize(b, cbW, cbH)
	default:
		var inner *floats
		if bfc {
			inner = &floats{}
			b.floatList = inner
		} else {
			inner = fl
		}
		l.layoutChildren(b, cbHeight, mc, inner, collapseTop)
	}
	if b.kind != kBlock {
		mc.add(b.m[2])
	}
	if b.through {
		// The margins collapsed through an empty box: they are still in
		// mc, and what follows starts where they began.
		b.through = false
		dx, dy := relativeOffset(st, cbW, cbH)
		if dx != 0 || dy != 0 {
			shift(b, dx, dy)
		}
		return b.throughY
	}
	// Relative positioning.
	dx, dy := relativeOffset(st, cbW, cbH)
	if dx != 0 || dy != 0 {
		shift(b, dx, dy)
		return b.y - dy + b.h + b.p[2] + b.b[2]
	}
	return b.y + b.h + b.p[2] + b.b[2]
}

// blockWidth sets the width and the horizontal margins of a block-level
// box in normal flow.
func (l *layouter) blockWidth(b *Box, x, avail, cbW float64) {
	st := b.st
	if b.kind == kTable {
		return // the table algorithm decides
	}
	var w float64
	autoW := st.Width.Auto
	if b.kind == kReplaced {
		l.replacedSize(b, cbW, -1)
		w = b.w
		autoW = false
	} else if autoW {
		w = avail - b.mbpH()
		if st.Width.Px == -1 || b.node != nil && (b.node.DataAtom == atom.Button) {
			mn, mx := l.intrinsic(b)
			w = min(max(mn, avail-b.m[1]-b.m[3]), mx) - b.bpH()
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
	}
	b.x = x + b.m[3] + b.b[3] + b.p[3]
}

// layoutChildren lays out the content of a block container whose x, y and
// w are set, and sets its height. collapseTop tells that the top margin of
// the first child may collapse through the top of b (mc holds the margins
// so far); then b.y is set when that collapsing ends.
func (l *layouter) layoutChildren(b *Box, cssH float64, mc *margins, fl *floats, collapseTop bool) {
	l.depth++
	defer func() { l.depth-- }()
	b.cssHeight = cssH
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
		l.layoutInline(b, fl)
		b.y = oy
		end = oy
	} else if b.inlineFC {
		if collapseTop {
			mc.resolve(b.y)
			switchMargins()
		}
		end = l.layoutInline(b, fl)
		b.hasBase = len(b.lines) > 0
		if b.hasBase {
			b.baseline = b.lines[0].baseline
			b.lastBase = b.lines[len(b.lines)-1].baseline
		}
	} else if l.depth > 400 {
		end = b.y
	} else {
		y := b.y
		for _, k := range b.kids {
			k.parent = b
			if k.outOfFlow() {
				k.staticX = b.x
				k.staticY = y + cmc.val()
				l.abs = append(l.abs, k)
				continue
			}
			if k.isFloat() {
				l.layoutFloat(k, b, y+cmc.val(), fl)
				continue
			}
			y = l.layoutBlockLevel(k, b.x, y, b.w, cssH, cmc, fl)
			switchMargins()
			if !b.hasBase && k.hasBase {
				b.baseline, b.hasBase = k.baseline, true
			}
			if k.hasBase {
				b.lastBase = k.lastBase
			}
		}
		end = y
	}
	// The bottom: margins of the last child collapse through when b has
	// no bottom border, padding or height.
	collapseBottom := !b.establishesBFC() && b.b[2] == 0 && b.p[2] == 0 && cssH < 0 && b.st.MinHeight.Auto
	if cmc == mc && containsBox(mc.waiting, b) {
		// Nothing ended the collapsing: an empty block.
		if collapseBottom {
			removeBox(&mc.waiting, b)
			b.y = end + mc.val()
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
	if collapseBottom {
		if cmc != mc {
			mc.pos, mc.neg = max(mc.pos, cmc.pos), min(mc.neg, cmc.neg)
		}
	} else {
		end = cmc.resolve(end)
		if cmc != mc {
			*mc = margins{}
		}
	}
	h := end - b.y
	if b.establishesBFC() && b.floatList != nil {
		if fb := b.floatList.bottom(); !math.IsInf(fb, -1) {
			h = max(h, fb-b.y)
		}
	}
	content := h
	if cssH >= 0 {
		h = cssH
	}
	b.h = b.clampH(max(0, h), b.parentHeight())
	if b.ctl != CtlNone && b.h > content {
		// Buttons center their content vertically.
		dy := (b.h - content) / 2
		for _, k := range b.kids {
			shift(k, 0, dy)
		}
		for _, ln := range b.lines {
			ln.y += dy
			ln.baseline += dy
			for i := range ln.frags {
				ln.frags[i].y += dy
			}
		}
		b.baseline += dy
		b.lastBase += dy
	}
	if b.st.Display == "list-item" {
		l.marker(b)
	}
	mc.add(b.m[2])
}

func hasInlineContent(b *Box) bool {
	for _, k := range b.kids {
		if k.outOfFlow() || k.isFloat() {
			continue
		}
		if k.kind == kInline {
			if k.b[1]+k.b[3]+k.p[1]+k.p[3] > 0 || hasInlineContent(k) {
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
	fl.list = append(fl.list, floatBox{r: k.marginBox(), left: k.st.Float == "left"})
}

// layoutAtomic lays out a box that is placed as a whole (an inline-block,
// a float, a positioned box) with its margin box at (0, 0). Its width is
// its specified width or shrinks to fit.
func (l *layouter) layoutAtomic(b *Box, cbW, cbH float64) {
	l.resolveEdges(b, cbW)
	st := b.st
	switch {
	case b.kind == kReplaced:
		l.replacedSize(b, cbW, cbH)
	case b.kind == kTable:
		b.x, b.y = b.m[3]+b.b[3]+b.p[3], b.m[0]+b.b[0]+b.p[0]
		l.layoutTable(b, 0, cbW-b.m[1]-b.m[3], cbW)
		b.x, b.y = b.m[3]+b.b[3]+b.p[3], b.m[0]+b.b[0]+b.p[0]
		l.tableRows(b)
		return
	case !st.Width.Auto:
		b.w = b.clampW(b.contentWidth(st.Width, cbW), cbW)
	default:
		mn, mx := l.intrinsic(b)
		avail := cbW - b.m[1] - b.m[3]
		w := min(max(mn, avail), mx) - b.bpH()
		b.w = b.clampW(max(0, w), cbW)
	}
	b.x = b.m[3] + b.b[3] + b.p[3]
	b.y = b.m[0] + b.b[0] + b.p[0]
	cssH := b.definiteHeight(cbH)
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
	if b.st.Position == "fixed" {
		return Rect{0, 0, l.vw, l.vh}
	}
	for p := b.parent; p != nil; p = p.parent {
		if p.st.positioned() {
			if p.kind == kInline {
				if len(p.spanRects) > 0 {
					r := p.spanRects[0]
					for _, s := range p.spanRects[1:] {
						r = union(r, s)
					}
					return r
				}
				continue
			}
			return p.paddingBox()
		}
	}
	return Rect{0, 0, l.vw, l.vh}
}

func union(a, b Rect) Rect {
	x0, y0 := min(a.X, b.X), min(a.Y, b.Y)
	x1, y1 := max(a.Right(), b.Right()), max(a.Bottom(), b.Bottom())
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

func (l *layouter) layoutAbsolute(b *Box) {
	cb := l.containingBlock(b)
	st := b.st
	l.resolveEdges(b, cb.W)
	autoL, autoR := st.Left.Auto, st.Right.Auto
	left, right := st.Left.Resolve(cb.W), st.Right.Resolve(cb.W)
	// Width.
	var w float64
	switch {
	case b.kind == kReplaced:
		l.replacedSize(b, cb.W, cb.H)
		w = b.w
	case !st.Width.Auto:
		w = b.clampW(b.contentWidth(st.Width, cb.W), cb.W)
	case !autoL && !autoR && st.Width.Px != -1:
		w = b.clampW(cb.W-left-right-b.mbpH(), cb.W)
	default:
		mn, mx := l.intrinsic(b)
		avail := cb.W - b.m[1] - b.m[3]
		if !autoL {
			avail -= left
		} else if !autoR {
			avail -= right
		}
		w = b.clampW(min(max(mn, avail), mx)-b.bpH(), cb.W)
	}
	b.w = max(0, w)
	// Horizontal position.
	var x float64
	switch {
	case !autoL && !autoR && st.Margin[1].Auto && st.Margin[3].Auto:
		free := cb.W - left - right - b.w - b.bpH()
		if free > 0 {
			b.m[1], b.m[3] = free/2, free/2
		}
		x = cb.X + left
	case !autoL:
		x = cb.X + left
	case !autoR:
		x = cb.Right() - right - b.w - b.mbpH()
	default:
		x = b.staticX
	}
	// Height and vertical position.
	autoT, autoB := st.Top.Auto, st.Bottom.Auto
	top, bottom := st.Top.Resolve(cb.H), st.Bottom.Resolve(cb.H)
	cssH := b.definiteHeight(cb.H)
	if cssH < 0 && !autoT && !autoB && b.kind != kReplaced {
		cssH = max(0, cb.H-top-bottom-b.m[0]-b.m[2]-b.bpV())
	}
	b.x = x + b.m[3] + b.b[3] + b.p[3]
	b.y = b.m[0] + b.b[0] + b.p[0]
	switch b.kind {
	case kReplaced:
	case kTable:
		l.layoutTable(b, x+b.m[3], b.w+b.bpH(), cb.W)
		l.tableRows(b)
	case kFlex:
		l.layoutFlex(b, cssH)
	case kGrid:
		l.layoutGrid(b, cssH)
	default:
		b.floatList = &floats{}
		mc := margins{}
		l.layoutChildren(b, cssH, &mc, b.floatList, false)
	}
	if cssH >= 0 && b.kind != kReplaced {
		b.h = b.clampH(cssH, cb.H)
	}
	mb := b.marginBox()
	var y float64
	switch {
	case !autoT:
		y = cb.Y + top
	case !autoB:
		y = cb.Bottom() - bottom - mb.H
	default:
		y = b.staticY
	}
	shift(b, 0, y-mb.Y)
}

// ---- replaced elements ----

// replacedSize sets the content size of a replaced element.
func (l *layouter) replacedSize(b *Box, cbW, cbH float64) {
	st := b.st
	iw, ih := b.intrW, b.intrH
	if b.ctl != CtlNone && b.img == nil {
		f := l.font(st)
		switch b.ctl {
		case CtlText, CtlPassword:
			iw, ih = 153*l.scale, f.LineHeight()+6*l.scale
		case CtlSelect:
			iw, ih = f.Width(b.imgURL)+28*l.scale, f.LineHeight()+4*l.scale
		case CtlTextArea:
			iw, ih = 182*l.scale, 36*l.scale
		}
	}
	ratio := 0.0
	if iw > 0 && ih > 0 {
		ratio = iw / ih
	}
	if st.AspectRatio > 0 {
		ratio = st.AspectRatio
	}
	var w, h float64
	wSet := !st.Width.Auto && (!st.Width.IsPct() || cbW >= 0)
	hSet := !st.Height.Auto && (!st.Height.IsPct() || cbH >= 0)
	switch {
	case wSet && hSet:
		w, h = b.contentWidth(st.Width, cbW), b.contentHeight(st.Height, cbH)
	case wSet:
		w = b.contentWidth(st.Width, cbW)
		if ratio > 0 {
			h = w / ratio
		} else {
			h = ih
		}
	case hSet:
		h = b.contentHeight(st.Height, cbH)
		if ratio > 0 {
			w = h * ratio
		} else {
			w = iw
		}
	default:
		w, h = iw, ih
		if b.ctl == CtlText || b.ctl == CtlPassword || b.ctl == CtlSelect || b.ctl == CtlTextArea {
			// Form controls use border-box sizes in the UA sheet.
			if st.BoxSizing == "border-box" {
				w, h = w-b.bpH(), h-b.bpV()
			}
		}
	}
	// min/max keep the ratio where they can.
	cw := b.clampW(w, cbW)
	if cw != w && ratio > 0 && !hSet {
		h = cw / ratio
	}
	w = cw
	ch := b.clampH(h, cbH)
	if ch != h && ratio > 0 && !wSet {
		w = b.clampW(ch*ratio, cbW)
	}
	b.w, b.h = max(0, w), max(0, ch)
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
	return strconv.Itoa(n) + ". ", true
}

// marker makes the marker of a list item, outside its box at the
// baseline of its first line.
func (l *layouter) marker(b *Box) {
	st := b.st
	text, ok := markerText(st, b.listNumber)
	if !ok && st.ListImage == "" {
		return
	}
	f := l.font(st)
	base := b.y + f.Ascent()
	if b.hasBase {
		base = b.baseline
	} else if fb := firstBaseline(b); fb != 0 {
		base = fb
	}
	if st.ListImage != "" {
		if img := l.doc.Images[st.ListImage]; img != nil {
			w, h := imageSize(img)
			w, h = w*l.scale, h*l.scale
			x := b.x - w - 0.5*st.FontSize
			b.markerOp = append(b.markerOp, Op{Kind: OpImage, R: Rect{x, base - h, w, h}, Img: img})
			return
		}
		l.doc.wantImage(st.ListImage)
		if !ok {
			return
		}
	}
	if st.ListPos == "inside" {
		return // drawn as text in the builder
	}
	if text == "" {
		// A bullet shape.
		sz := max(3, math.Round(st.FontSize*0.33))
		x := b.x - st.FontSize*0.5 - sz - st.FontSize*0.35
		y := base - f.Ascent()*0.45 - sz/2
		r := Rect{x, y, sz, sz}
		switch st.ListType {
		case "disclosure-closed", "disclosure-open":
			t := math.Round(st.FontSize * 0.5)
			x, y := b.x-st.FontSize*0.5-t, base-f.Ascent()*0.4-t/2
			pts := []Point{{x, y}, {x + t, y + t/2}, {x, y + t}} // pointing right
			if st.ListType == "disclosure-open" {
				pts = []Point{{x, y}, {x + t, y}, {x + t/2, y + t}} // pointing down
			}
			b.markerOp = append(b.markerOp, Op{Kind: OpPoly, Pts: pts, Color: st.Color})
		case "circle":
			b.markerOp = append(b.markerOp, Op{Kind: OpEllipse, R: r, Color: st.Color, Width: max(1, sz/6)})
		case "square":
			b.markerOp = append(b.markerOp, Op{Kind: OpFill, R: r, Color: st.Color})
		default:
			b.markerOp = append(b.markerOp, Op{Kind: OpEllipse, R: r, Color: st.Color})
		}
		return
	}
	w := f.Width(text)
	b.markerOp = append(b.markerOp, Op{Kind: OpText, X: b.x - w, Y: base, Text: text, Font: f, Color: st.Color})
}

func firstBaseline(b *Box) float64 {
	if len(b.lines) > 0 {
		return b.lines[0].baseline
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
