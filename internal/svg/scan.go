package svg

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"reflect"
	"regexp"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// A scanner fills paths in an image by the nonzero or the even-odd rule,
// over the pixels of the extent of each path only: going over all pixels of
// the image, as ScannerGV of rasterx does, takes most of the time for the
// many small paths of the tiles of a pattern.
//
// The coverage is that of golang.org/x/image/vector, see lineTo, but more
// exact, for a shape to look the same wherever it is in an image: vector has
// 32 bit floating point math, and for images of at most 512 pixels fixed
// point math, which can be off by 1/100.
type scanner struct {
	dest    *image.RGBA
	src     image.Image // the paint
	evenOdd bool
	w, h    int
	path    []scanPoint
	// The extent of the path.
	x0, y0, x1, y1 float64

	win    image.Rectangle // the pixels drawn
	buf    []float64       // coverage deltas, rows of the width of win, and 1
	mask   *image.Alpha
	penX   float64
	penY   float64
	firstX float64
	firstY float64
}

// A scanPoint is a point of the path of a scanner, the first of a subpath
// with move.
type scanPoint struct {
	x, y float64
	move bool
}

func newScanner(w, h int, dest *image.RGBA) *scanner {
	s := &scanner{dest: dest, w: w, h: h}
	s.Clear()
	return s
}

// A colorFuncImage is an image of the colours that a function gives.
type colorFuncImage struct {
	image.Uniform
	f rasterx.ColorFunc
}

func (c *colorFuncImage) At(x, y int) color.Color { return c.f(x, y) }

// RGBA64At is At, in place of that of the uniform image, which has no
// colour.
func (c *colorFuncImage) RGBA64At(x, y int) color.RGBA64 {
	r, g, b, a := c.f(x, y).RGBA()
	return color.RGBA64{uint16(r), uint16(g), uint16(b), uint16(a)}
}

// SetColor sets the paint, a color.Color or a rasterx.ColorFunc.
func (s *scanner) SetColor(c any) {
	switch c := c.(type) {
	case rasterx.ColorFunc:
		s.src = &colorFuncImage{f: c}
	case color.Color:
		s.src = image.NewUniform(c)
	}
}

// add adds a point to the path, the first of a subpath with move. It is
// rounded to 1/1024 of a pixel, for the same shape to look the same when it
// comes from other numbers: with a transform or without, for one.
func (s *scanner) add(x, y float64, move bool) {
	x, y = roundPixel(x), roundPixel(y)
	s.x0, s.y0, s.x1, s.y1 = min(s.x0, x), min(s.y0, y), max(s.x1, x), max(s.y1, y)
	s.path = append(s.path, scanPoint{x, y, move})
}

func roundPixel(x float64) float64 { return math.Round(x*1024) / 1024 }

// SetWinding chooses the nonzero (true) or even-odd fill rule for the
// path that follows.
func (s *scanner) SetWinding(nonZero bool) { s.evenOdd = !nonZero }

// Clear starts a new path.
func (s *scanner) Clear() {
	s.x0, s.y0, s.x1, s.y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	s.path = s.path[:0]
}

// close closes the current subpath.
func (s *scanner) close() {
	if s.penX != s.firstX || s.penY != s.firstY {
		s.lineTo(s.firstX, s.firstY)
	}
}

// Draw fills the path. Its subpaths are closed.
func (s *scanner) Draw() {
	if len(s.path) == 0 {
		return
	}
	// A pixel more on each side, for what rounding adds.
	side := func(v float64, n int) int { return int(max(0, min(float64(n), v))) }
	s.win = image.Rect(side(math.Floor(s.x0)-1, s.w), side(math.Floor(s.y0)-1, s.h), side(math.Ceil(s.x1)+1, s.w), side(math.Ceil(s.y1)+1, s.h))
	if s.win.Empty() {
		return
	}
	if n := (s.win.Dx() + 1) * s.win.Dy(); n > cap(s.buf) {
		s.buf = make([]float64, n)
	} else {
		s.buf = s.buf[:n]
		clear(s.buf)
	}
	for i, p := range s.path {
		if !p.move {
			s.lineTo(p.x, p.y)
			continue
		}
		if i > 0 {
			s.close()
		}
		s.firstX, s.firstY = p.x, p.y
		s.penX, s.penY = p.x, p.y
	}
	s.close()
	if s.evenOdd {
		s.drawEvenOdd()
	} else {
		s.drawNonZero()
	}
}

