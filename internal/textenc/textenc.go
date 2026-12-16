// Package textenc implements the Encoding Standard of the WHATWG
// (https://encoding.spec.whatwg.org/): the labels of the encodings, and
// decoders and encoders for them. UTF-8, UTF-16 and the replacement
// encoding are its own; the legacy encodings come from golang.org/x/text.
package textenc

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/transform"
)

// ErrInvalid is returned by a fatal decoder for input that is not valid
// in its encoding.
var ErrInvalid = errors.New("the data is not valid in the encoding")

// Lookup returns the name of the encoding with the label, as the
// Encoding Standard spells it ("UTF-8", "Shift_JIS", "windows-1252"),
// and whether there is one.
func Lookup(label string) (string, bool) {
	label = strings.Trim(label, "\t\n\f\r ")
	// ASCII lowercase: the Kelvin sign is no k here.
	b := []byte(label)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	name, ok := labels[string(b)]
	return name, ok
}

// xtext returns the decoder and encoder of golang.org/x/text for a
// legacy encoding.
func xtext(name string) encoding.Encoding {
	e, err := htmlindex.Get(strings.ToLower(name))
	if err != nil {
		return nil
	}
	return e
}

// A Decoder decodes bytes in an encoding, in chunks if need be.
type Decoder struct {
	name      string
	fatal     bool
	ignoreBOM bool
	bomSeen   bool
	started   bool // output was written, so a BOM is no longer stripped

	// UTF-8
	needed, seen int
	cp           rune
	lower, upper byte
	// UTF-16
	lead      int  // a byte of a code unit, or -1
	surrogate rune // a lead surrogate, or 0
	// replacement
	replaced bool
	// single-byte encodings
	sb *[128]uint16
	// multi-byte encodings
	h handler
	// x/text
	t       transform.Transformer
	pending []byte
}

// NewDecoder returns a decoder for the encoding by name (as Lookup
// returns it). A fatal decoder fails on errors rather than replacing
// them; one that ignores the BOM keeps a byte order mark at the start.
func NewDecoder(name string, fatal, ignoreBOM bool) *Decoder {
	d := &Decoder{name: name, fatal: fatal, ignoreBOM: ignoreBOM}
	d.Reset()
	return d
}

// Reset starts the decoder over.
func (d *Decoder) Reset() {
	*d = Decoder{name: d.name, fatal: d.fatal, ignoreBOM: d.ignoreBOM, lower: 0x80, upper: 0xbf, lead: -1}
	switch d.name {
	case "UTF-8", "UTF-16LE", "UTF-16BE", "replacement", "x-user-defined":
	default:
		if d.sb = singleByteIndex(d.name); d.sb != nil {
			return
		}
		if d.h = newHandler(d.name); d.h != nil {
			return
		}
		if e := xtext(d.name); e != nil {
			d.t = e.NewDecoder()
		}
	}
}

