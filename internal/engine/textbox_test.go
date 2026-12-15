package engine

import "testing"

// With the fake fonts a 20px line of line-height 40px has its baseline 26px
// below its top: 10px of half-leading and an ascent of 16px, and a descent
// of 4px.
func TestTextBoxTrim(t *testing.T) {
	cases := []struct {
		name, style string
		top, h      float64 // of the text in the block, and of the block
	}{
		{"none", "", 0, 40},
		{"both", "text-box-trim: trim-both", -10, 20},
		{"start", "text-box-trim: trim-start", -10, 30},
		{"end", "text-box-trim: trim-end", 0, 30},
		{"alphabetic", "text-box: trim-both text alphabetic", -10, 16},
		{"shorthand", "text-box: cap alphabetic", 0, 0}, // cap is 0.7em: 14px
		{"normal", "text-box: normal", 0, 40},
	}
	for _, c := range cases {
		p := render(t, `<div id=b style="font: 20px/40px x; `+c.style+`"><span id=s>x</span></div>`)
		b := byID(t, p, "b")
		top := b.lines[0].y - b.y
		want := c.top
		if c.name == "shorthand" {
			want, c.h = -(26 - 14), 40-(26-14)-14
		}
		if !near(top, want) || !near(b.h, c.h) {
			t.Errorf("%s: the line is at %v in a block %v high, want %v and %v", c.name, top, b.h, want, c.h)
		}
	}
}

// The first formatted line can be in a child, which gets lower with it;
// a block without lines before it, or a border, keeps it from trimming.
func TestTextBoxTrimNested(t *testing.T) {
	p := render(t, `<div id=b style="font: 20px/40px x; text-box-trim: trim-both"><div id=c>x</div><div id=d>x</div></div>`)
	if c, d, b := byID(t, p, "c"), byID(t, p, "d"), byID(t, p, "b"); !near(c.h, 30) || !near(d.h, 30) || !near(d.y-b.y, 30) || !near(b.h, 60) {
		t.Errorf("got c %v high, d at %v and %v high, b %v high", c.h, d.y-b.y, d.h, b.h)
	}
	p = render(t, `<div id=b style="font: 20px/40px x; text-box-trim: trim-both"><div></div><div style="border-bottom: 1px solid">x</div></div>`)
	if b := byID(t, p, "b"); !near(b.h, 41) {
		t.Errorf("got b %v high, want 41", b.h)
	}
}
