package engine

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/maussoft/web4win/internal/css"
)

// CSS Motion Path 1: offset-path moves a box along a path and turns it
// with the path, as a transform between those of rotate and scale and
// that of transform.

// Motion is a value of offset-path other than none: a ray, a basic shape
// (also path()), a reference to an SVG shape, or the box of the
// containing block.
type Motion struct {
	ray   *rayPath
	shape *basicShape
	url   string
	box   string // the <coord-box>, "" for border-box
}

// rayPath is a ray(): its angle in degrees, its size keyword, contain and
// its start, nil for that of offset-position.
type rayPath struct {
	angle   float64
	size    string
	contain bool
	at      *[2]css.Length
}

// motionCB is the containing block that the path of a box is in: the box
// that makes it, or the initial containing block when that is nil.
type motionCB struct {
	box *Box
	icb Rect
	// The path of the SVG shape that url() refers to, in user units of
	// the reference box; nil when it refers to no shape, which is a path
	// of one point, at the top left of the box.
	url []pathCmd
	// user tells that the box is an SVG element without a CSS box: icb
	// is its viewport, and path() is in its user space.
	user bool
}

func coordBoxKW(w string) bool {
	switch w {
	case "content-box", "padding-box", "border-box", "fill-box", "stroke-box", "view-box":
		return true
	}
	return false
}

// parseOffsetPath parses a value of offset-path.
func (s *Style) parseOffsetPath(v, baseURL string) (*Motion, bool) {
	if strings.EqualFold(strings.TrimSpace(v), "none") {
		return nil, true
	}
	f := css.Fields(v)
	if len(f) == 0 || len(f) > 2 {
		return nil, false
	}
	m := &Motion{}
	has := false
	for _, w := range f {
		lw := strings.ToLower(w)
		if coordBoxKW(lw) {
			if m.box != "" {
				return nil, false
			}
			m.box = lw
			continue
		}
		if has {
			return nil, false
		}
		has = true
		if u := css.URL(w); u != "" || strings.HasPrefix(lw, "url(") {
			if u == "" {
				return nil, false
			}
			m.url = resolveURL(baseURL, u)
			continue
		}
		name, args, ok := css.Func(w)
		if !ok {
			return nil, false
		}
		if strings.EqualFold(name, "ray") {
			r, ok := s.parseRay(args)
			if !ok {
				return nil, false
			}
			m.ray = r
			continue
		}
		sh, ok := s.parseBasicShape(w)
		if !ok {
			return nil, false
		}
		m.shape = sh
	}
	return m, true
}

// parseRay parses the arguments of ray().
func (s *Style) parseRay(args string) (*rayPath, bool) {
	f := css.Fields(args)
	r := &rayPath{}
	hasAngle := false
	for i := 0; i < len(f); i++ {
		lw := strings.ToLower(f[i])
		switch {
		case lw == "closest-side" || lw == "closest-corner" || lw == "farthest-side" || lw == "farthest-corner" || lw == "sides":
			if r.size != "" {
				return nil, false
			}
			r.size = lw
		case lw == "contain":
			if r.contain {
				return nil, false
			}
			r.contain = true
		case lw == "at":
			if r.at != nil || i+1 >= len(f) {
				return nil, false
			}
			x, y, ok := s.parseBgPos(f[i+1:])
			if !ok {
				return nil, false
			}
			r.at = &[2]css.Length{x, y}
			i = len(f)
		default:
			a, ok := rotateAngle(lw)
			if !ok || hasAngle {
				return nil, false
			}
			r.angle, hasAngle = a, true
		}
	}
	if !hasAngle {
		return nil, false
	}
	if r.size == "" {
		r.size = "closest-side"
	}
	return r, true
}

// rotateAngle parses an angle in degrees, without wrapping it.
func rotateAngle(v string) (float64, bool) {
	if d, ok := css.EvalMath(v, nil); ok && d.Unit == "deg" {
		return d.V, true
	}
	return 0, false
}

