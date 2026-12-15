package app

import (
	"log/slog"

	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/net/html"
)

// Scroll containers: boxes with overflow auto or scroll that the wheel
// and their scroll bars scroll, as frames are, and that scripts scroll
// too, as do those with overflow hidden. Scrolling one, or a frame,
// paints the page again without laying it out, see engine.Page.Repaint.

// ScrollAt scrolls what is at x, y in the view by dx, dy: the innermost
// scroll container or frame there that can still scroll that way, else
// those around it. It reports whether one scrolled; the page scrolls when
// none did.
func (b *Browser) ScrollAt(x, y, dx, dy float64) bool {
	p := b.view.Page()
	if p == nil || b.cur == nil {
		return false
	}
	sx, sy := b.view.Scroll()
	f := p.FrameAt(x, y, sx, sy)
	for {
		doc := p.Doc
		if f != nil {
			doc = f.Doc
		}
		for s := p.ScrollerAt(x, y, sx, sy, doc); s != nil; s = p.OuterScroller(s) {
			if !s.ScrollBy(dx, dy) {
				continue
			}
			nx, ny := s.X, s.Y
			if s.UserX {
				nx += dx
			}
			if s.UserY {
				ny += dy
			}
			return b.scrollBox(s, nx, ny)
		}
		if f == nil {
			return false
		}
		if f.ScrollTo(f.SX+dx, f.SY+dy) {
			b.repaint()
			b.cur.frameScrolled(f.Doc)
			return true
		}
		f = p.Outer(f)
	}
}

// scrollBox scrolls s, a scroll container of the page shown, to x, y in
// device pixels, and reports whether it moved.
func (b *Browser) scrollBox(s *engine.Scroller, x, y float64) bool {
	el := s.Elem
	if !s.ScrollTo(x, y) {
		return false
	}
	b.repaint()
	b.cur.boxScrolled(el)
	return true
}

// repaint shows the page again with its scroll containers where they are
// scrolled to now: painted again when its layout is still that of the
// document, else laid out again.
func (b *Browser) repaint() {
	t := b.cur
	if t == nil {
		return
	}
	b.view.FlushEdits()
	if p := b.view.Page(); p != nil && p.Doc == t.doc && !t.jsDirty {
		if np := safeRepaint(p); np != nil {
			b.view.SetPage(np, true)
			return
		}
	}
	b.Render(true)
}

// safeRepaint is Page.Repaint, nil when it fails.
func safeRepaint(p *engine.Page) (np *engine.Page) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("repaint", "err", r)
			np = nil
		}
	}()
	return p.Repaint()
}

// boxScrolled tells the scripts that scroll container el scrolled, once
// for the scrolls until they hear of it.
func (t *Tab) boxScrolled(el *html.Node) {
	if t.js == nil || el == nil {
		return
	}
	if t.boxSaw == nil {
		t.boxSaw = map[*html.Node]bool{}
	}
	if t.boxSaw[el] {
		return
	}
	t.boxSaw[el] = true
	js := t.js
	t.b.win.Post(func() {
		delete(t.boxSaw, el)
		if t.js == js {
			js.Dispatch(el, "scroll", nil)
		}
	})
}

// scrollerBar returns the scroll container whose scroll bar is at x, y
// in the view, with the point on the page as its bars are.
func (b *Browser) scrollerBar(x, y float64) (*engine.Scroller, float64, float64) {
	p := b.view.Page()
	if p == nil {
		return nil, 0, 0
	}
	sx, sy := b.view.Scroll()
	for i := len(p.Scrollers) - 1; i >= 0; i-- {
		s := &p.Scrollers[i]
		px, py := x+sx, y+sy
		if s.Fixed {
			px, py = x, y
		}
		if s.Clip.Contains(px, py) && (s.VBar.Contains(px, py) || s.HBar.Contains(px, py)) {
			return s, px, py
		}
	}
	return nil, 0, 0
}

// OverBar tells whether x, y in the view is on the scroll bar of a scroll
// container or a frame, where the mouse shows an arrow.
func (b *Browser) OverBar(x, y float64) bool {
	if s, _, _ := b.scrollerBar(x, y); s != nil {
		return true
	}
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
		if f.VBar.Contains(px, py) || f.HBar.Contains(px, py) {
			return true
		}
	}
	return false
}

