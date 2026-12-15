package engine

import (
	"fmt"
	"image"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
)

// FontDesc describes a font as CSS asks for it.
type FontDesc struct {
	Family []string // in order of preference; generic names included
	Size   float64  // device pixels
	Weight int
	Italic bool
	// Web holds, for each family of Family that @font-face rules define,
	// the faces of those rules that match, loaded, in the order to try
	// them for a character. Such a family is not looked for among the
	// installed fonts, even when it has no faces. Web is nil when no
	// family has rules.
	Web [][]*WebFont
	// The rest is for web fonts, which have OpenType features and may be
	// variable fonts; Features is also for the installed fonts.
	Stretch     float64 // font-stretch in percent
	Oblique     float64 // with Italic, the angle for an oblique face: that of oblique, or 14 for italic
	OpticalSize float64 // for the opsz axis; 0 when font-optical-sizing is none
	Features    string  // OpenType features, as "smcp,liga=0"
	Variations  string  // font-variation-settings, as "wght=500"
	Lang        string  // the language of the text
	// Emoji is font-variant-emoji: text, emoji or unicode, or "" for
	// normal, which picks the fonts of emoji by their presentation.
	Emoji string
	// Upright tells that the glyphs are set upright in vertical text: a
	// synthesized italic slants them along the line.
	Upright bool
	// AdjustMetric is the metric of font-size-adjust, such as
	// "ex-height", or "" for none: each font is scaled so that the
	// metric is Adjust times Size.
	AdjustMetric string
	Adjust       float64
	// Palettes holds, for each family of Family, the palette of the
	// color glyphs that font-palette picks; nil for the default palette.
	// Palettes is nil when no family has one.
	Palettes []*Palette
}

// Palette is a palette of color fonts: one of the CPAL table of the font
// and the colors that replace some of its entries.
type Palette struct {
	// Base is the index of the palette; with Light or Dark, the palette
	// is the first for a light or dark background, or else the first.
	Base        int
	Light, Dark bool
	Override    []PaletteColor
	// Mix, when set, makes the palette a mix of two in sRGB, with MixPart
	// (0 to 1) of the second.
	Mix     *[2]*Palette
	MixPart float64
	key     string
}

// PaletteColor is a color that replaces the entry Index of a palette.
type PaletteColor struct {
	Index int
	Color css.Color
}

// Key tells palettes apart in caches.
func (p *Palette) Key() string {
	if p == nil {
		return ""
	}
	if p.key == "" {
		var b strings.Builder
		b.WriteString(itoa(p.Base) + map[bool]string{true: "l"}[p.Light] + map[bool]string{true: "d"}[p.Dark])
		for _, o := range p.Override {
			b.WriteString(fmt.Sprintf(",%d=%02x%02x%02x%02x", o.Index, o.Color.R, o.Color.G, o.Color.B, o.Color.A))
		}
		if p.Mix != nil {
			b.WriteString("mix(" + p.Mix[0].Key() + "," + p.Mix[1].Key() + "," + ftoa(p.MixPart) + ")")
		}
		p.key = b.String()
	}
	return p.key
}

// appendKey appends the key of the font to b. The key is built for every
// font lookup, often several times for one style: one buffer, without
// strings in between.
func (f FontDesc) appendKey(b []byte) []byte {
	for i, x := range f.Family {
		for j := 0; j < len(x); j++ {
			c := x[j]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			} else if c >= 0x80 {
				b = append(b, strings.ToLower(x[j:])...)
				break
			}
			b = append(b, c)
		}
		if i < len(f.Web) && f.Web[i] != nil {
			b = append(b, '[')
			for _, w := range f.Web[i] {
				b = append(append(b, w.ID...), ' ')
			}
			b = append(b, ']')
		}
		b = append(b, ',')
	}
	num := func(v float64) { b = strconv.AppendFloat(append(b, '|'), v, 'f', 2, 64) }
	num(f.Size)
	b = strconv.AppendInt(append(b, '|'), int64(f.Weight), 10)
	b = append(b, '|')
	if f.Italic {
		b = append(b, 'i')
	}
	if f.Emoji != "" {
		b = append(append(b, '|'), f.Emoji...)
	}
	if f.AdjustMetric != "" {
		b = append(append(b, '|'), f.AdjustMetric...)
		b = strconv.AppendFloat(b, f.Adjust, 'f', 2, 64)
	}
	for _, p := range f.Palettes {
		b = append(append(b, '|'), p.Key()...)
	}
	if f.Web != nil {
		num(f.Stretch)
		num(f.Oblique)
		num(f.OpticalSize)
		b = append(append(b, '|'), f.Features...)
		b = append(append(b, '|'), f.Variations...)
		b = append(append(b, '|'), f.Lang...)
	}
	if f.Upright {
		b = append(b, "|u"...)
	}
	return b
}

