package raster

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand"
	"testing"

	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/vector"
)

const screenPage = `<!doctype html><body style="margin:0;background:#eef">
<style>p{width:500px;border:1px solid #888;border-radius:9px;background:#fffc;padding:20px;margin:10.5px}</style>
<div style="height:90px;background:linear-gradient(red,blue)"></div>
<p>The first text <a href=x>with a link</a></p><p style="opacity:.5">Faded text</p>
<p style="overflow:hidden;height:30px">Cut off<br>text<br>that is long</p><p style="border:5px dashed green">Dashed</p>
<p>More</p><p>More</p><p>More</p><p>More</p><p>The end</p>`

// TestCanvas checks that scrolling a canvas, which draws only the part
// that came into view, gives the image of drawing it all.
func TestCanvas(t *testing.T) {
	p := engine.ParseString(screenPage, "about:blank").Render(&Fonts{}, 600, 300, 1)
	if !movesWhole(p.Ops) {
		t.Fatal("the page is always drawn whole")
	}
	var c Canvas
	for _, sy := range []float64{0, 1, 37, 150, 149, 20, 400, 0} {
		got := c.Draw(p, 600, 300, 0, sy)
		if want := Paint(p, 600, 300, sy); !bytes.Equal(got.Pix, want.Pix) {
			t.Errorf("scrolled to %v it is not the same", sy)
		}
	}
	if got := c.Draw(p, 600, 300, 40, 10); bytes.Equal(got.Pix, Paint(p, 600, 300, 10).Pix) {
		t.Error("scrolling sideways changes nothing")
	}
	fixed := engine.ParseString(`<!doctype html><div style="position:fixed">x</div>`, "about:blank").Render(&Fonts{}, 600, 300, 1)
	if movesWhole(fixed.Ops) {
		t.Error("a fixed box would scroll")
	}
}

// slowPath fills shapes by rasterizing every row, for comparison.
func slowPath(dst draw.Image, pts, hole [][2]float64, c color.NRGBA) {
	b := dst.Bounds()
	var z *vector.Rasterizer = engine.NewRasterizer(b.Dx(), b.Dy())
	z.MoveTo(float32(pts[0][0]), float32(pts[0][1]))
	for _, p := range pts[1:] {
		z.LineTo(float32(p[0]), float32(p[1]))
	}
	z.ClosePath()
	for i := len(hole) - 1; i >= 0; i-- {
		if p := hole[i]; i == len(hole)-1 {
			z.MoveTo(float32(p[0]), float32(p[1]))
		} else {
			z.LineTo(float32(p[0]), float32(p[1]))
		}
	}
	z.ClosePath()
	m := image.NewAlpha(b)
	z.Draw(m, b, image.Opaque, image.Point{})
	draw.DrawMask(dst, b, image.NewUniform(c), image.Point{}, m, image.Point{}, draw.Over)
}

// TestPathRows checks the filling of shapes of which many rows are the
// same against rasterizing them all.
func TestPathRows(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	for i := range 300 {
		f := func(a, b float64) float64 { return math.Round((a+rnd.Float64()*(b-a))*8) / 8 }
		r := engine.Rect{X: f(1, 30), Y: f(1, 30), W: f(40, 100), H: f(20, 150)}
		rad, w := f(0, 15), f(1, 6)
		outer := roundRect(r, rad, 0, 0)
		var inner [][2]float64
		if i%2 == 0 {
			inner = roundRect(engine.Rect{X: r.X + w, Y: r.Y + w, W: r.W - 2*w, H: r.H - 2*w}, max(0, rad-w), 0, 0)
		}
		c := color.NRGBA{uint8(i), 90, 200, 255}
		if i%3 == 0 {
			c.A = 130
		}
		a, b := image.NewRGBA(image.Rect(0, 0, 140, 190)), image.NewRGBA(image.Rect(0, 0, 140, 190))
		for _, m := range []*image.RGBA{a, b} {
			draw.Draw(m, m.Rect, image.NewUniform(color.RGBA{250, 240, 100, 255}), image.Point{}, draw.Src)
		}
		path(a, outer, inner, c, false)
		slowPath(b, outer, inner, c)
		for j := range a.Pix {
			if d := int(a.Pix[j]) - int(b.Pix[j]); d < -1 || d > 1 {
				t.Fatalf("%v radius %v width %v: at %d,%d %d is %d", r, rad, w, j%a.Stride/4, j/a.Stride, a.Pix[j], b.Pix[j])
			}
		}
	}
}

