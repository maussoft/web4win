package engine

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// fontExtra holds the font properties that only the font matching uses.
type fontExtra struct {
	stretch float64 // font-stretch in percent; 0 is normal
	oblique bool    // font-style is oblique rather than italic
	angle   float64 // of oblique
	noSynth uint8   // the kinds of synthesis font-synthesis turns off
	lang    string  // of the element

	// The OpenType features: font-feature-settings as "tag=value,...",
	// the keywords of the font-variant longhands, and font-kerning.
	features   string
	variant    [7]string // by variantLonghands
	kerning    string
	variations string // font-variation-settings as "wght=500,..."
	palette    string // font-palette: "", light, dark or a dashed identifier
	noOptical  bool   // font-optical-sizing: none
	langTag    string // font-language-override: an OpenType language system

	// font-size-adjust: the metric, "" for none, and its value, which
	// from-font computes from the font.
	adjustMetric string
	adjust       float64
	fromFont     bool

	// math-depth and math-style: compact of MathML Core, which
	// font-size: math scales by.
	mathDepth   int
	mathCompact bool
}

// setMath sets math-style or math-depth.
func (s *Style) setMath(prop, lv string, parent *Style) {
	if prop == "math-style" {
		if lv == "normal" || lv == "compact" {
			s.fx.mathCompact = lv == "compact"
		}
		return
	}
	switch {
	case lv == "auto-add":
		s.fx.mathDepth = parent.fx.mathDepth
		if parent.fx.mathCompact {
			s.fx.mathDepth++
		}
	case strings.HasPrefix(lv, "add(") && strings.HasSuffix(lv, ")"):
		if n, err := strconv.Atoi(strings.TrimSpace(lv[4 : len(lv)-1])); err == nil {
			s.fx.mathDepth = parent.fx.mathDepth + n
		}
	default:
		if n, err := strconv.Atoi(lv); err == nil {
			s.fx.mathDepth = n
		}
	}
}

// mathScale is the factor of font-size: math, from the math-depth of the
// parent to that of s: 0.71 a level, as for a font without a MATH table.
func (s *Style) mathScale(parent *Style) float64 {
	return math.Pow(0.71, float64(s.fx.mathDepth-parent.fx.mathDepth))
}

var adjustMetrics = []string{"ex-height", "cap-height", "ch-width", "ic-width", "ic-height"}

// setSizeAdjust sets font-size-adjust.
func (s *Style) setSizeAdjust(lv string) {
	f := css.Fields(lv)
	if len(f) == 1 && f[0] == "none" {
		s.fx.adjustMetric, s.fx.adjust, s.fx.fromFont = "", 0, false
		return
	}
	metric := "ex-height"
	if len(f) == 2 {
		if !slices.Contains(adjustMetrics, f[0]) {
			return
		}
		metric, f = f[0], f[1:]
	}
	if len(f) != 1 {
		return
	}
	if f[0] == "from-font" {
		s.fx.adjustMetric, s.fx.adjust, s.fx.fromFont = metric, 0, true
		return
	}
	d, ok := css.EvalMath(f[0], nil)
	if !ok || d.Unit != "" || d.V < 0 {
		return
	}
	s.fx.adjustMetric, s.fx.adjust, s.fx.fromFont = metric, d.V, false
}

// Aspecter is a Font that knows the size of its metrics: Aspect returns
// "ex-height", "cap-height", "ch-width", "ic-width" or "ic-height" of
// its first available font, in em, without rounding.
type Aspecter interface {
	Aspect(metric string) float64
}

// WebMetricer is a Font that knows the exact metrics of web fonts:
// WebMetric returns "ex-height" or "cap-height" of its first available
// font in em, when that font is a web font.
type WebMetricer interface {
	WebMetric(metric string) (float64, bool)
}

// webMetric is the metric of font f, when a web font has it.
func webMetric(f Font, metric string) (float64, bool) {
	if m, ok := f.(WebMetricer); ok {
		return m.WebMetric(metric)
	}
	return 0, false
}

// adjustScale is how much font-size-adjust scales the first available
// font: 1 without it. f is the font of s.
func (s *Style) adjustScale(f Font) float64 {
	if s.fx.adjustMetric == "" || s.fx.fromFont {
		return 1
	}
	if a, ok := f.(Aspecter); ok {
		if v := a.Aspect(s.fx.adjustMetric); v > 0 {
			return s.fx.adjust / v
		}
	}
	return 1
}

// resolveFromFont computes font-size-adjust: from-font into the aspect
// of the first available font, which the children inherit.
func (s *Style) resolveFromFont() {
	if !s.fx.fromFont {
		return
	}
	s.fx.fromFont = false
	metric := s.fx.adjustMetric
	s.fx.adjustMetric = ""
	if a, ok := s.fonts.font(s).(Aspecter); ok {
		if v := a.Aspect(metric); v > 0 {
			s.fx.adjustMetric, s.fx.adjust = metric, v
		}
	}
}

