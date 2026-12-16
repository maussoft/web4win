package textenc

import (
	"sync"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/width"
)

// This file has the decoders of the legacy multi-byte encodings, as the
// Encoding Standard writes them: how they treat errors, which bytes they
// take again after one, and what they keep between chunks. The indexes
// they look the code points up in come from the decoders of x/text, one
// pair of bytes at a time.

const eoq = -1 // the end of the queue

// A handler is the decoder of an encoding as the Encoding Standard has
// it: it takes a byte or eoq, writes code points with emit, gives bytes
// back to the queue with prepend, and reports false for an error.
type handler interface {
	handle(b int, emit func(rune), prepend func(...int)) bool
}

func isASCII(b int) bool { return b >= 0 && b < 0x80 }

// index is a table of code points by pointer, 0 for none, made once.
type index struct {
	once  sync.Once
	size  int
	bytes func(ptr int) []byte // the bytes of a pointer, for x/text
	enc   encoding.Encoding
	table []rune
}

func (x *index) get(ptr int) rune {
	x.once.Do(func() {
		x.table = make([]rune, x.size)
		d := x.enc.NewDecoder()
		for p := range x.table {
			out, err := d.Bytes(x.bytes(p))
			if err != nil || len(out) == 0 {
				continue
			}
			if r, _ := utf8.DecodeRune(out); r != utf8.RuneError {
				x.table[p] = r
			}
		}
	})
	if ptr < 0 || ptr >= len(x.table) {
		return 0
	}
	return x.table[ptr]
}

var (
	big5Index = &index{size: (0xff - 0x81) * 157, enc: traditionalchinese.Big5, bytes: func(p int) []byte {
		t := p % 157
		if t < 0x3f {
			t += 0x40
		} else {
			t += 0x62
		}
		return []byte{byte(p/157 + 0x81), byte(t)}
	}}
	eucKRIndex = &index{size: (0xff - 0x81) * 190, enc: korean.EUCKR, bytes: func(p int) []byte {
		return []byte{byte(p/190 + 0x81), byte(p%190 + 0x41)}
	}}
	// jis0208 as EUC-JP has it, for EUC-JP and ISO-2022-JP.
	jis0208Index = &index{size: 94 * 94, enc: japanese.EUCJP, bytes: func(p int) []byte {
		return []byte{byte(p/94 + 0xa1), byte(p%94 + 0xa1)}
	}}
	jis0212Index = &index{size: 94 * 94, enc: japanese.EUCJP, bytes: func(p int) []byte {
		return []byte{0x8f, byte(p/94 + 0xa1), byte(p%94 + 0xa1)}
	}}
	// jis0208 as Shift_JIS has it, with the pointers past 94 * 94.
	sjisIndex = &index{size: (0xfd - 0xc1) * 188, enc: japanese.ShiftJIS, bytes: func(p int) []byte {
		lead, t := p/188, p%188
		if lead < 0xa0-0x81 {
			lead += 0x81
		} else {
			lead += 0xc1
		}
		if t < 0x3f {
			t += 0x40
		} else {
			t += 0x41
		}
		return []byte{byte(lead), byte(t)}
	}}
	gbIndex = &index{size: (0xff - 0x81) * 190, enc: simplifiedchinese.GB18030, bytes: func(p int) []byte {
		t := p % 190
		if t < 0x3f {
			t += 0x40
		} else {
			t += 0x41
		}
		return []byte{byte(p/190 + 0x81), byte(t)}
	}}
)

// gbChanges are where index gb18030 differs from x/text: the mappings of
// GB18030-2022 (whatwg/encoding#336) and ones x/text leaves out.
var gbChanges = map[int]rune{}

