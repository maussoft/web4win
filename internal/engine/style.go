package engine

import (
	"math"
	"regexp"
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
	borderWidthSet                 [4]bool // border width given, else medium
	CounterReset, CounterIncrement []CounterOp
	TableLayout                    string         // auto or fixed
	CaptionBottom                  bool           // caption-side: bottom
	Direction                      string         // ltr ("") or rtl
	UnicodeBidi                    string         // normal (""), embed, bidi-override, isolate, ...
	Quotes                         []string       // pairs of open and close quotes; nil is the default, empty none
	ClipRect                       *[4]css.Length // clip: rect(top, right, bottom, left), for absolute boxes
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
	BgGradient                     *Gradient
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
	lineZero                       bool    // line-height is 0
	sizeKW                         bool    // font-size comes from the keywords (medium at first)
	monoScaled                     bool    // font-size has the monospace adjustment
	lineFactor                     float64 // a unitless line-height, which is inherited as such
	TextAlign                      string
	TextAlignLast                  string     // "" for auto
	HideEmpty                      bool       // empty-cells: hide
	computedBorderW                [4]float64 // BorderWidth before a style of none makes it 0
	Deco                           int        // text-decoration-line of this box
	DecoAll                        int        // with those of its ancestors
	TextTransform                  string
	WhiteSpace                     string
	VAlign                         string
	VAlignLen                      css.Length
	TextIndent                     css.Length
	LetterSpacing, WordSpacing     float64
	ListType, ListPos, ListImage   string
	BorderCollapse                 bool
	BorderSpacing, BorderSpacingV  float64 // horizontal and vertical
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
	OutlineW                       float64
	OutlineStyle                   string // "" or none for no outline
	OutlineColor                   css.Color
	OutlineOffset                  float64
	outlineWSet, outlineColorSet   bool
	inlineOrigin                   bool   // inline-level before it was made a block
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
	c.sizeKW, c.monoScaled = s.sizeKW, s.monoScaled
	c.LineHeight, c.lineFactor, c.lineZero = s.LineHeight, s.lineFactor, s.lineZero
	c.TextAlign, c.TextTransform, c.WhiteSpace, c.TextIndent = s.TextAlign, s.TextTransform, s.WhiteSpace, s.TextIndent
	c.TextAlignLast, c.HideEmpty = s.TextAlignLast, s.HideEmpty
	c.LetterSpacing, c.WordSpacing = s.LetterSpacing, s.WordSpacing
	c.Quotes = s.Quotes
	c.Direction = s.Direction
	c.CaptionBottom = s.CaptionBottom
	c.ListType, c.ListPos, c.ListImage = s.ListType, s.ListPos, s.ListImage
	c.Visibility, c.BorderCollapse, c.BorderSpacing, c.Cursor = s.Visibility, s.BorderCollapse, s.BorderSpacing, s.Cursor
	c.BorderSpacingV = s.BorderSpacingV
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
		rootSize: 16 * scale, vw: vw, vh: vh, scale: scale, sizeKW: true,
	}
	return s.inherit()
}

func (s *Style) units() css.Units {
	return css.Units{Em: s.FontSize, Rem: s.rootSize, Ex: s.FontSize * s.exRatio(), Ch: s.FontSize * s.chRatio(), VW: s.vw, VH: s.vh, Scale: s.scale}
}

// chRatio is the width of "0" in em, guessed from the font family as the
// fonts are not known here: 1 for Ahem, 0.6 for a monospace font, else 0.5.
func (s *Style) chRatio() float64 {
	if len(s.FontFamily) == 0 {
		return 0.5
	}
	f := strings.ToLower(s.FontFamily[0])
	switch {
	case f == "ahem":
		return 1
	case f == "monospace" || strings.Contains(f, "mono") || strings.Contains(f, "courier") || f == "consolas":
		return 0.6
	}
	return 0.5
}

