// Package raster paints a page into an image with the Go fonts. It is used
// to test the engine and to render pages to PNG without Windows.
package raster

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/engine"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

var (
	parseOnce sync.Once
	faces     map[string]*opentype.Font
)

func loadFonts() {
	faces = map[string]*opentype.Font{}
	for name, data := range map[string][]byte{
		"regular": goregular.TTF, "bold": gobold.TTF, "italic": goitalic.TTF,
		"bolditalic": gobolditalic.TTF, "mono": gomono.TTF, "monobold": gomonobold.TTF,
	} {
		f, err := opentype.Parse(data)
		if err != nil {
			panic(err)
		}
		faces[name] = f
	}
}

// Fonts is a FontSource with the Go fonts.
type Fonts struct {
	mu    sync.Mutex
	cache map[string]*Font
}

// Font is a face of the Go fonts at a size.
type Font struct {
	face             font.Face
	asc, desc, lineH float64
	widths           map[string]float64
}

// Ascent implements engine.Font.
func (f *Font) Ascent() float64 { return f.asc }

// Descent implements engine.Font.
func (f *Font) Descent() float64 { return f.desc }

// LineHeight implements engine.Font.
func (f *Font) LineHeight() float64 { return f.lineH }

// Width implements engine.Font.
func (f *Font) Width(s string) float64 {
	if w, ok := f.widths[s]; ok {
		return w
	}
	w := float64(font.MeasureString(f.face, s)) / 64
	if len(f.widths) < 100000 {
		f.widths[s] = w
	}
	return w
}

// Font implements engine.FontSource.
func (fs *Fonts) Font(d engine.FontDesc) engine.Font {
	parseOnce.Do(loadFonts)
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if fs.cache == nil {
		fs.cache = map[string]*Font{}
	}
	mono := false
	for _, fam := range d.Family {
		lf := strings.ToLower(fam)
		if lf == "monospace" || strings.Contains(lf, "mono") || strings.Contains(lf, "courier") || strings.Contains(lf, "consolas") {
			mono = true
			break
		}
		if lf == "serif" || lf == "sans-serif" || strings.Contains(lf, "arial") || strings.Contains(lf, "helvetica") || strings.Contains(lf, "times") {
			break
		}
	}
	name := "regular"
	bold := d.Weight >= 600
	switch {
	case mono && bold:
		name = "monobold"
	case mono:
		name = "mono"
	case bold && d.Italic:
		name = "bolditalic"
	case bold:
		name = "bold"
	case d.Italic:
		name = "italic"
	}
	size := math.Max(1, d.Size)
	key := name + "/" + strconv.FormatFloat(size, 'f', -1, 64)
	if f, ok := fs.cache[key]; ok {
		return f
	}
	face, err := opentype.NewFace(faces[name], &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	m := face.Metrics()
	f := &Font{
		face: face, asc: float64(m.Ascent) / 64, desc: float64(m.Descent) / 64,
		lineH: float64(m.Height) / 64, widths: map[string]float64{},
	}
	fs.cache[key] = f
	return f
}

func rgba(c css.Color) color.NRGBA { return color.NRGBA{c.R, c.G, c.B, c.A} }

// Paint draws a page into a new image of w x h pixels, scrolled to sy.
func Paint(p *engine.Page, w, h int, sy float64) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(rgba(p.Background)), image.Point{}, draw.Src)
	paintOps(dst, p.Ops, 0, sy)
	return dst
}

func paintOps(dst *image.RGBA, ops []engine.Op, sx0, sy0 float64) {
	var sx, sy float64
	clips := []image.Rectangle{dst.Bounds()}
	cur := func() *image.RGBA {
		return dst.SubImage(clips[len(clips)-1]).(*image.RGBA)
	}
	toRect := func(r engine.Rect) image.Rectangle {
		return image.Rect(int(math.Floor(r.X-sx)), int(math.Floor(r.Y-sy)), int(math.Ceil(r.X+r.W-sx)), int(math.Ceil(r.Y+r.H-sy)))
	}
	for _, op := range ops {
		sx, sy = sx0, sy0
		if op.Fixed {
			sx, sy = 0, 0
		}
		switch op.Kind {
		case engine.OpClip:
			clips = append(clips, toRect(op.R).Intersect(clips[len(clips)-1]))
		case engine.OpUnclip:
			if len(clips) > 1 {
				clips = clips[:len(clips)-1]
			}
		case engine.OpFill:
			if op.Radius > 0 {
				path(cur(), roundRect(op.R, op.Radius, sx, sy), nil, rgba(op.Color), false)
				continue
			}
			r := image.Rect(int(math.Round(op.R.X-sx)), int(math.Round(op.R.Y-sy)), int(math.Round(op.R.X+op.R.W-sx)), int(math.Round(op.R.Y+op.R.H-sy)))
			draw.Draw(cur(), r, image.NewUniform(rgba(op.Color)), image.Point{}, draw.Over)
		case engine.OpPoly:
			var pts [][2]float64
			for _, p := range op.Pts {
				pts = append(pts, [2]float64{p.X - sx, p.Y - sy})
			}
			// Aliased, like GDI's Polygon: the sides of a border then meet
			// without a seam that lets the background show through.
			path(cur(), pts, nil, rgba(op.Color), true)
		case engine.OpEllipse:
			outer := ellipse(op.R, sx, sy)
			var inner [][2]float64
			if op.Width > 0 {
				in := engine.Rect{X: op.R.X + op.Width, Y: op.R.Y + op.Width, W: op.R.W - 2*op.Width, H: op.R.H - 2*op.Width}
				if in.W > 0 && in.H > 0 {
					inner = ellipse(in, sx, sy)
				}
			}
			path(cur(), outer, inner, rgba(op.Color), false)
		case engine.OpStroke:
			outer := roundRect(op.R, op.Radius, sx, sy)
			in := engine.Rect{X: op.R.X + op.Width, Y: op.R.Y + op.Width, W: op.R.W - 2*op.Width, H: op.R.H - 2*op.Width}
			var inner [][2]float64
			if in.W > 0 && in.H > 0 {
				inner = roundRect(in, math.Max(0, op.Radius-op.Width), sx, sy)
			}
			path(cur(), outer, inner, rgba(op.Color), false)
		case engine.OpText:
			f, ok := op.Font.(*Font)
			if !ok {
				continue
			}
			d := font.Drawer{Dst: cur(), Src: image.NewUniform(rgba(op.Color)), Face: f.face,
				Dot: fixed.Point26_6{X: fixed.Int26_6((op.X - sx) * 64), Y: fixed.Int26_6(math.Round(op.Y-sy) * 64)}}
			if op.Spacing != 0 {
				for _, r := range op.Text {
					d.DrawString(string(r))
					d.Dot.X += fixed.Int26_6(op.Spacing * 64)
				}
			} else {
				d.DrawString(op.Text)
			}
		case engine.OpImage:
			r := toRect(op.R)
			if r.Empty() || !r.Overlaps(clips[len(clips)-1]) {
				continue
			}
			xdraw.ApproxBiLinear.Scale(cur(), r, op.Img, op.Img.Bounds(), xdraw.Over, nil)
		}
	}
}

