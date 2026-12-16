package main

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/pdf"
	"github.com/maussoft/web4win/internal/raster"
)

func TestVectorPage(t *testing.T) {
	src := `<body style="margin:0;font:16px sans-serif">
<div style="border:2px solid #333;border-radius:8px;padding:10px;overflow:hidden;height:60px">Invoice</div>
<div style="opacity:.5;background:#0a5;width:50px;height:20px"></div>
<div style="width:30px;height:30px;border-radius:50%;background:red"></div>
<div style="box-shadow:0 2px 6px #000;width:40px;height:20px"></div>
<p style="color:#c00">Total</p></body>`
	doc := engine.ParseString(src, "http://example.com/")
	page := doc.Render(&raster.Fonts{}, 400, 600, 1)
	var out bytes.Buffer
	w := pdf.NewWriter(&out)
	content, err := newPainter(w, page, 400, 600).content(0, page.H, 28, 800, 0.75)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.AddPage(pdf.Page{W: 400, H: 800, Content: content}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(pdf.Info{}); err != nil {
		t.Fatal(err)
	}
	c := string(content)
	ops := regexp.MustCompile(`(?m)\b(q|Q)\b`).FindAllString(c, -1)
	depth := 0
	for _, o := range ops {
		if o == "q" {
			depth++
		} else if depth--; depth < 0 {
			t.Fatal("Q without q")
		}
	}
	if depth != 0 {
		t.Errorf("%d q without Q", depth)
	}
	for _, want := range []string{
		" re W n",    // the clip of overflow: hidden
		"f*\n",       // the rounded border
		"/Gs",        // the opacity
		"0.8 0 0 rg", // the red text
	} {
		if !strings.Contains(c, want) {
			t.Errorf("no %q in\n%s", want, c)
		}
	}
	// The glyphs are forms: the 7 letters of Invoice and Total that differ.
	glyphs := map[string]bool{}
	for _, m := range regexp.MustCompile(`cm (/Fm\d+) Do`).FindAllStringSubmatch(c, -1) {
		glyphs[m[1]] = true
	}
	if len(glyphs) < 8 {
		t.Errorf("%d glyph forms", len(glyphs))
	}
	// Only the shadow, which is blurred, is an image.
	if n := strings.Count(out.String(), "/Subtype /Image"); n != 2 {
		t.Errorf("%d images, want the shadow and its mask", n)
	}
}
