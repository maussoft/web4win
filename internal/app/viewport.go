package app

import (
	"math"

	"github.com/maussoft/web4win/internal/engine"
)

// Viewport is the page shown with its scroll position and selection, for
// the PageView of a platform.
type Viewport struct {
	SX, SY    float64     // the scroll position
	W, H      float64     // the size of the area, in device pixels
	Selection engine.Rect // in page coordinates; W == 0 when none

	page *engine.Page
}

// Size returns the size of the area that shows the page.
func (v *Viewport) Size() (float64, float64) { return v.W, v.H }

// Page returns the page shown.
func (v *Viewport) Page() *engine.Page { return v.page }

// Show changes the page shown. keepScroll keeps the scroll position (a
// relayout of the same document). It returns false when the page is of
// another document than the one before, which takes the selection.
func (v *Viewport) Show(p *engine.Page, keepScroll bool) (sameDoc bool) {
	sameDoc = v.page != nil && p != nil && v.page.Doc == p.Doc
	if !sameDoc {
		v.Selection = engine.Rect{}
	}
	v.page = p
	if !keepScroll {
		v.SX, v.SY = 0, 0
	}
	v.Clamp()
	return sameDoc
}

// Scroll returns the scroll position.
func (v *Viewport) Scroll() (x, y float64) { return v.SX, v.SY }

// SetScroll sets the scroll position for the page shown next.
func (v *Viewport) SetScroll(x, y float64) { v.SX, v.SY = x, y }

// Clamp keeps the scroll position inside the page.
func (v *Viewport) Clamp() {
	var mx, my float64
	if v.page != nil {
		mx, my = math.Max(0, v.page.W-v.W), math.Max(0, v.page.H-v.H)
	}
	v.SX = math.Max(0, math.Min(v.SX, mx))
	v.SY = math.Max(0, math.Min(v.SY, my))
}

// Move scrolls by dx, dy and tells whether that changed the position.
func (v *Viewport) Move(dx, dy float64) bool {
	ox, oy := v.SX, v.SY
	v.SX += dx
	v.SY += dy
	v.Clamp()
	return v.SX != ox || v.SY != oy
}

// LinkAt returns the link at a place in the area, or nil.
func (v *Viewport) LinkAt(x, y float64) *engine.Link {
	if v.page == nil {
		return nil
	}
	return v.page.LinkAt(x, y, v.SX, v.SY)
}

// ControlAt returns the form control at a place in the area, or nil.
func (v *Viewport) ControlAt(x, y float64) *engine.Control {
	if v.page == nil {
		return nil
	}
	return v.page.ControlAt(x, y, v.SX, v.SY)
}

// Drag selects what is between two places in the area.
func (v *Viewport) Drag(x0, y0, x1, y1 float64) {
	v.Selection = engine.Rect{X: min(x0, x1) + v.SX, Y: min(y0, y1) + v.SY, W: max(x0, x1) - min(x0, x1), H: max(y0, y1) - min(y0, y1)}
}

// SelectedText returns the text in the selection rectangle.
func (v *Viewport) SelectedText() string {
	if v.page == nil || v.Selection.W == 0 {
		return ""
	}
	return v.page.TextInRect(v.Selection)
}

// SelectPage selects the whole page.
func (v *Viewport) SelectPage() {
	if v.page != nil {
		v.Selection = engine.Rect{W: v.page.W, H: v.page.H}
	}
}

// Clickable tells whether a click on the control does something, so that
// the mouse shows a hand over it.
func Clickable(c *engine.Control) bool {
	if c == nil {
		return false
	}
	switch c.Kind {
	case engine.CtlSubmit, engine.CtlCheckbox, engine.CtlRadio, engine.CtlSelect, engine.CtlReset:
		return true
	}
	return false
}

// ScrollKey is a key that scrolls the page.
type ScrollKey int

// The keys that scroll.
const (
	KeyUp ScrollKey = iota
	KeyDown
	KeyLeft
	KeyRight
	KeyPageUp
	KeyPageDown
	KeyHome
	KeyEnd
)

// KeyDelta returns how far a key scrolls, where line is the height of a
// step of the arrow keys.
func (v *Viewport) KeyDelta(k ScrollKey, line float64) (dx, dy float64) {
	switch k {
	case KeyUp:
		return 0, -line
	case KeyDown:
		return 0, line
	case KeyLeft:
		return -line, 0
	case KeyRight:
		return line, 0
	case KeyPageUp:
		return 0, line - v.H
	case KeyPageDown:
		return 0, v.H - line
	case KeyHome:
		return -v.SX, -v.SY
	case KeyEnd:
		return 0, 1e12
	}
	return 0, 0
}

// VisibleOps drops drawing operations that are far outside the viewport,
// keeping clips balanced.
func VisibleOps(ops []engine.Op, sy, h float64) []engine.Op {
	if len(ops) < 2000 {
		return ops
	}
	out := make([]engine.Op, 0, 512)
	top, bottom := sy-200, sy+h+200
	for _, op := range ops {
		if op.Fixed {
			out = append(out, op)
			continue
		}
		switch op.Kind {
		case engine.OpClip, engine.OpUnclip, engine.OpMask, engine.OpMaskEnd, engine.OpLayer, engine.OpLayerEnd:
			out = append(out, op)
		case engine.OpText:
			if op.Y < top || op.Y-200 > bottom {
				continue
			}
			out = append(out, op)
		case engine.OpPoly:
			out = append(out, op)
		default:
			if op.R.Y > bottom || op.R.Y+op.R.H < top {
				continue
			}
			out = append(out, op)
		}
	}
	return out
}
