package engine

import (
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// The interpolation of styles between two keyframes. The values of a
// Style are computed ones, so most of it goes by their types: numbers,
// lengths and colours are interpolated, and what cannot be swaps halfway.

// settle computes what finish does later from the colour and from
// defaults, so that it can be interpolated.
func (s *Style) settle() {
	s.recolor()
	s.outlineCur, s.bgCur, s.borderCur, s.outlineColorSet = "", "", [4]string{}, true
	if !s.outlineWSet {
		s.OutlineW, s.outlineWSet = 3*s.scale, true // medium
	}
	for i := range 4 {
		if !s.borderWidthSet[i] {
			s.BorderWidth[i], s.borderWidthSet[i] = 3*s.scale, true
		}
	}
}

// blendSkip are the fields of Style that blendStyles leaves alone, as
// they are not of properties, or sets with others.
var blendSkip = map[string]bool{
	"Vars": true, "elem": true, "fonts": true, "anim": true, "viewOf": true, "Decos": true, "initial": true,
	"svg": true, "Transformed": true, "Translate": true, "Transforms": true,
}

// blendClamp are the fields that cannot be negative, as they could get
// when an easing function overshoots.
var blendClamp = map[string]bool{
	"Width": true, "Height": true, "MinWidth": true, "MinHeight": true, "MaxWidth": true, "MaxHeight": true,
	"Padding": true, "BorderWidth": true, "Radius": true, "OutlineW": true, "FontSize": true, "LineHeight": true,
	"RowGap": true, "ColGap": true, "Basis": true, "Grow": true, "Shrink": true, "StrokeW": true, "TabSize": true,
	"BorderSpacing": true, "BorderSpacingV": true, "Opacity": true,
}

var (
	colorType  = reflect.TypeFor[css.Color]()
	imageType  = reflect.TypeFor[BgImage]()
	gradType   = reflect.TypeFor[Gradient]()
	cornerType = reflect.TypeFor[*CornerShapes]()
)

// blendStyles sets what differs in the styles a and b from base, in dst,
// to what is the part f of the way from a to b.
func blendStyles(dst, base, a, b *Style, f float64) {
	vd, v0, va, vb := reflect.ValueOf(dst).Elem(), reflect.ValueOf(base).Elem(), reflect.ValueOf(a).Elem(), reflect.ValueOf(b).Elem()
	for i := range vd.NumField() {
		name := vd.Type().Field(i).Name
		if blendSkip[name] {
			continue
		}
		d := settable(vd.Field(i))
		blendValue(d, settable(v0.Field(i)), settable(va.Field(i)), settable(vb.Field(i)), f)
		if (f < 0 || f > 1) && blendClamp[name] {
			clampNegative(d)
		}
	}
	// Either end is seen until it is reached.
	half := a
	if f >= 0.5 {
		half = b
	}
	if a.Visibility != b.Visibility {
		switch {
		case f <= 0:
			dst.Visibility = a.Visibility
		case f >= 1:
			dst.Visibility = b.Visibility
		case a.Visibility == "visible" || b.Visibility == "visible":
			dst.Visibility = "visible"
		}
	}
	if a.Display != b.Display && f > 0 && f < 1 {
		if a.Display == "none" {
			dst.Display = b.Display
		} else if b.Display == "none" {
			dst.Display = a.Display
		}
	}
	if a.Opacity != b.Opacity {
		dst.Opacity = min(dst.Opacity, 1)
	}
	if a.FontWeight != b.FontWeight {
		dst.FontWeight = min(max(dst.FontWeight, 1), 1000)
	}
	// Values of which a keyword has another meaning than its number.
	if a.ZAuto != b.ZAuto {
		dst.ZAuto, dst.ZIndex = half.ZAuto, half.ZIndex
	}
	if (a.LineHeight == 0) != (b.LineHeight == 0) || (a.lineFactor == 0) != (b.lineFactor == 0) && a.LineHeight != b.LineHeight {
		dst.LineHeight, dst.lineFactor, dst.lineZero = half.LineHeight, half.lineFactor, half.lineZero
		if a.LineHeight != 0 && b.LineHeight != 0 {
			// A number and a length: only the used height can be between.
			dst.LineHeight, dst.lineFactor = a.LineHeight+(b.LineHeight-a.LineHeight)*f, 0
		}
	}
	if a.AspectRatio != b.AspectRatio {
		dst.AspectRatio = half.AspectRatio
		if a.AspectRatio > 0 && b.AspectRatio > 0 && a.AspectAuto == b.AspectAuto {
			dst.AspectRatio = a.AspectRatio * math.Pow(b.AspectRatio/a.AspectRatio, f)
		}
	}
	if a.CISW != b.CISW && min(a.CISW, b.CISW) < 0 {
		dst.CISW = half.CISW
	}
	if a.CISH != b.CISH && min(a.CISH, b.CISH) < 0 {
		dst.CISH = half.CISH
	}
	if a.TabPx != b.TabPx {
		dst.TabPx, dst.TabSize = half.TabPx, half.TabSize
	}
	if a.Filtered != b.Filtered {
		dst.Filtered = true
	}
	if a.Backdropped != b.Backdropped {
		dst.Backdropped = true
	}
	if a.TransformOrigin != b.TransformOrigin {
		dst.TransformOrigin = half.TransformOrigin
		if v, ok := interpolateValue(originPct(a.TransformOrigin), originPct(b.TransformOrigin), f); ok {
			dst.TransformOrigin = v
		}
	}
	// Text that is filled with currentcolor is so with the color of the
	// one side.
	for _, p := range [2][3]*string{{&dst.fill, &a.fill, &b.fill}, {&dst.stroke, &a.stroke, &b.stroke}} {
		if *p[1] == *p[2] {
			continue
		}
		ca, cb := *p[1], *p[2]
		if ca == "" {
			ca = svgColorString(a.Color)
		}
		if cb == "" {
			cb = svgColorString(b.Color)
		}
		if v, ok := interpolateValue(ca, cb, f); ok {
			*p[0] = v
		}
	}
	for _, p := range [2][3]*string{{&dst.Grid.Cols, &a.Grid.Cols, &b.Grid.Cols}, {&dst.Grid.Rows, &a.Grid.Rows, &b.Grid.Rows}} {
		if *p[1] != *p[2] {
			if v, ok := interpolateValue(*p[1], *p[2], f); ok {
				*p[0] = v
			}
		}
	}
	for i, prop := range [4]string{"transform", "translate", "rotate", "scale"} {
		ta, tb := a.Transforms[i], b.Transforms[i]
		if ta == base.Transforms[i] && tb == base.Transforms[i] {
			continue
		}
		var v string
		var ok bool
		if i == 0 {
			v, ok = interpolateTransforms(dst, ta, tb, f)
		} else {
			v, ok = interpolateIndividual(prop, ta, tb, f)
		}
		if !ok {
			v = half.Transforms[i]
		}
		if v == "" {
			v = "none"
		}
		dst.set(prop, v, base, "")
	}
}

// blendValue sets d to what is the part f of the way from a to b when one
// of them is not v0.
func blendValue(d, v0, a, b reflect.Value, f float64) {
	if sameValue(a, v0) && sameValue(b, v0) {
		return
	}
	switch t := d.Type(); {
	case d.Kind() == reflect.Array:
		for i := range d.Len() {
			blendValue(d.Index(i), v0.Index(i), a.Index(i), b.Index(i), f)
		}
		return
	case d.Kind() == reflect.Struct && t != lengthType && t != colorType:
		for i := range d.NumField() {
			blendValue(settable(d.Field(i)), settable(v0.Field(i)), settable(a.Field(i)), settable(b.Field(i)), f)
		}
		return
	}
	if v, ok := lerpValue(a, b, f); ok {
		d.Set(v)
	} else if f < 0.5 {
		d.Set(a)
	} else {
		d.Set(b)
	}
}

// lerpValue interpolates between two values of the same type, ok when
// that is possible.
func lerpValue(a, b reflect.Value, f float64) (reflect.Value, bool) {
	if sameValue(a, b) {
		return a, true
	}
	out := reflect.New(a.Type()).Elem()
	switch a.Type() {
	case lengthType:
		l, ok := css.Lerp(a.Interface().(css.Length), b.Interface().(css.Length), f)
		return reflect.ValueOf(l), ok
	case colorType:
		return reflect.ValueOf(lerpColor(a.Interface().(css.Color), b.Interface().(css.Color), f)), true
	case imageType, gradType:
		return out, false // images are not interpolated
	case reflect.TypeFor[[]Filter]():
		fs, ok := interpolateFilters(a.Interface().([]Filter), b.Interface().([]Filter), f)
		return reflect.ValueOf(fs), ok
	case reflect.TypeFor[[]Shadow]():
		ss, ok := lerpShadows(a.Interface().([]Shadow), b.Interface().([]Shadow), f)
		return reflect.ValueOf(ss), ok
	case cornerType:
		return reflect.ValueOf(lerpCorners(a.Interface().(*CornerShapes), b.Interface().(*CornerShapes), f)), true
	}
	switch a.Kind() {
	case reflect.Float64:
		out.SetFloat(a.Float() + (b.Float()-a.Float())*f)
		return out, true
	case reflect.Int:
		out.SetInt(int64(math.Floor(float64(a.Int()) + float64(b.Int()-a.Int())*f + 0.5)))
		return out, true
	case reflect.Struct:
		for i := range out.NumField() {
			v, ok := lerpValue(settable(a.Field(i)), settable(b.Field(i)), f)
			if !ok {
				return out, false
			}
			settable(out.Field(i)).Set(v)
		}
		return out, true
	case reflect.Array, reflect.Slice:
		if a.Len() != b.Len() {
			return out, false
		}
		if a.Kind() == reflect.Slice {
			out.Set(reflect.MakeSlice(a.Type(), a.Len(), a.Len()))
		}
		for i := range a.Len() {
			v, ok := lerpValue(a.Index(i), b.Index(i), f)
			if !ok {
				return out, false
			}
			out.Index(i).Set(v)
		}
		return out, true
	case reflect.Pointer:
		if a.IsNil() || b.IsNil() || opaqueType[a.Type()] {
			return out, false
		}
		v, ok := lerpValue(a.Elem(), b.Elem(), f)
		if ok {
			out.Set(reflect.New(a.Type().Elem()))
			out.Elem().Set(v)
		}
		return out, ok
	}
	return out, false
}

// sameValue tells whether two values of a style are the same.
func sameValue(a, b reflect.Value) bool {
	if a.Type() == lengthType {
		x, y := a.Interface().(css.Length), b.Interface().(css.Length)
		// What math functions make is told apart by its results.
		return x.Auto == y.Auto && x.Kw == y.Kw && x.IsPct() == y.IsPct() && x.Px == y.Px && x.Pct == y.Pct &&
			x.Resolve(100) == y.Resolve(100) && x.Resolve(1234) == y.Resolve(1234)
	}
	switch a.Kind() {
	case reflect.Struct:
		for i := range a.NumField() {
			if !sameValue(settable(a.Field(i)), settable(b.Field(i))) {
				return false
			}
		}
		return true
	case reflect.Array, reflect.Slice:
		if a.Len() != b.Len() || a.Kind() == reflect.Slice && a.IsNil() != b.IsNil() {
			return false
		}
		for i := range a.Len() {
			if !sameValue(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Pointer:
		if a.Pointer() == b.Pointer() {
			return true
		}
		return !a.IsNil() && !b.IsNil() && !opaqueType[a.Type()] && sameValue(a.Elem(), b.Elem())
	case reflect.Map, reflect.Func:
		return a.Pointer() == b.Pointer()
	case reflect.Interface, reflect.Chan:
		return reflect.DeepEqual(a.Interface(), b.Interface())
	}
	return a.Equal(b)
}

// clampNegative makes the numbers and the lengths in v that are negative 0.
func clampNegative(v reflect.Value) {
	switch {
	case v.Type() == lengthType:
		if l := v.Interface().(css.Length); !l.Auto && l.Kw == 0 && l.Resolve(0) <= 0 && l.Resolve(100) <= 0 {
			v.Set(reflect.ValueOf(css.Length{}))
		}
	case v.Kind() == reflect.Array:
		for i := range v.Len() {
			clampNegative(v.Index(i))
		}
	case v.Kind() == reflect.Float64:
		v.SetFloat(max(v.Float(), 0))
	}
}

// lerpShadows interpolates two lists of shadows, the shorter one padded
// with shadows that are not seen.
func lerpShadows(a, b []Shadow, f float64) ([]Shadow, bool) {
	var out []Shadow
	for i := range max(len(a), len(b)) {
		var x, y Shadow
		switch {
		case i >= len(a):
			y = b[i]
			x.Inset = y.Inset
		case i >= len(b):
			x = a[i]
			y.Inset = x.Inset
		default:
			x, y = a[i], b[i]
		}
		if x.Inset != y.Inset {
			return nil, false
		}
		lerp := func(p, q float64) float64 { return p + (q-p)*f }
		s := Shadow{X: lerp(x.X, y.X), Y: lerp(x.Y, y.Y), Blur: max(lerp(x.Blur, y.Blur), 0), Spread: lerp(x.Spread, y.Spread), Inset: x.Inset}
		if s.Cur = x.Cur && y.Cur; s.Cur {
			s.Color = x.Color
		} else {
			s.Color = lerpColor(x.Color, y.Color, f)
		}
		out = append(out, s)
	}
	return out, true
}

// lerpCorners interpolates corner shapes by where the curve crosses the
// diagonal of the corner, as CSS Borders 4 does. nil is all round.
func lerpCorners(a, b *CornerShapes, f float64) *CornerShapes {
	if a == nil {
		a = &roundCorners
	}
	if b == nil {
		b = &roundCorners
	}
	half := func(k float64) float64 { return math.Pow(0.5, math.Pow(2, -k)) }
	var out CornerShapes
	for i := range out {
		if a[i] == b[i] {
			out[i] = a[i]
			continue
		}
		h := min(max(half(a[i])+(half(b[i])-half(a[i]))*f, 0), 1)
		switch h {
		case 0:
			out[i] = math.Inf(-1)
		case 1:
			out[i] = math.Inf(1)
		default:
			out[i] = -math.Log2(math.Log(h) / math.Log(0.5))
		}
	}
	return &out
}

// interpolateValue interpolates between two values as they are written,
// ok when they are alike but for their numbers, lengths and colours.
func interpolateValue(a, b string, f float64) (string, bool) {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == b {
		return a, true
	}
	if a == "" || b == "" {
		return "", false
	}
	x, okx := css.ParseDim(a)
	y, oky := css.ParseDim(b)
	if okx && oky {
		// A zero may go without its unit.
		if x.V == 0 && x.Unit == "" {
			x.Unit = y.Unit
		}
		if y.V == 0 && y.Unit == "" {
			y.Unit = x.Unit
		}
		if x.Unit == y.Unit {
			return numStr(x.V+(y.V-x.V)*f) + x.Unit, true
		}
	}
	if u := (css.Units{Em: 1, Rem: 1, Ex: 1, VW: 1, VH: 1}); !isNumber(a) && !isNumber(b) || okx != oky {
		la, oka := css.ParseLength(a, u)
		lb, okb := css.ParseLength(b, u)
		if oka && okb && !la.Auto && !lb.Auto && la.Kw == 0 && lb.Kw == 0 {
			return "calc(" + zeroPx(a) + " * " + numStr(1-f) + " + " + zeroPx(b) + " * " + numStr(f) + ")", true
		}
	}
	if ca, ok := css.ParseColorValue(a, css.Color{}); ok {
		cb, ok := css.ParseColorValue(b, css.Color{})
		if !ok || strings.EqualFold(a, "currentcolor") || strings.EqualFold(b, "currentcolor") {
			return "", false
		}
		if ca.Legacy() && cb.Legacy() {
			return svgColorString(lerpColor(ca.RGBA(), cb.RGBA(), f)), true
		}
		return "color-mix(in oklab, " + a + " " + numStr(min(max(1-f, 0), 1)*100) + "%, " + b + ")", true
	}
	// Lists by their parts, and functions by their arguments.
	list := func(as, bs []string, sep string) (string, bool) {
		if len(as) != len(bs) {
			return "", false
		}
		out := make([]string, len(as))
		for i := range as {
			v, ok := interpolateValue(as[i], bs[i], f)
			if !ok {
				return "", false
			}
			out[i] = v
		}
		return strings.Join(out, sep), true
	}
	if as, bs := css.SplitTop(a, ','), css.SplitTop(b, ','); len(as) > 1 || len(bs) > 1 {
		return list(as, bs, ", ")
	}
	if as, bs := css.Fields(a), css.Fields(b); len(as) > 1 || len(bs) > 1 {
		return list(as, bs, " ")
	}
	na, aa, ok1 := css.Func(a)
	nb, ab, ok2 := css.Func(b)
	if ok1 && ok2 && na == nb && na != "url" && na != "path" && !css.IsMathFunc(na) {
		v, ok := interpolateValue(aa, ab, f)
		return na + "(" + v + ")", ok
	}
	return "", false
}

// zeroPx gives a zero the unit that it needs in calc().
func zeroPx(v string) string {
	if d, ok := css.ParseDim(v); ok && d.Unit == "" {
		return numStr(d.V) + "px"
	}
	return v
}

// originPct returns a transform-origin with its keywords as percentages.
func originPct(v string) string {
	f := css.Fields(v)
	if len(f) == 0 {
		return "50% 50%"
	}
	if len(f) == 1 {
		f = append(f, "center")
	}
	vertical := func(s string) bool { return s == "top" || s == "bottom" }
	if vertical(f[0]) || f[1] == "left" || f[1] == "right" {
		f[0], f[1] = f[1], f[0]
	}
	for i, x := range f {
		switch x {
		case "left", "top":
			f[i] = "0%"
		case "center":
			f[i] = "50%"
		case "right", "bottom":
			f[i] = "100%"
		}
	}
	return strings.Join(f, " ")
}

// interpolateIndividual interpolates between two values of translate,
// rotate or scale, "" for none.
func interpolateIndividual(prop, a, b string, f float64) (string, bool) {
	pad := func(v, other string) string {
		fs := css.Fields(v)
		switch n := len(css.Fields(other)); prop {
		case "translate":
			for len(fs) < max(n, 1) {
				fs = append(fs, "0px")
			}
		case "scale":
			if len(fs) == 0 {
				fs = []string{"1"}
			}
			if n > 1 && len(fs) == 1 {
				fs = append(fs, fs[0])
			}
			for len(fs) < n {
				fs = append(fs, "1")
			}
		case "rotate":
			if len(fs) == 0 {
				// About the axis of the other.
				fs = append(css.Fields(other)[:max(n-1, 0):max(n-1, 0)], "0deg")
			}
		}
		return strings.Join(fs, " ")
	}
	return interpolateValue(pad(a, b), pad(b, a), f)
}

// transformCall is a function of a transform, by the name of the general
// one of its kind where there is one.
type transformCall struct {
	name string
	args []string
}

// transformCalls parses a transform list, "" or none for the empty one.
func transformCalls(v string) []transformCall {
	if v == "none" {
		return nil
	}
	var out []transformCall
	for _, x := range css.Fields(v) {
		name, args, _ := css.Func(x)
		var as []string
		for _, g := range css.Groups(css.Fields(args)) {
			as = append(as, strings.Join(g, " "))
		}
		c := transformCall{name, as}
		switch {
		case name == "translatex" && len(as) == 1:
			c = transformCall{"translate", []string{as[0], "0px"}}
		case name == "translatey" && len(as) == 1:
			c = transformCall{"translate", []string{"0px", as[0]}}
		case name == "translatez" && len(as) == 1:
			c = transformCall{"translate3d", []string{"0px", "0px", as[0]}}
		case name == "translate" && len(as) == 1:
			c.args = []string{as[0], "0px"}
		case name == "scalex" && len(as) == 1:
			c = transformCall{"scale", []string{as[0], "1"}}
		case name == "scaley" && len(as) == 1:
			c = transformCall{"scale", []string{"1", as[0]}}
		case name == "scalez" && len(as) == 1:
			c = transformCall{"scale3d", []string{"1", "1", as[0]}}
		case name == "scale" && len(as) == 1:
			c.args = []string{as[0], as[0]}
		case name == "rotatez":
			c.name = "rotate"
		case name == "skew" && len(as) == 1:
			c.args = []string{as[0], "0deg"}
		}
		out = append(out, c)
	}
	return out
}

// neutral returns the function like c that does nothing.
func (c transformCall) neutral() transformCall {
	n := transformCall{c.name, slices.Clone(c.args)}
	for i := range n.args {
		switch c.name {
		case "translate", "translate3d":
			n.args[i] = "0px"
		case "scale", "scale3d":
			n.args[i] = "1"
		case "rotate3d":
			if i == 3 {
				n.args[i] = "0deg"
			}
		case "matrix":
			n.args[i] = "0"
			if i == 0 || i == 3 {
				n.args[i] = "1"
			}
		default:
			n.args[i] = "0deg"
		}
	}
	return n
}

// interpolateTransforms interpolates between two transform lists: function
// by function as far as they are alike, and the rest as the matrices they
// make. st gives the sizes of their units. It is not ok for matrices that
// depend on the size of the box or are not 2D.
func interpolateTransforms(st *Style, a, b string, f float64) (string, bool) {
	as, bs := transformCalls(a), transformCalls(b)
	for i := len(as); i < len(bs); i++ {
		as = append(as, bs[i].neutral())
	}
	for i := len(bs); i < len(as); i++ {
		bs = append(bs, as[i].neutral())
	}
	var out []string
	for i := range as {
		x, y := as[i], bs[i]
		for _, kind := range [2]string{"translate", "scale"} {
			// One of them is 3D: the other is made so.
			if x.name != y.name && strings.HasPrefix(x.name, kind) && strings.HasPrefix(y.name, kind) {
				for _, c := range [2]*transformCall{&x, &y} {
					if c.name == kind {
						c.args = append(c.args[:len(c.args):len(c.args)], map[string]string{"translate": "0px", "scale": "1"}[kind])
						c.name = kind + "3d"
					}
				}
			}
		}
		if x.name == y.name && x.name != "matrix" && x.name != "matrix3d" && x.name != "perspective" &&
			(x.name != "rotate3d" || len(x.args) == 4 && len(y.args) == 4 && slices.Equal(x.args[:3], y.args[:3])) {
			v, ok := interpolateValue(strings.Join(x.args, ", "), strings.Join(y.args, ", "), f)
			if !ok {
				return "", false
			}
			out = append(out, x.name+"("+v+")")
			continue
		}
		text := func(cs []transformCall) string {
			var s []string
			for _, c := range cs {
				s = append(s, c.name+"("+strings.Join(c.args, ", ")+")")
			}
			return strings.Join(s, " ")
		}
		ra, rb := text(as[i:]), text(bs[i:])
		if x.name == y.name {
			ra, rb = text(as[i:i+1]), text(bs[i:i+1])
		}
		if strings.Contains(ra+rb, "%") {
			return "", false
		}
		ma, ok1 := transformList2D(st, ra)
		mb, ok2 := transformList2D(st, rb)
		m, ok3 := lerpMatrix(ma, mb, f)
		if !ok1 || !ok2 || !ok3 {
			return "", false
		}
		m[4], m[5] = m[4]/st.scale, m[5]/st.scale
		var s []string
		for _, v := range m {
			s = append(s, numStr(v))
		}
		out = append(out, "matrix("+strings.Join(s, ", ")+")")
		if x.name != y.name {
			break
		}
	}
	return strings.Join(out, " "), true
}

// transformList2D returns the matrix of the transform list v, false when it
// is not 2D.
func transformList2D(st *Style, v string) (affine, bool) {
	m, ok := transformList(st, v, Rect{})
	if !ok {
		return identity, false
	}
	a, ok := m.flat().affine()
	return a, ok && a.matrix4() == m
}

// lerpMatrix interpolates between two matrices by their translation,
// rotation, skew and scale, as CSS Transforms 1 says.
func lerpMatrix(a, b affine, f float64) (affine, bool) {
	type parts struct {
		scale [2]float64
		angle float64
		m     [4]float64
	}
	split := func(m affine) (p parts, ok bool) {
		r0x, r0y, r1x, r1y := m[0], m[1], m[2], m[3]
		p.scale = [2]float64{math.Hypot(r0x, r0y), math.Hypot(r1x, r1y)}
		det := r0x*r1y - r0y*r1x
		if math.Abs(det) < 1e-12 {
			return p, false
		}
		if det < 0 {
			if r0x < r1y {
				p.scale[0] = -p.scale[0]
			} else {
				p.scale[1] = -p.scale[1]
			}
		}
		r0x, r0y, r1x, r1y = r0x/p.scale[0], r0y/p.scale[0], r1x/p.scale[1], r1y/p.scale[1]
		p.angle = math.Atan2(r0y, r0x)
		sn, cs := math.Sincos(-p.angle)
		p.m = [4]float64{cs*r0x - sn*r0y, sn*r0x + cs*r0y, cs*r1x - sn*r1y, sn*r1x + cs*r1y}
		return p, true
	}
	pa, ok1 := split(a)
	pb, ok2 := split(b)
	if !ok1 || !ok2 {
		return identity, false
	}
	if pa.scale[0] < 0 && pb.scale[1] < 0 || pa.scale[1] < 0 && pb.scale[0] < 0 {
		pa.scale[0], pa.scale[1] = -pa.scale[0], -pa.scale[1]
		pa.angle += math.Pi
	}
	// The short way around.
	if d := pa.angle - pb.angle; d > math.Pi {
		pa.angle -= 2 * math.Pi
	} else if d < -math.Pi {
		pb.angle -= 2 * math.Pi
	}
	lerp := func(x, y float64) float64 { return x + (y-x)*f }
	var m [4]float64
	for i := range m {
		m[i] = lerp(pa.m[i], pb.m[i])
	}
	sn, cs := math.Sincos(lerp(pa.angle, pb.angle))
	sx, sy := lerp(pa.scale[0], pb.scale[0]), lerp(pa.scale[1], pb.scale[1])
	return affine{
		(cs*m[0] - sn*m[1]) * sx, (sn*m[0] + cs*m[1]) * sx,
		(cs*m[2] - sn*m[3]) * sy, (sn*m[2] + cs*m[3]) * sy,
		lerp(a[4], b[4]), lerp(a[5], b[5]),
	}, true
}
