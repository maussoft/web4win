package fetch

import (
	"image"
	"image/color"
	"testing"
)

func TestExifOrientation(t *testing.T) {
	// A JPEG start with an APP1 segment of little-endian TIFF data whose
	// first IFD has the orientation 6.
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	seg := append([]byte("Exif\x00\x00"), tiff...)
	n := len(seg) + 2
	jpg := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, byte(n >> 8), byte(n)}, seg...)
	jpg = append(jpg, 0xFF, 0xDA, 0, 2)
	if o := exifOrientation(jpg); o != 6 {
		t.Errorf("JPEG: got %d, want 6", o)
	}
	if o := exifOrientation([]byte{0xFF, 0xD8, 0xFF, 0xDA, 0, 2}); o != 1 {
		t.Errorf("JPEG without EXIF: got %d, want 1", o)
	}
}

func TestOrient(t *testing.T) {
	// Two pixels side by side, red then blue.
	m := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	red, blue := color.NRGBA{R: 255, A: 255}, color.NRGBA{B: 255, A: 255}
	m.SetNRGBA(0, 0, red)
	m.SetNRGBA(1, 0, blue)
	for o, want := range map[int][]color.NRGBA{
		2: {blue, red}, // mirrored
		3: {blue, red}, // turned half way
		6: {red, blue}, // turned clockwise: red on top
		8: {blue, red}, // turned anticlockwise: blue on top
	} {
		r := Orient(m, o)
		b := r.Bounds()
		var got []color.NRGBA
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				got = append(got, color.NRGBAModel.Convert(r.At(x, y)).(color.NRGBA))
			}
		}
		if len(got) != 2 || got[0] != want[0] || got[1] != want[1] || (o >= 5) != (b.Dy() == 2) {
			t.Errorf("%d: got %v in %v", o, got, b)
		}
	}
}
