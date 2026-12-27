package app

import (
	"context"
	"errors"
	"fmt"
	escape "html"
	"net/url"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/script"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Browser is what is in a browser window: the tabs and what they share.
type Browser struct {
	Sug *Suggest // the list under the address bar

	win     Window
	view    PageView
	addr    AddressBar
	history *browser.History
	client  *fetch.Client

	ctxLink *engine.Link // of the context menu
	tabs    []*Tab
	cur     *Tab            // the tab shown
	opened  int             // tabs opened from links of cur, placed after it
	closed  []fetch.Request // of closed tabs, to open again
	ctxTab  *Tab            // of the tab menu

	drag      *frameDrag // see BarDown
	keyBox    *html.Node // the element clicked last, whose box the keys scroll
	inField   bool       // a text field of the page reports a key, see Key
	clearLate bool       // and the scripts changed the values meanwhile
}

// New returns a browser without tabs, for the parts of a window.
func New(win Window, view PageView, addr AddressBar, list SuggestList, history *browser.History, client *fetch.Client) *Browser {
	b := &Browser{win: win, view: view, addr: addr, history: history, client: client}
	b.Sug = &Suggest{b: b, list: list, Sel: -1}
	return b
}

// Tabs returns the tabs from left to right.
func (b *Browser) Tabs() []*Tab { return b.tabs }

// Current returns the tab shown, or nil before there is one.
func (b *Browser) Current() *Tab { return b.cur }

// Shutdown stops all the tabs, when the window goes away.
func (b *Browser) Shutdown() {
	for _, t := range b.tabs {
		t.close()
	}
	script.SaveStorage()
}

// updateButtons shows what the buttons of the active tab can do.
func (b *Browser) updateButtons() {
	if t := b.cur; t != nil {
		b.win.SetButtons(t.canBack(), t.canForward(), t.loading)
	}
}

// updateTitle shows the title of the page of the active tab in the title
// bar.
func (b *Browser) updateTitle() {
	if title := b.cur.Title(); b.cur.doc != nil && title != "New tab" {
		b.win.SetTitle(title + " - " + Name)
	} else {
		b.win.SetTitle(Name)
	}
}

// RenderLoaded lays out the page again with the images, fonts and frames
// that were loaded, and loads those it asks for then.
func (b *Browser) RenderLoaded() {
	b.Render(true)
	b.cur.loadImages()
}

// Zoom zooms in for dir 1 and out for dir -1.
func (b *Browser) Zoom(dir int) { b.setZoom(b.cur.zoom + 10*dir) }

// Hover shows what is under the mouse in the status bar, or the status of
// the active tab for "".
func (b *Browser) Hover(s string) {
	if s == "" && b.cur != nil {
		s = b.cur.status
	}
	b.win.SetStatus(s)
}

// ClickLink follows a link of the page to where: LinkHere, LinkNewTab or
// LinkNewWindow.
func (b *Browser) ClickLink(l *engine.Link, where int) {
	switch {
	case l.Node != nil && engine.Attr(l.Node, "download") != "":
		b.saveLink(l.URL)
	case where == LinkNewWindow:
		b.win.OpenWindow(l.URL)
	case where == LinkNewTab:
		b.openInTab(l.URL)
	case l.Node != nil:
		b.cur.followIn(l.Node, "target", fetch.Request{URL: l.URL, Referer: b.cur.docURL(l.Node)})
	default:
		b.cur.followLink(l.URL)
	}
}

// SubmitField submits the form of a text field, for Enter in it.
func (b *Browser) SubmitField(n *html.Node) {
	if b.cur.doc != nil {
		b.submit(engine.FormOf(n), nil)
	}
}

// Edit stores the text that was typed in a text field.
func (b *Browser) Edit(n *html.Node, text string) {
	if b.cur.doc != nil {
		text = strings.ReplaceAll(text, "\r\n", "\n")
		if b.cur.doc.InputValue(n) == text {
			return
		}
		b.cur.doc.SetValue(n, text)
		b.changedByUser(n, true)
	}
}

// ---- rendering ----

func (b *Browser) setZoom(z int) {
	t := b.cur
	z = max(30, min(300, z))
	if z == t.zoom {
		return
	}
	frac := 0.0
	if p := b.view.Page(); p != nil && p.H > 0 {
		_, y := b.view.Scroll()
		frac = y / p.H
	}
	t.zoom = z
	b.Render(true)
	if p := b.view.Page(); p != nil {
		b.view.ScrollTo(frac * p.H)
	}
	t.setStatus(fmt.Sprintf("Zoom %d%%", z))
}

// Render lays out the document of the active tab for the current size and
// shows it.
func (b *Browser) Render(keepScroll bool) {
	t := b.cur
	if t == nil || b.win.Fonts() == nil {
		return
	}
	if t.doc == nil {
		b.view.SetPage(nil, false)
		return
	}
	b.view.FlushEdits()
	t.jsDirty, t.paintDue = false, false
	w, h := b.view.Size()
	if w <= 0 || h <= 0 {
		return
	}
	b.view.SetPage(b.renderTab(t, t.doc, w, h, t.scale()), keepScroll)
	t.resized(w/t.scale(), h/t.scale())
}

// renderTab is safeRender for the document of tab t, which takes the layout
// that holdForFonts made when it is of the same document and size.
func (b *Browser) renderTab(t *Tab, doc *engine.Document, w, h, scale float64) *engine.Page {
	pre := t.pre
	t.pre = nil
	if pre != nil && pre.doc == doc && pre.w == w && pre.h == h && pre.scale == scale {
		return pre.page
	}
	return b.safeRender(doc, w, h, scale)
}

// safeRender lays out doc. A bug in the layout of one page shows an error
// page instead of ending the program.
func (b *Browser) safeRender(doc *engine.Document, w, h, scale float64) (page *engine.Page) {
	defer func() {
		if r := recover(); r != nil {
			msg := fmt.Sprintf("web4win could not lay out this page: %v\n\n%s", r, debug.Stack())
			errDoc := engine.ParseString(errorPage(doc.URL, errors.New(msg)), doc.URL)
			page = errDoc.Render(b.win.Fonts(), w, h, scale)
			page.Doc = doc
		}
	}()
	doc.Visited = b.history.Visited
	doc.FrameScrollbars = true
	return doc.Render(b.win.Fonts(), w, h, scale)
}

// searchURL is where what is typed in the address bar is looked up when
// it is not an address.
const searchURL = "https://html.duckduckgo.com/html/?q="

func normalizeInput(text string) string {
	t := strings.TrimSpace(text)
	if t == "" {
		return "about:home"
	}
	lower := strings.ToLower(t)
	for _, p := range []string{"http://", "https://", "file:", "about:", "data:", "view-source:"} {
		if strings.HasPrefix(lower, p) {
			return t
		}
	}
	// A Windows path.
	if len(t) > 2 && t[1] == ':' && (t[2] == '\\' || t[2] == '/') || strings.HasPrefix(t, `\\`) {
		return "file:///" + filepath.ToSlash(t)
	}
	if !strings.ContainsAny(t, " ") && (strings.Contains(t, ".") || strings.HasPrefix(lower, "localhost")) {
		return "https://" + t
	}
	return searchURL + url.QueryEscape(t)
}

func (b *Browser) scrollToFragment(frag string) {
	if frag == "" || b.view.Page() == nil {
		return
	}
	name, _ := url.PathUnescape(frag)
	if n := b.view.Page().AnchorElement(name); n != nil {
		b.revealInBoxes(n, true)
	}
	if y, ok := b.view.Page().Anchor(name); ok {
		b.view.ScrollTo(y)
	} else if name == "top" {
		b.view.ScrollTo(0)
	}
}

func (b *Browser) tabIndex(t *Tab) int {
	for i, x := range b.tabs {
		if x == t {
			return i
		}
	}
	return -1
}

// NewTab opens text (as typed in the address bar) in a new tab at
// position at.
func (b *Browser) NewTab(text string, at int, activate bool) *Tab {
	return b.newTabReq(fetch.Request{URL: normalizeInput(text)}, at, activate)
}

func (b *Browser) newTabReq(req fetch.Request, at int, activate bool) *Tab {
	t := newTab(b)
	at = max(0, min(at, len(b.tabs)))
	b.tabs = append(b.tabs[:at], append([]*Tab{t}, b.tabs[at:]...)...)
	if activate || b.cur == nil {
		b.SwitchTo(t)
	}
	t.navigate(req, true)
	b.win.TabsChanged()
	return t
}

// openInTab opens a link of the active page in a new tab in the
// background, after the tabs opened from it before.
func (b *Browser) openInTab(u string) {
	b.opened++
	t := newTab(b)
	at := min(b.tabIndex(b.cur)+b.opened, len(b.tabs))
	b.tabs = append(b.tabs[:at], append([]*Tab{t}, b.tabs[at:]...)...)
	t.navigate(fetch.Request{URL: u, Referer: b.cur.currentURL()}, true)
	b.win.TabsChanged()
}

// SwitchTo shows tab t.
func (b *Browser) SwitchTo(t *Tab) {
	if t == b.cur {
		return
	}
	b.opened = 0
	if old := b.cur; old != nil && !old.closed {
		b.view.FlushEdits() // into the document of the old tab
		old.sx, old.sy = b.view.Scroll()
	}
	b.cur = t
	b.Sug.Hide()
	b.view.SetPage(nil, false)
	b.view.SetScroll(t.sx, t.sy)
	b.Render(true)
	b.addr.SetText(t.address)
	b.win.SetStatus(t.status)
	b.updateButtons()
	b.updateTitle()
	b.win.TabsChanged()
	if t.doc == nil || t.address == "" {
		b.addr.Focus()
		b.addr.SelectAll()
	} else {
		b.view.Focus()
	}
	t.loadImages()
}

// CloseTab closes a tab, and the window with its last tab.
func (b *Browser) CloseTab(t *Tab) {
	i := b.tabIndex(t)
	if i < 0 {
		return
	}
	if t.index >= 0 {
		b.closed = append(b.closed, t.history[t.index].req)
		if len(b.closed) > 25 {
			b.closed = b.closed[1:]
		}
	}
	if len(b.tabs) == 1 {
		b.win.Close()
		return
	}
	if t == b.cur {
		b.view.FlushEdits()
	}
	t.close()
	b.tabs = append(b.tabs[:i], b.tabs[i+1:]...)
	if t == b.cur {
		b.cur = nil
		b.SwitchTo(b.tabs[min(i, len(b.tabs)-1)])
	}
	b.win.TabsChanged()
}

// dropEmpty closes a tab that was opened for a download or a link to
// another program, and so has no page.
func (b *Browser) dropEmpty(t *Tab) {
	if t.doc == nil && len(b.tabs) > 1 {
		t.index = -1 // nothing to reopen
		b.CloseTab(t)
	}
}

func (b *Browser) reopenTab() {
	if n := len(b.closed); n > 0 {
		req := b.closed[n-1]
		b.closed = b.closed[:n-1]
		b.newTabReq(req, b.tabIndex(b.cur)+1, true)
	}
}

// Control handles a click on a form control, at x, y on the page.
func (b *Browser) Control(c *engine.Control, x, y float64) {
	doc := b.cur.doc
	if doc == nil {
		return
	}
	n := c.Node
	switch c.Kind {
	case engine.CtlCheckbox:
		doc.SetChecked(n, !doc.IsChecked(n))
		b.Render(true)
	case engine.CtlRadio:
		doc.SetChecked(n, true)
		b.Render(true)
	case engine.CtlRange:
		doc.SetRangeAt(c, x, y)
		b.changedByUser(n, false)
		b.Render(true)
	case engine.CtlSelect:
		b.chooseOption(c)
	case engine.CtlSubmit:
		btn := n
		if n.DataAtom != atom.Button && n.DataAtom != atom.Input {
			btn = engine.ButtonAt(n)
		}
		if btn != nil {
			b.submit(engine.FormOf(btn), btn)
		}
	case engine.CtlReset:
		if f := engine.FormOf(n); f != nil {
			doc.ResetForm(f)
			b.view.ClearEdits()
			b.Render(true)
		}
	}
}

// submit sends a form after the scripts of the page let it.
func (b *Browser) submit(form, button *html.Node) {
	if form == nil || b.cur.doc == nil {
		return
	}
	b.view.FlushEdits()
	if t := b.cur; t.js != nil {
		if t.js.Dispatch(form, "submit", nil) || b.cur != t || t.js == nil {
			return
		}
	}
	b.submitNow(form, button)
}

// submitNow sends a form.
func (b *Browser) submitNow(form, button *html.Node) {
	doc := b.cur.doc
	if form == nil || doc == nil {
		return
	}
	b.view.FlushEdits()
	s := doc.Submit(form, button)
	if s == nil {
		return
	}
	req := fetch.Request{URL: s.URL, Method: s.Method, Body: s.Body, ContentType: s.ContentType, Referer: b.cur.docURL(form)}
	n, attr := form, "target"
	if _, ok := attrOK(button, "formtarget"); ok {
		n, attr = button, "formtarget"
	}
	b.cur.followIn(n, attr, req)
}

func (b *Browser) saveLink(u string) {
	req := fetch.Request{URL: u, Referer: b.cur.currentURL()}
	go func() {
		r, err := b.client.Open(context.Background(), req)
		b.win.Post(func() {
			if err != nil {
				b.win.ShowError("The download failed: " + err.Error())
				return
			}
			b.startDownload(r)
		})
	}()
}

func (b *Browser) startDownload(r *fetch.Response) {
	name := r.Filename()
	dir := browser.DownloadsDir()
	b.win.SetDownloadStatus("Downloading " + name)
	go func() {
		path, err := browser.Save(context.Background(), r, dir, func(done, total int64) {
			b.win.Post(func() {
				if total > 0 {
					b.win.SetDownloadStatus(fmt.Sprintf("%s: %s of %s", name, sizeText(done), sizeText(total)))
				} else {
					b.win.SetDownloadStatus(fmt.Sprintf("%s: %s", name, sizeText(done)))
				}
			})
		})
		b.win.Post(func() {
			if err != nil {
				b.win.SetDownloadStatus("Download failed: " + name)
				b.win.ShowError("The download of " + name + " failed:\n" + err.Error())
				return
			}
			b.win.SetDownloadStatus("Downloaded " + filepath.Base(path))
			msg := fmt.Sprintf("%s was saved in %s.\n\nOpen it now?", filepath.Base(path), filepath.Dir(path))
			if strings.EqualFold(filepath.Ext(path), ".exe") || strings.EqualFold(filepath.Ext(path), ".msi") {
				msg = fmt.Sprintf("%s was saved in %s.\n\nRun it now? Only run programs from sites you trust.", filepath.Base(path), filepath.Dir(path))
			}
			if b.win.Confirm("Download complete", msg) {
				if !b.win.OpenExternal(path) {
					b.win.OpenExternal(filepath.Dir(path))
				}
			}
		})
	}()
}

func sizeText(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}

func errorPage(u string, err error) string {
	return `<!doctype html><title>Cannot open page</title>
<body style="font-family:'Segoe UI',sans-serif;margin:0;background:#f7f7f7">
<div style="max-width:640px;margin:80px auto;padding:0 24px">
<h1 style="font-weight:600;font-size:26px">This page cannot be opened</h1>
<p style="color:#444">` + escape.EscapeString(u) + `</p>
<p style="color:#a00;white-space:pre-wrap">` + escape.EscapeString(err.Error()) + `</p>
<p><a href="` + escape.EscapeString(u) + `">Try again</a></p>
</div>`
}

// OpenTyped opens what was typed in the address bar, or picked from its
// list, and remembers it.
func (b *Browser) OpenTyped(text string) {
	b.Sug.Hide()
	if u := normalizeInput(text); !strings.HasPrefix(u, searchURL) && b.history.Add(u, "") {
		b.saveHistory()
	}
	b.cur.open(text, true)
	b.view.Focus()
}

// saveHistory writes the history of the address bar in the background.
func (b *Browser) saveHistory() {
	go b.history.Save()
}

func (b *Browser) chooseOption(c *engine.Control) {
	doc := b.cur.doc
	opts := doc.Options(c.Node)
	if len(opts) == 0 {
		return
	}
	items := make([]MenuItem, len(opts))
	for i, o := range opts {
		items[i] = MenuItem{Label: o.Label, Checked: o.Selected, Disabled: o.Disabled}
	}
	i := b.win.ChooseOption(c, items)
	if i < 0 {
		return
	}
	doc.SelectOption(c.Node, i)
	b.changedByUser(c.Node, false)
	b.Render(true)
}
