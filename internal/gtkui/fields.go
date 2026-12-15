//go:build linux

package gtkui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unsafe"

	"github.com/jwijenbergh/puregotk/v4/gdk"
	"github.com/jwijenbergh/puregotk/v4/gtk"
	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/net/html"
)

// field is a GTK text field over a text field of the page, as the edit
// controls on Windows. The page draws its border and padding; the field
// covers the content box.
type field struct {
	node   *html.Node
	kind   engine.ControlKind
	widget *gtk.Widget   // what lies over the page
	entry  *gtk.Entry    // of one line
	text   *gtk.TextView // of a textarea, in widget
	r      engine.Rect   // the content box
	fixed  bool
	css    string  // the font
	buffer uintptr // of its text
}

// fields holds the text fields of the page.
type fields struct {
	v      *view
	over   *gtk.Overlay // over the page, where they are put
	all    map[*html.Node]*field
	byPtr  map[uintptr]*field // by widget
	style  *gtk.CssProvider   // the fonts, by name
	shown  string             // what style holds
	serial int

	// Functions that GTK calls, for all of them.
	onPlace    func(gtk.Overlay, uintptr, *uintptr) bool
	onEnter    func(gtk.Entry)
	onInserted func(gtk.EntryBuffer, uint32, string, uint32)
	onDeleted  func(gtk.EntryBuffer, uint32, uint32)
	onChanged  func(gtk.TextBuffer)
	onKeyDown  func(gtk.EventControllerKey, uint32, uint32, gdk.ModifierType) bool
	onKeyUp    func(gtk.EventControllerKey, uint32, uint32, gdk.ModifierType)
	onFocus    func(gtk.EventControllerFocus)
	onBlur     func(gtk.EventControllerFocus)
	byBuffer   map[uintptr]*field
	removing   bool // a field goes, which the scripts do not hear of
}

func newFields(v *view, over *gtk.Overlay) *fields {
	fs := &fields{v: v, over: over, all: map[*html.Node]*field{}, byPtr: map[uintptr]*field{}, byBuffer: map[uintptr]*field{}, style: gtk.NewCssProvider()}
	gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), fs.style, 600)
	fs.onPlace = func(_ gtk.Overlay, child uintptr, alloc *uintptr) bool {
		f := fs.byPtr[child]
		if f == nil {
			return false // the page and the status
		}
		*(*gdk.Rectangle)(unsafe.Pointer(alloc)) = fs.place(f)
		return true
	}
	over.ConnectGetChildPosition(&fs.onPlace)
	fs.onEnter = func(e gtk.Entry) {
		if f := fs.byPtr[e.Ptr]; f != nil {
			n := f.node
			// After GTK is done with the key.
			v.w.Post(func() { v.w.b.SubmitField(n) })
		}
	}
	typed := func(buf uintptr) {
		if f := fs.byBuffer[buf]; f != nil {
			v.w.b.Edit(f.node, f.value())
		}
	}
	fs.onInserted = func(b gtk.EntryBuffer, _ uint32, _ string, _ uint32) { typed(b.Ptr) }
	fs.onDeleted = func(b gtk.EntryBuffer, _, _ uint32) { typed(b.Ptr) }
	fs.onChanged = func(b gtk.TextBuffer) { typed(b.Ptr) }
	// The scripts hear of the keys and the focus of the fields.
	of := func(c *gtk.EventController) *field {
		if w := c.GetWidget(); w != nil && !fs.removing {
			return fs.byPtr[w.GoPointer()]
		}
		return nil
	}
	fs.onKeyDown = func(c gtk.EventControllerKey, keyval, _ uint32, m gdk.ModifierType) bool {
		f := of(&c.EventController)
		return f != nil && v.w.b.Key(f.node, true, keyEvent(keyval, m))
	}
	fs.onKeyUp = func(c gtk.EventControllerKey, keyval, _ uint32, m gdk.ModifierType) {
		if f := of(&c.EventController); f != nil {
			v.w.b.Key(f.node, false, keyEvent(keyval, m))
		}
	}
	fs.onFocus = func(c gtk.EventControllerFocus) {
		if f := of(&c.EventController); f != nil {
			v.w.b.FocusField(f.node, true)
		}
	}
	fs.onBlur = func(c gtk.EventControllerFocus) {
		if f := of(&c.EventController); f != nil {
			v.w.b.FocusField(f.node, false)
		}
	}
	return fs
}

