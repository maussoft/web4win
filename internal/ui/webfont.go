//go:build windows

package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync/atomic"
	"unsafe"

	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/webfont"
)

var procAddFontMemResourceEx = gdi32.NewProc("AddFontMemResourceEx")

// The web fonts of @font-face rules are installed for the process with
// AddFontMemResourceEx, each under a private name, and drawn like other
// GDI fonts. GDI draws all the text of a font with one face: the first
// face of the first family with web fonts that has the space in its
// unicode-range. The faces for other characters are not used.

// webSeq numbers the web fonts of the process, as GDI finds the first of
// two fonts with the same name.
var webSeq atomic.Int32

// webFace is a web font installed for the process.
type webFace struct {
	name string
	info webfont.Info
}

// HasLocal implements engine.LocalFonts.
func (fs *gdiFonts) HasLocal(name string) bool {
	_, ok := fs.installed[strings.ToLower(name)]
	return ok
}

// pickWeb returns the web font that draws text of d, or nil when the
// first family that can be used is an installed font, and the families
// that are not those of @font-face rules. The families of @font-face
// rules are not looked for among the installed fonts. The other families
// are also what the text falls back to when GDI does not take the web
// font, so that it does not end up in the default serif font.
func pickWeb(d engine.FontDesc) (*engine.WebFont, []string) {
	var web *engine.WebFont
	var rest []string
	for i, fam := range d.Family {
		if i >= len(d.Web) || d.Web[i] == nil {
			rest = append(rest, fam)
			continue
		}
		if len(rest) > 0 || web != nil {
			continue
		}
		for _, w := range d.Web[i] {
			if w.Covers(' ') {
				web = w
				break
			}
		}
	}
	return web, rest
}

// webKey tells installed web fonts apart: the data of the font, and for a
// variable font its place on its axes.
type webKey struct {
	data *byte
	axes string
}

// install installs the font of w for text of d and returns its face name,
// "" when GDI does not take it. A variable font is installed once for each
// weight and other axes that the page uses.
func (fs *gdiFonts) install(w *engine.WebFont, d engine.FontDesc) (webFace, bool) {
	if w.Data == nil {
		name, ok := fs.installed[strings.ToLower(w.Local)]
		return webFace{name: name}, ok
	}
	if fs.web == nil {
		fs.web = map[webKey]webFace{}
	}
	k := webKey{data: &w.Data[0]}
	axes := webfont.AxesOf(w.Data, w.Axes(d))
	if axes != nil {
		k.axes = fmt.Sprint(axes)
	}
	if f, ok := fs.web[k]; ok {
		return f, f.name != ""
	}
	name := "web4win font " + strconv.Itoa(int(webSeq.Add(1)))
	src := w.Data
	if axes != nil {
		if data, ok := webfont.Instance(w.Data, axes); ok {
			src = data
		}
	}
	f := webFace{info: webfont.ReadInfo(src)}
	if data, err := webfont.Rename(src, name); err == nil {
		var n uint32
		h, _, _ := procAddFontMemResourceEx.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0, uintptr(unsafe.Pointer(&n)))
		if h != 0 && n > 0 {
			f.name = name
		}
	}
	// The font data stays referenced, so the key is not reused.
	fs.webData = append(fs.webData, w.Data)
	fs.web[k] = f
	return f, f.name != ""
}

// webFont creates the GDI font of a web font.
func (fs *gdiFonts) webFont(d engine.FontDesc, w *engine.WebFont) engine.Font {
	face, ok := fs.install(w, d)
	if !ok {
		return nil
	}
	size := math.Max(1, d.Size)
	if w.SizeAdjust > 0 {
		size *= w.SizeAdjust
	}
	px := int32(math.Round(size))
	weight, italic := int32(400), false
	if face.info.Weight > 0 {
		weight = int32(face.info.Weight)
	}
	italic = face.info.Italic
	if w.Data == nil {
		weight, italic = int32(d.Weight), d.Italic
	}
	if w.SynthBold {
		weight = 700
	}
	italic = italic || w.SynthItalic
	key := "web:" + face.name + "|" + itoa(int(px)) + "|" + itoa(int(weight)) + "|" + map[bool]string{true: "i"}[italic] +
		"|" + strconv.FormatFloat(w.Ascent, 'f', -1, 64) + "|" + strconv.FormatFloat(w.Descent, 'f', -1, 64) + "|" + strconv.FormatFloat(w.LineGap, 'f', -1, 64) + "|" + d.Lang
	if f, ok := fs.cache[key]; ok {
		return f
	}
	lf := logFont{Height: -px, Weight: weight, Quality: 5}
	if italic {
		lf.Italic = 1
	}
	lf.CharSet = 1
	lf.setFace(face.name)
	h := createFont(&lf)
	fs.selectFont(h)
	var tm textMetric
	procGetTextMetricsW.Call(fs.dc, uintptr(unsafe.Pointer(&tm)))
	f := &gdiFont{fs: fs, h: h, lf: lf, em: float64(px), asc: float64(tm.Ascent), desc: float64(tm.Descent),
		lineH: float64(tm.Height + tm.ExternalLeading), widths: map[string]float64{}}
	gap := f.lineH - f.asc - f.desc
	if w.Ascent >= 0 {
		f.asc = math.Round(w.Ascent * size)
	}
	if w.Descent >= 0 {
		f.desc = math.Round(w.Descent * size)
	}
	if w.LineGap >= 0 {
		gap = math.Round(w.LineGap * size)
	}
	f.lineH = f.asc + f.desc + max(0, gap)
	fs.cache[key] = f
	return f
}
