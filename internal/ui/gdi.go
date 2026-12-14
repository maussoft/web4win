//go:build windows

package ui

import (
	"encoding/binary"
	"image"
	"math"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/engine"
	xdraw "golang.org/x/image/draw"
)

// gdiFonts is the engine's FontSource on GDI. Fonts are created on the UI
// thread and measured with a memory DC.
type gdiFonts struct {
	dc        uintptr
	installed map[string]string // lower case name -> name
	cache     map[string]*gdiFont
	selected  uintptr
	web       map[*byte]webFace // the web fonts installed, by their data
	webSeq    int
	webData   [][]byte
	outlines  map[logFont]*outlineFace // by the font, with a height of 0
	verticals map[logFont]*vertTables  // the same
}

// gdiFont is a GDI font with its metrics.
type gdiFont struct {
	fs               *gdiFonts
	h                uintptr
	lf               logFont // what h was made of
	asc, desc, lineH float64
	em               float64 // the size
	widths           map[string]float64
	ul               *[2]float64     // the position and thickness of underlines, once known
	by               engine.FontDesc // what it was found by, see Scaled
	up               *gdiFont        // the same font with upright set
	upright          bool            // for upright characters in vertical text
	uprights         map[rune]*uprightGlyph
}

// Underline implements engine.Underliner, with the underline metrics of
// GetOutlineTextMetrics.
func (f *gdiFont) Underline() (pos, thick float64, ok bool) {
	if f.ul == nil {
		f.ul = &[2]float64{}
		f.fs.selectFont(f.h)
		if otm := outlineMetrics(f.fs.dc); otm != nil {
			// otmsUnderscoreSize and otmsUnderscorePosition, the
			// position above the baseline.
			size := int32(binary.LittleEndian.Uint32(otm[192:]))
			at := int32(binary.LittleEndian.Uint32(otm[196:]))
			f.ul = &[2]float64{float64(-at), float64(size)}
		}
	}
	return f.ul[0], f.ul[1], f.ul[1] > 0
}

// Scaled implements engine.ScalableFont.
func (f *gdiFont) Scaled(k float64) engine.Font {
	d := f.by
	d.Size = math.Max(1, d.Size) * k
	return f.fs.Font(d)
}

func (f *gdiFont) Ascent() float64     { return f.asc }
func (f *gdiFont) Descent() float64    { return f.desc }
func (f *gdiFont) LineHeight() float64 { return f.lineH }

func (f *gdiFont) Width(s string) float64 {
	if w, ok := f.widths[s]; ok {
		return w
	}
	var w float64
	if g := f.drawnGlyph(s); g != nil {
		w = g.width()
	} else if u := utf16(s); len(u) > 0 {
		var sz size
		f.fs.selectFont(f.h)
		procGetTextExtentPoint32W.Call(f.fs.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&sz)))
		w = float64(sz.cx)
	}
	if len(f.widths) > 50000 {
		f.widths = map[string]float64{}
	}
	f.widths[s] = w
	return w
}

// extents returns the width of the text u up to and including each of
// its units, with the font's own advances.
func (f *gdiFont) extents(u []uint16) []int32 {
	ext := make([]int32, len(u))
	var sz size
	f.fs.selectFont(f.h)
	procGetTextExtentExPointW.Call(f.fs.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), 0, 0, uintptr(unsafe.Pointer(&ext[0])), uintptr(unsafe.Pointer(&sz)))
	return ext
}

// Ink implements engine.Inker: it draws the text in a bitmap and looks
// where it has ink.
func (f *gdiFont) Ink(op engine.Op, y0, y1 float64) [][2]float64 {
	w := f.Width(op.Text) + op.Spacing*float64(len([]rune(op.Text)))
	pad := f.asc + f.desc // for glyphs that reach out of their advance
	x0, x1 := int(math.Floor(op.X-pad)), int(math.Ceil(op.X+w+pad))
	iy0, iy1 := int(math.Floor(y0)), int(math.Ceil(y1))
	bw, bh := x1-x0, iy1-iy0
	if bw <= 0 || bh <= 0 || bw*bh > 1<<22 {
		return nil
	}
	d, buf := newDIB(bw, bh)
	if d == nil {
		return nil
	}
	defer d.free()
	op.Color, op.Stroke = css.Color{R: 255, G: 255, B: 255, A: 255}, css.Color{R: 255, G: 255, B: 255, A: 255}
	op.Fixed = false
	sub := &gdiPainter{hdc: d.dc}
	sub.paint([]engine.Op{op}, float64(x0), float64(iy0))
	sub.free()
	procGdiFlush.Call()
	var out [][2]float64
	for x := range bw {
		ink := false
		for y := 0; y < bh && !ink; y++ {
			i := (y*bw + x) * 4
			ink = max(buf[i], buf[i+1], buf[i+2]) >= 64
		}
		switch {
		case !ink:
		case len(out) > 0 && out[len(out)-1][1] == float64(x0+x):
			out[len(out)-1][1]++
		default:
			out = append(out, [2]float64{float64(x0 + x), float64(x0 + x + 1)})
		}
	}
	return out
}

func utf16(s string) []uint16 {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		// A NUL inside: replace it.
		u, _ = syscall.UTF16FromString(strings.ReplaceAll(s, "\x00", " "))
	}
	return u[:len(u)-1]
}

func newGDIFonts() *gdiFonts {
	dc, _, _ := procCreateCompatibleDC.Call(0)
	fs := &gdiFonts{dc: dc, installed: map[string]string{}, cache: map[string]*gdiFont{}}
	fs.enumerate()
	return fs
}

func (fs *gdiFonts) selectFont(h uintptr) {
	if fs.selected != h {
		procSelectObject.Call(fs.dc, h)
		fs.selected = h
	}
}

var enumTarget *gdiFonts

var enumCallback = syscall.NewCallback(func(lf *logFont, tm uintptr, typ uint32, lparam uintptr) uintptr {
	name := syscall.UTF16ToString(lf.FaceName[:])
	if name != "" && !strings.HasPrefix(name, "@") {
		enumTarget.installed[strings.ToLower(name)] = name
	}
	return 1
})

func (fs *gdiFonts) enumerate() {
	var lf logFont
	lf.CharSet = 1 // DEFAULT_CHARSET
	enumTarget = fs
	procEnumFontFamiliesExW.Call(fs.dc, uintptr(unsafe.Pointer(&lf)), enumCallback, 0, 0)
	enumTarget = nil
}

var genericFonts = map[string][]string{
	"serif":              {"Times New Roman", "Georgia"},
	"sans-serif":         {"Arial", "Segoe UI"},
	"monospace":          {"Consolas", "Courier New"},
	"cursive":            {"Comic Sans MS", "Segoe Script"},
	"fantasy":            {"Impact"},
	"system-ui":          {"Segoe UI"},
	"-apple-system":      {"Segoe UI"},
	"blinkmacsystemfont": {"Segoe UI"},
	"ui-sans-serif":      {"Segoe UI"},
	"ui-serif":           {"Georgia", "Times New Roman"},
	"ui-monospace":       {"Consolas"},
	"ui-rounded":         {"Segoe UI"},
	"math":               {"Cambria Math"},
	"emoji":              {"Segoe UI Emoji"},
	"helvetica":          {"Arial"},
	"helvetica neue":     {"Arial"},
	"sf pro text":        {"Segoe UI"},
	"sf pro display":     {"Segoe UI"},
	"menlo":              {"Consolas"},
	"monaco":             {"Consolas"},
	"sfmono-regular":     {"Consolas"},
	"courier":            {"Courier New"},
	"times":              {"Times New Roman"},
}

