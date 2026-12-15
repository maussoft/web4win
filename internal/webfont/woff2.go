package webfont

import (
	"bytes"
	"encoding/binary"
	"io"

	"github.com/andybalholm/brotli"
)

// woff2Tags are the tags of the known tables of WOFF2, by their index.
var woff2Tags = [63]string{
	"cmap", "head", "hhea", "hmtx", "maxp", "name", "OS/2", "post", "cvt ", "fpgm", "glyf", "loca", "prep", "CFF ", "VORG", "EBDT",
	"EBLC", "gasp", "hdmx", "kern", "LTSH", "PCLT", "VDMX", "vhea", "vmtx", "BASE", "GDEF", "GPOS", "GSUB", "EBSC", "JSTF", "MATH",
	"CBDT", "CBLC", "COLR", "CPAL", "SVG ", "sbix", "acnt", "avar", "bdat", "bloc", "bsln", "cvar", "fdsc", "feat", "fmtx", "fvar",
	"gvar", "hsty", "just", "lcar", "mort", "morx", "opbd", "prop", "trak", "Zapf", "Silf", "Glat", "Gloc", "Feat", "Sill",
}

func tagOf(s string) uint32 { return binary.BigEndian.Uint32([]byte(s)) }

var (
	tagGlyf = tagOf("glyf")
	tagLoca = tagOf("loca")
	tagHmtx = tagOf("hmtx")
	tagHhea = tagOf("hhea")
	tagHead = tagOf("head")
)

// reader reads big-endian values and fails sticky at the end.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) bytes(n int) []byte {
	if n < 0 || n > len(r.b) {
		r.bad = true
		r.b = nil
		return make([]byte, max(n, 0))
	}
	v := r.b[:n]
	r.b = r.b[n:]
	return v
}

func (r *reader) u8() int     { return int(r.bytes(1)[0]) }
func (r *reader) u16() int    { return int(binary.BigEndian.Uint16(r.bytes(2))) }
func (r *reader) i16() int    { return int(int16(binary.BigEndian.Uint16(r.bytes(2)))) }
func (r *reader) u32() uint32 { return binary.BigEndian.Uint32(r.bytes(4)) }

// base128 reads a UIntBase128.
func (r *reader) base128() int {
	v := 0
	for i := range 5 {
		c := r.u8()
		if i == 0 && c == 0x80 || v&^(1<<25-1) != 0 {
			r.bad = true
			return 0
		}
		v = v<<7 | c&0x7f
		if c&0x80 == 0 {
			return v
		}
	}
	r.bad = true
	return 0
}

// u255 reads a 255UInt16.
func (r *reader) u255() int {
	switch c := r.u8(); c {
	case 253:
		return r.u16()
	case 255:
		return r.u8() + 253
	case 254:
		return r.u8() + 506
	default:
		return c
	}
}

type woff2Entry struct {
	tag         uint32
	origLen     int
	length      int // in the decompressed stream
	transformed bool
	data        []byte
}