// positionSynth returns the style of text s of style st: when
// font-variant-position asks for super- or subscripts that the font does
// not have for each of the characters, a style whose font is smaller,
// without the feature, raised or lowered by posShift (CSS Fonts 4
// section 6.5). Else st.
func (l *layouter) positionSynth(st *Style, s string) *Style {
	pos := st.fx.variant[5]
	if pos != "sub" && pos != "super" || st.fx.noSynth&synthPosition != 0 || strings.TrimSpace(s) == "" {
		return st
	}
	tag := map[string]string{"sub": "subs", "super": "sups"}[pos]
	if sc, ok := l.font(st).(SubstitutionChecker); ok && sc.SubstitutesAll(s, tag) {
		return st
	}
	if c, ok := l.posSynth[st]; ok {
		return c
	}
	c := *st
	// As Gecko does: the size scales by 0.82 at 20px and below, by 0.667
	// at 45px and above, and between them in proportion.
	size := st.FontSize
	ratio := 0.82 + (0.667-0.82)*min(1, max(0, (size-20)/25))
	c.FontSize = size * ratio
	c.fx.variant[5] = "normal"
	if pos == "super" {
		c.posShift = st.posShift + 0.34*size
	} else {
		c.posShift = st.posShift - 0.2*size
	}
	if l.posSynth == nil {
		l.posSynth = map[*Style]*Style{}
	}
	l.posSynth[st] = &c
	return &c
}

// capsSynth returns the style of the capitals that stand for lower case
// letters in small caps that the font does not have, smaller as in
// browsers, or nil when the small caps are not synthesized.
func (l *layouter) capsSynth(st *Style) *Style {
	if !st.SmallCaps || st.fx.noSynth&synthSmallCaps != 0 {
		return nil
	}
	if c, ok := l.smallCaps[st]; ok {
		return c
	}
	var c *Style
	if !st.hasFeature("smcp") {
		s := *st
		s.FontSize = st.FontSize * 0.7
		s.SmallCaps = false
		c = &s
	}
	if l.smallCaps == nil {
		l.smallCaps = map[*Style]*Style{}
	}
	l.smallCaps[st] = c
	return c
}

// variantLonghands are the longhands of font-variant, in the order of
// fontExtra.variant.
var variantLonghands = [7]string{"font-variant-ligatures", "font-variant-caps", "font-variant-numeric",
	"font-variant-east-asian", "font-variant-alternates", "font-variant-position", "font-variant-emoji"}

// The kinds of font synthesis.
const (
	synthWeight = 1 << iota
	synthStyle
	synthSmallCaps
	synthPosition
	// synthObliqueOnly is font-synthesis-style: oblique-only, which keeps
	// italic text from slanted faces, synthesized or oblique.
	synthObliqueOnly
)

var fontExtraProps = []string{"font-stretch", "font-width", "font-synthesis", "font-synthesis-weight",
	"font-synthesis-style", "font-synthesis-small-caps", "font-synthesis-position", "font-feature-settings",
	"font-kerning", "font-variation-settings", "font-optical-sizing", "font-variant-ligatures", "font-variant-numeric",
	"font-variant-east-asian", "font-variant-alternates", "font-variant-position", "font-variant-emoji", "font-language-override", "font-size-adjust", "font-palette"}

func init() {
	for _, p := range fontExtraProps {
		inheritedProps[p] = true
	}
}

// setFontExtra sets one of fontExtraProps.
func (s *Style) setFontExtra(prop, v string) {
	lv := strings.ToLower(strings.TrimSpace(v))
	switch prop {
	case "font-stretch", "font-width":
		if v, ok := stretchValue(lv); ok {
			s.fx.stretch = v
		}
	case "font-feature-settings":
		if f, ok := parseFeatureSettings(v); ok {
			s.fx.features = f
		}
	case "font-variation-settings":
		if f, ok := parseVariationSettings(v); ok {
			s.fx.variations = f
		}
	case "font-kerning":
		if lv == "auto" || lv == "normal" || lv == "none" {
			s.fx.kerning = lv
		}
	case "font-optical-sizing":
		if lv == "auto" || lv == "none" {
			s.fx.noOptical = lv == "none"
		}
	case "font-size-adjust":
		s.setSizeAdjust(lv)
	case "font-palette":
		switch v = strings.TrimSpace(v); {
		case lv == "normal":
			s.fx.palette = ""
		case lv == "light" || lv == "dark":
			s.fx.palette = lv
		case strings.HasPrefix(v, "--") && !strings.ContainsAny(v, " \t\n("):
			s.fx.palette = css.Unescape(v)
		case strings.HasPrefix(lv, "palette-mix("):
			if _, ok := parsePaletteMix(v, func(string) *Palette { return nil }); ok {
				s.fx.palette = v
			}
		}
	case "font-language-override":
		if lv == "normal" {
			s.fx.langTag = ""
		} else if t := css.Unquote(strings.TrimSpace(v)); (strings.HasPrefix(lv, `"`) || strings.HasPrefix(lv, "'")) && len(t) >= 1 && len(t) <= 4 {
			s.fx.langTag = t
		}
	case "font-variant":
		s.setVariant(lowerKeywords(v))
	case "font-variant-ligatures", "font-variant-caps", "font-variant-numeric", "font-variant-east-asian",
		"font-variant-alternates", "font-variant-position", "font-variant-emoji":
		i := slices.Index(variantLonghands[:], prop)
		if x := lowerKeywords(v); variantValid(i, x) {
			s.fx.variant[i] = normalVariant(x)
		}
	case "font-synthesis":
		var n uint8 = synthWeight | synthStyle | synthSmallCaps | synthPosition
		if lv != "none" {
			for _, w := range strings.Fields(lv) {
				bit := map[string]uint8{"weight": synthWeight, "style": synthStyle, "small-caps": synthSmallCaps, "position": synthPosition}[w]
				if bit == 0 || n&bit == 0 {
					return
				}
				n &^= bit
			}
		}
		s.fx.noSynth = n
	default:
		bit := map[string]uint8{"font-synthesis-weight": synthWeight, "font-synthesis-style": synthStyle,
			"font-synthesis-small-caps": synthSmallCaps, "font-synthesis-position": synthPosition}[prop]
		switch {
		case lv == "auto":
			s.fx.noSynth &^= bit | synthObliqueOnly
		case lv == "none":
			s.fx.noSynth = s.fx.noSynth&^synthObliqueOnly | bit
		case lv == "oblique-only" && bit == synthStyle:
			s.fx.noSynth = s.fx.noSynth&^synthStyle | synthObliqueOnly
		}
	}
}

