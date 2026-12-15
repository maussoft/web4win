package engine

import (
	"strings"

	"golang.org/x/net/html"
)

// CanvasText is text of a canvas 2D context, as outlines.
type CanvasText struct {
	Path    string  // the outlines of the glyphs, path data, y down, the pen at 0, 0
	Width   float64 // the advance
	Ascent  float64 // of the font, above the baseline
	Descent float64 // below it, positive
	Size    float64 // the font size
}

// CanvasFontValid tells whether font is a value of the font shorthand
// that the font of a canvas 2D context takes: no CSS-wide keywords or
// variables.
func CanvasFontValid(font string) bool {
	font = strings.TrimSpace(font)
	switch strings.ToLower(font) {
	case "", "inherit", "initial", "unset", "revert", "revert-layer":
		return false
	}
	return !strings.Contains(strings.ToLower(font), "var(") && supportsDecl("font", font)
}

// CanvasText returns the outlines of text in font, the font shorthand of
// a canvas 2D context, whose relative sizes are relative to the font of
// the canvas element n, or to 10px sans-serif when it has no style. ok is
// false without fonts that give outlines, or when font is not valid.
func (d *Document) CanvasText(n *html.Node, font, text string, fonts FontSource) (t CanvasText, ok bool) {
	if fonts == nil {
		fonts = d.fonts
	}
	if fonts == nil || !CanvasFontValid(font) {
		return t, false
	}
	parent := rootStyle(1024, 768, 1)
	parent.FontSize, parent.FontFamily = 10, []string{"sans-serif"}
	if ns := d.styles[n]; ns != nil && ns.st.scale > 0 {
		parent.FontSize = ns.st.FontSize / ns.st.scale
		parent.FontFamily = ns.st.FontFamily
	}
	st := parent.inherit()
	st.set("font", strings.TrimSpace(font), parent, d.baseURL)
	if st.FontSize <= 0 || len(st.FontFamily) == 0 {
		return t, false
	}
	fd := d.fontDesc(st, fonts)
	fd.Size = svgFontRef
	fd.OpticalSize = 0
	f := fonts.Font(fd)
	o, ok := f.(Outliner)
	if !ok {
		return t, false
	}
	k := st.FontSize / svgFontRef
	t.Path, t.Width = o.Outline(text, 0, 0, k)
	t.Ascent, t.Descent, t.Size = f.Ascent()*k, f.Descent()*k, st.FontSize
	return t, true
}