func init() {
	for b, r := range map[[2]byte]rune{
		{0xa6, 0xd9}: 0xfe10, {0xa6, 0xda}: 0xfe12, {0xa6, 0xdb}: 0xfe11, {0xa6, 0xdc}: 0xfe13, {0xa6, 0xdd}: 0xfe14,
		{0xa6, 0xde}: 0xfe15, {0xa6, 0xdf}: 0xfe16, {0xa6, 0xec}: 0xfe17, {0xa6, 0xed}: 0xfe18, {0xa6, 0xf3}: 0xfe19,
		{0xfe, 0x59}: 0x9fb4, {0xfe, 0x61}: 0x9fb5, {0xfe, 0x66}: 0x9fb6, {0xfe, 0x67}: 0x9fb7, {0xfe, 0x6d}: 0x9fb8,
		{0xfe, 0x7e}: 0x9fb9, {0xfe, 0x90}: 0x9fba, {0xfe, 0xa0}: 0x9fbb, {0xa8, 0xbc}: 0x1e3f,
	} {
		off := 0x40
		if b[1] >= 0x7f {
			off = 0x41
		}
		gbChanges[int(b[0]-0x81)*190+int(b[1])-off] = r
	}
}

// gbRanges is the index gb18030 ranges code point of a pointer, or 0.
func gbRanges(p int) rune {
	switch {
	case p == 7457:
		return 0xe7c7
	case p > 39419 && p < 189000 || p > 1237575:
		return 0
	case p >= 189000:
		return 0x10000 + rune(p-189000)
	}
	// x/text has the table of ranges.
	b := []byte{byte(p/12600 + 0x81), byte(p/1260%10 + 0x30), byte(p/10%126 + 0x81), byte(p%10 + 0x30)}
	out, err := simplifiedchinese.GB18030.NewDecoder().Bytes(b)
	if err != nil {
		return 0
	}
	r, _ := utf8.DecodeRune(out)
	return r
}

type gb18030Decoder struct{ first, second, third int }

func (d *gb18030Decoder) handle(b int, emit func(rune), prepend func(...int)) bool {
	if b == eoq {
		if d.first|d.second|d.third != 0 {
			*d = gb18030Decoder{}
			return false
		}
		return true
	}
	if d.third != 0 {
		if b < 0x30 || b > 0x39 {
			prepend(d.second, d.third, b)
			*d = gb18030Decoder{}
			return false
		}
		r := gbRanges((((d.first-0x81)*10+d.second-0x30)*126+d.third-0x81)*10 + b - 0x30)
		*d = gb18030Decoder{}
		if r == 0 {
			return false
		}
		emit(r)
		return true
	}
	if d.second != 0 {
		if b >= 0x81 && b <= 0xfe {
			d.third = b
			return true
		}
		prepend(d.second, b)
		d.first, d.second = 0, 0
		return false
	}
	if d.first != 0 {
		if b >= 0x30 && b <= 0x39 {
			d.second = b
			return true
		}
		lead := d.first
		d.first = 0
		off := 0x40
		if b >= 0x7f {
			off = 0x41
		}
		var r rune
		if b >= 0x40 && b <= 0x7e || b >= 0x80 && b <= 0xfe {
			p := (lead-0x81)*190 + b - off
			if c, ok := gbChanges[p]; ok {
				r = c
			} else {
				r = gbIndex.get(p)
				if r == 0 {
					r = gbPUA(lead, b)
				}
			}
		}
		if r != 0 {
			emit(r)
			return true
		}
		if isASCII(b) {
			prepend(b)
		}
		return false
	}
	switch {
	case isASCII(b):
		emit(rune(b))
	case b == 0x80:
		emit(0x20ac)
	case b >= 0x81 && b <= 0xfe:
		d.first = b
	default:
		return false
	}
	return true
}

type big5Decoder struct{ lead int }

func (d *big5Decoder) handle(b int, emit func(rune), prepend func(...int)) bool {
	if b == eoq {
		if d.lead != 0 {
			d.lead = 0
			return false
		}
		return true
	}
	if d.lead != 0 {
		lead := d.lead
		d.lead = 0
		off := 0x40
		if b >= 0x7f {
			off = 0x62
		}
		if b >= 0x40 && b <= 0x7e || b >= 0xa1 && b <= 0xfe {
			p := (lead-0x81)*157 + b - off
			switch p {
			case 1133:
				emit(0xca)
				emit(0x304)
				return true
			case 1135:
				emit(0xca)
				emit(0x30c)
				return true
			case 1164:
				emit(0xea)
				emit(0x304)
				return true
			case 1166:
				emit(0xea)
				emit(0x30c)
				return true
			}
			if r := big5Index.get(p); r != 0 {
				emit(r)
				return true
			}
		}
		if isASCII(b) {
			prepend(b)
		}
		return false
	}
	switch {
	case isASCII(b):
		emit(rune(b))
	case b >= 0x81 && b <= 0xfe:
		d.lead = b
	default:
		return false
	}
	return true
}

