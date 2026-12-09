package svg

import (
	"image"
	"math"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// A noise is a rect drawn by a filter that makes noise, feTurbulence and
// feColorMatrix after it, which oksvg cannot draw: a texture over the
// filter region, as pages use for grain. Its lengths are strings until
// the viewport is known.
type noise struct {
	fractal   bool
	fx, fy    float64 // the base frequency
	octaves   int
	seed      int64
	stitch    bool
	linear    bool // generated in linearRGB, as color-interpolation-filters says by default
	matrices  [][20]float64
	userSpace bool      // filterUnits="userSpaceOnUse"
	region    [4]string // the x, y, width and height of the filter
	rect      [4]string // those of the rect
	opacity   float64
	over      bool // drawn over the other content, which comes before it
	// The filter region once resolved, which is the tile of the
	// stitching too.
	lx, ly, lw, lh float64
	st             stitchInfo // the stitching of the first octave
}

var (
	filterRe    = regexp.MustCompile(`(?s)<filter\b([^>]*)>(.*?)</filter\s*>`)
	primitiveRe = regexp.MustCompile(`<(fe[A-Za-z]+)\b([^>]*)>`)
	rectRe      = regexp.MustCompile(`(?s)<rect\b[^>]*>(\s*</rect\s*>)?`)
	drawnRe     = regexp.MustCompile(`<(path|rect|circle|ellipse|line|polyline|polygon|image|text|use)\b`)
	// Elements whose content is not drawn where it is.
	undrawnRe   = regexp.MustCompile(`(?s)<(defs|filter|clipPath|mask|linearGradient|radialGradient|pattern|symbol|marker)\b.*?</(defs|filter|clipPath|mask|linearGradient|radialGradient|pattern|symbol|marker)\s*>`)
	filterRefRe = regexp.MustCompile(`filter\s*[:=]\s*["']?\s*url\(\s*["']?#([^"')\s]+)["']?\s*\)`)
)

// anyAttr returns the value of the attribute name in tag, and whether it
// is there.
func anyAttr(tag, name string) (string, bool) {
	re := regexp.MustCompile(`\s` + regexp.QuoteMeta(name) + `\s*=\s*("([^"]*)"|'([^']*)')`)
	m := re.FindStringSubmatch(tag)
	if m == nil {
		return "", false
	}
	return strings.TrimSpace(m[2] + m[3]), true
}

// noises takes the rects filtered by noise out of src, and returns them
// with what is left of src. Other filters are left as they are, and so
// are elements other than rects: they are drawn unfiltered.
func noises(src string) (string, []*noise) {
	if !strings.Contains(src, "feTurbulence") {
		return src, nil
	}
	filters := map[string]*noise{}
	for _, m := range filterRe.FindAllStringSubmatch(src, -1) {
		id, _ := anyAttr(m[1], "id")
		if id == "" {
			continue
		}
		if n := parseNoise(m[1], m[2]); n != nil {
			filters[id] = n
		}
	}
	if len(filters) == 0 {
		return src, nil
	}
	var out []*noise
	var b strings.Builder
	last := 0
	for _, loc := range rectRe.FindAllStringIndex(src, -1) {
		tag := src[loc[0]:loc[1]]
		ref := filterRefRe.FindStringSubmatch(tag)
		if ref == nil {
			continue
		}
		f := filters[ref[1]]
		if f == nil {
			continue
		}
		n := *f
		for i, name := range []string{"x", "y", "width", "height"} {
			n.rect[i], _ = anyAttr(tag, name)
		}
		n.opacity = 1
		if v, ok := anyAttr(tag, "opacity"); ok {
			if o, err := strconv.ParseFloat(v, 64); err == nil {
				n.opacity = max(0, min(1, o))
			}
		}
		// Over what comes before it, unless nothing drawn does.
		before := undrawnRe.ReplaceAllString(src[:loc[0]], "")
		if i := strings.Index(before, "<svg"); i >= 0 {
			before = before[i+4:]
		}
		n.over = drawnRe.MatchString(before)
		out = append(out, &n)
		b.WriteString(src[last:loc[0]])
		last = loc[1]
	}
	if len(out) == 0 {
		return src, nil
	}
	b.WriteString(src[last:])
	return b.String(), out
}

// parseNoise reads a filter element, of the attributes attrs and the
// content body, when it makes noise: an feTurbulence, then any number of
// feColorMatrix on the result before.
func parseNoise(attrs, body string) *noise {
	prims := primitiveRe.FindAllStringSubmatch(body, -1)
	if len(prims) == 0 || prims[0][1] != "feTurbulence" {
		return nil
	}
	n := &noise{octaves: 1, linear: true}
	if v, _ := anyAttr(attrs, "filterUnits"); v == "userSpaceOnUse" {
		n.userSpace = true
	}
	n.region = [4]string{"-10%", "-10%", "120%", "120%"}
	for i, name := range []string{"x", "y", "width", "height"} {
		if v, ok := anyAttr(attrs, name); ok {
			n.region[i] = v
		}
	}
	space := func(tag, def string) string {
		if v, ok := anyAttr(tag, "color-interpolation-filters"); ok && v != "auto" && v != "inherit" {
			return v
		}
		if v, ok := anyAttr(tag, "style"); ok {
			if _, after, found := strings.Cut(v, "color-interpolation-filters"); found {
				if _, val, ok := strings.Cut(after, ":"); ok {
					val, _, _ = strings.Cut(val, ";")
					return strings.TrimSpace(val)
				}
			}
		}
		return def
	}
	filterSpace := space(attrs, "linearRGB")
	t := prims[0][2]
	if v, _ := anyAttr(t, "type"); v == "fractalNoise" {
		n.fractal = true
	}
	n.linear = space(t, filterSpace) != "sRGB"
	if v, ok := anyAttr(t, "baseFrequency"); ok {
		f := strings.Fields(strings.ReplaceAll(v, ",", " "))
		if len(f) == 0 || len(f) > 2 {
			return nil
		}
		x, err := strconv.ParseFloat(f[0], 64)
		if err != nil || x < 0 {
			return nil
		}
		y := x
		if len(f) == 2 {
			if y, err = strconv.ParseFloat(f[1], 64); err != nil || y < 0 {
				return nil
			}
		}
		n.fx, n.fy = x, y
	}
	if v, ok := anyAttr(t, "numOctaves"); ok {
		o, err := strconv.ParseFloat(v, 64)
		if err != nil || o < 0 {
			return nil
		}
		n.octaves = min(int(o), 16) // more add nothing visible
	}
	if v, ok := anyAttr(t, "seed"); ok {
		s, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil
		}
		n.seed = int64(math.Round(s))
	}
	if v, _ := anyAttr(t, "stitchTiles"); v == "stitch" {
		n.stitch = true
	}
	result, _ := anyAttr(t, "result")
	for _, p := range prims[1:] {
		if p[1] != "feColorMatrix" {
			return nil
		}
		if in, _ := anyAttr(p[2], "in"); in != "" && in != result {
			return nil
		}
		if space(p[2], filterSpace) == "sRGB" == n.linear {
			return nil // another colour space than the noise
		}
		m, ok := colorMatrix(p[2])
		if !ok {
			return nil
		}
		n.matrices = append(n.matrices, m)
		result, _ = anyAttr(p[2], "result")
	}
	return n
}