// Decode decodes a chunk of input. With stream set, more input follows,
// so a sequence cut at the end waits for the next chunk; else the input
// ends and the decoder is reset for new input. A fatal decoder returns
// ErrInvalid for invalid input, and is reset.
func (d *Decoder) Decode(b []byte, stream bool) (string, error) {
	var out []rune
	bad := false
	emit := func(r rune) {
		if r == 0xfffd && !bad && d.fatal {
			bad = true
		}
		out = append(out, r)
	}
	switch d.name {
	case "UTF-8":
		for _, c := range b {
			d.utf8Byte(c, emit)
		}
		if !stream && d.needed != 0 {
			d.needed = 0
			emit(0xfffd)
		}
	case "UTF-16LE", "UTF-16BE":
		be := d.name == "UTF-16BE"
		for _, c := range b {
			if d.lead < 0 {
				d.lead = int(c)
				continue
			}
			var unit rune
			if be {
				unit = rune(d.lead)<<8 | rune(c)
			} else {
				unit = rune(c)<<8 | rune(d.lead)
			}
			d.lead = -1
			if d.surrogate != 0 {
				lead := d.surrogate
				d.surrogate = 0
				if unit >= 0xdc00 && unit <= 0xdfff {
					emit(0x10000 + (lead-0xd800)<<10 + (unit - 0xdc00))
					continue
				}
				emit(0xfffd)
			}
			switch {
			case unit >= 0xd800 && unit <= 0xdbff:
				d.surrogate = unit
			case unit >= 0xdc00 && unit <= 0xdfff:
				emit(0xfffd)
			default:
				emit(unit)
			}
		}
		if !stream && (d.lead >= 0 || d.surrogate != 0) {
			d.lead, d.surrogate = -1, 0
			emit(0xfffd)
		}
	case "x-user-defined":
		for _, c := range b {
			if c < 0x80 {
				emit(rune(c))
			} else {
				emit(0xf780 + rune(c) - 0x80)
			}
		}
	case "replacement":
		if len(b) > 0 && !d.replaced {
			d.replaced = true
			emit(0xfffd)
		}
	default:
		if d.sb != nil {
			for _, c := range b {
				switch {
				case c < 0x80:
					emit(rune(c))
				case d.sb[c-0x80] == 0:
					emit(0xfffd)
				default:
					emit(rune(d.sb[c-0x80]))
				}
			}
			break
		}
		if d.h != nil {
			queue := make([]int, 0, len(b)+1)
			for _, c := range b {
				queue = append(queue, int(c))
			}
			if !stream {
				queue = append(queue, eoq)
			}
			// What the decoder gives back goes first.
			var front []int
			prepend := func(bs ...int) { front = append(append([]int(nil), bs...), front...) }
			emitOK := func(r rune) { out = append(out, r) }
			for len(front) > 0 || len(queue) > 0 {
				var c int
				if len(front) > 0 {
					c, front = front[0], front[1:]
				} else {
					c, queue = queue[0], queue[1:]
				}
				if !d.h.handle(c, emitOK, prepend) {
					if d.fatal {
						bad = true
						break
					}
					out = append(out, 0xfffd)
				}
			}
			break
		}
		if d.t == nil {
			return "", errors.New("unknown encoding " + d.name)
		}
		src := append(d.pending, b...)
		d.pending = nil
		dst := make([]byte, 4*len(src)+16)
		var res []byte
		for {
			n, m, err := d.t.Transform(dst, src, !stream)
			res = append(res, dst[:n]...)
			src = src[m:]
			if err == transform.ErrShortDst {
				continue
			}
			if err == transform.ErrShortSrc && stream {
				d.pending = append([]byte(nil), src...)
			}
			break
		}
		for _, r := range string(res) {
			emit(r)
		}
	}
	if bad {
		d.Reset()
		return "", ErrInvalid
	}
	if !d.ignoreBOM && !d.started && len(out) > 0 {
		switch d.name {
		case "UTF-8", "UTF-16LE", "UTF-16BE":
			if out[0] == 0xfeff {
				out = out[1:]
			}
		}
		d.started = true
	}
	s := string(out)
	if !stream {
		d.Reset()
	}
	return s, nil
}

// utf8Byte is the UTF-8 decoder of the Encoding Standard, for one byte.
func (d *Decoder) utf8Byte(c byte, emit func(rune)) {
	if d.needed == 0 {
		switch {
		case c < 0x80:
			emit(rune(c))
		case c >= 0xc2 && c <= 0xdf:
			d.needed, d.cp = 1, rune(c&0x1f)
		case c >= 0xe0 && c <= 0xef:
			if c == 0xe0 {
				d.lower = 0xa0
			} else if c == 0xed {
				d.upper = 0x9f
			}
			d.needed, d.cp = 2, rune(c&0xf)
		case c >= 0xf0 && c <= 0xf4:
			if c == 0xf0 {
				d.lower = 0x90
			} else if c == 0xf4 {
				d.upper = 0x8f
			}
			d.needed, d.cp = 3, rune(c&7)
		default:
			emit(0xfffd)
		}
		return
	}
	if c < d.lower || c > d.upper {
		d.needed, d.seen, d.cp, d.lower, d.upper = 0, 0, 0, 0x80, 0xbf
		emit(0xfffd)
		d.utf8Byte(c, emit)
		return
	}
	d.lower, d.upper = 0x80, 0xbf
	d.cp = d.cp<<6 | rune(c&0x3f)
	d.seen++
	if d.seen == d.needed {
		emit(d.cp)
		d.needed, d.seen, d.cp = 0, 0, 0
	}
}

