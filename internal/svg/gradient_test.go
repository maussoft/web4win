package svg

import (
	"image/color"
	"testing"
)

// TestGradientTransform draws gradients on shapes that are transformed:
// the colours turn and scale with them.
func TestGradientTransform(t *testing.T) {
	const stops = `<stop offset="0.5" stop-color="#ff0000"/><stop offset="0.5" stop-color="#0000ff"/>`
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	for _, tc := range []struct {
		name, src string
		x, y      int
		want      color.RGBA
		x2, y2    int
		want2     color.RGBA
	}{
		{"turned", `<linearGradient id="g" x2="0%" y2="100%">` + stops + `</linearGradient>
			<rect y="-100" width="100" height="100" fill="url(#g)" transform="rotate(90)"/>`, 10, 50, blue, 90, 50, red},
		{"flipped", `<linearGradient id="g">` + stops + `</linearGradient>
			<rect width="100" height="100" fill="url(#g)" transform="matrix(-1 0 0 1 100 0)"/>`, 10, 50, blue, 90, 50, red},
		{"user space", `<linearGradient id="g" gradientUnits="userSpaceOnUse" x2="50">` + stops + `</linearGradient>
			<rect width="50" height="50" fill="url(#g)" transform="scale(2 2)"/>`, 40, 50, red, 60, 50, blue},
		{"percentages of user space", `<linearGradient id="g" gradientUnits="userSpaceOnUse" x2="40%">` + stops + `</linearGradient>
			<rect width="50" height="50" fill="url(#g)" transform="scale(2 2)"/>`, 36, 50, red, 44, 50, blue},
		{"skewed", `<linearGradient id="g">` + stops + `</linearGradient>
			<rect width="50" height="100" fill="url(#g)" transform="matrix(1 0 0.5 1 0 0)"/>`, 24, 10, red, 64, 70, blue},
		{"radial", `<radialGradient id="g" r="50%">` + stops + `</radialGradient>
			<rect width="100" height="50" fill="url(#g)" transform="translate(50 0) rotate(90)"/>`, 25, 70, red, 25, 80, blue},
		{"stroke on the box of the fill", `<linearGradient id="g" y2="1" x2="0">` + stops + `</linearGradient>
			<path d="M50 0V50H50.5V0" fill="none" stroke="url(#g)" stroke-width="40" stroke-linecap="butt"/>`, 40, 20, red, 40, 30, blue},
	} {
		img, err := Render(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><defs/>`+tc.src+`</svg>`, 100, 100, color.RGBA{A: 255})
		if err != nil {
			t.Fatal(err)
		}
		if got := img.RGBAAt(tc.x, tc.y); got != tc.want {
			t.Errorf("%s: %v at %d, %d, want %v", tc.name, got, tc.x, tc.y, tc.want)
		}
		if got := img.RGBAAt(tc.x2, tc.y2); got != tc.want2 {
			t.Errorf("%s: %v at %d, %d, want %v", tc.name, got, tc.x2, tc.y2, tc.want2)
		}
	}
}
