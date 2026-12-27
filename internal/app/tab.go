package app

import (
	"context"
	"fmt"
	"image"
	"log/slog"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/script"
	"golang.org/x/net/html"
)

// Where a link opens.
const (
	LinkHere = iota
	LinkNewTab
	LinkNewWindow
)

// LinkTarget is where a click on a link opens it: Ctrl in a new tab, Shift
// in a new window.
func LinkTarget(ctrl, shift bool) int {
	switch {
	case shift:
		return LinkNewWindow
	case ctrl:
		return LinkNewTab
	}
	return LinkHere
}

// entry is a page in the history.
type entry struct {
	url    string
	req    fetch.Request
	scroll float64
	title  string
}

// Tab is a page of the window, with its own history. The window has one
// view, which shows the page of the active tab; a tab that is not shown
// keeps its document and scroll position.
type Tab struct {
	b       *Browser
	doc     *engine.Document
	history []entry
	index   int
	shown   int // the index of the page shown, which differs from index while going back or forward
	zoom    int
	loading bool
	closed  bool
	seq     int
	cancel  context.CancelFunc
	navCtx  context.Context // of the last navigation, which stop cancels
	imgReq  map[string]bool
	// pre is the layout that holdForFonts made of a new page that uses no
	// web fonts, which shows it unless something changed since.
	pre     *preRender
	imgCtx  context.Context
	imgStop context.CancelFunc
	refresh *time.Timer
	status  string
	address string       // the text of the address bar
	sx, sy  float64      // the scroll position while not shown
	js      *script.Page // the scripts of doc
	jsDirty bool         // they changed doc since it was laid out
	jsTitle string       // the title of doc the tab strip shows
	under   *html.Node   // the element under the mouse, for the scripts
	jsW     float64      // the size of the viewport the scripts know, in CSS pixels
	jsH     float64
	jsSaw   bool // that they know of a scroll
	// boxSaw holds the scroll containers that scrolled since the scripts
	// heard of it.
	boxSaw map[*html.Node]bool
	// paintDue tells that scripts scrolled a box, and the page is to be
	// painted again.
	paintDue bool
	// frameSeq counts the pages loaded in each frame, so that only the
	// last one shows.
	frameSeq map[*html.Node]int
}

func newTab(b *Browser) *Tab { return &Tab{b: b, zoom: 100, index: -1, shown: -1} }

func (t *Tab) active() bool { return t.b.cur == t && !t.closed }

// changed redraws what shows the state of the tab: its title in the tab
// strip and, when active, the buttons.
func (t *Tab) changed() {
	if t.active() {
		t.b.updateButtons()
		t.b.updateTitle()
	}
	t.b.win.TabsChanged()
}

func (t *Tab) setStatus(s string) {
	t.status = s
	if t.active() {
		t.b.win.SetStatus(s)
	}
}

func (t *Tab) setAddress(s string) {
	if s == "about:home" {
		s = ""
	}
	t.address = s
	if t.active() {
		t.b.addr.SetText(s)
	}
}

// showAddress puts the URL of the current page in the address bar.
func (t *Tab) showAddress() { t.setAddress(t.currentURL()) }

func (t *Tab) currentURL() string {
	if t.index >= 0 && t.index < len(t.history) {
		return t.history[t.index].url
	}
	return ""
}

// Title is the title of the page, or its URL.
func (t *Tab) Title() string {
	if t.doc == nil {
		if t.loading {
			return "Loading…"
		}
		return "New tab"
	}
	if t.currentURL() == "about:home" {
		return "New tab"
	}
	if t.doc.Title != "" {
		return t.doc.Title
	}
	if u := t.currentURL(); u != "" && u != "about:home" {
		return u
	}
	return "New tab"
}

func (t *Tab) scale() float64 { return t.b.win.Scale() * float64(t.zoom) / 100 }

// saveScroll remembers where the page shown is scrolled to.
func (t *Tab) saveScroll() {
	if t.shown >= 0 && t.shown < len(t.history) {
		t.history[t.shown].scroll = t.scrollY()
	}
}

func (t *Tab) scrollY() float64 {
	if t.active() {
		_, y := t.b.view.Scroll()
		return y
	}
	return t.sy
}

// open goes to what was typed or asked for: a URL, a host name, a file or
// a search.
func (t *Tab) open(text string, push bool) {
	t.navigate(fetch.Request{URL: normalizeInput(text)}, push)
}

