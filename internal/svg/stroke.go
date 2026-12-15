package svg

import (
	"image"
	"image/color"
	"math"
	"slices"

	"github.com/srwiley/rasterx"
)

// A strokeStyle is how a path is stroked.
type strokeStyle struct {
	half   float64 // half of the width
	miter  float64 // the miter limit
	join   int
	cap    int
	dash   []float64
	offset float64
}

const (
	joinMiter = iota
	joinRound
	joinBevel
	joinMiterClip
)

const (
	capButt = iota
	capRound
	capSquare
)

// A polyline is a subpath made of lines. A point is smooth when it is in
// a curve, where the stroke turns without a join.
type polyline struct {
	pts    []strokePoint
	closed bool
}

type strokePoint struct {
	x, y   float64
	smooth bool
}

// stroke calls f with the points of the closed polygons that the stroke of
// the lines fills by the nonzero rule, each from the one with move.
func (s *strokeStyle) stroke(lines []polyline, f func(x, y float64, move bool)) {
	for _, l := range lines {
		parts := []polyline{l}
		if len(s.dash) > 0 {
			parts = s.dashed(l)
		}
		for _, d := range parts {
			s.outline(d, f)
		}
	}
}

// A Path is a path of segments, for FillLines and StrokeLines.
type Path []Segment

// A Segment of a path has one point for the start of a subpath, and two, three
// or four for a line, a quadratic and a cubic curve, the first of which is
// where the one before ends. Close is set for the line that closes a subpath,
// which may have no length.
type Segment struct {
	Pts   [][2]float64
	Close bool
}

func (p Path) segments(f func(pts [][2]float64, close bool)) {
	for _, s := range p {
		f(slices.Clone(s.Pts), s.Close)
	}
}

// AppendPath appends the path p of rasterx to the path, whose points are unit
// times as large.
func (p Path) AppendPath(r rasterx.Path, unit float64) Path {
	pathSegments(r, unit, func(pts [][2]float64, close bool) { p = append(p, Segment{pts, close}) })
	return p
}

// FillLines returns the polygons that the path p fills, with its curves
// flattened as in SVG images. They end where they start.
func FillLines(p Path) [][][2]float64 {
	var c closedLines
	flattenPath(p.segments, rasterx.Identity, func(x, y float64, k pointKind) { c.add(x, y, k == startPoint) })
	return c.done()
}

// StrokeLines returns the polygons that a stroke w wide along the path p
// fills by the nonzero rule, as in SVG images, with mitred joins up to the
// miter limit, and dashes and gaps of the lengths in dashes, if any. See
// FillLines.
func StrokeLines(p Path, w, miter float64, dashes []float64) [][][2]float64 {
	var c closedLines
	st := strokeStyle{half: w / 2, miter: miter, dash: dashes}
	st.stroke(polylines(p.segments, rasterx.Identity), c.add)
	return c.done()
}

// DrawLines fills polygons by the nonzero rule in colour c, as in SVG
// images, in img, whose top left is at x, y in their space.
func DrawLines(img *image.RGBA, x, y float64, polys [][][2]float64, c color.Color) {
	s := newScanner(img.Rect.Dx(), img.Rect.Dy(), img)
	for _, l := range polys {
		for i, p := range l {
			s.add(p[0]-x, p[1]-y, i == 0)
		}
	}
	s.SetColor(c)
	s.Draw()
}

// closedLines gathers polygons, rounded as a scanner does.
type closedLines [][][2]float64

func (c *closedLines) add(x, y float64, move bool) {
	if move || len(*c) == 0 {
		*c = append(*c, nil)
	}
	l := &(*c)[len(*c)-1]
	*l = append(*l, [2]float64{roundPixel(x), roundPixel(y)})
}

func (c closedLines) done() [][][2]float64 {
	var out [][][2]float64
	for _, l := range c {
		if len(l) < 2 {
			continue
		}
		if l[0] != l[len(l)-1] {
			l = append(l, l[0])
		}
		out = append(out, l)
	}
	return out
}

