package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/image/font/sfnt"
)

func TestWriter(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 60))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	img.Set(3, 4, color.RGBA{200, 0, 0, 255})
	var b bytes.Buffer
	w := NewWriter(&b)
	im, err := w.Image(img, false, false)
	if err != nil {
		t.Fatal(err)
	}
	form, err := w.Form([]byte("0 0 10 10 re f"), [4]float64{0, 0, 10, 10}, true, false)
	if err != nil {
		t.Fatal(err)
	}
	gs := w.State(0.5, 0.5, "Multiply")
	if again := w.State(0.5, 0.5, "Multiply"); again != gs {
		t.Errorf("the same state is %s and %s", gs, again)
	}
	for i := range 2 {
		p := Page{W: 200, H: 300, Content: []byte(fmt.Sprintf("q 180 0 0 280 10 10 cm %s Do Q q %s gs %s Do Q", im, gs, form)),
			Texts: []Text{{X: 20, Y: 250, Size: 12, Width: 60, Text: "Total (€) 😀"}}}
		if i == 0 {
			p.Links = []Link{{X0: 20, Y0: 240, X1: 80, Y1: 255, URL: "https://example.com/é"}, {X0: 20, Y0: 200, X1: 80, Y1: 215, DestPage: 1, DestY: 290}}
		}
		if err := w.AddPage(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(Info{Title: "Invoice", Producer: "test"}); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	if !bytes.HasPrefix(data, []byte("%PDF-1.7\n")) || !bytes.HasSuffix(data, []byte("%%EOF\n")) {
		t.Fatal("no PDF header or trailer")
	}
	// Every entry of the cross-reference table points at its object.
	m := regexp.MustCompile(`startxref\n(\d+)`).FindSubmatch(data)
	xref, _ := strconv.Atoi(string(m[1]))
	lines := strings.Split(string(data[xref:]), "\n")
	n, _ := strconv.Atoi(strings.Fields(lines[1])[1])
	for i := 1; i < n; i++ {
		off, _ := strconv.Atoi(strings.Fields(lines[2+i])[0])
		if want := strconv.Itoa(i) + " 0 obj\n"; !bytes.HasPrefix(data[off:], []byte(want)) {
			t.Errorf("object %d is not at %d", i, off)
		}
	}
	s := string(data)
	for _, want := range []string{"/Count 2", "/BM /Multiply", "/S /Transparency", "/XObject << /Im0 ", "/URI (https://example.com/%C3%A9)", "/Dest [", "/Title <FEFF0049006E0076006F006900630065>"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q", want)
		}
	}
	// The text: ( and € as themselves, the emoji as the first code
	// that stands for a character outside the BMP.
	contents := inflateAll(t, data)
	if !strings.Contains(contents, "<0054006F00740061006C0020002820AC00290020D800> Tj") {
		t.Error("the text is not in the content")
	}
	if !strings.Contains(contents, "<D800> <D83DDE00>") {
		t.Error("the ToUnicode map has no emoji")
	}
}

// inflateAll returns the decompressed streams of a PDF, joined.
func inflateAll(t *testing.T, data []byte) string {
	var all strings.Builder
	re := regexp.MustCompile(`/Filter /FlateDecode /Length (\d+) >>\nstream\n`)
	for _, m := range re.FindAllSubmatchIndex(data, -1) {
		n, _ := strconv.Atoi(string(data[m[2]:m[3]]))
		z, err := zlib.NewReader(bytes.NewReader(data[m[1] : m[1]+n]))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(z)
		all.Write(b)
	}
	return all.String()
}

func TestGlyphLessFont(t *testing.T) {
	f, err := sfnt.Parse(glyphLessFont())
	if err != nil {
		t.Fatal(err)
	}
	if f.NumGlyphs() != 2 || f.UnitsPerEm() != 1000 {
		t.Errorf("%d glyphs, %d units", f.NumGlyphs(), f.UnitsPerEm())
	}
}

func TestImageAlpha(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.NRGBA{255, 0, 0, 128})
	var b bytes.Buffer
	w := NewWriter(&b)
	if _, err := w.Image(img, true, true); err != nil {
		t.Fatal(err)
	}
	if err := w.AddPage(Page{W: 10, H: 10}); err != nil {
		t.Fatal(err)
	}
	w.Close(Info{})
	s := b.String()
	if !strings.Contains(s, "/SMask ") || strings.Contains(s, "/DCTDecode") {
		t.Error("an image with transparency has no soft mask, or is a JPEG")
	}
}
