package main

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/pdf"
	"github.com/maussoft/web4win/internal/raster"
	xdraw "golang.org/x/image/draw"
)

// painter draws the operations of a page as the operators of PDF pages:
// shapes as paths, text as the outlines of its glyphs, each glyph a form
// that is drawn wherever it is, and images as images. What PDF cannot
// draw, such as blurs, filters, masks and color glyphs, is drawn into an
// image of its own at the resolution of the page.
//
// The operators are in device pixels with y down: the page content maps
// them to points.
type painter struct {
	w      *pdf.Writer
	page   *engine.Page
	ops    []engine.Op
	end    []int // for each OpLayer, OpClip and OpMask, the index of the operation that ends it
	images map[imageKey]string
	glyphs map[string]string
	colors map[string]colorImage
	err    error
	// The part of the layout on the page being drawn, and the size of
	// the viewport, in device pixels.
	y0, y1 float64
	vw, vh float64
}

type imageKey struct {
	img  image.Image
	w, h int
}

func newPainter(w *pdf.Writer, page *engine.Page, vw, vh float64) *painter {
	p := &painter{w: w, page: page, ops: page.Ops, end: make([]int, len(page.Ops)), images: map[imageKey]string{}, glyphs: map[string]string{}, colors: map[string]colorImage{}, vw: vw, vh: vh}
	var stack []int
	for i, op := range p.ops {
		p.end[i] = -1
		switch op.Kind {
		case engine.OpClip, engine.OpMask:
			stack = append(stack, i)
		case engine.OpUnclip:
			for n := len(stack) - 1; n >= 0; n-- {
				if k := p.ops[stack[n]].Kind; k == engine.OpClip || k == engine.OpMask {
					p.end[stack[n]] = i
					stack = append(stack[:n], stack[n+1:]...)
					break
				}
			}
		case engine.OpLayer:
			stack = append(stack, i)
		case engine.OpLayerEnd:
			for n := len(stack) - 1; n >= 0; n-- {
				if p.ops[stack[n]].Kind == engine.OpLayer {
					p.end[stack[n]] = i
					stack = append(stack[:n], stack[n+1:]...)
					break
				}
			}
		}
	}
	for _, i := range stack {
		p.end[i] = len(p.ops) // runs to the end
	}
	return p
}

// content returns the operators of the page that shows the layout from
// y0 to y1, drawn in the rectangle of the page at x, y (the top left, in
// points) at k points a device pixel.
func (p *painter) content(y0, y1, x, top, k float64) ([]byte, error) {
	p.y0, p.y1 = y0, y1
	b := &builder{}
	fmt.Fprintf(&b.b, "%s 0 0 %s %s %s cm\n", pdf.Num3(k), pdf.Num3(-k), pdf.Num(x), pdf.Num(top))
	fmt.Fprintf(&b.b, "0 0 %s %s re W n\n", num(p.vw), num(p.vh))
	if bg := p.page.Background; bg != (css.Color{R: 255, G: 255, B: 255, A: 255}) && bg.A > 0 {
		p.fill(b, bg)
		fmt.Fprintf(&b.b, "0 0 %s %s re f\n", num(p.vw), num(p.vh))
		p.unfill(b, bg)
	}
	fmt.Fprintf(&b.b, "0 0 %s %s re W n\n", num(p.vw), num(y1-y0))
	p.run(b, 0, len(p.ops))
	b.close()
	return b.b.Bytes(), p.err
}

// builder collects operators; q counts the clips that are open in it.
type builder struct {
	b bytes.Buffer
	q int
}

// close closes the clips that are open.
func (b *builder) close() {
	for ; b.q > 0; b.q-- {
		b.b.WriteString("Q\n")
	}
}

func num(v float64) string { return pdf.Num(v) }

// dy is how far an operation moves on this page.
func (p *painter) dy(op engine.Op) float64 {
	if op.Fixed {
		return 0
	}
	return -p.y0
}

