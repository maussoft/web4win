package raster

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-text/typesetting/di"
	tsfont "github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/font/opentype/tables"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// tsFace is a web font or a font of the system, shaped with its OpenType features and drawn with
// go-text/typesetting. As a font.Face it draws single characters, for the
// text that is not shaped.
type tsFace struct {
	face   *tsfont.Face
	size   float64 // in pixels
	scale  float64 // pixels per font unit
	feats  []shaping.FontFeature
	lang   language.Language
	bold   bool
	italic bool
	// slant is how far a synthesized italic slants the glyphs, a run
	// over a rise; upright ones in vertical text are slanted down the
	// line from their middle, as skewY.
	slant   float64
	upright bool
	metrics font.Metrics
	palette []color.NRGBA // of the color glyphs; nil for none
	glyphs  map[glyphKey]*image.Alpha
	images  map[tsfont.GID]*image.RGBA // the glyphs that are bitmaps in color
	// colrImages are the color glyphs of version 1 of COLR, drawn.
	colrImages map[colrKey]*image.RGBA
	fine       bool // placed at fractions of a pixel
	shaped     map[string]shaped
	shaper     *shaping.HarfbuzzShaper
}

// glyphKey is a glyph at a fraction of a pixel, in quarters.
type glyphKey struct {
	gid  tsfont.GID
	part uint8
	tone uint8 // see toned
}

// round rounds a distance along the text to whole pixels, or those of a
// fine face to 64ths, which add up without error.
func (f *tsFace) round(v float64) float64 {
	if f.fine {
		return math.Round(v*64) / 64
	}
	return math.Round(v)
}

// place splits the place of a glyph into a whole pixel and a fraction.
func (f *tsFace) place(x float64) (int, uint8) {
	if !f.fine {
		return int(math.Round(x)), 0
	}
	q := int(math.Floor(x*4 + 0.5))
	return q >> 2, uint8(q & 3)
}

// shaped is a run of text shaped into glyphs, in visual order.
type shaped struct {
	glyphs []shapedGlyph
	width  float64
}

type shapedGlyph struct {
	gid     tsfont.GID
	x, y    float64 // the offset from the pen
	adv     float64
	cluster int  // the index of the first rune
	noSpace bool // of a joiner or a cursive letter, which letter-spacing does not space
}

// parseTS parses a web font for drawing with go-text/typesetting.
func parseTS(data []byte) *tsfont.Face {
	f, err := tsfont.ParseTTF(bytes.NewReader(data))
	if err != nil {
		if fs, err := tsfont.ParseTTC(bytes.NewReader(data)); err == nil && len(fs) > 0 {
			return fs[0]
		}
		return nil
	}
	return f
}

// newTSFace makes a face of a web font at a size, for the font asked for
// in d. A fine face places its glyphs at fractions of a pixel.
func newTSFace(src *tsfont.Face, w *engine.WebFont, d engine.FontDesc, pal *engine.Palette, size float64, fine bool) *tsFace {
	// A face of its own: the variations are set on it.
	face := tsfont.NewFace(src.Font)
	f := &tsFace{face: face, size: size, fine: fine, glyphs: map[glyphKey]*image.Alpha{}, shaped: map[string]shaped{}, shaper: &shaping.HarfbuzzShaper{}}
	f.scale = size / float64(face.Upem())
	f.bold, f.italic = w.SynthBold, w.SynthItalic
	f.slant, f.upright = synthSlant(d), d.Upright
	f.feats = append(parseFeatures(w.Features), parseFeatures(d.Features)...)
	if d.Lang != "" {
		f.lang = language.NewLanguage(d.Lang)
	}
	setVariations(f.face, d, w)
	f.palette = fontPalette(face, w.Data, pal)
	ext, _ := face.FontHExtents()
	// The ascent, descent and line gap each rounded to whole pixels, as
	// in browsers; the others up, as the Go fonts are.
	up := func(v float64) fixed.Int26_6 { return fixed.Int26_6(math.Ceil(v*f.scale)) << 6 }
	round := func(v float64) fixed.Int26_6 { return fixed.Int26_6(math.Round(v*f.scale)) << 6 }
	asc, desc := float64(ext.Ascender), -float64(ext.Descender)
	f.metrics = font.Metrics{
		Ascent: round(asc), Descent: round(desc), Height: round(asc) + round(desc) + round(float64(ext.LineGap)),
		XHeight: up(float64(face.LineMetric(tsfont.XHeight))), CapHeight: up(float64(face.LineMetric(tsfont.CapHeight))),
	}
	return f
}

