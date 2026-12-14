//go:build windows

package ui

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"golang.org/x/image/font/gofont/gomonobold"
)

// paintPage lays out and paints the page src with GDI on white, w by h
// pixels. With WEB4WIN_SHOTS set to a directory it is also saved there.
func paintPage(t testing.TB, fonts *gdiFonts, src string, w, h int) *image.RGBA {
	t.Helper()
	page := engine.ParseString(src, "https://example.com/").Render(fonts, float64(w), float64(h), 1)
	m := paintOps(t, page.Ops, w, h)
	if dir := os.Getenv("WEB4WIN_SHOTS"); dir != "" {
		f, err := os.Create(filepath.Join(dir, filepath.Base(t.Name())+".png"))
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, m)
		f.Close()
	}
	return m
}

// paintOps paints ops with GDI on white, w by h pixels.
func paintOps(t testing.TB, ops []engine.Op, w, h int) *image.RGBA {
	t.Helper()
	d, buf := newDIB(w, h)
	if d == nil {
		t.Fatal("no bitmap")
	}
	defer d.free()
	for i := range buf {
		buf[i] = 255
	}
	p := &gdiPainter{hdc: d.dc, images: newImageCache()}
	p.paint(ops, 0, 0)
	p.free()
	p.images.clear()
	procGdiFlush.Call()
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(buf); i += 4 {
		m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = buf[i+2], buf[i+1], buf[i], 255
	}
	return m
}

// ink returns the bounds of the dark pixels of m in r.
func ink(m *image.RGBA, r image.Rectangle) image.Rectangle {
	var out image.Rectangle
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if color.GrayModel.Convert(m.At(x, y)).(color.Gray).Y < 128 {
				out = out.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return out
}

// near tells that the sides of a and b are at most d apart.
func near(a, b image.Rectangle, d int) bool {
	for _, v := range []int{a.Min.X - b.Min.X, a.Min.Y - b.Min.Y, a.Max.X - b.Max.X, a.Max.Y - b.Max.Y} {
		if v > d || v < -d {
			return false
		}
	}
	return true
}

// TestSVGText checks that SVG text is painted where HTML text with the
// same baseline is, in the same shapes.
func TestSVGText(t *testing.T) {
	fonts := newGDIFonts()
	for _, c := range []struct{ name, text, style string }{
		{"latin", "Hamburg (gjpq)", "font:40px sans-serif"},
		{"serif", "Hamburg fi", "font:italic bold 40px serif"},
		{"hebrew", "שלום עולם", "font:40px sans-serif"},
		{"arabic", "السلام عليكم", "font:40px sans-serif"},
		{"mixed", "abc שלום def", "font:40px sans-serif"},
		{"shaped", "السلام عليكم", "font:40px DejaVu Sans"}, // where it is installed
		{"linked", "a 漢字 Ω ก", "font:40px sans-serif"},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := `<!DOCTYPE html><style>body{margin:0}div,text{` + c.style + `;white-space:nowrap}
div{position:absolute;left:20px;top:0;line-height:100px}svg{position:absolute;left:0;top:100px}</style>
<div>` + c.text + `</div><svg width=600 height=100><text x=20 y=65>` + c.text + `</text></svg>`
			m := paintPage(t, fonts, src, 600, 200)
			base := 0.0
			for _, op := range engine.ParseString(src, "").Render(fonts, 600, 200, 1).Ops {
				if op.Kind == engine.OpText {
					base = op.Y
				}
			}
			html := ink(m, image.Rect(0, 0, 600, 100))
			svg := ink(m, image.Rect(0, 100, 600, 200))
			want := html.Add(image.Pt(0, 165-int(base)))
			// The HTML text has advances of whole pixels.
			if d := 3; html.Empty() || !near(svg, want, d) {
				t.Errorf("SVG text in %v, want %v", svg, want)
			}
		})
	}
}

