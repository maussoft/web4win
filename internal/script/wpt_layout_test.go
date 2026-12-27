package script

import (
	"context"
	"io"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/raster"
	"golang.org/x/image/font/opentype"
	"golang.org/x/net/html"
)

// The viewport of the pages of the Web Platform Tests, as their runner
// sizes the window.
const wptViewW, wptViewH = 800, 600

// wptAhem is the Ahem font of the checkout, which tests name as a
// family without loading it, as it is installed where they run.
var (
	wptAhemOnce sync.Once
	wptAhem     *opentype.Font
)

// layoutHost is the host of a page of the Web Platform Tests: it lays the
// document out in a viewport of 800 by 600 CSS pixels when the scripts
// ask where things are, with the Go fonts and Ahem, and keeps where the
// viewport and the scroll containers are scrolled to.
type layoutHost struct {
	*host
	c      *fetch.Client
	doc    *engine.Document
	fonts  *raster.Fonts
	page   *engine.Page
	dirty  bool
	sx, sy float64
}

func newLayoutHost(base string, c *fetch.Client, doc *engine.Document) *layoutHost {
	wptAhemOnce.Do(func() {
		r, err := http.Get(base + "/fonts/Ahem.ttf")
		if err != nil {
			return
		}
		defer r.Body.Close()
		b, err := io.ReadAll(r.Body)
		if err != nil || r.StatusCode != http.StatusOK {
			return
		}
		wptAhem, _ = opentype.Parse(b)
	})
	fonts := &raster.Fonts{}
	if wptAhem != nil {
		fonts.Extra = map[string]*opentype.Font{"ahem": wptAhem}
	}
	return &layoutHost{host: &host{queue: make(chan func(), 100000)}, c: c, doc: doc, fonts: fonts, dirty: true}
}

func (h *layoutHost) Changed(values bool) {
	h.host.Changed(values)
	h.dirty = true
}

func (h *layoutHost) Fonts() engine.FontSource { return h.fonts }

// layout returns the page laid out anew when the document changed, with
// the style sheets, fonts and images it asks for loaded first.
func (h *layoutHost) layout() *engine.Page {
	if !h.dirty && h.page != nil {
		return h.page
	}
	h.dirty = false
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	browser.LoadSheets(ctx, h.c, h.doc, func(string) {})
	render := func() { h.page = h.doc.Render(h.fonts, wptViewW, wptViewH, 1) }
	render()
	browser.LoadResources(ctx, h.c, h.doc, render, nil)
	h.clampScroll()
	return h.page
}

// clampScroll keeps the viewport scrolled as far as the page goes.
func (h *layoutHost) clampScroll() {
	if h.page == nil {
		return
	}
	h.sx = math.Max(0, math.Min(h.sx, h.page.W-wptViewW))
	h.sy = math.Max(0, math.Min(h.sy, h.page.H-wptViewH))
}

func (h *layoutHost) Viewport() (w, hh, sx, sy float64) { return wptViewW, wptViewH, h.sx, h.sy }

func (h *layoutHost) ScrollTo(x, y float64) {
	h.layout()
	h.sx, h.sy = math.Round(x), math.Round(y)
	h.clampScroll()
}

func (h *layoutHost) Rect(n *html.Node) (x, y, w, hh float64, ok bool) {
	r, fixed, ok := h.layout().ElementRect(n)
	if !ok {
		return 0, 0, 0, 0, false
	}
	if !fixed {
		r.X -= h.sx
		r.Y -= h.sy
	}
	return r.X, r.Y, r.W, r.H, true
}

// scroller returns the scroll container of element n, or nil.
func (h *layoutHost) scroller(n *html.Node) *engine.Scroller {
	if n == nil {
		return nil
	}
	return h.layout().ScrollerOf(n)
}

func (h *layoutHost) BoxScroll(n *html.Node) (BoxScroll, bool) {
	s := h.scroller(n)
	if s == nil {
		return BoxScroll{}, false
	}
	k := s.Scale()
	return BoxScroll{X: s.X / k, Y: s.Y / k, MinX: s.MinX / k, MinY: s.MinY / k, MaxX: s.MaxX / k, MaxY: s.MaxY / k, W: s.R.W / k, H: s.R.H / k}, true
}

func (h *layoutHost) ScrollBox(n *html.Node, x, y float64) {
	s := h.scroller(n)
	if s == nil {
		return
	}
	k := s.Scale()
	if s.ScrollTo(x*k, y*k) {
		if p := h.page.Repaint(); p != nil {
			h.page = p
		} else {
			h.dirty = true
		}
	}
}

func (h *layoutHost) ScrollIntoView(n *html.Node, top bool) {}

func (h *layoutHost) Box(n *html.Node) (engine.ElementBox, bool) {
	b, ok := h.layout().ElementBox(n)
	if !ok {
		return b, false
	}
	if b.Fixed {
		return b, true
	}
	return b.Moved(-h.sx, -h.sy, 1), true
}

func (h *layoutHost) ElementsAt(x, y float64) []*html.Node {
	var out []*html.Node
	for _, n := range h.layout().ElementsAt(x, y, h.sx, h.sy) {
		if h.doc.FrameElement(n) == nil {
			out = append(out, n)
		}
	}
	return out
}

func (h *layoutHost) PageSize() (w, hh float64) {
	p := h.layout()
	return p.W, p.H
}