// visible tells whether what an operation draws can be on this page.
func (p *painter) visible(op engine.Op) bool {
	if op.Fixed {
		return true
	}
	top, bottom, ok := extent(op)
	return ok && bottom > p.y0 && top < p.y1
}

// groupVisible tells whether the operations from i to j draw anything on
// this page.
func (p *painter) groupVisible(i, j int) bool {
	for _, op := range p.ops[i:min(j, len(p.ops))] {
		if _, _, ok := extent(op); ok && p.visible(op) {
			return true
		}
	}
	return false
}

// run draws the operations from i up to j.
func (p *painter) run(b *builder, i, j int) {
	for ; i < j && i < len(p.ops); i++ {
		op := p.ops[i]
		switch op.Kind {
		case engine.OpClip:
			b.b.WriteString("q ")
			b.q++
			dy := p.dy(op)
			fmt.Fprintf(&b.b, "%s %s %s %s re W n\n", num(op.R.X), num(op.R.Y+dy), num(op.R.W), num(op.R.H))
			if len(op.Pts) >= 3 {
				polygon(&b.b, op.Pts, dy)
				b.b.WriteString("W n\n")
			}
		case engine.OpUnclip:
			if b.q > 0 {
				b.b.WriteString("Q\n")
				b.q--
			}
		case engine.OpMask:
			// The mask is drawn into an image with what it masks.
			end := p.end[i]
			if p.groupVisible(i, end) {
				p.fallback(b, p.ops[i:min(end+1, len(p.ops))], op.R, op.Fixed, "")
			}
			i = end
		case engine.OpMaskEnd, engine.OpLayerEnd:
		case engine.OpLayer:
			end := p.end[i]
			if p.groupVisible(i, end) {
				p.layer(b, i, end)
			}
			i = end
		case engine.OpFill:
			if !p.visible(op) || op.Color.A == 0 {
				continue
			}
			p.fill(b, op.Color)
			roundRect(&b.b, op.R.Translate(0, p.dy(op)), op.Radius)
			b.b.WriteString("f\n")
			p.unfill(b, op.Color)
		case engine.OpStroke:
			if !p.visible(op) || op.Color.A == 0 {
				continue
			}
			r := op.R.Translate(0, p.dy(op))
			p.fill(b, op.Color)
			roundRect(&b.b, r, op.Radius)
			in := engine.Rect{X: r.X + op.Width, Y: r.Y + op.Width, W: r.W - 2*op.Width, H: r.H - 2*op.Width}
			if in.W > 0 && in.H > 0 {
				roundRect(&b.b, in, max(0, op.Radius-op.Width))
			}
			b.b.WriteString("f*\n")
			p.unfill(b, op.Color)
		case engine.OpEllipse:
			if !p.visible(op) || op.Color.A == 0 {
				continue
			}
			r := op.R.Translate(0, p.dy(op))
			p.fill(b, op.Color)
			ellipse(&b.b, r)
			if op.Width > 0 {
				in := engine.Rect{X: r.X + op.Width, Y: r.Y + op.Width, W: r.W - 2*op.Width, H: r.H - 2*op.Width}
				if in.W > 0 && in.H > 0 {
					ellipse(&b.b, in)
				}
			}
			b.b.WriteString("f*\n")
			p.unfill(b, op.Color)
		case engine.OpPoly:
			if !p.visible(op) || op.Color.A == 0 || len(op.Pts) < 3 {
				continue
			}
			p.poly(b, op)
		case engine.OpImage:
			if !p.visible(op) || op.Img == nil {
				continue
			}
			p.image(b, op)
		case engine.OpText:
			if !p.visible(op) {
				continue
			}
			p.text(b, op)
		}
	}
}

// fill sets the fill color, with its opacity in a state of its own.
func (p *painter) fill(b *builder, c css.Color) {
	if c.A < 255 {
		fmt.Fprintf(&b.b, "q %s gs ", p.w.State(float64(c.A)/255, float64(c.A)/255, ""))
	}
	fmt.Fprintf(&b.b, "%s %s %s rg\n", pdf.Num3(float64(c.R)/255), pdf.Num3(float64(c.G)/255), pdf.Num3(float64(c.B)/255))
}

