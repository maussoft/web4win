package app

import (
	"net/url"
	"strings"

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

// layoutNow lays out the page now when scripts changed it, for scripts
// that ask where things are.
func (t *Tab) layoutNow() {
	if t.jsDirty && t.active() {
		t.b.Render(true)
	}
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
		// in the document already.
		t.b.view.ClearEdits()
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

func (h *scriptHost) Alert(msg string) {
	if h.live() {
		h.t.setStatus(strings.Join(strings.Fields(msg), " "))
	}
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
	if !fixed {
		sx, sy := t.b.view.Scroll()
		r.X -= sx
		r.Y -= sy
	}
	s := t.scale()
	return r.X / s, r.Y / s, r.W / s, r.H / s, true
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
	t := b.cur
	if t == nil || t.js == nil || n == nil {
		then()
		return
	}
	b.view.FlushEdits()
	init := b.mouseInit(x, y, ctrl, shift, 0)
	t.js.Dispatch(n, "mousedown", init)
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