// resolve picks the first family in the list that is installed.
func (fs *gdiFonts) resolve(families []string) string {
	for _, fam := range families {
		lf := strings.ToLower(strings.TrimSpace(fam))
		if name, ok := fs.installed[lf]; ok {
			return name
		}
		for _, alt := range genericFonts[lf] {
			if name, ok := fs.installed[strings.ToLower(alt)]; ok {
				return name
			}
		}
	}
	if _, ok := fs.installed["times new roman"]; ok {
		return "Times New Roman"
	}
	return "Arial"
}

// Font implements engine.FontSource.
func (fs *gdiFonts) Font(d engine.FontDesc) engine.Font {
	if rest, ok := strings.CutSuffix(d.Features, "vert=1"); ok {
		// The same font, which draws single characters upright.
		d.Features = strings.TrimSuffix(rest, ",")
		f, ok := fs.Font(d).(*gdiFont)
		if !ok {
			return fs.Font(d)
		}
		if f.up == nil {
			up := *f
			up.widths, up.upright, up.uprights = map[string]float64{}, true, nil
			up.by.Features = strings.TrimPrefix(up.by.Features+",vert=1", ",")
			f.up = &up
		}
		return f.up
	}
	if d.Web != nil {
		full := d
		w, rest := pickWeb(d)
		if w != nil {
			if f := fs.webFont(d, w); f != nil {
				if gf, ok := f.(*gdiFont); ok {
					gf.by = full
				}
				return f
			}
		}
		d.Family = rest
	}
	face := fs.resolve(d.Family)
	px := int32(math.Round(math.Max(1, d.Size)))
	key := face + "|" + itoa(int(px)) + "|" + itoa(d.Weight) + "|" + map[bool]string{true: "i"}[d.Italic] + "|" + d.Lang
	if f, ok := fs.cache[key]; ok {
		return f
	}
	lf := logFont{Height: -px, Weight: int32(d.Weight), Quality: 5} // CLEARTYPE_QUALITY
	if d.Italic {
		lf.Italic = 1
	}
	lf.CharSet = 1
	lf.setFace(face)
	h := createFont(&lf)
	fs.selectFont(h)
	var tm textMetric
	procGetTextMetricsW.Call(fs.dc, uintptr(unsafe.Pointer(&tm)))
	f := &gdiFont{fs: fs, h: h, lf: lf, em: float64(px), asc: float64(tm.Ascent), desc: float64(tm.Descent),
		lineH: float64(tm.Height + tm.ExternalLeading), widths: map[string]float64{}}
	// The normal line height of browsers is close to the font's height;
	// some fonts have none of the external leading.
	if f.lineH < float64(px)*1.1 {
		f.lineH = math.Round(float64(px) * 1.15)
	}
	f.by = d
	fs.cache[key] = f
	return f
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}

// ---- images ----

type imgKey struct {
	img       image.Image
	w, h      int
	pixelated bool // scaled to the nearest pixel
}

type dib struct {
	bmp  uintptr
	dc   uintptr
	w, h int
	size int
	buf  []byte // the pixels: memory of the bitmap
	// parts are the parts of an image that have something to draw, see
	// visibleParts.
	parts []image.Rectangle
}

// imageCache holds images scaled to the size they are drawn at, as DIB
// sections with premultiplied alpha for AlphaBlend.
type imageCache struct {
	m     map[imgKey]*dib
	bytes int
	used  map[imgKey]bool
	// What painting keeps from one paint to the next, besides images.
	scratch scratch
	layers  layerCache
}

func newImageCache() *imageCache {
	return &imageCache{m: map[imgKey]*dib{}, used: map[imgKey]bool{}}
}

type bitmapInfoHeader struct {
	Size                         uint32
	Width, Height                int32
	Planes, BitCount             uint16
	Compression, SizeImage       uint32
	XPelsPerMeter, YPelsPerMeter int32
	ClrUsed, ClrImportant        uint32
}

func newDIB(w, h int) (*dib, []byte) {
	bi := bitmapInfoHeader{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	bmp, _, _ := procCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return nil, nil
	}
	dc, _, _ := procCreateCompatibleDC.Call(0)
	procSelectObject.Call(dc, bmp)
	buf := unsafe.Slice((*byte)(bits), w*h*4) // memory owned by the DIB section
	return &dib{bmp: bmp, dc: dc, w: w, h: h, size: w * h * 4, buf: buf}, buf
}

func (d *dib) free() {
	procDeleteDC.Call(d.dc)
	deleteObject(d.bmp)
}

func (c *imageCache) get(img image.Image, w, h int, pixelated bool) *dib {
	k := imgKey{img, w, h, pixelated}
	if d, ok := c.m[k]; ok {
		c.used[k] = true
		return d
	}
	if w <= 0 || h <= 0 || w*h > 32<<20 {
		return nil
	}
	if c.bytes > 384<<20 {
		c.trim()
	}
	d, buf := newDIB(w, h)
	if d == nil {
		return nil
	}
	// Scale into an RGBA image, then copy as premultiplied BGRA.
	src := img
	b := img.Bounds()
	var rgba *image.RGBA
	if b.Dx() == w && b.Dy() == h {
		if r, ok := img.(*image.RGBA); ok && r.Rect.Min == (image.Point{}) {
			rgba = r
		}
	}
	if rgba == nil {
		rgba = image.NewRGBA(image.Rect(0, 0, w, h))
		if b.Dx() == w && b.Dy() == h {
			xdraw.Draw(rgba, rgba.Bounds(), src, b.Min, xdraw.Src)
		} else if pixelated {
			xdraw.NearestNeighbor.Scale(rgba, rgba.Bounds(), src, b, xdraw.Src, nil)
		} else if w < b.Dx()/2 || h < b.Dy()/2 {
			xdraw.ApproxBiLinear.Scale(rgba, rgba.Bounds(), src, b, xdraw.Src, nil)
		} else {
			xdraw.CatmullRom.Scale(rgba, rgba.Bounds(), src, b, xdraw.Src, nil)
		}
	}
	// image.RGBA is premultiplied already.
	for y := range h {
		row := rgba.Pix[y*rgba.Stride : y*rgba.Stride+w*4]
		out := buf[y*w*4 : (y+1)*w*4]
		for x := 0; x < w*4; x += 4 {
			out[x], out[x+1], out[x+2], out[x+3] = row[x+2], row[x+1], row[x], row[x+3]
		}
	}
	procGdiFlush.Call()
	d.parts = visibleParts(rgba)
	c.m[k] = d
	c.used[k] = true
	c.bytes += d.size
	return d
}

// trim frees the images that were not drawn since the last trim.
func (c *imageCache) trim() {
	for k, d := range c.m {
		if !c.used[k] {
			d.free()
			c.bytes -= d.size
			delete(c.m, k)
		}
	}
	c.used = map[imgKey]bool{}
}

func (c *imageCache) clear() {
	for k, d := range c.m {
		d.free()
		delete(c.m, k)
	}
	c.bytes = 0
	c.used = map[imgKey]bool{}
	c.scratch.free()
	c.layers.clear()
}

// ---- painting ----

// gdiPainter draws engine operations on a DC. GDI draws text, images
// and rectangles; shapes with curved or slanted edges are rasterized with
// antialiasing and blended in, as GDI draws them with jagged edges.
type gdiPainter struct {
	hdc    uintptr
	images *imageCache
	own    *scratch // without images, which have one
}

// tmp returns the bitmaps to draw in for a moment.
func (p *gdiPainter) tmp() *scratch {
	if p.images != nil {
		return &p.images.scratch
	}
	if p.own == nil {
		p.own = &scratch{}
	}
	return p.own
}