// setFontStyle sets the oblique angle of font-style.
func (s *Style) setFontStyle(lv string) {
	s.fx.oblique, s.fx.angle = false, 0
	f := strings.Fields(lv)
	if len(f) > 0 && f[0] == "oblique" {
		s.fx.oblique, s.fx.angle = true, 14
		if len(f) > 1 {
			if d, ok := css.EvalMath(strings.Join(f[1:], " "), nil); ok && d.Unit == "deg" {
				s.fx.angle = d.V
			}
		}
	}
}

// copyFontExtra copies one of fontExtraProps from p.
func (s *Style) copyFontExtra(prop string, p *Style) {
	switch prop {
	case "font-stretch", "font-width":
		s.fx.stretch = p.fx.stretch
	case "font-style":
		s.fx.oblique, s.fx.angle = p.fx.oblique, p.fx.angle
	case "font-feature-settings":
		s.fx.features = p.fx.features
	case "font-variation-settings":
		s.fx.variations = p.fx.variations
	case "font-kerning":
		s.fx.kerning = p.fx.kerning
	case "font-optical-sizing":
		s.fx.noOptical = p.fx.noOptical
	case "font-language-override":
		s.fx.langTag = p.fx.langTag
	case "font-size-adjust":
		s.fx.adjustMetric, s.fx.adjust, s.fx.fromFont = p.fx.adjustMetric, p.fx.adjust, p.fx.fromFont
	case "font-palette":
		s.fx.palette = p.fx.palette
	case "font-variant":
		s.fx.variant = p.fx.variant
	case "font-variant-ligatures", "font-variant-caps", "font-variant-numeric", "font-variant-east-asian",
		"font-variant-alternates", "font-variant-position", "font-variant-emoji":
		i := slices.Index(variantLonghands[:], prop)
		s.fx.variant[i] = p.fx.variant[i]
	default:
		s.fx.noSynth = p.fx.noSynth
	}
}

// fontQuery is what the font matching looks for in the style.
func (s *Style) fontQuery() fontQuery {
	q := fontQuery{weight: float64(s.FontWeight), stretch: s.fx.stretch}
	if q.stretch == 0 {
		q.stretch = 100
	}
	switch {
	case s.Italic && s.fx.oblique:
		q.style, q.angle = fsOblique, s.fx.angle
	case s.Italic:
		q.style = fsItalic
		q.obliqueOnly = s.fx.noSynth&synthObliqueOnly != 0
	}
	return q
}

// fontDesc returns the font that text in the style asks for, with the
// faces of the @font-face rules for its families.
func (d *Document) fontDesc(st *Style, fonts FontSource) FontDesc {
	fd := FontDesc{Family: st.FontFamily, Size: max(1, st.FontSize), Weight: st.FontWeight, Italic: st.Italic}
	switch e := st.fx.variant[6]; e {
	case "text", "emoji", "unicode":
		fd.Emoji = e
	}
	if !st.fx.fromFont {
		fd.AdjustMetric, fd.Adjust = st.fx.adjustMetric, st.fx.adjust
	}
	if d == nil {
		return fd
	}
	if len(d.fontFaces()) == 0 {
		// The installed fonts are shaped with the features too.
		fd.Features = d.fontFeatures(st, false)
		return fd
	}
	if st.fx.palette != "" {
		fd.Palettes = d.fontPalettes(st)
	}
	q := st.fontQuery()
	synth := [2]bool{st.fx.noSynth&synthWeight == 0, st.fx.noSynth&synthStyle == 0 && !q.obliqueOnly}
	// The key is built in a buffer, made a string only to be kept.
	var buf [256]byte
	k := buf[:0]
	for _, f := range st.FontFamily {
		k = append(append(k, f...), ',')
	}
	k = strconv.AppendFloat(k, q.weight, 'f', 2, 64)
	k = strconv.AppendFloat(append(k, '|'), q.stretch, 'f', 2, 64)
	k = strconv.AppendInt(append(k, '|'), int64(q.style), 10)
	k = strconv.AppendFloat(append(k, '|'), q.angle, 'f', 2, 64)
	k = strconv.AppendBool(append(k, '|'), q.obliqueOnly)
	if synth[0] {
		k = append(k, 'b')
	}
	if synth[1] {
		k = append(k, 'i')
	}
	web, ok := d.fontCache[string(k)]
	if !ok {
		for i, f := range st.FontFamily {
			w, ok := d.webFamily(f, q, synth, fonts)
			if ok {
				if web == nil {
					web = make([][]*WebFont, len(st.FontFamily))
				}
				web[i] = w
			}
		}
		if d.fontCache == nil {
			d.fontCache = map[string][][]*WebFont{}
		}
		d.fontCache[string(k)] = web
	}
	fd.Web = web
	if web != nil {
		fd.Stretch, fd.Lang, fd.Variations = q.stretch, st.fx.lang, st.fx.variations
		if st.fx.langTag != "" {
			// A private use subtag that HarfBuzz takes as the tag.
			fd.Lang = "x-hbot-" + fmt.Sprintf("%x", []byte((st.fx.langTag + "   ")[:4]))
		}
		switch q.style {
		case fsOblique:
			fd.Oblique = q.angle
		case fsItalic:
			// For an oblique face.
			fd.Oblique = 14
		}
		if !st.fx.noOptical {
			fd.OpticalSize = st.FontSize
		}
		fd.Features = d.fontFeatures(st, false)
	}
	return fd
}

