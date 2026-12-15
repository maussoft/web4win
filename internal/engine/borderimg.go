package engine

import (
	"image"
	"image/draw"
	"math"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
	xdraw "golang.org/x/image/draw"
)

// BorderImage holds border-image and its longhands, see CSS Backgrounds 3
// section 6. The sides are top, right, bottom and left.
type BorderImage struct {
	Source BgImage
	Slice  [4]biValue // numbers are pixels of the image, percentages of its size
	Fill   bool       // the middle of the image is drawn too
	Width  [4]biValue // numbers are multiples of the border width
	Outset [4]biValue // the same
	Repeat [2]string  // stretch, repeat, round or space; across and down
}

// biValue is a value of border-image-slice, -width or -outset: a number,
// auto, or a length or percentage.
type biValue struct {
	L    css.Length
	N    float64
	Num  bool
	Auto bool
}

// initialBorderImage is border-image: none.
var initialBorderImage = BorderImage{
	Slice:  [4]biValue{{L: css.Pct(100)}, {L: css.Pct(100)}, {L: css.Pct(100)}, {L: css.Pct(100)}},
	Width:  [4]biValue{{N: 1, Num: true}, {N: 1, Num: true}, {N: 1, Num: true}, {N: 1, Num: true}},
	Outset: [4]biValue{{Num: true}, {Num: true}, {Num: true}, {Num: true}},
	Repeat: [2]string{"stretch", "stretch"},
}

func isBIRepeat(w string) bool {
	switch strings.ToLower(w) {
	case "stretch", "repeat", "round", "space":
		return true
	}
	return false
}

// parseBIRepeat parses border-image-repeat.
func parseBIRepeat(ws []string) ([2]string, bool) {
	if len(ws) < 1 || len(ws) > 2 {
		return [2]string{}, false
	}
	for _, w := range ws {
		if !isBIRepeat(w) {
			return [2]string{}, false
		}
	}
	a := strings.ToLower(ws[0])
	b := strings.ToLower(ws[len(ws)-1])
	return [2]string{a, b}, true
}

// biNumber parses a number that is not negative.
func biNumber(w string) (float64, bool) {
	n, ok := css.Number(w)
	return n, ok && n >= 0 && !math.IsNaN(n)
}

// parseBISlice parses border-image-slice: one to four numbers or
// percentages, and fill before or after them.
func parseBISlice(ws []string) (sl [4]biValue, fill, ok bool) {
	if len(ws) > 0 && strings.EqualFold(ws[0], "fill") {
		fill, ws = true, ws[1:]
	} else if len(ws) > 0 && strings.EqualFold(ws[len(ws)-1], "fill") {
		fill, ws = true, ws[:len(ws)-1]
	}
	f, ok := sides(ws)
	if !ok {
		return sl, false, false
	}
	for i, w := range f {
		if n, ok := biNumber(w); ok {
			sl[i] = biValue{N: n, Num: true}
			continue
		}
		p, ok := css.Percent(w)
		if !ok || p < 0 {
			return sl, false, false
		}
		sl[i] = biValue{L: css.Pct(p * 100)}
	}
	return sl, fill, true
}

// parseBISides parses border-image-width (outset false) or
// border-image-outset: one to four numbers or lengths, for the width also
// percentages and auto.
func (s *Style) parseBISides(ws []string, outset bool) ([4]biValue, bool) {
	var out [4]biValue
	f, ok := sides(ws)
	if !ok {
		return out, false
	}
	for i, w := range f {
		if n, ok := biNumber(w); ok {
			out[i] = biValue{N: n, Num: true}
			continue
		}
		if !outset && strings.EqualFold(w, "auto") {
			out[i] = biValue{Auto: true}
			continue
		}
		l, ok := s.lengthPct(w)
		if !ok || negativeLength(l) || outset && l.IsPct() {
			return out, false
		}
		out[i] = biValue{L: l}
	}
	return out, true
}

