package engine

import (
	"image"
	"math/rand"
	"testing"

	"github.com/maussoft/web4win/internal/css"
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

// TestShadowSliced compares the shadows drawn with their straight parts
// repeated with those drawn pixel by pixel.
func TestShadowSliced(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	q := func(n int) float64 { return float64(r.Intn(n*4)) / 4 } // quarter pixels
	radii := func(n int) Radii {
		var rad Radii
		if r.Intn(3) > 0 {
			for i := range rad {
				rad[i] = [2]float64{q(n), q(n)}
			}
		}
		return rad
	}
	differ, total := 0, 0
	for i := range 400 {
		w, h := 20+r.Intn(300), 20+r.Intn(300)
		x, y := q(40)-10, q(40)-10
		k := shadowKey{
			w: w, h: h, blur: q(12), invert: r.Intn(2) == 0, clipOut: r.Intn(2) == 0, c: css.Color{R: 200, G: 30, B: 90, A: uint8(40 + r.Intn(216))},
			shape: Rect{x, y, float64(w) - q(30), float64(h) - q(30)}, srad: radii(20),
			clip: Rect{q(10), q(10), float64(w) - q(30), float64(h) - q(30)}, crad: radii(20),
		}
		if k.shape.W <= 0 || k.shape.H <= 0 || k.clip.W <= 0 || k.clip.H <= 0 {
			continue
		}
		got := shadowSliced(k)
		want := shadowDraw(image.Rect(0, 0, k.w, k.h), k.shape, k.srad, nil, k.blur, k.invert, k.clip, k.crad, nil, k.clipOut, k.c)
		if (got == nil) != (want == nil) {
			t.Fatalf("%d: %+v: drawn %v, want %v", i, k, got != nil, want != nil)
		}
		if got == nil {
			continue
		}
		total += len(want.Pix)
		for n := range want.Pix {
			if d := int(got.Pix[n]) - int(want.Pix[n]); d < -1 || d > 1 {
				t.Fatalf("%d: %+v: at %d,%d %d, want %d", i, k, n%want.Stride/4, n/want.Stride, got.Pix[n], want.Pix[n])
			} else if d != 0 {
				differ++
			}
		}
	}
	if differ*500 > total {
		t.Errorf("%d of %d values differ by one", differ, total)
	}
}

// BenchmarkShadow measures the shadow of a box of most of a screen.
func BenchmarkShadow(b *testing.B) {
	rad := Radii{{8, 8}, {8, 8}, {8, 8}, {8, 8}}
	k := shadowKey{w: 1060, h: 860, blur: 40, clipOut: true, c: css.Color{A: 128},
		shape: Rect{60, 60, 940, 740}, clip: Rect{60, 50, 940, 740}, srad: rad, crad: rad}
	b.Run("whole", func(b *testing.B) {
		for b.Loop() {
			shadowDraw(image.Rect(0, 0, k.w, k.h), k.shape, k.srad, nil, k.blur, k.invert, k.clip, k.crad, nil, k.clipOut, k.c)
		}
	})
	b.Run("sliced", func(b *testing.B) {
		for b.Loop() {
			shadowSliced(k)
		}
	})
}