// FallbackMetrics is a Font that draws the characters it lacks with other
// fonts. With line-height: normal, the inline box of text covers the
// line height of each font that draws some of it.
type FallbackMetrics interface {
	// TextExtent returns the extent above and below the baseline of
	// text, half leading included, given that of the font itself.
	TextExtent(text string, above, below float64) (float64, float64)
}

// normalLine tells whether line-height is normal.
func (s *Style) normalLine() bool {
	return !s.lineZero && s.lineFactor == 0 && s.LineHeight == 0
}

// lowerKeywords returns v in lower case, except for the arguments of
// functions, which name things.
func lowerKeywords(v string) string {
	f := css.Fields(strings.TrimSpace(v))
	for i, w := range f {
		if j := strings.IndexByte(w, '('); j >= 0 {
			f[i] = strings.ToLower(w[:j]) + w[j:]
		} else {
			f[i] = strings.ToLower(w)
		}
	}
	return strings.Join(f, " ")
}

// normalVariant returns the keywords of a font-variant longhand in a
// canonical order, "" for normal.
func normalVariant(lv string) string {
	f := css.Fields(lv)
	if len(f) == 1 && f[0] == "normal" {
		return ""
	}
	slices.Sort(f)
	return strings.Join(f, " ")
}

// variantKeywords are the keywords of the font-variant longhands, in
// groups of which a value has at most one.
var variantKeywords = [7][][]string{
	{{"common-ligatures", "no-common-ligatures"}, {"discretionary-ligatures", "no-discretionary-ligatures"},
		{"historical-ligatures", "no-historical-ligatures"}, {"contextual", "no-contextual"}},
	{{"small-caps", "all-small-caps", "petite-caps", "all-petite-caps", "unicase", "titling-caps"}},
	{{"lining-nums", "oldstyle-nums"}, {"proportional-nums", "tabular-nums"}, {"diagonal-fractions", "stacked-fractions"},
		{"ordinal"}, {"slashed-zero"}},
	{{"jis78", "jis83", "jis90", "jis04", "simplified", "traditional"}, {"full-width", "proportional-width"}, {"ruby"}},
	{{"historical-forms"}, {"stylistic"}, {"styleset"}, {"character-variant"}, {"swash"}, {"ornaments"}, {"annotation"}},
	{{"sub", "super"}},
	{{"text", "emoji", "unicode"}},
}

// variantValid tells whether lv is a value of the font-variant longhand
// i.
func variantValid(i int, lv string) bool {
	f := css.Fields(lv)
	if len(f) == 0 {
		return false
	}
	if len(f) == 1 && (f[0] == "normal" || i == 0 && f[0] == "none") {
		return true
	}
	used := map[int]bool{}
	for _, w := range f {
		name := w
		if fn, _, ok := css.Func(w); ok && i == 4 {
			name = fn
		}
		g := variantGroup(i, name)
		if g < 0 || used[g] {
			return false
		}
		used[g] = true
	}
	return true
}

func variantGroup(i int, w string) int {
	for g, ws := range variantKeywords[i] {
		if slices.Contains(ws, w) {
			return g
		}
	}
	return -1
}

// setVariant sets the font-variant shorthand: normal, none, or keywords
// of the longhands.
func (s *Style) setVariant(lv string) {
	var v [7]string
	f := css.Fields(lv)
	switch {
	case len(f) == 1 && f[0] == "normal":
	case len(f) == 1 && f[0] == "none":
		v[0] = "none"
	default:
		var parts [7][]string
		for _, w := range f {
			name := w
			if fn, _, ok := css.Func(w); ok {
				name = fn
			}
			found := false
			for i := range variantKeywords {
				if variantGroup(i, name) >= 0 {
					parts[i] = append(parts[i], w)
					found = true
					break
				}
			}
			if !found {
				return
			}
		}
		for i, p := range parts {
			if len(p) == 0 {
				continue
			}
			x := strings.Join(p, " ")
			if !variantValid(i, x) {
				return
			}
			v[i] = normalVariant(x)
		}
	}
	s.fx.variant = v
	s.SmallCaps = v[1] == "small-caps"
}

