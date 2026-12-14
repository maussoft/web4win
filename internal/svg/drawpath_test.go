package svg

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"testing"
)

func rendered(t *testing.T, src string, w, h int) *image.RGBA {
	t.Helper()
	img, err := Render(src, w, h, color.RGBA{A: 255})
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func near(a, b color.RGBA, d int) bool {
	diff := func(x, y uint8) bool { return max(x, y)-min(x, y) <= uint8(d) }
	return diff(a.R, b.R) && diff(a.G, b.G) && diff(a.B, b.B) && diff(a.A, b.A)
}

// A gradient in user space moves and scales with the viewBox and the
// transforms of its shape.
func TestUserSpaceGradient(t *testing.T) {
	stops := `<stop offset="0" stop-color="#000"/><stop offset="1" stop-color="#f00"/>`
	for _, src := range []string{
		`<svg viewBox="0 0 10 10"><linearGradient id="g" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="10" y2="0">` + stops + `</linearGradient><rect width="10" height="10" fill="url(#g)"/></svg>`,
		`<svg viewBox="0 0 100 100"><linearGradient id="g" gradientUnits="userSpaceOnUse" x1="-5" y1="0" x2="5" y2="0">` + stops + `</linearGradient><g transform="translate(50 50) scale(10)"><rect x="-5" y="-5" width="10" height="10" fill="url(#g)"/></g></svg>`,
		// What is around the gradient does not move it, also after its use.
		`<svg viewBox="0 0 10 10"><rect width="10" height="10" fill="url(#g)"/><g transform="rotate(90)"><linearGradient id="g" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="1" y2="0" gradientTransform="scale(10)">` + stops + `</linearGradient></g></svg>`,
	} {
		img := rendered(t, src, 100, 100)
		for _, x := range []int{10, 50, 90} {
			want := color.RGBA{R: uint8(255 * (float64(x) + 0.5) / 100), A: 255}
			if c := img.RGBAAt(x, 50); !near(c, want, 3) {
				t.Errorf("%s: at %d %v, want %v", src, x, c, want)
			}
		}
	}
}

// The edges of a shape do not depend on the size of the user unit.
func TestFineShapes(t *testing.T) {
	a := rendered(t, `<svg viewBox="0 0.1 2.5 2.5"><path d="M0.3123 0.2234L2.0123 0.2234 1.7 0.4134 0.6 0.4134Z"/></svg>`, 250, 250)
	b := rendered(t, `<svg viewBox="0 10 250 250"><path d="M31.23 22.34L201.23 22.34 170 41.34 60 41.34Z"/></svg>`, 250, 250)
	for i := range a.Pix {
		if a.Pix[i] != b.Pix[i] {
			t.Fatalf("%d, %d is %d and %d", i/4%250, i/1000, a.Pix[i], b.Pix[i])
		}
	}
	// Shapes too large for the largest size are drawn still, and those out
	// of reach of all of them do not wrap around.
	for _, src := range []string{
		`<svg viewBox="0 0 1e5 1e5"><rect width="50000" height="1e5"/></svg>`,
		`<svg viewBox="0 0 1e7 1e7"><rect width="5000000" height="1e7"/></svg>`,
		`<svg viewBox="0 0 10 10"><path d="M0 0H5V10H0Z"/></svg>`,
	} {
		img := rendered(t, src, 10, 10)
		if l, r := img.RGBAAt(4, 5).A, img.RGBAAt(5, 5).A; l != 255 || r != 0 {
			t.Errorf("%s: alpha %d and %d", src, l, r)
		}
	}
}

func TestStroke(t *testing.T) {
	for _, c := range []struct {
		src  string
		x, y int
		a    uint8
	}{
		// The outer corner of a mitred, bevelled and limited join.
		{`<path d="M10 80V10H80" stroke-width="10"/>`, 5, 5, 255},
		{`<path d="M10 80V10H80" stroke-width="10" stroke-linejoin="bevel"/>`, 5, 5, 0},
		{`<path d="M10 80V10H80" stroke-width="10" stroke-linejoin="round"/>`, 5, 5, 0},
		{`<path d="M10 80V10H80" stroke-width="10" stroke-miterlimit="1"/>`, 5, 5, 0},
		// The caps.
		{`<path d="M20 50H80" stroke-width="20"/>`, 18, 50, 0},
		{`<path d="M20 50H80" stroke-width="20" stroke-linecap="square"/>`, 11, 41, 255},
		{`<path d="M20 50H80" stroke-width="20" stroke-linecap="round"/>`, 11, 50, 255},
		{`<path d="M20 50H80" stroke-width="20" stroke-linecap="round"/>`, 11, 41, 0},
		// Dashes, with an offset.
		{`<path d="M0 50H100" stroke-width="10" stroke-dasharray="10 20"/>`, 35, 50, 255},
		{`<path d="M0 50H100" stroke-width="10" stroke-dasharray="10 20"/>`, 45, 50, 0},
		{`<path d="M0 50H100" stroke-width="10" stroke-dasharray="10 20" stroke-dashoffset="10"/>`, 25, 50, 255},
		// Wider where the user space is stretched.
		{`<path d="M50 0V100" stroke-width="10" transform="translate(-100) scale(3 1)"/>`, 37, 50, 255},
		{`<path d="M0 50H30" stroke-width="10" transform="scale(3 1)"/>`, 37, 40, 0},
		// The hole of a closed stroke.
		{`<rect x="20" y="20" width="60" height="60" stroke-width="10"/>`, 50, 50, 0},
	} {
		img := rendered(t, `<svg viewBox="0 0 100 100"><g fill="none" stroke="#000">`+c.src+`</g></svg>`, 100, 100)
		if a := img.RGBAAt(c.x, c.y).A; a != c.a {
			t.Errorf("%s: alpha %d at %d, %d, want %d", c.src, a, c.x, c.y, c.a)
		}
	}
}

// The box of a curve does not reach to its control points.
func TestPathBounds(t *testing.T) {
	icon, err := readIcon(`<svg viewBox="0 0 100 100"><path d="M0 50C0 0 100 0 100 50Q150 75 100 100"/></svg>`)
	if err != nil {
		t.Fatal(err)
	}
	b, ok := pathBounds(&icon.SVGPaths[0], pathMatrix(&icon.SVGPaths[0]))
	for i, v := range [4]float64{0, 12.5, 125, 87.5} {
		if !ok || math.Abs(b[i]-v) > 0.01 {
			t.Fatalf("bounds are %v", b)
		}
	}
}

func TestPathReach(t *testing.T) {
	for d, want := range map[string]float64{
		"M1 2L30 4":                   30,
		"m10 10l10 -50h5":             40,
		"M0 0C5 5 10 0 10 10S0 0 9 9": 20,
	} {
		if r := pathReach(d); r < want {
			t.Errorf("%s reaches %v, want at least %v", d, r, want)
		}
	}
}

// A non-scaling stroke is as wide in a mask as without one, also where a CSS
// pixel is more than one pixel.
func TestNonScalingStrokeInMask(t *testing.T) {
	line := `<path d="M0 25H50" stroke="#fff" stroke-width="10" stroke-miterlimit="` + numFor(4) + `"/>`
	src := `<svg width="100" height="100"><mask id="m" maskUnits="userSpaceOnUse" x="0" y="0" width="100" height="100"><g transform="scale(2)">` + line + `</g></mask><rect width="100" height="100" mask="url(#m)"/></svg>`
	img, err := render(src, 200, 200, 2, color.RGBA{A: 255}, false)
	if err != nil {
		t.Fatal(err)
	}
	for y, want := range map[int]uint8{88: 0, 92: 255, 108: 255, 112: 0} {
		if a := img.RGBAAt(100, y).A; a != want {
			t.Errorf("alpha %d at %d, want %d", a, y, want)
		}
	}
}

func numFor(miter float64) string {
	return strconv.FormatFloat(NonScalingBase+miter*1000, 'f', -1, 64)
}

func TestScaleShape(t *testing.T) {
	for in, want := range map[string]string{
		`<circle cx="0.25" cy=".5" r="0.25px"/>`:           `<circle cx="25" cy="50" r="25"/>`,
		`<path d="M0 0L1,1A.5 .5 30 0 1 1 0z"/>`:           `<path d="M0 0 L100 100 A50 50 30 0 1 100 0 z"/>`,
		`<polygon fill="red" points="0,0 1,0 1,1" x="1"/>`: `<polygon fill="red" points="0 0 100 0 100 100" x="100"/>`,
	} {
		if got, ok := scaleShape(in, 100); !ok || got != want {
			t.Errorf("%s is %s, %v, want %s", in, got, ok, want)
		}
	}
	if _, ok := scaleShape(`<rect width="50%"/>`, 100); ok {
		t.Error("a percentage is scaled")
	}
}
