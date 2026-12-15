package svg

import (
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// WithFragment returns the markup src as the fragment of a URL shows it:
// through a <view> element by its id, an svgView() specification, or a
// spatial media fragment (xywh=), which crops the image to a region.
// What does not apply leaves src as it is.
func WithFragment(src, frag string) string {
	if frag == "" {
		return src
	}
	if f, err := url.PathUnescape(frag); err == nil {
		frag = f
	}
	if v := WithView(src, frag); v != src {
		return v
	}
	// The parameters of a media fragment, of which the last xywh counts.
	var view, xywh, at string
	bare := false // an id among them, which is no media fragment
	for _, p := range strings.Split(frag, "&") {
		switch {
		case strings.HasPrefix(p, "t="):
			if t, ok := fragmentTime(p[2:]); ok {
				at = t
			}
		case !strings.Contains(p, "="):
			if v := strings.TrimSpace(p); strings.HasPrefix(v, "svgView(") {
				view = v
			} else {
				bare = true
			}
		case strings.HasPrefix(p, "svgView("):
			view = p
		case strings.HasPrefix(p, "xywh="):
			if validXYWH(p[5:]) {
				xywh = p[5:]
			}
		}
	}
	if view != "" {
		if xywh != "" {
			// An svgView() is a fragment of its own, with no
			// other media fragment than a time.
			return src
		}
		src = withSVGView(src, view)
	}
	if xywh != "" && !bare {
		src = withXYWH(src, xywh)
	}
	if at != "" && !bare {
		src = setRootAttr(src, TimeAttr, at)
	}
	return src
}

// setRootAttr sets an attribute of the root svg element of src.
func setRootAttr(src, name, v string) string {
	i := strings.Index(src, "<svg")
	if i < 0 {
		return src
	}
	root := rootTag(src)
	tag, end := strings.CutSuffix(root, "/")
	if re := attrRe[name]; re != nil {
		tag = re.ReplaceAllLiteralString(tag, "")
	}
	tag += " " + name + `="` + html.EscapeString(v) + `"`
	if end {
		tag += "/"
	}
	return src[:i] + tag + src[i+len(root):]
}

var viewSpecRe = regexp.MustCompile(`^([A-Za-z]+)\(([^()]*(?:\([^()]*\)[^()]*)*)\)$`)

// withSVGView applies an svgView(...) specification: its viewBox,
// preserveAspectRatio and transform.
func withSVGView(src, spec string) string {
	inner, ok := strings.CutPrefix(spec, "svgView(")
	if !ok || !strings.HasSuffix(inner, ")") {
		return src
	}
	inner = inner[:len(inner)-1]
	// No white space is allowed around the parts.
	parts := strings.Split(inner, ";")
	for _, part := range parts {
		if !viewSpecRe.MatchString(part) {
			return src
		}
	}
	transform := ""
	for _, part := range parts {
		m := viewSpecRe.FindStringSubmatch(part)
		switch m[1] {
		case "viewBox":
			f := strings.Fields(strings.ReplaceAll(m[2], ",", " "))
			if len(f) != 4 {
				continue
			}
			ok := true
			var v [4]float64
			for i, s := range f {
				n, err := strconv.ParseFloat(s, 64)
				if err != nil {
					ok = false
				}
				v[i] = n
			}
			if !ok || v[2] < 0 || v[3] < 0 {
				continue
			}
			src = setRootAttr(src, "viewBox", strings.Join(f, " "))
		case "preserveAspectRatio":
			src = setRootAttr(src, "preserveAspectRatio", strings.TrimSpace(m[2]))
		case "transform":
			transform = strings.TrimSpace(m[2])
		}
	}
	if transform != "" {
		// The transform applies to the content, inside the viewBox.
		i := strings.Index(src, "<svg")
		if i < 0 {
			return src
		}
		root := rootTag(src)
		if strings.HasSuffix(root, "/") {
			return src
		}
		start := i + len(root) + 1
		end := strings.LastIndex(src, "</svg")
		if end < start {
			return src
		}
		src = src[:start] + `<g transform="` + html.EscapeString(transform) + `">` + src[start:end] + "</g>" + src[end:]
	}
	return src
}

// validXYWH tells whether v is the value of a spatial media fragment:
// whole pixels, or percentages, with a width and height above 0.
func validXYWH(v string) bool {
	_, _, ok := parseXYWH(v)
	return ok
}

func parseXYWH(v string) ([4]float64, bool, bool) {
	var r [4]float64
	pct := false
	if p, ok := strings.CutPrefix(v, "percent:"); ok {
		v, pct = p, true
	} else if p, ok := strings.CutPrefix(v, "pixel:"); ok {
		v = p
	}
	f := strings.Split(v, ",")
	if len(f) != 4 {
		return r, false, false
	}
	for i, s := range f {
		if s == "" || strings.ContainsAny(s, "+-eE ") || !pct && strings.Contains(s, ".") {
			return r, false, false
		}
		n, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return r, false, false
		}
		r[i] = n
	}
	if r[2] <= 0 || r[3] <= 0 || pct && (r[0]+r[2] > 100 || r[1]+r[3] > 100) {
		return r, false, false
	}
	return r, pct, true
}

