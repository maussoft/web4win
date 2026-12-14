package svg

import (
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// oksvg keeps the points of shapes to 1/64 of a user unit, which shows where
// a user unit is large, as with a small viewBox, and makes the edges of the
// same shape differ in images that scale it differently. So it is given
// shapes many times their size, marked with a stroke-linegap, an oksvg
// extension no SVG uses, that fineUnit knows them by: as many times as its
// fixed point numbers have room for.
var fineSizes = []struct {
	by   float64
	mark string
	fn   uintptr
}{
	{1 << 20, "flat", reflect.ValueOf(rasterx.FlatGap).Pointer()},
	{1 << 15, "round", reflect.ValueOf(rasterx.RoundGap).Pointer()},
	{1 << 10, "cubic", reflect.ValueOf(rasterx.CubicGap).Pointer()},
	{1 << 4, "quadratic", reflect.ValueOf(rasterx.QuadraticGap).Pointer()},
}

// fineUnit returns how many times its size the path p is, see fineSizes.
func fineUnit(p *oksvg.SvgPath) float64 {
	if p.LineGap != nil {
		fn := reflect.ValueOf(p.LineGap).Pointer()
		for _, f := range fineSizes {
			if f.fn == fn {
				return f.by
			}
		}
	}
	return 1
}

var (
	shapeTagRe = regexp.MustCompile(`<(?:path|rect|circle|ellipse|line|polyline|polygon)\s[^>]*>`)
	geomAttrRe = regexp.MustCompile(`(\s(x|y|width|height|cx|cy|r|rx|ry|x1|y1|x2|y2|points|d)\s*=\s*)("[^"]*"|'[^']*')`)
)

// fineShapes writes the shapes in src larger, see fineSizes, but for those
// that are too large for that or that oksvg cannot read.
func fineShapes(src string) string {
	return shapeTagRe.ReplaceAllStringFunc(src, func(tag string) string {
		reach := shapeReach(tag)
		for _, f := range fineSizes {
			if !(reach*f.by < 1<<24) {
				continue
			}
			if out, ok := scaleShape(tag, f.by); ok {
				i := strings.IndexAny(out, " \t\r\n\f")
				return out[:i] + ` stroke-linegap="` + f.mark + `"` + out[i:]
			}
		}
		return tag
	})
}

// shapeReach returns how far from the origin the points of a shape can be,
// control points too, from the attributes in its tag.
func shapeReach(tag string) float64 {
	reach, sum := 0.0, 0.0
	for _, m := range geomAttrRe.FindAllStringSubmatch(tag, -1) {
		v := m[3][1 : len(m[3])-1]
		switch m[2] {
		case "d":
			reach = max(reach, pathReach(v))
		case "points":
			for _, f := range strings.Fields(strings.ReplaceAll(v, ",", " ")) {
				n, _ := strconv.ParseFloat(f, 64)
				reach = max(reach, math.Abs(n))
			}
		default:
			n, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(v), "px"), 64)
			sum += math.Abs(n)
		}
	}
	return max(reach, sum)
}

// pathReach is shapeReach for path data.
func pathReach(d string) float64 {
	f := strings.Fields(CleanPath(d))
	var x, y, sx, sy, cx, cy, reach float64
	var last byte
	to := func(px, py float64) { reach = max(reach, math.Abs(px), math.Abs(py)) }
	for i := 0; i < len(f); {
		cmd := f[i][0]
		up := cmd &^ 0x20
		n := pathArgs[up]
		var a [7]float64
		for k := range n {
			if i+k < len(f) {
				s := f[i+k]
				if k == 0 {
					s = s[1:]
				}
				a[k], _ = strconv.ParseFloat(s, 64)
			}
		}
		i += max(n, 1)
		ox, oy := 0.0, 0.0
		if cmd != up {
			ox, oy = x, y
		}
		if up == 'S' && last != 'C' && last != 'S' || up == 'T' && last != 'Q' && last != 'T' {
			cx, cy = x, y
		}
		// The control point before it, the other way.
		mx, my := 2*x-cx, 2*y-cy
		switch up {
		case 'M':
			x, y = ox+a[0], oy+a[1]
			sx, sy = x, y
		case 'L':
			x, y = ox+a[0], oy+a[1]
		case 'H':
			x = ox + a[0]
		case 'V':
			y = oy + a[0]
		case 'C':
			to(ox+a[0], oy+a[1])
			cx, cy, x, y = ox+a[2], oy+a[3], ox+a[4], oy+a[5]
		case 'S':
			to(mx, my)
			cx, cy, x, y = ox+a[0], oy+a[1], ox+a[2], oy+a[3]
		case 'Q':
			cx, cy, x, y = ox+a[0], oy+a[1], ox+a[2], oy+a[3]
		case 'T':
			cx, cy, x, y = mx, my, ox+a[0], oy+a[1]
		case 'A':
			// The radii are at least half of the way, and the ellipse is
			// within twice those.
			r := 2*max(math.Abs(a[0]), math.Abs(a[1])) + 2*math.Hypot(ox+a[5]-x, oy+a[6]-y)
			x, y = ox+a[5], oy+a[6]
			to(math.Abs(x)+r, math.Abs(y)+r)
		case 'Z':
			x, y = sx, sy
		}
		to(x, y)
		if up == 'C' || up == 'S' || up == 'Q' || up == 'T' {
			to(cx, cy)
		}
		last = up
	}
	return reach
}

// scaleShape returns the tag of a shape with its geometry by times as large.
func scaleShape(tag string, by float64) (string, bool) {
	ok := true
	num := func(s string) string {
		f, err := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 64)
		if err != nil {
			ok = false
			return s
		}
		return strconv.FormatFloat(f*by, 'f', -1, 64)
	}
	out := geomAttrRe.ReplaceAllStringFunc(tag, func(a string) string {
		if !ok {
			return a
		}
		m := geomAttrRe.FindStringSubmatch(a)
		v := m[3][1 : len(m[3])-1]
		switch m[2] {
		case "d":
			v = scalePath(CleanPath(v), num)
		case "points":
			fs := strings.Fields(strings.ReplaceAll(v, ",", " "))
			for i, f := range fs {
				fs[i] = num(f)
			}
			v = strings.Join(fs, " ")
		default:
			v = num(strings.TrimSpace(v))
		}
		return m[1] + m[3][:1] + v + m[3][:1]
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