// clipTo intersects the clip with rgn and deletes rgn.
func (p *gdiPainter) clipTo(rgn uintptr) {
	procExtSelectClipRgn.Call(p.hdc, rgn, 1) // RGN_AND
	deleteObject(rgn)
}

// free frees the bitmaps of the painter that are not kept with the images.
func (p *gdiPainter) free() {
	if p.own != nil {
		p.own.free()
		p.own = nil
	}
}

const nullPen = 8

func cref(c css.Color) uint32 { return colorRef(c.R, c.G, c.B) }

const etoRTLReading = 0x80 // ETO_RTLREADING

func (p *gdiPainter) alphaFill(x0, y0, x1, y1 int32, c css.Color) {
	t := p.tmp()
	if t.pixel == nil {
		if t.pixel, _ = newDIB(1, 1); t.pixel == nil {
			return
		}
	}
	a := uint32(c.A)
	procGdiFlush.Call()
	t.pixel.buf[0] = byte(uint32(c.B) * a / 255)
	t.pixel.buf[1] = byte(uint32(c.G) * a / 255)
	t.pixel.buf[2] = byte(uint32(c.R) * a / 255)
	t.pixel.buf[3] = byte(a)
	blend := uintptr(255<<16 | 1<<24) // AC_SRC_OVER, constant 255, AC_SRC_ALPHA
	procAlphaBlend.Call(p.hdc, uintptr(x0), uintptr(y0), uintptr(x1-x0), uintptr(y1-y0), t.pixel.dc, 0, 0, 1, 1, blend)
}

func rnd(v float64) int32 { return int32(math.Round(v)) }

// smoothFill fills figures in device pixels with c, antialiased: a
// figure in the opposite direction of the first is a hole in it. Only
// what is inside the clip is rasterized.
func (p *gdiPainter) smoothFill(figs []figure, c css.Color) {
	if c.A == 0 || len(figs) == 0 || len(figs[0]) < 3 {
		return
	}
	var clip struct{ l, t, r, b int32 }
	if k, _, _ := procGetClipBox.Call(p.hdc, uintptr(unsafe.Pointer(&clip))); k == 0 || k == 1 { // ERROR, NULLREGION
		return
	}
	r := figs[0].bounds()
	for _, f := range figs[1:] {
		r = r.Union(f.bounds())
	}
	r = r.Intersect(image.Rect(int(clip.l), int(clip.t), int(clip.r), int(clip.b)))
	w, h := r.Dx(), r.Dy()
	if w <= 0 || h <= 0 || w*h > 16<<20 {
		return
	}
	// Between the corners of a box all rows are the same: one is
	// rasterized, and stretched over them, without the inside of a border.
	if y0, y1 := steadyRows(figs, r); y1-y0 > 8 {
		p.smoothRows(figs, image.Rect(r.Min.X, r.Min.Y, r.Max.X, y0), c, 0)
		p.smoothRows(figs, image.Rect(r.Min.X, y0, r.Max.X, y0+1), c, y1-y0)
		p.smoothRows(figs, image.Rect(r.Min.X, y1, r.Max.X, r.Max.Y), c, 0)
		return
	}
	p.smoothRows(figs, r, c, 0)
}

// smoothRows fills the part of figures in the rows r for smoothFill. With
// repeat above 0, r is one row, which is repeated that many times down.
func (p *gdiPainter) smoothRows(figs []figure, r image.Rectangle, c css.Color, repeat int) {
	w, h := r.Dx(), r.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	t := p.tmp()
	cov := t.cov.rasterize(figs, r)
	if t.shape == nil || t.shape.w < w || t.shape.h < h {
		bw, bh := w, h
		if t.shape != nil {
			bw, bh = max(bw, t.shape.w), max(bh, t.shape.h)
			t.shape.free()
		}
		if t.shape, _ = newDIB(bw, bh); t.shape == nil {
			return
		}
	}
	if t.shape.w*t.shape.h > 1<<22 {
		defer func() { // too large to keep
			t.shape.free()
			t.shape = nil
		}()
	}
	procGdiFlush.Call()
	// Premultiplied BGRA, in rows of the bitmap's width.
	a := uint32(c.A)
	stride := t.shape.w * 4
	for y := range h {
		row := t.shape.buf[y*stride : y*stride+w*4]
		for x, v := range cov[y*w : (y+1)*w] {
			al := (uint32(v)*a + 127) / 255
			row[x*4] = byte((uint32(c.B)*al + 127) / 255)
			row[x*4+1] = byte((uint32(c.G)*al + 127) / 255)
			row[x*4+2] = byte((uint32(c.R)*al + 127) / 255)
			row[x*4+3] = byte(al)
		}
	}
	blend := uintptr(255<<16 | 1<<24) // AC_SRC_OVER, constant 255, AC_SRC_ALPHA
	if repeat == 0 {
		procAlphaBlend.Call(p.hdc, uintptr(r.Min.X), uintptr(r.Min.Y), uintptr(w), uintptr(h), t.shape.dc, 0, 0, uintptr(w), uintptr(h), blend)
		return
	}
	// The runs of pixels that are covered in full, in part and not at all.
	kind := func(v byte) int {
		switch {
		case v == 0:
			return 0
		case v == 255 && c.A == 255:
			return 2
		}
		return 1
	}
	for x := 0; x < w; {
		k, x1 := kind(cov[x]), x+1
		for x1 < w && kind(cov[x1]) == k {
			x1++
		}
		switch k {
		case 1:
			procAlphaBlend.Call(p.hdc, uintptr(r.Min.X+x), uintptr(r.Min.Y), uintptr(x1-x), uintptr(repeat), t.shape.dc, uintptr(x), 0, uintptr(x1-x), 1, blend)
		case 2:
			rc := struct{ l, t, r, b int32 }{int32(r.Min.X + x), int32(r.Min.Y), int32(r.Min.X + x1), int32(r.Min.Y + repeat)}
			procFillRect.Call(p.hdc, uintptr(unsafe.Pointer(&rc)), solidBrush(cref(c)))
		}
		x = x1
	}
}

// figurePoints returns the points of a polygon as a figure in device
// pixels, scrolled.
func figurePoints(ps []engine.Point, sx, sy float64) figure {
	f := make(figure, len(ps))
	for k, pt := range ps {
		f[k] = [2]float64{pt.X - sx, pt.Y - sy}
	}
	return f
}

// clockwise reports whether f goes clockwise on screen, where y points
// down.
func (f figure) clockwise() bool {
	a := 0.0
	for i, p := range f {
		q := f[(i+1)%len(f)]
		a += p[0]*q[1] - q[0]*p[1]
	}
	return a > 0
}

