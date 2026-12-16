// Package raster paints a page into an image in software: with the Go fonts
// to test the engine and to render pages to PNG without Windows, or with the
// fonts of the computer. A Canvas paints for the screen.
package raster

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/engine"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"

	tsfont "github.com/go-text/typesetting/font"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

var (
	parseOnce sync.Once
	faces     map[string]*opentype.Font
)

func loadFonts() {
	faces = map[string]*opentype.Font{}
	for name, data := range map[string][]byte{
		"regular": goregular.TTF, "bold": gobold.TTF, "italic": goitalic.TTF,
		"bolditalic": gobolditalic.TTF, "mono": gomono.TTF, "monobold": gomonobold.TTF,
	} {
		f, err := opentype.Parse(data)
		if err != nil {
			panic(err)
		}
		faces[name] = f
	}
}

// Fonts is a FontSource with the Go fonts.
type Fonts struct {
	// Extra holds more fonts by lower case family name, such as the Ahem
	// font of the Web Platform Tests. A family listed here is used before
	// the Go fonts.
	Extra map[string]*opentype.Font
	// Aliased draws text without antialiasing, each pixel fully on or off,
	// which is how hinting snaps the square glyphs of Ahem in browsers.
	Aliased bool
	// families holds the installed font families by lower case name,
	// which Install adds to. A family listed here is used before the Go
	// fonts.
	families map[string][]installedFace
	// System are the fonts of the computer, which are used instead of the
	// Go fonts. Text in them is placed at fractions of a pixel.
	System *SystemFonts

	mu     sync.Mutex
	cache  map[string]*Font
	parsed map[*byte]*tsfont.Face // the web fonts, by their data
}

// Font is a face of the Go fonts at a size.
type Font struct {
	face             font.Face
	asc, desc, lineH float64
	xh               float64
	widths           map[string]float64
	aliased          bool
	chain            *chainFace // when other fonts draw some characters
	aspect           func(metric string) float64
	web              *engine.WebFont // of the first available font, when it is a web font
	ulPos, ulThick   float64         // where the first available font puts underlines
	ulOK             bool
	bases            map[string]float64 // the baselines of the BASE table of the first available font, in px
	primary          font.Face          // of the first available font
	// The OpenType fonts that the faces draw with, for their outlines;
	// goFace is the face of the Go font.
	sources map[font.Face]otSource
	goFace  font.Face
	fine    bool   // placed at fractions of a pixel
	fs      *Fonts // where it is from, and the description it was found by, see Scaled
	by      engine.FontDesc
}

// Underline implements engine.Underliner.
func (f *Font) Underline() (pos, thick float64, ok bool) { return f.ulPos, f.ulThick, f.ulOK }

// otUnderline returns where the font f at size puts underlines: from the
// baseline down to the top of the line, and how thick.
func otUnderline(f *opentype.Font, size float64) (pos, thick float64, ok bool) {
	p := f.PostTable()
	if p == nil || f.UnitsPerEm() == 0 {
		return 0, 0, false
	}
	scale := size / float64(f.UnitsPerEm())
	return -float64(p.UnderlinePosition) * scale, float64(p.UnderlineThickness) * scale, true
}

// Scaled implements engine.ScalableFont.
func (f *Font) Scaled(k float64) engine.Font {
	d := f.by
	d.Size = max(1, d.Size) * k
	return f.fs.Font(d)
}

// Baseline implements engine.Baseliner.
func (f *Font) Baseline(tag string) (float64, bool) {
	v, ok := f.bases[tag]
	return v, ok
}

// Ascent implements engine.Font.
func (f *Font) Ascent() float64 { return f.asc }

// Descent implements engine.Font.
func (f *Font) Descent() float64 { return f.desc }

// XHeight implements engine.XHeighter.
func (f *Font) XHeight() float64 { return f.xh }

// LineHeight implements engine.Font.
func (f *Font) LineHeight() float64 { return f.lineH }

// Width implements engine.Font.
func (f *Font) Width(s string) float64 {
	if w, ok := f.widths[s]; ok {
		return w
	}
	var w float64
	if f.shapes() {
		w = f.shapedWidth(keepJoiners(s), engine.Context{})
	} else {
		w = float64(font.MeasureString(f.face, dropIgnorable(f.dropSoftDots(s)))) / 64
	}
	if len(f.widths) < 100000 {
		f.widths[s] = w
	}
	return w
}

// HasGlyph implements engine.GlyphChecker.
func (f *Font) HasGlyph(r rune) bool {
	_, ok := f.face.GlyphAdvance(r)
	return ok
}

// dropIgnorable removes the invisible format characters, such as the zero
// width joiner, and the variation selectors, which the Go fonts lack and
// would draw as a box.
func dropIgnorable(s string) string {
	drop := func(r rune) bool { return ignorable(r) || variationSelector(r) }
	if !strings.ContainsFunc(s, drop) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if drop(r) {
			return -1
		}
		return r
	}, s)
}

// variationSelector tells whether r selects a variant of the character
// before it, which text that is not shaped leaves out.
func variationSelector(r rune) bool {
	return r >= 0xfe00 && r <= 0xfe0f || r >= 0xe0100 && r <= 0xe01ef || r >= 0x180b && r <= 0x180d || r == 0x180f
}

func ignorable(r rune) bool {
	return r >= 0x200b && r <= 0x200f || r >= 0x2060 && r <= 0x2064 || r == 0xfeff || r == 0x034f || r == 0x180e
}

