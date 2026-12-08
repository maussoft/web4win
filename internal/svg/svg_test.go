package svg

import (
	"image/color"
	"testing"
)

func TestSize(t *testing.T) {
	for _, c := range []struct {
		src  string
		w, h float64
	}{
		{`<svg width="40" height="20" viewBox="0 0 10 10">`, 40, 20},
		{`<svg width="40px" viewBox="0 0 20 10">`, 40, 20},
		{`<svg height="30" viewBox="0,0,20,10">`, 60, 30},
		{`<svg viewBox="0 0 560 420">`, 560, 420},
		{`<svg width="100%">`, 300, 150},
	} {
		if w, h := Size(c.src); w != c.w || h != c.h {
			t.Errorf("%s: %vx%v, want %vx%v", c.src, w, h, c.w, c.h)
		}
	}
}

func TestIsSVG(t *testing.T) {
	for s, want := range map[string]bool{
		`<svg xmlns="http://www.w3.org/2000/svg"/>`:                true,
		"\ufeff<?xml version=\"1.0\"?>\n<svg/>":                    true,
		`<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" ""><svg/>`: true,
		"\x89PNG\r\n":        false,
		`<!doctype html><p>`: false,
	} {
		if IsSVG([]byte(s)) != want {
			t.Errorf("IsSVG(%q) != %v", s, want)
		}
	}
}

// A stroke scales with the viewBox, and currentColor is the given color.
func TestRenderStroke(t *testing.T) {
	src := `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="4"><path d="M0 12H24"/></svg>`
	img, err := Render(src, 96, 96, color.RGBA{0, 0, 255, 255})
	if err != nil {
		t.Fatal(err)
	}
	// The line is 16 pixels thick: y 40 to 56.
	for _, y := range []int{42, 48, 54} {
		if c := img.RGBAAt(48, y); c.B < 200 || c.R > 0 {
			t.Errorf("y %d: %v", y, c)
		}
	}
	for _, y := range []int{36, 60} {
		if c := img.RGBAAt(48, y); c.A != 0 {
			t.Errorf("y %d is drawn: %v", y, c)
		}
	}
}

// The viewBox is centred with its aspect ratio kept.
func TestRenderMeet(t *testing.T) {
	src := `<svg viewBox="0 0 10 10"><rect width="10" height="10" fill="red"/></svg>`
	img, err := Render(src, 40, 20, color.RGBA{A: 255})
	if err != nil {
		t.Fatal(err)
	}
	if c := img.RGBAAt(20, 10); c.R != 255 {
		t.Errorf("centre: %v", c)
	}
	if c := img.RGBAAt(5, 10); c.A != 0 {
		t.Errorf("left of the square: %v", c)
	}
}

func TestDecode(t *testing.T) {
	img, err := Decode([]byte(`<svg viewBox="0 0 24 12"><rect width="24" height="12"/></svg>`), 2)
	if err != nil {
		t.Fatal(err)
	}
	si := img.(*Image)
	if w, h := si.LogicalSize(); w != 24 || h != 12 {
		t.Fatalf("size %vx%v", w, h)
	}
	if b := si.Bounds(); b.Dx() != 48 || b.Dy() != 24 {
		t.Fatalf("pixels %v", b)
	}
}

func TestWithView(t *testing.T) {
	src := `<svg viewBox="0 0 100 100"><view id="v" viewBox="0 0 16 8" preserveAspectRatio="none"/></svg>`
	got := WithView(src, "v")
	if _, _, r := Natural(got); r != 2 {
		t.Errorf("ratio %v in %s", r, got)
	}
	if a := attr(rootTag(got), "preserveAspectRatio"); a != "none" {
		t.Errorf("preserveAspectRatio %q", a)
	}
	if WithView(src, "w") != src {
		t.Error("changed without the view")
	}
}

func TestFixPathArcs(t *testing.T) {
	for _, c := range [][2]string{
		{"M1.5 8a6.5 6.5 0 1 0 13 0 6.5 6.5 0 0 0-13 0Z", "M1.5 8a6.5 6.5 0 1 0 13 0a6.5 6.5 0 0 0 -13 0Z"},
		{"M2 2A1 1 0 0110 2 .5.5 0 001-1z", "M2 2A1 1 0 0 1 10 2A.5 .5 0 0 0 1 -1z"},
		{"M0 0a1 1 0 0 1", "M0 0a1 1 0 0 1"},
	} {
		if got := fixPathArcs(c[0]); got != c[1] {
			t.Errorf("fixPathArcs(%q) = %q, want %q", c[0], got, c[1])
		}
	}
}

// fill-rule evenodd leaves the inside of two squares drawn the same way
// round empty, as an attribute, a style property or inherited from a
// group; nonzero fills it.
func TestRenderFillRule(t *testing.T) {
	const d = `d="M0 0H10V10H0Z M2.5 2.5H7.5V7.5H2.5Z"`
	for _, c := range []struct {
		body  string
		empty bool
	}{
		{`<path ` + d + `/>`, false},
		{`<path fill-rule="evenodd" ` + d + `/>`, true},
		{`<path style="fill:red;fill-rule: evenodd" ` + d + `/>`, true},
		{`<g fill-rule="evenodd"><path ` + d + `/></g>`, true},
		{`<g fill-rule="evenodd"><path fill-rule="nonzero" ` + d + `/></g>`, false},
		{`<path fill-rule="nonzero" ` + d + `/>`, false},
	} {
		src := `<svg viewBox="0 0 10 10">` + c.body + `</svg>`
		img, err := Render(src, 40, 40, color.RGBA{A: 255})
		if err != nil {
			t.Fatal(err)
		}
		if a := img.RGBAAt(5, 5).A; a != 255 {
			t.Errorf("%s: ring alpha %d", c.body, a)
		}
		if a := img.RGBAAt(20, 20).A; (a == 0) != c.empty {
			t.Errorf("%s: centre alpha %d, empty %v", c.body, a, c.empty)
		}
	}
	// The edges are antialiased: a pixel half inside is half covered.
	img, err := Render(`<svg viewBox="0 0 40 40"><path fill-rule="evenodd" d="M0 0H40V40H0Z M10.5 10H30V30H10.5Z"/></svg>`, 40, 40, color.RGBA{A: 255})
	if err != nil {
		t.Fatal(err)
	}
	if a := img.RGBAAt(10, 20).A; a < 120 || a > 135 {
		t.Errorf("edge alpha %d, want about 128", a)
	}
}
