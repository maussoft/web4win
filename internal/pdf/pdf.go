// Package pdf writes PDF files: pages of drawing operators, with the
// images, forms and graphics states that they use, the text on them as an
// invisible layer, so that it can be selected, searched and copied
// whatever draws it, and clickable links.
//
// The text is set in a font without glyphs, in which every character has
// the same width; each run of text is stretched to the width that it has
// where it is drawn.
package pdf

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// Page is a page of the document. Positions are in points (1/72 inch)
// from the bottom left of the page, as in PDF.
type Page struct {
	W, H float64 // the size of the page
	// Content holds the operators that draw the page, with the resources
	// that the writer gave names to. Its q and Q must match.
	Content []byte
	Texts   []Text
	Links   []Link
}

// Text is a run of text on a page.
type Text struct {
	X, Y  float64 // the start of the baseline
	Size  float64 // the height of the font: from the bottom of its descenders to the top of its ascenders
	Width float64 // the advance of the whole run
	Rot   int     // quarter turns clockwise, for vertical text
	Text  string
}

// Link is a clickable rectangle, X0, Y0 at the bottom left, that goes to
// URL, or with URL empty to Y on page DestPage (counted from 0) of the
// document.
type Link struct {
	X0, Y0, X1, Y1 float64
	URL            string
	DestPage       int
	DestY          float64
}

// Info is the information about the document.
type Info struct {
	Title    string
	Producer string
	Created  time.Time
}

// Writer writes a PDF file a page at a time.
type Writer struct {
	w       *bufio.Writer
	n       int64   // bytes written
	offsets []int64 // of each object, by number; 0 for one not written yet
	err     error
	pages   []int // the object numbers of the pages, as they are allocated
	nPages  int   // pages written
	// astral maps the characters outside the Basic Multilingual Plane
	// to the codes that stand for them in the text, which the
	// surrogates are not otherwise used for.
	astral map[rune]uint16
	// The resources that the pages and forms share, by name.
	xobjects []string
	states   map[string]string
	nGs      int
}

// The objects that are written at the start.
const (
	objCatalog = iota + 1
	objTree
	objFont
	objCIDFont
	objDescriptor
	objFontFile
	objCIDToGID
	objToUnicode
	objInfo
	objResources
	firstFree
)

// NewWriter starts a PDF file.
func NewWriter(w io.Writer) *Writer {
	pw := &Writer{w: bufio.NewWriterSize(w, 1<<16), offsets: make([]int64, firstFree), astral: map[rune]uint16{}, states: map[string]string{}}
	pw.printf("%%PDF-1.7\n%%\xe2\xe3\xcf\xd3\n")
	pw.writeFont()
	return pw
}

func (pw *Writer) printf(format string, a ...any) {
	if pw.err != nil {
		return
	}
	n, err := fmt.Fprintf(pw.w, format, a...)
	pw.n += int64(n)
	pw.err = err
}

func (pw *Writer) write(b []byte) {
	if pw.err != nil {
		return
	}
	n, err := pw.w.Write(b)
	pw.n += int64(n)
	pw.err = err
}

// alloc returns the number of a new object.
func (pw *Writer) alloc() int {
	pw.offsets = append(pw.offsets, 0)
	return len(pw.offsets) - 1
}

// begin starts object num.
func (pw *Writer) begin(num int) {
	pw.offsets[num] = pw.n
	pw.printf("%d 0 obj\n", num)
}

// object writes object num with the dictionary or other value v.
func (pw *Writer) object(num int, v string) {
	pw.begin(num)
	pw.printf("%s\nendobj\n", v)
}

// stream writes object num as a stream with the entries dict (without
// Length) and the data, compressed when compress is set.
func (pw *Writer) stream(num int, dict string, data []byte, compress bool) {
	if compress {
		var b bytes.Buffer
		z, _ := zlib.NewWriterLevel(&b, zlib.BestCompression)
		z.Write(data)
		z.Close()
		data = b.Bytes()
		dict += " /Filter /FlateDecode"
	}
	pw.begin(num)
	pw.printf("<<%s /Length %d >>\nstream\n", dict, len(data))
	pw.write(data)
	pw.printf("\nendstream\nendobj\n")
}