// unfill ends the state of fill.
func (p *painter) unfill(b *builder, c css.Color) {
	if c.A < 255 {
		b.b.WriteString("Q\n")
	}
}

func polygon(b *bytes.Buffer, pts []engine.Point, dy float64) {
	for i, pt := range pts {
		op := "l"
		if i == 0 {
			op = "m"
		}
		fmt.Fprintf(b, "%s %s %s ", num(pt.X), num(pt.Y+dy), op)
	}
	b.WriteString("h\n")
}

// kappa places the control points of a cubic curve that is a quarter of
// a circle.
const kappa = 0.5522847498

func roundRect(b *bytes.Buffer, r engine.Rect, rad float64) {
	rad = min(rad, r.W/2, r.H/2)
	if rad <= 0 {
		fmt.Fprintf(b, "%s %s %s %s re\n", num(r.X), num(r.Y), num(r.W), num(r.H))
		return
	}
	x0, y0, x1, y1 := r.X, r.Y, r.Right(), r.Bottom()
	c := rad * (1 - kappa)
	fmt.Fprintf(b, "%s %s m %s %s l %s %s %s %s %s %s c %s %s l %s %s %s %s %s %s c %s %s l %s %s %s %s %s %s c %s %s l %s %s %s %s %s %s c h\n",
		num(x0+rad), num(y0),
		num(x1-rad), num(y0), num(x1-c), num(y0), num(x1), num(y0+c), num(x1), num(y0+rad),
		num(x1), num(y1-rad), num(x1), num(y1-c), num(x1-c), num(y1), num(x1-rad), num(y1),
		num(x0+rad), num(y1), num(x0+c), num(y1), num(x0), num(y1-c), num(x0), num(y1-rad),
		num(x0), num(y0+rad), num(x0), num(y0+c), num(x0+c), num(y0), num(x0+rad), num(y0))
}

func ellipse(b *bytes.Buffer, r engine.Rect) {
	cx, cy, rx, ry := r.X+r.W/2, r.Y+r.H/2, r.W/2, r.H/2
	kx, ky := rx*kappa, ry*kappa
	fmt.Fprintf(b, "%s %s m %s %s %s %s %s %s c %s %s %s %s %s %s c %s %s %s %s %s %s c %s %s %s %s %s %s c h\n",
		num(cx+rx), num(cy),
		num(cx+rx), num(cy+ky), num(cx+kx), num(cy+ry), num(cx), num(cy+ry),
		num(cx-kx), num(cy+ry), num(cx-rx), num(cy+ky), num(cx-rx), num(cy),
		num(cx-rx), num(cy-ky), num(cx-kx), num(cy-ry), num(cx), num(cy-ry),
		num(cx+kx), num(cy-ry), num(cx+rx), num(cy-ky), num(cx+rx), num(cy))
}

// poly fills the polygons of op: Pts and More by the nonzero rule, less
// Hole.
func (p *painter) poly(b *builder, op engine.Op) {
	dy := p.dy(op)
	p.fill(b, op.Color)
	switch {
	case len(op.Hole) >= 3 && len(op.More) > 0:
		// Clipped to all but the hole, then filled.
		top, bottom, _ := extent(op)
		x0, x1 := math.Inf(1), math.Inf(-1)
		for _, pts := range append([][]engine.Point{op.Pts}, op.More...) {
			for _, pt := range pts {
				x0, x1 = min(x0, pt.X), max(x1, pt.X)
			}
		}
		fmt.Fprintf(&b.b, "q %s %s %s %s re ", num(x0-1), num(top+dy-1), num(x1-x0+2), num(bottom-top+2))
		polygon(&b.b, op.Hole, dy)
		b.b.WriteString("W* n\n")
		polygon(&b.b, op.Pts, dy)
		for _, m := range op.More {
			polygon(&b.b, m, dy)
		}
		b.b.WriteString("f\nQ\n")
	case len(op.Hole) >= 3:
		polygon(&b.b, op.Pts, dy)
		polygon(&b.b, op.Hole, dy)
		b.b.WriteString("f*\n")
	default:
		polygon(&b.b, op.Pts, dy)
		for _, m := range op.More {
			if len(m) >= 3 {
				polygon(&b.b, m, dy)
			}
		}
		b.b.WriteString("f\n")
	}
	p.unfill(b, op.Color)
}

