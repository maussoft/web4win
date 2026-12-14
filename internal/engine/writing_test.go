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