// withXYWH shows src through the region of a spatial media fragment, in
// pixels of its natural size or percentages of it, clamped to the image:
// the region is its viewBox, and its size stays.
func withXYWH(src, v string) string {
	r, pct, ok := parseXYWH(v)
	if !ok {
		return src
	}
	if Empty(src) {
		return src // of no size
	}
	w, h := Size(src)
	if pct {
		r = [4]float64{r[0] * w / 100, r[1] * h / 100, r[2] * w / 100, r[3] * h / 100}
	}
	if r[0] >= w || r[1] >= h {
		return src
	}
	r[2], r[3] = min(r[2], w-r[0]), min(r[3], h-r[1])
	// The region in user units.
	tag := rootTag(src)
	vb := viewBox(attr(tag, "viewBox"))
	ux, uy, uw, uh := r[0], r[1], r[2], r[3]
	if vb[2] > 0 && vb[3] > 0 {
		sx, sy := vb[2]/w, vb[3]/h
		ax, ay, slice := aspect(attr(tag, "preserveAspectRatio"))
		ox, oy := 0.0, 0.0
		if ax >= 0 {
			s := max(sx, sy)
			if slice {
				s = min(sx, sy)
			}
			ox, oy = (vb[2]-w*s)*ax, (vb[3]-h*s)*ay
			sx, sy = s, s
		}
		ux, uy, uw, uh = vb[0]+ox+r[0]*sx, vb[1]+oy+r[1]*sy, r[2]*sx, r[3]*sy
	}
	num := func(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
	return setRootAttr(src, "viewBox", num(ux)+" "+num(uy)+" "+num(uw)+" "+num(uh))
}

// Empty tells that the width or the height of src is given as 0.
func Empty(src string) bool {
	for _, k := range []string{"width", "height"} {
		if v := attr(rootTag(src), k); v != "" && !strings.HasSuffix(strings.TrimSpace(v), "%") && length(v) == 0 {
			return true
		}
	}
	return false
}

// TimeAttr is the attribute of the root element with the time, in
// seconds, that the temporal media fragment of the URL of the image
// starts its animations at.
const TimeAttr = "data-w4w-time"

// fragmentTime returns the start of the temporal media fragment v (the
// value of t=) in seconds, as a number: a normal play time, with npt: or
// without, of seconds or of hours, minutes and seconds.
func fragmentTime(v string) (string, bool) {
	v = strings.TrimPrefix(v, "npt:")
	start, _, _ := strings.Cut(v, ",")
	if start == "" {
		return "0", true
	}
	secs := 0.0
	parts := strings.Split(start, ":")
	if len(parts) > 3 {
		return "", false
	}
	for i, p := range parts {
		f, err := strconv.ParseFloat(p, 64)
		if err != nil || f < 0 || i < len(parts)-1 && strings.Contains(p, ".") {
			return "", false
		}
		secs = secs*60 + f
	}
	return strconv.FormatFloat(secs, 'f', -1, 64), true
}