// Font implements engine.FontSource.
func (fs *Fonts) Font(d engine.FontDesc) engine.Font {
	parseOnce.Do(loadFonts)
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if fs.cache == nil || len(fs.cache) > 20000 {
		fs.cache = map[string]*Font{}
	}
	mono := false
	// The fonts before the Go font, which draw the characters they have.
	type part struct {
		ot          *opentype.Font
		ts          *tsfont.Face
		w           *engine.WebFont // nil for an extra or installed font
		bold, slant bool            // to synthesize, for an installed font
		pal         *engine.Palette // of a web font
	}
	var parts []part
	var key strings.Builder
	addSystem := func(f *systemFace, bold, slant bool, w *engine.WebFont) {
		parts = append(parts, part{ts: fs.System.load(f), bold: bold, slant: slant, w: w})
		fmt.Fprintf(&key, "system:%p:%t:%t;", f, bold, slant)
	}
	generic := false
	for i, fam := range d.Family {
		if i < len(d.Web) && d.Web[i] != nil {
			for _, w := range d.Web[i] {
				if w.Data == nil {
					if f := fs.Extra[strings.ToLower(w.Local)]; f != nil {
						parts = append(parts, part{ot: f, w: w})
						key.WriteString(w.ID + ";")
					} else if fs.System != nil {
						if f, _, _, _ := fs.System.find(w.Local, d); f != nil {
							addSystem(f, w.SynthBold, w.SynthItalic, w)
							key.WriteString(w.ID + ";")
						}
					}
				} else if f := fs.webFont(w); f != nil {
					var pal *engine.Palette
					if i < len(d.Palettes) {
						pal = d.Palettes[i]
					}
					parts = append(parts, part{ts: f, w: w, pal: pal})
					key.WriteString(w.ID + ":" + pal.Key() + ";")
				}
			}
			continue
		}
		lf := strings.ToLower(fam)
		if strings.HasPrefix(lf, ".") {
			// The hidden system fonts of macOS, whose names start with a
			// dot, are not for pages: no installed font matches them.
			continue
		}
		if f := fs.Extra[lf]; f != nil {
			parts = append(parts, part{ot: f})
			key.WriteString("extra:" + lf + ";")
			continue
		}
		if fam := fs.families[lf]; fam != nil {
			f, bold, slant := matchInstalled(fam, d.Weight, d.Italic)
			parts = append(parts, part{ot: f.font, bold: bold, slant: slant})
			fmt.Fprintf(&key, "installed:%s:%p:%t:%t;", lf, f.font, bold, slant)
			continue
		}
		if fs.System != nil {
			f, bold, slant, gen := fs.System.find(fam, d)
			if f != nil {
				addSystem(f, bold, slant, nil)
			}
			if generic = gen; generic {
				break
			}
			continue
		}
		if lf == "monospace" || strings.Contains(lf, "mono") || strings.Contains(lf, "courier") || strings.Contains(lf, "consolas") {
			mono = true
			break
		}
		if lf == "serif" || lf == "sans-serif" || systemFamilies[lf] || strings.Contains(lf, "arial") || strings.Contains(lf, "helvetica") || strings.Contains(lf, "times") {
			break
		}
	}
	if fs.System != nil && !generic {
		if f, bold, slant, _ := fs.System.find("serif", d); f != nil {
			addSystem(f, bold, slant, nil)
		}
	}
	// The Go fonts have a regular and a bold face, which the font
	// matching picks above 500.
	bold := d.Weight > 500
	name := "regular"
	switch {
	case mono && bold:
		name = "monobold"
	case mono:
		name = "mono"
	case bold && d.Italic:
		name = "bolditalic"
	case bold:
		name = "bold"
	case d.Italic:
		name = "italic"
	}
	size := math.Max(1, d.Size)
	k := key.String() + "/" + name + "/" + strconv.FormatFloat(size, 'f', -1, 64)
	if len(parts) > 0 {
		k += "/" + d.Features + "/" + d.Variations + "/" + d.Lang + "/" + strconv.Itoa(d.Weight) + "/" + strconv.FormatFloat(d.Stretch, 'f', -1, 64) +
			"/" + strconv.FormatBool(d.Italic) + strconv.FormatFloat(d.Oblique, 'f', -1, 64) + "/" + strconv.FormatFloat(d.OpticalSize, 'f', -1, 64) +
			"/" + strconv.FormatBool(d.Upright)
	}
	if d.AdjustMetric != "" {
		k += "/" + d.AdjustMetric + strconv.FormatFloat(d.Adjust, 'f', -1, 64)
	}
	if d.Emoji != "" {
		k += "/" + d.Emoji
	}
	if f, ok := fs.cache[k]; ok {
		return f
	}
	// font-size-adjust scales each font so that its metric is the same.
	adjusted := func(sz float64, a float64) float64 {
		if d.AdjustMetric == "" || a <= 0 {
			return sz
		}
		return max(0.01, d.Adjust*size/a)
	}
	opts := &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull}
	goSize := adjusted(size, orDefault(d.AdjustMetric, otAspect(faces[name], d.AdjustMetric)))
	goFace, err := opentype.NewFace(faces[name], &opentype.FaceOptions{Size: goSize, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	// The first available font gives the metrics: the first whose
	// unicode-range has the space.
	var primary font.Face
	var primaryWeb *engine.WebFont
	var ulPos, ulThick float64
	var ulOK bool
	primarySize := goSize
	primaryAspect := func(m string) float64 { return orDefault(m, otAspect(faces[name], m)) }
	chain := chainFace{}
	sources := map[font.Face]otSource{}
	for _, p := range parts {
		o := *opts
		w := p.w
		if w != nil && w.SizeAdjust > 0 {
			o.Size = size * w.SizeAdjust
		}
		var asp func(string) float64
		if p.ts != nil {
			// What a system font has of a web font.
			if w == nil {
				w = &engine.WebFont{SynthBold: p.bold, SynthItalic: p.slant}
			}
			web := w
			asp = func(m string) float64 { return orDefault(m, tsAspect(p.ts, web, d, m)) }
		} else {
			asp = func(m string) float64 { return orDefault(m, otAspect(p.ot, m)) }
		}
		if d.AdjustMetric != "" {
			o.Size = adjusted(o.Size, asp(d.AdjustMetric))
		}
		var face font.Face
		if p.ts != nil {
			face = newTSFace(p.ts, w, d, p.pal, o.Size, fs.System != nil)
			w = p.w
		} else {
			ff, err := opentype.NewFace(p.ot, &o)
			if err != nil {
				continue
			}
			face = ff
			src := otSource{font: p.ot, size: o.Size}
			if w != nil && (w.SynthBold || w.SynthItalic) {
				face = synthFace{Face: ff, bold: w.SynthBold, italic: w.SynthItalic, size: o.Size}
				src.italic = w.SynthItalic
			} else if p.bold || p.slant {
				face = synthFace{Face: ff, bold: p.bold, italic: p.slant, size: o.Size}
				src.italic = p.slant
			}
			sources[face] = src
		}
		chain.faces = append(chain.faces, face)
		chain.webs = append(chain.webs, w)
		chain.sizes = append(chain.sizes, o.Size)
		if primary == nil && (w == nil || w.Covers(' ')) {
			primary, primaryWeb, primarySize, primaryAspect = face, w, o.Size, asp
			if p.ts != nil {
				if tf, ok := face.(*tsFace); ok {
					ulPos, ulThick, ulOK = tf.underline()
				}
			} else {
				ulPos, ulThick, ulOK = otUnderline(p.ot, o.Size)
			}
		}
	}
	chain.faces = append(chain.faces, goFace)
	chain.webs = append(chain.webs, nil)
	chain.sizes = append(chain.sizes, goSize)
	if primary == nil {
		primary = goFace
		ulPos, ulThick, ulOK = otUnderline(faces[name], goSize)
	}
	chain.primary, chain.emoji = primary, d.Emoji
	var face font.Face = goFace
	if fs.System != nil {
		sys, found := fs.System, map[rune]font.Face{}
		made := map[*systemFace]font.Face{}
		chain.fallback = func(r rune) font.Face {
			face, ok := found[r]
			if !ok {
				if f, bold, slant := sys.fallback(r, d); f != nil {
					if face = made[f]; face == nil {
						face = newTSFace(sys.load(f), &engine.WebFont{SynthBold: bold, SynthItalic: slant}, d, nil, size, true)
						made[f] = face
					}
				}
				found[r] = face
			}
			return face
		}
	}
	if len(chain.faces) > 1 {
		face = chain
	}
	face = blankSpaces{face, fixed.Int26_6(size * 64)}
	sources[goFace] = otSource{font: faces[name], size: goSize}
	f := &Font{face: face, widths: map[string]float64{}, aliased: fs.Aliased, aspect: primaryAspect, sources: sources, goFace: goFace, fs: fs, by: d}
	f.asc, f.desc, f.lineH = faceMetrics(primary, primaryWeb, primarySize)
	f.xh = float64(primary.Metrics().XHeight) / 64
	f.web = primaryWeb
	f.fine = fs.System != nil
	f.primary = primary
	f.ulPos, f.ulThick, f.ulOK = ulPos, ulThick, ulOK
	if primaryWeb != nil && primaryWeb.Data != nil {
		if bt := baseTable(primaryWeb.Data); bt != nil {
			f.bases = map[string]float64{}
			for tag, v := range bt {
				f.bases[tag] = v * primarySize
			}
		}
	}
	if len(chain.faces) > 1 {
		f.chain = &chain
	}
	fs.cache[k] = f
	return f
}

// systemFamilies are the other generic families, which the Go fonts
// stand in for, as the installed fonts do on Windows.
var systemFamilies = map[string]bool{
	"cursive": true, "fantasy": true,
	"system-ui": true, "ui-sans-serif": true, "ui-serif": true, "ui-rounded": true,
	"-apple-system": true, "blinkmacsystemfont": true,
}

// faceMetrics returns the ascent, descent and normal line height of a
// face of the size adj, with the overrides of its web font.
func faceMetrics(face font.Face, w *engine.WebFont, adj float64) (asc, desc, lineH float64) {
	m := face.Metrics()
	asc, desc, lineH = float64(m.Ascent)/64, float64(m.Descent)/64, float64(m.Height)/64
	if w != nil {
		gap := lineH - asc - desc
		if w.Ascent >= 0 {
			asc = w.Ascent * adj
		}
		if w.Descent >= 0 {
			desc = w.Descent * adj
		}
		if w.LineGap >= 0 {
			gap = w.LineGap * adj
		}
		// The line height is rounded as a whole, not as the sum of the
		// rounded parts: 25%, 12.5% and 12.5% of 100px make 50px.
		lineH = math.Round(asc + desc + gap)
		asc, desc = math.Round(asc), math.Round(desc)
	}
	// The normal line height is never less than the content area.
	return asc, desc, max(lineH, asc+desc)
}

// TextExtent implements engine.FallbackMetrics.
func (f *Font) TextExtent(text string, above, below float64) (float64, float64) {
	if f.chain == nil {
		return above, below
	}
	var seen font.Face
	for _, r := range text {
		face := f.chain.pick(r)
		if face == f.chain.primary || face == seen || r <= ' ' {
			continue
		}
		seen = face
		var w *engine.WebFont
		sz := 0.0
		for i, c := range f.chain.faces {
			if c == face {
				w, sz = f.chain.webs[i], f.chain.sizes[i]
			}
		}
		a, d, lh := faceMetrics(face, w, sz)
		hl := (lh - a - d) / 2
		above, below = max(above, a+hl), max(below, d+hl)
	}
	return above, below
}

// webFont returns the parsed font of a web font, or nil when it cannot
// be drawn.
func (fs *Fonts) webFont(w *engine.WebFont) *tsfont.Face {
	if fs.parsed == nil || len(fs.parsed) > 64 {
		fs.parsed = map[*byte]*tsfont.Face{}
	}
	k := &w.Data[0]
	if f, ok := fs.parsed[k]; ok {
		return f
	}
	f := parseTS(w.Data)
	fs.parsed[k] = f
	return f
}

// HasLocal implements engine.LocalFonts: the extra fonts are installed.
func (fs *Fonts) HasLocal(name string) bool {
	if fs.Extra[strings.ToLower(name)] != nil {
		return true
	}
	if fs.System == nil {
		return false
	}
	f, _, _, generic := fs.System.find(name, engine.FontDesc{Weight: 400})
	return f != nil && !generic
}

// blankSpaces draws the Unicode spaces that Face lacks as blanks of their
// usual width, as browsers do with a fallback font.
type blankSpaces struct {
	font.Face
	em fixed.Int26_6
}

// spaceFrac is the width of the Unicode spaces in em.
var spaceFrac = map[rune][2]int{
	0x2000: {1, 2}, 0x2001: {1, 1}, 0x2002: {1, 2}, 0x2003: {1, 1}, 0x2004: {1, 3},
	0x2005: {1, 4}, 0x2006: {1, 6}, 0x2009: {1, 5}, 0x200A: {1, 10}, 0x202F: {1, 5},
	0x205F: {2, 9}, 0x3000: {1, 1}, 0x1680: {1, 2},
}

// spaceWidth returns the width of the space character r, or 0 when r is
// not one.
func (f blankSpaces) spaceWidth(r rune) fixed.Int26_6 {
	switch r {
	case 0x2007: // figure space
		if a, ok := f.Face.GlyphAdvance('0'); ok {
			return a
		}
	case 0x2008: // punctuation space
		if a, ok := f.Face.GlyphAdvance('.'); ok {
			return a
		}
	}
	if q, ok := spaceFrac[r]; ok {
		return f.em * fixed.Int26_6(q[0]) / fixed.Int26_6(q[1])
	}
	return 0
}

func (f blankSpaces) blank(r rune) (fixed.Int26_6, bool) {
	if r < 0x2000 && r != 0x1680 {
		return 0, false
	}
	if _, ok := f.Face.GlyphAdvance(r); ok {
		return 0, false
	}
	w := f.spaceWidth(r)
	return w, w > 0
}

// wide tells whether r is a wide character of East Asian scripts: when
// the font lacks it, its missing glyph is 1em wide, as in the fonts that
// have it.
func (f blankSpaces) wide(r rune) bool {
	if !(r >= 0x1100 && r <= 0x115f || r >= 0x2e80 && r <= 0xa4cf || r >= 0xac00 && r <= 0xd7a3 ||
		r >= 0xf900 && r <= 0xfaff || r >= 0xfe30 && r <= 0xfe4f || r >= 0xff00 && r <= 0xff60 ||
		r >= 0xffe0 && r <= 0xffe6 || r >= 0x20000 && r <= 0x3fffd) {
		return false
	}
	_, ok := f.Face.GlyphAdvance(r)
	return !ok
}

var emptyMask = image.NewAlpha(image.Rect(0, 0, 1, 1))

// hyphen draws the hyphens that the font lacks as a hyphen-minus.
func (f blankSpaces) hyphen(r rune) rune {
	if r == 0x2010 || r == 0x2011 {
		if _, ok := f.Face.GlyphAdvance(r); !ok {
			return '-'
		}
	}
	return r
}

func (f blankSpaces) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	if w, ok := f.blank(r); ok {
		return image.Rectangle{}, emptyMask, image.Point{}, w, true
	}
	r = f.hyphen(r)
	dr, m, mp, adv, ok := f.Face.Glyph(dot, r)
	if f.wide(r) {
		adv = f.em
	}
	return dr, m, mp, adv, ok
}

