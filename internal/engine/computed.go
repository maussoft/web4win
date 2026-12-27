package engine

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
)

// This file gives scripts the computed style of an element, as
// getComputedStyle: the values of the cascade, serialized as browsers do.

// ComputedStyle is the computed style of an element or a pseudo-element.
type ComputedStyle struct {
	st     *Style
	pseudo string
}

// ComputedStyle returns the computed style of element n, or of its
// pseudo-element when pseudo is before, after, marker, first-letter,
// first-line or placeholder (with or without colons). It is nil when n is
// not an element in the document, or the pseudo-element is unknown.
// The styles are computed for the viewport of the last Render.
func (d *Document) ComputedStyle(n *html.Node, pseudo string) *ComputedStyle {
	if n == nil || n.Type != html.ElementNode {
		return nil
	}
	ns := d.computedNode(n)
	if ns == nil {
		return nil
	}
	pseudo = strings.ToLower(strings.TrimLeft(pseudo, ":"))
	if pseudo == "" {
		return &ComputedStyle{ns.st, ""}
	}
	var have *Style
	switch pseudo {
	case "before":
		have = ns.before
	case "after":
		have = ns.after
	case "marker":
		have = ns.marker
	case "first-letter":
		have = ns.firstLetter
	case "first-line":
		have = ns.firstLine
	case "placeholder":
		have = ns.placeholder
	default:
		// Another pseudo-element, by the name its selectors have.
		name, arg, fn := strings.Cut(pseudo, "(")
		if fn {
			arg = css.Unescape(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(arg), ")")))
			switch name {
			case "highlight", "view-transition-group", "view-transition-image-pair", "view-transition-old", "view-transition-new":
				if arg == "" || !css.IsIdent(arg) {
					return nil
				}
			case "picker":
				if arg != "select" {
					return nil
				}
			default:
				return nil
			}
		} else if !pseudoElements[name] || strings.HasPrefix(name, "-") {
			return nil
		}
		pseudo = name
	}
	if have != nil {
		return &ComputedStyle{have, pseudo}
	}
	// The cascade made no style for it, as it is not shown: make one.
	ds := declsFor(d.index.match(n, nil), nil, nil, pseudo, d.baseURL)
	ps := d.animatedStyle(ds, ns.st, &elemCtx{n: n, xml: d.xml}, d.index)
	ps.finish(ns.st)
	return &ComputedStyle{ps, pseudo}
}

// computedNode returns the styles of element n, computing them first
// when the tree changed since, or for an element that the cascade passes
// over as it is in one that is not displayed.
func (d *Document) computedNode(n *html.Node) *nodeStyle {
	if d.styles == nil || d.index == nil {
		k := d.styleKey
		if k[0] <= 0 || k[1] <= 0 || k[2] <= 0 {
			k = [3]float64{1024, 768, 1}
		}
		d.cascade(d.fonts, k[0], k[1], k[2])
		if d.fonts == nil {
			// Not for Render, which measures with its fonts.
			d.styleKey = [3]float64{}
		}
	}
	if ns := d.styles[n]; ns != nil {
		return ns
	}
	var chain []*html.Node
	a := n
	for ; a != nil && a.Type == html.ElementNode && d.styles[a] == nil; a = a.Parent {
		chain = append(chain, a)
	}
	var parent *Style
	switch {
	case a == nil || a.Type != html.ElementNode && a != d.Root:
		return nil // not in the document
	case a == d.Root:
		k := d.styleKey
		if k[0] <= 0 || k[1] <= 0 || k[2] <= 0 {
			k = [3]float64{1024, 768, 1}
		}
		parent = rootStyle(k[0], k[1], k[2])
		parent.fonts = newStyleFonts(d.fonts, d)
	default:
		parent = d.styles[a].st
	}
	cx := &cascader{d: d, alone: true}
	for i := len(chain) - 1; i >= 0; i-- {
		c := chain[i]
		legend := false
		cx.anc = ancestorFilter{}
		cx.anc.at(c)
		cx.element(c, parent, c.Parent == d.Root, &legend)
		parent = d.styles[c].st
	}
	return d.styles[n]
}

