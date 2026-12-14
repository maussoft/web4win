package engine

import (
	"maps"
	"slices"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// The properties of SVG that the style code does not keep: an SVG image
// is drawn from its own attributes and style sheet. @supports takes them
// all the same, with the values that SVG 2 and CSS Fill and Stroke give
// them, so that a page does not pick a fallback for them.

// svgProps holds the check of the values of each SVG property, which gets
// the value in lower case.
var svgProps = map[string]func(v string) bool{
	"fill":                        svgPaint,
	"stroke":                      svgPaint,
	"fill-opacity":                svgAlpha,
	"stroke-opacity":              svgAlpha,
	"stop-opacity":                svgAlpha,
	"flood-opacity":               svgAlpha,
	"stop-color":                  svgColor,
	"flood-color":                 svgColor,
	"lighting-color":              svgColor,
	"fill-rule":                   svgKeyword("nonzero", "evenodd"),
	"clip-rule":                   svgKeyword("nonzero", "evenodd"),
	"stroke-width":                svgLengthOrNumber(false),
	"stroke-dashoffset":           svgLengthOrNumber(true),
	"stroke-dasharray":            svgDashArray,
	"stroke-linecap":              svgKeyword("butt", "round", "square"),
	"stroke-linejoin":             svgKeyword("miter", "miter-clip", "round", "bevel", "arcs"),
	"stroke-miterlimit":           svgNumber,
	"marker":                      svgMarker,
	"marker-start":                svgMarker,
	"marker-mid":                  svgMarker,
	"marker-end":                  svgMarker,
	"shape-rendering":             svgKeyword("auto", "optimizespeed", "crispedges", "geometricprecision"),
	"text-rendering":              svgKeyword("auto", "optimizespeed", "optimizelegibility", "geometricprecision"),
	"color-rendering":             svgKeyword("auto", "optimizespeed", "optimizequality"),
	"color-interpolation":         svgKeyword("auto", "srgb", "linearrgb"),
	"color-interpolation-filters": svgKeyword("auto", "srgb", "linearrgb"),
	"text-anchor":                 svgKeyword("start", "middle", "end"),
	"dominant-baseline": svgKeyword("auto", "text-bottom", "alphabetic", "ideographic", "middle", "central",
		"mathematical", "hanging", "text-top"),
	"alignment-baseline": svgKeyword("baseline", "text-bottom", "alphabetic", "ideographic", "middle", "central",
		"mathematical", "text-top"),
	"baseline-shift": func(v string) bool {
		return svgKeyword("sub", "super", "top", "center", "bottom")(v) || svgLength(v, true)
	},
	"vector-effect":      svgKeyword("none", "non-scaling-stroke", "non-scaling-size", "non-rotation", "fixed-position"),
	"paint-order":        svgPaintOrder,
	"mask-type":          svgKeyword("luminance", "alpha"),
	"buffered-rendering": svgKeyword("auto", "dynamic", "static"),
	"cx":                 func(v string) bool { return svgLength(v, true) },
	"cy":                 func(v string) bool { return svgLength(v, true) },
	"x":                  func(v string) bool { return svgLength(v, true) },
	"y":                  func(v string) bool { return svgLength(v, true) },
	"r":                  func(v string) bool { return svgLength(v, false) },
	"rx":                 func(v string) bool { return v == "auto" || svgLength(v, false) },
	"ry":                 func(v string) bool { return v == "auto" || svgLength(v, false) },
	"d": func(v string) bool {
		if v == "none" {
			return true
		}
		name, args, ok := css.Func(v)
		args = strings.TrimSpace(args)
		return ok && name == "path" && len(args) >= 2 && (args[0] == '"' || args[0] == '\'') && args[len(args)-1] == args[0]
	},
}

// svgInheritedProps are those that an inline <svg> inherits from the
// elements around it, see Style.svg. The other inherited ones are rarely
// set outside of SVG.
var svgInheritedProps = map[string]bool{
	"fill": true, "fill-opacity": true, "fill-rule": true, "stroke": true, "stroke-opacity": true, "stroke-width": true,
	"stroke-dasharray": true, "stroke-dashoffset": true, "stroke-linecap": true, "stroke-linejoin": true,
	"stroke-miterlimit": true,
}

// setSVG keeps the value v of the inherited property prop of SVG.
func (s *Style) setSVG(prop, v string) {
	if check := svgProps[prop]; check != nil && !check(strings.ToLower(v)) {
		return
	}
	if strings.HasPrefix(prop, "stroke-") && strings.ContainsAny(v, "mxhcr(") {
		// Lengths are inherited as computed, in user units.
		f := css.Fields(v)
		for i, x := range f {
			if l, ok := s.length(x); ok && !l.Auto && !l.IsPct() && s.scale > 0 {
				f[i] = numStr(l.Px / s.scale)
			}
		}
		v = strings.Join(f, " ")
	}
	m := make(map[string]string, len(s.svg)+1)
	maps.Copy(m, s.svg)
	m[prop] = v
	s.svg = m
}

func svgKeyword(kws ...string) func(string) bool {
	return func(v string) bool { return slices.Contains(kws, v) }
}

func svgColor(v string) bool {
	_, _, ok := css.ParseColor(v)
	return ok
}

// svgPaint checks a <paint>: none, a color, context-fill or
// context-stroke, or a url with an optional fallback of none or a color.
func svgPaint(v string) bool {
	switch v {
	case "none", "context-fill", "context-stroke":
		return true
	}
	if svgColor(v) {
		return true
	}
	f := css.Fields(v)
	if len(f) == 0 || len(f) > 2 || css.URL(f[0]) == "" {
		return false
	}
	return len(f) == 1 || f[1] == "none" || svgColor(f[1])
}

func svgMarker(v string) bool {
	return v == "none" || len(css.Fields(v)) == 1 && css.URL(v) != ""
}

// svgNumber checks a non-negative number.
func svgNumber(v string) bool {
	d, ok := css.EvalMath(v, nil)
	return ok && d.Unit == "" && (d.V >= 0 || strings.Contains(v, "("))
}

// svgAlpha checks a number or a percentage.
func svgAlpha(v string) bool {
	d, ok := css.EvalMath(v, nil)
	return ok && (d.Unit == "" || d.Unit == "%")
}

// svgLength checks a length or a percentage, with neg also a negative
// one.
func svgLength(v string, neg bool) bool {
	l, ok := css.ParseLength(v, css.Units{Em: 16, Rem: 16, Ex: 8})
	if !ok || l.Auto || l.Kw != 0 || strings.ContainsAny(v, "!") {
		return false
	}
	if d, ok := css.EvalMath(v, nil); ok && d.Unit == "" && d.V != 0 {
		return false // a number other than 0
	}
	return neg || strings.Contains(v, "(") || l.Px >= 0 && l.Pct >= 0
}

func svgLengthOrNumber(neg bool) func(string) bool {
	return func(v string) bool {
		if d, ok := css.EvalMath(v, nil); ok && d.Unit == "" {
			return neg || d.V >= 0 || strings.Contains(v, "(")
		}
		return svgLength(v, neg)
	}
}

// svgDashArray checks none or a list of non-negative lengths,
// percentages and numbers, separated by commas or white space.
func svgDashArray(v string) bool {
	if v == "none" {
		return true
	}
	f := css.Fields(v)
	n := 0
	for i, x := range f {
		if x == "," {
			if i == 0 || i == len(f)-1 || f[i-1] == "," {
				return false
			}
			continue
		}
		if !svgLengthOrNumber(false)(x) {
			return false
		}
		n++
	}
	return n > 0
}

// svgPaintOrder checks normal or fill, stroke and markers, each at most
// once.
func svgPaintOrder(v string) bool {
	if v == "normal" {
		return true
	}
	f := css.Fields(v)
	seen := map[string]bool{}
	for _, x := range f {
		if x != "fill" && x != "stroke" && x != "markers" || seen[x] {
			return false
		}
		seen[x] = true
	}
	return len(f) > 0 && len(f) <= 3
}