func (f blankSpaces) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	if w, ok := f.blank(r); ok {
		return fixed.Rectangle26_6{}, w, true
	}
	b, adv, ok := f.Face.GlyphBounds(f.hyphen(r))
	if f.wide(r) {
		adv = f.em
	}
	return b, adv, ok
}

func (f blankSpaces) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	if w, ok := f.blank(r); ok {
		return w, true
	}
	if f.wide(r) {
		return f.em, true
	}
	return f.Face.GlyphAdvance(f.hyphen(r))
}

// chainFace draws each character with the first of faces that has it,
// within the unicode-range of its web font. The last face draws the
// characters that none has.
type chainFace struct {
	primary font.Face // for the metrics
	faces   []font.Face
	webs    []*engine.WebFont // of faces, nil for those that are not web fonts
	sizes   []float64         // of faces, in pixels
	// fallback returns a face of another font that has a character, or
	// nil; it is nil itself when there are no other fonts.
	fallback func(rune) font.Face
	emoji    string // font-variant-emoji, see engine.FontDesc
}

// pickNext is pick for the character r followed by next: of an emoji,
// the first face that draws it in the presentation asked for, by a
// variation selector, font-variant-emoji or else Unicode, is picked.
func (f chainFace) pickNext(r, next rune) font.Face {
	face := f.pick(r)
	var color bool
	switch {
	case next == 0xfe0f:
		color = true
	case next == 0xfe0e:
	case !inRanges(emojiRanges, r):
		return face
	case f.emoji == "emoji":
		color = true
	case f.emoji == "text":
	default:
		color = inRanges(emojiPresentationRanges, r)
	}
	if t, ok := face.(*tsFace); ok && t.colored(r) == color || !ok && !color {
		return face
	}
	for i, c := range f.faces {
		if w := f.webs[i]; w != nil && !w.Covers(r) {
			continue
		}
		if t, ok := c.(*tsFace); ok && t.has(r) && t.colored(r) == color {
			return c
		}
		if _, ok := c.(*tsFace); !ok && !color {
			if _, ok := c.GlyphAdvance(r); ok {
				return c
			}
		}
	}
	return face
}

// inRanges tells whether r is in one of the sorted ranges.
func inRanges(ranges [][2]rune, r rune) bool {
	i := sort.Search(len(ranges), func(i int) bool { return ranges[i][1] >= r })
	return i < len(ranges) && ranges[i][0] <= r
}

func (f chainFace) pick(r rune) font.Face {
	var first font.Face
	for i, face := range f.faces {
		if w := f.webs[i]; w != nil && !w.Covers(r) {
			continue
		}
		if r < ' ' {
			return face
		}
		if _, ok := face.GlyphAdvance(r); ok {
			return face
		}
		if r == 0xa0 && f.webs[i] != nil {
			// The shaper draws it as the space.
			if _, ok := face.GlyphAdvance(' '); ok {
				return face
			}
		}
		if first == nil {
			first = face
		}
	}
	if f.fallback != nil && r >= ' ' && !ignorable(r) {
		if face := f.fallback(r); face != nil {
			return face
		}
	}
	// None has it: the missing glyph of the first.
	return first
}

func (f chainFace) Close() error { return nil }

func (f chainFace) Metrics() font.Metrics { return f.primary.Metrics() }

func (f chainFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	return f.pick(r).Glyph(dot, r)
}

func (f chainFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	return f.pick(r).GlyphBounds(r)
}

func (f chainFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	return f.pick(r).GlyphAdvance(r)
}

func (f chainFace) Kern(r0, r1 rune) fixed.Int26_6 {
	if a, b := f.pick(r0), f.pick(r1); a == b {
		return a.Kern(r0, r1)
	}
	return 0
}

// synthFace makes the glyphs of a face bold or slanted, as browsers do
// for a face that is not bold or italic itself. The advances stay.
type synthFace struct {
	font.Face
	bold, italic bool
	size         float64
}

// skew is the slant of a synthesized italic: a quarter of the height.
const skew = 0.25

// synthSlant is the slant of a synthesized italic for d: skew, or that
// of the angle of font-style: oblique other than the default 14 degrees.
func synthSlant(d engine.FontDesc) float64 {
	if !d.Italic || d.Oblique == 0 || d.Oblique == 14 {
		return skew
	}
	return math.Tan(d.Oblique * math.Pi / 180)
}

func (f synthFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	dr, m, mp, adv, ok := f.Face.Glyph(dot, r)
	if !ok || dr.Empty() {
		return dr, m, mp, adv, ok
	}
	src := image.NewAlpha(dr)
	draw.Draw(src, dr, m, mp, draw.Src)
	if f.italic {
		base := float64(dot.Y) / 64
		lo := int(math.Floor((base - float64(dr.Max.Y)) * skew))
		hi := int(math.Ceil((base - float64(dr.Min.Y)) * skew))
		nr := image.Rect(dr.Min.X+lo, dr.Min.Y, dr.Max.X+hi, dr.Max.Y)
		dst := image.NewAlpha(nr)
		for y := nr.Min.Y; y < nr.Max.Y; y++ {
			sh := (base - float64(y) - 0.5) * skew
			for x := nr.Min.X; x < nr.Max.X; x++ {
				sx := float64(x) - sh
				x0 := int(math.Floor(sx))
				t := sx - float64(x0)
				a := float64(src.AlphaAt(x0, y).A)*(1-t) + float64(src.AlphaAt(x0+1, y).A)*t
				dst.SetAlpha(x, y, color.Alpha{A: uint8(math.Round(a))})
			}
		}
		src, dr = dst, nr
	}
	if f.bold {
		// Widened by about a 24th of the size, as FreeType emboldens.
		k := max(1, int(math.Round(f.size/24)))
		nr := image.Rect(dr.Min.X, dr.Min.Y, dr.Max.X+k, dr.Max.Y)
		dst := image.NewAlpha(nr)
		for y := nr.Min.Y; y < nr.Max.Y; y++ {
			for x := nr.Min.X; x < nr.Max.X; x++ {
				var a uint8
				for i := 0; i <= k; i++ {
					a = max(a, src.AlphaAt(x-i, y).A)
				}
				dst.SetAlpha(x, y, color.Alpha{A: a})
			}
		}
		src, dr = dst, nr
	}
	return dr, src, dr.Min, adv, true
}

