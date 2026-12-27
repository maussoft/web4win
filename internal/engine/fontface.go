package engine

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/webfont"
)

// WebFont is a font of an @font-face rule that is loaded, as a FontSource
// gets it in FontDesc.Web.
type WebFont struct {
	// ID tells fonts apart in caches: fonts with the same ID have the
	// same data and descriptors.
	ID string
	// Data is the font file, as sfnt (TrueType or OpenType); nil for a
	// local() font.
	Data []byte
	// Local is the name of an installed font, for local().
	Local string
	// Ranges are the code points of unicode-range; nil for all.
	Ranges [][2]rune
	// SizeAdjust scales the glyphs and metrics: 1 when not set.
	SizeAdjust float64
	// The ascent-override, descent-override and line-gap-override
	// descriptors, in em; negative when not set.
	Ascent, Descent, LineGap float64
	// SynthBold and SynthItalic ask to make the face bold or slanted, as
	// it is not bold or italic itself.
	SynthBold, SynthItalic bool
	// WeightRange and StretchRange are those of the descriptors, which
	// bound the axes of a variable font; zero for auto.
	WeightRange, StretchRange [2]float64
	// Features are those of the font-feature-settings descriptor, as in
	// FontDesc.
	Features string
	// Italic and Oblique tell the font-style of the face: italic, or
	// oblique within the range of angles; neither for normal. They pick
	// the ital and slnt axes of a variable font.
	Italic  bool
	Oblique [2]float64
	Slanted bool // oblique
	// Variations are those of the font-variation-settings descriptor, as
	// in FontDesc.
	Variations string
}

// Axes returns where the font is on its axes for d, when it is a variable
// font: the weight, width and slant of the style, then
// font-variation-settings.
func (w *WebFont) Axes(d FontDesc) []webfont.Axis {
	clamp := func(v float64, r [2]float64) float64 {
		if r != [2]float64{} {
			v = max(r[0], min(r[1], v))
		}
		return v
	}
	vs := []webfont.Axis{{Tag: "wght", Value: clamp(float64(d.Weight), w.WeightRange)}}
	if d.Stretch > 0 {
		vs = append(vs, webfont.Axis{Tag: "wdth", Value: clamp(d.Stretch, w.StretchRange)})
	}
	if d.Italic {
		// The axis of the style of the face: an italic face is italic,
		// an oblique one is slanted by the angle asked for, 14 degrees
		// for italic.
		switch {
		case w.Italic:
			vs = append(vs, webfont.Axis{Tag: "ital", Value: 1}, webfont.Axis{Tag: "slnt", Value: 0})
		case w.Slanted:
			a := max(w.Oblique[0], min(w.Oblique[1], d.Oblique))
			vs = append(vs, webfont.Axis{Tag: "ital", Value: 0}, webfont.Axis{Tag: "slnt", Value: -a})
		}
	}
	if d.OpticalSize > 0 {
		vs = append(vs, webfont.Axis{Tag: "opsz", Value: d.OpticalSize})
	}
	for _, p := range strings.Split(w.Variations+","+d.Variations, ",") {
		tag, v, ok := strings.Cut(p, "=")
		if !ok || len(tag) != 4 {
			continue
		}
		x, err := strconv.ParseFloat(v, 32)
		if err != nil {
			continue
		}
		vs = slices.DeleteFunc(vs, func(a webfont.Axis) bool { return a.Tag == tag })
		vs = append(vs, webfont.Axis{Tag: tag, Value: x})
	}
	return vs
}

// Covers tells whether the unicode-range of the font includes r.
func (w *WebFont) Covers(r rune) bool {
	if w.Ranges == nil {
		return true
	}
	for _, rg := range w.Ranges {
		if r >= rg[0] && r <= rg[1] {
			return true
		}
	}
	return false
}

// LocalFonts is a FontSource that knows the installed fonts, for the
// local() sources of @font-face.
type LocalFonts interface {
	HasLocal(name string) bool
}

var fontIDs atomic.Int64

// fontSrc is an entry of the src descriptor.
type fontSrc struct {
	url       string // absolute
	local     string
	integrity string // the metadata of the integrity() modifier of the url
	// noCORS: the url has no cross-origin() modifier, which an
	// integrity() check of a font of another origin needs
	noCORS bool
}