// isBINumeric tells whether w can be part of border-image-slice, -width or
// -outset in the shorthand.
func (s *Style) isBINumeric(w string) bool {
	lw := strings.ToLower(w)
	if lw == "fill" || lw == "auto" {
		return true
	}
	if _, ok := css.Number(w); ok {
		return true
	}
	if _, ok := css.Percent(w); ok {
		return true
	}
	_, ok := s.lengthPct(w)
	return ok
}

// setBorderImage sets border-image or one of its longhands; a value that
// is not valid is ignored.
func (s *Style) setBorderImage(prop, v, baseURL string) {
	ws := css.Fields(strings.TrimSpace(v))
	if len(ws) == 0 {
		return
	}
	n := *s.BorderImg
	bi := &n
	s.BorderImg = bi
	switch prop {
	case "border-image-source":
		if len(ws) == 1 {
			if im, ok := s.parseBgImage(ws[0], baseURL); ok {
				bi.Source = im
			}
		}
	case "border-image-slice":
		if sl, fill, ok := parseBISlice(ws); ok {
			bi.Slice, bi.Fill = sl, fill
		}
	case "border-image-width", "border-image-outset":
		if v, ok := s.parseBISides(ws, prop == "border-image-outset"); ok {
			if prop == "border-image-width" {
				bi.Width = v
			} else {
				bi.Outset = v
			}
		}
	case "border-image-repeat":
		if r, ok := parseBIRepeat(ws); ok {
			bi.Repeat = r
		}
	case "border-image":
		if n, ok := s.parseBIShorthand(ws, baseURL); ok {
			*bi = n
		}
	}
}

// parseBIShorthand parses border-image: <source> || <slice> [ / <width> |
// / <width>? / <outset> ]? || <repeat>, in any order. What it leaves out
// takes its initial value.
func (s *Style) parseBIShorthand(ws []string, baseURL string) (BorderImage, bool) {
	bi := initialBorderImage
	var haveSrc, haveSlice, haveRep bool
	for i := 0; i < len(ws); {
		w := ws[i]
		lw := strings.ToLower(w)
		switch {
		case isBIRepeat(lw):
			if haveRep {
				return bi, false
			}
			n := 1
			if i+1 < len(ws) && isBIRepeat(ws[i+1]) {
				n = 2
			}
			bi.Repeat, _ = parseBIRepeat(ws[i : i+n])
			haveRep = true
			i += n
		case w != "/" && s.isBINumeric(w) && lw != "auto":
			if haveSlice {
				return bi, false
			}
			j := i
			for j < len(ws) && ws[j] != "/" && s.isBINumeric(ws[j]) && !strings.EqualFold(ws[j], "auto") {
				j++
				if strings.EqualFold(ws[j-1], "fill") && j-1 > i {
					break // fill ends the slice
				}
			}
			sl, fill, ok := parseBISlice(ws[i:j])
			if !ok {
				return bi, false
			}
			bi.Slice, bi.Fill, haveSlice = sl, fill, true
			i = j
			// The widths and outsets after slashes.
			for part := 0; part < 2 && i < len(ws) && ws[i] == "/"; part++ {
				k := i + 1
				for k < len(ws) && ws[k] != "/" && s.isBINumeric(ws[k]) && !strings.EqualFold(ws[k], "fill") {
					k++
				}
				group := ws[i+1 : k]
				if len(group) == 0 {
					// Only the width can be left out, before the
					// slash of the outset.
					if part > 0 || k >= len(ws) || ws[k] != "/" {
						return bi, false
					}
				} else {
					v, ok := s.parseBISides(group, part == 1)
					if !ok {
						return bi, false
					}
					if part == 0 {
						bi.Width = v
					} else {
						bi.Outset = v
					}
				}
				i = k
			}
		default:
			if haveSrc || w == "/" {
				return bi, false
			}
			im, ok := s.parseBgImage(w, baseURL)
			if !ok {
				return bi, false
			}
			bi.Source, haveSrc = im, true
			i++
		}
	}
	return bi, true
}