// followLink goes to a link of the current page.
func (t *Tab) followLink(target string) {
	// A link to a place in the same page.
	cur := t.currentURL()
	if i := strings.IndexByte(target, '#'); i >= 0 && t.doc != nil && t.active() {
		base := cur
		if j := strings.IndexByte(base, '#'); j >= 0 {
			base = base[:j]
		}
		if target[:i] == base {
			t.saveScroll()
			t.history = append(t.history[:t.index+1], entry{url: target, req: fetch.Request{URL: target}, title: t.doc.Title})
			t.index++
			t.shown = t.index
			t.setAddress(target)
			t.b.scrollToFragment(target[i+1:])
			if !t.b.history.Visited(target) {
				// The link gets the colour of a visited one.
				t.b.history.Visit(target)
				t.b.win.RenderSoon()
			}
			t.changed()
			return
		}
	}
	t.navigate(fetch.Request{URL: target, Referer: cur}, true)
}

// navigate loads a page in the background and shows it when it is there.
func (t *Tab) navigate(req fetch.Request, push bool) {
	if t.javascriptURL(req.URL) {
		return
	}
	if t.cancel != nil {
		t.cancel()
	}
	t.stopRefresh()
	if t.active() {
		t.b.Sug.Hide()
	}
	t.seq++
	seq := t.seq
	ctx, cancel := context.WithCancel(context.Background())
	t.cancel, t.navCtx = cancel, ctx
	t.loading = true
	if !strings.HasPrefix(req.URL, "about:") {
		t.setAddress(req.URL)
	}
	t.setStatus("Loading " + req.URL)
	t.changed()
	b := t.b
	go func() {
		defer func() {
			if r := recover(); r != nil {
				err := fmt.Errorf("web4win failed on this page: %v\n\n%s", r, debug.Stack())
				b.win.Post(func() { t.loaded(seq, req, &browser.Result{URL: req.URL, Err: err}, push) })
			}
		}()
		res := browser.Load(ctx, b.client, req, func(s string) {
			b.win.Post(func() {
				if seq == t.seq {
					t.setStatus(s)
				}
			})
		})
		b.win.Post(func() { t.loaded(seq, req, res, push) })
	}()
}

func (t *Tab) loaded(seq int, req fetch.Request, res *browser.Result, push bool) {
	if seq != t.seq || t.closed {
		if res.Download != nil {
			res.Download.Body.Close()
		}
		return
	}
	address, _, _ := strings.Cut(req.URL, "?") // what follows can be private
	if res.Err != nil {
		slog.Warn("page", "url", address, "err", strings.ReplaceAll(res.Err.Error(), req.URL, address))
	} else {
		slog.Info("page", "url", address, "download", res.Download != nil)
	}
	if res.Err != nil || res.Download != nil {
		t.loading = false
		t.changed()
	}
	switch {
	case res.Err != nil && browser.IsExternal(res.Err):
		t.b.win.OpenExternal(req.URL)
		t.setStatus("")
		t.showAddress()
		t.b.dropEmpty(t)
		return
	case res.Err != nil && res.Err == context.Canceled:
		t.setStatus("Stopped")
		t.showAddress()
		return
	case res.Download != nil:
		t.showAddress()
		t.setStatus("")
		t.b.startDownload(res.Download)
		t.b.dropEmpty(t)
		return
	case res.Err != nil:
		res.Doc = engine.ParseString(errorPage(req.URL, res.Err), req.URL)
		res.URL = req.URL
	}
	if res.Err == nil && t.holdForFonts(seq, req, res, push) {
		return
	}
	t.commit(req, res, push, nil)
}

// preRender is a layout of doc made for a view of w by h at scale.
type preRender struct {
	doc         *engine.Document
	w, h, scale float64
	page        *engine.Page
}

// fontHold is how long a new page waits for its web fonts before it is
// shown with the fonts after them in its font-family lists.
const fontHold = 2 * time.Second

// holdForFonts loads the web fonts that the first layout of a new page
// uses before it shows the page, for at most fontHold, so that the page
// does not appear in other fonts first and then change to its own. The
// page before it stays meanwhile. It returns false when the page uses no
// web fonts that are still to be loaded.
func (t *Tab) holdForFonts(seq int, req fetch.Request, res *browser.Result, push bool) bool {
	b, doc := t.b, res.Doc
	w, h := b.view.Size()
	if w <= 0 || h <= 0 || b.win.Fonts() == nil || t.navCtx == nil {
		return false
	}
	page := b.safeRender(doc, w, h, t.scale())
	var urls []string
	requested := map[string]bool{}
	for _, u := range doc.FontRequests() {
		if fetchable(u) {
			urls = append(urls, u)
			requested[u] = true
		}
	}
	if len(urls) == 0 {
		t.pre = &preRender{doc, w, h, t.scale(), page}
		return false
	}
	shown := false
	show := func() {
		if shown || seq != t.seq || t.closed {
			return
		}
		shown = true
		t.commit(req, res, push, requested)
	}
	t.setStatus(fmt.Sprintf("Loading %d fonts", len(urls)))
	timer := time.AfterFunc(fontHold, func() { b.win.Post(show) })
	ctx := t.navCtx
	go func() {
		browser.LoadFonts(ctx, b.client, urls, doc.URL, func(u string, data []byte) {
			b.win.Post(func() {
				if t.doc != doc && seq != t.seq {
					return
				}
				doc.SetFont(u, data)
				if shown && t.doc == doc && t.active() {
					// A font that came after the page was shown.
					b.win.RenderSoon()
				}
			})
		})
		timer.Stop()
		b.win.Post(show)
	}()
	return true
}

