package engine

import (
	"math"
	"strings"

	"github.com/maussoft/web4win/internal/svg"
	xhtml "golang.org/x/net/html"
)

// The glyphs of a <textPath> are placed along its path: each one with its
// middle on the path at its advance from the start offset, turned with
// the path there; those whose middle is off the path are not drawn.

// svgTextPath is the path of a <textPath>, flattened into lines.
type svgTextPath struct {
	segs  []svgPathSeg
	total float64 // the length
	start float64 // the start offset
}

// svgPathSeg is a line of a flattened path and where on the path it
// starts.
type svgPathSeg struct {
	x0, y0, x1, y1 float64
	s, l           float64
}

// newSVGTextPath returns the path of the subpaths subs, run backwards
// with reverse (side="right").
func newSVGTextPath(subs []svg.Subpath, reverse bool) *svgTextPath {
	p := &svgTextPath{}
	if reverse {
		rs := make([]svg.Subpath, len(subs))
		for i, s := range subs {
			pts := make([][2]float64, len(s.Pts))
			for k, pt := range s.Pts {
				pts[len(pts)-1-k] = pt
			}
			rs[len(subs)-1-i] = svg.Subpath{Pts: pts, Closed: s.Closed}
		}
		subs = rs
	}
	for _, s := range subs {
		for k := 1; k < len(s.Pts); k++ {
			a, b := s.Pts[k-1], s.Pts[k]
			l := math.Hypot(b[0]-a[0], b[1]-a[1])
			if l == 0 {
				continue
			}
			p.segs = append(p.segs, svgPathSeg{a[0], a[1], b[0], b[1], p.total, l})
			p.total += l
		}
	}
	return p
}

// seg returns the line of the path at the distance s along it, false
// when s is off the path.
func (p *svgTextPath) seg(s float64) (svgPathSeg, bool) {
	if len(p.segs) == 0 || s < 0 || s > p.total || math.IsNaN(s) {
		return svgPathSeg{}, false
	}
	lo, hi := 0, len(p.segs)-1
	for lo < hi {
		m := (lo + hi + 1) / 2
		if p.segs[m].s <= s {
			lo = m
		} else {
			hi = m - 1
		}
	}
	return p.segs[lo], true
}

// place returns where the point at the distance s along the line g and
// d across it to the right is, and the direction of g in degrees.
func (g svgPathSeg) place(s, d float64) (x, y, angle float64) {
	ux, uy := (g.x1-g.x0)/g.l, (g.y1-g.y0)/g.l
	t := s - g.s
	return g.x0 + ux*t - uy*d, g.y0 + uy*t + ux*d, math.Atan2(g.y1-g.y0, g.x1-g.x0) * 180 / math.Pi
}

// textPath returns the path of the <textPath> element k, of properties
// props and in the environment env, nil when it has none, which draws
// none of its text.
func (w *svgWriter) textPath(k *xhtml.Node, props map[string]string, env svgEnv) *svgTextPath {
	reverse := strings.EqualFold(strings.TrimSpace(attrOf(k, "side")), "right")
	var subs []svg.Subpath
	pathLength := -1.0
	if d := svg.CleanPath(attrOf(k, "path")); d != "" {
		// The path attribute over href, as far as it is valid.
		subs = svg.Flatten(d)
	} else {
		href := attrOf(k, "href")
		if href == "" {
			href = attrOf(k, "xlink:href")
		}
		ref, ext, extURL := w.useRef(strings.TrimSpace(href))
		if ref == nil || ref.Namespace != "svg" || !svgShapes[ref.Data] {
			return nil
		}
		oldExt, oldURL := w.ext, w.extURL
		w.ext, w.extURL = ext, extURL
		rprops, renv := w.props(ref, env)
		ra := w.attrs(ref, rprops, renv, false)
		w.ext, w.extURL = oldExt, oldURL
		d := svgShapeD(ref.Data, ra)
		if d == "" {
			return nil
		}
		subs = svg.Flatten(d)
		for _, a := range ra {
			if a[0] != "transform" || strings.TrimSpace(a[1]) == "" {
				continue
			}
			if m, ok := svg.TransformMatrix(a[1]); ok {
				for i := range subs {
					for j, pt := range subs[i].Pts {
						subs[i].Pts[j] = [2]float64{m[0]*pt[0] + m[2]*pt[1] + m[4], m[1]*pt[0] + m[3]*pt[1] + m[5]}
					}
				}
			}
		}
		if f, ok := svgPathLength(ref, rprops); ok {
			pathLength = f
		}
	}
	p := newSVGTextPath(subs, reverse)
	if v := strings.TrimSpace(attrOf(k, "startOffset")); v != "" {
		if pct, ok := strings.CutSuffix(v, "%"); ok {
			if f, ok := svgUserLength(pct, env.fs); ok {
				p.start = f / 100 * p.total
			}
		} else if f, ok := svgUserLength(v, env.fs); ok {
			switch {
			case pathLength == 0 && f != 0:
				// A pathLength of 0 scales by infinity.
				p.start = math.Inf(int(math.Copysign(1, f)))
			case pathLength > 0:
				p.start = f * p.total / pathLength
			default:
				p.start = f
			}
		}
	}
	return p
}

