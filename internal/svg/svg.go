// Package svg draws SVG images with oksvg: inline <svg> elements and SVG
// files in <img> and CSS. oksvg handles shapes, paths, groups, transforms,
// strokes and gradients; text, filters, masks and patterns are left out.
package svg

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"regexp"
	"strconv"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// The largest image drawn, in pixels per side.
const maxSide = 4096

// Image is an SVG drawn at a higher resolution than its size in CSS
// pixels, so that it stays sharp when the page is scaled.
type Image struct {
	*image.RGBA
	W, H float64 // the size in CSS pixels
}

// LogicalSize returns the size in CSS pixels.
func (i *Image) LogicalSize() (float64, float64) { return i.W, i.H }

var currentColorRe = regexp.MustCompile(`(?i)currentcolor`)

// IsSVG tells whether data looks like an SVG file.
func IsSVG(data []byte) bool {
	head := strings.TrimSpace(string(data[:min(len(data), 1024)]))
	head = strings.TrimPrefix(head, "\ufeff")
	return strings.HasPrefix(head, "<svg") || (strings.HasPrefix(head, "<?xml") || strings.HasPrefix(head, "<!")) && strings.Contains(string(data[:min(len(data), 4096)]), "<svg")
}

// Size returns the size of an SVG in CSS pixels: its width and height
// attributes, or the size of its viewBox, or 300 by 150.
func Size(src string) (float64, float64) {
	tag := rootTag(src)
	w := length(attr(tag, "width"))
	h := length(attr(tag, "height"))
	vb := viewBox(attr(tag, "viewBox"))
	switch {
	case w > 0 && h > 0:
	case w > 0 && vb[2] > 0 && vb[3] > 0:
		h = w * vb[3] / vb[2]
	case h > 0 && vb[2] > 0 && vb[3] > 0:
		w = h * vb[2] / vb[3]
	case vb[2] > 0 && vb[3] > 0:
		w, h = vb[2], vb[3]
	default:
		w, h = 300, 150
	}
	return w, h
}

// Decode draws an SVG file at its own size, at scale device pixels per CSS
// pixel, in black where it uses currentColor.
func Decode(data []byte, scale float64) (image.Image, error) {
	src := string(data)
	w, h := Size(src)
	pw, ph := int(w*scale+0.5), int(h*scale+0.5)
	if pw > maxSide || ph > maxSide {
		f := float64(maxSide) / float64(max(pw, ph))
		pw, ph = int(float64(pw)*f), int(float64(ph)*f)
	}
	img, err := Render(src, pw, ph, color.RGBA{A: 255})
	if err != nil {
		return nil, err
	}
	return &Image{RGBA: img, W: w, H: h}, nil
}

// Render draws SVG markup into a w by h image. The viewBox is fitted in,
// centred and with its aspect ratio kept, as preserveAspectRatio's
// default "xMidYMid meet" does. currentColor is cur.
func Render(src string, w, h int, cur color.RGBA) (*image.RGBA, error) {
	if w <= 0 || h <= 0 {
		return nil, errors.New("svg: empty size")
	}
	if w > maxSide || h > maxSide {
		return nil, fmt.Errorf("svg: %dx%d is too large", w, h)
	}
	src = currentColorRe.ReplaceAllString(src, fmt.Sprintf("#%02x%02x%02x", cur.R, cur.G, cur.B))
	icon, err := oksvg.ReadIconStream(strings.NewReader(src), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, err
	}
	vb := icon.ViewBox
	if vb.W <= 0 || vb.H <= 0 {
		// No viewBox: user units are CSS pixels.
		sw, sh := Size(src)
		vb.X, vb.Y, vb.W, vb.H = 0, 0, sw, sh
	}
	s := min(float64(w)/vb.W, float64(h)/vb.H)
	ox := (float64(w) - vb.W*s) / 2
	oy := (float64(h) - vb.H*s) / 2
	icon.Transform = rasterx.Identity.Translate(ox-vb.X*s, oy-vb.Y*s).Scale(s, s)
	// oksvg does not scale the width of lines with the transform.
	for i := range icon.SVGPaths {
		p := &icon.SVGPaths[i]
		p.LineWidth *= s
		p.DashOffset *= s
		for j := range p.Dash {
			p.Dash[j] *= s
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	scanner := rasterx.NewScannerGV(w, h, img, img.Bounds())
	icon.Draw(rasterx.NewDasher(w, h, scanner), 1)
	return img, nil
}

// rootTag returns the start tag of the svg element.
func rootTag(src string) string {
	i := strings.Index(src, "<svg")
	if i < 0 {
		return ""
	}
	j := strings.IndexByte(src[i:], '>')
	if j < 0 {
		return src[i:]
	}
	return src[i : i+j]
}

var attrRe = map[string]*regexp.Regexp{}

func attr(tag, name string) string {
	re := attrRe[name]
	if re == nil {
		re = regexp.MustCompile(`\s` + name + `\s*=\s*("([^"]*)"|'([^']*)')`)
		attrRe[name] = re
	}
	m := re.FindStringSubmatch(tag)
	if m == nil {
		return ""
	}
	return m[2] + m[3]
}

// length parses a width or height in CSS pixels; percentages and other
// units than px count as unknown (0).
func length(s string) float64 {
	s = strings.TrimSuffix(strings.TrimSpace(s), "px")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func viewBox(s string) [4]float64 {
	var out [4]float64
	f := strings.Fields(strings.ReplaceAll(s, ",", " "))
	if len(f) != 4 {
		return out
	}
	for i, x := range f {
		out[i], _ = strconv.ParseFloat(x, 64)
	}
	return out
}
