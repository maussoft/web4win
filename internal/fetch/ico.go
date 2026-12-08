package fetch

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
)

// Windows icons (.ico), as many sites serve their favicons, hold one or
// more images: PNG files or device-independent bitmaps without a file
// header. The largest is decoded.
func init() {
	image.RegisterFormat("ico", "\x00\x00\x01\x00", decodeICO, decodeICOConfig)
}

type icoEntry struct {
	w, h        int
	bpp         int
	size, start uint32
}

// icoBest reads the directory of an icon and returns its largest image
// (the most bits per pixel among equals) and its bytes.
func icoBest(r io.Reader) (icoEntry, []byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, 16<<20))
	if err != nil {
		return icoEntry{}, nil, err
	}
	if len(data) < 6 {
		return icoEntry{}, nil, errors.New("ico: short file")
	}
	n := int(binary.LittleEndian.Uint16(data[4:]))
	if n == 0 || len(data) < 6+16*n {
		return icoEntry{}, nil, errors.New("ico: bad directory")
	}
	var best icoEntry
	found := false
	for i := range n {
		d := data[6+16*i:]
		e := icoEntry{w: int(d[0]), h: int(d[1]), bpp: int(binary.LittleEndian.Uint16(d[6:])),
			size: binary.LittleEndian.Uint32(d[8:]), start: binary.LittleEndian.Uint32(d[12:])}
		if e.w == 0 {
			e.w = 256
		}
		if e.h == 0 {
			e.h = 256
		}
		if uint64(e.start)+uint64(e.size) > uint64(len(data)) || e.size < 8 {
			continue
		}
		if !found || e.w*e.h > best.w*best.h || e.w*e.h == best.w*best.h && e.bpp > best.bpp {
			best, found = e, true
		}
	}
	if !found {
		return icoEntry{}, nil, errors.New("ico: no image")
	}
	return best, data[best.start : best.start+best.size], nil
}

func decodeICOConfig(r io.Reader) (image.Config, error) {
	e, b, err := icoBest(r)
	if err != nil {
		return image.Config{}, err
	}
	if bytes.HasPrefix(b, []byte("\x89PNG")) {
		return png.DecodeConfig(bytes.NewReader(b))
	}
	return image.Config{ColorModel: color.NRGBAModel, Width: e.w, Height: e.h}, nil
}

func decodeICO(r io.Reader) (image.Image, error) {
	_, b, err := icoBest(r)
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(b, []byte("\x89PNG")) {
		return png.Decode(bytes.NewReader(b))
	}
	return decodeDIB(b)
}

// decodeDIB decodes the bitmap of an icon: a BITMAPINFOHEADER, a palette
// for up to 8 bits per pixel, the colors bottom up and then a 1-bit mask
// of the transparent pixels; the header gives twice the height, for both.
func decodeDIB(b []byte) (image.Image, error) {
	le := binary.LittleEndian
	hs := int(le.Uint32(b))
	if hs < 40 || len(b) < hs {
		return nil, errors.New("ico: bad bitmap header")
	}
	w, h2 := int(int32(le.Uint32(b[4:]))), int(int32(le.Uint32(b[8:])))
	bpp, comp := int(le.Uint16(b[14:])), le.Uint32(b[16:])
	h := h2 / 2
	if w <= 0 || h <= 0 || w > 1024 || h > 1024 || comp != 0 && comp != 3 {
		return nil, errors.New("ico: unsupported bitmap")
	}
	var pal []color.NRGBA
	off := hs
	if comp == 3 && hs == 40 {
		off += 12 // the color masks of BI_BITFIELDS
	}
	if bpp <= 8 {
		nc := int(le.Uint32(b[32:]))
		if nc == 0 || nc > 1<<bpp {
			nc = 1 << bpp
		}
		if len(b) < off+4*nc {
			return nil, errors.New("ico: short palette")
		}
		for i := range nc {
			p := b[off+4*i:]
			pal = append(pal, color.NRGBA{p[2], p[1], p[0], 255})
		}
		off += 4 * nc
	} else if bpp != 24 && bpp != 32 {
		return nil, errors.New("ico: unsupported bit depth")
	}
	stride := (w*bpp + 31) / 32 * 4
	mstride := (w + 31) / 32 * 4
	if len(b) < off+stride*h {
		return nil, errors.New("ico: short bitmap")
	}
	mask := b[off+stride*h:]
	hasMask := len(mask) >= mstride*h
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	anyAlpha := false
	for y := range h {
		row := b[off+(h-1-y)*stride:]
		for x := range w {
			var c color.NRGBA
			switch bpp {
			case 32:
				c = color.NRGBA{row[4*x+2], row[4*x+1], row[4*x], row[4*x+3]}
				if c.A != 0 {
					anyAlpha = true
				}
			case 24:
				c = color.NRGBA{row[3*x+2], row[3*x+1], row[3*x], 255}
			default:
				bit := x * bpp
				i := int(row[bit/8]>>(8-bpp-bit%8)) & (1<<bpp - 1)
				if i < len(pal) {
					c = pal[i]
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	// 32-bit icons carry their own alpha; older ones, and 32-bit ones
	// whose alpha is all 0, use the mask.
	if hasMask && (bpp != 32 || !anyAlpha) {
		for y := range h {
			row := mask[(h-1-y)*mstride:]
			for x := range w {
				p := img.Pix[y*img.Stride+4*x:]
				if row[x/8]>>(7-x%8)&1 != 0 {
					p[3] = 0
				} else {
					p[3] = 255
				}
			}
		}
	}
	return img, nil
}