// svgShapeD returns the path data of a shape of attributes attrs, as it
// is drawn from its start, "" for none.
func svgShapeD(name string, attrs [][2]string) string {
	get := func(k string) (float64, bool) {
		for _, a := range attrs {
			if a[0] == k {
				f, ok := svgUserLength(a[1], 16)
				return f, ok
			}
		}
		return 0, false
	}
	num := func(k string) float64 { f, _ := get(k); return f }
	n := numStr
	switch name {
	case "path":
		for _, a := range attrs {
			if a[0] == "d" {
				return svg.CleanPath(a[1])
			}
		}
	case "line":
		return "M" + n(num("x1")) + " " + n(num("y1")) + "L" + n(num("x2")) + " " + n(num("y2"))
	case "polyline", "polygon":
		for _, a := range attrs {
			if a[0] == "points" {
				d := "M" + a[1]
				if name == "polygon" {
					d += "z"
				}
				return d
			}
		}
	case "rect":
		x, y, wd, ht := num("x"), num("y"), num("width"), num("height")
		if wd <= 0 || ht <= 0 {
			return ""
		}
		rx, okx := get("rx")
		ry, oky := get("ry")
		if !okx || rx < 0 {
			rx, okx = ry, oky && ry >= 0
		}
		if !oky || ry < 0 {
			ry = rx
		}
		if !okx {
			rx, ry = 0, 0
		}
		rx, ry = min(rx, wd/2), min(ry, ht/2)
		if rx <= 0 || ry <= 0 {
			return "M" + n(x) + " " + n(y) + "H" + n(x+wd) + "V" + n(y+ht) + "H" + n(x) + "Z"
		}
		a := "A" + n(rx) + " " + n(ry) + " 0 0 1 "
		return "M" + n(x+rx) + " " + n(y) + "H" + n(x+wd-rx) + a + n(x+wd) + " " + n(y+ry) +
			"V" + n(y+ht-ry) + a + n(x+wd-rx) + " " + n(y+ht) + "H" + n(x+rx) + a + n(x) + " " + n(y+ht-ry) +
			"V" + n(y+ry) + a + n(x+rx) + " " + n(y) + "Z"
	case "circle", "ellipse":
		cx, cy := num("cx"), num("cy")
		var rx, ry float64
		if name == "circle" {
			rx = num("r")
			ry = rx
		} else {
			var okx, oky bool
			rx, okx = get("rx")
			ry, oky = get("ry")
			if !okx || rx < 0 {
				rx = ry
			}
			if !oky || ry < 0 {
				ry = rx
			}
		}
		if rx <= 0 || ry <= 0 {
			return ""
		}
		a := "A" + n(rx) + " " + n(ry) + " 0 0 1 "
		return "M" + n(cx+rx) + " " + n(cy) + a + n(cx) + " " + n(cy+ry) + a + n(cx-rx) + " " + n(cy) +
			a + n(cx) + " " + n(cy-ry) + a + n(cx+rx) + " " + n(cy) + "Z"
	}
	return ""
}

// svgPathLength returns the length that the author gives the path of the
// element c of properties props, with path-length or pathLength, false
// for none.
func svgPathLength(c *xhtml.Node, props map[string]string) (float64, bool) {
	v, ok := props["path-length"]
	if !ok || strings.EqualFold(strings.TrimSpace(v), "none") {
		// The property over the attribute.
		v = attrOf(c, "pathLength")
	}
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	f, ok := svgUserLength(v, 0)
	return f, ok && f >= 0 && !math.IsInf(f, 0)
}