// place returns where f goes, in units of the window.
func (fs *fields) place(f *field) gdk.Rectangle {
	v := fs.v
	d := v.w.device
	x, y := f.r.X, f.r.Y
	if !f.fixed {
		x, y = x-v.SX, y-v.SY
	}
	x, y, w, h := math.Round(x/d), math.Round(y/d), math.Round(f.r.W/d), math.Round(f.r.H/d)
	var minH, natH int32
	f.widget.Measure(gtk.OrientationVerticalValue, int32(w), &minH, &natH, nil, nil)
	if f.entry != nil && float64(natH) < h {
		// Browsers center the line in a taller field.
		y += math.Floor((h - float64(natH)) / 2)
		h = float64(natH)
	}
	h = max(h, float64(minH))
	var minW, natW int32
	f.widget.Measure(gtk.OrientationHorizontalValue, int32(h), &minW, &natW, nil, nil)
	w = max(w, float64(minW))
	return gdk.Rectangle{X: int32(x), Y: int32(y), Width: int32(w), Height: int32(h)}
}

// sync makes, moves and removes the fields for the text fields of the page.
func (fs *fields) sync() {
	p := fs.v.Page()
	if p == nil {
		fs.clear()
		return
	}
	seen := map[*html.Node]bool{}
	for i := range p.Controls {
		c := &p.Controls[i]
		if c.Kind != engine.CtlText && c.Kind != engine.CtlPassword && c.Kind != engine.CtlTextArea {
			continue
		}
		if c.Content.W < 4 || c.Content.H < 4 || seen[c.Node] {
			continue
		}
		seen[c.Node] = true
		f := fs.all[c.Node]
		if f != nil && f.kind != c.Kind {
			fs.remove(f)
			f = nil
		}
		if f == nil {
			f = fs.add(p.Doc, c)
		}
		f.r, f.fixed = c.Content, c.Fixed
		f.css = fontCSS(c.Font, fs.v.w.device)
	}
	for n, f := range fs.all {
		if !seen[n] {
			fs.remove(f)
		}
	}
	fs.restyle()
	fs.over.QueueAllocate()
}

// moved puts the fields where the page is now.
func (fs *fields) moved() {
	if len(fs.all) > 0 {
		fs.over.QueueAllocate()
	}
}

