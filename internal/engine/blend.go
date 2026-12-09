package engine

import "github.com/maussoft/web4win/internal/svg"

// BlendModes are the values of <blend-mode>.
var BlendModes = svg.BlendModes

// Blend returns the blend of the source colour cs with the backdrop
// cb, both not premultiplied and in [0, 1], in a blend mode of
// BlendModes, as Compositing and Blending Level 1 defines them.
func Blend(mode string, cb, cs [3]float64) [3]float64 { return svg.Blend(mode, cb, cs) }
