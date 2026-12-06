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
	d.cascade(vw, vh, scale)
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
	boxes := bd.build(htmlEl, root)
	if len(boxes) == 0 {
		page.W, page.H = vw, vh
		return page
	}
	rb := boxes[0]
	if rb.kind == kInline || rb.kind == kText {
		rb = bd.anonBlock(nil, boxes)
		rb.st = root
	}
	l := &layouter{doc: d, fonts: fonts, fcache: map[string]Font{}, vw: vw, vh: vh, scale: scale, root: rb}
	mc := margins{}
	rb.floatList = &floats{}
	l.layoutBlockLevel(rb, 0, 0, vw, vh, &mc, rb.floatList)
	for i := 0; i < len(l.abs) && i < 100000; i++ {
		b := l.abs[i]
		if b.placed {
			continue
		}
		b.placed = true
		l.layoutAbsolute(b)
	}
	// The canvas takes the background of the root, or else of the body.
	bg := rb.st.BgColor
	if bg.IsZero() {
		for _, k := range rb.kids {
			if k.node != nil && k.node.DataAtom == atom.Body {
				bg = k.st.BgColor
				break
			}
		}
	}
	if !bg.IsZero() {
		page.Background = bg.Over(css.Color{R: 255, G: 255, B: 255, A: 255})
	}
	p := &painter{l: l, page: page, alpha: 1, linkOf: linkTargets(d)}
	p.ops = &page.Ops
	p.stackingContext(rb)
	page.W = math.Ceil(max(vw, p.extX))
	page.H = math.Ceil(max(vh, p.extY, rb.marginBox().Bottom()))
	page.boxes = rb
	return page
}