// DecodeUTF8 decodes UTF-8 as the Encoding Standard does, each invalid
// sequence replaced by U+FFFD, with a byte order mark at the start
// removed when bom is set.
func DecodeUTF8(b []byte, bom bool) string {
	if utf8.Valid(b) {
		s := string(b)
		if bom {
			s = strings.TrimPrefix(s, "\ufeff")
		}
		return s
	}
	s, _ := NewDecoder("UTF-8", false, !bom).Decode(b, false)
	return s
}

// Decode decodes all of b in the encoding by name, with errors replaced
// and a BOM stripped.
func Decode(b []byte, name string) string {
	s, _ := NewDecoder(name, false, false).Decode(b, false)
	return s
}

// OutputEncoding is the encoding that forms and URLs encode in for a
// document in the encoding name: UTF-8 for UTF-16 and replacement.
func OutputEncoding(name string) string {
	switch name {
	case "replacement", "UTF-16BE", "UTF-16LE":
		return "UTF-8"
	}
	return name
}

// An Encoder encodes text in an encoding, as forms and URLs do: it hands
// the bytes to out, and each character that the encoding does not have
// to unencodable, which writes what stands for it.
type Encoder func(s string, out func([]byte), unencodable func(rune))

// NewEncoder returns the encoder for the encoding by name; nil for
// UTF-8, or for an encoding that has none.
func NewEncoder(name string) Encoder {
	name = OutputEncoding(name)
	if name == "UTF-8" {
		return nil
	}
	if name == "x-user-defined" {
		return func(s string, out func([]byte), unencodable func(rune)) {
			for _, r := range s {
				switch {
				case r < 0x80:
					out([]byte{byte(r)})
				case r >= 0xf780 && r <= 0xf7ff:
					out([]byte{byte(r - 0xf780 + 0x80)})
				default:
					unencodable(r)
				}
			}
		}
	}
	if idx := singleByteIndex(name); idx != nil {
		rev := map[rune]byte{}
		for i, r := range idx {
			if r != 0 {
				rev[rune(r)] = byte(i + 0x80)
			}
		}
		return func(s string, out func([]byte), unencodable func(rune)) {
			for _, r := range s {
				if r < 0x80 {
					out([]byte{byte(r)})
				} else if b, ok := rev[r]; ok {
					out([]byte{b})
				} else {
					unencodable(r)
				}
			}
		}
	}
	switch name {
	case "ISO-2022-JP":
		return iso2022JPEncoder
	case "Shift_JIS":
		return sjisEncoder
	case "Big5":
		return big5Encoder
	}
	e := xtext(name)
	if e == nil {
		return nil
	}
	// The other multi-byte encoders keep no state: a character at a time.
	return func(s string, out func([]byte), unencodable func(rune)) {
		t := e.NewEncoder()
		for _, r := range s {
			if r < 0x80 {
				out([]byte{byte(r)})
				continue
			}
			// Where the Encoding Standard differs from x/text.
			switch name {
			case "gb18030", "GBK":
				if r == 0xe5e5 {
					unencodable(r)
					continue
				}
				if b, ok := gbPUABytes(r); ok {
					out(b)
					continue
				}
				if b, ok := gbChangeBytes(r); ok {
					out(b)
					continue
				}
				if r == 0xe7c7 && name == "gb18030" {
					out([]byte{0x81, 0x35, 0xf4, 0x37})
					continue
				}
			case "EUC-JP":
				switch r {
				case 0xa5:
					out([]byte{0x5c})
					continue
				case 0x203e:
					out([]byte{0x7e})
					continue
				case 0x2212:
					r = 0xff0d
				}
			}
			b, err := t.Bytes([]byte(string(r)))
			switch {
			case err != nil, len(b) == 0,
				name == "EUC-JP" && b[0] == 0x8f: // not JIS X 0212
				unencodable(r)
			default:
				out(b)
			}
		}
	}
}

// EncodeHTML encodes s with an Encoder, with the characters it cannot
// encode written as HTML numeric character references; UTF-8 when enc is
// nil.
func EncodeHTML(enc Encoder, s string) []byte {
	if enc == nil {
		return []byte(s)
	}
	var b []byte
	enc(s, func(p []byte) { b = append(b, p...) }, func(r rune) { b = append(b, "&#"+strconv.Itoa(int(r))+";"...) })
	return b
}

// singleByteIndex returns the index of a single-byte encoding, or nil.
func singleByteIndex(name string) *[128]uint16 {
	if name == "ISO-8859-8-I" {
		name = "ISO-8859-8"
	}
	return singleByte[name]
}