// blurLayer paints a blurred layer, group with the engine.OpLayer and what
// is in it, in the colour of the first that has one, as shadows
// are: their shape is drawn in white into a bitmap of the layer, blurred,
// and blended in with opacity alpha.
func (p *gdiPainter) blurLayer(group []engine.Op, sx, sy, alpha float64) {
	layer, ops := &group[0], group[1:]
	x0, y0 := int(math.Floor(layer.R.X-sx)), int(math.Floor(layer.R.Y-sy))
	w, h := int(math.Ceil(layer.R.X+layer.R.W-sx))-x0, int(math.Ceil(layer.R.Y+layer.R.H-sy))-y0
	if w <= 0 || h <= 0 || w*h > 4<<20 {
		return
	}
	blend := uintptr(255<<16 | 1<<24) // AC_SRC_OVER, constant 255, AC_SRC_ALPHA
	draw := func(d *dib) {
		procAlphaBlend.Call(p.hdc, uintptr(x0), uintptr(y0), uintptr(w), uintptr(h), d.dc, 0, 0, uintptr(w), uintptr(h), blend)
	}
	at := layerPlace{float64(x0) + sx, float64(y0) + sy, w, h, alpha}
	if d := p.images.layers.find(group, at); d != nil {
		draw(d)
		return
	}
	d, buf := newDIB(w, h)
	if d == nil {
		return
	}
	var c css.Color
	white := make([]engine.Op, len(ops))
	for k, o := range ops {
		if c.A == 0 && o.Color.A > 0 {
			c = o.Color
		}
		if o.Kind != engine.OpImage {
			o.Color, o.Stroke = css.Color{R: 255, G: 255, B: 255, A: 255}, css.Color{R: 255, G: 255, B: 255, A: 255}
		}
		o.Fixed = false
		white[k] = o
	}
	sub := &gdiPainter{hdc: d.dc, images: p.images}
	sub.paint(white, sx+float64(x0), sy+float64(y0))
	procGdiFlush.Call()
	m := make([]float32, w*h)
	for i := range m {
		m[i] = float32(max(buf[i*4], buf[i*4+1], buf[i*4+2])) / 255
	}
	engine.GaussBlur(m, w, h, layer.Radius)
	a := float64(c.A) * alpha
	for i, v := range m {
		al := max(0, min(1, float64(v))) * a
		buf[i*4] = byte(float64(c.B)*al/255 + 0.5)
		buf[i*4+1] = byte(float64(c.G)*al/255 + 0.5)
		buf[i*4+2] = byte(float64(c.R)*al/255 + 0.5)
		buf[i*4+3] = byte(al + 0.5)
	}
	sub.free()
	draw(d)
	p.images.layers.add(d, group, at)
}

// layerEnd returns the index of the OpLayerEnd of the OpLayer at i, or
// len(ops) when there is none.
func layerEnd(ops []engine.Op, i int) int {
	n := 0
	for j := i; j < len(ops); j++ {
		switch ops[j].Kind {
		case engine.OpLayer:
			n++
		case engine.OpLayerEnd:
			n--
		}
		if n == 0 {
			return j
		}
	}
	return len(ops)
}

// blendLayer paints the operations ops of a layer with a blend mode, see
// engine.OpLayer, blended with what is drawn below with opacity alpha.
// Other than in the mode normal they are drawn twice, on black and on
// white, which gives the colour and the alpha of each pixel. GDI keeps no alpha, so the layer blends with
// the page: not with an isolated group of its own, which is the same
// where the background below is opaque.
func (p *gdiPainter) blendLayer(ops []engine.Op, mode string, sx, sy, alpha float64) {
	var clip struct{ l, t, r, b int32 }
	if k, _, _ := procGetClipBox.Call(p.hdc, uintptr(unsafe.Pointer(&clip))); k == 0 || k == 1 { // ERROR, NULLREGION
		return
	}
	// Only where the operations draw.
	x0, y0, x1, y1 := engine.OpsBounds(ops, sx, sy)
	l, t := max(int(clip.l), int(math.Floor(x0))), max(int(clip.t), int(math.Floor(y0)))
	w, h := min(int(clip.r), int(math.Ceil(x1)))-l, min(int(clip.b), int(math.Ceil(y1)))-t
	if w <= 0 || h <= 0 || w*h > 8<<20 {
		return
	}
	if w*h < 1<<17 {
		// Mostly a translucent text: a little larger, where nothing is
		// drawn, so that the next one fits in the same bitmaps.
		w, h = (w+63)&^63, (h+15)&^15
	}
	// sx and sy are those of the layer, which the operations in it share.
	moved := make([]engine.Op, len(ops))
	for k, o := range ops {
		o.Fixed = false
		moved[k] = o
	}
	draw := func(d *dib) {
		saved, _, _ := procSaveDC.Call(d.dc)
		sub := &gdiPainter{hdc: d.dc, images: p.images}
		sub.paint(moved, sx+float64(l), sy+float64(t))
		sub.free()
		procRestoreDC.Call(d.dc, saved)
	}
	if mode == "normal" {
		// Drawn opaque on a copy of what is below, of which alpha goes
		// back.
		d, _, _ := p.tmp().take(w, h)
		if d == nil {
			return
		}
		defer p.tmp().keep(d)
		procBitBlt.Call(d.dc, 0, 0, uintptr(w), uintptr(h), p.hdc, uintptr(l), uintptr(t), srcCopy)
		draw(d)
		blend := uintptr(max(0, min(255, rnd(alpha*255)))) << 16 // AC_SRC_OVER, constant alpha
		procAlphaBlend.Call(p.hdc, uintptr(l), uintptr(t), uintptr(w), uintptr(h), d.dc, 0, 0, uintptr(w), uintptr(h), blend)
		return
	}
	var dibs [3]*dib
	var bufs [3][]byte
	for k := range dibs {
		var used bool
		if dibs[k], bufs[k], used = p.tmp().take(w, h); dibs[k] == nil {
			return
		}
		defer p.tmp().keep(dibs[k])
		if used && k == 1 {
			clear(bufs[k])
		}
	}
	// The backdrop, and the layer on black and on white.
	procBitBlt.Call(dibs[0].dc, 0, 0, uintptr(w), uintptr(h), p.hdc, uintptr(l), uintptr(t), srcCopy)
	procGdiFlush.Call()
	for i := range bufs[2] {
		bufs[2][i] = 255
	}
	draw(dibs[1])
	draw(dibs[2])
	procGdiFlush.Call()
	back, black, white := bufs[0], bufs[1], bufs[2]
	for i := 0; i < len(back); i += 4 {
		// The coverage, from how much the white shows through.
		cov := 1 - (float64(white[i])+float64(white[i+1])+float64(white[i+2])-float64(black[i])-float64(black[i+1])-float64(black[i+2]))/(3*255)
		if cov <= 0 {
			continue
		}
		cov = min(1, cov)
		var cb, cs [3]float64
		for c := range 3 {
			// BGR in the DIB, RGB in the blend.
			cb[2-c] = float64(back[i+c]) / 255
			cs[2-c] = min(1, float64(black[i+c])/255/cov)
		}
		out := blendOpaque(mode, cb, cs, cov*alpha)
		for c := range 3 {
			back[i+c] = byte(math.Round(255 * out[2-c]))
		}
	}
	procBitBlt.Call(p.hdc, uintptr(l), uintptr(t), uintptr(w), uintptr(h), dibs[0].dc, 0, 0, srcCopy)
}

// blendOpaque blends the colour cs with alpha a onto the opaque colour cb
// with the blend mode mode, also plus-lighter and plus-darker.
func blendOpaque(mode string, cb, cs [3]float64, a float64) [3]float64 {
	var out [3]float64
	mix := engine.Blend(mode, cb, cs)
	for c := range out {
		switch mode {
		case "plus-lighter":
			out[c] = cb[c] + a*cs[c]
		case "plus-darker":
			out[c] = cb[c] - a*(1-cs[c])
		default:
			out[c] = (1-a)*cb[c] + a*mix[c]
		}
		out[c] = max(0, min(1, out[c]))
	}
	return out
}

