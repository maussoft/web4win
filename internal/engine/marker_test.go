package engine

import (
	"strings"
	"testing"
)

// TestMarkerRelayout checks that a list item that is laid out more than
// once, as in flex items that grow, keeps one marker.
func TestMarkerRelayout(t *testing.T) {
	for _, outer := range []string{
		`<div>X</div>`,
		`<div style="display:flex;flex-direction:column;height:500px"><div style="flex:1;display:flex;flex-direction:column"><div style="flex:1">X</div></div></div>`,
		`<div style="display:flex;flex-direction:column;min-height:500px"><div style="flex-grow:1">X</div></div>`,
	} {
		p := render(t, strings.Replace(outer, "X", `<ul><li>one two three four five six seven eight nine ten eleven twelve</li><li>two</li></ul>`, 1))
		n := 0
		for _, op := range p.Ops {
			if op.Kind == OpEllipse {
				n++
			}
		}
		if n != 2 {
			t.Errorf("%s: %d markers, want 2", outer, n)
		}
	}
}
