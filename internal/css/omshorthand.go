package css

import (
	"slices"
	"strings"
	"sync"
)

// A shorthand of the CSS Object Model: a declaration of it sets its
// longhands, and a declaration block serializes the longhands as it
// when it can.
type shorthand struct {
	longs []string
	// expand returns the values of the longhands for the value v, which
	// is normalized; ok is false when v is not a valid value.
	expand func(sh *shorthand, v string) ([]string, bool)
	// serialize returns the value of the shorthand for the values of its
	// longhands, ok false when the shorthand cannot represent them.
	serialize func(sh *shorthand, vals []string) (string, bool)
	// For the shorthands whose components come in any order: the
	// initial values of the longhands, the order of the components in
	// the serialization and the component that stands for all of them
	// when all are initial.
	initial []string
	order   []int
	whole   int
}

var shorthands = map[string]*shorthand{}

// shorthandsOf caches ShorthandsOf, for pages that run side by side.
var (
	shorthandsMu sync.Mutex
	shorthandsOf = map[string][]string{}
)

// sides returns the longhands of the four sides of a box, prefix-top-suffix
// and so on.
func sides(prefix, suffix string) []string {
	return []string{prefix + "top" + suffix, prefix + "right" + suffix, prefix + "bottom" + suffix, prefix + "left" + suffix}
}

func init() {
	box := func(name string, longs []string) {
		shorthands[name] = &shorthand{longs: longs, expand: expandBox, serialize: serializeBox}
	}
	pair := func(name string, longs ...string) {
		shorthands[name] = &shorthand{longs: longs, expand: expandPair, serialize: serializePair}
	}
	anyOrder := func(name string, longs, initial []string, order []int, whole int) {
		shorthands[name] = &shorthand{longs: longs, initial: initial, order: order, whole: whole, expand: expandAnyOrder, serialize: serializeAnyOrder}
	}
	box("margin", sides("margin-", ""))
	box("padding", sides("padding-", ""))
	box("inset", []string{"top", "right", "bottom", "left"})
	box("border-width", sides("border-", "-width"))
	box("border-style", sides("border-", "-style"))
	box("border-color", sides("border-", "-color"))
	box("scroll-margin", sides("scroll-margin-", ""))
	box("scroll-padding", sides("scroll-padding-", ""))
	for _, p := range []string{"margin", "padding", "inset", "scroll-margin", "scroll-padding"} {
		pair(p+"-block", p+"-block-start", p+"-block-end")
		pair(p+"-inline", p+"-inline-start", p+"-inline-end")
	}
	for _, k := range []string{"width", "style", "color"} {
		pair("border-block-"+k, "border-block-start-"+k, "border-block-end-"+k)
		pair("border-inline-"+k, "border-inline-start-"+k, "border-inline-end-"+k)
	}
	pair("overflow", "overflow-x", "overflow-y")
	pair("overscroll-behavior", "overscroll-behavior-x", "overscroll-behavior-y")
	pair("gap", "row-gap", "column-gap")
	pair("place-content", "align-content", "justify-content")
	pair("place-items", "align-items", "justify-items")
	pair("place-self", "align-self", "justify-self")
	pair("contain-intrinsic-size", "contain-intrinsic-width", "contain-intrinsic-height")
	borderInitial := []string{"medium", "none", "currentcolor"}
	for _, s := range []string{"top", "right", "bottom", "left", "block-start", "block-end", "inline-start", "inline-end"} {
		anyOrder("border-"+s, []string{"border-" + s + "-width", "border-" + s + "-style", "border-" + s + "-color"}, borderInitial, []int{0, 1, 2}, 1)
	}
	anyOrder("outline", []string{"outline-color", "outline-style", "outline-width"}, []string{"auto", "none", "medium"}, []int{2, 1, 0}, 1)
	anyOrder("column-rule", []string{"column-rule-width", "column-rule-style", "column-rule-color"}, borderInitial, []int{0, 1, 2}, 1)
	anyOrder("list-style", []string{"list-style-position", "list-style-image", "list-style-type"}, []string{"outside", "none", "disc"}, []int{0, 1, 2}, 1)
	anyOrder("text-decoration", []string{"text-decoration-line", "text-decoration-thickness", "text-decoration-style", "text-decoration-color"}, []string{"none", "auto", "solid", "currentcolor"}, []int{0, 1, 2, 3}, 0)
	anyOrder("flex-flow", []string{"flex-direction", "flex-wrap"}, []string{"row", "nowrap"}, []int{0, 1}, 0)
	anyOrder("columns", []string{"column-width", "column-count"}, []string{"auto", "auto"}, []int{0, 1}, 0)
	anyOrder("text-emphasis", []string{"text-emphasis-style", "text-emphasis-color"}, []string{"none", "currentcolor"}, []int{0, 1}, 0)
	for _, s := range []string{"block", "inline"} {
		shorthands["border-"+s] = &shorthand{
			longs: []string{"border-" + s + "-start-width", "border-" + s + "-end-width", "border-" + s + "-start-style", "border-" + s + "-end-style",
				"border-" + s + "-start-color", "border-" + s + "-end-color"},
			expand: expandBorderSides, serialize: serializeBorderSides,
		}
	}
	shorthands["border-image"] = &shorthand{
		longs:   []string{"border-image-source", "border-image-slice", "border-image-width", "border-image-outset", "border-image-repeat"},
		initial: []string{"none", "100%", "1", "0", "stretch"},
		expand:  expandBorderImage, serialize: serializeBorderImage,
	}
	var border []string
	for _, k := range []string{"-width", "-style", "-color"} {
		border = append(border, sides("border-", k)...)
	}
	border = append(border, shorthands["border-image"].longs...)
	shorthands["border"] = &shorthand{longs: border, expand: expandBorder, serialize: serializeBorder}
	shorthands["border-radius"] = &shorthand{
		longs:  []string{"border-top-left-radius", "border-top-right-radius", "border-bottom-right-radius", "border-bottom-left-radius"},
		expand: expandRadius, serialize: serializeRadius,
	}
	shorthands["flex"] = &shorthand{longs: []string{"flex-grow", "flex-shrink", "flex-basis"}, expand: expandFlex, serialize: serializeFlex}
}

