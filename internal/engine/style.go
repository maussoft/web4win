package engine

import (
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
)

// Text decoration lines.
const (
	decoUnderline = 1 << iota
	decoOverline
	decoLineThrough
)

// Style is the computed style of a box. Lengths are in device pixels;
// percentages stay percentages until layout.
type Style struct {
	Display  string
	Position string
	Float    string
	Clear    string
	// Position is absolute for a fixed box in a transformed box, or
	// another that is the containing block of fixed boxes, which then
	// is its containing block.
	fixedIn bool

	Top, Right, Bottom, Left       css.Length
	Width, Height                  css.Length
	MinWidth, MinHeight            css.Length
	MaxWidth, MaxHeight            css.Length // Auto means none
	Margin, Padding                [4]css.Length
	BorderWidth                    [4]float64
	BorderStyle                    [4]string
	BorderColor                    [4]css.Color
	borderCur                      [4]string // the border colour when it depends on currentColor
	bgCur                          string    // the same for the background colour
	outlineCur                     string    // and for the outline colour
	borderWidthSet                 [4]bool   // border width given, else medium
	CounterReset, CounterIncrement []CounterOp
	CounterSet                     []CounterOp
	RunIn                          bool      // display: run-in, a block that can run into the next one as an inline
	Ruby                           string    // the ruby part display makes it: ruby, ruby-base, ruby-text, ruby-base-container or ruby-text-container
	rubyGone                       bool      // display: ruby that a rendered legend made a plain block
	inRuby                         bool      // in the inline content of a ruby, see inlinify
	RubyPos                        string    // ruby-position: "" for alternate, over, under or inter-character
	RubyAlign                      string    // ruby-align: "" for space-around, start, center or space-between
	RubyOverhang                   string    // ruby-overhang: "" for auto, spaces or none
	EmphStyle                      string    // text-emphasis-style: "" for none, else "filled|open shape" or the string in quotes
	EmphColor                      css.Color // text-emphasis-color, unless emphColorCur
	emphColorSet                   bool      // text-emphasis-color is not currentcolor
	EmphUnder                      bool      // text-emphasis-position has under
	EmphLeft                       bool      // and left
	EmphAuto                       bool      // or is auto
	ListItem                       bool      // display has list-item: with the display list-item, or inline or inline-block
	ListRoot                       bool      // display: flow-root list-item
	TableLayout                    string    // auto or fixed
	CaptionBottom                  bool      // caption-side: bottom
	Direction                      string    // ltr ("") or rtl
	dark                           bool      // color-scheme makes the element dark, which light-dark() picks by
	UnicodeBidi                    string    // normal (""), embed, bidi-override, isolate, ...
	Quotes                         []string  // pairs of open and close quotes; nil is the default, empty none
	// quotesLang is the language whose quotation marks quotes: auto
	// stands for: that of the parent where it was set, or for
	// match-parent the one the parent used; "" for the element's own.
	quotesLang string
	ClipRect   *[4]css.Length // clip: rect(top, right, bottom, left), for absolute boxes
	// border-radius: top left, top right, bottom right and bottom left,
	// horizontal and vertical
	Radius [4][2]css.Length
	// corner-shape: the superellipse parameters of the corners, in the
	// order of Radius; nil when all are round. Shared, never changed.
	CornerShape *CornerShapes
	// box-shadow, and box-decoration-break: clone, which only the shadows
	// follow
	Shadows   []Shadow
	DecoClone bool
	BorderImg *BorderImage // border-image, see borderimg.go; shared, never changed
	Pixelated bool         // image-rendering: pixelated or crisp-edges
	NoOrient  bool         // image-orientation: none
	// The transform, translate, rotate and scale properties ("" for
	// none) and transform-origin, which outer svg elements are drawn
	// with, see svgTransform.
	Transforms      [4]string
	TransformOrigin string
	TransformBox    string
	// perspective ("" for none) and perspective-origin, which the
	// children are seen through; transform-style: preserve-3d, and
	// backface-visibility: hidden.
	Perspective       string
	PerspectiveOrigin string
	Preserve3D        bool
	BackHidden        bool
	backPlane         bool // BackHidden in the 3D space of the parent: it is a plane of its own
	svgOrigin         bool // of an element of an SVG, whose transform-origin is at first its top left
	// will-change names transform or a property like it, which makes the
	// box a containing block as one would.
	WillTransform bool
	Filtered      bool // filter is not none
	Filters       []Filter
	BoxSizing     string
	Overflow      string
	Visibility    string
	// PointerEvents is pointer-events, "" for auto: none takes no hits.
	PointerEvents string
	// ScrollSmooth is scroll-behavior: smooth. ScrollMargin and
	// ScrollPadding are scroll-margin and scroll-padding, top, right,
	// bottom and left, which scrolling into view keeps around the target
	// and inside the scrollport; an auto padding is Auto.
	ScrollSmooth  bool
	ScrollMargin  [4]float64
	ScrollPadding [4]css.Length
	ZIndex        int
	ZAuto         bool
	Opacity       float64
	Color         css.Color
	// fill is -webkit-text-fill-color as written when it is not
	// currentcolor, the color that text is filled with.
	fill string
	// stroke is -webkit-text-stroke-color as written when it is not
	// currentcolor, StrokeW -webkit-text-stroke-width.
	stroke             string
	StrokeW            float64
	BgColor            css.Color
	Bg                 Backgrounds
	FontFamily         []string
	FontSize           float64
	FontWeight         int
	Italic             bool
	SmallCaps          bool
	fx                 fontExtra
	posShift           float64 // how far the text is raised, for synthesized super- and subscripts
	LineHeight         float64 // px; 0 is normal
	lineZero           bool    // line-height is 0
	sizeKW             bool    // font-size comes from the keywords (medium at first)
	monoScaled         bool    // font-size has the monospace adjustment
	lineFactor         float64 // a unitless line-height, which is inherited as such
	TextAlign          string
	TextAlignLast      string        // "" for auto
	AlignBlocks        string        // left, center, right: aligns over-constrained blocks, as align attributes do
	HideEmpty          bool          // empty-cells: hide
	computedBorderW    [4]float64    // BorderWidth before a style of none makes it 0
	Deco               int           // text-decoration-line of this box
	DecoAll            int           // with those of its ancestors
	DecoStyle          string        // text-decoration-style: "" for solid
	DecoColor          css.Color     // text-decoration-color, unless decoColorCur
	decoColorCur       bool          // text-decoration-color is currentColor
	DecoThick          css.Length    // text-decoration-thickness in px; Auto for auto
	decoThickFont      bool          // text-decoration-thickness is from-font
	UnderOffset        css.Length    // text-underline-offset; Auto for auto
	UnderPos           string        // text-underline-position: "" for auto, or under
	underSide          string        // and its side in vertical text: "" for auto, l or r
	DecoInset          [2]css.Length // text-decoration-inset at the start and end; Auto for auto
	SkipSpaces         int           // text-decoration-skip-spaces: skipStart, skipEnd and skipAll bits
	SkipInk            string        // text-decoration-skip-ink: "" for auto, none or all
	Decos              []*Style      // the styles of the boxes whose decorations the text has
	TextShadow         []Shadow
	TextTransform      string
	WSCollapse         string // white-space-collapse: "" for collapse, preserve, preserve-breaks, ...
	NoWrap             bool   // text-wrap-mode: nowrap
	WrapStyle          string // text-wrap-style: "" for auto, balance, pretty, stable
	TabSize            float64
	AutospaceSize      float64
	TabPx              bool       // tab-size is a length, else a number of spaces
	WrapAvoid          bool       // wrap-inside: avoid
	WSTrim             uint8      // white-space-trim: trimBefore, trimAfter and trimInner
	WordSpaceTransform string     // word-space-transform: "" for none, space or ideographic-space
	phraseSpaces       bool       // with auto-phrase: also between the phrases of the text
	HangPunct          uint8      // hanging-punctuation: hangFirst, hangLast, hangForceEnd, hangAllowEnd
	NoAutospace        uint8      // the spacing that text-autospace leaves out: autospaceAlpha, autospaceNumeric
	SpacingTrim        uint8      // text-spacing-trim: spacingTrimStart and so on, 0 for normal
	TextBoxTrim        uint8      // text-box-trim: trimStart and trimEnd, 0 for none
	TextBoxEdge        [2]uint8   // text-box-edge: the over and under edges, edgeAuto and so on
	InitialLetter      [2]float64 // initial-letter: the size and the sink, 0 for normal
	letterPush         float64    // how far an initial letter raised above the first line pushes the lines down
	alignBase          string     // alignment-baseline, "" for baseline, see setBaselineAlign
	baseShift          string     // baseline-shift: "" for 0, a keyword, or length
	shiftLen           css.Length // the length of baseline-shift
	Upright            uint8      // the text is upright: uprightVertical, uprightOrient, uprightCombine
	combineDigits      uint8      // text-combine-upright: digits combines up to so many digits; 0 for all
	combined           bool       // of the text that text-combine-upright combines, see combinedStyle
	viewOf             *Style     // the style that this is the view of in a frame, see layouter.view
	viewK              wmode      // and the orientation of that frame
	// WritingMode is writing-mode, "" for horizontal-tb, else vertical-rl,
	// vertical-lr, sideways-rl or sideways-lr. Vertical text is not laid
	// out; border-shape reads the sides it starts at.
	WritingMode                    string
	TextJustify                    string // text-justify: "" for auto, none, inter-word or inter-character
	HyphenChar                     string // hyphenate-character, when hyphenCharSet
	hyphenCharSet                  bool
	VAlign                         string
	VAlignLen                      css.Length
	TextIndent                     css.Length
	IndentHanging, IndentEach      bool // text-indent: hanging and each-line
	LetterSpacing, WordSpacing     float64
	lsAbs, lsPct, wsAbs, wsPct     float64 // letter-spacing and word-spacing as a length and a fraction of the font size, which inherit
	TextFit                        TextFit // text-fit
	ListType, ListPos, ListImage   string
	ListGradient                   *Gradient // list-style-image as a gradient
	ListRes                        float64   // the resolution of ListImage, from image-set(), 0 for 1
	BorderCollapse                 bool
	BorderSpacing, BorderSpacingV  float64 // horizontal and vertical
	FlexDir, FlexWrap              string
	FlexBalance                    bool // flex-wrap: balance
	WebkitBox                      bool // display: -webkit-box, which does not wrap
	FlexLineCount                  int  // flex-line-count, 0 for the initial 1
	Justify, AlignItems, AlignSelf string
	AlignContent                   string
	Grow, Shrink                   float64
	Basis                          css.Length
	RowGap, ColGap                 css.Length
	colGapSet                      bool        // column-gap is a length, not normal
	rowGapSet                      bool        // row-gap is a length, not normal
	Cols                           ColumnStyle // the multi-column properties, see multicol.go
	Gaps                           GapStyle    // the gap decorations, see gapstyle.go
	Order                          int
	Grid                           gridStyle
	Content                        []string // for ::before and ::after; nil is none
	ContentNone                    bool     // content: none, which ::marker tells from normal
	Cursor                         string
	Vars                           map[string]string
	ObjectFit                      string
	LinkParams                     string         // link-parameters, "" for none
	ObjectPosX, ObjectPosY         css.Length     // object-position, as a background position
	ObjectViewBox                  *ObjectViewBox // object-view-box, nil for none
	TextOverflow                   string
	Clamp                          LineClamp        // line-clamp and its longhands, see clamp.go
	Translate                      *[2][]css.Length // a transform that only translates, see translations
	OvClip                         OverflowClip     // overflow per axis and overflow-clip-margin, see overflow.go
	ScrollMarkerGroup              string           // scroll-marker-group: "" for none, before or after
	ScrollTargetGroup              bool             // scroll-target-group: auto
	cvAuto                         bool             // content-visibility: auto, which contains layout and paint
	cvHidden                       bool             // content-visibility: hidden, which skips the contents
	AppearanceNone                 bool             // appearance: none, which leaves a widget without its native look
	AppearanceBase                 bool             // appearance: base or base-select, the base look of a select
	Sticky                         bool             // position: sticky, which is relative here with offsets from stickyOffsets
	AspectRatio                    float64
	AspectAuto                     bool    // aspect-ratio has auto, with the ratio as a fallback
	MarginTrim                     uint8   // margin-trim: a bit per side, 1 << top, right, bottom or left
	ContainSize                    uint8   // contain: 1 for inline-size, 3 for size
	CISW, CISH                     float64 // contain-intrinsic-size: the width and the height, -1 for none
	Hyphens                        string  // "" for manual, none or auto
	ColorScheme                    string  // the schemes of color-scheme, "" for normal
	HyphChars                      [3]int  // hyphenate-limit-chars: the fewest letters of a word, before and after a hyphen; 0 for auto
	HyphLines                      int     // hyphenate-limit-lines plus one: 0 for no-limit
	WordBreak                      string
	OverflowWrap                   string // "" for normal, break-word or anywhere
	LineBreak                      string // "" for auto, loose, normal, strict or anywhere
	OutlineW                       float64
	OutlineStyle                   string // "" or none for no outline
	OutlineColor                   css.Color
	OutlineOffset                  float64
	OutlineInset                   bool // outline-offset: inset, the outline inside the border edge
	outlineWSet, outlineColorSet   bool
	// accent-color: Accent when accentSet, else auto; accentCur is a
	// colour that depends on currentColor, resolved where it is used.
	Accent                  css.Color
	accentSet               bool
	accentCur               string
	inlineOrigin            bool          // inline-level before it was made a block
	Mask                    bool          // a layer of mask-image is not none
	Masks                   MaskLayers    // the mask layer properties
	ClipPath                *ClipPath     // clip-path, nil for none
	BorderShape             *borderShape  // border-shape, nil for none
	ShapeOutside            *ShapeOutside // shape-outside, nil for none
	ShapeMargin             css.Length    // shape-margin
	ShapeThreshold          float64       // shape-image-threshold
	Motion                  *Motion       // offset-path, nil for none
	OffsetDistance          css.Length    // offset-distance
	OffsetPos, OffsetAnchor OffsetPos     // offset-position and offset-anchor
	OffsetRotate            OffsetRotate  // offset-rotate
	ContainPaint            bool          // contain: paint clips like overflow
	ContainStyle            bool          // contain: style scopes counters and quotes to the subtree
	containerType           uint8         // container-type: 1 for inline-size, 3 for size, which contain the size
	containerNames          []string      // container-name
	cqW, cqH                float64       // the sizes the cq units are of, see cqKids
	cqKids                  [2]float64    // cqW and cqH of the children: those of the element when it is a size container
	boxParent               string        // the display of the parent box, past display: contents
	boxParentWM             string        // and its writing mode
	rootSize, vw, vh        float64
	scale                   float64           // device pixels per CSS pixel of the element: those of the page times the zoom of it and its ancestors
	svg                     map[string]string // the inherited properties of SVG, see svgInheritedProps; shared, never changed
	Zoom                    float64           // zoom, as its own factor
	zoomLH                  float64           // of the style that zoomed makes: the line height before it, zoomed
	initial                 bool              // the style of the parent of the root element
	rootLH                  float64           // the line height of the root, for rlh
	rootFont                [4]float64        // ex, ch, cap and ic of the root, for rex, rch, rcap and ric
	fonts                   *styleFonts       // for the units that measure the font
	elem                    *elemCtx          // the element, for attr(), while the style is computed

	Backdropped bool     // backdrop-filter is not none
	Backdrop    []Filter // backdrop-filter
	// The box is a Backdrop Root, see Filter Effects 2: with a
	// mix-blend-mode, a clip-path, a mask or a will-change of such a
	// property. Like opacity, this makes it a group and a stacking
	// context.
	BackdropRoot bool
	// mix-blend-mode, "" for normal: the box blends with what is below
	// it in its stacking context (see BlendModes; also plus-lighter and
	// plus-darker).
	Blend string
	// isolation: isolate, which makes the box a group that the boxes
	// in it blend in.
	Isolated bool
	// NoScrollbar is scrollbar-width: none: a scroll container shows no
	// scroll bars.
	NoScrollbar bool
	anim        *animSpec // the animation properties, see animatedStyle
}

var logicalSizes = map[string]string{
	"inline-size": "width", "block-size": "height", "min-inline-size": "min-width",
	"max-inline-size": "max-width", "min-block-size": "min-height", "max-block-size": "max-height",
}

// Inherited reports the properties whose value is passed to the children.
func (s *Style) inherit() *Style {
	c := &Style{
		Display: "inline", Position: "static", Float: "none", Clear: "none",
		Top: css.Auto, Right: css.Auto, Bottom: css.Auto, Left: css.Auto,
		Width: css.Auto, Height: css.Auto, MaxWidth: css.Auto, MaxHeight: css.Auto,
		MinWidth: css.Auto, MinHeight: css.Auto,
		BorderStyle: [4]string{"none", "none", "none", "none"},
		borderCur:   [4]string{"currentcolor", "currentcolor", "currentcolor", "currentcolor"},
		BoxSizing:   "content-box", Overflow: "visible", ZAuto: true, Opacity: 1,
		VAlign: "baseline", FlexDir: "row", FlexWrap: "nowrap",
		Justify: "normal", AlignItems: "normal", AlignSelf: "auto", AlignContent: "normal",
		Shrink: 1, Basis: css.Auto, RowGap: css.Px(0), ColGap: css.Px(0),
		ObjectFit: "fill", decoColorCur: true, DecoThick: css.Auto,
		ScrollPadding: [4]css.Length{css.Auto, css.Auto, css.Auto, css.Auto},
		ObjectPosX:    css.Pct(50), ObjectPosY: css.Pct(50),
		CISW: -1, CISH: -1, Zoom: 1,
		Cols:      ColumnStyle{Width: css.Auto, Height: css.Auto},
		BorderImg: &initialBorderImage,
	}
	c.Color, c.FontFamily, c.FontSize, c.FontWeight, c.Italic, c.SmallCaps = s.Color, s.FontFamily, s.FontSize, s.FontWeight, s.Italic, s.SmallCaps
	c.sizeKW, c.monoScaled = s.sizeKW, s.monoScaled
	c.fx = s.fx
	c.LineHeight, c.lineFactor, c.lineZero = s.LineHeight, s.lineFactor, s.lineZero
	c.TextAlign, c.TextTransform, c.TextIndent = s.TextAlign, s.TextTransform, s.TextIndent
	c.IndentHanging, c.IndentEach = s.IndentHanging, s.IndentEach
	c.WSCollapse, c.NoWrap, c.WrapStyle, c.TabSize, c.TabPx = s.WSCollapse, s.NoWrap, s.WrapStyle, s.TabSize, s.TabPx
	c.WordSpaceTransform, c.HangPunct, c.TextJustify = s.WordSpaceTransform, s.HangPunct, s.TextJustify
	c.SpacingTrim, c.phraseSpaces = s.SpacingTrim, s.phraseSpaces
	c.TextBoxEdge = s.TextBoxEdge
	c.NoAutospace, c.AutospaceSize, c.Upright, c.combineDigits, c.WritingMode = s.NoAutospace, s.AutospaceSize, s.Upright, s.combineDigits, s.WritingMode
	c.OverflowWrap, c.LineBreak, c.HyphenChar, c.hyphenCharSet = s.OverflowWrap, s.LineBreak, s.HyphenChar, s.hyphenCharSet
	c.TextAlignLast, c.HideEmpty, c.AlignBlocks = s.TextAlignLast, s.HideEmpty, s.AlignBlocks
	c.LetterSpacing, c.WordSpacing = s.LetterSpacing, s.WordSpacing
	c.lsAbs, c.lsPct, c.wsAbs, c.wsPct = s.lsAbs, s.lsPct, s.wsAbs, s.wsPct
	c.TextFit = s.TextFit
	c.Quotes, c.quotesLang = s.Quotes, s.quotesLang
	c.fill, c.stroke, c.StrokeW = s.fill, s.stroke, s.StrokeW
	c.Direction, c.dark = s.Direction, s.dark
	c.RubyPos, c.RubyAlign, c.RubyOverhang = s.RubyPos, s.RubyAlign, s.RubyOverhang
	c.EmphStyle, c.EmphColor, c.emphColorSet, c.EmphUnder = s.EmphStyle, s.EmphColor, s.emphColorSet, s.EmphUnder
	c.EmphLeft, c.EmphAuto = s.EmphLeft, s.EmphAuto
	c.Accent, c.accentSet, c.accentCur = s.Accent, s.accentSet, s.accentCur
	c.CaptionBottom = s.CaptionBottom
	c.ListType, c.ListPos, c.ListImage, c.ListGradient, c.ListRes = s.ListType, s.ListPos, s.ListImage, s.ListGradient, s.ListRes
	c.Visibility, c.BorderCollapse, c.BorderSpacing, c.Cursor = s.Visibility, s.BorderCollapse, s.BorderSpacing, s.Cursor
	c.PointerEvents = s.PointerEvents
	c.Pixelated, c.NoOrient = s.Pixelated, s.NoOrient
	c.BorderSpacingV = s.BorderSpacingV
	c.Vars, c.DecoAll, c.WordBreak, c.Hyphens = s.Vars, s.DecoAll, s.WordBreak, s.Hyphens
	c.ColorScheme = s.ColorScheme
	c.HyphChars, c.HyphLines = s.HyphChars, s.HyphLines
	c.Decos, c.UnderOffset, c.UnderPos, c.underSide, c.TextShadow = s.Decos, s.UnderOffset, s.UnderPos, s.underSide, s.TextShadow
	c.SkipSpaces, c.SkipInk = s.SkipSpaces, s.SkipInk
	c.rootSize, c.vw, c.vh, c.scale, c.rootLH, c.rootFont = s.rootSize, s.vw, s.vh, s.scale, s.rootLH, s.rootFont
	c.cqW, c.cqH, c.cqKids = s.cqKids[0], s.cqKids[1], s.cqKids
	c.fonts, c.svg = s.fonts, s.svg
	c.Clamp.Ellipsis = s.Clamp.Ellipsis // block-ellipsis is inherited
	c.Cols.Orphans, c.Cols.Widows = s.Cols.Orphans, s.Cols.Widows
	return c
}