// computedNames are the properties that ComputedStyle serializes, in the
// order of their names.
var computedNames []string

// ComputedNames returns the names of the properties that Value knows, in
// alphabetical order.
func ComputedNames() []string { return computedNames }

// Value returns the computed value of a property, or "" for one it does
// not know. Custom properties are as given.
func (c *ComputedStyle) Value(prop string) string {
	prop = strings.TrimSpace(prop)
	if strings.HasPrefix(prop, "--") {
		return strings.TrimSpace(c.st.Vars[prop])
	}
	prop = strings.ToLower(prop)
	if f := computedProps[prop]; f != nil {
		v := f(c.st)
		if prop == "content" && v == "normal" && (c.pseudo == "before" || c.pseudo == "after") {
			return "none" // normal computes to none on them
		}
		return v
	}
	return ""
}

// ContainsFixed tells that the element is the containing block of the
// positioned boxes in it, fixed ones too, by a style other than position:
// a transform, a filter or containment.
func (c *ComputedStyle) ContainsFixed() bool { return c.st.containsFixed() }

// Zoom returns the zoom of the element, its own factor.
func (c *ComputedStyle) Zoom() float64 { return c.st.Zoom }

// Vars returns the names of the custom properties of the style, sorted.
func (c *ComputedStyle) Vars() []string {
	var out []string
	for k := range c.st.Vars {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// cssPx serializes a length in device pixels as CSS pixels.
func (s *Style) cssPx(v float64) string {
	sc := s.scale
	if sc <= 0 {
		sc = 1
	}
	return cssNumber(v/sc) + "px"
}

// cssNumber serializes a number as browsers do: at most six decimals.
func cssNumber(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	v = math.Round(v*1e6) / 1e6
	if v == 0 {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// length serializes a computed length; auto is given as auto.
func (s *Style) lengthValue(l css.Length, auto string) string {
	switch {
	case l.Kw == css.KwMinContent:
		return "min-content"
	case l.Kw == css.KwMaxContent:
		return "max-content"
	case l.Kw == css.KwFitContent:
		return "fit-content"
	case l.Auto:
		return auto
	case l.Pct != 0 && l.Px != 0:
		return "calc(" + cssNumber(l.Pct) + "% + " + s.cssPx(l.Px) + ")"
	case l.Pct != 0:
		return cssNumber(l.Pct) + "%"
	}
	return s.cssPx(l.Px)
}

// colorValue serializes a colour as rgb() or rgba().
func colorValue(c css.Color) string {
	rgb := strconv.Itoa(int(c.R)) + ", " + strconv.Itoa(int(c.G)) + ", " + strconv.Itoa(int(c.B))
	if c.A == 255 {
		return "rgb(" + rgb + ")"
	}
	// The shortest alpha that comes back to the same byte.
	a := float64(c.A) / 255
	alpha := strconv.FormatFloat(a, 'f', 3, 64)
	if r := math.Round(a*100) / 100; uint8(math.Round(r*255)) == c.A {
		alpha = strconv.FormatFloat(r, 'f', -1, 64)
	}
	alpha = strings.TrimRight(strings.TrimRight(alpha, "0"), ".")
	if alpha == "" {
		alpha = "0"
	}
	return "rgba(" + rgb + ", " + alpha + ")"
}

// curColor is the colour of a property that may be currentcolor.
func (s *Style) curColor(cur string, c css.Color) string {
	if strings.EqualFold(cur, "currentcolor") {
		return colorValue(s.Color)
	}
	return colorValue(c)
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func shadowValue(s *Style, list []Shadow) string {
	if len(list) == 0 {
		return "none"
	}
	var parts []string
	for _, sh := range list {
		c := sh.Color
		if sh.Cur {
			c = s.Color
		}
		p := colorValue(c) + " " + s.cssPx(sh.X) + " " + s.cssPx(sh.Y) + " " + s.cssPx(sh.Blur)
		if sh.Spread != 0 {
			p += " " + s.cssPx(sh.Spread)
		}
		if sh.Inset {
			p += " inset"
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, ", ")
}

func familyValue(fams []string) string {
	out := make([]string, len(fams))
	for i, f := range fams {
		switch strings.ToLower(f) {
		case "serif", "sans-serif", "monospace", "cursive", "fantasy", "system-ui", "ui-serif", "ui-sans-serif", "ui-monospace", "ui-rounded", "math", "emoji", "fangsong":
			out[i] = f
		default:
			if len(f) > 1 && f[0] == '"' && f[len(f)-1] == '"' && genericFamilies[strings.ToLower(f[1:len(f)-1])] {
				// A quoted generic name, which keeps its quotes.
				out[i] = f
				break
			}
			// A name of identifiers that are not keywords is written
			// without quotes.
			plain := f != ""
			words := strings.Split(f, " ")
			for _, w := range words {
				if !css.IsIdent(w) || len(words) == 1 && (genericFamilies[strings.ToLower(w)] || cssWideKeyword(strings.ToLower(w)) || strings.EqualFold(w, "default")) {
					plain = false
				}
			}
			if plain {
				out[i] = f
			} else {
				out[i] = css.SerializeString(f)
			}
		}
	}
	return strings.Join(out, ", ")
}

func whiteSpaceValue(s *Style) string {
	switch {
	case s.WSTrim != 0:
	case s.WSCollapse == "" && !s.NoWrap:
		return "normal"
	case s.WSCollapse == "" && s.NoWrap:
		return "nowrap"
	case s.WSCollapse == "preserve" && s.NoWrap:
		return "pre"
	case s.WSCollapse == "preserve" && !s.NoWrap:
		return "pre-wrap"
	case s.WSCollapse == "preserve-breaks" && !s.NoWrap:
		return "pre-line"
	case s.WSCollapse == "break-spaces" && !s.NoWrap:
		return "break-spaces"
	}
	return orDefault(s.WSCollapse, "collapse") + " " + map[bool]string{true: "nowrap", false: "wrap"}[s.NoWrap]
}

func decoLineValue(d int) string {
	var parts []string
	if d&decoUnderline != 0 {
		parts = append(parts, "underline")
	}
	if d&decoOverline != 0 {
		parts = append(parts, "overline")
	}
	if d&decoLineThrough != 0 {
		parts = append(parts, "line-through")
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, " ")
}

func overflowAxis(v string) string { return orDefault(v, "visible") }

func contentValue(s *Style) string {
	if s.Content == nil {
		if s.ContentNone {
			return "none"
		}
		return "normal"
	}
	var parts []string
	for _, c := range s.Content {
		if q, ok := strings.CutPrefix(c, "\x00quote:"); ok {
			parts = append(parts, q)
			continue
		}
		if strings.HasPrefix(c, "\x00") {
			continue // counters and the like, which are not kept as written
		}
		parts = append(parts, strconv.Quote(c))
	}
	if len(parts) == 0 {
		return `""`
	}
	return strings.Join(parts, " ")
}

func bgImageValue(s *Style) string {
	if len(s.Bg.Images) == 0 {
		return "none"
	}
	var parts []string
	for _, im := range s.Bg.Images {
		switch {
		case im.URL != "":
			parts = append(parts, `url("`+im.URL+`")`)
		case im.Gradient != nil:
			parts = append(parts, "linear-gradient(transparent, transparent)")
		default:
			parts = append(parts, "none")
		}
	}
	return strings.Join(parts, ", ")
}

// computedProps serialize the properties of a style.
var computedProps = map[string]func(s *Style) string{
	"display": func(s *Style) string {
		d := orDefault(s.Display, "inline")
		if s.ListItem && d == "block" {
			return "list-item"
		}
		return d
	},
	"position": func(s *Style) string {
		if s.Sticky {
			return "sticky"
		}
		if s.fixedIn {
			return "fixed"
		}
		return orDefault(s.Position, "static")
	},
	"float":      func(s *Style) string { return orDefault(s.Float, "none") },
	"clear":      func(s *Style) string { return orDefault(s.Clear, "none") },
	"top":        func(s *Style) string { return s.lengthValue(s.Top, "auto") },
	"right":      func(s *Style) string { return s.lengthValue(s.Right, "auto") },
	"bottom":     func(s *Style) string { return s.lengthValue(s.Bottom, "auto") },
	"left":       func(s *Style) string { return s.lengthValue(s.Left, "auto") },
	"width":      func(s *Style) string { return s.lengthValue(s.Width, "auto") },
	"height":     func(s *Style) string { return s.lengthValue(s.Height, "auto") },
	"min-width":  func(s *Style) string { return s.lengthValue(s.MinWidth, "auto") },
	"min-height": func(s *Style) string { return s.lengthValue(s.MinHeight, "auto") },
	"max-width":  func(s *Style) string { return s.lengthValue(s.MaxWidth, "none") },
	"max-height": func(s *Style) string { return s.lengthValue(s.MaxHeight, "none") },
	"box-sizing": func(s *Style) string { return orDefault(s.BoxSizing, "content-box") },
	"overflow": func(s *Style) string {
		x, y := overflowAxis(s.OvClip.X), overflowAxis(s.OvClip.Y)
		if s.OvClip.X == "" && s.OvClip.Y == "" {
			x, y = overflowAxis(s.Overflow), overflowAxis(s.Overflow)
		}
		if x == y {
			return x
		}
		return x + " " + y
	},
	"overflow-x": func(s *Style) string {
		if s.OvClip.X == "" && s.OvClip.Y == "" {
			return overflowAxis(s.Overflow)
		}
		return overflowAxis(s.OvClip.X)
	},
	"overflow-y": func(s *Style) string {
		if s.OvClip.X == "" && s.OvClip.Y == "" {
			return overflowAxis(s.Overflow)
		}
		return overflowAxis(s.OvClip.Y)
	},
	"visibility": func(s *Style) string { return orDefault(s.Visibility, "visible") },
	"z-index": func(s *Style) string {
		if s.ZAuto {
			return "auto"
		}
		return strconv.Itoa(s.ZIndex)
	},
	"opacity":          func(s *Style) string { return cssNumber(s.Opacity) },
	"color":            func(s *Style) string { return colorValue(s.Color) },
	"background-color": func(s *Style) string { return s.curColor(s.bgCur, s.BgColor) },
	"background-image": bgImageValue,
	"font-family":      func(s *Style) string { return familyValue(s.FontFamily) },
	"font-size":        func(s *Style) string { return s.cssPx(s.FontSize) },
	"font-weight":      func(s *Style) string { return strconv.Itoa(s.FontWeight) },
	"font-style": func(s *Style) string {
		if s.Italic {
			return "italic"
		}
		return "normal"
	},
	"font-variant": func(s *Style) string {
		if s.SmallCaps {
			return "small-caps"
		}
		return "normal"
	},
	"line-height": func(s *Style) string {
		if s.lineZero {
			return "0px"
		}
		if s.LineHeight == 0 {
			return "normal"
		}
		return s.cssPx(s.LineHeight)
	},
	"text-align":     func(s *Style) string { return orDefault(s.TextAlign, "start") },
	"text-transform": func(s *Style) string { return orDefault(s.TextTransform, "none") },
	"text-indent":    func(s *Style) string { return s.lengthValue(s.TextIndent, "0px") },
	"text-overflow":  func(s *Style) string { return orDefault(s.TextOverflow, "clip") },
	"text-decoration-line": func(s *Style) string {
		return decoLineValue(s.Deco)
	},
	"text-decoration": func(s *Style) string {
		line := decoLineValue(s.Deco)
		c := colorValue(s.Color)
		if !s.decoColorCur {
			c = colorValue(s.DecoColor)
		}
		return line + " " + orDefault(s.DecoStyle, "solid") + " " + c
	},
	"text-shadow":          func(s *Style) string { return shadowValue(s, s.TextShadow) },
	"box-shadow":           func(s *Style) string { return shadowValue(s, s.Shadows) },
	"white-space":          whiteSpaceValue,
	"white-space-collapse": func(s *Style) string { return orDefault(s.WSCollapse, "collapse") },
	"text-wrap-mode": func(s *Style) string {
		if s.NoWrap {
			return "nowrap"
		}
		return "wrap"
	},
	"letter-spacing": func(s *Style) string {
		if s.LetterSpacing == 0 {
			return "normal"
		}
		return s.cssPx(s.LetterSpacing)
	},
	"word-spacing": func(s *Style) string { return s.cssPx(s.WordSpacing) },
	"vertical-align": func(s *Style) string {
		if s.VAlign == "" || s.VAlign == "length" {
			return s.lengthValue(s.VAlignLen, "baseline")
		}
		return s.VAlign
	},
	"list-style-type":     func(s *Style) string { return orDefault(s.ListType, "disc") },
	"list-style-position": func(s *Style) string { return orDefault(s.ListPos, "outside") },
	"list-style-image": func(s *Style) string {
		if s.ListImage == "" {
			return "none"
		}
		return `url("` + s.ListImage + `")`
	},
	"border-collapse": func(s *Style) string {
		if s.BorderCollapse {
			return "collapse"
		}
		return "separate"
	},
	"border-spacing": func(s *Style) string {
		if s.BorderSpacing == s.BorderSpacingV {
			return s.cssPx(s.BorderSpacing)
		}
		return s.cssPx(s.BorderSpacing) + " " + s.cssPx(s.BorderSpacingV)
	},
	"table-layout": func(s *Style) string { return orDefault(s.TableLayout, "auto") },
	"caption-side": func(s *Style) string {
		if s.CaptionBottom {
			return "bottom"
		}
		return "top"
	},
	"empty-cells": func(s *Style) string {
		if s.HideEmpty {
			return "hide"
		}
		return "show"
	},
	"direction":       func(s *Style) string { return orDefault(s.Direction, "ltr") },
	"unicode-bidi":    func(s *Style) string { return orDefault(s.UnicodeBidi, "normal") },
	"writing-mode":    func(s *Style) string { return orDefault(s.WritingMode, "horizontal-tb") },
	"word-break":      func(s *Style) string { return orDefault(s.WordBreak, "normal") },
	"overflow-wrap":   func(s *Style) string { return orDefault(s.OverflowWrap, "normal") },
	"word-wrap":       func(s *Style) string { return orDefault(s.OverflowWrap, "normal") },
	"hyphens":         func(s *Style) string { return orDefault(s.Hyphens, "manual") },
	"cursor":          func(s *Style) string { return orDefault(s.Cursor, "auto") },
	"content":         contentValue,
	"flex-direction":  func(s *Style) string { return orDefault(s.FlexDir, "row") },
	"flex-wrap":       func(s *Style) string { return orDefault(s.FlexWrap, "nowrap") },
	"justify-content": func(s *Style) string { return orDefault(s.Justify, "normal") },
	"align-items":     func(s *Style) string { return orDefault(s.AlignItems, "normal") },
	"align-self":      func(s *Style) string { return orDefault(s.AlignSelf, "auto") },
	"align-content":   func(s *Style) string { return orDefault(s.AlignContent, "normal") },
	"flex-grow":       func(s *Style) string { return cssNumber(s.Grow) },
	"flex-shrink":     func(s *Style) string { return cssNumber(s.Shrink) },
	"flex-basis":      func(s *Style) string { return s.lengthValue(s.Basis, "auto") },
	"order":           func(s *Style) string { return strconv.Itoa(s.Order) },
	"row-gap": func(s *Style) string {
		if !s.rowGapSet {
			return "normal"
		}
		return s.lengthValue(s.RowGap, "normal")
	},
	"column-gap": func(s *Style) string {
		if !s.colGapSet {
			return "normal"
		}
		return s.lengthValue(s.ColGap, "normal")
	},
	"object-fit": func(s *Style) string { return orDefault(s.ObjectFit, "fill") },
	"transform": func(s *Style) string {
		if s.Transforms[0] == "" {
			return "none"
		}
		return s.Transforms[0]
	},
	"outline-style": func(s *Style) string { return orDefault(s.OutlineStyle, "none") },
	"outline-width": func(s *Style) string {
		if s.OutlineStyle == "" || s.OutlineStyle == "none" {
			return "0px"
		}
		return s.cssPx(s.OutlineW)
	},
	"outline-color":  func(s *Style) string { return s.curColor(s.outlineCur, s.OutlineColor) },
	"outline-offset": func(s *Style) string { return s.cssPx(s.OutlineOffset) },
	"accent-color": func(s *Style) string {
		if !s.accentSet {
			return "auto"
		}
		return s.curColor(s.accentCur, s.Accent)
	},
	"pointer-events": func(s *Style) string {
		switch s.PointerEvents {
		case "visiblepainted":
			return "visiblePainted"
		case "visiblefill":
			return "visibleFill"
		case "visiblestroke":
			return "visibleStroke"
		}
		return orDefault(s.PointerEvents, "auto")
	},
	"scroll-behavior": func(s *Style) string {
		if s.ScrollSmooth {
			return "smooth"
		}
		return "auto"
	},
	"scroll-margin-top":     func(s *Style) string { return s.cssPx(s.ScrollMargin[0]) },
	"scroll-margin-right":   func(s *Style) string { return s.cssPx(s.ScrollMargin[1]) },
	"scroll-margin-bottom":  func(s *Style) string { return s.cssPx(s.ScrollMargin[2]) },
	"scroll-margin-left":    func(s *Style) string { return s.cssPx(s.ScrollMargin[3]) },
	"scroll-padding-top":    func(s *Style) string { return s.lengthValue(s.ScrollPadding[0], "auto") },
	"scroll-padding-right":  func(s *Style) string { return s.lengthValue(s.ScrollPadding[1], "auto") },
	"scroll-padding-bottom": func(s *Style) string { return s.lengthValue(s.ScrollPadding[2], "auto") },
	"scroll-padding-left":   func(s *Style) string { return s.lengthValue(s.ScrollPadding[3], "auto") },
	"content-visibility": func(s *Style) string {
		switch {
		case s.cvHidden:
			return "hidden"
		case s.cvAuto:
			return "auto"
		}
		return "visible"
	},
	"user-select": func(s *Style) string { return "auto" },
	"aspect-ratio": func(s *Style) string {
		if s.AspectRatio == 0 {
			return "auto"
		}
		r := cssNumber(s.AspectRatio) + " / 1"
		if s.AspectAuto {
			return "auto " + r
		}
		return r
	},
}

func init() {
	for i, side := range sideNames {
		computedProps["margin-"+side] = func(s *Style) string { return s.lengthValue(s.Margin[i], "auto") }
		computedProps["padding-"+side] = func(s *Style) string { return s.lengthValue(s.Padding[i], "0px") }
		computedProps["border-"+side+"-width"] = func(s *Style) string { return s.cssPx(s.BorderWidth[i]) }
		computedProps["border-"+side+"-style"] = func(s *Style) string { return orDefault(s.BorderStyle[i], "none") }
		computedProps["border-"+side+"-color"] = func(s *Style) string { return s.curColor(s.borderCur[i], s.BorderColor[i]) }
	}
	// The shorthands of the four sides.
	four := func(name, prefix, suffix string) {
		computedProps[name] = func(s *Style) string {
			var v [4]string
			for i, side := range sideNames {
				v[i] = computedProps[prefix+side+suffix](s)
			}
			switch {
			case v[1] != v[3]:
				return strings.Join(v[:], " ")
			case v[0] != v[2]:
				return v[0] + " " + v[1] + " " + v[2]
			case v[0] != v[1]:
				return v[0] + " " + v[1]
			}
			return v[0]
		}
	}
	four("margin", "margin-", "")
	four("padding", "padding-", "")
	for _, sub := range []string{"width", "style", "color"} {
		four("border-"+sub, "border-", "-"+sub)
	}
	computedProps["border"] = func(s *Style) string {
		w, st, c := computedProps["border-width"](s), computedProps["border-style"](s), computedProps["border-color"](s)
		if strings.Contains(w+st, " ") || strings.Contains(c, ") ") {
			return "" // the sides differ
		}
		return w + " " + st + " " + c
	}
	for k := range computedProps {
		computedNames = append(computedNames, k)
	}
	slices.Sort(computedNames)
}