// filterLayer paints a layer with filters or a mask, group with the
// engine.OpLayer and what is in it, with opacity alpha and the blend mode
// of the layer. The operations are drawn twice, on black and on white,
// which gives the colour and the alpha of each pixel, then filtered,
// masked and blended in. It reports false when the layer is too large, to
// be drawn without its filters and mask.
func (p *gdiPainter) filterLayer(group []engine.Op, sx, sy, alpha float64) bool {
	ops, fs, mask := group[1:], group[0].Filters, group[0].Mask
	blends := group[0].Text != "" && group[0].Text != "normal"
	var clip struct{ l, t, r, b int32 }
	if k, _, _ := procGetClipBox.Call(p.hdc, uintptr(unsafe.Pointer(&clip))); k == 0 || k == 1 { // ERROR, NULLREGION
		return true
	}
	// Where the operations draw and the filters reach from there, in the
	// clip and as far around it as the filters take the pixels from.
	m := engine.FilterMargin(fs)
	x0, y0, x1, y1 := engine.OpsBounds(ops, sx, sy)
	if r, ok := engine.FilterRegion(fs); ok {
		// An SVG filter can draw in all of its region.
		x0, y0 = min(x0, r.X-sx), min(y0, r.Y-sy)
		x1, y1 = max(x1, r.X+r.W-sx), max(y1, r.Y+r.H-sy)
	}
	if x0 > x1 || y0 > y1 {
		return true // draws nothing
	}
	all := image.Rect(int(math.Floor(max(x0, -1e6))), int(math.Floor(max(y0, -1e6))), int(math.Ceil(min(x1, 1e6))), int(math.Ceil(min(y1, 1e6))))
	area := all.Intersect(image.Rect(int(clip.l), int(clip.t), int(clip.r), int(clip.b)))
	if area.Empty() {
		return true
	}
	if all.Dx()*all.Dy() <= max(1<<18, 2*area.Dx()*area.Dy()) && !blends {
		// Not much more: all of it, which stays the same while it is
		// scrolled past the edge.
		area = all
	}
	area = area.Inset(-m)
	l, t, w, h := area.Min.X, area.Min.Y, area.Dx(), area.Dy()
	if w*h > 8<<20 {
		return false
	}
	const blend = uintptr(255<<16 | 1<<24) // AC_SRC_OVER, constant 255, AC_SRC_ALPHA
	draw := func(d *dib) {
		procAlphaBlend.Call(p.hdc, uintptr(l), uintptr(t), uintptr(w), uintptr(h), d.dc, 0, 0, uintptr(w), uintptr(h), blend)
	}
	at := layerPlace{float64(l) + sx, float64(t) + sy, w, h, alpha}
	if !blends {
		if d := p.images.layers.find(group, at); d != nil {
			draw(d)
			return true
		}
	}
	px, ok := p.drawRGBA(ops, sx, sy, l, t, w, h)
	if !ok {
		return false
	}
	if len(fs) > 0 {
		engine.ApplyFilters(px, w, h, sx+float64(l), sy+float64(t), fs)
	}
	if mask != nil {
		cov := mask.Coverage(l, t, w, h, sx, sy, func(ops []engine.Op) []float32 {
			mpx, ok := p.drawRGBA(ops, sx, sy, l, t, w, h)
			if !ok {
				return make([]float32, w*h*4)
			}
			return mpx
		})
		for i, c := range cov {
			for k := range 4 {
				px[i*4+k] *= c
			}
		}
	}
	if blends {
		out, buf, _ := p.tmp().take(w, h)
		if out == nil {
			return false
		}
		defer p.tmp().keep(out)
		// Blended with what is below, which is opaque.
		procBitBlt.Call(out.dc, 0, 0, uintptr(w), uintptr(h), p.hdc, uintptr(l), uintptr(t), srcCopy)
		procGdiFlush.Call()
		for i := 0; i < len(buf); i += 4 {
			cov := float64(max(0, min(1, px[i+3])))
			if cov <= 0 {
				continue
			}
			var cb, cs [3]float64
			for c := range 3 {
				// BGR in the DIB, RGB in the blend.
				cb[2-c] = float64(buf[i+c]) / 255
				cs[c] = min(1, float64(px[i+c])/cov)
			}
			out := blendOpaque(group[0].Text, cb, cs, cov*alpha)
			for c := range 3 {
				buf[i+c] = byte(math.Round(255 * out[2-c]))
			}
		}
		procBitBlt.Call(p.hdc, uintptr(l), uintptr(t), uintptr(w), uintptr(h), out.dc, 0, 0, srcCopy)
		return true
	}
	out, buf := newDIB(w, h)
	if out == nil {
		return false
	}
	to8 := func(v float32) byte { return byte(float64(max(0, min(1, v)))*alpha*255 + 0.5) }
	for i := 0; i < len(buf); i += 4 {
		buf[i], buf[i+1], buf[i+2], buf[i+3] = to8(px[i+2]), to8(px[i+1]), to8(px[i]), to8(px[i+3])
	}
	draw(out)
	p.images.layers.add(out, group, at)
	return true
}

// drawRGBA draws the operations ops, scrolled by (sx, sy), in the w by h
// pixels at (l, t), twice, on black and on white, which gives the colour
// and the alpha of each pixel: it returns them premultiplied, red, green,
// blue and alpha from 0 to 1. It reports false when the bitmaps cannot be
// made.
func (p *gdiPainter) drawRGBA(ops []engine.Op, sx, sy float64, l, t, w, h int) ([]float32, bool) {
	var dibs [2]*dib
	var bufs [2][]byte
	for k := range dibs {
		var used bool
		if dibs[k], bufs[k], used = p.tmp().take(w, h); dibs[k] == nil {
			return nil, false
		}
		defer p.tmp().keep(dibs[k])
		if used && k == 0 {
			clear(bufs[k])
		}
	}
	for i := range bufs[1] {
		bufs[1][i] = 255
	}
	// sx and sy are those of the layer, which the operations in it share.
	moved := make([]engine.Op, len(ops))
	for k, o := range ops {
		o.Fixed = false
		moved[k] = o
	}
	for k := range dibs {
		sub := &gdiPainter{hdc: dibs[k].dc, images: p.images}
		sub.paint(moved, sx+float64(l), sy+float64(t))
		sub.free()
	}
	procGdiFlush.Call()
	black, white := bufs[0], bufs[1]
	px := make([]float32, w*h*4)
	for i := 0; i < len(black); i += 4 {
		// The coverage, from how much the white shows through.
		cov := 1 - (float64(white[i])+float64(white[i+1])+float64(white[i+2])-float64(black[i])-float64(black[i+1])-float64(black[i+2]))/(3*255)
		cov = max(0, min(1, cov))
		for c := range 3 {
			// BGR in the DIB, RGB in the filters; on black the colour
			// is premultiplied.
			px[i+2-c] = float32(min(cov, float64(black[i+c])/255))
		}
		px[i+3] = float32(cov)
	}
	return px, true
}

// clipEnd returns the index of the OpUnclip of the OpClip at i, or
// len(ops) when there is none.
func clipEnd(ops []engine.Op, i int) int {
	n := 0
	for j := i; j < len(ops); j++ {
		switch ops[j].Kind {
		case engine.OpClip, engine.OpMask:
			n++
		case engine.OpUnclip:
			n--
		}
		if n == 0 {
			return j
		}
	}
	return len(ops)
}