// copyBorderImage copies border-image or a longhand of it from p.
func (s *Style) copyBorderImage(prop string, p *Style) {
	n := *s.BorderImg
	switch prop {
	case "border-image":
		n = *p.BorderImg
	case "border-image-source":
		n.Source = p.BorderImg.Source
	case "border-image-slice":
		n.Slice, n.Fill = p.BorderImg.Slice, p.BorderImg.Fill
	case "border-image-width":
		n.Width = p.BorderImg.Width
	case "border-image-outset":
		n.Outset = p.BorderImg.Outset
	case "border-image-repeat":
		n.Repeat = p.BorderImg.Repeat
	}
	s.BorderImg = &n
}

// borderImageArea returns the border image area of the border box r with
// the border widths bw: r grown by border-image-outset.
func borderImageArea(st *Style, r Rect, bw [4]float64) Rect {
	var o [4]float64
	for i, v := range st.BorderImg.Outset {
		if v.Num {
			o[i] = v.N * bw[i]
		} else {
			o[i] = max(0, v.L.Px)
		}
	}
	return Rect{r.X - o[3], r.Y - o[0], r.W + o[1] + o[3], r.H + o[0] + o[2]}
}

type biSliceKey struct {
	img image.Image
	r   image.Rectangle
}

// imageSlice returns the part r of img, as an image of its own.
func (d *Document) imageSlice(img image.Image, r image.Rectangle) image.Image {
	r = r.Intersect(img.Bounds())
	if r.Empty() {
		return nil
	}
	if r == img.Bounds() {
		return img
	}
	key := biSliceKey{img, r}
	if m, ok := d.biSlices[key]; ok {
		return m
	}
	var m image.Image
	if si, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		// The pixels as they are, without converting their colours.
		m = si.SubImage(r)
	} else {
		rgba := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		draw.Draw(rgba, rgba.Bounds(), img, r.Min, draw.Src)
		m = rgba
	}
	if d.biSlices == nil || len(d.biSlices) > 256 {
		d.biSlices = map[biSliceKey]image.Image{}
	}
	d.biSlices[key] = m
	return m
}

// imageScaled returns img scaled to w by h pixels.
func (d *Document) imageScaled(img image.Image, w, h int) image.Image {
	b := img.Bounds()
	if b.Dx() == w && b.Dy() == h || w*h > 1<<24 {
		return img
	}
	key := biSliceKey{img, image.Rect(-1, -1, w, h)}
	if m, ok := d.biSlices[key]; ok {
		return m
	}
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.ApproxBiLinear.Scale(m, m.Bounds(), img, b, xdraw.Src, nil)
	if d.biSlices == nil || len(d.biSlices) > 256 {
		d.biSlices = map[biSliceKey]image.Image{}
	}
	d.biSlices[key] = m
	return m
}