// underline returns where the face puts underlines: from the baseline
// down to the top of the line, and how thick.
func (f *tsFace) underline() (pos, thick float64, ok bool) {
	pos = -float64(f.face.LineMetric(tsfont.UnderlinePosition)) * f.scale
	thick = float64(f.face.LineMetric(tsfont.UnderlineThickness)) * f.scale
	return pos, thick, thick > 0
}

// setVariations sets the axes of the variable font face for d: those of
// variations, normalized, and then mapped by an avar table of version 2.
func setVariations(face *tsfont.Face, d engine.FontDesc, w *engine.WebFont) {
	vs := variations(d, w)
	face.SetVariations(vs)
	if w.Data != nil && len(face.Coords()) > 0 {
		if m := parseAvar2(w.Data); m != nil {
			face.SetCoords(m.apply(face.Coords()))
		}
	}
}

// avar2 is what version 2 of the avar table adds to version 1: deltas
// of the normalized coordinates of the axes, which vary by those
// coordinates as mapped by version 1.
type avar2 struct {
	axisMap  tables.DeltaSetMapping
	hasMap   bool
	varStore tables.ItemVarStore
}

// parseAvar2 returns the avar table of version 2 of the font data, or nil.
func parseAvar2(data []byte) *avar2 {
	ld, err := ot.NewLoader(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	raw, err := ld.RawTable(ot.MustNewTag("avar"))
	if err != nil || len(raw) < 8 || be16(raw) != 2 {
		return nil
	}
	// The segment maps of version 1, then the offsets of the axis index
	// map and of the item variation store.
	n, p := int(be16(raw[6:])), 8
	for range n {
		if p+2 > len(raw) {
			return nil
		}
		p += 2 + 4*int(be16(raw[p:]))
	}
	if p+8 > len(raw) {
		return nil
	}
	mapOff, storeOff := int(be32(raw[p:])), int(be32(raw[p+4:]))
	if storeOff == 0 || storeOff >= len(raw) {
		return nil
	}
	var a avar2
	if a.varStore, _, err = tables.ParseItemVarStore(raw[storeOff:]); err != nil {
		return nil
	}
	if mapOff != 0 && mapOff < len(raw) {
		if a.axisMap, _, err = tables.ParseDeltaSetMapping(raw[mapOff:]); err != nil {
			return nil
		}
		a.hasMap = true
	}
	return &a
}

// apply adds the deltas of a to the coordinates mapped by version 1, as
// HarfBuzz does.
func (a *avar2) apply(coords []tables.Coord) []tables.Coord {
	out := make([]tables.Coord, len(coords))
	for i, c := range coords {
		idx := tables.VariationStoreIndex{DeltaSetInner: uint16(i)}
		if a.hasMap {
			idx = a.axisMap.Index(tables.GlyphID(i))
		}
		v := int(c) + int(math.Round(float64(a.varStore.GetDelta(idx, coords))))
		out[i] = tables.Coord(max(-16384, min(16384, v)))
	}
	return out
}

func be16(b []byte) uint16 { return uint16(b[0])<<8 | uint16(b[1]) }
func be32(b []byte) uint32 {
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

// variations returns the axes of a variable font for d.
func variations(d engine.FontDesc, w *engine.WebFont) []tsfont.Variation {
	var vs []tsfont.Variation
	for _, a := range w.Axes(d) {
		vs = append(vs, tsfont.Variation{Tag: ot.MustNewTag(a.Tag), Value: float32(a.Value)})
	}
	return vs
}

// parseFeatures parses features as FontDesc.Features gives them.
func parseFeatures(s string) []shaping.FontFeature {
	var out []shaping.FontFeature
	for _, p := range strings.Split(s, ",") {
		tag, v, _ := strings.Cut(p, "=")
		if len(tag) != 4 {
			continue
		}
		n := uint64(1)
		if v != "" {
			var err error
			if n, err = strconv.ParseUint(v, 10, 32); err != nil {
				continue
			}
		}
		out = append(out, shaping.FontFeature{Tag: ot.MustNewTag(tag), Value: uint32(n)})
	}
	return out
}

// nominal returns the glyph of r. A cmap that maps r to the missing
// glyph, 0, does not have it.
func (f *tsFace) nominal(r rune) (tsfont.GID, bool) {
	g, ok := f.face.NominalGlyph(r)
	return g, ok && g != 0
}

func (f *tsFace) has(r rune) bool {
	_, ok := f.nominal(r)
	return ok
}

func (f *tsFace) advance(gid tsfont.GID) float64 {
	return f.round(float64(f.face.HorizontalAdvance(gid)) * f.scale)
}

// rtlScript tells whether text has characters of a right-to-left
// script, which are shaped right to left.
func rtlScript(text string) bool {
	for _, r := range text {
		if r >= 0x590 && r <= 0x8ff || r >= 0xfb1d && r <= 0xfdff || r >= 0xfe70 && r <= 0xfeff || r >= 0x10800 && r <= 0x10fff || r >= 0x1e800 && r <= 0x1efff {
			return true
		}
	}
	return false
}

// shape shapes text, a run of characters that the face has.
func (f *tsFace) shape(text string) shaped { return f.shapeIn(text, engine.Context{}, false) }

// shapeIn shapes text between the text of c. Text of the same formatting
// is shaped with it as one, so that ligatures may span the boundary: a
// glyph belongs to the text its first character is in. Other text is
// only the context of the shaping. The letters of a right-to-left script
// are shaped right to left, unless ltr, as a bidi override makes them.
func (f *tsFace) shapeIn(text string, c engine.Context, ltr bool) shaped {
	ltr = ltr && rtlScript(text)
	key := text
	if c.Pre != "" || c.Post != "" {
		key = fmt.Sprintf("%s\x00%s\x00%s\x00%t%t", text, c.Pre, c.Post, c.SamePre, c.SamePost)
	}
	if ltr {
		key = "\x00ltr" + key
	}
	if s, ok := f.shaped[key]; ok {
		return s
	}
	runes := []rune(c.Pre + text + c.Post)
	start := len([]rune(c.Pre))
	end := start + len([]rune(text))
	runStart, runEnd := start, end
	if c.SamePre {
		runStart = 0
	}
	if c.SamePost {
		runEnd = len(runes)
	}
	dir := di.DirectionLTR
	if rtlScript(text) && !ltr {
		dir = di.DirectionRTL
	}
	// Each script is shaped by itself, with the features of the font for
	// it and the language.
	var glyphs []shaping.Glyph
	runs := scriptRuns(runes, runStart, runEnd)
	if dir == di.DirectionRTL {
		slices.Reverse(runs)
	}
	for _, r := range runs {
		out := f.shaper.Shape(shaping.Input{
			Text: runes, RunStart: r.start, RunEnd: r.end, Direction: dir, Face: f.face,
			FontFeatures: f.feats, Size: fixed.Int26_6(math.Round(f.size * 64)), Script: r.script, Language: f.lang,
		})
		glyphs = append(glyphs, out.Glyphs...)
	}
	var s shaped
	for _, g := range glyphs {
		if g.ClusterIndex < start || g.ClusterIndex >= end {
			continue // of the text around it
		}
		adv := f.round(float64(g.XAdvance) / 64)
		s.glyphs = append(s.glyphs, shapedGlyph{gid: g.GlyphID, x: f.round(float64(g.XOffset) / 64), y: -math.Round(float64(g.YOffset) / 64),
			adv: adv, cluster: g.ClusterIndex, noSpace: g.ClusterIndex < len(runes) && unspaced(runes[g.ClusterIndex])})
		s.width += adv
	}
	// No room after a virama that links the next letter into a conjunct,
	// though the font may draw them apart.
	for i := 0; i+1 < len(s.glyphs); i++ {
		if c := s.glyphs[i+1].cluster; c != s.glyphs[i].cluster && c > 0 && c < len(runes) && engine.Conjoined(runes[c-1], runes[c]) {
			s.glyphs[i].noSpace = true
		}
	}
	if len(f.shaped) > 10000 {
		f.shaped = map[string]shaped{}
	}
	f.shaped[key] = s
	return s
}

// scriptRun is a run of text in one script.
type scriptRun struct {
	start, end int
	script     language.Script
}

// scriptRuns splits runes[start:end] into runs of one script. Characters
// of no script of their own, as spaces, punctuation and combining marks,
// are in the run before them, or at the start in the one after them; the
// script of text without letters is that of its Arabic marks, or of the
// text around it, else Latin.
func scriptRuns(runes []rune, start, end int) []scriptRun {
	var out []scriptRun
	cur := scriptRun{start: start, end: start, script: language.Unknown}
	for i := start; i < end; i++ {
		sc := language.LookupScript(runes[i])
		if sc == language.Hiragana {
			sc = language.Katakana // one script in OpenType, kana
		}
		if sc.Strong() && cur.script != language.Unknown && sc != cur.script {
			out = append(out, cur)
			cur = scriptRun{start: i, end: i, script: sc}
		} else if sc.Strong() {
			cur.script = sc
		}
		cur.end = i + 1
	}
	if cur.script == language.Unknown {
		cur.script = language.Latin
		// The Arabic marks of no script of their own (Inherited, with
		// Arabic among their Script_Extensions) are Arabic.
		for _, r := range runes[start:end] {
			if r >= 0x64b && r <= 0x65f || r == 0x670 {
				cur.script = language.Arabic
				return append(out, cur)
			}
		}
		for _, r := range runes {
			if sc := language.LookupScript(r); sc.Strong() {
				cur.script = sc
				break
			}
		}
	}
	return append(out, cur)
}

// mask returns the coverage of a glyph, with the origin of the glyph at
// 0, 0.
func (f *tsFace) mask(gid tsfont.GID) *image.Alpha { return f.maskAt(gid, 0) }

// maskAt is mask with the origin part&3 quarters of a pixel to the right
// and part>>2 64ths down.
func (f *tsFace) maskAt(gid tsfont.GID, part uint8) *image.Alpha {
	key := glyphKey{gid, part, 0}
	if m, ok := f.glyphs[key]; ok {
		return m
	}
	var m *image.Alpha
	if out, ok := f.face.GlyphDataOutline(gid); ok && len(out.Segments) > 0 {
		m = f.rasterize(out, float64(part&3)/4, float64(part>>2)/64, float64(f.face.HorizontalAdvance(gid))*f.scale)
	}
	if m != nil && f.bold {
		m = embolden(m, f.size)
	}
	if len(f.glyphs) > 5000 {
		f.glyphs = map[glyphKey]*image.Alpha{}
	}
	f.glyphs[key] = m
	return m
}

// tones is the number of steps of toneOf.
const tones = 8

// toneOf returns how light the color of text on the screen is, from 1 for
// black to tones for white, and 0 when src is not a color.
func toneOf(src image.Image) int {
	u, ok := src.(*image.Uniform)
	if !ok {
		return 0
	}
	c := color.NRGBAModel.Convert(u.C).(color.NRGBA)
	l := (0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)) / 255
	return 1 + int(math.Round(l*(tones-1)))
}

// toned is maskAt for text on the screen in a color of the tone given, 0
// for the plain coverage. Coverage blended in sRGB looks thin, light text
// most of all, so browsers add contrast to it. This adds as much ink as
// Chromium does on Linux: about 4% to black text and 14% to white.
func (f *tsFace) toned(gid tsfont.GID, part uint8, tone int) *image.Alpha {
	m := f.maskAt(gid, part)
	if m == nil || tone == 0 {
		return m
	}
	key := glyphKey{gid, part, uint8(tone)}
	if t, ok := f.glyphs[key]; ok {
		return t
	}
	k := toneBlack + (toneWhite-toneBlack)*float64(tone-1)/(tones-1)
	t := image.NewAlpha(m.Rect)
	for i, v := range m.Pix {
		a := float64(v) / 255
		t.Pix[i] = uint8(math.Round(255 * (a + k*a*(1-a))))
	}
	f.glyphs[key] = t
	return t
}

// toneBlack and toneWhite are how much toned adds to the half covered
// pixels of black and of white text.
const toneBlack, toneWhite = 0.18, 0.57

// rasterize draws the outline of a glyph of the advance adv with its
// origin dx pixels to the right and dy down.
func (f *tsFace) rasterize(out tsfont.GlyphOutline, dx, dy, adv float64) *image.Alpha {
	pt := func(p ot.SegmentPoint) (float64, float64) {
		x, y := float64(p.X)*f.scale, -float64(p.Y)*f.scale
		switch {
		case f.italic && f.upright:
			y += (x - adv/2) * f.slant
		case f.italic:
			x -= y * f.slant
		}
		return x + dx, y + dy
	}
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for i := range out.Segments {
		for _, p := range out.Segments[i].ArgsSlice() {
			x, y := pt(p)
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
		}
	}
	r := image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1)))
	if r.Empty() || r.Dx() > 4096 || r.Dy() > 4096 {
		return nil
	}
	ox, oy := float64(r.Min.X), float64(r.Min.Y)
	z := vector.NewRasterizer(r.Dx(), r.Dy())
	for _, s := range out.Segments {
		a := s.ArgsSlice()
		var c [6]float32
		for i, p := range a {
			x, y := pt(p)
			c[2*i], c[2*i+1] = float32(x-ox), float32(y-oy)
		}
		switch s.Op {
		case ot.SegmentOpMoveTo:
			z.MoveTo(c[0], c[1])
		case ot.SegmentOpLineTo:
			z.LineTo(c[0], c[1])
		case ot.SegmentOpQuadTo:
			z.QuadTo(c[0], c[1], c[2], c[3])
		case ot.SegmentOpCubeTo:
			z.CubeTo(c[0], c[1], c[2], c[3], c[4], c[5])
		}
	}
	z.ClosePath()
	m := image.NewAlpha(image.Rect(0, 0, r.Dx(), r.Dy()))
	z.Draw(m, m.Bounds(), image.Opaque, image.Point{})
	m.Rect = r
	return m
}