// Font is a font that the painter can draw with.
type Font interface {
	Ascent() float64     // above the baseline, positive
	Descent() float64    // below the baseline, positive
	LineHeight() float64 // the normal line height
	Width(s string) float64
}

// FontSource provides fonts. It is implemented by the platform.
type FontSource interface {
	Font(FontDesc) Font
}

// Rect is a rectangle in page coordinates.
type Rect struct{ X, Y, W, H float64 }

// Translate returns r moved by dx, dy.
func (r Rect) Translate(dx, dy float64) Rect { return Rect{r.X + dx, r.Y + dy, r.W, r.H} }

// Bottom returns the bottom edge.
func (r Rect) Bottom() float64 { return r.Y + r.H }

// Right returns the right edge.
func (r Rect) Right() float64 { return r.X + r.W }

// Contains tells whether a point is inside.
func (r Rect) Contains(x, y float64) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// Intersect returns the common part of two rectangles.
func (r Rect) Intersect(o Rect) Rect {
	x0, y0 := max(r.X, o.X), max(r.Y, o.Y)
	x1, y1 := min(r.Right(), o.Right()), min(r.Bottom(), o.Bottom())
	if x1 <= x0 || y1 <= y0 {
		return Rect{x0, y0, 0, 0}
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// Union returns the smallest rectangle around both.
func (r Rect) Union(o Rect) Rect {
	x0, y0 := min(r.X, o.X), min(r.Y, o.Y)
	x1, y1 := max(r.Right(), o.Right()), max(r.Bottom(), o.Bottom())
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// Point is a point in page coordinates.
type Point struct{ X, Y float64 }

// OpKind is the kind of a drawing operation.
type OpKind int

// Drawing operations.
const (
	OpFill    OpKind = iota // R filled with Color, rounded by Radius
	OpPoly                  // the polygon Pts filled with Color, less the polygon Hole inside it
	OpText                  // Text at (X, Y) on the baseline, in Font and Color
	OpImage                 // Img scaled into R
	OpEllipse               // an ellipse in R, filled, or outlined with Width when Width > 0
	OpStroke                // the outline of R, rounded by Radius, Width wide
	OpClip                  // later operations are clipped to R (intersected with the current clip), and to the polygon Pts if any
	OpUnclip                // undoes the last OpClip or OpMask
	// OpMask starts a clip to R and to a mask: the operations up to
	// OpMaskEnd draw the mask, of which only the shape counts, and those
	// after it, up to OpUnclip, are clipped to it. Only text draws in a
	// mask on every platform.
	OpMask
	OpMaskEnd
	// OpLayer draws later operations on a layer of their own, with
	// opacity Width. When Radius is above 0, the layer is R, which it is
	// blurred in, as a shadow is by a blur radius of Radius. When Text is
	// a blend mode other than normal, the layer is blended with the one
	// below in that mode (see BlendModes). Filters, if any, apply to the
	// layer first, in turn (see ApplyFilters), then Mask, if any.
	OpLayer
	OpLayerEnd // composites the layer of the last OpLayer with opacity Width
)

// Op is one drawing operation.
type Op struct {
	Kind   OpKind
	R      Rect
	Color  css.Color
	Radius float64
	Width  float64
	Pts    []Point
	Hole   []Point // OpPoly: a polygon inside Pts that is not filled
	// OpPoly: more polygons, filled with Pts by the nonzero rule.
	More    [][]Point
	Smooth  bool // OpPoly: antialiased edges, for curves
	X, Y    float64
	Text    string
	Font    Font
	Spacing float64 // letter spacing
	// OpText: the color of the stroke around the glyphs, Width wide,
	// drawn over the text filled with Color.
	Stroke css.Color
	Img    image.Image
	// OpImage: scaled to the nearest pixel, for image-rendering:
	// pixelated, not smoothly.
	Pixelated bool
	// OpImage: draws the image again at w by h pixels, as an SVG image
	// is, so that it stays sharp when R is scaled; nil for images that
	// are only resampled.
	Redraw func(w, h int) image.Image
	Fixed  bool // in viewport coordinates: does not scroll
	RTL    bool // OpText: a right-to-left run in logical order; see VisualText
	Mono   bool // OpText: color glyphs are drawn in Color too, as for a shadow
	// OpText: the glyphs are turned this many quarter turns clockwise
	// about (X, Y), as in vertical writing modes.
	Rot uint8
	// OpText: the text is made narrower by this factor along its
	// baseline from (X, Y) on, for text-combine-upright; 0 for none.
	ScaleX float64
	// OpText: the text around it, in other elements or on other lines,
	// which a ContextShaper shapes it with.
	Ctx Context
	// OpLayer: the filters of the filter property, see ApplyFilters.
	Filters []Filter
	// OpLayer: the clip-path and mask of the layer, applied after the
	// filters, before the opacity.
	Mask *Mask
	// OpLayer: the filters of backdrop-filter. The layer starts with
	// what is drawn below it, up to the layer of the last group or the
	// page, in R and in the polygon Pts if any, with these filters.
	Backdrop []Filter
	// OpLayer: the layer only isolates what blends in it, as that of
	// isolation: isolate: it is not the root of the backdrop of those in
	// it.
	Isolate bool
}

// Link is a clickable area.
type Link struct {
	R     Rect
	URL   string
	Node  *html.Node
	Fixed bool // in viewport coordinates
}

// Control is a form control on the page.
type Control struct {
	R       Rect // the border box
	Content Rect // the content box
	Node    *html.Node
	Kind    ControlKind
	Font    FontDesc
	Fixed   bool
	Start   int     // the side that its lines start on: 0 top, 1 right, 2 bottom, 3 left
	Thumb   float64 // the size of the thumb of a range input
}

// Page is a laid out document, ready to paint.
type Page struct {
	Doc        *Document
	Ops        []Op // in page coordinates, or the viewport's when Fixed
	W, H       float64
	Background css.Color
	// canvas is the background of the root as given, without the white
	// below it; zero when it has none, as a frame then shows what is
	// behind it.
	canvas   css.Color
	Links    []Link
	Controls []Control
	// Frames holds the frames on the page, those in frames after the
	// frame they are in.
	Frames  []FrameView
	anchors map[string]float64
	// anchorNodes holds the elements of the anchors.
	anchorNodes map[string]*html.Node
	// elems holds where the elements were painted, in the order they
	// were, and elemIndex their place in it; see ElementRect.
	elems     []elemRect
	elemIndex map[*html.Node]int
	boxes     *Box
	// Scrollers holds the scroll containers on the page, those in frames
	// after those of the page.
	Scrollers []Scroller
	scr       []*scroller  // those of the layout of the page
	scrIndex  map[*Box]int // by box
	// The layout that the boxes are of, for Repaint: plain when they are
	// all in the frame of the screen.
	l         *layouter
	rootGroup bool
	plain     bool
	// clipOf holds the clip of each op, an index in clipRects or -1,
	// see textClip.
	clipOf    []int32
	clipRects []Rect
}

// Anchor returns the position of the element with the id or name, for a
// URL fragment.
func (p *Page) Anchor(name string) (float64, bool) {
	y, ok := p.anchors[name]
	return y, ok
}

// AnchorElement returns the element with the id or name, for a URL
// fragment, or nil.
func (p *Page) AnchorElement(name string) *html.Node { return p.anchorNodes[name] }

// LinkAt returns the link at a point; sx, sy is the scroll position.
func (p *Page) LinkAt(x, y, sx, sy float64) *Link {
	for i := len(p.Links) - 1; i >= 0; i-- {
		l := &p.Links[i]
		px, py := x+sx, y+sy
		if l.Fixed {
			px, py = x, y
		}
		if l.R.Contains(px, py) {
			return l
		}
	}
	return nil
}

// ControlAt returns the form control at a point.
func (p *Page) ControlAt(x, y, sx, sy float64) *Control {
	for i := len(p.Controls) - 1; i >= 0; i-- {
		c := &p.Controls[i]
		px, py := x+sx, y+sy
		if c.Fixed {
			px, py = x, y
		}
		if c.R.Contains(px, py) {
			return c
		}
	}
	return nil
}