func rgba(c css.Color) color.NRGBA { return color.NRGBA{c.R, c.G, c.B, c.A} }

// Paint draws a page into a new image of w x h pixels, scrolled to sy.
func Paint(p *engine.Page, w, h int, sy float64) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(rgba(p.Background)), image.Point{}, draw.Src)
	paintOps(dst, p.Ops, 0, sy)
	return dst
}

// DrawOps implements engine.OpDrawer.
func (fs *Fonts) DrawOps(ops []engine.Op, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	paintOps(dst, ops, 0, 0)
	return dst
}

func paintOps(dst *image.RGBA, ops []engine.Op, sx0, sy0 float64) {
	paintOpsAt(dst, ops, sx0, sy0, 0, 0)
}

// paintOpsAt is paintOps with the fixed operations scrolled to fx0, fy0
// rather than drawn where the viewport is.
func paintOpsAt(dst *image.RGBA, ops []engine.Op, sx0, sy0, fx0, fy0 float64) {
	var sx, sy float64
	// A clip to a polygon draws into a layer of its own, which is put on
	// the one below through the polygon when the clip ends. A layer has
	// 16 bits a channel, so that what is drawn in it looks the same as
	// when drawn straight on the page.
	type canvas interface {
		draw.Image
		SubImage(image.Rectangle) image.Image
	}
	type clip struct {
		r       image.Rectangle
		layer   canvas // nil: draws into the layer below
		mask    *image.Alpha
		alpha   uint8           // a layer of OpLayer, put on the one below with this opacity
		blur    float64         // the blur radius of a layer of OpLayer
		blend   string          // the blend mode of a layer of OpLayer, "" for normal
		filters []engine.Filter // the filters of a layer of OpLayer
		cmask   *engine.Mask    // the clip-path and mask of a layer of OpLayer
		sx, sy  float64         // the scroll position of a layer of OpLayer
		ox, oy  float64         // where the pixel at (0, 0) of a layer of OpLayer is on the page
		group   bool            // a layer of OpLayer or OpMask, the root of the backdrop of those in it
		copied  bool            // a layer of a polygon clip, which starts as a copy of the one below
		isolate bool            // a layer of OpLayer that isolates only, part of the backdrop of those in it
	}
	clips := []clip{{r: dst.Bounds(), layer: dst}}
	target := func() canvas {
		for i := len(clips) - 1; ; i-- {
			if clips[i].layer != nil {
				return clips[i].layer
			}
		}
	}
	cur := func() draw.Image {
		return target().SubImage(clips[len(clips)-1].r).(draw.Image)
	}
	toRect := func(r engine.Rect) image.Rectangle {
		return image.Rect(int(math.Floor(r.X-sx)), int(math.Floor(r.Y-sy)), int(math.Ceil(r.X+r.W-sx)), int(math.Ceil(r.Y+r.H-sy)))
	}
	for i, op := range ops {
		sx, sy = sx0, sy0
		if op.Fixed {
			sx, sy = fx0, fy0
		}
		switch op.Kind {
		case engine.OpClip:
			c := clip{r: toRect(op.R).Intersect(clips[len(clips)-1].r)}
			if len(op.Pts) >= 3 && !c.r.Empty() {
				// A copy of what is below, so that what blends or
				// filters a backdrop in it sees that.
				l := image.NewRGBA64(c.r)
				copyBelow(l, target())
				c.layer, c.copied = l, true
				c.mask = image.NewAlpha(c.r)
				var pts [][2]float64
				for _, p := range op.Pts {
					pts = append(pts, [2]float64{p.X - sx, p.Y - sy})
				}
				path(c.mask, pts, nil, color.NRGBA{A: 255}, false)
			}
			clips = append(clips, c)
		case engine.OpMask:
			// Drawn into a layer, whose alpha becomes the mask at
			// OpMaskEnd.
			r := toRect(op.R).Intersect(clips[len(clips)-1].r)
			clips = append(clips, clip{r: r, layer: image.NewRGBA64(r), group: true})
		case engine.OpMaskEnd:
			c := &clips[len(clips)-1]
			if c.layer != nil && c.mask == nil {
				c.mask = image.NewAlpha(c.r)
				for y := c.r.Min.Y; y < c.r.Max.Y; y++ {
					for x := c.r.Min.X; x < c.r.Max.X; x++ {
						_, _, _, a := c.layer.At(x, y).RGBA()
						c.mask.Pix[c.mask.PixOffset(x, y)] = uint8(a >> 8)
					}
				}
				c.layer = image.NewRGBA64(c.r)
			}
		case engine.OpUnclip:
			if len(clips) > 1 {
				c := clips[len(clips)-1]
				clips = clips[:len(clips)-1]
				if c.copied {
					throughMask(target(), c.r, c.layer.(*image.RGBA64), c.mask)
				} else if c.layer != nil {
					draw.DrawMask(target(), c.r, c.layer, c.r.Min, c.mask, c.r.Min, draw.Over)
				}
			}
		case engine.OpLayer:
			r := clips[len(clips)-1].r
			if op.Radius > 0 {
				r = toRect(op.R).Intersect(r)
			}
			if op.Mask != nil && len(op.Filters) == 0 {
				// Only where the mask shows anything.
				if b, ok := op.Mask.Bounds(); ok {
					b.X, b.Y = b.X-1, b.Y-1
					b.W, b.H = b.W+2, b.H+2
					r = toRect(b).Intersect(r)
				}
			}
			if len(op.Backdrop) == 0 && op.Radius == 0 && (op.Mask == nil || len(op.Filters) > 0) {
				// Only where what is in it draws, and the filters reach
				// from there: a small filtered box does not filter the
				// whole viewport.
				if b, ok := filteredBounds(ops, i, sx, sy); ok {
					r = r.Inset(-engine.FilterMargin(op.Filters)).Intersect(b)
				} else if m := engine.FilterMargin(op.Filters); m > 0 {
					r = r.Inset(-m)
				}
			} else if m := engine.FilterMargin(op.Filters); m > 0 {
				// What is clipped away, also by the edge of the page,
				// can be blurred or shadowed into view.
				r = r.Inset(-m)
			}
			a := uint8(math.Round(max(0, min(1, op.Width)) * 255))
			c := clip{r: r, layer: image.NewRGBA64(r), alpha: a, blur: op.Radius, filters: op.Filters, cmask: op.Mask, sx: sx, sy: sy, ox: sx, oy: sy, group: !op.Isolate, isolate: op.Isolate}
			if op.Text != "normal" {
				c.blend = op.Text
			}
			if len(op.Backdrop) > 0 {
				// What is below, from the layers since the last group,
				// filtered, in the box.
				area := toRect(op.R).Intersect(clips[len(clips)-1].r)
				root := len(clips) - 1
				for root > 0 && !clips[root].group {
					root--
				}
				var below []backdropLayer
				for i, k := range clips[root:] {
					if k.copied && len(below) > 0 {
						// It has the one below, which it copied.
						below = below[:len(below)-1]
					}
					if k.layer != nil && (i == 0 || k.mask != nil || k.isolate) {
						below = append(below, backdropLayer{k.layer, k.mask})
					}
				}
				var pts [][2]float64
				for _, p := range op.Pts {
					pts = append(pts, [2]float64{p.X - sx, p.Y - sy})
				}
				backdrop(c.layer.(*image.RGBA64), area, below, pts, op.Backdrop, sx, sy)
			}
			clips = append(clips, c)
		case engine.OpLayerEnd:
			if len(clips) > 1 {
				c := clips[len(clips)-1]
				clips = clips[:len(clips)-1]
				if c.blur > 0 {
					blurLayer(c.layer.(*image.RGBA64), c.blur)
				}
				if len(c.filters) > 0 {
					filterLayer(c.layer.(*image.RGBA64), c.filters, c.ox, c.oy)
				}
				var mask image.Image = image.NewUniform(color.Alpha{A: c.alpha})
				if c.cmask != nil {
					m := maskOf(c.layer.(*image.RGBA64).Rect, c.cmask, c.sx, c.sy, sx0, sy0, c.alpha)
					if c.blend != "" {
						// Masked first, then blended.
						l := c.layer.(*image.RGBA64)
						masked := image.NewRGBA64(l.Rect)
						draw.DrawMask(masked, l.Rect, l, l.Rect.Min, m, l.Rect.Min, draw.Src)
						c.layer = masked
					} else {
						mask = m
					}
				}
				r := c.r.Intersect(clips[len(clips)-1].r)
				if c.alpha > 0 && c.blend != "" {
					blendOnto(target(), r, c.layer.(*image.RGBA64), c.blend, float64(c.alpha)/255)
				} else if c.alpha > 0 {
					overLayer(target(), r, c.layer.(*image.RGBA64), mask)
				}
			}
		case engine.OpFill:
			if op.Radius > 0 {
				path(cur(), roundRect(op.R, op.Radius, sx, sy), nil, rgba(op.Color), false)
				continue
			}
			r := image.Rect(int(math.Round(op.R.X-sx)), int(math.Round(op.R.Y-sy)), int(math.Round(op.R.X+op.R.W-sx)), int(math.Round(op.R.Y+op.R.H-sy)))
			draw.Draw(cur(), r, image.NewUniform(rgba(op.Color)), image.Point{}, draw.Over)
		case engine.OpPoly:
			var pts [][2]float64
			for _, p := range op.Pts {
				pts = append(pts, [2]float64{p.X - sx, p.Y - sy})
			}
			var hole [][2]float64
			for _, p := range op.Hole {
				hole = append(hole, [2]float64{p.X - sx, p.Y - sy})
			}
			var more [][][2]float64
			for _, poly := range op.More {
				var m [][2]float64
				for _, p := range poly {
					m = append(m, [2]float64{p.X - sx, p.Y - sy})
				}
				more = append(more, m)
			}
			// Aliased, like GDI's Polygon, unless smooth: the sides of a
			// border then meet without a seam that lets the background
			// show through.
			path(cur(), pts, hole, rgba(op.Color), !op.Smooth, more...)
		case engine.OpEllipse:
			outer := ellipse(op.R, sx, sy)
			var inner [][2]float64
			if op.Width > 0 {
				in := engine.Rect{X: op.R.X + op.Width, Y: op.R.Y + op.Width, W: op.R.W - 2*op.Width, H: op.R.H - 2*op.Width}
				if in.W > 0 && in.H > 0 {
					inner = ellipse(in, sx, sy)
				}
			}
			path(cur(), outer, inner, rgba(op.Color), false)
		case engine.OpStroke:
			outer := roundRect(op.R, op.Radius, sx, sy)
			in := engine.Rect{X: op.R.X + op.Width, Y: op.R.Y + op.Width, W: op.R.W - 2*op.Width, H: op.R.H - 2*op.Width}
			var inner [][2]float64
			if in.W > 0 && in.H > 0 {
				inner = roundRect(in, math.Max(0, op.Radius-op.Width), sx, sy)
			}
			path(cur(), outer, inner, rgba(op.Color), false)
		case engine.OpText:
			f, ok := op.Font.(*Font)
			if !ok {
				continue
			}
			if op.Rot%4 != 0 || op.ScaleX > 0 {
				drawTurned(cur(), f, op, sx, sy)
				continue
			}
			drawText(cur(), f, op, sx, sy)
		case engine.OpImage:
			// Rounded like fills, so an image lines up with boxes.
			r := image.Rect(int(math.Round(op.R.X-sx)), int(math.Round(op.R.Y-sy)), int(math.Round(op.R.X+op.R.W-sx)), int(math.Round(op.R.Y+op.R.H-sy)))
			if r.Empty() || !r.Overlaps(clips[len(clips)-1].r) {
				continue
			}
			if b := op.Img.Bounds(); b.Dx() == r.Dx() && b.Dy() == r.Dy() {
				draw.Draw(cur(), r, op.Img, b.Min, draw.Over)
				continue
			}
			if op.Pixelated {
				xdraw.NearestNeighbor.Scale(cur(), r, op.Img, op.Img.Bounds(), xdraw.Over, nil)
				continue
			}
			xdraw.ApproxBiLinear.Scale(cur(), r, op.Img, op.Img.Bounds(), xdraw.Over, nil)
		}
	}
}