// fontFace is an @font-face rule of the document.
type fontFace struct {
	family     string // lower case
	srcs       []fontSrc
	media      string
	layer      string     // the full name of its cascade layer, "" for none
	features   string     // font-feature-settings
	variations string     // font-variation-settings
	weight     [2]float64 // a range; 0 for auto
	stretch    [2]float64 // in percent; 0 for auto
	style      int        // fsNormal, fsItalic or fsOblique
	autoStyle  bool       // font-style is auto: that of the font file
	angle      [2]float64 // of oblique
	ranges     [][2]rune
	size       float64 // size-adjust
	asc        float64 // the overrides, -1 for normal
	desc       float64
	gap        float64

	cur      int  // the source being tried
	wanted   bool // a Render needed it
	failed   bool // no source could be loaded
	font     *WebFont
	variants map[[2]bool]*WebFont // with synthesis
	info     webfont.Info         // of the loaded file
}

const (
	fsNormal = iota
	fsItalic
	fsOblique
)

// fontFile is a font file that was requested.
type fontFile struct {
	data    []byte // decoded; nil when it failed
	digests digests
	done    bool
}

// fontFaces collects the @font-face rules of the style sheets. A rule
// without a family or a source is dropped.
func (d *Document) fontFaces() []*fontFace {
	if d.faces != nil {
		return d.faces
	}
	d.faces = []*fontFace{}
	for _, s := range d.sheets() {
		for _, ff := range s.sheet.FontFaces {
			media := ff.Media
			if s.media != "" {
				media = css.JoinMedia(s.media, media)
			}
			if f := parseFontFace(ff.Decls, s.base, media); f != nil {
				f.layer = s.layer(ff.Layer)
				d.faces = append(d.faces, f)
			}
		}
	}
	return d.faces
}

// parseFontFace reads the descriptors of an @font-face rule.
func parseFontFace(decls []css.Decl, base, media string) *fontFace {
	f := &fontFace{media: media, style: fsNormal, autoStyle: true, size: 1, asc: -1, desc: -1, gap: -1}
	hasSrc, hasFamily := false, false
	for _, dc := range decls {
		v := strings.TrimSpace(dc.Value)
		lv := strings.ToLower(v)
		switch dc.Prop {
		case "font-family":
			if fam, ok := faceFamily(v); ok {
				f.family, hasFamily = strings.ToLower(fam), true
			}
		case "src":
			if srcs, ok := parseFontSrc(v, base); ok {
				f.srcs, hasSrc = srcs, true
			}
		case "font-weight":
			if r, ok := descRange(lv, func(x string) (float64, bool) {
				switch x {
				case "normal":
					return 400, true
				case "bold":
					return 700, true
				}
				if d, ok := css.EvalMath(x, nil); ok && d.Unit == "" && d.V >= 1 && d.V <= 1000 {
					return d.V, true
				}
				return 0, false
			}); ok {
				f.weight = r
			}
		case "font-stretch", "font-width":
			if r, ok := descRange(lv, stretchValue); ok {
				f.stretch = r
			}
		case "font-style":
			if st, a, ok := parseFaceStyle(lv); ok {
				f.style, f.angle, f.autoStyle = st, a, lv == "auto"
			}
		case "font-feature-settings":
			if x, ok := parseFeatureSettings(v); ok {
				f.features = x
			}
		case "font-variation-settings":
			if x, ok := parseVariationSettings(v); ok {
				f.variations = x
			}
		case "unicode-range":
			if r, ok := parseUnicodeRange(v); ok {
				f.ranges = r
			}
		case "size-adjust":
			if d, ok := css.EvalMath(lv, nil); ok && d.Unit == "%" && d.V >= 0 {
				f.size = d.V / 100
			}
		case "ascent-override", "descent-override", "line-gap-override":
			x := -1.0
			if lv != "normal" {
				d, ok := css.EvalMath(lv, nil)
				if !ok || d.Unit != "%" || d.V < 0 {
					continue
				}
				x = d.V / 100
			}
			switch dc.Prop {
			case "ascent-override":
				f.asc = x
			case "descent-override":
				f.desc = x
			default:
				f.gap = x
			}
		}
	}
	if !hasFamily || !hasSrc {
		return nil
	}
	return f
}

