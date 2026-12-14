package svg

import (
	"image"
	"image/color"
	"math/rand"
	"testing"

	"golang.org/x/image/vector"
)

// The scanner draws what golang.org/x/image/vector draws, also what
// reaches out of the image.
func TestScanner(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	for _, w := range []int{520, 700} {
		const h = 90
		for range 200 {
			img, want := image.NewRGBA(image.Rect(0, 0, w, h)), image.NewRGBA(image.Rect(0, 0, w, h))
			s := newScanner(w, h, img)
			z := vector.NewRasterizer(w, h)
			c := color.RGBA{200, 100, 0, 220}
			s.SetColor(c)
			ox, oy, size := rnd.Intn(w*64), rnd.Intn(h*64), 1+rnd.Intn(80*64)
			pt := func() (float64, float64) {
				return float64(ox+rnd.Intn(2*size)-size) / 64, float64(oy+rnd.Intn(2*size)-size) / 64
			}
			for range 2 {
				x, y := pt()
				s.add(x, y, true)
				z.MoveTo(float32(x), float32(y))
				for range 4 {
					x, y := pt()
					s.add(x, y, false)
					z.LineTo(float32(x), float32(y))
				}
				z.ClosePath()
			}
			s.Draw()
			z.Draw(want, want.Rect, image.NewUniform(c), image.Point{})
			for i, v := range want.Pix {
				// Floating point math adds up in another order.
				if d := int(v) - int(img.Pix[i]); d < -1 || d > 1 {
					t.Fatalf("width %d: %d, %d is %v, want %v", w, i/4%w, i/4/w, img.Pix[i/4*4:i/4*4+4], want.Pix[i/4*4:i/4*4+4])
				}
			}
		}
	}
}