// path fills a polygon, with an optional hole; aliased sets each pixel
// that is at least half covered.
func path(dst draw.Image, pts, hole [][2]float64, c color.NRGBA, aliased bool, more ...[][2]float64) {
	b := dst.Bounds()
	if len(pts) < 3 || b.Empty() {
		return
	}
	minX, minY, maxX, maxY := pts[0][0], pts[0][1], pts[0][0], pts[0][1]
	for _, p := range pts {
		minX, maxX = math.Min(minX, p[0]), math.Max(maxX, p[0])
		minY, maxY = math.Min(minY, p[1]), math.Max(maxY, p[1])
	}
	for _, m := range more {
		for _, p := range m {
			minX, maxX = math.Min(minX, p[0]), math.Max(maxX, p[0])
			minY, maxY = math.Min(minY, p[1]), math.Max(maxY, p[1])
		}
	}
	r := image.Rect(int(math.Floor(minX)), int(math.Floor(minY)), int(math.Ceil(maxX)), int(math.Ceil(maxY))).Intersect(b)
	if r.Empty() {
		return
	}
	ox, oy := float64(int(math.Floor(minX))), float64(int(math.Floor(minY)))
	w, h := int(math.Ceil(maxX))-int(math.Floor(minX)), int(math.Ceil(maxY))-int(math.Floor(minY))
	if w <= 0 || h <= 0 || w > 20000 || h > 50000 {
		return
	}
	all := append([][][2]float64{pts}, more...)
	if len(hole) >= 3 {
		all = append(all, hole)
	}
	// The rows between the corners of a box are all the same: only the
	// first of them is rasterized. Rows from, with n the same after it.
	from, n := sameRows(all, oy, h)
	z := vector.NewRasterizer(w, h-n)
	if !aliased {
		// In floating point, as the engine draws shadows.
		z = engine.NewRasterizer(w, h-n)
	}
	add := func(ps [][2]float64, reverse bool) {
		for i := range ps {
			p := ps[i]
			if reverse {
				p = ps[len(ps)-1-i]
			}
			x, y := float32(p[0]-ox), p[1]-oy
			if y > float64(from) {
				y -= float64(n)
			}
			if i == 0 {
				z.MoveTo(x, float32(y))
			} else {
				z.LineTo(x, float32(y))
			}
		}
		z.ClosePath()
	}
	add(pts, false)
	for _, m := range more {
		if len(m) >= 3 {
			add(m, false)
		}
	}
	if len(hole) >= 3 {
		// Same direction as the outer path: the even-odd effect comes
		// from drawing the hole reversed under the non-zero rule.
		add(hole, true)
	}
	mask := image.NewAlpha(z.Bounds())
	z.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	if aliased {
		for i, v := range mask.Pix {
			if v >= 128 {
				mask.Pix[i] = 255
			} else {
				mask.Pix[i] = 0
			}
		}
	}
	src := image.NewUniform(c)
	// The mask of a clip, which is new.
	clip, _ := dst.(*image.Alpha)
	x0, y0 := int(ox), int(oy)
	// part draws the rows y to y1 of the shape, from row my of the mask.
	part := func(m *image.Alpha, y, y1, my int) {
		pr := image.Rect(r.Min.X, y0+y, r.Max.X, y0+y1).Intersect(r)
		mp := image.Pt(pr.Min.X-x0, my+pr.Min.Y-y0-y)
		switch {
		case pr.Empty():
		case clip != nil:
			fillMask(clip, pr, m, mp)
		default:
			draw.DrawMask(dst, pr, src, image.Point{}, m, mp, draw.Over)
		}
	}
	if n == 0 {
		part(mask, 0, h, 0)
		return
	}
	part(mask, 0, from, 0)
	part(mask, from+n+1, h, from+1)
	if clip != nil {
		part(&image.Alpha{Pix: mask.Pix[from*mask.Stride:], Rect: image.Rect(0, 0, w, n+1)}, from, from+n+1, 0)
		return
	}
	// The same rows, one piece for each coverage that is not zero.
	row := mask.Pix[from*mask.Stride:][:w]
	for a := 0; a < w; {
		b := a + 1
		solid := row[a] == 255
		for b < w && row[b] != 0 == (row[a] != 0) && (row[b] == 255) == solid {
			b++
		}
		pr := image.Rect(x0+a, y0+from, x0+b, y0+from+n+1).Intersect(r)
		switch {
		case row[a] == 0 || pr.Empty():
		case solid && c.A == 255:
			draw.Draw(dst, pr, src, image.Point{}, draw.Src)
		default:
			// A mask of one row, repeated by its stride of 0.
			m := &image.Alpha{Pix: row, Rect: image.Rect(0, 0, w, n+1)}
			draw.DrawMask(dst, pr, src, image.Point{}, m, image.Pt(pr.Min.X-x0, 0), draw.Over)
		}
		a = b
	}
}