// colorMatrix returns the matrix of an feColorMatrix.
func colorMatrix(tag string) ([20]float64, bool) {
	typ, _ := anyAttr(tag, "type")
	vs, has := anyAttr(tag, "values")
	return colorMatrixOf(typ, vs, has)
}

// colorMatrixOf returns the matrix of an feColorMatrix of the type and
// values, has telling whether it has values.
func colorMatrixOf(typ, vs string, has bool) ([20]float64, bool) {
	var vals []float64
	for _, f := range strings.Fields(strings.ReplaceAll(vs, ",", " ")) {
		v, err := strconv.ParseFloat(f, 64)
		if err != nil {
			return [20]float64{}, false
		}
		vals = append(vals, v)
	}
	identity := [20]float64{1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0}
	switch typ {
	case "", "matrix":
		if vs == "" {
			has = false
		}
		if !has {
			return identity, true
		}
		if len(vals) != 20 {
			return [20]float64{}, false
		}
		return [20]float64(vals), true
	case "saturate":
		s := 1.0
		if has {
			if len(vals) != 1 {
				return [20]float64{}, false
			}
			s = vals[0]
		}
		return [20]float64{
			0.213 + 0.787*s, 0.715 - 0.715*s, 0.072 - 0.072*s, 0, 0,
			0.213 - 0.213*s, 0.715 + 0.285*s, 0.072 - 0.072*s, 0, 0,
			0.213 - 0.213*s, 0.715 - 0.715*s, 0.072 + 0.928*s, 0, 0,
			0, 0, 0, 1, 0}, true
	case "hueRotate":
		a := 0.0
		if has {
			if len(vals) != 1 {
				return [20]float64{}, false
			}
			a = vals[0] * math.Pi / 180
		}
		c, s := math.Cos(a), math.Sin(a)
		return [20]float64{
			0.213 + c*0.787 - s*0.213, 0.715 - c*0.715 - s*0.715, 0.072 - c*0.072 + s*0.928, 0, 0,
			0.213 - c*0.213 + s*0.143, 0.715 + c*0.285 + s*0.140, 0.072 - c*0.072 - s*0.283, 0, 0,
			0.213 - c*0.213 - s*0.787, 0.715 - c*0.715 + s*0.715, 0.072 + c*0.928 + s*0.072, 0, 0,
			0, 0, 0, 1, 0}, true
	case "luminanceToAlpha":
		return [20]float64{
			0, 0, 0, 0, 0,
			0, 0, 0, 0, 0,
			0, 0, 0, 0, 0,
			0.2125, 0.7154, 0.0721, 0, 0}, true
	}
	return [20]float64{}, false
}

