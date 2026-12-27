package svg

import (
	"encoding/xml"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/maussoft/web4win/internal/css"
)

// An xnode is an element of SVG markup.
type xnode struct {
	name   string
	attrs  map[string]string
	kids   []*xnode
	parent *xnode
	// Where its content starts and ends in the markup.
	content, close int
	// Where its start tag starts and its end tag ends.
	start, end int
	src        string // of the root: the markup
}

// parseTree reads SVG markup into a tree of elements, leniently: the
// root is a node without a name that holds the top level elements.
func parseTree(src string) *xnode {
	d := xml.NewDecoder(strings.NewReader(src))
	d.Strict = false
	d.AutoClose = xml.HTMLAutoClose
	d.Entity = xml.HTMLEntity
	root := &xnode{attrs: map[string]string{}, src: src}
	cur := root
	for {
		at := int(d.InputOffset())
		tok, err := d.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			if c, ok := svgNames[strings.ToLower(name)]; ok {
				name = c
			}
			n := &xnode{name: name, attrs: map[string]string{}, parent: cur, start: at}
			for _, a := range t.Attr {
				if a.Name.Space == "xmlns" || a.Name.Local == "xmlns" {
					continue
				}
				n.attrs[a.Name.Local] = a.Value
			}
			n.content = int(d.InputOffset())
			n.close = n.content
			cur.kids = append(cur.kids, n)
			cur = n
		case xml.EndElement:
			if cur.parent != nil {
				cur.close = max(cur.content, at)
				cur.end = int(d.InputOffset())
				cur = cur.parent
			}
		}
	}
	return root
}

// svgNames are the names of the elements of filters by their lower case,
// which an HTML parser that does not know them all leaves.
var svgNames = map[string]string{}

func init() {
	for _, n := range strings.Fields(`feBlend feColorMatrix feComponentTransfer feComposite
		feConvolveMatrix feDiffuseLighting feDisplacementMap feDistantLight feDropShadow
		feFlood feFuncA feFuncB feFuncG feFuncR feGaussianBlur feImage feMerge feMergeNode
		feMorphology feOffset fePointLight feSpecularLighting feSpotLight feTile
		feTurbulence clipPath linearGradient radialGradient foreignObject`) {
		svgNames[strings.ToLower(n)] = n
	}
}

// byID returns the element of the tree with the id, or nil.
func (n *xnode) byID(id string) *xnode {
	if n.attrs["id"] == id && n.name != "" {
		return n
	}
	for _, k := range n.kids {
		if f := k.byID(id); f != nil {
			return f
		}
	}
	return nil
}

// prop returns the value of a presentation attribute or property of n,
// from its style attribute or else the attribute, and whether it has one.
func (n *xnode) prop(name string) (string, bool) {
	if st, ok := n.attrs["style"]; ok && strings.Contains(st, name) {
		v, found := "", false
		for _, d := range css.ParseInline(st) {
			if d.Prop == name {
				v, found = strings.TrimSpace(d.Value), true
			}
		}
		if found {
			return v, true
		}
	}
	v, ok := n.attrs[name]
	return strings.TrimSpace(v), ok
}

// linear tells whether the primitive or filter n works in linearRGB, as
// color-interpolation-filters, which is inherited, says.
func (n *xnode) linear() bool {
	for e := n; e != nil; e = e.parent {
		v, ok := e.prop("color-interpolation-filters")
		if !ok || v == "inherit" || v == "" {
			continue
		}
		switch strings.ToLower(v) {
		case "srgb":
			return false
		case "linearrgb", "auto":
			return true
		}
	}
	return true
}

// A Filter is an SVG <filter> element, which a filter property refers to
// with url().
type Filter struct {
	userSpace bool      // filterUnits="userSpaceOnUse"
	primBox   bool      // primitiveUnits="objectBoundingBox"
	region    [4]string // x, y, width and height
	fontSize  float64
	prims     []*xnode
}

// FindFilter returns the <filter> element with the id in the SVG markup
// src, or nil when there is none.
func FindFilter(src, id string) *Filter {
	n := parseTree(src).byID(id)
	if n == nil || n.name != "filter" {
		return nil
	}
	return newFilter(n)
}

func newFilter(n *xnode) *Filter {
	f := &Filter{region: [4]string{"-10%", "-10%", "120%", "120%"}, fontSize: 16}
	f.userSpace = n.attrs["filterUnits"] == "userSpaceOnUse"
	f.primBox = n.attrs["primitiveUnits"] == "objectBoundingBox"
	for i, name := range []string{"x", "y", "width", "height"} {
		if v, ok := n.attrs[name]; ok {
			f.region[i] = v
		}
	}
	for e := n; e != nil; e = e.parent {
		if v, ok := e.prop("font-size"); ok {
			if px := length(v); px > 0 {
				f.fontSize = px
				break
			}
		}
	}
	for _, k := range n.kids {
		if strings.HasPrefix(k.name, "fe") {
			f.prims = append(f.prims, k)
		}
	}
	return f
}

// A Space places a filtered element on the pixels it is filtered in.
type Space struct {
	BBox   [4]float64 // the bounding box of the element in user units: x, y, width, height
	VW, VH float64    // the size of the viewport in user units, which percentages are of
	// A user unit at (x, y) is the pixel at (x*A+C, y*D+F).
	A, D, C, F float64
	// The element is tainted: it was filtered with currentcolor before.
	Tainted bool
	// The colour of currentcolor.
	Color css.Color
}

