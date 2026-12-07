package engine

import "strings"

// OverflowClip holds the overflow of each axis and overflow-clip-margin.
type OverflowClip struct {
	X, Y   string  // the used overflow of each axis, "" for visible
	Margin float64 // overflow-clip-margin
	Box    string  // the box the margin is around: "" for the padding box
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
		c.X, c.Y = f[0], f[len(f)-1]
	case "overflow-x":
		if len(f) != 1 || !valid(f[0]) {
			return
		}
		c.X = f[0]
	case "overflow-y":
		if len(f) != 1 || !valid(f[0]) {
			return
		}
		c.Y = f[0]
	case "overflow-clip-margin":
		box, margin := "", 0.0
		for _, v := range f {
			switch v {
			case "content-box", "padding-box", "border-box":
				if box != "" {
					return
				}
				box = v
			default:
				l, ok := s.length(v)
				if !ok || l.Auto || l.IsPct() || l.Px < 0 {
					return
				}
				margin = l.Px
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
	x, y := norm(c.X), norm(c.Y)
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
	r := b.paddingBox()
	c := b.st.OvClip
	if b.st.Overflow == "visible" {
		return r // contain: paint
	}
	if c.X == "clip" || c.Y == "clip" {
		m := c.Margin
		switch c.Box {
		case "content-box":
			r = Rect{b.x, b.y, b.w, b.h}
		case "border-box":
			r = b.borderBox()
		}
		if c.X == "clip" {
			r.X, r.W = r.X-m, r.W+2*m
		}
		if c.Y == "clip" {
			r.Y, r.H = r.Y-m, r.H+2*m
		}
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