// setOffset sets one of the offset properties, or the offset shorthand.
func (s *Style) setOffset(prop, v, baseURL string) {
	lv := strings.ToLower(strings.TrimSpace(v))
	switch prop {
	case "offset-path":
		if m, ok := s.parseOffsetPath(v, baseURL); ok {
			s.Motion = m
		}
	case "offset-distance":
		if l, ok := s.lengthPct(strings.TrimSpace(v)); ok {
			s.OffsetDistance = l
		}
	case "offset-position":
		if p, ok := s.parseOffsetPos(lv, v, true); ok {
			s.OffsetPos = p
		}
	case "offset-anchor":
		if p, ok := s.parseOffsetPos(lv, v, false); ok {
			s.OffsetAnchor = p
		}
	case "offset-rotate":
		if r, ok := parseOffsetRotate(lv); ok {
			s.OffsetRotate = r
		}
	case "offset":
		s.setOffsetShorthand(v, baseURL)
	}
}

// OffsetPos is a value of offset-position or offset-anchor: normal (only
// of offset-position), auto or a position.
type OffsetPos struct {
	Auto, Set bool // auto; a position, else normal or for offset-anchor auto
	X, Y      css.Length
}

func (s *Style) parseOffsetPos(lv, v string, normal bool) (OffsetPos, bool) {
	switch {
	case lv == "auto":
		return OffsetPos{Auto: true}, true
	case lv == "normal" && normal:
		return OffsetPos{}, true
	}
	x, y, ok := s.parseBgPos(css.Fields(v))
	if !ok {
		return OffsetPos{}, false
	}
	return OffsetPos{Set: true, X: x, Y: y}, true
}

// OffsetRotate is offset-rotate: auto or reverse (with Fixed false) plus
// an angle.
type OffsetRotate struct {
	Fixed, Reverse bool
	Angle          float64
}

func parseOffsetRotate(lv string) (OffsetRotate, bool) {
	var r OffsetRotate
	kw, angle := false, false
	for _, w := range css.Fields(lv) {
		switch w {
		case "auto", "reverse":
			if kw {
				return r, false
			}
			kw, r.Reverse = true, w == "reverse"
		default:
			a, ok := rotateAngle(w)
			if !ok || angle {
				return r, false
			}
			angle, r.Angle = true, a
		}
	}
	if !kw && !angle {
		return r, false
	}
	r.Fixed = !kw
	return r, true
}

// setOffsetShorthand sets offset: [ <offset-position>? [ <offset-path>
// [ <offset-distance> || <offset-rotate> ]? ]? ]! [ / <offset-anchor> ]?
func (s *Style) setOffsetShorthand(v, baseURL string) {
	parts := css.SplitTop(v, '/')
	if len(parts) > 2 {
		return
	}
	anchor := OffsetPos{}
	if len(parts) == 2 {
		a, ok := s.parseOffsetPos(strings.ToLower(strings.TrimSpace(parts[1])), parts[1], false)
		if !ok {
			return
		}
		anchor = a
	}
	f := css.Fields(parts[0])
	isPath := func(w string) bool {
		lw := strings.ToLower(w)
		if lw == "none" || coordBoxKW(lw) || strings.HasPrefix(lw, "url(") {
			return true
		}
		_, _, ok := css.Func(w)
		return ok && !css.IsMathFunc(strings.ToLower(strings.SplitN(lw, "(", 2)[0]))
	}
	i := 0
	for i < len(f) && !isPath(f[i]) {
		i++
	}
	pos := OffsetPos{}
	if i > 0 {
		p, ok := s.parseOffsetPos(strings.ToLower(strings.Join(f[:i], " ")), strings.Join(f[:i], " "), true)
		if !ok {
			return
		}
		pos = p
	}
	j := i
	for j < len(f) && isPath(f[j]) && j-i < 2 {
		j++
	}
	var m *Motion
	if j > i {
		mm, ok := s.parseOffsetPath(strings.Join(f[i:j], " "), baseURL)
		if !ok {
			return
		}
		m = mm
	} else if i == 0 {
		return
	}
	dist := css.Length{}
	rot := OffsetRotate{}
	var rotWords []string
	distSet := false
	for _, w := range f[j:] {
		if m == nil {
			return
		}
		if l, ok := s.lengthPct(w); ok && !distSet {
			dist, distSet = l, true
			continue
		}
		rotWords = append(rotWords, strings.ToLower(w))
	}
	if len(rotWords) > 0 {
		r, ok := parseOffsetRotate(strings.Join(rotWords, " "))
		if !ok {
			return
		}
		rot = r
	}
	s.Motion, s.OffsetPos, s.OffsetDistance, s.OffsetRotate, s.OffsetAnchor = m, pos, dist, rot, anchor
}