// number parses a length of a filter: a number, in px or em, a
// percentage of pct, or a calc() sum of them.
func (f *Filter) number(s string, pct float64) (float64, bool) {
	s = strings.TrimSpace(s)
	if in, ok := strings.CutPrefix(strings.ToLower(s), "calc("); ok {
		in, ok = strings.CutSuffix(in, ")")
		if !ok {
			return 0, false
		}
		in = strings.ReplaceAll(in, " - ", " + -")
		sum := 0.0
		for t := range strings.SplitSeq(in, " + ") {
			v, ok := f.number(t, pct)
			if !ok {
				return 0, false
			}
			sum += v
		}
		return sum, true
	}
	mul := 1.0
	switch {
	case strings.HasSuffix(s, "%"):
		s, mul = s[:len(s)-1], pct/100
	case strings.HasSuffix(s, "px"):
		s = s[:len(s)-2]
	case strings.HasSuffix(s, "em"):
		s, mul = s[:len(s)-2], f.fontSize
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v * mul, true
}

// rect resolves x, y, width and height in user units, in the units of
// the bounding box when obb, else of user space. A value that is missing
// or wrong is that of def.
func (f *Filter) rect(vals [4]string, obb bool, sp *Space, def [4]float64) [4]float64 {
	out := def
	for i, s := range vals {
		if s == "" {
			continue
		}
		var v float64
		var ok bool
		if obb {
			v, ok = f.number(s, 1)
			if i%2 == 0 {
				v *= sp.BBox[2]
			} else {
				v *= sp.BBox[3]
			}
			if i < 2 {
				v += sp.BBox[i]
			}
		} else {
			base := sp.VW
			if i%2 == 1 {
				base = sp.VH
			}
			v, ok = f.number(s, base)
		}
		if ok {
			out[i] = v
		}
	}
	return out
}

// Region returns the filter region in user units.
func (f *Filter) Region(sp Space) [4]float64 {
	return f.rect(f.region, !f.userSpace, &sp, [4]float64{})
}

// A prect is a rectangle of pixels, x0 and y0 in it and x1 and y1 not.
type prect struct{ x0, y0, x1, y1 int }

func (r prect) intersect(o prect) prect {
	r = prect{max(r.x0, o.x0), max(r.y0, o.y0), min(r.x1, o.x1), min(r.y1, o.y1)}
	if r.x0 >= r.x1 || r.y0 >= r.y1 {
		return prect{}
	}
	return r
}

func (r prect) empty() bool { return r.x0 >= r.x1 || r.y0 >= r.y1 }

// pixels returns the pixels of a rectangle in user units.
func (sp *Space) pixels(r [4]float64) prect {
	x0, x1 := r[0]*sp.A+sp.C, (r[0]+r[2])*sp.A+sp.C
	y0, y1 := r[1]*sp.D+sp.F, (r[1]+r[3])*sp.D+sp.F
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	const big = 1 << 24
	x0, x1 = max(-big, min(big, x0)), max(-big, min(big, x1))
	y0, y1 = max(-big, min(big, y0)), max(-big, min(big, y1))
	return prect{int(math.Round(x0)), int(math.Round(y0)), int(math.Round(x1)), int(math.Round(y1))}
}

// An fimg is the result of a filter primitive: premultiplied red, green,
// blue and alpha, from 0 to 1, of the pixels of the whole buffer, of
// which only those in r are not transparent.
type fimg struct {
	px      []float32
	r       prect
	user    [4]float64 // r in user units, the subregion
	linear  bool       // in linearRGB, else sRGB
	tainted bool       // made with currentcolor, see Filter Effects 1
}

// fctx is a filter being applied.
type fctx struct {
	f       *Filter
	sp      Space
	w, h    int
	region  [4]float64 // the filter region in user units
	reg     prect      // the filter region in pixels, in the buffer
	src     *fimg
	alpha   *fimg // SourceAlpha, once made
	results map[string]*fimg
	last    *fimg
}

// Apply filters the w by h pixels px, premultiplied red, green, blue and
// alpha from 0 to 1, with f, in the space sp. It reports whether the
// result is tainted, see Space.
func (f *Filter) Apply(px []float32, w, h int, sp Space) bool {
	region := f.Region(sp)
	if region[2] <= 0 || region[3] <= 0 {
		// A filter region of no size: the element is not drawn.
		clear(px)
		return sp.Tainted
	}
	c := &fctx{f: f, sp: sp, w: w, h: h, region: region, results: map[string]*fimg{}}
	c.reg = sp.pixels(region).intersect(prect{0, 0, w, h})
	c.src = &fimg{px: make([]float32, len(px)), r: c.reg, user: region, tainted: sp.Tainted}
	c.copyRect(c.src.px, px, c.reg)
	for _, n := range f.prims {
		out := c.run(n)
		if out == nil {
			continue
		}
		if name := n.attrs["result"]; name != "" {
			c.results[name] = out
		}
		c.last = out
	}
	clear(px)
	if c.last == nil {
		return sp.Tainted
	}
	res := c.convert(c.last, false)
	c.copyRect(px, res.px, res.r.intersect(c.reg))
	return res.tainted
}

// copyRect copies the pixels of r from src to dst.
func (c *fctx) copyRect(dst, src []float32, r prect) {
	for y := r.y0; y < r.y1; y++ {
		i, j := (y*c.w+r.x0)*4, (y*c.w+r.x1)*4
		copy(dst[i:j], src[i:j])
	}
}

// newImg returns a transparent image of the subregion r.
func (c *fctx) newImg(r prect, user [4]float64, linear bool) *fimg {
	return &fimg{px: make([]float32, c.w*c.h*4), r: r, user: user, linear: linear}
}

// input returns the image that the in attribute value names, and
// whether it is a standard input.
func (c *fctx) input(name string) (*fimg, bool) {
	switch name {
	case "SourceGraphic":
		return c.src, true
	case "SourceAlpha":
		if c.alpha == nil {
			a := &fimg{px: make([]float32, len(c.src.px)), r: c.src.r, user: c.src.user, tainted: c.src.tainted}
			for i := 3; i < len(a.px); i += 4 {
				a.px[i] = c.src.px[i]
			}
			c.alpha = a
		}
		return c.alpha, true
	case "BackgroundImage", "BackgroundAlpha", "FillPaint", "StrokePaint":
		return &fimg{px: make([]float32, len(c.src.px)), r: c.reg, user: c.region}, true
	}
	if r, ok := c.results[name]; ok {
		return r, false
	}
	if c.last != nil {
		return c.last, false
	}
	return c.src, true
}

// convert returns m in linearRGB or sRGB.
func (c *fctx) convert(m *fimg, linear bool) *fimg {
	if m.linear == linear {
		return m
	}
	out := &fimg{px: make([]float32, len(m.px)), r: m.r, user: m.user, linear: linear, tainted: m.tainted}
	conv := linearToSRGB32
	if linear {
		conv = sRGBToLinear32
	}
	r := m.r
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			i := (y*c.w + x) * 4
			a := m.px[i+3]
			if a <= 0 {
				continue
			}
			for k := range 3 {
				out.px[i+k] = conv(min(1, m.px[i+k]/a)) * a
			}
			out.px[i+3] = a
		}
	}
	return out
}