// borderImage paints the border image of st for the border box r with
// the border widths bw, and reports whether the box has one: when it has
// not, or its image cannot be shown, the borders take their styles. An
// image that is still loading paints nothing yet.
func (p *painter) borderImage(st *Style, r Rect, bw [4]float64) bool {
	bi := st.BorderImg
	if bi == nil || bi.Source.none() {
		return false
	}
	d := p.l.doc
	sc := st.scale
	area := borderImageArea(st, r, bw)
	if area.W <= 0 || area.H <= 0 {
		return true
	}
	// The image, sized as with no size given in the border image area.
	var img image.Image
	var si *svg.Image
	var nw, nh, ratio float64
	if bi.Source.Filter != nil {
		src := bi.Source
		var ok bool
		if _, _, nw, nh, ratio, ok = p.bgNatural(&src, st); !ok {
			return true
		}
	} else if u := bi.Source.URL; u != "" {
		img = d.image(u, st)
		if img == nil {
			if d.failed[u] {
				return false
			}
			d.wantImage(u)
			return true
		}
		if s, ok := img.(*svg.Image); ok && s.Src != "" {
			si = s
			nw, nh, ratio = svg.Natural(s.Src)
			nw, nh = nw*sc, nh*sc
			switch {
			case nw > 0 && nh > 0 && ratio == 0:
				ratio = nw / nh
			case nw > 0 && nh == 0 && ratio > 0:
				nh = nw / ratio
			case nh > 0 && nw == 0 && ratio > 0:
				nw = nh * ratio
			}
		} else {
			nw, nh = imageSize(img)
			nw, nh = nw*sc, nh*sc
			if nw <= 0 || nh <= 0 {
				return false
			}
			ratio = nw / nh
		}
	}
	iw, ih := bgSize(BgSize{W: css.Auto, H: css.Auto}, area, nw, nh, ratio)
	if iw <= 0 || ih <= 0 || math.IsNaN(iw) || math.IsNaN(ih) || iw > 1<<14 || ih > 1<<14 {
		return true
	}
	switch {
	case bi.Source.Filter != nil:
		// Filtered below, at the scale it is drawn at.
		img = image.NewRGBA(image.Rect(0, 0, max(1, int(math.Round(iw))), max(1, int(math.Round(ih)))))
	case si != nil:
		img = d.svgImage(si, max(1, int(math.Round(iw))), max(1, int(math.Round(ih))), sc, true, st.Dark())
	case bi.Source.Gradient != nil:
		img = d.gradientImage(bi.Source.Gradient, iw, ih, st.Color)
		// A gradient that changes along one axis only is drawn a
		// pixel thick: the slices need it whole.
		if img != nil {
			img = d.imageScaled(img, max(1, int(math.Round(iw))), max(1, int(math.Round(ih))))
		}
	}
	if img == nil {
		return true
	}
	// The slices, in the sized image.
	var sl [4]float64
	for i, v := range bi.Slice {
		size := ih
		if i%2 == 1 {
			size = iw
		}
		if v.Num {
			sl[i] = v.N * sc
		} else {
			sl[i] = v.L.Resolve(size)
		}
		sl[i] = max(0, min(size, sl[i]))
	}
	// The widths of the border image, made smaller together when
	// opposite ones overlap.
	var w [4]float64
	for i, v := range bi.Width {
		size := area.H
		if i%2 == 1 {
			size = area.W
		}
		switch {
		case v.Num:
			w[i] = v.N * bw[i]
		case v.Auto:
			// The size of the slice: browsers take that of an image
			// without a natural size, sized to the area, too.
			w[i] = sl[i]
		default:
			w[i] = max(0, v.L.Resolve(size))
		}
	}
	f := 1.0
	if s := w[1] + w[3]; s > area.W {
		f = min(f, area.W/s)
	}
	if s := w[0] + w[2]; s > area.H {
		f = min(f, area.H/s)
	}
	for i := range w {
		w[i] *= f
	}
	if fi := bi.Source.Filter; fi != nil {
		// The lengths of the filters are those of the border, which
		// the slices are scaled to.
		k := func(a, b int) float64 {
			for _, i := range []int{a, b} {
				if w[i] > 0 && sl[i] > 0 {
					return sl[i] / w[i]
				}
			}
			return 1
		}
		if img = p.filterScaled(fi, iw, ih, k(1, 3), k(0, 2), st); img == nil {
			return true
		}
	}
	p.extent(area)
	// The pixels of the image for a part of the sized image.
	b := img.Bounds()
	fx, fy := float64(b.Dx())/iw, float64(b.Dy())/ih
	part := func(x0, y0, x1, y1 float64) image.Image {
		if x1-x0 <= 0 || y1-y0 <= 0 {
			return nil
		}
		pr := image.Rect(b.Min.X+int(math.Round(x0*fx)), b.Min.Y+int(math.Round(y0*fy)), b.Min.X+int(math.Round(x1*fx)), b.Min.Y+int(math.Round(y1*fy)))
		if pr.Empty() {
			return nil
		}
		return d.imageSlice(img, pr)
	}
	pix := st.Pixelated
	stretch := func(m image.Image, dst Rect) {
		if m == nil || dst.W <= 0 || dst.H <= 0 {
			return
		}
		p.emit(Op{Kind: OpImage, R: dst, Img: m, Pixelated: pix})
	}
	// tiles paints m as tw by th tiles over dst, as the repeat values say.
	tiles := func(m image.Image, dst Rect, tw, th float64, rep [2]string) {
		if m == nil || dst.W <= 0 || dst.H <= 0 || !(tw > 0) || !(th > 0) {
			return
		}
		x0, sw, stepX, nx := biTiles(rep[0], dst.X, dst.W, tw)
		y0, shh, stepY, ny := biTiles(rep[1], dst.Y, dst.H, th)
		if nx == 0 || ny == 0 || nx*ny > 10000 {
			return
		}
		over := rep[0] == "repeat" || rep[1] == "repeat"
		if over {
			p.pushClip(dst)
		}
		for j := range ny {
			for i := range nx {
				p.emit(Op{Kind: OpImage, R: Rect{x0 + float64(i)*stepX, y0 + float64(j)*stepY, sw, shh}, Img: m, Pixelated: pix})
			}
		}
		if over {
			p.popClip()
		}
	}
	scale := func(dst, src float64) float64 {
		if src <= 0 || dst <= 0 {
			return 0
		}
		return dst / src
	}
	ax0, ay0, ax1, ay1 := area.X, area.Y, area.Right(), area.Bottom()
	mx0, my0, mx1, my1 := ax0+w[3], ay0+w[0], ax1-w[1], ay1-w[2]
	sx0, sy0, sx1, sy1 := sl[3], sl[0], iw-sl[1], ih-sl[2]
	// The corners.
	stretch(part(0, 0, sl[3], sl[0]), Rect{ax0, ay0, w[3], w[0]})
	stretch(part(sx1, 0, iw, sl[0]), Rect{mx1, ay0, w[1], w[0]})
	stretch(part(sx1, sy1, iw, ih), Rect{mx1, my1, w[1], w[2]})
	stretch(part(0, sy1, sl[3], ih), Rect{ax0, my1, w[3], w[2]})
	// The edges: scaled to the width of their border, then repeated
	// along it.
	midW, midH := mx1-mx0, my1-my0
	sw, sh := sx1-sx0, sy1-sy0
	if sw > 0 && midW > 0 {
		if k := scale(w[0], sl[0]); k > 0 {
			tiles(part(sx0, 0, sx1, sl[0]), Rect{mx0, ay0, midW, w[0]}, sw*k, w[0], [2]string{bi.Repeat[0], "stretch"})
		}
		if k := scale(w[2], sl[2]); k > 0 {
			tiles(part(sx0, sy1, sx1, ih), Rect{mx0, my1, midW, w[2]}, sw*k, w[2], [2]string{bi.Repeat[0], "stretch"})
		}
	}
	if sh > 0 && midH > 0 {
		if k := scale(w[3], sl[3]); k > 0 {
			tiles(part(0, sy0, sl[3], sy1), Rect{ax0, my0, w[3], midH}, w[3], sh*k, [2]string{"stretch", bi.Repeat[1]})
		}
		if k := scale(w[1], sl[1]); k > 0 {
			tiles(part(sx1, sy0, iw, sy1), Rect{mx1, my0, w[1], midH}, w[1], sh*k, [2]string{"stretch", bi.Repeat[1]})
		}
	}
	// The middle, scaled as the top and left edges are.
	if bi.Fill && sw > 0 && sh > 0 && midW > 0 && midH > 0 {
		kx := scale(w[0], sl[0])
		if kx == 0 {
			kx = scale(w[2], sl[2])
		}
		if kx == 0 {
			kx = 1
		}
		ky := scale(w[3], sl[3])
		if ky == 0 {
			ky = scale(w[1], sl[1])
		}
		if ky == 0 {
			ky = 1
		}
		tiles(part(sx0, sy0, sx1, sy1), Rect{mx0, my0, midW, midH}, sw*kx, sh*ky, bi.Repeat)
	}
	return true
}