// smoothClip paints ops clipped to the rectangle and the polygon of the
// OpClip clip, with antialiased edges, as GDI clips to whole pixels: they
// are drawn clipped to the rectangle, and where the polygon does not cover
// all of a pixel, as in the corners of a rounded box, what was there before
// is blended back. (sx, sy) scrolls the clip and (sx0, sy0) the page; alpha
// is the opacity of the layers around it.
func (p *gdiPainter) smoothClip(ops []engine.Op, clip *engine.Op, sx, sy, sx0, sy0, alpha float64) {
	var cb struct{ l, t, r, b int32 }
	if k, _, _ := procGetClipBox.Call(p.hdc, uintptr(unsafe.Pointer(&cb))); k == 0 || k == 1 { // ERROR, NULLREGION
		return
	}
	fig := figurePoints(clip.Pts, sx, sy)
	rect := image.Rect(int(rnd(clip.R.X-sx)), int(rnd(clip.R.Y-sy)), int(rnd(clip.R.X+clip.R.W-sx)), int(rnd(clip.R.Y+clip.R.H-sy)))
	r := fig.bounds().Intersect(rect).Intersect(image.Rect(int(cb.l), int(cb.t), int(cb.r), int(cb.b)))
	if r.Empty() || r.Dx()*r.Dy() > 16<<20 {
		return
	}
	// What is below the edges.
	type edge struct {
		edgePart
		*dib
	}
	var edges []edge
	for _, e := range p.tmp().cov.edges(fig, r) {
		d, _, _ := p.tmp().take(e.r.Dx(), e.r.Dy())
		if d == nil {
			continue
		}
		defer p.tmp().keep(d)
		procBitBlt.Call(d.dc, 0, 0, uintptr(e.r.Dx()), uintptr(e.r.Dy()), p.hdc, uintptr(e.r.Min.X), uintptr(e.r.Min.Y), srcCopy)
		edges = append(edges, edge{e, d})
	}
	if alpha < 1 {
		ops = append(append([]engine.Op{{Kind: engine.OpLayer, Width: alpha}}, ops...), engine.Op{Kind: engine.OpLayerEnd, Width: alpha})
	}
	saved, _, _ := procSaveDC.Call(p.hdc)
	procIntersectClipRect.Call(p.hdc, uintptr(r.Min.X), uintptr(r.Min.Y), uintptr(r.Max.X), uintptr(r.Max.Y))
	p.paint(ops, sx0, sy0)
	procRestoreDC.Call(p.hdc, saved)
	procGdiFlush.Call()
	for _, e := range edges {
		// Premultiplied by what is not covered, which is the alpha.
		w, h := e.r.Dx(), e.r.Dy()
		for i := range w * h {
			a := 255 - uint32(e.cov[i%len(e.cov)])
			px := e.buf[i*4 : i*4+4]
			px[0] = byte((uint32(px[0])*a + 127) / 255)
			px[1] = byte((uint32(px[1])*a + 127) / 255)
			px[2] = byte((uint32(px[2])*a + 127) / 255)
			px[3] = byte(a)
		}
		blend := uintptr(255<<16 | 1<<24) // AC_SRC_OVER, constant 255, AC_SRC_ALPHA
		procAlphaBlend.Call(p.hdc, uintptr(e.r.Min.X), uintptr(e.r.Min.Y), uintptr(w), uintptr(h), e.dc, 0, 0, uintptr(w), uintptr(h), blend)
	}
}

// backdrop draws the backdrop of the engine.OpLayer op: what is drawn
// below in its box, filtered with its backdrop filters, with opacity
// alpha, scrolled by (sx, sy). The filters take pixels beyond the edges
// of the box from it, mirrored.
func (p *gdiPainter) backdrop(op *engine.Op, sx, sy, alpha float64) {
	var cb struct{ l, t, r, b int32 }
	if k, _, _ := procGetClipBox.Call(p.hdc, uintptr(unsafe.Pointer(&cb))); k == 0 || k == 1 { // ERROR, NULLREGION
		return
	}
	area := image.Rect(int(math.Floor(op.R.X-sx)), int(math.Floor(op.R.Y-sy)), int(math.Ceil(op.R.X+op.R.W-sx)), int(math.Ceil(op.R.Y+op.R.H-sy)))
	area = area.Intersect(image.Rect(int(cb.l), int(cb.t), int(cb.r), int(cb.b)))
	w, h := area.Dx(), area.Dy()
	m := min(engine.FilterMargin(op.Backdrop), max(w, h)) // mirrored, no more is needed
	pw, ph := w+2*m, h+2*m
	if w <= 0 || h <= 0 || pw*ph > 8<<20 {
		return
	}
	d, buf, _ := p.tmp().take(w, h)
	if d == nil {
		return
	}
	defer p.tmp().keep(d)
	procBitBlt.Call(d.dc, 0, 0, uintptr(w), uintptr(h), p.hdc, uintptr(area.Min.X), uintptr(area.Min.Y), srcCopy)
	procGdiFlush.Call()
	mirror := func(v, n int) int {
		for k := 0; k < 4 && (v < 0 || v >= n); k++ {
			if v < 0 {
				v = -v - 1
			} else {
				v = 2*n - v - 1
			}
		}
		return max(0, min(n-1, v))
	}
	px := make([]float32, pw*ph*4)
	for y := range ph {
		by := mirror(y-m, h)
		for x := range pw {
			i, j := (by*w+mirror(x-m, w))*4, (y*pw+x)*4
			for c := range 3 {
				px[j+c] = float32(buf[i+2-c]) / 255 // BGR in the DIB
			}
			px[j+3] = 1
		}
	}
	engine.ApplyFilters(px, pw, ph, sx+float64(area.Min.X-m), sy+float64(area.Min.Y-m), op.Backdrop)
	var cov []byte
	if len(op.Pts) >= 3 {
		cov = p.tmp().cov.rasterize([]figure{figurePoints(op.Pts, sx, sy)}, area)
	}
	for y := range h {
		for x := range w {
			i, j := (y*w+x)*4, ((y+m)*pw+x+m)*4
			k := alpha
			if cov != nil {
				k *= float64(cov[y*w+x]) / 255
			}
			to8 := func(v float32) byte { return byte(math.Round(float64(max(0, min(1, v))) * k * 255)) }
			buf[i], buf[i+1], buf[i+2], buf[i+3] = to8(px[j+2]), to8(px[j+1]), to8(px[j]), to8(px[j+3])
		}
	}
	blend := uintptr(255<<16 | 1<<24) // AC_SRC_OVER, constant 255, AC_SRC_ALPHA
	procAlphaBlend.Call(p.hdc, uintptr(area.Min.X), uintptr(area.Min.Y), uintptr(w), uintptr(h), d.dc, 0, 0, uintptr(w), uintptr(h), blend)
}

// gdiPoints returns the points of a polygon in device pixels, scrolled.
func gdiPoints(ps []engine.Point, sx, sy float64) []point {
	pts := make([]point, len(ps))
	for k, pt := range ps {
		pts[k] = point{rnd(pt.X - sx), rnd(pt.Y - sy)}
	}
	return pts
}