// embolden widens the coverage of a glyph by about a 24th of the size, as
// FreeType emboldens.
func embolden(src *image.Alpha, size float64) *image.Alpha {
	k := max(1, int(math.Round(size/24)))
	r := src.Rect
	nr := image.Rect(r.Min.X, r.Min.Y, r.Max.X+k, r.Max.Y)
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
	return dst
}

// draw draws a shaped run with its pen at x, y; spacing is added after
// each cluster. Color glyphs go to ct in their colors, unless it is nil.
// It returns the advance.
func (f *tsFace) draw(dst draw.Image, src image.Image, ct *colorTarget, s shaped, x, y, spacing float64) float64 {
	start := x
	tone := 0
	if _, ok := dst.(*image.Alpha); f.fine && !ok {
		tone = toneOf(src)
	}
	for i, g := range s.glyphs {
		px, part := f.place(x + g.x)
		py := int(math.Round(y + g.y))
		if f.upright {
			// Upright in vertical text, the glyphs follow one another
			// down the page: placed at 64ths of a pixel there, so that
			// no gaps open between them.
			q := int(math.Floor((y+g.y)*64 + 0.5))
			py, part = q>>6, part|uint8(q&63)<<2
		}
		if ct != nil && (f.drawColor(ct, g.gid, px, py) || f.drawBitmap(ct, g.gid, px, py)) {
		} else if m := f.toned(g.gid, part, tone); m != nil {
			r := m.Rect.Add(image.Pt(px, py))
			draw.DrawMask(dst, r, src, image.Point{}, m, m.Rect.Min, draw.Over)
		}
		x += g.adv
		if spacing != 0 && !g.noSpace && (i+1 == len(s.glyphs) || s.glyphs[i+1].cluster != g.cluster) {
			x += spacing
		}
	}
	return x - start
}

