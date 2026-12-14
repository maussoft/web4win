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
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// scanner is rasterx's ScannerGV, but for two things. It draws a path over
// the pixels of its extent only, where ScannerGV goes over all pixels of
// the image for each path, which takes most of the time for the many small
// paths of the tiles of a pattern. And it has the even-odd fill rule, which
// ScannerGV ignores: golang.org/x/image/vector only fills nonzero.
//
// The coverage is that of golang.org/x/image/vector to the last bit: it has
// fixed point math for images up to vectorFixed pixels, which are still
// left to it, and floating point math for larger ones, see lineTo.
type scanner struct {
	*rasterx.ScannerGV
	evenOdd bool
	w, h    int
	path    []scanPoint
	ext     fixed.Rectangle26_6
	vec     vector.Rasterizer

	win    image.Rectangle // the pixels drawn
	buf    []float32       // coverage deltas, rows of the width of win, and 1
	mask   *image.Alpha
	penX   float32
	penY   float32
	firstX float32
	firstY float32
}

// A scanPoint is a point of the path of a scanner, the first of a subpath
// with move.
type scanPoint struct {
	x, y float32
	move bool
}

// vectorFixed is the largest width and height of an image that
// golang.org/x/image/vector rasterizes with fixed point math.
const vectorFixed = 512

func newScanner(w, h int, dest draw.Image) *scanner {
	s := &scanner{ScannerGV: rasterx.NewScannerGV(0, 0, dest, dest.Bounds()), w: w, h: h}
	s.Clear()
	return s
}

// SetBounds does nothing: the bounds are those of the image.
func (s *scanner) SetBounds(w, h int) {}

func (s *scanner) grow(a fixed.Point26_6) {
	s.ext.Min.X = min(s.ext.Min.X, a.X)
	s.ext.Min.Y = min(s.ext.Min.Y, a.Y)
	s.ext.Max.X = max(s.ext.Max.X, a.X)
	s.ext.Max.Y = max(s.ext.Max.Y, a.Y)
}

// SetWinding chooses the nonzero (true) or even-odd fill rule for the
// path that follows.
func (s *scanner) SetWinding(nonZero bool) { s.evenOdd = !nonZero }

func (s *scanner) Start(a fixed.Point26_6) {
	s.grow(a)
	s.path = append(s.path, scanPoint{float32(a.X) / 64, float32(a.Y) / 64, true})
}

func (s *scanner) Line(b fixed.Point26_6) {
	s.grow(b)
	s.path = append(s.path, scanPoint{float32(b.X) / 64, float32(b.Y) / 64, false})
}

func (s *scanner) GetPathExtent() fixed.Rectangle26_6 { return s.ext }

func (s *scanner) Clear() {
	const mx = fixed.Int26_6(math.MaxInt32)
	s.ext = fixed.Rectangle26_6{Min: fixed.Point26_6{X: mx, Y: mx}, Max: fixed.Point26_6{X: -mx, Y: -mx}}
	s.path = s.path[:0]
}

// close closes the current subpath.
func (s *scanner) close() {
	if s.penX != s.firstX || s.penY != s.firstY {
		s.lineTo(s.firstX, s.firstY)
	}
}

func (s *scanner) Draw() {
	if len(s.path) == 0 {
		return
	}
	// A pixel more on each side, for what rounding adds.
	s.win = image.Rect(int(s.ext.Min.X>>6)-1, int(s.ext.Min.Y>>6)-1, int(s.ext.Max.X>>6)+2, int(s.ext.Max.Y>>6)+2).
		Intersect(image.Rect(0, 0, s.w, s.h))
	if s.win.Empty() {
		return
	}
	if !s.evenOdd && s.w <= vectorFixed && s.h <= vectorFixed {
		dx, dy := float32(s.win.Min.X), float32(s.win.Min.Y)
		s.vec.Reset(s.win.Dx(), s.win.Dy())
		for _, p := range s.path {
			if p.move {
				s.vec.MoveTo(p.x-dx, p.y-dy)
			} else {
				s.vec.LineTo(p.x-dx, p.y-dy)
			}
		}
		s.vec.Draw(s.Dest, s.win, s.Source, s.Offset.Add(s.win.Min))
		return
	}
	if n := (s.win.Dx() + 1) * s.win.Dy(); n > cap(s.buf) {
		s.buf = make([]float32, n)
	} else {
		s.buf = s.buf[:n]
		clear(s.buf)
	}
	for i, p := range s.path {
		if !p.move {
			s.lineTo(p.x, p.y)
			continue
		}
		// A subpath that is filled is closed. Those of a stroke are not
		// when its two sides are subpaths, which only together go round.
		if i > 0 && s.evenOdd {
			s.close()
		}
		s.firstX, s.firstY = p.x, p.y
		s.penX, s.penY = p.x, p.y
	}
	if s.evenOdd {
		s.close()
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
		acc := float32(0)
		for x := range m {
			acc += row[x]
			// Even-odd: the winding number taken modulo 2, folded so that
			// a coverage of 1.5 is as much as one of 0.5.
			a := float32(math.Abs(float64(acc)))
			a -= 2 * float32(math.Floor(float64(a/2)))
			if a > 1 {
				a = 2 - a
			}
			m[x] = uint8(255.99998 * a)
		}
	}
	draw.DrawMask(s.Dest, s.win, s.Source, s.Offset.Add(s.win.Min), s.mask, image.Point{}, draw.Over)
}