// copyOffset copies an offset property from p, for inherit and initial.
func (s *Style) copyOffset(prop string, p *Style) {
	switch prop {
	case "offset-path":
		s.Motion = p.Motion
	case "offset-distance":
		s.OffsetDistance = p.OffsetDistance
	case "offset-position":
		s.OffsetPos = p.OffsetPos
	case "offset-anchor":
		s.OffsetAnchor = p.OffsetAnchor
	case "offset-rotate":
		s.OffsetRotate = p.OffsetRotate
	case "offset":
		s.Motion, s.OffsetPos, s.OffsetDistance, s.OffsetRotate, s.OffsetAnchor = p.Motion, p.OffsetPos, p.OffsetDistance, p.OffsetRotate, p.OffsetAnchor
	}
}

// motionPath is a path flattened to lines, with whether it is closed.
// curved marks the points made of curves, where the path has no corner
// unless its lines turn sharply there.
type motionPath struct {
	pts    []Point
	curved []bool
	closed bool
}

// length returns the length of the path.
func (mp motionPath) length() float64 {
	n := 0.0
	for i := 1; i < len(mp.pts); i++ {
		n += math.Hypot(mp.pts[i].X-mp.pts[i-1].X, mp.pts[i].Y-mp.pts[i-1].Y)
	}
	return n
}

// chordDir returns the direction of the line from a to b in degrees.
func chordDir(a, b Point) float64 { return math.Atan2(b.Y-a.Y, b.X-a.X) * 180 / math.Pi }

// angleDiff returns b-a in (-180, 180].
func angleDiff(a, b float64) float64 {
	d := math.Mod(b-a, 360)
	if d > 180 {
		d -= 360
	} else if d <= -180 {
		d += 360
	}
	return d
}

// tangent returns the direction of the path at its point i when that is
// on a curve: between those of the lines on either side.
func (mp motionPath) tangent(i int) (float64, bool) {
	if i >= len(mp.curved) || !mp.curved[i] {
		return 0, false
	}
	n := len(mp.pts)
	prev, next := i-1, i+1
	if mp.closed && n > 2 {
		if i == 0 {
			prev = n - 2
		}
		if i == n-1 {
			next = 1
		}
	}
	if prev < 0 || next >= n {
		return 0, false
	}
	in, out := chordDir(mp.pts[prev], mp.pts[i]), chordDir(mp.pts[i], mp.pts[next])
	turn := angleDiff(in, out)
	if math.Abs(turn) > 20 {
		return 0, false
	}
	return in + turn/2, true
}

// at returns the point at the distance d along the path and the direction
// of the path there, in degrees clockwise from the x axis.
func (mp motionPath) at(d float64) (Point, float64) {
	if len(mp.pts) == 0 {
		return Point{}, 0
	}
	last := 0.0
	for i := 1; i < len(mp.pts); i++ {
		a, b := mp.pts[i-1], mp.pts[i]
		n := math.Hypot(b.X-a.X, b.Y-a.Y)
		if n == 0 {
			continue
		}
		last = chordDir(a, b)
		if d <= n {
			t := d / n
			// On a curve the direction turns along the line, from the
			// tangent at one end to that at the other.
			da, db := last, last
			if v, ok := mp.tangent(i - 1); ok {
				da = v
			}
			if v, ok := mp.tangent(i); ok {
				db = v
			}
			return Point{a.X + (b.X-a.X)*t, a.Y + (b.Y-a.Y)*t}, da + angleDiff(da, db)*t
		}
		d -= n
	}
	return mp.pts[len(mp.pts)-1], last
}

// motionSink flattens a path, keeping the subpaths in one list of points
// and whether the last is closed, and which points are on curves.
type motionSink struct {
	flattener
	closed bool
	start  Point
	curved []bool
}

func (m *motionSink) mark(from int) {
	for len(m.curved) < from {
		m.curved = append(m.curved, false)
	}
	for len(m.curved) < len(m.cur) {
		m.curved = append(m.curved, true)
	}
}