// fetchable tells whether web4win loads the resource at u.
func fetchable(u string) bool {
	return strings.HasPrefix(u, "http") || strings.HasPrefix(u, "data:") || strings.HasPrefix(u, "file:")
}

// commit puts a loaded page in the history and shows it. requested are
// the fonts and images it is loading already.
func (t *Tab) commit(req fetch.Request, res *browser.Result, push bool, requested map[string]bool) {
	t.loading = false
	t.changed()
	t.saveScroll()
	e := entry{url: res.URL, req: req, title: res.Doc.Title}
	e.req.URL = res.URL
	if req.Method == "POST" {
		e.req = req
	}
	scroll := -1.0
	switch {
	case push:
		t.history = append(t.history[:t.index+1], e)
		t.index++
	case t.index >= 0:
		scroll = t.history[t.index].scroll
		t.history[t.index] = e
	default:
		t.history = append(t.history, e)
		t.index = 0
	}
	t.shown = t.index
	if res.Err == nil {
		t.b.history.Visit(res.URL)
		t.b.history.Visit(req.URL) // a link to it may have been redirected
	}
	t.show(res.Doc, res.URL, scroll, requested)
	if res.Err == nil && t.b.history.Add(res.URL, res.Doc.Title) {
		t.b.saveHistory()
	}
}

// show shows a loaded document, or keeps it for when the tab is shown.
func (t *Tab) show(doc *engine.Document, u string, scroll float64, requested map[string]bool) {
	if t.imgStop != nil {
		t.imgStop()
	}
	b := t.b
	t.stopScripts()
	t.doc = doc
	t.imgReq = requested
	if t.imgReq == nil {
		t.imgReq = map[string]bool{}
	}
	t.imgCtx, t.imgStop = context.WithCancel(context.Background())
	t.setAddress(u)
	frag := ""
	if i := strings.IndexByte(u, '#'); i >= 0 {
		frag = u[i+1:]
	}
	if t.active() {
		b.Render(false)
		if scroll > 0 {
			b.view.ScrollTo(scroll)
		} else if frag != "" {
			b.scrollToFragment(frag)
		}
		if !b.addr.Focused() || u == "about:home" {
			if !b.view.FocusFirstField() {
				if u == "about:home" {
					b.addr.Focus()
				} else {
					b.view.Focus()
				}
			}
		}
	} else {
		// Laid out once now, for the images it asks for and the place
		// of the fragment.
		t.sx, t.sy = 0, 0
		if w, h := b.view.Size(); w > 0 && h > 0 && b.win.Fonts() != nil {
			page := b.renderTab(t, doc, w, h, t.scale())
			if scroll > 0 {
				t.sy = scroll
			} else if frag != "" {
				name, _ := url.PathUnescape(frag)
				if y, ok := page.Anchor(name); ok {
					t.sy = y
				}
			}
		}
	}
	t.pre = nil
	t.changed()
	t.setStatus("Done")
	t.loadImages()
	t.startScripts()
	if r := doc.Refresh; r != nil && r.Seconds <= 30 {
		target := doc.URL
		if r.URL != "" {
			target = doc.Resolve(r.URL)
		}
		if target != doc.URL || r.Seconds > 0 {
			seq := t.seq
			t.refresh = time.AfterFunc(time.Duration(max(1, r.Seconds))*time.Second, func() {
				b.win.Post(func() {
					if t.seq == seq && !t.closed && t.doc == doc {
						t.navigate(fetch.Request{URL: target, Referer: doc.URL}, false)
					}
				})
			})
		}
	}
}

func (t *Tab) stopRefresh() {
	if t.refresh != nil {
		t.refresh.Stop()
		t.refresh = nil
	}
}