// IsShorthand reports whether prop is a shorthand that the CSS Object Model
// expands into its longhands.
func IsShorthand(prop string) bool { return shorthands[prop] != nil || prop == "all" }

// Longhands returns the longhands of the shorthand prop.
func Longhands(prop string) []string {
	if sh := shorthands[prop]; sh != nil {
		return sh.longs
	}
	if prop == "all" {
		return allLonghands()
	}
	return nil
}

var allLonghandsList []string

// allLonghands returns the longhands of all: all but direction and
// unicode-bidi.
func allLonghands() []string {
	allLonghandsMu.Lock()
	defer allLonghandsMu.Unlock()
	if allLonghandsList == nil && AllLonghands != nil {
		for _, l := range AllLonghands() {
			if l != "direction" && l != "unicode-bidi" {
				allLonghandsList = append(allLonghandsList, l)
			}
		}
	}
	return allLonghandsList
}

var allLonghandsMu sync.Mutex

// AllLonghands returns the longhands that all sets: set by the engine.
var AllLonghands func() []string

// validLong reports whether v is a valid value of the longhand prop.
func validLong(prop, v string) bool {
	return v != "" && SupportsDecl != nil && SupportsDecl(prop, v)
}

func isWideKeyword(v string) bool {
	switch strings.ToLower(v) {
	case "initial", "inherit", "unset", "revert", "revert-layer":
		return true
	}
	return false
}

// valueFields returns the components of a value separated by white space,
// with a "/" a component of its own.
func valueFields(v string) []string { return Fields(v) }

func expandBox(sh *shorthand, v string) ([]string, bool) {
	f := valueFields(v)
	if len(f) < 1 || len(f) > 4 || slices.Contains(f, ",") || slices.Contains(f, "/") {
		return nil, false
	}
	switch len(f) {
	case 1:
		f = []string{f[0], f[0], f[0], f[0]}
	case 2:
		f = []string{f[0], f[1], f[0], f[1]}
	case 3:
		f = []string{f[0], f[1], f[2], f[1]}
	}
	for i, l := range sh.longs {
		if isWideKeyword(f[i]) || !validLong(l, f[i]) {
			return nil, false
		}
	}
	return f, true
}

// compressBox returns the shortest form of the values of four sides.
func compressBox(v []string) string {
	switch {
	case v[3] != v[1]:
		return strings.Join(v, " ")
	case v[2] != v[0]:
		return v[0] + " " + v[1] + " " + v[2]
	case v[1] != v[0]:
		return v[0] + " " + v[1]
	}
	return v[0]
}

func serializeBox(sh *shorthand, vals []string) (string, bool) {
	return compressBox(vals), true
}

