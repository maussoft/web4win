package app

import (
	"math"

	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/net/html"
)

// Viewport is the page shown with its scroll position and selection, for
// the PageView of a platform.
type Viewport struct {
	SX, SY float64 // the scroll position
	W, H   float64 // the size of the area, in device pixels

	page *engine.Page
	// The selection runs from anchor, where the mouse went down, to
	// focus, in the text of the page.
	anchor, focus engine.TextPos
	selecting     bool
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
	if !sameDoc || p == nil || len(p.Ops) != len(v.page.Ops) {
		// The places in the text are of the ops of the page.
		v.selecting = false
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

// ElementAt returns the element that a click at a place in the area is
// on, or nil.
func (v *Viewport) ElementAt(x, y float64) *html.Node {
	if v.page == nil {
		return nil
	}
	if l := v.page.LinkAt(x, y, v.SX, v.SY); l != nil && l.Node != nil {
		if n := v.page.ElementAt(x, y, v.SX, v.SY); n != nil && isBelow(n, l.Node) {
			return n
		}
		return l.Node
	}
	return v.page.ElementAt(x, y, v.SX, v.SY)
}

// isBelow tells whether n is a or in it.
func isBelow(n, a *html.Node) bool {
	for ; n != nil; n = n.Parent {
		if n == a {
			return true
		}
	}
	return false
}

// Select selects the text from where the mouse went down, x0, y0, to
// where it is, x1, y1, places in the area, as a browser does: along the
// lines of text between them, not a rectangle.
func (v *Viewport) Select(x0, y0, x1, y1 float64) {
	if v.page == nil {
		return
	}
	a, ok := v.page.TextPosAt(x0+v.SX, y0+v.SY)
	b, ok2 := v.page.TextPosAt(x1+v.SX, y1+v.SY)
	v.anchor, v.focus, v.selecting = a, b, ok && ok2 && a != b
}

// SelectWord selects the word at x, y in the area, for a double click,
// and SelectParagraph its paragraph, for a triple click. They return
// whether they selected something.
func (v *Viewport) SelectWord(x, y float64) bool {
	return v.selectAt(x, y, v.pageWordAt)
}

func (v *Viewport) SelectParagraph(x, y float64) bool {
	return v.selectAt(x, y, v.pageParagraphAt)
}

func (v *Viewport) pageWordAt(p engine.TextPos) (engine.TextPos, engine.TextPos) {
	return v.page.WordAt(p)
}

func (v *Viewport) pageParagraphAt(p engine.TextPos) (engine.TextPos, engine.TextPos) {
	return v.page.ParagraphAt(p)
}

func (v *Viewport) selectAt(x, y float64, f func(engine.TextPos) (engine.TextPos, engine.TextPos)) bool {
	if v.page == nil || !v.page.OverText(x+v.SX, y+v.SY) {
		return false
	}
	pos, ok := v.page.CharPosAt(x+v.SX, y+v.SY)
	if !ok {
		return false
	}
	v.anchor, v.focus = f(pos)
	v.selecting = v.anchor != v.focus
	return v.selecting
}

// OverText tells whether a place in the area is on text, where the mouse
// shows a text cursor.
func (v *Viewport) OverText(x, y float64) bool {
	return v.page != nil && v.page.OverText(x+v.SX, y+v.SY)
}

// ClearSelection selects nothing. It returns whether something was
// selected.
func (v *Viewport) ClearSelection() bool {
	was := v.selecting
	v.selecting = false
	return was
}

// SelectionRects returns the rectangles on the page that the selection
// covers, to draw it.
func (v *Viewport) SelectionRects() []engine.Rect {
	if v.page == nil || !v.selecting {
		return nil
	}
	return v.page.SelectionRects(v.anchor, v.focus)
}

// SelectedText returns the text selected.
func (v *Viewport) SelectedText() string {
	if v.page == nil || !v.selecting {
		return ""
	}
	return v.page.TextBetween(v.anchor, v.focus)
}

// SelectPage selects the whole page.
func (v *Viewport) SelectPage() {
	if v.page != nil {
		v.anchor, v.focus = v.page.FirstTextPos(), v.page.LastTextPos()
		v.selecting = v.anchor != v.focus
	}
}

// OnPage returns where x, y in the view is on the page, as the rectangle of
// control c is.
func (v *Viewport) OnPage(c *engine.Control, x, y float64) (float64, float64) {
	if c.Fixed {
		return x, y
	}
	return x + v.SX, y + v.SY
}

// Clickable tells whether a click on the control does something, so that
// the mouse shows a hand over it.
func Clickable(c *engine.Control) bool {
	if c == nil {
		return false
	}
	switch c.Kind {
	case engine.CtlSubmit, engine.CtlCheckbox, engine.CtlRadio, engine.CtlSelect, engine.CtlReset, engine.CtlRange:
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
