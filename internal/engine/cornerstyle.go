package engine

import (
	"math"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// The properties of CSS Borders 4 for the corners of a box: corner-shape
// and its longhands, the corner shorthands, and the border-radius
// shorthands of one side or one logical corner.

// cornerKeywords are the corner shapes that have a name.
var cornerKeywords = map[string]float64{
	"round": 1, "scoop": -1, "bevel": 0, "notch": math.Inf(-1),
	"square": math.Inf(1), "squircle": 2,
}

// parseCornerShape parses one corner shape: a keyword or superellipse().
func parseCornerShape(w string) (float64, bool) {
	w = strings.ToLower(w)
	if k, ok := cornerKeywords[w]; ok {
		return k, true
	}
	arg, ok := strings.CutPrefix(w, "superellipse(")
	if !ok || !strings.HasSuffix(arg, ")") {
		return 0, false
	}
	arg = strings.TrimSpace(strings.TrimSuffix(arg, ")"))
	switch arg {
	case "infinity":
		return math.Inf(1), true
	case "-infinity":
		return math.Inf(-1), true
	}
	k, err := strconv.ParseFloat(arg, 64)
	if err != nil || math.IsNaN(k) {
		return 0, false
	}
	return k, true
}

// cornerSet returns the physical corners (0 top left to 3 bottom left)
// that a corner or side name such as "top-left", "start-end", "top" or
// "inline-start" stands for, in the order its values are given in. The
// inline start is on the right in right-to-left text.
func (s *Style) cornerSet(name string) ([]int, bool) {
	start, end := 0, 1 // the inline start and end on the top
	if s.Direction == "rtl" {
		start, end = 1, 0
	}
	// The corners of the logical box, on the page in the writing mode.
	lin := wmOf(s).linear()
	at := func(i int) int { return physCorner(lin, i) }
	bottom := func(i int) int { return at(3 - i) } // the corner at the block end
	switch name {
	case "top-left":
		return []int{0}, true
	case "top-right":
		return []int{1}, true
	case "bottom-right":
		return []int{2}, true
	case "bottom-left":
		return []int{3}, true
	case "start-start":
		return []int{at(start)}, true
	case "start-end":
		return []int{at(end)}, true
	case "end-start":
		return []int{bottom(start)}, true
	case "end-end":
		return []int{bottom(end)}, true
	case "top":
		return []int{0, 1}, true
	case "right":
		return []int{1, 2}, true
	case "bottom":
		return []int{3, 2}, true
	case "left":
		return []int{0, 3}, true
	case "block-start":
		return []int{at(start), at(end)}, true
	case "block-end":
		return []int{bottom(start), bottom(end)}, true
	case "inline-start":
		return []int{at(start), bottom(start)}, true
	case "inline-end":
		return []int{at(end), bottom(end)}, true
	}
	return nil, false
}

// parseRadiusCorner parses the radius of one corner: one or two lengths
// or percentages.
func (s *Style) parseRadiusCorner(ws []string) ([2]css.Length, bool) {
	if len(ws) == 0 || len(ws) > 2 {
		return [2]css.Length{}, false
	}
	var t Style = *s
	t.Radius[0] = [2]css.Length{css.Px(-1)}
	t.setRadius("border-top-left-radius", strings.Join(ws, " "))
	if t.Radius[0][0] == css.Px(-1) {
		return [2]css.Length{}, false
	}
	return t.Radius[0], true
}

// parseSideRadius parses the radii of the corners of a side, as
// border-radius does those of the box: one or two horizontal radii, in the
// order of the corners, and after a slash one or two vertical ones. Of
// one corner it is the value of border-top-left-radius.
func (s *Style) parseSideRadius(ws []string, corners int) ([][2]css.Length, bool) {
	if corners == 1 {
		r, ok := s.parseRadiusCorner(ws)
		return [][2]css.Length{r}, ok
	}
	hs, vs := ws, []string(nil)
	for i, w := range ws {
		if w == "/" {
			hs, vs = ws[:i], ws[i+1:]
			if len(vs) == 0 {
				return nil, false
			}
			break
		}
	}
	two := func(ws []string) ([2]css.Length, bool) {
		if len(ws) == 0 || len(ws) > 2 {
			return [2]css.Length{}, false
		}
		a, ok := s.parseRadiusCorner(ws[:1])
		if !ok {
			return [2]css.Length{}, false
		}
		b := a
		if len(ws) == 2 {
			if b, ok = s.parseRadiusCorner(ws[1:]); !ok {
				return [2]css.Length{}, false
			}
		}
		return [2]css.Length{a[0], b[0]}, true
	}
	h, ok := two(hs)
	if !ok {
		return nil, false
	}
	v := h
	if vs != nil {
		if v, ok = two(vs); !ok {
			return nil, false
		}
	}
	return [][2]css.Length{{h[0], v[0]}, {h[1], v[1]}}, true
}

// setSideRadius sets a border-radius shorthand of a side, such as
// border-top-radius, or a logical corner, such as border-start-end-radius.
func (s *Style) setSideRadius(prop, v string) {
	name := strings.TrimSuffix(strings.TrimPrefix(prop, "border-"), "-radius")
	cs, ok := s.cornerSet(name)
	if !ok {
		return
	}
	rs, ok := s.parseSideRadius(css.Fields(v), len(cs))
	if !ok {
		return
	}
	for i, c := range cs {
		s.Radius[c] = rs[i]
	}
}

// parseShapes parses corner shapes, at most n.
func parseShapes(ws []string, n int) ([]float64, bool) {
	if len(ws) == 0 || len(ws) > n {
		return nil, false
	}
	var out []float64
	for _, w := range ws {
		k, ok := parseCornerShape(w)
		if !ok {
			return nil, false
		}
		out = append(out, k)
	}
	return out, true
}

// setShapes sets the shapes of the corners cs to ks; with four corners,
// ks are expanded as the values of border-radius are.
func (s *Style) setShapes(cs []int, ks []float64) {
	shapes := roundCorners
	if s.CornerShape != nil {
		shapes = *s.CornerShape
	}
	if len(cs) == 4 {
		switch len(ks) {
		case 1:
			ks = []float64{ks[0], ks[0], ks[0], ks[0]}
		case 2:
			ks = []float64{ks[0], ks[1], ks[0], ks[1]}
		case 3:
			ks = []float64{ks[0], ks[1], ks[2], ks[1]}
		}
	} else {
		for len(ks) < len(cs) {
			ks = append(ks, ks[0])
		}
	}
	for i, c := range cs {
		shapes[c] = ks[i]
	}
	s.CornerShape = &shapes
}

// setCorner sets corner-shape and its longhands, and the corner
// shorthands, which set the shapes and the radii together.
func (s *Style) setCorner(prop, lv string) {
	name := strings.TrimPrefix(prop, "corner")
	name = strings.TrimPrefix(name, "-")
	shapeOnly := false
	if name == "shape" {
		name, shapeOnly = "", true
	} else if n, ok := strings.CutSuffix(name, "-shape"); ok {
		name, shapeOnly = n, true
	}
	cs := []int{0, 1, 2, 3}
	if name != "" {
		var ok bool
		if cs, ok = s.cornerSet(name); !ok {
			return
		}
	}
	ws := css.Fields(lv)
	if shapeOnly {
		if ks, ok := parseShapes(ws, len(cs)); ok {
			s.setShapes(cs, ks)
		}
		return
	}
	// The shapes and the radii, either first, each in one piece.
	n := 0
	for n < len(ws) {
		if _, ok := parseCornerShape(ws[n]); !ok {
			break
		}
		n++
	}
	shapeWs, radWs := ws[:n], ws[n:]
	if n == 0 {
		m := len(ws)
		for m > 0 {
			if _, ok := parseCornerShape(ws[m-1]); !ok {
				break
			}
			m--
		}
		shapeWs, radWs = ws[m:], ws[:m]
	}
	if len(shapeWs) == 0 && len(radWs) == 0 {
		return
	}
	ks := []float64{1}
	if len(shapeWs) > 0 {
		var ok bool
		if ks, ok = parseShapes(shapeWs, len(cs)); !ok {
			return
		}
	}
	t := *s
	if len(radWs) == 0 {
		for _, c := range cs {
			t.Radius[c] = [2]css.Length{}
		}
	} else {
		switch len(cs) {
		case 4:
			t.Radius[0][0] = css.Px(-1)
			t.setRadius("border-radius", strings.Join(radWs, " "))
			if t.Radius[0][0] == css.Px(-1) {
				return
			}
		default:
			rs, ok := t.parseSideRadius(radWs, len(cs))
			if !ok {
				return
			}
			for i, c := range cs {
				t.Radius[c] = rs[i]
			}
		}
	}
	s.Radius = t.Radius
	s.setShapes(cs, ks)
}

// copyCorner copies a corner property from p, as copyProp does; it
// reports whether prop is one.
func (s *Style) copyCorner(prop string, p *Style) bool {
	var name string
	var shape, radius bool
	switch {
	case strings.HasPrefix(prop, "corner"):
		name = strings.TrimPrefix(strings.TrimPrefix(prop, "corner"), "-")
		shape, radius = true, true
		if name == "shape" {
			name, radius = "", false
		} else if n, ok := strings.CutSuffix(name, "-shape"); ok {
			name, radius = n, false
		}
	case strings.HasPrefix(prop, "border-") && strings.HasSuffix(prop, "-radius"):
		name, radius = strings.TrimSuffix(strings.TrimPrefix(prop, "border-"), "-radius"), true
	default:
		return false
	}
	cs := []int{0, 1, 2, 3}
	if name != "" {
		var ok bool
		if cs, ok = s.cornerSet(name); !ok {
			return false
		}
	}
	for _, c := range cs {
		if radius {
			s.Radius[c] = p.Radius[c]
		}
	}
	if shape {
		from := roundCorners
		if p.CornerShape != nil {
			from = *p.CornerShape
		}
		var ks []float64
		for _, c := range cs {
			ks = append(ks, from[c])
		}
		if len(cs) == 4 {
			ks = from[:]
		}
		s.setShapes(cs, ks)
	}
	return true
}
