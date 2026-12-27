package app

import (
	"image"
	"maps"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/script"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// startScripts runs the scripts of the document the tab shows.
func (t *Tab) startScripts() {
	t.stopScripts()
	if t.doc == nil || t.closed {
		return
	}
	t.jsTitle = t.doc.Title
	t.doc.SetScripting()
	t.js = script.New(t.doc, &scriptHost{t: t, doc: t.doc}, t.b.client)
	t.js.Start()
}

// stopScripts stops the scripts of the page that the tab showed.
func (t *Tab) stopScripts() {
	if t.js != nil {
		t.js.Close()
		t.js = nil
	}
	t.jsDirty = false
}

// layoutNow lays out the page now when scripts changed it, or paints it
// when they scrolled a box, for scripts that ask where things are.
func (t *Tab) layoutNow() {
	switch {
	case !t.active():
	case t.jsDirty:
		t.b.Render(true)
	case t.paintDue:
		t.b.repaint()
	}
	t.paintDue = false
}

// repaintLater paints the page again soon, after scripts scrolled a box.
func (t *Tab) repaintLater() {
	if t.paintDue {
		return
	}
	t.paintDue = true
	t.b.win.Post(func() {
		if t.paintDue && t.active() {
			t.paintDue = false
			t.b.repaint()
		}
	})
}

// scriptHost is what the scripts of a document have of the browser.
type scriptHost struct {
	t   *Tab
	doc *engine.Document
}

// live tells whether the document is still the one the tab shows.
func (h *scriptHost) live() bool { return h.t.doc == h.doc && !h.t.closed }

func (h *scriptHost) Post(f func()) { h.t.b.win.Post(f) }

func (h *scriptHost) Changed(values bool) {
	t := h.t
	if !h.live() {
		return
	}
	if t.doc.Title != t.jsTitle {
		t.jsTitle = t.doc.Title
		t.changed()
	}
	if !t.active() {
		return
	}
	if values {
		// The fields show the values the scripts set; what was typed is
		// in the document already. Not while a field reports a key.
		if t.b.inField {
			t.b.clearLate = true
		} else {
			t.b.view.ClearEdits()
		}
	}
	t.jsDirty = true
	t.b.win.RenderSoon()
}

func (h *scriptHost) Navigate(u string, replace bool) {
	if !h.live() {
		return
	}
	h.t.navigate(fetch.Request{URL: u, Referer: h.doc.URL}, !replace)
}

func (h *scriptHost) Open(u string) {
	if h.live() {
		h.t.b.openInTab(u)
	}
}

func (h *scriptHost) Reload() {
	if h.live() {
		h.t.reloadPage()
	}
}

func (h *scriptHost) Go(delta int) {
	if !h.live() {
		return
	}
	if i := h.t.index + delta; i >= 0 && i < len(h.t.history) && delta != 0 {
		h.t.goTo(i)
	}
}

// SetURL changes the address of the page without loading it, as
// history.pushState: the entry in the history gets it too.
func (h *scriptHost) SetURL(u string) {
	t := h.t
	if !h.live() || t.index < 0 {
		return
	}
	t.history[t.index].url = u
	t.history[t.index].req = fetch.Request{URL: u}
	t.setAddress(u)
}

func (h *scriptHost) Submit(form, submitter *html.Node) {
	if h.live() && h.t.active() {
		h.t.b.submitNow(form, submitter)
	}
}

// Drawn shows what the scripts drew on a canvas on the page shown,
// without laying it out again.
func (h *scriptHost) Drawn(n *html.Node, img image.Image) bool {
	if !h.live() || !h.t.active() {
		return false
	}
	p := h.t.b.view.Page()
	if p == nil || p.Doc != h.doc || !p.ReplaceCanvas(n, img) {
		return false
	}
	h.t.b.view.SetPage(p, true)
	return true
}

// Fonts are those of the window, which draw the text of canvases.
func (h *scriptHost) Fonts() engine.FontSource { return h.t.b.win.Fonts() }

func (h *scriptHost) Alert(msg string) { h.dialog(msg, false, false, "") }

func (h *scriptHost) Confirm(msg string) bool {
	_, ok := h.dialog(msg, true, false, "")
	return ok
}

func (h *scriptHost) Prompt(msg, value string) (string, bool) {
	return h.dialog(msg, true, true, value)
}

// dialog shows a dialog of the page, titled by its host as browsers do.
func (h *scriptHost) dialog(msg string, cancel, input bool, value string) (string, bool) {
	if !h.live() {
		return "", false
	}
	title := Name
	if u, err := url.Parse(h.doc.URL); err == nil && u.Host != "" {
		title = u.Host + " says"
	}
	return h.t.b.win.PageDialog(title, msg, cancel, input, value)
}

func (h *scriptHost) Viewport() (w, hh, sx, sy float64) {
	t := h.t
	s := t.scale()
	if !t.active() {
		vw, vh := t.b.view.Size()
		return vw / s, vh / s, t.sx / s, t.sy / s
	}
	vw, vh := t.b.view.Size()
	x, y := t.b.view.Scroll()
	return vw / s, vh / s, x / s, y / s
}

func (h *scriptHost) ScrollTo(x, y float64) {
	if h.live() && h.t.active() {
		h.t.layoutNow()
		h.t.b.view.ScrollTo(y * h.t.scale())
	}
}

// BoxScroll tells where scroll container n is scrolled to.
func (h *scriptHost) BoxScroll(n *html.Node) (script.BoxScroll, bool) {
	s := h.scroller(n)
	if s == nil {
		return script.BoxScroll{}, false
	}
	k := s.Scale()
	return script.BoxScroll{X: s.X / k, Y: s.Y / k, MinX: s.MinX / k, MinY: s.MinY / k, MaxX: s.MaxX / k, MaxY: s.MaxY / k, W: s.R.W / k, H: s.R.H / k}, true
}

// ScrollBox scrolls scroll container n. The page is painted again later,
// or when the scripts ask where things are.
func (h *scriptHost) ScrollBox(n *html.Node, x, y float64) {
	s := h.scroller(n)
	if s == nil {
		return
	}
	k := s.Scale()
	if s.ScrollTo(x*k, y*k) {
		h.t.repaintLater()
		h.t.boxScrolled(n)
	}
}

// ScrollIntoView scrolls the scroll containers around n so that it shows
// in each.
func (h *scriptHost) ScrollIntoView(n *html.Node, top bool) {
	if h.live() && h.t.active() {
		h.t.layoutNow()
		h.t.b.revealInBoxes(n, top)
	}
}

// scroller returns the scroll container of element n on the page shown,
// laid out and painted first, or nil.
func (h *scriptHost) scroller(n *html.Node) *engine.Scroller {
	t := h.t
	if !h.live() || !t.active() || n == nil {
		return nil
	}
	t.layoutNow()
	if p := t.b.view.Page(); p != nil {
		return p.ScrollerOf(n)
	}
	return nil
}

func (h *scriptHost) Rect(n *html.Node) (x, y, w, hh float64, ok bool) {
	t := h.t
	if !h.live() || !t.active() {
		return 0, 0, 0, 0, false
	}
	t.layoutNow()
	p := t.b.view.Page()
	if p == nil {
		return 0, 0, 0, 0, false
	}
	r, fixed, ok := p.ElementRect(n)
	if !ok {
		return 0, 0, 0, 0, false
	}
	if el := t.doc.FrameElement(n); el != nil {
		// In the viewport of its frame.
		f := t.b.frameView(el)
		if f == nil {
			return 0, 0, 0, 0, false
		}
		r.X -= f.R.X
		r.Y -= f.R.Y
	} else if !fixed {
		sx, sy := t.b.view.Scroll()
		r.X -= sx
		r.Y -= sy
	}
	s := t.scale()
	return r.X / s, r.Y / s, r.W / s, r.H / s, true
}

// Box tells what the layout made of element n, in the viewport of its
// document, as Rect.
func (h *scriptHost) Box(n *html.Node) (engine.ElementBox, bool) {
	t := h.t
	if !h.live() || !t.active() {
		return engine.ElementBox{}, false
	}
	t.layoutNow()
	p := t.b.view.Page()
	if p == nil {
		return engine.ElementBox{}, false
	}
	b, ok := p.ElementBox(n)
	if !ok {
		return b, false
	}
	var dx, dy float64
	if el := t.doc.FrameElement(n); el != nil {
		f := t.b.frameView(el)
		if f == nil {
			return engine.ElementBox{}, false
		}
		dx, dy = -f.R.X, -f.R.Y
	} else if !b.Fixed {
		sx, sy := t.b.view.Scroll()
		dx, dy = -sx, -sy
	}
	return b.Moved(dx, dy, t.scale()), true
}

// ElementsAt returns the elements of the page at a point of the viewport,
// the topmost first, without those of its frames.
func (h *scriptHost) ElementsAt(x, y float64) []*html.Node {
	t := h.t
	if !h.live() || !t.active() {
		return nil
	}
	t.layoutNow()
	p := t.b.view.Page()
	if p == nil {
		return nil
	}
	s := t.scale()
	sx, sy := t.b.view.Scroll()
	var out []*html.Node
	for _, n := range p.ElementsAt(x*s, y*s, sx, sy) {
		if t.doc.FrameElement(n) == nil {
			out = append(out, n)
		}
	}
	return out
}

// PageSize returns the size of the page laid out, in CSS pixels.
func (h *scriptHost) PageSize() (w, hh float64) {
	t := h.t
	if !h.live() || !t.active() {
		return 0, 0
	}
	t.layoutNow()
	p := t.b.view.Page()
	if p == nil {
		return 0, 0
	}
	s := t.scale()
	return p.W / s, p.H / s
}

func (h *scriptHost) Focus(n *html.Node) {
	if !h.live() || !h.t.active() {
		return
	}
	if f, ok := h.t.b.view.(interface{ FocusNode(*html.Node) bool }); ok && n != nil && f.FocusNode(n) {
		return
	}
	if n == nil {
		h.t.b.view.Focus()
	}
}

// ---- what the user does, for the scripts ----

// mouseInit is the fields of a mouse event at x, y in the viewport.
func (b *Browser) mouseInit(x, y float64, ctrl, shift bool, button int) map[string]any {
	s := b.cur.scale()
	return map[string]any{"clientX": x / s, "clientY": y / s, "screenX": x / s, "screenY": y / s, "ctrlKey": ctrl, "shiftKey": shift, "button": button, "detail": 1}
}

// Click handles a click of the left button on element n at x, y in the
// viewport: the scripts of the page hear of it first, and then does what
// the page does, unless they cancel it.
func (b *Browser) Click(n *html.Node, x, y float64, ctrl, shift bool, then func()) {
	b.keyBox = n
	t := b.cur
	if t == nil || t.js == nil || n == nil {
		then()
		return
	}
	b.view.FlushEdits()
	init := b.mouseInit(x, y, ctrl, shift, 0)
	if !t.js.Dispatch(n, "mousedown", init) && t.js != nil {
		t.js.UserFocus(n)
	}
	if t.js == nil || t.b.cur != t {
		return
	}
	t.js.Dispatch(n, "mouseup", init)
	if t.js == nil || t.b.cur != t {
		return // the page went away
	}
	if box := checkable(n); box != nil {
		// A checkbox changes before its click, and back when a script
		// cancels it.
		doc := t.doc
		was := doc.IsChecked(box)
		if strings.EqualFold(engine.Attr(box, "type"), "radio") {
			doc.SetChecked(box, true)
		} else {
			doc.SetChecked(box, !was)
		}
		if t.js.Dispatch(n, "click", init) {
			doc.SetChecked(box, was)
		} else if doc.IsChecked(box) != was {
			t.js.Dispatch(box, "input", nil)
			t.js.Dispatch(box, "change", nil)
		}
		b.Render(true)
		return
	}
	if t.js.Dispatch(n, "click", init) {
		return
	}
	then()
}

// checkable returns the checkbox or radio button that a click on n
// changes, or nil.
func checkable(n *html.Node) *html.Node {
	for ; n != nil; n = n.Parent {
		if n.Type == html.ElementNode && n.DataAtom == atom.Input && n.Namespace == "" {
			if t := strings.ToLower(engine.Attr(n, "type")); (t == "checkbox" || t == "radio") && !hasAttr(n, "disabled") {
				return n
			}
			return nil
		}
		if n.Type == html.ElementNode && (n.DataAtom == atom.A || n.DataAtom == atom.Label || n.DataAtom == atom.Button) {
			return nil
		}
	}
	return nil
}

func hasAttr(n *html.Node, k string) bool {
	for _, a := range n.Attr {
		if a.Key == k && a.Namespace == "" {
			return true
		}
	}
	return false
}

// changedByUser tells the scripts that the user changed a form control.
func (b *Browser) changedByUser(n *html.Node, input bool) {
	if t := b.cur; t != nil && t.js != nil {
		if input {
			// Later: the field that is typed in may go when a script
			// changes the page, which is not for while it reports.
			js := t.js
			b.win.Post(func() { js.Dispatch(n, "input", map[string]any{"inputType": "insertText"}) })
		} else {
			t.js.Dispatch(n, "input", nil)
			t.js.Dispatch(n, "change", nil)
		}
	}
}

// javascriptURL runs a javascript: URL in the page of the tab. It reports
// whether u is one.
func (t *Tab) javascriptURL(u string) bool {
	if len(u) < 11 || !strings.EqualFold(u[:11], "javascript:") {
		return false
	}
	if t.js != nil {
		code, err := url.PathUnescape(u[11:])
		if err != nil {
			code = u[11:]
		}
		t.js.Eval(code)
	}
	return true
}

// MouseMove tells the scripts that the mouse moved to x, y in the viewport,
// over element n; nil is off the page. They hear mouseout and mouseover,
// mouseleave and mouseenter when it went to another element, and
// mousemove.
func (b *Browser) MouseMove(n *html.Node, x, y float64, ctrl, shift bool) {
	t := b.cur
	if t == nil || t.js == nil {
		return
	}
	init := b.mouseInit(x, y, ctrl, shift, 0)
	init["detail"] = 0
	if was := t.under; was != n {
		t.under = n
		if was != nil && t.inPage(was) {
			out := maps.Clone(init)
			if n != nil {
				out["relatedTarget"] = n
			}
			t.js.Dispatch(was, "mouseout", out)
			for x := was; x != nil && x.Type == html.ElementNode && !contains(x, n); x = x.Parent {
				t.js.Dispatch(x, "mouseleave", out)
			}
		}
		if n != nil && t.js != nil {
			in := maps.Clone(init)
			if was != nil {
				in["relatedTarget"] = was
			}
			t.js.Dispatch(n, "mouseover", in)
			var enter []*html.Node
			for x := n; x != nil && x.Type == html.ElementNode && !contains(x, was); x = x.Parent {
				enter = append(enter, x)
			}
			for i := len(enter) - 1; i >= 0 && t.js != nil; i-- {
				t.js.Dispatch(enter[i], "mouseenter", in)
			}
		}
	}
	if n != nil && t.js != nil {
		t.js.Dispatch(n, "mousemove", init)
	}
}

// inPage tells whether n is in the document of the tab or in that of one
// of its frames.
func (t *Tab) inPage(n *html.Node) bool {
	return contains(t.doc.Root, n) || t.doc.FrameElement(n) != nil
}

// contains tells whether b is a or below it.
func contains(a, b *html.Node) bool {
	for ; b != nil; b = b.Parent {
		if a == b {
			return true
		}
	}
	return false
}

// KeyEvent is a key that went down or up, for the scripts.
type KeyEvent struct {
	// Key is what the key types, as "a" or "A", or its name, as "Enter"
	// or "ArrowLeft", as KeyboardEvent.key has it.
	Key string
	// Code is the key on the keyboard, as "KeyA"; KeyCode is the legacy
	// keyCode, the virtual key of Windows. Key gives them when they are
	// not set.
	Code    string
	KeyCode int
	Ctrl    bool
	Shift   bool
	Alt     bool
	Meta    bool
	Repeat  bool
}

// keyCodes are the keyCodes of the keys that do not type.
var keyCodes = map[string]int{
	"Backspace": 8, "Tab": 9, "Enter": 13, "Shift": 16, "Control": 17, "Alt": 18, "Pause": 19, "CapsLock": 20,
	"Escape": 27, " ": 32, "PageUp": 33, "PageDown": 34, "End": 35, "Home": 36, "ArrowLeft": 37, "ArrowUp": 38,
	"ArrowRight": 39, "ArrowDown": 40, "Insert": 45, "Delete": 46, "Meta": 91, "ContextMenu": 93,
	";": 186, "=": 187, ",": 188, "-": 189, ".": 190, "/": 191, "`": 192, "[": 219, "\\": 220, "]": 221, "'": 222,
}

func init() {
	for i := 1; i <= 12; i++ {
		keyCodes["F"+strconv.Itoa(i)] = 111 + i
	}
}

// fill sets the code and keyCode of the key from what it types.
func (k *KeyEvent) fill() {
	r := []rune(k.Key)
	char := len(r) == 1
	if k.KeyCode == 0 {
		switch {
		case char && 'a' <= unicode.ToLower(r[0]) && unicode.ToLower(r[0]) <= 'z':
			k.KeyCode = int(unicode.ToUpper(r[0]))
		case char && '0' <= r[0] && r[0] <= '9':
			k.KeyCode = int(r[0])
		default:
			k.KeyCode = keyCodes[k.Key]
		}
	}
	if k.Code == "" {
		switch {
		case k.KeyCode >= 'A' && k.KeyCode <= 'Z':
			k.Code = "Key" + string(rune(k.KeyCode))
		case k.KeyCode >= '0' && k.KeyCode <= '9':
			k.Code = "Digit" + string(rune(k.KeyCode))
		case k.Key == " ":
			k.Code = "Space"
		case k.Key == "Shift" || k.Key == "Control" || k.Key == "Alt" || k.Key == "Meta":
			k.Code = k.Key + "Left"
		case !char:
			k.Code = k.Key
		}
	}
}

// Key tells the scripts that a key went down or up in text field n, or in
// the page for nil: they hear keydown and, for a key that types,
// keypress, or keyup. It reports whether they cancelled it; the browser
// then does nothing with the key.
func (b *Browser) Key(n *html.Node, down bool, k KeyEvent) (cancelled bool) {
	t := b.cur
	if t == nil || t.js == nil || k.Key == "" {
		return false
	}
	k.fill()
	b.view.FlushEdits()
	if n == nil {
		n = t.js.Focused()
	} else {
		b.inField = true
		defer func() {
			b.inField = false
			if b.clearLate {
				// After the field is done with the key.
				b.clearLate = false
				b.win.Post(b.view.ClearEdits)
			}
		}()
	}
	if n == nil {
		return false
	}
	init := map[string]any{"key": k.Key, "code": k.Code, "keyCode": k.KeyCode, "which": k.KeyCode, "ctrlKey": k.Ctrl,
		"shiftKey": k.Shift, "altKey": k.Alt, "metaKey": k.Meta, "repeat": k.Repeat}
	if !down {
		return t.js.Dispatch(n, "keyup", init)
	}
	if t.js.Dispatch(n, "keydown", init) {
		return true
	}
	r := []rune(k.Key)
	if t.js == nil || k.Ctrl || k.Alt || k.Meta || len(r) != 1 && k.Key != "Enter" {
		return false
	}
	c := 13
	if len(r) == 1 {
		c = int(r[0])
	}
	init["charCode"], init["keyCode"], init["which"] = c, c, c
	return t.js.Dispatch(n, "keypress", init)
}

// FocusField tells the scripts that text field n got the focus, or lost
// it.
func (b *Browser) FocusField(n *html.Node, focused bool) {
	t := b.cur
	if t == nil || t.js == nil || n == nil || !t.inPage(n) {
		return
	}
	// A script that focuses an element knows already.
	if (t.js.Focused() == n) == focused {
		return
	}
	if focused {
		t.js.Dispatch(n, "focus", nil)
		if t.js != nil {
			t.js.Dispatch(n, "focusin", nil)
		}
	} else {
		b.view.FlushEdits()
		t.js.Dispatch(n, "blur", nil)
		if t.js != nil {
			t.js.Dispatch(n, "focusout", nil)
		}
	}
}

// resized tells the scripts of a new size of the viewport, but not of the
// first one.
func (t *Tab) resized(w, h float64) {
	if t.js == nil || w == t.jsW && h == t.jsH {
		return
	}
	first := t.jsW == 0
	t.jsW, t.jsH = w, h
	if !first {
		js := t.js
		t.b.win.Post(func() { js.DispatchWindow("resize") })
	}
}

// Scrolled tells the scripts that the page scrolled, once for the moves
// until they hear of it.
func (b *Browser) Scrolled() {
	t := b.cur
	if t == nil || t.js == nil || t.jsSaw {
		return
	}
	t.jsSaw = true
	js, root := t.js, t.doc.Root
	b.win.Post(func() {
		t.jsSaw = false
		js.Dispatch(root, "scroll", map[string]any{"bubbles": true})
	})
}