// colorScheme parses color-scheme: normal, or the schemes that the
// element supports, which may be other names, and only. dark tells that
// the element is shown dark: with dark among them and light not, as the
// user prefers the light scheme.
func colorScheme(lv string) (dark, ok bool) {
	if lv == "normal" {
		return false, true
	}
	light, only, names := false, false, 0
	for _, f := range strings.Fields(lv) {
		switch f {
		case "only":
			if only {
				return false, false
			}
			only = true
			continue
		case "light":
			light = true
		case "dark":
			dark = true
		case "normal", "inherit", "initial", "unset", "default", "revert", "revert-layer":
			return false, false
		default:
			if !isIdent(f) {
				return false, false
			}
		}
		names++
	}
	return dark && !light, names > 0
}

// darkValue makes each light-dark() in a value pick its dark side, as it
// does on an element in the dark scheme: light-dark(a, b) becomes
// light-dark(b, b), which leaves it as valid as it was.
func darkValue(v string) string {
	var b strings.Builder
	for {
		i := indexFold(v, "light-dark(")
		if i < 0 || i > 0 && isNameByte(v[i-1]) {
			if i < 0 {
				b.WriteString(v)
				return b.String()
			}
			b.WriteString(v[:i+11])
			v = v[i+11:]
			continue
		}
		open := i + len("light-dark(")
		d, j := 1, open
		for ; j < len(v) && d > 0; j++ {
			if v[j] == '(' {
				d++
			} else if v[j] == ')' {
				d--
			}
		}
		if d > 0 {
			b.WriteString(v)
			return b.String()
		}
		args := darkValue(v[open : j-1])
		b.WriteString(v[:open])
		if parts := css.SplitTop(args, ','); len(parts) == 2 {
			b.WriteString(parts[1] + "," + parts[1])
		} else {
			b.WriteString(args)
		}
		b.WriteString(")")
		v = v[j:]
	}
}

// fillColor returns the color that text is filled with: that of
// -webkit-text-fill-color, which is currentcolor unless set.
func (s *Style) fillColor() css.Color {
	if s.fill == "" {
		return s.Color
	}
	c, _ := css.ParseColorWith(s.fill, s.Color)
	return c
}

// strokeColor returns the color of -webkit-text-stroke-color.
func (s *Style) strokeColor() css.Color {
	if s.stroke == "" {
		return s.Color
	}
	c, _ := css.ParseColorWith(s.stroke, s.Color)
	return c
}

// setTextStroke sets -webkit-text-stroke, the shorthand of the width and
// the color of the stroke around text, or one of these longhands.
func (s *Style) setTextStroke(prop, lv string) {
	width := func(v string) (float64, bool) {
		if w, ok := borderWidthKeywords[v]; ok {
			return w * s.scale, true
		}
		if w, ok := s.px(v); ok && w >= 0 {
			return w, true
		}
		return 0, false
	}
	color := func(v string) (string, bool) {
		if _, _, ok := css.ParseColor(v); !ok {
			return "", false
		}
		if v == "currentcolor" {
			v = ""
		}
		return v, true
	}
	switch prop {
	case "-webkit-text-stroke-width":
		if w, ok := width(lv); ok {
			s.StrokeW = w
		}
	case "-webkit-text-stroke-color":
		if c, ok := color(lv); ok {
			s.stroke = c
		}
	case "-webkit-text-stroke":
		f := css.Fields(lv)
		w, c := 0.0, ""
		gotW, gotC := false, false
		for _, v := range f {
			if x, ok := width(v); ok && !gotW {
				w, gotW = x, true
			} else if x, ok := color(v); ok && !gotC {
				c, gotC = x, true
			} else {
				return
			}
		}
		if len(f) > 0 {
			s.StrokeW, s.stroke = w, c
		}
	}
}

// rootStyle is the parent of the root element.
func rootStyle(vw, vh, scale float64) *Style {
	s := &Style{
		Color: css.Color{A: 255}, FontFamily: []string{"serif"}, FontSize: 16 * scale,
		FontWeight: 400, TextAlign: "start", TabSize: 8, Visibility: "visible", UnderOffset: css.Auto,
		ListType: "disc", ListPos: "outside", Cursor: "auto", TextIndent: css.Px(0), SkipSpaces: skipStart | skipEnd,
		AutospaceSize: 0.125, rootSize: 16 * scale, vw: vw, vh: vh, scale: scale, sizeKW: true,
		cqKids: [2]float64{vw, vh},
	}
	s.rootLH = s.lineHeightPx(s.normalLineHeight())
	s.setRootFont()
	c := s.inherit()
	c.initial = true
	return c
}

func (s *Style) units() css.Units {
	// The font is looked up once for all the units of it.
	f := s.fonts.font(s)
	capH := 0.7 // the cap height in em, as the fonts do not tell it
	if v, ok := webMetric(f, "cap-height"); ok {
		capH = v
	} else if len(s.FontFamily) > 0 && strings.EqualFold(s.FontFamily[0], "ahem") {
		capH = 0.8
	}
	capH *= s.adjustScale(f)
	lh := s.zoomLH
	if lh == 0 {
		lh = s.lineHeightPx(s.normalLineHeightOf(f))
	}
	return css.Units{Em: s.FontSize, Rem: s.rootSize, Ex: s.FontSize * s.exRatio(f), Ch: s.FontSize * s.chRatio(f), ChSet: true, Ic: s.FontSize * s.icRatio(f), IcSet: true, Cap: s.FontSize * capH,
		Lh: lh, Rlh: s.rootLH, VW: s.vw, VH: s.vh, Vertical: wmOf(s).vertical(), CqW: s.cqW, CqH: s.cqH, CqSet: true, Scale: s.scale,
		Rex: s.rootFont[0], Rch: s.rootFont[1], Rcap: s.rootFont[2], Ric: s.rootFont[3]}
}

// setRootFont keeps the metrics of the font of s, the style of the root,
// for the units rex, rch, rcap and ric.
func (s *Style) setRootFont() {
	u := s.units()
	s.rootFont = [4]float64{u.Ex, u.Ch, u.Cap, u.Ic}
}

// chRatio is the advance of "0" in em, in the font that draws it, which
// may be 0. Without the fonts, or when none has the glyph, it is guessed
// from the font family: 1 for Ahem, 0.6 for a monospace font, else 0.5,
// the half em that CSS Values gives when the advance is not known. f is
// the font of s.
func (s *Style) chRatio(f Font) float64 {
	if f != nil && s.Upright&uprightOrient != 0 && s.verticalText() {
		// Along the line of upright vertical text.
		adv, _ := uprightMetrics(f, "0")
		return adv / math.Round(max(1, s.FontSize))
	}
	if r, ok := s.glyphRatio(f, '0'); ok {
		return r
	}
	if len(s.FontFamily) == 0 {
		return 0.5
	}
	fam := strings.ToLower(s.FontFamily[0])
	switch {
	case fam == "ahem":
		return 1
	case fam == "monospace" || strings.Contains(fam, "mono") || strings.Contains(fam, "courier") || fam == "consolas":
		return 0.6
	}
	return 0.5
}

// icRatio is the advance of the ideograph 水 in em in the font that draws
// it, which may be 0; 1 when the font is not known. The fonts draw the
// ideographs they lack 1em wide. f is the font of s.
func (s *Style) icRatio(f Font) float64 {
	if f == nil {
		return 1
	}
	if s.verticalText() {
		adv, _ := uprightMetrics(f, "水")
		return adv / math.Round(max(1, s.FontSize))
	}
	return f.Width("水") / math.Round(max(1, s.FontSize))
}

// exRatio is the x-height of the font in em. Web fonts tell it, the
// other fonts know it only rounded to pixels: it is 0.5 except for Ahem,
// the test font, whose x-height is 0.8. f is the font of s.
func (s *Style) exRatio(f Font) float64 {
	r := 0.5
	if v, ok := webMetric(f, "ex-height"); ok {
		r = v
	} else if len(s.FontFamily) > 0 && strings.EqualFold(s.FontFamily[0], "ahem") {
		r = 0.8
	}
	return r * s.adjustScale(f)
}

func (s *Style) length(v string) (css.Length, bool) { return css.ParseLength(v, s.units()) }

// spacing parses a value of letter-spacing or word-spacing: normal or a
// length, of which a percentage is of the font size. It returns the
// length and the fraction of the font size.
func (s *Style) spacing(v string) (abs, pct float64, ok bool) {
	if v == "normal" {
		return 0, 0, true
	}
	l, ok := s.length(v)
	if !ok || l.Auto {
		return 0, 0, false
	}
	abs = l.Resolve(0)
	return abs, l.Resolve(1) - abs, true
}

// spacingPct sets the letter-spacing and word-spacing that are
// percentages of the font size for the font size of s, as when they are
// inherited.
func (s *Style) spacingPct() {
	if s.lsPct != 0 {
		s.LetterSpacing = s.lsAbs + s.lsPct*s.FontSize
	}
	if s.wsPct != 0 {
		s.WordSpacing = s.wsAbs + s.wsPct*s.FontSize
	}
}

func (s *Style) px(v string) (float64, bool) {
	l, ok := s.length(v)
	if !ok || l.Pct != 0 || l.Auto {
		return 0, false
	}
	return l.Px, true
}

// markerOutside tells that the box is a list item whose marker goes
// outside its box: a block-level list item or an inline flow-root one
// with list-style-position outside. An inline list item (inline flow)
// has its marker inline, at the start of its content.
func (s *Style) markerOutside() bool {
	return s.ListPos != "inside" && (s.Display == "list-item" || s.ListItem && s.Display == "inline-block")
}

// isListItem tells that the box is a list item, block-level or inline.
func (s *Style) isListItem() bool {
	return s.Display == "list-item" || s.ListItem && (s.Display == "inline" || s.Display == "inline-block")
}

// IsBlockLevel tells that the box takes part in a block formatting context.
func (s *Style) IsBlockLevel() bool {
	switch s.Display {
	case "block", "list-item", "table", "flex", "grid", "flow-root":
		return true
	}
	return false
}

func (s *Style) positioned() bool { return s.Position != "static" && s.Position != "" }

// limitContainment drops the containment that has no effect on the box of
// the style (CSS Containment 2, 3): size containment of a table or an
// internal table or ruby box, and layout and paint containment of an
// internal table box other than a cell, or of an internal ruby box.
func (s *Style) limitContainment() {
	if s.ContainSize == 0 && !s.ContainPaint && !s.Cols.containLayout {
		return
	}
	internal := s.Ruby != "" && s.Ruby != "ruby"
	switch s.Display {
	case "table-row-group", "table-header-group", "table-footer-group", "table-row", "table-column", "table-column-group":
		internal = true
	case "table", "inline-table", "table-cell":
		s.ContainSize = 0
	}
	if internal {
		s.ContainSize, s.ContainPaint, s.Cols.containLayout = 0, false, false
	}
}

// contained tells that the style has containment of any type. On the
// root or the body it stops the propagation of the body's background,
// overflow, writing mode and direction (CSS Containment 2, 3).
func (s *Style) contained() bool {
	return s.ContainPaint || s.Cols.containLayout || s.ContainSize != 0 || s.ContainStyle
}

// containsFixed tells that a box with the style is the containing block
// of its fixed and absolutely positioned descendants: it is transformed
// or filtered, or contains its layout or paint.
func (s *Style) containsFixed() bool {
	return s.transforms() || s.WillTransform || s.Filtered || s.Backdropped || s.ContainPaint || s.Cols.containLayout
}

// grouped tells that the box with the style paints as a group, which is
// faded or filtered as a whole.
func (s *Style) grouped() bool {
	return s.Opacity < 1 || s.Filtered || s.Backdropped || s.BackdropRoot || s.ClipPath != nil || s.Mask || s.Blend != "" || s.Isolated
}

// ownStack tells that a box with the style makes a stacking context of
// its own: it is grouped or transformed, or contains its layout or paint
// (CSS Containment 2, 3.3 and 3.5).
func (s *Style) ownStack() bool {
	return s.grouped() || s.transforms() || s.WillTransform || s.ContainPaint || s.Cols.containLayout
}

// transforms tells that the style transforms the box, or puts those in it
// in a 3D space.
func (s *Style) transforms() bool {
	return s.Transforms != [4]string{} || s.Motion != nil || s.Perspective != "" || s.Preserve3D || s.backPlane
}

func (s *Style) outOfFlow() bool { return s.Position == "absolute" || s.Position == "fixed" }

func (s *Style) floats() bool { return s.Float == "left" || s.Float == "right" }

// LineHeightPx is the used line height for a font with the given normal
// line height.
func (s *Style) lineHeightPx(normal float64) float64 {
	if s.lineZero {
		return 0
	}
	if s.lineFactor > 0 {
		return s.lineFactor * s.FontSize
	}
	if s.LineHeight > 0 {
		return s.LineHeight
	}
	return normal
}

// ---- values ----

var fontSizeKeywords = map[string]float64{
	"xx-small": 9, "x-small": 10, "small": 13, "medium": 16, "large": 18,
	"x-large": 24, "xx-large": 32, "xxx-large": 48,
}

// fontSizeSteps are the sizes of the absolute-size keywords, in order.
var fontSizeSteps = [...]float64{9, 10, 13, 16, 18, 24, 32, 48}

// relativeFontSize returns the factor of larger or smaller on the font
// size of parent: a step in the table of the absolute-size keywords, from
// a size between two steps as far between the next two, and a factor of
// 1.2 outside the table (CSS Fonts 4, 2.5).
func relativeFontSize(parent *Style, larger bool) float64 {
	sc := parent.scale
	if sc <= 0 {
		sc = 1
	}
	v := parent.FontSize / sc
	t := fontSizeSteps[:]
	for i := 0; i+1 < len(t); i++ {
		if v < t[i] || v > t[i+1] || larger && v == t[i+1] || !larger && v == t[i] {
			continue
		}
		// Past the ends the steps are a factor of 1.2.
		f := (v - t[i]) / (t[i+1] - t[i])
		if larger {
			next := t[len(t)-1] * 1.2
			if i+2 < len(t) {
				next = t[i+2]
			}
			return (t[i+1] + f*(next-t[i+1])) / v
		}
		prev := t[0] / 1.2
		if i > 0 {
			prev = t[i-1]
		}
		return (prev + f*(t[i]-prev)) / v
	}
	if larger {
		return 1.2
	}
	return 1 / 1.2
}

var borderWidthKeywords = map[string]float64{"thin": 1, "medium": 3, "thick": 5}

func isBorderStyle(v string) bool {
	switch v {
	case "none", "hidden", "solid", "dashed", "dotted", "double", "groove", "ridge", "inset", "outset":
		return true
	}
	return false
}

// resolveVars substitutes var() references.
func resolveVars(v string, vars map[string]string, depth int) (string, bool) {
	if depth > 16 {
		return "", false
	}
	for {
		i := strings.Index(v, "var(")
		if i < 0 {
			return v, true
		}
		// Find the matching parenthesis.
		d, j := 0, i+3
		for ; j < len(v); j++ {
			if v[j] == '(' {
				d++
			} else if v[j] == ')' {
				d--
				if d == 0 {
					break
				}
			}
		}
		if j >= len(v) {
			return "", false
		}
		inner := v[i+4 : j]
		name, fallback, hasFallback := strings.Cut(inner, ",")
		name = css.Unescape(strings.TrimSpace(name))
		val, ok := vars[name]
		if !ok {
			if !hasFallback {
				return "", false
			}
			val = strings.TrimSpace(fallback)
		}
		val, ok = resolveVars(val, vars, depth+1)
		if !ok {
			return "", false
		}
		var b strings.Builder
		b.WriteString(v[:i])
		writeSubstituted(&b, val, v[j+1:])
		v = b.String() + v[j+1:]
	}
}

// sides expands the 1 to 4 values of a box shorthand.
func sides(f []string) ([4]string, bool) {
	switch len(f) {
	case 1:
		return [4]string{f[0], f[0], f[0], f[0]}, true
	case 2:
		return [4]string{f[0], f[1], f[0], f[1]}, true
	case 3:
		return [4]string{f[0], f[1], f[2], f[1]}, true
	case 4:
		return [4]string{f[0], f[1], f[2], f[3]}, true
	}
	return [4]string{}, false
}

var sideNames = [4]string{"top", "right", "bottom", "left"}

func sideIndex(name string) int {
	for i, n := range sideNames {
		if n == name {
			return i
		}
	}
	return -1
}

