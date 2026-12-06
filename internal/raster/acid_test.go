package raster

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/maussoft/web4win/internal/engine"
)

// TestAcid1 renders the CSS1 test known as Acid1 and compares it with the
// reference rendering of the W3C (cut to its viewport). The test asks for
// the elements above the last paragraph to match to the pixel, except for
// the fonts and the form widgets; the paragraph wraps differently with
// other fonts. So the part above it is compared, and allowing for the
// text, most pixels must match.
func TestAcid1(t *testing.T) {
	dir := filepath.Join("..", "engine", "testdata")
	src, err := os.ReadFile(filepath.Join(dir, "acid1.html"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(dir, "acid1-ref.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ref, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	w, h := ref.Bounds().Dx(), ref.Bounds().Dy()
	doc := engine.ParseString(string(src), "http://www.w3.org/Style/CSS/Test/CSS1/current/test5526c.htm")
	page := doc.Render(&Fonts{}, float64(w), float64(h), 1)
	img := Paint(page, w, h, 0)

	// The last paragraph starts at 338 in the reference.
	const top = 336
	same := 0
	diff := image.NewRGBA(image.Rect(0, 0, w, top))
	for y := range top {
		for x := range w {
			r0, g0, b0, _ := ref.At(x, y).RGBA()
			r1, g1, b1, _ := img.At(x, y).RGBA()
			if close16(r0, r1) && close16(g0, g1) && close16(b0, b1) {
				same++
				diff.Set(x, y, img.At(x, y))
			} else {
				diff.Pix[diff.PixOffset(x, y)] = 255
				diff.Pix[diff.PixOffset(x, y)+3] = 255
			}
		}
	}
	ratio := float64(same) / float64(w*top)
	t.Logf("%.2f%% of the pixels match the reference", ratio*100)
	if out := os.Getenv("WEB4WIN_PNG"); out != "" {
		save(t, filepath.Join(out, "acid1.png"), img)
		save(t, filepath.Join(out, "acid1-diff.png"), diff)
	}
	// The text covers a few percent of the image.
	if ratio < 0.97 {
		t.Errorf("only %.2f%% of the pixels match the reference", ratio*100)
	}
}

func close16(a, b uint32) bool {
	d := int(a>>8) - int(b>>8)
	return d > -40 && d < 40
}

func save(t *testing.T, name string, img image.Image) {
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}