// pageRef returns the object number of page i, allocating it when
// needed, so that links can point to pages that are not written yet.
func (pw *Writer) pageRef(i int) int {
	for len(pw.pages) <= i {
		pw.pages = append(pw.pages, pw.alloc())
	}
	return pw.pages[i]
}

// AddPage writes a page.
func (pw *Writer) AddPage(p Page) error {
	idx := pw.nPages
	pw.nPages++
	num := pw.pageRef(idx)
	content := pw.alloc()
	var c bytes.Buffer
	c.WriteString("q\n")
	c.Write(p.Content)
	c.WriteString("\nQ\n")
	if len(p.Texts) > 0 {
		var t strings.Builder
		t.WriteString("BT 3 Tr\n")
		for _, x := range p.Texts {
			pw.text(&t, x)
		}
		t.WriteString("ET\n")
		c.WriteString(t.String())
	}
	pw.stream(content, "", c.Bytes(), true)
	var annots []string
	for _, l := range p.Links {
		a := pw.alloc()
		annots = append(annots, fmt.Sprintf("%d 0 R", a))
		var action string
		if l.URL != "" {
			action = "/A << /S /URI /URI " + literal(uriASCII(l.URL)) + " >>"
		} else {
			action = fmt.Sprintf("/Dest [%d 0 R /XYZ null %s null]", pw.pageRef(l.DestPage), Num(l.DestY))
		}
		pw.object(a, fmt.Sprintf("<< /Type /Annot /Subtype /Link /Rect [%s %s %s %s] /Border [0 0 0] %s >>",
			Num(l.X0), Num(l.Y0), Num(l.X1), Num(l.Y1), action))
	}
	dict := fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %s %s] /Resources %d 0 R /Contents %d 0 R",
		objTree, Num(p.W), Num(p.H), objResources, content)
	if len(annots) > 0 {
		dict += " /Annots [" + strings.Join(annots, " ") + "]"
	}
	pw.object(num, dict+" >>")
	return pw.err
}

// xobject names the external object num.
func (pw *Writer) xobject(prefix string, num int) string {
	name := fmt.Sprintf("%s%d", prefix, len(pw.xobjects))
	pw.xobjects = append(pw.xobjects, fmt.Sprintf("/%s %d 0 R", name, num))
	return "/" + name
}

// Form writes a form, an object of drawing operators that content draws
// with Do, with the bounding box bbox (x0, y0, x1, y1) in its space, and
// returns its name. A group form is a transparency group, which is
// isolated when isolated is set: what it draws is put together first,
// then on what is below it, with the opacity and blend mode of the
// graphics state it is drawn in.
func (pw *Writer) Form(content []byte, bbox [4]float64, group, isolated bool) (string, error) {
	num := pw.alloc()
	dict := fmt.Sprintf(" /Type /XObject /Subtype /Form /BBox [%s %s %s %s] /Resources %d 0 R",
		Num(bbox[0]), Num(bbox[1]), Num(bbox[2]), Num(bbox[3]), objResources)
	if group {
		dict += " /Group << /S /Transparency"
		if isolated {
			dict += " /I true"
		}
		dict += " >>"
	}
	pw.stream(num, dict, content, true)
	return pw.xobject("Fm", num), pw.err
}

// State returns the name of a graphics state with the opacity fill for
// filling and stroke for stroking, from 0 to 1, and the blend mode, a
// name of PDF such as Multiply, or "" for Normal.
func (pw *Writer) State(fill, stroke float64, blend string) string {
	key := Num3(fill) + " " + Num3(stroke) + " " + blend
	if v, ok := pw.states[key]; ok {
		name, _, _ := strings.Cut(v, " ")
		return name
	}
	num := pw.alloc()
	d := fmt.Sprintf("<< /Type /ExtGState /ca %s /CA %s", Num3(fill), Num3(stroke))
	if blend != "" {
		d += " /BM /" + blend
	}
	pw.object(num, d+" >>")
	pw.nGs++
	name := fmt.Sprintf("/Gs%d", pw.nGs)
	pw.states[key] = name + " " + strconv.Itoa(num)
	return name
}

