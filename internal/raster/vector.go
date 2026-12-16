package raster

import (
	"fmt"
	"image"
	"math"
	"sync"

	tsfont "github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// This file gives what painting to vectors, as for a PDF, needs from
// the painter: the glyphs of text with their outlines, placed as
// drawText places them, and the drawing of operations that have no
// vector form into an image of their own.

// PaintArea draws ops into a new transparent image of the area r of the
// page, in device pixels. The fixed operations are placed as if the
// viewport were at vx, vy on the page.
func PaintArea(ops []engine.Op, r image.Rectangle, vx, vy float64) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	paintOpsAt(dst, ops, float64(r.Min.X), float64(r.Min.Y), float64(r.Min.X)-vx, float64(r.Min.Y)-vy)
	return dst
}

// Seg is a segment of an outline: a move to the point P[0], P[1], which
// closes the contour before, or a line, quadratic or cubic curve to the
// last point of P, by Op 'M', 'L', 'Q' or 'C'. The contours are closed.
type Seg struct {
	Op byte
	P  [6]float64
}

// Glyph is a glyph of a run of text, placed.
type Glyph struct {
	X, Y float64 // the origin of the glyph, on the baseline
	// Key is the same for glyphs that have the same outline.
	Key string
	// Path is the outline, in pixels from the origin with y down.
	Path []Seg
	// Bold is how far to the right the outline is smeared, as a font is
	// emboldened that has no bold face; 0 for none.
	Bold float64
	// Color is set for a glyph that is drawn in color, from COLR or as a
	// bitmap, which has no outline to draw it with: Text holds the
	// characters that it draws, to draw them as an image.
	Color bool
	Text  string
}

// outlineKey is a glyph of a face, which caches its outline.
type outlineKey struct {
	face any
	gid  uint32
	bold bool
}

var (
	outlineMu    sync.Mutex
	outlineCache = map[outlineKey]Glyph{}
)

// Glyphs returns the glyphs of the text of op, which is in font f, as
// drawText draws them; Rot and ScaleX are left to the caller.
func (f *Font) Glyphs(op engine.Op) []Glyph {
	g := &glyphList{f: f, color: !op.Mono}
	x := op.X
	if !f.fine {
		x = math.Round(x)
	}
	y := math.Round(op.Y)
	if f.by.Upright {
		y = op.Y
	}
	dot := fixed.Point26_6{X: fixed.Int26_6(math.Round(x * 64)), Y: fixed.Int26_6(math.Round(y * 64))}
	text := dropIgnorable(f.dropSoftDots(op.Text))
	if f.shapes() {
		runs := f.shapedRuns(keepJoiners(op.Text), keepJoinersIn(op.Ctx))
		if op.RTL {
			for i, j := 0, len(runs)-1; i < j; i, j = i+1, j-1 {
				runs[i], runs[j] = runs[j], runs[i]
			}
		}
		for _, r := range runs {
			if r.ts != nil {
				s := r.ts.shapeIn(r.text, r.ctx, !op.RTL)
				// The clusters count the characters of the context too.
				runes := []rune(r.ctx.Pre + r.text)
				if op.RTL && !rtlScript(r.text) {
					s = r.ts.shape(engine.VisualText(r.text))
					runes = []rune(engine.VisualText(r.text))
				}
				adv := g.shaped(r.ts, s, runes, float64(dot.X)/64, float64(dot.Y)/64, op.Spacing)
				dot.X += fixed.Int26_6(math.Round(adv * 64))
				continue
			}
			t := dropIgnorable(r.text)
			if op.RTL {
				t = engine.VisualText(t)
			}
			dot = g.drawString(t, dot, op.Spacing, op.RTL)
		}
	} else {
		if op.RTL {
			text = engine.VisualText(text)
		}
		g.drawString(text, dot, op.Spacing, op.RTL)
	}
	return g.out
}

// glyphList collects glyphs.
type glyphList struct {
	f     *Font
	out   []Glyph
	color bool // color glyphs are drawn in their colors
	buf   sfnt.Buffer
}

// shaped adds the glyphs of a shaped run with its pen at x, y, as
// tsFace.draw places them, and returns the advance.
func (g *glyphList) shaped(ts *tsFace, s shaped, runes []rune, x, y, spacing float64) float64 {
	start := x
	for i, sg := range s.glyphs {
		if g.color && ts.isColor(sg.gid) {
			// The characters of its cluster: up to the next cluster
			// after it, in either direction.
			end := len(runes)
			for _, o := range s.glyphs {
				if o.cluster > sg.cluster && o.cluster < end {
					end = o.cluster
				}
			}
			if sg.cluster < end && end <= len(runes) {
				g.out = append(g.out, Glyph{X: x + sg.x, Y: math.Round(y + sg.y), Color: true, Text: string(runes[sg.cluster:end])})
			}
		} else {
			g.addTS(ts, sg.gid, x+sg.x, math.Round(y+sg.y))
		}
		x += sg.adv
		if spacing != 0 && !sg.noSpace && (i+1 == len(s.glyphs) || s.glyphs[i+1].cluster != sg.cluster) {
			x += spacing
		}
	}
	return x - start
}

// drawString adds the glyphs of text drawn one character after the other
// from dot, as font.Drawer draws them, with letter-spacing, and returns
// where the pen ends.
func (g *glyphList) drawString(text string, dot fixed.Point26_6, spacing float64, rtl bool) fixed.Point26_6 {
	if spacing != 0 {
		rs := []rune(text)
		for i, c := range rs {
			dot = g.drawString(string(c), dot, 0, rtl)
			if engine.SpacedAt(rs, i, spacedRune, rtl) {
				dot.X += fixed.Int26_6(spacing * 64)
			}
		}
		return dot
	}
	face := g.f.face
	prev := rune(-1)
	for _, c := range text {
		if prev >= 0 {
			dot.X += face.Kern(prev, c)
		}
		dot.X += g.rune(dot, c)
		prev = c
	}
	return dot
}