func (m *motionSink) cubeTo(from, c1, c2, to Point) {
	n := len(m.cur)
	m.flattener.cubeTo(from, c1, c2, to)
	m.mark(n)
}

func (m *motionSink) quadTo(from, c1, to Point) {
	n := len(m.cur)
	m.flattener.quadTo(from, c1, to)
	m.mark(n)
}

func (m *motionSink) arcTo(from Point, rx, ry, rot float64, large, sweep bool, to Point) {
	n := len(m.cur)
	m.flattener.arcTo(from, rx, ry, rot, large, sweep, to)
	m.mark(n)
}

// path returns the path made.
func (m *motionSink) path() motionPath {
	m.mark(len(m.cur))
	c := m.curved[:len(m.cur)]
	// The start of a closed path is on a curve when its end is.
	if m.closed && len(c) > 1 && c[len(c)-2] {
		c[0], c[len(c)-1] = true, true
	}
	return motionPath{pts: m.cur, curved: c, closed: m.closed}
}

func (m *motionSink) moveTo(p Point) {
	// A move starts a new subpath; the path runs on from it.
	m.closed = false
	m.start = Point{m.r.X + p.X, m.r.Y + p.Y}
	m.add(p)
}

func (m *motionSink) closePath() {
	if len(m.cur) > 0 {
		m.cur = append(m.cur, m.start)
	}
	m.closed = true
}

// ellipsePoints returns an ellipse as a closed path from its rightmost
// point, clockwise on the page.
func ellipsePoints(cx, cy, rx, ry float64) motionPath {
	n := int(min(1024, max(64, (rx+ry)*2)))
	pts := make([]Point, n+1)
	for i := range pts {
		a := 2 * math.Pi * float64(i) / float64(n)
		pts[i] = Point{cx + rx*math.Cos(a), cy + ry*math.Sin(a)}
	}
	pts[n] = pts[0]
	curved := make([]bool, n+1)
	for i := range curved {
		curved[i] = true
	}
	return motionPath{pts: pts, curved: curved, closed: true}
}

// motionRef returns the reference box of the path of b: the coord-box of
// the box that makes its containing block, or the initial containing
// block.
func motionRef(b *Box) (Rect, Radii, []Point) {
	cb := b.motion
	if cb.box == nil {
		return cb.icb, Radii{}, nil
	}
	k := cb.box
	g := bgBox{r: k.borderBox(), bw: k.b, pad: k.p, radii: usedRadii(k.st, k.borderBox()), shape: k.st.cornerShapes()}
	gm := geom{g: g, margin: k.m}
	box := cssBox(b.st.Motion.box)
	r, rad := gm.refBox(box)
	var outline []Point
	if g.shape != nil && !g.radii.zero() {
		// Corners with shapes.
		outline = gm.refPath(box)
	}
	return r, rad, outline
}

