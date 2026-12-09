package raster

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"github.com/maussoft/web4win/internal/engine"
)

// blendOnto composites the layer src over dst in r with opacity alpha and
// the blend mode mode, as Compositing and Blending Level 1 has it: the
// colour of a pixel is that of the blend function where the backdrop is
// opaque, and that of src where it is transparent.
func blendOnto(dst draw.Image, r image.Rectangle, src *image.RGBA64, mode string, alpha float64) {
	r = r.Intersect(dst.Bounds()).Intersect(src.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			s := src.RGBA64At(x, y)
			if s.A == 0 {
				continue
			}
			as := float64(s.A) / 0xffff * alpha
			cs := [3]float64{float64(s.R) / float64(s.A), float64(s.G) / float64(s.A), float64(s.B) / float64(s.A)}
			br, bg, bb, ba := dst.At(x, y).RGBA()
			ab := float64(ba) / 0xffff
			var cb [3]float64
			if ba > 0 {
				cb = [3]float64{float64(br) / float64(ba), float64(bg) / float64(ba), float64(bb) / float64(ba)}
			}
			ao := as + ab*(1-as)
			var out [3]float64
			switch mode {
			case "plus-lighter", "plus-darker":
				// Porter-Duff plus, clamped, of the colours or of
				// their complements.
				ao = min(1, as+ab)
				for i := range out {
					if mode == "plus-lighter" {
						out[i] = min(ao, as*cs[i]+ab*cb[i])
					} else {
						out[i] = max(0, ao-(as-as*cs[i])-(ab-ab*cb[i]))
					}
				}
			default:
				mix := engine.Blend(mode, cb, cs)
				for i := range out {
					// The premultiplied result.
					c := (1-ab)*cs[i] + ab*mix[i]
					out[i] = as*c + (1-as)*ab*cb[i]
				}
			}
			to16 := func(v float64) uint16 { return uint16(math.Round(max(0, min(1, v)) * 0xffff)) }
			dst.Set(x, y, color.RGBA64{to16(out[0]), to16(out[1]), to16(out[2]), to16(ao)})
		}
	}
}