var sRGBLUT, linearLUT [4097]float32

func init() {
	for i := range sRGBLUT {
		v := float64(i) / 4096
		if v <= 0.04045 {
			sRGBLUT[i] = float32(v / 12.92)
		} else {
			sRGBLUT[i] = float32(math.Pow((v+0.055)/1.055, 2.4))
		}
		linearLUT[i] = float32(linearToSRGB(v))
	}
}

func lookup(t *[4097]float32, v float32) float32 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	f := v * 4096
	i := int(f)
	return t[i] + (t[i+1]-t[i])*(f-float32(i))
}

func sRGBToLinear32(v float32) float32 { return lookup(&sRGBLUT, v) }
func linearToSRGB32(v float32) float32 { return lookup(&linearLUT, v) }

// run applies the filter primitive n, and returns its result.
func (c *fctx) run(n *xnode) *fimg {
	linear := n.linear()
	var ins []*fimg
	std := false
	in := func(attr string) *fimg {
		m, s := c.input(n.attrs[attr])
		std = std || s
		ins = append(ins, m)
		return m
	}
	var in1, in2 *fimg
	switch n.name {
	case "feFlood", "feTurbulence", "feImage":
	case "feComposite", "feBlend", "feDisplacementMap":
		in1, in2 = in("in"), in("in2")
	case "feMerge":
		for _, k := range n.kids {
			if k.name == "feMergeNode" {
				m, s := c.input(k.attrs["in"])
				std = std || s
				ins = append(ins, m)
			}
		}
	default:
		in1 = in("in")
	}
	// The subregion: the union of those of the inputs, or the filter
	// region, as far as the attributes do not say otherwise.
	def := c.region
	if len(ins) > 0 && !std && n.name != "feTile" {
		def = ins[0].user
		for _, m := range ins[1:] {
			x0, y0 := min(def[0], m.user[0]), min(def[1], m.user[1])
			x1, y1 := max(def[0]+def[2], m.user[0]+m.user[2]), max(def[1]+def[3], m.user[1]+m.user[3])
			def = [4]float64{x0, y0, x1 - x0, y1 - y0}
		}
	}
	var vals [4]string
	for i, name := range []string{"x", "y", "width", "height"} {
		vals[i] = n.attrs[name]
	}
	user := c.f.rect(vals, c.f.primBox, &c.sp, def)
	if user[2] < 0 || user[3] < 0 {
		user[2], user[3] = 0, 0
	}
	r := c.sp.pixels(user).intersect(c.reg)
	out := c.newImg(r, user, linear)
	for _, m := range ins {
		out.tainted = out.tainted || m.tainted
	}
	if r.empty() {
		return out
	}
	conv := func(m *fimg) *fimg { return c.convert(m, linear) }
	switch n.name {
	case "feFlood":
		c.flood(out, n, linear)
	case "feOffset":
		dx, dy := c.lengths(n.attrs["dx"], n.attrs["dy"], 0, 0)
		c.offset(out, conv(in1), dx, dy)
	case "feGaussianBlur":
		sx, sy, ok := c.pair(n.attrs["stdDeviation"], 0)
		if !ok {
			return out // an error: transparent
		}
		// A negative deviation is taken as zero: no blur that way.
		sx, sy = max(sx, 0), max(sy, 0)
		sx, sy = c.scaleLen(sx, sy)
		c.copyRect(out.px, conv(in1).px, r)
		blurImage(out.px, c.w, c.h, r, sx, sy)
	case "feColorMatrix":
		m, ok := colorMatrixOf(n.attrs["type"], n.attrs["values"], hasAttr(n, "values"))
		if !ok {
			m = [20]float64{1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0}
		}
		c.colorMatrix(out, conv(in1), m)
	case "feComponentTransfer":
		c.componentTransfer(out, conv(in1), n)
	case "feComposite":
		c.composite(out, conv(in1), conv(in2), n)
	case "feBlend":
		c.blend(out, conv(in1), conv(in2), n.attrs["mode"])
	case "feMerge":
		for _, m := range ins {
			c.over(out, conv(m))
		}
	case "feMorphology":
		rx, ry, ok := c.pair(n.attrs["radius"], 0)
		src := conv(in1)
		if !ok || rx <= 0 || ry <= 0 {
			// Disabled: the input as it is, unless the radius is wrong.
			if ok && rx >= 0 && ry >= 0 {
				c.copyRect(out.px, src.px, r)
			}
			return out
		}
		rx, ry = c.scaleLen(rx, ry)
		c.morphology(out, src, int(math.Round(rx)), int(math.Round(ry)), n.attrs["operator"] == "dilate")
	case "feConvolveMatrix":
		c.convolve(out, conv(in1), n)
	case "feTile":
		c.tile(out, conv(in1))
	case "feDropShadow":
		c.dropShadow(out, conv(in1), n, linear)
	case "feDisplacementMap":
		if in2.tainted {
			// A map made with currentcolor would tell what it is.
			c.copyRect(out.px, in1.px, r)
		} else {
			c.displace(out, in1, conv(in2), n)
		}
		out.linear = in1.linear
	case "feTurbulence":
		c.turbulence(out, n)
	case "feImage":
		c.image(out, n, linear)
	case "feDiffuseLighting", "feSpecularLighting":
		c.lighting(out, conv(in1), n, linear)
	}
	return out
}

