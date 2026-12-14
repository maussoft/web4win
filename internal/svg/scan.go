package svg

import (
	"image"
	"image/draw"
	"math"
	"reflect"
	"regexp"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	"golang.org/x/image/math/fixed"
)

// scanner is rasterx's ScannerGV with the even-odd fill rule, which
// ScannerGV ignores: golang.org/x/image/vector only fills nonzero. Paths
// filled nonzero go to ScannerGV as before; even-odd paths are
// rasterized here, with the same area coverage algorithm.
type scanner struct {
	*rasterx.ScannerGV
	evenOdd bool
	w, h    int
	buf     []float32 // coverage deltas, rows of w+1
	mask    *image.Alpha
	penX    float32
	penY    float32
	firstX  float32
	firstY  float32
	ext     fixed.Rectangle26_6
	paints  []any // what SetColor takes for the next colours, see drawPath
}

func newScanner(w, h int, dest draw.Image) *scanner {
	s := &scanner{ScannerGV: rasterx.NewScannerGV(w, h, dest, dest.Bounds()), w: w, h: h}
	s.resetExtent()
	return s
}

func (s *scanner) resetExtent() {
	const mx = fixed.Int26_6(math.MaxInt32)
	s.ext = fixed.Rectangle26_6{Min: fixed.Point26_6{X: mx, Y: mx}, Max: fixed.Point26_6{X: -mx, Y: -mx}}
}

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
	if !s.evenOdd {
		s.ScannerGV.Start(a)
		return
	}
	s.close()
	s.grow(a)
	s.firstX, s.firstY = float32(a.X)/64, float32(a.Y)/64
	s.penX, s.penY = s.firstX, s.firstY
}

func (s *scanner) Line(b fixed.Point26_6) {
	if !s.evenOdd {
		s.ScannerGV.Line(b)
		return
	}
	s.grow(b)
	s.lineTo(float32(b.X)/64, float32(b.Y)/64)
}

func (s *scanner) GetPathExtent() fixed.Rectangle26_6 {
	if !s.evenOdd {
		return s.ScannerGV.GetPathExtent()
	}
	return s.ext
}

func (s *scanner) Clear() {
	s.ScannerGV.Clear()
	s.resetExtent()
	s.penX, s.penY, s.firstX, s.firstY = 0, 0, 0, 0
}

// close closes the current subpath.
func (s *scanner) close() {
	if s.penX != s.firstX || s.penY != s.firstY {
		s.lineTo(s.firstX, s.firstY)
	}
}

func (s *scanner) Draw() {
	if !s.evenOdd {
		s.ScannerGV.Draw()
		return
	}
	s.close()
	if s.ext.Min.X > s.ext.Max.X || s.buf == nil {
		return
	}
	stride := s.w + 1
	y0 := max(0, int(s.ext.Min.Y>>6))
	y1 := min(s.h, int((s.ext.Max.Y+63)>>6)+1)
	if y0 >= y1 {
		s.clearRows(0, s.h)
		return
	}
	if s.mask == nil {
		s.mask = image.NewAlpha(image.Rect(0, 0, s.w, s.h))
	}
	for y := y0; y < y1; y++ {
		row := s.buf[y*stride : y*stride+stride]
		m := s.mask.Pix[y*s.mask.Stride : y*s.mask.Stride+s.w]
		acc := float32(0)
		for x := range m {
			acc += row[x]
			row[x] = 0
			// Even-odd: the winding number taken modulo 2, folded so that
			// a coverage of 1.5 is as much as one of 0.5.
			a := float32(math.Abs(float64(acc)))
			a -= 2 * float32(math.Floor(float64(a/2)))
			if a > 1 {
				a = 2 - a
			}
			m[x] = uint8(255.99998 * a)
		}
		row[s.w] = 0
	}
	// Rows outside the extent got no deltas but those clamped to its edges.
	s.clearRows(0, y0)
	s.clearRows(y1, s.h)
	r := image.Rect(0, y0, s.w, y1)
	draw.DrawMask(s.Dest, r, s.Source, s.Offset.Add(r.Min), s.mask, r.Min, draw.Over)
}

func (s *scanner) clearRows(y0, y1 int) {
	if y0 < y1 {
		clear(s.buf[y0*(s.w+1) : y1*(s.w+1)])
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
	if s.buf == nil {
		s.buf = make([]float32, (s.w+1)*s.h)
	}
	dxdy := (bx - ax) / (by - ay)
	width := int32(s.w)
	stride := int32(s.w + 1)
	clamp := func(i int32) int32 { return max(0, min(i, width)) }
	x := ax
	y := int32(math.Floor(float64(ay)))
	yMax := min(int32(math.Ceil(float64(by))), int32(s.h))
	for ; y < yMax; y++ {
		dy := min(float32(y+1), by) - max(float32(y), ay)
		xNext := x + float32(dy*dxdy)
		if y < 0 {
			x = xNext
			continue
		}
		buf := s.buf[y*stride : (y+1)*stride]
		d := float32(dy * dir)
		x0, x1 := x, xNext
		if x > xNext {
			x0, x1 = x1, x0
		}
		x0i := int32(math.Floor(float64(x0)))
		x0Floor := float32(x0i)
		x1i := int32(math.Ceil(float64(x1)))
		x1Ceil := float32(x1i)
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
	s := &scanner{w: w, h: h, buf: make([]float32, (w+1)*h)}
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