// paint draws ops scrolled by (sx, sy); fixed ops do not scroll.
func (p *gdiPainter) paint(ops []engine.Op, sx0, sy0 float64) {
	hdc := p.hdc
	procSetBkMode.Call(hdc, 1)     // TRANSPARENT
	procSetTextAlign.Call(hdc, 24) // TA_BASELINE | TA_LEFT
	depth := 0
	// The font that is selected, and those to come back to when the clips
	// around end: selecting a font again takes time too.
	var font uintptr
	var fonts []uintptr
	masking := false // in a mask, whose text makes a path to clip to
	// Layers are not composited here: their opacity fades each operation,
	// which is the same unless they overlap.
	alphas := []float64{1}
	for i := 0; i < len(ops); i++ {
		op := &ops[i]
		switch op.Kind {
		case engine.OpLayer:
			if len(op.Backdrop) > 0 {
				sx, sy := sx0, sy0
				if op.Fixed {
					sx, sy = 0, 0
				}
				p.backdrop(op, sx, sy, alphas[len(alphas)-1]*op.Width)
			}
			if op.Radius > 0 {
				// Blurred: drawn here, up to its end.
				j := layerEnd(ops, i)
				sx, sy := sx0, sy0
				if op.Fixed {
					sx, sy = 0, 0
				}
				p.blurLayer(ops[i:j], sx, sy, alphas[len(alphas)-1]*op.Width)
				i = j
				continue
			}
			if len(op.Filters) > 0 || op.Mask != nil {
				// Filtered or masked: drawn here, up to its end.
				j := layerEnd(ops, i)
				sx, sy := sx0, sy0
				if op.Fixed {
					sx, sy = 0, 0
				}
				if p.filterLayer(ops[i:j], sx, sy, alphas[len(alphas)-1]*op.Width) {
					i = j
					continue
				}
			}
			if op.Text != "" && op.Text != "normal" {
				// Blended: drawn here, up to its end.
				j := layerEnd(ops, i)
				sx, sy := sx0, sy0
				if op.Fixed {
					sx, sy = 0, 0
				}
				p.blendLayer(ops[i+1:j], op.Text, sx, sy, alphas[len(alphas)-1]*op.Width)
				i = j
				continue
			}
			alphas = append(alphas, alphas[len(alphas)-1]*op.Width)
			continue
		case engine.OpLayerEnd:
			if len(alphas) > 1 {
				alphas = alphas[:len(alphas)-1]
			}
			continue
		}
		if a := alphas[len(alphas)-1]; a < 1 && op.Kind != engine.OpImage {
			faded := *op
			faded.Color.A = uint8(float64(faded.Color.A) * a)
			op = &faded
		}
		sx, sy := sx0, sy0
		if op.Fixed {
			sx, sy = 0, 0
		}
		if masking {
			// Only what adds to the path: text and polygons.
			switch op.Kind {
			case engine.OpText, engine.OpMaskEnd, engine.OpPoly:
			case engine.OpFill:
				r := op.R
				op = &engine.Op{Kind: engine.OpPoly, Color: css.Color{A: 255}, Fixed: op.Fixed,
					Pts: []engine.Point{{X: r.X, Y: r.Y}, {X: r.X + r.W, Y: r.Y}, {X: r.X + r.W, Y: r.Y + r.H}, {X: r.X, Y: r.Y + r.H}}}
			default:
				continue
			}
		}
		switch op.Kind {
		case engine.OpMask:
			procSaveDC.Call(hdc)
			depth++
			fonts = append(fonts, font)
			procIntersectClipRect.Call(hdc, uintptr(rnd(op.R.X-sx)), uintptr(rnd(op.R.Y-sy)), uintptr(rnd(op.R.X+op.R.W-sx)), uintptr(rnd(op.R.Y+op.R.H-sy)))
			procBeginPath.Call(hdc)
			masking = true
		case engine.OpMaskEnd:
			if masking {
				procEndPath.Call(hdc)
				procSelectClipPath.Call(hdc, 1) // RGN_AND
				masking = false
			}
		case engine.OpClip:
			if len(op.Pts) >= 3 && !masking {
				// A clip to a polygon, such as a rounded box: drawn here,
				// up to its end, with antialiased edges.
				j := clipEnd(ops, i)
				p.smoothClip(ops[i+1:j], op, sx, sy, sx0, sy0, alphas[len(alphas)-1])
				i = j
				continue
			}
			procSaveDC.Call(hdc)
			depth++
			fonts = append(fonts, font)
			procIntersectClipRect.Call(hdc, uintptr(rnd(op.R.X-sx)), uintptr(rnd(op.R.Y-sy)), uintptr(rnd(op.R.X+op.R.W-sx)), uintptr(rnd(op.R.Y+op.R.H-sy)))
			if len(op.Pts) >= 3 {
				pts := gdiPoints(op.Pts, sx, sy)
				rgn, _, _ := procCreatePolygonRgn.Call(uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)), 2) // WINDING
				if rgn != 0 {
					p.clipTo(rgn)
				}
			}
		case engine.OpUnclip:
			if depth > 0 {
				procRestoreDC.Call(hdc, ^uintptr(0)) // -1
				depth--
				font, fonts = fonts[depth], fonts[:depth]
				procSetBkMode.Call(hdc, 1)
				procSetTextAlign.Call(hdc, 24)
			}
		case engine.OpFill:
			if op.Color.A == 0 {
				continue
			}
			x0, y0 := rnd(op.R.X-sx), rnd(op.R.Y-sy)
			x1, y1 := rnd(op.R.X+op.R.W-sx), rnd(op.R.Y+op.R.H-sy)
			if x1 <= x0 || y1 <= y0 {
				continue
			}
			if op.Radius > 0 {
				p.smoothFill([]figure{roundRectFigure(float64(x0), float64(y0), float64(x1), float64(y1), op.Radius)}, op.Color)
				continue
			}
			if op.Color.A < 255 {
				p.alphaFill(x0, y0, x1, y1, op.Color)
				continue
			}
			rc := struct{ l, t, r, b int32 }{x0, y0, x1, y1}
			procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), solidBrush(cref(op.Color)))
		case engine.OpPoly:
			if op.Color.A == 0 || len(op.Pts) < 3 {
				continue
			}
			if op.Smooth && !masking {
				// Curved: antialiased. Other polygons, such as the sides
				// of borders, stay aliased, so that they meet without a
				// seam.
				figs := []figure{figurePoints(op.Pts, sx, sy)}
				for _, m := range op.More {
					figs = append(figs, figurePoints(m, sx, sy))
				}
				if len(op.Hole) >= 3 {
					hole := figurePoints(op.Hole, sx, sy)
					if hole.clockwise() == figs[0].clockwise() {
						hole = reversed(hole)
					}
					figs = append(figs, hole)
				}
				p.smoothFill(figs, op.Color)
				continue
			}
			pts := gdiPoints(op.Pts, sx, sy)
			if op.Color.A < 255 {
				// Translucent: blended over the bounds, clipped to the
				// polygon.
				var rgn uintptr
				if len(op.Hole) >= 3 {
					all := append(append([]point{}, pts...), gdiPoints(op.Hole, sx, sy)...)
					counts := []int32{int32(len(pts)), int32(len(op.Hole))}
					rgn, _, _ = procCreatePolyPolygonRgn.Call(uintptr(unsafe.Pointer(&all[0])), uintptr(unsafe.Pointer(&counts[0])), 2, 1) // ALTERNATE
				} else {
					rgn, _, _ = procCreatePolygonRgn.Call(uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)), 2) // WINDING
				}
				if rgn == 0 {
					continue
				}
				x0, y0, x1, y1 := pts[0].x, pts[0].y, pts[0].x, pts[0].y
				for _, pt := range pts {
					x0, y0, x1, y1 = min(x0, pt.x), min(y0, pt.y), max(x1, pt.x), max(y1, pt.y)
				}
				procSaveDC.Call(hdc)
				p.clipTo(rgn)
				p.alphaFill(x0, y0, x1, y1, op.Color)
				procRestoreDC.Call(hdc, ^uintptr(0))
				procSetBkMode.Call(hdc, 1)
				procSetTextAlign.Call(hdc, 24)
				continue
			}
			oldB, _, _ := procSelectObject.Call(hdc, solidBrush(cref(op.Color)))
			stock, _, _ := procGetStockObject.Call(nullPen)
			oldP, _, _ := procSelectObject.Call(hdc, stock)
			if len(op.Hole) >= 3 {
				// The hole is left out by the alternate fill mode.
				pts = append(pts, gdiPoints(op.Hole, sx, sy)...)
				counts := []int32{int32(len(op.Pts)), int32(len(op.Hole))}
				procSetPolyFillMode.Call(hdc, 1) // ALTERNATE
				procPolyPolygon.Call(hdc, uintptr(unsafe.Pointer(&pts[0])), uintptr(unsafe.Pointer(&counts[0])), 2)
			} else if len(op.More) > 0 {
				counts := []int32{int32(len(op.Pts))}
				for _, m := range op.More {
					pts = append(pts, gdiPoints(m, sx, sy)...)
					counts = append(counts, int32(len(m)))
				}
				procSetPolyFillMode.Call(hdc, 2) // WINDING
				procPolyPolygon.Call(hdc, uintptr(unsafe.Pointer(&pts[0])), uintptr(unsafe.Pointer(&counts[0])), uintptr(len(counts)))
			} else {
				procPolygon.Call(hdc, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
			}
			procSelectObject.Call(hdc, oldB)
			procSelectObject.Call(hdc, oldP)
		case engine.OpEllipse, engine.OpStroke:
			// Antialiased, on whole pixels like rectangles, filled or
			// outlined inside the bounds when Width > 0.
			x0, y0 := math.Round(op.R.X-sx), math.Round(op.R.Y-sy)
			x1, y1 := math.Round(op.R.X+op.R.W-sx), math.Round(op.R.Y+op.R.H-sy)
			if x1 <= x0 || y1 <= y0 {
				continue
			}
			shape := func(x0, y0, x1, y1, rad float64) figure {
				if op.Kind == engine.OpEllipse {
					return ellipseFigure(x0, y0, x1, y1)
				}
				return roundRectFigure(x0, y0, x1, y1, rad)
			}
			figs := []figure{shape(x0, y0, x1, y1, op.Radius)}
			if w := op.Width; w > 0 && x1-x0 > 2*w && y1-y0 > 2*w {
				figs = append(figs, reversed(shape(x0+w, y0+w, x1-w, y1-w, max(0, op.Radius-w))))
			}
			p.smoothFill(figs, op.Color)
		case engine.OpText:
			f, ok := op.Font.(*gdiFont)
			stroke := op.Width > 0 && op.Stroke.A > 0 && !masking
			if !ok || op.Color.A == 0 && !stroke || op.Text == "" {
				continue
			}
			if op.Color.A < 255 && op.Color.A > 0 && !masking {
				// GDI draws text opaque: translucent text is drawn
				// opaque into a bitmap and blended in.
				opaque := *op
				opaque.Color.A = 255
				p.blendLayer([]engine.Op{opaque}, "normal", sx, sy, float64(op.Color.A)/255)
				continue
			}
			u := utf16(op.Text)
			if len(u) == 0 {
				continue
			}
			h := f.h
			g := f.drawnGlyph(op.Text)
			if g != nil {
				h = g.f.h
			}
			if h != font {
				procSelectObject.Call(hdc, h)
				font = h
			}
			procSetTextColor.Call(hdc, uintptr(cref(op.Color)))
			// A right-to-left run is in logical order: Windows lays it
			// out right to left, and shapes Arabic.
			var opts, dx uintptr
			var adv []int32
			if op.RTL {
				opts = etoRTLReading
			}
			if op.Spacing != 0 {
				// Each glyph where the layout put it, with the spacing
				// to the fraction of a pixel and none after the letters
				// of cursive scripts. The advances are in logical order,
				// also of a right-to-left run: the language pack gives
				// them to Uniscribe as its logical widths.
				adv = spacedAdvances(op.Text, f.extents(u), op.X-sx-math.Round(op.X-sx), op.Spacing, engine.Spaced)
			}
			if t, ok := engine.OverrideText(op.Text, op.RTL); ok {
				// Against the direction of its letters: the characters
				// that override it take no room.
				u = utf16(t)
				if adv != nil {
					adv = append(append([]int32{0}, adv...), 0)
				}
			}
			if g != nil {
				// A glyph for vertical text, or of another font.
				u, adv, opts = []uint16{g.g}, nil, etoGlyphIndex
			}
			if adv != nil {
				dx = uintptr(unsafe.Pointer(&adv[0]))
			}
			if op.Rot%4 != 0 || op.ScaleX > 0 {
				// Turned about its origin or made narrower, as in vertical
				// text.
				turnText(hdc, float64(rnd(op.X-sx)), float64(rnd(op.Y-sy)), op.Rot%4, op.ScaleX)
			}
			if op.Color.A > 0 {
				procExtTextOutW.Call(hdc, uintptr(rnd(op.X-sx)), uintptr(rnd(op.Y-sy)), opts, 0, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), dx)
			}
			if stroke {
				// The outlines of the glyphs as a path, stroked.
				procBeginPath.Call(hdc)
				procExtTextOutW.Call(hdc, uintptr(rnd(op.X-sx)), uintptr(rnd(op.Y-sy)), opts, 0, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), dx)
				procEndPath.Call(hdc)
				pen, _, _ := procCreatePen.Call(0, uintptr(max(1, rnd(op.Width))), uintptr(cref(op.Stroke))) // PS_SOLID
				oldP, _, _ := procSelectObject.Call(hdc, pen)
				procStrokePath.Call(hdc)
				procSelectObject.Call(hdc, oldP)
				deleteObject(pen)
			}
			runtime.KeepAlive(adv) // dx points into it
			if op.Rot%4 != 0 || op.ScaleX > 0 {
				turnText(hdc, 0, 0, 0, 0)
			}
		case engine.OpImage:
			x0, y0 := rnd(op.R.X-sx), rnd(op.R.Y-sy)
			x1, y1 := rnd(op.R.X+op.R.W-sx), rnd(op.R.Y+op.R.H-sy)
			w, h := int(x1-x0), int(y1-y0)
			if w <= 0 || h <= 0 || op.Img == nil {
				continue
			}
			d := p.images.get(op.Img, w, h, op.Pixelated)
			if d == nil {
				continue
			}
			// The opacity of the layers it is in, as the constant alpha.
			a := rnd(255 * alphas[len(alphas)-1])
			if a <= 0 {
				continue
			}
			blend := uintptr(min(255, a))<<16 | 1<<24
			for _, r := range d.parts {
				procAlphaBlend.Call(hdc, uintptr(int(x0)+r.Min.X), uintptr(int(y0)+r.Min.Y), uintptr(r.Dx()), uintptr(r.Dy()), d.dc, uintptr(r.Min.X), uintptr(r.Min.Y), uintptr(r.Dx()), uintptr(r.Dy()), blend)
			}
		}
	}
	for ; depth > 0; depth-- {
		procRestoreDC.Call(hdc, ^uintptr(0))
	}
}

