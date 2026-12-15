//go:build linux

package gtkui

import (
	"image"
	"math"

	"github.com/jwijenbergh/puregotk/v4/gdk"
	"github.com/jwijenbergh/puregotk/v4/glib"
	"github.com/jwijenbergh/puregotk/v4/gtk"
	"github.com/maussoft/web4win/internal/app"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/raster"
	"golang.org/x/net/html"
)

// view is the app.PageView: it draws the page, with a scroll bar beside
// it. Places are in pixels of the screen.
type view struct {
	app.Viewport
	w      *Window
	canvas raster.Canvas
	pix    []byte // what the canvas drew, with the selection

	area    *gtk.DrawingArea // takes the events; it draws nothing
	picture *gtk.Picture     // the page, over it
	scroll  *gtk.Adjustment  // of the scroll bar
	syncing bool             // the scroll bar follows the page
	fields  *fields

	hover        *engine.Link
	cursor       string  // the name of the cursor the mouse shows
	mx, my       float64 // where the mouse is
	pressed      bool    // the left button went down on the page
	dragged      bool    // and the mouse moved since, which selects
	downX, downY float64 // where the button went down
	zoomed       float64 // how far the wheel turned for the next zoom step

	onKeyDown func(gtk.EventControllerKey, uint32, uint32, gdk.ModifierType) bool
	onKeyUp   func(gtk.EventControllerKey, uint32, uint32, gdk.ModifierType)
}

// newView makes the widgets of the page and returns the one to put in the
// window.
func newView(w *Window) (*view, *gtk.Widget) {
	v := &view{w: w, area: gtk.NewDrawingArea(), picture: gtk.NewPicture(), mx: -1, my: -1}
	v.area.SetFocusable(true)
	v.area.SetHexpand(true)
	v.area.SetVexpand(true)
	v.picture.SetCanShrink(true)
	v.picture.SetContentFit(gtk.ContentFitFillValue)
	v.picture.SetCanTarget(false)
	page := gtk.NewOverlay()
	page.SetChild(&v.area.Widget)
	page.AddOverlay(&v.picture.Widget)
	v.fields = newFields(v, page)
	over := gtk.NewOverlay() // the status goes over the fields
	over.SetChild(&page.Widget)
	over.AddOverlay(&w.label.Widget)
	v.scroll = gtk.NewAdjustment(0, 0, 0, 0, 0, 0)
	box := gtk.NewBox(gtk.OrientationHorizontalValue, 0)
	box.Append(&over.Widget)
	box.Append(&gtk.NewScrollbar(gtk.OrientationVerticalValue, v.scroll).Widget)

	resized := func(gtk.DrawingArea, int32, int32) { w.measure() }
	v.area.ConnectResize(&resized)
	scrolled := func(gtk.Adjustment) {
		if !v.syncing {
			v.ScrollTo(math.Round(v.scroll.GetValue()))
		}
	}
	v.scroll.ConnectValueChanged(&scrolled)

	motion := gtk.NewEventControllerMotion()
	moved := func(_ gtk.EventControllerMotion, x, y float64) {
		x, y = w.pixel(x), w.pixel(y)
		if v.Page() != nil {
			ctrl, shift := held(&motion.EventController)
			w.b.MouseMove(v.ElementAt(x, y), x, y, ctrl, shift)
		}
		v.mouseMove(x, y)
	}
	motion.ConnectMotion(&moved)
	left := func(gtk.EventControllerMotion) {
		w.b.MouseMove(nil, -1, -1, false, false)
		if !v.pressed {
			v.updateHover(-1, -1)
		}
	}
	motion.ConnectLeave(&left)
	v.area.AddController(&motion.EventController)

	click := gtk.NewGestureClick()
	click.SetButton(0) // all of them
	down := func(_ gtk.GestureClick, n int32, x, y float64) {
		v.area.GrabFocus()
		switch click.GetCurrentButton() {
		case 1:
			if c := v.ControlAt(w.pixel(x), w.pixel(y)); c != nil && v.fields.all[c.Node] != nil {
				// Its padding, around the GTK field.
				v.fields.all[c.Node].focus()
				return
			}
			v.mouseDown(w.pixel(x), w.pixel(y), int(n))
		case 3:
			w.commandMenu(w.b.PageMenu(v.LinkAt(w.pixel(x), w.pixel(y))), &v.area.Widget, gdk.Rectangle{X: int32(x), Y: int32(y), Width: 1, Height: 1}, gtk.AlignStartValue)
		}
	}
	click.ConnectPressed(&down)
	up := func(_ gtk.GestureClick, _ int32, x, y float64) {
		x, y = w.pixel(x), w.pixel(y)
		switch click.GetCurrentButton() {
		case 1:
			ctrl, shift := held(&click.EventController)
			v.mouseUp(x, y, ctrl, shift)
		case 2:
			if l := v.LinkAt(x, y); l != nil {
				w.b.ClickLink(l, app.LinkNewTab)
			}
		case 8:
			w.b.Run(app.CmdBack)
		case 9:
			w.b.Run(app.CmdForward)
		}
	}
	click.ConnectReleased(&up)
	v.area.AddController(&click.EventController)

	keys := gtk.NewEventControllerKey()
	keys.SetPropagationPhase(gtk.PhaseCaptureValue) // before the keys of the page
	v.onKeyDown = func(_ gtk.EventControllerKey, keyval, _ uint32, m gdk.ModifierType) bool {
		return w.b.Key(nil, true, keyEvent(keyval, m))
	}
	v.onKeyUp = func(_ gtk.EventControllerKey, keyval, _ uint32, m gdk.ModifierType) {
		w.b.Key(nil, false, keyEvent(keyval, m))
	}
	keys.ConnectKeyPressed(&v.onKeyDown)
	keys.ConnectKeyReleased(&v.onKeyUp)
	v.area.AddController(&keys.EventController)

	wheel := gtk.NewEventControllerScroll(gtk.EventControllerScrollBothAxesValue)
	turned := func(_ gtk.EventControllerScroll, dx, dy float64) bool {
		ctrl, shift := held(&wheel.EventController)
		v.wheel(dx, dy, wheel.GetUnit() == gdk.ScrollUnitWheelValue, ctrl, shift)
		return true
	}
	wheel.ConnectScroll(&turned)
	v.area.AddController(&wheel.EventController)
	return v, &box.Widget
}

