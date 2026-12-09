package engine

import (
	"image"
	"image/color"
	"math"

	"github.com/maussoft/web4win/internal/css"
)

type gradKey struct {
	g    *Gradient
	w, h float64
	cur  css.Color
}

// stopPositions returns where the stops of g are on a gradient line of
// the length: stops without a position are spread evenly between those
// with one, and none is before the one before it.
func stopPositions(g *Gradient, length float64) []float64 {
	n := len(g.Stops)
	pos := make([]float64, n)
	set := make([]bool, n)
	for i, st := range g.Stops {
		if !st.Pos.Auto {
			pos[i], set[i] = st.Pos.Resolve(length), true
		}
	}
	if !set[0] {
		pos[0], set[0] = 0, true
	}
	if !set[n-1] {
		pos[n-1], set[n-1] = max(length, pos[0]), true
	}
	for i := 1; i < n; i++ {
		if set[i] {
			pos[i] = max(pos[i], pos[i-1])
		}
	}
	for i := 1; i < n; i++ {
		if set[i] {
			continue
		}
		j := i
		for !set[j] {
			j++
		}
		for k := i; k < j; k++ {
			pos[k] = pos[i-1] + (pos[j]-pos[i-1])*float64(k-i+1)/float64(j-i+1)
		}
		i = j
	}
	return pos
}

// gradientImage draws the linear gradient g into an image for a box of w
// by h device pixels, with cur as currentColor. A gradient along an axis
// is drawn one pixel thick, to be stretched.
func (d *Document) gradientImage(g *Gradient, w, h float64, cur css.Color) image.Image {
	if len(g.Stops) == 0 || w <= 0 || h <= 0 {
		return nil
	}
	key := gradKey{g: g, w: w, h: h}
	usesCur := false
	for _, st := range g.Stops {
		usesCur = usesCur || st.Cur != ""
	}
	if usesCur {
		key.cur = cur
	}
	if m, ok := d.grads[key]; ok {
		return m
	}
	if usesCur {
		r := *g
		r.Stops = append([]GradientStop(nil), g.Stops...)
		for i, st := range r.Stops {
			if st.Cur != "" {
				r.Stops[i].Color, _ = css.ParseColorWith(st.Cur, cur)
				r.Stops[i].Val, _ = css.ParseColorValue(st.Cur, cur)
			}
		}
		g = &r
	}
	if g.Radial != nil || g.Conic != nil {
		var m image.Image
		if g.Radial != nil {
			m = radialImage(g, w, h)
		} else {
			m = conicImage(g, w, h)
		}
		if d.grads == nil || len(d.grads) > 256 {
			d.grads = map[gradKey]image.Image{}
		}
		d.grads[key] = m
		return m
	}
	a := g.Angle * math.Pi / 180
	if c := g.Corner; c[0] != 0 && c[1] != 0 {
		a = math.Atan2(c[0]*h, -c[1]*w)
	}
	sin, cos := math.Sin(a), math.Cos(a)
	if math.Abs(sin) < 1e-9 {
		sin = 0
	}
	if math.Abs(cos) < 1e-9 {
		cos = 0
	}
	iw, ih := max(1, int(math.Round(w))), max(1, int(math.Round(h)))
	if sin == 0 {
		iw = 1
	}
	if cos == 0 {
		ih = 1
	}
	// Large gradients are drawn smaller and stretched.
	for iw*ih > 1<<22 {
		iw, ih = max(1, iw/2), max(1, ih/2)
	}
	length := math.Abs(w*sin) + math.Abs(h*cos)
	colorAt := stopColors(g, length, iw*ih)
	m := image.NewNRGBA(image.Rect(0, 0, iw, ih))
	for j := range ih {
		y := (float64(j)+0.5)*h/float64(ih) - h/2
		for i := range iw {
			x := (float64(i)+0.5)*w/float64(iw) - w/2
			m.SetNRGBA(i, j, colorAt(x*sin-y*cos+length/2))
		}
	}
	if d.grads == nil || len(d.grads) > 256 {
		d.grads = map[gradKey]image.Image{}
	}
	d.grads[key] = m
	return m
}