// drawEvenOdd draws the coverage by the even-odd rule.
func (s *scanner) drawEvenOdd() {
	w, h := s.win.Dx(), s.win.Dy()
	if s.mask == nil || cap(s.mask.Pix) < w*h {
		s.mask = image.NewAlpha(image.Rect(0, 0, w, h))
	}
	s.mask.Pix, s.mask.Stride, s.mask.Rect = s.mask.Pix[:w*h], w, image.Rect(0, 0, w, h)
	for y := range h {
		row := s.buf[y*(w+1):]
		m := s.mask.Pix[y*w : y*w+w]
		acc := 0.0
		for x := range m {
			acc += row[x]
			// Even-odd: the winding number taken modulo 2, folded so that
			// a coverage of 1.5 is as much as one of 0.5.
			a := math.Abs(acc)
			a -= 2 * math.Floor(a/2)
			if a > 1 {
				a = 2 - a
			}
			m[x] = uint8(255.99998 * snap(a))
		}
	}
	draw.DrawMask(s.dest, s.win, s.src, s.win.Min, s.mask, image.Point{}, draw.Over)
}

// drawNonZero draws the coverage by the nonzero rule. It is in 256 steps, as
// the alpha of a layer is, and the colours are rounded, as those of a layer
// drawn: a shape then looks the same drawn through a layer.
func (s *scanner) drawNonZero() {
	w := s.win.Dx()
	uniform, _ := s.src.(*image.Uniform)
	var sr, sg, sb, sa uint32
	if uniform != nil {
		sr, sg, sb, sa = uniform.RGBA()
	}
	for y := s.win.Min.Y; y < s.win.Max.Y; y++ {
		i := (y - s.win.Min.Y) * (w + 1)
		row := s.buf[i : i+w]
		acc := 0.0
		for x, v := range row {
			acc += v
			a := acc
			if a < 0 {
				a = -a
			}
			if a > 1 {
				a = 1
			}
			ma := uint32(255.99998*snap(a)) * 0x101
			if ma == 0 {
				continue
			}
			px := s.win.Min.X + x
			if uniform == nil {
				sr, sg, sb, sa = s.src.At(px, y).RGBA()
			}
			k := 0xffff - sa*ma/0xffff
			d := s.dest.Pix[s.dest.PixOffset(px, y):][:4]
			d[0] = uint8((uint32(d[0])*k + sr*ma/0x101 + 0x7fff) / 0xffff)
			d[1] = uint8((uint32(d[1])*k + sg*ma/0x101 + 0x7fff) / 0xffff)
			d[2] = uint8((uint32(d[2])*k + sb*ma/0x101 + 0x7fff) / 0xffff)
			d[3] = uint8((uint32(d[3])*k + sa*ma/0x101 + 0x7fff) / 0xffff)
		}
	}
}

// snap rounds coverage, so that what is the same but for the rounding of
// floating point numbers gives the same colour.
func snap(a float64) float64 { return math.Floor(a*4096+0.5) / 4096 }

// lineTo accumulates the signed area that the line from the pen to (bx,
// by) covers in each pixel, as golang.org/x/image/vector does.
func (s *scanner) lineTo(bx, by float64) {
	ax, ay := s.penX, s.penY
	s.penX, s.penY = bx, by
	dir := 1.0
	if ay > by {
		dir, ax, ay, bx, by = -1, bx, by, ax, ay
	}
	if by-ay <= 0.000001 {
		return
	}
	dxdy := (bx - ax) / (by - ay)
	// Pixels are counted from those of win. The coordinates are not, or
	// they would round differently.
	width := int32(s.win.Dx())
	stride := width + 1
	left, top := int32(s.win.Min.X), int32(s.win.Min.Y)
	clamp := func(i int32) int32 { return max(0, min(i, width)) }
	x := ax
	y := int32(math.Floor(ay))
	yMax := min(int32(math.Ceil(by)), int32(s.win.Max.Y))
	for ; y < yMax; y++ {
		dy := min(float64(y+1), by) - max(float64(y), ay)
		xNext := x + dy*dxdy
		if y < top {
			x = xNext
			continue
		}
		buf := s.buf[(y-top)*stride : (y-top+1)*stride]
		d := dy * dir
		x0, x1 := x, xNext
		if x > xNext {
			x0, x1 = x1, x0
		}
		x0i := int32(math.Floor(x0))
		x0Floor := float64(x0i)
		x1i := int32(math.Ceil(x1))
		x1Ceil := float64(x1i)
		x0i, x1i = x0i-left, x1i-left
		if x1i <= x0i+1 {
			xmf := 0.5*(x+xNext) - x0Floor
			buf[clamp(x0i)] += d - d*xmf
			buf[clamp(x0i+1)] += d * xmf
		} else {
			sc := 1 / (x1 - x0)
			x0f := x0 - x0Floor
			oneMinusX0f := 1 - x0f
			a0 := 0.5 * sc * oneMinusX0f * oneMinusX0f
			x1f := x1 - x1Ceil + 1
			am := 0.5 * sc * x1f * x1f
			buf[clamp(x0i)] += d * a0
			if x1i == x0i+2 {
				buf[clamp(x0i+1)] += d * (1 - a0 - am)
			} else {
				a1 := sc * (1.5 - x0f)
				buf[clamp(x0i+1)] += d * (a1 - a0)
				dTimesS := d * sc
				for xi := max(x0i+2, 0); xi < min(x1i-1, width); xi++ {
					buf[xi] += dTimesS
				}
				// Pixels clamped to the edges, as vector does.
				if n := min(x1i-1, 0) - (x0i + 2); n > 0 {
					buf[0] += float64(n) * dTimesS
				}
				if n := (x1i - 1) - max(x0i+2, width); n > 0 {
					buf[width] += float64(n) * dTimesS
				}
				a2 := a1 + sc*float64(x1i-x0i-3)
				buf[clamp(x1i-1)] += d * (1 - a2 - am)
			}
			buf[clamp(x1i)] += d * am
		}
		x = xNext
	}
}

