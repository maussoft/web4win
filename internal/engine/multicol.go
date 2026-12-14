package engine

import (
	"math"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// ColumnStyle holds the properties of CSS Multi-column Layout, and the
// break properties of CSS Fragmentation.
type ColumnStyle struct {
	Count     int        // column-count, 0 for auto
	Width     css.Length // column-width, Auto for auto
	Height    css.Length // column-height, Auto for auto
	Wrap      string     // column-wrap: "" for auto, "nowrap" or "wrap"
	FillAuto  bool       // column-fill: auto, else balance
	SpanAll   bool       // column-span: all
	RuleW     float64    // the used column-rule-width, 0 when the style is none
	RuleStyle string     // column-rule-style, "" for none
	RuleColor css.Color
	ruleCur   string  // the rule colour when it depends on currentColor
	ruleWSet  bool    // column-rule-width given, else medium
	ruleWComp float64 // the computed column-rule-width
	// break-before, break-after and break-inside, "" for auto.
	Before, After, Inside string
	Orphans, Widows       int  // 0 for the initial 2
	containLayout         bool // contain: layout, which spanners do not span out of
}

// multicol tells that the style makes a block container a multi-column
// container.
func (c *ColumnStyle) multicol() bool {
	return c.Count > 0 || !c.Width.Auto || !c.Height.Auto
}

// wraps tells that the columns that do not fit in a row go to a new row
// below it: column-wrap: auto wraps when column-height is given.
func (c *ColumnStyle) wraps() bool {
	return c.Wrap == "wrap" || c.Wrap == "" && !c.Height.Auto
}

func (s *Style) setColumns(prop, lv string) {
	c := &s.Cols
	width := func(v string) (css.Length, bool) {
		if v == "auto" {
			return css.Auto, true
		}
		l, ok := s.length(v)
		if !ok || l.Auto || l.Pct != 0 || negativeLength(l) {
			return css.Length{}, false
		}
		return l, true
	}
	count := func(v string) (int, bool) {
		if v == "auto" {
			return 0, true
		}
		n, ok := css.Integer(v)
		return n, ok && n > 0
	}
	switch prop {
	case "column-count":
		if n, ok := count(lv); ok {
			c.Count = n
			s.Clamp.multicol = lv != "auto"
		}
	case "column-width":
		if l, ok := width(lv); ok {
			c.Width = l
			s.Clamp.multicol = lv != "auto"
		}
	case "column-height":
		if l, ok := width(lv); ok {
			c.Height = l
		}
	case "column-wrap":
		switch lv {
		case "auto":
			c.Wrap = ""
		case "nowrap", "wrap":
			c.Wrap = lv
		}
	case "columns":
		// <column-width> || <column-count> [ / <column-height> ]?
		height := css.Auto
		if i := strings.IndexByte(lv, '/'); i >= 0 {
			hv := strings.TrimSpace(lv[i+1:])
			if len(css.Fields(hv)) != 1 {
				return
			}
			l, ok := width(hv)
			if !ok {
				return
			}
			height, lv = l, lv[:i]
		}
		f := css.Fields(lv)
		if len(f) == 0 || len(f) > 2 {
			return
		}
		n, w := 0, css.Auto
		var haveN, haveW bool
		for _, x := range f {
			switch {
			case x == "auto":
			case !haveN && isInteger(x) && x != "0":
				// A 0 is not a column count but a column width.
				v, ok := count(x)
				if !ok {
					return
				}
				n, haveN = v, true
			case !haveW:
				l, ok := width(x)
				if !ok {
					return
				}
				w, haveW = l, true
			default:
				return
			}
		}
		c.Count, c.Width, c.Height = n, w, height
		s.Clamp.multicol = haveN || haveW || !height.Auto
	case "orphans", "widows":
		if n, ok := css.Integer(lv); ok && n > 0 {
			if prop == "orphans" {
				c.Orphans = n
			} else {
				c.Widows = n
			}
		}
	case "column-fill":
		switch lv {
		case "auto":
			c.FillAuto = true
		case "balance", "balance-all":
			c.FillAuto = false
		}
	case "column-span":
		switch lv {
		case "all":
			c.SpanAll = true
		case "none":
			c.SpanAll = false
		}
	case "column-rule", "column-rule-width", "column-rule-style", "column-rule-color":
		w, wset, sty, col, cur := c.ruleWComp, c.ruleWSet, c.RuleStyle, c.RuleColor, c.ruleCur
		if prop == "column-rule" {
			w, wset, sty, col, cur = 0, false, "", css.Color{}, "currentcolor"
		}
		var seenW, seenS, seenC bool
		for _, x := range css.Fields(lv) {
			switch {
			case (prop == "column-rule" || prop == "column-rule-style") && !seenS && isBorderStyle(x):
				sty, seenS = x, true
				if x == "none" {
					sty = ""
				}
			case (prop == "column-rule" || prop == "column-rule-width") && !seenW && borderWidthKeywords[x] > 0:
				w, wset, seenW = borderWidthKeywords[x]*s.scale, true, true
			default:
				if l, ok := s.length(x); ok && (prop == "column-rule" || prop == "column-rule-width") && !seenW && !l.Auto && l.Pct == 0 && l.Px >= 0 {
					w, wset, seenW = l.Px, true, true
				} else if cc, isCur, ok := css.ParseColor(x); ok && (prop == "column-rule" || prop == "column-rule-color") && !seenC {
					col, cur, seenC = cc, "", true
					if isCur {
						cur = x
					}
				} else {
					return
				}
			}
		}
		c.ruleWComp, c.ruleWSet, c.RuleStyle, c.RuleColor, c.ruleCur = w, wset, sty, col, cur
	case "break-before", "break-after", "break-inside",
		"page-break-before", "page-break-after", "page-break-inside",
		"-webkit-column-break-before", "-webkit-column-break-after", "-webkit-column-break-inside":
		if !validBreak(prop, lv) {
			return
		}
		v := lv
		switch {
		case v == "auto":
			v = ""
		case v == "always" && strings.HasPrefix(prop, "page-"):
			v = "page" // the legacy properties are aliases
		case v == "always" && strings.HasPrefix(prop, "-webkit-"):
			v = "column"
		case v == "avoid" && strings.HasPrefix(prop, "-webkit-"):
			v = "avoid-column"
		}
		switch {
		case strings.HasSuffix(prop, "-before"):
			c.Before = v
		case strings.HasSuffix(prop, "-after"):
			c.After = v
		default:
			c.Inside = v
		}
	}
}

// validBreak tells whether v is a value of the break property prop.
func validBreak(prop, v string) bool {
	inside := strings.HasSuffix(prop, "-inside")
	switch {
	case strings.HasPrefix(prop, "page-") && inside:
		return v == "auto" || v == "avoid"
	case strings.HasPrefix(prop, "page-"):
		return v == "auto" || v == "always" || v == "avoid" || v == "left" || v == "right"
	case strings.HasPrefix(prop, "-webkit-"):
		return v == "auto" || v == "always" || v == "avoid"
	}
	switch v {
	case "auto", "avoid", "avoid-page", "avoid-column", "avoid-region":
		return true
	case "always", "all", "page", "left", "right", "recto", "verso", "column", "region":
		return !inside
	}
	return false
}

func isInteger(v string) bool {
	_, ok := css.Integer(v)
	return ok
}

func (s *Style) copyColumns(prop string, p *Style) {
	c, pc := &s.Cols, &p.Cols
	switch prop {
	case "columns":
		c.Count, c.Width, c.Height = pc.Count, pc.Width, pc.Height
	case "column-height":
		c.Height = pc.Height
	case "column-wrap":
		c.Wrap = pc.Wrap
	case "column-count":
		c.Count = pc.Count
	case "column-width":
		c.Width = pc.Width
	case "orphans":
		c.Orphans = pc.Orphans
	case "widows":
		c.Widows = pc.Widows
	case "column-fill":
		c.FillAuto = pc.FillAuto
	case "column-span":
		c.SpanAll = pc.SpanAll
	case "column-rule":
		c.ruleWComp, c.ruleWSet, c.RuleStyle, c.RuleColor, c.ruleCur = pc.ruleWComp, true, pc.RuleStyle, pc.RuleColor, pc.ruleCur
	case "column-rule-width":
		c.ruleWComp, c.ruleWSet = pc.ruleWComp, true
	case "column-rule-style":
		c.RuleStyle = pc.RuleStyle
	case "column-rule-color":
		c.RuleColor, c.ruleCur = pc.RuleColor, pc.ruleCur
	case "break-before", "page-break-before", "-webkit-column-break-before":
		c.Before = pc.Before
	case "break-after", "page-break-after", "-webkit-column-break-after":
		c.After = pc.After
	case "break-inside", "page-break-inside", "-webkit-column-break-inside":
		c.Inside = pc.Inside
	}
}

// finishColumns resolves the used width and colour of the column rule.
func (s *Style) finishColumns() {
	c := &s.Cols
	if !c.ruleWSet {
		c.ruleWComp = 3 * s.scale // medium
	}
	if c.ruleCur != "" {
		c.RuleColor, _ = css.ParseColorWith(c.ruleCur, s.Color)
	}
	c.RuleW = c.ruleWComp
	if c.RuleStyle == "" || c.RuleStyle == "hidden" {
		c.RuleW = 0
	}
	if c.RuleW > 0 && c.RuleW < 1 {
		c.RuleW = 1
	}
	c.RuleW = math.Floor(c.RuleW + 1e-6) // rounded down, as browsers do
}

// forcedBreak tells that a break-before or break-after value forces a
// break between columns. Page breaks do not: there are no pages.
func forcedBreak(v string) bool {
	switch v {
	case "column", "always", "all":
		return true
	}
	return false
}

// avoidBreak tells that break-inside keeps the box in one column.
func avoidBreak(v string) bool {
	return v == "avoid" || v == "avoid-column"
}

// ---- painting ----

// inPieces paints a block that columns break: each piece in its column.
func (p *painter) inPieces(b *Box, paint func()) {
	const far = 1e7
	for _, f := range b.colFrags {
		if f.clone {
			// A whole box of its own.
			y, h := b.y, b.h
			b.x, b.y = b.x+f.dx, f.top+b.b[0]+b.p[0]
			b.h = max(0, f.bottom-f.top-b.b[0]-b.p[0]-b.b[2]-b.p[2])
			paint()
			b.x, b.y, b.h = b.x-f.dx, y, h
			continue
		}
		top, bottom := max(f.top, -far), min(f.bottom, far)
		clip := Rect{-far, top, 2 * far, bottom - top}
		dx, dy := f.dx, f.dy
		// A piece that the column breaks reaches its end, with the
		// bottom border and padding below it.
		grow := 0.0
		if f.grow > 0 {
			grow = f.grow + b.p[2] + b.b[2]
		}
		// In a vertical writing mode the pieces are in the frame of
		// the box, which maps onto the page by geoT.
		end := 2
		if t := b.geoT; t != nil {
			clip = mapRect(*t, clip)
			dx, dy = linearPart(*t).apply(f.dx, f.dy)
			end = physSide(*t, 2)
			grow = f.grow
			if grow > 0 {
				grow += b.p[end] + b.b[end]
			}
		}
		p.pushClip(clip)
		b.x, b.y = b.x+dx, b.y+dy
		growBox(b, end, grow)
		paint()
		growBox(b, end, -grow)
		b.x, b.y = b.x-dx, b.y-dy
		p.popClip()
	}
}

// growBox makes the content box of b longer by d at its side s.
func growBox(b *Box, s int, d float64) {
	switch s {
	case 0:
		b.y, b.h = b.y-d, b.h+d
	case 1:
		b.w += d
	case 2:
		b.h += d
	default:
		b.x, b.w = b.x-d, b.w+d
	}
}

// columnRules paints the rules between the columns of a multi-column
// container that have content.
func (p *painter) columnRules(b *Box) {
	c := &b.st.Cols
	m := b.mcol
	if c.RuleW <= 0 {
		return
	}
	// The columns are in the frame of the lines, side is that of the page
	// that their left is on.
	x0, side, t := b.x, 3, identity
	if b.lineT != nil {
		t = *b.lineT
		inv, _ := t.invert()
		x0 = mapRect(inv, Rect{b.x, b.y, b.w, b.h}).X
		side = physSide(linearPart(t), 3)
	}
	rs := Style{}
	rs.BorderStyle[side] = c.RuleStyle
	rs.BorderColor[side] = c.RuleColor
	// The styles are those of the collapsing border model: inset is
	// drawn as ridge and outset as groove.
	switch c.RuleStyle {
	case "inset":
		rs.BorderStyle[side] = "ridge"
	case "outset":
		rs.BorderStyle[side] = "groove"
	}
	var widths [4]float64
	widths[side] = c.RuleW
	rtl := b.st.Direction == "rtl"
	for _, s := range m.sets {
		if s.h <= 0 {
			continue
		}
		for i := 1; i < s.n; i++ {
			// In the middle of the gap.
			x := x0 + s.dx + float64(i)*(m.w+m.gap) - m.gap/2
			if rtl {
				x = x0 + s.dx + m.fullW - float64(i)*(m.w+m.gap) + m.gap/2
			}
			x = math.Round(x - c.RuleW/2)
			p.borders(&rs, mapRect(t, Rect{x, s.top, c.RuleW, s.h}), widths, Radii{})
		}
	}
}

// clipped paints what paint does in the overflow clip of b, if any; that
// of a block that columns break is in pieces too.
func (p *painter) clipped(b *Box, paint func()) {
	if !clips(b) {
		paint()
		return
	}
	a := clipBox(b)
	if len(b.colFrags) == 0 {
		p.pushOverflow(a)
		paint()
		p.popClip()
		return
	}
	// The pieces are clipped square: the rounded corners are those of
	// the whole box, and would be at its ends only.
	r := a.r
	for _, f := range b.colFrags {
		c := Rect{r.X + f.dx, r.Y + f.dy, r.W, r.H}
		top, bottom := max(c.Y, f.top), min(c.Bottom(), f.bottom)
		p.pushClip(Rect{c.X, top, c.W, max(0, bottom-top)})
		paint()
		p.popClip()
	}
}