func hasAttr(n *xnode, name string) bool {
	_, ok := n.attrs[name]
	return ok
}

// numbers parses a list of numbers separated by spaces or commas.
func numbers(s string) ([]float64, bool) {
	var out []float64
	for _, f := range strings.Fields(strings.ReplaceAll(s, ",", " ")) {
		v, err := strconv.ParseFloat(f, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, false
		}
		out = append(out, v)
	}
	return out, true
}

// pair parses a <number-optional-number>, def when it is missing.
func (c *fctx) pair(s string, def float64) (float64, float64, bool) {
	if strings.TrimSpace(s) == "" {
		return def, def, true
	}
	v, ok := numbers(s)
	switch {
	case !ok || len(v) == 0 || len(v) > 2:
		return 0, 0, false
	case len(v) == 1:
		return v[0], v[0], true
	}
	return v[0], v[1], true
}

// scaleLen returns the lengths x and y in pixels, horizontal and vertical.
func (c *fctx) scaleLen(x, y float64) (float64, float64) {
	if c.f.primBox {
		x, y = x*c.sp.BBox[2], y*c.sp.BBox[3]
	}
	return math.Abs(x * c.sp.A), math.Abs(y * c.sp.D)
}

// lengths returns the offsets x and y in pixels, defx and defy when they
// are missing or wrong.
func (c *fctx) lengths(xs, ys string, defx, defy float64) (float64, float64) {
	x, err := strconv.ParseFloat(strings.TrimSpace(xs), 64)
	if err != nil {
		x = defx
	}
	y, err := strconv.ParseFloat(strings.TrimSpace(ys), 64)
	if err != nil {
		y = defy
	}
	if c.f.primBox {
		x, y = x*c.sp.BBox[2], y*c.sp.BBox[3]
	}
	return x * c.sp.A, y * c.sp.D
}

// floodColor returns the colour of the flood-color and flood-opacity (or
// lighting-color) of n, premultiplied, in linearRGB when linear.
func (c *fctx) floodColor(out *fimg, n *xnode, prop, def string, opacity string, linear bool) [4]float32 {
	v, ok := n.prop(prop)
	if !ok || v == "" || v == "inherit" {
		v = def
	}
	col, cur, ok := css.ParseColor(v)
	if !ok {
		col, _, _ = css.ParseColor(def)
	} else if cur {
		out.tainted = true
		col, _ = css.ParseColorWith(v, c.color(n))
	}
	a := float64(col.A) / 255
	if opacity != "" {
		if o, ok := n.prop(opacity); ok {
			if p, isPct := strings.CutSuffix(o, "%"); isPct {
				if f, err := strconv.ParseFloat(p, 64); err == nil {
					a *= max(0, min(1, f/100))
				}
			} else if f, err := strconv.ParseFloat(o, 64); err == nil {
				a *= max(0, min(1, f))
			}
		}
	}
	p := [4]float32{float32(col.R) / 255, float32(col.G) / 255, float32(col.B) / 255, float32(a)}
	if linear {
		for k := range 3 {
			p[k] = sRGBToLinear32(p[k])
		}
	}
	for k := range 3 {
		p[k] *= p[3]
	}
	return p
}

// color returns the colour of currentcolor for n: its color property.
func (c *fctx) color(n *xnode) css.Color {
	for e := n; e != nil; e = e.parent {
		if v, ok := e.prop("color"); ok && v != "inherit" && v != "currentcolor" {
			if col, _, ok := css.ParseColor(v); ok {
				return col
			}
		}
	}
	return c.sp.Color
}

func (c *fctx) flood(out *fimg, n *xnode, linear bool) {
	col := c.floodColor(out, n, "flood-color", "black", "flood-opacity", linear)
	c.fill(out, col)
}

// fill fills the subregion of out with the colour col.
func (c *fctx) fill(out *fimg, col [4]float32) {
	r := out.r
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			copy(out.px[(y*c.w+x)*4:], col[:])
		}
	}
}

// offset moves the pixels of in by dx and dy into out.
func (c *fctx) offset(out, in *fimg, dx, dy float64) {
	ox, oy := int(math.Round(dx)), int(math.Round(dy))
	r := out.r
	for y := r.y0; y < r.y1; y++ {
		sy := y - oy
		if sy < in.r.y0 || sy >= in.r.y1 {
			continue
		}
		for x := r.x0; x < r.x1; x++ {
			sx := x - ox
			if sx < in.r.x0 || sx >= in.r.x1 {
				continue
			}
			copy(out.px[(y*c.w+x)*4:(y*c.w+x)*4+4], in.px[(sy*c.w+sx)*4:])
		}
	}
}

// colorMatrix applies the matrix m to the colours of in, not
// premultiplied.
func (c *fctx) colorMatrix(out, in *fimg, m [20]float64) {
	r := out.r
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			i := (y*c.w + x) * 4
			col := unpremul(in.px[i : i+4])
			var o [4]float64
			for k := range 4 {
				o[k] = max(0, min(1, m[k*5]*col[0]+m[k*5+1]*col[1]+m[k*5+2]*col[2]+m[k*5+3]*col[3]+m[k*5+4]))
			}
			premul(out.px[i:i+4], o)
		}
	}
}

func unpremul(p []float32) [4]float64 {
	a := float64(p[3])
	if a <= 0 {
		return [4]float64{}
	}
	return [4]float64{min(1, float64(p[0])/a), min(1, float64(p[1])/a), min(1, float64(p[2])/a), min(1, a)}
}

func premul(p []float32, c [4]float64) {
	a := max(0, min(1, c[3]))
	for k := range 3 {
		p[k] = float32(max(0, min(1, c[k])) * a)
	}
	p[3] = float32(a)
}

