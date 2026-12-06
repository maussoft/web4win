package engine

import (
	"github.com/maussoft/web4win/internal/svg"
	"image"
	"image/draw"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type painter struct {
	l      *layouter
	page   *Page
	ops    *[]Op
	fixed  bool
	alpha  float64
	clips  []Rect
	extX   float64
	extY   float64
	linkOf map[*html.Node]string
}

func (p *painter) emit(op Op) {
	if op.Kind == OpText {
		if _, ok := op.Font.(zeroFont); ok {
			return
		}
	}
	if p.alpha < 1 && op.Kind != OpImage && op.Kind != OpClip && op.Kind != OpUnclip {
		op.Color.A = uint8(float64(op.Color.A) * p.alpha)
	}
	op.Fixed = p.fixed
	*p.ops = append(*p.ops, op)
}

func (p *painter) extent(r Rect) {
	if p.fixed || r.W <= 0 && r.H <= 0 {
		return
	}
	if len(p.clips) > 0 {
		r = r.Intersect(p.clips[len(p.clips)-1])
		if r.W <= 0 || r.H <= 0 {
			return // clipped away
		}
	}
	p.extX = max(p.extX, r.Right())
	p.extY = max(p.extY, r.Bottom())
}

func (p *painter) pushClip(r Rect) {
	if len(p.clips) > 0 {
		r = r.Intersect(p.clips[len(p.clips)-1])
	}
	p.clips = append(p.clips, r)
	p.emit(Op{Kind: OpClip, R: r})
}

func (p *painter) popClip() {
	p.clips = p.clips[:len(p.clips)-1]
	p.emit(Op{Kind: OpUnclip})
}

// clipBox is the area that overflow clips to: the padding box, which for
// a table is without its captions.
func clipBox(b *Box) Rect {
	r := b.paddingBox()
	if b.kind != kTable {
		return r
	}
	for _, k := range b.kids {
		if k.st.Display != "table-caption" {
			continue
		}
		mb := k.marginBox()
		if mb.Bottom() <= r.Y+r.H/2 {
			if d := mb.Bottom() - r.Y; d > 0 {
				r.Y, r.H = r.Y+d, max(0, r.H-d)
			}
		} else if mb.Y >= r.Y+r.H/2 {
			r.H = max(0, min(r.H, mb.Y-r.Y))
		}
	}
	return r
}

func clips(b *Box) bool {
	if b.st.Overflow == "visible" && !b.st.ContainPaint || b.kind == kInline || b.kind == kReplaced || b.kind == kRowGroup || b.kind == kRow {
		return false
	}
	// The overflow of the root element is that of the viewport, and so is
	// the overflow of the body when the root's is visible.
	if b.node != nil {
		switch b.node.DataAtom {
		case atom.Html:
			return false
		case atom.Body:
			if b.parent == nil || b.parent.node == nil || b.parent.node.DataAtom != atom.Html || b.parent.st.Overflow == "visible" {
				return false
			}
		}
	}
	return true
}

// stackingContext paints a positioned box (or the root) and its content in
// the CSS painting order.
func (p *painter) stackingContext(b *Box) {
	oldFixed, oldAlpha, oldClips := p.fixed, p.alpha, p.clips
	if b.st.Position == "fixed" && !p.fixed {
		// The ops are in viewport coordinates, and the clips of the
		// ancestors do not apply: undo them for now.
		for range p.clips {
			p.emit(Op{Kind: OpUnclip})
		}
		p.fixed, p.clips = true, nil
		defer func() {
			p.fixed = false
			for _, c := range oldClips {
				p.emit(Op{Kind: OpClip, R: c})
			}
		}()
	}
	p.alpha *= b.st.Opacity
	defer func() { p.fixed, p.alpha, p.clips = oldFixed, oldAlpha, oldClips }()
	for _, r := range b.flowClips {
		p.pushClip(r)
		defer p.popClip()
	}
	if r := b.st.ClipRect; r != nil && b.st.outOfFlow() {
		// clip: rect() offsets are from the top left of the border box;
		// auto is the edge.
		bb := b.borderBox()
		off := func(l css.Length, edge float64) float64 {
			if l.Auto {
				return edge
			}
			return l.Px
		}
		top, right, bottom, left := off(r[0], 0), off(r[1], bb.W), off(r[2], bb.H), off(r[3], 0)
		p.pushClip(Rect{X: bb.X + left, Y: bb.Y + top, W: max(0, right-left), H: max(0, bottom-top)})
		defer p.popClip()
	}
	if b.kind == kInline {
		// A positioned inline: its content is in the lines of its block;
		// paint its positioned descendants only.
		p.background(b)
	} else {
		p.background(b)
	}
	var pos []*Box
	// hoist adds the positioned descendants of a positioned box without a
	// stacking context of its own: they are in this one.
	var hoist func(k *Box)
	hoist = func(k *Box) {
		for _, c := range k.kids {
			if c.st.positioned() {
				// In tree order, which the sort by z-index keeps.
				c.hoisted = true
				pos = append(pos, c)
				if !ownContext(c) {
					hoist(c)
				}
				continue
			}
			hoist(c)
		}
	}
	// collect finds the positioned descendants; a relatively positioned
	// one keeps the clips of the boxes on the way to it (an absolute one
	// has its containing block above them).
	var collect func(k *Box, cl []Rect)
	collect = func(k *Box, cl []Rect) {
		for _, c := range k.kids {
			if c.hoisted && !ownContext(b) && b.parent != nil {
				continue // painted by the stacking context above
			}
			if c.st.positioned() {
				c.flowClips = nil
				if c.st.Position == "relative" || c.st.Position == "sticky" {
					c.flowClips = cl
				}
				pos = append(pos, c)
				if !ownContext(c) {
					hoist(c)
				}
				continue
			}
			ccl := cl
			if clips(c) {
				ccl = append(append([]Rect{}, cl...), clipBox(c))
			}
			collect(c, ccl)
		}
	}
	collect(b, nil)
	sort.SliceStable(pos, func(i, j int) bool { return zOf(pos[i]) < zOf(pos[j]) })
	clip := clips(b)
	if clip {
		p.pushClip(clipBox(b))
	}
	for _, k := range pos {
		if zOf(k) < 0 {
			p.stackingContext(k)
		}
	}
	p.flowBlocks(b)
	p.flowFloats(b)
	p.flowInline(b)
	for _, k := range pos {
		if zOf(k) >= 0 {
			p.stackingContext(k)
		}
	}
	// Last, the outlines of the boxes in this stacking context.
	p.outlines(b)
	if clip {
		p.popClip()
	}
	p.outline(b)
}

// outlines paints the outlines of the descendants of b in its stacking
// context.
func (p *painter) outlines(b *Box) {
	for _, k := range b.kids {
		if k.st.positioned() {
			continue // in a stacking context of its own, or painted there
		}
		p.outline(k)
		p.outlines(k)
	}
}

// outline paints the outline of b, around its border box or, for an
// inline box, around each of its pieces.
func (p *painter) outline(b *Box) {
	st := b.st
	if st.OutlineStyle == "" || st.OutlineStyle == "none" || st.OutlineW <= 0 || st.Visibility != "visible" || b.kind == kText || b.kind == kBr {
		return
	}
	if st.Display == "table-column" || st.Display == "table-column-group" {
		return // columns have no boxes of their own to outline
	}
	rects := []Rect{b.borderBox()}
	if b.kind == kInline {
		rects = b.spanRects
	}
	w, o := st.OutlineW, st.OutlineOffset
	os := Style{}
	sty := st.OutlineStyle
	if sty == "auto" {
		sty = "solid"
	}
	os.BorderStyle = [4]string{sty, sty, sty, sty}
	os.BorderColor = [4]css.Color{st.OutlineColor, st.OutlineColor, st.OutlineColor, st.OutlineColor}
	for _, r := range rects {
		r = Rect{r.X - o - w, r.Y - o - w, r.W + 2*(o+w), r.H + 2*(o+w)}
		if r.W <= 0 || r.H <= 0 {
			continue
		}
		p.borders(&os, r, [4]float64{w, w, w, w}, 0)
	}
}

// ownContext tells that a positioned box makes a stacking context of its
// own: with a z-index, with opacity, or fixed.
func ownContext(b *Box) bool {
	return !b.st.ZAuto || b.st.Opacity < 1 || b.st.Position == "fixed"
}

func zOf(b *Box) int {
	if b.st.ZAuto {
		return 0
	}
	return b.st.ZIndex
}

// atomic paints a float or an inline-level block as a unit.
func (p *painter) atomic(b *Box) {
	oldAlpha := p.alpha
	p.alpha *= b.st.Opacity
	p.background(b)
	clip := clips(b)
	if clip {
		p.pushClip(clipBox(b))
	}
	p.flowBlocks(b)
	p.flowFloats(b)
	p.flowInline(b)
	if clip {
		p.popClip()
	}
	p.alpha = oldAlpha
}

// inLine tells that a child of b is painted with the lines of b: an
// atomic inline in an inline formatting context.
func inLine(b, k *Box) bool {
	return (b.inlineFC || b.kind == kInline) && k.isInlineLevel() && k.atomic()
}

func (p *painter) flowBlocks(b *Box) {
	for _, k := range b.kids {
		if k.st.positioned() || k.isFloat() || inLine(b, k) {
			continue
		}
		if k.kind == kInline || k.kind == kText || k.kind == kBr {
			continue
		}
		p.background(k)
		if clips(k) {
			p.pushClip(clipBox(k))
			p.flowBlocks(k)
			p.popClip()
		} else {
			p.flowBlocks(k)
		}
	}
	if b.coll != nil {
		p.collapsedBorders(b)
	}
}

func (p *painter) flowFloats(b *Box) {
	for _, k := range b.kids {
		if k.st.positioned() || inLine(b, k) {
			continue
		}
		if k.isFloat() {
			p.atomic(k)
			continue
		}
		if clips(k) {
			p.pushClip(clipBox(k))
			p.flowFloats(k)
			p.popClip()
		} else {
			p.flowFloats(k)
		}
	}
}

func (p *painter) flowInline(b *Box) {
	p.lines(b)
	for _, k := range b.kids {
		if k.st.positioned() || k.isFloat() || inLine(b, k) {
			continue
		}
		if k.kind == kInline {
			p.flowInline(k) // only finds blocks inside, which it has none of
			continue
		}
		if clips(k) {
			p.pushClip(clipBox(k))
			p.flowInline(k)
			p.popClip()
		} else {
			p.flowInline(k)
		}
	}
}

// lines paints the line boxes of a block container and its list marker.
func (p *painter) lines(b *Box) {
	if b.st.Visibility == "visible" {
		for _, op := range b.markerOp {
			p.emit(op)
		}
	}
	for _, ln := range b.lines {
		if fls := ln.firstLine; fls != nil && !fls.BgColor.IsZero() && len(ln.frags) > 0 {
			// The background of ::first-line, behind its content.
			x0, x1 := math.Inf(1), math.Inf(-1)
			for _, fr := range ln.frags {
				x0, x1 = min(x0, fr.x), max(x1, fr.x+fr.w)
			}
			f := p.l.font(fls)
			if x1 > x0 {
				p.emit(Op{Kind: OpFill, R: Rect{x0, ln.baseline + ln.firstShift - f.Ascent(), x1 - x0, f.Ascent() + f.Descent()}, Color: fls.BgColor})
			}
		}
		for i := range ln.frags {
			fr := &ln.frags[i]
			switch fr.kind {
			case fDeco:
				p.deco(fr)
			case fText:
				p.text(fr)
			case fAtomic:
				if fr.box.st.positioned() {
					continue
				}
				p.atomic(fr.box)
			}
		}
	}
}

func (p *painter) deco(fr *frag) {
	k := fr.box
	r := Rect{fr.x, fr.y, fr.w, fr.h}
	p.registerInline(k, r)
	if k.st.Visibility != "visible" {
		return
	}
	if !k.st.BgColor.IsZero() {
		p.emit(Op{Kind: OpFill, R: r, Color: k.st.BgColor})
	}
	if img := p.l.doc.Images[k.st.BgImage]; img != nil && k.st.BgImage != "" {
		p.bgImage(k, r, r)
	} else if k.st.BgImage != "" {
		p.l.doc.wantImage(k.st.BgImage)
	}
	bw := k.b
	if !fr.first {
		bw[3] = 0
	}
	if !fr.last {
		bw[1] = 0
	}
	p.borders(k.st, r, bw, 0)
	p.extent(r)
}

func (p *painter) text(fr *frag) {
	st := fr.st
	if st.Visibility != "visible" || fr.text == "" {
		return
	}
	text := fr.text
	if st.WordSpacing != 0 && strings.ContainsAny(text, " \u00a0") {
		// Each word on its own: the spaces are wider than the font's.
		x := fr.x
		for text != "" {
			i := strings.IndexAny(text, " \u00a0")
			w := text
			if i >= 0 {
				w = text[:i]
			}
			if w != "" {
				p.emit(Op{Kind: OpText, X: x, Y: fr.y, Text: w, Font: fr.font, Color: st.Color, Spacing: st.LetterSpacing, RTL: fr.rtl})
				x += fr.font.Width(w) + st.LetterSpacing*float64(utf8.RuneCountInString(w))
			}
			if i < 0 {
				break
			}
			_, n := utf8.DecodeRuneInString(text[i:])
			x += fr.font.Width(text[i:i+n]) + st.WordSpacing + st.LetterSpacing
			text = text[i+n:]
		}
	} else {
		p.emit(Op{Kind: OpText, X: fr.x, Y: fr.y, Text: text, Font: fr.font, Color: st.Color, Spacing: st.LetterSpacing, RTL: fr.rtl})
	}
	asc, desc := fr.font.Ascent(), fr.font.Descent()
	p.extent(Rect{fr.x, fr.y - asc, fr.w, asc + desc})
	if st.DecoAll != 0 {
		th := max(1, math.Round(st.FontSize/16))
		w := fr.w
		if strings.HasSuffix(text, " ") {
			w -= fr.font.Width(" ")
		}
		if st.DecoAll&decoUnderline != 0 {
			uy := math.Round(fr.y + max(1, desc*0.4))
			p.emit(Op{Kind: OpFill, R: Rect{fr.x, uy, w, th}, Color: st.Color})
		}
		if st.DecoAll&decoLineThrough != 0 {
			p.emit(Op{Kind: OpFill, R: Rect{fr.x, math.Round(fr.y - asc*0.32), w, th}, Color: st.Color})
		}
		if st.DecoAll&decoOverline != 0 {
			p.emit(Op{Kind: OpFill, R: Rect{fr.x, math.Round(fr.y - asc), w, th}, Color: st.Color})
		}
	}
}

// registerInline records the link and the anchor of an inline box.
func (p *painter) registerInline(k *Box, r Rect) {
	if k.node == nil {
		return
	}
	if href := p.linkOf[k.node]; href != "" {
		p.page.Links = append(p.page.Links, Link{R: r, URL: href, Node: k.node, Fixed: p.fixed})
	}
	if fr := k.st; fr != nil {
		_ = fr
	}
	p.anchor(k.node, r.Y)
}

func (p *painter) anchor(n *html.Node, y float64) {
	if p.fixed {
		return
	}
	for _, key := range []string{"id", "name"} {
		if v := attrVal(n, key); v != "" {
			if key == "name" && n.DataAtom != atom.A {
				continue
			}
			if _, ok := p.page.anchors[v]; !ok {
				p.page.anchors[v] = y
			}
		}
	}
}

func resolveRadius(st *Style, r Rect) float64 {
	rad := st.Radius
	if rad < 0 {
		rad = -rad * min(r.W, r.H) / 100
	}
	return min(rad, min(r.W, r.H)/2)
}

// background paints the background and borders of a box, and the content
// of a replaced box.
// emptyCell tells that a table cell has no content: nothing, or only
// collapsible white space.
func emptyCell(b *Box) bool {
	for _, k := range b.kids {
		if k.outOfFlow() {
			continue
		}
		if k.kind != kText || strings.Trim(k.text, " \t\n\r\f") != "" || k.st.WhiteSpace == "pre" || k.st.WhiteSpace == "pre-wrap" {
			return false
		}
	}
	return true
}

func (p *painter) background(b *Box) {
	if b.kind == kInline || b.kind == kText || b.kind == kBr {
		if b.kind == kInline && b.node != nil {
			for _, r := range b.spanRects {
				if href := p.linkOf[b.node]; href != "" {
					p.page.Links = append(p.page.Links, Link{R: r, URL: href, Node: b.node, Fixed: p.fixed})
				}
			}
		}
		return
	}
	if b.st.HideEmpty && !b.st.BorderCollapse && b.st.Display == "table-cell" && emptyCell(b) {
		return // empty-cells: hide
	}
	r := b.borderBox()
	pad := b.paddingBox()
	if b.kind == kTable {
		r.Y += b.capTop
		r.H -= b.capTop + b.capBottom
		pad.Y += b.capTop
		pad.H -= b.capTop + b.capBottom
	}
	if b.node != nil {
		if href := p.linkOf[b.node]; href != "" {
			p.page.Links = append(p.page.Links, Link{R: r, URL: href, Node: b.node, Fixed: p.fixed})
		}
		p.anchor(b.node, r.Y)
		if b.ctl != CtlNone {
			p.page.Controls = append(p.page.Controls, Control{R: r, Content: Rect{b.x, b.y, b.w, b.h}, Node: b.node, Kind: b.ctl, Fixed: p.fixed,
				Font: FontDesc{Family: b.st.FontFamily, Size: b.st.FontSize, Weight: b.st.FontWeight, Italic: b.st.Italic}})
		}
		if b.kind == kReplaced && b.node.DataAtom == atom.Iframe {
			if src := attrVal(b.node, "src"); src != "" {
				p.page.Links = append(p.page.Links, Link{R: r, URL: p.l.doc.Resolve(src), Node: b.node, Fixed: p.fixed})
			}
		}
	}
	p.extent(r)
	if b.st.Visibility != "visible" {
		return
	}
	if b == p.l.root && b.st.BgColor == p.page.Background {
		// The canvas has it already.
	} else if b.kind == kRow || b.kind == kRowGroup || b.st.Display == "table-column" || b.st.Display == "table-column-group" {
		// The background of a row, row group or column shows behind its
		// cells, not in the spacing between them.
		cells := tablePartCells(b)
		if !b.st.BgColor.IsZero() {
			for _, c := range cells {
				p.emit(Op{Kind: OpFill, R: c, Color: b.st.BgColor})
			}
		}
		if b.st.BgImage != "" {
			if img := p.l.doc.Images[b.st.BgImage]; img != nil {
				for _, c := range cells {
					p.bgImage(b, r, c)
				}
			} else {
				p.l.doc.wantImage(b.st.BgImage)
			}
		}
		return
	} else if b.st.Mask {
		// A mask shapes the background into an icon; without masks a
		// solid square would show.
	} else {
		rad := resolveRadius(b.st, r)
		if !b.st.BgColor.IsZero() {
			p.emit(Op{Kind: OpFill, R: r, Color: b.st.BgColor, Radius: rad})
		}
		if b.st.BgGradient != nil {
			p.gradient(b.st.BgGradient, r)
		}
	}
	if b.st.BgImage != "" {
		if img := p.l.doc.Images[b.st.BgImage]; img != nil {
			clip := r
			if b == p.l.root {
				// The root's background covers the canvas.
				clip = Rect{0, 0, max(p.l.vw, r.X+r.W+b.m[1]), max(p.l.vh, r.Y+r.H+b.m[2])}
			}
			p.bgImage(b, pad, clip)
		} else {
			p.l.doc.wantImage(b.st.BgImage)
		}
	}
	if b.cb == nil {
		p.borders(b.st, r, b.b, resolveRadius(b.st, r))
	}
	if b.kind == kReplaced {
		p.replaced(b)
	}
}

func (p *painter) gradient(g *Gradient, r Rect) {
	// Drawn along the nearest axis.
	a := math.Mod(math.Round(g.Angle/90)*90, 360)
	length := r.H
	if a == 90 || a == 270 {
		length = r.W
	}
	// Stop positions: unset ones are spread evenly between set ones, and
	// none is before the one before it.
	n := len(g.Stops)
	pos := make([]float64, n)
	set := make([]bool, n)
	for i, st := range g.Stops {
		if !st.Pos.Auto {
			pos[i], set[i] = st.Pos.Resolve(length), true
		}
	}
	if !set[0] {
		pos[0], set[0] = 0, true
	}
	if !set[n-1] {
		pos[n-1], set[n-1] = max(length, pos[0]), true
	}
	for i := 1; i < n; i++ {
		if set[i] {
			pos[i] = max(pos[i], pos[i-1])
		}
	}
	for i := 1; i < n; i++ {
		if set[i] {
			continue
		}
		j := i
		for !set[j] {
			j++
		}
		for k := i; k < j; k++ {
			pos[k] = pos[i-1] + (pos[j]-pos[i-1])*float64(k-i+1)/float64(j-i+1)
		}
		i = j
	}
	band := func(t0, t1 float64, c css.Color) {
		t0, t1 = max(t0, 0), min(t1, length)
		if t1 <= t0 || c.A == 0 {
			return
		}
		var br Rect
		switch a {
		case 0: // to the top
			br = Rect{r.X, r.Y + r.H - t1, r.W, t1 - t0}
		case 90:
			br = Rect{r.X + t0, r.Y, t1 - t0, r.H}
		case 270:
			br = Rect{r.X + r.W - t1, r.Y, t1 - t0, r.H}
		default:
			br = Rect{r.X, r.Y + t0, r.W, t1 - t0}
		}
		p.emit(Op{Kind: OpFill, R: br, Color: c})
	}
	band(math.Inf(-1), pos[0], g.Stops[0].Color)
	for i := 0; i+1 < n; i++ {
		c0, c1 := g.Stops[i].Color, g.Stops[i+1].Color
		p0, p1 := pos[i], pos[i+1]
		if p1 <= p0 {
			continue
		}
		if c0 == c1 {
			band(p0, p1, c0)
			continue
		}
		steps := int(min(32, max(1, (p1-p0)/2)))
		for k := range steps {
			f := (float64(k) + 0.5) / float64(steps)
			mix := func(x, y uint8) uint8 { return uint8(float64(x)*(1-f) + float64(y)*f + 0.5) }
			c := css.Color{R: mix(c0.R, c1.R), G: mix(c0.G, c1.G), B: mix(c0.B, c1.B), A: mix(c0.A, c1.A)}
			band(p0+(p1-p0)*float64(k)/float64(steps), p0+(p1-p0)*float64(k+1)/float64(steps), c)
		}
	}
	band(pos[n-1], math.Inf(1), g.Stops[n-1].Color)
}

// bgImage paints a background image in area (the padding box), clipped to
// clip (the border box). A fixed background is placed in the viewport; as
// the page is painted for any scroll position, that is the viewport at the
// top of the page.
func (p *painter) bgImage(b *Box, area, clip Rect) {
	st := b.st
	if st.BgFixed {
		area = Rect{0, 0, p.l.vw, p.l.vh}
	}
	img := p.l.doc.Images[st.BgImage]
	if si, ok := img.(*svg.Image); ok && si.Src != "" {
		p.svgBackground(b, si, area, clip)
		return
	}
	iw, ih := imageSize(img)
	iw, ih = iw*p.l.scale, ih*p.l.scale
	if iw <= 0 || ih <= 0 {
		return
	}
	switch f := css.Fields(st.BgSize); {
	case st.BgSize == "cover":
		s := max(area.W/iw, area.H/ih)
		iw, ih = iw*s, ih*s
	case st.BgSize == "contain":
		s := min(area.W/iw, area.H/ih)
		iw, ih = iw*s, ih*s
	case len(f) >= 1 && f[0] != "auto" && f[0] != "":
		u := st.units()
		lw, ok1 := css.ParseLength(f[0], u)
		var lh css.Length
		ok2 := false
		if len(f) > 1 {
			lh, ok2 = css.ParseLength(f[1], u)
		}
		if ok1 && !lw.Auto {
			nw := lw.Resolve(area.W)
			if ok2 && !lh.Auto {
				ih = lh.Resolve(area.H)
			} else {
				ih = ih * nw / iw
			}
			iw = nw
		} else if ok2 && !lh.Auto {
			nh := lh.Resolve(area.H)
			iw = iw * nh / ih
			ih = nh
		}
	}
	p.tileImage(st, img, iw, ih, area, clip)
}

// svgBackground paints an SVG background image at the size that the
// default sizing algorithm of CSS gives it, drawn sharp at that size.
func (p *painter) svgBackground(b *Box, si *svg.Image, area, clip Rect) {
	st := b.st
	sc := p.l.scale
	nw, nh, ratio := svg.Natural(si.Src)
	nw, nh = nw*sc, nh*sc
	// The specified size; -1 for auto.
	sw, sh := -1.0, -1.0
	f := css.Fields(st.BgSize)
	if len(f) >= 1 && st.BgSize != "cover" && st.BgSize != "contain" {
		u := st.units()
		if l, ok := css.ParseLength(f[0], u); ok && !l.Auto {
			sw = l.Resolve(area.W)
		}
		if len(f) > 1 {
			if l, ok := css.ParseLength(f[1], u); ok && !l.Auto {
				sh = l.Resolve(area.H)
			}
		}
	}
	var iw, ih float64
	switch {
	case st.BgSize == "cover" || st.BgSize == "contain":
		iw, ih = area.W, area.H
		if ratio > 0 {
			if (area.W/area.H > ratio) == (st.BgSize == "cover") {
				iw, ih = area.W, area.W/ratio
			} else {
				iw, ih = area.H*ratio, area.H
			}
		}
	case sw >= 0 && sh >= 0:
		iw, ih = sw, sh
	case sw >= 0:
		iw, ih = sw, area.H
		if ratio > 0 {
			ih = sw / ratio
		} else if nh > 0 {
			ih = nh
		}
	case sh >= 0:
		iw, ih = area.W, sh
		if ratio > 0 {
			iw = sh * ratio
		} else if nw > 0 {
			iw = nw
		}
	case nw > 0 && nh > 0:
		iw, ih = nw, nh
	case nw > 0:
		iw, ih = nw, area.H
		if ratio > 0 {
			ih = nw / ratio
		}
	case nh > 0:
		iw, ih = area.W, nh
		if ratio > 0 {
			iw = nh * ratio
		}
	case ratio > 0:
		// Contained in the area.
		if area.W/area.H > ratio {
			iw, ih = area.H*ratio, area.H
		} else {
			iw, ih = area.W, area.W/ratio
		}
	default:
		iw, ih = area.W, area.H
		// Percentages on the svg element are of the area.
		if wp, hp := svg.NaturalPercent(si.Src); wp > 0 || hp > 0 {
			if wp > 0 {
				iw = area.W * wp / 100
			}
			if hp > 0 {
				ih = area.H * hp / 100
			}
		}
	}
	w, h := int(math.Round(iw)), int(math.Round(ih))
	if w < 1 || h < 1 || w > 4096 || h > 4096 {
		return
	}
	img := p.l.doc.svgImage(si, w, h, sc, true)
	if img == nil {
		return
	}
	p.tileImage(st, img, float64(w), float64(h), area, clip)
}

// tileImage paints img at iw by ih, placed and repeated in area as the
// background properties say, clipped to clip.
func (p *painter) tileImage(st *Style, img image.Image, iw, ih float64, area, clip Rect) {
	if iw < 1 || ih < 1 {
		return
	}
	x := area.X + st.BgPos[0].Px + st.BgPos[0].Pct*(area.W-iw)/100
	y := area.Y + st.BgPos[1].Px + st.BgPos[1].Pct*(area.H-ih)/100
	rep := st.BgRepeat
	rx := rep == "repeat" || rep == "repeat-x" || rep == "space" || rep == "round" || strings.HasPrefix(rep, "repeat repeat")
	ry := rep == "repeat" || rep == "repeat-y" || rep == "space" || rep == "round"
	if strings.HasPrefix(rep, "no-repeat ") {
		rx = false
		ry = strings.HasSuffix(rep, " repeat")
	} else if strings.HasPrefix(rep, "repeat ") && strings.HasSuffix(rep, "no-repeat") {
		ry = false
	}
	x0, x1 := x, x+iw
	y0, y1 := y, y+ih
	if rx {
		x0 = x - math.Ceil((x-clip.X)/iw)*iw
		x1 = clip.Right()
	}
	if ry {
		y0 = y - math.Ceil((y-clip.Y)/ih)*ih
		y1 = clip.Bottom()
	}
	tiles := ((x1 - x0) / iw) * ((y1 - y0) / ih)
	if tiles > 4000 {
		// Too many tiles to draw one by one: draw a larger image made of
		// the small one repeated.
		nx, ny := 1, 1
		if rx {
			nx = max(1, int(math.Ceil(64/iw)))
		}
		if ry {
			ny = max(1, int(math.Ceil(64/ih)))
		}
		big := p.l.doc.tiled(img, nx, ny)
		if big == nil || ((x1-x0)/(iw*float64(nx)))*((y1-y0)/(ih*float64(ny))) > 4000 {
			return
		}
		img, iw, ih = big, iw*float64(nx), ih*float64(ny)
		if rx {
			x0 = x - math.Ceil((x-clip.X)/iw)*iw
		}
		if ry {
			y0 = y - math.Ceil((y-clip.Y)/ih)*ih
		}
	}
	p.pushClip(clip)
	for ty := y0; ty < y1; ty += ih {
		for tx := x0; tx < x1; tx += iw {
			p.emit(Op{Kind: OpImage, R: Rect{tx, ty, iw, ih}, Img: img})
		}
	}
	p.popClip()
}

func shade(c css.Color, f float64) css.Color {
	m := func(v uint8) uint8 { return uint8(max(0, min(255, float64(v)*f))) }
	if f > 1 {
		m = func(v uint8) uint8 { return uint8(min(255, float64(v)+(255-float64(v))*(f-1))) }
	}
	return css.Color{R: m(c.R), G: m(c.G), B: m(c.B), A: c.A}
}

// borders paints the four borders of a border box.
func (p *painter) borders(st *Style, r Rect, bw [4]float64, radius float64) {
	if bw == [4]float64{} {
		return
	}
	// A uniform rounded border.
	if radius > 0 && bw[0] == bw[1] && bw[1] == bw[2] && bw[2] == bw[3] && st.BorderColor[0] == st.BorderColor[1] && st.BorderColor[1] == st.BorderColor[2] && st.BorderColor[2] == st.BorderColor[3] {
		if !st.BorderColor[0].IsZero() {
			p.emit(Op{Kind: OpStroke, R: r, Radius: radius, Width: bw[0], Color: st.BorderColor[0]})
		}
		return
	}
	x0, y0, x1, y1 := r.X, r.Y, r.Right(), r.Bottom()
	// The colour of the first side that has a border.
	var c css.Color
	for i := range 4 {
		if bw[i] > 0 {
			c = st.BorderColor[i]
			break
		}
	}
	same := true
	for i := range 4 {
		if bw[i] > 0 && (st.BorderStyle[i] != "solid" || st.BorderColor[i] != c) {
			same = false
		}
	}
	if same && radius == 0 {
		// Rectangles do not show seams at the corners.
		if c.IsZero() {
			return
		}
		if bw[0] > 0 {
			p.emit(Op{Kind: OpFill, R: Rect{x0, y0, r.W, bw[0]}, Color: c})
		}
		if bw[2] > 0 {
			p.emit(Op{Kind: OpFill, R: Rect{x0, y1 - bw[2], r.W, bw[2]}, Color: c})
		}
		if bw[3] > 0 {
			p.emit(Op{Kind: OpFill, R: Rect{x0, y0 + bw[0], bw[3], r.H - bw[0] - bw[2]}, Color: c})
		}
		if bw[1] > 0 {
			p.emit(Op{Kind: OpFill, R: Rect{x1 - bw[1], y0 + bw[0], bw[1], r.H - bw[0] - bw[2]}, Color: c})
		}
		return
	}
	// The outer and inner corners of each side.
	quad := func(i int, inset0, inset1 float64) []Point {
		t, rt, bt, lt := bw[0], bw[1], bw[2], bw[3]
		a, b := inset0, inset1 // fraction of the width: from outer (0) to inner (1)
		switch i {
		case 0:
			return []Point{{x0 + lt*a, y0 + t*a}, {x1 - rt*a, y0 + t*a}, {x1 - rt*b, y0 + t*b}, {x0 + lt*b, y0 + t*b}}
		case 1:
			return []Point{{x1 - rt*a, y0 + t*a}, {x1 - rt*a, y1 - bt*a}, {x1 - rt*b, y1 - bt*b}, {x1 - rt*b, y0 + t*b}}
		case 2:
			return []Point{{x1 - rt*a, y1 - bt*a}, {x0 + lt*a, y1 - bt*a}, {x0 + lt*b, y1 - bt*b}, {x1 - rt*b, y1 - bt*b}}
		}
		return []Point{{x0 + lt*a, y1 - bt*a}, {x0 + lt*a, y0 + t*a}, {x0 + lt*b, y0 + t*b}, {x0 + lt*b, y1 - bt*b}}
	}
	for i := range 4 {
		w := bw[i]
		if w <= 0 {
			continue
		}
		c := st.BorderColor[i]
		if c.IsZero() {
			continue
		}
		dark, light := shade(c, 0.6), shade(c, 1.4)
		if c.R == 0 && c.G == 0 && c.B == 0 {
			dark, light = css.Color{R: 0x40, G: 0x40, B: 0x40, A: c.A}, css.Color{R: 0xa0, G: 0xa0, B: 0xa0, A: c.A}
		}
		topLeft := i == 0 || i == 3
		switch st.BorderStyle[i] {
		case "dashed", "dotted":
			p.dashes(i, r, bw, c, st.BorderStyle[i] == "dotted")
		case "double":
			if w >= 3 {
				p.emit(Op{Kind: OpPoly, Pts: quad(i, 0, 1.0/3), Color: c})
				p.emit(Op{Kind: OpPoly, Pts: quad(i, 2.0/3, 1), Color: c})
			} else {
				p.emit(Op{Kind: OpPoly, Pts: quad(i, 0, 1), Color: c})
			}
		case "inset", "outset":
			cc := dark
			if topLeft == (st.BorderStyle[i] == "outset") {
				cc = light
			}
			if st.BorderStyle[i] == "inset" && topLeft {
				cc = dark
			}
			p.emit(Op{Kind: OpPoly, Pts: quad(i, 0, 1), Color: cc})
		case "groove", "ridge":
			c1, c2 := dark, light
			if st.BorderStyle[i] == "ridge" {
				c1, c2 = light, dark
			}
			if !topLeft {
				c1, c2 = c2, c1
			}
			p.emit(Op{Kind: OpPoly, Pts: quad(i, 0, 0.5), Color: c1})
			p.emit(Op{Kind: OpPoly, Pts: quad(i, 0.5, 1), Color: c2})
		default:
			p.emit(Op{Kind: OpPoly, Pts: quad(i, 0, 1), Color: c})
		}
	}
}

func (p *painter) dashes(i int, r Rect, bw [4]float64, c css.Color, dotted bool) {
	w := bw[i]
	dash := w * 3
	if dotted {
		dash = w
	}
	var length float64
	horizontal := i == 0 || i == 2
	if horizontal {
		length = r.W
	} else {
		length = r.H
	}
	n := int(length / (2 * dash))
	if n < 1 {
		n = 1
	}
	step := length / float64(2*n-1)
	if step <= 0 {
		return
	}
	for k := 0; k < 2*n-1; k += 2 {
		off := float64(k) * step
		var dr Rect
		switch i {
		case 0:
			dr = Rect{r.X + off, r.Y, step, w}
		case 2:
			dr = Rect{r.X + off, r.Bottom() - w, step, w}
		case 1:
			dr = Rect{r.Right() - w, r.Y + off, w, step}
		default:
			dr = Rect{r.X, r.Y + off, w, step}
		}
		if dotted && w > 2 {
			p.emit(Op{Kind: OpEllipse, R: dr, Color: c})
		} else {
			p.emit(Op{Kind: OpFill, R: dr, Color: c})
		}
	}
}

// replaced paints the content of an image or a form control.
func (p *painter) replaced(b *Box) {
	cr := Rect{b.x, b.y, b.w, b.h}
	st := b.st
	if si, ok := b.img.(*svg.Image); ok && si.Src != "" && st.ObjectFit != "contain" && st.ObjectFit != "cover" && st.ObjectFit != "scale-down" {
		// Drawn at its size, sharp; without a viewBox it is not scaled.
		w, h := int(math.Round(cr.W)), int(math.Round(cr.H))
		if img := p.l.doc.svgImage(si, w, h, p.l.scale, false); img != nil {
			p.emit(Op{Kind: OpImage, R: Rect{math.Round(cr.X), math.Round(cr.Y), float64(w), float64(h)}, Img: img})
		}
		return
	}
	if b.img != nil {
		dst := cr
		iw, ih := imageSize(b.img)
		if iw > 0 && ih > 0 && (st.ObjectFit == "contain" || st.ObjectFit == "cover" || st.ObjectFit == "scale-down") {
			s := min(cr.W/iw, cr.H/ih)
			if st.ObjectFit == "cover" {
				s = max(cr.W/iw, cr.H/ih)
			}
			if st.ObjectFit == "scale-down" {
				s = min(s, p.l.scale)
			}
			dst = Rect{cr.X + (cr.W-iw*s)/2, cr.Y + (cr.H-ih*s)/2, iw * s, ih * s}
		}
		if dst != cr {
			p.pushClip(cr)
			p.emit(Op{Kind: OpImage, R: dst, Img: b.img})
			p.popClip()
		} else {
			p.emit(Op{Kind: OpImage, R: dst, Img: b.img})
		}
		return
	}
	if b.node != nil && b.node.DataAtom == atom.Svg {
		w, h := int(math.Round(cr.W)), int(math.Round(cr.H))
		if img := p.l.doc.inlineSVG(b.node, w, h, p.l.scale, st.Color); img != nil {
			p.emit(Op{Kind: OpImage, R: Rect{math.Round(cr.X), math.Round(cr.Y), float64(w), float64(h)}, Img: img})
		}
		return
	}
	f := p.l.font(st)
	textAt := func(s string, x float64, clip Rect) {
		if s == "" {
			return
		}
		y := clip.Y + (clip.H-(f.Ascent()+f.Descent()))/2 + f.Ascent()
		p.pushClip(clip)
		p.emit(Op{Kind: OpText, X: x, Y: math.Round(y), Text: s, Font: f, Color: st.Color})
		p.popClip()
	}
	switch b.ctl {
	case CtlText, CtlPassword:
		text := b.ctlText
		if text == "" && b.node != nil {
			if ph := attrVal(b.node, "placeholder"); ph != "" {
				g := *st
				g.Color = css.Color{R: 0x75, G: 0x75, B: 0x75, A: 255}
				y := cr.Y + (cr.H-(f.Ascent()+f.Descent()))/2 + f.Ascent()
				p.pushClip(cr)
				p.emit(Op{Kind: OpText, X: cr.X + 1, Y: math.Round(y), Text: ph, Font: f, Color: g.Color})
				p.popClip()
				return
			}
		}
		textAt(text, cr.X+1, cr)
	case CtlTextArea:
		p.pushClip(cr)
		y := cr.Y + f.Ascent()
		for _, ln := range strings.Split(b.ctlText, "\n") {
			p.emit(Op{Kind: OpText, X: cr.X + 1, Y: math.Round(y), Text: ln, Font: f, Color: st.Color})
			y += f.LineHeight()
			if y > cr.Bottom()+f.LineHeight() {
				break
			}
		}
		p.popClip()
	case CtlSelect:
		textAt(b.ctlText, cr.X+2, Rect{cr.X, cr.Y, cr.W - 16*p.l.scale, cr.H})
		// The arrow.
		s := 4 * p.l.scale
		cx, cy := cr.Right()-8*p.l.scale, cr.Y+cr.H/2
		p.emit(Op{Kind: OpPoly, Pts: []Point{{cx - s, cy - s/2}, {cx + s, cy - s/2}, {cx, cy + s/2}}, Color: st.Color})
	case CtlCheckbox:
		if b.node != nil && p.l.doc.IsChecked(b.node) {
			r := b.borderBox()
			p.emit(Op{Kind: OpFill, R: r, Color: css.Color{R: 0x00, G: 0x75, B: 0xff, A: 255}, Radius: 2 * p.l.scale})
			w := r.W
			pts := []Point{
				{r.X + w*0.18, r.Y + w*0.50}, {r.X + w*0.30, r.Y + w*0.38}, {r.X + w*0.43, r.Y + w*0.52},
				{r.X + w*0.72, r.Y + w*0.22}, {r.X + w*0.84, r.Y + w*0.34}, {r.X + w*0.43, r.Y + w*0.76},
			}
			p.emit(Op{Kind: OpPoly, Pts: pts, Color: css.Color{R: 255, G: 255, B: 255, A: 255}})
		}
	case CtlRadio:
		if b.node != nil && p.l.doc.IsChecked(b.node) {
			r := b.borderBox()
			p.emit(Op{Kind: OpEllipse, R: r, Color: css.Color{R: 0x00, G: 0x75, B: 0xff, A: 255}})
			in := r.W * 0.3
			p.emit(Op{Kind: OpEllipse, R: Rect{r.X + in, r.Y + in, r.W - 2*in, r.H - 2*in}, Color: css.Color{R: 255, G: 255, B: 255, A: 255}})
		}
	case CtlFile:
		textAt(b.ctlText, cr.X, cr)
	}
	if b.node != nil {
		switch b.node.DataAtom {
		case atom.Iframe:
			if b.ctlText != "" {
				g := css.Color{R: 0, G: 0, B: 0xee, A: 255}
				p.pushClip(cr)
				p.emit(Op{Kind: OpText, X: cr.X + 4, Y: cr.Y + 4 + f.Ascent(), Text: "Frame: " + b.ctlText, Font: f, Color: g})
				p.popClip()
			}
		case atom.Video, atom.Canvas, atom.Audio:
			if b.node.DataAtom != atom.Canvas {
				p.emit(Op{Kind: OpFill, R: cr, Color: css.Color{R: 0x20, G: 0x20, B: 0x20, A: 255}})
			}
		}
	}
}

// links finds the target of every element inside an <a href>.
func linkTargets(d *Document) map[*html.Node]string {
	m := map[*html.Node]string{}
	var walk func(n *html.Node, href string)
	walk = func(n *html.Node, href string) {
		if n.Type == html.ElementNode {
			if (n.DataAtom == atom.A || n.DataAtom == atom.Area) && n.Namespace == "" {
				if h, ok := getAttr(n, "href"); ok {
					href = d.Resolve(h)
				}
			}
			if href != "" {
				m[n] = href
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, href)
		}
	}
	walk(d.Root, "")
	return m
}

// tablePartCells returns the border boxes of the cells a row, row group,
// column or column group spans, cut to its box.
func tablePartCells(b *Box) []Rect {
	r := b.borderBox()
	var out []Rect
	add := func(row *Box) {
		for _, c := range row.kids {
			if c.st.Display != "table-cell" || c.outOfFlow() {
				continue
			}
			if x := c.borderBox().Intersect(r); x.W > 0 && x.H > 0 {
				out = append(out, x)
			}
		}
	}
	switch {
	case b.kind == kRow:
		add(b)
	case b.kind == kRowGroup:
		for _, row := range b.kids {
			if row.kind == kRow {
				add(row)
			}
		}
	default:
		// A column: the cells of its table that are in it.
		t := b.parent
		for t != nil && t.kind != kTable {
			t = t.parent
		}
		if t == nil || t.grid == nil {
			return []Rect{r}
		}
		for _, row := range t.grid.rows {
			add(row)
		}
	}
	return out
}

type tileKey struct {
	img    image.Image
	nx, ny int
}

// tiled returns img repeated nx times across and ny times down.
func (d *Document) tiled(img image.Image, nx, ny int) image.Image {
	key := tileKey{img, nx, ny}
	if m, ok := d.tiles[key]; ok {
		return m
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || w*nx*h*ny > 1<<22 {
		return nil
	}
	m := image.NewRGBA(image.Rect(0, 0, w*nx, h*ny))
	for j := range ny {
		for i := range nx {
			draw.Draw(m, image.Rect(i*w, j*h, (i+1)*w, (j+1)*h), img, b.Min, draw.Src)
		}
	}
	if d.tiles == nil || len(d.tiles) > 64 {
		d.tiles = map[tileKey]image.Image{}
	}
	d.tiles[key] = m
	return m
}