// resolve works out the filter region in user units for a viewport of
// vw by vh user units. It reports false when there is nothing to draw.
func (n *noise) resolve(vw, vh float64) bool {
	num := func(s string, base float64) (float64, bool) {
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "px"))
		if p, ok := strings.CutSuffix(s, "%"); ok {
			v, err := strconv.ParseFloat(p, 64)
			return v * base / 100, err == nil
		}
		v, err := strconv.ParseFloat(s, 64)
		return v, err == nil
	}
	var r [4]float64
	for i, s := range n.rect {
		base := vw
		if i%2 == 1 {
			base = vh
		}
		if s == "" {
			continue // 0, and a rect of no size is not drawn
		}
		v, ok := num(s, base)
		if !ok {
			return false
		}
		r[i] = v
	}
	if r[2] <= 0 || r[3] <= 0 {
		return false
	}
	var f [4]float64
	for i, s := range n.region {
		var v float64
		var ok bool
		if n.userSpace {
			base := vw
			if i%2 == 1 {
				base = vh
			}
			v, ok = num(s, base)
		} else {
			// Fractions or percentages of the bounding box.
			v, ok = num(s, 1)
			if i%2 == 0 {
				v *= r[2]
			} else {
				v *= r[3]
			}
			if i < 2 {
				v += r[i]
			}
		}
		if !ok {
			return false
		}
		f[i] = v
	}
	if f[2] <= 0 || f[3] <= 0 {
		return false
	}
	n.lx, n.ly, n.lw, n.lh = f[0], f[1], f[2], f[3]
	n.setStitch()
	return true
}