func expandPair(sh *shorthand, v string) ([]string, bool) {
	f := valueFields(v)
	if len(f) < 1 || len(f) > 2 || slices.Contains(f, ",") || slices.Contains(f, "/") {
		return nil, false
	}
	if len(f) == 1 {
		f = append(f, f[0])
	}
	for i, l := range sh.longs {
		if isWideKeyword(f[i]) || !validLong(l, f[i]) {
			return nil, false
		}
	}
	return f, true
}

func serializePair(sh *shorthand, vals []string) (string, bool) {
	if vals[0] == vals[1] {
		return vals[0], true
	}
	return vals[0] + " " + vals[1], true
}

func expandAnyOrder(sh *shorthand, v string) ([]string, bool) {
	f := valueFields(v)
	vals := make([]string, len(sh.longs))
	last := -1
	nones := 0
	for _, c := range f {
		if c == "," || c == "/" || isWideKeyword(c) {
			return nil, false
		}
		if sh == shorthands["list-style"] && strings.EqualFold(c, "none") {
			nones++
			continue
		}
		found := false
		for _, i := range sh.order {
			if vals[i] == "" && validLong(sh.longs[i], c) {
				vals[i], last, found = c, i, true
				break
			}
		}
		if !found && last >= 0 && validLong(sh.longs[last], vals[last]+" "+c) {
			vals[last] += " " + c
			found = true
		}
		if !found {
			return nil, false
		}
	}
	if nones > 0 {
		// none is a list-style-image or a list-style-type.
		for _, i := range []int{1, 2} {
			if vals[i] == "" && nones > 0 {
				vals[i] = "none"
				nones--
			}
		}
		if nones > 0 {
			return nil, false
		}
		if vals[1] == "" {
			vals[1] = "none"
		}
		if vals[2] == "" {
			vals[2] = "none"
		}
	}
	for i := range vals {
		if vals[i] == "" {
			vals[i] = sh.initial[i]
		}
	}
	return vals, true
}

func serializeAnyOrder(sh *shorthand, vals []string) (string, bool) {
	var out []string
	if sh == shorthands["list-style"] && vals[1] == "none" && vals[2] == "none" {
		if vals[0] != "outside" {
			return vals[0] + " none", true
		}
		return "none", true
	}
	for _, i := range sh.order {
		if vals[i] != sh.initial[i] {
			out = append(out, vals[i])
		}
	}
	if len(out) == 0 {
		return vals[sh.whole], true
	}
	return strings.Join(out, " "), true
}

// expandBorder sets the sides of border to the same width, style and
// colour, and border-image to its initial value.
func expandBorder(sh *shorthand, v string) ([]string, bool) {
	side, ok := expandAnyOrder(shorthands["border-top"], v)
	if !ok {
		return nil, false
	}
	var out []string
	for _, s := range side {
		out = append(out, s, s, s, s)
	}
	return append(out, shorthands["border-image"].initial...), true
}

func serializeBorder(sh *shorthand, vals []string) (string, bool) {
	for k := range 3 {
		if vals[k*4] != vals[k*4+1] || vals[k*4] != vals[k*4+2] || vals[k*4] != vals[k*4+3] {
			return "", false
		}
	}
	if !slices.Equal(vals[12:], shorthands["border-image"].initial) {
		return "", false
	}
	return serializeAnyOrder(shorthands["border-top"], []string{vals[0], vals[4], vals[8]})
}

func expandBorderSides(sh *shorthand, v string) ([]string, bool) {
	side, ok := expandAnyOrder(shorthands["border-top"], v)
	if !ok {
		return nil, false
	}
	return []string{side[0], side[0], side[1], side[1], side[2], side[2]}, true
}

func serializeBorderSides(sh *shorthand, vals []string) (string, bool) {
	if vals[0] != vals[1] || vals[2] != vals[3] || vals[4] != vals[5] {
		return "", false
	}
	return serializeAnyOrder(shorthands["border-top"], []string{vals[0], vals[2], vals[4]})
}