// biTiles returns where the tiles of a part of a border image go along
// one axis, from a0 and n long, for a tile t long: the first one, the
// size of each, the distance between them and how many there are.
func biTiles(rep string, a0, n, t float64) (first, size, step float64, count int) {
	switch rep {
	case "round":
		k := max(1, math.Round(n/t))
		return a0, n / k, n / k, int(k)
	case "repeat":
		// Centered, and repeated to both ends.
		first = a0 + (n-t)/2
		first -= math.Ceil((first-a0)/t-1e-9) * t
		return first, t, t, int(math.Ceil((a0+n-first)/t - 1e-9))
	case "space":
		k := math.Floor(n/t + 1e-9)
		if k < 1 {
			return a0, t, t, 0
		}
		gap := (n - k*t) / (k + 1)
		return a0 + gap, t, t + gap, int(k)
	}
	return a0, n, n, 1
}

// sliceBorderImage paints the border image of an inline box k on one of
// its fragments, r on its line: when box-decoration-break is slice, that
// of the whole box laid out on one line, cut where the fragment ends.
func (p *painter) sliceBorderImage(st *Style, k *Box, r Rect, bw [4]float64, cut [4]bool) bool {
	if st.BorderImg == nil || st.BorderImg.Source.none() {
		return false
	}
	whole, ok := sliceWhole(st, k, r, cut)
	if !ok {
		return p.borderImage(st, r, bw)
	}
	area := borderImageArea(st, whole, bw)
	// The image reaches out of the box but where it is cut.
	out := [4]float64{whole.Y - area.Y, area.Right() - whole.Right(), area.Bottom() - whole.Bottom(), whole.X - area.X}
	for i, c := range cut {
		if c {
			out[i] = 0
		}
	}
	p.pushClip(growRect(r, out))
	ok = p.borderImage(st, whole, bw)
	p.popClip()
	return ok
}

