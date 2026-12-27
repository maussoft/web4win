package script

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/net/html"
)

// The 2D context of a <canvas>: the prelude keeps its state and makes
// paths of points, already transformed; Go fills them, and draws images,
// on the pixels of the canvas. The document gets a copy of them when the
// scripts are done, see publishCanvases.

// canvas is the pixels of a <canvas> element.
type canvas struct {
	img   *image.RGBA
	dirty bool // drawn on since the document got it
	// tainted: an image of another origin was drawn on it, without CORS,
	// so scripts may not read its pixels (it is not origin-clean)
	tainted bool
	// The clip masks of the context by their ids, see stateOf.
	clips map[int][]float32
}

// canvasOf returns the pixels of n, of the size its attributes give;
// another size clears them.
func (p *Page) canvasOf(n *html.Node) *canvas {
	w, h := canvasSize(n)
	c := p.canvases[n]
	if c == nil {
		if p.canvases == nil {
			p.canvases = map[*html.Node]*canvas{}
		}
		c = &canvas{}
		p.canvases[n] = c
	}
	if c.img == nil || c.img.Bounds().Dx() != w || c.img.Bounds().Dy() != h {
		c.img = image.NewRGBA(image.Rect(0, 0, w, h))
		c.dirty = true
		c.clips = nil
	}
	return c
}

// canvasSize is the size of the pixels of a canvas: its width and height
// attributes, 300 by 150 when they are missing or wrong.
func canvasSize(n *html.Node) (w, h int) {
	w, h = 300, 150
	if v, err := strconv.Atoi(strings.TrimSpace(attrVal(n, "width"))); err == nil && v >= 0 {
		w = min(v, 16384)
	}
	if v, err := strconv.Atoi(strings.TrimSpace(attrVal(n, "height"))); err == nil && v >= 0 {
		h = min(v, 16384)
	}
	return w, h
}

// drawn marks c changed, for the document to show.
func (p *Page) drawn(n *html.Node, c *canvas) {
	c.dirty = true
	p.canvasDirty = true
}

// publishCanvases hands the document what changed on its canvases. The
// host shows those it can without laying out the page again; for the
// others the tree is marked changed.
func (p *Page) publishCanvases() {
	if !p.canvasDirty && !p.dirty {
		return
	}
	p.canvasDirty = false
	ch, _ := p.host.(CanvasHost)
	for n, c := range p.canvases {
		if !c.dirty || !p.inDocument(n) {
			continue
		}
		c.dirty = false
		// A copy, so that the caches of the painters see a new image.
		cp := cloneRGBA(c.img)
		if ch != nil && !p.dirty && ch.Drawn(n, cp) {
			continue
		}
		p.doc.SetCanvas(n, cp)
		p.changed()
	}
}

