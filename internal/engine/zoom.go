package engine

import (
	"reflect"
	"strings"
	"unsafe"

	"github.com/maussoft/web4win/internal/css"
)

// The zoom property (CSS Viewport 1) multiplies every length of an
// element and its descendants, percentages apart. The lengths of a Style
// are in device pixels already, so a zoomed element simply has more of
// them to a CSS pixel: its scale is that of its parent times its zoom.
// What it inherits, lengths in the pixels of the parent, is brought to
// its own, see zoomed.

// setZoom sets zoom: a number or a percentage, normal, or 0, which is
// normal too as pages expect.
func (s *Style) setZoom(lv string) {
	z := 1.0
	if lv != "normal" {
		d, ok := css.EvalMath(lv, nil)
		if !ok || d.Unit != "" && d.Unit != "%" || d.V < 0 && !strings.Contains(lv, "(") {
			return
		}
		if z = d.V; d.Unit == "%" {
			z /= 100
		}
		if z = min(z, 1e4); !(z > 0) {
			z = 1
		}
	}
	s.Zoom = z
}

// zoomed returns s with the lengths in it multiplied by z, as the style
// that a child with zoom z inherits from.
func (s *Style) zoomed(z float64) *Style {
	c := *s
	// The normal line height of the larger font may be rounded otherwise.
	c.zoomLH = z * s.units().Lh
	for _, p := range []*float64{&c.scale, &c.vw, &c.vh, &c.rootSize, &c.rootLH, &c.cqW, &c.cqH,
		&c.FontSize, &c.LineHeight, &c.StrokeW, &c.LetterSpacing, &c.WordSpacing, &c.lsAbs, &c.wsAbs,
		&c.BorderSpacing, &c.BorderSpacingV, &c.OutlineW, &c.OutlineOffset, &c.posShift,
		&c.OvClip.Margin, &c.Cols.RuleW, &c.Cols.ruleWComp} {
		*p *= z
	}
	for _, a := range []*[4]float64{&c.BorderWidth, &c.computedBorderW, &c.rootFont} {
		for i := range a {
			a[i] *= z
		}
	}
	c.cqKids[0] *= z
	c.cqKids[1] *= z
	for _, p := range []*float64{&c.CISW, &c.CISH} {
		if *p > 0 { // -1 is none
			*p *= z
		}
	}
	if c.TabPx {
		c.TabSize *= z
	}
	v := reflect.ValueOf(&c).Elem()
	for i := range v.NumField() {
		scaleLengths(settable(v.Field(i)), z)
	}
	return &c
}

// settable returns the field v of a struct that can be set, also when its
// name is not exported.
func settable(v reflect.Value) reflect.Value {
	if v.CanSet() {
		return v
	}
	return reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem()
}

// The types of lengths, and those without any that the walks over a style
// stay out of: other styles, and what belongs to the document.
var (
	lengthType = reflect.TypeFor[css.Length]()
	shadowType = reflect.TypeFor[Shadow]()
	filterType = reflect.TypeFor[Filter]()
	opaqueType = map[reflect.Type]bool{
		reflect.TypeFor[*Style]():      true,
		reflect.TypeFor[*styleFonts](): true,
		reflect.TypeFor[*elemCtx]():    true,
		reflect.TypeFor[*animSpec]():   true,
	}
)

// scaleLengths multiplies the lengths in v by z. Slices and what pointers
// point to may be shared with other styles: they are copied.
func scaleLengths(v reflect.Value, z float64) {
	switch v.Type() {
	case lengthType:
		v.Set(reflect.ValueOf(v.Interface().(css.Length).Scale(z)))
		return
	case shadowType:
		sh := v.Addr().Interface().(*Shadow)
		sh.X, sh.Y, sh.Blur, sh.Spread = sh.X*z, sh.Y*z, sh.Blur*z, sh.Spread*z
		return
	case filterType:
		f := v.Addr().Interface().(*Filter)
		f.X, f.Y, f.Scale = f.X*z, f.Y*z, f.Scale*z
		if f.Name == "blur" || f.Name == "drop-shadow" {
			f.V *= z
		}
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			scaleLengths(settable(v.Field(i)), z)
		}
	case reflect.Array:
		for i := range v.Len() {
			scaleLengths(v.Index(i), z)
		}
	case reflect.Slice:
		if v.Len() == 0 || !hasLengths(v.Type().Elem()) {
			return
		}
		n := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		reflect.Copy(n, v)
		for i := range n.Len() {
			scaleLengths(n.Index(i), z)
		}
		v.Set(n)
	case reflect.Pointer:
		if v.IsNil() || opaqueType[v.Type()] || !hasLengths(v.Type().Elem()) {
			return
		}
		n := reflect.New(v.Type().Elem())
		n.Elem().Set(v.Elem())
		scaleLengths(n.Elem(), z)
		v.Set(n)
	}
}

// hasLengths tells whether a value of type t can hold lengths.
func hasLengths(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Struct, reflect.Array, reflect.Slice, reflect.Pointer:
		return !opaqueType[t]
	}
	return false
}
