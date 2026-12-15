package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"runtime/debug"
	"strings"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Frames: a link or form in a frame loads its page in that frame, or in
// the one its target names, and the wheel scrolls the frame under the
// mouse before the page.

// ScrollFrame scrolls the frame at x, y in the view by dx, dy, or the
// frame around it when that one cannot scroll that way. It reports
// whether a frame scrolled; the page scrolls when none did.
func (b *Browser) ScrollFrame(x, y, dx, dy float64) bool {
	p := b.view.Page()
	if p == nil || b.cur == nil {
		return false
	}
	sx, sy := b.view.Scroll()
	for f := p.FrameAt(x, y, sx, sy); f != nil; f = p.Outer(f) {
		if f.ScrollTo(f.SX+dx, f.SY+dy) {
			b.Render(true)
			b.cur.frameScrolled(f.Doc)
			return true
		}
	}
	return false
}

// frameScrolled tells the scripts that a frame scrolled.
func (t *Tab) frameScrolled(doc *engine.Document) {
	if t.js != nil && doc != nil {
		js, root := t.js, doc.Root
		t.b.win.Post(func() { js.Dispatch(root, "scroll", map[string]any{"bubbles": true}) })
	}
}

// frameView returns the frame of element el on the page shown, or nil.
func (b *Browser) frameView(el *html.Node) *engine.FrameView {
	if p := b.view.Page(); p != nil {
		for i := range p.Frames {
			if p.Frames[i].Elem == el {
				return &p.Frames[i]
			}
		}
	}
	return nil
}

// Where a link or form opens, see target.
const (
	toTab   = iota // the page of the tab
	toFrame        // a frame of it
	toNew          // a new tab
)

// target returns where a link or form n opens: the frame it is in, unless
// its target attribute, or that of the <base> of its document, names
// another.
func (t *Tab) target(n *html.Node, attr string) (int, *html.Node) {
	doc := t.doc
	frame := doc.FrameElement(n)
	name, ok := attrOK(n, attr)
	if !ok {
		name = baseTarget(n)
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "_self":
	case "_top":
		frame = nil
	case "_parent":
		if frame != nil {
			frame = doc.FrameElement(frame)
		}
	case "_blank":
		return toNew, nil
	default:
		frame = doc.FrameNamed(strings.TrimSpace(name))
		if frame == nil {
			return toNew, nil
		}
	}
	if frame == nil {
		return toTab, nil
	}
	return toFrame, frame
}

func attrOK(n *html.Node, k string) (string, bool) {
	if n == nil {
		return "", false
	}
	for _, a := range n.Attr {
		if a.Key == k && a.Namespace == "" {
			return a.Val, true
		}
	}
	return "", false
}

// baseTarget returns the target of the first <base> with one in the
// document of n.
func baseTarget(n *html.Node) string {
	if n == nil {
		return ""
	}
	root := n
	for root.Parent != nil {
		root = root.Parent
	}
	var find func(x *html.Node) (string, bool)
	find = func(x *html.Node) (string, bool) {
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if c.DataAtom == atom.Base && c.Namespace == "" {
				if v, ok := attrOK(c, "target"); ok {
					return v, true
				}
			}
			if v, ok := find(c); ok {
				return v, ok
			}
		}
		return "", false
	}
	v, _ := find(root)
	return v
}

// followIn follows a link or sends a form from element n: in the tab,
// in a frame or in a new tab, by its target.
func (t *Tab) followIn(n *html.Node, attr string, req fetch.Request) {
	switch where, frame := t.target(n, attr); where {
	case toNew:
		t.b.openInTab(req.URL)
	case toFrame:
		t.navigateFrame(frame, req)
	default:
		if n.DataAtom == atom.A || n.DataAtom == atom.Area {
			t.followLink(req.URL)
			return
		}
		t.navigate(req, true)
	}
}

// navigateFrame loads a page in frame element el of the page of the tab.
// The page before it stays until it is there.
func (t *Tab) navigateFrame(el *html.Node, req fetch.Request) {
	if t.javascriptURL(req.URL) {
		return
	}
	b, doc := t.b, t.doc
	if cur := doc.FrameDocument(el); cur != nil && req.Method != "POST" && sameDocument(cur.URL, req.URL) {
		// A link to a place in the page of the frame.
		if i := strings.IndexByte(req.URL, '#'); i >= 0 {
			t.frameToFragment(el, req.URL[i+1:])
			b.history.Visit(req.URL)
			return
		}
	}
	if t.frameSeq == nil {
		t.frameSeq = map[*html.Node]int{}
	}
	t.frameSeq[el]++
	seq := t.frameSeq[el]
	ctx := t.imgCtx
	t.setStatus("Loading " + req.URL)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				err := fmt.Errorf("web4win failed on this page: %v\n\n%s", r, debug.Stack())
				b.win.Post(func() { t.frameLoaded(el, seq, doc, req, &browser.Result{URL: req.URL, Err: err}) })
			}
		}()
		res := browser.Load(ctx, b.client, req, nil)
		b.win.Post(func() { t.frameLoaded(el, seq, doc, req, res) })
	}()
}