// radialImage draws the radial gradient g into an image of w by h.
func radialImage(g *Gradient, w, h float64) image.Image {
	r := g.Radial
	iw, ih := max(1, int(math.Round(w))), max(1, int(math.Round(h)))
	for iw*ih > 1<<22 {
		iw, ih = max(1, iw/2), max(1, ih/2)
	}
	cx, cy := r.CX.Resolve(w), r.CY.Resolve(h)
	sx := []float64{math.Abs(cx), math.Abs(w - cx)}
	sy := []float64{math.Abs(cy), math.Abs(h - cy)}
	var rx, ry float64
	switch r.Size {
	case "closest-side", "farthest-side":
		pick := math.Min
		if r.Size == "farthest-side" {
			pick = math.Max
		}
		rx, ry = pick(sx[0], sx[1]), pick(sy[0], sy[1])
		if r.Circle {
			rx = pick(rx, ry)
			ry = rx
		}
	case "closest-corner", "farthest-corner":
		// The corner nearest to or farthest from the centre.
		far := r.Size == "farthest-corner"
		cxd, cyd := sx[0], sy[0]
		for _, x := range sx {
			for _, y := range sy {
				if d, best := math.Hypot(x, y), math.Hypot(cxd, cyd); far && d > best || !far && d < best {
					cxd, cyd = x, y
				}
			}
		}
		rx = math.Hypot(cxd, cyd)
		ry = rx
		// An ellipse has the ratio of closest-side and passes through
		// the corner.
		kx, ky := min(sx[0], sx[1]), min(sy[0], sy[1])
		if !r.Circle && kx > 0 && ky > 0 {
			rx = math.Hypot(cxd, cyd*kx/ky)
			ry = rx * ky / kx
		}
	default:
		rx, ry = r.RX.Resolve(w), r.RY.Resolve(h)
	}
	rx, ry = max(rx, 1e-3), max(ry, 1e-3)
	colorAt := stopColors(g, rx, iw*ih)
	m := image.NewNRGBA(image.Rect(0, 0, iw, ih))
	for j := range ih {
		y := (float64(j)+0.5)*h/float64(ih) - cy
		for i := range iw {
			x := (float64(i)+0.5)*w/float64(iw) - cx
			m.SetNRGBA(i, j, colorAt(math.Hypot(x/rx, y/ry)*rx))
		}
	}
	return m
}

// conicImage draws the conic gradient g into an image of w by h: the
// colour of a pixel is that of its angle around the centre, clockwise
// from the top and from the starting angle, on a gradient line of 360
// degrees.
func conicImage(g *Gradient, w, h float64) image.Image {
	c := g.Conic
	iw, ih := max(1, int(math.Round(w))), max(1, int(math.Round(h)))
	for iw*ih > 1<<22 {
		iw, ih = max(1, iw/2), max(1, ih/2)
	}
	cx, cy := c.CX.Resolve(w), c.CY.Resolve(h)
	colorAt := stopColors(g, 360, iw*ih)
	m := image.NewNRGBA(image.Rect(0, 0, iw, ih))
	for j := range ih {
		y := (float64(j)+0.5)*h/float64(ih) - cy
		for i := range iw {
			x := (float64(i)+0.5)*w/float64(iw) - cx
			a := math.Atan2(x, -y)*180/math.Pi - c.From
			a = math.Mod(math.Mod(a, 360)+360, 360)
			m.SetNRGBA(i, j, colorAt(a))
		}
	}
	return m
}