// text writes a run of text, stretched to its width.
func (pw *Writer) text(c *strings.Builder, t Text) {
	var codes []uint16
	for _, r := range t.Text {
		switch {
		case r < 0x10000 && (r < 0xd800 || r > 0xdfff):
			codes = append(codes, uint16(r))
		case r >= 0x10000 && r <= unicodeMax:
			code, ok := pw.astral[r]
			if !ok && len(pw.astral) < 0x800 {
				code = uint16(0xd800 + len(pw.astral))
				pw.astral[r] = code
				ok = true
			}
			if !ok {
				code = 0xfffd
			}
			codes = append(codes, code)
		default:
			codes = append(codes, 0xfffd)
		}
	}
	if len(codes) == 0 || t.Size <= 0 || t.Width <= 0 {
		return
	}
	// Each character is half the font size wide.
	tz := 100 * t.Width / (float64(len(codes)) * t.Size * glyphWidth / 1000)
	a, b, cc, d := 1.0, 0.0, 0.0, 1.0
	switch t.Rot & 3 {
	case 1:
		a, b, cc, d = 0, -1, 1, 0
	case 2:
		a, b, cc, d = -1, 0, 0, -1
	case 3:
		a, b, cc, d = 0, 1, -1, 0
	}
	fmt.Fprintf(c, "/F1 %s Tf %s Tz %s %s %s %s %s %s Tm <", Num(t.Size), Num(tz), Num(a), Num(b), Num(cc), Num(d), Num(t.X), Num(t.Y))
	for _, code := range codes {
		fmt.Fprintf(c, "%04X", code)
	}
	c.WriteString("> Tj\n")
}

const unicodeMax = 0x10ffff

// Image writes an image and returns its name; it is drawn in the unit
// square, its top row at the top. An image with transparency gets a soft
// mask. An opaque photo is written as a JPEG of good quality, other
// images without loss. Unless interpolate is set, readers may show the
// pixels of an image that is enlarged as squares.
func (pw *Writer) Image(img image.Image, interpolate, photo bool) (string, error) {
	num := pw.alloc()
	dict := ""
	if interpolate {
		dict = " /Interpolate true"
	}
	rgb, alpha, opaque := split(img)
	if photo && opaque {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, rgb, &jpeg.Options{Quality: 90}); err != nil {
			return "", err
		}
		pw.stream(num, fmt.Sprintf(" /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode%s",
			rgb.Rect.Dx(), rgb.Rect.Dy(), dict), buf.Bytes(), false)
		return pw.xobject("Im", num), pw.err
	}
	if !opaque {
		mask := pw.alloc()
		if err := pw.flateImage(mask, alpha, ""); err != nil {
			return "", err
		}
		dict += fmt.Sprintf(" /SMask %d 0 R", mask)
	}
	if err := pw.flateImage(num, rgb, dict); err != nil {
		return "", err
	}
	return pw.xobject("Im", num), pw.err
}

// split returns the colors of an image without alpha, as an opaque
// image, its alpha, and whether it is opaque.
func split(img image.Image) (*image.RGBA, *image.Gray, bool) {
	b := img.Bounds()
	rgb := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	alpha := image.NewGray(rgb.Rect)
	opaque := true
	set := func(i int, r, g, bl, a uint8) {
		rgb.Pix[4*i], rgb.Pix[4*i+1], rgb.Pix[4*i+2], rgb.Pix[4*i+3] = r, g, bl, 255
		alpha.Pix[i] = a
		if a != 255 {
			opaque = false
		}
	}
	switch m := img.(type) {
	case *image.RGBA:
		// Premultiplied: the colors are divided by the alpha.
		for y := 0; y < b.Dy(); y++ {
			row := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			for x := 0; x < b.Dx(); x++ {
				p := row[4*x : 4*x+4]
				r, g, bl, a := p[0], p[1], p[2], p[3]
				if a != 255 && a != 0 {
					r, g, bl = uint8(int(r)*255/int(a)), uint8(int(g)*255/int(a)), uint8(int(bl)*255/int(a))
				}
				set(y*b.Dx()+x, r, g, bl, a)
			}
		}
	case *image.NRGBA:
		for y := 0; y < b.Dy(); y++ {
			row := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			for x := 0; x < b.Dx(); x++ {
				p := row[4*x : 4*x+4]
				set(y*b.Dx()+x, p[0], p[1], p[2], p[3])
			}
		}
	default:
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				set((y-b.Min.Y)*b.Dx()+x-b.Min.X, c.R, c.G, c.B, c.A)
			}
		}
	}
	return rgb, alpha, opaque
}