// image draws an image into its rectangle. An image that is much larger
// than it is drawn is made smaller first, and one that can be drawn
// again at any size, as SVG, is drawn at the size it has on the page.
func (p *painter) image(b *builder, op engine.Op) {
	r := op.R.Translate(0, p.dy(op))
	if r.W <= 0 || r.H <= 0 {
		return
	}
	w, h := int(math.Ceil(r.W)), int(math.Ceil(r.H))
	key := imageKey{w: -1, h: -1}
	if reflect.ValueOf(op.Img).Kind() == reflect.Pointer {
		key.img = op.Img
	}
	img := op.Img
	ib := img.Bounds()
	switch {
	case op.Redraw != nil && w*h <= 1<<24:
		key.w, key.h = w, h
	case ib.Dx() > 2*w && ib.Dy() > 2*h && !op.Pixelated:
		key.w, key.h = w, h
	}
	name, ok := "", false
	if key.img != nil {
		name, ok = p.images[key]
	}
	if !ok {
		photo := false
		if _, yc := img.(*image.YCbCr); yc {
			photo = true
		}
		switch {
		case key.w >= 0 && op.Redraw != nil:
			if m := op.Redraw(w, h); m != nil {
				img = m
			}
		case key.w >= 0:
			m := image.NewRGBA(image.Rect(0, 0, w, h))
			xdraw.CatmullRom.Scale(m, m.Rect, img, ib, xdraw.Src, nil)
			img = m
		}
		var err error
		name, err = p.w.Image(img, !op.Pixelated, photo)
		if err != nil {
			p.err = err
			return
		}
		if key.img != nil {
			p.images[key] = name
		}
	}
	fmt.Fprintf(&b.b, "q %s 0 0 %s %s %s cm %s Do Q\n", num(r.W), num(-r.H), num(r.X), num(r.Bottom()), name)
}

// text draws the glyphs of a run of text.
func (p *painter) text(b *builder, op engine.Op) {
	f, ok := op.Font.(*raster.Font)
	if !ok {
		return
	}
	stroke := op.Width > 0 && op.Stroke.A > 0
	if op.Color.A == 0 && !stroke {
		return
	}
	turned := op.Rot%4 != 0 || op.ScaleX > 0
	at := op
	if turned {
		at.X, at.Y, at.Rot, at.ScaleX = 0, 0, 0, 0
	}
	glyphs := f.Glyphs(at)
	if turned && slices.ContainsFunc(glyphs, func(g raster.Glyph) bool { return g.Color }) {
		// Color glyphs turned: the run as an image.
		w := (f.Width(op.Text) + math.Abs(op.Spacing)*float64(len([]rune(op.Text))))
		d := w + 2*(f.Ascent()+f.Descent()+op.Width)
		p.fallback(b, []engine.Op{op}, engine.Rect{X: op.X - d, Y: op.Y - d, W: 2 * d, H: 2 * d}, op.Fixed, "")
		return
	}
	if len(glyphs) == 0 {
		return
	}
	dy := p.dy(op)
	// The glyphs are drawn one after the other, each from where the one
	// before is, so the matrix is moved by the difference.
	draw := func(suffix string) {
		b.b.WriteString("q ")
		if turned {
			fmt.Fprintf(&b.b, "1 0 0 1 %s %s cm ", num(op.X), num(op.Y+dy))
			switch op.Rot % 4 {
			case 1:
				b.b.WriteString("0 1 -1 0 0 0 cm ")
			case 2:
				b.b.WriteString("-1 0 0 -1 0 0 cm ")
			case 3:
				b.b.WriteString("0 -1 1 0 0 0 cm ")
			}
			if op.ScaleX > 0 {
				fmt.Fprintf(&b.b, "%s 0 0 1 0 0 cm ", pdf.Num3(op.ScaleX))
			}
		} else if dy != 0 {
			fmt.Fprintf(&b.b, "1 0 0 1 0 %s cm ", num(dy))
		}
		if suffix == "" {
			p.colorState(b, op.Color, false)
		} else {
			p.colorState(b, op.Stroke, true)
			fmt.Fprintf(&b.b, "%s w 1 j ", num(op.Width))
		}
		var x, y float64
		for _, g := range glyphs {
			if g.Color {
				continue
			}
			name := p.glyph(g, suffix)
			if name == "" {
				continue
			}
			fmt.Fprintf(&b.b, "1 0 0 1 %s %s cm %s Do\n", num(g.X-x), num(g.Y-y), name)
			x, y = g.X, g.Y
		}
		b.b.WriteString("Q\n")
	}
	if op.Color.A > 0 {
		draw("")
	}
	if stroke {
		draw("s")
	}
	for _, g := range glyphs {
		if g.Color {
			p.colorGlyph(b, op, f, g)
		}
	}
}