// set applies one declaration. parent is the parent style, for inherit
// and percentages of font-size.
func (s *Style) set(prop, v string, parent *Style, baseURL string) {
	if strings.Contains(v, "var(") {
		r, ok := resolveVars(v, s.Vars, 0)
		if !ok || !strings.HasPrefix(prop, "--") && !substitutedValid(prop, r) {
			// Invalid at computed-value time: inherited or initial.
			v = "unset"
		} else {
			v = r
		}
	}
	if strings.Contains(v, "sibling-") {
		v = resolveTree(v, s.elem)
		s.elem.setUsed()
	}
	if strings.Contains(v, "attr(") || strings.Contains(v, "ATTR(") || strings.Contains(v, "Attr(") {
		s.elem.setUsed()
		if r, ok := resolveAttrs(v, s.elem); ok {
			v = r
		} else {
			v = "unset"
		}
	}
	if sh, ok := strings.CutPrefix(v, uaPrefix); ok {
		// The value a shorthand of the UA style sheet gives prop.
		name, val, _ := strings.Cut(sh, "\x00")
		c := *s
		c.set(name, val, parent, baseURL)
		c.computedBorderW = c.BorderWidth
		s.copyProp(prop, &c)
		return
	}
	if s.dark && indexFold(v, "light-dark(") >= 0 {
		v = darkValue(v)
	}
	lv := strings.ToLower(strings.TrimSpace(v))
	switch lv {
	case "inherit":
		s.copyProp(prop, parent)
		return
	case "initial":
		s.copyProp(prop, initialStyle(parent))
		return
	case "unset", "revert", "revert-layer":
		// revert without a declaration of the UA style sheet to roll
		// back to, see revertToUA.
		if inheritedProps[prop] || svgInheritedProps[prop] {
			s.copyProp(prop, parent)
		} else {
			s.copyProp(prop, initialStyle(parent))
		}
		return
	}
	if gridProps[prop] {
		s.setGrid(prop, strings.TrimSpace(v))
		return
	}
	if gapProps[prop] {
		s.setGap(prop, v)
		return
	}
	if s.setAnimation(prop, strings.TrimSpace(v)) {
		return
	}
	if svgInheritedProps[prop] {
		s.setSVG(prop, strings.TrimSpace(v))
		return
	}
	switch prop {
	case "zoom":
		s.setZoom(lv)
	case "display":
		d, runIn, li, lr, wb, rb := s.Display, s.RunIn, s.ListItem, s.ListRoot, s.WebkitBox, s.Ruby
		if !s.setDisplay(lv) {
			s.Display, s.RunIn, s.ListItem, s.ListRoot, s.WebkitBox, s.Ruby = d, runIn, li, lr, wb, rb
		}
	case "ruby-position":
		switch lv {
		case "alternate", "over alternate", "alternate over":
			s.RubyPos = ""
		case "over", "under", "inter-character":
			s.RubyPos = lv
		case "under alternate", "alternate under":
			s.RubyPos = "under"
		}
	case "ruby-align":
		switch lv {
		case "space-around":
			s.RubyAlign = ""
		case "start", "center", "space-between":
			s.RubyAlign = lv
		}
	case "ruby-overhang":
		switch lv {
		case "auto":
			s.RubyOverhang = ""
		case "spaces", "none":
			// none is the legacy value of browsers for no overhang.
			s.RubyOverhang = lv
		}
	case "text-emphasis", "-webkit-text-emphasis":
		s.setEmphasis(strings.TrimSpace(v), true)
	case "text-emphasis-style", "-webkit-text-emphasis-style":
		s.setEmphasis(strings.TrimSpace(v), false)
	case "accent-color":
		if lv == "auto" {
			s.Accent, s.accentSet, s.accentCur = css.Color{}, false, ""
		} else if c, isCur, ok := css.ParseColor(lv); ok {
			s.Accent, s.accentSet, s.accentCur = c, true, ""
			if isCur {
				s.accentCur = lv
			}
		}
	case "text-emphasis-color", "-webkit-text-emphasis-color":
		if lv == "currentcolor" {
			s.emphColorSet = false
		} else if c, ok := css.ParseColorWith(lv, s.Color); ok {
			s.EmphColor, s.emphColorSet = c, true
		}
	case "text-emphasis-position", "-webkit-text-emphasis-position":
		// [ over | under ] && [ right | left ]?
		f := strings.Fields(lv)
		var over, under, side, left int
		for _, x := range f {
			switch x {
			case "over":
				over++
			case "under":
				under++
			case "left":
				side++
				left++
			case "right":
				side++
			default:
				side = 9
			}
		}
		if lv == "auto" {
			s.EmphUnder, s.EmphLeft, s.EmphAuto = false, false, true
		} else if over+under == 1 && side <= 1 && len(f) <= 2 {
			s.EmphUnder, s.EmphLeft, s.EmphAuto = under == 1, left == 1, false
		}
	case "position":
		switch lv {
		case "static", "relative", "absolute", "fixed":
			s.Position, s.Sticky = lv, false
		case "sticky", "-webkit-sticky":
			// Positioned like a relative box, but offset by stickies.
			s.Position, s.Sticky = "relative", true
		}
	case "float", "clear":
		// The inline start and end of the containing block, whose
		// direction is that of the parent (CSS Logical 3, 2.1).
		rtl := parent != nil && parent.Direction == "rtl"
		switch lv {
		case "left", "right", "none":
		case "both":
			if prop == "float" {
				return
			}
		case "inline-start":
			lv = map[bool]string{false: "left", true: "right"}[rtl]
		case "inline-end":
			lv = map[bool]string{false: "right", true: "left"}[rtl]
		default:
			return
		}
		if prop == "float" {
			s.Float = lv
		} else {
			s.Clear = lv
		}
	case "top", "right", "bottom", "left":
		if l, ok := s.length(lv); ok && lv != "none" {
			*s.offsetPtr(prop) = l
		}
	case "inset":
		if f, ok := sides(css.Fields(lv)); ok && s.validParts("top", f[:]) {
			for i, n := range sideNames {
				s.set(n, f[i], parent, baseURL)
			}
		}
	case "content-visibility":
		if lv == "auto" || lv == "visible" || lv == "hidden" {
			s.cvAuto, s.cvHidden = lv == "auto", lv == "hidden"
		}
	case "contain":
		if !validContain(lv) {
			return
		}
		s.ContainPaint, s.ContainSize, s.Cols.containLayout, s.ContainStyle = false, 0, false, false
		for _, f := range css.Fields(lv) {
			if f == "style" || f == "strict" || f == "content" {
				s.ContainStyle = true
			}
			if f == "paint" || f == "strict" || f == "content" {
				s.ContainPaint = true
			}
			if f == "layout" || f == "strict" || f == "content" {
				s.Cols.containLayout = true
			}
			switch f {
			case "size", "strict":
				s.ContainSize = 3
			case "inline-size":
				s.ContainSize |= 1
			}
		}
	case "container-name":
		n := css.Fields(lv)
		if !validContainerNames(n) {
			return
		}
		s.containerNames = nil
		if n[0] != "none" {
			s.containerNames = n
		}
	case "container-type", "container":
		f := css.Fields(lv)
		if prop == "container" {
			// container: <name> [/ <type>]
			names := lv
			f = nil
			if i := strings.IndexByte(lv, '/'); i >= 0 {
				names, f = lv[:i], css.Fields(lv[i+1:])
				if !validContainerType(f) {
					return
				}
			}
			n := css.Fields(names)
			if !validContainerNames(n) {
				return
			}
			s.containerNames = nil
			if n[0] != "none" {
				s.containerNames = n
			}
		} else if !validContainerType(f) {
			return
		}
		s.containerType = 0
		if slices.Contains(f, "size") {
			s.containerType = 3
		} else if slices.Contains(f, "inline-size") {
			s.containerType = 1
		}
	case "contain-intrinsic-size", "contain-intrinsic-width", "contain-intrinsic-height",
		"contain-intrinsic-inline-size", "contain-intrinsic-block-size":
		s.containIntrinsic(prop, lv)
	case "inset-inline", "inset-block", "inset-inline-start", "inset-inline-end", "inset-block-start", "inset-block-end":
		// Logical offsets, on the sides of the writing mode.
		f := css.Fields(lv)
		if len(f) == 0 || len(f) > 2 || len(f) > 1 && strings.Count(prop, "-") > 1 || !s.validParts("top", f) {
			return
		}
		second := f[0]
		if len(f) > 1 {
			second = f[1]
		}
		is, ie, bs, be := s.physSideOf("inline-start"), s.physSideOf("inline-end"), s.physSideOf("block-start"), s.physSideOf("block-end")
		switch prop {
		case "inset-inline":
			s.set(is, f[0], parent, baseURL)
			s.set(ie, second, parent, baseURL)
		case "inset-block":
			s.set(bs, f[0], parent, baseURL)
			s.set(be, second, parent, baseURL)
		case "inset-inline-start":
			s.set(is, f[0], parent, baseURL)
		case "inset-inline-end":
			s.set(ie, f[0], parent, baseURL)
		case "inset-block-start":
			s.set(bs, f[0], parent, baseURL)
		case "inset-block-end":
			s.set(be, f[0], parent, baseURL)
		}
	case "width", "height", "min-width", "min-height", "max-width", "max-height",
		"inline-size", "block-size", "min-inline-size", "max-inline-size", "min-block-size", "max-block-size":
		if m, ok := logicalSizes[prop]; ok {
			prop = m
			if wmOf(s).vertical() {
				// The inline size is the height in a vertical writing mode.
				prop = strings.NewReplacer("width", "height", "height", "width").Replace(prop)
			}
		}
		l, ok, sized := s.sizeValue(lv)
		if sized {
			if !ok {
				return
			}
			if l.Kw == css.KwStretch && l.Auto && (strings.HasPrefix(prop, "max") || strings.HasPrefix(prop, "min")) {
				if l.CalcSize() {
					l = css.WithCalcSize(css.Pct(100), l.OfSize)
				} else {
					// That of stretch(100%): of the margin box.
					l = css.Pct(100)
					l.Kw = css.KwStretch
				}
			}
			if l.CalcSize() && l.Auto && l.Kw == css.KwNone && strings.HasPrefix(prop, "max") {
				return // calc-size(auto, ...) is not valid for max sizes
			}
		} else {
			l, ok = s.length(lv)
			if ok && !l.Auto && (l.Pct == 0 && l.Px < 0 || l.Pct < 0 && l.Px <= 0) {
				ok = false // negative sizes are not valid
			}
		}
		if !ok {
			return
		}
		if l.Auto && l.Kw == css.KwNone && !l.CalcSize() && (prop == "min-width" || prop == "min-height") {
			l = css.Auto
		}
		switch prop {
		case "width":
			s.Width = l
		case "height":
			s.Height = l
		case "min-width":
			s.MinWidth = l
		case "min-height":
			s.MinHeight = l
		case "max-width":
			s.MaxWidth = l
		case "max-height":
			s.MaxHeight = l
		}
	case "scroll-behavior":
		if lv == "auto" || lv == "smooth" {
			s.ScrollSmooth = lv == "smooth"
		}
	case "scroll-margin", "scroll-padding":
		vals, ok := sides(css.Fields(lv))
		if !ok {
			return
		}
		var ls [4]css.Length
		for i, x := range vals {
			l, ok := s.length(x)
			if !ok || x == "none" || l.Kw != 0 || prop == "scroll-margin" && (l.Auto || l.Pct != 0) || prop == "scroll-padding" && badPadding(x, l) && !l.Auto {
				return
			}
			ls[i] = l
		}
		if prop == "scroll-margin" {
			for i := range ls {
				s.ScrollMargin[i] = ls[i].Px
			}
		} else {
			s.ScrollPadding = ls
		}
	case "scroll-margin-top", "scroll-margin-right", "scroll-margin-bottom", "scroll-margin-left":
		if l, ok := s.length(lv); ok && lv != "none" && !l.Auto && l.Pct == 0 && l.Kw == 0 {
			s.ScrollMargin[sideIndex(strings.TrimPrefix(prop, "scroll-margin-"))] = l.Px
		}
	case "scroll-padding-top", "scroll-padding-right", "scroll-padding-bottom", "scroll-padding-left":
		if l, ok := s.length(lv); ok && lv != "none" && l.Kw == 0 && (l.Auto || !badPadding(lv, l)) {
			s.ScrollPadding[sideIndex(strings.TrimPrefix(prop, "scroll-padding-"))] = l
		}
	case "margin", "padding":
		f := css.Fields(lv)
		vals, ok := sides(f)
		if !ok {
			return
		}
		var ls [4]css.Length
		for i, x := range vals {
			l, ok := s.length(x)
			if !ok || x == "none" || prop == "padding" && badPadding(x, l) {
				return
			}
			ls[i] = l
		}
		if prop == "margin" {
			s.Margin = ls
		} else {
			s.Padding = ls
		}
	case "margin-top", "margin-right", "margin-bottom", "margin-left",
		"padding-top", "padding-right", "padding-bottom", "padding-left":
		kind, side, _ := strings.Cut(prop, "-")
		l, ok := s.length(lv)
		if !ok || lv == "none" || kind == "padding" && badPadding(lv, l) {
			return
		}
		if kind == "margin" {
			s.Margin[sideIndex(side)] = l
		} else {
			s.Padding[sideIndex(side)] = l
		}
	case "margin-inline", "margin-block", "padding-inline", "padding-block",
		"margin-inline-start", "margin-inline-end", "margin-block-start", "margin-block-end",
		"padding-inline-start", "padding-inline-end", "padding-block-start", "padding-block-end":
		kind, rest, _ := strings.Cut(prop, "-")
		f := css.Fields(lv)
		if len(f) == 0 || len(f) > 2 || len(f) > 1 && strings.Contains(rest, "-") || !s.validParts(kind+"-top", f) {
			return
		}
		pick := func(i int) string {
			if i < len(f) {
				return f[i]
			}
			return f[0]
		}
		// The sides of the writing mode and the direction.
		start, end := "-"+s.physSideOf("inline-start"), "-"+s.physSideOf("inline-end")
		top, bottom := "-"+s.physSideOf("block-start"), "-"+s.physSideOf("block-end")
		switch rest {
		case "inline":
			s.set(kind+start, pick(0), parent, baseURL)
			s.set(kind+end, pick(1), parent, baseURL)
		case "block":
			s.set(kind+top, pick(0), parent, baseURL)
			s.set(kind+bottom, pick(1), parent, baseURL)
		case "inline-start":
			s.set(kind+start, f[0], parent, baseURL)
		case "inline-end":
			s.set(kind+end, f[0], parent, baseURL)
		case "block-start":
			s.set(kind+top, f[0], parent, baseURL)
		case "block-end":
			s.set(kind+bottom, f[0], parent, baseURL)
		}
	case "border", "border-top", "border-right", "border-bottom", "border-left",
		"border-inline", "border-block", "border-inline-start", "border-inline-end", "border-block-start", "border-block-end":
		which := []int{0, 1, 2, 3}
		side := func(n string) int { return sideIndex(s.physSideOf(n)) }
		switch prop {
		case "border-top":
			which = []int{0}
		case "border-right":
			which = []int{1}
		case "border-bottom":
			which = []int{2}
		case "border-left":
			which = []int{3}
		case "border-block-start", "border-block-end", "border-inline-start", "border-inline-end":
			which = []int{side(strings.TrimPrefix(prop, "border-"))}
		case "border-inline":
			which = []int{side("inline-start"), side("inline-end")}
		case "border-block":
			which = []int{side("block-start"), side("block-end")}
		}
		width, style, color, cur := 3*s.scale, "none", css.Color{}, "currentcolor"
		var seenW, seenS, seenC bool // each may be given once
		for _, x := range css.Fields(lv) {
			if isBorderStyle(x) && !seenS {
				style, seenS = x, true
			} else if w, ok := borderWidthKeywords[x]; ok && !seenW {
				width, seenW = w*s.scale, true
			} else if l, ok := s.length(x); ok && !l.Auto && l.Pct == 0 && l.Px >= 0 && !seenW {
				width, seenW = l.Px, true
			} else if c, isCur, ok := css.ParseColor(x); ok && !seenC {
				color, cur, seenC = c, "", true
				if isCur {
					cur = x
				}
			} else {
				return
			}
		}
		for _, i := range which {
			s.BorderWidth[i], s.BorderStyle[i], s.BorderColor[i], s.borderCur[i] = width, style, color, cur
			s.borderWidthSet[i] = true
		}
	case "border-width", "border-style", "border-color":
		kind := strings.TrimPrefix(prop, "border-")
		vals, ok := sides(css.Fields(lv))
		if !ok || !s.validParts("border-top-"+kind, vals[:]) {
			return
		}
		for i, x := range vals {
			s.set("border-"+sideNames[i]+"-"+kind, x, parent, baseURL)
		}
	case "border-block-start-width", "border-block-start-style", "border-block-start-color",
		"border-block-end-width", "border-block-end-style", "border-block-end-color",
		"border-inline-start-width", "border-inline-start-style", "border-inline-start-color",
		"border-inline-end-width", "border-inline-end-style", "border-inline-end-color",
		"border-block-width", "border-block-style", "border-block-color",
		"border-inline-width", "border-inline-style", "border-inline-color":
		rest := strings.TrimPrefix(prop, "border-")
		i := strings.LastIndex(rest, "-")
		where, kind := rest[:i], rest[i:]
		// The sides of the writing mode and the direction.
		start, end := s.physSideOf("inline-start"), s.physSideOf("inline-end")
		top, bottom := s.physSideOf("block-start"), s.physSideOf("block-end")
		f := css.Fields(lv)
		if len(f) == 0 || len(f) > 2 || len(f) > 1 && strings.Contains(where, "-") || !s.validParts("border-top"+kind, f) {
			return
		}
		pick := func(i int) string {
			if i < len(f) {
				return f[i]
			}
			return f[0]
		}
		switch where {
		case "block-start":
			s.set("border-"+top+kind, lv, parent, baseURL)
		case "block-end":
			s.set("border-"+bottom+kind, lv, parent, baseURL)
		case "inline-start":
			s.set("border-"+start+kind, lv, parent, baseURL)
		case "inline-end":
			s.set("border-"+end+kind, lv, parent, baseURL)
		case "block":
			s.set("border-"+top+kind, pick(0), parent, baseURL)
			s.set("border-"+bottom+kind, pick(1), parent, baseURL)
		case "inline":
			s.set("border-"+start+kind, pick(0), parent, baseURL)
			s.set("border-"+end+kind, pick(1), parent, baseURL)
		}
	case "border-top-width", "border-right-width", "border-bottom-width", "border-left-width":
		i := sideIndex(strings.Split(prop, "-")[1])
		if w, ok := borderWidthKeywords[lv]; ok {
			s.BorderWidth[i], s.borderWidthSet[i] = w*s.scale, true
		} else if l, ok := s.length(lv); ok && !l.Auto && l.Pct == 0 && l.Px >= 0 {
			s.BorderWidth[i], s.borderWidthSet[i] = l.Px, true
		}
	case "border-top-style", "border-right-style", "border-bottom-style", "border-left-style":
		if isBorderStyle(lv) {
			s.BorderStyle[sideIndex(strings.Split(prop, "-")[1])] = lv
		}
	case "border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
		if c, cur, ok := css.ParseColor(lv); ok {
			i := sideIndex(strings.Split(prop, "-")[1])
			s.BorderColor[i], s.borderCur[i] = c, ""
			if cur {
				s.borderCur[i] = lv
			}
		}
	case "border-radius", "border-top-left-radius", "border-top-right-radius", "border-bottom-left-radius", "border-bottom-right-radius":
		s.setRadius(prop, v)
	case "border-top-radius", "border-right-radius", "border-bottom-radius", "border-left-radius",
		"border-block-start-radius", "border-block-end-radius", "border-inline-start-radius", "border-inline-end-radius",
		"border-start-start-radius", "border-start-end-radius", "border-end-start-radius", "border-end-end-radius":
		s.setSideRadius(prop, v)
	case "corner-shape", "corner-top-left-shape", "corner-top-right-shape", "corner-bottom-right-shape", "corner-bottom-left-shape",
		"corner-start-start-shape", "corner-start-end-shape", "corner-end-start-shape", "corner-end-end-shape",
		"corner-top-shape", "corner-right-shape", "corner-bottom-shape", "corner-left-shape",
		"corner-block-start-shape", "corner-block-end-shape", "corner-inline-start-shape", "corner-inline-end-shape",
		"corner", "corner-top-left", "corner-top-right", "corner-bottom-right", "corner-bottom-left",
		"corner-start-start", "corner-start-end", "corner-end-start", "corner-end-end",
		"corner-top", "corner-right", "corner-bottom", "corner-left",
		"corner-block-start", "corner-block-end", "corner-inline-start", "corner-inline-end":
		s.setCorner(prop, lv)
	case "box-shadow", "-webkit-box-shadow":
		s.setShadows(v)
	case "transform", "-webkit-transform":
		if lv == "none" {
			s.Translate, s.Transforms[0] = nil, ""
		} else if validTransform(s, 0, lv) {
			s.Translate, s.Transforms[0] = s.parseTranslate(lv), lv
		}
	case "translate", "rotate", "scale":
		i := map[string]int{"translate": 1, "rotate": 2, "scale": 3}[prop]
		if lv == "none" {
			s.Transforms[i] = ""
		} else if validTransform(s, i, lv) {
			s.Transforms[i] = lv
		}
	case "transform-origin", "-webkit-transform-origin":
		if _, ok := originPoint(s, lv, Rect{}); ok {
			s.TransformOrigin = lv
		}
	case "transform-box":
		switch lv {
		case "content-box", "border-box", "fill-box", "stroke-box", "view-box":
			s.TransformBox = lv
		}
	case "perspective", "-webkit-perspective":
		if lv == "none" {
			s.Perspective = ""
		} else if d, ok := transformLength(s, lv, 0, false); ok && d >= 0 {
			s.Perspective = lv
		}
	case "perspective-origin", "-webkit-perspective-origin":
		if _, ok := originPoint(s, lv, Rect{}); ok && len(css.Fields(lv)) < 3 {
			s.PerspectiveOrigin = lv
		}
	case "transform-style", "-webkit-transform-style":
		if lv == "flat" || lv == "preserve-3d" {
			s.Preserve3D = lv == "preserve-3d"
		}
	case "backface-visibility", "-webkit-backface-visibility":
		if lv == "visible" || lv == "hidden" {
			s.BackHidden = lv == "hidden"
			s.backPlane = s.BackHidden && parent != nil && parent.Preserve3D
		}
	case "filter":
		if validFuncList(lv, filterFuncs, true) {
			if fs, ok := s.parseFilters(strings.TrimSpace(v)); ok {
				s.Filtered, s.Filters = lv != "none", filterURLs(fs, baseURL)
			}
		}
	case "border-image", "border-image-source", "border-image-slice", "border-image-width", "border-image-outset", "border-image-repeat":
		s.setBorderImage(prop, v, baseURL)
	case "image-rendering":
		switch lv {
		case "auto", "smooth", "high-quality", "optimizequality", "-webkit-optimize-contrast":
			s.Pixelated = false
		case "pixelated", "crisp-edges", "-moz-crisp-edges", "optimizespeed":
			s.Pixelated = true
		}
	case "backdrop-filter", "-webkit-backdrop-filter":
		if validFuncList(lv, filterFuncs, true) {
			if fs, ok := s.parseFilters(strings.TrimSpace(v)); ok {
				s.Backdropped, s.Backdrop = len(fs) > 0, filterURLs(fs, baseURL)
			}
		}
	case "box-decoration-break", "-webkit-box-decoration-break":
		if lv == "clone" || lv == "slice" {
			s.DecoClone = lv == "clone"
		}
	case "appearance", "-webkit-appearance", "-moz-appearance":
		switch lv {
		case "none":
			s.AppearanceNone, s.AppearanceBase = true, false
		case "base", "base-select":
			s.AppearanceNone, s.AppearanceBase = false, true
		case "auto", "menulist-button", "textfield", "searchfield", "textarea", "checkbox",
			"radio", "menulist", "listbox", "meter", "progress-bar", "button", "push-button", "square-button":
			// The compatibility values act as auto.
			s.AppearanceNone, s.AppearanceBase = false, false
		}
	case "box-sizing":
		if lv == "border-box" || lv == "content-box" {
			s.BoxSizing = lv
		}
	case "overflow", "overflow-x", "overflow-y", "overflow-clip-margin":
		s.setOverflow(prop, lv)
	case "scroll-marker-group":
		if g, ok := parseScrollMarkerGroup(lv); ok {
			s.ScrollMarkerGroup = g
		}
	case "scroll-target-group":
		if lv == "none" || lv == "auto" {
			s.ScrollTargetGroup = lv == "auto"
		}
	case "visibility":
		if lv == "visible" || lv == "hidden" || lv == "collapse" {
			s.Visibility = lv
		}
	case "pointer-events":
		switch lv {
		case "auto":
			s.PointerEvents = ""
		case "none", "visiblepainted", "visiblefill", "visiblestroke", "visible", "painted", "fill", "stroke", "all", "bounding-box":
			s.PointerEvents = lv
		}
	case "z-index":
		if lv == "auto" {
			s.ZAuto = true
		} else if n, ok := css.Integer(lv); ok {
			s.ZIndex, s.ZAuto = n, false
		}
	case "opacity":
		if n, ok := css.Percent(lv); ok {
			s.Opacity = max(0, min(1, n))
		}
	case "color":
		if c, cur, ok := css.ParseColor(lv); ok {
			if cur {
				c, _ = css.ParseColorWith(lv, parent.Color)
			}
			s.Color = c
		}
	case "-webkit-text-stroke", "-webkit-text-stroke-width", "-webkit-text-stroke-color":
		s.setTextStroke(prop, lv)
	case "-webkit-text-fill-color":
		if _, cur, ok := css.ParseColor(lv); ok {
			s.fill = lv
			if cur && lv == "currentcolor" {
				s.fill = ""
			}
		}
	case "background-color":
		if c, cur, ok := css.ParseColor(lv); ok {
			s.BgColor, s.bgCur = c, ""
			if cur {
				s.BgColor, _ = css.ParseColorWith(lv, s.Color)
				s.bgCur = lv
			}
		}
	case "background-image", "background-repeat", "background-position", "background-position-x", "background-position-y",
		"background-size", "background-attachment", "background-origin", "background-clip", "background-blend-mode":
		s.setBgList(prop, v, baseURL)
	case "-webkit-background-size", "-webkit-background-origin", "-webkit-background-clip":
		s.setBgList(prop[len("-webkit-"):], v, baseURL)
	case "background":
		s.setBackground(v, baseURL)
	case "font-family":
		if fam, ok := parseFamilies(v); ok {
			s.FontFamily = fam
		}
	case "font-size":
		if sz, ok := fontSizeKeywords[lv]; ok {
			s.FontSize = sz * s.scale
			s.sizeKW, s.monoScaled = true, false
		} else if lv == "larger" || lv == "smaller" {
			s.FontSize = parent.FontSize * relativeFontSize(parent, lv == "larger")
			s.sizeKW, s.monoScaled = false, false
		} else if lv == "math" {
			s.FontSize = parent.FontSize * s.mathScale(parent)
			s.sizeKW, s.monoScaled = false, false
		} else {
			u := parent.units()
			u.PctIsEm, u.Vertical = true, wmOf(s).vertical()
			if l, ok := css.ParseLength(lv, u); ok && !l.Auto && l.Px >= 0 {
				s.FontSize = l.Px
				s.sizeKW, s.monoScaled = false, false
			}
		}
	case "math-style", "math-depth":
		s.setMath(prop, lv, parent)
	case "font-weight":
		switch lv {
		case "normal":
			s.FontWeight = 400
		case "bold":
			s.FontWeight = 700
		case "bolder", "lighter":
			s.FontWeight = relativeWeight(parent.FontWeight, lv == "bolder")
		default:
			if n, err := strconv.Atoi(lv); err == nil && n >= 1 && n <= 1000 {
				s.FontWeight = n
			}
		}
	case "font-style":
		if !validFontStyle(lv) {
			return
		}
		s.Italic = lv == "italic" || strings.HasPrefix(lv, "oblique")
		s.setFontStyle(lv)
	case "font-stretch", "font-width", "font-synthesis", "font-synthesis-weight", "font-synthesis-style", "font-synthesis-small-caps", "font-synthesis-position":
		s.setFontExtra(prop, v)
	case "font-variant":
		s.setFontExtra(prop, v)
	case "font-variant-caps":
		if variantValid(1, lv) {
			s.SmallCaps = lv == "small-caps"
			s.fx.variant[1] = normalVariant(lv)
		}
	case "font-feature-settings", "font-kerning", "font-variation-settings", "font-optical-sizing", "font-variant-ligatures",
		"font-variant-numeric", "font-variant-east-asian", "font-variant-alternates", "font-variant-position", "font-variant-emoji",
		"font-language-override", "font-size-adjust", "font-palette":
		s.setFontExtra(prop, v)
	case "font":
		s.setFont(v, parent)
	case "line-height":
		if lv == "normal" {
			s.LineHeight, s.lineFactor, s.lineZero = 0, 0, false
		} else if n, ok := css.Number(lv); ok && n >= 0 {
			s.LineHeight, s.lineFactor, s.lineZero = 0, n, n == 0
		} else {
			u := s.units()
			u.PctIsEm = true
			u.Lh = parent.units().Lh
			if l, ok := css.ParseLength(lv, u); ok && !l.Auto && l.Px >= 0 {
				s.LineHeight, s.lineFactor, s.lineZero = l.Px, 0, l.Px == 0
			}
		}
	case "text-align":
		// The shorthand of text-align-all and text-align-last.
		last, blocks := "", ""
		switch lv {
		case "left", "right", "center", "justify", "start", "end":
			s.TextAlign = lv
		case "justify-all":
			s.TextAlign, last = "justify", "justify"
		case "match-parent":
			// The start or end of the parent, as left or right.
			s.TextAlign = parent.TextAlign
			if a := parent.TextAlign; (a == "start" || a == "end") && !parent.initial {
				s.TextAlign = map[bool]string{true: "left", false: "right"}[(a == "start") == (parent.Direction != "rtl")]
			}
			last, blocks = parent.TextAlignLast, parent.AlignBlocks
			// So is text-align-last, which with auto is that of the
			// parent's last lines, which text-align-all may not change.
			if last == "" && s.TextAlign != "justify" {
				last = s.TextAlign
			}
			if (last == "start" || last == "end") && !parent.initial {
				last = map[bool]string{true: "left", false: "right"}[(last == "start") == (parent.Direction != "rtl")]
			}
		case "-webkit-center", "-moz-center":
			s.TextAlign, blocks = "center", "center"
		case "-web4win-th-center":
			// The th of HTML: centered unless the parent aligns
			// otherwise than at the start.
			s.TextAlign = "center"
			if a := parent.TextAlign; a != "" && a != "start" {
				s.TextAlign, last = a, parent.TextAlignLast
			}
			blocks = parent.AlignBlocks
		case "-webkit-left", "-moz-left":
			s.TextAlign, blocks = "left", "left"
		case "-webkit-right", "-moz-right":
			s.TextAlign, blocks = "right", "right"
		case "-web4win-justify":
			// align=justify of HTML: justified text, blocks at the left.
			s.TextAlign, blocks = "justify", "left"
		default:
			return
		}
		s.TextAlignLast, s.AlignBlocks = last, blocks
	case "empty-cells":
		switch lv {
		case "show":
			s.HideEmpty = false
		case "hide":
			s.HideEmpty = true
		}
	case "text-align-all":
		switch lv {
		case "left", "right", "center", "justify", "start", "end":
			s.TextAlign = lv
		}
	case "text-align-last":
		switch lv {
		case "auto":
			s.TextAlignLast = ""
		case "left", "right", "center", "justify", "start", "end":
			s.TextAlignLast = lv
		}
	case "text-decoration", "text-decoration-line", "text-decoration-color", "text-decoration-style", "text-decoration-thickness",
		"-webkit-text-decoration", "-webkit-text-decoration-line", "-webkit-text-decoration-color", "-webkit-text-decoration-style":
		s.setDecoration(strings.TrimPrefix(prop, "-webkit-"), lv)
	case "text-shadow":
		if sh, ok := s.parseShadows(lv, false); ok {
			s.TextShadow = sh
		}
	case "text-decoration-skip-spaces":
		if v, ok := parseSkipSpaces(lv); ok {
			s.SkipSpaces = v
		}
	case "text-decoration-skip-ink":
		switch lv {
		case "auto":
			s.SkipInk = ""
		case "none", "all":
			s.SkipInk = lv
		}
	case "text-decoration-inset":
		if lv == "auto" {
			s.DecoInset = [2]css.Length{css.Auto, css.Auto}
			break
		}
		f := css.Fields(lv)
		if len(f) < 1 || len(f) > 2 {
			break
		}
		var in [2]css.Length
		valid := true
		for i, v := range f {
			l, ok := s.length(v)
			valid = valid && ok && !l.Auto
			in[i] = l
		}
		if len(f) == 1 {
			in[1] = in[0]
		}
		if valid {
			s.DecoInset = in
		}
	case "text-underline-offset":
		if lv == "auto" {
			s.UnderOffset = css.Auto
		} else if l, ok := s.length(lv); ok && !l.Auto {
			s.UnderOffset = l // a percentage is of the font size where it is used
		}
	case "text-underline-position":
		switch lv {
		case "auto", "left", "right":
			s.UnderPos, s.underSide = "", lv[:1]
			if lv == "auto" {
				s.underSide = ""
			}
		case "from-font", "from-font left", "from-font right", "left from-font", "right from-font":
			s.UnderPos, s.underSide = "from-font", underSide(lv)
		case "under", "under left", "under right", "left under", "right under":
			s.UnderPos, s.underSide = "under", underSide(lv)
		}
	case "text-transform":
		if validTextTransform(lv) {
			s.TextTransform = lv
		}
	case "white-space", "white-space-collapse", "text-wrap", "text-wrap-mode", "text-wrap-style", "white-space-trim":
		s.setWhiteSpace(prop, lv)
	case "text-box", "text-box-trim", "text-box-edge":
		s.setTextBox(prop, lv)
	case "initial-letter":
		if il, ok := parseInitialLetter(lv); ok {
			s.InitialLetter = il
		}
	case "text-justify":
		switch lv {
		case "auto":
			s.TextJustify = ""
		case "none", "inter-word", "inter-character":
			s.TextJustify = lv
		case "distribute":
			s.TextJustify = "inter-character" // a legacy alias
		}
	case "hanging-punctuation":
		// none | [ first || [ force-end | allow-end ] || last ]
		var v uint8
		for _, x := range strings.Fields(lv) {
			bit := map[string]uint8{"first": hangFirst, "last": hangLast, "force-end": hangForceEnd, "allow-end": hangAllowEnd}[x]
			if bit == 0 && x != "none" || x == "none" && lv != "none" || v&bit != 0 || bit&(hangForceEnd|hangAllowEnd) != 0 && v&(hangForceEnd|hangAllowEnd) != 0 {
				v = 255
				break
			}
			v |= bit
		}
		if v != 255 {
			s.HangPunct = v
		}
	case "text-autospace":
		if v, ok := parseAutospace(lv); ok {
			s.NoAutospace = v
		}
	case "text-spacing-trim":
		if v, ok := parseSpacingTrim(strings.Fields(lv)); ok {
			s.SpacingTrim = v
		}
	case "text-spacing":
		s.setTextSpacing(lv)
	case "text-autospace-size":
		if n, ok := css.Number(lv); ok {
			s.AutospaceSize = n
		}
	case "writing-mode", "text-orientation", "text-combine-upright":
		// Only what text-autospace needs: whether text is upright in
		// vertical writing modes, which are not laid out.
		bit, on, ok := uint8(uprightVertical), false, true
		switch prop {
		case "writing-mode":
			switch lv {
			case "vertical-rl", "vertical-lr", "tb", "tb-rl":
				on = true
			case "horizontal-tb", "sideways-rl", "sideways-lr", "lr", "lr-tb", "rl", "rl-tb":
			default:
				ok = false
			}
		case "text-orientation":
			bit = uprightOrient
			switch lv {
			case "upright":
				on = true
			case "mixed":
			case "sideways", "sideways-right":
				s.Upright |= uprightSideways
			default:
				ok = false
			}
			if ok && lv != "sideways" && lv != "sideways-right" {
				s.Upright &^= uprightSideways
			}
		default:
			bit = uprightCombine
			switch {
			case lv == "all":
				on, s.combineDigits = true, 0
			case lv == "none":
			case strings.HasPrefix(lv, "digits"):
				// Up to 2 digits, or 2 to 4 as given.
				n := strings.TrimSpace(lv[len("digits"):])
				if n == "" {
					n = "2"
				}
				if on = n == "2" || n == "3" || n == "4"; on {
					s.combineDigits = n[0] - '0'
				}
				ok = on
			default:
				ok = false
			}
		}
		if ok {
			s.Upright &^= bit
			if on {
				s.Upright |= bit
			}
			if prop == "writing-mode" {
				switch lv {
				case "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
					s.WritingMode = lv
				case "tb", "tb-rl":
					s.WritingMode = "vertical-rl"
				default:
					s.WritingMode = ""
				}
			}
		}
	case "word-space-transform":
		// none | [ space | ideographic-space ] && auto-phrase?
		var kind string
		phrase := false
		ok := true
		for _, x := range strings.Fields(lv) {
			switch {
			case (x == "space" || x == "ideographic-space") && kind == "":
				kind = x
			case x == "auto-phrase" && !phrase:
				phrase = true
			default:
				ok = false
			}
		}
		if lv == "none" {
			s.WordSpaceTransform, s.phraseSpaces = "", false
		} else if ok && kind != "" {
			s.WordSpaceTransform, s.phraseSpaces = kind, phrase
		}
	case "hyphenate-character", "-webkit-hyphenate-character":
		if lv == "auto" {
			s.HyphenChar, s.hyphenCharSet = "", false
		} else if t := strings.TrimSpace(v); len(t) >= 2 && (t[0] == '"' || t[0] == '\'') && t[len(t)-1] == t[0] {
			s.HyphenChar, s.hyphenCharSet = css.Unquote(t), true
		}
	case "wrap-inside":
		switch lv {
		case "auto", "avoid":
			s.WrapAvoid = lv == "avoid"
		}
	case "tab-size", "-moz-tab-size":
		if n, ok := css.Number(lv); ok && n >= 0 {
			s.TabSize, s.TabPx = n, false
		} else if p, ok := s.px(lv); ok && p >= 0 {
			s.TabSize, s.TabPx = p, true
		}
	case "alignment-baseline", "baseline-shift":
		s.setBaselineAlign(prop, lv)
	case "vertical-align":
		// The shorthand of alignment-baseline and baseline-shift.
		switch lv {
		case "baseline":
			s.alignBase, s.baseShift = "", ""
		case "text-top", "middle", "text-bottom":
			s.alignBase, s.baseShift = lv, ""
		case "sub", "super", "top", "bottom":
			s.alignBase, s.baseShift = "", lv
		default:
			u := s.units()
			l, ok := css.ParseLength(lv, u)
			if !ok || l.Auto {
				return
			}
			if l.IsPct() {
				l = css.Px(l.Resolve(s.lineHeightPx(s.FontSize * 1.2)))
			}
			s.alignBase, s.baseShift, s.shiftLen = "", "length", l
		}
		s.syncVAlign()
	case "text-indent":
		// A length and the keywords hanging and each-line.
		f := css.Fields(lv)
		var l css.Length
		lenSet, hanging, eachLine := false, false, false
		for _, x := range f {
			switch {
			case x == "hanging" && !hanging:
				hanging = true
			case x == "each-line" && !eachLine:
				eachLine = true
			case !lenSet:
				var ok bool
				if l, ok = s.length(x); !ok || l.Auto {
					return
				}
				lenSet = true
			default:
				return
			}
		}
		if lenSet {
			s.TextIndent, s.IndentHanging, s.IndentEach = l, hanging, eachLine
		}
	case "letter-spacing":
		if a, pc, ok := s.spacing(lv); ok {
			s.lsAbs, s.lsPct = a, pc
			s.LetterSpacing = a + pc*s.FontSize
		}
	case "word-spacing":
		if a, pc, ok := s.spacing(lv); ok {
			s.wsAbs, s.wsPct = a, pc
			s.WordSpacing = a + pc*s.FontSize
		}
	case "text-fit":
		if v, ok := parseTextFit(lv); ok {
			s.TextFit = v
		}
	case "list-style-type":
		if !validListType(strings.TrimSpace(v)) {
			return
		}
		s.ListType = listTypeValue(strings.TrimSpace(v))
	case "list-style-position":
		if lv == "inside" || lv == "outside" {
			s.ListPos = lv
		}
	case "list-style-image":
		if img, ok := s.parseBgImage(v, baseURL); ok {
			s.ListImage, s.ListGradient, s.ListRes = img.URL, img.Gradient, img.Res
		}
	case "list-style":
		// The shorthand sets what it does not name to the initial value.
		// Each part at most once; none is the type or the image, which
		// ever is not named, or both.
		typ, pos, img := "disc", "outside", ""
		var grad *Gradient
		var res float64
		hasType, hasImg, hasPos, nones := false, false, false, 0
		for _, x := range css.Fields(v) {
			lx := strings.ToLower(x)
			switch {
			case lx == "inside" || lx == "outside":
				if hasPos {
					return
				}
				pos, hasPos = lx, true
			case css.URL(x) != "" || strings.Contains(lx, "gradient(") || strings.HasPrefix(lx, "image(") ||
				strings.HasPrefix(lx, "image-set(") || strings.HasPrefix(lx, "-webkit-image-set("):
				bi, ok := s.parseBgImage(x, baseURL)
				if hasImg || !ok {
					return
				}
				img, grad, res, hasImg = bi.URL, bi.Gradient, bi.Res, true
			case lx == "none":
				nones++
			default:
				if hasType || !validListType(x) {
					return
				}
				typ, hasType = listTypeValue(x), true
			}
		}
		switch {
		case nones > 2, nones == 2 && (hasType || hasImg), nones == 1 && hasType && hasImg:
			return
		case nones >= 1 && !hasType:
			typ = "none"
		}
		s.ListType, s.ListPos, s.ListImage, s.ListGradient, s.ListRes = typ, pos, img, grad, res
	case "border-collapse":
		if lv == "collapse" || lv == "separate" {
			s.BorderCollapse = lv == "collapse"
		}
	case "border-spacing":
		f := css.Fields(lv)
		if len(f) == 0 || len(f) > 2 {
			return
		}
		h, ok := s.px(f[0])
		if !ok || h < 0 {
			return
		}
		v := h
		if len(f) == 2 {
			if v, ok = s.px(f[1]); !ok || v < 0 {
				return
			}
		}
		s.BorderSpacing, s.BorderSpacingV = h, v
	case "flex-direction", "-webkit-flex-direction", "-ms-flex-direction":
		if validFlexDir(lv) {
			s.FlexDir = lv
		}
	case "-webkit-box-orient":
		switch lv {
		case "horizontal", "vertical", "inline-axis", "block-axis":
		default:
			return
		}
		s.Clamp.vertical = lv == "vertical"
		if lv == "vertical" {
			s.FlexDir = "column"
		} else {
			s.FlexDir = "row"
		}
	case "flex-wrap", "-webkit-flex-wrap", "-ms-flex-wrap":
		if w, bal, ok := parseFlexWrap(strings.Fields(lv)); ok {
			s.FlexWrap, s.FlexBalance = w, bal
		}
	case "flex-flow":
		var wrapF []string
		dir := ""
		for _, x := range strings.Fields(lv) {
			if strings.Contains(x, "wrap") || x == "balance" {
				wrapF = append(wrapF, x)
			} else if dir == "" && validFlexDir(x) {
				dir = x
			} else {
				return
			}
		}
		w, bal, ok := "nowrap", false, true
		if len(wrapF) > 0 {
			w, bal, ok = parseFlexWrap(wrapF)
		}
		if ok {
			s.FlexWrap, s.FlexBalance = w, bal
			if dir != "" {
				s.FlexDir = dir
			} else {
				s.FlexDir = "row"
			}
		}
	case "flex-line-count":
		if n, ok := css.Number(lv); ok && n >= 1 && n == math.Trunc(n) {
			s.FlexLineCount = int(n)
		}
	case "justify-content", "-webkit-justify-content":
		if validContentAlign(lv, true) {
			s.Justify = lv
		}
	case "-webkit-box-pack":
		if j, ok := map[string]string{"start": "flex-start", "end": "flex-end", "center": "center", "justify": "space-between"}[lv]; ok {
			s.Justify = j
		}
	case "align-items", "-webkit-align-items":
		if validItemsAlign(lv, false) {
			s.AlignItems = lv
		}
	case "-webkit-box-align":
		if a, ok := map[string]string{"start": "flex-start", "end": "flex-end", "center": "center", "stretch": "stretch", "baseline": "baseline"}[lv]; ok {
			s.AlignItems = a
		}
	case "align-self", "-webkit-align-self":
		if validItemsAlign(lv, true) {
			s.AlignSelf = lv
		}
	case "align-content":
		if validContentAlign(lv, false) {
			s.AlignContent = lv
		}
	case "place-content":
		// The align-content value, then that of justify-content,
		// which is the same unless given, or start for a baseline.
		f := strings.Fields(lv)
		for i := 1; i <= len(f) && i <= 2; i++ {
			a, j := strings.Join(f[:i], " "), strings.Join(f[i:], " ")
			if j == "" {
				j = a
				if strings.HasSuffix(a, "baseline") {
					j = "start"
				}
			}
			if validContentAlign(a, false) && validContentAlign(j, true) {
				s.AlignContent, s.Justify = a, j
				return
			}
		}
	case "flex-grow", "-webkit-flex-grow", "-webkit-box-flex":
		if n, ok := css.Number(lv); ok && n >= 0 {
			s.Grow = n
		}
	case "flex-shrink", "-webkit-flex-shrink":
		if n, ok := css.Number(lv); ok && n >= 0 {
			s.Shrink = n
		}
	case "flex-basis", "-webkit-flex-basis":
		if lv == "content" {
			s.Basis = css.Length{Auto: true, Px: -1} // content-sized
		} else if l, ok, sized := s.sizeValue(lv); sized {
			if ok {
				s.Basis = l
			}
		} else if l, ok := s.length(lv); ok && (l.Auto && lv == "auto" || !l.Auto && !negativeLength(l)) {
			s.Basis = zeroPct(l, lv)
		}
	case "flex", "-webkit-flex", "-ms-flex":
		s.setFlex(lv)
	case "gap", "grid-gap":
		f := css.Fields(lv)
		if len(f) == 0 || len(f) > 2 {
			return
		}
		var gaps [2]css.Length
		var set [2]bool
		for i := range 2 {
			x := f[min(i, len(f)-1)]
			if l, ok := s.length(x); ok && !l.Auto && !negativeLength(l) {
				gaps[i], set[i] = l, true
			} else if x == "normal" {
				gaps[i] = css.Px(0)
			} else {
				return
			}
		}
		s.RowGap, s.ColGap, s.rowGapSet, s.colGapSet = gaps[0], gaps[1], set[0], set[1]
	case "row-gap", "grid-row-gap":
		if l, ok := s.length(lv); ok && !l.Auto {
			s.RowGap, s.rowGapSet = l, true
		} else if lv == "normal" {
			s.RowGap, s.rowGapSet = css.Px(0), false
		}
	case "column-gap", "grid-column-gap":
		if l, ok := s.length(lv); ok && !l.Auto && !negativeLength(l) {
			s.ColGap, s.colGapSet = l, true
		} else if lv == "normal" {
			s.ColGap, s.colGapSet = css.Px(0), false
		}
	case "order":
		if n, ok := css.Integer(lv); ok {
			s.Order = n
		}
	case "content":
		if c, ok := parseContent(v); ok {
			s.Content, s.ContentNone = c, lv == "none"
		}
	case "clip":
		if lv == "auto" {
			s.ClipRect = nil
			return
		}
		name, args, ok := css.Func(lv)
		if !ok || name != "rect" {
			return
		}
		// Four values, all separated by commas or none.
		f := css.Fields(args)
		if strings.Contains(args, ",") {
			g := css.Groups(f)
			f = nil
			for _, x := range g {
				if len(x) != 1 {
					return
				}
				f = append(f, x[0])
			}
		}
		if len(f) != 4 {
			return
		}
		var r [4]css.Length
		for i, x := range f {
			l, ok := s.length(x)
			if !ok || l.Pct != 0 {
				return
			}
			r[i] = l
		}
		s.ClipRect = &r
	case "direction":
		if lv == "ltr" || lv == "rtl" {
			s.Direction = lv
		}
	case "color-scheme":
		// Both are kept: dark for light-dark(), the schemes for SVG
		// images, which may prefer dark.
		if dark, ok := colorScheme(lv); ok {
			if sc, ok := parseColorScheme(lv); ok {
				s.dark, s.ColorScheme = dark, sc
			}
		}
	case "unicode-bidi":
		switch lv {
		case "normal", "embed", "bidi-override", "isolate", "isolate-override", "plaintext":
			s.UnicodeBidi = lv
		}
	case "quotes":
		switch lv {
		case "none":
			s.Quotes = []string{}
			return
		case "auto", "initial":
			// The marks of the language of the parent (CSS Generated
			// Content 3, 2.1).
			s.Quotes, s.quotesLang = nil, ""
			if parent != nil {
				s.quotesLang = parent.fx.lang
			}
			return
		case "match-parent":
			if parent != nil {
				s.Quotes, s.quotesLang = parent.Quotes, parent.quotesLang
				if s.quotesLang == "" {
					s.quotesLang = parent.fx.lang
				}
			}
			return
		}
		var q []string
		for _, x := range css.Fields(v) {
			if len(x) < 2 || x[0] != '"' && x[0] != '\'' {
				return
			}
			q = append(q, css.Unquote(x))
		}
		if len(q) == 0 || len(q)%2 != 0 {
			return
		}
		s.Quotes = q
	case "table-layout":
		if lv == "auto" || lv == "fixed" {
			s.TableLayout = lv
		}
	case "caption-side":
		if lv == "top" || lv == "bottom" {
			s.CaptionBottom = lv == "bottom"
		}
	case "counter-reset", "counter-increment", "counter-set":
		ops, ok := parseCounterOps(v, prop)
		if !ok {
			return
		}
		switch prop {
		case "counter-reset":
			s.CounterReset = ops
		case "counter-set":
			s.CounterSet = ops
		default:
			s.CounterIncrement = ops
		}
	case "cursor":
		if g := css.Groups(css.Fields(lv)); len(g) > 0 && len(g[len(g)-1]) == 1 && validCursor(g) {
			s.Cursor = g[len(g)-1][0]
		}
	case "mask", "-webkit-mask":
		s.setMask(v, baseURL)
	case "mask-image", "mask-repeat", "mask-position", "mask-position-x", "mask-position-y", "mask-size",
		"mask-origin", "mask-clip", "mask-mode", "mask-composite":
		s.setMaskList(prop, v, baseURL, false)
	case "-webkit-mask-image", "-webkit-mask-repeat", "-webkit-mask-position", "-webkit-mask-position-x",
		"-webkit-mask-position-y", "-webkit-mask-size", "-webkit-mask-origin", "-webkit-mask-clip", "-webkit-mask-composite":
		s.setMaskList(prop[len("-webkit-"):], v, baseURL, true)
	case "clip-path", "-webkit-clip-path":
		if cp, ok := s.parseClipPath(v, baseURL); ok {
			s.ClipPath = cp
			s.BackdropRoot = cp != nil
		}
	case "offset-path", "offset-distance", "offset-position", "offset-anchor", "offset-rotate", "offset":
		s.setOffset(prop, v, baseURL)
	case "shape-outside":
		if so, ok := s.parseShapeOutside(v, baseURL); ok {
			s.ShapeOutside = so
		}
	case "shape-margin":
		if l, ok := s.lengthPct(strings.TrimSpace(v)); ok && !negLength(l) && !l.Auto {
			s.ShapeMargin = l
		}
	case "shape-image-threshold":
		if n, ok := css.Percent(lv); ok {
			s.ShapeThreshold = max(0, min(1, n))
		}
	case "border-shape":
		if lv == "none" {
			s.BorderShape = nil
			return
		}
		if bs, ok := s.parseBorderShape(v); ok {
			s.BorderShape = bs
		}
	case "image-orientation":
		switch {
		case lv == "none":
			s.NoOrient = true
		case lv == "from-image":
			s.NoOrient = false
		default:
			// The angles of CSS Images 3, which are deprecated.
			f := css.Fields(lv)
			if len(f) == 0 || len(f) > 2 || len(f) == 2 && f[1] != "flip" {
				return
			}
			if _, ok := parseAngle(f[0]); ok || f[0] == "flip" && len(f) == 1 {
				s.NoOrient = false
			}
		}
	case "mix-blend-mode":
		if BlendModes[lv] || lv == "plus-lighter" || lv == "plus-darker" {
			s.BackdropRoot = lv != "normal"
			s.Blend = lv
			if lv == "normal" {
				s.Blend = ""
			}
		}
	case "isolation":
		switch lv {
		case "auto":
			s.Isolated = false
		case "isolate":
			s.Isolated = true
		}
	case "scrollbar-width":
		switch lv {
		case "auto", "thin":
			s.NoScrollbar = false
		case "none":
			s.NoScrollbar = true
		}
	case "will-change":
		s.WillTransform = false
		for _, f := range strings.Split(lv, ",") {
			switch strings.TrimSpace(f) {
			case "filter", "opacity", "mask", "mask-image", "mask-border", "clip-path", "backdrop-filter", "mix-blend-mode":
				s.BackdropRoot = true
			}
			switch strings.TrimSpace(f) {
			case "transform", "translate", "rotate", "scale", "perspective", "filter", "backdrop-filter", "contain":
				s.WillTransform = true
			}
		}
	case "margin-trim":
		if t, ok := marginTrim(lv); ok {
			s.MarginTrim = t
		}
	case "link-parameters":
		if lv == "none" {
			s.LinkParams = ""
		} else if len(svg.ParseParams(v)) > 0 {
			s.LinkParams = strings.TrimSpace(v)
		}
	case "object-fit":
		switch lv {
		case "fill", "contain", "cover", "none", "scale-down":
			s.ObjectFit = lv
		}
	case "object-position":
		if x, y, ok := s.parseBgPos(css.Fields(lv)); ok {
			s.ObjectPosX, s.ObjectPosY = x, y
		}
	case "object-view-box":
		if vb, ok := s.parseObjectViewBox(lv); ok {
			s.ObjectViewBox = vb
		}
	case "text-overflow":
		if validTextOverflow(strings.TrimSpace(v)) {
			s.TextOverflow = strings.TrimSpace(v)
		}
	case "columns", "column-count", "column-width":
		s.setColumns(prop, lv)
	case "column-fill", "column-height", "column-wrap", "column-span", "orphans", "widows",
		"break-before", "break-after", "break-inside", "page-break-before", "page-break-after", "page-break-inside",
		"-webkit-column-break-before", "-webkit-column-break-after", "-webkit-column-break-inside":
		s.setColumns(prop, lv)
	case "line-clamp", "-webkit-line-clamp", "max-lines", "block-ellipsis", "continue":
		s.setClamp(prop, v, lv)
	case "aspect-ratio":
		// auto || <ratio>; a ratio with a zero in it is degenerate and
		// acts as auto.
		var nums []float64
		auto, slash := false, 0
		for _, x := range css.Fields(lv) {
			if n, ok := css.Number(x); ok && n >= 0 {
				nums = append(nums, n)
			} else if x == "auto" && !auto {
				auto = true
			} else if x == "/" {
				slash++
			} else {
				return
			}
		}
		switch {
		case len(nums) == 2 && slash == 1:
			s.AspectRatio = 0
			if nums[0] > 0 && nums[1] > 0 {
				s.AspectRatio = nums[0] / nums[1]
			}
		case len(nums) == 1 && slash == 0:
			s.AspectRatio = nums[0]
		case len(nums) == 0 && slash == 0 && auto:
			s.AspectRatio = 0
		default:
			return
		}
		s.AspectAuto = auto
	case "word-break":
		switch lv {
		case "normal", "break-all", "keep-all", "break-word", "manual", "auto-phrase":
			s.WordBreak = lv
		}
	case "overflow-wrap", "word-wrap":
		switch lv {
		case "normal":
			s.OverflowWrap = ""
		case "break-word", "anywhere":
			s.OverflowWrap = lv
		}
	case "line-break":
		switch lv {
		case "auto":
			s.LineBreak = ""
		case "loose", "normal", "strict", "anywhere":
			s.LineBreak = lv
		}
	case "hyphens", "-webkit-hyphens":
		switch lv {
		case "manual":
			s.Hyphens = ""
		case "none", "auto":
			s.Hyphens = lv
		}
	case "hyphenate-limit-chars":
		// auto | <integer>{1,3}: a missing second one is auto, a missing
		// third one the same as the second.
		f := strings.Fields(lv)
		var v [3]int
		ok := len(f) >= 1 && len(f) <= 3
		for i, x := range f {
			if !ok {
				break
			}
			if x == "auto" {
				continue
			}
			n, err := strconv.Atoi(x)
			if err != nil || n < 1 {
				ok = false
			}
			v[i] = n
		}
		if ok {
			if len(f) == 2 {
				v[2] = v[1]
			}
			s.HyphChars = v
		}
	case "hyphenate-limit-lines":
		if lv == "no-limit" {
			s.HyphLines = 0
		} else if n, err := strconv.Atoi(lv); err == nil && n >= 0 {
			s.HyphLines = n + 1
		}
	case "outline", "outline-width", "outline-style", "outline-color":
		// The shorthand sets what it does not name to the initial value.
		w, wset, sty, c, cset, cur := s.OutlineW, s.outlineWSet, s.OutlineStyle, s.OutlineColor, s.outlineColorSet, s.outlineCur
		if prop == "outline" || prop == "outline-color" {
			cur = ""
		}
		if prop == "outline" {
			w, wset, sty, c, cset = 0, false, "none", css.Color{}, false
		}
		var seenW, seenS, seenC bool
		for _, x := range css.Fields(lv) {
			switch {
			case (prop == "outline" || prop == "outline-style") && !seenS && (x == "auto" || isBorderStyle(x) && x != "hidden"):
				sty, seenS = x, true
			case (prop == "outline" || prop == "outline-width") && !seenW && borderWidthKeywords[x] > 0:
				w, wset, seenW = borderWidthKeywords[x]*s.scale, true, true
			case (prop == "outline" || prop == "outline-color") && !seenC && (x == "invert" || x == "auto" && prop == "outline-color"):
				c, cset, seenC = css.Color{}, false, true
			default:
				if l, ok := s.length(x); ok && (prop == "outline" || prop == "outline-width") && !seenW && !l.Auto && l.Pct == 0 && l.Px >= 0 {
					w, wset, seenW = l.Px, true, true
				} else if col, isCur, ok := css.ParseColor(x); ok && (prop == "outline" || prop == "outline-color") && !seenC {
					c, cset, seenC = col, !isCur, true
					if isCur {
						cur = x
					}
				} else {
					return
				}
			}
		}
		if len(css.Fields(lv)) == 0 {
			return
		}
		s.OutlineW, s.outlineWSet, s.OutlineStyle, s.OutlineColor, s.outlineColorSet, s.outlineCur = w, wset, sty, c, cset, cur
	case "outline-offset":
		if lv == "inset" {
			s.OutlineOffset, s.OutlineInset = 0, true
		} else if l, ok := s.length(lv); ok && !l.Auto && l.Pct == 0 {
			s.OutlineOffset, s.OutlineInset = l.Px, false
		}
	}
}