// componentTransfer applies the transfer functions of the feFuncR, G, B
// and A in n.
func (c *fctx) componentTransfer(out, in *fimg, n *xnode) {
	var funcs [4]func(float64) float64
	for _, k := range n.kids {
		ch := strings.Index("RGBA", strings.TrimPrefix(k.name, "feFunc"))
		if !strings.HasPrefix(k.name, "feFunc") || len(k.name) != 7 || ch < 0 {
			continue
		}
		funcs[ch] = transferFunc(k)
	}
	r := out.r
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			i := (y*c.w + x) * 4
			col := unpremul(in.px[i : i+4])
			for k, f := range funcs {
				if f != nil {
					col[k] = f(col[k])
				}
			}
			premul(out.px[i:i+4], col)
		}
	}
}

// transferFunc returns the function of an feFuncX element, nil for the
// identity.
func transferFunc(k *xnode) func(float64) float64 {
	num := func(name string, def float64) float64 {
		if v, err := strconv.ParseFloat(strings.TrimSpace(k.attrs[name]), 64); err == nil {
			return v
		}
		return def
	}
	switch k.attrs["type"] {
	case "table", "discrete":
		vs, ok := numbers(k.attrs["tableValues"])
		if !ok || len(vs) == 0 {
			return nil
		}
		n := len(vs)
		if k.attrs["type"] == "discrete" {
			return func(c float64) float64 {
				i := min(n-1, int(math.Floor(c*float64(n))))
				return vs[max(0, i)]
			}
		}
		if n == 1 {
			return func(float64) float64 { return vs[0] }
		}
		return func(c float64) float64 {
			f := c * float64(n-1)
			i := min(n-2, int(math.Floor(f)))
			return vs[i] + (f-float64(i))*(vs[i+1]-vs[i])
		}
	case "linear":
		s, b := num("slope", 1), num("intercept", 0)
		return func(c float64) float64 { return s*c + b }
	case "gamma":
		a, e, o := num("amplitude", 1), num("exponent", 1), num("offset", 0)
		return func(c float64) float64 { return a*math.Pow(c, e) + o }
	}
	return nil
}

// composite combines in1 and in2 with the operator of n.
func (c *fctx) composite(out, in1, in2 *fimg, n *xnode) {
	op := n.attrs["operator"]
	var k [4]float32
	if op == "arithmetic" {
		for i, name := range []string{"k1", "k2", "k3", "k4"} {
			if v, err := strconv.ParseFloat(strings.TrimSpace(n.attrs[name]), 64); err == nil {
				k[i] = float32(v)
			}
		}
	}
	r := out.r
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			i := (y*c.w + x) * 4
			a, b := in1.at(c, x, y), in2.at(c, x, y)
			o := out.px[i : i+4 : i+4]
			aa, ba := a[3], b[3]
			for ch := range 4 {
				var v float32
				switch op {
				case "in":
					v = a[ch] * ba
				case "out":
					v = a[ch] * (1 - ba)
				case "atop":
					v = a[ch]*ba + b[ch]*(1-aa)
				case "xor":
					v = a[ch]*(1-ba) + b[ch]*(1-aa)
				case "lighter":
					v = a[ch] + b[ch]
				case "arithmetic":
					v = k[0]*a[ch]*b[ch] + k[1]*a[ch] + k[2]*b[ch] + k[3]
				default:
					v = a[ch] + b[ch]*(1-aa)
				}
				o[ch] = max(0, min(1, v))
			}
			for ch := range 3 {
				o[ch] = min(o[ch], o[3])
			}
		}
	}
}

// at returns the pixel at x, y: transparent outside the subregion.
func (m *fimg) at(c *fctx, x, y int) [4]float32 {
	if x < m.r.x0 || x >= m.r.x1 || y < m.r.y0 || y >= m.r.y1 {
		return [4]float32{}
	}
	i := (y*c.w + x) * 4
	return [4]float32(m.px[i : i+4])
}

// over draws in over out.
func (c *fctx) over(out, in *fimg) {
	r := out.r.intersect(in.r)
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			i := (y*c.w + x) * 4
			s := in.px[i : i+4 : i+4]
			d := out.px[i : i+4 : i+4]
			k := 1 - s[3]
			for ch := range 4 {
				d[ch] = s[ch] + d[ch]*k
			}
		}
	}
}

// blend blends in1 over in2 in the mode.
func (c *fctx) blend(out, in1, in2 *fimg, mode string) {
	if mode == "" || !BlendModes[mode] {
		mode = "normal"
	}
	r := out.r
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			i := (y*c.w + x) * 4
			s, b := in1.at(c, x, y), in2.at(c, x, y)
			as, ab := float64(s[3]), float64(b[3])
			o := out.px[i : i+4 : i+4]
			var mix [3]float64
			if as > 0 && ab > 0 && mode != "normal" {
				cs := [3]float64{float64(s[0]) / as, float64(s[1]) / as, float64(s[2]) / as}
				cb := [3]float64{float64(b[0]) / ab, float64(b[1]) / ab, float64(b[2]) / ab}
				mix = Blend(mode, cb, cs)
			}
			for ch := range 3 {
				v := (1-ab)*float64(s[ch]) + (1-as)*float64(b[ch])
				if mode == "normal" {
					v = float64(s[ch]) + (1-as)*float64(b[ch])
				} else {
					v += as * ab * mix[ch]
				}
				o[ch] = float32(max(0, v))
			}
			o[3] = float32(as + ab - as*ab)
			for ch := range 3 {
				o[ch] = min(o[ch], o[3])
			}
		}
	}
}