// draw paints the noise into img, where a user unit at (ux, uy) is at
// (ux*s+tx, uy*sy+ty) in img.
func (n *noise) draw(img *image.RGBA, s, sy, tx, ty float64) {
	b := img.Bounds()
	x0 := max(b.Min.X, int(math.Floor(n.lx*s+tx)))
	x1 := min(b.Max.X, int(math.Ceil((n.lx+n.lw)*s+tx)))
	y0 := max(b.Min.Y, int(math.Floor(n.ly*sy+ty)))
	y1 := min(b.Max.Y, int(math.Ceil((n.ly+n.lh)*sy+ty)))
	if x0 >= x1 || y0 >= y1 || n.opacity <= 0 {
		return
	}
	lat := turbulenceLattice(n.seed)
	rows := make(chan int, y1-y0)
	for y := y0; y < y1; y++ {
		rows <- y
	}
	close(rows)
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), y1-y0) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for y := range rows {
				uy := (float64(y) + 0.5 - ty) / sy
				for x := x0; x < x1; x++ {
					ux := (float64(x) + 0.5 - tx) / s
					var c [4]float64
					for ch := range 4 {
						t := lat.turbulence(ch, ux, uy, n)
						if n.fractal {
							t = (t + 1) / 2
						}
						c[ch] = max(0, min(1, t))
					}
					for _, m := range n.matrices {
						var o [4]float64
						for r := range 4 {
							o[r] = max(0, min(1, m[r*5]*c[0]+m[r*5+1]*c[1]+m[r*5+2]*c[2]+m[r*5+3]*c[3]+m[r*5+4]))
						}
						c = o
					}
					if n.linear {
						for ch := range 3 {
							c[ch] = linearToSRGB(c[ch])
						}
					}
					a := c[3] * n.opacity
					if a <= 0 {
						continue
					}
					i := img.PixOffset(x, y)
					p := img.Pix[i : i+4 : i+4]
					for ch := range 3 {
						p[ch] = uint8(math.Round(c[ch]*a*255 + float64(p[ch])*(1-a)))
					}
					p[3] = uint8(math.Round(a*255 + float64(p[3])*(1-a)))
				}
			}
		}()
	}
	wg.Wait()
}

