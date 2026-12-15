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
		{`<svg width="30pt" height="1in" viewBox="0 0 1 1">`, 40, 96},
		{`<svg width="2em" viewBox="0 0 2 1">`, 32, 16},
	} {
		if w, h := Size(c.src); w != c.w || h != c.h {
			t.Errorf("%s: %vx%v, want %vx%v", c.src, w, h, c.w, c.h)
		}
	}
}

// A size in points is not an empty image.
func TestEmptyUnits(t *testing.T) {
	if Empty(`<svg width="100pt" height="50pt">`) {
		t.Error("100pt by 50pt is empty")
	}
	if !Empty(`<svg width="0pt" height="50pt">`) {
		t.Error("0pt by 50pt is not empty")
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

// A rect filtered by feTurbulence is drawn as the noise, as browsers draw
// it: the colours on white are those of Chromium, give or take a little.
func TestRenderTurbulence(t *testing.T) {
	type sample struct {
		x, y    int
		r, g, b uint8
	}
	for _, c := range []struct {
		filter, turbulence string
		want               []sample
	}{
		{`color-interpolation-filters="sRGB"`, `type="fractalNoise" seed="7"`,
			[]sample{{8, 8, 194, 181, 227}, {40, 20, 195, 191, 193}, {60, 60, 197, 195, 202}, {20, 50, 169, 193, 166}}},
		{`color-interpolation-filters="sRGB"`, `type="fractalNoise" stitchTiles="stitch"`,
			[]sample{{8, 8, 217, 191, 216}, {40, 20, 189, 183, 190}, {60, 60, 207, 218, 223}, {20, 50, 167, 196, 212}}},
		{``, `type="fractalNoise"`, // in linearRGB
			[]sample{{8, 8, 235, 216, 234}, {40, 20, 223, 223, 224}, {60, 60, 225, 219, 220}, {20, 50, 219, 225, 230}}},
	} {
		src := `<svg width="64" height="64"><filter id="f" x="0" y="0" width="1" height="1" ` + c.filter +
			`><feTurbulence baseFrequency="0.05" numOctaves="2" ` + c.turbulence + `/></filter>` +
			`<rect width="64" height="64" filter="url(#f)"/></svg>`
		img, err := Render(src, 64, 64, color.RGBA{A: 255})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range c.want {
			p := img.RGBAAt(s.x, s.y)
			// Premultiplied, over white.
			got := [3]int{int(p.R) + 255 - int(p.A), int(p.G) + 255 - int(p.A), int(p.B) + 255 - int(p.A)}
			for i, w := range []uint8{s.r, s.g, s.b} {
				if d := got[i] - int(w); d < -10 || d > 10 {
					t.Errorf("%s %s at %d,%d: %v, want %d %d %d", c.filter, c.turbulence, s.x, s.y, got, s.r, s.g, s.b)
					break
				}
			}
		}
	}
	// Other filters apply too: the rect is blurred into its filter
	// region, and fades at its edges.
	img, err := Render(`<svg width="20" height="20"><filter id="f"><feGaussianBlur stdDeviation="2"/></filter><rect x="5" y="5" width="10" height="10" fill="red" filter="url(#f)"/></svg>`, 20, 20, color.RGBA{A: 255})
	if err != nil {
		t.Fatal(err)
	}
	if p := img.RGBAAt(10, 10); p.R < 200 || p.A < 200 {
		t.Errorf("blurred rect, centre: %v", p)
	}
	if p := img.RGBAAt(5, 10); p.A > 200 || p.A < 50 {
		t.Errorf("blurred rect, edge: %v", p)
	}
	if p := img.RGBAAt(2, 10); p.A != 0 {
		t.Errorf("blurred rect, out of the filter region: %v", p)
	}
}

func TestAspect(t *testing.T) {
	for _, c := range []struct {
		v      string
		ax, ay float64
		slice  bool
	}{
		{"", 0.5, 0.5, false},
		{"none", -1, -1, false},
		{"xMinYMax slice", 0, 1, true},
		{"defer xMaxYMin meet", 1, 0, false},
		{"xMidYMid bogus", 0.5, 0.5, false},
		{"xLeftYTop", 0.5, 0.5, false},
	} {
		ax, ay, slice := aspect(c.v)
		if ax != c.ax || ay != c.ay || slice != c.slice {
			t.Errorf("aspect(%q) = %v %v %v, want %v %v %v", c.v, ax, ay, slice, c.ax, c.ay, c.slice)
		}
	}
}

// A raster image of feImage is fitted into the filter region, its aspect
// ratio kept.
func TestRenderFeImageRaster(t *testing.T) {
	src := `<svg width="40" height="40"><filter id="f" filterUnits="userSpaceOnUse" x="0" y="10" width="40" height="20">` +
		`<feImage href="data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAIAAAABCAIAAAB7QOjdAAAAFElEQVR4nAAHAPj/Av8AAAAA/wMABw4CAZBteiQAAAAASUVORK5CYII="/>` +
		`</filter><rect width="40" height="40" fill="green" filter="url(#f)"/></svg>`
	img, err := Render(src, 40, 40, color.RGBA{A: 255})
	if err != nil {
		t.Fatal(err)
	}
	if c := img.RGBAAt(5, 20); c.R < 200 || c.B > 50 {
		t.Errorf("left half: %v", c)
	}
	if c := img.RGBAAt(35, 20); c.B < 200 || c.R > 50 {
		t.Errorf("right half: %v", c)
	}
	if c := img.RGBAAt(20, 5); c.A != 0 {
		t.Errorf("above the region: %v", c)
	}
}

// A root element with an effect, around an element with another, is
// mapped by its viewBox once.
func TestRootEffect(t *testing.T) {
	src := `<svg width="100" height="100" viewBox="0 0 50 50" opacity="0.5"><clipPath id="c"><rect width="30" height="30"/></clipPath><rect x="10" y="10" width="30" height="30" fill="#f00" clip-path="url(#c)"/></svg>`
	img, err := Render(src, 100, 100, color.RGBA{A: 255})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		x, y int
		a    uint8
	}{{15, 15, 0}, {25, 25, 128}, {55, 55, 128}, {65, 65, 0}} {
		if a := img.RGBAAt(c.x, c.y).A; a != c.a {
			t.Errorf("%d, %d: alpha %d, want %d", c.x, c.y, a, c.a)
		}
	}
}

// The content of a mask inherits the fill of the mask, as on go.dev,
// also through a <use>.
func TestMaskInheritsFill(t *testing.T) {
	for _, in := range []string{`<path d="M0 0h50v100H0z"/>`, `<use href="#a"/>`} {
		src := `<svg width="100" height="100"><defs><path id="a" d="M0 0h50v100H0z"/></defs><mask id="m" fill="#fff">` + in +
			`</mask><rect width="100" height="100" fill="#00f" mask="url(#m)"/></svg>`
		img, err := Render(src, 100, 100, color.RGBA{A: 255})
		if err != nil {
			t.Fatal(err)
		}
		if a, b := img.RGBAAt(25, 50), img.RGBAAt(75, 50); a.B != 255 || b.A != 0 {
			t.Errorf("%s: %v and %v, want blue and nothing", in, a, b)
		}
	}
}

// A gradient fills a path by the even-odd rule, as in a logo on
// nodejs.org, which crashed.
func TestEvenOddGradient(t *testing.T) {
	src := `<svg width="100" height="100" viewBox="0 0 100 100"><path fill-rule="evenodd" d="M0 0H100V100H0ZM25 25H75V75H25Z" fill="url(#g)"/>` +
		`<defs><linearGradient id="g" x1="-1.70492e-07" y1="0" x2="100" y2="0" gradientUnits="userSpaceOnUse"><stop stop-color="#f00"/><stop offset="1" stop-color="#00f"/></linearGradient></defs></svg>`
	img, err := Render(src, 100, 100, color.RGBA{A: 255})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := img.RGBAAt(5, 50), img.RGBAAt(50, 50); a.R < 200 || a.A != 255 || b.A != 0 {
		t.Errorf("%v at the left and %v in the hole, want red and nothing", a, b)
	}
}