// The methods of font.Face, for single characters.

func (f *tsFace) Close() error { return nil }

func (f *tsFace) Metrics() font.Metrics { return f.metrics }

func (f *tsFace) Kern(r0, r1 rune) fixed.Int26_6 { return 0 }

func (f *tsFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	gid, ok := f.nominal(r)
	adv := fixed.Int26_6(f.advance(gid) * 64)
	px, part := f.place(float64(dot.X) / 64)
	m := f.maskAt(gid, part)
	if m == nil {
		return image.Rectangle{}, emptyMask, image.Point{}, adv, ok
	}
	dr := m.Rect.Add(image.Pt(px, dot.Y.Round()))
	return dr, m, m.Rect.Min, adv, ok
}

func (f *tsFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	gid, ok := f.nominal(r)
	adv := fixed.Int26_6(f.advance(gid) * 64)
	m := f.mask(gid)
	if m == nil {
		return fixed.Rectangle26_6{}, adv, ok
	}
	b := m.Rect
	return fixed.Rectangle26_6{Min: fixed.P(b.Min.X, b.Min.Y), Max: fixed.P(b.Max.X, b.Max.Y)}, adv, ok
}

func (f *tsFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	// The advance of the missing glyph when there is none, as the Go
	// fonts do.
	gid, ok := f.nominal(r)
	return fixed.Int26_6(f.advance(gid) * 64), ok
}