type eucKRDecoder struct{ lead int }

func (d *eucKRDecoder) handle(b int, emit func(rune), prepend func(...int)) bool {
	if b == eoq {
		if d.lead != 0 {
			d.lead = 0
			return false
		}
		return true
	}
	if d.lead != 0 {
		lead := d.lead
		d.lead = 0
		if b >= 0x41 && b <= 0xfe {
			if r := eucKRIndex.get((lead-0x81)*190 + b - 0x41); r != 0 {
				emit(r)
				return true
			}
		}
		if isASCII(b) {
			prepend(b)
		}
		return false
	}
	switch {
	case isASCII(b):
		emit(rune(b))
	case b >= 0x81 && b <= 0xfe:
		d.lead = b
	default:
		return false
	}
	return true
}

type sjisDecoder struct{ lead int }

func (d *sjisDecoder) handle(b int, emit func(rune), prepend func(...int)) bool {
	if b == eoq {
		if d.lead != 0 {
			d.lead = 0
			return false
		}
		return true
	}
	if d.lead != 0 {
		lead := d.lead
		d.lead = 0
		off, leadOff := 0x40, 0x81
		if b >= 0x7f {
			off = 0x41
		}
		if lead >= 0xa0 {
			leadOff = 0xc1
		}
		if b >= 0x40 && b <= 0x7e || b >= 0x80 && b <= 0xfc {
			p := (lead-leadOff)*188 + b - off
			if p >= 8836 && p <= 10715 {
				emit(0xe000 - 8836 + rune(p))
				return true
			}
			if r := sjisIndex.get(p); r != 0 {
				emit(r)
				return true
			}
		}
		if isASCII(b) {
			prepend(b)
		}
		return false
	}
	switch {
	case isASCII(b) || b == 0x80:
		emit(rune(b))
	case b >= 0xa1 && b <= 0xdf:
		emit(0xff61 - 0xa1 + rune(b))
	case b >= 0x81 && b <= 0x9f || b >= 0xe0 && b <= 0xfc:
		d.lead = b
	default:
		return false
	}
	return true
}

type eucJPDecoder struct {
	lead    int
	jis0212 bool
}

func (d *eucJPDecoder) handle(b int, emit func(rune), prepend func(...int)) bool {
	if b == eoq {
		if d.lead != 0 {
			d.lead = 0
			return false
		}
		return true
	}
	if d.lead == 0x8e && b >= 0xa1 && b <= 0xdf {
		d.lead = 0
		emit(0xff61 - 0xa1 + rune(b))
		return true
	}
	if d.lead == 0x8f && b >= 0xa1 && b <= 0xfe {
		d.jis0212 = true
		d.lead = b
		return true
	}
	if d.lead != 0 {
		lead := d.lead
		d.lead = 0
		var r rune
		if lead >= 0xa1 && lead <= 0xfe && b >= 0xa1 && b <= 0xfe {
			p := (lead-0xa1)*94 + b - 0xa1
			if d.jis0212 {
				r = jis0212Index.get(p)
			} else {
				r = jis0208Index.get(p)
			}
		}
		d.jis0212 = false
		if r != 0 {
			emit(r)
			return true
		}
		if isASCII(b) {
			prepend(b)
		}
		return false
	}
	switch {
	case isASCII(b):
		emit(rune(b))
	case b == 0x8e || b == 0x8f || b >= 0xa1 && b <= 0xfe:
		d.lead = b
	default:
		return false
	}
	return true
}

