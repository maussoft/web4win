package engine

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
	xdraw "golang.org/x/image/draw"
)

// Radii are the radii of the corners of a box: top left, top right, bottom
// right and bottom left, each horizontal and vertical.
type Radii [4][2]float64

func (r Radii) zero() bool { return r == Radii{} }

// inset returns the radii of a box inside one with radii r, by the widths
// of the top, right, bottom and left sides between them.
func (r Radii) inset(w [4]float64) Radii {
	f := func(v, d float64) float64 { return max(0, v-d) }
	return Radii{
		{f(r[0][0], w[3]), f(r[0][1], w[0])},
		{f(r[1][0], w[1]), f(r[1][1], w[0])},
		{f(r[2][0], w[1]), f(r[2][1], w[2])},
		{f(r[3][0], w[3]), f(r[3][1], w[2])},
	}
}

// roundPath returns the outline of r with rounded corners, clockwise from
// the top left.
func roundPath(r Rect, rad Radii) []Point {
	x0, y0, x1, y1 := r.X, r.Y, r.Right(), r.Bottom()
	if rad.zero() {
		return []Point{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
	}
	// The radii are kept to quarter pixels, the precision that edges are
	// sampled at within a pixel: corners that differ by less are drawn
	// the same.
	for i := range rad {
		for j := range rad[i] {
			rad[i][j] = math.Round(rad[i][j]*4) / 4
		}
	}
	var pts []Point
	corner := func(cx, cy, rx, ry, start float64) {
		if rx <= 0 || ry <= 0 {
			pts = append(pts, Point{cx + rx*math.Cos(start+math.Pi/4)*math.Sqrt2, cy + ry*math.Sin(start+math.Pi/4)*math.Sqrt2})
			return
		}
		n := int(min(32, max(4, math.Sqrt(max(rx, ry))*3)))
		for i := 0; i <= n; i++ {
			a := start + float64(i)*math.Pi/2/float64(n)
			pts = append(pts, Point{cx + math.Cos(a)*rx, cy + math.Sin(a)*ry})
		}
	}
	corner(x0+rad[0][0], y0+rad[0][1], rad[0][0], rad[0][1], math.Pi)
	corner(x1-rad[1][0], y0+rad[1][1], rad[1][0], rad[1][1], -math.Pi/2)
	corner(x1-rad[2][0], y1-rad[2][1], rad[2][0], rad[2][1], 0)
	corner(x0+rad[3][0], y1-rad[3][1], rad[3][0], rad[3][1], math.Pi/2)
	return pts
}

// bgBox is the geometry that backgrounds are painted in: a border box,
// its border and padding widths, and the radii of its corners.
type bgBox struct {
	r     Rect
	bw    [4]float64
	pad   [4]float64
	radii Radii
	// The margins, for a border shape in the margin box.
	margin [4]float64
	// The shapes of the corners, nil when they are round.
	shape *CornerShapes
	// In a transformed box a fixed background scrolls with the box.
	noFixed bool
	// The padding box grown to the content that scrolls in it, for
	// background-attachment: local; empty when the box does not scroll.
	scroll Rect
}

// local returns g as background-attachment: local sees it: the box
// around the scrollable area instead of the padding box.
func (g bgBox) local() bgBox {
	if g.scroll.W <= 0 || g.scroll.H <= 0 {
		return g
	}
	r := Rect{g.scroll.X - g.bw[3], g.scroll.Y - g.bw[0], g.scroll.W + g.bw[1] + g.bw[3], g.scroll.H + g.bw[0] + g.bw[2]}
	return bgBox{r: r, bw: g.bw, pad: g.pad, radii: g.radii, shape: g.shape, noFixed: g.noFixed}
}

// area returns the border box, padding box or content box, with the radii
// of its corners.
func (g bgBox) area(which string) (Rect, Radii) {
	var in [4]float64
	switch which {
	case "padding-box":
		in = g.bw
	case "content-box":
		for i := range in {
			in[i] = g.bw[i] + g.pad[i]
		}
	default:
		return g.r, g.radii
	}
	r := Rect{g.r.X + in[3], g.r.Y + in[0], max(0, g.r.W-in[1]-in[3]), max(0, g.r.H-in[0]-in[2])}
	return r, g.radii.inset(in)
}

// areaPath returns the outline of the border box, padding box or content
// box when its corners have shapes, or nil.
func (g bgBox) areaPath(which string) []Point {
	if g.shape == nil || g.radii.zero() {
		return nil
	}
	var in [4]float64
	switch which {
	case "padding-box":
		in = g.bw
	case "content-box":
		for i := range in {
			in[i] = g.bw[i] + g.pad[i]
		}
	}
	if pts := contourPath(g.r, g.radii, *g.shape, in); pts != nil {
		return pts
	}
	return []Point{}
}

// boxGeom returns the background geometry of a block-level box.
func (p *painter) boxGeom(b *Box, r Rect) bgBox {
	g := bgBox{r: r, bw: b.b, pad: b.p, radii: usedRadii(b.st, r), shape: b.st.cornerShapes(), margin: b.m}
	if b.legend != nil && b.legend.parent == b {
		// A fieldset: from its block-start border, which is further in.
		m, s := b.legendMap(r)
		w, h := r.W, r.H
		if swapsAxes(m) {
			w, h = h, w
		}
		g.r = mapRect(m, Rect{0, b.legendOff, w, h - b.legendOff})
		g.bw[s] -= b.legendExtra
		g.pad[s] += b.legendExtra - b.legendOff
		g.radii = usedRadii(b.st, g.r)
	}
	for k := b; k != nil && !g.noFixed; k = k.parent {
		g.noFixed = (k.st.Transforms != [4]string{} || k.st.WillTransform) && k != p.l.root || k.st.Transforms != [4]string{} && b != k
	}
	if b != p.l.root && clips(b) && slices.Contains(b.st.Bg.Attach, "local") {
		g.scroll = p.scrollArea(b)
	}
	return g
}

// scrollArea returns the scrollable area of a box that clips its
// overflow: its padding box, grown to the content in it and the padding
// at the end of that, as the content is at the start.
func (p *painter) scrollArea(b *Box) Rect {
	q := *p
	q.ops = &[]Op{}
	q.page = &Page{anchors: map[string]float64{}}
	q.clips = nil
	q.extX, q.extY = 0, 0
	q.flowBlocks(b)
	q.flowFloats(b)
	q.flowInline(b)
	r := b.paddingBox()
	r.W = max(r.W, q.extX+b.p[1]-r.X)
	r.H = max(r.H, q.extY+b.p[2]-r.Y)
	return r
}

// usedRadii returns the radii of the corners of a border box r: when two
// next to each other are longer than the side, all are made smaller.
func usedRadii(st *Style, r Rect) Radii {
	if st.BorderShape != nil {
		// A border shape takes the place of the corners.
		return Radii{}
	}
	rad := fitRadii(resolveRadii(st.Radius, r), r)
	if k := st.cornerShapes(); k != nil {
		if f := oppositeScale(rad, *k, r); f < 1 {
			for i := range rad {
				rad[i][0] *= f
				rad[i][1] *= f
			}
		}
	}
	return rad
}

// resolveRadii resolves the radii of border-radius against the size of r.
func resolveRadii(radius [4][2]css.Length, r Rect) Radii {
	var rad Radii
	for i, c := range radius {
		rad[i] = [2]float64{max(0, c[0].Resolve(r.W)), max(0, c[1].Resolve(r.H))}
		if rad[i][0] == 0 || rad[i][1] == 0 {
			rad[i] = [2]float64{}
		}
	}
	return rad
}

// fitRadii makes the radii of the corners of r smaller, all of them,
// when two next to each other are longer than the side.
func fitRadii(rad Radii, r Rect) Radii {
	if rad.zero() {
		return rad
	}
	f := 1.0
	fit := func(side, a, b float64) {
		if a+b > side {
			f = min(f, side/(a+b))
		}
	}
	fit(r.W, rad[0][0], rad[1][0])
	fit(r.H, rad[1][1], rad[2][1])
	fit(r.W, rad[2][0], rad[3][0])
	fit(r.H, rad[3][1], rad[0][1])
	if f < 1 {
		for i := range rad {
			rad[i][0] *= f
			rad[i][1] *= f
		}
	}
	return rad
}

// fillRound fills r, with rounded corners, in c.
func (p *painter) fillRound(r Rect, rad Radii, c css.Color) {
	if c.IsZero() || r.W <= 0 || r.H <= 0 {
		return
	}
	if rad.zero() {
		p.emit(Op{Kind: OpFill, R: r, Color: c})
		return
	}
	p.emit(Op{Kind: OpPoly, Pts: roundPath(r, rad), Color: c, Smooth: true})
}

// pushRoundClip clips to r with rounded corners.
func (p *painter) pushRoundClip(r Rect, rad Radii) {
	if rad.zero() {
		p.pushClip(r)
		return
	}
	cr := r
	if t, ok := p.top(); ok && p.curT == nil {
		cr = r.Intersect(t)
	}
	p.reclip(clipArea{r: cr, pts: roundPath(r, rad)})
}

// pushPathClip clips to the polygon pts in r.
func (p *painter) pushPathClip(r Rect, pts []Point) {
	if t, ok := p.top(); ok && p.curT == nil {
		r = r.Intersect(t)
	}
	if len(pts) < 3 {
		r.W, r.H = 0, 0
	}
	p.reclip(clipArea{r: r, pts: pts})
}

// paintBackground paints the background colour and images of a box with
// style st in g. When paint is not nil, it is the painting area of each
// layer instead of the one background-clip gives: the canvas for the
// root, a cell for the background of a table row or column. text, when
// not nil, returns the text of the box, for background-clip: text.
func (p *painter) paintBackground(st *Style, g bgBox, paint *Rect, color bool, text func() []Op) {
	layers := st.Bg.layers()
	// inMask paints in the shape of the text, or of the borders, or of
	// both together, as the clip says.
	var textMask, borderMask []Op
	inMask := func(clip string, r Rect, f func()) {
		var mask []Op
		if strings.Contains(clip, "border-area") {
			if borderMask == nil {
				borderMask = p.borderOps(st, g)
			}
			mask = append(mask, borderMask...)
			if st.BorderShape != nil {
				// As far as the border reaches out of the box.
				a := borderShapeArea(st, g)
				x0, y0 := min(r.X, a.X), min(r.Y, a.Y)
				r = Rect{x0, y0, max(r.Right(), a.Right()) - x0, max(r.Bottom(), a.Bottom()) - y0}
			}
		}
		if strings.Contains(clip, "text") && text != nil {
			if textMask == nil {
				textMask = text()
			}
			mask = append(mask, textMask...)
		}
		if len(mask) == 0 {
			return
		}
		if t, ok := p.top(); ok {
			r = r.Intersect(t)
		}
		p.clips = append(p.clips, clipArea{r: r})
		p.emit(Op{Kind: OpMask, R: r})
		*p.ops = append(*p.ops, mask...)
		p.emit(Op{Kind: OpMaskEnd})
		f()
		p.popClip()
	}
	// A layer with a blend mode blends with the layers below it, which
	// are an isolated group: not with what is behind the box.
	blends := false
	for _, l := range layers {
		blends = blends || l.blend != "normal" && !l.img.none()
	}
	if blends {
		p.emit(Op{Kind: OpLayer, Width: 1})
		defer p.emit(Op{Kind: OpLayerEnd, Width: 1})
	}
	if color && !st.BgColor.IsZero() {
		bottom := layers[len(layers)-1]
		r, rad := g.area(bottom.clip)
		if paint != nil {
			r, rad = *paint, Radii{}
		}
		if !isBoxKW(bottom.clip) {
			inMask(bottom.clip, r, func() { p.emit(Op{Kind: OpFill, R: r, Color: st.BgColor}) })
		} else if pts := g.areaPath(bottom.clip); pts != nil && paint == nil {
			if len(pts) >= 3 {
				p.emit(Op{Kind: OpPoly, Pts: pts, Color: st.BgColor, Smooth: true})
			}
		} else {
			p.fillRound(r, rad, st.BgColor)
		}
	}
	for i := len(layers) - 1; i >= 0; i-- {
		l := layers[i]
		if l.img.none() {
			continue
		}
		pr, prad := g.area(l.clip)
		lg := g
		if l.attach == "local" {
			// Placed and painted in the scrollable area, which the
			// box clips.
			lg = g.local()
			lr, _ := lg.area(l.clip)
			pr = pr.Intersect(lr)
		}
		if paint != nil {
			pr, prad = *paint, Radii{}
		}
		if l.blend != "normal" {
			p.emit(Op{Kind: OpLayer, Width: 1, Text: l.blend})
		}
		shaped := false
		if pts := g.areaPath(l.clip); pts != nil && paint == nil {
			// Clipped to the shape of the corners.
			p.pushPathClip(pr, pts)
			shaped, prad = true, Radii{}
		}
		if !isBoxKW(l.clip) {
			inMask(l.clip, pr, func() { p.bgLayer(st, l, lg, pr, prad) })
		} else {
			p.bgLayer(st, l, lg, pr, prad)
		}
		if shaped {
			p.popClip()
		}
		if l.blend != "normal" {
			p.emit(Op{Kind: OpLayerEnd, Width: 1, Text: l.blend})
		}
	}
}

// borderOps returns the borders of g in opaque colours, to clip a
// background to.
func (p *painter) borderOps(st *Style, g bgBox) []Op {
	var ops []Op
	q := *p
	q.ops = &ops
	q.clips = nil
	bs := *st
	for i := range bs.BorderColor {
		bs.BorderColor[i] = css.Color{A: 255}
	}
	if st.BorderShape != nil {
		q.shapeBorders(&bs, g, true)
	} else {
		q.borders(&bs, g.r, g.bw, g.radii)
	}
	if ops == nil {
		ops = []Op{}
	}
	// With the clips, as to the curve of rounded corners.
	return ops
}

// lineTextOps returns the text of an inline box on the line ln, in opaque
// colours, to clip a background to: the text inside r, the box on the
// line, as an inline box's content is all in one piece of the line.
func (p *painter) lineTextOps(r Rect, ln *line) []Op {
	var ops []Op
	q := *p
	q.ops = &ops
	q.allText = true
	for i := range ln.frags {
		fr := &ln.frags[i]
		if fr.kind == fText && fr.x >= r.X-0.5 && fr.x+fr.w <= r.Right()+0.5 {
			q.text(fr)
		}
	}
	return maskOps(ops)
}

// maskOps returns the text and decorations of ops in opaque colours.
func maskOps(ops []Op) []Op {
	out := []Op{}
	for _, op := range ops {
		switch op.Kind {
		case OpText, OpFill, OpPoly, OpEllipse, OpStroke:
			op.Color, op.Stroke = css.Color{A: 255}, css.Color{A: 255}
			out = append(out, op)
		}
	}
	return out
}

// textOps returns the text that b and its in-flow and floating
// descendants paint, in opaque colours, to clip a background to.
func (p *painter) textOps(b *Box) []Op {
	var ops []Op
	q := *p
	q.ops = &ops
	q.page = &Page{anchors: map[string]float64{}}
	q.clips = nil
	q.allText = true
	q.flowBlocks(b)
	q.flowFloats(b)
	q.flowInline(b)
	// Flex and grid items with a z-index are in flow too, though painted
	// as layers.
	var items func(k *Box)
	items = func(k *Box) {
		for _, c := range k.kids {
			switch {
			case c.layered() && !c.st.positioned():
				q.stackingContext(c)
			case !c.layered():
				items(c)
			}
		}
	}
	items(b)
	return maskOps(ops)
}

// bgLayer paints one image layer, clipped to pr with corners prad.
func (p *painter) bgLayer(st *Style, l bgLayer, g bgBox, pr Rect, prad Radii) {
	if pr.W <= 0 || pr.H <= 0 {
		return
	}
	area, _ := g.area(l.origin)
	if l.attach == "fixed" && !g.noFixed {
		// Placed in the viewport; as the page is painted for any scroll
		// position, that is the viewport at the top of the page.
		area = Rect{0, 0, p.l.vw, p.l.vh}
	}
	img, si, nw, nh, ratio, ok := p.bgNatural(&l.img, st)
	if !ok {
		return
	}
	src := ""
	if si != nil {
		src = si.Src
	}
	w, h, ok := tileSize(l, area, nw, nh, ratio, src)
	if !ok {
		return
	}
	if si != nil && (w > 4096 || h > 4096) {
		if int(math.Round(w)) >= 1 && int(math.Round(h)) >= 1 {
			p.svgParts(si, w, h, st.scale, l, area, pr, prad)
		}
		return
	}
	img = p.bgRender(l.img, img, si, w, h, ratio, st)
	if img == nil {
		return
	}
	p.tileLayer(img, w, h, l, area, pr, prad, st.Pixelated)
}

// tileSize returns the size of the tiles of the layer l in its
// positioning area, of an image of natural size nw by nh and ratio, 0
// when it has none; src is that of an SVG image. ok is false when the
// tiles have no size.
func tileSize(l bgLayer, area Rect, nw, nh, ratio float64, src string) (w, h float64, ok bool) {
	w, h = bgSize(l.size, area, nw, nh, ratio)
	if src != "" && nw == 0 && nh == 0 && ratio == 0 && l.size.Keyword == "" && l.size.W.Auto && l.size.H.Auto {
		// Percentages on the svg element are of the area, as CSS 2.1
		// has it.
		if wp, hp := svg.NaturalPercent(src); wp > 0 && hp > 0 {
			w, h = area.W*wp/100, area.H*hp/100
		}
	}
	// round scales the image to fit a whole number of times.
	roundX, roundY := l.repeat[0] == "round", l.repeat[1] == "round"
	if roundX && w > 0 {
		w = area.W / max(1, math.Round(area.W/w))
	}
	if roundY && h > 0 {
		h = area.H / max(1, math.Round(area.H/h))
	}
	if roundX != roundY && l.size.Keyword == "" && ratio > 0 {
		// The other side, when auto, keeps the ratio.
		if roundX && l.size.H.Auto {
			h = w / ratio
		} else if roundY && l.size.W.Auto {
			w = h * ratio
		}
	}
	if w <= 0 || h <= 0 || math.IsNaN(w) || math.IsNaN(h) {
		return 0, 0, false
	}
	// A repeated image is at least a pixel, so that it shows.
	if l.repeat[0] != "no-repeat" {
		w = max(w, 1)
	}
	if l.repeat[1] != "no-repeat" {
		h = max(h, 1)
	}
	return w, h, true
}

// bgNatural returns the image of a background image bi, an SVG image
// when it is one, and its natural size and ratio in device pixels, 0
// when it has none. ok is false while it is not loaded. An image() that
// does not load is replaced in bi by its fallback.
func (p *painter) bgNatural(bi *BgImage, st *Style) (img image.Image, si *svg.Image, nw, nh, ratio float64, ok bool) {
	sc := st.scale
	for bi.URL != "" && bi.Alt != nil && p.l.doc.failed[bi.URL] {
		*bi = *bi.Alt
	}
	if bi.Filter != nil {
		// That of its image.
		_, _, nw, nh, ratio, ok = p.bgNatural(&bi.Filter.Img, st)
		return nil, nil, nw, nh, ratio, ok
	}
	if bi.Fade != nil {
		// The natural size of a cross-fade() is the average of those
		// of its images that have one, weighed by their percentages.
		var sw, sh, sum float64
		for i := range bi.Fade {
			_, _, w, h, _, ok := p.bgNatural(&bi.Fade[i].Img, st)
			if !ok {
				return nil, nil, 0, 0, 0, false
			}
			if w > 0 && h > 0 {
				f := bi.Fade[i].Pct
				sw, sh, sum = sw+w*f, sh+h*f, sum+f
			}
		}
		if sum > 0 {
			nw, nh = sw/sum, sh/sum
			ratio = nw / nh
		}
		return nil, nil, nw, nh, ratio, true
	}
	if bi.URL == "" {
		return nil, nil, 0, 0, 0, true
	}
	img = p.l.doc.image(bi.URL, st)
	if img == nil {
		p.l.doc.wantImage(bi.URL)
		return nil, nil, 0, 0, 0, false
	}
	if s, ok := img.(*svg.Image); ok && s.Src != "" {
		if svg.Empty(s.Src) {
			return nil, nil, 0, 0, 0, false
		}
		si = s
		nw, nh, ratio = svg.Natural(s.Src)
		nw, nh = nw*sc, nh*sc
		switch {
		case nw > 0 && nh > 0 && ratio == 0:
			ratio = nw / nh
		case nw > 0 && nh == 0 && ratio > 0:
			nh = nw / ratio
		case nh > 0 && nw == 0 && ratio > 0:
			nw = nh * ratio
		}
		return img, si, nw, nh, ratio, true
	}
	nw, nh = imageSize(img)
	nw, nh = nw*sc, nh*sc
	if bi.Res > 0 {
		nw, nh = nw/bi.Res, nh/bi.Res
	}
	if nw <= 0 || nh <= 0 {
		return nil, nil, 0, 0, 0, false
	}
	return img, nil, nw, nh, nw / nh, true
}

// bgRender returns the background image bi drawn at w by h device
// pixels, from the image and SVG image bgNatural returned for it; a
// raster image as it is, to be scaled.
func (p *painter) bgRender(bi BgImage, img image.Image, si *svg.Image, w, h, ratio float64, st *Style) image.Image {
	switch {
	case bi.Filter != nil:
		return p.filterImage(bi.Filter, w, h, st)
	case si != nil:
		iw, ih := int(math.Round(w)), int(math.Round(h))
		if iw < 1 || ih < 1 {
			return nil
		}
		// A size of the image's ratio is stretched over the rounded
		// size; at another ratio preserveAspectRatio places the
		// viewBox in it.
		fill := ratio > 0 && math.Abs(w/h/ratio-1) < 1e-6
		return p.l.doc.svgImage(si, iw, ih, st.scale, fill, st.Dark())
	case bi.Gradient != nil:
		return p.l.doc.gradientImage(bi.Gradient, w, h, st.Color)
	case bi.Fade != nil:
		return p.crossFade(bi, w, h, st)
	}
	return img
}

// filterImage draws the image of a filter() for a size of w by h device
// pixels and filters it: what the filters draw outside is cut off. An
// image with a natural size is filtered at that size, with the lengths of
// the filters scaled to it, and scaled after.
func (p *painter) filterImage(fi *FilterImage, w, h float64, st *Style) image.Image {
	in := fi.Img
	_, _, nw, nh, _, ok := p.bgNatural(&in, st)
	if !ok {
		return nil
	}
	if nw > 0 && nh > 0 && w > 0 && h > 0 {
		return p.filterScaled(fi, nw, nh, nw/w, nh/h, st)
	}
	return p.filterScaled(fi, w, h, 1, 1, st)
}

// filterScaled draws the image of a filter() at w by h device pixels and
// filters it there, with the lengths of the filters scaled by kx across
// and ky down: the image is drawn at another size after.
func (p *painter) filterScaled(fi *FilterImage, w, h, kx, ky float64, st *Style) image.Image {
	in := fi.Img
	cimg, csi, _, _, cratio, ok := p.bgNatural(&in, st)
	if !ok {
		return nil
	}
	iw, ih := int(math.Round(w)), int(math.Round(h))
	if iw < 1 || ih < 1 || iw*ih > 1<<22 {
		return nil
	}
	cimg = p.bgRender(in, cimg, csi, w, h, cratio, st)
	if cimg == nil {
		return nil
	}
	m := image.NewRGBA(image.Rect(0, 0, iw, ih))
	if st.Pixelated {
		xdraw.NearestNeighbor.Scale(m, m.Bounds(), cimg, cimg.Bounds(), xdraw.Src, nil)
	} else {
		xdraw.ApproxBiLinear.Scale(m, m.Bounds(), cimg, cimg.Bounds(), xdraw.Src, nil)
	}
	return filterRaster(m, usedFilters(&Style{Filters: fi.Filters, Color: st.Color}), kx, ky, true)
}

// filterRaster returns the image img filtered with fs, whose lengths are
// scaled by kx across and ky down; what they draw outside it is cut off.
// When mine, img is an *image.RGBA that is filtered in place.
func filterRaster(img image.Image, fs []Filter, kx, ky float64, mine bool) image.Image {
	m, ok := img.(*image.RGBA)
	if !ok || !mine {
		b := img.Bounds()
		if b.Dx() < 1 || b.Dy() < 1 || b.Dx()*b.Dy() > 1<<22 {
			return nil
		}
		m = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		xdraw.Draw(m, m.Bounds(), img, b.Min, xdraw.Src)
	}
	if len(fs) == 0 {
		return m
	}
	fs = slices.Clone(fs)
	for i := range fs {
		switch fs[i].Name {
		case "blur", "drop-shadow":
			fs[i].X, fs[i].Y, fs[i].V = fs[i].X*kx, fs[i].Y*ky, fs[i].V*math.Sqrt(kx*ky)
		}
	}
	w, h := m.Rect.Dx(), m.Rect.Dy()
	px := make([]float32, w*h*4)
	for y := range h {
		copy8 := m.Pix[y*m.Stride : y*m.Stride+4*w]
		for x, v := range copy8 {
			px[y*w*4+x] = float32(v) / 255
		}
	}
	ApplyFilters(px, w, h, 0, 0, fs)
	for y := range h {
		for x := range 4 * w {
			m.Pix[y*m.Stride+x] = uint8(math.Round(float64(max(0, min(1, px[y*w*4+x]))) * 255))
		}
	}
	return m
}

// crossFade draws the images of a cross-fade() at w by h device pixels
// and adds them up, each with the opacity of its percentage.
func (p *painter) crossFade(bi BgImage, w, h float64, st *Style) image.Image {
	iw, ih := int(math.Round(w)), int(math.Round(h))
	if iw < 1 || ih < 1 || iw*ih > 1<<22 {
		return nil
	}
	acc := make([]float64, 4*iw*ih)
	m := image.NewNRGBA(image.Rect(0, 0, iw, ih))
	for _, it := range bi.Fade {
		cimg, csi, _, _, cratio, ok := p.bgNatural(&it.Img, st)
		if !ok {
			return nil
		}
		cimg = p.bgRender(it.Img, cimg, csi, w, h, cratio, st)
		if cimg == nil || it.Pct <= 0 {
			continue
		}
		// Each image fills the size of the cross-fade.
		clear(m.Pix)
		xdraw.ApproxBiLinear.Scale(m, m.Bounds(), cimg, cimg.Bounds(), xdraw.Src, nil)
		f := it.Pct / 100
		for i := 0; i < len(acc); i += 4 {
			a := float64(m.Pix[i+3]) / 255 * f
			acc[i] += float64(m.Pix[i]) * a
			acc[i+1] += float64(m.Pix[i+1]) * a
			acc[i+2] += float64(m.Pix[i+2]) * a
			acc[i+3] += a
		}
	}
	for i := 0; i < len(acc); i += 4 {
		a := min(1, acc[i+3])
		if a <= 0 {
			m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = 0, 0, 0, 0
			continue
		}
		// Rounded down, as browsers do.
		for j := range 3 {
			m.Pix[i+j] = uint8(min(255, acc[i+j]/acc[i+3]+1e-6))
		}
		m.Pix[i+3] = uint8(a*255 + 1e-6)
	}
	return m
}

// bgSize returns the size of a background image in the positioning area,
// as background-size and the natural size and ratio of the image (0 when
// it has none) give it.
func bgSize(sz BgSize, area Rect, nw, nh, ratio float64) (float64, float64) {
	contain := func(cover bool) (float64, float64) {
		if ratio <= 0 || area.H <= 0 {
			return area.W, area.H
		}
		if (area.W/area.H > ratio) == cover {
			return area.W, area.W / ratio
		}
		return area.H * ratio, area.H
	}
	switch sz.Keyword {
	case "cover":
		return contain(true)
	case "contain":
		return contain(false)
	}
	sw, sh := -1.0, -1.0
	if !sz.W.Auto {
		sw = max(0, sz.W.Resolve(area.W))
	}
	if !sz.H.Auto {
		sh = max(0, sz.H.Resolve(area.H))
	}
	switch {
	case sw >= 0 && sh >= 0:
		return sw, sh
	case sw >= 0:
		switch {
		case ratio > 0:
			return sw, sw / ratio
		case nh > 0:
			return sw, nh
		}
		return sw, area.H
	case sh >= 0:
		switch {
		case ratio > 0:
			return sh * ratio, sh
		case nw > 0:
			return nw, sh
		}
		return area.W, sh
	case nw > 0 && nh > 0:
		return nw, nh
	case nw > 0:
		if ratio > 0 {
			return nw, nw / ratio
		}
		return nw, area.H
	case nh > 0:
		if ratio > 0 {
			return nh * ratio, nh
		}
		return area.W, nh
	case ratio > 0:
		return contain(false)
	}
	return area.W, area.H
}

// tileAxis returns where the tiles of a background image go along one
// axis: the first one, the distance between them and how many. a0 and n
// are the positioning area, t the size of the image, c0 and c1 the
// painting area.
func tileAxis(rep string, a0, n, t float64, pos css.Length, c0, c1 float64) (first, step float64, count int) {
	place := a0 + pos.Resolve(n-t)
	step = t
	switch rep {
	case "space":
		k := math.Floor(n/t + 1e-9)
		if k < 2 {
			return place, t, 1
		}
		step = t + (n-k*t)/(k-1)
		place = a0
	case "repeat", "round":
	default:
		return place, t, 1
	}
	first = place - math.Ceil((place-c0)/step)*step
	count = int(math.Ceil((c1 - first) / step))
	return first, step, max(0, count)
}

// tileLayer paints img at w by h, placed and repeated in the positioning
// area as l says, clipped to pr with corners prad.
func (p *painter) tileLayer(img image.Image, w, h float64, l bgLayer, area, pr Rect, prad Radii, pix bool) {
	clip := pr
	if t, ok := p.top(); ok {
		clip = clip.Intersect(t)
	}
	if clip.W <= 0 || clip.H <= 0 {
		return
	}
	x0, sx, nx := tileAxis(l.repeat[0], area.X, area.W, w, l.pos[0], clip.X, clip.Right())
	y0, sy, ny := tileAxis(l.repeat[1], area.Y, area.H, h, l.pos[1], clip.Y, clip.Bottom())
	if nx*ny > 4000 {
		if sx != w || sy != h {
			return
		}
		// Too many tiles to draw one by one: draw a larger image made of
		// the small one repeated.
		kx, ky := 1, 1
		if nx > 1 {
			kx = max(1, int(math.Ceil(64/w)))
		}
		if ny > 1 {
			ky = max(1, int(math.Ceil(64/h)))
		}
		if b := img.Bounds(); math.Abs(float64(b.Dx())-w) > 0.5 || math.Abs(float64(b.Dy())-h) > 0.5 {
			// Drawn at its size first, as a gradient is drawn smaller.
			iw, ih := int(math.Round(w)), int(math.Round(h))
			if iw < 1 || ih < 1 || iw*ih > 1<<20 {
				return
			}
			m := image.NewRGBA(image.Rect(0, 0, iw, ih))
			xdraw.ApproxBiLinear.Scale(m, m.Bounds(), img, b, xdraw.Src, nil)
			img = m
		}
		big := p.l.doc.tiled(img, kx, ky)
		if big == nil {
			return
		}
		img, w, h = big, w*float64(kx), h*float64(ky)
		sx, sy = w, h
		nx, ny = (nx+kx-1)/kx+1, (ny+ky-1)/ky+1
		if nx*ny > 4000 {
			return
		}
	}
	p.pushRoundClip(pr, prad)
	for j := range ny {
		for i := range nx {
			p.emit(Op{Kind: OpImage, R: Rect{x0 + float64(i)*sx, y0 + float64(j)*sy, w, h}, Img: img, Pixelated: pix})
		}
	}
	p.popClip()
}

// insetBox returns r and its corners rad made smaller by the fraction f
// of the border widths bw.
func insetBox(r Rect, rad Radii, bw [4]float64, f float64) (Rect, Radii) {
	w := [4]float64{bw[0] * f, bw[1] * f, bw[2] * f, bw[3] * f}
	return Rect{r.X + w[3], r.Y + w[0], r.W - w[1] - w[3], r.H - w[0] - w[2]}, rad.inset(w)
}

// sideWedges returns for each side of r the area that its border paints
// in: the corners are split along the line from the outer corner to the
// inner one.
func sideWedges(r Rect, bw [4]float64, rad Radii) [4][]Point {
	var o, pp, q [4]Point
	corners := [4]struct {
		x, y, sx, sy float64
		h, v         int // the sides that meet there
	}{
		{r.X, r.Y, 1, 1, 3, 0}, {r.Right(), r.Y, -1, 1, 1, 0},
		{r.Right(), r.Bottom(), -1, -1, 1, 2}, {r.X, r.Bottom(), 1, -1, 3, 2},
	}
	for k, c := range corners {
		cw, ch := max(rad[k][0], bw[c.h]), max(rad[k][1], bw[c.v])
		o[k] = Point{c.x, c.y}
		q[k] = Point{c.x + c.sx*cw, c.y + c.sy*ch}
		dx, dy := bw[c.h], bw[c.v]
		if dx == 0 && dy == 0 {
			dx, dy = cw, ch
		}
		t := math.Inf(1)
		if dx > 0 {
			t = cw / dx
		}
		if dy > 0 {
			t = min(t, ch/dy)
		}
		if math.IsInf(t, 1) {
			t = 0
		}
		pp[k] = Point{c.x + c.sx*dx*t, c.y + c.sy*dy*t}
	}
	var out [4][]Point
	for i := range 4 {
		a, b := i, (i+1)%4 // the corners at the start and the end of side i
		out[i] = []Point{o[a], o[b], pp[b], q[b], q[a], pp[a]}
	}
	return out
}

// roundBorders paints the borders of a box with rounded corners: each side
// is the part of the ring between the outer and the inner curve that is in
// its wedge.
func (p *painter) roundBorders(st *Style, r Rect, bw [4]float64, rad Radii) {
	shape := st.cornerShapes()
	ring := func(f0, f1 float64, c css.Color) {
		or, orad := insetBox(r, rad, bw, f0)
		ir, irad := insetBox(r, rad, bw, f1)
		if c.IsZero() || or.W <= 0 || or.H <= 0 {
			return
		}
		if shape != nil {
			// The edges of shaped corners are offset from the outer one.
			at := func(f float64) []Point {
				return contourPath(r, rad, *shape, [4]float64{bw[0] * f, bw[1] * f, bw[2] * f, bw[3] * f})
			}
			op := Op{Kind: OpPoly, Pts: at(f0), Color: c, Smooth: true}
			if ir.W > 0 && ir.H > 0 {
				op.Hole = at(f1)
			}
			if len(op.Pts) >= 3 {
				p.emit(op)
			}
			return
		}
		op := Op{Kind: OpPoly, Pts: roundPath(or, orad), Color: c, Smooth: true}
		if ir.W > 0 && ir.H > 0 {
			op.Hole = roundPath(ir, irad)
		}
		p.emit(op)
	}
	side := func(i int) {
		c, w := st.BorderColor[i], bw[i]
		dark, light := borderShades(c)
		topLeft := i == 0 || i == 3
		switch style := st.BorderStyle[i]; style {
		case "dashed", "dotted":
			if shape != nil {
				p.pushPathClip(r, contourPath(r, rad, *shape, [4]float64{}))
			} else {
				p.pushRoundClip(r, rad)
			}
			p.dashes(i, r, bw, c, style == "dotted")
			p.popClip()
		case "double":
			if w >= 3 {
				ring(0, 1.0/3, c)
				ring(2.0/3, 1, c)
			} else {
				ring(0, 1, c)
			}
		case "inset", "outset":
			if topLeft == (style == "inset") {
				ring(0, 1, dark)
			} else {
				ring(0, 1, light)
			}
		case "groove", "ridge":
			c1, c2 := dark, light
			if style == "ridge" {
				c1, c2 = light, dark
			}
			if !topLeft {
				c1, c2 = c2, c1
			}
			ring(0, 0.5, c1)
			ring(0.5, 1, c2)
		default:
			ring(0, 1, c)
		}
	}
	// One ring when the sides look the same.
	first := -1
	same := true
	for i := range 4 {
		if bw[i] <= 0 {
			continue
		}
		if first < 0 {
			first = i
			continue
		}
		if st.BorderColor[i] != st.BorderColor[first] || st.BorderStyle[i] != st.BorderStyle[first] {
			same = false
		}
	}
	if first < 0 {
		return
	}
	switch st.BorderStyle[first] {
	case "inset", "outset", "groove", "ridge", "dashed", "dotted":
		same = false
	}
	if same {
		side(first)
		return
	}
	wedges := sideWedges(r, bw, rad)
	for i := range 4 {
		if bw[i] <= 0 || st.BorderColor[i].IsZero() {
			continue
		}
		if s := st.BorderStyle[i]; s == "dashed" || s == "dotted" {
			side(i)
			continue
		}
		cr := Rect{r.X, r.Y, r.W, r.H}
		if t, ok := p.top(); ok {
			cr = cr.Intersect(t)
		}
		p.reclip(clipArea{r: cr, pts: wedges[i]})
		side(i)
		p.popClip()
	}
}

// svgParts paints an SVG background image that is too large to draw
// whole: only the parts of its tiles that show are drawn.
func (p *painter) svgParts(si *svg.Image, w, h, sc float64, l bgLayer, area, pr Rect, prad Radii) {
	clip := pr
	if t, ok := p.top(); ok {
		clip = clip.Intersect(t)
	}
	if clip.W <= 0 || clip.H <= 0 {
		return
	}
	x0, sx, nx := tileAxis(l.repeat[0], area.X, area.W, w, l.pos[0], clip.X, clip.Right())
	y0, sy, ny := tileAxis(l.repeat[1], area.Y, area.H, h, l.pos[1], clip.Y, clip.Bottom())
	if nx*ny > 16 {
		return
	}
	p.pushRoundClip(pr, prad)
	for j := range ny {
		for i := range nx {
			t := Rect{x0 + float64(i)*sx, y0 + float64(j)*sy, w, h}
			vis := t.Intersect(clip)
			if vis.W <= 0 || vis.H <= 0 {
				continue
			}
			part := image.Rect(int(math.Floor(vis.X-t.X)), int(math.Floor(vis.Y-t.Y)), int(math.Ceil(vis.Right()-t.X)), int(math.Ceil(vis.Bottom()-t.Y)))
			m, err := svg.RenderFillPart(si.Src, w, h, part, sc, color.RGBA{A: 255})
			if err != nil {
				continue
			}
			p.emit(Op{Kind: OpImage, R: Rect{t.X + float64(part.Min.X), t.Y + float64(part.Min.Y), float64(part.Dx()), float64(part.Dy())}, Img: m})
		}
	}
	p.popClip()
}