// dashed returns the dashes of l as polylines.
func (s *strokeStyle) dashed(l polyline) []polyline {
	sum := 0.0
	for _, d := range s.dash {
		sum += max(0, d)
	}
	length := 0.0
	pts := l.pts
	if l.closed {
		pts = append(pts[:len(pts):len(pts)], pts[0])
	}
	for i := 1; i < len(pts); i++ {
		length += math.Hypot(pts[i].x-pts[i-1].x, pts[i].y-pts[i-1].y)
	}
	if !(sum > 0) || length == 0 || length/sum*float64(len(s.dash)) > 1e5 {
		return []polyline{l}
	}
	// Where the dashes are at the start of the path. An odd number of
	// dashes is repeated with its gaps and dashes the other way round.
	off := math.Mod(s.offset, 2*sum)
	if off < 0 {
		off += 2 * sum
	}
	i, on := 0, true
	for off >= max(0, s.dash[i]) {
		off -= max(0, s.dash[i])
		i, on = (i+1)%len(s.dash), !on
	}
	left := max(0, s.dash[i]) - off
	startOn := on
	var out []polyline
	var cur []strokePoint
	if on {
		cur = append(cur, strokePoint{x: pts[0].x, y: pts[0].y, smooth: pts[0].smooth})
	}
	for k := 1; k < len(pts); k++ {
		a, b := pts[k-1], pts[k]
		seg := math.Hypot(b.x-a.x, b.y-a.y)
		if seg == 0 {
			continue
		}
		dx, dy := (b.x-a.x)/seg, (b.y-a.y)/seg
		at := 0.0
		for seg-at > left {
			at += left
			p := strokePoint{x: a.x + dx*at, y: a.y + dy*at}
			if on {
				cur = append(cur, p)
				out = append(out, polyline{pts: cur})
				cur = nil
			} else {
				// The point after it gives a dash of no length its
				// direction.
				cur = []strokePoint{p}
				if s.dash[(i+1)%len(s.dash)] <= 0 {
					e := 1e-6 * max(1, s.half)
					cur = append(cur, strokePoint{x: p.x + dx*e, y: p.y + dy*e})
				}
			}
			i, on = (i+1)%len(s.dash), !on
			left = max(0, s.dash[i])
		}
		left -= seg - at
		if on {
			cur = append(cur, b)
		}
	}
	if on && len(cur) > 1 {
		if l.closed && startOn && len(out) > 0 {
			// The last dash goes on in the first one.
			out[0].pts = append(cur, out[0].pts[1:]...)
		} else if l.closed && startOn {
			return []polyline{l}
		} else {
			out = append(out, polyline{pts: cur})
		}
	}
	return out
}

// outline calls f with the points of the closed polygons that the stroke of
// l fills by the nonzero rule.
func (s *strokeStyle) outline(l polyline, f func(x, y float64, move bool)) {
	// Points that are the same have no direction.
	var pts []strokePoint
	for _, p := range l.pts {
		if n := len(pts); n > 0 && pts[n-1].x == p.x && pts[n-1].y == p.y {
			pts[n-1].smooth = pts[n-1].smooth && p.smooth
			continue
		}
		pts = append(pts, p)
	}
	if n := len(pts); l.closed && n > 1 && pts[0].x == pts[n-1].x && pts[0].y == pts[n-1].y {
		pts = pts[:n-1]
	}
	h := s.half
	if len(pts) == 1 {
		// Of no length, it has only its caps.
		p := pts[0]
		switch s.cap {
		case capSquare:
			f(p.x-h, p.y-h, true)
			f(p.x+h, p.y-h, false)
			f(p.x+h, p.y+h, false)
			f(p.x-h, p.y+h, false)
		case capRound:
			f(p.x+h, p.y, true)
			s.arc(p, h, 0, 2*math.Pi, f)
		}
		return
	}
	if len(pts) < 2 {
		return
	}
	if l.closed && len(pts) > 2 {
		s.side(pts, true, true, f)
		s.side(reversed(pts), true, true, f)
		return
	}
	if l.closed {
		// There and back again.
		pts = append(pts, pts[0])
	}
	s.side(pts, false, true, f)
	s.end(pts[len(pts)-2], pts[len(pts)-1], f)
	back := reversed(pts)
	s.side(back, false, false, f)
	s.end(back[len(back)-2], back[len(back)-1], f)
}

func reversed(pts []strokePoint) []strokePoint {
	out := make([]strokePoint, len(pts))
	for i, p := range pts {
		out[len(pts)-1-i] = p
	}
	return out
}