// flateImage writes an opaque image as object num, with the entries
// dict besides. The image is encoded as PNG, whose compressed data a PDF
// reader decodes with the PNG predictors.
func (pw *Writer) flateImage(num int, img image.Image, dict string) error {
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, img); err != nil {
		return err
	}
	data := b.Bytes()[8:]
	var idat []byte
	var w, h uint32
	var colors int
	for len(data) >= 12 {
		n := binary.BigEndian.Uint32(data)
		if int64(n) > int64(len(data)-12) {
			return errors.New("pdf: bad PNG")
		}
		kind, body := string(data[4:8]), data[8:8+n]
		switch kind {
		case "IHDR":
			w, h = binary.BigEndian.Uint32(body), binary.BigEndian.Uint32(body[4:])
			if body[8] != 8 || body[12] != 0 {
				return errors.New("pdf: unexpected PNG format")
			}
			switch body[9] {
			case 0:
				colors = 1
			case 2:
				colors = 3
			default:
				return errors.New("pdf: the image is not opaque")
			}
		case "IDAT":
			idat = append(idat, body...)
		}
		data = data[12+n:]
	}
	space := "/DeviceRGB"
	if colors == 1 {
		space = "/DeviceGray"
	}
	pw.stream(num, fmt.Sprintf(" /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace %s /BitsPerComponent 8 /Filter /FlateDecode /DecodeParms << /Predictor 15 /Colors %d /BitsPerComponent 8 /Columns %d >>%s",
		w, h, space, colors, w, dict), idat, false)
	return pw.err
}