// parseFeatureSettings parses font-feature-settings into "tag=value,...".
func parseFeatureSettings(v string) (string, bool) {
	if strings.EqualFold(strings.TrimSpace(v), "normal") {
		return "", true
	}
	var out []string
	for _, g := range css.Groups(css.Fields(v)) {
		if len(g) == 0 || len(g) > 2 || !strings.HasPrefix(g[0], `"`) && !strings.HasPrefix(g[0], "'") {
			return "", false
		}
		tag := css.Unquote(g[0])
		if len(tag) != 4 || strings.ContainsAny(tag, ",=") {
			return "", false
		}
		for _, c := range []byte(tag) {
			if c < 0x20 || c > 0x7e {
				return "", false
			}
		}
		val := 1
		if len(g) == 2 {
			switch strings.ToLower(g[1]) {
			case "on":
			case "off":
				val = 0
			default:
				n, ok := css.Integer(g[1])
				if !ok || n < 0 {
					return "", false
				}
				val = n
			}
		}
		out = append(out, tag+"="+strconv.Itoa(val))
	}
	return strings.Join(out, ","), true
}

// parseVariationSettings parses font-variation-settings into
// "tag=value,...".
func parseVariationSettings(v string) (string, bool) {
	if strings.EqualFold(strings.TrimSpace(v), "normal") {
		return "", true
	}
	var out []string
	for _, g := range css.Groups(css.Fields(v)) {
		if len(g) != 2 || !strings.HasPrefix(g[0], `"`) && !strings.HasPrefix(g[0], "'") {
			return "", false
		}
		tag := css.Unquote(g[0])
		if len(tag) != 4 || strings.ContainsAny(tag, ",=") {
			return "", false
		}
		d, ok := css.EvalMath(g[1], nil)
		if !ok || d.Unit != "" {
			return "", false
		}
		out = append(out, tag+"="+strconv.FormatFloat(d.V, 'f', -1, 64))
	}
	return strings.Join(out, ","), true
}

// variantFeatures maps the keywords of font-variant to features.
var variantFeatures = map[string]string{
	"common-ligatures": "liga=1,clig=1", "no-common-ligatures": "liga=0,clig=0",
	"discretionary-ligatures": "dlig=1", "no-discretionary-ligatures": "dlig=0",
	"historical-ligatures": "hlig=1", "no-historical-ligatures": "hlig=0",
	"contextual": "calt=1", "no-contextual": "calt=0",
	"small-caps": "smcp=1", "all-small-caps": "smcp=1,c2sc=1", "petite-caps": "pcap=1", "all-petite-caps": "pcap=1,c2pc=1",
	"unicase": "unic=1", "titling-caps": "titl=1",
	"lining-nums": "lnum=1", "oldstyle-nums": "onum=1", "proportional-nums": "pnum=1", "tabular-nums": "tnum=1",
	"diagonal-fractions": "frac=1", "stacked-fractions": "afrc=1", "ordinal": "ordn=1", "slashed-zero": "zero=1",
	"jis78": "jp78=1", "jis83": "jp83=1", "jis90": "jp90=1", "jis04": "jp04=1", "simplified": "smpl=1", "traditional": "trad=1",
	"full-width": "fwid=1", "proportional-width": "pwid=1", "ruby": "ruby=1",
	"historical-forms": "hist=1", "sub": "subs=1", "super": "sups=1",
}

// fontFeatures returns the OpenType features that the style asks for, in
// the order of CSS Fonts: font-kerning and font-variant, the ligatures
// that letter-spacing and inter-character justification turn off, then
// font-feature-settings. Glyphs set upright in vertical text take
// their vertical forms, vert, and the kerning of vkrn rather than kern.
func (d *Document) fontFeatures(st *Style, upright bool) string {
	var out []string
	switch {
	case upright && st.fx.kerning == "none":
		out = append(out, "vert=1,kern=0,vkrn=0")
	case upright:
		out = append(out, "vert=1,kern=0,vkrn=1")
	case st.fx.kerning == "normal":
		out = append(out, "kern=1")
	case st.fx.kerning == "none":
		out = append(out, "kern=0")
	}
	for i, v := range st.fx.variant {
		if v == "" {
			continue
		}
		if i == 0 && v == "none" {
			out = append(out, "liga=0,clig=0,dlig=0,hlig=0,calt=0")
			continue
		}
		for _, w := range css.Fields(v) {
			if f, ok := variantFeatures[w]; ok {
				out = append(out, f)
			} else if i == 4 {
				out = append(out, d.alternateFeatures(st, w)...)
			}
		}
	}
	if st.LetterSpacing != 0 || st.TextJustify == "inter-character" && (st.TextAlign == "justify" || st.TextAlignLast == "justify") {
		// Spacing between the characters, also of justification.
		out = append(out, "liga=0,clig=0,dlig=0,hlig=0,calt=0")
	}
	if st.fx.features != "" {
		out = append(out, st.fx.features)
	}
	return strings.Join(out, ",")
}

