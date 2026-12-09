package fetch

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/draw"
	"io"
	"strings"
)

// Oriented is an image whose EXIF data says to show it turned or
// mirrored, as CSS does unless image-orientation is none: Image is the
// image as it is shown, Raw as it is stored, and Orientation the EXIF
// value, 2 to 8.
type Oriented struct {
	image.Image
	Raw         image.Image
	Orientation int
}

// Shown returns the image as it is shown.
func (o *Oriented) Shown() image.Image { return o.Image }

// Unoriented returns the image as it is stored.
func (o *Oriented) Unoriented() image.Image { return o.Raw }

// exifOrientation returns the orientation in the EXIF data of a JPEG or
// PNG file, 1 when it has none. In a PNG file the eXIf chunk counts only
// before the image data.
func exifOrientation(data []byte) int {
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8}):
		for i := 2; i+4 <= len(data); {
			if data[i] != 0xFF {
				return 1
			}
			marker := data[i+1]
			if marker == 0xD8 || marker >= 0xD0 && marker <= 0xD7 || marker == 0x01 || marker == 0xFF {
				i++
				continue
			}
			n := int(binary.BigEndian.Uint16(data[i+2:]))
			if marker == 0xDA || n < 2 || i+2+n > len(data) {
				return 1 // the image data, or a broken file
			}
			seg := data[i+4 : i+2+n]
			if marker == 0xE1 && bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
				return tiffOrientation(seg[6:])
			}
			i += 2 + n
		}
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		for i := 8; i+8 <= len(data); {
			n := int(binary.BigEndian.Uint32(data[i:]))
			typ := string(data[i+4 : i+8])
			if n < 0 || i+8+n > len(data) || typ == "IDAT" {
				return 1
			}
			if typ == "eXIf" {
				return tiffOrientation(data[i+8 : i+8+n])
			}
			if typ == "zTXt" {
				if e := rawProfileExif(data[i+8 : i+8+n]); e != nil {
					return tiffOrientation(e)
				}
			}
			i += 12 + n
		}
	}
	return 1
}

// tiffOrientation returns the Orientation tag of the first IFD of TIFF
// data, 1 when it has none.
func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	off := int(bo.Uint32(t[4:]))
	if off < 8 || off+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[off:]))
	for k := range n {
		e := off + 2 + 12*k
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:]) == 0x0112 && bo.Uint16(t[e+2:]) == 3 {
			if v := int(bo.Uint16(t[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// Orient returns img turned and mirrored as the EXIF orientation o says.
func Orient(img image.Image, o int) image.Image {
	if o < 2 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	ow, oh := w, h
	if o >= 5 {
		ow, oh = h, w
	}
	// The pixels as they are first, which draw converts quickly.
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	out := image.NewNRGBA(image.Rect(0, 0, ow, oh))
	for y := range h {
		for x := range w {
			// Where the pixel at x, y of the stored image goes.
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			copy(out.Pix[dy*out.Stride+dx*4:dy*out.Stride+dx*4+4], src.Pix[y*src.Stride+x*4:])
		}
	}
	return out
}

// rawProfileExif returns the EXIF data of a zTXt chunk of a PNG file
// with the keyword "Raw profile type exif", as ImageMagick writes it:
// compressed text of a name, a length and the data in hexadecimal.
func rawProfileExif(chunk []byte) []byte {
	key, rest, ok := bytes.Cut(chunk, []byte{0})
	if !ok || string(key) != "Raw profile type exif" && string(key) != "Raw profile type APP1" || len(rest) < 1 || rest[0] != 0 {
		return nil
	}
	zr, err := zlib.NewReader(bytes.NewReader(rest[1:]))
	if err != nil {
		return nil
	}
	text, err := io.ReadAll(io.LimitReader(zr, 1<<20))
	if err != nil {
		return nil
	}
	f := strings.Fields(string(text))
	if len(f) < 3 {
		return nil
	}
	b, err := hex.DecodeString(strings.Join(f[2:], ""))
	if err != nil {
		return nil
	}
	return bytes.TrimPrefix(b, []byte("Exif\x00\x00"))
}
