// Package webfont decodes the font files of @font-face rules: TrueType
// and OpenType (sfnt) files as they are, WOFF and WOFF2 files to sfnt.
package webfont

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"io"
	"sort"

	tsfont "github.com/go-text/typesetting/font"
)

// Limits on what a font file may decode to.
const (
	maxSize   = 64 << 20
	maxTables = 512
)

var errFormat = errors.New("webfont: not a valid font file")

// Decode returns the font in data as an sfnt (TrueType or OpenType) file.
// It fails when data is not a font, or not one that can be drawn.
func Decode(data []byte) ([]byte, error) {
	if len(data) < 12 {
		return nil, errFormat
	}
	var out []byte
	var err error
	switch string(data[:4]) {
	case "wOFF":
		out, err = decodeWOFF(data)
	case "wOF2":
		out, err = decodeWOFF2(data)
	case "\x00\x01\x00\x00", "true", "OTTO":
		out = data
	case "ttcf":
		if _, err := tsfont.ParseTTC(bytes.NewReader(data)); err != nil {
			return nil, err
		}
		return data, nil
	default:
		return nil, errFormat
	}
	if err != nil {
		return nil, err
	}
	if _, err := tsfont.ParseTTF(bytes.NewReader(out)); err != nil {
		return nil, err
	}
	return out, nil
}

// table is a table of an sfnt file being built.
type table struct {
	tag  uint32
	data []byte
}

