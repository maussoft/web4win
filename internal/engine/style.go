package engine

import (
	"math"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// Text decoration lines.
const (
	decoUnderline = 1 << iota
	decoOverline
	decoLineThrough
)

// Style is the computed style of a box. Lengths are in device pixels;
// percentages stay percentages until layout.
type Style struct {
	Display  string
	Position string
	Float    string
	Clear    string

	Top, Right, Bottom, Left       css.Length
	Width, Height                  css.Length
	MinWidth, MinHeight            css.Length
	MaxWidth, MaxHeight            css.Length // Auto means none
	Margin, Padding                [4]css.Length
	BorderWidth                    [4]float64
	BorderStyle                    [4]string
	BorderColor                    [4]css.Color
	borderCur                      [4]bool // border colour is currentColor
	Radius                         float64
	BoxSizing                      string
	Overflow                       string
	Visibility                     string
	ZIndex                         int
	ZAuto                          bool
	Opacity                        float64
	Color                          css.Color
	BgColor                        css.Color
	BgImage                        string // URL, resolved against the sheet
	BgGradient                     []css.Color
	BgRepeat                       string
	BgPos                          [2]css.Length
	BgSize                         string
	BgFixed                        bool // background-attachment: fixed
	FontFamily                     []string
	FontSize                       float64
	FontWeight                     int
	Italic                         bool
	SmallCaps                      bool
	LineHeight                     float64 // px; 0 is normal
	lineFactor                     float64 // a unitless line-height, which is inherited as such
	TextAlign                      string
	Deco                           int // text-decoration-line of this box
	DecoAll                        int // with those of its ancestors
	TextTransform                  string
	WhiteSpace                     string
	VAlign                         string
	VAlignLen                      css.Length
	TextIndent                     css.Length
	LetterSpacing, WordSpacing     float64
	ListType, ListPos, ListImage   string
	BorderCollapse                 bool
	BorderSpacing                  float64
	FlexDir, FlexWrap              string
	Justify, AlignItems, AlignSelf string
	AlignContent                   string
	Grow, Shrink                   float64
	Basis                          css.Length
	RowGap, ColGap                 css.Length
	Order                          int
	GridCols                       string
	GridColumn                     string
	GridRow                        string
	Content                        []string // for ::before and ::after; nil is none
	Cursor                         string
	Vars                           map[string]string
	ObjectFit                      string
	TextOverflow                   string
	AspectRatio                    float64
	HyphensAuto                    bool
	WordBreak                      string
	outlineW                       float64
	Mask                           bool   // mask-image is set
	ContainPaint                   bool   // contain: paint clips like overflow
	boxParent                      string // the display of the parent box, past display: contents
	rootSize, vw, vh, scale        float64
}

var logicalSizes = map[string]string{
	"inline-size": "width", "block-size": "height", "min-inline-size": "min-width",
	"max-inline-size": "max-width", "min-block-size": "min-height", "max-block-size": "max-height",
}

// Inherited reports the properties whose value is passed to the children.
func (s *Style) inherit() *Style {
	c := &Style{
		Display: "inline", Position: "static", Float: "none", Clear: "none",
		Top: css.Auto, Right: css.Auto, Bottom: css.Auto, Left: css.Auto,
		Width: css.Auto, Height: css.Auto, MaxWidth: css.Auto, MaxHeight: css.Auto,
		MinWidth: css.Auto, MinHeight: css.Auto,
		BorderStyle: [4]string{"none", "none", "none", "none"},
		borderCur:   [4]bool{true, true, true, true},
		BoxSizing:   "content-box", Overflow: "visible", ZAuto: true, Opacity: 1,
		BgRepeat: "repeat", VAlign: "baseline", FlexDir: "row", FlexWrap: "nowrap",
		Justify: "flex-start", AlignItems: "stretch", AlignSelf: "auto", AlignContent: "stretch",
		Shrink: 1, Basis: css.Auto, RowGap: css.Px(0), ColGap: css.Px(0),
		ObjectFit: "fill",
	}
	c.Color, c.FontFamily, c.FontSize, c.FontWeight, c.Italic, c.SmallCaps = s.Color, s.FontFamily, s.FontSize, s.FontWeight, s.Italic, s.SmallCaps
	c.LineHeight, c.lineFactor = s.LineHeight, s.lineFactor
	c.TextAlign, c.TextTransform, c.WhiteSpace, c.TextIndent = s.TextAlign, s.TextTransform, s.WhiteSpace, s.TextIndent
	c.LetterSpacing, c.WordSpacing = s.LetterSpacing, s.WordSpacing
	c.ListType, c.ListPos, c.ListImage = s.ListType, s.ListPos, s.ListImage
	c.Visibility, c.BorderCollapse, c.BorderSpacing, c.Cursor = s.Visibility, s.BorderCollapse, s.BorderSpacing, s.Cursor
	c.Vars, c.DecoAll, c.WordBreak, c.HyphensAuto = s.Vars, s.DecoAll, s.WordBreak, s.HyphensAuto
	c.rootSize, c.vw, c.vh, c.scale = s.rootSize, s.vw, s.vh, s.scale
	return c
}

// rootStyle is the parent of the root element.
func rootStyle(vw, vh, scale float64) *Style {
	s := &Style{
		Color: css.Color{A: 255}, FontFamily: []string{"serif"}, FontSize: 16 * scale,
		FontWeight: 400, TextAlign: "start", WhiteSpace: "normal", Visibility: "visible",
		ListType: "disc", ListPos: "outside", Cursor: "auto", TextIndent: css.Px(0),
		rootSize: 16 * scale, vw: vw, vh: vh, scale: scale,
	}
	return s.inherit()
}

func (s *Style) units() css.Units {
	return css.Units{Em: s.FontSize, Rem: s.rootSize, Ex: s.FontSize / 2, VW: s.vw, VH: s.vh, Scale: s.scale}
}

func (s *Style) length(v string) (css.Length, bool) { return css.ParseLength(v, s.units()) }

func (s *Style) px(v string) (float64, bool) {
	l, ok := s.length(v)
	if !ok || l.Pct != 0 || l.Auto {
		return 0, false
	}
	return l.Px, true
}

// IsBlockLevel tells that the box takes part in a block formatting context.
func (s *Style) IsBlockLevel() bool {
	switch s.Display {
	case "block", "list-item", "table", "flex", "grid", "flow-root":
		return true
	}
	return false
}

func (s *Style) positioned() bool { return s.Position != "static" && s.Position != "" }

func (s *Style) outOfFlow() bool { return s.Position == "absolute" || s.Position == "fixed" }

func (s *Style) floats() bool { return s.Float == "left" || s.Float == "right" }

// LineHeightPx is the used line height for a font with the given normal
// line height.
func (s *Style) lineHeightPx(normal float64) float64 {
	if s.lineFactor > 0 {
		return s.lineFactor * s.FontSize
	}
	if s.LineHeight > 0 {
		return s.LineHeight
	}
	return normal
}

// ---- values ----

var fontSizeKeywords = map[string]float64{
	"xx-small": 9, "x-small": 10, "small": 13, "medium": 16, "large": 18,
	"x-large": 24, "xx-large": 32, "xxx-large": 48,
}

var borderWidthKeywords = map[string]float64{"thin": 1, "medium": 3, "thick": 5}

func isBorderStyle(v string) bool {
	switch v {
	case "none", "hidden", "solid", "dashed", "dotted", "double", "groove", "ridge", "inset", "outset":
		return true
	}
	return false
}

// resolveVars substitutes var() references.
func resolveVars(v string, vars map[string]string, depth int) (string, bool) {
	if depth > 16 {
		return "", false
	}
	for {
		i := strings.Index(v, "var(")
		if i < 0 {
			return v, true
		}
		// Find the matching parenthesis.
		d, j := 0, i+3
		for ; j < len(v); j++ {
			if v[j] == '(' {
				d++
			} else if v[j] == ')' {
				d--
				if d == 0 {
					break
				}
			}
		}
		if j >= len(v) {
			return "", false
		}
		inner := v[i+4 : j]
		name, fallback, hasFallback := strings.Cut(inner, ",")
		name = strings.TrimSpace(name)
		val, ok := vars[name]
		if !ok || strings.TrimSpace(val) == "" && !hasFallback {
			if !hasFallback {
				return "", false
			}
			val = strings.TrimSpace(fallback)
		}
		val, ok = resolveVars(val, vars, depth+1)
		if !ok {
			return "", false
		}
		v = v[:i] + val + v[j+1:]
	}
}

// sides expands the 1 to 4 values of a box shorthand.
func sides(f []string) ([4]string, bool) {
	switch len(f) {
	case 1:
		return [4]string{f[0], f[0], f[0], f[0]}, true
	case 2:
		return [4]string{f[0], f[1], f[0], f[1]}, true
	case 3:
		return [4]string{f[0], f[1], f[2], f[1]}, true
	case 4:
		return [4]string{f[0], f[1], f[2], f[3]}, true
	}
	return [4]string{}, false
}

var sideNames = [4]string{"top", "right", "bottom", "left"}

func sideIndex(name string) int {
	for i, n := range sideNames {
		if n == name {
			return i
		}
	}
	return -1
}

// set applies one declaration. parent is the parent style, for inherit
// and percentages of font-size.
func (s *Style) set(prop, v string, parent *Style, baseURL string) {
	if strings.Contains(v, "var(") {
		r, ok := resolveVars(v, s.Vars, 0)
		if !ok {
			// Invalid at computed-value time: inherited or initial.
			v = "unset"
		} else {
			v = r
		}
	}
	lv := strings.ToLower(strings.TrimSpace(v))
	switch lv {
	case "inherit":
		s.copyProp(prop, parent)
		return
	case "initial", "revert", "revert-layer":
		s.copyProp(prop, initialStyle(parent))
		return
	case "unset":
		if inheritedProps[prop] {
			s.copyProp(prop, parent)
		} else {
			s.copyProp(prop, initialStyle(parent))
		}
		return
	}
	switch prop {
	case "display":
		f := strings.Fields(lv)
		switch {
		case len(f) == 2 && f[0] == "inline" && (f[1] == "flow-root" || f[1] == "block"):
			s.Display = "inline-block"
		case len(f) == 2 && f[0] == "inline" && f[1] == "flex":
			s.Display = "inline-flex"
		case len(f) == 2 && f[0] == "block":
			s.Display = map[string]string{"flex": "flex", "grid": "grid", "flow": "block", "flow-root": "flow-root", "table": "table"}[f[1]]
			if s.Display == "" {
				s.Display = "block"
			}
		case len(f) == 1:
			switch lv {
			case "block", "inline", "inline-block", "list-item", "none", "table", "inline-table",
				"table-row", "table-cell", "table-row-group", "table-header-group", "table-footer-group",
				"table-caption", "table-column", "table-column-group", "flex", "inline-flex", "contents",
				"flow-root", "grid", "inline-grid":
				s.Display = lv
			case "-webkit-box", "-ms-flexbox", "-webkit-flex":
				s.Display = "flex"
			case "-webkit-inline-box", "-ms-inline-flexbox", "-webkit-inline-flex":
				s.Display = "inline-flex"
			case "run-in", "ruby", "ruby-text", "ruby-base", "math":
				s.Display = "inline"
			}
		}
	case "position":
		switch lv {
		case "static", "relative", "absolute", "fixed":
			s.Position = lv
		case "sticky", "-webkit-sticky":
			s.Position = "relative"
		}
	case "float":
		switch lv {
		case "left", "right", "none":
			s.Float = lv
		case "inline-start":
			s.Float = "left"
		case "inline-end":
			s.Float = "right"
		}
	case "clear":
		switch lv {
		case "left", "right", "both", "none":
			s.Clear = lv
		case "inline-start":
			s.Clear = "left"
		case "inline-end":
			s.Clear = "right"
		}
	case "top", "right", "bottom", "left":
		if l, ok := s.length(lv); ok {
			*s.offsetPtr(prop) = l
		}
	case "inset":
		if f, ok := sides(css.Fields(lv)); ok {
			for i, n := range sideNames {
				s.set(n, f[i], parent, baseURL)
			}
		}
	case "contain":
		s.ContainPaint = false
		for _, f := range css.Fields(lv) {
			if f == "paint" || f == "strict" || f == "content" {
				s.ContainPaint = true
			}
		}
	case "inset-inline", "inset-block", "inset-inline-start", "inset-inline-end", "inset-block-start", "inset-block-end":
		// Logical offsets, for horizontal left-to-right text.
		f := css.Fields(lv)
		if len(f) == 0 {
			return
		}
		second := f[0]
		if len(f) > 1 {
			second = f[1]
		}
		switch prop {
		case "inset-inline":
			s.set("left", f[0], parent, baseURL)
			s.set("right", second, parent, baseURL)
		case "inset-block":
			s.set("top", f[0], parent, baseURL)
			s.set("bottom", second, parent, baseURL)
		case "inset-inline-start":
			s.set("left", f[0], parent, baseURL)
		case "inset-inline-end":
			s.set("right", f[0], parent, baseURL)
		case "inset-block-start":
			s.set("top", f[0], parent, baseURL)
		case "inset-block-end":
			s.set("bottom", f[0], parent, baseURL)
		}
	case "width", "height", "min-width", "min-height", "max-width", "max-height",
		"inline-size", "block-size", "min-inline-size", "max-inline-size", "min-block-size", "max-block-size":
		if m, ok := logicalSizes[prop]; ok {
			prop = m
		}
		var l css.Length
		var ok bool
		switch lv {
		case "min-content", "max-content", "fit-content", "-webkit-fit-content", "-moz-fit-content", "-webkit-max-content", "-moz-max-content", "-webkit-min-content", "-moz-available", "-webkit-fill-available", "stretch":
			if strings.HasPrefix(prop, "max") || strings.HasPrefix(prop, "min") {
				l, ok = css.Auto, true
				if lv == "-webkit-fill-available" || lv == "-moz-available" || lv == "stretch" {
					l, ok = css.Pct(100), true
				}
			} else if lv == "-webkit-fill-available" || lv == "-moz-available" || lv == "stretch" {
				l, ok = css.Auto, true
			} else {
				l, ok = css.Length{Auto: true, Px: -1}, true // shrink-to-fit marker
			}
		default:
			l, ok = s.length(lv)
			if ok && !l.Auto && l.Pct == 0 && l.Px < 0 {
				ok = false
			}
		}
		if !ok {
			return
		}
		if l.Auto && (prop == "min-width" || prop == "min-height") {
			l = css.Auto
		}
		switch prop {
		case "width":
			s.Width = l
		case "height":
			s.Height = l
		case "min-width":
			s.MinWidth = l
		case "min-height":
			s.MinHeight = l
		case "max-width":
			s.MaxWidth = l
		case "max-height":
			s.MaxHeight = l
		}
	case "margin", "padding":
		f := css.Fields(lv)
		vals, ok := sides(f)
		if !ok {
			return
		}
		var ls [4]css.Length
		for i, x := range vals {
			l, ok := s.length(x)
			if !ok || prop == "padding" && (l.Auto || l.Px < 0) {
				return
			}
			ls[i] = l
		}
		if prop == "margin" {
			s.Margin = ls
		} else {
			s.Padding = ls
		}
	case "margin-top", "margin-right", "margin-bottom", "margin-left",
		"padding-top", "padding-right", "padding-bottom", "padding-left":
		kind, side, _ := strings.Cut(prop, "-")
		l, ok := s.length(lv)
		if !ok || kind == "padding" && (l.Auto || l.Px < 0) {
			return
		}
		if kind == "margin" {
			s.Margin[sideIndex(side)] = l
		} else {
			s.Padding[sideIndex(side)] = l
		}
	case "margin-inline", "margin-block", "padding-inline", "padding-block",
		"margin-inline-start", "margin-inline-end", "margin-block-start", "margin-block-end",
		"padding-inline-start", "padding-inline-end", "padding-block-start", "padding-block-end":
		kind, rest, _ := strings.Cut(prop, "-")
		f := css.Fields(lv)
		if len(f) == 0 {
			return
		}
		pick := func(i int) string {
			if i < len(f) {
				return f[i]
			}
			return f[0]
		}
		switch rest {
		case "inline":
			s.set(kind+"-left", pick(0), parent, baseURL)
			s.set(kind+"-right", pick(1), parent, baseURL)
		case "block":
			s.set(kind+"-top", pick(0), parent, baseURL)
			s.set(kind+"-bottom", pick(1), parent, baseURL)
		case "inline-start":
			s.set(kind+"-left", f[0], parent, baseURL)
		case "inline-end":
			s.set(kind+"-right", f[0], parent, baseURL)
		case "block-start":
			s.set(kind+"-top", f[0], parent, baseURL)
		case "block-end":
			s.set(kind+"-bottom", f[0], parent, baseURL)
		}
	case "border", "border-top", "border-right", "border-bottom", "border-left",
		"border-inline", "border-block", "border-inline-start", "border-inline-end", "border-block-start", "border-block-end":
		which := []int{0, 1, 2, 3}
		switch prop {
		case "border-top", "border-block-start":
			which = []int{0}
		case "border-right", "border-inline-end":
			which = []int{1}
		case "border-bottom", "border-block-end":
			which = []int{2}
		case "border-left", "border-inline-start":
			which = []int{3}
		case "border-inline":
			which = []int{1, 3}
		case "border-block":
			which = []int{0, 2}
		}
		width, style, color, cur := 3*s.scale, "none", css.Color{}, true
		for _, x := range css.Fields(lv) {
			if isBorderStyle(x) {
				style = x
			} else if w, ok := borderWidthKeywords[x]; ok {
				width = w * s.scale
			} else if l, ok := s.length(x); ok && !l.Auto && l.Pct == 0 {
				width = l.Px
			} else if c, isCur, ok := css.ParseColor(x); ok {
				color, cur = c, isCur
			} else {
				return
			}
		}
		for _, i := range which {
			s.BorderWidth[i], s.BorderStyle[i], s.BorderColor[i], s.borderCur[i] = width, style, color, cur
		}
	case "border-width", "border-style", "border-color":
		vals, ok := sides(css.Fields(lv))
		if !ok {
			return
		}
		kind := strings.TrimPrefix(prop, "border-")
		for i, x := range vals {
			s.set("border-"+sideNames[i]+"-"+kind, x, parent, baseURL)
		}
	case "border-top-width", "border-right-width", "border-bottom-width", "border-left-width":
		i := sideIndex(strings.Split(prop, "-")[1])
		if w, ok := borderWidthKeywords[lv]; ok {
			s.BorderWidth[i] = w * s.scale
		} else if l, ok := s.length(lv); ok && !l.Auto && l.Pct == 0 && l.Px >= 0 {
			s.BorderWidth[i] = l.Px
		}
	case "border-top-style", "border-right-style", "border-bottom-style", "border-left-style":
		if isBorderStyle(lv) {
			s.BorderStyle[sideIndex(strings.Split(prop, "-")[1])] = lv
		}
	case "border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
		if c, cur, ok := css.ParseColor(lv); ok {
			i := sideIndex(strings.Split(prop, "-")[1])
			s.BorderColor[i], s.borderCur[i] = c, cur
		}
	case "border-radius", "border-top-left-radius", "border-top-right-radius", "border-bottom-left-radius", "border-bottom-right-radius":
		f := css.Fields(lv)
		if len(f) > 0 {
			if l, ok := s.length(f[0]); ok && !l.Auto {
				if l.Pct != 0 {
					s.Radius = -l.Pct // a percentage of the box, resolved when painted
				} else if prop == "border-radius" || s.Radius == 0 {
					s.Radius = l.Px
				}
			}
		}
	case "box-sizing":
		if lv == "border-box" || lv == "content-box" {
			s.BoxSizing = lv
		}
	case "overflow", "overflow-x", "overflow-y":
		f := strings.Fields(lv)
		if len(f) > 0 {
			switch f[0] {
			case "visible", "hidden", "scroll", "auto", "clip", "overlay":
				if prop == "overflow-y" && s.Overflow != "visible" && f[0] == "visible" {
					return
				}
				s.Overflow = f[0]
			}
		}
	case "visibility":
		if lv == "visible" || lv == "hidden" || lv == "collapse" {
			s.Visibility = lv
		}
	case "z-index":
		if lv == "auto" {
			s.ZAuto = true
		} else if n, err := strconv.Atoi(lv); err == nil {
			s.ZIndex, s.ZAuto = n, false
		}
	case "opacity":
		if n, ok := css.Percent(lv); ok {
			s.Opacity = max(0, min(1, n))
		}
	case "color":
		if c, cur, ok := css.ParseColor(lv); ok {
			if cur {
				c = parent.Color
			}
			s.Color = c
		}
	case "background-color":
		if c, cur, ok := css.ParseColor(lv); ok {
			if cur {
				c = s.Color
			}
			s.BgColor = c
		}
	case "background-image":
		s.BgImage, s.BgGradient = "", nil
		s.setBgImage(v, baseURL)
	case "background-repeat":
		s.BgRepeat = lv
	case "background-position":
		s.setBgPos(css.Fields(lv))
	case "background-size":
		s.BgSize = lv
	case "background-attachment":
		first, _, _ := strings.Cut(lv, ",")
		s.BgFixed = strings.TrimSpace(first) == "fixed"
	case "background":
		s.setBackground(v, baseURL)
	case "font-family":
		var fam []string
		for _, g := range css.Groups(css.Fields(v)) {
			var words []string
			for _, w := range g {
				words = append(words, css.Unquote(w))
			}
			if len(words) > 0 {
				fam = append(fam, strings.Join(words, " "))
			}
		}
		if len(fam) > 0 {
			s.FontFamily = fam
		}
	case "font-size":
		if sz, ok := fontSizeKeywords[lv]; ok {
			s.FontSize = sz * s.scale
		} else if lv == "larger" {
			s.FontSize = parent.FontSize * 1.2
		} else if lv == "smaller" {
			s.FontSize = parent.FontSize / 1.2
		} else {
			u := parent.units()
			u.PctIsEm = true
			if l, ok := css.ParseLength(lv, u); ok && !l.Auto && l.Px >= 0 {
				s.FontSize = l.Px
			}
		}
	case "font-weight":
		switch lv {
		case "normal":
			s.FontWeight = 400
		case "bold":
			s.FontWeight = 700
		case "bolder":
			s.FontWeight = min(900, max(700, parent.FontWeight+300))
		case "lighter":
			s.FontWeight = max(100, parent.FontWeight-300)
		default:
			if n, err := strconv.Atoi(lv); err == nil && n >= 1 && n <= 1000 {
				s.FontWeight = n
			}
		}
	case "font-style":
		s.Italic = lv == "italic" || strings.HasPrefix(lv, "oblique")
	case "font-variant", "font-variant-caps":
		s.SmallCaps = lv == "small-caps"
	case "font":
		s.setFont(v, parent)
	case "line-height":
		if lv == "normal" {
			s.LineHeight, s.lineFactor = 0, 0
		} else if n, ok := css.Number(lv); ok && n >= 0 {
			s.LineHeight, s.lineFactor = 0, n
		} else {
			u := s.units()
			u.PctIsEm = true
			if l, ok := css.ParseLength(lv, u); ok && !l.Auto && l.Px >= 0 {
				s.LineHeight, s.lineFactor = l.Px, 0
			}
		}
	case "text-align":
		switch lv {
		case "left", "right", "center", "justify", "start", "end":
			s.TextAlign = lv
		case "-webkit-center", "-moz-center":
			s.TextAlign = "center"
		case "-webkit-left", "-moz-left":
			s.TextAlign = "left"
		case "-webkit-right", "-moz-right":
			s.TextAlign = "right"
		}
	case "text-decoration", "text-decoration-line":
		d := 0
		for _, x := range strings.Fields(lv) {
			switch x {
			case "underline":
				d |= decoUnderline
			case "overline":
				d |= decoOverline
			case "line-through":
				d |= decoLineThrough
			}
		}
		s.Deco = d
	case "text-transform":
		s.TextTransform = lv
	case "white-space":
		switch lv {
		case "normal", "pre", "nowrap", "pre-wrap", "pre-line", "break-spaces":
			s.WhiteSpace = lv
		}
	case "white-space-collapse":
		if lv == "preserve" {
			s.WhiteSpace = "pre-wrap"
		}
	case "text-wrap", "text-wrap-mode":
		if lv == "nowrap" {
			s.WhiteSpace = "nowrap"
		}
	case "vertical-align":
		switch lv {
		case "baseline", "sub", "super", "top", "text-top", "middle", "bottom", "text-bottom":
			s.VAlign = lv
		default:
			u := s.units()
			if l, ok := css.ParseLength(lv, u); ok && !l.Auto {
				if l.Pct != 0 {
					l = css.Px(l.Pct / 100 * s.lineHeightPx(s.FontSize*1.2))
				}
				s.VAlign, s.VAlignLen = "length", l
			}
		}
	case "text-indent":
		if l, ok := s.length(strings.Fields(lv + " x")[0]); ok && !l.Auto {
			s.TextIndent = l
		}
	case "letter-spacing":
		if lv == "normal" {
			s.LetterSpacing = 0
		} else if p, ok := s.px(lv); ok {
			s.LetterSpacing = p
		}
	case "word-spacing":
		if lv == "normal" {
			s.WordSpacing = 0
		} else if p, ok := s.px(lv); ok {
			s.WordSpacing = p
		}
	case "list-style-type":
		s.ListType = lv
	case "list-style-position":
		s.ListPos = lv
	case "list-style-image":
		if u := css.URL(v); u != "" {
			s.ListImage = resolveURL(baseURL, u)
		} else {
			s.ListImage = ""
		}
	case "list-style":
		for _, x := range css.Fields(v) {
			lx := strings.ToLower(x)
			switch {
			case lx == "inside" || lx == "outside":
				s.ListPos = lx
			case css.URL(x) != "":
				s.ListImage = resolveURL(baseURL, css.URL(x))
			case lx == "none":
				s.ListType, s.ListImage = "none", ""
			default:
				s.ListType = lx
			}
		}
	case "border-collapse":
		s.BorderCollapse = lv == "collapse"
	case "border-spacing":
		if p, ok := s.px(strings.Fields(lv + " x")[0]); ok {
			s.BorderSpacing = p
		}
	case "flex-direction", "-webkit-flex-direction", "-ms-flex-direction":
		s.FlexDir = lv
	case "-webkit-box-orient":
		if lv == "vertical" {
			s.FlexDir = "column"
		} else {
			s.FlexDir = "row"
		}
	case "flex-wrap", "-webkit-flex-wrap", "-ms-flex-wrap":
		s.FlexWrap = lv
	case "flex-flow":
		for _, x := range strings.Fields(lv) {
			if strings.Contains(x, "wrap") {
				s.FlexWrap = x
			} else {
				s.FlexDir = x
			}
		}
	case "justify-content", "-webkit-justify-content":
		s.Justify = strings.TrimPrefix(lv, "safe ")
	case "-webkit-box-pack":
		s.Justify = map[string]string{"start": "flex-start", "end": "flex-end", "center": "center", "justify": "space-between"}[lv]
	case "align-items", "-webkit-align-items":
		s.AlignItems = strings.TrimPrefix(lv, "safe ")
	case "-webkit-box-align":
		s.AlignItems = map[string]string{"start": "flex-start", "end": "flex-end", "center": "center", "stretch": "stretch", "baseline": "baseline"}[lv]
	case "align-self", "-webkit-align-self":
		s.AlignSelf = lv
	case "align-content":
		s.AlignContent = lv
	case "place-items":
		s.AlignItems = strings.Fields(lv + " x")[0]
	case "place-content":
		f := strings.Fields(lv)
		if len(f) > 0 {
			s.AlignContent = f[0]
			s.Justify = f[len(f)-1]
		}
	case "flex-grow", "-webkit-flex-grow", "-webkit-box-flex":
		if n, ok := css.Number(lv); ok && n >= 0 {
			s.Grow = n
		}
	case "flex-shrink", "-webkit-flex-shrink":
		if n, ok := css.Number(lv); ok && n >= 0 {
			s.Shrink = n
		}
	case "flex-basis", "-webkit-flex-basis":
		if lv == "content" {
			s.Basis = css.Auto
		} else if l, ok := s.length(lv); ok {
			s.Basis = l
		}
	case "flex", "-webkit-flex", "-ms-flex":
		s.setFlex(lv)
	case "gap", "grid-gap":
		f := css.Fields(lv)
		if len(f) > 0 {
			if l, ok := s.length(f[0]); ok && !l.Auto {
				s.RowGap, s.ColGap = l, l
			}
			if len(f) > 1 {
				if l, ok := s.length(f[1]); ok && !l.Auto {
					s.ColGap = l
				}
			}
		}
	case "row-gap", "grid-row-gap":
		if l, ok := s.length(lv); ok && !l.Auto {
			s.RowGap = l
		}
	case "column-gap", "grid-column-gap":
		if l, ok := s.length(lv); ok && !l.Auto {
			s.ColGap = l
		}
	case "order":
		if n, err := strconv.Atoi(lv); err == nil {
			s.Order = n
		}
	case "grid-template-columns":
		s.GridCols = lv
	case "grid-template":
		if _, cols, ok := strings.Cut(lv, "/"); ok {
			s.GridCols = strings.TrimSpace(cols)
		}
	case "grid-column", "grid-area":
		s.GridColumn = lv
	case "grid-column-start", "grid-column-end":
		if strings.Contains(lv, "span") || lv == "-1" {
			s.GridColumn = lv
		}
	case "grid-row":
		s.GridRow = lv
	case "grid-row-start", "grid-row-end":
		if strings.Contains(lv, "span") {
			s.GridRow = lv
		}
	case "content":
		s.Content = parseContent(v)
	case "cursor":
		if g := css.Groups(css.Fields(lv)); len(g) > 0 && len(g[len(g)-1]) > 0 {
			s.Cursor = g[len(g)-1][0]
		}
	case "mask", "mask-image", "-webkit-mask", "-webkit-mask-image":
		s.Mask = lv != "none"
	case "object-fit":
		s.ObjectFit = lv
	case "text-overflow":
		s.TextOverflow = lv
	case "aspect-ratio":
		f := css.Fields(lv)
		var nums []float64
		for _, x := range f {
			if n, ok := css.Number(x); ok {
				nums = append(nums, n)
			}
		}
		switch {
		case len(nums) == 2 && nums[1] > 0:
			s.AspectRatio = nums[0] / nums[1]
		case len(nums) == 1:
			s.AspectRatio = nums[0]
		}
	case "word-break":
		s.WordBreak = lv
	case "overflow-wrap", "word-wrap":
		if lv == "break-word" || lv == "anywhere" {
			if s.WordBreak == "" || s.WordBreak == "normal" {
				s.WordBreak = "break-word"
			}
		}
	case "hyphens", "-webkit-hyphens":
		s.HyphensAuto = lv == "auto"
	case "outline-width":
		if p, ok := s.px(lv); ok {
			s.outlineW = p
		}
	}
}

func (s *Style) offsetPtr(prop string) *css.Length {
	switch prop {
	case "top":
		return &s.Top
	case "right":
		return &s.Right
	case "bottom":
		return &s.Bottom
	}
	return &s.Left
}

func (s *Style) setFlex(lv string) {
	switch lv {
	case "none":
		s.Grow, s.Shrink, s.Basis = 0, 0, css.Auto
		return
	case "auto":
		s.Grow, s.Shrink, s.Basis = 1, 1, css.Auto
		return
	}
	f := strings.Fields(lv)
	nums := 0
	s.Grow, s.Shrink, s.Basis = 1, 1, css.Px(0)
	for _, x := range f {
		if n, ok := css.Number(x); ok && nums < 2 {
			if nums == 0 {
				s.Grow = n
			} else {
				s.Shrink = n
			}
			nums++
		} else if l, ok := s.length(x); ok {
			s.Basis = l
		} else if x == "content" {
			s.Basis = css.Auto
		}
	}
}

func (s *Style) setBgImage(v, baseURL string) {
	for _, g := range css.Groups(css.Fields(v)) {
		for _, x := range g {
			if u := css.URL(x); u != "" {
				if s.BgImage == "" {
					s.BgImage = resolveURL(baseURL, u)
				}
				continue
			}
			if name, args, ok := css.Func(x); ok && strings.Contains(name, "gradient") && s.BgGradient == nil {
				for _, part := range css.SplitTop(args, ',') {
					for _, w := range css.Fields(part) {
						if c, _, ok := css.ParseColor(w); ok {
							s.BgGradient = append(s.BgGradient, c)
							break
						}
					}
				}
			}
		}
	}
}

func (s *Style) setBgPos(f []string) {
	var x, y []string
	for _, w := range f {
		switch w {
		case "left", "right":
			x = append(x, w)
		case "top", "bottom":
			y = append(y, w)
		case "center":
			if len(x) == 0 && len(f) > 1 && (f[1] == "left" || f[1] == "right") {
				y = append(y, w)
			} else if len(x) == 0 && len(y) == 0 {
				x = append(x, w)
			} else {
				y = append(y, w)
			}
		case ",":
			goto done
		default:
			if len(x) == 0 {
				x = append(x, w)
			} else {
				y = append(y, w)
			}
		}
	}
done:
	conv := func(ws []string) css.Length {
		if len(ws) == 0 {
			return css.Pct(50)
		}
		switch ws[0] {
		case "left", "top":
			if len(ws) > 1 {
				l, _ := s.length(ws[1])
				return l
			}
			return css.Pct(0)
		case "right", "bottom":
			if len(ws) > 1 {
				l, _ := s.length(ws[1])
				return css.Length{Px: -l.Px, Pct: 100 - l.Pct}
			}
			return css.Pct(100)
		case "center":
			return css.Pct(50)
		}
		l, _ := s.length(ws[0])
		return l
	}
	if len(x) == 0 && len(y) == 0 {
		return
	}
	s.BgPos = [2]css.Length{conv(x), conv(y)}
	if len(x) > 0 && len(y) == 0 {
		s.BgPos[1] = css.Pct(50)
	}
}

// validBackground tells whether the layers of a background shorthand are
// valid: a declaration that is not is ignored. Only the last layer may
// have a colour, and each part may appear once.
func validBackground(groups [][]string, u css.Units) bool {
	for gi, g := range groups {
		if len(g) == 0 {
			return false
		}
		var color, image, attach, repeat, box, pos, size int
		afterSlash := false
		for _, x := range g {
			lx := strings.ToLower(x)
			switch {
			case lx == "/":
				if pos == 0 || afterSlash {
					return false
				}
				afterSlash = true
				continue
			case afterSlash && size < 2 && (lx == "auto" || lx == "cover" || lx == "contain" || isLength(lx, u)):
				size++
				continue
			case afterSlash:
				if size == 0 {
					return false
				}
				afterSlash = false
			}
			switch {
			case lx == "none" || strings.HasPrefix(lx, "url(") || strings.Contains(lx, "gradient(") || strings.HasPrefix(lx, "image-set(") || strings.HasPrefix(lx, "-webkit-image-set("):
				image++
			case lx == "scroll" || lx == "fixed" || lx == "local":
				attach++
			case lx == "repeat" || lx == "no-repeat" || lx == "space" || lx == "round":
				repeat++
			case lx == "repeat-x" || lx == "repeat-y":
				repeat += 2
			case lx == "border-box" || lx == "padding-box" || lx == "content-box" || lx == "text":
				box++
			case lx == "left" || lx == "right" || lx == "top" || lx == "bottom" || lx == "center" || isLength(lx, u):
				pos++
			default:
				if _, _, ok := css.ParseColor(lx); !ok || gi != len(groups)-1 {
					return false
				}
				color++
			}
		}
		if afterSlash && size == 0 || color > 1 || image > 1 || attach > 1 || repeat > 2 || box > 2 || pos > 4 {
			return false
		}
	}
	return true
}

func isLength(s string, u css.Units) bool {
	l, ok := css.ParseLength(s, u)
	return ok && !l.Auto
}

func (s *Style) setBackground(v, baseURL string) {
	if !validBackground(css.Groups(css.Fields(v)), s.units()) {
		return
	}
	s.BgColor, s.BgImage, s.BgGradient, s.BgRepeat = css.Color{}, "", nil, "repeat"
	s.BgPos, s.BgFixed = [2]css.Length{}, false
	groups := css.Groups(css.Fields(v))
	// The colour is in the last layer; the image is taken from the first.
	s.setBgImage(v, baseURL)
	var pos []string
	for gi, g := range groups {
		for _, x := range g {
			lx := strings.ToLower(x)
			switch {
			case strings.Contains(lx, "("), lx == "none":
				if c, cur, ok := css.ParseColor(lx); ok && gi == len(groups)-1 {
					if cur {
						c = s.Color
					}
					s.BgColor = c
				}
			case lx == "repeat" || lx == "no-repeat" || lx == "repeat-x" || lx == "repeat-y" || lx == "space" || lx == "round":
				if gi == 0 {
					s.BgRepeat = lx
				}
			case lx == "scroll" || lx == "fixed" || lx == "local" || lx == "border-box" || lx == "padding-box" || lx == "content-box" || lx == "/" || lx == "cover" || lx == "contain":
				if gi == 0 && (lx == "cover" || lx == "contain") {
					s.BgSize = lx
				}
				if gi == 0 && lx == "fixed" {
					s.BgFixed = true
				}
			default:
				if c, cur, ok := css.ParseColor(lx); ok {
					if gi == len(groups)-1 {
						if cur {
							c = s.Color
						}
						s.BgColor = c
					}
				} else if gi == 0 {
					pos = append(pos, lx)
				}
			}
		}
	}
	if len(pos) > 0 {
		s.setBgPos(pos)
	}
}

func (s *Style) setFont(v string, parent *Style) {
	lv := strings.ToLower(strings.TrimSpace(v))
	switch lv {
	case "caption", "icon", "menu", "message-box", "small-caption", "status-bar", "-webkit-control":
		s.FontFamily, s.FontSize = []string{"system-ui"}, 13.333*s.scale
		return
	}
	f := css.Fields(v)
	s.Italic, s.FontWeight, s.SmallCaps = false, 400, false
	s.LineHeight, s.lineFactor = 0, 0
	i := 0
	for ; i < len(f); i++ {
		x := strings.ToLower(f[i])
		switch x {
		case "normal":
			continue
		case "italic", "oblique":
			s.Italic = true
			continue
		case "small-caps":
			s.SmallCaps = true
			continue
		case "bold", "bolder", "lighter":
			s.set("font-weight", x, parent, "")
			continue
		}
		if n, err := strconv.Atoi(x); err == nil && n%100 == 0 && n >= 100 && n <= 900 {
			s.FontWeight = n
			continue
		}
		break
	}
	if i >= len(f) {
		return
	}
	s.set("font-size", f[i], parent, "")
	i++
	if i < len(f) && f[i] == "/" && i+1 < len(f) {
		s.set("line-height", f[i+1], parent, "")
		i += 2
	}
	if i < len(f) {
		s.set("font-family", strings.Join(f[i:], " "), parent, "")
	}
}

func parseContent(v string) []string {
	v = strings.TrimSpace(v)
	switch strings.ToLower(v) {
	case "none", "normal":
		return nil
	}
	out := []string{}
	for _, x := range css.Fields(v) {
		lx := strings.ToLower(x)
		switch {
		case len(x) > 0 && (x[0] == '"' || x[0] == '\''):
			out = append(out, css.Unquote(x))
		case lx == "open-quote":
			out = append(out, "“")
		case lx == "close-quote":
			out = append(out, "”")
		case strings.HasPrefix(lx, "attr("):
			_, a, _ := css.Func(lx)
			out = append(out, "\x00attr:"+strings.TrimSpace(a))
		case strings.HasPrefix(lx, "url("):
			out = append(out, "\x00url:"+css.URL(x))
		case lx == "/":
			return out // alt text follows
		}
	}
	return out
}

// copyProp copies one property (and the longhands of a shorthand) from p.
func (s *Style) copyProp(prop string, p *Style) {
	switch prop {
	case "display":
		s.Display = p.Display
	case "position":
		s.Position = p.Position
	case "float":
		s.Float = p.Float
	case "clear":
		s.Clear = p.Clear
	case "top":
		s.Top = p.Top
	case "right":
		s.Right = p.Right
	case "bottom":
		s.Bottom = p.Bottom
	case "left":
		s.Left = p.Left
	case "width":
		s.Width = p.Width
	case "height":
		s.Height = p.Height
	case "min-width":
		s.MinWidth = p.MinWidth
	case "min-height":
		s.MinHeight = p.MinHeight
	case "max-width":
		s.MaxWidth = p.MaxWidth
	case "max-height":
		s.MaxHeight = p.MaxHeight
	case "margin":
		s.Margin = p.Margin
	case "padding":
		s.Padding = p.Padding
	case "margin-top", "margin-right", "margin-bottom", "margin-left":
		i := sideIndex(strings.TrimPrefix(prop, "margin-"))
		s.Margin[i] = p.Margin[i]
	case "padding-top", "padding-right", "padding-bottom", "padding-left":
		i := sideIndex(strings.TrimPrefix(prop, "padding-"))
		s.Padding[i] = p.Padding[i]
	case "border", "border-width", "border-style", "border-color":
		s.BorderWidth, s.BorderStyle, s.BorderColor, s.borderCur = p.BorderWidth, p.BorderStyle, p.BorderColor, p.borderCur
	case "border-top", "border-right", "border-bottom", "border-left":
		i := sideIndex(strings.TrimPrefix(prop, "border-"))
		s.BorderWidth[i], s.BorderStyle[i], s.BorderColor[i], s.borderCur[i] = p.BorderWidth[i], p.BorderStyle[i], p.BorderColor[i], p.borderCur[i]
	case "border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
		i := sideIndex(strings.Split(prop, "-")[1])
		s.BorderColor[i], s.borderCur[i] = p.BorderColor[i], p.borderCur[i]
	case "border-top-width", "border-right-width", "border-bottom-width", "border-left-width":
		i := sideIndex(strings.Split(prop, "-")[1])
		s.BorderWidth[i] = p.BorderWidth[i]
	case "border-top-style", "border-right-style", "border-bottom-style", "border-left-style":
		i := sideIndex(strings.Split(prop, "-")[1])
		s.BorderStyle[i] = p.BorderStyle[i]
	case "color":
		s.Color = p.Color
	case "background", "background-color", "background-image":
		s.BgColor, s.BgImage, s.BgGradient = p.BgColor, p.BgImage, p.BgGradient
		if prop == "background" {
			s.BgRepeat, s.BgPos, s.BgSize, s.BgFixed = p.BgRepeat, p.BgPos, p.BgSize, p.BgFixed
		}
	case "font":
		s.FontFamily, s.FontSize, s.FontWeight, s.Italic, s.LineHeight, s.lineFactor = p.FontFamily, p.FontSize, p.FontWeight, p.Italic, p.LineHeight, p.lineFactor
	case "font-family":
		s.FontFamily = p.FontFamily
	case "font-size":
		s.FontSize = p.FontSize
	case "font-weight":
		s.FontWeight = p.FontWeight
	case "font-style":
		s.Italic = p.Italic
	case "line-height":
		s.LineHeight, s.lineFactor = p.LineHeight, p.lineFactor
	case "text-align":
		s.TextAlign = p.TextAlign
	case "text-decoration", "text-decoration-line":
		s.Deco = p.Deco
	case "text-transform":
		s.TextTransform = p.TextTransform
	case "white-space":
		s.WhiteSpace = p.WhiteSpace
	case "vertical-align":
		s.VAlign, s.VAlignLen = p.VAlign, p.VAlignLen
	case "text-indent":
		s.TextIndent = p.TextIndent
	case "visibility":
		s.Visibility = p.Visibility
	case "overflow":
		s.Overflow = p.Overflow
	case "z-index":
		s.ZIndex, s.ZAuto = p.ZIndex, p.ZAuto
	case "list-style", "list-style-type":
		s.ListType = p.ListType
		if prop == "list-style" {
			s.ListPos, s.ListImage = p.ListPos, p.ListImage
		}
	case "box-sizing":
		s.BoxSizing = p.BoxSizing
	case "content":
		s.Content = p.Content
	case "flex":
		s.Grow, s.Shrink, s.Basis = p.Grow, p.Shrink, p.Basis
	case "letter-spacing":
		s.LetterSpacing = p.LetterSpacing
	case "word-spacing":
		s.WordSpacing = p.WordSpacing
	case "border-collapse":
		s.BorderCollapse = p.BorderCollapse
	case "border-spacing":
		s.BorderSpacing = p.BorderSpacing
	case "opacity":
		s.Opacity = p.Opacity
	case "cursor":
		s.Cursor = p.Cursor
	}
}

var inheritedProps = map[string]bool{
	"color": true, "font": true, "font-family": true, "font-size": true, "font-weight": true,
	"font-style": true, "font-variant": true, "line-height": true, "text-align": true,
	"text-transform": true, "white-space": true, "text-indent": true, "letter-spacing": true,
	"word-spacing": true, "list-style": true, "list-style-type": true, "list-style-position": true,
	"list-style-image": true, "visibility": true, "border-collapse": true, "border-spacing": true,
	"cursor": true, "quotes": true, "direction": true, "word-break": true, "overflow-wrap": true,
}

// initialStyle returns a style with initial values, for "initial".
func initialStyle(parent *Style) *Style {
	r := rootStyle(parent.vw, parent.vh, parent.scale)
	r.rootSize = parent.rootSize
	r.Vars = parent.Vars
	r.FontSize = 16 * parent.scale
	return r
}

// finish resolves what depends on other properties: currentColor of
// borders, used values of floats and positioned boxes, and decorations.
func (s *Style) finish(parent *Style) {
	for i := range 4 {
		if s.borderCur[i] {
			s.BorderColor[i] = s.Color
		}
		if s.BorderStyle[i] == "none" || s.BorderStyle[i] == "hidden" {
			s.BorderWidth[i] = 0
		}
		if s.BorderWidth[i] > 0 && s.BorderWidth[i] < 1 {
			s.BorderWidth[i] = 1
		}
		s.BorderWidth[i] = math.Round(s.BorderWidth[i])
	}
	if s.outOfFlow() {
		s.Float = "none"
	}
	pd := ""
	if parent != nil {
		pd = parent.Display
		if pd == "contents" {
			pd = parent.boxParent
		}
	}
	if s.Display == "contents" {
		s.boxParent = pd
	}
	if s.outOfFlow() || s.floats() || pd == "flex" || pd == "inline-flex" || pd == "grid" || pd == "inline-grid" {
		// Blockify.
		switch s.Display {
		case "inline", "inline-block", "table-row", "table-cell", "table-row-group", "table-header-group",
			"table-footer-group", "table-caption", "table-column", "table-column-group":
			if s.Display == "inline" || s.Display == "inline-block" || s.Display == "table-cell" || s.Display == "table-caption" || s.outOfFlow() || s.floats() {
				s.Display = "block"
			}
		case "inline-flex":
			s.Display = "flex"
		case "inline-table":
			s.Display = "table"
		case "inline-grid":
			s.Display = "grid"
		}
	}
	if s.Display == "inline-grid" {
		s.Display = "inline-block"
	}
	s.DecoAll |= s.Deco
}