func (p *Page) installCanvas(n *goja.Object) {
	vm := p.vm
	must := func(c goja.FunctionCall, i int) *html.Node {
		x := node(c.Argument(i))
		if x == nil {
			panic(vm.NewTypeError("not a node"))
		}
		return x
	}
	num := func(c goja.FunctionCall, i int) float64 { return c.Argument(i).ToFloat() }
	n.Set("canvasSize", func(c goja.FunctionCall) goja.Value {
		w, h := canvasSize(must(c, 0))
		return vm.NewArray(w, h)
	})
	n.Set("canvasReset", func(c goja.FunctionCall) goja.Value {
		el := must(c, 0)
		if cv := p.canvases[el]; cv != nil {
			cv.img = nil
			p.drawn(el, p.canvasOf(el))
		}
		return goja.Undefined()
	})
	n.Set("canvasImageSize", func(c goja.FunctionCall) goja.Value {
		img := p.imageOf(must(c, 0))
		if img == nil {
			return goja.Null()
		}
		return vm.NewArray(img.Bounds().Dx(), img.Bounds().Dy())
	})
	n.Set("canvasColor", func(c goja.FunctionCall) goja.Value {
		col, _, ok := css.ParseColor(c.Argument(0).String())
		if !ok {
			return goja.Null()
		}
		return vm.NewArray(col.R, col.G, col.B, col.A)
	})
	// canvasPaint paints subpaths, arrays of x, y pairs on the canvas,
	// with the nonzero or the even-odd rule, with a paint and the state
	// of the context, see paintOf and stateOf.
	n.Set("canvasPaint", func(c goja.FunctionCall) goja.Value {
		el := must(c, 0)
		cv := p.canvasOf(el)
		src := p.paintOf(c.Argument(3))
		if src == nil {
			return goja.Undefined()
		}
		st := p.stateOf(cv, c.Argument(4))
		r, cov := coverage(subpaths(c.Argument(1)), c.Argument(2).ToBoolean(), cv.img.Bounds())
		if cov == nil && boundedOps[st.op] {
			return goja.Undefined()
		}
		if n := paintNode(c.Argument(3)); n != nil && !p.originClean(n) {
			cv.tainted = true
		}
		if pix, ok := src.(*pixels); ok && pix.img == cv.img {
			// The canvas draws itself.
			pix.img = cloneRGBA(cv.img)
		}
		paintShape(cv.img, r, cov, src, st)
		p.drawn(el, cv)
		return goja.Undefined()
	})
	// canvasGet returns the pixels of a rectangle, not premultiplied, as
	// an ArrayBuffer.
	n.Set("canvasGet", func(c goja.FunctionCall) goja.Value {
		cv := p.canvasOf(must(c, 0))
		if cv.tainted {
			panic(domError(vm, "SecurityError", "the canvas has an image of another origin"))
		}
		x, y, w, h := int(num(c, 1)), int(num(c, 2)), int(num(c, 3)), int(num(c, 4))
		if w <= 0 || h <= 0 || w*h > 1<<26 {
			panic(domError(vm, "IndexSizeError", "the rectangle is empty or too big"))
		}
		out := make([]byte, 4*w*h)
		for j := range h {
			for i := range w {
				if !(image.Point{x + i, y + j}).In(cv.img.Bounds()) {
					continue
				}
				nc := color.NRGBAModel.Convert(cv.img.RGBAAt(x+i, y+j)).(color.NRGBA)
				o := 4 * (j*w + i)
				out[o], out[o+1], out[o+2], out[o+3] = nc.R, nc.G, nc.B, nc.A
			}
		}
		return vm.ToValue(vm.NewArrayBuffer(out))
	})
	// canvasPut puts pixels, not premultiplied, of w by h at x, y.
	n.Set("canvasPut", func(c goja.FunctionCall) goja.Value {
		el := must(c, 0)
		cv := p.canvasOf(el)
		ab, ok := c.Argument(1).Export().(goja.ArrayBuffer)
		if !ok {
			panic(vm.NewTypeError("putImageData takes an ImageData"))
		}
		data := ab.Bytes()
		w, h, x, y := int(num(c, 2)), int(num(c, 3)), int(num(c, 4)), int(num(c, 5))
		for j := range h {
			for i := range w {
				o := 4 * (j*w + i)
				if o+3 >= len(data) || !(image.Point{x + i, y + j}).In(cv.img.Bounds()) {
					continue
				}
				cv.img.Set(x+i, y+j, color.NRGBA{data[o], data[o+1], data[o+2], data[o+3]})
			}
		}
		p.drawn(el, cv)
		return goja.Undefined()
	})
	n.Set("canvasFontValid", func(c goja.FunctionCall) goja.Value {
		return vm.ToValue(engine.CanvasFontValid(c.Argument(0).String()))
	})
	// canvasText returns the outlines of text in a font, as path data,
	// its advance, the ascent and descent of the font and its size, or
	// null without fonts.
	n.Set("canvasText", func(c goja.FunctionCall) goja.Value {
		var fonts engine.FontSource
		if fh, ok := p.host.(FontHost); ok {
			fonts = fh.Fonts()
		}
		t, ok := p.doc.CanvasText(must(c, 0), c.Argument(1).String(), c.Argument(2).String(), fonts)
		if !ok {
			return goja.Null()
		}
		return vm.NewArray(t.Path, t.Width, t.Ascent, t.Descent, t.Size)
	})
	n.Set("canvasURL", func(c goja.FunctionCall) goja.Value {
		cv := p.canvasOf(must(c, 0))
		if cv.tainted {
			panic(domError(vm, "SecurityError", "the canvas has an image of another origin"))
		}
		if cv.img.Bounds().Empty() {
			return vm.ToValue("data:,")
		}
		var b bytes.Buffer
		typ := strings.ToLower(c.Argument(1).String())
		if typ == "image/jpeg" {
			q := 92
			if v := c.Argument(2); !goja.IsUndefined(v) {
				if f := v.ToFloat(); f >= 0 && f <= 1 {
					q = int(f * 100)
				}
			}
			jpeg.Encode(&b, cv.img, &jpeg.Options{Quality: q})
		} else {
			typ = "image/png"
			png.Encode(&b, cv.img)
		}
		return vm.ToValue("data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(b.Bytes()))
	})
}

// stateOf reads the state of the context that painting takes: its
// alpha, composite operation, shadow as r, g, b, a, blur, x and y, and its
// clip, an id and the paths that make it, by which the mask is kept.
func (p *Page) stateOf(cv *canvas, v goja.Value) *paintState {
	st := &paintState{alpha: 1, op: "source-over"}
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return st
	}
	o := v.ToObject(p.vm)
	if a := o.Get("alpha"); a != nil && !goja.IsUndefined(a) {
		st.alpha = max(0, min(1, a.ToFloat()))
	}
	if op := o.Get("op"); op != nil && compositeOps[op.String()] {
		st.op = op.String()
	}
	if sh := numbers(o.Get("shadow")); len(sh) == 7 {
		b := func(f float64) uint8 { return uint8(max(0, min(255, math.Round(f)))) }
		st.shadow = premul(color.NRGBA{b(sh[0]), b(sh[1]), b(sh[2]), b(sh[3])})
		st.blur, st.offX, st.offY = max(0, sh[4]), sh[5], sh[6]
	}
	if cl := o.Get("clip"); cl != nil && !goja.IsUndefined(cl) && !goja.IsNull(cl) {
		co := cl.ToObject(p.vm)
		id := int(co.Get("id").ToInteger())
		mask, ok := cv.clips[id]
		if !ok {
			mask = clipMask(cv.img.Bounds(), co.Get("paths"))
			if cv.clips == nil || len(cv.clips) >= 8 {
				cv.clips = map[int][]float32{}
			}
			cv.clips[id] = mask
		}
		st.clip = mask
	}
	return st
}

