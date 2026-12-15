package engine

import (
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// ClipPath is a value of clip-path other than none: a basic shape in a
// reference box, the box itself, or a reference to an SVG <clipPath>.
type ClipPath struct {
	shape *basicShape
	box   string // the reference box, "" for the default
	url   string // url(): an SVG <clipPath>, by its URL
}

// basicShape is a basic shape of CSS Shapes, its lengths resolved when it
// is drawn, against its reference box.
type basicShape struct {
	kind    string        // inset, circle, ellipse, polygon or path
	inset   [4]css.Length // inset: top, right, bottom and left
	radius  [2]css.Length // circle (the first), ellipse
	radKW   [2]string     // closest-side, farthest-side, closest-corner or farthest-corner instead
	at      [2]css.Length // the center of a circle or ellipse
	atSet   bool          // given with at, not the default centre
	round   *[4][2]css.Length
	pts     []css.Length // polygon: x and y in turn
	rounded css.Length   // polygon: round
	evenOdd bool
	cmds    []pathCmd // path() and shape()
	// rect() and xywh() are insets, some of which are of the opposite
	// edge: right and bottom from the left and top for rect(), the
	// width and height for xywh().
	rect, xywh bool
}

// pathCmd is a command of a path, of path() or shape(): op is one of
// MLHVCSQTAZ, with the end point p, control points c1 and c2 and the arc
// parameters. A control point is at its anchor plus its own offset:
// "start" (the current point), "end" (the end point) or "origin" (the
// top left of the reference box).
type pathCmd struct {
	op           byte
	rel          bool
	p, c1, c2    [2]css.Length
	a1, a2       string
	r            [2]css.Length
	oneR         bool // one arc radius: a percentage is of the diagonal of the box
	rot          float64
	large, sweep bool
	// H and V of shape() to a keyword of the other axis: p's other
	// coordinate is ignored.
}

// parseClipPath parses a value of clip-path.
func (s *Style) parseClipPath(v, baseURL string) (*ClipPath, bool) {
	lv := strings.ToLower(strings.TrimSpace(v))
	if lv == "none" {
		return nil, true
	}
	f := css.Fields(v)
	if len(f) == 1 {
		if u := css.URL(f[0]); u != "" || strings.HasPrefix(strings.ToLower(f[0]), "url(") {
			return &ClipPath{url: resolveURL(baseURL, u)}, true
		}
	}
	if len(f) == 0 || len(f) > 2 {
		return nil, false
	}
	cp := &ClipPath{}
	for _, w := range f {
		lw := strings.ToLower(w)
		if clipBoxKW(lw) {
			if cp.box != "" {
				return nil, false
			}
			cp.box = lw
			continue
		}
		if cp.shape != nil {
			return nil, false
		}
		sh, ok := s.parseBasicShape(w)
		if !ok {
			return nil, false
		}
		cp.shape = sh
	}
	return cp, true
}

// clipBoxKW tells whether w is a <geometry-box> of clip-path.
func clipBoxKW(w string) bool {
	switch w {
	case "margin-box", "border-box", "padding-box", "content-box", "fill-box", "stroke-box", "view-box", "half-border-box":
		return true
	}
	return false
}

// parseBasicShape parses a basic shape function.
func (s *Style) parseBasicShape(v string) (*basicShape, bool) {
	name, args, ok := css.Func(v)
	if !ok {
		return nil, false
	}
	f := css.Fields(args)
	sh := &basicShape{kind: name}
	switch name {
	case "inset", "rect", "xywh":
		sh.kind = "inset"
		sh.rect, sh.xywh = name == "rect", name == "xywh"
		var ls []css.Length
		i := 0
		for ; i < len(f) && !strings.EqualFold(f[i], "round"); i++ {
			if name == "rect" && strings.EqualFold(f[i], "auto") {
				ls = append(ls, css.Auto)
				continue
			}
			l, ok := s.lengthPct(f[i])
			if !ok {
				return nil, false
			}
			ls = append(ls, l)
		}
		switch {
		case name == "inset" && (len(ls) < 1 || len(ls) > 4):
			return nil, false
		case name != "inset" && len(ls) != 4:
			return nil, false
		case name == "xywh" && (negLength(ls[2]) || negLength(ls[3])):
			return nil, false
		}
		sh.inset = fourSides(ls)
		if i < len(f) {
			rad, ok := s.parseRadii(f[i+1:])
			if !ok {
				return nil, false
			}
			sh.round = &rad
		}
	case "circle", "ellipse":
		n := 1
		if name == "ellipse" {
			n = 2
		}
		sh.at = [2]css.Length{css.Pct(50), css.Pct(50)}
		sh.radKW = [2]string{"closest-side", "closest-side"}
		i := 0
		var radii int
		for ; i < len(f) && !strings.EqualFold(f[i], "at"); i++ {
			if radii == n {
				return nil, false
			}
			switch lw := strings.ToLower(f[i]); lw {
			case "closest-side", "farthest-side", "closest-corner", "farthest-corner":
				sh.radKW[radii] = lw
			default:
				l, ok := s.lengthPct(f[i])
				if !ok || negLength(l) {
					return nil, false
				}
				sh.radius[radii], sh.radKW[radii] = l, ""
			}
			radii++
		}
		if radii != 0 && radii != n {
			return nil, false
		}
		if i < len(f) {
			x, y, ok := s.parseBgPos(f[i+1:])
			if !ok {
				return nil, false
			}
			sh.at, sh.atSet = [2]css.Length{x, y}, true
		}
	case "polygon":
		g := css.Groups(f)
		if len(g) > 0 && len(g[0]) > 0 && !s.isLengthPct(g[0][0]) {
			// A fill rule and a rounding radius first.
			head := g[0]
			if len(head) > 0 && (strings.EqualFold(head[0], "evenodd") || strings.EqualFold(head[0], "nonzero")) {
				sh.evenOdd = strings.EqualFold(head[0], "evenodd")
				head = head[1:]
			}
			if len(head) == 2 && strings.EqualFold(head[0], "round") {
				l, ok := s.lengthPct(head[1])
				if !ok || negLength(l) {
					return nil, false
				}
				sh.rounded = l
				head = nil
			}
			if len(head) > 0 {
				return nil, false
			}
			g = g[1:]
		}
		if len(g) == 0 {
			return nil, false
		}
		for _, p := range g {
			if len(p) != 2 {
				return nil, false
			}
			x, ok1 := s.lengthPct(p[0])
			y, ok2 := s.lengthPct(p[1])
			if !ok1 || !ok2 {
				return nil, false
			}
			sh.pts = append(sh.pts, x, y)
		}
	case "path":
		g := css.Groups(f)
		if len(g) == 2 && len(g[0]) == 1 && (strings.EqualFold(g[0][0], "evenodd") || strings.EqualFold(g[0][0], "nonzero")) {
			sh.evenOdd = strings.EqualFold(g[0][0], "evenodd")
			g = g[1:]
		}
		if len(g) != 1 || len(g[0]) != 1 || g[0][0][0] != '"' && g[0][0][0] != '\'' {
			return nil, false
		}
		cmds, ok := parsePathData(css.Unquote(g[0][0]))
		if !ok {
			return nil, false
		}
		// The data is in CSS pixels.
		scaleLengths(reflect.ValueOf(&cmds).Elem(), s.scale)
		sh.cmds = cmds
	case "shape":
		if !s.parseShapeFunc(sh, f) {
			return nil, false
		}
	default:
		return nil, false
	}
	return sh, true
}

func negLength(l css.Length) bool { return l.Px < 0 && l.Pct <= 0 || l.Pct < 0 && l.Px <= 0 }

// fourSides expands one to four values, as margin does.
func fourSides(ls []css.Length) [4]css.Length {
	switch len(ls) {
	case 1:
		return [4]css.Length{ls[0], ls[0], ls[0], ls[0]}
	case 2:
		return [4]css.Length{ls[0], ls[1], ls[0], ls[1]}
	case 3:
		return [4]css.Length{ls[0], ls[1], ls[2], ls[1]}
	}
	return [4]css.Length{ls[0], ls[1], ls[2], ls[3]}
}

// parseRadii parses the value of border-radius in ws.
func (s *Style) parseRadii(ws []string) ([4][2]css.Length, bool) {
	t := *s
	t.Radius = [4][2]css.Length{{css.Px(-1)}}
	t.setRadius("border-radius", strings.Join(ws, " "))
	if t.Radius[0][0] == css.Px(-1) {
		return t.Radius, false
	}
	return t.Radius, true
}

// parseShapeFunc parses the arguments of shape().
func (s *Style) parseShapeFunc(sh *basicShape, f []string) bool {
	g := css.Groups(f)
	if len(g) < 2 {
		return false
	}
	head := g[0]
	if len(head) > 0 && (strings.EqualFold(head[0], "evenodd") || strings.EqualFold(head[0], "nonzero")) {
		sh.evenOdd = strings.EqualFold(head[0], "evenodd")
		head = head[1:]
	}
	if len(head) < 2 || !strings.EqualFold(head[0], "from") {
		return false
	}
	x, y, ok := s.parseBgPos(head[1:])
	if !ok {
		return false
	}
	sh.cmds = append(sh.cmds, pathCmd{op: 'M', p: [2]css.Length{x, y}})
	for _, c := range g[1:] {
		cmd, ok := s.parseShapeCmd(c)
		if !ok {
			return false
		}
		sh.cmds = append(sh.cmds, cmd)
	}
	return true
}

// parseShapeCmd parses a command of shape().
func (s *Style) parseShapeCmd(ws []string) (pathCmd, bool) {
	var c pathCmd
	if len(ws) == 0 {
		return c, false
	}
	name := strings.ToLower(ws[0])
	if name == "close" {
		return pathCmd{op: 'Z'}, len(ws) == 1
	}
	if len(ws) < 3 {
		return c, false
	}
	switch strings.ToLower(ws[1]) {
	case "to":
	case "by":
		c.rel = true
	default:
		return c, false
	}
	rest := ws[2:]
	// end returns the index of the first of the words that is one of kws.
	end := func(kws ...string) int {
		for i, w := range rest {
			for _, k := range kws {
				if strings.EqualFold(w, k) {
					return i
				}
			}
		}
		return len(rest)
	}
	// point parses a position (for to) or a coordinate pair (for by).
	point := func(ws []string, pos bool) ([2]css.Length, bool) {
		if pos {
			x, y, ok := s.parseBgPos(ws)
			return [2]css.Length{x, y}, ok
		}
		if len(ws) != 2 {
			return [2]css.Length{}, false
		}
		x, ok1 := s.lengthPct(ws[0])
		y, ok2 := s.lengthPct(ws[1])
		return [2]css.Length{x, y}, ok1 && ok2
	}
	// control parses a control point: a position, or a coordinate pair
	// from an anchor.
	control := func(ws []string) ([2]css.Length, string, bool) {
		anchor := "start"
		if !c.rel {
			anchor = "origin"
		}
		if n := len(ws); n >= 2 && strings.EqualFold(ws[n-2], "from") {
			switch a := strings.ToLower(ws[n-1]); a {
			case "start", "end", "origin":
				anchor = a
			default:
				return [2]css.Length{}, "", false
			}
			p, ok := point(ws[:n-2], false)
			return p, anchor, ok
		}
		if p, ok := point(ws, false); ok {
			return p, anchor, true
		}
		p, ok := point(ws, true)
		return p, "origin", ok
	}
	switch name {
	case "move", "line":
		c.op = 'M'
		if name == "line" {
			c.op = 'L'
		}
		p, ok := point(rest, !c.rel)
		c.p = p
		return c, ok
	case "hline", "vline":
		if len(rest) != 1 {
			return c, false
		}
		c.op = 'H'
		axis := 0
		if name == "vline" {
			c.op, axis = 'V', 1
		}
		w := strings.ToLower(rest[0])
		kw := map[string]css.Length{"center": css.Pct(50)}
		if axis == 0 {
			kw["left"], kw["right"], kw["x-start"], kw["x-end"] = css.Pct(0), css.Pct(100), css.Pct(0), css.Pct(100)
		} else {
			kw["top"], kw["bottom"], kw["y-start"], kw["y-end"] = css.Pct(0), css.Pct(100), css.Pct(0), css.Pct(100)
		}
		if l, ok := kw[w]; ok && !c.rel {
			c.p[axis] = l
			return c, true
		}
		l, ok := s.lengthPct(rest[0])
		c.p[axis] = l
		return c, ok
	case "curve", "smooth":
		i := end("with")
		p, ok := point(rest[:i], !c.rel)
		if !ok {
			return c, false
		}
		c.p = p
		if name == "smooth" {
			c.op = 'T'
			if i < len(rest) {
				c.op = 'S'
				c2, a2, ok := control(rest[i+1:])
				if !ok {
					return c, false
				}
				c.c2, c.a2 = c2, a2
			}
			return c, true
		}
		if i == len(rest) {
			return c, false
		}
		ctl := rest[i+1:]
		j := len(ctl)
		for k, w := range ctl {
			if w == "/" {
				j = k
			}
		}
		c1, a1, ok := control(ctl[:j])
		if !ok {
			return c, false
		}
		c.c1, c.a1, c.op = c1, a1, 'Q'
		if j < len(ctl) {
			c2, a2, ok := control(ctl[j+1:])
			if !ok {
				return c, false
			}
			c.c2, c.a2, c.op = c2, a2, 'C'
		}
		return c, true
	case "arc":
		c.op = 'A'
		i := end("of")
		p, ok := point(rest[:i], !c.rel)
		if !ok || i == len(rest) {
			return c, false
		}
		c.p = p
		var radii []css.Length
		var sweepSet, sizeSet, rotSet bool
		for k := i + 1; k < len(rest); k++ {
			switch w := strings.ToLower(rest[k]); w {
			case "cw", "ccw":
				if sweepSet {
					return c, false
				}
				c.sweep, sweepSet = w == "cw", true
			case "large", "small":
				if sizeSet {
					return c, false
				}
				c.large, sizeSet = w == "large", true
			case "rotate":
				if rotSet || k+1 >= len(rest) {
					return c, false
				}
				a, ok := parseAngle(rest[k+1])
				if !ok {
					return c, false
				}
				c.rot, rotSet = a, true
				k++
			default:
				if sweepSet || sizeSet || rotSet || len(radii) == 2 {
					return c, false
				}
				l, ok := s.lengthPct(rest[k])
				if !ok {
					return c, false
				}
				radii = append(radii, l)
			}
		}
		switch len(radii) {
		case 1:
			c.r, c.oneR = [2]css.Length{radii[0], radii[0]}, true
		case 2:
			c.r = [2]css.Length{radii[0], radii[1]}
		default:
			return c, false
		}
		return c, true
	}
	return c, false
}

// parsePathData parses the data of an SVG path, as path() takes it.
func parsePathData(d string) ([]pathCmd, bool) {
	var cmds []pathCmd
	i := 0
	skip := func() {
		for i < len(d) && (d[i] == ' ' || d[i] == '\t' || d[i] == '\n' || d[i] == '\r' || d[i] == '\f' || d[i] == ',') {
			i++
		}
	}
	number := func() (float64, bool) {
		skip()
		j := i
		if j < len(d) && (d[j] == '+' || d[j] == '-') {
			j++
		}
		digits := false
		for j < len(d) && d[j] >= '0' && d[j] <= '9' {
			j, digits = j+1, true
		}
		if j < len(d) && d[j] == '.' {
			j++
			for j < len(d) && d[j] >= '0' && d[j] <= '9' {
				j, digits = j+1, true
			}
		}
		if !digits {
			return 0, false
		}
		if j < len(d) && (d[j] == 'e' || d[j] == 'E') {
			k := j + 1
			if k < len(d) && (d[k] == '+' || d[k] == '-') {
				k++
			}
			if k < len(d) && d[k] >= '0' && d[k] <= '9' {
				for k < len(d) && d[k] >= '0' && d[k] <= '9' {
					k++
				}
				j = k
			}
		}
		v, err := strconv.ParseFloat(d[i:j], 64)
		i = j
		return v, err == nil
	}
	flag := func() (bool, bool) {
		skip()
		if i < len(d) && (d[i] == '0' || d[i] == '1') {
			i++
			return d[i-1] == '1', true
		}
		return false, false
	}
	pair := func() ([2]css.Length, bool) {
		x, ok1 := number()
		if !ok1 {
			return [2]css.Length{}, false
		}
		y, ok2 := number()
		return [2]css.Length{css.Px(x), css.Px(y)}, ok2
	}
	var op byte
	skip()
	if i < len(d) && d[i] != 'M' && d[i] != 'm' {
		return nil, false
	}
	for {
		skip()
		if i >= len(d) {
			break
		}
		if c := d[i]; strings.IndexByte("MmLlHhVvCcSsQqTtAaZz", c) >= 0 {
			op = c
			i++
		} else if op == 0 || op == 'Z' || op == 'z' {
			return nil, false
		}
		rel := op >= 'a'
		cmd := pathCmd{op: op &^ 0x20, rel: rel}
		anchor := "origin"
		if rel {
			anchor = "start"
		}
		cmd.a1, cmd.a2 = anchor, anchor
		ok := true
		switch cmd.op {
		case 'Z':
		case 'M', 'L', 'T':
			cmd.p, ok = pair()
		case 'H', 'V':
			var v float64
			v, ok = number()
			if cmd.op == 'H' {
				cmd.p[0] = css.Px(v)
			} else {
				cmd.p[1] = css.Px(v)
			}
		case 'C':
			var ok1, ok2 bool
			cmd.c1, ok1 = pair()
			cmd.c2, ok2 = pair()
			cmd.p, ok = pair()
			ok = ok && ok1 && ok2
		case 'S', 'Q':
			var ok1 bool
			if cmd.op == 'S' {
				cmd.c2, ok1 = pair()
			} else {
				cmd.c1, ok1 = pair()
			}
			cmd.p, ok = pair()
			ok = ok && ok1
		case 'A':
			rx, ok1 := number()
			ry, ok2 := number()
			rot, ok3 := number()
			large, ok4 := flag()
			sweep, ok5 := flag()
			cmd.p, ok = pair()
			ok = ok && ok1 && ok2 && ok3 && ok4 && ok5
			cmd.r = [2]css.Length{css.Px(math.Abs(rx)), css.Px(math.Abs(ry))}
			cmd.rot, cmd.large, cmd.sweep = rot, large, sweep
		}
		if !ok {
			return nil, false
		}
		cmds = append(cmds, cmd)
		// More coordinates after a moveto are linetos.
		switch op {
		case 'M':
			op = 'L'
		case 'm':
			op = 'l'
		}
	}
	return cmds, len(cmds) > 0
}

// geom is a box's geometry for clip-path and masks: the reference boxes
// with their corner radii.
type geom struct {
	g      bgBox
	margin [4]float64
}

// refBox returns a reference box of clip-path or mask-origin and
// mask-clip, with its corner radii. The boxes of SVG are those of CSS:
// fill-box is the content box, stroke-box and view-box the border box.
func (gm geom) refBox(which string) (Rect, Radii) {
	g := gm.g
	switch which {
	case "fill-box":
		return g.area("content-box")
	case "padding-box", "content-box":
		return g.area(which)
	case "half-border-box":
		var in [4]float64
		for i := range in {
			in[i] = g.bw[i] / 2
		}
		r := Rect{g.r.X + in[3], g.r.Y + in[0], max(0, g.r.W-in[1]-in[3]), max(0, g.r.H-in[0]-in[2])}
		return r, g.radii.inset(in)
	case "margin-box":
		m := gm.margin
		r := Rect{g.r.X - m[3], g.r.Y - m[0], g.r.W + m[1] + m[3], g.r.H + m[0] + m[2]}
		// The radii grow with the margin, as for shape-outside, and as
		// those of a shadow with its spread.
		rad := g.radii
		grow := func(v, d float64) float64 { return max(0, spreadRadius(v, d)) }
		rad = Radii{
			{grow(rad[0][0], m[3]), grow(rad[0][1], m[0])},
			{grow(rad[1][0], m[1]), grow(rad[1][1], m[0])},
			{grow(rad[2][0], m[1]), grow(rad[2][1], m[2])},
			{grow(rad[3][0], m[3]), grow(rad[3][1], m[2])},
		}
		return r, rad
	}
	return g.r, g.radii
}

// refPath returns the outline of a reference box, as refBox, with the
// shapes of its corners.
func (gm geom) refPath(which string) []Point {
	r, rad := gm.refBox(which)
	g := gm.g
	if g.shape == nil || g.radii.zero() {
		return roundPath(r, rad)
	}
	in := [4]float64{r.Y - g.r.Y, g.r.Right() - r.Right(), g.r.Bottom() - r.Bottom(), r.X - g.r.X}
	return contourPath(g.r, g.radii, *g.shape, in)
}

// shapePaths returns the outline of a basic shape in its reference box
// r, as closed polygons, and whether it fills even-odd.
func (sh *basicShape) paths(r Rect) ([][]Point, bool) {
	switch sh.kind {
	case "inset":
		ir, rad, ok := sh.insetRect(r)
		if !ok {
			return nil, false
		}
		return [][]Point{roundPath(ir, rad)}, false
	case "circle", "ellipse":
		cx, cy, rx, ry, ok := sh.ellipse(r)
		if !ok {
			return nil, false
		}
		er := Rect{cx - rx, cy - ry, 2 * rx, 2 * ry}
		return [][]Point{roundPath(er, Radii{{rx, ry}, {rx, ry}, {rx, ry}, {rx, ry}})}, false
	case "polygon":
		var pts []Point
		for i := 0; i+1 < len(sh.pts); i += 2 {
			pts = append(pts, Point{r.X + sh.pts[i].Resolve(r.W), r.Y + sh.pts[i+1].Resolve(r.H)})
		}
		if rd := sh.rounded.Resolve(math.Hypot(r.W, r.H) / math.Sqrt2); rd > 0 && len(pts) >= 3 {
			pts = roundPolygon(pts, rd)
		}
		return [][]Point{pts}, sh.evenOdd
	default:
		return flattenPath(sh.cmds, r), sh.evenOdd
	}
}

// insetRect returns the rectangle and the corners of an inset shape in
// the reference box r, false when it is empty.
func (sh *basicShape) insetRect(r Rect) (Rect, Radii, bool) {
	t, ri, b, l := sh.inset[0], sh.inset[1], sh.inset[2], sh.inset[3]
	var top, right, bottom, left float64
	switch {
	case sh.rect:
		res := func(v css.Length, base, auto float64) float64 {
			if v.Auto {
				return auto
			}
			return v.Resolve(base)
		}
		top, left = res(t, r.H, 0), res(l, r.W, 0)
		bot, rgt := max(top, res(b, r.H, r.H)), max(left, res(ri, r.W, r.W))
		right, bottom = r.W-rgt, r.H-bot
	case sh.xywh:
		// x, y, width and height.
		left, top = t.Resolve(r.W), ri.Resolve(r.H)
		right, bottom = r.W-left-b.Resolve(r.W), r.H-top-l.Resolve(r.H)
	default:
		top, right, bottom, left = t.Resolve(r.H), ri.Resolve(r.W), b.Resolve(r.H), l.Resolve(r.W)
		// Insets that add up to more than the box are made smaller
		// in proportion.
		if s := left + right; s > r.W && s > 0 {
			left, right = left*r.W/s, right*r.W/s
		}
		if s := top + bottom; s > r.H && s > 0 {
			top, bottom = top*r.H/s, bottom*r.H/s
		}
	}
	ir := Rect{r.X + left, r.Y + top, r.W - left - right, r.H - top - bottom}
	if ir.W <= 0 || ir.H <= 0 {
		return ir, Radii{}, false
	}
	var rad Radii
	if sh.round != nil {
		// Percentages are of the reference box.
		rad = fitRadii(resolveRadii(*sh.round, r), ir)
	}
	return ir, rad, true
}

// ellipse returns the centre and radii of a circle() or ellipse() in the
// reference box r, false when it is empty.
func (sh *basicShape) ellipse(r Rect) (cx, cy, rx, ry float64, ok bool) {
	cx, cy = r.X+sh.at[0].Resolve(r.W), r.Y+sh.at[1].Resolve(r.H)
	dx0, dx1, dy0, dy1 := math.Abs(cx-r.X), math.Abs(r.Right()-cx), math.Abs(cy-r.Y), math.Abs(r.Bottom()-cy)
	res := func(i int, base float64) float64 {
		switch sh.radKW[i] {
		case "closest-side":
			if sh.kind == "circle" {
				return min(dx0, dx1, dy0, dy1)
			}
			if i == 0 {
				return min(dx0, dx1)
			}
			return min(dy0, dy1)
		case "farthest-side":
			if sh.kind == "circle" {
				return max(dx0, dx1, dy0, dy1)
			}
			if i == 0 {
				return max(dx0, dx1)
			}
			return max(dy0, dy1)
		case "closest-corner", "farthest-corner":
			dx, dy := min(dx0, dx1), min(dy0, dy1)
			if sh.radKW[i] == "farthest-corner" {
				dx, dy = max(dx0, dx1), max(dy0, dy1)
			}
			// The distance to the corner, also for each radius
			// of an ellipse.
			return math.Hypot(dx, dy)
		}
		return sh.radius[i].Resolve(base)
	}
	if sh.kind == "circle" {
		rx = res(0, math.Hypot(r.W, r.H)/math.Sqrt2)
		ry = rx
	} else {
		rx, ry = res(0, r.W), res(1, r.H)
	}
	if rx <= 0 || ry <= 0 {
		return 0, 0, 0, 0, false
	}
	return cx, cy, rx, ry, true
}

// roundPolygon rounds the corners of a polygon with arcs of radius rd,
// smaller where the sides are too short for it.
func roundPolygon(pts []Point, rd float64) []Point {
	n := len(pts)
	var out []Point
	for i := range pts {
		p0, p1, p2 := pts[(i+n-1)%n], pts[i], pts[(i+1)%n]
		a := math.Atan2(p0.Y-p1.Y, p0.X-p1.X)
		b := math.Atan2(p2.Y-p1.Y, p2.X-p1.X)
		l0, l2 := math.Hypot(p0.X-p1.X, p0.Y-p1.Y), math.Hypot(p2.X-p1.X, p2.Y-p1.Y)
		half := math.Abs(math.Remainder(b-a, 2*math.Pi)) / 2
		if half < 1e-6 {
			out = append(out, p1)
			continue
		}
		// The distance from the corner to where the arc meets the sides.
		t := rd / math.Tan(half)
		t = min(t, l0/2, l2/2)
		r := t * math.Tan(half)
		q0 := Point{p1.X + math.Cos(a)*t, p1.Y + math.Sin(a)*t}
		q2 := Point{p1.X + math.Cos(b)*t, p1.Y + math.Sin(b)*t}
		// The arc from q0 to q2 around the center on the bisector.
		bis := a + math.Remainder(b-a, 2*math.Pi)/2
		d := r / math.Sin(half)
		c := Point{p1.X + math.Cos(bis)*d, p1.Y + math.Sin(bis)*d}
		s0 := math.Atan2(q0.Y-c.Y, q0.X-c.X)
		s1 := math.Atan2(q2.Y-c.Y, q2.X-c.X)
		ds := math.Remainder(s1-s0, 2*math.Pi)
		// As many steps as roundPath takes for a corner.
		steps := max(2, int(min(32, max(4, math.Sqrt(r)*3))*math.Abs(ds)/(math.Pi/2)+1e-9))
		for k := 0; k <= steps; k++ {
			s := s0 + ds*float64(k)/float64(steps)
			out = append(out, Point{c.X + math.Cos(s)*r, c.Y + math.Sin(s)*r})
		}
	}
	return out
}

// flattenPath returns the subpaths of a path in the reference box r as
// polygons.
func flattenPath(cmds []pathCmd, r Rect) [][]Point {
	f := &flattener{r: r}
	walkPath(cmds, r, f)
	f.flush()
	return f.out
}

// A pathSink takes the segments of a path, in coordinates from the
// origin of its reference box.
type pathSink interface {
	moveTo(p Point)
	lineTo(p Point)
	cubeTo(from, c1, c2, to Point)
	quadTo(from, c1, to Point)
	arcTo(from Point, rx, ry, rot float64, large, sweep bool, to Point)
	closePath()
}

// flattener is a pathSink that makes polygons of the subpaths, in r.
type flattener struct {
	r   Rect
	out [][]Point
	cur []Point
}

func (f *flattener) add(p Point) { f.cur = append(f.cur, Point{f.r.X + p.X, f.r.Y + p.Y}) }

func (f *flattener) flush() {
	if len(f.cur) >= 2 {
		f.out = append(f.out, f.cur)
	}
	f.cur = nil
}

func (f *flattener) moveTo(p Point) { f.flush(); f.add(p) }
func (f *flattener) lineTo(p Point) { f.add(p) }
func (f *flattener) closePath()     { f.flush() }

func (f *flattener) cubeTo(from, c1, c2, to Point) {
	x, y, ex, ey := from.X, from.Y, to.X, to.Y
	n := curveSteps(x, y, ex, ey, c1, c2)
	for k := 1; k <= n; k++ {
		t := float64(k) / float64(n)
		u := 1 - t
		f.add(Point{u*u*u*x + 3*u*u*t*c1.X + 3*u*t*t*c2.X + t*t*t*ex, u*u*u*y + 3*u*u*t*c1.Y + 3*u*t*t*c2.Y + t*t*t*ey})
	}
}

func (f *flattener) quadTo(from, c1, to Point) {
	x, y, ex, ey := from.X, from.Y, to.X, to.Y
	n := curveSteps(x, y, ex, ey, c1, c1)
	for k := 1; k <= n; k++ {
		t := float64(k) / float64(n)
		u := 1 - t
		f.add(Point{u*u*x + 2*u*t*c1.X + t*t*ex, u*u*y + 2*u*t*c1.Y + t*t*ey})
	}
}

func (f *flattener) arcTo(from Point, rx, ry, rot float64, large, sweep bool, to Point) {
	for _, p := range arcPoints(from.X, from.Y, to.X, to.Y, rx, ry, rot, large, sweep) {
		f.add(p)
	}
}

// walkPath gives the segments of a path in the reference box r to sink.
func walkPath(cmds []pathCmd, r Rect, sink pathSink) {
	diag := math.Hypot(r.W, r.H) / math.Sqrt2
	x, y := 0.0, 0.0   // the current point, from the origin of r
	sx, sy := 0.0, 0.0 // the start of the subpath
	var lastC Point    // the last control point, for S and T
	lastOp := byte(0)
	open := false // a subpath is started
	for _, c := range cmds {
		ex, ey := c.p[0].Resolve(r.W), c.p[1].Resolve(r.H)
		switch c.op {
		case 'H':
			ey = 0
			if !c.rel {
				ey = y
			}
		case 'V':
			ex = 0
			if !c.rel {
				ex = x
			}
		}
		if c.rel {
			ex, ey = x+ex, y+ey
		}
		ctl := func(p [2]css.Length, anchor string) Point {
			px, py := p[0].Resolve(r.W), p[1].Resolve(r.H)
			switch anchor {
			case "start":
				return Point{x + px, y + py}
			case "end":
				return Point{ex + px, ey + py}
			}
			return Point{px, py}
		}
		var c1, c2 Point
		switch c.op {
		case 'M':
			x, y, sx, sy = ex, ey, ex, ey
			sink.moveTo(Point{x, y})
			open = true
			lastOp = 'M'
			continue
		case 'Z':
			sink.closePath()
			open = false
			x, y = sx, sy
			lastOp = 'Z'
			continue
		}
		if !open {
			sink.moveTo(Point{x, y})
			open = true
		}
		from, to := Point{x, y}, Point{ex, ey}
		switch c.op {
		case 'L', 'H', 'V':
			sink.lineTo(to)
		case 'C', 'S':
			if c.op == 'C' {
				c1 = ctl(c.c1, c.a1)
			} else if lastOp == 'C' || lastOp == 'S' {
				c1 = Point{2*x - lastC.X, 2*y - lastC.Y}
			} else {
				c1 = Point{x, y}
			}
			c2 = ctl(c.c2, c.a2)
			sink.cubeTo(from, c1, c2, to)
			lastC = c2
		case 'Q', 'T':
			if c.op == 'Q' {
				c1 = ctl(c.c1, c.a1)
			} else if lastOp == 'Q' || lastOp == 'T' {
				c1 = Point{2*x - lastC.X, 2*y - lastC.Y}
			} else {
				c1 = Point{x, y}
			}
			sink.quadTo(from, c1, to)
			lastC = c1
		case 'A':
			var rx, ry float64
			if c.oneR {
				rx = c.r[0].Resolve(diag)
				ry = rx
			} else {
				rx, ry = c.r[0].Resolve(r.W), c.r[1].Resolve(r.H)
			}
			sink.arcTo(from, rx, ry, c.rot, c.large, c.sweep, to)
		}
		x, y = ex, ey
		lastOp = c.op
	}
}

// curveSteps returns how many lines a curve is drawn with.
func curveSteps(x0, y0, x1, y1 float64, c1, c2 Point) int {
	l := math.Hypot(c1.X-x0, c1.Y-y0) + math.Hypot(c2.X-c1.X, c2.Y-c1.Y) + math.Hypot(x1-c2.X, y1-c2.Y)
	return int(min(256, max(4, math.Sqrt(l)*3)))
}

// arcPoints returns the points of an SVG elliptical arc from (x0, y0) to
// (x1, y1), after the first, as SVG's implementation notes compute it.
func arcPoints(x0, y0, x1, y1, rx, ry, rot float64, large, sweep bool) []Point {
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 || x0 == x1 && y0 == y1 {
		return []Point{{x1, y1}}
	}
	phi := rot * math.Pi / 180
	cos, sin := math.Cos(phi), math.Sin(phi)
	dx, dy := (x0-x1)/2, (y0-y1)/2
	x1p, y1p := cos*dx+sin*dy, -sin*dx+cos*dy
	if l := x1p*x1p/(rx*rx) + y1p*y1p/(ry*ry); l > 1 {
		s := math.Sqrt(l)
		rx, ry = rx*s, ry*s
	}
	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	co := math.Sqrt(max(0, num/den))
	if large == sweep {
		co = -co
	}
	cxp, cyp := co*rx*y1p/ry, -co*ry*x1p/rx
	cx, cy := cos*cxp-sin*cyp+(x0+x1)/2, sin*cxp+cos*cyp+(y0+y1)/2
	ang := func(ux, uy, vx, vy float64) float64 {
		return math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
	}
	t1 := ang(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	dt := ang((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)
	if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	} else if sweep && dt < 0 {
		dt += 2 * math.Pi
	}
	n := int(min(256, max(4, math.Abs(dt)*math.Sqrt(max(rx, ry))*2)))
	pts := make([]Point, 0, n)
	for k := 1; k <= n; k++ {
		t := t1 + dt*float64(k)/float64(n)
		ex, ey := rx*math.Cos(t), ry*math.Sin(t)
		pts = append(pts, Point{cos*ex - sin*ey + cx, sin*ex + cos*ey + cy})
	}
	pts[len(pts)-1] = Point{x1, y1}
	return pts
}