// sameRows finds the most rows of a shape of h rows, whose first is at oy,
// that only vertical lines cross, so that they are covered the same. It
// returns the first of them and how many follow it; 0, 0 when they are too
// few to gain from.
func sameRows(shapes [][][2]float64, oy float64, h int) (from, n int) {
	if h < 16 {
		return 0, 0
	}
	// The rows with a corner or a line that is not vertical.
	used := make([]bool, h)
	for _, ps := range shapes {
		for i, p := range ps {
			q := ps[(i+1)%len(ps)]
			a, b := p[1]-oy, q[1]-oy
			if a > b {
				a, b = b, a
			}
			y0, y1 := max(0, int(math.Ceil(a))-1), min(h-1, int(math.Floor(b)))
			if p[0] != q[0] {
				for y := y0; y <= y1; y++ {
					used[y] = true
				}
			} else if y0 < h && y1 >= 0 {
				used[y0], used[y1] = true, true
			}
		}
	}
	for y := 0; y < h; {
		e := y
		for e < h && !used[e] {
			e++
		}
		if e-y-1 > n {
			from, n = y, e-y-1
		}
		y = e + 1
	}
	if n < 8 {
		return 0, 0
	}
	return from, n
}

func ellipse(r engine.Rect, sx, sy float64) [][2]float64 {
	cx, cy := r.X+r.W/2-sx, r.Y+r.H/2-sy
	n := 32
	pts := make([][2]float64, n)
	for i := range n {
		a := 2 * math.Pi * float64(i) / float64(n)
		pts[i] = [2]float64{cx + math.Cos(a)*r.W/2, cy + math.Sin(a)*r.H/2}
	}
	return pts
}

func roundRect(r engine.Rect, rad, sx, sy float64) [][2]float64 {
	x0, y0, x1, y1 := r.X-sx, r.Y-sy, r.X+r.W-sx, r.Y+r.H-sy
	rad = math.Min(rad, math.Min(r.W, r.H)/2)
	if rad <= 0 {
		return [][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
	}
	var pts [][2]float64
	corner := func(cx, cy, start float64) {
		for i := 0; i <= 6; i++ {
			a := start + float64(i)*math.Pi/2/6
			pts = append(pts, [2]float64{cx + math.Cos(a)*rad, cy + math.Sin(a)*rad})
		}
	}
	corner(x1-rad, y0+rad, -math.Pi/2)
	corner(x1-rad, y1-rad, 0)
	corner(x0+rad, y1-rad, math.Pi/2)
	corner(x0+rad, y0+rad, math.Pi)
	return pts
}

// orDefault returns v, or the size of a metric that a font does not have:
// half an em for the x-height and the width of 0, an em for the ideograph.
func orDefault(metric string, v float64) float64 {
	if v > 0 {
		return v
	}
	switch metric {
	case "ex-height", "ch-width":
		return 0.5
	case "ic-width", "ic-height":
		return 1
	}
	return 0
}

// otAspect is the size of metric of f, in em; see engine.Aspecter.
func otAspect(f *opentype.Font, metric string) float64 {
	if metric == "" {
		return 0
	}
	var b sfnt.Buffer
	ppem := fixed.Int26_6(f.UnitsPerEm())
	adv := func(r rune) float64 {
		g, err := f.GlyphIndex(&b, r)
		if err != nil || g == 0 {
			return 0
		}
		a, err := f.GlyphAdvance(&b, g, ppem, font.HintingNone)
		if err != nil {
			return 0
		}
		return float64(a) / float64(ppem)
	}
	switch metric {
	case "ex-height", "cap-height":
		m, err := f.Metrics(&b, ppem, font.HintingNone)
		if err != nil {
			return 0
		}
		if metric == "ex-height" {
			return float64(m.XHeight) / float64(ppem)
		}
		return float64(m.CapHeight) / float64(ppem)
	case "ch-width":
		return adv('0')
	case "ic-width":
		return adv(0x6c34)
	case "ic-height":
		if adv(0x6c34) > 0 {
			return 1
		}
	}
	return 0
}

// Aspect implements engine.Aspecter.
func (f *Font) Aspect(metric string) float64 {
	if f.aspect == nil {
		return 0
	}
	return f.aspect(metric)
}

// WebMetric implements engine.WebMetricer.
func (f *Font) WebMetric(metric string) (float64, bool) {
	if f.web == nil || f.aspect == nil {
		return 0, false
	}
	v := f.aspect(metric)
	if f.web.SizeAdjust > 0 {
		v *= f.web.SizeAdjust
	}
	return v, v > 0
}

// maskOf returns the mask of a layer in r of the page drawn scrolled by
// (sx, sy), times the opacity alpha; sx0 and sy0 are the scroll position
// of the operations that are not fixed. The layer is drawn through it,
// as a shape is drawn through its coverage.
func maskOf(r image.Rectangle, mask *engine.Mask, sx, sy, sx0, sy0 float64, alpha uint8) *image.Alpha {
	w, h := r.Dx(), r.Dy()
	m := image.NewAlpha(r)
	if w <= 0 || h <= 0 {
		return m
	}
	paint := func(ops []engine.Op) []float32 {
		dst := image.NewRGBA(r)
		paintOps(dst, ops, sx0, sy0)
		px := make([]float32, w*h*4)
		for y := range h {
			row := dst.Pix[y*dst.Stride : y*dst.Stride+w*4]
			for i, v := range row {
				px[y*w*4+i] = float32(v) / 255
			}
		}
		return px
	}
	cov := mask.Coverage(r.Min.X, r.Min.Y, w, h, sx, sy, paint)
	a := float32(alpha) / 255
	for y := range h {
		for x := range w {
			m.Pix[y*m.Stride+x] = uint8(cov[y*w+x]*a*255 + 0.5)
		}
	}
	return m
}

// copyBelow fills l with what is at the same place in src.
func copyBelow(l *image.RGBA64, src image.Image) {
	r := l.Rect.Intersect(src.Bounds())
	if r != l.Rect {
		draw.Draw(l, l.Rect, src, l.Rect.Min, draw.Src)
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		to := l.Pix[l.PixOffset(r.Min.X, y):][:8*r.Dx()]
		switch src := src.(type) {
		case *image.RGBA64:
			copy(to, src.Pix[src.PixOffset(r.Min.X, y):])
		case *image.RGBA:
			for i, v := range src.Pix[src.PixOffset(r.Min.X, y):][:4*r.Dx()] {
				to[2*i], to[2*i+1] = v, v
			}
		default:
			draw.Draw(l, l.Rect, src, l.Rect.Min, draw.Src)
			return
		}
	}
}

// fillMask fills r of dst, where it is still empty, with the coverage m
// from mp.
func fillMask(dst *image.Alpha, r image.Rectangle, m *image.Alpha, mp image.Point) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		copy(dst.Pix[dst.PixOffset(r.Min.X, y):][:r.Dx()], m.Pix[m.PixOffset(mp.X, mp.Y+y-r.Min.Y):])
	}
}

// overLayer puts the layer src over dst in r through the mask m. On an
// 8-bit dst with a uniform mask its channels are rounded to 8 bits, not
// cut, so that a colour drawn over another in the layer comes out as it
// would drawn on dst.
func overLayer(dst draw.Image, r image.Rectangle, src *image.RGBA64, m image.Image) {
	d, ok := dst.(*image.RGBA)
	u, uok := m.(*image.Uniform)
	if !ok || !uok {
		draw.DrawMask(dst, r, src, r.Min, m, r.Min, draw.Over)
		return
	}
	r = r.Intersect(d.Rect).Intersect(src.Rect)
	_, _, _, ma := u.C.RGBA()
	if ma == 0 {
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		si, di := src.PixOffset(r.Min.X, y), d.PixOffset(r.Min.X, y)
		for x := r.Min.X; x < r.Max.X; x, si, di = x+1, si+8, di+4 {
			if src.Pix[si+6] == 0 && src.Pix[si+7] == 0 {
				continue // nothing drawn here
			}
			var c [4]uint32
			for k := range 4 {
				c[k] = (uint32(src.Pix[si+2*k])<<8 | uint32(src.Pix[si+2*k+1])) * ma / 0xffff
			}
			if c[3] == 0 {
				continue
			}
			a := 0xffff - c[3]
			for k := range 4 {
				v := uint32(d.Pix[di+k])*0x101*a/0xffff + c[k]
				d.Pix[di+k] = uint8((v*0xff + 0x7fff) / 0xffff)
			}
		}
	}
}

