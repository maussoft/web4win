package fetch

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// makeICO builds an icon file from the images given as raw entry data
// with their sizes and bit depths.
func makeICO(entries []struct {
	w, bpp int
	data   []byte
}) []byte {
	var b bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&b, le, [3]uint16{0, 1, uint16(len(entries))})
	off := 6 + 16*len(entries)
	for _, e := range entries {
		b.Write([]byte{byte(e.w), byte(e.w), 0, 0})
		binary.Write(&b, le, [2]uint16{1, uint16(e.bpp)})
		binary.Write(&b, le, [2]uint32{uint32(len(e.data)), uint32(off)})
		off += len(e.data)
	}
	for _, e := range entries {
		b.Write(e.data)
	}
	return b.Bytes()
}

// dib builds a 2x2 bitmap with a header, rows bottom up and an AND mask.
func dib(bpp int, rows [][]byte, mask []byte) []byte {
	var b bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&b, le, [3]int32{40, 2, 4})
	binary.Write(&b, le, [2]uint16{1, uint16(bpp)})
	binary.Write(&b, le, [6]uint32{})
	for _, r := range rows {
		b.Write(r)
	}
	for _, m := range mask {
		b.Write([]byte{m, 0, 0, 0})
	}
	return b.Bytes()
}

func TestDecodeICO(t *testing.T) {
	// 24 bits: the bottom row first (blue, green), then red and white;
	// the mask makes the top right pixel transparent.
	rows24 := [][]byte{{255, 0, 0, 0, 255, 0, 0, 0}, {0, 0, 255, 255, 255, 255, 0, 0}}
	small := dib(24, rows24, []byte{0x00, 0x40})
	// 32 bits with alpha, larger, so it is the one picked.
	var p bytes.Buffer
	pi := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	pi.SetNRGBA(1, 2, color.NRGBA{10, 20, 30, 128})
	png.Encode(&p, pi)
	for _, tc := range []struct {
		name string
		ico  []byte
		w    int
		at   image.Point
		want color.NRGBA
	}{
		{"24-bit mask", makeICO([]struct {
			w, bpp int
			data   []byte
		}{{2, 24, small}}), 2, image.Pt(0, 0), color.NRGBA{255, 0, 0, 255}},
		{"24-bit masked pixel", makeICO([]struct {
			w, bpp int
			data   []byte
		}{{2, 24, small}}), 2, image.Pt(1, 0), color.NRGBA{255, 255, 255, 0}},
		{"24-bit bottom row", makeICO([]struct {
			w, bpp int
			data   []byte
		}{{2, 24, small}}), 2, image.Pt(1, 1), color.NRGBA{0, 255, 0, 255}},
		{"largest is PNG", makeICO([]struct {
			w, bpp int
			data   []byte
		}{{2, 24, small}, {4, 32, p.Bytes()}}), 4, image.Pt(1, 2), color.NRGBA{10, 20, 30, 128}},
	} {
		img, err := DecodeImage(tc.ico)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if w := img.Bounds().Dx(); w != tc.w {
			t.Errorf("%s: width %d, want %d", tc.name, w, tc.w)
		}
		if got := color.NRGBAModel.Convert(img.At(tc.at.X, tc.at.Y)).(color.NRGBA); got != tc.want {
			t.Errorf("%s: pixel %v is %v, want %v", tc.name, tc.at, got, tc.want)
		}
	}
}