// arc adds the points of the arc of radius r around p from the angle a on
// over the angle by, without its ends.
func (s *strokeStyle) arc(p strokePoint, r, a, by float64, f func(x, y float64, move bool)) {
	step := 2 * math.Acos(max(0, 1-0.01/max(r, 0.01)))
	n := int(min(1000, math.Ceil(math.Abs(by)/step)))
	for i := 1; i < n; i++ {
		sin, cos := math.Sincos(a + by*float64(i)/float64(n))
		f(p.x+r*cos, p.y+r*sin, false)
	}
}

// end adds the cap at the point b of the line from a, between its two
// sides.
func (s *strokeStyle) end(a, b strokePoint, f func(x, y float64, move bool)) {
	l := math.Hypot(b.x-a.x, b.y-a.y)
	dx, dy := (b.x-a.x)/l*s.half, (b.y-a.y)/l*s.half
	switch s.cap {
	case capSquare:
		f(b.x-dy+dx, b.y+dx+dy, false)
		f(b.x+dy+dx, b.y-dx+dy, false)
	case capRound:
		s.arc(b, s.half, math.Atan2(dx, -dy), -math.Pi, f)
	}
}

// side adds the line beside pts at half of the width, on the side that the
// x axis has the y axis on. With closed the last point is followed by the
// first one; with move it starts a polygon.
func (s *strokeStyle) side(pts []strokePoint, closed, move bool, f func(x, y float64, move bool)) {
	add := func(x, y float64) {
		f(x, y, move)
		move = false
	}
	join := func(x, y float64, m bool) { add(x, y) }
	h, n := s.half, len(pts)
	// The direction and length of the line from each point to the next.
	type line struct{ dx, dy, l float64 }
	lines := make([]line, n)
	for i, p := range pts {
		q := pts[(i+1)%n]
		l := math.Hypot(q.x-p.x, q.y-p.y)
		if l > 0 {
			lines[i] = line{(q.x - p.x) / l, (q.y - p.y) / l, l}
		}
	}
	for i, p := range pts {
		a, b := lines[(i+n-1)%n], lines[i]
		if !closed && i == 0 {
			add(p.x-b.dy*h, p.y+b.dx*h)
			continue
		}
		if !closed && i == n-1 {
			add(p.x-a.dy*h, p.y+a.dx*h)
			continue
		}
		cross, dot := a.dx*b.dy-a.dy*b.dx, a.dx*b.dx+a.dy*b.dy
		// Where the lines beside the two meet.
		mx, my := -(a.dy+b.dy)*h/(1+dot), (a.dx+b.dx)*h/(1+dot)
		if cross > 0 {
			// The inner side of the turn.
			if t := h * cross / (1 + dot); t <= min(a.l, b.l)/2 {
				add(p.x+mx, p.y+my)
				continue
			}
			add(p.x-a.dy*h, p.y+a.dx*h)
			add(p.x, p.y)
			add(p.x-b.dy*h, p.y+b.dx*h)
			continue
		}
		if cross == 0 && dot > 0 {
			add(p.x-a.dy*h, p.y+a.dx*h)
			continue
		}
		style := s.join
		if p.smooth {
			style = joinRound
		}
		// The length of the miter in half widths: one over the cosine of
		// half of the turn.
		ml := math.Inf(1)
		if dot > -1 {
			ml = math.Sqrt(2 / (1 + dot))
		}
		if (style == joinMiter || style == joinMiterClip) && ml <= s.miter {
			add(p.x+mx, p.y+my)
			continue
		}
		add(p.x-a.dy*h, p.y+a.dx*h)
		switch style {
		case joinRound:
			by := -math.Acos(max(-1, min(1, dot)))
			s.arc(p, h, math.Atan2(a.dx, -a.dy), by, join)
		case joinMiterClip:
			// The lines go on to where the miter is as long as it may be.
			c := 1 / ml // the cosine of half of the turn
			if sin := math.Sqrt(max(0, 1-c*c)); s.miter > c && sin > 0 {
				t := (s.miter - c) / sin * h
				add(p.x-a.dy*h+a.dx*t, p.y+a.dx*h+a.dy*t)
				add(p.x-b.dy*h-b.dx*t, p.y+b.dx*h-b.dy*t)
			}
		}
		add(p.x-b.dy*h, p.y+b.dx*h)
	}
}