// drawNonZero draws the coverage by the nonzero rule, as
// golang.org/x/image/vector does.
func (s *scanner) drawNonZero() {
	w := s.win.Dx()
	rgba, _ := s.Dest.(*image.RGBA)
	uniform, _ := s.Source.(*image.Uniform)
	var sr, sg, sb, sa uint32
	if uniform != nil {
		sr, sg, sb, sa = uniform.RGBA()
	}
	for y := s.win.Min.Y; y < s.win.Max.Y; y++ {
		i := (y - s.win.Min.Y) * (w + 1)
		row := s.buf[i : i+w]
		acc := float32(0)
		for x, v := range row {
			acc += v
			a := acc
			if a < 0 {
				a = -a
			}
			if a > 1 {
				a = 1
			}
			ma := uint32(255.99998 * 256 * a)
			if ma == 0 {
				continue
			}
			px := s.win.Min.X + x
			if uniform == nil {
				sr, sg, sb, sa = s.Source.At(s.Offset.X+px, s.Offset.Y+y).RGBA()
			}
			k := 0xffff - sa*ma/0xffff
			if rgba == nil {
				dr, dg, db, da := s.Dest.At(px, y).RGBA()
				s.Dest.Set(px, y, color.RGBA64{uint16((dr*k + sr*ma) / 0xffff), uint16((dg*k + sg*ma) / 0xffff),
					uint16((db*k + sb*ma) / 0xffff), uint16((da*k + sa*ma) / 0xffff)})
				continue
			}
			d := rgba.Pix[rgba.PixOffset(px, y):][:4]
			d[0] = uint8((uint32(d[0])*0x101*k + sr*ma) / 0xffff >> 8)
			d[1] = uint8((uint32(d[1])*0x101*k + sg*ma) / 0xffff >> 8)
			d[2] = uint8((uint32(d[2])*0x101*k + sb*ma) / 0xffff >> 8)
			d[3] = uint8((uint32(d[3])*0x101*k + sa*ma) / 0xffff >> 8)
		}
	}
}

// lineTo accumulates the signed area that the line from the pen to (bx,
// by) covers in each pixel, as golang.org/x/image/vector does.
func (s *scanner) lineTo(bx, by float32) {
	ax, ay := s.penX, s.penY
	s.penX, s.penY = bx, by
	dir := float32(1)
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
	y := int32(math.Floor(float64(ay)))
	yMax := min(int32(math.Ceil(float64(by))), int32(s.win.Max.Y))
	for ; y < yMax; y++ {
		dy := min(float32(y+1), by) - max(float32(y), ay)
		xNext := x + float32(dy*dxdy)
		if y < top {
			x = xNext
			continue
		}
		buf := s.buf[(y-top)*stride : (y-top+1)*stride]
		d := float32(dy * dir)
		x0, x1 := x, xNext
		if x > xNext {
			x0, x1 = x1, x0
		}
		x0i := int32(math.Floor(float64(x0)))
		x0Floor := float32(x0i)
		x1i := int32(math.Ceil(float64(x1)))
		x1Ceil := float32(x1i)
		x0i, x1i = x0i-left, x1i-left
		if x1i <= x0i+1 {
			xmf := float32(0.5*(x+xNext)) - x0Floor
			buf[clamp(x0i)] += d - float32(d*xmf)
			buf[clamp(x0i+1)] += float32(d * xmf)
		} else {
			sc := 1 / (x1 - x0)
			x0f := x0 - x0Floor
			oneMinusX0f := 1 - x0f
			a0 := float32(0.5 * sc * oneMinusX0f * oneMinusX0f)
			x1f := x1 - x1Ceil + 1
			am := float32(0.5 * sc * x1f * x1f)
			buf[clamp(x0i)] += float32(d * a0)
			if x1i == x0i+2 {
				buf[clamp(x0i+1)] += float32(d * (1 - a0 - am))
			} else {
				a1 := float32(sc * (1.5 - x0f))
				buf[clamp(x0i+1)] += float32(d * (a1 - a0))
				dTimesS := float32(d * sc)
				for xi := max(x0i+2, 0); xi < min(x1i-1, width); xi++ {
					buf[xi] += dTimesS
				}
				// Pixels clamped to the edges, as vector does.
				if n := min(x1i-1, 0) - (x0i + 2); n > 0 {
					buf[0] += float32(n) * dTimesS
				}
				if n := (x1i - 1) - max(x0i+2, width); n > 0 {
					buf[width] += float32(n) * dTimesS
				}
				a2 := a1 + float32(sc*float32(x1i-x0i-3))
				buf[clamp(x1i-1)] += float32(d * (1 - a2 - am))
			}
			buf[clamp(x1i)] += float32(d * am)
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
	s := &scanner{win: image.Rect(0, 0, w, h), buf: make([]float32, (w+1)*h)}
	for _, p := range paths {
		if len(p) < 2 {
			continue
		}
		s.penX, s.penY = p[0][0], p[0][1]
		for _, q := range p[1:] {
			s.lineTo(q[0], q[1])
		}
		s.lineTo(p[0][0], p[0][1])
	}
	stride := w + 1
	for y := range h {
		row := s.buf[y*stride : y*stride+stride]
		acc := float32(0)
		for x := range w {
			acc += row[x]
			a := float32(math.Abs(float64(acc)))
			if evenOdd {
				a -= 2 * float32(math.Floor(float64(a/2)))
				if a > 1 {
					a = 2 - a
				}
			}
			// In 256 steps, as golang.org/x/image/vector has them.
			out[y*w+x] = float32(int(min(1, a)*255.99998)) / 255
		}
	}
	return out
}