// textRun is a piece of text drawn by one face: shaped by ts, or one
// character at a time by the font's face when ts is nil.
type textRun struct {
	ts   *tsFace
	text string
	ctx  engine.Context
}

// runs splits text into the runs of the faces that draw it.
func (f *Font) runs(text string) []textRun {
	text = f.dropSoftDots(text)
	var out []textRun
	start := 0
	var cur *tsFace
	for i, r := range text {
		var ts *tsFace
		if cur != nil && cur.fine && (unicode.Is(unicode.Mn, r) || joiner(r)) && cur.has(r) {
			// Of the fonts of the system most have the joiners: those in
			// an emoji stay with the font of the emoji.
			ts = cur
		} else if t, ok := f.chain.pickNext(r, nextRune(text[i:])).(*tsFace); ok && (t.has(r) || r == 0xa0 && t.has(' ')) {
			ts = t
		} else if cur != nil && (unicode.Is(unicode.Mn, r) || joiner(r)) {
			ts = cur // a mark stays with its base
		} else if cur == nil && joiner(r) {
			// A joiner at the start goes with what follows.
			for _, n := range text[i:] {
				if !joiner(n) {
					if t, ok := f.chain.pick(n).(*tsFace); ok && t.has(n) {
						ts = t
					}
					break
				}
			}
		}
		if i > 0 && ts != cur {
			out = append(out, textRun{ts: cur, text: text[start:i]})
			start = i
		}
		cur = ts
	}
	if start < len(text) {
		out = append(out, textRun{ts: cur, text: text[start:]})
	}
	return out
}