func (fs *fields) add(doc *engine.Document, c *engine.Control) *field {
	fs.serial++
	f := &field{node: c.Node, kind: c.Kind}
	if c.Kind == engine.CtlTextArea {
		f.text = gtk.NewTextView()
		f.text.SetWrapMode(gtk.WrapWordCharValue)
		buf := f.text.GetBuffer()
		buf.SetText(doc.InputValue(c.Node), -1)
		buf.ConnectChanged(&fs.onChanged)
		f.buffer = buf.Ptr
		room := gtk.NewScrolledWindow()
		room.SetPolicy(gtk.PolicyNeverValue, gtk.PolicyAutomaticValue)
		room.SetChild(&f.text.Widget)
		f.widget = &room.Widget
	} else {
		f.entry = gtk.NewEntry()
		f.entry.SetHasFrame(false)
		f.entry.SetText(doc.InputValue(c.Node))
		if ph := engine.Attr(c.Node, "placeholder"); ph != "" {
			f.entry.SetPlaceholderText(ph)
		}
		if c.Kind == engine.CtlPassword {
			f.entry.SetVisibility(false)
		}
		if n, err := strconv.Atoi(engine.Attr(c.Node, "maxlength")); err == nil && n > 0 {
			f.entry.SetMaxLength(int32(min(n, math.MaxInt32)))
		}
		f.entry.ConnectActivate(&fs.onEnter)
		buf := f.entry.GetBuffer()
		buf.ConnectInsertedText(&fs.onInserted)
		buf.ConnectDeletedText(&fs.onDeleted)
		f.buffer = buf.Ptr
		f.widget = &f.entry.Widget
	}
	keys := gtk.NewEventControllerKey()
	keys.SetPropagationPhase(gtk.PhaseCaptureValue) // before the field types
	keys.ConnectKeyPressed(&fs.onKeyDown)
	keys.ConnectKeyReleased(&fs.onKeyUp)
	f.widget.AddController(&keys.EventController)
	focus := gtk.NewEventControllerFocus()
	focus.ConnectEnter(&fs.onFocus)
	focus.ConnectLeave(&fs.onBlur)
	f.widget.AddController(&focus.EventController)
	f.widget.AddCssClass("field")
	f.widget.SetName("field" + strconv.Itoa(fs.serial))
	fs.over.AddOverlay(f.widget)
	fs.over.SetClipOverlay(f.widget, true)
	fs.all[c.Node] = f
	fs.byPtr[f.widget.GoPointer()] = f
	fs.byBuffer[f.buffer] = f
	return f
}

func (fs *fields) remove(f *field) {
	fs.removing = true
	fs.over.RemoveOverlay(f.widget)
	fs.removing = false
	delete(fs.all, f.node)
	delete(fs.byPtr, f.widget.GoPointer())
	delete(fs.byBuffer, f.buffer)
}

func (fs *fields) clear() {
	for _, f := range fs.all {
		fs.remove(f)
	}
}

// restyle gives the fields the fonts of the page.
func (fs *fields) restyle() {
	var b strings.Builder
	for _, f := range fs.all {
		fmt.Fprintf(&b, "#%s { %s }\n", f.widget.GetName(), f.css)
	}
	if s := b.String(); s != fs.shown {
		fs.shown = s
		fs.style.LoadFromString(s)
	}
}

// flush stores the text of the fields in the document.
func (fs *fields) flush(doc *engine.Document) {
	for n, f := range fs.all {
		doc.SetValue(n, f.value())
	}
}

func (f *field) value() string {
	if f.entry != nil {
		return f.entry.GetText()
	}
	var start, end gtk.TextIter
	buf := f.text.GetBuffer()
	buf.GetBounds(&start, &end)
	return buf.GetText(&start, &end, false)
}

// focus puts the caret in the field.
func (f *field) focus() {
	if f.text != nil {
		f.text.GrabFocus()
	} else {
		f.entry.GrabFocusWithoutSelecting()
	}
}

// fontCSS returns the font of a field in CSS of GTK.
func fontCSS(fd engine.FontDesc, device float64) string {
	var fam []string
	for _, n := range fd.Family {
		switch strings.ToLower(n) {
		case "serif", "sans-serif", "monospace", "cursive", "fantasy", "system-ui":
			fam = append(fam, strings.ToLower(n))
		default:
			if n != "" && !strings.ContainsAny(n, "\"\\\n\r{};") {
				fam = append(fam, strconv.Quote(n))
			}
		}
	}
	if len(fam) == 0 {
		fam = []string{"sans-serif"}
	}
	style := "normal"
	if fd.Italic {
		style = "italic"
	}
	weight := min(max(fd.Weight, 100), 900)
	if fd.Weight == 0 {
		weight = 400
	}
	size := fd.Size / device
	if size <= 0 {
		size = 13
	}
	return fmt.Sprintf("font-family: %s; font-size: %.2fpx; font-weight: %d; font-style: %s;", strings.Join(fam, ", "), size, weight, style)
}