func expandBorderImage(sh *shorthand, v string) ([]string, bool) {
	f := valueFields(v)
	vals := make([]string, 5)
	slash := 0
	for i := 0; i < len(f); i++ {
		c := f[i]
		switch {
		case c == "," || isWideKeyword(c):
			return nil, false
		case c == "/":
			if vals[1] == "" || slash >= 2 {
				return nil, false
			}
			slash++
		case slash > 0 && (slash == 1 && vals[2] == "" || slash == 2 && vals[3] == ""):
			// The widths or outsets after a slash, up to four.
			k := 1 + slash
			var parts []string
			for i < len(f) && f[i] != "/" && len(parts) < 4 && validLong(sh.longs[k], strings.Join(append(parts, f[i]), " ")) {
				parts = append(parts, f[i])
				i++
			}
			if len(parts) == 0 {
				if slash == 1 && f[i] == "/" {
					// No width: the outset follows.
					i--
					continue
				}
				return nil, false
			}
			vals[k] = strings.Join(parts, " ")
			i--
		case vals[0] == "" && validLong(sh.longs[0], c):
			vals[0] = c
		case vals[1] == "" && slash == 0 && validLong(sh.longs[1], c):
			parts := []string{c}
			for i+1 < len(f) && f[i+1] != "/" && validLong(sh.longs[1], strings.Join(append(parts, f[i+1]), " ")) {
				parts = append(parts, f[i+1])
				i++
			}
			vals[1] = strings.Join(parts, " ")
		case vals[4] == "" && validLong(sh.longs[4], c):
			vals[4] = c
			if i+1 < len(f) && validLong(sh.longs[4], c+" "+f[i+1]) {
				vals[4] += " " + f[i+1]
				i++
			}
		default:
			return nil, false
		}
		if c != "/" && slash > 0 && vals[1+slash] == "" {
			return nil, false
		}
	}
	for i := range vals {
		if vals[i] == "" {
			vals[i] = sh.initial[i]
		}
	}
	return vals, true
}

func serializeBorderImage(sh *shorthand, vals []string) (string, bool) {
	if slices.Equal(vals, sh.initial) {
		return "none", true
	}
	return vals[0] + " " + vals[1] + " / " + vals[2] + " / " + vals[3] + " " + vals[4], true
}

func expandRadius(sh *shorthand, v string) ([]string, bool) {
	h, vert, slashed := strings.Cut(v, "/")
	hs, ok := expandBox(&shorthand{longs: []string{"border-top-left-radius", "border-top-left-radius", "border-top-left-radius", "border-top-left-radius"}}, strings.TrimSpace(h))
	if !ok {
		return nil, false
	}
	vs := hs
	if slashed {
		if vs, ok = expandBox(&shorthand{longs: []string{"border-top-left-radius", "border-top-left-radius", "border-top-left-radius", "border-top-left-radius"}}, strings.TrimSpace(vert)); !ok {
			return nil, false
		}
	}
	out := make([]string, 4)
	for i := range out {
		out[i] = hs[i]
		if vs[i] != hs[i] {
			out[i] += " " + vs[i]
		}
	}
	return out, true
}

func serializeRadius(sh *shorthand, vals []string) (string, bool) {
	hs, vs := make([]string, 4), make([]string, 4)
	for i, v := range vals {
		f := valueFields(v)
		if len(f) == 0 || len(f) > 2 {
			return "", false
		}
		hs[i], vs[i] = f[0], f[len(f)-1]
	}
	h, v := compressBox(hs), compressBox(vs)
	if h == v {
		return h, true
	}
	return h + " / " + v, true
}

func expandFlex(sh *shorthand, v string) ([]string, bool) {
	f := valueFields(v)
	switch {
	case len(f) == 1 && strings.EqualFold(f[0], "none"):
		return []string{"0", "0", "auto"}, true
	case len(f) == 1 && strings.EqualFold(f[0], "auto"):
		return []string{"1", "1", "auto"}, true
	case len(f) < 1 || len(f) > 3:
		return nil, false
	}
	isNum := func(c string) bool { _, ok := Number(c); return ok }
	var nums []string
	basis := ""
	if len(f) == 3 && isNum(f[0]) && isNum(f[1]) && isNum(f[2]) {
		if x, _ := Number(f[2]); x != 0 {
			return nil, false
		}
		nums, basis = f[:2], "0px"
	} else {
		for i, c := range f {
			if isNum(c) {
				nums = append(nums, c)
				continue
			}
			if basis != "" || i != 0 && i != len(f)-1 || c == "," || c == "/" || isWideKeyword(c) || !validLong("flex-basis", c) {
				return nil, false
			}
			basis = c
		}
		if len(nums) > 2 {
			return nil, false
		}
	}
	for _, n := range nums {
		if x, _ := Number(n); x < 0 {
			return nil, false
		}
	}
	vals := []string{"1", "1", "0px"}
	if len(nums) > 0 {
		vals[0] = nums[0]
	}
	if len(nums) > 1 {
		vals[1] = nums[1]
	}
	if basis != "" {
		vals[2] = basis
	}
	return vals, true
}