// faceFamily parses the font-family descriptor: one family name, which
// may not be a generic family.
func faceFamily(v string) (string, bool) {
	g := css.Groups(css.Fields(v))
	if len(g) != 1 || len(g[0]) == 0 {
		return "", false
	}
	if q := g[0][0]; strings.HasPrefix(q, `"`) || strings.HasPrefix(q, `'`) {
		if len(g[0]) != 1 {
			return "", false
		}
		return css.Unquote(g[0][0]), true
	}
	if !validFamilies(v) {
		return "", false
	}
	if len(g[0]) == 1 {
		switch strings.ToLower(g[0][0]) {
		case "serif", "sans-serif", "monospace", "cursive", "fantasy", "system-ui", "math", "emoji", "fangsong",
			"ui-serif", "ui-sans-serif", "ui-monospace", "ui-rounded", "default", "inherit", "initial", "unset", "revert", "revert-layer":
			return "", false
		}
	}
	var words []string
	for _, w := range g[0] {
		words = append(words, css.Unescape(w))
	}
	return strings.Join(words, " "), true
}

// parseFontSrc parses the src descriptor. Sources that are not valid, or
// whose format or technology is not supported, are left out.
func parseFontSrc(v, base string) ([]fontSrc, bool) {
	var out []fontSrc
	for _, g := range css.Groups(css.Fields(v)) {
		if len(g) == 0 {
			continue
		}
		name, args, ok := css.Func(g[0])
		if !ok {
			continue
		}
		switch name {
		case "local":
			if len(g) != 1 {
				continue
			}
			if fam, ok := faceFamily(strings.TrimSpace(args)); ok {
				out = append(out, fontSrc{local: strings.ToLower(fam)})
			}
		case "url", "src":
			u, mods := css.URLModifiers("url(" + args + ")")
			okSrc := u != ""
			for _, h := range g[1:] {
				hn, ha, ok := css.Func(h)
				switch {
				case ok && hn == "format":
					okSrc = okSrc && supportedFormat(ha)
				case ok && hn == "tech":
					okSrc = okSrc && supportedTech(ha)
				default:
					okSrc = false
				}
			}
			if okSrc {
				// Fonts are CORS requests: anonymous unless the url() says
				// use-credentials.
				cors := ""
				if mods.CrossOrigin == "use-credentials" {
					cors = mods.CrossOrigin
				}
				out = append(out, fontSrc{url: WithCORS(resolveURL(base, u), cors), integrity: mods.Integrity, noCORS: mods.CrossOrigin == ""})
			}
		}
	}
	return out, len(out) > 0
}

// supportedFormat tells whether the font formats in a format() hint can
// be loaded. Several formats are a syntax of old browsers and not valid.
func supportedFormat(args string) bool {
	f := css.Fields(args)
	if len(f) != 1 {
		return false
	}
	switch strings.ToLower(css.Unquote(f[0])) {
	case "woff", "woff2", "truetype", "opentype", "collection", "woff-variations", "woff2-variations", "truetype-variations", "opentype-variations":
		return true
	}
	return false
}

// supportedTech tells whether all the font technologies of a tech() hint
// are supported. Color glyphs of COLR version 0 are drawn by the
// renderer, see internal/raster/color.go.
func supportedTech(args string) bool {
	groups := css.Groups(css.Fields(args))
	for _, g := range groups {
		if len(g) != 1 {
			return false
		}
		switch strings.ToLower(g[0]) {
		case "features-opentype", "variations", "color-colrv0", "palettes":
		default:
			return false
		}
	}
	return len(groups) > 0
}

// descRange parses a descriptor of one or two values, or auto.
func descRange(v string, one func(string) (float64, bool)) ([2]float64, bool) {
	if v == "auto" {
		return [2]float64{}, true
	}
	f := css.Fields(v)
	if len(f) == 0 || len(f) > 2 {
		return [2]float64{}, false
	}
	a, ok := one(f[0])
	if !ok {
		return [2]float64{}, false
	}
	b := a
	if len(f) == 2 {
		if b, ok = one(f[1]); !ok {
			return [2]float64{}, false
		}
	}
	if b < a {
		a, b = b, a
	}
	return [2]float64{a, b}, true
}