// colorGlyph draws a glyph in color as an image, the same image for the
// same characters in the same font and color.
func (p *painter) colorGlyph(b *builder, op engine.Op, f *raster.Font, g raster.Glyph) {
	key := fmt.Sprintf("%p/%s/%v/%v", f, g.Text, op.Color, op.Mono)
	c, ok := p.colors[key]
	if !ok {
		// Drawn with its origin at a whole pixel, as the only text.
		pad := math.Ceil(f.Ascent() + f.Descent())
		w := math.Ceil(f.Width(g.Text)) + 2*pad
		one := op
		one.Text, one.X, one.Y, one.Spacing, one.RTL, one.Fixed = g.Text, pad, pad+math.Ceil(f.Ascent()), 0, false, false
		one.Ctx, one.Width = engine.Context{}, 0
		area := image.Rect(0, 0, int(w), int(2*pad+math.Ceil(f.Ascent())))
		img := raster.PaintArea([]engine.Op{one}, area, 0, 0)
		if !transparent(img) {
			name, err := p.w.Image(img, true, false)
			if err != nil {
				p.err = err
				return
			}
			c = colorImage{name, one.X, one.Y, area.Dx(), area.Dy()}
		}
		p.colors[key] = c
	}
	if c.name == "" {
		return
	}
	x, y := g.X-c.x, g.Y+p.dy(op)-c.y
	fmt.Fprintf(&b.b, "q %d 0 0 %d %s %s cm %s Do Q\n", c.w, -c.h, num(x), num(y+float64(c.h)), c.name)
}

// colorImage is the image of a color glyph, with where its origin is.
type colorImage struct {
	name string
	x, y float64
	w, h int
}

// colorState sets the color to fill or to stroke with, and its opacity,
// inside a q.
func (p *painter) colorState(b *builder, c css.Color, stroke bool) {
	if c.A < 255 {
		fmt.Fprintf(&b.b, "%s gs ", p.w.State(float64(c.A)/255, float64(c.A)/255, ""))
	}
	op := "rg"
	if stroke {
		op = "RG"
	}
	fmt.Fprintf(&b.b, "%s %s %s %s ", pdf.Num3(float64(c.R)/255), pdf.Num3(float64(c.G)/255), pdf.Num3(float64(c.B)/255), op)
}

