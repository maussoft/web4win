package raster

import (
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"math"

	tsfont "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype/tables"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/webfont"
)

// colorTarget is where the color glyphs of text are drawn, in the colors
// of their palette, while the rest of the text may go to a mask.
type colorTarget struct {
	dst     draw.Image
	text    color.NRGBA // for the entries of the foreground color
	aliased bool
}

// fontPalette returns the colors of the palette pal of a color font: the
// CPAL table of data with the colors of pal over them; nil when the font
// has no color glyphs (in COLR version 0).
func fontPalette(face *tsfont.Face, data []byte, pal *engine.Palette) []color.NRGBA {
	if face.COLR == nil || len(face.CPAL) == 0 {
		return nil
	}
	if pal != nil && pal.Mix != nil {
		a, b := fontPalette(face, data, pal.Mix[0]), fontPalette(face, data, pal.Mix[1])
		t := pal.MixPart
		for j := range a {
			a[j] = mixColor(a[j], b[j], t)
		}
		return a
	}
	i := 0
	if pal != nil {
		i = pal.Base
		if pal.Light || pal.Dark {
			i = paletteOfType(webfont.Table(data, "CPAL"), len(face.CPAL), pal.Dark)
		}
	}
	if i < 0 || i >= len(face.CPAL) {
		i = 0
	}
	out := make([]color.NRGBA, len(face.CPAL[i]))
	for j, c := range face.CPAL[i] {
		out[j] = color.NRGBA{c.Red, c.Green, c.Blue, c.Alpha}
	}
	if pal != nil {
		for _, o := range pal.Override {
			if o.Index < len(out) {
				out[o.Index] = rgba(o.Color)
			}
		}
	}
	return out
}

// paletteOfType returns the first palette of a CPAL table (of version 1)
// for a light background, or a dark one; 0 when there is none.
func paletteOfType(t []byte, n int, dark bool) int {
	be := binary.BigEndian
	if len(t) < 12 || be.Uint16(t) < 1 {
		return 0
	}
	at := 12 + 2*n // after colorRecordIndices
	if at+4 > len(t) {
		return 0
	}
	off := int(be.Uint32(t[at:]))
	bit := uint32(1)
	if dark {
		bit = 2
	}
	for i := range n {
		p := off + 4*i
		if off == 0 || p+4 > len(t) {
			break
		}
		if be.Uint32(t[p:])&bit != 0 {
			return i
		}
	}
	return 0
}

// drawColor draws the glyph gid in its colors with its origin at x, y,
// when it is a color glyph of version 0 of COLR.
func (f *tsFace) drawColor(ct *colorTarget, gid tsfont.GID, x, y int) bool {
	if f.palette == nil {
		return false
	}
	g, ok := f.face.GlyphDataColor(gid)
	if !ok {
		return false
	}
	layers, ok := g.Paint.(tables.PaintColrLayersResolved)
	if !ok {
		return false
	}
	for _, l := range layers {
		m := f.mask(tsfont.GID(l.GlyphID))
		if m == nil {
			continue
		}
		c := ct.text
		if int(l.PaletteIndex) < len(f.palette) {
			c = f.palette[l.PaletteIndex]
		}
		if ct.aliased {
			a := image.NewAlpha(m.Rect)
			for i, v := range m.Pix {
				if v >= 128 {
					a.Pix[i] = 255
				}
			}
			m = a
		}
		r := m.Rect.Add(image.Pt(x, y))
		draw.DrawMask(ct.dst, r, image.NewUniform(c), image.Point{}, m, m.Rect.Min, draw.Over)
	}
	return true
}

// mixColor mixes two colors in sRGB with premultiplied alpha, t of b.
func mixColor(a, b color.NRGBA, t float64) color.NRGBA {
	aa, ba := float64(a.A)/255, float64(b.A)/255
	alpha := aa*(1-t) + ba*t
	if alpha <= 0 {
		return color.NRGBA{}
	}
	ch := func(x, y uint8) uint8 {
		v := (float64(x)*aa*(1-t) + float64(y)*ba*t) / alpha
		return uint8(math.Round(max(0, min(255, v))))
	}
	return color.NRGBA{ch(a.R, b.R), ch(a.G, b.G), ch(a.B, b.B), uint8(math.Round(alpha * 255))}
}