// sliceWhole returns the rectangle of the whole inline box k laid out on
// one line, placed so that its fragment r on its line is where it is,
// when box-decoration-break is slice and the box is cut.
func sliceWhole(st *Style, k *Box, r Rect, cut [4]bool) (Rect, bool) {
	if cut == [4]bool{} || st.DecoClone || len(k.spanRects) < 2 {
		return r, false
	}
	// Where the fragment is in the whole box: the fragments follow each
	// other from the start, which is at the right in right-to-left text,
	// and down the page in vertical text, up it in sideways-lr.
	vert := cut[0] || cut[2]
	size := func(r Rect) float64 {
		if vert {
			return r.H
		}
		return r.W
	}
	back := (st.Direction == "rtl") != (vert && wmOf(st) == wmSLR)
	at, total := -1, 0.0
	for i, s := range k.spanRects {
		total += size(s)
		if at < 0 && math.Abs(s.X-r.X) < 0.01 && math.Abs(s.Y-r.Y) < 0.01 && math.Abs(size(s)-size(r)) < 0.01 {
			at = i
		}
	}
	if at < 0 {
		return r, false
	}
	before := 0.0
	for i, s := range k.spanRects {
		if back && i > at || !back && i < at {
			before += size(s)
		}
	}
	whole := Rect{r.X - before, r.Y, total, r.H}
	if vert {
		whole = Rect{r.X, r.Y - before, r.W, total}
	}
	return whole, true
}
