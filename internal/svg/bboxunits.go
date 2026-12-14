package svg

import (
	"regexp"
	"strconv"
	"strings"
)

// Content in objectBoundingBox units has coordinates of about 0 to 1,
// which oksvg keeps in 26.6 fixed point: a circle of radius 0.25 comes
// out as a polygon of a few sides. It is drawn bboxScale times as large,
// and scaled down by its transform: by the larger side of the bounding
// box of w by h, at the scale sc of its user space, in pixels. That is as
// precise as content in user units, and the shape is the same as that of
// content drawn as large in user units.
func bboxScale(w, h, sc float64) float64 {
	k := max(w, h) * sc
	if k <= 0 || k > 1e6 {
		return 1
	}
	for k < 64 {
		k *= 2
	}
	return k
}

var (
	bboxTagRe  = regexp.MustCompile(`<\s*([A-Za-z][\w:-]*)`)
	bboxAttrRe = regexp.MustCompile(`(\s)(x|y|width|height|cx|cy|r|rx|ry|x1|y1|x2|y2|points|d|transform|stroke-width|stroke-dashoffset|stroke-dasharray)(\s*=\s*)("[^"]*"|'[^']*')`)
	bboxFuncRe = regexp.MustCompile(`([A-Za-z]+)\s*\(([^)]*)\)`)
)

var (
	rootOpenRe  = regexp.MustCompile(`(?s)^.*?<svg\b[^>]*>`)
	rootStyleRe = regexp.MustCompile(`\s(?:stroke-width|stroke-dashoffset|stroke-dasharray|style|transform)\s*=`)
)

// magnify draws the content of an image of fw by fh pixels that is much
// larger than its viewBox with larger coordinates, and scales it down by
// a transform: oksvg keeps coordinates to 1/64. src is as it is when the
// content is what scaleUnits cannot scale.
func magnify(src string, fw, fh float64) string {
	open := rootOpenRe.FindString(src)
	end := strings.LastIndex(src, "</svg")
	if end < len(open) || open == "" {
		return src
	}
	vb := viewBox(attr(open, "viewBox"))
	if vb[2] <= 0 || vb[3] <= 0 {
		return src
	}
	sc := max(fw/vb[2], fh/vb[3])
	if sc < 4 || sc > 1e6 || rootStyleRe.MatchString(open) || strings.Contains(src, `stroke-miterlimit="`+strconv.Itoa(NonScalingBase)[:4]) {
		return src
	}
	k := 4.0
	for k < sc {
		k *= 2
	}
	in, ok := scaleUnits(src[len(open):end], k)
	if !ok {
		return src
	}
	num := func(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }
	return open + `<g transform="scale(` + num(1/k) + " " + num(1/k) + `)" stroke-width="` + num(k) + `">` + in + "</g>" + src[end:]
}

// bboxShapes are the elements whose geometry scaleUnits can scale.
var bboxShapes = map[string]bool{
	"g": true, "path": true, "rect": true, "circle": true, "ellipse": true, "line": true,
	"polyline": true, "polygon": true, "title": true, "desc": true,
}

// scaleUnits returns the markup of shapes with their geometry k times as
// large, and false when it has other elements, or lengths with units, that
// it cannot scale.
func scaleUnits(markup string, k float64) (string, bool) {
	for _, m := range bboxTagRe.FindAllStringSubmatch(markup, -1) {
		if !bboxShapes[m[1]] {
			return "", false
		}
	}
	// What it refers to, a clip path or a paint server, is in its own
	// units.
	if strings.Contains(markup, "style=") || strings.Contains(markup, "%") || strings.Contains(markup, "url(") {
		return "", false
	}
	// An image is drawn by the transform of the path that stands in for
	// it, not by its geometry.
	if placedRe.MatchString(markup) {
		return "", false
	}
	ok := true
	num := func(s string) string {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			ok = false
			return s
		}
		return strconv.FormatFloat(f*k, 'g', -1, 64)
	}
	nums := func(v string, scaled func(i int) bool) string {
		fs := strings.Fields(strings.ReplaceAll(v, ",", " "))
		for i, f := range fs {
			if scaled(i) {
				fs[i] = num(f)
			}
		}
		return strings.Join(fs, " ")
	}
	all := func(int) bool { return true }
	out := bboxAttrRe.ReplaceAllStringFunc(markup, func(a string) string {
		m := bboxAttrRe.FindStringSubmatch(a)
		q := m[4][:1]
		v := m[4][1 : len(m[4])-1]
		switch m[2] {
		case "d":
			v = scalePath(CleanPath(v), num)
		case "points", "stroke-dasharray":
			if strings.TrimSpace(v) != "none" {
				v = nums(v, all)
			}
		case "transform":
			// The transform of the scaled content: only what it moves by
			// is k times as large.
			v = bboxFuncRe.ReplaceAllStringFunc(v, func(f string) string {
				fm := bboxFuncRe.FindStringSubmatch(f)
				var scaled func(int) bool
				switch strings.ToLower(fm[1]) {
				case "translate":
					scaled = all
				case "matrix":
					scaled = func(i int) bool { return i >= 4 }
				case "rotate":
					scaled = func(i int) bool { return i >= 1 }
				default:
					return f
				}
				return fm[1] + "(" + nums(fm[2], scaled) + ")"
			})
		default:
			v = num(strings.TrimSpace(v))
		}
		return m[1] + m[2] + m[3] + q + v + q
	})
	return out, ok
}

// scalePath scales the coordinates of path data d as CleanPath writes it
// with num, but not the angles and flags of arcs.
func scalePath(d string, num func(string) string) string {
	fs := strings.Fields(d)
	arg := 0
	arc := false
	for i, f := range fs {
		if c := f[0]; c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
			arc = c&^0x20 == 'A'
			arg = 0
			if len(f) == 1 {
				continue
			}
			fs[i] = f[:1] + num(f[1:])
			arg++
			continue
		}
		if !arc || arg < 2 || arg > 4 {
			fs[i] = num(f)
		}
		arg++
	}
	return strings.Join(fs, " ")
}