// loadImages loads the images and fonts that the last layout asked for.
func (t *Tab) loadImages() {
	if t.doc == nil || t.closed {
		return
	}
	t.loadFonts()
	t.loadFrames()
	t.loadSheets()
	var urls []string
	for _, u := range t.doc.ImageRequests() {
		if !t.imgReq[u] && fetchable(u) {
			t.imgReq[u] = true
			urls = append(urls, u)
		}
	}
	if len(urls) == 0 {
		return
	}
	b, doc, ctx := t.b, t.doc, t.imgCtx
	status := fmt.Sprintf("Loading %d images", len(urls))
	t.setStatus(status)
	go func() {
		browser.LoadImages(ctx, b.client, urls, doc.URL, func(u string, img image.Image, data []byte) {
			b.win.Post(func() {
				if t.doc != doc {
					return
				}
				doc.SetImageData(u, img, data)
				if t.active() {
					b.win.RenderSoon()
				}
			})
		})
		b.win.Post(func() {
			// Unless something else has been reported since.
			if t.doc == doc && t.status == status && ctx.Err() == nil {
				t.setStatus("Done")
			}
		})
	}()
}

// loadFrames loads the documents of frames that the page asks for after
// it was shown: those of frames in frames, and of objects whose data is
// no image.
func (t *Tab) loadFrames() {
	var urls []string
	for _, u := range t.doc.FrameRequests() {
		if !t.imgReq["frame:"+u] && fetchable(u) {
			t.imgReq["frame:"+u] = true
			urls = append(urls, u)
		} else if !t.imgReq["frame:"+u] {
			t.doc.SetFrame(u, nil)
		}
	}
	if len(urls) == 0 {
		return
	}
	b, doc, ctx := t.b, t.doc, t.imgCtx
	go browser.LoadFrameDocs(ctx, b.client, urls, doc.URL, func(u string, d *engine.Document) {
		b.win.Post(func() {
			if t.doc != doc {
				return
			}
			doc.SetFrame(u, d)
			if t.active() {
				b.win.RenderSoon()
			}
		})
	})
}

// loadFonts loads the font files of @font-face rules that the last
// layout asked for. Text is drawn with the fonts after them until they
// are loaded.
func (t *Tab) loadFonts() {
	var urls []string
	for _, u := range t.doc.FontRequests() {
		if !t.imgReq[u] && fetchable(u) {
			t.imgReq[u] = true
			urls = append(urls, u)
		} else if !t.imgReq[u] {
			t.doc.SetFont(u, nil)
		}
	}
	if len(urls) == 0 {
		return
	}
	b, doc, ctx := t.b, t.doc, t.imgCtx
	go browser.LoadFonts(ctx, b.client, urls, doc.URL, func(u string, data []byte) {
		b.win.Post(func() {
			if t.doc != doc {
				return
			}
			doc.SetFont(u, data)
			if t.active() {
				b.win.RenderSoon()
			}
		})
	})
}

func (t *Tab) stop() {
	if t.cancel != nil {
		t.cancel()
	}
	if t.imgStop != nil {
		t.imgStop()
	}
	t.stopRefresh()
	t.loading = false
	t.changed()
	t.setStatus("Stopped")
}

// close stops all the tab does.
func (t *Tab) close() {
	t.stop()
	t.stopScripts()
	t.closed = true
}

// loadSheets loads the style sheets that scripts added to the page.
func (t *Tab) loadSheets() {
	var urls []string
	for _, u := range t.doc.SheetRequests() {
		if !t.imgReq["sheet:"+u] && fetchable(u) {
			t.imgReq["sheet:"+u] = true
			urls = append(urls, u)
		} else if !t.imgReq["sheet:"+u] {
			t.doc.SetSheet(u, "", false)
		}
	}
	if len(urls) == 0 {
		return
	}
	b, doc, ctx := t.b, t.doc, t.imgCtx
	go browser.FetchSheets(ctx, b.client, doc, urls, func(u, text string, ok bool) {
		b.win.Post(func() {
			if t.doc != doc {
				return
			}
			doc.SetSheet(u, text, ok)
			if t.active() {
				b.win.RenderSoon()
			}
		})
	})
}

func (t *Tab) reloadPage() {
	if t.index < 0 {
		return
	}
	t.saveScroll()
	t.navigate(t.history[t.index].req, false)
}

// Loading tells whether the tab is loading a page.
func (t *Tab) Loading() bool { return t.loading }

func (t *Tab) canBack() bool    { return t.index > 0 }
func (t *Tab) canForward() bool { return t.index < len(t.history)-1 }

func (t *Tab) goBack() {
	if t.canBack() {
		t.goTo(t.index - 1)
	}
}

func (t *Tab) goForward() {
	if t.canForward() {
		t.goTo(t.index + 1)
	}
}

func (t *Tab) goTo(i int) {
	t.saveScroll()
	t.index = i
	t.navigate(t.history[i].req, false)
}