// throughMask puts src on dst in r where the mask m covers it: in
// between, a mix of the two by the coverage.
func throughMask(dst draw.Image, r image.Rectangle, src *image.RGBA64, m *image.Alpha) {
	r = r.Intersect(dst.Bounds()).Intersect(src.Rect).Intersect(m.Rect)
	d, _ := dst.(*image.RGBA64)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			a := uint32(m.Pix[m.PixOffset(x, y)])
			if a == 0 {
				continue
			}
			if a == 255 {
				// The pixels that are covered whole are copied.
				e := x + 1
				for e < r.Max.X && m.Pix[m.PixOffset(e, y)] == 255 {
					e++
				}
				from := src.Pix[src.PixOffset(x, y):][:8*(e-x)]
				switch dst := dst.(type) {
				case *image.RGBA64:
					copy(dst.Pix[dst.PixOffset(x, y):], from)
				case *image.RGBA:
					to := dst.Pix[dst.PixOffset(x, y):][:4*(e-x)]
					for i := range to {
						to[i] = from[2*i]
					}
				default:
					for ; x < e; x++ {
						dst.Set(x, y, src.RGBA64At(x, y))
					}
				}
				x = e - 1
				continue
			}
			s := src.RGBA64At(x, y)
			var b color.RGBA64
			if d != nil {
				b = d.RGBA64At(x, y)
			} else {
				r, g, bl, al := dst.At(x, y).RGBA()
				b = color.RGBA64{uint16(r), uint16(g), uint16(bl), uint16(al)}
			}
			mix := func(s, b uint16) uint16 { return uint16((uint32(s)*a + uint32(b)*(255-a) + 127) / 255) }
			dst.Set(x, y, color.RGBA64{mix(s.R, b.R), mix(s.G, b.G), mix(s.B, b.B), mix(s.A, b.A)})
		}
	}
}

// A backdropLayer is a layer that a backdrop is made of, drawn through
// its mask when it has one.
type backdropLayer struct {
	m    image.Image
	mask *image.Alpha
}

// backdrop draws into the layer dst the area of the layers below,
// composited, filtered with fs, through the polygon pts if any. The
// filters take pixels beyond the edges of the area from it, mirrored. A pixel at (0, 0) is at (sx, sy) on the page.
func backdrop(dst *image.RGBA64, area image.Rectangle, below []backdropLayer, pts [][2]float64, fs []engine.Filter, sx, sy float64) {
	if area.Empty() || len(below) == 0 {
		return
	}
	// Mirrored, the pixels repeat beyond the width or height: no more
	// is needed.
	m := min(engine.FilterMargin(fs), max(area.Dx(), area.Dy()))
	rr := area.Inset(-m)
	buf := image.NewRGBA64(rr)
	for i, l := range below {
		if i == 0 || l.mask == nil {
			draw.Draw(buf, area, l.m, area.Min, draw.Over)
		} else {
			draw.DrawMask(buf, area, l.m, area.Min, l.mask, area.Min, draw.Over)
		}
	}
	if m > 0 {
		// Mirrored at the edges.
		mirror := func(v, lo, hi int) int {
			for n := 0; n < 4 && (v < lo || v >= hi); n++ {
				if v < lo {
					v = 2*lo - v - 1
				} else {
					v = 2*hi - v - 1
				}
			}
			return max(lo, min(hi-1, v))
		}
		for y := rr.Min.Y; y < rr.Max.Y; y++ {
			cy := mirror(y, area.Min.Y, area.Max.Y)
			for x := rr.Min.X; x < rr.Max.X; x++ {
				if (image.Point{x, y}).In(area) {
					continue
				}
				buf.SetRGBA64(x, y, buf.RGBA64At(mirror(x, area.Min.X, area.Max.X), cy))
			}
		}
	}
	filterLayer(buf, fs, sx, sy)
	var mask image.Image = image.Opaque
	if len(pts) >= 3 {
		a := image.NewAlpha(area)
		path(a, pts, nil, color.NRGBA{A: 255}, false)
		mask = a
	}
	draw.DrawMask(dst, area.Intersect(dst.Rect), buf, area.Min, mask, area.Min, draw.Over)
}

// filterLayer applies the filters fs to a layer, whose pixel at (0, 0)
// is at (ox, oy) on the page.
func filterLayer(m *image.RGBA64, fs []engine.Filter, ox, oy float64) {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	px := make([]float32, w*h*4)
	for y := range h {
		for x := range w {
			i := y*m.Stride + x*8
			for c := range 4 {
				px[(y*w+x)*4+c] = float32(uint16(m.Pix[i+c*2])<<8|uint16(m.Pix[i+c*2+1])) / 0xffff
			}
		}
	}
	engine.ApplyFilters(px, w, h, ox+float64(m.Rect.Min.X), oy+float64(m.Rect.Min.Y), fs)
	for y := range h {
		for x := range w {
			i := y*m.Stride + x*8
			for c := range 4 {
				v := uint16(math.Round(float64(max(0, min(1, px[(y*w+x)*4+c]))) * 0xffff))
				m.Pix[i+c*2], m.Pix[i+c*2+1] = uint8(v>>8), uint8(v)
			}
		}
	}
}

// blurLayer blurs the premultiplied channels of a layer as a shadow is
// by blur radius blur.
func blurLayer(m *image.RGBA64, blur float64) {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	ch := make([]float32, w*h)
	for c := range 4 {
		for y := range h {
			for x := range w {
				i := y*m.Stride + x*8 + c*2
				ch[y*w+x] = float32(uint16(m.Pix[i])<<8 | uint16(m.Pix[i+1]))
			}
		}
		engine.GaussBlur(ch, w, h, blur)
		for y := range h {
			for x := range w {
				v := uint16(max(0, min(65535, math.Round(float64(ch[y*w+x])))))
				i := y*m.Stride + x*8 + c*2
				m.Pix[i], m.Pix[i+1] = uint8(v>>8), uint8(v)
			}
		}
	}
	// Rounding must not leave a colour above the alpha.
	for y := range h {
		for x := range w {
			i := y*m.Stride + x*8
			a := m.Pix[i+6 : i+8]
			for c := range 3 {
				if p := m.Pix[i+c*2 : i+c*2+2]; p[0] > a[0] || p[0] == a[0] && p[1] > a[1] {
					p[0], p[1] = a[0], a[1]
				}
			}
		}
	}
}

// Ink implements engine.Inker: it draws the text and looks where it has
// ink.
func (f *Font) Ink(op engine.Op, y0, y1 float64) [][2]float64 {
	w := f.Width(op.Text) + op.Spacing*float64(len([]rune(op.Text)))
	pad := f.asc + f.desc // for glyphs that reach out of their advance
	r := image.Rect(int(math.Floor(op.X-pad)), int(math.Floor(y0)), int(math.Ceil(op.X+w+pad)), int(math.Ceil(y1)))
	if r.Empty() || r.Dx()*r.Dy() > 1<<22 {
		return nil
	}
	img := image.NewRGBA(r)
	op.Color, op.Stroke = css.Color{A: 255}, css.Color{A: 255}
	paintOps(img, []engine.Op{op}, 0, 0)
	var out [][2]float64
	for x := r.Min.X; x < r.Max.X; x++ {
		ink := false
		for y := r.Min.Y; y < r.Max.Y && !ink; y++ {
			ink = img.Pix[img.PixOffset(x, y)+3] >= 64
		}
		switch {
		case !ink:
		case len(out) > 0 && out[len(out)-1][1] == float64(x):
			out[len(out)-1][1]++
		default:
			out = append(out, [2]float64{float64(x), float64(x + 1)})
		}
	}
	return out
}

// strokeMask returns the mask of a stroke w wide along the outlines of the
// glyphs of the mask m, half inside them and half outside: each pixel is
// covered as far as it is near a pixel on the other side of an outline.
// When aliased, a pixel is covered or not.
func strokeMask(m *image.Alpha, w float64, aliased bool) *image.Alpha {
	b := m.Rect
	out := image.NewAlpha(b)
	in := func(x, y int) bool { return m.Pix[m.PixOffset(x, y)] >= 128 }
	r := int(math.Ceil(w/2)) + 1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			side := in(x, y)
			best := math.Inf(1)
			for dy := -r; dy <= r; dy++ {
				for dx := -r; dx <= r; dx++ {
					px, py := x+dx, y+dy
					if !(image.Point{px, py}.In(b)) || in(px, py) == side {
						continue
					}
					best = min(best, math.Hypot(float64(dx), float64(dy)))
				}
			}
			// The outline is about half a pixel from the centre of each.
			c := max(0, min(1, w/2+1-best))
			if aliased {
				c = math.Round(c)
			}
			out.Pix[out.PixOffset(x, y)] = uint8(c * 255)
		}
	}
	return out
}