// exRatio is the x-height of the font in em. Fonts are not known while
// styles are computed: it is 0.5 except for Ahem, the test font, whose
// x-height is 0.8.
func (s *Style) exRatio() float64 {
	if len(s.FontFamily) > 0 && strings.EqualFold(s.FontFamily[0], "ahem") {
		return 0.8
	}
	return 0.5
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
	if s.lineZero {
		return 0
	}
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
			if ok && !l.Auto && (l.Pct == 0 && l.Px < 0 || l.Pct < 0 && l.Px <= 0) {
				ok = false // negative sizes are not valid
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
		var seenW, seenS, seenC bool // each may be given once
		for _, x := range css.Fields(lv) {
			if isBorderStyle(x) && !seenS {
				style, seenS = x, true
			} else if w, ok := borderWidthKeywords[x]; ok && !seenW {
				width, seenW = w*s.scale, true
			} else if l, ok := s.length(x); ok && !l.Auto && l.Pct == 0 && l.Px >= 0 && !seenW {
				width, seenW = l.Px, true
			} else if c, isCur, ok := css.ParseColor(x); ok && !seenC {
				color, cur, seenC = c, isCur, true
			} else {
				return
			}
		}
		for _, i := range which {
			s.BorderWidth[i], s.BorderStyle[i], s.BorderColor[i], s.borderCur[i] = width, style, color, cur
			s.borderWidthSet[i] = true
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
			s.BorderWidth[i], s.borderWidthSet[i] = w*s.scale, true
		} else if l, ok := s.length(lv); ok && !l.Auto && l.Pct == 0 && l.Px >= 0 {
			s.BorderWidth[i], s.borderWidthSet[i] = l.Px, true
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
		for _, g := range css.Groups(css.Fields(v)) {
			if len(g) != 1 {
				return // one image per layer
			}
		}
		s.BgImage, s.BgGradient = "", nil
		s.setBgImage(v, baseURL)
	case "background-repeat":
		switch lv {
		case "repeat", "repeat-x", "repeat-y", "no-repeat", "space", "round":
			s.BgRepeat = lv
		}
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
		if !validFamilies(v) {
			return
		}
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
		s.sizeKW, s.monoScaled = false, false
		if sz, ok := fontSizeKeywords[lv]; ok {
			s.FontSize = sz * s.scale
			s.sizeKW = true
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
			s.LineHeight, s.lineFactor, s.lineZero = 0, 0, false
		} else if n, ok := css.Number(lv); ok && n >= 0 {
			s.LineHeight, s.lineFactor, s.lineZero = 0, n, n == 0
		} else {
			u := s.units()
			u.PctIsEm = true
			if l, ok := css.ParseLength(lv, u); ok && !l.Auto && l.Px >= 0 {
				s.LineHeight, s.lineFactor, s.lineZero = l.Px, 0, l.Px == 0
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
	case "empty-cells":
		switch lv {
		case "show":
			s.HideEmpty = false
		case "hide":
			s.HideEmpty = true
		}
	case "text-align-last":
		switch lv {
		case "auto":
			s.TextAlignLast = ""
		case "left", "right", "center", "justify", "start", "end":
			s.TextAlignLast = lv
		}
	case "text-decoration", "text-decoration-line":
		d := 0
		for _, x := range css.Fields(lv) {
			switch x {
			case "underline":
				d |= decoUnderline
			case "overline":
				d |= decoOverline
			case "line-through":
				d |= decoLineThrough
			case "none", "blink":
			case "solid", "double", "dotted", "dashed", "wavy", "auto", "from-font":
				if prop != "text-decoration" {
					return
				}
			default:
				// A colour or thickness of the shorthand; anything else
				// makes it invalid.
				if _, _, ok := css.ParseColor(x); ok && prop == "text-decoration" {
					continue
				}
				if _, ok := s.length(x); ok && prop == "text-decoration" {
					continue
				}
				return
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
		} else if pc, ok := css.Percent(lv); ok && strings.HasSuffix(lv, "%") {
			s.LetterSpacing = pc * s.FontSize // of the font size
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
		// The shorthand sets what it does not name to the initial value.
		// Each part at most once; none is the type or the image, which
		// ever is not named, or both.
		typ, pos, img := "disc", "outside", ""
		hasType, hasImg, hasPos, nones := false, false, false, 0
		for _, x := range css.Fields(v) {
			lx := strings.ToLower(x)
			switch {
			case lx == "inside" || lx == "outside":
				if hasPos {
					return
				}
				pos, hasPos = lx, true
			case css.URL(x) != "":
				if hasImg {
					return
				}
				img, hasImg = resolveURL(baseURL, css.URL(x)), true
			case lx == "none":
				nones++
			default:
				if hasType {
					return
				}
				typ, hasType = lx, true
			}
		}
		switch {
		case nones > 2, nones == 2 && (hasType || hasImg), nones == 1 && hasType && hasImg:
			return
		case nones >= 1 && !hasType:
			typ = "none"
		}
		s.ListType, s.ListPos, s.ListImage = typ, pos, img
	case "border-collapse":
		s.BorderCollapse = lv == "collapse"
	case "border-spacing":
		f := strings.Fields(lv)
		if len(f) == 0 || len(f) > 2 {
			return
		}
		h, ok := s.px(f[0])
		if !ok || h < 0 {
			return
		}
		v := h
		if len(f) == 2 {
			if v, ok = s.px(f[1]); !ok || v < 0 {
				return
			}
		}
		s.BorderSpacing, s.BorderSpacingV = h, v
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
		if c, ok := parseContent(v); ok {
			s.Content = c
		}
	case "clip":
		if lv == "auto" {
			s.ClipRect = nil
			return
		}
		name, args, ok := css.Func(lv)
		if !ok || name != "rect" {
			return
		}
		f := css.Fields(strings.ReplaceAll(args, ",", " "))
		if len(f) != 4 {
			return
		}
		var r [4]css.Length
		for i, x := range f {
			l, ok := s.length(x)
			if !ok || l.Pct != 0 {
				return
			}
			r[i] = l
		}
		s.ClipRect = &r
	case "direction":
		if lv == "ltr" || lv == "rtl" {
			s.Direction = lv
		}
	case "unicode-bidi":
		switch lv {
		case "normal", "embed", "bidi-override", "isolate", "isolate-override", "plaintext":
			s.UnicodeBidi = lv
		}
	case "quotes":
		switch lv {
		case "none":
			s.Quotes = []string{}
			return
		case "auto", "initial":
			s.Quotes = nil
			return
		}
		var q []string
		for _, x := range css.Fields(v) {
			if len(x) < 2 || x[0] != '"' && x[0] != '\'' {
				return
			}
			q = append(q, css.Unquote(x))
		}
		if len(q) == 0 || len(q)%2 != 0 {
			return
		}
		s.Quotes = q
	case "table-layout":
		if lv == "auto" || lv == "fixed" {
			s.TableLayout = lv
		}
	case "caption-side":
		if lv == "top" || lv == "bottom" {
			s.CaptionBottom = lv == "bottom"
		}
	case "counter-reset", "counter-increment":
		ops, ok := parseCounterOps(v, prop == "counter-increment")
		if !ok {
			return
		}
		if prop == "counter-reset" {
			s.CounterReset = ops
		} else {
			s.CounterIncrement = ops
		}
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
	case "outline", "outline-width", "outline-style", "outline-color":
		// The shorthand sets what it does not name to the initial value.
		w, wset, sty, c, cset := s.OutlineW, s.outlineWSet, s.OutlineStyle, s.OutlineColor, s.outlineColorSet
		if prop == "outline" {
			w, wset, sty, c, cset = 0, false, "none", css.Color{}, false
		}
		var seenW, seenS, seenC bool
		for _, x := range css.Fields(lv) {
			switch {
			case (prop == "outline" || prop == "outline-style") && !seenS && (x == "auto" || isBorderStyle(x) && x != "hidden"):
				sty, seenS = x, true
			case (prop == "outline" || prop == "outline-width") && !seenW && borderWidthKeywords[x] > 0:
				w, wset, seenW = borderWidthKeywords[x]*s.scale, true, true
			case (prop == "outline" || prop == "outline-color") && !seenC && x == "invert":
				c, cset, seenC = css.Color{}, false, true
			default:
				if l, ok := s.length(x); ok && (prop == "outline" || prop == "outline-width") && !seenW && !l.Auto && l.Pct == 0 && l.Px >= 0 {
					w, wset, seenW = l.Px, true, true
				} else if col, isCur, ok := css.ParseColor(x); ok && (prop == "outline" || prop == "outline-color") && !seenC {
					c, cset, seenC = col, !isCur, true
				} else {
					return
				}
			}
		}
		s.OutlineW, s.outlineWSet, s.OutlineStyle, s.OutlineColor, s.outlineColorSet = w, wset, sty, c, cset
	case "outline-offset":
		if l, ok := s.length(lv); ok && !l.Auto && l.Pct == 0 {
			s.OutlineOffset = l.Px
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
				s.BgGradient = s.parseGradient(strings.ToLower(name), args)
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
	s.BgPos, s.BgFixed, s.BgSize = [2]css.Length{}, false, ""
	groups := css.Groups(css.Fields(v))
	// The colour is in the last layer; the image is taken from the first.
	s.setBgImage(v, baseURL)
	var pos, size []string
	for gi, g := range groups {
		afterSlash := false
		for _, x := range g {
			lx := strings.ToLower(x)
			if afterSlash {
				// The size follows the position after a slash.
				if _, ok := s.length(lx); ok || lx == "auto" {
					if gi == 0 && len(size) < 2 {
						size = append(size, lx)
					}
					continue
				}
				afterSlash = false
			}
			if lx == "/" {
				afterSlash = true
				continue
			}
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
	if len(size) > 0 {
		s.BgSize = strings.Join(size, " ")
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
	// The style, variant and weight come first, in any order; then the
	// size, an optional line height and the families. Nothing is set
	// unless all of it is valid.
	italic, smallCaps, weight, weightKW := false, false, 400, ""
	i := 0
	for ; i < len(f) && i < 3; i++ {
		x := strings.ToLower(f[i])
		switch x {
		case "normal":
			continue
		case "italic", "oblique":
			italic = true
			continue
		case "small-caps":
			smallCaps = true
			continue
		case "bold", "bolder", "lighter":
			weightKW = x
			continue
		}
		if n, err := strconv.Atoi(x); err == nil && n >= 1 && n <= 1000 {
			weight = n
			continue
		}
		break
	}
	if i >= len(f) {
		return
	}
	if !validFontSize(strings.ToLower(f[i])) {
		return
	}
	j := i + 1
	if j < len(f) && f[j] == "/" {
		if j+1 >= len(f) || strings.HasPrefix(f[j+1], "-") {
			return
		}
		j += 2
	}
	if j >= len(f) || !validFamilies(strings.Join(f[j:], " ")) {
		return
	}
	s.Italic, s.FontWeight, s.SmallCaps = italic, weight, smallCaps
	if weightKW != "" {
		s.set("font-weight", weightKW, parent, "")
	}
	s.LineHeight, s.lineFactor, s.lineZero = 0, 0, false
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

// parseContent parses the value of content; false if it is not valid.
func parseContent(v string) ([]string, bool) {
	v = strings.TrimSpace(v)
	switch strings.ToLower(v) {
	case "none", "normal":
		return nil, true
	}
	out := []string{}
	for _, x := range css.Fields(v) {
		lx := strings.ToLower(x)
		switch {
		case len(x) > 0 && (x[0] == '"' || x[0] == '\''):
			out = append(out, css.Unquote(x))
		case lx == "open-quote" || lx == "close-quote" || lx == "no-open-quote" || lx == "no-close-quote":
			out = append(out, "\x00quote:"+lx)
		case strings.HasPrefix(lx, "counter(") || strings.HasPrefix(lx, "counters("):
			name, args, _ := css.Func(x)
			var parts []string
			for _, g := range css.Groups(css.Fields(args)) {
				parts = append(parts, strings.Join(g, " "))
			}
			many := strings.EqualFold(name, "counters")
			if len(parts) == 0 || many && (len(parts) < 2 || len(parts) > 3) || !many && len(parts) > 2 || !isIdent(parts[0]) {
				return nil, false
			}
			if n := len(parts); n > 1 && !many || n > 2 {
				if !isIdent(parts[n-1]) {
					return nil, false
				}
			}
			style := "decimal"
			sep := ""
			if many {
				sep = css.Unquote(parts[1])
				parts = append(parts[:1], parts[2:]...)
			}
			if len(parts) > 1 {
				style = strings.ToLower(parts[1])
			}
			kind := "counter"
			if many {
				kind = "counters"
			}
			out = append(out, "\x00"+kind+":"+parts[0]+"\x00"+sep+"\x00"+style)
		case strings.HasPrefix(lx, "attr("):
			_, a, _ := css.Func(x) // the name is case sensitive in XML
			out = append(out, "\x00attr:"+strings.TrimSpace(a))
		case strings.HasPrefix(lx, "url("):
			out = append(out, "\x00url:"+css.URL(x))
		case lx == "/":
			return out, true // alt text follows
		case isIdent(x):
			return nil, false // no such keyword
		}
	}
	return out, true
}

// CounterOp is a counter that counter-reset sets or counter-increment
// adds to, with the value.
type CounterOp struct {
	Name string
	N    int
}

// parseCounterOps parses the value of counter-reset or counter-increment:
// none, or names each with an optional integer.
func parseCounterOps(v string, increment bool) ([]CounterOp, bool) {
	f := css.Fields(strings.TrimSpace(v))
	if len(f) == 1 && strings.EqualFold(f[0], "none") {
		return nil, true
	}
	var ops []CounterOp
	for i := 0; i < len(f); i++ {
		name := f[i]
		if !isIdent(name) {
			return nil, false
		}
		switch strings.ToLower(name) {
		case "none", "inherit", "initial", "unset", "default":
			return nil, false
		}
		op := CounterOp{Name: name}
		if increment {
			op.N = 1
		}
		if i+1 < len(f) {
			if n, err := strconv.Atoi(f[i+1]); err == nil {
				op.N = n
				i++
			}
		}
		ops = append(ops, op)
	}
	return ops, len(ops) > 0
}

// isIdent reports whether s is a CSS identifier.
func isIdent(s string) bool {
	if s == "" || s == "-" {
		return false
	}
	for i, r := range s {
		switch {
		case r == '-' || r == '_' || r >= 0x80 || r == '\\':
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
			if i == 0 || i == 1 && s[0] == '-' {
				return false
			}
		default:
			return false
		}
	}
	return true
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
	case "border":
		s.BorderWidth, s.BorderStyle, s.BorderColor, s.borderCur = p.BorderWidth, p.BorderStyle, p.BorderColor, p.borderCur
		s.borderWidthSet = [4]bool{true, true, true, true}
	case "border-width":
		// The computed value, also without a border style.
		s.BorderWidth, s.borderWidthSet = p.computedBorderW, [4]bool{true, true, true, true}
	case "border-style":
		s.BorderStyle = p.BorderStyle
	case "border-color":
		s.BorderColor, s.borderCur = p.BorderColor, p.borderCur
	case "border-top", "border-right", "border-bottom", "border-left":
		i := sideIndex(strings.TrimPrefix(prop, "border-"))
		s.BorderWidth[i], s.BorderStyle[i], s.BorderColor[i], s.borderCur[i] = p.BorderWidth[i], p.BorderStyle[i], p.BorderColor[i], p.borderCur[i]
		s.borderWidthSet[i] = true
	case "border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
		i := sideIndex(strings.Split(prop, "-")[1])
		s.BorderColor[i], s.borderCur[i] = p.BorderColor[i], p.borderCur[i]
	case "border-top-width", "border-right-width", "border-bottom-width", "border-left-width":
		i := sideIndex(strings.Split(prop, "-")[1])
		s.BorderWidth[i], s.borderWidthSet[i] = p.computedBorderW[i], true
	case "border-top-style", "border-right-style", "border-bottom-style", "border-left-style":
		i := sideIndex(strings.Split(prop, "-")[1])
		s.BorderStyle[i] = p.BorderStyle[i]
	case "color":
		s.Color = p.Color
	case "background-color":
		s.BgColor = p.BgColor
	case "background", "background-image":
		s.BgImage, s.BgGradient = p.BgImage, p.BgGradient
		if prop == "background" {
			s.BgColor = p.BgColor
			s.BgRepeat, s.BgPos, s.BgSize, s.BgFixed = p.BgRepeat, p.BgPos, p.BgSize, p.BgFixed
		}
	case "font":
		s.FontFamily, s.FontSize, s.FontWeight, s.Italic, s.LineHeight, s.lineFactor = p.FontFamily, p.FontSize, p.FontWeight, p.Italic, p.LineHeight, p.lineFactor
		s.sizeKW, s.monoScaled = p.sizeKW, p.monoScaled
		s.lineZero = p.lineZero
	case "font-family":
		s.FontFamily = p.FontFamily
	case "font-size":
		s.FontSize = p.FontSize
		s.sizeKW, s.monoScaled = p.sizeKW, p.monoScaled
	case "font-weight":
		s.FontWeight = p.FontWeight
	case "font-style":
		s.Italic = p.Italic
	case "line-height":
		s.LineHeight, s.lineFactor, s.lineZero = p.LineHeight, p.lineFactor, p.lineZero
	case "text-align":
		s.TextAlign = p.TextAlign
	case "text-align-last":
		s.TextAlignLast = p.TextAlignLast
	case "empty-cells":
		s.HideEmpty = p.HideEmpty
	case "outline":
		s.OutlineW, s.outlineWSet, s.OutlineStyle, s.OutlineColor, s.outlineColorSet = p.OutlineW, true, p.OutlineStyle, p.OutlineColor, true
	case "outline-width":
		s.OutlineW, s.outlineWSet = p.OutlineW, true
	case "outline-style":
		s.OutlineStyle = p.OutlineStyle
	case "outline-color":
		s.OutlineColor, s.outlineColorSet = p.OutlineColor, true
	case "outline-offset":
		s.OutlineOffset = p.OutlineOffset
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
	case "quotes":
		s.Quotes = p.Quotes
	case "direction":
		s.Direction = p.Direction
	case "unicode-bidi":
		s.UnicodeBidi = p.UnicodeBidi
	case "table-layout":
		s.TableLayout = p.TableLayout
	case "caption-side":
		s.CaptionBottom = p.CaptionBottom
	case "clip":
		s.ClipRect = p.ClipRect
	case "background-position":
		s.BgPos = p.BgPos
	case "background-repeat":
		s.BgRepeat = p.BgRepeat
	case "background-size":
		s.BgSize = p.BgSize
	case "background-attachment":
		s.BgFixed = p.BgFixed
	case "counter-reset":
		s.CounterReset = p.CounterReset
	case "counter-increment":
		s.CounterIncrement = p.CounterIncrement
	case "flex":
		s.Grow, s.Shrink, s.Basis = p.Grow, p.Shrink, p.Basis
	case "letter-spacing":
		s.LetterSpacing = p.LetterSpacing
	case "word-spacing":
		s.WordSpacing = p.WordSpacing
	case "border-collapse":
		s.BorderCollapse = p.BorderCollapse
	case "border-spacing":
		s.BorderSpacing, s.BorderSpacingV = p.BorderSpacing, p.BorderSpacingV
	case "opacity":
		s.Opacity = p.Opacity
	case "cursor":
		s.Cursor = p.Cursor
	}
}

var inheritedProps = map[string]bool{
	"color": true, "font": true, "font-family": true, "font-size": true, "font-weight": true,
	"font-style": true, "font-variant": true, "line-height": true, "text-align": true, "text-align-last": true, "empty-cells": true,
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
	// As in browsers, monospace text is 13/16 the size, but only while the
	// size comes from the keywords, not from a length.
	if want := s.sizeKW && len(s.FontFamily) == 1 && s.FontFamily[0] == "monospace"; want != s.monoScaled {
		if want {
			s.FontSize *= 13.0 / 16
		} else {
			s.FontSize *= 16.0 / 13
		}
		s.monoScaled = want
	}
	if !s.outlineWSet {
		s.OutlineW = 3 * s.scale // medium
	}
	if !s.outlineColorSet {
		s.OutlineColor = s.Color // currentColor, which browsers use for invert
	}
	for i := range 4 {
		if s.borderCur[i] {
			s.BorderColor[i] = s.Color
		}
		if !s.borderWidthSet[i] {
			s.BorderWidth[i] = 3 * s.scale // the initial value, medium
		}
		s.computedBorderW[i] = s.BorderWidth[i]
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
	s.inlineOrigin = s.Display == "inline" || s.Display == "inline-block" || s.Display == "inline-table" || s.Display == "inline-flex" || s.Display == "inline-grid"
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

// familyIdentRe matches a CSS identifier.
var familyIdentRe = regexp.MustCompile(`^(-?([_a-zA-Z\x{80}-\x{10FFFF}]|\\[^\n])|--)([-_a-zA-Z0-9\x{80}-\x{10FFFF}]|\\[^\n])*$`)

// validFamilies reports whether v is a list of font families: each a
// string or a sequence of identifiers, other than CSS-wide keywords.
func validFamilies(v string) bool {
	groups := css.Groups(css.Fields(v))
	if len(groups) == 0 {
		return false
	}
	for _, g := range groups {
		if len(g) == 0 {
			return false
		}
		if len(g) == 1 && len(g[0]) > 0 && (g[0][0] == '"' || g[0][0] == '\'') {
			continue
		}
		for _, w := range g {
			if !familyIdentRe.MatchString(w) {
				return false
			}
			switch strings.ToLower(w) {
			case "inherit", "initial", "unset", "default", "revert":
				if len(g) == 1 {
					return false
				}
			}
		}
	}
	return true
}

// Gradient is a linear gradient; others are drawn as linear ones.
type Gradient struct {
	Angle float64 // in degrees: 180 runs to the bottom, 90 to the right
	Stops []GradientStop
}

// GradientStop is a colour stop; a stop without a position has Pos.Auto.
type GradientStop struct {
	Color css.Color
	Pos   css.Length
}

// parseGradient parses the arguments of a gradient function; nil when
// they are not valid.
func (s *Style) parseGradient(name, args string) *Gradient {
	g := &Gradient{Angle: 180}
	parts := css.SplitTop(args, ',')
	if len(parts) > 0 && (strings.HasPrefix(name, "linear-gradient") || strings.HasPrefix(name, "-webkit-linear-gradient")) {
		first := strings.ToLower(strings.TrimSpace(parts[0]))
		if strings.HasPrefix(first, "to ") {
			var dx, dy float64
			for _, w := range strings.Fields(first[3:]) {
				switch w {
				case "top":
					dy = -1
				case "bottom":
					dy = 1
				case "left":
					dx = -1
				case "right":
					dx = 1
				}
			}
			g.Angle = math.Mod(math.Atan2(dx, -dy)*180/math.Pi+360, 360)
			parts = parts[1:]
		} else if a, ok := parseAngle(first); ok {
			g.Angle = a
			parts = parts[1:]
		}
	}
	for _, part := range parts {
		var c css.Color
		found := false
		var pos []css.Length
		for _, w := range css.Fields(part) {
			if cc, _, ok := css.ParseColor(w); ok && !found {
				c, found = cc, true
			} else if l, ok := s.length(w); ok {
				pos = append(pos, l)
			}
		}
		if !found {
			continue
		}
		if len(pos) == 0 {
			pos = []css.Length{css.Auto}
		}
		for _, l := range pos {
			g.Stops = append(g.Stops, GradientStop{c, l})
		}
	}
	if len(g.Stops) == 0 {
		return nil
	}
	return g
}

// parseAngle parses an angle in degrees, turns, radians or gradians.
func parseAngle(v string) (float64, bool) {
	for _, u := range []struct {
		unit string
		deg  float64
	}{{"deg", 1}, {"grad", 0.9}, {"rad", 180 / math.Pi}, {"turn", 360}} {
		if strings.HasSuffix(v, u.unit) {
			n, err := strconv.ParseFloat(strings.TrimSuffix(v, u.unit), 64)
			if err != nil {
				return 0, false
			}
			return math.Mod(n*u.deg+360*100, 360), true
		}
	}
	return 0, false
}

// validFontSize reports whether v is a value of font-size.
func validFontSize(v string) bool {
	switch v {
	case "xx-small", "x-small", "small", "medium", "large", "x-large", "xx-large", "xxx-large", "larger", "smaller":
		return true
	}
	l, ok := css.ParseLength(v, css.Units{})
	return ok && !l.Auto && l.Px >= 0 && l.Pct >= 0
}
