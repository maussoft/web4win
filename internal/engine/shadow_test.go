package engine

import (
	"image"
	"math/rand"
	"testing"

	"github.com/maussoft/web4win/internal/css"
)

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

// TestCoverageRows compares the coverage of boxes with round corners, of
// which only one row between the corners is drawn, with that of the whole.
func TestCoverageRows(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for range 300 {
		box := Rect{r.Float64()*40 - 20, r.Float64()*40 - 20, 20 + r.Float64()*300, 60 + r.Float64()*300}
		b := image.Rect(r.Intn(10)-10, r.Intn(10)-10, 50+r.Intn(400), 50+r.Intn(400))
		var rad Radii
		for i := range rad {
			rad[i] = [2]float64{r.Float64() * 10, r.Float64() * 30}
		}
		got, want := coverage(b, box, rad, nil), coverageRound(b, box, rad)
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%v %v in %v: at %d,%d %v, want %v", box, rad, b, i%b.Dx(), i/b.Dx(), got[i], want[i])
			}
		}
	}
}