// fillRuleRe finds a fill-rule attribute or style property, which oksvg
// does not read. It is passed to oksvg as stroke-leadlinecap, an oksvg
// extension no SVG uses, whose value is inherited and kept with each
// path, and set back to nil after reading.
var (
	fillRuleRe  = regexp.MustCompile(`(?i)([\s;"'{])fill-rule(\s*[:=]\s*["']?\s*)(evenodd|nonzero)`)
	leadCapRe   = regexp.MustCompile(`(?i)stroke-leadlinecap`)
	evenOddCap  = reflect.ValueOf(rasterx.CubicCap).Pointer()
	evenOddName = "cubic"
	nonZeroName = "butt"
)

// markFillRules rewrites the fill rules in src for readIcon.
func markFillRules(src string) string {
	if !fillRuleRe.MatchString(src) {
		return src
	}
	src = leadCapRe.ReplaceAllString(src, "x-stroke-leadlinecap")
	return fillRuleRe.ReplaceAllStringFunc(src, func(m string) string {
		sm := fillRuleRe.FindStringSubmatch(m)
		v := nonZeroName
		if len(sm[3]) == len("evenodd") && (sm[3][0] == 'e' || sm[3][0] == 'E') {
			v = evenOddName
		}
		return sm[1] + "stroke-leadlinecap" + sm[2] + v
	})
}

// readFillRules sets the fill rule of the paths of an icon read from
// markFillRules' markup.
func readFillRules(icon *oksvg.SvgIcon) {
	for i := range icon.SVGPaths {
		p := &icon.SVGPaths[i]
		p.UseNonZeroWinding = true
		if p.LeadLineCap != nil {
			p.UseNonZeroWinding = reflect.ValueOf(p.LeadLineCap).Pointer() != evenOddCap
			p.LeadLineCap = nil
		}
	}
}

// Coverage returns how much of each pixel of a w by h area the closed
// polygons paths cover, by the nonzero or the even-odd fill rule, from 0
// to 1 in 256 steps, a row after the other.
func Coverage(paths [][][2]float32, w, h int, evenOdd bool) []float32 {
	out := make([]float32, max(0, w*h))
	if w <= 0 || h <= 0 {
		return out
	}
	s := &scanner{win: image.Rect(0, 0, w, h), buf: make([]float64, (w+1)*h)}
	for _, p := range paths {
		if len(p) < 2 {
			continue
		}
		s.penX, s.penY = float64(p[0][0]), float64(p[0][1])
		for _, q := range p[1:] {
			s.lineTo(float64(q[0]), float64(q[1]))
		}
		s.lineTo(float64(p[0][0]), float64(p[0][1]))
	}
	stride := w + 1
	for y := range h {
		row := s.buf[y*stride : y*stride+stride]
		acc := 0.0
		for x := range w {
			acc += row[x]
			a := math.Abs(acc)
			if evenOdd {
				a -= 2 * math.Floor(a/2)
				if a > 1 {
					a = 2 - a
				}
			}
			// In 256 steps, as golang.org/x/image/vector has them.
			out[y*w+x] = float32(int(snap(min(1, a))*255.99998)) / 255
		}
	}
	return out
}
