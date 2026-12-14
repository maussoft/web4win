package engine

import (
	"image"
	"math/rand"
	"testing"
)

// TestShadowShared tells whether boxes of one size share the image of
// their shadow.
func TestShadowShared(t *testing.T) {
	p := render(t, reset+`<style>div{width:100px;height:50px;margin:20px;box-shadow:0 2px 4px #000}</style><div></div><div></div>`)
	var imgs []image.Image
	for _, o := range p.Ops {
		if o.Kind == OpImage {
			imgs = append(imgs, o.Img)
		}
	}
	if len(imgs) != 2 || imgs[0] != imgs[1] {
		t.Errorf("%d shadows, want 2 with the same image", len(imgs))
	}
}

// TestBlurRows compares the blur of the rows and columns with that of each
// value on its own.
func TestBlurRows(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for range 200 {
		w, h, n := 1+r.Intn(30), 1+r.Intn(30), 1+r.Intn(12)
		src := make([]float32, w*h)
		for y := range h {
			for x := range w {
				// Whole numbers, which sum without rounding, with rows
				// that are the same.
				src[y*w+x] = float32((x*7 + y/4*5) % 11)
			}
		}
		rows, columns := make([]float32, w*h), make([]float32, w*h)
		blurRows(src, rows, w, h, n)
		blurColumns(src, columns, w, h, n)
		inv := 1 / float32(2*n+1)
		for y := range h {
			for x := range w {
				var a, b float32
				for d := -n; d <= n; d++ {
					if x+d >= 0 && x+d < w {
						a += src[y*w+x+d]
					}
					if y+d >= 0 && y+d < h {
						b += src[(y+d)*w+x]
					}
				}
				if rows[y*w+x] != a*inv || columns[y*w+x] != b*inv {
					t.Fatalf("%dx%d by %d at %d,%d: %v and %v, want %v and %v", w, h, n, x, y, rows[y*w+x], columns[y*w+x], a*inv, b*inv)
				}
			}
		}
	}
}