func testSystem() *SystemFonts {
	s := &SystemFonts{}
	s.addData("Noto Sans", 400, false, goregular.TTF)
	s.addData("Noto Sans", 700, false, gobold.TTF)
	s.addData("DejaVu Sans Mono", 400, false, gomono.TTF)
	s.addData("Liberation Sans", 400, false, goregular.TTF)
	return s
}

func TestSystemFonts(t *testing.T) {
	s := testSystem()
	for _, tc := range []struct {
		family        string
		weight        int
		want          string
		wantWeight    int
		bold, generic bool
	}{
		{"sans-serif", 400, "notosans", 400, false, true},
		{"sans-serif", 700, "notosans", 700, false, true},
		{"Monospace", 700, "dejavusansmono", 400, true, true},
		{"Noto Sans", 400, "notosans", 400, false, false},
		{"Arial", 400, "liberationsans", 400, false, false},
		{"Segoe UI", 400, "", 0, false, false},
	} {
		f, bold, _, generic := s.find(tc.family, engine.FontDesc{Weight: tc.weight})
		if f == nil {
			if tc.want != "" {
				t.Errorf("%s: no font", tc.family)
			}
			continue
		}
		if f.family != tc.want || f.weight != tc.wantWeight || bold != tc.bold || generic != tc.generic {
			t.Errorf("%s %d gives %s %d, bold %v, generic %v", tc.family, tc.weight, f.family, f.weight, bold, generic)
		}
	}
	fs := &Fonts{System: s}
	if !fs.HasLocal("Noto Sans") || fs.HasLocal("Segoe UI") || fs.HasLocal("serif") {
		t.Error("local() finds the wrong fonts")
	}
	// The width of a text is that of its parts, at fractions of a pixel.
	f := fs.Font(engine.FontDesc{Family: []string{"Segoe UI", "sans-serif"}, Size: 13.3, Weight: 400})
	a, b := f.Width("iiiii "), f.Width("lllll")
	if w := f.Width("iiiii lllll"); w != a+b || w == math.Round(w) && a == math.Round(a) {
		t.Errorf("the widths are %v and %v, together %v", a, b, w)
	}
}

func TestFallbackRank(t *testing.T) {
	better := func(r rune, lang string, mono bool, a, b string) {
		t.Helper()
		if x, y := fallbackRank(a, r, cjkRegion(lang), mono, false), fallbackRank(b, r, cjkRegion(lang), mono, false); x >= y {
			t.Errorf("%q in %q: %s (%d) is not before %s (%d)", r, lang, a, x, b, y)
		}
	}
	better('漢', "ja", false, "notosanscjkjp", "notosanscjksc")
	better('漢', "zh-TW", false, "notosanscjktc", "notosanscjkjp")
	better('漢', "", false, "notosanscjksc", "notoserifcjksc")
	better('漢', "", true, "notosansmonocjksc", "notosanscjksc")
	better('😀', "", false, "notocoloremoji", "notosanssymbols")
	better('→', "", false, "notosansmath", "notocoloremoji")
}

// TestTone checks that text on the screen gets more ink than its plain
// coverage, light text more than dark, and text of the tests none.
func TestTone(t *testing.T) {
	ink := func(fs *Fonts, fg, bg string) float64 {
		src := `<body style="margin:0;background:` + bg + `"><p style="margin:0;font:16px sans-serif;color:` + fg + `">The quick brown fox jumps over it`
		m := Paint(engine.ParseString(src, "about:blank").Render(fs, 300, 40, 1), 300, 40, 0)
		sum := 0.0
		back := float64(m.RGBAAt(299, 39).R)
		for i := 0; i < len(m.Pix); i += 4 {
			sum += math.Abs(float64(m.Pix[i]) - back)
		}
		return sum
	}
	screen, plain := &Fonts{System: testSystem()}, &Fonts{}
	black, white := ink(screen, "#000", "#fff"), ink(screen, "#fff", "#000")
	if white < 1.05*black {
		t.Errorf("white text has %v ink, black text %v", white, black)
	}
	if b, w := ink(plain, "#000", "#fff"), ink(plain, "#fff", "#000"); math.Abs(b-w) > 0.01*b {
		t.Errorf("in the tests white text has %v ink, black text %v", w, b)
	}
}
