package engine

import (
	"slices"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// The checks of values of properties whose setter keeps the value as it
// is, so that an invalid one leaves the style as it was, as with the
// others. @supports depends on that too, see supports.go.

// validFontStyle tells whether lv is a value of font-style.
func validFontStyle(lv string) bool {
	switch lv {
	case "normal", "italic", "oblique":
		return true
	}
	f := strings.Fields(lv)
	if len(f) < 2 || f[0] != "oblique" {
		return false
	}
	d, ok := css.EvalMath(strings.Join(f[1:], " "), nil)
	return ok && d.Unit == "deg" && d.V >= -90 && d.V <= 90
}

// validTextTransform tells whether lv is a value of text-transform.
func validTextTransform(lv string) bool {
	if lv == "none" || lv == "math-auto" {
		return true
	}
	var caseSet, width, kana bool
	f := strings.Fields(lv)
	for _, x := range f {
		switch {
		case (x == "capitalize" || x == "uppercase" || x == "lowercase") && !caseSet:
			caseSet = true
		case x == "full-width" && !width:
			width = true
		case x == "full-size-kana" && !kana:
			kana = true
		default:
			return false
		}
	}
	return len(f) > 0
}

// validListType tells whether v is a value of list-style-type: the name
// of a counter style, a string or symbols().
func validListType(v string) bool {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') {
		return true
	}
	if name, _, ok := css.Func(v); ok {
		return strings.EqualFold(name, "symbols")
	}
	return isIdent(v) && !cssWideKeyword(strings.ToLower(v))
}

// cssWideKeyword tells whether v is one of the keywords that every
// property takes, or default, which none takes.
func cssWideKeyword(v string) bool {
	switch v {
	case "initial", "inherit", "unset", "revert", "revert-layer", "default":
		return true
	}
	return false
}

func validFlexDir(v string) bool {
	return v == "row" || v == "row-reverse" || v == "column" || v == "column-reverse"
}

// validContentAlign tells whether lv is a value of align-content, or of
// justify-content.
func validContentAlign(lv string, justify bool) bool {
	f := strings.Fields(lv)
	pos := func(v string) bool {
		switch v {
		case "center", "start", "end", "flex-start", "flex-end", "flow-start", "flow-end":
			return true
		case "left", "right":
			return justify
		}
		return false
	}
	switch len(f) {
	case 1:
		switch f[0] {
		case "normal", "stretch", "space-between", "space-around", "space-evenly":
			return true
		case "baseline":
			return !justify
		}
		return pos(f[0])
	case 2:
		if f[1] == "baseline" && (f[0] == "first" || f[0] == "last") {
			return !justify
		}
		return (f[0] == "safe" || f[0] == "unsafe") && pos(f[1])
	}
	return false
}

// validItemsAlign tells whether lv is a value of align-items, or of
// align-self.
func validItemsAlign(lv string, self bool) bool {
	f := strings.Fields(lv)
	pos := func(v string) bool {
		switch v {
		case "center", "start", "end", "self-start", "self-end", "flex-start", "flex-end", "flow-start", "flow-end":
			return true
		}
		return false
	}
	switch len(f) {
	case 1:
		switch f[0] {
		case "normal", "stretch", "baseline", "anchor-center":
			return true
		case "auto":
			return self
		}
		return pos(f[0])
	case 2:
		if f[1] == "baseline" && (f[0] == "first" || f[0] == "last") {
			return true
		}
		return (f[0] == "safe" || f[0] == "unsafe") && pos(f[1])
	}
	return false
}

// cursorKeywords are the values of cursor besides images.
var cursorKeywords = map[string]bool{
	"auto": true, "default": true, "none": true, "context-menu": true, "help": true, "pointer": true, "progress": true,
	"wait": true, "cell": true, "crosshair": true, "text": true, "vertical-text": true, "alias": true, "copy": true,
	"move": true, "no-drop": true, "not-allowed": true, "grab": true, "grabbing": true, "e-resize": true, "n-resize": true,
	"ne-resize": true, "nw-resize": true, "s-resize": true, "se-resize": true, "sw-resize": true, "w-resize": true,
	"ew-resize": true, "ns-resize": true, "nesw-resize": true, "nwse-resize": true, "col-resize": true, "row-resize": true,
	"all-scroll": true, "zoom-in": true, "zoom-out": true, "-webkit-grab": true, "-webkit-grabbing": true,
	"-webkit-zoom-in": true, "-webkit-zoom-out": true,
}

// validCursor tells whether the comma separated groups of a cursor value
// are images, each with an optional hot spot, and then a keyword.
func validCursor(g [][]string) bool {
	for i, x := range g {
		if i == len(g)-1 {
			return len(x) == 1 && cursorKeywords[x[0]]
		}
		if len(x) != 1 && len(x) != 3 || css.URL(x[0]) == "" && !strings.Contains(x[0], "image-set(") {
			return false
		}
		for _, n := range x[1:] {
			if _, ok := css.Number(n); !ok {
				return false
			}
		}
	}
	return false
}