func serializeFlex(sh *shorthand, vals []string) (string, bool) {
	return strings.Join(vals, " "), true
}

// ExpandDecl returns the declarations of the longhands that a declaration
// of prop with the value v sets, with their values normalized, or ok
// false when v is not a valid value. A shorthand with var() in its value
// sets its longhands to "", pending the substitution; the caller keeps v
// for them.
func ExpandDecl(prop, v string) (longs []Decl, ok bool) {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(prop, "--") {
		return []Decl{{Prop: prop, Value: v}}, true
	}
	if v == "" {
		return nil, false
	}
	lv := strings.ToLower(v)
	sh := shorthands[prop]
	if prop == "all" {
		if !isWideKeyword(v) || AllLonghands == nil {
			return nil, false
		}
		for _, l := range allLonghands() {
			longs = append(longs, Decl{Prop: l, Value: lv})
		}
		return longs, true
	}
	if sh == nil {
		if !validLong(prop, v) {
			return nil, false
		}
		if isWideKeyword(v) {
			return []Decl{{Prop: prop, Value: lv}}, true
		}
		return []Decl{{Prop: prop, Value: zeroLengths(prop, NormalizeValue(prop, v))}}, true
	}
	if isWideKeyword(v) {
		for _, l := range sh.longs {
			longs = append(longs, Decl{Prop: l, Value: lv})
		}
		return longs, true
	}
	if strings.Contains(lv, "var(") || strings.Contains(lv, "attr(") {
		if !validVarsText(v) || !validLong(prop, v) {
			return nil, false
		}
		for _, l := range sh.longs {
			longs = append(longs, Decl{Prop: l})
		}
		return longs, true
	}
	vals, ok := sh.expand(sh, NormalizeValue(prop, v))
	if !ok || !validLong(prop, v) {
		return nil, false
	}
	for i, l := range sh.longs {
		longs = append(longs, Decl{Prop: l, Value: zeroLengths(l, NormalizeValue(l, vals[i]))})
	}
	return longs, true
}

// zeroLengths returns the value v of prop with each 0 as 0px when prop
// takes lengths but not numbers, as browsers serialize lengths.
func zeroLengths(prop, v string) string {
	f := valueFields(v)
	if !slices.Contains(f, "0") || strings.ContainsAny(v, "(,") || !validLong(prop, "1px") || validLong(prop, "1") {
		return v
	}
	for i, c := range f {
		if c == "0" {
			f[i] = "0px"
		}
	}
	out := strings.Join(f, " ")
	if !validLong(prop, out) {
		return v
	}
	return out
}

// validVarsText tells whether the var() functions in v are valid.
func validVarsText(v string) bool { return validVars(tokenize(v)) }

// ShorthandValue returns the value of the shorthand prop for the values
// of its longhands, in the order of Longhands, or ok false when it cannot
// represent them.
func ShorthandValue(prop string, vals []string) (string, bool) {
	sh := shorthands[prop]
	if prop == "all" {
		if len(vals) == 0 || !isWideKeyword(vals[0]) || slices.ContainsFunc(vals, func(s string) bool { return s != vals[0] }) {
			return "", false
		}
		return vals[0], true
	}
	if sh == nil || len(vals) != len(sh.longs) {
		return "", false
	}
	wide := 0
	for _, v := range vals {
		if v == "" {
			return "", false
		}
		if isWideKeyword(v) {
			wide++
		}
	}
	if wide > 0 {
		if wide == len(vals) && !slices.ContainsFunc(vals, func(s string) bool { return s != vals[0] }) {
			return vals[0], true
		}
		return "", false
	}
	return sh.serialize(sh, vals)
}

// ShorthandsOf returns the shorthands that the longhand prop is one of,
// those with the most longhands first.
func ShorthandsOf(prop string) []string {
	shorthandsMu.Lock()
	s, ok := shorthandsOf[prop]
	shorthandsMu.Unlock()
	if ok {
		return s
	}
	var out []string
	for name, sh := range shorthands {
		if slices.Contains(sh.longs, prop) {
			out = append(out, name)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		if d := len(shorthands[b].longs) - len(shorthands[a].longs); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	if slices.Contains(allLonghands(), prop) {
		out = append([]string{"all"}, out...)
	}
	shorthandsMu.Lock()
	shorthandsOf[prop] = out
	shorthandsMu.Unlock()
	return out
}

// ShorthandNames returns the shorthands that the CSS Object Model expands.
func ShorthandNames() []string {
	out := make([]string, 0, len(shorthands))
	for k := range shorthands {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