// alternateFeatures returns the features of a function of
// font-variant-alternates, such as styleset(name), from the
// @font-feature-values rules for the families of the style.
func (d *Document) alternateFeatures(st *Style, w string) []string {
	fn, args, ok := css.Func(w)
	if !ok {
		return nil
	}
	vals := d.featureValues()
	var out []string
	for _, name := range strings.Split(args, ",") {
		name = css.Unescape(strings.TrimSpace(name))
		var v []int
		for _, fam := range st.FontFamily {
			if x, ok := vals[familyKey(fam)][fn][name]; ok {
				v = x
				break
			}
		}
		if v == nil {
			continue
		}
		switch fn {
		case "stylistic":
			out = append(out, "salt="+strconv.Itoa(v[0]))
		case "swash":
			out = append(out, "swsh="+strconv.Itoa(v[0]), "cswh="+strconv.Itoa(v[0]))
		case "ornaments":
			out = append(out, "ornm="+strconv.Itoa(v[0]))
		case "annotation":
			out = append(out, "nalt="+strconv.Itoa(v[0]))
		case "styleset":
			for _, n := range v {
				if n >= 1 && n <= 99 {
					out = append(out, fmt.Sprintf("ss%02d=1", n))
				}
			}
		case "character-variant":
			if v[0] >= 1 && v[0] <= 99 {
				x := 1
				if len(v) > 1 {
					x = v[1]
				}
				out = append(out, fmt.Sprintf("cv%02d=%d", v[0], x))
			}
		}
	}
	return out
}

// featureValues returns the values of the @font-feature-values rules: by
// family in lower case, by feature type, by name.
func (d *Document) featureValues() map[string]map[string]map[string][]int {
	if d.featVals != nil {
		return d.featVals
	}
	d.featVals = map[string]map[string]map[string][]int{}
	maxVals := map[string]int{"stylistic": 1, "swash": 1, "ornaments": 1, "annotation": 1, "character-variant": 2, "styleset": 1 << 20}
	// The rules apply from the lowest cascade layer to the rules in none,
	// each later one replacing the names of earlier ones.
	var all []css.FeatureValues
	rank := layerRanks(nil)
	if d.index != nil {
		rank = d.index.rank
	}
	for _, sh := range d.sheets() {
		for _, fv := range sh.sheet.FeatureValues {
			fv.Layer = sh.layer(fv.Layer)
			all = append(all, fv)
		}
	}
	slices.SortStableFunc(all, func(a, b css.FeatureValues) int {
		return rank(a.Layer) - rank(b.Layer)
	})
	for _, fv := range all {
		var fams []string
		for _, g := range css.Groups(css.Fields(fv.Families)) {
			var words []string
			for _, w := range g {
				words = append(words, css.Unquote(w))
			}
			fams = append(fams, strings.ToLower(strings.Join(words, " ")))
		}
		for _, b := range fv.Blocks {
			// The type of the block, as the function is named.
			typ := b.Type
			if _, ok := maxVals[typ]; !ok {
				continue
			}
			for _, dc := range b.Decls {
				var v []int
				ok := true
				for _, f := range css.Fields(dc.Value) {
					n, isInt := css.Integer(f)
					if !isInt || n < 0 {
						ok = false
					}
					v = append(v, n)
				}
				if !ok || len(v) == 0 || len(v) > maxVals[typ] {
					continue
				}
				for _, fam := range fams {
					if d.featVals[fam] == nil {
						d.featVals[fam] = map[string]map[string][]int{}
					}
					if d.featVals[fam][typ] == nil {
						d.featVals[fam][typ] = map[string][]int{}
					}
					d.featVals[fam][typ][dc.Prop] = v
				}
			}
		}
	}
	return d.featVals
}

// layerRanks returns the order of precedence of the cascade layers with
// the full names given in the order they are declared: a layer comes
// after the layers declared before it and after its own sublayers. Rules
// in no layer, "", come last.
func layerRanks(layers []string) func(string) int {
	r := map[string]int{}
	var visit func(parent string)
	visit = func(parent string) {
		for _, l := range layers {
			p := ""
			if i := strings.LastIndexByte(l, '.'); i >= 0 {
				p = l[:i]
			}
			if p == parent {
				visit(l)
				r[l] = len(r)
			}
		}
	}
	visit("")
	return func(l string) int {
		if l == "" {
			return len(layers)
		}
		return r[l]
	}
}

// Context is the text around a piece of text, in other elements or on
// another line, that its shaping depends on.
type Context struct {
	Pre, Post string
	// SamePre and SamePost tell whether Pre and Post are of the same font
	// and formatting, so that the text is shaped as one with them and
	// ligatures may span the boundary. Else they are only the context of
	// the shaping, as for the joining forms of Arabic letters.
	SamePre, SamePost bool
}

// ContextShaper is a Font that shapes text with the text around it.
type ContextShaper interface {
	// WidthIn is the width of text in the context c.
	WidthIn(text string, c Context) float64
}

// joins tells whether s has characters that join with their neighbours,
// of the scripts that join, or the joiners.
func joins(s string) bool {
	if isASCII(s) {
		return false
	}
	for _, r := range s {
		if Cursive(r) || r == 0x200c || r == 0x200d {
			return true
		}
	}
	return false
}