// dropSoftDots leaves out a combining dot above after a soft-dotted
// letter, such as the one of a lowercased İ, when no font has it: the
// letter's own dot stands for it, as fonts that have it draw the pair.
func (f *Font) dropSoftDots(text string) string {
	if !strings.ContainsRune(text, 0x307) {
		return text
	}
	has := func(base, r rune) bool {
		face := f.face
		if f.chain != nil {
			face = f.chain.pick(base)
		}
		if t, ok := face.(*tsFace); ok {
			return t.has(r)
		}
		_, ok := face.GlyphAdvance(r)
		return ok
	}
	var b strings.Builder
	prev := rune(-1)
	for _, r := range text {
		if r == 0x307 && engine.SoftDotted(prev) && !has(prev, r) && !has(r, r) {
			continue
		}
		b.WriteRune(r)
		prev = r
	}
	return b.String()
}

func joiner(r rune) bool { return r == 0x200d || r == 0x200c }

// nextRune returns the character after the first of s, or 0.
func nextRune(s string) rune {
	_, n := utf8.DecodeRuneInString(s)
	r, _ := utf8.DecodeRuneInString(s[n:])
	if r == utf8.RuneError {
		return 0
	}
	return r
}

// spacedRune tells whether letter-spacing spaces the cluster that
// starts with r.
func spacedRune(r rune) bool { return !unspaced(r) }