// setDisplay sets display, and reports false when lv is not a value of it.
func (s *Style) setDisplay(lv string) bool {
	f := strings.Fields(lv)
	s.Display, s.RunIn, s.ListItem, s.ListRoot, s.Ruby = "", false, false, false, ""
	switch {
	case len(f) == 2 && (f[0] == "inline" && f[1] == "ruby" || f[0] == "ruby" && f[1] == "inline"):
		s.Display, s.Ruby = "inline", "ruby"
	case len(f) == 2 && (f[0] == "block" && f[1] == "ruby" || f[0] == "ruby" && f[1] == "block"):
		s.Display, s.Ruby = "block", "ruby"
	case len(f) > 1 && slices.Contains(f, "list-item"):
		// list-item with an outer display, block or inline, and an
		// inner one, flow or flow-root, in any order.
		outer, inner, ok := "", "", len(f) <= 3
		for _, k := range f {
			switch {
			case k == "list-item":
			case (k == "block" || k == "inline") && outer == "":
				outer = k
			case (k == "flow" || k == "flow-root") && inner == "":
				inner = k
			default:
				ok = false
			}
		}
		if !ok || strings.Count(lv, "list-item") > 1 {
			return false
		}
		s.ListItem = true
		switch {
		case outer == "inline" && inner == "flow-root":
			s.Display = "inline-block"
		case outer == "inline":
			s.Display = "inline"
		default:
			s.Display, s.ListRoot = "list-item", inner == "flow-root"
		}
	case len(f) == 2 && (f[0] == "inline" && f[1] == "flow" || f[0] == "flow" && f[1] == "inline"):
		s.Display = "inline"
	case len(f) == 2 && f[0] == "inline" && (f[1] == "table" || f[1] == "grid"):
		s.Display = "inline-" + f[1]
	case lv == "run-in" || len(f) == 2 && f[0] == "run-in" && f[1] == "flow" || len(f) == 2 && f[0] == "flow" && f[1] == "run-in":
		s.Display, s.RunIn = "block", true
	case len(f) == 2 && f[0] == "inline" && (f[1] == "flow-root" || f[1] == "block"):
		s.Display = "inline-block"
	case len(f) == 2 && f[0] == "inline" && (f[1] == "flex" || f[1] == "grid"):
		s.Display = "inline-" + f[1]
	case len(f) == 2 && f[0] == "block":
		s.Display = map[string]string{"flex": "flex", "grid": "grid", "flow": "block", "flow-root": "flow-root", "table": "table", "math": "block"}[f[1]]
	case len(f) == 1:
		s.WebkitBox = lv == "-webkit-box" || lv == "-webkit-inline-box"
		switch lv {
		case "block", "inline", "inline-block", "list-item", "none", "table", "inline-table",
			"table-row", "table-cell", "table-row-group", "table-header-group", "table-footer-group",
			"table-caption", "table-column", "table-column-group", "flex", "inline-flex", "contents",
			"flow-root", "grid", "inline-grid":
			s.Display, s.ListItem = lv, lv == "list-item"
		case "-webkit-box", "-ms-flexbox", "-webkit-flex":
			s.Display = "flex"
		case "-webkit-inline-box", "-ms-inline-flexbox", "-webkit-inline-flex":
			s.Display = "inline-flex"
		case "ruby", "ruby-text", "ruby-base", "ruby-text-container", "ruby-base-container":
			s.Display, s.Ruby = "inline", lv
		case "math":
			s.Display = "inline"
		}
	}
	return s.Display != ""
}