// Cursive tells whether r is a letter of a cursive script, such as
// Arabic, whose letters join: letter-spacing does not space them, as
// that would break the joins (css-text-3 section 8.2.2).
func Cursive(r rune) bool {
	return r >= 0x600 && r <= 0x8ff || r >= 0x1800 && r <= 0x18af || r >= 0xa840 && r <= 0xa877 || r >= 0xfb50 && r <= 0xfdff || r >= 0xfe70 && r <= 0xfefe || r >= 0x10ac0 && r <= 0x10eff
}

// contextWidth is the width of a text item in the context of its shaping.
func (l *layouter) contextWidth(it *item) float64 {
	if cs, ok := it.font.(ContextShaper); ok && (it.ctx.Pre != "" || it.ctx.Post != "") {
		c := it.ctx
		c.Pre, c.Post = dropBidiFormats(c.Pre), dropBidiFormats(c.Post)
		t := dropBidiFormats(it.text)
		return cs.WidthIn(t, c) + textSpacing(it.st, t)
	}
	return l.textWidth(it.st, it.font, it.text)
}

// shapeContext gives each text item the text of the items next to it,
// across the boundaries of inline boxes, and measures it in that context.
// Text is shaped as one with the text next to it when nothing between
// them changes the formatting (css-text-3 section 7.3); else, for the
// scripts that join, the text next to it is the context of the shaping.
// Margins, borders, padding and bidi isolation break the shaping.
func (l *layouter) shapeContext(items []item) {
	// boundary finds the text item next to items[i] in the direction
	// step: j is -1 when the shaping breaks, and same tells whether the
	// two are shaped as one.
	boundary := func(i, step int) (j int, same bool) {
		same = true
		for j = i + step; j >= 0 && j < len(items); j += step {
			switch it := items[j]; it.kind {
			case itOpen, itClose:
				if it.w != 0 || it.box != nil && it.box.st != nil && (strings.Contains(it.box.st.UnicodeBidi, "isolate") || it.box.st.UnicodeBidi == "plaintext") {
					return -1, false
				}
				if it.box != nil && it.box.st != nil && it.box.st.VAlign != "baseline" {
					same = false
				}
				continue
			case itText, itSpace:
				if items[j].text == "" || items[j].kind == itSpace && !shapedSpace(&items[j]) {
					return -1, false
				}
				a, b := &items[min(i, j)], &items[max(i, j)]
				// A line may break between them, or a hyphen go there. A
				// line that breaks after a space leaves the space out, so
				// the space is shaped with what follows it all the same.
				if a.breakAfter && a.kind != itSpace || a.shy || a.font != b.font || a.st.LetterSpacing != b.st.LetterSpacing || a.st.WordSpacing != b.st.WordSpacing {
					same = false
				}
				return j, same
			}
			return -1, false
		}
		return -1, false
	}
	// The boundaries found, by item and direction, as the walks of the
	// items next to each other cross the same ones.
	type found struct {
		j          int
		same, done bool
	}
	var memo []found
	next := func(i, step int) (int, bool) {
		if memo == nil {
			memo = make([]found, 2*len(items))
		}
		k := 2 * i
		if step > 0 {
			k++
		}
		if f := memo[k]; f.done {
			return f.j, f.same
		}
		j, same := boundary(i, step)
		memo[k] = found{j, same, true}
		return j, same
	}
	// The runs of text items that are shaped as one, as a boundary of the
	// same formatting joins the items on both sides of it: the text of
	// each run and where each of its items starts in it, the end last.
	type run struct {
		text string
		off  []int
	}
	var runs []run
	var runOf, posOf []int // by item: the run + 1, 0 for none, and the position in it
	inRun := func(i int) (*run, int) {
		if runOf == nil {
			runOf, posOf = make([]int, len(items)), make([]int, len(items))
		}
		if runOf[i] == 0 {
			start := i
			for {
				j, same := next(start, -1)
				if j < 0 || !same {
					break
				}
				start = j
			}
			var b strings.Builder
			r := run{off: []int{0}}
			for k := start; ; {
				runOf[k], posOf[k] = len(runs)+1, len(r.off)-1
				b.WriteString(items[k].text)
				r.off = append(r.off, b.Len())
				j, same := next(k, 1)
				if j < 0 || !same {
					break
				}
				k = j
			}
			r.text = b.String()
			runs = append(runs, r)
		}
		return &runs[runOf[i]-1], posOf[i]
	}
	// around is the text of the same formatting in the direction step,
	// up to 16 items, and the text next to it when that is not of the
	// same formatting.
	around := func(i, step int) (string, bool) {
		j, same := next(i, step)
		if j < 0 {
			return "", false
		}
		if !same {
			return items[j].text, false
		}
		r, p := inRun(i)
		if step < 0 {
			return r.text[r.off[max(p-16, 0)]:r.off[p]], true
		}
		return r.text[r.off[p+1]:r.off[min(p+17, len(r.off)-1)]], true
	}
	for i := range items {
		it := &items[i]
		if it.kind != itText && !shapedSpace(it) || it.text == "" {
			continue
		}
		if _, ok := it.font.(ContextShaper); !ok {
			continue
		}
		var c Context
		c.Pre, c.SamePre = around(i, -1)
		c.Post, c.SamePost = around(i, 1)
		// Text of another formatting only matters to the scripts that join.
		if !c.SamePre && !(joins(it.text) && joins(c.Pre)) {
			c.Pre = ""
		}
		if !c.SamePost && !(joins(it.text) && joins(c.Post)) {
			c.Post = ""
		}
		if c.Pre == "" && c.Post == "" {
			continue
		}
		it.ctx = c
		it.w = l.contextWidth(it)
		if it.kind == itSpace {
			it.w += it.st.WordSpacing
		}
	}
}