// The states of ISO-2022-JP.
const (
	isoASCII = iota
	isoRoman
	isoKatakana
	isoLead
	isoTrail
	isoEscapeStart
	isoEscape
)

type iso2022JPDecoder struct {
	state, outState, lead int
	output                bool
}

func (d *iso2022JPDecoder) handle(b int, emit func(rune), prepend func(...int)) bool {
	switch d.state {
	case isoASCII, isoRoman:
		switch {
		case b == 0x1b:
			d.state = isoEscapeStart
		case b == eoq:
		case d.state == isoRoman && b == 0x5c:
			d.output = false
			emit(0xa5)
		case d.state == isoRoman && b == 0x7e:
			d.output = false
			emit(0x203e)
		case isASCII(b) && b != 0x0e && b != 0x0f:
			d.output = false
			emit(rune(b))
		default:
			d.output = false
			return false
		}
	case isoKatakana:
		switch {
		case b == 0x1b:
			d.state = isoEscapeStart
		case b == eoq:
		case b >= 0x21 && b <= 0x5f:
			d.output = false
			emit(0xff61 - 0x21 + rune(b))
		default:
			d.output = false
			return false
		}
	case isoLead:
		switch {
		case b == 0x1b:
			d.state = isoEscapeStart
		case b == eoq:
		case b >= 0x21 && b <= 0x7e:
			d.output = false
			d.lead = b
			d.state = isoTrail
		default:
			d.output = false
			return false
		}
	case isoTrail:
		switch {
		case b == 0x1b:
			d.state = isoEscapeStart
			return false
		case b >= 0x21 && b <= 0x7e:
			d.state = isoLead
			r := jis0208Index.get((d.lead-0x21)*94 + b - 0x21)
			if r == 0 {
				return false
			}
			emit(r)
		case b == eoq:
			d.state = isoLead
			prepend(b)
			return false
		default:
			d.state = isoLead
			return false
		}
	case isoEscapeStart:
		if b == 0x24 || b == 0x28 {
			d.lead = b
			d.state = isoEscape
			return true
		}
		prepend(b)
		d.output = false
		d.state = d.outState
		return false
	case isoEscape:
		lead := d.lead
		d.lead = 0
		st := -1
		switch {
		case lead == 0x28 && b == 0x42:
			st = isoASCII
		case lead == 0x28 && b == 0x4a:
			st = isoRoman
		case lead == 0x28 && b == 0x49:
			st = isoKatakana
		case lead == 0x24 && (b == 0x40 || b == 0x42):
			st = isoLead
		}
		if st >= 0 {
			d.state, d.outState = st, st
			out := d.output
			d.output = true
			return !out
		}
		prepend(lead, b)
		d.output = false
		d.state = d.outState
		return false
	}
	return true
}

// newHandler returns the decoder of a multi-byte encoding, or nil.
func newHandler(name string) handler {
	switch name {
	case "gb18030", "GBK":
		return &gb18030Decoder{}
	case "Big5":
		return &big5Decoder{}
	case "EUC-KR":
		return &eucKRDecoder{}
	case "Shift_JIS":
		return &sjisDecoder{}
	case "EUC-JP":
		return &eucJPDecoder{}
	case "ISO-2022-JP":
		return &iso2022JPDecoder{}
	}
	return nil
}

// jis0208Pointer returns the pointer of a code point in index jis0208,
// or -1, from the encoder of EUC-JP of x/text.
func jis0208Pointer(r rune) int {
	out, err := japanese.EUCJP.NewEncoder().Bytes([]byte(string(r)))
	if err != nil || len(out) != 2 || out[0] < 0xa1 || out[1] < 0xa1 {
		return -1
	}
	return int(out[0]-0xa1)*94 + int(out[1]-0xa1)
}

