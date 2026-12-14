package engine

import (
	"strings"
	"testing"
)

func TestGradientGeometry(t *testing.T) {
	w := &svgWriter{}
	got := w.gradientGeometry("linearGradient", [][2]string{{"x1", "10%"}}, [2]float64{200, 100}, 16)
	want := [][2]string{{"x1", "0.1"}, {"y1", "0"}, {"x2", "1"}, {"y2", "0"}}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for _, a := range want {
		if getAttrOf(got, a[0]) != a[1] {
			t.Errorf("%s is %s, want %s", a[0], getAttrOf(got, a[0]), a[1])
		}
	}
	// In user space percentages are of the viewport, and the focus is at
	// the centre.
	got = w.gradientGeometry("radialGradient", [][2]string{{"gradientUnits", "userSpaceOnUse"}, {"cx", "25%"}}, [2]float64{200, 100}, 16)
	for k, v := range map[string]string{"cx": "50", "cy": "50", "fx": "50", "fy": "50", "r": "79.056942"} {
		if getAttrOf(got, k) != v {
			t.Errorf("%s is %s, want %s", k, getAttrOf(got, k), v)
		}
	}
}

// What a <use> paints with context-fill has the gradient of the <use>, for
// the box of what it uses, in its own space.
func TestContextGradient(t *testing.T) {
	src := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 300"><linearGradient id="lg"><stop offset="0" stop-color="red"/><stop offset="1" stop-color="blue"/></linearGradient>` +
		`<defs><g id="s"><rect x="50" y="90" width="240" height="120" fill="context-fill"/><rect width="10" height="10" fill="context-fill" transform="translate(300 200) rotate(90)"/></g></defs>` +
		`<use href="#s" fill="url(#lg)"/></svg>`
	d, err := ParseXHTML(strings.NewReader(src), "file:///a.svg")
	if err != nil {
		t.Fatal(err)
	}
	d.index = &ruleIndex{}
	n := d.Root
	for n != nil && n.Data != "svg" {
		n = n.FirstChild
	}
	out, _, _ := d.svgMarkup(n, nil, 400, 300, 1, nil)
	// The box of the group is 50, 90 to 300, 210: the second rect is turned
	// to 290 to 300 across.
	for _, want := range []string{
		`gradientTransform="matrix(250 0 0 120 50 90)"`,
		`gradientTransform="matrix(0 -250 120 0 -110 250)"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in %s", want, out)
		}
	}
}