// Close writes the rest of the file: the page tree, the mapping of the
// text to Unicode, the information and the cross-reference table.
func (pw *Writer) Close(info Info) error {
	if pw.nPages == 0 {
		return errors.New("pdf: no pages")
	}
	if len(pw.pages) > pw.nPages {
		return errors.New("pdf: a link goes to a page that is not there")
	}
	var kids []string
	for _, p := range pw.pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", p))
	}
	pw.object(objTree, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids)))
	pw.object(objCatalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", objTree))
	pw.stream(objToUnicode, "", pw.toUnicode(), true)
	res := fmt.Sprintf("<< /Font << /F1 %d 0 R >>", objFont)
	if len(pw.xobjects) > 0 {
		res += " /XObject << " + strings.Join(pw.xobjects, " ") + " >>"
	}
	if len(pw.states) > 0 {
		var gs []string
		for _, v := range pw.states {
			name, num, _ := strings.Cut(v, " ")
			gs = append(gs, name+" "+num+" 0 R")
		}
		sort.Strings(gs)
		res += " /ExtGState << " + strings.Join(gs, " ") + " >>"
	}
	pw.object(objResources, res+" >>")
	created := info.Created
	if created.IsZero() {
		created = time.Now()
	}
	d := "/CreationDate " + literal(created.UTC().Format("D:20060102150405Z"))
	if info.Title != "" {
		d += " /Title " + textString(info.Title)
	}
	if info.Producer != "" {
		d += " /Producer " + textString(info.Producer)
	}
	pw.object(objInfo, "<< "+d+" >>")
	xref := pw.n
	pw.printf("xref\n0 %d\n0000000000 65535 f \n", len(pw.offsets))
	for _, off := range pw.offsets[1:] {
		if off == 0 && pw.err == nil {
			pw.err = errors.New("pdf: an object was not written")
		}
		pw.printf("%010d 00000 n \n", off)
	}
	pw.printf("trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(pw.offsets), objCatalog, objInfo, xref)
	if pw.err != nil {
		return pw.err
	}
	return pw.w.Flush()
}

// writeFont writes the font of the text, apart from its ToUnicode map.
func (pw *Writer) writeFont() {
	pw.object(objFont, fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /GlyphLessFont /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>", objCIDFont, objToUnicode))
	pw.object(objCIDFont, fmt.Sprintf("<< /Type /Font /Subtype /CIDFontType2 /BaseFont /GlyphLessFont /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %d 0 R /DW %d /CIDToGIDMap %d 0 R >>", objDescriptor, glyphWidth, objCIDToGID))
	pw.object(objDescriptor, fmt.Sprintf("<< /Type /FontDescriptor /FontName /GlyphLessFont /Flags 5 /FontBBox [0 %d %d %d] /ItalicAngle 0 /Ascent %d /Descent %d /CapHeight %d /StemV 80 /FontFile2 %d 0 R >>",
		-fontDescent, glyphWidth, fontAscent, fontAscent, -fontDescent, fontAscent, objFontFile))
	ttf := glyphLessFont()
	pw.stream(objFontFile, fmt.Sprintf(" /Length1 %d", len(ttf)), ttf, true)
	// Every code is drawn with glyph 1.
	m := make([]byte, 2*65536)
	for i := 1; i < len(m); i += 2 {
		m[i] = 1
	}
	pw.stream(objCIDToGID, "", m, true)
}

// toUnicode returns the CMap that maps the codes of the text to Unicode:
// a code is its character, apart from those of the surrogates, which
// stand for the characters in astral.
func (pw *Writer) toUnicode() []byte {
	var b bytes.Buffer
	b.WriteString("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n" +
		"/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n" +
		"/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n" +
		"1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")
	var ranges []string
	for hi := range 256 {
		if hi >= 0xd8 && hi <= 0xdf {
			continue
		}
		ranges = append(ranges, fmt.Sprintf("<%02X00> <%02XFF> <%02X00>", hi, hi, hi))
	}
	for len(ranges) > 0 {
		n := min(len(ranges), 100)
		fmt.Fprintf(&b, "%d beginbfrange\n%s\nendbfrange\n", n, strings.Join(ranges[:n], "\n"))
		ranges = ranges[n:]
	}
	var chars []string
	for r, code := range pw.astral {
		s := utf16.Encode([]rune{r})
		chars = append(chars, fmt.Sprintf("<%04X> <%04X%04X>", code, s[0], s[1]))
	}
	for len(chars) > 0 {
		n := min(len(chars), 100)
		fmt.Fprintf(&b, "%d beginbfchar\n%s\nendbfchar\n", n, strings.Join(chars[:n], "\n"))
		chars = chars[n:]
	}
	b.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n")
	return b.Bytes()
}

// Num formats a number with at most two decimals, as PDF wants it:
// without an exponent.
func Num(v float64) string { return numDigits(v, 100) }

// Num3 is Num with three decimals.
func Num3(v float64) string { return numDigits(v, 1000) }

func numDigits(v, k float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		v = 0
	}
	s := strconv.FormatFloat(math.Round(v*k)/k, 'f', -1, 64)
	if s == "-0" {
		s = "0"
	}
	return s
}

// literal returns s, of ASCII characters, as a PDF literal string.
func literal(s string) string {
	var b strings.Builder
	b.WriteByte('(')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '(' || c == ')' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c >= 0x7f:
			fmt.Fprintf(&b, "\\%03o", c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte(')')
	return b.String()
}

// textString returns s as a PDF text string, in UTF-16 with a byte
// order mark.
func textString(s string) string {
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04X", u)
	}
	b.WriteByte('>')
	return b.String()
}

// uriASCII percent-encodes the bytes of a URL that are not printable
// ASCII, as a URI action needs it in ASCII.
func uriASCII(u string) string {
	var b strings.Builder
	for i := 0; i < len(u); i++ {
		if c := u[i]; c <= 0x20 || c >= 0x7f {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// The metrics of the font without glyphs, in units of 1/1000 of the
// font size.
const (
	glyphWidth  = 500
	fontAscent  = 800
	fontDescent = 200
)

// glyphLessFont returns a TrueType font of two empty glyphs, .notdef
// and the one that every character is drawn with.
func glyphLessFont() []byte {
	be := binary.BigEndian
	u16 := func(b []byte, vs ...int) []byte {
		for _, v := range vs {
			b = be.AppendUint16(b, uint16(v))
		}
		return b
	}
	u32 := func(b []byte, vs ...uint32) []byte {
		for _, v := range vs {
			b = be.AppendUint32(b, v)
		}
		return b
	}
	head := u32(nil, 0x00010000, 0x00010000, 0, 0x5f0f3cf5)
	head = u16(head, 0x000b, 1000)
	head = u32(head, 0, 0, 0, 0) // created, modified
	head = u16(head, 0, -fontDescent, glyphWidth, fontAscent, 0, 3, 2, 0, 0)
	hhea := u32(nil, 0x00010000)
	hhea = u16(hhea, fontAscent, -fontDescent, 0, glyphWidth, 0, 0, glyphWidth, 1, 0, 0, 0, 0, 0, 0, 0, 2)
	maxp := u32(nil, 0x00010000)
	maxp = u16(maxp, 2, 0, 0, 0, 0, 2, 0, 0, 0, 0, 0, 0, 0, 0)
	hmtx := u16(nil, glyphWidth, 0, glyphWidth, 0)
	loca := u16(nil, 0, 0, 0)
	glyf := []byte{0, 0, 0, 0}
	// A cmap of format 4 with only the segment that ends the table: the
	// characters are mapped by the CIDToGIDMap of the PDF.
	cmap := u16(nil, 0, 1, 3, 1)
	cmap = u32(cmap, 12)
	cmap = u16(cmap, 4, 24, 0, 2, 2, 0, 0, 0xffff, 0, 0xffff, 1, 0)
	post := u32(nil, 0x00030000, 0)
	post = u16(post, -100, 50)
	post = u32(post, 1, 0, 0, 0, 0)
	os2 := u16(nil, 3, glyphWidth, 400, 5, 0,
		650, 700, 0, 140, 650, 700, 0, 480, 50, 250, 0)
	os2 = append(os2, make([]byte, 10)...) // panose
	os2 = u32(os2, 0, 0, 0, 0)
	os2 = append(os2, "NONE"...)
	os2 = u16(os2, 0x40, 0x20, 0xffff, fontAscent, -fontDescent, 0, fontAscent, fontDescent)
	os2 = u32(os2, 1, 0)
	os2 = u16(os2, 500, fontAscent, 0, 0x20, 0)
	names := []struct {
		id int
		s  string
	}{{1, "GlyphLessFont"}, {2, "Regular"}, {4, "GlyphLessFont"}, {6, "GlyphLessFont"}}
	name := u16(nil, 0, len(names), 6+12*len(names))
	var strs []byte
	for _, n := range names {
		s := u16(nil, utf16Ints(n.s)...)
		name = u16(name, 3, 1, 0x409, n.id, len(s), len(strs))
		strs = append(strs, s...)
	}
	name = append(name, strs...)
	tables := []struct {
		tag  string
		data []byte
	}{
		{"OS/2", os2}, {"cmap", cmap}, {"glyf", glyf}, {"head", head}, {"hhea", hhea},
		{"hmtx", hmtx}, {"loca", loca}, {"maxp", maxp}, {"name", name}, {"post", post},
	}
	sum := func(b []byte) uint32 {
		var s uint32
		for i := 0; i < len(b); i += 4 {
			var w [4]byte
			copy(w[:], b[i:])
			s += be.Uint32(w[:])
		}
		return s
	}
	n := len(tables)
	sel := 1
	for sel*2 <= n {
		sel *= 2
	}
	font := u32(nil, 0x00010000)
	font = u16(font, n, sel*16, int(math.Log2(float64(sel))), n*16-sel*16)
	off := len(font) + 16*n
	var body []byte
	headAt := 0
	for _, t := range tables {
		if t.tag == "head" {
			headAt = off
		}
		font = append(font, t.tag...)
		font = u32(font, sum(t.data), uint32(off), uint32(len(t.data)))
		data := append([]byte(nil), t.data...)
		for len(data)%4 != 0 {
			data = append(data, 0)
		}
		body = append(body, data...)
		off += len(data)
	}
	font = append(font, body...)
	be.PutUint32(font[headAt+8:], 0xb1b0afba-sum(font))
	return font
}

func utf16Ints(s string) []int {
	var r []int
	for _, u := range utf16.Encode([]rune(s)) {
		r = append(r, int(u))
	}
	return r
}