// iso2022JPEncoder is the encoder of ISO-2022-JP of the Encoding
// Standard.
func iso2022JPEncoder(s string, out func([]byte), unencodable func(rune)) {
	state := isoASCII
	const jis = isoLead
	queue := []rune(s)
	for len(queue) > 0 {
		r := queue[0]
		queue = queue[1:]
		if (state == isoASCII || state == isoRoman) && (r == 0x0e || r == 0x0f || r == 0x1b) {
			unencodable(0xfffd)
			continue
		}
		if state == isoASCII && r < 0x80 {
			out([]byte{byte(r)})
			continue
		}
		if state == isoRoman && (r < 0x80 && r != 0x5c && r != 0x7e || r == 0xa5 || r == 0x203e) {
			switch r {
			case 0xa5:
				out([]byte{0x5c})
			case 0x203e:
				out([]byte{0x7e})
			default:
				out([]byte{byte(r)})
			}
			continue
		}
		if r < 0x80 {
			queue = append([]rune{r}, queue...)
			state = isoASCII
			out([]byte{0x1b, 0x28, 0x42})
			continue
		}
		if r == 0xa5 || r == 0x203e {
			queue = append([]rune{r}, queue...)
			state = isoRoman
			out([]byte{0x1b, 0x28, 0x4a})
			continue
		}
		c := r
		if c == 0x2212 {
			c = 0xff0d
		}
		switch {
		case c == 0xff9e:
			c = 0x309b
		case c == 0xff9f:
			c = 0x309c
		case c >= 0xff61 && c <= 0xff9d:
			c = []rune(width.Widen.String(string(c)))[0]
		}
		p := jis0208Pointer(c)
		if p < 0 {
			if state == jis {
				queue = append([]rune{r}, queue...)
				state = isoASCII
				out([]byte{0x1b, 0x28, 0x42})
				continue
			}
			unencodable(r)
			continue
		}
		if state != jis {
			queue = append([]rune{r}, queue...)
			state = jis
			out([]byte{0x1b, 0x24, 0x42})
			continue
		}
		out([]byte{byte(p/94 + 0x21), byte(p%94 + 0x21)})
	}
	if state != isoASCII {
		out([]byte{0x1b, 0x28, 0x42})
	}
}

// reverse is the pointers of the code points of an index, made once.
type reverse struct {
	once sync.Once
	make func() map[rune]int
	m    map[rune]int
}

func (r *reverse) get(c rune) (int, bool) {
	r.once.Do(func() { r.m = r.make() })
	p, ok := r.m[c]
	return p, ok
}

// sjisPointers is index Shift_JIS pointer: the first pointer of a code
// point in index jis0208, without the pointers 8272 to 8835.
var sjisPointers = &reverse{make: func() map[rune]int {
	m := map[rune]int{}
	for p := 0; p < (0xfd-0xc1)*188; p++ {
		if p >= 8272 && p <= 8835 {
			continue
		}
		if c := sjisIndex.get(p); c != 0 {
			if _, ok := m[c]; !ok {
				m[c] = p
			}
		}
	}
	return m
}}

// big5Pointers is index Big5 pointer: the first pointer of a code point
// in index Big5 past the extensions of Hong Kong, the last for six.
var big5Pointers = &reverse{make: func() map[rune]int {
	m := map[rune]int{}
	for p := (0xa1 - 0x81) * 157; p < (0xff-0x81)*157; p++ {
		c := big5Index.get(p)
		if c == 0 {
			continue
		}
		switch c {
		case 0x2550, 0x255e, 0x2561, 0x256a, 0x5341, 0x5345:
			m[c] = p
		default:
			if _, ok := m[c]; !ok {
				m[c] = p
			}
		}
	}
	return m
}}

// sjisEncoder is the encoder of Shift_JIS of the Encoding Standard.
func sjisEncoder(s string, out func([]byte), unencodable func(rune)) {
	for _, r := range s {
		switch {
		case r < 0x80 || r == 0x80:
			out([]byte{byte(r)})
			continue
		case r == 0xa5:
			out([]byte{0x5c})
			continue
		case r == 0x203e:
			out([]byte{0x7e})
			continue
		case r >= 0xff61 && r <= 0xff9f:
			out([]byte{byte(r - 0xff61 + 0xa1)})
			continue
		}
		c := r
		if c == 0x2212 {
			c = 0xff0d
		}
		p, ok := sjisPointers.get(c)
		if !ok {
			unencodable(r)
			continue
		}
		lead, trail := p/188, p%188
		if lead < 0x1f {
			lead += 0x81
		} else {
			lead += 0xc1
		}
		if trail < 0x3f {
			trail += 0x40
		} else {
			trail += 0x41
		}
		out([]byte{byte(lead), byte(trail)})
	}
}

