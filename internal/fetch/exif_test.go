package fetch

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func TestExifOrientation(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 2)), nil); err != nil {
		t.Fatal(err)
	}
	plain := buf.Bytes()
	if o := exifOrientation(plain); o != 1 {
		t.Errorf("no Exif: orientation %d", o)
	}
	// An APP1 segment with a little endian TIFF header and one entry,
	// orientation 6, after the start of image.
	tiff := []byte("II\x2a\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	seg := append([]byte("Exif\x00\x00"), tiff...)
	app1 := append([]byte{0xff, 0xe1, byte((len(seg) + 2) >> 8), byte(len(seg) + 2)}, seg...)
	data := append(append(append([]byte{}, plain[:2]...), app1...), plain[2:]...)
	if o := exifOrientation(data); o != 6 {
		t.Errorf("orientation %d, want 6", o)
	}
	img, err := DecodeImage(data)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 2 || b.Dy() != 4 {
		t.Errorf("turned image is %v, want 2x4", b)
	}
	if o, ok := img.(*Oriented); !ok || o.Raw.Bounds().Dx() != 4 {
		t.Errorf("the image as stored is not kept")
	}
}

func TestOrient(t *testing.T) {
	// A 2x1 image, red then blue: turned 90 degrees clockwise its left
	// edge goes to the top, so red is above blue.
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	src.Set(0, 0, red)
	src.Set(1, 0, blue)
	for _, c := range []struct {
		o          int
		w, h       int
		first, sec image.Point
	}{
		{2, 2, 1, image.Pt(1, 0), image.Pt(0, 0)},
		{3, 2, 1, image.Pt(1, 0), image.Pt(0, 0)},
		{6, 1, 2, image.Pt(0, 0), image.Pt(0, 1)},
		{8, 1, 2, image.Pt(0, 1), image.Pt(0, 0)},
	} {
		m := orient(src, c.o)
		if b := m.Bounds(); b.Dx() != c.w || b.Dy() != c.h {
			t.Errorf("orientation %d: %v", c.o, b)
			continue
		}
		if m.At(c.first.X, c.first.Y) != color.Color(red) || m.At(c.sec.X, c.sec.Y) != color.Color(blue) {
			t.Errorf("orientation %d: red at %v is %v, blue at %v is %v", c.o, c.first, m.At(c.first.X, c.first.Y), c.sec, m.At(c.sec.X, c.sec.Y))
		}
	}
}