// TestSVGTextPlace checks the places of SVG text that depend on its width:
// anchored, after other text and in a scaled viewBox.
func TestSVGTextPlace(t *testing.T) {
	m := paintPage(t, newGDIFonts(), `<!DOCTYPE html><style>body{margin:0}svg{display:block}</style>
<svg width=400 height=200 viewBox="0 0 200 100" font-family="sans-serif" font-size="20">
<text x="200" y="20" text-anchor="end">HHH</text>
<text x="100" y="50" text-anchor="middle">HHH</text>
<text x="0" y="80">HH<tspan font-size="10">H</tspan><tspan font-weight="bold">H</tspan></text></svg>`, 400, 200)
	h := 20 * 2 * 0.72 // the height of an H
	for _, c := range []struct {
		name           string
		y              int
		x0, x1, margin int
	}{{"end", 40, 313, 400, 8}, {"middle", 100, 157, 243, 8}, {"start", 160, 0, 101, 8}} {
		r := ink(m, image.Rect(0, c.y-38, 400, c.y+20))
		if want := image.Rect(c.x0, c.y-int(h), c.x1, c.y); !near(r, want, c.margin) {
			t.Errorf("%s: text in %v, want about %v", c.name, r, want)
		}
		if r.Max.Y < c.y-1 || r.Max.Y > c.y+1 {
			t.Errorf("%s: the baseline is at %d, want %d", c.name, r.Max.Y, c.y)
		}
	}
}

// TestOutlineWebFont checks that the outlines are those of a web font, at
// the size that the layout asks for.
func TestOutlineWebFont(t *testing.T) {
	fonts := newGDIFonts()
	w := &engine.WebFont{Data: gomonobold.TTF, Ascent: -1, Descent: -1, LineGap: -1}
	f := fonts.Font(engine.FontDesc{Family: []string{"x", "serif"}, Size: 500, Weight: 400, Web: [][]*engine.WebFont{{w}, nil}})
	o, ok := f.(engine.Outliner)
	if !ok {
		t.Fatal("no outlines")
	}
	// Go Mono has advances of 1229/2048 em.
	_, i := o.Outline("iiii", 0, 0, 0.1)
	d, m := o.Outline("MMMM", 0, 0, 0.1)
	if want := 4 * 50 * 1229 / 2048.0; math.Abs(i-want) > 0.01 || math.Abs(m-want) > 0.01 {
		t.Errorf("the advances are %v and %v, want %v", i, m, want)
	}
	if !strings.HasPrefix(d, "M") || !strings.HasSuffix(d, "Z") || strings.Count(d, "M") != 4 {
		t.Errorf("the outlines are %.200q", d)
	}
	if d1, _ := o.Outline("M", 7, 9, 0.1); !strings.HasPrefix(d1, "M") {
		t.Errorf("the outline is %.200q", d1)
	} else if d0, _ := o.Outline("M", 0, 0, 0.1); d0 == d1 {
		t.Error("the outline does not move")
	}
	if d, a := o.Outline("", 0, 0, 1); d != "" || a != 0 {
		t.Errorf("no text has the outline %q and advance %v", d, a)
	}
}

// TestSVGImageText checks that the text of an SVG image shows.
func TestSVGImageText(t *testing.T) {
	data := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="50"><text x="10" y="40" font-family="sans-serif" font-size="30">HH</text></svg>`)
	img, err := fetch.DecodeImage(data)
	if err != nil {
		t.Fatal(err)
	}
	doc := engine.ParseString(`<!DOCTYPE html><style>body{margin:0}img{display:block}</style><img src="a.svg">`, "https://example.com/")
	doc.SetImageData("https://example.com/a.svg", img, data)
	m := paintOps(t, doc.Render(newGDIFonts(), 100, 50, 1).Ops, 100, 50)
	if r, want := ink(m, m.Rect), image.Rect(12, 18, 51, 40); !near(r, want, 3) {
		t.Errorf("text in %v, want about %v", r, want)
	}
}