// morphology erodes or dilates in by rx and ry pixels.
func (c *fctx) morphology(out, in *fimg, rx, ry int, dilate bool) {
	r := out.r
	pick := func(a, b float32) float32 {
		if dilate {
			return max(a, b)
		}
		return min(a, b)
	}
	tmp := make([]float32, len(in.px))
	// Horizontally, over the rows that the vertical pass reads.
	for y := max(0, r.y0-ry); y < min(c.h, r.y1+ry); y++ {
		for x := r.x0; x < r.x1; x++ {
			for ch := range 4 {
				var v float32
				for k := x - rx; k <= x+rx; k++ {
					p := in.at(c, k, y)[ch]
					if k == x-rx {
						v = p
					} else {
						v = pick(v, p)
					}
				}
				tmp[(y*c.w+x)*4+ch] = v
			}
		}
	}
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			for ch := range 4 {
				var v float32
				for k := y - ry; k <= y+ry; k++ {
					var p float32
					if k >= 0 && k < c.h {
						p = tmp[(k*c.w+x)*4+ch]
					}
					if k == y-ry {
						v = p
					} else {
						v = pick(v, p)
					}
				}
				out.px[(y*c.w+x)*4+ch] = v
			}
		}
	}
}

// convolve applies the feConvolveMatrix n to in.
func (c *fctx) convolve(out, in *fimg, n *xnode) {
	ox, oy, ok := c.pair(n.attrs["order"], 3)
	if !ok || ox < 1 || oy < 1 || ox != math.Trunc(ox) || oy != math.Trunc(oy) {
		return
	}
	w, h := int(ox), int(oy)
	kern, ok := numbers(n.attrs["kernelMatrix"])
	if !ok || len(kern) != w*h {
		return
	}
	div := 0.0
	if v, err := strconv.ParseFloat(strings.TrimSpace(n.attrs["divisor"]), 64); err == nil && v != 0 {
		div = v
	} else {
		for _, k := range kern {
			div += k
		}
		if div == 0 {
			div = 1
		}
	}
	bias, _ := strconv.ParseFloat(strings.TrimSpace(n.attrs["bias"]), 64)
	tx, ty := w/2, h/2
	if v, err := strconv.Atoi(strings.TrimSpace(n.attrs["targetX"])); err == nil {
		if v < 0 || v >= w {
			return
		}
		tx = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(n.attrs["targetY"])); err == nil {
		if v < 0 || v >= h {
			return
		}
		ty = v
	}
	edge := n.attrs["edgeMode"]
	if edge == "" {
		edge = "duplicate"
	}
	keepAlpha := n.attrs["preserveAlpha"] == "true"
	ir := in.r
	if ir.empty() {
		return
	}
	sample := func(x, y int) [4]float32 {
		if x < ir.x0 || x >= ir.x1 || y < ir.y0 || y >= ir.y1 {
			switch edge {
			case "duplicate":
				x, y = max(ir.x0, min(ir.x1-1, x)), max(ir.y0, min(ir.y1-1, y))
			case "wrap":
				x = ir.x0 + ((x-ir.x0)%(ir.x1-ir.x0)+(ir.x1-ir.x0))%(ir.x1-ir.x0)
				y = ir.y0 + ((y-ir.y0)%(ir.y1-ir.y0)+(ir.y1-ir.y0))%(ir.y1-ir.y0)
			default:
				return [4]float32{}
			}
		}
		return in.at(c, x, y)
	}
	r := out.r
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			var sum [4]float64
			for i := range h {
				for j := range w {
					k := kern[(h-1-i)*w+(w-1-j)]
					if k == 0 {
						continue
					}
					p := sample(x-tx+j, y-ty+i)
					if keepAlpha {
						col := unpremul(p[:])
						for ch := range 3 {
							sum[ch] += col[ch] * k
						}
					} else {
						for ch := range 4 {
							sum[ch] += float64(p[ch]) * k
						}
					}
				}
			}
			o := out.px[(y*c.w+x)*4:]
			if keepAlpha {
				a := float64(in.at(c, x, y)[3])
				var col [4]float64
				for ch := range 3 {
					col[ch] = sum[ch]/div + bias
				}
				col[3] = a
				premul(o[:4], col)
				continue
			}
			a := max(0, min(1, sum[3]/div+bias))
			for ch := range 3 {
				o[ch] = float32(max(0, min(a, sum[ch]/div+bias)))
			}
			o[3] = float32(a)
		}
	}
}

// tile repeats the subregion of in over that of out.
func (c *fctx) tile(out, in *fimg) {
	t := in.r
	tw, th := t.x1-t.x0, t.y1-t.y0
	if tw <= 0 || th <= 0 {
		return
	}
	r := out.r
	for y := r.y0; y < r.y1; y++ {
		sy := t.y0 + ((y-t.y0)%th+th)%th
		for x := r.x0; x < r.x1; x++ {
			sx := t.x0 + ((x-t.x0)%tw+tw)%tw
			copy(out.px[(y*c.w+x)*4:(y*c.w+x)*4+4], in.px[(sy*c.w+sx)*4:])
		}
	}
}

// dropShadow draws in over its shadow.
func (c *fctx) dropShadow(out, in *fimg, n *xnode, linear bool) {
	sx, sy, ok := c.pair(n.attrs["stdDeviation"], 2)
	if !ok {
		return
	}
	sx, sy = max(sx, 0), max(sy, 0)
	sx, sy = c.scaleLen(sx, sy)
	dx, dy := c.lengths(n.attrs["dx"], n.attrs["dy"], 2, 2)
	col := c.floodColor(out, n, "flood-color", "black", "flood-opacity", linear)
	sh := c.newImg(out.r, out.user, linear)
	c.offset(sh, in, dx, dy)
	blurImage(sh.px, c.w, c.h, out.r, sx, sy)
	r := out.r
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			i := (y*c.w + x) * 4
			a := sh.px[i+3]
			for ch := range 4 {
				sh.px[i+ch] = col[ch] * a
			}
		}
	}
	c.over(sh, in)
	c.copyRect(out.px, sh.px, r)
}

