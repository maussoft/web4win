package engine

import "strings"

// OverflowClip holds the overflow of each axis and overflow-clip-margin.
type OverflowClip struct {
	X, Y   string  // the used overflow of each axis, "" for visible
	Margin float64 // overflow-clip-margin
	Box    string  // the box the margin is around: "" for the padding box
	// VisX and VisY are set when overflow-x and -y are visible as given:
	// replaced elements clip their content otherwise, as with the
	// overflow: clip of the user agent style sheet of browsers.
	VisX, VisY bool
	// cx and cy are the computed overflow of each axis, "" for the
	// initial visible: the used values are of both.
	cx, cy string
}

func (s *Style) setOverflow(prop, lv string) {
	c := &s.OvClip
	f := strings.Fields(lv)
	valid := func(v string) bool {
		switch v {
		case "visible", "hidden", "scroll", "auto", "clip", "overlay":
			return true
		}
		return false
	}
	switch prop {
	case "overflow":
		if len(f) == 0 || len(f) > 2 || !valid(f[0]) || len(f) == 2 && !valid(f[1]) {
			return
		}
		c.cx, c.cy = f[0], f[len(f)-1]
		c.VisX, c.VisY = c.cx == "visible", c.cy == "visible"
	case "overflow-x":
		if len(f) != 1 || !valid(f[0]) {
			return
		}
		c.cx = f[0]
		c.VisX = c.cx == "visible"
	case "overflow-y":
		if len(f) != 1 || !valid(f[0]) {
			return
		}
		c.cy = f[0]
		c.VisY = c.cy == "visible"
	case "overflow-clip-margin":
		box, margin, seen := "", 0.0, false
		for _, v := range f {
			switch v {
			case "content-box", "padding-box", "border-box":
				if box != "" {
					return
				}
				box = v
			default:
				l, ok := s.length(v)
				if !ok || l.Auto || l.IsPct() || seen {
					return
				}
				margin, seen = l.Px, true
			}
		}
		if len(f) > 0 {
			c.Box, c.Margin = box, margin
		}
		return
	}
	// The used values: visible and clip with an axis that scrolls are
	// auto and hidden.
	norm := func(v string) string {
		switch v {
		case "", "visible":
			return "visible"
		case "overlay":
			return "auto"
		}
		return v
	}
	x, y := norm(c.cx), norm(c.cy)
	scrolls := func(v string) bool { return v != "visible" && v != "clip" }
	fix := func(v, other string) string {
		if scrolls(other) {
			switch v {
			case "visible":
				return "auto"
			case "clip":
				return "hidden"
			}
		}
		return v
	}
	x, y = fix(x, y), fix(y, x)
	c.X, c.Y = x, y
	switch {
	case x == "visible" && y == "visible":
		s.Overflow = "visible"
	case scrolls(y):
		s.Overflow = y
	case scrolls(x):
		s.Overflow = x
	default:
		s.Overflow = "clip"
	}
	if c.X == "visible" {
		c.X = ""
	}
	if c.Y == "visible" {
		c.Y = ""
	}
}

// overflowClip is the area that the overflow of b clips to: the padding
// box, or for overflow: clip that of overflow-clip-margin, and without
// limit along an axis whose overflow is visible.
func overflowClip(b *Box) Rect {
	c := b.st.OvClip
	if b.st.Overflow == "visible" {
		// contain: paint clips like overflow: clip.
		c.X, c.Y = "clip", "clip"
	}
	return clipEdge(b, c)
}

// replacedClip is the area that the content of the replaced element b
// clips to: in each axis whose overflow is not visible as given, or with
// paint containment, its overflow clip edge, as for overflow: clip (an
// axis that is visible stays visible beside one that would scroll),
// around its content box unless overflow-clip-margin names another box.
func replacedClip(b *Box) Rect {
	c := b.st.OvClip
	clip := func(vis bool) string {
		if !vis || b.st.ContainPaint {
			return "clip"
		}
		return ""
	}
	c.X, c.Y = clip(c.VisX), clip(c.VisY)
	if c.Box == "" {
		c.Box = "content-box"
	}
	return clipEdge(b, c)
}

// clipEdge is the overflow clip edge of b with overflow c.
func clipEdge(b *Box, c OverflowClip) Rect {
	r := b.paddingBox()
	// overflow-clip-margin moves the edge out from its box; a scroller
	// only clips closer than its padding box.
	pad := r
	scroller := c.X != "" && c.X != "clip" || c.Y != "" && c.Y != "clip"
	if scroller && c.Box == "border-box" {
		c.Box, c.Margin = "", 0 // ignored, with its offset
	}
	switch c.Box {
	case "content-box":
		r = Rect{b.x, b.y, b.w, b.h}
	case "border-box":
		r = b.borderBox()
	}
	m := c.Margin
	r = Rect{r.X - m, r.Y - m, max(0, r.W+2*m), max(0, r.H+2*m)}
	if c.X != "clip" {
		x0, x1 := max(r.X, pad.X), min(r.Right(), pad.Right())
		r.X, r.W = x0, max(0, x1-x0)
	}
	if c.Y != "clip" {
		y0, y1 := max(r.Y, pad.Y), min(r.Bottom(), pad.Bottom())
		r.Y, r.H = y0, max(0, y1-y0)
	}
	const far = 1e6
	if c.X == "" {
		r.X, r.W = -far, 2*far
	}
	if c.Y == "" {
		r.Y, r.H = -far, 2*far
	}
	return r
}
