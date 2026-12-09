package engine

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/draw"
	"io"
	"net/url"
	"strings"
)

// exifOrientation returns the orientation of the EXIF data of a JPEG or
// PNG file, 1 to 8, or 1 when it has none: 1 is upright, 2 flipped
// across, 3 turned half way, 4 flipped down, 5 to 8 the same with the
// rows and columns swapped.
func exifOrientation(data []byte) int {
	var exif []byte
	switch {
	case len(data) > 4 && data[0] == 0xFF && data[1] == 0xD8:
		// JPEG: the segments up to the image data, one of which is
		// APP1 with "Exif\0\0".
		for i := 2; i+4 <= len(data) && data[i] == 0xFF; {
			marker := data[i+1]
			if marker == 0xD8 || marker >= 0xD0 && marker <= 0xD7 || marker == 0x01 {
				i += 2
				continue
			}
			if marker == 0xDA || marker == 0xD9 {
				break
			}
			n := int(binary.BigEndian.Uint16(data[i+2:]))
			if n < 2 || i+2+n > len(data) {
				break
			}
			seg := data[i+4 : i+2+n]
			if marker == 0xE1 && bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
				exif = seg[6:]
				break
			}
			i += 2 + n
		}
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		// PNG: an eXIf chunk before the image data.
		for i := 8; i+8 <= len(data); {
			n := int(binary.BigEndian.Uint32(data[i:]))
			typ := string(data[i+4 : i+8])
			// After the image data it is too late to count.
			if n < 0 || i+12+n > len(data) || typ == "IDAT" || typ == "IEND" {
				break
			}
			if typ == "eXIf" {
				exif = data[i+8 : i+8+n]
				break
			}
			if typ == "zTXt" {
				if e := rawProfileExif(data[i+8 : i+8+n]); e != nil {
					exif = e
					break
				}
			}
			i += 12 + n
		}
	}
	if len(exif) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(exif[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	ifd := int(bo.Uint32(exif[4:]))
	if ifd < 8 || ifd+2 > len(exif) {
		return 1
	}
	count := int(bo.Uint16(exif[ifd:]))
	for k := range count {
		e := ifd + 2 + 12*k
		if e+12 > len(exif) {
			break
		}
		if bo.Uint16(exif[e:]) == 0x0112 && bo.Uint16(exif[e+2:]) == 3 {
			if o := int(bo.Uint16(exif[e+8:])); o >= 1 && o <= 8 {
				return o
			}
			break
		}
	}
	return 1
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

// orientImage returns img turned and flipped upright from EXIF
// orientation o.
func orientImage(img image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return img
	}
	b := img.Bounds()
	src := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			// Where the pixel at x, y of the file goes.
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
			copy(dst.Pix[dst.PixOffset(dx, dy):][:4], src.Pix[src.PixOffset(x, y):][:4])
		}
	}
	return dst
}

// unoriented returns the image at u as its file has it, not turned as its
// EXIF orientation says, when st has image-orientation: none and u is of
// the origin of the page; else img.
func (d *Document) unoriented(u string, img image.Image, st *Style) image.Image {
	if st == nil || !st.NoOrient {
		return img
	}
	raw, ok := d.rawImages[u]
	if !ok || !sameOrigin(u, d.baseURL) {
		return img
	}
	return raw
}

// sameOrigin tells whether two URLs have the same scheme, host and port.
func sameOrigin(a, b string) bool {
	ua, err1 := url.Parse(a)
	ub, err2 := url.Parse(b)
	if err1 != nil || err2 != nil {
		return false
	}
	if ua.Scheme == "data" {
		return true
	}
	return ua.Scheme == ub.Scheme && ua.Host == ub.Host
}
