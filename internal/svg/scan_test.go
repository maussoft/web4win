package svg

import (
	"image"
	"image/color"
	"math/rand"
	"testing"

	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// The scanner draws what golang.org/x/image/vector draws, also what
// reaches out of the image, at the sizes of both kinds of math of it.
func TestScanner(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	for _, w := range []int{100, vectorFixed + 100} {
		const h = 90
		for range 200 {
			img, want := image.NewRGBA(image.Rect(0, 0, w, h)), image.NewRGBA(image.Rect(0, 0, w, h))
			s := newScanner(w, h, img)
			z := vector.NewRasterizer(w, h)
			c := color.RGBA{200, 100, 0, 220}
			s.SetColor(c)
			ox, oy, size := rnd.Intn(w*64), rnd.Intn(h*64), 1+rnd.Intn(80*64)
			pt := func() fixed.Point26_6 {
				return fixed.Point26_6{X: fixed.Int26_6(ox + rnd.Intn(2*size) - size), Y: fixed.Int26_6(oy + rnd.Intn(2*size) - size)}
			}
			for range 2 {
				p := pt()
				s.Start(p)
				z.MoveTo(float32(p.X)/64, float32(p.Y)/64)
				for range 4 {
					q := pt()
					s.Line(q)
					z.LineTo(float32(q.X)/64, float32(q.Y)/64)
				}
				s.Line(p)
				z.ClosePath()
			}
			s.Draw()
			z.Draw(want, want.Rect, image.NewUniform(c), image.Point{})
			for i, v := range want.Pix {
				// Floating point math adds up in another order.
				if d := int(v) - int(img.Pix[i]); d < -1 || d > 1 || d != 0 && w <= vectorFixed {
					t.Fatalf("width %d: %d, %d is %v, want %v", w, i/4%w, i/4/w, img.Pix[i/4*4:i/4*4+4], want.Pix[i/4*4:i/4*4+4])
				}
			}
		}
	}
}