// SetPage implements app.PageView.
func (v *view) SetPage(p *engine.Page, keepScroll bool) {
	if !v.Show(p, keepScroll) {
		v.ClearEdits()
	}
	if v.hover != nil {
		v.hover = nil
		v.w.b.Hover("")
	}
	v.fields.sync()
	v.w.redraw()
}

// ScrollTo implements app.PageView.
func (v *view) ScrollTo(y float64) { v.scrollBy(0, y-v.SY) }

func (v *view) scrollBy(dx, dy float64) {
	if v.Move(dx, dy) {
		v.fields.moved()
		v.w.redraw()
		v.w.b.Scrolled()
	}
}

// FlushEdits implements app.PageView.
func (v *view) FlushEdits() {
	if p := v.Page(); p != nil {
		v.fields.flush(p.Doc)
	}
}

// ClearEdits implements app.PageView.
func (v *view) ClearEdits() { v.fields.clear() }

// Focus implements app.PageView.
func (v *view) Focus() { v.area.GrabFocus() }

// FocusFirstField implements app.PageView.
func (v *view) FocusFirstField() bool {
	p := v.Page()
	if p == nil {
		return false
	}
	for _, c := range p.Controls {
		if f := v.fields.all[c.Node]; f != nil && hasAttr(c.Node, "autofocus") {
			f.focus()
			return true
		}
	}
	return false
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

// SelectAll implements app.PageView.
func (v *view) SelectAll() {
	v.SelectPage()
	v.w.redraw()
}

// lineStep is how far an arrow key scrolls.
func (v *view) lineStep() float64 { return math.Round(40 * v.w.Scale()) }

// wheel scrolls by dx, dy: steps of a wheel, or units of the window of a
// touchpad.
func (v *view) wheel(dx, dy float64, steps, ctrl, shift bool) {
	if ctrl {
		if !steps {
			dy /= 40
		}
		v.zoomed -= dy
		for ; v.zoomed >= 1; v.zoomed-- {
			v.w.b.Zoom(1)
		}
		for ; v.zoomed <= -1; v.zoomed++ {
			v.w.b.Zoom(-1)
		}
		return
	}
	if shift && dx == 0 {
		dx, dy = dy, 0
	}
	by := v.w.device
	if steps {
		by = 3 * v.lineStep()
	}
	if v.mx < 0 || !v.w.b.ScrollAt(v.mx, v.my, math.Round(dx*by), math.Round(dy*by)) {
		v.scrollBy(math.Round(dx*by), math.Round(dy*by))
	}
	v.updateHover(v.mx, v.my)
}

// mouseDown handles the left button going down for the nth time in a
// row: a double click selects a word, a triple click a paragraph.
func (v *view) mouseDown(x, y float64, n int) {
	if v.w.b.BarDown(x, y) {
		return
	}
	v.pressed, v.dragged = true, false
	v.downX, v.downY = x, y
	if n >= 2 && n <= 3 {
		sel := v.SelectWord
		if n == 3 {
			sel = v.SelectParagraph
		}
		if sel(x, y) {
			// Not a click, nor the start of a drag.
			v.pressed = false
			v.w.redraw()
			return
		}
	}
	if v.ClearSelection() {
		v.w.redraw()
	}
}

func (v *view) mouseMove(x, y float64) {
	v.mx, v.my = x, y
	switch {
	case v.w.b.BarDrag(x, y):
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
		v.Select(v.downX, v.downY, x, y)
		v.w.redraw()
	default:
		v.updateHover(x, y)
	}
}

func (v *view) mouseUp(x, y float64, ctrl, shift bool) {
	if v.w.b.BarUp() {
		return
	}
	click := v.pressed && !v.dragged
	v.pressed = false
	if !click {
		v.updateHover(x, y)
		return
	}
	v.w.b.Click(v.ElementAt(x, y), x, y, ctrl, shift, func() {
		if c := v.ControlAt(x, y); c != nil {
			px, py := v.OnPage(c, x, y)
			v.w.b.Control(c, px, py)
		} else if l := v.LinkAt(x, y); l != nil {
			v.w.b.ClickLink(l, app.LinkTarget(ctrl, shift))
		}
	})
}

// FocusNode puts the caret in the text field of n, for a script.
func (v *view) FocusNode(n *html.Node) bool {
	if f := v.fields.all[n]; f != nil {
		f.focus()
		return true
	}
	return false
}

// updateHover shows what is under the mouse: the address of a link in the
// status, and a hand.
func (v *view) updateHover(x, y float64) {
	var l *engine.Link
	var c *engine.Control
	bar := x >= 0 && v.w.b.OverBar(x, y)
	if x >= 0 && x < v.W && y >= 0 && y < v.H && !bar {
		l, c = v.LinkAt(x, y), v.ControlAt(x, y)
	}
	cursor := "default"
	switch {
	case bar:
	case l != nil || app.Clickable(c):
		cursor = "pointer"
	case c == nil && x >= 0 && v.OverText(x, y):
		cursor = "text"
	}
	if cursor != v.cursor {
		v.cursor = cursor
		v.area.SetCursorFromName(cursor)
	}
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

// draw shows the page and sets the scroll bar.
func (v *view) draw() {
	p := v.Page()
	pageH := v.H
	if p != nil {
		pageH = math.Max(p.H, v.H)
	}
	v.syncing = true
	v.scroll.Configure(v.SY, 0, pageH, v.lineStep(), math.Max(v.H-v.lineStep(), 0), v.H)
	v.syncing = false
	if p == nil || v.W < 1 || v.H < 1 {
		v.picture.SetVisible(false)
		return
	}
	img := v.canvas.Draw(p, int(v.W), int(v.H), v.SX, v.SY)
	if rs := v.SelectionRects(); len(rs) > 0 {
		// Not in the image of the canvas, which is used for the next one.
		v.pix = append(v.pix[:0], img.Pix...)
		img = &image.RGBA{Pix: v.pix, Stride: img.Stride, Rect: img.Rect}
		for _, s := range rs {
			tint(img, image.Rect(int(math.Round(s.X-v.SX)), int(math.Round(s.Y-v.SY)), int(math.Round(s.X+s.W-v.SX)), int(math.Round(s.Y+s.H-v.SY))))
		}
	}
	b := glib.NewBytes(img.Pix, uint(len(img.Pix))) // a copy
	t := gdk.NewMemoryTexture(int32(img.Rect.Dx()), int32(img.Rect.Dy()), gdk.MemoryR8g8b8a8PremultipliedValue, b, uint(img.Stride))
	v.picture.SetPaintable(t)
	v.picture.SetVisible(true)
	t.Unref()
	b.Unref()
}

// tint lays the colour of the selection over r.
func tint(img *image.RGBA, r image.Rectangle) {
	r = r.Intersect(img.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := img.Pix[img.PixOffset(r.Min.X, y):img.PixOffset(r.Max.X, y)]
		for i := 0; i+3 < len(row); i += 4 {
			row[i] = uint8(int(row[i]) * 195 / 255)
			row[i+1] = uint8((int(row[i+1])*195 + 120*60) / 255)
			row[i+2] = uint8((int(row[i+2])*195 + 215*60) / 255)
		}
	}
}