// stretchValue parses a value of font-stretch, in percent.
func stretchValue(x string) (float64, bool) {
	if p, ok := stretchKeywords[x]; ok {
		return p, true
	}
	if d, ok := css.EvalMath(x, nil); ok && d.Unit == "%" && d.V >= 0 {
		return d.V, true
	}
	return 0, false
}

var stretchKeywords = map[string]float64{
	"ultra-condensed": 50, "extra-condensed": 62.5, "condensed": 75, "semi-condensed": 87.5, "normal": 100,
	"semi-expanded": 112.5, "expanded": 125, "extra-expanded": 150, "ultra-expanded": 200,
}

// parseFaceStyle parses the font-style descriptor.
func parseFaceStyle(v string) (int, [2]float64, bool) {
	f := css.Fields(v)
	if len(f) == 0 {
		return 0, [2]float64{}, false
	}
	switch f[0] {
	case "auto":
		return fsNormal, [2]float64{}, len(f) == 1
	case "normal":
		return fsNormal, [2]float64{}, len(f) == 1
	case "italic":
		return fsItalic, [2]float64{}, len(f) == 1
	case "oblique":
		if len(f) == 1 {
			return fsOblique, [2]float64{14, 14}, true
		}
		r, ok := descRange(strings.Join(f[1:], " "), func(x string) (float64, bool) {
			d, ok := css.EvalMath(x, nil)
			if !ok || d.Unit != "deg" || d.V < -90 || d.V > 90 {
				return 0, false
			}
			return d.V, true
		})
		if !ok {
			return 0, [2]float64{}, false
		}
		return fsOblique, r, true
	}
	return 0, [2]float64{}, false
}

// parseUnicodeRange parses the unicode-range descriptor: U+26, U+0-7F,
// U+4?? and so on.
func parseUnicodeRange(v string) ([][2]rune, bool) {
	var out [][2]rune
	for _, part := range strings.Split(v, ",") {
		p := strings.ToUpper(strings.TrimSpace(part))
		if !strings.HasPrefix(p, "U+") {
			return nil, false
		}
		p = p[2:]
		lo, hi, isRange := strings.Cut(p, "-")
		var a, b int64
		if isRange {
			var err1, err2 error
			a, err1 = strconv.ParseInt(lo, 16, 32)
			b, err2 = strconv.ParseInt(hi, 16, 32)
			if err1 != nil || err2 != nil || len(lo) > 6 || len(hi) > 6 {
				return nil, false
			}
		} else {
			if len(p) == 0 || len(p) > 6 {
				return nil, false
			}
			q := strings.TrimRight(p, "?")
			if strings.Contains(q, "?") {
				return nil, false
			}
			n := len(p) - len(q)
			var err error
			if q != "" {
				a, err = strconv.ParseInt(q, 16, 32)
				if err != nil {
					return nil, false
				}
			}
			a <<= 4 * n
			b = a | (1<<(4*n) - 1)
		}
		if a > b {
			// An empty range is dropped.
			continue
		}
		b = min(b, 0x10ffff)
		if a > 0x10ffff {
			continue
		}
		out = append(out, [2]rune{rune(a), rune(b)})
	}
	if out == nil {
		out = [][2]rune{}
	}
	return out, true
}

// FontRequests returns the URLs of the font files that the last Render
// needed and that are not loaded yet.
func (d *Document) FontRequests() []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range d.faces {
		if !f.wanted || f.font != nil || f.failed {
			continue
		}
		d.advance(f, nil)
		if f.font != nil || f.failed {
			continue
		}
		u := f.srcs[f.cur].url
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	for _, c := range d.subDocs() {
		for _, u := range c.FontRequests() {
			if !seen[u] {
				seen[u] = true
				out = append(out, u)
			}
		}
	}
	return out
}