// glyph returns the name of the form of a glyph, filled or, with suffix
// "s", stroked.
func (p *painter) glyph(g raster.Glyph, suffix string) string {
	key := g.Key + suffix
	if name, ok := p.glyphs[key]; ok {
		return name
	}
	var c bytes.Buffer
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	// A glyph that is emboldened is drawn again, a little further to
	// the right each time, up to Bold.
	shifts := []float64{0}
	if g.Bold > 0 {
		n := int(math.Ceil(g.Bold * 2))
		for i := 1; i <= n; i++ {
			shifts = append(shifts, g.Bold*float64(i)/float64(n))
		}
	}
	for _, dx := range shifts {
		open := false
		var cx, cy float64 // the current point
		for _, s := range g.Path {
			n := map[byte]int{'M': 1, 'L': 1, 'Q': 2, 'C': 3}[s.Op]
			for i := range n {
				x0, x1 = min(x0, s.P[2*i]+dx), max(x1, s.P[2*i]+dx)
				y0, y1 = min(y0, s.P[2*i+1]), max(y1, s.P[2*i+1])
			}
			switch s.Op {
			case 'M':
				if open {
					c.WriteString("h ")
				}
				fmt.Fprintf(&c, "%s %s m ", num(s.P[0]+dx), num(s.P[1]))
				open = true
			case 'L':
				fmt.Fprintf(&c, "%s %s l ", num(s.P[0]+dx), num(s.P[1]))
			case 'Q':
				// As the cubic curve that is the same, which PDF has.
				qx, qy, ex, ey := s.P[0], s.P[1], s.P[2], s.P[3]
				fmt.Fprintf(&c, "%s %s %s %s %s %s c ",
					num(cx+2*(qx-cx)/3+dx), num(cy+2*(qy-cy)/3), num(ex+2*(qx-ex)/3+dx), num(ey+2*(qy-ey)/3), num(ex+dx), num(ey))
			case 'C':
				fmt.Fprintf(&c, "%s %s %s %s %s %s c ", num(s.P[0]+dx), num(s.P[1]), num(s.P[2]+dx), num(s.P[3]), num(s.P[4]+dx), num(s.P[5]))
			}
			if n > 0 {
				cx, cy = s.P[2*n-2], s.P[2*n-1]
			}
		}
		if open {
			c.WriteString("h\n")
		}
	}
	if c.Len() == 0 {
		p.glyphs[key] = ""
		return ""
	}
	if suffix == "s" {
		c.WriteString("S\n")
	} else {
		c.WriteString("f\n")
	}
	pad := 1.0
	if suffix == "s" {
		pad = 50 // room for the stroke, which is as wide as the state says
	}
	name, err := p.w.Form(c.Bytes(), [4]float64{x0 - pad, y0 - pad, x1 + pad, y1 + pad}, false, false)
	if err != nil {
		p.err = err
		return ""
	}
	p.glyphs[key] = name
	return name
}

// layer draws the operations of the layer that starts at i and ends at
// end: as a transparency group when PDF can, else as an image.
func (p *painter) layer(b *builder, i, end int) {
	op := p.ops[i]
	blend, blendOK := pdfBlend(op.Text)
	simple := op.Radius <= 0 && len(op.Filters) == 0 && op.Mask == nil && len(op.Backdrop) == 0 && blendOK
	if !simple {
		r := op.R
		if op.Radius <= 0 {
			r = p.bounds(i, end)
		}
		if op.Mask != nil && len(op.Filters) == 0 {
			if mb, ok := op.Mask.Bounds(); ok {
				r = r.Intersect(mb)
			}
		}
		if m := float64(engine.FilterMargin(op.Filters)); m > 0 {
			r = engine.Rect{X: r.X - m, Y: r.Y - m, W: r.W + 2*m, H: r.H + 2*m}
		}
		p.fallback(b, p.ops[i:min(end+1, len(p.ops))], r, op.Fixed, blend)
		return
	}
	inner := &builder{}
	p.run(inner, i+1, end)
	inner.close()
	if inner.b.Len() == 0 {
		return
	}
	name, err := p.w.Form(inner.b.Bytes(), [4]float64{-1e5, -1e5, 1e5, 1e5}, true, op.Isolate || blend != "")
	if err != nil {
		p.err = err
		return
	}
	a := max(0, min(1, op.Width))
	fmt.Fprintf(&b.b, "q %s gs %s Do Q\n", p.w.State(a, a, blend), name)
}

