package engine

import (
	"strings"
	"testing"
)

// Atomic inlines in vertical lines are centered on each other by the
// central baseline, and are on the under side of the line, the left one,
// with the alphabetic baseline of text-orientation: sideways.
func TestCentralBaseline(t *testing.T) {
	const boxes = `<body style="margin:0"><div style="writing-mode:%;line-height:16px;width:100px">` +
		`<i id=a style="display:inline-block;width:40px;height:10px"></i>` +
		`<i id=b style="display:inline-block;width:20px;height:10px"></i></div>`
	for _, c := range []struct {
		mode   string
		ax, bx float64
	}{
		{"vertical-rl", 60, 70},
		{"vertical-lr", 0, 10},
		{"vertical-rl;text-orientation:sideways", 60, 60},
		{"sideways-rl", 60, 60},
	} {
		p := render(t, strings.Replace(boxes, "%", c.mode, 1))
		wantRect(t, p, "a", c.ax, 0, 40, 10)
		wantRect(t, p, "b", c.bx, 10, 20, 10)
	}
}

// The body gives the page its writing mode and direction.
func TestPropagateBody(t *testing.T) {
	const doc = `<body style="margin:0;writing-mode:vertical-rl;direction:%"><p id=a style="margin:0;width:20px;height:10px">`
	wantRect(t, render(t, strings.Replace(doc, "%", "ltr", 1)), "a", 380, 0, 20, 10)
	wantRect(t, render(t, strings.Replace(doc, "%", "rtl", 1)), "a", 380, 290, 20, 10)
	// Not with containment.
	wantRect(t, render(t, "<style>html{contain:paint}</style>"+strings.Replace(doc, "%", "ltr", 1)), "a", 0, 0, 20, 10)
}

// An orthogonal flow without a definite room takes that of the viewport,
// or the maximum height of its containing block, or the height of the
// scroll container around.
func TestOrthogonalRoom(t *testing.T) {
	text := strings.Repeat("aaa ", 30) // 8px a character
	for _, c := range []struct {
		style string
		h     float64
	}{
		{"", 280},                               // 9 words in 300px, with the space hanging
		{"max-height:100px", 88},                // 3 words
		{"height:60px;overflow:hidden", 56},     // 2 words
		{"max-height:10px;min-height:60px", 56}, // the minimum wins
	} {
		p := render(t, `<body style="margin:0"><div style="`+c.style+`"><div id=a style="writing-mode:vertical-rl;width:500px"><span id=b>`+
			text+`</span></div></div>`)
		h := 0.0
		for _, r := range byID(t, p, "b").spanRects {
			h = max(h, r.H)
		}
		if !near(h, c.h) {
			t.Errorf("%q: the lines are %v long, want %v", c.style, h, c.h)
		}
	}
}

// Over-constrained absolutely positioned boxes keep the insets at the
// start sides of their containing block.
func TestAbsoluteEnds(t *testing.T) {
	for _, c := range []struct {
		cb, box string
		x, y    float64
	}{
		{"", "", 10, 10},
		{"direction:rtl", "", 70, 10},
		{"", "writing-mode:vertical-rl", 10, 10},
		{"direction:rtl", "writing-mode:vertical-rl", 70, 10},
		{"writing-mode:vertical-rl", "", 70, 10},
		{"writing-mode:vertical-rl;direction:rtl", "", 70, 70},
		{"writing-mode:vertical-lr;direction:rtl", "writing-mode:horizontal-tb", 10, 70},
	} {
		p := render(t, `<body style="margin:0"><div style="position:relative;width:100px;height:100px;`+c.cb+
			`"><div id=a style="position:absolute;inset:10px;width:20px;height:20px;`+c.box+`"></div></div>`)
		wantRect(t, p, "a", c.x, c.y, 20, 20)
	}
}

// A translation moves a box on the page, also in a vertical frame, and a
// sticky box stays in its scroll container.
func TestMovedInFrames(t *testing.T) {
	p := render(t, `<body style="margin:0;writing-mode:vertical-rl"><div id=a style="width:20px;height:10px;transform:translate(-50%,5px)"></div>`+
		`<div style="width:100px;height:100px;overflow:hidden"><div style="width:300px;height:300px">`+
		`<div style="width:50px"></div><div id=b style="width:20px;height:10px;position:sticky;right:60px;top:7px"></div></div></div>`)
	wantRect(t, p, "a", 370, 5, 20, 10)
	wantRect(t, p, "b", 300, 7, 20, 10)
}

// The units of the inline and block axes follow the writing mode, also in
// font-size, as do the features of container queries.
func TestAxisUnits(t *testing.T) {
	p := render(t, `<body style="margin:0"><div id=a style="width:10vi;height:10vb"></div>`+
		`<div id=b style="font-size:1vi;writing-mode:vertical-lr;width:10vb;height:10em"></div>`)
	wantRect(t, p, "a", 0, 0, 40, 30)
	wantRect(t, p, "b", 0, 30, 40, 30)
	p = render(t, `<style>@container (inline-size = 70px) { i { width: 30px } } @container (width > 0px) { i { height: 1px } }</style>`+
		`<body style="margin:0"><div style="writing-mode:vertical-rl;height:70px;container-type:inline-size"><i id=a style="display:block"></i></div>`)
	if r := border(t, p, "a"); !near(r.W, 30) || !near(r.H, 70) {
		t.Errorf("the box in the container is %v", r)
	}
}

// vertical-align: middle puts the middle of an inline box half an x-height
// (here a quarter em) above the baseline of its parent.
func TestInlineMiddle(t *testing.T) {
	p := render(t, `<body style="margin:0;line-height:40px">a<span id=a style="font-size:8px;line-height:10px;vertical-align:middle">b</span>`)
	// The baseline is at 24.8px: the middle of the box is at 20.8px, and
	// its text of 8px is around it.
	r := byID(t, p, "a").spanRects[0]
	if !near(r.Y, 16.8) || !near(r.H, 8) {
		t.Errorf("the box is at %v, %v high", r.Y, r.H)
	}
}