// validTextOverflow tells whether v is a value of text-overflow: one or
// two of clip, ellipsis and strings.
func validTextOverflow(v string) bool {
	f := css.Fields(v)
	if len(f) == 0 || len(f) > 2 {
		return false
	}
	for _, x := range f {
		lx := strings.ToLower(x)
		if lx != "clip" && lx != "ellipsis" && (len(x) < 2 || x[0] != '"' && x[0] != '\'') {
			return false
		}
	}
	return true
}

var transformFuncs = map[string]bool{
	"matrix": true, "matrix3d": true, "translate": true, "translatex": true, "translatey": true, "translatez": true,
	"translate3d": true, "scale": true, "scalex": true, "scaley": true, "scalez": true, "scale3d": true, "rotate": true,
	"rotatex": true, "rotatey": true, "rotatez": true, "rotate3d": true, "skew": true, "skewx": true, "skewy": true,
	"perspective": true,
}

var filterFuncs = map[string]bool{
	"blur": true, "brightness": true, "contrast": true, "drop-shadow": true, "grayscale": true, "hue-rotate": true,
	"invert": true, "opacity": true, "saturate": true, "sepia": true,
}

// validFuncList tells whether lv is none or a list of the functions
// named in funcs, and with url url(), as transform and filter take.
func validFuncList(lv string, funcs map[string]bool, url bool) bool {
	if lv == "none" {
		return true
	}
	f := css.Fields(lv)
	for _, x := range f {
		name, _, ok := css.Func(x)
		if (!ok || !funcs[strings.ToLower(name)]) && (!url || css.URL(x) == "") {
			return false
		}
	}
	return len(f) > 0
}

// maskWords are the keywords of the mask shorthand besides images.
var maskWords = map[string]bool{
	"repeat": true, "repeat-x": true, "repeat-y": true, "no-repeat": true, "space": true, "round": true,
	"left": true, "right": true, "top": true, "bottom": true, "center": true, "cover": true, "contain": true, "auto": true,
	"border-box": true, "padding-box": true, "content-box": true, "fill-box": true, "stroke-box": true, "view-box": true,
	"no-clip": true, "add": true, "subtract": true, "intersect": true, "exclude": true, "alpha": true, "luminance": true,
	"match-source": true, "/": true, "text": true, "margin-box": true,
}

// validMask tells whether lv is a value of mask-image (image) or of the
// mask shorthand: layers of images and the keywords, lengths and
// percentages of the other mask properties.
func validMask(lv string, image bool) bool {
	for _, layer := range css.Groups(css.Fields(lv)) {
		if len(layer) == 0 || image && len(layer) != 1 {
			return false
		}
		for _, x := range layer {
			isImage := x == "none" || css.URL(x) != ""
			if name, _, ok := css.Func(x); ok && (strings.Contains(name, "gradient") || strings.HasSuffix(name, "image-set") ||
				name == "image" || name == "element" || name == "cross-fade" || name == "filter" || name == "paint") {
				isImage = true
			}
			if image && !isImage {
				return false
			}
			if !isImage && !maskWords[x] {
				if l, ok := css.ParseLength(x, css.Units{}); !ok || l.Auto {
					return false
				}
			}
		}
	}
	return true
}

// validContain tells whether lv is a value of contain.
func validContain(lv string) bool {
	switch lv {
	case "none", "strict", "content":
		return true
	}
	seen := map[string]bool{}
	f := css.Fields(lv)
	for _, x := range f {
		switch x {
		case "size", "inline-size", "layout", "style", "paint":
		default:
			return false
		}
		if seen[x] || x == "size" && seen["inline-size"] || x == "inline-size" && seen["size"] {
			return false
		}
		seen[x] = true
	}
	return len(f) > 0
}

// validContainerType tells whether the fields f are a value of
// container-type.
func validContainerType(f []string) bool {
	if len(f) == 1 && f[0] == "normal" {
		return true
	}
	var size, scroll bool
	for _, x := range f {
		switch {
		case (x == "size" || x == "inline-size") && !size:
			size = true
		case x == "scroll-state" && !scroll:
			scroll = true
		default:
			return false
		}
	}
	return len(f) > 0
}

// validContainerNames tells whether the fields f are a value of
// container-name: none, or names.
func validContainerNames(f []string) bool {
	if len(f) == 0 || len(f) > 1 && slices.Contains(f, "none") {
		return false
	}
	for _, x := range f {
		if !isIdent(x) || cssWideKeyword(x) || x == "and" || x == "or" || x == "not" || x == "default" {
			return false
		}
	}
	return true
}