func linearToSRGB(v float64) float64 {
	if v <= 0.0031308 {
		return v * 12.92
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

// The Perlin noise of feTurbulence, as the reference code in the Filter
// Effects specification has it.
const (
	bSize   = 0x100
	bMask   = 0xff
	perlinN = 0x1000
)

type lattice struct {
	sel  [bSize + bSize + 2]int
	grad [4][bSize + bSize + 2][2]float64
}

var (
	latticeMu    sync.Mutex
	latticeCache = map[int64]*lattice{}
)

// turbulenceLattice returns the lattice of the seed.
func turbulenceLattice(seed int64) *lattice {
	latticeMu.Lock()
	defer latticeMu.Unlock()
	if l := latticeCache[seed]; l != nil {
		return l
	}
	l := &lattice{}
	const randM, randA, randQ, randR = 2147483647, 16807, 127773, 2836
	random := func(s int64) int64 {
		r := randA*(s%randQ) - randR*(s/randQ)
		if r <= 0 {
			r += randM
		}
		return r
	}
	s := seed
	if s <= 0 {
		s = -(s % (randM - 1)) + 1
	}
	if s > randM-1 {
		s = randM - 1
	}
	var i int
	for k := range 4 {
		for i = 0; i < bSize; i++ {
			l.sel[i] = i
			for j := range 2 {
				s = random(s)
				l.grad[k][i][j] = float64(s%(bSize+bSize)-bSize) / bSize
			}
			g := &l.grad[k][i]
			n := math.Sqrt(g[0]*g[0] + g[1]*g[1])
			if n > 0 {
				g[0] /= n
				g[1] /= n
			}
		}
	}
	for i--; i > 0; i-- {
		k := l.sel[i]
		s = random(s)
		j := int(s % bSize)
		l.sel[i] = l.sel[j]
		l.sel[j] = k
	}
	for i := 0; i < bSize+2; i++ {
		l.sel[bSize+i] = l.sel[i]
		for k := range 4 {
			l.grad[k][bSize+i] = l.grad[k][i]
		}
	}
	latticeCache[seed] = l
	return l
}

type stitchInfo struct {
	w, h, wrapX, wrapY int
}

func (l *lattice) noise2(ch int, vx, vy float64, st *stitchInfo) float64 {
	t := vx + perlinN
	bx0 := int(t)
	bx1 := bx0 + 1
	rx0 := t - float64(int(t))
	rx1 := rx0 - 1
	t = vy + perlinN
	by0 := int(t)
	by1 := by0 + 1
	ry0 := t - float64(int(t))
	ry1 := ry0 - 1
	if st != nil {
		if bx0 >= st.wrapX {
			bx0 -= st.w
		}
		if bx1 >= st.wrapX {
			bx1 -= st.w
		}
		if by0 >= st.wrapY {
			by0 -= st.h
		}
		if by1 >= st.wrapY {
			by1 -= st.h
		}
	}
	bx0 &= bMask
	bx1 &= bMask
	by0 &= bMask
	by1 &= bMask
	i := l.sel[bx0]
	j := l.sel[bx1]
	b00 := l.sel[i+by0]
	b10 := l.sel[j+by0]
	b01 := l.sel[i+by1]
	b11 := l.sel[j+by1]
	sx := rx0 * rx0 * (3 - 2*rx0)
	sy := ry0 * ry0 * (3 - 2*ry0)
	g := &l.grad[ch]
	u := rx0*g[b00][0] + ry0*g[b00][1]
	v := rx1*g[b10][0] + ry0*g[b10][1]
	a := u + sx*(v-u)
	u = rx0*g[b01][0] + ry1*g[b01][1]
	v = rx1*g[b11][0] + ry1*g[b11][1]
	b := u + sx*(v-u)
	return a + sy*(b-a)
}

// setStitch adjusts the base frequencies for the tile borders to be
// continuous and sets up the stitching, when the noise is stitched.
func (n *noise) setStitch() {
	if !n.stitch {
		return
	}
	adjust := func(f, size float64) float64 {
		if f == 0 {
			return 0
		}
		lo := math.Floor(size*f) / size
		hi := math.Ceil(size*f) / size
		if lo > 0 && f/lo < hi/f {
			return lo
		}
		return hi
	}
	n.fx, n.fy = adjust(n.fx, n.lw), adjust(n.fy, n.lh)
	n.st = stitchInfo{w: int(n.lw*n.fx + 0.5), h: int(n.lh*n.fy + 0.5)}
	n.st.wrapX = int(n.lx*n.fx+perlinN) + n.st.w
	n.st.wrapY = int(n.ly*n.fy+perlinN) + n.st.h
}

// turbulence returns the sum of the octaves of noise of the channel ch at
// the point (x, y).
func (l *lattice) turbulence(ch int, x, y float64, n *noise) float64 {
	var st *stitchInfo
	if n.stitch {
		s := n.st
		st = &s
	}
	sum := 0.0
	vx, vy := x*n.fx, y*n.fy
	ratio := 1.0
	for range n.octaves {
		if n.fractal {
			sum += l.noise2(ch, vx, vy, st) / ratio
		} else {
			sum += math.Abs(l.noise2(ch, vx, vy, st)) / ratio
		}
		vx *= 2
		vy *= 2
		ratio *= 2
		if st != nil {
			st.w *= 2
			st.wrapX = 2*st.wrapX - perlinN
			st.h *= 2
			st.wrapY = 2*st.wrapY - perlinN
		}
	}
	return sum
}
