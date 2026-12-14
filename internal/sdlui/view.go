//go:build linux

package sdlui

import (
	"math"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/maussoft/web4win/internal/app"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/raster"
)

// view is the app.PageView: it draws the page with a scroll bar on its
// right. Places are in pixels of the window.
type view struct {
	app.Viewport
	w      *Window
	canvas raster.Canvas
	bar    float64 // the width of the scroll bar

	hover        *engine.Link
	hand         bool    // the mouse is over something to click on
	pressed      bool    // the left button went down on the page
	dragged      bool    // and the mouse moved since, which selects
	downX, downY float64 // where the button went down
	thumb        bool    // the thumb of the scroll bar is dragged
	grab         float64 // where in the thumb
}

// resize fits the view in a window of w x h pixels.
func (v *view) resize(w, h int) {
	v.bar = math.Round(12 * v.w.Scale())
	v.W, v.H = math.Max(0, float64(w)-v.bar), float64(h)
}

// SetPage implements app.PageView.
func (v *view) SetPage(p *engine.Page, keepScroll bool) {
	v.Show(p, keepScroll)
	v.hover, v.hand = nil, false
	v.w.dirty = true
}

// ScrollTo implements app.PageView.
func (v *view) ScrollTo(y float64) { v.scrollBy(0, y-v.SY) }

func (v *view) scrollBy(dx, dy float64) {
	if v.Move(dx, dy) {
		v.w.dirty = true
	}
}

// The text fields of forms are not there yet.

// FlushEdits implements app.PageView.
func (v *view) FlushEdits() {}

// ClearEdits implements app.PageView.
func (v *view) ClearEdits() {}

// Focus implements app.PageView.
func (v *view) Focus() {}

// FocusFirstField implements app.PageView.
func (v *view) FocusFirstField() bool { return false }

// SelectAll implements app.PageView.
func (v *view) SelectAll() {
	v.SelectPage()
	v.w.dirty = true
}

// lineStep is how far an arrow key scrolls.
func (v *view) lineStep() float64 { return math.Round(40 * v.w.Scale()) }

// thumbRect returns the place of the thumb of the scroll bar; ok is false
// when the whole page is in view.
func (v *view) thumbRect() (y, h float64, ok bool) {
	p := v.Page()
	if p == nil || p.H <= v.H || v.H <= 0 {
		return 0, 0, false
	}
	h = math.Min(v.H, math.Max(v.H*v.H/p.H, 2*v.bar))
	return (v.H - h) * v.SY / (p.H - v.H), h, true
}

// dragThumb scrolls so that the top of the thumb is at y.
func (v *view) dragThumb(y float64) {
	if _, h, ok := v.thumbRect(); ok && v.H > h {
		v.ScrollTo(y / (v.H - h) * (v.Page().H - v.H))
	}
}

func (v *view) mouseDown(x, y float64) {
	if x >= v.W {
		at, h, ok := v.thumbRect()
		switch {
		case !ok:
		case y < at:
			v.scrollBy(v.KeyDelta(app.KeyPageUp, v.lineStep()))
		case y >= at+h:
			v.scrollBy(v.KeyDelta(app.KeyPageDown, v.lineStep()))
		default:
			v.thumb, v.grab = true, y-at
		}
		return
	}
	v.pressed, v.dragged = true, false
	v.downX, v.downY = x, y
	if v.Selection.W > 0 {
		v.Selection = engine.Rect{}
		v.w.dirty = true
	}
}

func (v *view) mouseMove(x, y float64) {
	switch {
	case v.thumb:
		v.dragThumb(y - v.grab)
	case v.pressed:
		if far := 4 * v.w.Scale(); math.Abs(x-v.downX) > far || math.Abs(y-v.downY) > far {
			v.dragged = true
		}
		if !v.dragged {
			return
		}
		// Scroll when dragging past the edges; the selection starts at
		// the same place of the page.
		old := v.SY
		if y > v.H {
			v.scrollBy(0, v.lineStep())
		} else if y < 0 {
			v.scrollBy(0, -v.lineStep())
		}
		v.downY -= v.SY - old
		v.Drag(x, y, v.downX, v.downY)
		v.w.dirty = true
	default:
		v.updateHover(x, y)
	}
}

func (v *view) mouseUp(x, y float64, ctrl, shift bool) {
	click := v.pressed && !v.dragged
	v.pressed, v.thumb = false, false
	if !click {
		v.updateHover(x, y)
		return
	}
	if c := v.ControlAt(x, y); c != nil {
		px, py := v.OnPage(c, x, y)
		v.w.b.Control(c, px, py)
	} else if l := v.LinkAt(x, y); l != nil {
		v.w.b.ClickLink(l, app.LinkTarget(ctrl, shift))
	}
}

// updateHover shows what is under the mouse: the address of a link in the
// status, and a hand.
func (v *view) updateHover(x, y float64) {
	var l *engine.Link
	var c *engine.Control
	if x >= 0 && x < v.W && y >= 0 && y < v.H {
		l, c = v.LinkAt(x, y), v.ControlAt(x, y)
	}
	v.hand = l != nil || app.Clickable(c)
	was, is := "", ""
	if v.hover != nil {
		was = v.hover.URL
	}
	if l != nil {
		is = l.URL
	}
	v.hover = l
	if was != is {
		v.w.b.Hover(is)
	}
}

// draw draws the page, the selection and the scroll bar.
func (v *view) draw(r *sdl.Renderer) error {
	if p := v.Page(); p != nil && v.W > 0 && v.H > 0 {
		img := v.canvas.Draw(p, int(v.W), int(v.H), v.SX, v.SY)
		if err := v.w.page.update(r, img); err != nil {
			return err
		}
		if err := v.w.page.draw(r, 0, 0); err != nil {
			return err
		}
		if s := v.Selection; s.W > 0 {
			r.SetDrawColor(0, 120, 215, 60)
			area := engine.Rect{X: s.X - v.SX, Y: s.Y - v.SY, W: s.W, H: s.H}.Intersect(engine.Rect{W: v.W, H: v.H})
			fill(r, area.X, area.Y, area.W, area.H)
		}
	}
	r.SetDrawColor(0xf3, 0xf3, 0xf3, 255)
	fill(r, v.W, 0, v.bar, v.H)
	if y, h, ok := v.thumbRect(); ok {
		pad := math.Round(v.bar / 4)
		r.SetDrawColor(0xa0, 0xa3, 0xa8, 255)
		if v.thumb {
			r.SetDrawColor(0x70, 0x73, 0x78, 255)
		}
		fill(r, v.W+pad, math.Round(y)+pad, v.bar-2*pad, math.Round(h)-2*pad)
	}
	return nil
}

func fill(r *sdl.Renderer, x, y, w, h float64) {
	r.RenderFillRect(&sdl.FRect{X: float32(x), Y: float32(y), W: float32(w), H: float32(h)})
}