// SetFont hands in a font file that was requested; nil marks it as
// failed.
func (d *Document) SetFont(u string, data []byte) {
	for _, c := range d.subDocs() {
		c.SetFont(u, data)
	}
	if d.fontFiles == nil {
		d.fontFiles = map[string]*fontFile{}
	}
	ff := &fontFile{done: true}
	if data != nil {
		if out, err := webfont.Decode(data); err == nil {
			ff.data = out
			ff.digests = digestsOf(data)
		}
	}
	d.fontFiles[u] = ff
	d.fontCache = nil
	d.styles = nil
	d.svgs, d.svgLayers = nil, nil // SVG text may use the font
}

// advance moves to the first source of f that loaded, or that is not
// loaded yet; f fails when there is none.
func (d *Document) advance(f *fontFace, fonts FontSource) {
	for f.font == nil && !f.failed {
		if f.cur >= len(f.srcs) {
			f.failed = true
			return
		}
		s := f.srcs[f.cur]
		if s.url == "" {
			lf, ok := fonts.(LocalFonts)
			if ok && lf.HasLocal(s.local) {
				f.setFont(&WebFont{Local: s.local})
				return
			}
			if fonts == nil {
				return // asked again at the next Render
			}
			f.cur++
			continue
		}
		ff := d.fontFiles[s.url]
		if ff == nil || !ff.done {
			return
		}
		// An integrity() check of a font of another origin needs a
		// cross-origin() modifier, as CSS Values 5 has it.
		if ff.data == nil || s.integrity != "" && (!integrityMatches(s.integrity, ff.digests) || s.noCORS && !d.sameOrigin(s.url)) {
			f.cur++
			continue
		}
		f.info = webfont.ReadInfo(ff.data)
		f.setFont(&WebFont{Data: ff.data})
	}
}

func (f *fontFace) setFont(w *WebFont) {
	w.ID = "w" + strconv.FormatInt(fontIDs.Add(1), 10)
	w.Ranges, w.SizeAdjust, w.Ascent, w.Descent, w.LineGap = f.ranges, f.size, f.asc, f.desc, f.gap
	w.WeightRange, w.StretchRange, w.Features = f.weight, f.stretch, f.features
	w.Italic, w.Slanted, w.Oblique = f.style == fsItalic, f.style == fsOblique, f.angle
	if f.slantAxis() {
		// The angles of the slnt axis, which runs the other way.
		w.Slanted, w.Oblique = true, [2]float64{-f.info.SlantRange[1], -f.info.SlantRange[0]}
	}
	w.Variations = f.variations
	f.font = w
}

// slantAxis tells whether the face is a variable font that slants by
// its slnt axis, for font-style: auto.
func (f *fontFace) slantAxis() bool {
	return f.autoStyle && f.info.SlantRange != [2]float64{}
}

// weightRange is the weight range of the face: that of the descriptor,
// or of the font file for auto.
func (f *fontFace) weightRange() [2]float64 {
	if f.weight == [2]float64{} {
		if f.info.WeightRange != [2]float64{} {
			return f.info.WeightRange
		}
		if f.info.Weight > 0 {
			return [2]float64{float64(f.info.Weight), float64(f.info.Weight)}
		}
		return [2]float64{400, 400}
	}
	return f.weight
}

func (f *fontFace) stretchRange() [2]float64 {
	if f.stretch == [2]float64{} {
		if f.info.WidthRange != [2]float64{} {
			return f.info.WidthRange
		}
		if f.info.Width > 0 {
			return [2]float64{f.info.Width, f.info.Width}
		}
		return [2]float64{100, 100}
	}
	return f.stretch
}

// fontQuery is what the font matching looks for.
type fontQuery struct {
	weight  float64
	stretch float64
	style   int     // fsNormal, fsItalic or fsOblique
	angle   float64 // of oblique
	// obliqueOnly keeps italic from falling back to oblique faces.
	obliqueOnly bool
}