// displace moves the pixels of in by the colours of the map m.
func (c *fctx) displace(out, in, m *fimg, n *xnode) {
	scale, err := strconv.ParseFloat(strings.TrimSpace(n.attrs["scale"]), 64)
	if err != nil {
		scale = 0
	}
	sx, sy := scale, scale
	if c.f.primBox {
		sx, sy = sx*c.sp.BBox[2], sy*c.sp.BBox[3]
	}
	sx, sy = sx*c.sp.A, sy*c.sp.D
	chans := func(name string) int {
		switch n.attrs[name] {
		case "R":
			return 0
		case "G":
			return 1
		case "B":
			return 2
		}
		return 3
	}
	cx, cy := chans("xChannelSelector"), chans("yChannelSelector")
	r := out.r
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			p := m.at(c, x, y)
			col := unpremul(p[:])
			col[3] = float64(p[3])
			px := x + int(math.Floor(sx*(col[cx]-0.5)+0.5))
			py := y + int(math.Floor(sy*(col[cy]-0.5)+0.5))
			v := in.at(c, px, py)
			copy(out.px[(y*c.w+x)*4:(y*c.w+x)*4+4], v[:])
		}
	}
}

// turbulence draws the noise of the feTurbulence n.
func (c *fctx) turbulence(out *fimg, n *xnode) {
	t := &noise{octaves: 1}
	t.fractal = n.attrs["type"] == "fractalNoise"
	if v, ok := n.attrs["type"]; ok && v != "fractalNoise" && v != "turbulence" {
		return
	}
	fx, fy, ok := c.pair(n.attrs["baseFrequency"], 0)
	if !ok {
		return
	}
	if fx < 0 || fy < 0 {
		// An error: the initial value, 0.
		fx, fy = 0, 0
	}
	t.fx, t.fy = fx, fy
	if v, ok := n.attrs["numOctaves"]; ok {
		o, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return
		}
		t.octaves = max(0, min(int(o), 16))
	}
	if v, ok := n.attrs["seed"]; ok {
		s, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err == nil {
			t.seed = int64(math.Round(s))
		}
	}
	t.stitch = n.attrs["stitchTiles"] == "stitch"
	t.lx, t.ly, t.lw, t.lh = out.user[0], out.user[1], out.user[2], out.user[3]
	t.setStitch()
	lat := turbulenceLattice(t.seed)
	r := out.r
	rows := func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			uy := (float64(y) + 0.5 - c.sp.F) / c.sp.D
			for x := r.x0; x < r.x1; x++ {
				ux := (float64(x) + 0.5 - c.sp.C) / c.sp.A
				var col [4]float64
				for ch := range 4 {
					v := lat.turbulence(ch, ux, uy, t)
					if t.fractal {
						v = (v + 1) / 2
					}
					col[ch] = v
				}
				premul(out.px[(y*c.w+x)*4:(y*c.w+x)*4+4], col)
			}
		}
	}
	// The noise of each pixel is its own: a large area is shared among
	// the processors, by bands of rows.
	workers := runtime.GOMAXPROCS(0)
	if (r.x1-r.x0)*(r.y1-r.y0)*t.octaves < 1<<16 || workers < 2 || r.y1-r.y0 < 2*workers {
		rows(r.y0, r.y1)
		return
	}
	var wg sync.WaitGroup
	band := (r.y1 - r.y0 + workers - 1) / workers
	for y := r.y0; y < r.y1; y += band {
		wg.Add(1)
		go func(y0, y1 int) {
			defer wg.Done()
			rows(y0, y1)
		}(y, min(y+band, r.y1))
	}
	wg.Wait()
}

