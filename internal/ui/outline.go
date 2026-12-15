//go:build windows

package ui

import (
	"encoding/binary"
	"math"
	"strconv"
	"unsafe"
)

// The outlines of text, for SVG, come from a path that ExtTextOut draws
// in: that gives the same glyphs as on the page, also of the fonts that
// Windows takes for characters that the font does not have, and of text
// that Uniscribe shapes, which GetGlyphOutline does not know of. The font
// is made so large that a pixel is a unit of its design (or half of one,
// or less), where hinting and rounding do nothing.

// outlineFace is a font at the size that its outlines are taken at.
type outlineFace struct {
	h    uintptr
	em   float64 // the size, 0 for a font without outlines
	runs map[string]*outlineRun
}

// outlineRun is the path of a text in pixels of its outlineFace, with the
// pen at 0, 0 at the start and y down.
type outlineRun struct {
	pts   []point
	types []byte // PT_MOVETO and so on, of each point
	adv   float64
}

// outlineFace returns the large font of f, made once for all its sizes.
func (f *gdiFont) outlineFace() *outlineFace {
	lf := f.lf
	lf.Height = 0
	if o, ok := f.fs.outlines[lf]; ok {
		return o
	}
	o := &outlineFace{runs: map[string]*outlineRun{}}
	if f.fs.outlines == nil {
		f.fs.outlines = map[logFont]*outlineFace{}
	}
	f.fs.outlines[lf] = o
	f.fs.selectFont(f.h)
	otm := outlineMetrics(f.fs.dc)
	if otm == nil {
		return o
	}
	em := int32(binary.LittleEndian.Uint32(otm[96:])) // otmEMSquare
	if em < 16 || em > 16384 {
		return o
	}
	for em < 2000 {
		em *= 2
	}
	lf.Height = -em
	if o.h = createFont(&lf); o.h != 0 {
		o.em = float64(em)
	}
	return o
}

// outlineMetrics returns the OUTLINETEXTMETRICW of the font of dc, as
// 64-bit Windows lays it out, or nil when it has none.
func outlineMetrics(dc uintptr) []byte {
	n, _, _ := procGetOutlineTextMetricsW.Call(dc, 0, 0)
	if n < 200 {
		return nil
	}
	buf := make([]byte, n)
	if r, _, _ := procGetOutlineTextMetricsW.Call(dc, n, uintptr(unsafe.Pointer(&buf[0]))); r == 0 {
		return nil
	}
	return buf
}

// run returns the path of text.
func (o *outlineFace) run(fs *gdiFonts, text string) *outlineRun {
	if r, ok := o.runs[text]; ok {
		return r
	}
	r := &outlineRun{}
	u := utf16(text)
	if len(u) > 0 {
		fs.selectFont(o.h)
		var sz size
		procGetTextExtentPoint32W.Call(fs.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&sz)))
		r.adv = float64(sz.cx)
		var opts uintptr
		if rtlText(text) {
			opts = etoRTLReading
		}
		// An opaque background would be in the path too.
		procSetBkMode.Call(fs.dc, 1)     // TRANSPARENT
		procSetTextAlign.Call(fs.dc, 24) // TA_BASELINE | TA_LEFT
		procBeginPath.Call(fs.dc)
		procExtTextOutW.Call(fs.dc, 0, 0, opts, 0, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), 0)
		procEndPath.Call(fs.dc)
		if n, _, _ := procGetPath.Call(fs.dc, 0, 0, 0); int32(n) > 0 {
			r.pts, r.types = make([]point, n), make([]byte, n)
			if m, _, _ := procGetPath.Call(fs.dc, uintptr(unsafe.Pointer(&r.pts[0])), uintptr(unsafe.Pointer(&r.types[0])), n); m != n {
				r.pts, r.types = nil, nil
			}
		}
		procAbortPath.Call(fs.dc)
	}
	if len(o.runs) > 5000 {
		clear(o.runs)
	}
	o.runs[text] = r
	return r
}

// rtlText tells that text has letters of a script written from right to
// left, which is then in logical order.
func rtlText(text string) bool {
	for _, r := range text {
		if r >= 0x590 && r <= 0x8ff || r >= 0xfb1d && r <= 0xfdff || r >= 0xfe70 && r <= 0xfeff || r >= 0x10800 && r <= 0x10fff || r >= 0x1e800 && r <= 0x1efff {
			return true
		}
	}
	return false
}

// Outline implements engine.Outliner.
func (f *gdiFont) Outline(text string, x, y, k float64) (string, float64) {
	o := f.outlineFace()
	if o.em == 0 {
		return "", f.Width(text) * k
	}
	r := o.run(f.fs, text)
	k *= f.em / o.em
	// A hundredth of a pixel of text of a usual size, and more digits for
	// tiny text, which is shown enlarged.
	digits := max(2, int(math.Ceil(math.Log10(4000/k/o.em))))
	b := make([]byte, 0, len(r.pts)*12)
	num := func(p point) {
		b = strconv.AppendFloat(b, x+float64(p.x)*k, 'f', digits, 64)
		b = append(b, ' ')
		b = strconv.AppendFloat(b, y+float64(p.y)*k, 'f', digits, 64)
	}
	for i := 0; i < len(r.pts); i++ {
		t := r.types[i]
		n := 1
		switch t &^ 1 { // without PT_CLOSEFIGURE
		case 6: // PT_MOVETO
			b = append(b, 'M')
		case 2: // PT_LINETO
			b = append(b, 'L')
		case 4: // PT_BEZIERTO, three points
			b = append(b, 'C')
			n = min(3, len(r.pts)-i)
		}
		for j := range n {
			if j > 0 {
				b = append(b, ' ')
			}
			num(r.pts[i+j])
		}
		i += n - 1
		if r.types[i]&1 != 0 {
			b = append(b, 'Z')
		}
	}
	return string(b), r.adv * k
}