// drawText draws the text of op, which is in font f, on dst; sx and sy
// are the scroll position.
func drawText(dst draw.Image, f *Font, op engine.Op, sx, sy float64) {
	stroke := op.Width > 0 && op.Stroke.A > 0
	if b, far := dst.Bounds(), 4*(f.asc+f.desc)+op.Width; op.Y-sy+far < float64(b.Min.Y) || op.Y-sy-far > float64(b.Max.Y) {
		return // nowhere near
	}
	var mask *image.Alpha
	if f.aliased || stroke {
		mask = image.NewAlpha(dst.Bounds())
		if stroke {
			// Only around the text, for the stroke.
			pad := f.asc + f.desc + op.Width
			w := f.Width(op.Text) + math.Abs(op.Spacing)*float64(len([]rune(op.Text)))
			r := image.Rect(int(op.X-sx-pad), int(op.Y-sy-pad), int(op.X-sx+w+pad), int(op.Y-sy+pad))
			mask = image.NewAlpha(r.Intersect(dst.Bounds()))
		}
	}
	d := font.Drawer{Dst: dst, Src: image.NewUniform(rgba(op.Color)), Face: f.face,
		Dot: fixed.Point26_6{X: fixed.Int26_6(math.Round(op.X-sx) * 64), Y: fixed.Int26_6(math.Round(op.Y-sy) * 64)}}
	if f.fine {
		d.Dot.X = fixed.Int26_6(math.Round((op.X - sx) * 64))
	}
	if f.by.Upright {
		// Placed at fractions of a pixel down the page, see tsFace.draw.
		d.Dot.Y = fixed.Int26_6(math.Round((op.Y - sy) * 64))
	}
	if mask != nil {
		d.Dst, d.Src = mask, image.Opaque
	}
	text := dropIgnorable(f.dropSoftDots(op.Text))
	if f.shapes() {
		var ct *colorTarget
		if !op.Mono {
			ct = &colorTarget{dst: dst, text: rgba(op.Color), aliased: f.aliased}
		}
		f.drawShaped(&d, ct, keepJoiners(op.Text), keepJoinersIn(op.Ctx), op.RTL, op.Spacing)
	} else if op.RTL {
		text = engine.VisualText(text)
	}
	if f.shapes() {
	} else if op.Spacing != 0 {
		rs := []rune(text)
		for i, r := range rs {
			d.DrawString(string(r))
			if engine.SpacedAt(rs, i, spacedRune, op.RTL) {
				d.Dot.X += fixed.Int26_6(op.Spacing * 64)
			}
		}
	} else {
		d.DrawString(text)
	}
	if mask != nil {
		var sm *image.Alpha
		if stroke {
			sm = strokeMask(mask, op.Width, f.aliased)
		}
		if f.aliased {
			for i, v := range mask.Pix {
				if v >= 128 {
					mask.Pix[i] = 255
				} else {
					mask.Pix[i] = 0
				}
			}
		}
		if op.Color.A > 0 {
			draw.DrawMask(dst, mask.Rect, image.NewUniform(rgba(op.Color)), image.Point{}, mask, mask.Rect.Min, draw.Over)
		}
		if sm != nil {
			draw.DrawMask(dst, sm.Rect, image.NewUniform(rgba(op.Stroke)), image.Point{}, sm, sm.Rect.Min, draw.Over)
		}
	}
}

// drawTurned draws text that is turned op.Rot quarter turns clockwise
// about its origin or made narrower by op.ScaleX: drawn straight in an
// image of its own, which is scaled, turned and put on dst.
func drawTurned(dst draw.Image, f *Font, op engine.Op, sx, sy float64) {
	pad := math.Ceil(f.asc+f.desc) + 2 + op.Width
	w := f.Width(op.Text) + math.Abs(op.Spacing)*float64(len([]rune(op.Text)))
	// The straight text, with its origin at (pad, pad).
	tw, th := int(math.Ceil(w+2*pad)), int(2*pad)
	if tw <= 0 || tw > 20000 {
		return
	}
	tmp := image.NewRGBA(image.Rect(0, 0, tw, th))
	top := op
	top.X, top.Y, top.Rot, top.ScaleX = pad, pad, 0, 0
	drawText(tmp, f, top, 0, 0)
	if op.ScaleX > 0 {
		tmp = narrower(tmp, int(pad), op.ScaleX, f.aliased)
		tw = tmp.Rect.Dx()
	}
	// The origin on dst, rounded as straight text is.
	ox, oy := math.Round(op.X-sx), math.Round(op.Y-sy)
	rot := op.Rot % 4
	var rw, rh int
	if rot%2 == 0 {
		rw, rh = tw, th
	} else {
		rw, rh = th, tw
	}
	out := image.NewRGBA(image.Rect(0, 0, rw, rh))
	for y := 0; y < th; y++ {
		for x := 0; x < tw; x++ {
			i := tmp.PixOffset(x, y)
			if tmp.Pix[i+3] == 0 {
				continue
			}
			var nx, ny int
			switch rot {
			case 0:
				nx, ny = x, y
			case 1: // clockwise: (x, y) goes to (th-1-y, x)
				nx, ny = th-1-y, x
			case 2:
				nx, ny = tw-1-x, th-1-y
			default:
				nx, ny = y, tw-1-x
			}
			copy(out.Pix[out.PixOffset(nx, ny):], tmp.Pix[i:i+4])
		}
	}
	// Where the origin (pad, pad) of tmp went in out.
	var px, py float64
	switch rot {
	case 0:
		px, py = pad, pad
	case 1:
		px, py = float64(th)-pad, pad
	case 2:
		px, py = float64(tw)-pad, float64(th)-pad
	default:
		px, py = pad, float64(tw)-pad
	}
	r := image.Rect(int(ox-px), int(oy-py), int(ox-px)+rw, int(oy-py)+rh)
	draw.Draw(dst, r, out, image.Point{}, draw.Over)
}

// narrower scales the image m horizontally by k, below 1, about the column
// at: each pixel is the average of those it covers or, when nearest, the one
// in its middle.
func narrower(m *image.RGBA, at int, k float64, nearest bool) *image.RGBA {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	o := float64(at)
	out := image.NewRGBA(image.Rect(0, 0, max(1, int(math.Ceil(o+(float64(w)-o)*k))), h))
	for x := range out.Rect.Dx() {
		x0, x1 := o+(float64(x)-o)/k, o+(float64(x+1)-o)/k
		if nearest {
			x0 = math.Floor((x0 + x1) / 2)
			x1 = x0 + 1
		}
		for y := range h {
			var sum [4]float64
			for sx := max(0, int(math.Floor(x0))); sx < min(w, int(math.Ceil(x1))); sx++ {
				part := min(x1, float64(sx+1)) - max(x0, float64(sx))
				i := m.PixOffset(sx, y)
				for c := range 4 {
					sum[c] += part * float64(m.Pix[i+c])
				}
			}
			i := out.PixOffset(x, y)
			for c := range 4 {
				out.Pix[i+c] = uint8(math.Round(sum[c] / (x1 - x0)))
			}
		}
	}
	return out
}

// Upright implements engine.UprightFont: with the vertical metrics of a web
// font that has them, else the ascent and descent of the font that draws
// s. The missing glyph of an ideograph is 1em, as it is wide.
func (f *Font) Upright(s string) (adv, base float64) {
	r, _ := utf8.DecodeRuneInString(s)
	if b, ok := f.face.(blankSpaces); ok {
		if w, ok := b.blank(r); ok {
			return float64(w) / 64, 0
		}
		if b.wide(r) {
			adv = float64(b.em) / 64
			return adv, (adv-f.asc-f.desc)/2 + f.asc
		}
	}
	if f.chain == nil {
		return f.asc + f.desc, f.asc
	}
	face := f.chain.pick(r)
	if ts, ok := face.(*tsFace); ok {
		if sh := ts.shape(s); ts.face.HasVerticalMetrics() && len(sh.glyphs) > 0 {
			g := sh.glyphs[0].gid
			_, y := ts.face.GlyphVOrigin(g)
			return math.Round(-float64(ts.face.VerticalAdvance(g)) * ts.scale), math.Round(float64(y) * ts.scale)
		}
	}
	for i, c := range f.chain.faces {
		if c == face {
			a, d, _ := faceMetrics(face, f.chain.webs[i], f.chain.sizes[i])
			return a + d, a
		}
	}
	return f.asc + f.desc, f.asc
}

// filteredBounds returns the pixels that the layer, as one with filters, at
// ops[i] can draw in, scrolled by sx, sy: where what is in it draws, as
// far around that as the filters reach, and the region of SVG filters.
// It reports false when that is not known.
func filteredBounds(ops []engine.Op, i int, sx, sy float64) (image.Rectangle, bool) {
	n, end := 0, -1
	for j := i; j < len(ops); j++ {
		if ops[j].Fixed != ops[i].Fixed || j > i && len(ops[j].Backdrop) > 0 {
			// What reads the layers below may need all of them.
			return image.Rectangle{}, false
		}
		switch ops[j].Kind {
		case engine.OpLayer:
			n++
		case engine.OpLayerEnd:
			n--
		}
		if n == 0 {
			end = j
			break
		}
	}
	if end < 0 {
		return image.Rectangle{}, false
	}
	fs := ops[i].Filters
	x0, y0, x1, y1 := engine.OpsBounds(ops[i+1:end], sx, sy)
	if r, ok := engine.FilterRegion(fs); ok {
		x0, y0 = min(x0, r.X-sx), min(y0, r.Y-sy)
		x1, y1 = max(x1, r.X+r.W-sx), max(y1, r.Y+r.H-sy)
	}
	if x0 > x1 || y0 > y1 {
		return image.Rectangle{}, true // draws nothing
	}
	m := float64(engine.FilterMargin(fs)) + 2
	return image.Rect(int(math.Floor(max(x0-m, -1e7))), int(math.Floor(max(y0-m, -1e7))), int(math.Ceil(min(x1+m, 1e7))), int(math.Ceil(min(y1+m, 1e7)))), true
}