// decodeWOFF2 decodes a WOFF 2.0 file of a single font.
func decodeWOFF2(data []byte) ([]byte, error) {
	r := &reader{b: data}
	r.u32() // signature
	flavor := r.u32()
	if int(r.u32()) != len(data) {
		return nil, errFormat
	}
	n := r.u16()
	r.u16() // reserved
	r.u32() // totalSfntSize
	compSize := int(r.u32())
	r.u32() // versions
	metaOffset, metaLen := int(r.u32()), int(r.u32())
	r.u32() // metaOrigLength
	privOffset, privLen := int(r.u32()), int(r.u32())
	if r.bad || n == 0 || n > maxTables || flavor == tagOf("ttcf") {
		return nil, errFormat
	}
	entries := make([]*woff2Entry, n)
	total := 0
	for i := range entries {
		flags := r.u8()
		e := &woff2Entry{}
		if flags&63 == 63 {
			e.tag = r.u32()
		} else {
			e.tag = tagOf(woff2Tags[flags&63])
		}
		version := flags >> 6
		e.origLen = r.base128()
		e.length = e.origLen
		if e.tag == tagGlyf || e.tag == tagLoca {
			e.transformed = version == 0
		} else {
			e.transformed = version != 0
		}
		if e.transformed {
			e.length = r.base128()
		}
		if r.bad || e.origLen > maxSize {
			return nil, errFormat
		}
		total += e.length
		entries[i] = e
	}
	if r.bad || compSize > len(r.b) || total > maxSize {
		return nil, errFormat
	}
	// The blocks follow each other, each at a 4-byte boundary, with no
	// data between or after them.
	round4 := func(n int) int { return (n + 3) &^ 3 }
	end := round4(len(data) - len(r.b) + compSize)
	if metaOffset != 0 {
		if metaOffset != end || metaLen > len(data)-metaOffset {
			return nil, errFormat
		}
		end = round4(metaOffset + metaLen)
	}
	if privOffset != 0 {
		if privOffset != end || privLen > len(data)-privOffset {
			return nil, errFormat
		}
		end = round4(privOffset + privLen)
	}
	if end != round4(len(data)) {
		return nil, errFormat
	}
	stream := make([]byte, total+1)
	br := brotli.NewReader(bytes.NewReader(r.b[:compSize]))
	if _, err := io.ReadFull(br, stream[:total]); err != nil {
		return nil, err
	}
	// The stream has the tables and nothing more.
	if n, _ := br.Read(stream[total:]); n > 0 {
		return nil, errFormat
	}
	stream = stream[:total]
	byTag := map[uint32]*woff2Entry{}
	for _, e := range entries {
		e.data, stream = stream[:e.length], stream[e.length:]
		byTag[e.tag] = e
	}
	glyf, loca := byTag[tagGlyf], byTag[tagLoca]
	if (glyf == nil) != (loca == nil) || glyf != nil && glyf.transformed != loca.transformed {
		return nil, errFormat
	}
	// A transformed loca has no data of its own.
	if loca != nil && loca.transformed && loca.length != 0 {
		return nil, errFormat
	}
	var xMins []int // of the glyphs, for the hmtx transform
	if glyf != nil && glyf.transformed {
		g, l, mins, format, err := reconstructGlyf(glyf.data)
		if err != nil {
			return nil, err
		}
		// The loca table must come out as long as it says, the glyf
		// table need not.
		if len(l) != loca.origLen {
			return nil, errFormat
		}
		glyf.data, loca.data, xMins = g, l, mins
		if h := byTag[tagHead]; h != nil && len(h.data) >= 54 {
			head := append([]byte(nil), h.data...)
			binary.BigEndian.PutUint16(head[50:], uint16(format))
			h.data = head
		}
	}
	if h := byTag[tagHmtx]; h != nil && h.transformed {
		hh := byTag[tagHhea]
		if hh == nil || len(hh.data) < 36 || xMins == nil {
			return nil, errFormat
		}
		numH := int(binary.BigEndian.Uint16(hh.data[34:]))
		m, err := reconstructHmtx(h.data, numH, xMins)
		if err != nil {
			return nil, err
		}
		h.data = m
	} else if h != nil && h.transformed {
		return nil, errFormat
	}
	var tables []table
	for _, e := range entries {
		if e.transformed && e.tag != tagGlyf && e.tag != tagLoca && e.tag != tagHmtx {
			return nil, errFormat
		}
		tables = append(tables, table{e.tag, e.data})
	}
	return buildSFNT(flavor, tables), nil
}