// unspaced tells whether letter-spacing leaves out the space after r.
func unspaced(r rune) bool { return joiner(r) || engine.Cursive(r) }

// keepJoiners is dropIgnorable for shaped text: the joiners stay, as they
// choose the forms of the letters around them.
func keepJoiners(s string) string {
	if !strings.ContainsFunc(s, ignorable) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if ignorable(r) && !joiner(r) {
			return -1
		}
		return r
	}, s)
}

// HasFeature implements engine.FeatureChecker: whether the first
// available font substitutes glyphs for the OpenType feature tag.
func (f *Font) HasFeature(tag string) bool {
	tf, ok := f.primary.(*tsFace)
	if !ok || len(tag) != 4 {
		return false
	}
	t := ot.MustNewTag(tag)
	for _, ft := range tf.face.GSUB.Features {
		if ft.Tag == t {
			return true
		}
	}
	return false
}

// SubstitutesAll implements engine.SubstitutionChecker: whether the
// first available font has a glyph for each character of text that the
// OpenType feature tag substitutes, as font-variant-position asks.
func (f *Font) SubstitutesAll(text, tag string) bool {
	tf, ok := f.primary.(*tsFace)
	if !ok || len(tag) != 4 {
		return false
	}
	t := ot.MustNewTag(tag)
	var lookups []uint16
	for _, ft := range tf.face.GSUB.Features {
		if ft.Tag == t {
			lookups = append(lookups, ft.LookupListIndices...)
		}
	}
	if len(lookups) == 0 {
		return false
	}
	for _, r := range text {
		if ignorable(r) {
			continue
		}
		gid, ok := tf.nominal(r)
		if !ok {
			return false
		}
		covered := false
		for _, i := range lookups {
			if int(i) >= len(tf.face.GSUB.Lookups) {
				continue
			}
			for _, sub := range tf.face.GSUB.Lookups[i].Subtables {
				if _, ok := sub.Cov().Index(tables.GlyphID(gid)); ok {
					covered = true
					break
				}
			}
			if covered {
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}

// shapes tells whether some of the text of the font is shaped.
func (f *Font) shapes() bool {
	if f.chain == nil {
		return false
	}
	for _, c := range f.chain.faces {
		if _, ok := c.(*tsFace); ok {
			return true
		}
	}
	return false
}

// shapedRuns splits text of a font that shapes into the runs of its
// faces, each with the text around it: that of c, and that of the other
// runs, which only a run at the edge of text shares a face with.
func (f *Font) shapedRuns(text string, c engine.Context) []textRun {
	text = f.dropSoftDots(text)
	runs := f.runs(text)
	at := 0
	for i := range runs {
		end := at + len(runs[i].text)
		runs[i].ctx = engine.Context{Pre: c.Pre + text[:at], Post: text[end:] + c.Post,
			SamePre: c.SamePre && at == 0, SamePost: c.SamePost && end == len(text)}
		at = end
	}
	return runs
}

// shapedWidth measures text of a font that shapes, in the context c.
func (f *Font) shapedWidth(text string, c engine.Context) float64 {
	w := 0.0
	for _, r := range f.shapedRuns(text, c) {
		if r.ts != nil {
			w += r.ts.shapeIn(r.text, r.ctx, false).width
		} else {
			w += float64(font.MeasureString(f.face, dropIgnorable(r.text))) / 64
		}
	}
	return w
}

// keepJoinersIn is keepJoiners for the text of a context.
func keepJoinersIn(c engine.Context) engine.Context {
	c.Pre, c.Post = keepJoiners(c.Pre), keepJoiners(c.Post)
	return c
}

// WidthIn implements engine.ContextShaper.
func (f *Font) WidthIn(text string, c engine.Context) float64 {
	if !f.shapes() {
		return f.Width(text)
	}
	return f.shapedWidth(keepJoiners(text), keepJoinersIn(c))
}

// drawShaped draws text of a font that shapes, in the context c,
// starting at the pen of d.
func (f *Font) drawShaped(d *font.Drawer, ct *colorTarget, text string, c engine.Context, rtl bool, spacing float64) {
	runs := f.shapedRuns(text, c)
	if rtl {
		for i, j := 0, len(runs)-1; i < j; i, j = i+1, j-1 {
			runs[i], runs[j] = runs[j], runs[i]
		}
	}
	for _, r := range runs {
		if r.ts != nil {
			s := r.ts.shapeIn(r.text, r.ctx, !rtl)
			if rtl && !rtlScript(r.text) {
				// Shaped left to right: in visual order.
				s = r.ts.shape(engine.VisualText(r.text))
			}
			adv := r.ts.draw(d.Dst, d.Src, ct, s, float64(d.Dot.X)/64, float64(d.Dot.Y)/64, spacing)
			d.Dot.X += fixed.Int26_6(math.Round(adv * 64))
			continue
		}
		t := dropIgnorable(r.text)
		if rtl {
			t = engine.VisualText(t)
		}
		if spacing != 0 {
			rs := []rune(t)
			for i, c := range rs {
				d.DrawString(string(c))
				if engine.SpacedAt(rs, i, spacedRune, rtl) {
					d.Dot.X += fixed.Int26_6(spacing * 64)
				}
			}
		} else {
			d.DrawString(t)
		}
	}
}

// tsAspect is the size of metric of a web font, in em; see
// engine.Aspecter.
func tsAspect(src *tsfont.Face, w *engine.WebFont, d engine.FontDesc, metric string) float64 {
	src = tsfont.NewFace(src.Font)
	setVariations(src, d, w)
	upem := float64(src.Upem())
	adv := func(r rune) float64 {
		g, ok := src.NominalGlyph(r)
		if !ok || g == 0 {
			return 0
		}
		return float64(src.HorizontalAdvance(g)) / upem
	}
	// The top of a glyph, when the font does not tell the height.
	top := func(r rune) float64 {
		g, ok := src.NominalGlyph(r)
		if !ok || g == 0 {
			return 0
		}
		e, ok := src.GlyphExtents(g)
		if !ok {
			return 0
		}
		return float64(e.YBearing) / upem
	}
	switch metric {
	case "ex-height":
		if v := float64(src.LineMetric(tsfont.XHeight)); v > 0 {
			return v / upem
		}
		return top('x')
	case "cap-height":
		if v := float64(src.LineMetric(tsfont.CapHeight)); v > 0 {
			return v / upem
		}
		return top('H')
	case "ch-width":
		return adv('0')
	case "ic-width":
		return adv(0x6c34)
	case "ic-height":
		if g, ok := src.NominalGlyph(0x6c34); ok && g != 0 {
			return 1
		}
	}
	return 0
}