func (s *Style) offsetPtr(prop string) *css.Length {
	switch prop {
	case "top":
		return &s.Top
	case "right":
		return &s.Right
	case "bottom":
		return &s.Bottom
	}
	return &s.Left
}

// parseFlexWrap parses nowrap | [ wrap | wrap-reverse ] || balance.
func parseFlexWrap(f []string) (wrap string, balance, ok bool) {
	for _, x := range f {
		switch {
		case x == "balance" && !balance:
			balance = true
		case (x == "wrap" || x == "wrap-reverse") && wrap == "":
			wrap = x
		case x == "nowrap" && len(f) == 1:
			return x, false, true
		default:
			return "", false, false
		}
	}
	if wrap == "" {
		wrap = "wrap"
	}
	return wrap, balance, true
}

// badPadding reports whether a length is not valid for padding: auto, or
// a negative dimension. A math function such as calc() that resolves to a
// negative length is valid; it is clamped to 0 when used.
// validParts tells whether each of the values of a shorthand is one of
// the longhand prop, which is top, margin-top, padding-top or one of
// border-top-width, -style and -color: a shorthand with an invalid part
// is invalid as a whole.
func (s *Style) validParts(prop string, vals []string) bool {
	for _, x := range vals {
		ok := false
		switch prop {
		case "top", "margin-top":
			_, ok = s.length(x)
			ok = ok && x != "none"
		case "padding-top":
			l, lok := s.length(x)
			ok = lok && !badPadding(x, l)
		case "border-top-width":
			if _, kw := borderWidthKeywords[x]; kw {
				ok = true
			} else if l, lok := s.length(x); lok && !l.Auto && l.Pct == 0 && l.Px >= 0 {
				ok = true
			}
		case "border-top-style":
			ok = isBorderStyle(x)
		case "border-top-color":
			_, _, ok = css.ParseColor(x)
		}
		if !ok {
			return false
		}
	}
	return true
}

func badPadding(v string, l css.Length) bool {
	return l.Auto || !strings.Contains(v, "(") && (l.Px < 0 || l.Pct < 0)
}

// negativeLength reports whether a length is negative for sure, which is
// not valid for sizes.
func negativeLength(l css.Length) bool {
	return l.Pct == 0 && l.Px < 0 || l.Pct < 0 && l.Px <= 0
}

// sizeValue parses a sizing keyword, such as min-content, or the
// fit-content() or stretch() function. sized tells that the value is one of
// these, ok that it is valid.
func (s *Style) sizeValue(lv string) (l css.Length, ok, sized bool) {
	if basis, sum, isCS := css.SplitCalcSize(lv); isCS {
		l, ok = s.calcSize(basis, sum)
		return l, ok, true
	}
	if kw := sizeKeyword(lv); kw != css.KwNone {
		// A content size is auto with a marker, Px -1, and Pct 1 for
		// min-content, 2 for max-content.
		l = css.Length{Auto: true, Px: -1, Kw: kw}
		switch kw {
		case css.KwMinContent:
			l.Pct = 1
		case css.KwMaxContent:
			l.Pct = 2
		case css.KwStretch:
			l = css.Length{Auto: true, Kw: kw}
		}
		return l, true, true
	}
	name, args, isFn := css.Func(lv)
	if !isFn || name != "fit-content" && name != "stretch" {
		return l, false, false
	}
	// fit-content(<length-percentage>): auto with the argument.
	// stretch(<length-percentage>): the size of the margin box.
	l, ok = s.length(strings.TrimSpace(args))
	if !ok || l.Auto || l.Pct == 0 && l.Px < 0 || l.Pct < 0 && l.Px <= 0 {
		return l, false, true
	}
	l.Kw = css.KwStretch
	if name == "fit-content" {
		l.Auto, l.Kw = true, css.KwFitContent
	}
	return l, true, true
}

// calcSize parses calc-size(basis, sum). The basis is any, auto, a sizing
// keyword, a length or percentage, or calc-size() again.
func (s *Style) calcSize(basis, sum string) (css.Length, bool) {
	var b css.Length
	switch {
	case basis == "any":
		b = css.Px(0)
	case basis == "auto":
		b = css.Auto
	case sizeKeyword(basis) != css.KwNone:
		b, _, _ = s.sizeValue(basis)
	default:
		var ok bool
		if ib, is, isCS := css.SplitCalcSize(basis); isCS {
			if b, ok = s.calcSize(ib, is); !ok {
				return b, false
			}
			break
		}
		if b, ok = s.length(basis); !ok || b.Auto || negativeLength(b) {
			return b, false
		}
	}
	f, ok := css.CalcSizeSum(sum, s.units(), basis == "any")
	if !ok {
		return b, false
	}
	return css.WithCalcSize(b, f), true
}

// zeroPct keeps a flex basis of 0% a percentage, which a plain 0 is
// not.
func zeroPct(l css.Length, v string) css.Length {
	if l == css.Px(0) && strings.HasSuffix(v, "%") {
		return css.ZeroPct()
	}
	return l
}

func (s *Style) setFlex(lv string) {
	switch lv {
	case "none":
		s.Grow, s.Shrink, s.Basis = 0, 0, css.Auto
		return
	case "auto":
		s.Grow, s.Shrink, s.Basis = 1, 1, css.Auto
		return
	}
	// flex: <grow> <shrink>? || <basis>, where a unitless basis must be
	// 0 and follow both numbers. Anything else is not valid.
	f := css.Fields(lv)
	// An omitted basis is 0%, as browsers have it: in a container of
	// indefinite size that is the content size, not 0.
	grow, shrink, basis := 1.0, 1.0, css.ZeroPct()
	var nums []float64
	numsDone, basisSet := false, false
	for _, x := range f {
		if n, ok := css.Number(x); ok && !numsDone && len(nums) < 2 && n >= 0 {
			nums = append(nums, n)
			continue
		}
		if len(nums) > 0 {
			numsDone = true
		}
		if basisSet {
			return
		}
		basisSet = true
		if x == "content" {
			basis = css.Length{Auto: true, Px: -1}
		} else if l, ok, sized := s.sizeValue(x); sized {
			if !ok {
				return
			}
			basis = l
		} else if n, ok := css.Number(x); ok {
			if n != 0 || len(nums) < 2 {
				return
			}
			basis = css.Px(0)
		} else if l, ok := s.length(x); ok && (!l.Auto && !negativeLength(l) || x == "auto") {
			basis = zeroPct(l, x)
		} else {
			return
		}
	}
	if len(nums) > 0 {
		grow = nums[0]
	}
	if len(nums) > 1 {
		shrink = nums[1]
	}
	s.Grow, s.Shrink, s.Basis = grow, shrink, basis
}

func (s *Style) setFont(v string, parent *Style) {
	lv := strings.ToLower(strings.TrimSpace(v))
	switch lv {
	case "caption", "icon", "menu", "message-box", "small-caption", "status-bar", "-webkit-control":
		s.FontFamily, s.FontSize = []string{"system-ui"}, 13.333*s.scale
		return
	}
	f := css.Fields(v)
	// The style, variant and weight come first, in any order; then the
	// size, an optional line height and the families. Nothing is set
	// unless all of it is valid.
	italic, smallCaps, weight, weightKW := false, false, 400, ""
	stretch, oblique := 0.0, false
	i := 0
	for ; i < len(f) && i < 4; i++ {
		x := strings.ToLower(f[i])
		if p, ok := stretchKeywords[x]; ok && x != "normal" {
			stretch = p
			continue
		}
		switch x {
		case "normal":
			continue
		case "italic", "oblique":
			italic, oblique = true, x == "oblique"
			continue
		case "small-caps":
			smallCaps = true
			continue
		case "bold", "bolder", "lighter":
			weightKW = x
			continue
		}
		if n, err := strconv.Atoi(x); err == nil && n >= 1 && n <= 1000 {
			weight = n
			continue
		}
		break
	}
	if i >= len(f) {
		return
	}
	if !validFontSize(strings.ToLower(f[i])) {
		return
	}
	j := i + 1
	if j < len(f) && f[j] == "/" {
		if j+1 >= len(f) || strings.HasPrefix(f[j+1], "-") {
			return
		}
		j += 2
	}
	if j >= len(f) || !validFamilies(strings.Join(f[j:], " ")) {
		return
	}
	s.Italic, s.FontWeight, s.SmallCaps = italic, weight, smallCaps
	s.fx.stretch, s.fx.oblique, s.fx.angle = stretch, oblique, 0
	// The font shorthand resets the other font properties.
	s.fx.variant, s.fx.features, s.fx.kerning, s.fx.variations, s.fx.noOptical = [7]string{}, "", "", "", false
	if smallCaps {
		s.fx.variant[1] = "small-caps"
	}
	if oblique {
		s.fx.angle = 14
	}
	if weightKW != "" {
		s.set("font-weight", weightKW, parent, "")
	}
	s.LineHeight, s.lineFactor, s.lineZero = 0, 0, false
	s.set("font-size", f[i], parent, "")
	i++
	if i < len(f) && f[i] == "/" && i+1 < len(f) {
		s.set("line-height", f[i+1], parent, "")
		i += 2
	}
	if i < len(f) {
		s.set("font-family", strings.Join(f[i:], " "), parent, "")
	}
}