// path fills a polygon, with an optional hole; aliased sets each pixel
// that is at least half covered.
func path(dst *image.RGBA, pts, hole [][2]float64, c color.NRGBA, aliased bool) {
	b := dst.Bounds()
	if len(pts) < 3 || b.Empty() {
		return
	}
	minX, minY, maxX, maxY := pts[0][0], pts[0][1], pts[0][0], pts[0][1]
	for _, p := range pts {
		minX, maxX = math.Min(minX, p[0]), math.Max(maxX, p[0])
		minY, maxY = math.Min(minY, p[1]), math.Max(maxY, p[1])
	}
	r := image.Rect(int(math.Floor(minX)), int(math.Floor(minY)), int(math.Ceil(maxX)), int(math.Ceil(maxY))).Intersect(b)
	if r.Empty() {
		return
	}
	ox, oy := float64(int(math.Floor(minX))), float64(int(math.Floor(minY)))
	w, h := int(math.Ceil(maxX))-int(math.Floor(minX)), int(math.Ceil(maxY))-int(math.Floor(minY))
	if w <= 0 || h <= 0 || w > 20000 || h > 50000 {
		return
	}
	z := vector.NewRasterizer(w, h)
	add := func(ps [][2]float64, reverse bool) {
		if reverse {
			rev := make([][2]float64, len(ps))
			for i := range ps {
				rev[i] = ps[len(ps)-1-i]
			}
			ps = rev
		}
		z.MoveTo(float32(ps[0][0]-ox), float32(ps[0][1]-oy))
		for _, p := range ps[1:] {
			z.LineTo(float32(p[0]-ox), float32(p[1]-oy))
		}
		z.ClosePath()
	}
	add(pts, false)
	if len(hole) >= 3 {
		// Same direction as the outer path: the even-odd effect comes
		// from drawing the hole reversed under the non-zero rule.
		add(hole, true)
	}
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	z.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	if aliased {
		for i, v := range mask.Pix {
			if v >= 128 {
				mask.Pix[i] = 255
			} else {
				mask.Pix[i] = 0
			}
		}
	}
	draw.DrawMask(dst, r, image.NewUniform(c), image.Point{}, mask, image.Pt(r.Min.X-int(ox), r.Min.Y-int(oy)), draw.Over)
}

func ellipse(r engine.Rect, sx, sy float64) [][2]float64 {
	cx, cy := r.X+r.W/2-sx, r.Y+r.H/2-sy
	n := 32
	pts := make([][2]float64, n)
	for i := range n {
		a := 2 * math.Pi * float64(i) / float64(n)
		pts[i] = [2]float64{cx + math.Cos(a)*r.W/2, cy + math.Sin(a)*r.H/2}
	}
	return pts
}

func roundRect(r engine.Rect, rad, sx, sy float64) [][2]float64 {
	x0, y0, x1, y1 := r.X-sx, r.Y-sy, r.X+r.W-sx, r.Y+r.H-sy
	rad = math.Min(rad, math.Min(r.W, r.H)/2)
	if rad <= 0 {
		return [][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
	}
	var pts [][2]float64
	corner := func(cx, cy, start float64) {
		for i := 0; i <= 6; i++ {
			a := start + float64(i)*math.Pi/2/6
			pts = append(pts, [2]float64{cx + math.Cos(a)*rad, cy + math.Sin(a)*rad})
		}
	}
	corner(x1-rad, y0+rad, -math.Pi/2)
	corner(x1-rad, y1-rad, 0)
	corner(x0+rad, y1-rad, math.Pi/2)
	corner(x0+rad, y0+rad, math.Pi)
	return pts
}