// reconstructGlyf rebuilds the glyf and loca tables from a transformed
// glyf table. It returns the x minimum of each glyph and the format of
// loca.
func reconstructGlyf(data []byte) (glyf, loca []byte, xMins []int, format int, err error) {
	r := &reader{b: data}
	r.u16() // reserved
	options := r.u16()
	numGlyphs := r.u16()
	format = r.u16()
	var sizes [7]int
	for i := range sizes {
		sizes[i] = int(r.u32())
	}
	if r.bad {
		return nil, nil, nil, 0, errFormat
	}
	var streams [7]*reader
	for i, s := range sizes {
		streams[i] = &reader{b: r.bytes(s)}
	}
	if r.bad {
		return nil, nil, nil, 0, errFormat
	}
	nContour, nPoints, flagS, glyphS, compS, bboxS, instrS := streams[0], streams[1], streams[2], streams[3], streams[4], streams[5], streams[6]
	bitmap := bboxS.bytes(4 * ((numGlyphs + 31) / 32))
	var overlap []byte
	if options&1 != 0 {
		overlap = r.bytes((numGlyphs + 7) / 8)
	}
	hasBit := func(b []byte, i int) bool { return b != nil && b[i>>3]&(0x80>>(i&7)) != 0 }

	be := binary.BigEndian
	offsets := make([]int, 0, numGlyphs+1)
	xMins = make([]int, numGlyphs)
	var out []byte
	var g []byte
	put16 := func(v int) { g = be.AppendUint16(g, uint16(v)) }
	for i := range numGlyphs {
		offsets = append(offsets, len(out))
		nc := int(int16(nContour.u16()))
		g = g[:0]
		explicit := hasBit(bitmap, i)
		switch {
		case nc == 0:
			if explicit {
				return nil, nil, nil, 0, errFormat
			}
		case nc == -1:
			// A composite glyph: its components are copied.
			if !explicit {
				return nil, nil, nil, 0, errFormat
			}
			put16(-1)
			bb := bboxS.bytes(8)
			g = append(g, bb...)
			xMins[i] = int(int16(be.Uint16(bb)))
			instr := false
			for {
				flags := compS.u16()
				n := 2
				if flags&1 != 0 {
					n += 4
				} else {
					n += 2
				}
				switch {
				case flags&0x08 != 0:
					n += 2
				case flags&0x40 != 0:
					n += 4
				case flags&0x80 != 0:
					n += 8
				}
				put16(flags)
				g = append(g, compS.bytes(n)...)
				if flags&0x100 != 0 {
					instr = true
				}
				if flags&0x20 == 0 || compS.bad {
					break
				}
			}
			if instr {
				n := glyphS.u255()
				put16(n)
				g = append(g, instrS.bytes(n)...)
			}
		case nc > 0:
			ends := make([]int, nc)
			total := 0
			for c := range nc {
				total += nPoints.u255()
				ends[c] = total - 1
			}
			if total > 0xffff || nPoints.bad {
				return nil, nil, nil, 0, errFormat
			}
			xs, ys := make([]int, total), make([]int, total)
			on := make([]bool, total)
			x, y := 0, 0
			for p := range total {
				f := flagS.u8()
				on[p] = f>>7 == 0
				f &= 0x7f
				n := 4
				switch {
				case f < 84:
					n = 1
				case f < 120:
					n = 2
				case f < 124:
					n = 3
				}
				in := glyphS.bytes(n)
				var dx, dy int
				switch {
				case f < 10:
					dy = withSign(f, (f&14)<<7+int(in[0]))
				case f < 20:
					dx = withSign(f, ((f-10)&14)<<7+int(in[0]))
				case f < 84:
					b0, b1 := f-20, int(in[0])
					dx = withSign(f, 1+(b0&0x30)+(b1>>4))
					dy = withSign(f>>1, 1+((b0&0x0c)<<2)+(b1&0x0f))
				case f < 120:
					b0 := f - 84
					dx = withSign(f, 1+((b0/12)<<8)+int(in[0]))
					dy = withSign(f>>1, 1+(((b0%12)>>2)<<8)+int(in[1]))
				case f < 124:
					b2 := int(in[1])
					dx = withSign(f, int(in[0])<<4+b2>>4)
					dy = withSign(f>>1, (b2&0x0f)<<8+int(in[2]))
				default:
					dx = withSign(f, int(in[0])<<8+int(in[1]))
					dy = withSign(f>>1, int(in[2])<<8+int(in[3]))
				}
				x += dx
				y += dy
				xs[p], ys[p] = x, y
			}
			nInstr := glyphS.u255()
			instr := instrS.bytes(nInstr)
			put16(nc)
			if explicit {
				bb := bboxS.bytes(8)
				g = append(g, bb...)
				xMins[i] = int(int16(be.Uint16(bb)))
			} else {
				x0, y0, x1, y1 := xs[0], ys[0], xs[0], ys[0]
				if total == 0 {
					x0, y0, x1, y1 = 0, 0, 0, 0
				}
				for p := range total {
					x0, x1 = min(x0, xs[p]), max(x1, xs[p])
					y0, y1 = min(y0, ys[p]), max(y1, ys[p])
				}
				put16(x0)
				put16(y0)
				put16(x1)
				put16(y1)
				xMins[i] = x0
			}
			for _, e := range ends {
				put16(e)
			}
			put16(nInstr)
			g = append(g, instr...)
			var flags, xb, yb []byte
			px, py := 0, 0
			for p := range total {
				var fl byte
				if on[p] {
					fl = 1
				}
				if p == 0 && hasBit(overlap, i) {
					fl |= 0x40
				}
				dx, dy := xs[p]-px, ys[p]-py
				px, py = xs[p], ys[p]
				switch {
				case dx == 0:
					fl |= 0x10
				case dx > -256 && dx < 256:
					fl |= 0x02
					if dx > 0 {
						fl |= 0x10
					} else {
						dx = -dx
					}
					xb = append(xb, byte(dx))
				default:
					xb = be.AppendUint16(xb, uint16(int16(dx)))
				}
				switch {
				case dy == 0:
					fl |= 0x20
				case dy > -256 && dy < 256:
					fl |= 0x04
					if dy > 0 {
						fl |= 0x20
					} else {
						dy = -dy
					}
					yb = append(yb, byte(dy))
				default:
					yb = be.AppendUint16(yb, uint16(int16(dy)))
				}
				flags = append(flags, fl)
			}
			g = append(g, flags...)
			g = append(g, xb...)
			g = append(g, yb...)
		default:
			return nil, nil, nil, 0, errFormat
		}
		out = append(out, g...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
		if len(out) > maxSize {
			return nil, nil, nil, 0, errFormat
		}
	}
	offsets = append(offsets, len(out))
	for _, s := range streams {
		if s.bad {
			return nil, nil, nil, 0, errFormat
		}
	}
	if r.bad {
		return nil, nil, nil, 0, errFormat
	}
	if format == 0 && len(out) >= 0x20000 {
		format = 1
	}
	for _, o := range offsets {
		if format == 0 {
			loca = be.AppendUint16(loca, uint16(o/2))
		} else {
			loca = be.AppendUint32(loca, uint32(o))
		}
	}
	return out, loca, xMins, format, nil
}

func withSign(flag, v int) int {
	if flag&1 != 0 {
		return v
	}
	return -v
}

// reconstructHmtx rebuilds an hmtx table whose left side bearings were
// left out, as they are the x minimum of the glyphs.
func reconstructHmtx(data []byte, numH int, xMins []int) ([]byte, error) {
	r := &reader{b: data}
	flags := r.u8()
	numGlyphs := len(xMins)
	// Reserved flags must be 0, and one of the side bearing arrays must
	// be left out.
	if flags&^3 != 0 || flags == 0 || numH < 1 || numH > numGlyphs {
		return nil, errFormat
	}
	adv := make([]int, numH)
	for i := range adv {
		adv[i] = r.u16()
	}
	lsb := make([]int, numGlyphs)
	for i := range numH {
		if flags&1 == 0 {
			lsb[i] = r.i16()
		} else {
			lsb[i] = xMins[i]
		}
	}
	for i := numH; i < numGlyphs; i++ {
		if flags&2 == 0 {
			lsb[i] = r.i16()
		} else {
			lsb[i] = xMins[i]
		}
	}
	if r.bad {
		return nil, errFormat
	}
	be := binary.BigEndian
	var out []byte
	for i := range numGlyphs {
		if i < numH {
			out = be.AppendUint16(out, uint16(adv[i]))
		}
		out = be.AppendUint16(out, uint16(int16(lsb[i])))
	}
	return out, nil
}