// parseContent parses the value of content; false if it is not valid.
func parseContent(v string) ([]string, bool) {
	v = strings.TrimSpace(v)
	switch strings.ToLower(v) {
	case "none", "normal":
		return nil, true
	}
	out := []string{}
	for _, x := range css.Fields(v) {
		lx := strings.ToLower(x)
		switch {
		case len(x) > 0 && (x[0] == '"' || x[0] == '\''):
			out = append(out, css.Unquote(x))
		case lx == "open-quote" || lx == "close-quote" || lx == "no-open-quote" || lx == "no-close-quote":
			out = append(out, "\x00quote:"+lx)
		case strings.HasPrefix(lx, "counter(") || strings.HasPrefix(lx, "counters("):
			name, args, _ := css.Func(x)
			var parts []string
			for _, g := range css.Groups(css.Fields(args)) {
				parts = append(parts, strings.Join(g, " "))
			}
			many := strings.EqualFold(name, "counters")
			if len(parts) == 0 || many && (len(parts) < 2 || len(parts) > 3) || !many && len(parts) > 2 || !isIdent(parts[0]) || !counterName(parts[0]) {
				return nil, false
			}
			if n := len(parts); n > 1 && !many || n > 2 {
				// none is no counter style (CSS Lists 3), as it was in
				// CSS 2.
				if _, sym := symbolsStyle(parts[n-1]); !isIdent(parts[n-1]) && !sym || strings.EqualFold(parts[n-1], "none") {
					return nil, false
				}
			}
			style := "decimal"
			sep := ""
			if many {
				sep = css.Unquote(parts[1])
				parts = append(parts[:1], parts[2:]...)
			}
			if len(parts) > 1 {
				style = counterStyleName(parts[1])
			}
			kind := "counter"
			if many {
				kind = "counters"
			}
			out = append(out, "\x00"+kind+":"+parts[0]+"\x00"+sep+"\x00"+style)
		case strings.HasPrefix(lx, "attr("):
			_, a, _ := css.Func(x) // the name is case sensitive in XML
			out = append(out, "\x00attr:"+strings.TrimSpace(a))
		case strings.HasPrefix(lx, "url("):
			out = append(out, "\x00url:"+css.URL(x))
		case strings.HasPrefix(lx, "filter("):
			// The filters of a filter() of a URL follow it, after its
			// resolution; one of another image is not drawn.
			_, args, _ := css.Func(x)
			parts := css.SplitTop(args, ',')
			if len(parts) != 2 {
				return nil, false
			}
			if u := css.URL(strings.TrimSpace(parts[0])); u != "" {
				out = append(out, "\x00url:"+u+"\x001\x00"+strings.TrimSpace(parts[1]))
			}
		case strings.HasPrefix(lx, "image-set(") || strings.HasPrefix(lx, "-webkit-image-set("):
			_, args, _ := css.Func(x)
			img, ok := (&Style{}).parseImageSet(args, "")
			if !ok {
				return nil, false
			}
			if img.Gradient != nil {
				out = append(out, "\x00img:"+x)
			} else if img.URL != "" {
				// The resolution follows the URL.
				c := "\x00url:" + img.URL
				if img.Res > 0 {
					c += "\x00" + strconv.FormatFloat(img.Res, 'g', -1, 64)
				}
				out = append(out, c)
			}
		case lx == "/":
			return out, true // alt text follows
		case strings.HasSuffix(strings.SplitN(lx, "(", 2)[0], "gradient"):
			// A gradient: an image of the default object size.
			if _, ok := (&Style{}).parseBgImage(x, ""); !ok {
				return nil, false
			}
			out = append(out, "\x00img:"+x)
		case strings.Contains(lx, "image-set(") || strings.HasPrefix(lx, "image(") ||
			strings.HasPrefix(lx, "cross-fade(") || strings.HasPrefix(lx, "element(") || strings.HasPrefix(lx, "leader(") ||
			strings.HasPrefix(lx, "target-") || strings.HasPrefix(lx, "string(") || strings.HasPrefix(lx, "content("):
			// Images and the functions of paged media, which are not
			// drawn.
		default:
			return nil, false // no such keyword
		}
	}
	return out, true
}

// counterName tells that an identifier can name a counter: not none or
// a CSS-wide keyword.
func counterName(s string) bool {
	switch strings.ToLower(s) {
	case "none", "inherit", "initial", "unset", "default", "revert", "revert-layer":
		return false
	}
	return true
}

// CounterOp is a counter that counter-reset or counter-set sets or
// counter-increment adds to, with the value. A reversed counter-reset
// without a value has HasN false: its value comes from the increments in
// its scope.
type CounterOp struct {
	Name     string
	N        int
	HasN     bool
	Reversed bool
}

// parseCounterOps parses the value of counter-reset, counter-set or
// counter-increment: none, or names each with an optional integer, and
// for counter-reset reversed(name).
func parseCounterOps(v string, prop string) ([]CounterOp, bool) {
	increment := prop == "counter-increment"
	f := css.Fields(strings.TrimSpace(v))
	if len(f) == 1 && strings.EqualFold(f[0], "none") {
		return nil, true
	}
	var ops []CounterOp
	for i := 0; i < len(f); i++ {
		name := f[i]
		reversed := false
		if fn, arg, ok := css.Func(name); ok && prop == "counter-reset" && strings.EqualFold(fn, "reversed") {
			name, reversed = strings.TrimSpace(arg), true
		}
		if !isIdent(name) {
			return nil, false
		}
		if !counterName(name) {
			return nil, false
		}
		op := CounterOp{Name: name, Reversed: reversed, HasN: !reversed}
		if increment {
			op.N = 1
		}
		if i+1 < len(f) {
			if n, ok := css.Integer(f[i+1]); ok {
				op.N, op.HasN = n, true
				i++
			}
		}
		ops = append(ops, op)
	}
	return ops, len(ops) > 0
}

