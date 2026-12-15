package engine

import (
	"math"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Render lays out the document for a viewport of vw x vh device pixels,
// with scale device pixels per CSS pixel, and returns the page to paint.
func (d *Document) Render(fonts FontSource, vw, vh, scale float64) *Page {
	if scale <= 0 {
		scale = 1
	}
	d.cascade(fonts, vw, vh, scale)
	d.fonts = fonts
	d.wanted = map[string]bool{}
	page := &Page{Doc: d, anchors: map[string]float64{}, Background: css.Color{R: 255, G: 255, B: 255, A: 255}}
	var htmlEl *html.Node
	for c := d.Root.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			htmlEl = c
			break
		}
	}
	if htmlEl == nil {
		page.W, page.H = vw, vh
		return page
	}
	bd := &builder{d: d, styles: d.styles}
	root := rootStyle(vw, vh, scale)
	bd.buildCounting(htmlEl, root)
	boxes := bd.build(htmlEl, root)
	if len(boxes) == 0 {
		// A root without a box still gives the canvas its background.
		if ns := d.styles[htmlEl]; ns != nil && !ns.st.BgColor.IsZero() {
			page.Background = ns.st.BgColor.Over(page.Background)
		}
		page.W, page.H = vw, vh
		return page
	}
	rb := boxes[0]
	if rb.kind == kInline || rb.kind == kText {
		rb = bd.anonBlock(nil, boxes)
		rb.st = root
	}
	l := &layouter{doc: d, fonts: fonts, fcache: map[string]Font{}, vw: vw, vh: vh, pvw: vw, pvh: vh, scale: scale, root: rb, quirks: d.Quirks()}
	// The page is laid out in the writing mode of the root, see
	// writing.go: vw and vh are the size of the viewport in it.
	d.propagateBody(rb)
	pk := wmOf(rb.st)
	l.pk = pk
	l.setFrames(rb, pk)
	if swapsAxes(pk.linear()) {
		l.vw, l.vh = vh, vw
	}
	pageMap := fitMap(pk.linear(), l.vw, l.vh)
	vw, vh = l.vw, l.vh
	mc := margins{}
	rb.floatList = &floats{}
	if rb.st.Position == "absolute" || rb.st.Position == "fixed" {
		// A positioned root is placed in the initial containing block.
		rb.placed = true
		l.layoutAbsolute(rb)
	} else if rb.isFloat() {
		// A floated root shrinks to fit at its side of the viewport.
		l.layoutAtomic(rb, vw, vh)
		mb := rb.marginBox()
		if rb.st.Float == "right" {
			shift(rb, vw-mb.W-mb.X, -mb.Y)
		} else {
			shift(rb, -mb.X, -mb.Y)
		}
	} else {
		l.layoutBlockLevel(rb, 0, 0, vw, vh, &mc, rb.floatList)
	}
	for i := 0; i < len(l.abs) && i < 100000; i++ {
		b := l.abs[i]
		if b.placed {
			continue
		}
		b.placed = true
		l.layoutAbsolute(b)
		absInColumns(b)
		tfAbs(b)
	}
	scr := l.scrollBoxes(rb, pageMap)
	l.stickyOffsets(rb)
	if dx, dy := frameTranslation(rb); dx != 0 || dy != 0 {
		shift(rb, dx, dy)
	}
	translations(rb)
	vw, vh = l.pvw, l.pvh
	l.vw, l.vh = vw, vh
	l.toPhysical(rb, pageMap)
	for _, b := range bd.motion {
		l.setMotionCB(b)
	}
	if d.containerSizes(rb) && d.cqPass < maxContainerPasses {
		// The query containers have other sizes than the styles took.
		d.restyleContainers()
		d.cqPass++
		defer func() { d.cqPass-- }()
		return d.Render(fonts, vw, vh, scale)
	}
	if d.layoutStates && !d.rerender && d.updateCanScroll(rb, bd.sinks) {
		// The scroll buttons are enabled or disabled by the layout.
		d.styles, d.rerender = nil, true
		defer func() { d.rerender = false }()
		return d.Render(fonts, vw, vh, scale)
	}
	// The canvas takes the background of the root; a root without one
	// takes that of the body, which then has none.
	// Neither may have containment.
	if rb.st.BgColor.IsZero() && !rb.st.Bg.hasImage() && !rb.st.contained() {
		for _, k := range rb.kids {
			if k.node != nil && k.node.DataAtom == atom.Body && !k.st.contained() {
				rs, bs := *rb.st, *k.st
				rs.BgColor, rs.Bg = bs.BgColor, bs.Bg
				bs.BgColor, bs.Bg = css.Color{}, Backgrounds{}
				rb.st, k.st = &rs, &bs
				break
			}
		}
	}
	bg := rb.st.BgColor
	// A clip path or mask of the root applies to its background, which
	// is then painted with it, on a white canvas.
	// So is one in a group that filters it, fades it or blends with it.
	rootGroup := rb.st.Filtered || rb.st.Opacity < 1 || blendsIn(rb)
	if !bg.IsZero() && rb.st.ClipPath == nil && !rb.st.Mask && !rootGroup {
		page.Background = bg.Over(css.Color{R: 255, G: 255, B: 255, A: 255})
		page.canvas = bg
	}
	page.plain = isIdentity(pageMap) && plainLayout(rb)
	page.setScrollers(scr)
	d.paintPage(l, rb, page, rootGroup)
	return page
}

// paintPage paints the boxes under rb, laid out by l, on page.
func (d *Document) paintPage(l *layouter, rb *Box, page *Page, rootGroup bool) {
	p := &painter{l: l, page: page, linkOf: linkTargets(d), rootGroup: rootGroup}
	p.ops = &page.Ops
	p.stackingContext(rb)
	page.W = math.Ceil(max(l.vw, p.extX))
	page.H = math.Ceil(max(l.vh, p.extY, rb.marginBox().Bottom()))
	page.boxes = rb
	page.l, page.rootGroup = l, rootGroup
}
