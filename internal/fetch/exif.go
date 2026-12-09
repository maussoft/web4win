package fetch

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/draw"
)

// exifOrientation returns the Exif orientation of a JPEG or PNG image, 1
// to 8, or 1 when it has none.
func exifOrientation(data []byte) int {
	var tiff []byte
	switch {
	case len(data) > 4 && data[0] == 0xff && data[1] == 0xd8:
		// JPEG: the APP1 segment that starts with "Exif\0\0".
		for i := 2; i+4 <= len(data) && data[i] == 0xff; {
			marker := data[i+1]
			if marker == 0xd8 || marker >= 0xd0 && marker <= 0xd7 || marker == 0x01 {
				i += 2
				continue
			}
			if marker == 0xda || marker == 0xd9 {
				break // the image data
			}
			n := int(binary.BigEndian.Uint16(data[i+2:]))
			if n < 2 || i+2+n > len(data) {
				break
			}
			seg := data[i+4 : i+2+n]
			if marker == 0xe1 && bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
				tiff = seg[6:]
				break
			}
			i += 2 + n
		}
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		// PNG: the eXIf chunk, before the image data.
		for i := 8; i+12 <= len(data); {
			n := int(binary.BigEndian.Uint32(data[i:]))
			typ := string(data[i+4 : i+8])
			if n < 0 || i+12+n > len(data) || typ == "IDAT" {
				break
			}
			if typ == "eXIf" {
				body := data[i+8 : i+8+n]
				if crc32.ChecksumIEEE(data[i+4:i+8+n]) == binary.BigEndian.Uint32(data[i+8+n:]) {
					tiff = body
				}
				break
			}
			i += 12 + n
		}
	}
	return tiffOrientation(tiff)
}

// tiffOrientation reads the Orientation tag (0x0112) of the first image
// file directory of Exif data in TIFF form.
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
	if bo.Uint16(t[2:]) != 42 {
		return 1
	}
	ifd := int(bo.Uint32(t[4:]))
	if ifd < 8 || ifd+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[ifd:]))
	for k := 0; k < n; k++ {
		e := ifd + 2 + 12*k
		if e+12 > len(t) {
			break
		}
		if bo.Uint16(t[e:]) == 0x0112 && bo.Uint16(t[e+2:]) == 3 {
			if o := int(bo.Uint16(t[e+8:])); o >= 1 && o <= 8 {
				return o
			}
			return 1
		}
	}
	return 1
}

// Oriented is an image turned upright as its Exif orientation says.
type Oriented struct {
	*image.RGBA
	Raw image.Image // the image as stored
}

// Unoriented returns the image as stored, which image-orientation: none
// shows.
func (o *Oriented) Unoriented() image.Image { return o.Raw }

// orient turns img upright as the Exif orientation o says.
func orient(img image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Where the pixel at x, y of the stored image goes.
			var dx, dy int
			switch o {
			case 2: // mirrored
				dx, dy = w-1-x, y
			case 3: // turned 180 degrees
				dx, dy = w-1-x, h-1-y
			case 4: // mirrored upside down
				dx, dy = x, h-1-y
			case 5: // mirrored along the main diagonal
				dx, dy = y, x
			case 6: // turned 90 degrees clockwise
				dx, dy = h-1-y, x
			case 7: // mirrored along the other diagonal
				dx, dy = h-1-y, w-1-x
			case 8: // turned 90 degrees counterclockwise
				dx, dy = y, w-1-x
			}
			i, j := src.PixOffset(x, y), dst.PixOffset(dx, dy)
			copy(dst.Pix[j:j+4], src.Pix[i:i+4])
		}
	}
	return &Oriented{RGBA: dst, Raw: img}
}