// buildSFNT writes an sfnt file with the tables.
func buildSFNT(flavor uint32, tables []table) []byte {
	sort.Slice(tables, func(i, j int) bool { return tables[i].tag < tables[j].tag })
	n := len(tables)
	es, sr := 0, 1
	for sr*2 <= n {
		sr *= 2
		es++
	}
	size := 12 + 16*n
	for _, t := range tables {
		size += (len(t.data) + 3) &^ 3
	}
	out := make([]byte, 12+16*n, size)
	be := binary.BigEndian
	be.PutUint32(out[0:], flavor)
	be.PutUint16(out[4:], uint16(n))
	be.PutUint16(out[6:], uint16(sr*16))
	be.PutUint16(out[8:], uint16(es))
	be.PutUint16(out[10:], uint16(n*16-sr*16))
	for i, t := range tables {
		rec := out[12+16*i:]
		be.PutUint32(rec[0:], t.tag)
		be.PutUint32(rec[4:], checksum(t.data))
		be.PutUint32(rec[8:], uint32(len(out)))
		be.PutUint32(rec[12:], uint32(len(t.data)))
		out = append(out, t.data...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	return out
}

func checksum(b []byte) uint32 {
	var sum uint32
	for i := 0; i < len(b); i += 4 {
		var w [4]byte
		copy(w[:], b[i:])
		sum += binary.BigEndian.Uint32(w[:])
	}
	return sum
}

// decodeWOFF decodes a WOFF 1.0 file.
func decodeWOFF(data []byte) ([]byte, error) {
	be := binary.BigEndian
	if len(data) < 44 {
		return nil, errFormat
	}
	flavor := be.Uint32(data[4:])
	if int(be.Uint32(data[8:])) != len(data) {
		return nil, errFormat
	}
	n := int(be.Uint16(data[12:]))
	if n == 0 || n > maxTables || 44+20*n > len(data) {
		return nil, errFormat
	}
	total := 0
	var tables []table
	for i := range n {
		e := data[44+20*i:]
		tag, off, clen, olen := be.Uint32(e), int(be.Uint32(e[4:])), int(be.Uint32(e[8:])), int(be.Uint32(e[12:]))
		if off < 0 || clen < 0 || off+clen > len(data) || off+clen < off || clen > olen || olen > maxSize {
			return nil, errFormat
		}
		if total += olen; total > maxSize {
			return nil, errFormat
		}
		raw := data[off : off+clen]
		if clen < olen {
			zr, err := zlib.NewReader(bytes.NewReader(raw))
			if err != nil {
				return nil, err
			}
			buf := make([]byte, olen)
			if _, err := io.ReadFull(zr, buf); err != nil {
				return nil, err
			}
			raw = buf
		}
		tables = append(tables, table{tag, raw})
	}
	return buildSFNT(flavor, tables), nil
}

// Rename returns an sfnt font with its name table replaced by one that
// names it family, so that it can be installed for the process without
// clashing with an installed font of the same name. A collection is not
// renamed.
func Rename(data []byte, family string) ([]byte, error) {
	be := binary.BigEndian
	if len(data) < 12 || string(data[:4]) == "ttcf" {
		return nil, errFormat
	}
	n := int(be.Uint16(data[4:]))
	if 12+16*n > len(data) {
		return nil, errFormat
	}
	var tables []table
	for i := range n {
		rec := data[12+16*i:]
		tag := be.Uint32(rec)
		if tag == tagOf("name") {
			continue
		}
		off, l := int(be.Uint32(rec[8:])), int(be.Uint32(rec[12:]))
		if off < 0 || l < 0 || off+l > len(data) || off+l < off {
			return nil, errFormat
		}
		t := data[off : off+l]
		if tag == tagHead && l >= 12 {
			// The checksum adjustment is computed again below, with it
			// zero in the checksum of the table.
			t = append([]byte(nil), t...)
			be.PutUint32(t[8:], 0)
		}
		tables = append(tables, table{tag, t})
	}
	// The names in UTF-16 for Windows, English: family, subfamily, unique
	// name, full name and PostScript name: the names that Firefox writes
	// when it renames a font for GDI.
	names := []struct {
		id uint16
		s  string
	}{{1, family}, {2, "Regular"}, {3, family}, {4, family}, {6, family}}
	var strs []byte
	nt := be.AppendUint16(nil, 0)
	nt = be.AppendUint16(nt, uint16(len(names)))
	nt = be.AppendUint16(nt, uint16(6+12*len(names)))
	for _, nm := range names {
		var u []byte
		for _, r := range nm.s {
			if r > 0xffff {
				r = '_'
			}
			u = be.AppendUint16(u, uint16(r))
		}
		for _, v := range []uint16{3, 1, 0x409, nm.id, uint16(len(u)), uint16(len(strs))} {
			nt = be.AppendUint16(nt, v)
		}
		strs = append(strs, u...)
	}
	tables = append(tables, table{tagOf("name"), append(nt, strs...)})
	out := buildSFNT(be.Uint32(data), tables)
	// The checksum of the whole file, which the new name table changes,
	// goes in the head table.
	if head := Table(out, "head"); len(head) >= 12 {
		be.PutUint32(head[8:], 0xb1b0afba-checksum(out))
	}
	return out, nil
}

// Info is what the OS/2 table of a font says about its style.
type Info struct {
	Weight int     // 1 to 1000, 0 when not known
	Width  float64 // in percent, 0 when not known
	Italic bool
	// The ranges of the wght, wdth and slnt axes of a variable font; zero
	// when it has none.
	WeightRange, WidthRange, SlantRange [2]float64
}

// widthClasses are the percentages of usWidthClass 1 to 9.
var widthClasses = [9]float64{50, 62.5, 75, 87.5, 100, 112.5, 125, 150, 200}

// ReadInfo reads the weight, width and slant of an sfnt font.
func ReadInfo(data []byte) Info {
	var info Info
	os2 := Table(data, "OS/2")
	if len(os2) >= 64 {
		be := binary.BigEndian
		if w := int(be.Uint16(os2[4:])); w >= 1 && w <= 1000 {
			info.Weight = w
		}
		if c := int(be.Uint16(os2[6:])); c >= 1 && c <= 9 {
			info.Width = widthClasses[c-1]
		}
		info.Italic = be.Uint16(os2[62:])&1 != 0
	}
	if fvar := Table(data, "fvar"); len(fvar) >= 16 {
		be := binary.BigEndian
		off, n, size := int(be.Uint16(fvar[4:])), int(be.Uint16(fvar[8:])), int(be.Uint16(fvar[10:]))
		for i := range n {
			a := off + i*size
			if size < 20 || a+20 > len(fvar) {
				break
			}
			fx := func(o int) float64 { return float64(int32(be.Uint32(fvar[a+o:]))) / 65536 }
			r := [2]float64{fx(4), fx(12)}
			switch string(fvar[a : a+4]) {
			case "wght":
				info.WeightRange = r
			case "wdth":
				info.WidthRange = r
			case "slnt":
				info.SlantRange = r
			}
		}
	}
	return info
}

// Table returns the table with the tag of an sfnt font, or nil.
func Table(data []byte, tag string) []byte {
	be := binary.BigEndian
	if len(data) < 12 || len(tag) != 4 {
		return nil
	}
	n := int(be.Uint16(data[4:]))
	for i := range n {
		rec := 12 + 16*i
		if rec+16 > len(data) {
			return nil
		}
		if string(data[rec:rec+4]) == tag {
			off, l := int(be.Uint32(data[rec+8:])), int(be.Uint32(data[rec+12:]))
			if off < 0 || l < 0 || off+l > len(data) || off+l < off {
				return nil
			}
			return data[off : off+l]
		}
	}
	return nil
}
