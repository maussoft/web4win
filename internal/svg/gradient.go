package svg

import (
	"image/color"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// oksvg measures the gradients of a shape on its box in the image, and
// not in its user space: they do not turn, skew or flip with the shape,
// and those in user space units are not scaled with it. The colours of
// gradients are worked out here instead, and given to the scanner in
// place of those of oksvg.

// drawPath draws the path p with its transform and t in it.
func drawPath(p *oksvg.SvgPath, d *rasterx.Dasher, t rasterx.Matrix2D) {
	s, ok := d.Scanner.(*scanner)
	if !ok {
		p.DrawTransformed(d, 1, t)
		return
	}
	// DrawTransformed sets the colour of the fill first and then that of
	// the stroke, of those that there are.
	v := reflect.ValueOf(&p.PathStyle).Elem()
	m := t.Mult(pathMatrix(p))
	for _, k := range []struct {
		name    string
		opacity float64
	}{{"fillerColor", p.FillOpacity}, {"linerColor", p.LineOpacity}} {
		f := v.FieldByName(k.name)
		if !f.IsValid() || !f.CanAddr() {
			s.paints = nil
			break
		}
		c := reflect.NewAt(f.Type(), f.Addr().UnsafePointer()).Elem().Interface()
		if c == nil {
			continue
		}
		var paint any
		if g, ok := c.(rasterx.Gradient); ok && len(g.Stops) > 1 {
			paint = gradientPaint(g, p.Path, m, k.opacity)
		}
		s.paints = append(s.paints, paint)
	}
	p.DrawTransformed(d, 1, t)
	s.paints = nil
}

// SetColor sets the colour of the paths that follow, or the one that
// drawPath has for it.
func (s *scanner) SetColor(c any) {
	if len(s.paints) > 0 {
		if s.paints[0] != nil {
			c = s.paints[0]
		}
		s.paints = s.paints[1:]
	}
	s.ScannerGV.SetColor(c)
}

// gradientPaint returns the colour of each pixel of the gradient g on the
// path p, that m maps to the image.
func gradientPaint(g rasterx.Gradient, p rasterx.Path, m rasterx.Matrix2D, opacity float64) any {
	if g.Units == rasterx.ObjectBoundingBox {
		x0, y0, x1, y1 := pathBounds(p)
		if !(x1 > x0) || !(y1 > y0) {
			return color.NRGBA{} // there is no box to measure it on
		}
		m = m.Mult(rasterx.Matrix2D{A: x1 - x0, D: y1 - y0, E: x0, F: y0})
	}
	m = m.Mult(g.Matrix)
	if det := m.A*m.D - m.B*m.C; det == 0 || math.IsNaN(det) {
		return color.NRGBA{}
	}
	inv := m.Invert()
	stops := slices.Clone(g.Stops)
	at := 0.0
	for i := range stops {
		// An offset is at least that of the stops before it.
		at = max(at, min(1, stops[i].Offset))
		stops[i].Offset = at
	}
	last := rasterx.ApplyOpacity(stops[len(stops)-1].StopColor, stops[len(stops)-1].Opacity*opacity)
	var along func(x, y float64) float64
	if g.IsRadial {
		cx, cy, r := g.Points[0], g.Points[1], g.Points[4]
		fx, fy := g.Points[2]-cx, g.Points[3]-cy
		if r <= 0 {
			return last
		}
		if l := math.Hypot(fx, fy); l > r*0.999 {
			fx, fy = fx*r*0.999/l, fy*r*0.999/l // the focus is in the circle
		}
		c := r*r - fx*fx - fy*fy
		along = func(x, y float64) float64 {
			// From the focus through x, y to the circle.
			dx, dy := x-cx-fx, y-cy-fy
			a, b := dx*dx+dy*dy, dx*fx+dy*fy
			return (b + math.Sqrt(b*b+a*c)) / c
		}
	} else {
		x0, y0 := g.Points[0], g.Points[1]
		dx, dy := g.Points[2]-x0, g.Points[3]-y0
		d := dx*dx + dy*dy
		if d == 0 {
			return last
		}
		along = func(x, y float64) float64 { return ((x-x0)*dx + (y-y0)*dy) / d }
	}
	return rasterx.ColorFunc(func(xi, yi int) color.Color {
		x, y := inv.Transform(float64(xi)+0.5, float64(yi)+0.5)
		return stopColor(stops, g.Spread, along(x, y), opacity)
	})
}

// stopColor returns the colour at t of a gradient of stops.
func stopColor(stops []rasterx.GradStop, spread rasterx.SpreadMethod, t, opacity float64) color.Color {
	switch spread {
	case rasterx.RepeatSpread:
		t -= math.Floor(t)
	case rasterx.ReflectSpread:
		if t = math.Abs(t - 2*math.Round(t/2)); t > 1 {
			t = 1
		}
	}
	i := 0
	for i < len(stops) && stops[i].Offset <= t {
		i++
	}
	if i == 0 || i == len(stops) {
		s := stops[max(0, i-1)]
		return rasterx.ApplyOpacity(s.StopColor, s.Opacity*opacity)
	}
	a, b := stops[i-1], stops[i]
	f := (t - a.Offset) / (b.Offset - a.Offset)
	r1, g1, b1, _ := a.StopColor.RGBA()
	r2, g2, b2, _ := b.StopColor.RGBA()
	mix := func(p, q uint32) uint8 { return uint8((float64(p)*(1-f) + float64(q)*f) / 256) }
	return rasterx.ApplyOpacity(color.RGBA{mix(r1, r2), mix(g1, g2), mix(b1, b2), 0xff},
		(a.Opacity*(1-f)+b.Opacity*f)*opacity)
}

// pathBounds returns the bounding box of p in its user space: of the
// curves, and not of their control points.
func pathBounds(p rasterx.Path) (x0, y0, x1, y1 float64) {
	x0, y0, x1, y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	add := func(x, y float64) {
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	var pen [2]float64
	for i := 0; i < len(p); {
		n := 0
		switch rasterx.PathCommand(p[i]) {
		case rasterx.PathMoveTo, rasterx.PathLineTo:
			n = 1
		case rasterx.PathQuadTo:
			n = 2
		case rasterx.PathCubicTo:
			n = 3
		case rasterx.PathClose:
			i++
			continue
		default:
			return
		}
		pts := [4][2]float64{pen}
		for k := range n {
			pts[k+1] = [2]float64{float64(p[i+1+2*k]) / 64, float64(p[i+2+2*k]) / 64}
		}
		if n == 2 { // as a cubic one
			q := pts
			for a := range 2 {
				pts[1][a] = q[0][a] + (q[1][a]-q[0][a])*2/3
				pts[2][a] = q[2][a] + (q[1][a]-q[2][a])*2/3
				pts[3][a] = q[2][a]
			}
		}
		pen = pts[max(1, n)]
		if n > 1 {
			pen = pts[3]
			for a := range 2 {
				for _, t := range cubicTurns(pts[0][a], pts[1][a], pts[2][a], pts[3][a]) {
					u := 1 - t
					at := func(a int) float64 {
						return u*u*u*pts[0][a] + 3*u*u*t*pts[1][a] + 3*u*t*t*pts[2][a] + t*t*t*pts[3][a]
					}
					add(at(0), at(1))
				}
			}
		}
		add(pen[0], pen[1])
		i += 1 + 2*n
	}
	return
}

// cubicTurns returns where between 0 and 1 a cubic curve turns along one
// axis.
func cubicTurns(p0, p1, p2, p3 float64) []float64 {
	a, b, c := -p0+3*p1-3*p2+p3, 2*(p0-2*p1+p2), p1-p0
	var out []float64
	add := func(t float64) {
		if t > 0 && t < 1 {
			out = append(out, t)
		}
	}
	if math.Abs(a) < 1e-9 {
		if b != 0 {
			add(-c / b)
		}
		return out
	}
	if d := b*b - 4*a*c; d >= 0 {
		d = math.Sqrt(d)
		add((-b + d) / (2 * a))
		add((-b - d) / (2 * a))
	}
	return out
}

var (
	gradientTagRe  = regexp.MustCompile(`<(?:linear|radial)Gradient\b(?:"[^"]*"|'[^']*'|[^>"'])*>`)
	gradientUserRe = regexp.MustCompile(`\sgradientUnits\s*=\s*["']\s*userSpaceOnUse\s*["']`)
	gradientPctRe  = regexp.MustCompile(`(\s(?:x1|x2|y1|y2|cx|cy|r|fx|fy)\s*=\s*)["']\s*([-+0-9.eE]+)%\s*["']`)
)

// gradientFractions writes the percentages of the gradients in src that
// are measured on the bounding box as fractions of it: those of other
// elements, and of gradients in user space, are of the viewport. What a
// gradient in user space does not say is written out, as oksvg takes it
// for a fraction too.
func gradientFractions(src string) string {
	return gradientTagRe.ReplaceAllStringFunc(src, func(tag string) string {
		if gradientUserRe.MatchString(tag) {
			name := strings.Fields(tag)[0]
			out := name
			for _, d := range [][3]string{{"<linearGradient", "x2", "100%"}, {"<radialGradient", "cx", "50%"}, {"<radialGradient", "cy", "50%"}, {"<radialGradient", "r", "50%"}} {
				if d[0] == name && !regexp.MustCompile(`\s`+d[1]+`\s*=`).MatchString(tag) {
					out += " " + d[1] + `="` + d[2] + `"`
				}
			}
			return out + tag[len(name):]
		}
		return gradientPctRe.ReplaceAllStringFunc(tag, func(m string) string {
			sm := gradientPctRe.FindStringSubmatch(m)
			v, err := strconv.ParseFloat(sm[2], 64)
			if err != nil {
				return m
			}
			return sm[1] + `"` + strconv.FormatFloat(v/100, 'f', -1, 64) + `"`
		})
	})
}