// sameDocument tells whether two URLs differ only in their fragments.
func sameDocument(a, b string) bool {
	a, _, _ = strings.Cut(a, "#")
	b, _, _ = strings.Cut(b, "#")
	return a == b
}

// frameToFragment scrolls frame el to the element of a fragment.
func (t *Tab) frameToFragment(el *html.Node, frag string) {
	f := t.b.frameView(el)
	if f == nil || !t.active() {
		return
	}
	name, _ := url.PathUnescape(frag)
	y, ok := f.Page.Anchor(name)
	if !ok && name != "top" && name != "" {
		return
	}
	if f.ScrollTo(f.SX, y) {
		t.b.Render(true)
	}
}

// frameLoaded shows a page loaded in frame element el of doc.
func (t *Tab) frameLoaded(el *html.Node, seq int, doc *engine.Document, req fetch.Request, res *browser.Result) {
	if t.doc != doc || t.closed || t.frameSeq[el] != seq {
		if res.Download != nil {
			res.Download.Body.Close()
		}
		return
	}
	address, _, _ := strings.Cut(req.URL, "?")
	slog.Info("frame", "url", address, "err", res.Err)
	switch {
	case res.Err != nil && browser.IsExternal(res.Err):
		t.b.win.OpenExternal(req.URL)
		t.setStatus("")
		return
	case res.Err == context.Canceled:
		t.setStatus("Stopped")
		return
	case res.Download != nil:
		t.setStatus("")
		t.b.startDownload(res.Download)
		return
	case res.Err != nil:
		res.Doc = engine.ParseString(errorPage(req.URL, res.Err), req.URL)
	default:
		t.b.history.Visit(res.URL)
		t.b.history.Visit(req.URL)
	}
	doc.SetFrameDoc(el, res.Doc)
	if t.js != nil {
		t.js.FrameLoaded(el, res.Doc)
	}
	t.setStatus("Done")
	if t.active() {
		t.b.Render(true)
		if i := strings.IndexByte(res.URL, '#'); i >= 0 {
			t.frameToFragment(el, res.URL[i+1:])
		}
	}
	t.loadImages()
}

// docURL returns the URL of the document that n is in.
func (t *Tab) docURL(n *html.Node) string {
	if el := t.doc.FrameElement(n); el != nil {
		if d := t.doc.FrameDocument(el); d != nil {
			return d.URL
		}
	}
	return t.currentURL()
}

// frameDrag is the thumb of a scroll bar of a frame that the mouse drags.
type frameDrag struct {
	elem     *html.Node
	vertical bool
	from     float64 // where the mouse went down, along the bar
	start    float64 // where the frame was scrolled to then
	per      float64 // how far it scrolls for a pixel of the mouse
}

// FrameBarDown handles the left button going down at x, y in the view: on
// the scroll bar of a frame it starts dragging the thumb, or scrolls a
// page toward the mouse beside it. It reports whether it was on a bar.
func (b *Browser) FrameBarDown(x, y float64) bool {
	p := b.view.Page()
	if p == nil {
		return false
	}
	sx, sy := b.view.Scroll()
	for f := p.FrameAt(x, y, sx, sy); f != nil; f = p.Outer(f) {
		px, py := x+sx, y+sy
		if f.Fixed {
			px, py = x, y
		}
		switch {
		case f.VBar.Contains(px, py):
			if f.VThumb.Contains(px, py) {
				b.drag = &frameDrag{elem: f.Elem, vertical: true, from: py, start: f.SY, per: f.MaxY / max(1, f.VBar.H-f.VThumb.H)}
			} else if step := f.R.H * 0.9; py < f.VThumb.Y && f.ScrollTo(f.SX, f.SY-step) || py >= f.VThumb.Y && f.ScrollTo(f.SX, f.SY+step) {
				b.Render(true)
			}
			return true
		case f.HBar.Contains(px, py):
			if f.HThumb.Contains(px, py) {
				b.drag = &frameDrag{elem: f.Elem, from: px, start: f.SX, per: f.MaxX / max(1, f.HBar.W-f.HThumb.W)}
			} else if step := f.R.W * 0.9; px < f.HThumb.X && f.ScrollTo(f.SX-step, f.SY) || px >= f.HThumb.X && f.ScrollTo(f.SX+step, f.SY) {
				b.Render(true)
			}
			return true
		}
	}
	return false
}

// FrameBarDrag moves the thumb that the mouse drags to x, y in the view.
// It reports whether it drags one.
func (b *Browser) FrameBarDrag(x, y float64) bool {
	d := b.drag
	if d == nil {
		return false
	}
	f := b.frameView(d.elem)
	if f == nil {
		b.drag = nil
		return false
	}
	sx, sy := b.view.Scroll()
	if f.Fixed {
		sx, sy = 0, 0
	}
	moved := false
	if d.vertical {
		moved = f.ScrollTo(f.SX, d.start+(y+sy-d.from)*d.per)
	} else {
		moved = f.ScrollTo(d.start+(x+sx-d.from)*d.per, f.SY)
	}
	if moved {
		b.Render(true)
	}
	return true
}

// FrameBarUp ends the drag of a thumb, and reports whether there was one.
func (b *Browser) FrameBarUp() bool {
	was := b.drag != nil
	b.drag = nil
	return was
}