// motionOffset returns the transform that offset-path gives the box b,
// whose transform has the reference box bb and the origin o, in
// coordinates from that origin; false when it has none.
func motionOffset(b *Box, bb Rect, o [3]float64) (matrix4, bool) {
	st := b.st
	m := st.Motion
	if m == nil || b.motion == nil {
		return identity4, false
	}
	// The anchor, from the top left of bb.
	anchor := Point{o[0], o[1]}
	if st.OffsetAnchor.Set {
		anchor = Point{st.OffsetAnchor.X.Resolve(bb.W), st.OffsetAnchor.Y.Resolve(bb.H)}
	}
	ref, refRad, outline := motionRef(b)
	var p Point
	var dir float64
	switch {
	case m.ray != nil:
		r := m.ray
		// The start: at, offset-position, or the centre of the box.
		start := Point{ref.X + ref.W/2, ref.Y + ref.H/2}
		switch {
		case r.at != nil:
			start = Point{ref.X + r.at[0].Resolve(ref.W), ref.Y + r.at[1].Resolve(ref.H)}
		case st.OffsetPos.Auto:
			start = Point{bb.X, bb.Y}
		case st.OffsetPos.Set:
			start = Point{ref.X + st.OffsetPos.X.Resolve(ref.W), ref.Y + st.OffsetPos.Y.Resolve(ref.H)}
		}
		rad := r.angle * math.Pi / 180
		sin, cos := math.Sin(rad), -math.Cos(rad)
		length := rayLength(r, start, sin, cos, ref)
		if r.contain {
			// The ray is shorter by half the larger side of the box,
			// which stays on it.
			length = max(0, length-max(bb.W, bb.H)/2)
		}
		d := st.OffsetDistance.Resolve(length)
		if r.contain {
			d = min(max(d, -length), length)
		}
		p = Point{start.X + d*sin, start.Y + d*cos}
		dir = r.angle - 90
	default:
		var mp motionPath
		if sh := m.shape; sh != nil {
			if (sh.kind == "circle" || sh.kind == "ellipse") && !sh.atSet && (st.OffsetPos.Auto || st.OffsetPos.Set) {
				// Without at, the centre is at offset-position: auto
				// is the top left of the box.
				c := *sh
				if st.OffsetPos.Auto {
					c.at = [2]css.Length{css.Px(bb.X - ref.X), css.Px(bb.Y - ref.Y)}
				} else {
					c.at = [2]css.Length{st.OffsetPos.X, st.OffsetPos.Y}
				}
				sh = &c
			}
			pb := bb
			if b.motion.user {
				pb = ref
			}
			mp = shapeMotionPath(sh, ref, pb)
		} else if m.url == "" {
			// The outline of the box itself, from its top left.
			mp = outlineMotionPath(ref, refRad, outline)
		} else if b.motion.url != nil {
			ms := &motionSink{flattener: flattener{r: ref}}
			walkPath(b.motion.url, ref, ms)
			mp = ms.path()
		} else {
			mp = motionPath{pts: []Point{{bb.X, bb.Y}}}
		}
		if len(mp.pts) == 0 {
			return identity4, false
		}
		n := mp.length()
		d := st.OffsetDistance.Resolve(n)
		if mp.closed && n > 0 {
			d = math.Mod(d, n)
			if d < 0 {
				d += n
			}
		} else {
			d = min(max(d, 0), n)
		}
		p, dir = mp.at(d)
	}
	angle := st.OffsetRotate.Angle
	if !st.OffsetRotate.Fixed {
		angle += dir
		if st.OffsetRotate.Reverse {
			angle += 180
		}
	}
	// p is on the page; the anchor goes there, turned about it.
	px, py := p.X-bb.X, p.Y-bb.Y
	t := translation3D(px-o[0], py-o[1], 0).then(rotation2D(angle).matrix4()).then(translation3D(o[0]-anchor.X, o[1]-anchor.Y, 0))
	return t, true
}

// shapeMotionPath returns the path of a basic shape in the reference box
// ref; that of path() is from the top left of the box bb itself.
func shapeMotionPath(sh *basicShape, ref, bb Rect) motionPath {
	switch sh.kind {
	case "circle", "ellipse":
		cx, cy, rx, ry, ok := sh.ellipse(ref)
		if !ok {
			// Without radii, the path is its centre.
			return motionPath{pts: []Point{{ref.X + sh.at[0].Resolve(ref.W), ref.Y + sh.at[1].Resolve(ref.H)}}}
		}
		return ellipsePoints(cx, cy, rx, ry)
	case "inset":
		ir, rad, ok := sh.insetRect(ref)
		if !ok {
			return motionPath{}
		}
		return outlineMotionPath(ir, rad, nil)
	case "polygon":
		paths, _ := sh.paths(ref)
		if len(paths) == 0 || len(paths[0]) == 0 {
			return motionPath{}
		}
		pts := paths[0]
		return motionPath{pts: append(pts, pts[0]), closed: true}
	}
	// path() and shape(): path() from the top left of the box, shape()
	// in ref.
	r := ref
	if sh.kind == "path" {
		r = Rect{bb.X, bb.Y, ref.W, ref.H}
	}
	ms := &motionSink{flattener: flattener{r: r}}
	walkPath(sh.cmds, r, ms)
	return ms.path()
}