// shapedSpace tells whether it is a space that is shaped with the text
// around it, as kerning may change its advance: a space of a word
// separator, not a tab or a break opportunity without width.
func shapedSpace(it *item) bool {
	return it.kind == itSpace && it.text != "" && !it.tab && it.autospace == false
}

// fontPalettes returns the palettes that font-palette picks for the
// families of st, as in FontDesc.Palettes.
func (d *Document) fontPalettes(st *Style) []*Palette {
	var out []*Palette
	for i, f := range st.FontFamily {
		if p := d.palette(st.fx.palette, familyKey(f)); p != nil {
			if out == nil {
				out = make([]*Palette, len(st.FontFamily))
			}
			out[i] = p
		}
	}
	return out
}

// palette returns the palette of the value v of font-palette for a lower
// case family; nil for the default one.
func (d *Document) palette(v, family string) *Palette {
	switch lv := strings.ToLower(v); {
	case lv == "light":
		return &Palette{Light: true}
	case lv == "dark":
		return &Palette{Dark: true}
	case strings.HasPrefix(v, "--"):
		return d.paletteValues()[v][family]
	case strings.HasPrefix(lv, "palette-mix("):
		p, _ := parsePaletteMix(v, func(a string) *Palette { return d.palette(a, family) })
		return p
	}
	return nil
}

// parsePaletteMix parses palette-mix(in <color space>, <palette> [<pct>],
// <palette> [<pct>]), with the palettes from pal. Any color space is
// taken as sRGB.
func parsePaletteMix(v string, pal func(string) *Palette) (*Palette, bool) {
	name, args, ok := css.Func(strings.TrimSpace(v))
	if !ok || !strings.EqualFold(name, "palette-mix") {
		return nil, false
	}
	parts := css.Groups(css.Fields(args))
	if len(parts) != 3 || len(parts[0]) < 2 || !strings.EqualFold(parts[0][0], "in") {
		return nil, false
	}
	var ps [2]*Palette
	pct := [2]float64{-1, -1}
	for i, g := range parts[1:] {
		var p []string
		for _, w := range g {
			if x, ok := css.Percent(w); ok && pct[i] < 0 {
				if x < 0 || x > 100 {
					return nil, false
				}
				pct[i] = x
			} else {
				p = append(p, w)
			}
		}
		if len(p) != 1 {
			return nil, false
		}
		lp := strings.ToLower(p[0])
		switch {
		case lp == "normal" || lp == "light" || lp == "dark" || strings.HasPrefix(p[0], "--"):
		case strings.HasPrefix(lp, "palette-mix("):
			if _, ok := parsePaletteMix(p[0], func(string) *Palette { return nil }); !ok {
				return nil, false
			}
		default:
			return nil, false
		}
		ps[i] = pal(p[0])
		if ps[i] == nil {
			ps[i] = &Palette{}
		}
	}
	switch {
	case pct[0] < 0 && pct[1] < 0:
		pct = [2]float64{50, 50}
	case pct[0] < 0:
		pct[0] = 100 - pct[1]
	case pct[1] < 0:
		pct[1] = 100 - pct[0]
	}
	if pct[0]+pct[1] <= 0 {
		return nil, false
	}
	return &Palette{Mix: &ps, MixPart: pct[1] / (pct[0] + pct[1])}, true
}

// paletteValues returns the palettes of the @font-palette-values rules,
// by name and lower case family. A later rule replaces an earlier one.
func (d *Document) paletteValues() map[string]map[string]*Palette {
	if d.palettes != nil {
		return d.palettes
	}
	d.palettes = map[string]map[string]*Palette{}
	for _, sh := range d.sheets() {
		for _, pv := range sh.sheet.PaletteValues {
			var fams []string
			p := &Palette{}
			for _, dc := range pv.Decls {
				switch strings.ToLower(dc.Prop) {
				case "font-family":
					if f, ok := parseFamilies(dc.Value); ok {
						fams = f
					}
				case "base-palette":
					lv := strings.ToLower(strings.TrimSpace(dc.Value))
					p.Base, p.Light, p.Dark = 0, lv == "light", lv == "dark"
					if n, ok := css.Integer(lv); ok && n >= 0 {
						p.Base = n
					}
				case "override-colors":
					var o []PaletteColor
					for _, g := range css.Groups(css.Fields(dc.Value)) {
						if len(g) != 2 {
							o = nil
							break
						}
						n, ok := css.DescriptorInteger(g[0])
						c, cur, ok2 := css.ParseColor(g[1])
						if !ok || !ok2 || cur || n < 0 {
							o = nil
							break
						}
						o = append(o, PaletteColor{n, c})
					}
					p.Override = o
				}
			}
			if len(fams) == 0 {
				continue
			}
			if d.palettes[pv.Name] == nil {
				d.palettes[pv.Name] = map[string]*Palette{}
			}
			for _, f := range fams {
				d.palettes[pv.Name][strings.ToLower(f)] = p
			}
		}
	}
	return d.palettes
}