// webFamily returns the faces of the @font-face rules for family that
// match q, in the order to try them for a character, and whether there
// are rules for the family at all. Faces that are not loaded yet are
// marked as wanted and left out.
func (d *Document) webFamily(family string, q fontQuery, synth [2]bool, fonts FontSource) ([]*WebFont, bool) {
	family = familyKey(family)
	var cands []*fontFace
	for _, f := range d.fontFaces() {
		if f.family == family && (f.media == "" || css.MatchMedia(f.media, d.mediaEnv)) {
			cands = append(cands, f)
		}
	}
	if len(cands) == 0 {
		return nil, false
	}
	// The rules of later cascade layers count as later ones, and those in
	// none as the latest.
	if d.index != nil {
		slices.SortStableFunc(cands, func(a, b *fontFace) int {
			return d.index.rank(a.layer) - d.index.rank(b.layer)
		})
	}
	cands = matchStretch(cands, q.stretch)
	cands = matchStyle(cands, q)
	cands = matchWeight(cands, q.weight)
	out := []*WebFont{}
	// The last rule comes first.
	for i := len(cands) - 1; i >= 0; i-- {
		f := cands[i]
		f.wanted = true
		d.advance(f, fonts)
		if f.font == nil {
			continue
		}
		w := f.font
		// A variable font is not made bolder than its wght axis goes,
		// unless the font-weight descriptor limits it.
		axis := f.weight == [2]float64{} && f.info.WeightRange != [2]float64{}
		bold := synth[0] && q.weight >= 600 && f.weightRange()[1] < 600 && !axis
		italic := synth[1] && q.style != fsNormal && f.style == fsNormal && !f.info.Italic && !f.slantAxis()
		if bold || italic {
			k := [2]bool{bold, italic}
			if f.variants == nil {
				f.variants = map[[2]bool]*WebFont{}
			}
			v := f.variants[k]
			if v == nil {
				c := *w
				c.ID += map[bool]string{true: "b"}[bold] + map[bool]string{true: "i"}[italic]
				c.SynthBold, c.SynthItalic = bold, italic
				v = &c
				f.variants[k] = v
			}
			w = v
		}
		out = append(out, w)
	}
	return out, true
}

// keep returns the faces whose distance is the least.
func keep(fs []*fontFace, dist func(*fontFace) float64) []*fontFace {
	best := math.Inf(1)
	for _, f := range fs {
		best = min(best, dist(f))
	}
	var out []*fontFace
	for _, f := range fs {
		if dist(f) == best {
			out = append(out, f)
		}
	}
	return out
}

// rangeDist orders the values of ranges for a desired value v: the
// values from v toward the pivot first, then those away from it on the
// other side, as the font matching algorithm does for weight and
// stretch.
func rangeDist(r [2]float64, v float64, below bool) float64 {
	x := max(r[0], min(r[1], v))
	switch {
	case x == v:
		return 0
	case below == (x < v):
		return math.Abs(x - v)
	}
	return 10000 + math.Abs(x-v)
}

func matchStretch(fs []*fontFace, s float64) []*fontFace {
	return keep(fs, func(f *fontFace) float64 { return rangeDist(f.stretchRange(), s, s <= 100) })
}

func matchWeight(fs []*fontFace, w float64) []*fontFace {
	if w >= 400 && w <= 500 {
		// Weights up to 500 first, then lighter ones, then heavier.
		return keep(fs, func(f *fontFace) float64 {
			r := f.weightRange()
			x := max(r[0], min(r[1], w))
			switch {
			case x == w:
				return 0
			case x > w && x <= 500:
				return x - w
			case x < w:
				return 1000 + w - x
			}
			return 2000 + x - w
		})
	}
	return keep(fs, func(f *fontFace) float64 { return rangeDist(f.weightRange(), w, w < 400) })
}

func matchStyle(fs []*fontFace, q fontQuery) []*fontFace {
	return keep(fs, func(f *fontFace) float64 {
		st := f.style
		switch q.style {
		case fsItalic:
			if q.obliqueOnly {
				return [3]float64{fsItalic: 0, fsNormal: 1, fsOblique: 2}[st]
			}
			return [3]float64{fsItalic: 0, fsOblique: 1, fsNormal: 2}[st]
		case fsOblique:
			if st == fsOblique {
				return math.Abs(max(f.angle[0], min(f.angle[1], q.angle)) - q.angle)
			}
			return [3]float64{fsNormal: 1000, fsItalic: 2000}[st]
		}
		if st == fsOblique {
			return 1000 + math.Abs(max(f.angle[0], min(f.angle[1], 0)))
		}
		return [3]float64{fsNormal: 0, fsItalic: 2000}[st]
	})
}