// clipMask makes the mask over b of the paths of a clip, each an object
// of subpaths and whether they take the even-odd rule.
func clipMask(b image.Rectangle, paths goja.Value) []float32 {
	mask := make([]float32, b.Dx()*b.Dy())
	for i := range mask {
		mask[i] = 1
	}
	list, _ := paths.Export().([]any)
	for _, x := range list {
		po, _ := x.(map[string]any)
		subs := [][]float64{}
		if ss, ok := po["subs"].([]any); ok {
			for _, s := range ss {
				subs = append(subs, floats(s))
			}
		}
		eo, _ := po["eo"].(bool)
		r, cov := coverage(subs, eo, b)
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				i := (y-b.Min.Y)*b.Dx() + x - b.Min.X
				if (image.Point{x, y}).In(r) {
					mask[i] *= cov[(y-r.Min.Y)*r.Dx()+x-r.Min.X]
				} else {
					mask[i] = 0
				}
			}
		}
	}
	return mask
}

func cloneRGBA(img *image.RGBA) *image.RGBA {
	cp := image.NewRGBA(img.Bounds())
	copy(cp.Pix, img.Pix)
	return cp
}

// imageOf returns the pixels of an <img> or <canvas>, or nil.
func (p *Page) imageOf(n *html.Node) image.Image {
	if n.Type != html.ElementNode {
		return nil
	}
	switch n.Data {
	case "canvas":
		return p.canvasOf(n).img
	case "img", "image":
		src := attrVal(n, "src")
		if src == "" {
			src = attrVal(n, "href")
		}
		if src == "" {
			return nil
		}
		return p.doc.Images[engine.WithCORS(p.doc.Resolve(src), crossOrigin(n))]
	}
	return nil
}

// crossOrigin returns the CORS settings of the crossorigin attribute of
// an element.
func crossOrigin(n *html.Node) string {
	for _, a := range n.Attr {
		if a.Key == "crossorigin" && a.Namespace == "" {
			return engine.CORSSetting(a.Val, true)
		}
	}
	return ""
}

// originClean tells whether the pixels of an <img> or <canvas> may be read
// by the scripts of the page: a canvas that is not tainted, an image of
// the origin of the page, a data: URL or an image loaded with CORS.
func (p *Page) originClean(n *html.Node) bool {
	switch n.Data {
	case "canvas":
		cv := p.canvases[n]
		return cv == nil || !cv.tainted
	case "img", "image":
		src := attrVal(n, "src")
		if src == "" {
			src = attrVal(n, "href")
		}
		u := p.doc.Resolve(src)
		return crossOrigin(n) != "" || strings.HasPrefix(strings.ToLower(u), "data:") || origin(u) == origin(p.doc.URL) && origin(u) != "null" || strings.HasPrefix(u, "file:") && strings.HasPrefix(p.doc.URL, "file:")
	}
	return true
}

// paintNode returns the element of a pattern or image paint, or nil.
func paintNode(v goja.Value) *html.Node {
	o, ok := v.(*goja.Object)
	if !ok {
		return nil
	}
	k := o.Get("kind")
	if k == nil {
		return nil
	}
	switch k.String() {
	case "pattern", "image":
		return node(o.Get("node"))
	}
	return nil
}

// rgba makes a colour of [r, g, b, a] in 0-255.
func rgba(v goja.Value) color.NRGBA {
	c := numbers(v)
	if len(c) != 4 {
		return color.NRGBA{}
	}
	b := func(f float64) uint8 { return uint8(max(0, min(255, math.Round(f)))) }
	return color.NRGBA{b(c[0]), b(c[1]), b(c[2]), b(c[3])}
}

// numbers returns the numbers of an array of JavaScript.
func numbers(v goja.Value) []float64 {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	return floats(v.Export())
}

func floats(v any) []float64 {
	var out []float64
	switch a := v.(type) {
	case []any:
		for _, x := range a {
			switch f := x.(type) {
			case float64:
				out = append(out, f)
			case int64:
				out = append(out, float64(f))
			default:
				out = append(out, math.NaN())
			}
		}
	case []float64:
		out = a
	}
	return out
}

// subpaths returns the subpaths of an array of arrays of numbers.
func subpaths(v goja.Value) [][]float64 {
	a, _ := v.Export().([]any)
	var out [][]float64
	for _, x := range a {
		if sub := floats(x); len(sub) > 0 {
			out = append(out, sub)
		}
	}
	return out
}