// bounds returns the rectangle, on the layout, around what the
// operations from i to j draw.
func (p *painter) bounds(i, j int) engine.Rect {
	var r engine.Rect
	first := true
	for _, op := range p.ops[i:min(j, len(p.ops))] {
		var o engine.Rect
		switch op.Kind {
		case engine.OpText:
			f := op.Font
			if f == nil {
				continue
			}
			w := f.Width(op.Text) + math.Abs(op.Spacing)*float64(len([]rune(op.Text)))
			pad := f.Ascent() + f.Descent() + op.Width
			o = engine.Rect{X: op.X - pad, Y: op.Y - f.Ascent() - pad, W: w + 2*pad, H: f.Ascent() + f.Descent() + 2*pad}
		case engine.OpPoly:
			x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
			for _, pts := range append([][]engine.Point{op.Pts}, op.More...) {
				for _, pt := range pts {
					x0, y0, x1, y1 = min(x0, pt.X), min(y0, pt.Y), max(x1, pt.X), max(y1, pt.Y)
				}
			}
			if x1 < x0 {
				continue
			}
			o = engine.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
		case engine.OpFill, engine.OpImage, engine.OpEllipse, engine.OpStroke:
			o = op.R
		default:
			continue
		}
		if op.Fixed != p.ops[i].Fixed {
			// In the other coordinates: as far as the page goes.
			o = engine.Rect{X: 0, Y: 0, W: p.vw, H: p.page.H}
		}
		if first {
			r, first = o, false
		} else {
			r = r.Union(o)
		}
	}
	return r
}

// fallback draws ops into an image of the rectangle r of the layout (of
// the viewport when fixed), as far as it is on the page, and puts that on
// the page with the blend mode blend.
func (p *painter) fallback(b *builder, ops []engine.Op, r engine.Rect, fixed bool, blend string) {
	// The part of the page that shows, in the coordinates of r.
	view := engine.Rect{X: 0, Y: p.y0, W: p.vw, H: p.y1 - p.y0}
	if fixed {
		view.Y = 0
	}
	r = r.Intersect(view)
	area := image.Rect(int(math.Floor(r.X)), int(math.Floor(r.Y)), int(math.Ceil(r.Right())), int(math.Ceil(r.Bottom())))
	if area.Empty() {
		return
	}
	vy := p.y0
	if fixed {
		// The area is in the viewport, which PaintArea takes as the
		// page, its top at 0.
		vy = 0
	}
	img := raster.PaintArea(ops, area, 0, vy)
	if transparent(img) {
		return
	}
	name, err := p.w.Image(img, true, false)
	if err != nil {
		p.err = err
		return
	}
	y := float64(area.Min.Y)
	if !fixed {
		y -= p.y0
	}
	b.b.WriteString("q ")
	if blend != "" {
		fmt.Fprintf(&b.b, "%s gs ", p.w.State(1, 1, blend))
	}
	fmt.Fprintf(&b.b, "%d 0 0 %d %d %s cm %s Do Q\n", area.Dx(), -area.Dy(), area.Min.X, num(y+float64(area.Dy())), name)
}

func transparent(img *image.RGBA) bool {
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 {
			return false
		}
	}
	return true
}

// pdfBlend returns the name of a CSS blend mode in PDF, "" for normal,
// and false for one that PDF does not have.
func pdfBlend(mode string) (string, bool) {
	switch mode {
	case "", "normal":
		return "", true
	case "multiply", "screen", "overlay", "darken", "lighten", "difference", "exclusion", "hue", "saturation", "color", "luminosity":
		return strings.ToUpper(mode[:1]) + mode[1:], true
	case "color-dodge":
		return "ColorDodge", true
	case "color-burn":
		return "ColorBurn", true
	case "hard-light":
		return "HardLight", true
	case "soft-light":
		return "SoftLight", true
	}
	return "", false
}