// stopColors returns the colour of g at a distance along its gradient
// line of the length, for an image of that many pixels.
func stopColors(g *Gradient, length float64, pixels int) func(float64) color.NRGBA {
	all := stopPositions(g, length)
	// The colour stops, and the colour hint after each, as the fraction
	// of the way to the next stop, or -1.
	var pos, hint []float64
	var stops []GradientStop
	for i, st := range g.Stops {
		if st.Hint {
			if d := all[i+1] - pos[len(pos)-1]; d > 0 {
				hint[len(hint)-1] = (all[i] - pos[len(pos)-1]) / d
			}
			continue
		}
		pos, hint, stops = append(pos, all[i]), append(hint, -1), append(stops, st)
	}
	n := len(pos)
	// Positions are snapped to a fine grid, so that a point on a hard
	// stop gets the same colour wherever the box is, not as rounding
	// errors of the sines go.
	snap := func(v float64) float64 { return math.Round(v*(1<<20)) / (1 << 20) }
	for i := range pos {
		pos[i] = snap(pos[i])
	}
	first, period := pos[0], pos[n-1]-pos[0]
	// The stops are mixed in sRGB, as 8 bits, when the gradient says
	// so or all its stops are legacy colours, and none misses a
	// channel; else in their colour space, for large images through a
	// table for each pair of stops.
	space, hueMethod := g.Space, g.HueMethod
	vals := make([]css.ColorValue, n)
	legacy, missing := true, false
	for i, st := range stops {
		vals[i] = st.Val
		if !vals[i].Valid() {
			vals[i] = css.ColorValueOf(st.Color)
		}
		legacy = legacy && vals[i].Legacy()
		missing = missing || vals[i].HasMissing()
	}
	if space == "" {
		space, hueMethod = "oklab", "shorter"
		if legacy {
			space = "srgb"
		}
	}
	var ramps [][]float64
	var mixes []func(float64) [4]float64
	if space != "srgb" || missing {
		ramps = make([][]float64, n)
		mixes = make([]func(float64) [4]float64, n)
	}
	const steps = 4096
	ramp := func(i int, f float64) color.NRGBA {
		lut := ramps[i]
		var c [4]float64
		if pixels <= 1<<16 {
			if mixes[i] == nil {
				mixes[i] = css.ColorRamp(vals[i], vals[i+1], space, hueMethod)
			}
			c = mixes[i](max(0, min(1, f)))
		} else if lut == nil {
			mix := css.ColorRamp(vals[i], vals[i+1], space, hueMethod)
			lut = make([]float64, 4*(steps+1))
			for k := range steps + 1 {
				c := mix(float64(k) / steps)
				copy(lut[4*k:], c[:])
			}
			ramps[i] = lut
		}
		if lut != nil {
			x := max(0, min(1, f)) * steps
			k := min(int(x), steps-1)
			u := x - float64(k)
			for j := range 4 {
				c[j] = lut[4*k+j]*(1-u) + lut[4*k+4+j]*u
			}
		}
		if c[3] <= 0 {
			return color.NRGBA{}
		}
		ch := func(v float64) uint8 { return uint8(math.Round(max(0, min(255, v/c[3]*255)))) }
		return color.NRGBA{ch(c[0]), ch(c[1]), ch(c[2]), uint8(math.Round(min(1, c[3]) * 255))}
	}
	// The colour of a stop by itself, with its missing channels as 0.
	solid := func(i int) color.NRGBA {
		if ramps == nil {
			c := stops[i].Color
			return color.NRGBA{c.R, c.G, c.B, c.A}
		}
		c := vals[i].RGBA()
		return color.NRGBA{c.R, c.G, c.B, c.A}
	}
	return func(t float64) color.NRGBA {
		t = snap(t)
		if g.Repeating && period > 1e-6 {
			t = first + math.Mod(math.Mod(t-first, period)+period, period)
		} else if g.Repeating && g.Conic != nil {
			// A repeating gradient of no length: the last colour, as
			// browsers draw it.
			t = math.Inf(1)
		}
		if t <= pos[0] {
			return solid(0)
		}
		for i := 0; i+1 < n; i++ {
			if t >= pos[i+1] {
				continue
			}
			f := (t - pos[i]) / (pos[i+1] - pos[i])
			if h := hint[i]; h >= 0 {
				// The colour is half way at the hint.
				switch {
				case h <= 0:
					f = 1
				case h >= 1:
					f = 0
				default:
					f = math.Pow(f, math.Log(0.5)/math.Log(h))
				}
			}
			if ramps != nil {
				return ramp(i, f)
			}
			c0, c1 := stops[i].Color, stops[i+1].Color
			// Interpolated premultiplied, so that transparent adds no
			// colour.
			a0, a1 := float64(c0.A)/255, float64(c1.A)/255
			al := a0*(1-f) + a1*f
			if al <= 0 {
				return color.NRGBA{}
			}
			mix := func(x, y uint8) uint8 {
				return uint8(math.Round(max(0, min(255, (float64(x)*a0*(1-f)+float64(y)*a1*f)/al))))
			}
			return color.NRGBA{mix(c0.R, c1.R), mix(c0.G, c1.G), mix(c0.B, c1.B), uint8(math.Round(al * 255))}
		}
		return solid(n - 1)
	}
}
