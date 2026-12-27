package engine

import (
	"reflect"
	"strings"
	"sync"
	"unsafe"

	"github.com/maussoft/web4win/internal/css"
)

// @supports asks whether a declaration is one this engine takes. The
// style code has no list of the properties and values it knows: it
// applies a declaration and leaves the style as it was when it does not
// take it. So a declaration is supported when applying it changes a
// style. A value can be the one the style has already, as margin: 0 on a
// fresh style, so it is applied to styles whose fields hold values that
// no declaration gives as well.

func init() {
	css.SupportsDecl = supportsDecl
	css.SupportsSelector = func(sel string, ns map[string]string) bool {
		// A single complex selector, not a list.
		_, err := parseSelector(sel, ns, &selCtx{strict: true})
		return len(css.SplitTop(sel, ',')) == 1 && err == nil
	}
	css.SupportsFontFormat = func(f string) bool {
		switch f {
		case "woff", "woff2", "truetype", "opentype", "collection":
			return true
		}
		return false
	}
	css.SupportsFontTech = supportedTech
	css.ValidSelectorList = func(text string, ns map[string]string, nested bool) bool {
		parts := css.SplitTop(text, ',')
		for _, sel := range parts {
			sel = strings.TrimSpace(sel)
			if sel == "" {
				return false
			}
			if nested && strings.ContainsAny(sel[:1], ">+~") {
				sel = "& " + sel
			}
			if _, err := parseSelector(sel, ns, &selCtx{}); err != nil {
				return false
			}
		}
		return len(parts) > 0
	}
	css.AllLonghands = func() []string {
		var out []string
		for _, p := range css.PropertyNames() {
			if !css.IsShorthand(p) && p != "all" {
				switch p {
				case "background", "font", "animation", "transition", "grid", "grid-area", "grid-row", "grid-column",
					"grid-template", "mask", "mask-border", "offset", "text-wrap", "white-space", "grid-gap", "line-clamp",
					"font-synthesis", "font-variant", "text-box", "scroll-timeline", "view-timeline", "position-try",
					"animation-range", "container", "page-break-after", "page-break-before", "page-break-inside",
					"word-wrap", "grid-column-gap", "grid-row-gap", "background-position", "overflow-clip-margin":
					continue
				}
				out = append(out, p)
			}
		}
		return out
	}
}

// supportsDecl reports whether the declaration prop: v is one the engine
// takes.
func supportsDecl(prop, v string) bool {
	prop = css.Unprefix(prop)
	lv := strings.ToLower(strings.TrimSpace(v))
	if prop == "all" {
		switch lv {
		case "initial", "inherit", "unset", "revert", "revert-layer":
			return true
		}
		return false
	}
	switch lv {
	case "initial", "inherit", "unset", "revert", "revert-layer":
		return knownProperty(prop)
	}
	// A value with var() or attr() is valid until it is computed.
	if strings.Contains(lv, "var(") || strings.Contains(lv, "attr(") {
		return knownProperty(prop)
	}
	if check := svgProps[prop]; check != nil {
		return check(lv)
	}
	for kind := range 4 {
		if changes(kind, func(s, parent *Style) { s.set(prop, v, parent, "") }) {
			return true
		}
	}
	return false
}

// knownProperty reports whether prop is a property of the engine: one
// that inherit takes from a parent that differs, or that takes one of
// some common values.
func knownProperty(prop string) bool {
	if svgProps[prop] != nil {
		return true
	}
	for kind := 1; kind < 4; kind++ {
		if changes(0, func(s, _ *Style) { s.copyProp(prop, supportsStyle(kind)) }) {
			return true
		}
	}
	for _, v := range probeValues {
		if supportsDecl(prop, v) {
			return true
		}
	}
	return false
}

// probeValues are values that most properties take one of.
var probeValues = []string{"none", "auto", "normal", "0", "1", "2px", "10%", "red", "solid", "1px solid red", "hidden", "block",
	"center", "start", "url(x)", `"x"`, "linear-gradient(red, blue)", "x", "1 / 1", "0 0", "always", "avoid", "visible"}

// changes reports whether f changes a style of the kind of supportsStyle.
// A panic, which a style of odd values may give, counts as no change.
func changes(kind int, f func(s, parent *Style)) (changed bool) {
	defer func() {
		if recover() != nil {
			changed = false
		}
	}()
	s := supportsStyle(kind)
	f(s, supportsStyle(0))
	return !reflect.DeepEqual(s, supportsStyle(kind))
}

// supportsStyle returns a new style to apply a declaration to: of kind 0
// that of an element with the initial values, of kind 1 the same with
// every number and string field changed to a value no declaration gives,
// and of kinds 2 and 3 also with every flag set and cleared.
func supportsStyle(kind int) *Style {
	s := rootStyle(800, 600, 1).inherit()
	if kind > 0 {
		v := reflect.ValueOf(s).Elem()
		for i := range v.NumField() {
			switch v.Type().Field(i).Name {
			case "rootSize", "vw", "vh", "scale", "initial", "rootLH", "rootFont", "fonts", "elem", "Vars", "cqW", "cqH", "cqKids":
				continue
			}
			f := v.Field(i)
			if f.Kind() == reflect.Pointer {
				// A pointer that a declaration can clear.
				f = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
				f.Set(reflect.New(f.Type().Elem()))
				continue
			}
			oddValues(f, kind)
		}
	}
	return s
}

// oddValues changes the numbers and strings in v, makes slices empty
// rather than nil, and for kind 2 sets the booleans, for kind 3 clears
// them. Maps and pointers stay.
func oddValues(v reflect.Value, kind int) {
	if !v.CanSet() {
		v = reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem()
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			oddValues(v.Field(i), kind)
		}
	case reflect.Array:
		for i := range v.Len() {
			oddValues(v.Index(i), kind)
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 0, 0))
	case reflect.String:
		v.SetString("\x7fodd")
	case reflect.Bool:
		if kind > 1 {
			v.SetBool(kind == 2)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(v.Int() ^ 0x55)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(v.Uint() ^ 0x55)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(v.Float() + 12345.25)
	}
}

// substituted caches substitutedValid, by property and value.
var substituted struct {
	sync.Mutex
	m map[string]bool
}

// substitutedValid tells whether the value that var() substitution gave
// is one the property takes; one that is not makes the declaration
// invalid at computed-value time.
func substitutedValid(prop, v string) bool {
	if strings.Contains(v, "attr(") || strings.Contains(v, "sibling-") {
		return true // checked when those are substituted
	}
	k := prop + "\x00" + v
	substituted.Lock()
	ok, done := substituted.m[k]
	substituted.Unlock()
	if done {
		return ok
	}
	ok = supportsDecl(prop, v)
	substituted.Lock()
	if substituted.m == nil || len(substituted.m) > 4096 {
		substituted.m = map[string]bool{}
	}
	substituted.m[k] = ok
	substituted.Unlock()
	return ok
}