// lighting lights the surface that the alpha of in makes, as
// feDiffuseLighting or feSpecularLighting n does.
func (c *fctx) lighting(out, in *fimg, n *xnode, linear bool) {
	var light *xnode
	for _, k := range n.kids {
		switch k.name {
		case "feDistantLight", "fePointLight", "feSpotLight":
			if light == nil {
				light = k
			}
		}
	}
	num := func(e *xnode, name string, def float64) float64 {
		if v, err := strconv.ParseFloat(strings.TrimSpace(e.attrs[name]), 64); err == nil {
			return v
		}
		return def
	}
	specular := n.name == "feSpecularLighting"
	surface := num(n, "surfaceScale", 1)
	kd := num(n, "diffuseConstant", 1)
	ks := num(n, "specularConstant", 1)
	exp := num(n, "specularExponent", 1)
	if kd < 0 || ks < 0 || specular && (exp < 1 || exp > 128) {
		return
	}
	col := c.floodColor(out, n, "lighting-color", "white", "", linear)
	if light == nil {
		// No light: black, or transparent for specular light.
		if !specular {
			c.fill(out, [4]float32{0, 0, 0, 1})
		}
		return
	}
	scale := math.Abs(c.sp.A)
	toPx := func(x, y, z float64) [3]float64 {
		if c.f.primBox {
			x = c.sp.BBox[0] + x*c.sp.BBox[2]
			y = c.sp.BBox[1] + y*c.sp.BBox[3]
			z *= math.Sqrt((c.sp.BBox[2]*c.sp.BBox[2] + c.sp.BBox[3]*c.sp.BBox[3]) / 2)
		}
		return [3]float64{x*c.sp.A + c.sp.C, y*c.sp.D + c.sp.F, z * scale}
	}
	var pos, at [3]float64
	var dist [3]float64
	switch light.name {
	case "feDistantLight":
		az, el := num(light, "azimuth", 0)*math.Pi/180, num(light, "elevation", 0)*math.Pi/180
		dist = [3]float64{math.Cos(az) * math.Cos(el), math.Sin(az) * math.Cos(el), math.Sin(el)}
	default:
		pos = toPx(num(light, "x", 0), num(light, "y", 0), num(light, "z", 0))
		at = toPx(num(light, "pointsAtX", 0), num(light, "pointsAtY", 0), num(light, "pointsAtZ", 0))
	}
	spotExp := num(light, "specularExponent", 1)
	cone, hasCone := 0.0, false
	if v, err := strconv.ParseFloat(strings.TrimSpace(light.attrs["limitingConeAngle"]), 64); err == nil {
		cone, hasCone = math.Cos(math.Abs(v)*math.Pi/180), true
	}
	ir := in.r
	alpha := func(x, y int) float64 {
		x, y = max(ir.x0, min(ir.x1-1, x)), max(ir.y0, min(ir.y1-1, y))
		return float64(in.at(c, x, y)[3])
	}
	norm := func(v [3]float64) [3]float64 {
		l := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
		if l == 0 {
			return v
		}
		return [3]float64{v[0] / l, v[1] / l, v[2] / l}
	}
	if ir.empty() {
		ir = out.r
	}
	r := out.r
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			// The normal, with the Sobel kernels of the specification,
			// which at the edges are those that look inwards only: the
			// duplicated edge pixels give the same.
			nx := -surface / 4 * ((alpha(x+1, y-1) + 2*alpha(x+1, y) + alpha(x+1, y+1)) - (alpha(x-1, y-1) + 2*alpha(x-1, y) + alpha(x-1, y+1)))
			ny := -surface / 4 * ((alpha(x-1, y+1) + 2*alpha(x, y+1) + alpha(x+1, y+1)) - (alpha(x-1, y-1) + 2*alpha(x, y-1) + alpha(x+1, y-1)))
			nv := norm([3]float64{nx, ny, 1})
			z := surface * alpha(x, y) * scale
			l := dist
			lc := [3]float64{float64(col[0]), float64(col[1]), float64(col[2])}
			if light.name != "feDistantLight" {
				l = norm([3]float64{pos[0] - float64(x), pos[1] - float64(y), pos[2] - z})
				if light.name == "feSpotLight" {
					s := norm([3]float64{at[0] - pos[0], at[1] - pos[1], at[2] - pos[2]})
					d := -(l[0]*s[0] + l[1]*s[1] + l[2]*s[2])
					f := 0.0
					if d > 0 && (!hasCone || d >= cone) {
						f = math.Pow(d, spotExp)
					}
					for k := range lc {
						lc[k] *= f
					}
				}
			}
			var o [4]float64
			if specular {
				hv := norm([3]float64{l[0], l[1], l[2] + 1})
				f := ks * math.Pow(max(0, nv[0]*hv[0]+nv[1]*hv[1]+nv[2]*hv[2]), exp)
				for k := range 3 {
					o[k] = min(1, f*lc[k])
				}
				o[3] = max(o[0], o[1], o[2])
				i := (y*c.w + x) * 4
				for k := range 4 {
					out.px[i+k] = float32(o[k])
				}
				continue
			}
			f := kd * max(0, nv[0]*l[0]+nv[1]*l[1]+nv[2]*l[2])
			for k := range 3 {
				o[k] = min(1, f*lc[k])
			}
			o[3] = 1
			i := (y*c.w + x) * 4
			for k := range 4 {
				out.px[i+k] = float32(o[k])
			}
		}
	}
}

// blurImage blurs the pixels of r in px, as feGaussianBlur does with the
// standard deviations sx and sy in pixels; what is outside r is
// transparent.
func blurImage(px []float32, w, h int, r prect, sx, sy float64) {
	if sx <= 0 && sy <= 0 {
		return
	}
	// Reach beyond r for the pixels around it, which are transparent.
	ch := make([]float32, w*h)
	for c := range 4 {
		for y := range h {
			for x := range w {
				ch[y*w+x] = 0
				if x >= r.x0 && x < r.x1 && y >= r.y0 && y < r.y1 {
					ch[y*w+x] = px[(y*w+x)*4+c]
				}
			}
		}
		gaussBlurXY(ch, w, h, sx, sy)
		for y := r.y0; y < r.y1; y++ {
			for x := r.x0; x < r.x1; x++ {
				px[(y*w+x)*4+c] = max(0, min(1, ch[y*w+x]))
			}
		}
	}
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			i := (y*w + x) * 4
			for c := range 3 {
				px[i+c] = min(px[i+c], px[i+3])
			}
		}
	}
}

// boxSizes returns the sizes of the three box blurs that approximate a
// Gaussian of standard deviation sigma, as in "Fast Almost-Gaussian
// Filtering".
func boxSizes(sigma float64) [3]int {
	var out [3]int
	if sigma < 0.25 {
		return out
	}
	n := 3.0
	wIdeal := math.Sqrt(12*sigma*sigma/n + 1)
	wl := int(math.Floor(wIdeal))
	if wl%2 == 0 {
		wl--
	}
	wu := wl + 2
	mIdeal := (12*sigma*sigma - n*float64(wl*wl) - 4*n*float64(wl) - 3*n) / (-4*float64(wl) - 4)
	mm := int(math.Round(mIdeal))
	for i := range 3 {
		size := wu
		if i < mm {
			size = wl
		}
		out[i] = (size - 1) / 2
	}
	return out
}

// gaussBlurXY blurs the w by h values in m with standard deviations sx
// across and sy down.
func gaussBlurXY(m []float32, w, h int, sx, sy float64) {
	bx, by := boxSizes(sx), boxSizes(sy)
	tmp := make([]float32, len(m))
	for i := range 3 {
		if r := bx[i]; r > 0 {
			boxBlur1(m, tmp, w, h, r, 1, w)
			copy(m, tmp)
		}
		if r := by[i]; r > 0 {
			boxBlur1(m, tmp, h, w, r, w, 1)
			copy(m, tmp)
		}
	}
}

// boxBlur1 blurs lines of src into dst with a box 2r+1 wide: n lines of
// length values each, the values step apart and the lines stride apart.
func boxBlur1(src, dst []float32, length, n, r, step, stride int) {
	inv := 1 / float32(2*r+1)
	for line := range n {
		base := line * stride
		var sum float32
		for i := -r - 1; i < r; i++ {
			if i >= 0 && i < length {
				sum += src[base+i*step]
			}
		}
		for i := range length {
			if j := i + r; j < length {
				sum += src[base+j*step]
			}
			if j := i - r - 1; j >= 0 {
				sum -= src[base+j*step]
			}
			dst[base+i*step] = sum * inv
		}
	}
}