// isIdent reports whether s is a CSS identifier.
func isIdent(s string) bool {
	if s == "" || s == "-" {
		return false
	}
	for i, r := range s {
		switch {
		case r == '-' || r == '_' || r >= 0x80 || r == '\\':
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
			if i == 0 || i == 1 && s[0] == '-' {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// copyProp copies one property (and the longhands of a shorthand) from p.
func (s *Style) copyProp(prop string, p *Style) {
	if gridProps[prop] {
		s.copyGrid(prop, p)
		return
	}
	if gapProps[prop] {
		s.copyGap(prop, p)
		return
	}
	if strings.HasPrefix(prop, "animation") {
		s.copyAnimation(prop, p)
		return
	}
	if svgInheritedProps[prop] {
		m := maps.Clone(s.svg)
		delete(m, prop)
		if v, ok := p.svg[prop]; ok {
			if m == nil {
				m = map[string]string{}
			}
			m[prop] = v
		}
		s.svg = m
		return
	}
	switch prop {
	case "zoom":
		s.Zoom = p.Zoom
	case "display":
		s.Display, s.RunIn, s.ListItem, s.ListRoot, s.Ruby = p.Display, p.RunIn, p.ListItem, p.ListRoot, p.Ruby
	case "ruby-position":
		s.RubyPos = p.RubyPos
	case "ruby-align":
		s.RubyAlign = p.RubyAlign
	case "ruby-overhang":
		s.RubyOverhang = p.RubyOverhang
	case "text-emphasis", "-webkit-text-emphasis":
		s.EmphStyle, s.EmphColor, s.emphColorSet = p.EmphStyle, p.EmphColor, p.emphColorSet
	case "text-emphasis-style", "-webkit-text-emphasis-style":
		s.EmphStyle = p.EmphStyle
	case "text-emphasis-color", "-webkit-text-emphasis-color":
		s.EmphColor, s.emphColorSet = p.EmphColor, p.emphColorSet
	case "accent-color":
		s.Accent, s.accentSet, s.accentCur = p.Accent, p.accentSet, p.accentCur
	case "text-emphasis-position", "-webkit-text-emphasis-position":
		s.EmphUnder, s.EmphLeft, s.EmphAuto = p.EmphUnder, p.EmphLeft, p.EmphAuto

	case "position":
		s.Position, s.Sticky = p.Position, p.Sticky
	case "float":
		s.Float = p.Float
	case "clear":
		s.Clear = p.Clear
	case "top":
		s.Top = p.Top
	case "right":
		s.Right = p.Right
	case "bottom":
		s.Bottom = p.Bottom
	case "left":
		s.Left = p.Left
	case "width":
		s.Width = p.Width
	case "height":
		s.Height = p.Height
	case "min-width":
		s.MinWidth = p.MinWidth
	case "min-height":
		s.MinHeight = p.MinHeight
	case "max-width":
		s.MaxWidth = p.MaxWidth
	case "max-height":
		s.MaxHeight = p.MaxHeight
	case "margin":
		s.Margin = p.Margin
	case "padding":
		s.Padding = p.Padding
	case "scroll-behavior":
		s.ScrollSmooth = p.ScrollSmooth
	case "scroll-margin":
		s.ScrollMargin = p.ScrollMargin
	case "scroll-padding":
		s.ScrollPadding = p.ScrollPadding
	case "scroll-margin-top", "scroll-margin-right", "scroll-margin-bottom", "scroll-margin-left":
		i := sideIndex(strings.TrimPrefix(prop, "scroll-margin-"))
		s.ScrollMargin[i] = p.ScrollMargin[i]
	case "scroll-padding-top", "scroll-padding-right", "scroll-padding-bottom", "scroll-padding-left":
		i := sideIndex(strings.TrimPrefix(prop, "scroll-padding-"))
		s.ScrollPadding[i] = p.ScrollPadding[i]
	case "margin-top", "margin-right", "margin-bottom", "margin-left":
		i := sideIndex(strings.TrimPrefix(prop, "margin-"))
		s.Margin[i] = p.Margin[i]
	case "padding-top", "padding-right", "padding-bottom", "padding-left":
		i := sideIndex(strings.TrimPrefix(prop, "padding-"))
		s.Padding[i] = p.Padding[i]
	case "border":
		s.BorderWidth, s.BorderStyle, s.BorderColor, s.borderCur = p.computedBorderW, p.BorderStyle, p.BorderColor, p.borderCur
		s.borderWidthSet = [4]bool{true, true, true, true}
	case "border-width":
		// The computed value, also without a border style.
		s.BorderWidth, s.borderWidthSet = p.computedBorderW, [4]bool{true, true, true, true}
	case "border-style":
		s.BorderStyle = p.BorderStyle
	case "border-color":
		s.BorderColor, s.borderCur = p.BorderColor, p.borderCur
	case "border-top", "border-right", "border-bottom", "border-left":
		i := sideIndex(strings.TrimPrefix(prop, "border-"))
		s.BorderWidth[i], s.BorderStyle[i], s.BorderColor[i], s.borderCur[i] = p.computedBorderW[i], p.BorderStyle[i], p.BorderColor[i], p.borderCur[i]
		s.borderWidthSet[i] = true
	case "border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
		i := sideIndex(strings.Split(prop, "-")[1])
		s.BorderColor[i], s.borderCur[i] = p.BorderColor[i], p.borderCur[i]
	case "border-top-width", "border-right-width", "border-bottom-width", "border-left-width":
		i := sideIndex(strings.Split(prop, "-")[1])
		s.BorderWidth[i], s.borderWidthSet[i] = p.computedBorderW[i], true
	case "border-top-style", "border-right-style", "border-bottom-style", "border-left-style":
		i := sideIndex(strings.Split(prop, "-")[1])
		s.BorderStyle[i] = p.BorderStyle[i]
	case "color":
		s.Color = p.Color
	case "-webkit-text-fill-color":
		s.fill = p.fill
	case "-webkit-text-stroke":
		s.stroke, s.StrokeW = p.stroke, p.StrokeW
	case "-webkit-text-stroke-width":
		s.StrokeW = p.StrokeW
	case "-webkit-text-stroke-color":
		s.stroke = p.stroke
	case "background-color":
		s.BgColor, s.bgCur = p.BgColor, p.bgCur
	case "background":
		blend := s.Bg.Blend
		s.BgColor, s.Bg, s.bgCur = p.BgColor, p.Bg, p.bgCur
		s.Bg.Blend = blend
	case "border-radius":
		s.Radius = p.Radius
	case "border-top-left-radius", "border-top-right-radius", "border-bottom-right-radius", "border-bottom-left-radius":
		i := radiusCorner[prop]
		s.Radius[i] = p.Radius[i]
	case "box-shadow", "-webkit-box-shadow":
		s.Shadows = p.Shadows
	case "box-decoration-break", "-webkit-box-decoration-break":
		s.DecoClone = p.DecoClone
	case "border-image", "border-image-source", "border-image-slice", "border-image-width", "border-image-outset", "border-image-repeat":
		s.copyBorderImage(prop, p)
	case "image-rendering":
		s.Pixelated = p.Pixelated
	case "link-parameters":
		s.LinkParams = p.LinkParams
	case "image-orientation":
		s.NoOrient = p.NoOrient
	case "transform", "-webkit-transform":
		s.Translate, s.Transforms[0] = p.Translate, absLengths(p, p.Transforms[0])
	case "translate", "rotate", "scale":
		i := map[string]int{"translate": 1, "rotate": 2, "scale": 3}[prop]
		s.Transforms[i] = absLengths(p, p.Transforms[i])
	case "transform-origin", "-webkit-transform-origin":
		s.TransformOrigin = absLengths(p, p.TransformOrigin)
	case "transform-box":
		s.TransformBox = p.TransformBox
	case "perspective", "-webkit-perspective":
		s.Perspective = absLengths(p, p.Perspective)
	case "perspective-origin", "-webkit-perspective-origin":
		s.PerspectiveOrigin = absLengths(p, p.PerspectiveOrigin)
	case "transform-style", "-webkit-transform-style":
		s.Preserve3D = p.Preserve3D
	case "backface-visibility", "-webkit-backface-visibility":
		s.BackHidden, s.backPlane = p.BackHidden, p.BackHidden && p.Preserve3D
	case "filter":
		s.Filtered, s.Filters = p.Filtered, p.Filters
	case "backdrop-filter", "-webkit-backdrop-filter":
		s.Backdropped, s.Backdrop = p.Backdropped, p.Backdrop
	case "background-image":
		s.Bg.Images = p.Bg.Images
	case "font":
		s.FontFamily, s.FontSize, s.FontWeight, s.Italic, s.LineHeight, s.lineFactor = p.FontFamily, p.FontSize, p.FontWeight, p.Italic, p.LineHeight, p.lineFactor
		s.SmallCaps = p.SmallCaps
		s.sizeKW, s.monoScaled = p.sizeKW, p.monoScaled
		s.lineZero = p.lineZero
		lang := s.fx.lang
		s.fx = p.fx
		s.fx.lang = lang
	case "font-family":
		s.FontFamily = p.FontFamily
	case "font-size":
		s.FontSize = p.FontSize
		s.sizeKW, s.monoScaled = p.sizeKW, p.monoScaled
	case "font-weight":
		s.FontWeight = p.FontWeight
	case "math-style":
		s.fx.mathCompact = p.fx.mathCompact
	case "math-depth":
		s.fx.mathDepth = p.fx.mathDepth
	case "font-style":
		s.Italic = p.Italic
		s.copyFontExtra(prop, p)
	case "font-stretch", "font-width", "font-synthesis", "font-synthesis-weight", "font-synthesis-style", "font-synthesis-small-caps", "font-synthesis-position":
		s.copyFontExtra(prop, p)
	case "font-variant", "font-variant-caps":
		s.SmallCaps = p.SmallCaps
		s.copyFontExtra(prop, p)
	case "font-feature-settings", "font-kerning", "font-variation-settings", "font-optical-sizing", "font-variant-ligatures",
		"font-variant-numeric", "font-variant-east-asian", "font-variant-alternates", "font-variant-position", "font-variant-emoji",
		"font-language-override", "font-size-adjust", "font-palette":
		s.copyFontExtra(prop, p)
	case "line-height":
		s.LineHeight, s.lineFactor, s.lineZero = p.LineHeight, p.lineFactor, p.lineZero
	case "text-align":
		s.TextAlign, s.TextAlignLast, s.AlignBlocks = p.TextAlign, p.TextAlignLast, p.AlignBlocks
	case "text-align-all":
		s.TextAlign = p.TextAlign
	case "text-align-last":
		s.TextAlignLast = p.TextAlignLast
	case "empty-cells":
		s.HideEmpty = p.HideEmpty
	case "outline":
		s.OutlineW, s.outlineWSet, s.OutlineStyle, s.OutlineColor, s.outlineColorSet = p.OutlineW, true, p.OutlineStyle, p.OutlineColor, p.outlineColorSet
		s.outlineCur = p.outlineCur
	case "outline-width":
		s.OutlineW, s.outlineWSet = p.OutlineW, true
	case "outline-style":
		s.OutlineStyle = p.OutlineStyle
	case "outline-color":
		s.OutlineColor, s.outlineColorSet, s.outlineCur = p.OutlineColor, p.outlineColorSet, p.outlineCur
	case "outline-offset":
		s.OutlineOffset, s.OutlineInset = p.OutlineOffset, p.OutlineInset
	case "text-decoration", "-webkit-text-decoration":
		s.Deco, s.DecoStyle, s.DecoColor, s.decoColorCur, s.DecoThick, s.decoThickFont = p.Deco, p.DecoStyle, p.DecoColor, p.decoColorCur, p.DecoThick, p.decoThickFont
	case "text-decoration-line", "-webkit-text-decoration-line":
		s.Deco = p.Deco
	case "text-decoration-style", "-webkit-text-decoration-style":
		s.DecoStyle = p.DecoStyle
	case "text-decoration-color", "-webkit-text-decoration-color":
		s.DecoColor, s.decoColorCur = p.DecoColor, p.decoColorCur
	case "text-decoration-thickness":
		s.DecoThick, s.decoThickFont = p.DecoThick, p.decoThickFont
	case "text-shadow":
		s.TextShadow = p.TextShadow
	case "text-decoration-inset":
		s.DecoInset = p.DecoInset
	case "text-decoration-skip-spaces":
		s.SkipSpaces = p.SkipSpaces
	case "text-decoration-skip-ink":
		s.SkipInk = p.SkipInk
	case "text-underline-offset":
		s.UnderOffset = p.UnderOffset
	case "text-underline-position":
		s.UnderPos, s.underSide = p.UnderPos, p.underSide
	case "text-transform":
		s.TextTransform = p.TextTransform
	case "white-space":
		s.WSCollapse, s.NoWrap, s.WSTrim = p.WSCollapse, p.NoWrap, p.WSTrim
	case "white-space-trim":
		s.WSTrim = p.WSTrim
	case "word-space-transform":
		s.WordSpaceTransform, s.phraseSpaces = p.WordSpaceTransform, p.phraseSpaces
	case "hanging-punctuation":
		s.HangPunct = p.HangPunct
	case "text-autospace":
		s.NoAutospace = p.NoAutospace
	case "text-spacing-trim":
		s.SpacingTrim = p.SpacingTrim
	case "text-box-trim":
		s.TextBoxTrim = p.TextBoxTrim
	case "text-box-edge":
		s.TextBoxEdge = p.TextBoxEdge
	case "text-box":
		s.TextBoxTrim, s.TextBoxEdge = p.TextBoxTrim, p.TextBoxEdge
	case "initial-letter":
		s.InitialLetter = p.InitialLetter
	case "text-spacing":
		s.SpacingTrim, s.NoAutospace = p.SpacingTrim, p.NoAutospace
	case "text-autospace-size":
		s.AutospaceSize = p.AutospaceSize
	case "writing-mode":
		s.Upright = s.Upright&^uprightVertical | p.Upright&uprightVertical
		s.WritingMode = p.WritingMode
	case "text-orientation":
		const bits = uprightOrient | uprightSideways
		s.Upright = s.Upright&^bits | p.Upright&bits
	case "text-combine-upright":
		s.Upright = s.Upright&^uprightCombine | p.Upright&uprightCombine
		s.combineDigits = p.combineDigits
	case "text-justify":
		s.TextJustify = p.TextJustify
	case "white-space-collapse":
		s.WSCollapse = p.WSCollapse
	case "text-wrap":
		s.NoWrap, s.WrapStyle = p.NoWrap, p.WrapStyle
	case "text-wrap-mode":
		s.NoWrap = p.NoWrap
	case "text-wrap-style":
		s.WrapStyle = p.WrapStyle
	case "tab-size", "-moz-tab-size":
		s.TabSize, s.TabPx = p.TabSize, p.TabPx
	case "wrap-inside":
		s.WrapAvoid = p.WrapAvoid
	case "hyphenate-character", "-webkit-hyphenate-character":
		s.HyphenChar, s.hyphenCharSet = p.HyphenChar, p.hyphenCharSet
	case "word-break":
		s.WordBreak = p.WordBreak
	case "overflow-wrap", "word-wrap":
		s.OverflowWrap = p.OverflowWrap
	case "line-break":
		s.LineBreak = p.LineBreak
	case "hyphens", "-webkit-hyphens":
		s.Hyphens = p.Hyphens
	case "hyphenate-limit-chars":
		s.HyphChars = p.HyphChars
	case "hyphenate-limit-lines":
		s.HyphLines = p.HyphLines
	case "vertical-align", "alignment-baseline", "baseline-shift":
		s.VAlign, s.VAlignLen, s.alignBase, s.baseShift, s.shiftLen = p.VAlign, p.VAlignLen, p.alignBase, p.baseShift, p.shiftLen
	case "text-indent":
		s.TextIndent, s.IndentHanging, s.IndentEach = p.TextIndent, p.IndentHanging, p.IndentEach
	case "visibility":
		s.Visibility = p.Visibility
	case "pointer-events":
		s.PointerEvents = p.PointerEvents
	case "overflow", "overflow-x", "overflow-y", "overflow-clip-margin":
		s.Overflow, s.OvClip = p.Overflow, p.OvClip
	case "scroll-marker-group":
		s.ScrollMarkerGroup = p.ScrollMarkerGroup
	case "scroll-target-group":
		s.ScrollTargetGroup = p.ScrollTargetGroup
	case "content-visibility":
		s.cvAuto, s.cvHidden = p.cvAuto, p.cvHidden
	case "z-index":
		s.ZIndex, s.ZAuto = p.ZIndex, p.ZAuto
	case "list-style", "list-style-type":
		s.ListType = p.ListType
		if prop == "list-style" {
			s.ListPos, s.ListImage, s.ListGradient, s.ListRes = p.ListPos, p.ListImage, p.ListGradient, p.ListRes
		}
	case "list-style-position":
		s.ListPos = p.ListPos
	case "list-style-image":
		s.ListImage, s.ListGradient, s.ListRes = p.ListImage, p.ListGradient, p.ListRes
	case "appearance", "-webkit-appearance", "-moz-appearance":
		s.AppearanceNone, s.AppearanceBase = p.AppearanceNone, p.AppearanceBase
	case "box-sizing":
		s.BoxSizing = p.BoxSizing
	case "content":
		s.Content, s.ContentNone = p.Content, p.ContentNone
	case "quotes":
		s.Quotes, s.quotesLang = p.Quotes, p.quotesLang
	case "direction":
		s.Direction = p.Direction
	case "color-scheme":
		s.dark, s.ColorScheme = p.dark, p.ColorScheme
	case "unicode-bidi":
		s.UnicodeBidi = p.UnicodeBidi
	case "table-layout":
		s.TableLayout = p.TableLayout
	case "caption-side":
		s.CaptionBottom = p.CaptionBottom
	case "clip":
		s.ClipRect = p.ClipRect
	case "clip-path", "-webkit-clip-path":
		s.ClipPath = p.ClipPath
	case "border-shape":
		s.BorderShape = p.BorderShape
	case "offset-path", "offset-distance", "offset-position", "offset-anchor", "offset-rotate", "offset":
		s.copyOffset(prop, p)
	case "shape-outside":
		s.ShapeOutside = p.ShapeOutside
	case "shape-margin":
		s.ShapeMargin = p.ShapeMargin
	case "shape-image-threshold":
		s.ShapeThreshold = p.ShapeThreshold
	case "mask", "-webkit-mask":
		s.Masks, s.Mask = p.Masks, p.Mask
	case "mask-image", "-webkit-mask-image":
		s.Masks.Images, s.Mask = p.Masks.Images, p.Mask
	case "mask-repeat", "-webkit-mask-repeat":
		s.Masks.Repeat = p.Masks.Repeat
	case "mask-position", "-webkit-mask-position":
		s.Masks.PosX, s.Masks.PosY = p.Masks.PosX, p.Masks.PosY
	case "mask-position-x", "-webkit-mask-position-x":
		s.Masks.PosX = p.Masks.PosX
	case "mask-position-y", "-webkit-mask-position-y":
		s.Masks.PosY = p.Masks.PosY
	case "mask-size", "-webkit-mask-size":
		s.Masks.Size = p.Masks.Size
	case "mask-origin", "-webkit-mask-origin":
		s.Masks.Origin = p.Masks.Origin
	case "mask-clip", "-webkit-mask-clip":
		s.Masks.Clip = p.Masks.Clip
	case "mask-mode":
		s.Masks.Mode = p.Masks.Mode
	case "mask-composite", "-webkit-mask-composite":
		s.Masks.Composite = p.Masks.Composite
	case "background-position":
		s.Bg.PosX, s.Bg.PosY = p.Bg.PosX, p.Bg.PosY
	case "background-position-x":
		s.Bg.PosX = p.Bg.PosX
	case "background-position-y":
		s.Bg.PosY = p.Bg.PosY
	case "background-repeat":
		s.Bg.Repeat = p.Bg.Repeat
	case "background-size", "-webkit-background-size":
		s.Bg.Size = p.Bg.Size
	case "background-attachment":
		s.Bg.Attach = p.Bg.Attach
	case "background-origin", "-webkit-background-origin":
		s.Bg.Origin = p.Bg.Origin
	case "background-clip", "-webkit-background-clip":
		s.Bg.Clip = p.Bg.Clip
	case "background-blend-mode":
		s.Bg.Blend = p.Bg.Blend
	case "counter-reset":
		s.CounterReset = p.CounterReset
	case "counter-increment":
		s.CounterIncrement = p.CounterIncrement
	case "counter-set":
		s.CounterSet = p.CounterSet
	case "flex":
		s.Grow, s.Shrink, s.Basis = p.Grow, p.Shrink, p.Basis
	case "flex-grow":
		s.Grow = p.Grow
	case "flex-shrink":
		s.Shrink = p.Shrink
	case "flex-basis":
		s.Basis = p.Basis
	case "flex-direction":
		s.FlexDir = p.FlexDir
	case "flex-wrap":
		s.FlexWrap, s.FlexBalance = p.FlexWrap, p.FlexBalance
	case "flex-line-count":
		s.FlexLineCount = p.FlexLineCount
	case "order":
		s.Order = p.Order
	case "align-self":
		s.AlignSelf = p.AlignSelf
	case "align-items":
		s.AlignItems = p.AlignItems
	case "align-content":
		s.AlignContent = p.AlignContent
	case "justify-content":
		s.Justify = p.Justify
	case "letter-spacing":
		s.lsAbs, s.lsPct = p.lsAbs, p.lsPct
		s.LetterSpacing = p.LetterSpacing
		if s.lsPct != 0 {
			s.LetterSpacing = s.lsAbs + s.lsPct*s.FontSize
		}
	case "word-spacing":
		s.wsAbs, s.wsPct = p.wsAbs, p.wsPct
		s.WordSpacing = p.WordSpacing
		if s.wsPct != 0 {
			s.WordSpacing = s.wsAbs + s.wsPct*s.FontSize
		}
	case "text-fit":
		s.TextFit = p.TextFit
	case "border-collapse":
		s.BorderCollapse = p.BorderCollapse
	case "border-spacing":
		s.BorderSpacing, s.BorderSpacingV = p.BorderSpacing, p.BorderSpacingV
	case "opacity":
		s.Opacity = p.Opacity
	case "mix-blend-mode":
		s.Blend = p.Blend
	case "isolation":
		s.Isolated = p.Isolated
	case "scrollbar-width":
		s.NoScrollbar = p.NoScrollbar
	case "line-clamp", "-webkit-line-clamp", "max-lines", "block-ellipsis", "continue":
		s.copyClamp(prop, p)
	case "gap", "grid-gap":
		s.RowGap, s.ColGap, s.colGapSet, s.rowGapSet = p.RowGap, p.ColGap, p.colGapSet, p.rowGapSet
	case "row-gap", "grid-row-gap":
		s.RowGap, s.rowGapSet = p.RowGap, p.rowGapSet
	case "column-gap", "grid-column-gap":
		s.ColGap, s.colGapSet = p.ColGap, p.colGapSet
	case "columns", "column-count", "column-width", "column-height", "column-wrap", "column-fill", "column-span", "orphans", "widows",
		"break-before", "break-after", "break-inside", "page-break-before", "page-break-after", "page-break-inside",
		"-webkit-column-break-before", "-webkit-column-break-after", "-webkit-column-break-inside":
		s.copyColumns(prop, p)
	case "text-overflow":
		s.TextOverflow = p.TextOverflow
	case "cursor":
		s.Cursor = p.Cursor
	default:
		s.copyCorner(prop, p)
	}
}

var inheritedProps = map[string]bool{
	"color": true, "-webkit-text-fill-color": true, "-webkit-text-stroke": true, "-webkit-text-stroke-width": true, "-webkit-text-stroke-color": true, "font": true, "font-family": true, "font-size": true, "font-weight": true,
	"font-style": true, "font-variant": true, "line-height": true, "text-align": true, "text-align-all": true, "text-align-last": true, "empty-cells": true,
	"text-transform": true, "white-space": true, "text-indent": true, "letter-spacing": true,
	"word-spacing": true, "ruby-position": true, "ruby-align": true, "ruby-overhang": true, "text-emphasis-style": true, "-webkit-text-emphasis-style": true,
	"text-emphasis-color": true, "-webkit-text-emphasis-color": true, "accent-color": true, "text-emphasis-position": true, "-webkit-text-emphasis-position": true,
	"text-emphasis": true, "-webkit-text-emphasis": true, "list-style": true, "list-style-type": true, "list-style-position": true,
	"list-style-image": true, "visibility": true, "pointer-events": true, "border-collapse": true, "border-spacing": true,
	"cursor": true, "quotes": true, "direction": true, "color-scheme": true, "word-break": true, "overflow-wrap": true,
	"word-wrap": true, "white-space-collapse": true, "text-wrap": true, "text-wrap-mode": true,
	"text-wrap-style": true, "word-space-transform": true, "hanging-punctuation": true, "text-autospace": true, "text-spacing-trim": true, "text-spacing": true, "text-box-edge": true, "text-autospace-size": true, "math-style": true, "math-depth": true, "writing-mode": true, "text-orientation": true, "text-combine-upright": true, "text-justify": true, "tab-size": true, "-moz-tab-size": true, "line-break": true, "hyphens": true,
	"-webkit-hyphens": true, "text-underline-offset": true, "text-decoration-skip-spaces": true, "text-decoration-skip-ink": true, "text-underline-position": true, "text-shadow": true,
	"hyphenate-character": true, "text-fit": true, "hyphenate-limit-chars": true, "hyphenate-limit-lines": true, "-webkit-hyphenate-character": true, "block-ellipsis": true, "orphans": true, "widows": true, "image-rendering": true, "image-orientation": true,
}

// initialStyle returns a style with initial values, for "initial".
func initialStyle(parent *Style) *Style {
	r := rootStyle(parent.vw, parent.vh, parent.scale)
	r.fonts = parent.fonts
	r.rootSize, r.rootLH, r.rootFont = parent.rootSize, parent.rootLH, parent.rootFont
	r.Vars = parent.Vars
	r.cqW, r.cqH, r.cqKids = parent.cqKids[0], parent.cqKids[1], parent.cqKids
	r.FontSize = 16 * parent.scale
	// The widths of borders and outlines are medium.
	m := 3 * parent.scale
	r.BorderWidth = [4]float64{m, m, m, m}
	r.computedBorderW, r.OutlineW = r.BorderWidth, m
	return r
}

// monoSize makes monospace text 13/16 the size, as browsers do, but only
// while the size comes from the keywords, not from a length.
func (s *Style) monoSize() {
	if want := s.sizeKW && len(s.FontFamily) == 1 && s.FontFamily[0] == "monospace"; want != s.monoScaled {
		if want {
			s.FontSize *= 13.0 / 16
		} else {
			s.FontSize *= 16.0 / 13
		}
		s.monoScaled = want
	}
}

// finish resolves what depends on other properties: currentColor of
// borders, used values of floats and positioned boxes, and decorations.
// blockifyLegend blockifies the display of the rendered legend of a
// fieldset, which is a block-level box whatever its display: a block,
// unless it is a list item, table, flex or grid container.
func (s *Style) blockifyLegend() {
	// A ruby too is a plain block, whose annotations are blocks.
	s.rubyGone, s.Ruby = s.Ruby == "ruby", ""
	switch s.Display {
	case "inline", "inline-block", "table-row", "table-cell", "table-row-group", "table-header-group",
		"table-footer-group", "table-caption", "table-column", "table-column-group":
		if s.ListItem {
			s.Display = "list-item"
		} else {
			s.Display = "block"
		}
	case "inline-flex":
		s.Display = "flex"
	case "inline-table":
		s.Display = "table"
	case "inline-grid":
		s.Display = "grid"
	}
}

// blockifyRoot blockifies the display of the root element, whose box is
// always a block box: display: contents computes to block on it, so that
// its background, borders and the like are rendered.
func (s *Style) blockifyRoot() {
	if s.Display == "contents" {
		s.Display = "block"
		return
	}
	s.blockifyLegend()
}

// blockify blockifies the display of a box out of the flow, floated, or
// in a flex or grid container, whose display is pd.
func (s *Style) blockify(pd string) {
	if !s.outOfFlow() && !s.floats() && pd != "flex" && pd != "inline-flex" && pd != "grid" && pd != "inline-grid" {
		return
	}
	switch s.Display {
	case "inline", "inline-block", "table-row", "table-cell", "table-row-group", "table-header-group",
		"table-footer-group", "table-caption", "table-column", "table-column-group":
		if s.Display == "inline" || s.Display == "inline-block" || s.Display == "table-cell" || s.Display == "table-caption" || s.outOfFlow() || s.floats() {
			if s.ListItem {
				s.Display, s.ListRoot = "list-item", s.Display == "inline-block"
			} else {
				s.Display = "block"
			}
		}
	case "inline-flex":
		s.Display = "flex"
	case "inline-table":
		s.Display = "table"
	case "inline-grid":
		s.Display = "grid"
	}
}

// inlinify makes the display of a box in a ruby container inline-level
// (css-ruby-1 2.2, css-display-3 2.7): a block container stays one, as an
// inline-block, other blocks become their inline counterparts.
func (s *Style) inlinify() {
	switch s.Display {
	case "block":
		if s.Ruby == "ruby" {
			s.Display = "inline"
		} else {
			s.Display = "inline-block"
		}
	case "list-item":
		s.Display = "inline-block"
	case "flow-root":
		s.Display = "inline-block"
	case "table":
		s.Display = "inline-table"
	case "flex":
		s.Display = "inline-flex"
	case "grid":
		s.Display = "inline-grid"
	}
}

// accentColor returns the colour of accent-color, or def when it is
// auto.
func (s *Style) accentColor(def css.Color) css.Color {
	switch {
	case !s.accentSet:
		return def
	case s.accentCur != "":
		c, _ := css.ParseColorWith(s.accentCur, s.Color)
		return c
	}
	return s.Accent
}

// outlineColor returns the used colour of the outline: outline-color,
// where auto with outline-style: auto is accent-color unless that is
// auto, and else currentColor.
func (s *Style) outlineColor() css.Color {
	if s.OutlineStyle == "auto" && !s.outlineColorSet && s.outlineCur == "" {
		return s.accentColor(s.OutlineColor)
	}
	return s.OutlineColor
}

// recolor resolves the colours that depend on currentColor with the
// colour of s.
func (s *Style) recolor() {
	if !s.outlineColorSet {
		s.OutlineColor = s.Color // currentColor, which browsers use for invert
		if s.outlineCur != "" {
			s.OutlineColor, _ = css.ParseColorWith(s.outlineCur, s.Color)
		}
	}
	if s.bgCur != "" {
		s.BgColor, _ = css.ParseColorWith(s.bgCur, s.Color)
	}
	for i := range 4 {
		if s.borderCur[i] != "" {
			s.BorderColor[i], _ = css.ParseColorWith(s.borderCur[i], s.Color)
		}
	}
}

func (s *Style) finish(parent *Style) {
	if s.cvAuto {
		// It contains layout and paint; the size containment of content
		// off screen is left out.
		s.ContainPaint, s.Cols.containLayout, s.ContainStyle = true, true, true
	}
	if s.cvHidden {
		// Its contents are skipped, as if it had none, under size, layout
		// and paint containment.
		s.ContainPaint, s.Cols.containLayout, s.ContainSize, s.ContainStyle = true, true, 3, true
	}
	// A size container has size containment: inline-size containment
	// for container-type: inline-size.
	s.ContainSize |= s.containerType
	s.monoSize()
	if !s.outlineWSet {
		s.OutlineW = 3 * s.scale // medium
	}
	// The outline width snaps as the border widths do.
	if s.OutlineW > 0 && s.OutlineW < 1 {
		s.OutlineW = 1
	}
	s.OutlineW = math.Floor(s.OutlineW + 1e-3)
	s.recolor()
	for i := range 4 {
		if !s.borderWidthSet[i] {
			s.BorderWidth[i] = 3 * s.scale // the initial value, medium
		}
		s.computedBorderW[i] = s.BorderWidth[i]
		if s.BorderStyle[i] == "none" || s.BorderStyle[i] == "hidden" {
			s.BorderWidth[i] = 0
		}
		if s.BorderWidth[i] > 0 && s.BorderWidth[i] < 1 {
			s.BorderWidth[i] = 1
		}
		// Widths snap down to whole device pixels; the margin keeps
		// lengths like 25.4mm whole.
		s.BorderWidth[i] = math.Floor(s.BorderWidth[i] + 1e-3)
	}
	if s.outOfFlow() {
		s.Float = "none"
	}
	pd := ""
	if parent != nil {
		pd = parent.Display
		if pd == "contents" {
			pd = parent.boxParent
		}
	}
	pw := s.WritingMode
	if parent != nil {
		pw = parent.WritingMode
		if parent.Display == "contents" {
			pw = parent.boxParentWM
		}
	}
	if s.Display == "contents" {
		s.boxParent, s.boxParentWM = pd, pw
	}
	// The inline content of a ruby, all the way down, is inline-level
	// (in Gecko's way, which the ruby tests follow).
	s.inRuby = parent != nil && parent.Display == "inline" && (parent.Ruby != "" || parent.inRuby)
	if s.inRuby && !s.outOfFlow() && !s.floats() {
		s.inlinify()
	}
	if s.Ruby == "ruby-text" && s.Display == "inline" && parent != nil && parent.rubyGone {
		// An annotation in a ruby that is a rendered legend, which is
		// a plain block, is a block too, as in browsers.
		s.Display, s.Ruby = "block", ""
	}
	s.inlineOrigin = s.Display == "inline" || s.Display == "inline-block" || s.Display == "inline-table" || s.Display == "inline-flex" || s.Display == "inline-grid"
	s.blockify(pd)
	if s.Display == "inline" && s.Ruby == "" && s.WritingMode != pw {
		// An inline in another writing mode than its parent is an
		// orthogonal flow of its own (CSS Writing Modes 3, 3.2).
		s.Display = "inline-block"
	}
	if s.Display != "inline" && s.Ruby != "ruby" {
		// A blockified ruby is a block with a ruby in it; the internal
		// ruby boxes are blocks then.
		s.Ruby = ""
	}
	if s.cvHidden && (s.Display == "inline" || strings.HasPrefix(s.Display, "table") || s.Display == "inline-table") {
		// content-visibility applies where size containment can: not to
		// a non-atomic inline, a ruby or its parts, or a table or the
		// boxes in one (CSS Containment 2, 3.2 and 4).
		s.cvHidden = false
	}
	s.limitContainment()
	if s.decoColorCur {
		// As in browsers, currentcolor is the color of the stroke around
		// the text when there is one, else that the text is filled with.
		s.DecoColor = s.fillColor()
		if c := s.strokeColor(); s.StrokeW > 0 && s.stroke != "" && c.A > 0 {
			s.DecoColor = c
		}
	}
	switch {
	case s.Display != "contents" && (s.outOfFlow() || s.floats() || strings.HasPrefix(s.Display, "inline-")):
		// The decorations of the ancestors do not reach into boxes out
		// of the flow and atomic inline boxes.
		s.Decos, s.DecoAll = nil, 0
	}
	// Decorations pass down the box tree: an element without a box does
	// not decorate its content.
	if s.Deco != 0 && s.Display != "contents" {
		s.Decos = append(s.Decos[:len(s.Decos):len(s.Decos)], s)
		s.DecoAll |= s.Deco
	}
}

// familyIdentRe matches a CSS identifier.
var familyIdentRe = regexp.MustCompile(`^(-?([_a-zA-Z\x{80}-\x{10FFFF}]|\\[^\n])|--)([-_a-zA-Z0-9\x{80}-\x{10FFFF}]|\\[^\n])*$`)

// validFamilies reports whether v is a list of font families: each a
// string or a sequence of identifiers, other than CSS-wide keywords.
func validFamilies(v string) bool {
	groups := css.Groups(css.Fields(v))
	if len(groups) == 0 {
		return false
	}
	for _, g := range groups {
		if len(g) == 0 {
			return false
		}
		if len(g) == 1 && len(g[0]) > 0 && (g[0][0] == '"' || g[0][0] == '\'') {
			continue
		}
		for _, w := range g {
			if !familyIdentRe.MatchString(w) {
				return false
			}
			switch strings.ToLower(w) {
			case "inherit", "initial", "unset", "default", "revert":
				if len(g) == 1 {
					return false
				}
			}
		}
	}
	return true
}

// parseFamilies parses a list of font families.
func parseFamilies(v string) ([]string, bool) {
	if !validFamilies(v) {
		return nil, false
	}
	var fam []string
	for _, g := range css.Groups(css.Fields(v)) {
		var words []string
		for _, w := range g {
			words = append(words, css.Unquote(w))
		}
		if len(g) == 1 && g[0] != words[0] && genericFamilies[strings.ToLower(words[0])] {
			// A quoted generic name is a family of that name, which
			// keeps its quotes to tell it apart.
			words[0] = `"` + words[0] + `"`
		}
		if len(words) > 0 {
			fam = append(fam, strings.Join(words, " "))
		}
	}
	return fam, len(fam) > 0
}

// genericFamilies are the generic font families.
var genericFamilies = map[string]bool{
	"serif": true, "sans-serif": true, "monospace": true, "cursive": true, "fantasy": true, "system-ui": true,
	"math": true, "emoji": true, "fangsong": true, "ui-serif": true, "ui-sans-serif": true, "ui-monospace": true,
	"ui-rounded": true,
}

// familyKey returns a family of FontFamily in lower case and without the
// quotes of a quoted generic name, to look up the rules for it.
func familyKey(f string) string {
	if len(f) > 1 && f[0] == '"' && f[len(f)-1] == '"' {
		f = f[1 : len(f)-1]
	}
	return strings.ToLower(f)
}

// Gradient is a linear, radial or conic gradient.
type Gradient struct {
	Angle float64 // in degrees: 180 runs to the bottom, 90 to the right
	// To a corner, the direction: -1 or 1 across and down, and the
	// angle is that of the box, where the middle of the gradient runs
	// through the other two corners.
	Corner    [2]float64
	Stops     []GradientStop
	Repeating bool
	Radial    *RadialShape // nil for a linear or conic gradient
	Conic     *ConicShape  // nil for a linear or radial gradient
	// The colour space the stops are mixed in and its hue interpolation
	// method, "" for the default: sRGB when all stops are legacy
	// colours, else Oklab.
	Space, HueMethod string
}

// ConicShape is where a conic gradient starts: the angle of its first
// stop, clockwise from the top, and its centre. Its stops are at
// percentages of a turn.
type ConicShape struct {
	From   float64    // in degrees
	CX, CY css.Length // the centre

	space, hueMethod string // the colour interpolation method, as parsed
}

// RadialShape is the ending shape of a radial gradient: a circle or an
// ellipse, sized by a keyword or by radii, around a centre.
type RadialShape struct {
	Circle bool
	Size   string     // closest-side, farthest-side, closest-corner, farthest-corner or ""
	RX, RY css.Length // the radii when Size is ""
	CX, CY css.Length // the centre
}

// GradientStop is a colour stop; a stop without a position has Pos.Auto.
// A colour hint, a position between two stops, is a stop with Hint set.
type GradientStop struct {
	Color css.Color
	Val   css.ColorValue // the colour as written, to mix in other spaces
	Pos   css.Length
	// The colour as written when it uses currentColor, which it is
	// resolved with for each box.
	Cur  string
	Hint bool
}

// parseGradient parses the arguments of a gradient function; nil when
// they are not valid.
func (s *Style) parseGradient(name, args string) *Gradient {
	g := &Gradient{Angle: 180, Repeating: strings.Contains(name, "repeating-")}
	parts := css.SplitTop(args, ',')
	// The colour interpolation method, before or after the direction or
	// shape; conic gradients parse it with their shape.
	first, methodOnly := "", false
	if len(parts) > 0 && !strings.Contains(name, "conic-gradient") {
		ws, space, hue, found, ok := cutInterpolation(css.Fields(strings.TrimSpace(parts[0])))
		if !ok {
			return nil
		}
		if found {
			g.Space, g.HueMethod = space, hue
			first = strings.Join(ws, " ")
			if first == "" {
				parts, methodOnly = parts[1:], true
			} else {
				parts[0] = first
			}
		}
	}
	if methodOnly && strings.Contains(name, "radial-gradient") {
		g.Radial = &RadialShape{Size: "farthest-corner", CX: css.Pct(50), CY: css.Pct(50)}
	} else if len(parts) > 0 && strings.Contains(name, "radial-gradient") {
		r, isShape, ok := s.parseRadialShape(css.Fields(strings.TrimSpace(parts[0])))
		if !ok || first != "" && !isShape {
			return nil
		}
		g.Radial = r
		if isShape {
			parts = parts[1:]
		}
	}
	conic := strings.Contains(name, "conic-gradient")
	if conic && len(parts) > 0 {
		c, isShape, ok := s.parseConicShape(css.Fields(strings.TrimSpace(parts[0])))
		if !ok {
			return nil
		}
		g.Conic, g.Space, g.HueMethod = c, c.space, c.hueMethod
		if isShape {
			parts = parts[1:]
		}
	}
	if len(parts) > 0 && !methodOnly && strings.Contains(name, "linear-gradient") {
		dir := first
		first := strings.ToLower(strings.TrimSpace(parts[0]))
		if strings.HasPrefix(first, "to ") {
			var dx, dy float64
			for _, w := range strings.Fields(first[3:]) {
				switch w {
				case "top":
					dy = -1
				case "bottom":
					dy = 1
				case "left":
					dx = -1
				case "right":
					dx = 1
				}
			}
			g.Angle = math.Mod(math.Atan2(dx, -dy)*180/math.Pi+360, 360)
			if dx != 0 && dy != 0 {
				g.Corner = [2]float64{dx, dy}
			}
			parts = parts[1:]
		} else if a, ok := parseAngle(first); ok {
			g.Angle = a
			parts = parts[1:]
		} else if dir != "" {
			return nil // an interpolation method with something else
		}
	}
	for _, part := range parts {
		var c css.Color
		var val css.ColorValue
		var cur string
		found := false
		var pos []css.Length
		for _, w := range css.Fields(part) {
			if cc, uc, ok := css.ParseColor(w); ok && !found {
				c, found = cc, true
				val, _ = css.ParseColorValue(w, css.Color{})
				if uc {
					cur = w
				}
			} else if l, ok := conicStopPos(w); conic && ok {
				pos = append(pos, l)
			} else if l, ok := s.length(w); ok && !conic {
				pos = append(pos, l)
			} else if !strings.Contains(name, "radial") && !conic {
				return nil // neither a colour nor a position: invalid
			}
		}
		if !found {
			// A colour hint: one position between two colour stops.
			if len(pos) == 1 {
				if len(g.Stops) == 0 || g.Stops[len(g.Stops)-1].Hint {
					return nil
				}
				g.Stops = append(g.Stops, GradientStop{Pos: pos[0], Hint: true})
			}
			continue
		}
		if len(pos) == 0 {
			pos = []css.Length{css.Auto}
		}
		for _, l := range pos {
			g.Stops = append(g.Stops, GradientStop{Color: c, Val: val, Pos: l, Cur: cur})
		}
	}
	if len(g.Stops) == 0 || g.Stops[len(g.Stops)-1].Hint {
		return nil
	}
	return g
}

// parseConicShape parses the first argument of conic-gradient(): the
// angle it starts at, its centre and its colour interpolation method.
// isShape is false when it is a colour stop.
func (s *Style) parseConicShape(ws []string) (c *ConicShape, isShape, ok bool) {
	c = &ConicShape{CX: css.Pct(50), CY: css.Pct(50)}
	if len(ws) == 0 {
		return c, false, false
	}
	if w := strings.ToLower(ws[0]); w != "from" && w != "at" && w != "in" {
		return c, false, true
	}
	var from, at, in bool
	for i := 0; i < len(ws); {
		switch w := strings.ToLower(ws[i]); {
		case w == "from" && !from && !at && i+1 < len(ws):
			a, ok := css.EvalMath(ws[i+1], nil)
			if !ok || a.Unit != "deg" && (a.Unit != "" || a.V != 0) {
				return c, true, false
			}
			c.From, from = a.V, true
			i += 2
		case w == "at" && !at:
			// The position runs to "in" or to the end.
			j := i + 1
			for j < len(ws) && !strings.EqualFold(ws[j], "in") {
				j++
			}
			x, y, ok := s.parseBgPos(ws[i+1 : j])
			if !ok {
				return c, true, false
			}
			c.CX, c.CY, at = x, y, true
			i = j
		case w == "in" && !in && i+1 < len(ws):
			// A colour space, maybe with a hue interpolation method,
			// before or after the angle and position.
			in = true
			n := 2
			if i+3 < len(ws) && strings.EqualFold(ws[i+3], "hue") {
				n = 4
			}
			if c.space, c.hueMethod, ok = css.ParseInterpolation(ws[i : i+n]); !ok {
				return c, true, false
			}
			i += n
			if i < len(ws) && (from || at) {
				return c, true, false
			}
		default:
			return c, true, false
		}
	}
	if math.IsNaN(c.From) || math.IsInf(c.From, 0) {
		c.From = 0
	}
	return c, true, true
}

// cutInterpolation takes the <color-interpolation-method> from the
// start or the end of the words of a gradient's first argument. found
// tells that there is one; ok is false when it is not valid.
func cutInterpolation(ws []string) (rest []string, space, hueMethod string, found, ok bool) {
	for i, w := range ws {
		if !strings.EqualFold(w, "in") {
			continue
		}
		n := 2
		if i+3 < len(ws) && strings.EqualFold(ws[i+3], "hue") {
			n = 4
		}
		if i+n > len(ws) || i != 0 && i+n != len(ws) {
			return ws, "", "", true, false
		}
		space, hueMethod, ok = css.ParseInterpolation(ws[i : i+n])
		if !ok {
			return ws, "", "", true, false
		}
		rest = append(append([]string(nil), ws[:i]...), ws[i+n:]...)
		for _, x := range rest {
			if strings.EqualFold(x, "in") {
				return ws, "", "", true, false
			}
		}
		return rest, space, hueMethod, true, true
	}
	return ws, "", "", false, true
}

// conicPctRe matches the percentages in a math function of a position of
// a conic gradient's stop, which are of a turn.
var conicPctRe = regexp.MustCompile(`(?i)([+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?)%`)

// conicStopPos parses a position of a conic gradient's stop, an angle or
// a percentage of a turn, as a percentage of a turn.
func conicStopPos(w string) (css.Length, bool) {
	d, ok := css.ParseDim(w)
	if !ok {
		name, _, isFunc := css.Func(w)
		if !isFunc || !css.IsMathFunc(name) {
			return css.Length{}, false
		}
		d, ok = css.EvalMath(conicPctRe.ReplaceAllString(w, "(${1}*3.6deg)"), nil)
		if !ok {
			return css.Length{}, false
		}
	}
	var pct float64
	switch {
	case d.Unit == "%":
		pct = d.V
	case d.Unit == "deg":
		pct = d.V / 3.6
	case d.Unit == "" && d.V == 0:
	default:
		return css.Length{}, false
	}
	if math.IsNaN(pct) {
		pct = 0
	}
	return css.Pct(max(-1e7, min(1e7, pct))), true
}

// parseRadialShape parses the first argument of radial-gradient(): its
// shape, size and position. isShape is false when it is a colour stop,
// for the default shape, an ellipse to the farthest corner around the
// centre.
func (s *Style) parseRadialShape(ws []string) (r *RadialShape, isShape, ok bool) {
	r = &RadialShape{Size: "farthest-corner", CX: css.Pct(50), CY: css.Pct(50)}
	if len(ws) == 0 {
		return r, false, false
	}
	if _, _, isColor := css.ParseColor(ws[0]); isColor {
		return r, false, true
	}
	shape, size := "", ""
	var radii []css.Length
	i := 0
	for ; i < len(ws); i++ {
		w := strings.ToLower(ws[i])
		switch {
		case w == "at":
			x, y, ok := s.parseBgPos(ws[i+1:])
			if !ok {
				return r, true, false
			}
			r.CX, r.CY = x, y
			i = len(ws)
		case (w == "circle" || w == "ellipse") && shape == "":
			shape = w
		case (w == "closest-side" || w == "farthest-side" || w == "closest-corner" || w == "farthest-corner") &&
			size == "" && radii == nil:
			size = w
		default:
			l, ok := s.lengthPct(w)
			if !ok || size != "" || len(radii) == 2 || l.Px < 0 || l.Pct < 0 {
				return r, true, false
			}
			radii = append(radii, l)
		}
	}
	switch len(radii) {
	case 1:
		// One radius: a circle, of a length only.
		if shape == "ellipse" || radii[0].Pct != 0 {
			return r, true, false
		}
		shape = "circle"
		r.Size, r.RX, r.RY = "", radii[0], radii[0]
	case 2:
		if shape == "circle" {
			return r, true, false
		}
		shape = "ellipse"
		r.Size, r.RX, r.RY = "", radii[0], radii[1]
	}
	if size != "" {
		r.Size = size
	}
	r.Circle = shape == "circle"
	return r, true, true
}

// parseAngle parses an angle in degrees, turns, radians or gradians.
func parseAngle(v string) (float64, bool) {
	if d, ok := css.EvalMath(v, nil); ok && d.Unit == "deg" {
		return math.Mod(math.Mod(d.V, 360)+360, 360), true
	}
	return 0, false
}

// validFontSize reports whether v is a value of font-size.
func validFontSize(v string) bool {
	switch v {
	case "xx-small", "x-small", "small", "medium", "large", "x-large", "xx-large", "xxx-large", "larger", "smaller":
		return true
	}
	l, ok := css.ParseLength(v, css.Units{})
	return ok && !l.Auto && l.Px >= 0 && l.Pct >= 0
}

// setWhiteSpace sets white-space, the shorthand of white-space-collapse
// and text-wrap-mode, text-wrap, the shorthand of text-wrap-mode and
// text-wrap-style, or one of these longhands. Invalid values are ignored.
func (s *Style) setWhiteSpace(prop, lv string) {
	collapse, noWrap, style, trim := s.WSCollapse, s.NoWrap, s.WrapStyle, s.WSTrim
	var gotCollapse, gotMode, gotStyle bool
	if prop == "white-space" {
		legacy := map[string][2]string{"normal": {"", "wrap"}, "pre": {"preserve", "nowrap"},
			"nowrap": {"", "nowrap"}, "pre-wrap": {"preserve", "wrap"},
			"break-spaces": {"break-spaces", "wrap"}, "pre-line": {"preserve-breaks", "wrap"}}
		if v, ok := legacy[lv]; ok {
			s.WSCollapse, s.NoWrap, s.WSTrim = v[0], v[1] == "nowrap", 0
			return
		}
		// Omitted longhands are initial.
		collapse, noWrap, trim = "", false, 0
	}
	if prop == "white-space-trim" {
		trim = 0
		if lv == "none" {
			s.WSTrim = 0
			return
		}
	}
	gotTrim := uint8(0)
	for _, x := range strings.Fields(lv) {
		if bit := map[string]uint8{"discard-before": trimBefore, "discard-after": trimAfter, "discard-inner": trimInner}[x]; bit != 0 {
			if gotTrim&bit != 0 || prop != "white-space" && prop != "white-space-trim" {
				return
			}
			gotTrim |= bit
			trim |= bit
			continue
		}
		if prop == "white-space-trim" {
			return
		}
		switch x {
		case "collapse", "preserve", "preserve-breaks", "preserve-spaces", "break-spaces", "discard":
			if gotCollapse || prop != "white-space" && prop != "white-space-collapse" {
				return
			}
			gotCollapse, collapse = true, x
			if x == "collapse" {
				collapse = ""
			}
		case "wrap", "nowrap":
			if gotMode || prop == "white-space-collapse" || prop == "text-wrap-style" {
				return
			}
			gotMode, noWrap = true, x == "nowrap"
		case "auto", "balance", "pretty", "stable":
			if gotStyle || prop != "text-wrap" && prop != "text-wrap-style" {
				return
			}
			gotStyle, style = true, x
			if x == "auto" {
				style = ""
			}
		default:
			return
		}
	}
	if !gotCollapse && !gotMode && !gotStyle && gotTrim == 0 {
		return
	}
	if prop == "text-wrap" {
		// Omitted longhands are initial.
		if !gotMode {
			noWrap = false
		}
		if !gotStyle {
			style = ""
		}
	}
	s.WSCollapse, s.NoWrap, s.WrapStyle, s.WSTrim = collapse, noWrap, style, trim
}

// The bits of hanging-punctuation.
const (
	hangFirst = 1 << iota
	hangLast
	hangForceEnd
	hangAllowEnd
)

// The bits of the spacing of text-autospace.
const (
	autospaceAlpha = 1 << iota
	autospaceNumeric
)

// The bits of Upright: a vertical writing mode, text-orientation: upright,
// text-combine-upright and text-orientation: sideways.
const (
	uprightVertical = 1 << iota
	uprightOrient
	uprightCombine
	uprightSideways
)

// upright tells whether the text is set upright in a vertical writing
// mode, with text-orientation or text-combine-upright.
func (s *Style) upright() bool {
	return s.Upright&uprightVertical != 0 && (s.Upright&uprightOrient != 0 || s.Upright&uprightCombine != 0 && s.combineDigits == 0)
}

// parseAutospace parses text-autospace: normal | auto | no-autospace |
// [ ideograph-alpha || ideograph-numeric || punctuation ] || [ insert |
// replace ]. It returns the spacing left out. Punctuation spacing, for
// French, is not done, and replace is taken as insert.
func parseAutospace(v string) (uint8, bool) {
	switch v {
	case "normal", "auto":
		return 0, true
	case "no-autospace":
		return autospaceAlpha | autospaceNumeric, true
	}
	var on, seen uint8
	mode := false
	for _, x := range strings.Fields(v) {
		var bit uint8
		switch x {
		case "ideograph-alpha":
			bit = autospaceAlpha
		case "ideograph-numeric":
			bit = autospaceNumeric
		case "punctuation":
			bit = 4
		case "insert", "replace":
			if mode {
				return 0, false
			}
			mode = true
			continue
		default:
			return 0, false
		}
		if seen&bit != 0 {
			return 0, false
		}
		seen |= bit
		on |= bit
	}
	if seen == 0 {
		// insert or replace on its own: normal.
		return 0, mode
	}
	return ^on & (autospaceAlpha | autospaceNumeric), true
}

// The bits of white-space-trim.
const (
	trimBefore = 1 << iota
	trimAfter
	trimInner
)

// parseShadows parses the value of text-shadow, or box-shadow with its
// spread and inset; ok is false when it is invalid.
func (s *Style) parseShadows(lv string, box bool) (shadows []Shadow, ok bool) {
	if lv == "none" {
		return nil, true
	}
	n := 3
	if box {
		n = 4
	}
	for _, g := range css.Groups(css.Fields(lv)) {
		sh := Shadow{Cur: true}
		var ls []float64
		gotColor := false
		for _, x := range g {
			if x == "inset" && box && !sh.Inset {
				sh.Inset = true
			} else if c, cur, ok := css.ParseColor(x); ok && x != "0" && !gotColor {
				sh.Color, sh.Cur, gotColor = c, cur, true
			} else if p, ok := s.px(x); ok && len(ls) < n {
				ls = append(ls, p)
			} else {
				return nil, false
			}
		}
		if len(ls) < 2 || len(ls) >= 3 && ls[2] < 0 {
			return nil, false
		}
		sh.X, sh.Y = ls[0], ls[1]
		if len(ls) >= 3 {
			sh.Blur = ls[2]
		}
		if len(ls) == 4 {
			sh.Spread = ls[3]
		}
		shadows = append(shadows, sh)
	}
	return shadows, true
}

// setDecoration sets text-decoration, the shorthand of the line, style,
// colour and thickness of text decorations, or one of these longhands.
// Invalid values are ignored.
func (s *Style) setDecoration(prop, lv string) {
	lines, style, color, cur, thick, thickFont := s.Deco, s.DecoStyle, s.DecoColor, s.decoColorCur, s.DecoThick, s.decoThickFont
	if prop == "text-decoration" {
		// Omitted longhands are initial.
		lines, style, color, cur, thick, thickFont = 0, "", css.Color{}, true, css.Auto, false
	}
	var gotLine, gotStyle, gotColor, gotThick bool
	f := css.Fields(lv)
	if len(f) == 0 {
		return
	}
	for _, x := range f {
		switch x {
		case "underline", "overline", "line-through", "blink":
			if gotLine && lines == 0 || prop != "text-decoration" && prop != "text-decoration-line" {
				return
			}
			if !gotLine {
				lines = 0
			}
			gotLine = true
			lines |= map[string]int{"underline": decoUnderline, "overline": decoOverline, "line-through": decoLineThrough}[x]
			continue
		case "none":
			if gotLine || prop != "text-decoration" && prop != "text-decoration-line" {
				return
			}
			gotLine, lines = true, 0
			continue
		case "solid", "double", "dotted", "dashed", "wavy":
			if gotStyle || prop != "text-decoration" && prop != "text-decoration-style" {
				return
			}
			gotStyle, style = true, x
			if x == "solid" {
				style = ""
			}
			continue
		case "auto", "from-font":
			if gotThick || prop != "text-decoration" && prop != "text-decoration-thickness" {
				return
			}
			gotThick, thick, thickFont = true, css.Auto, x == "from-font"
			continue
		}
		if c, isCur, ok := css.ParseColor(x); ok {
			if gotColor || prop != "text-decoration" && prop != "text-decoration-color" {
				return
			}
			gotColor, color, cur = true, c, isCur
			continue
		}
		if l, ok := s.length(x); ok && !l.Auto {
			if gotThick || prop != "text-decoration" && prop != "text-decoration-thickness" {
				return
			}
			// A percentage is of the font size.
			gotThick, thick, thickFont = true, css.Px(l.Px+l.Pct/100*s.FontSize), false
			continue
		}
		return
	}
	s.Deco, s.DecoStyle, s.DecoColor, s.decoColorCur, s.DecoThick, s.decoThickFont = lines, style, color, cur, thick, thickFont
}

// preserveSpaces tells whether spaces and tabs are kept as they are.
func (s *Style) preserveSpaces() bool {
	switch s.WSCollapse {
	case "preserve", "break-spaces", "preserve-spaces":
		return true
	}
	return false
}

// preserveBreaks tells whether segment breaks are forced line breaks.
func (s *Style) preserveBreaks() bool {
	switch s.WSCollapse {
	case "preserve", "break-spaces", "preserve-breaks":
		return true
	}
	return false
}

// hyphenChar is the text that ends a line broken by hyphenation.
func hyphenChar(s *Style) string {
	if s.hyphenCharSet {
		return s.HyphenChar
	}
	// That of the language: Uyghur joins a tatweel to the letter before
	// the break, Cree has the hyphen of the Canadian syllabics.
	lang, _, _ := strings.Cut(strings.ToLower(s.fx.lang), "-")
	switch lang {
	case "ug":
		return "\u200d\u0640"
	case "cr":
		return "\u1400"
	}
	return "‐"
}

// breakWord tells whether a word that does not fit on a line may be broken
// anywhere when the line has no other place to break.
func (s *Style) breakWord() bool {
	return !s.NoWrap && (s.OverflowWrap != "" || s.WordBreak == "break-word")
}

// breakAnywhere tells whether the breaks of breakWord count for the
// min-content width.
func (s *Style) breakAnywhere() bool {
	return !s.NoWrap && (s.OverflowWrap == "anywhere" || s.WordBreak == "break-word")
}

// sizeKeyword returns the sizing keyword that v is, or KwNone.
func sizeKeyword(v string) css.Keyword {
	switch v {
	case "min-content", "-webkit-min-content", "-moz-min-content":
		return css.KwMinContent
	case "max-content", "-webkit-max-content", "-moz-max-content":
		return css.KwMaxContent
	case "fit-content", "-webkit-fit-content", "-moz-fit-content":
		return css.KwFitContent
	case "stretch", "-webkit-fill-available", "-moz-available":
		return css.KwStretch
	}
	return css.KwNone
}

// relativeWeight returns the weight of bolder or lighter for the weight
// of the parent, as in the table of CSS Fonts.
func relativeWeight(w int, bolder bool) int {
	switch {
	case bolder && w < 350:
		return 400
	case bolder && w < 550:
		return 700
	case bolder && w < 900:
		return 900
	case bolder:
		return w
	case w < 100:
		return w
	case w < 550:
		return 100
	case w < 750:
		return 400
	}
	return 700
}

// containsFixed tells that the box is the containing block of its fixed
// and absolutely positioned descendants. A transform does not apply to
// an inline box, but a filter does.
func (b *Box) containsFixed() bool {
	return b.st.containsFixed() && b.kind != kInline || b.st.Filtered
}

// underSide returns the side in a value v of text-underline-position, as
// Style.underSide has it.
func underSide(v string) string {
	switch {
	case strings.Contains(v, "left"):
		return "l"
	case strings.Contains(v, "right"):
		return "r"
	}
	return ""
}

// underOver tells whether the underline of s is on the over side of its
// vertical text, the right: by text-underline-position or else by default in
// Japanese, Korean and Mongolian.
func (s *Style) underOver() bool {
	if s.underSide != "" {
		return s.underSide == "r"
	}
	lang, _, _ := strings.Cut(strings.ToLower(s.fx.lang), "-")
	return s.UnderPos == "" && (lang == "ja" || lang == "ko" || lang == "mn")
}