// rune adds the glyph of c with its origin at dot, as the face of the
// font draws it, and returns its advance.
func (g *glyphList) rune(dot fixed.Point26_6, c rune) fixed.Int26_6 {
	bs, ok := g.f.face.(blankSpaces)
	if !ok {
		adv, _ := g.f.face.GlyphAdvance(c)
		return adv
	}
	if w, ok := bs.blank(c); ok {
		return w
	}
	adv, _ := bs.GlyphAdvance(c)
	c = bs.hyphen(c)
	leaf := bs.Face
	if ch, ok := leaf.(chainFace); ok {
		leaf = ch.pick(c)
	}
	x, y := float64(dot.X)/64, float64(dot.Y)/64
	switch lf := leaf.(type) {
	case nil:
	case *tsFace:
		gid, _ := lf.nominal(c)
		g.addTS(lf, gid, x, math.Round(y))
	default:
		src, ok := g.f.sources[leaf]
		if !ok {
			break
		}
		gi, err := src.font.GlyphIndex(&g.buf, c)
		if err != nil {
			gi = 0
		}
		bold := 0.0
		if sf, ok := leaf.(synthFace); ok && sf.bold {
			bold = float64(max(1, int(math.Round(sf.size/24))))
		}
		g.addOT(src, gi, bold, x, y)
	}
	return adv
}

// addTS adds the glyph gid of a face shaped with go-text.
func (g *glyphList) addTS(ts *tsFace, gid ot.GID, x, y float64) {
	key := outlineKey{ts, uint32(gid), false}
	outlineMu.Lock()
	gl, ok := outlineCache[key]
	outlineMu.Unlock()
	if !ok {
		gl = Glyph{Key: fmt.Sprintf("t%p/%d", ts, gid)}
		if out, ok := ts.face.GlyphDataOutline(gid); ok {
			adv := float64(ts.face.HorizontalAdvance(gid)) * ts.scale
			pt := func(p ot.SegmentPoint) (float64, float64) {
				x, y := float64(p.X)*ts.scale, -float64(p.Y)*ts.scale
				switch {
				case ts.italic && ts.upright:
					y += (x - adv/2) * ts.slant
				case ts.italic:
					x -= y * ts.slant
				}
				return x, y
			}
			for _, s := range out.Segments {
				seg := Seg{Op: map[ot.SegmentOp]byte{ot.SegmentOpMoveTo: 'M', ot.SegmentOpLineTo: 'L', ot.SegmentOpQuadTo: 'Q', ot.SegmentOpCubeTo: 'C'}[s.Op]}
				for i, p := range s.ArgsSlice() {
					seg.P[2*i], seg.P[2*i+1] = pt(p)
				}
				gl.Path = append(gl.Path, seg)
			}
		}
		if ts.bold {
			gl.Bold = float64(max(1, int(math.Round(ts.size/24))))
		}
		storeOutline(key, gl)
	}
	gl.X, gl.Y = x, y
	if len(gl.Path) > 0 {
		g.out = append(g.out, gl)
	}
}

// addOT adds the glyph gi of an OpenType font of x/image.
func (g *glyphList) addOT(src otSource, gi sfnt.GlyphIndex, bold, x, y float64) {
	key := outlineKey{src, uint32(gi), bold > 0}
	outlineMu.Lock()
	gl, ok := outlineCache[key]
	outlineMu.Unlock()
	if !ok {
		gl = Glyph{Key: fmt.Sprintf("o%p/%g/%t/%d/%g", src.font, src.size, src.italic, gi, bold), Bold: bold}
		ppem := fixed.Int26_6(math.Round(src.size * 64))
		var buf sfnt.Buffer
		if segs, err := src.font.LoadGlyph(&buf, gi, ppem, nil); err == nil {
			sk := 0.0
			if src.italic {
				sk = skew
			}
			for _, s := range segs {
				seg := Seg{Op: map[sfnt.SegmentOp]byte{sfnt.SegmentOpMoveTo: 'M', sfnt.SegmentOpLineTo: 'L', sfnt.SegmentOpQuadTo: 'Q', sfnt.SegmentOpCubeTo: 'C'}[s.Op]}
				for i, p := range s.Args[:segPoints(s.Op)] {
					px, py := float64(p.X)/64, float64(p.Y)/64
					seg.P[2*i], seg.P[2*i+1] = px-py*sk, py
				}
				gl.Path = append(gl.Path, seg)
			}
		}
		storeOutline(key, gl)
	}
	gl.X, gl.Y = x, y
	if len(gl.Path) > 0 {
		g.out = append(g.out, gl)
	}
}

func segPoints(op sfnt.SegmentOp) int {
	switch op {
	case sfnt.SegmentOpQuadTo:
		return 2
	case sfnt.SegmentOpCubeTo:
		return 3
	}
	return 1
}

func storeOutline(key outlineKey, gl Glyph) {
	outlineMu.Lock()
	if len(outlineCache) > 50000 {
		outlineCache = map[outlineKey]Glyph{}
	}
	outlineCache[key] = gl
	outlineMu.Unlock()
}

// isColor tells whether the glyph gid is drawn in color, from COLR or
// as a bitmap, as tsFace.draw draws it.
func (f *tsFace) isColor(gid ot.GID) bool {
	if f.palette != nil {
		if _, ok := f.face.GlyphDataColor(gid); ok {
			return true
		}
	}
	if len(f.face.BitmapSizes()) > 0 {
		if _, ok := f.face.GlyphData(gid).(tsfont.GlyphBitmap); ok {
			return true
		}
	}
	return false
}