// turnText turns what is drawn next on hdc rot quarter turns clockwise
// about (x, y), made narrower by scale along its baseline when that is not
// 0; with rot and scale 0 it undoes that.
func turnText(hdc uintptr, x, y float64, rot uint8, scale float64) {
	if rot == 0 && scale == 0 {
		procModifyWorldTransform.Call(hdc, 0, 1) // MWT_IDENTITY
		procSetGraphicsMode.Call(hdc, 1)         // GM_COMPATIBLE
		return
	}
	s, c := math.Sincos(float64(rot) * math.Pi / 2)
	s, c = math.Round(s), math.Round(c)
	k := 1.0
	if scale > 0 {
		k = scale
	}
	xf := [6]float32{float32(c * k), float32(s * k), float32(-s), float32(c), float32(x - c*k*x + s*y), float32(y - s*k*x - c*y)}
	procSetGraphicsMode.Call(hdc, 2) // GM_ADVANCED
	procSetWorldTransform.Call(hdc, uintptr(unsafe.Pointer(&xf[0])))
}

// FastPaint implements engine.FastPainter.
func (fs *gdiFonts) FastPaint() bool { return true }

// DrawOps implements engine.OpDrawer.
func (fs *gdiFonts) DrawOps(ops []engine.Op, w, h int) *image.RGBA {
	p := &gdiPainter{images: newImageCache()}
	defer p.images.clear()
	px, ok := p.drawRGBA(ops, 0, 0, 0, 0, w, h)
	if !ok {
		return nil
	}
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, v := range px {
		m.Pix[i] = uint8(math.Round(float64(v) * 255))
	}
	return m
}