// rayLength returns the length of a ray from start in the direction sin,
// cos in the reference box ref, for the size keyword of r.
func rayLength(r *rayPath, start Point, sin, cos float64, ref Rect) float64 {
	dl, dr := math.Abs(start.X-ref.X), math.Abs(ref.Right()-start.X)
	dt, db := math.Abs(start.Y-ref.Y), math.Abs(ref.Bottom()-start.Y)
	switch r.size {
	case "closest-side":
		return min(dl, dr, dt, db)
	case "farthest-side":
		return max(dl, dr, dt, db)
	case "closest-corner":
		return math.Hypot(min(dl, dr), min(dt, db))
	case "farthest-corner":
		return math.Hypot(max(dl, dr), max(dt, db))
	case "sides":
		// To where the ray leaves the box; nothing from outside it.
		if start.X < ref.X || start.X > ref.Right() || start.Y < ref.Y || start.Y > ref.Bottom() {
			return 0
		}
		t := math.Inf(1)
		if sin > 1e-12 {
			t = min(t, (ref.Right()-start.X)/sin)
		} else if sin < -1e-12 {
			t = min(t, (ref.X-start.X)/sin)
		}
		if cos > 1e-12 {
			t = min(t, (ref.Bottom()-start.Y)/cos)
		} else if cos < -1e-12 {
			t = min(t, (ref.Y-start.Y)/cos)
		}
		if math.IsInf(t, 1) {
			return 0
		}
		return t
	}
	return 0
}

// setMotionCB keeps the containing block of the box b with offset-path.
func (l *layouter) setMotionCB(b *Box) {
	icb := Rect{0, 0, l.vw, l.vh}
	if b.st.outOfFlow() {
		_, k := l.containingBlockOf(b)
		b.motion = &motionCB{box: k, icb: icb}
		return
	}
	k := cbParent(b)
	for k != nil && k.kind == kInline {
		k = k.parent
	}
	b.motion = &motionCB{box: k, icb: icb}
	if u := b.st.Motion.url; u != "" {
		n, _ := (&painter{l: l}).svgRef(u)
		b.motion.url = svgShapePath(n)
	}
}

// svgShapePath returns the path of the SVG shape n, nil when it is not
// one.
func svgShapePath(n *html.Node) []pathCmd {
	if n == nil {
		return nil
	}
	num := func(k string) float64 { return svgNum(attrVal(n, k)) }
	f := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
	var d string
	switch n.Data {
	case "path":
		d = attrVal(n, "d")
	case "rect":
		x, y, w, h := num("x"), num("y"), num("width"), num("height")
		d = "M" + f(x) + " " + f(y) + "h" + f(w) + "v" + f(h) + "h" + f(-w) + "z"
	case "circle", "ellipse":
		cx, cy := num("cx"), num("cy")
		rx, ry := num("rx"), num("ry")
		if n.Data == "circle" {
			rx, ry = num("r"), num("r")
		}
		if rx <= 0 || ry <= 0 {
			return nil
		}
		// From the rightmost point, clockwise.
		arc := "A" + f(rx) + " " + f(ry) + " 0 1 1 "
		d = "M" + f(cx+rx) + " " + f(cy) + arc + f(cx-rx) + " " + f(cy) + arc + f(cx+rx) + " " + f(cy) + "z"
	case "line":
		d = "M" + f(num("x1")) + " " + f(num("y1")) + "L" + f(num("x2")) + " " + f(num("y2"))
	case "polyline", "polygon":
		d = "M" + attrVal(n, "points")
		if n.Data == "polygon" {
			d += "z"
		}
	default:
		return nil
	}
	cmds, _ := parsePathData(d)
	return cmds
}

// outlineMotionPath returns the outline of the rectangle r with the
// corners rad, or pts when that has shaped corners, as a path that starts
// where the top side starts, after the top left corner, and runs
// clockwise.
func outlineMotionPath(r Rect, rad Radii, pts []Point) motionPath {
	if pts == nil {
		pts = roundPath(r, rad)
	} else {
		pts = slices.Clone(pts)
	}
	start := Point{r.X + fitRadii(rad, r)[0][0], r.Y}
	best, bi := math.Inf(1), 0
	for i, p := range pts {
		if d := math.Hypot(p.X-start.X, p.Y-start.Y); d < best {
			best, bi = d, i
		}
	}
	pts = append(pts[bi:], pts[:bi]...)
	return motionPath{pts: append(pts, pts[0]), closed: true}
}