// boxBarDown handles the left button going down on the scroll bar of a
// scroll container at x, y in the view: on the thumb it starts dragging
// it, beside it it scrolls a page toward the mouse. It reports whether it
// was on a bar.
func (b *Browser) boxBarDown(x, y float64) bool {
	s, px, py := b.scrollerBar(x, y)
	if s == nil {
		return false
	}
	if s.VBar.Contains(px, py) {
		if s.VThumb.Contains(px, py) {
			b.drag = &frameDrag{elem: s.Elem, box: true, vertical: true, from: py, start: s.Y, per: (s.MaxY - s.MinY) / max(1, s.VBar.H-s.VThumb.H)}
		} else if step := s.R.H * 0.9; py < s.VThumb.Y {
			b.scrollBox(s, s.X, s.Y-step)
		} else {
			b.scrollBox(s, s.X, s.Y+step)
		}
		return true
	}
	if s.HThumb.Contains(px, py) {
		b.drag = &frameDrag{elem: s.Elem, box: true, from: px, start: s.X, per: (s.MaxX - s.MinX) / max(1, s.HBar.W-s.HThumb.W)}
	} else if step := s.R.W * 0.9; px < s.HThumb.X {
		b.scrollBox(s, s.X-step, s.Y)
	} else {
		b.scrollBox(s, s.X+step, s.Y)
	}
	return true
}

// boxBarDrag moves the thumb of the scroll container that d drags to x, y
// in the view.
func (b *Browser) boxBarDrag(d *frameDrag, x, y float64) {
	p := b.view.Page()
	var s *engine.Scroller
	if p != nil {
		s = p.ScrollerOf(d.elem)
	}
	if s == nil {
		b.drag = nil
		return
	}
	sx, sy := b.view.Scroll()
	if s.Fixed {
		sx, sy = 0, 0
	}
	if d.vertical {
		b.scrollBox(s, s.X, d.start+(y+sy-d.from)*d.per)
	} else {
		b.scrollBox(s, d.start+(x+sx-d.from)*d.per, s.Y)
	}
}

// revealInBoxes scrolls the scroll containers around element n of the
// page shown, from the innermost out, so that it shows in each: its top
// at their top, or with top false its bottom at their bottom.
func (b *Browser) revealInBoxes(n *html.Node, top bool) {
	for a := n.Parent; a != nil; a = a.Parent {
		p := b.view.Page()
		if p == nil {
			return
		}
		s := p.ScrollerOf(a)
		if s == nil {
			continue
		}
		r, _, ok := p.ElementRect(n)
		if !ok {
			return
		}
		x, y := s.X, s.Y+r.Bottom()-s.R.Bottom()
		if top || r.H > s.R.H {
			y = s.Y + r.Y - s.R.Y
		}
		if r.X < s.R.X || r.W > s.R.W {
			x += r.X - s.R.X
		} else if r.Right() > s.R.Right() {
			x += r.Right() - s.R.Right()
		}
		// Painted now: the next one out sees where n is then.
		b.scrollBox(s, x, y)
	}
}

// ScrollKey scrolls the innermost scroll container around the element
// clicked last that a scroll key moves, as browsers do, line being the
// step of the arrow keys. It reports whether one scrolled; the page
// scrolls when none did.
func (b *Browser) ScrollKey(k ScrollKey, line float64) bool {
	p := b.view.Page()
	if p == nil || b.keyBox == nil {
		return false
	}
	for a := b.keyBox; a != nil; a = a.Parent {
		s := p.ScrollerOf(a)
		if s == nil {
			continue
		}
		dx, dy := boxKeyDelta(s, k, line)
		if s.ScrollBy(dx, dy) {
			return b.scrollBox(s, s.X+dx, s.Y+dy)
		}
	}
	return false
}

// boxKeyDelta returns how far key k scrolls scroll container s.
func boxKeyDelta(s *engine.Scroller, k ScrollKey, line float64) (dx, dy float64) {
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
		return 0, min(-line, line-s.R.H)
	case KeyPageDown:
		return 0, max(line, s.R.H-line)
	case KeyHome:
		return 0, s.MinY - s.Y
	case KeyEnd:
		return 0, s.MaxY - s.Y
	}
	return 0, 0
}
