package script

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
	"golang.org/x/image/vector"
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
	p.changedNode(n)
}

// publishCanvases hands the document what changed on its canvases.
func (p *Page) publishCanvases() {
	for n, c := range p.canvases {
		if !c.dirty || !p.inDocument(n) {
			continue
		}
		c.dirty = false
		// A copy, so that the caches of the painters see a new image.
		cp := image.NewRGBA(c.img.Bounds())
		copy(cp.Pix, c.img.Pix)
		p.doc.SetCanvas(n, cp)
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
	// canvasFill fills subpaths, arrays of x, y pairs, with a colour of
	// r, g, b, a in 0-255.
	n.Set("canvasFill", func(c goja.FunctionCall) goja.Value {
		el := must(c, 0)
		cv := p.canvasOf(el)
		col := rgba(c.Argument(2))
		if col.A == 0 {
			return goja.Undefined()
		}
		b := cv.img.Bounds()
		r := vector.NewRasterizer(b.Dx(), b.Dy())
		some := false
		for _, sub := range subpaths(c.Argument(1)) {
			if len(sub) < 6 || slices.ContainsFunc(sub, func(f float64) bool { return math.IsNaN(f) || math.IsInf(f, 0) }) {
				continue
			}
			r.MoveTo(clampF(sub[0]), clampF(sub[1]))
			for i := 2; i+1 < len(sub); i += 2 {
				r.LineTo(clampF(sub[i]), clampF(sub[i+1]))
			}
			r.ClosePath()
			some = true
		}
		if some {
			r.Draw(cv.img, b, image.NewUniform(col), image.Point{})
			p.drawn(el, cv)
		}
		return goja.Undefined()
	})
	n.Set("canvasClear", func(c goja.FunctionCall) goja.Value {
		el := must(c, 0)
		cv := p.canvasOf(el)
		x0, y0 := int(math.Floor(num(c, 1))), int(math.Floor(num(c, 2)))
		x1, y1 := int(math.Ceil(num(c, 1)+num(c, 3))), int(math.Ceil(num(c, 2)+num(c, 4)))
		r := image.Rect(x0, y0, x1, y1).Intersect(cv.img.Bounds())
		draw.Draw(cv.img, r, image.Transparent, image.Point{}, draw.Src)
		p.drawn(el, cv)
		return goja.Undefined()
	})
	// canvasImage draws the rectangle sx, sy, sw, sh of an image or canvas
	// with the matrix m, which maps it to the canvas, and an alpha.
	n.Set("canvasImage", func(c goja.FunctionCall) goja.Value {
		el := must(c, 0)
		src := p.imageOf(must(c, 1))
		if src == nil {
			return goja.Undefined()
		}
		cv := p.canvasOf(el)
		m := numbers(c.Argument(6))
		if len(m) != 6 {
			return goja.Undefined()
		}
		sb := src.Bounds()
		sr := image.Rect(int(math.Floor(num(c, 2))), int(math.Floor(num(c, 3))), int(math.Ceil(num(c, 2)+num(c, 4))), int(math.Ceil(num(c, 3)+num(c, 5)))).Add(sb.Min).Intersect(sb)
		if sr.Empty() {
			return goja.Undefined()
		}
		// m maps the points of the image from sb.Min.
		s2d := f64.Aff3{m[0], m[2], m[4] - m[0]*float64(sb.Min.X) - m[2]*float64(sb.Min.Y), m[1], m[3], m[5] - m[1]*float64(sb.Min.X) - m[3]*float64(sb.Min.Y)}
		var opts *draw.Options
		if a := num(c, 7); a < 1 {
			opts = &draw.Options{SrcMask: image.NewUniform(color.Alpha16{A: uint16(max(a, 0) * 0xffff)})}
		}
		draw.BiLinear.Transform(cv.img, s2d, src, sr, draw.Over, opts)
		p.drawn(el, cv)
		return goja.Undefined()
	})
	// canvasGet returns the pixels of a rectangle, not premultiplied, as
	// an ArrayBuffer.
	n.Set("canvasGet", func(c goja.FunctionCall) goja.Value {
		cv := p.canvasOf(must(c, 0))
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
	n.Set("canvasURL", func(c goja.FunctionCall) goja.Value {
		cv := p.canvasOf(must(c, 0))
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
		return p.doc.Images[p.doc.Resolve(src)]
	}
	return nil
}

func clampF(v float64) float32 {
	return float32(max(-1e6, min(1e6, v)))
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