// big5Encoder is the encoder of Big5 of the Encoding Standard.
func big5Encoder(s string, out func([]byte), unencodable func(rune)) {
	for _, r := range s {
		if r < 0x80 {
			out([]byte{byte(r)})
			continue
		}
		p, ok := big5Pointers.get(r)
		if !ok {
			unencodable(r)
			continue
		}
		trail := p % 157
		if trail < 0x3f {
			trail += 0x40
		} else {
			trail += 0x62
		}
		out([]byte{byte(p/157 + 0x81), byte(trail)})
	}
}

// gbPUA is the code point in the Private Use Area of the user-defined
// areas of GB18030 that index gb18030 has and x/text leaves out, or 0.
func gbPUA(lead, trail int) rune {
	switch {
	case lead >= 0xaa && lead <= 0xaf && trail >= 0xa1 && trail <= 0xfe:
		return 0xe000 + rune((lead-0xaa)*94+trail-0xa1)
	case lead >= 0xf8 && lead <= 0xfe && trail >= 0xa1 && trail <= 0xfe:
		return 0xe234 + rune((lead-0xf8)*94+trail-0xa1)
	case lead >= 0xa1 && lead <= 0xa7 && trail >= 0x40 && trail <= 0xa0 && trail != 0x7f:
		t := trail - 0x40
		if trail > 0x7f {
			t--
		}
		return 0xe4c6 + rune((lead-0xa1)*96+t)
	}
	return 0
}

// gbPUABytes are the bytes of a code point of gbPUA.
func gbPUABytes(r rune) ([]byte, bool) {
	switch {
	case r >= 0xe000 && r < 0xe234:
		i := int(r - 0xe000)
		return []byte{byte(0xaa + i/94), byte(0xa1 + i%94)}, true
	case r >= 0xe234 && r < 0xe4c6:
		i := int(r - 0xe234)
		return []byte{byte(0xf8 + i/94), byte(0xa1 + i%94)}, true
	case r >= 0xe4c6 && r < 0xe4c6+7*96:
		i := int(r - 0xe4c6)
		t := 0x40 + i%96
		if t >= 0x7f {
			t++
		}
		return []byte{byte(0xa1 + i/96), byte(t)}, true
	}
	return nil, false
}

// gbOldPUA are the code points in the Private Use Area that the
// mappings of GB18030-2022 replaced, which still encode as before.
var gbOldPUA = map[rune][2]byte{
	0xe78d: {0xa6, 0xd9}, 0xe78e: {0xa6, 0xda}, 0xe78f: {0xa6, 0xdb}, 0xe790: {0xa6, 0xdc}, 0xe791: {0xa6, 0xdd},
	0xe792: {0xa6, 0xde}, 0xe793: {0xa6, 0xdf}, 0xe794: {0xa6, 0xec}, 0xe795: {0xa6, 0xed}, 0xe796: {0xa6, 0xf3},
	0xe81e: {0xfe, 0x59}, 0xe826: {0xfe, 0x61}, 0xe82b: {0xfe, 0x66}, 0xe82c: {0xfe, 0x67}, 0xe832: {0xfe, 0x6d},
	0xe843: {0xfe, 0x7e}, 0xe854: {0xfe, 0x90}, 0xe864: {0xfe, 0xa0},
}

// gbChangeBytes are the bytes of a code point of gbChanges or gbOldPUA.
func gbChangeBytes(r rune) ([]byte, bool) {
	if b, ok := gbOldPUA[r]; ok {
		return b[:], true
	}
	for p, c := range gbChanges {
		if c == r {
			t := p % 190
			if t < 0x3f {
				t += 0x40
			} else {
				t += 0x41
			}
			return []byte{byte(p/190 + 0x81), byte(t)}, true
		}
	}
	return nil, false
}
