package engine

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type boxKind int

const (
	kBlock    boxKind = iota // a block container: block, list-item, inline-block, cell, caption
	kInline                  // an inline element
	kText                    // a run of text
	kBr                      // a forced line break
	kReplaced                // an image or a form control
	kTable
	kRowGroup
	kRow
	kFlex
	kGrid
)

// ControlKind is the kind of a form control.
type ControlKind int

// Form control kinds.
const (
	CtlNone ControlKind = iota
	CtlText
	CtlPassword
	CtlTextArea
	CtlCheckbox
	CtlRadio
	CtlSelect
	CtlSubmit // a submit button: input type=submit or image, or button
	CtlButton // a button that does nothing without scripts
	CtlReset
	CtlFile
	CtlRange
)

// Box is a node of the box tree. Positions are those of the content box,
// in page coordinates.
type Box struct {
	motion   *motionCB   // the containing block of the path of offset-path
	cb       *[4]float64 // border widths from the collapsing border model
	cbInset  [4]float64  // the insets on its sides of a cell's own background, see collapse
	bidiOn   bool        // the lines have right-to-left text: reorder them
	bidiBase int8        // the paragraph level of the lines
	coll     *collapsed  // the collapsed borders of a table
	kind     boxKind
	node     *html.Node // nil for anonymous boxes
	st       *Style
	parent   *Box
	kids     []*Box
	text     string // kText
	pseudo   string
	// textOf is the style of the element a text is in, which its
	// ::first-letter inherits from: that of an element without a box,
	// display: contents, when the text is in one.
	textOf *Style

	img    image.Image
	imgURL string
	// The filters of a filter() that content gives the image of, and
	// the image filtered, for imgScale.
	imgFilters []Filter
	imgFilt    image.Image
	imgScale   [2]float64
	frame      *Document // the document of a frame, see frame.go
	intrW      float64   // intrinsic size of a replaced box, in device pixels
	intrH      float64
	ctl        ControlKind
	ctlText    string // text drawn in a control
	// The filled part of a meter or progress bar, from 0 to 1, with its
	// color; a progress bar without a value has a negative one.
	gauge      float64
	gaugeColor css.Color
	isGauge    bool
	// placeholder is the style of ::placeholder of a text field.
	placeholder *Style
	// slider holds the styles of ::slider-track, ::slider-fill and
	// ::slider-thumb of a range input, meter or progress.
	slider *[3]*Style
	// fileButton is the style of ::file-selector-button of a file input.
	fileButton *Style
	// pickerIcon is the style of ::picker-icon of a select.
	pickerIcon *Style
	// isSwitch is set on a checkbox with the switch attribute, which
	// shows as a track with a thumb.
	isSwitch   bool
	listNumber int
	// The marker of a list item: markerSt is the style of ::marker, and
	// its content, when not normal, makes markerStr or no marker.
	markerSt   *Style
	markerKind markerKind
	markerStr  string
	// markerCustom tells that list-style-type names an @counter-style
	// rule: the marker is the text of markerStr.
	markerCustom bool

	// Layout results.
	x, y, w, h float64
	m, b, p    [4]float64
	lines      []*line
	items      []item // the inline content as it was measured, for the layout, see itemize
	itemsRTL   bool   // the direction of the block then
	inlineFC   bool   // the children are laid out in lines
	absKids    []*Box // absolutely positioned boxes positioned against this one
	staticX    float64
	staticR    float64 // in a right-to-left container: its right edge
	staticRTL  bool
	fromInline bool // an inline that became a block because it holds blocks
	// An inline that holds blocks is split; noStart and noEnd tell that a
	// piece has not got the left or right edge.
	blockInside, noStart, noEnd bool
	// With box-decoration-break: clone, the widths of the open and close
	// items of an inline box, which each of its lines has.
	cloneOpen, cloneClose float64
	firstLine             *Style  // the style of ::first-line
	markerOf              *Box    // the list item whose inside marker starts these lines
	noRatio               bool    // a replaced element without an intrinsic aspect ratio
	fillW                 bool    // a replaced box without a natural width: it fills the line
	contentH              float64 // the height of the content, before height and min/max-height
	// A table's captions are in its content box but outside the box that
	// is painted: capTop above the top border, capBottom below the bottom.
	capTop, capBottom float64
	caps              [4]float64 // and what they take on the sides of the box on the page
	staticY           float64
	staticTop         *Box       // when set, the static position is the top of its content
	staticFlex        *Box       // when set, the flex or grid container whose static position rules apply
	flexLast          flexKey    // the last layout as a flex item
	flexSizes         []flexSize // the sizes of earlier layouts as a flex item
	pctInside         int8       // 2 when heights inside depend on its height, 1 when not, 0 unknown
	floatList         *floats
	baseline          float64 // of the first line, for inline-block and table cells
	hasBase           bool
	lastBase          float64
	synthBase         bool // a table without a line in its first row: no baseline for the block around it
	markerOp          []Op
	stuck             Point    // how far position: sticky moved it, see stick
	markerLines       *Box     // the line of the text of an outside marker, see outsideMarker
	through           bool     // an empty block that its margins collapsed through
	throughY          float64  // where those margins start
	throughRel        float64  // the vertical relative offset of such a block, whose top is where the margins end, see margins.resolve
	cleared           bool     // has clearance
	spanRects         []Rect   // inline boxes: the rectangles of their fragments
	spanSt            []*Style // and their style on each, as ::first-line has it; nil for the box's
	atomRects         []Rect   // inline boxes: the border boxes of the atomic inlines in them
	colRects          []Rect   // inline boxes in columns: spanRects in the single column, before the columns place them; see colPieces
	minW, maxW        float64
	cMinW, cMaxW      float64 // the same of the content alone, when cDone
	cDone             bool
	intrDone          bool
	colSpan           int
	rowSpan           int
	cssHeight         float64 // a definite content height, -1 when auto
	ratioGrow         bool    // cssHeight comes from aspect-ratio, and the content may make it taller
	room              float64 // while its width is found: the room for its margin box that min-width: stretch and max-width: stretch fill, plus 1, or 0 for its containing block
	trim              uint8   // margins that margin-trim of the parent truncates, see trimMargins
	colWidths         []float64
	colX, colEnd      []float64 // the left and right edges of the columns of a table from its x, collapsed ones without width
	grid              *tableGrid
	placed            bool           // a float or positioned box that was placed already
	inlineParent      *Box           // the inline box a float is in, for containing blocks
	relOf             *Box           // the relative inline that a block in it moves with, its first piece: the containing block for it
	flowClips         []overflowArea // the overflow clips of the boxes between a relative box and its stacking context
	clamped           bool           // after the clamp point of a line-clamp container: not painted
	hoisted           bool           // positioned with a z-index under a positioned box without one: in the stacking context above
	// A table cell in collapsed rows or columns only is not drawn;
	// trackClip clips the content of one that spans some of them.
	trackGone, trackClip bool

	gridLast *gridLayout  // the last layout of a grid container, for the grid areas of positioned boxes
	flexGaps *flexGaps    // the last layout of a flex container, for its gap decorations
	sg       *subgridInfo // what a subgrid inherits from its parent grid, nil when it is none
	sgShim   [2]float64   // the room beside and above (or below) an item of a subgrid that lines up its baselines in the tracks of an ancestor grid

	// The static-position rectangle of an absolutely positioned box (CSS
	// Position 3, 3.5.3): staticBlock spans staticX to staticR at staticY,
	// staticLine is a line box staticLineH high from staticY at staticX,
	// or staticR when staticRTL. With staticNone only the static position
	// is known.
	staticRect  uint8
	staticLineH float64

	// The rendered legend of a fieldset, which is in its block-start border, and
	// how much that border grew for it and where it is painted.
	legend      *Box
	isLegend    bool
	legendExtra float64
	legendOff   float64
	legendGap   [3]float64 // the left and right of the legend from the content box, without a relative offset, and its margin bottom from the border box
	legendLin   *affine    // the map of the logical directions of its content, in which the fields above are, onto the page; nil when they are physical
	mcol        *multicol  // the columns of a multi-column container
	colFrags    []colFrag  // the pieces of a block that the columns break, see multicol.go
	colPieces   []colPiece // the columns that the fragments of an inline box are in, see colRects
	tfFrags     []tfFrag   // the pieces that a transform applies to one by one, see tfcols.go
	tfCol       *tfCol     // where it is in the single column of the columns that break it
	gapTop      bool       // the columns pushed its content from its top, see expandRows
	laneBreak   uint8      // the forced break before (1) and after (2) it in a flex line that expandLanes made
	tfRef       *Rect      // the border box of the piece that its transform is painted for
	repeats     []Point    // how far the copies of a table header or footer that columns repeat are from it
	repeatOff   bool       // the columns do not repeat the header and footer of a table, see mcSeg.on
	colDX       float64    // how far the columns moved it, when they did not break it, see absInColumns
	colDY       float64    // and down
	relDY       float64    // the vertical offset of relative positioning of a block-level box in the flow
	spanner     bool       // it spans the columns of the multi-column container it is in
	// A ruby column, see ruby.go: how far its annotations reach above
	// its top and below its bottom.
	rubyCol             bool
	rubyOver, rubyBelow float64
	rubyReach           [2]float64 // where the annotations end above its top and below its bottom
	rubyAlt             bool       // an annotation of a ruby column that ruby-position: alternate puts under the base
	rubyEndHide         []*Box     // the content of an annotation that is the same as its base but for white space at the end of the base, hidden when that ends a line
	rubyAtEnd           bool       // a ruby column that ends a line, see rubyEndHide
	rubyFirst           bool       // a ruby column laid out with the style of ::first-line
	// The spaces at the start and the end of the base of a ruby column: those
	// that it has in the line, and those it is laid out with now; see
	// rubyspace.go.
	rubyWS, rubyKeep [2]bool
	rubyLone         bool // the base is just a collapsible space; on the block of an annotation, that is
	// How far the annotations of a ruby column may overhang on the left
	// and the right, and its left and right margins without overhang;
	// see overhang.go.
	rubyGap, rubyM [2]float64
	rubyAuto       float64 // with ruby-overhang: auto, how far its annotations may overhang text
	tabAt          float64 // where a ruby column is in its line, which its tab stops are from

	// Writing modes, see writing.go: the box's own style, which st is as
	// its frame sees it during layout; what a frame root keeps of its
	// frame; and after layout the map of the coordinates of its lines
	// onto the page, nil when they are those of the page.
	pst   *Style
	fr    *frameInfo
	lineT *affine
	// Its lines have the central baseline as their dominant one, see
	// setFrames, or lie mirrored in its frame, as those of vertical-lr.
	central, mirror bool
	inner           wmode   // the orientation of the frame of its content
	geoT            *affine // the map of the frame b was laid out in, for the pieces that columns break it in
}

func (b *Box) isInlineLevel() bool {
	switch b.kind {
	case kText, kBr, kInline:
		return true
	}
	if b.st.outOfFlow() || b.st.floats() {
		return false
	}
	switch b.st.Display {
	case "inline", "inline-block", "inline-table", "inline-flex", "inline-grid":
		return true
	}
	return false
}

// atomic tells that an inline-level box is laid out as one piece.
func (b *Box) atomic() bool {
	return b.kind != kText && b.kind != kBr && b.kind != kInline
}

func (b *Box) outOfFlow() bool { return b.st.outOfFlow() }

// isControl tells that b is a form control or a meter or progress bar that
// is drawn in its writing mode, unlike the image of an image button.
func (b *Box) isControl() bool {
	return b.kind == kReplaced && (b.ctl != CtlNone || b.isGauge) && b.img == nil
}

func (b *Box) isFloat() bool { return b.st.floats() }

func (b *Box) whitespaceOnly() bool {
	if b.kind != kText {
		return false
	}
	if b.st.preserveSpaces() {
		return false
	}
	if b.st.preserveBreaks() && strings.Contains(b.text, "\n") {
		return false
	}
	return strings.TrimLeft(b.text, " \t\n\r\f") == ""
}

// blankText reports whether b is text of white space only, preserved or
// not: in a table or row group it is dropped.
func (b *Box) blankText() bool {
	return b.kind == kText && strings.TrimLeft(b.text, " \t\n\r\f") == ""
}

// borderBox returns the border box.
func (b *Box) borderBox() Rect {
	return Rect{b.x - b.p[3] - b.b[3], b.y - b.p[0] - b.b[0], b.w + b.p[1] + b.p[3] + b.b[1] + b.b[3], b.h + b.p[0] + b.p[2] + b.b[0] + b.b[2]}
}

func (b *Box) paddingBox() Rect {
	return Rect{b.x - b.p[3], b.y - b.p[0], b.w + b.p[1] + b.p[3], b.h + b.p[0] + b.p[2]}
}

// clearBaseline forgets the baselines of an earlier layout of b. A box is
// laid out again when it is a flex or grid item (measured first, then
// placed), and its baselines are positions on the page: kept from the
// earlier layout they are wrong, and the lines that hold b grow.
func (b *Box) clearBaseline() {
	b.hasBase, b.baseline, b.lastBase = false, 0, 0
}

func (b *Box) marginBox() Rect {
	r := b.borderBox()
	return Rect{r.X - b.m[3], r.Y - b.m[0], r.W + b.m[1] + b.m[3], r.H + b.m[0] + b.m[2]}
}

// builder makes the box tree from the styled DOM.
type builder struct {
	d          *Document
	styles     map[*html.Node]*nodeStyle
	counter    []int
	quoteDepth int // how many quotes are open
	// counters holds the counters in scope, by name, innermost last, and
	// counterLevel the depth in the tree of the siblings each belongs to.
	letterDecls  []matched
	letterPunct  bool // punctuation of the first letter was found
	counters     map[string][]counter
	counterLevel map[string][]int
	level        int
	// contain counts the elements with style containment that the
	// element being built is in: counters made outside the innermost one
	// are read, but not incremented or set.
	contain int
	// revInit holds the initial values of the reversed counters without
	// one, found by a first build that counts their increments.
	revInit     map[revKey]int
	counting    bool // the first build, which fills revInit
	elem        revKey
	transformed int // how many transformed elements the boxes are in
	inRuby      int // how many ruby boxes they are in, where forced breaks are suppressed
	// The declarations of the @counter-style rules by name, and the
	// counter styles made of them.
	csDefs map[string][]css.Decl
	csDone map[string]*counterStyle
	// csStyle is the style of the element whose counter is formatted:
	// the disclosure symbols point by its writing mode and direction.
	csStyle *Style
	// markers is the scope of scroll markers, and ownMarker the sink of
	// the marker of the element being built, see scrollmarker.go.
	markers   markerScope
	ownMarker *markerSink
	// sinks holds the marker sinks of the scroll containers built.
	sinks []*markerSink
	// textStyles holds the styles of the text in elements by the style
	// of the element, see textStyle.
	textStyles map[*Style]*Style
	// motion holds the boxes with offset-path.
	motion []*Box
}

// textStyle returns the style of the text in an element with style
// parent: the same one for each piece of text in it, which is not to be
// changed.
func (bd *builder) textStyle(parent *Style) *Style {
	st := bd.textStyles[parent]
	if st == nil {
		if bd.textStyles == nil {
			bd.textStyles = map[*Style]*Style{}
		}
		st = textStyle(parent)
		bd.textStyles[parent] = st
	}
	return st
}

// counter is an instance of a CSS counter. A reversed one counts down
// list items; while the builder counts, acc finds its initial value.
type counter struct {
	v        int
	reversed bool
	acc      *revAcc
	contain  int // the style containment it was made in, see builder.contain
}

// revKey names a reversed counter by the element or pseudo-element that
// made it.
type revKey struct {
	n      *html.Node
	pseudo string
	name   string
}

// revAcc counts the initial value of a reversed counter as CSS Lists 3
// does: minus the increments in its scope, up to the first counter-set,
// whose value it adds, and minus the last increment that is not zero
// once more, so that the last element counts to its own step.
type revAcc struct {
	key       revKey
	num, last int
	done      bool
}

// buildCounting builds n once to find the initial values of reversed
// counters, when the document has any, so that the real build can use
// them.
func (bd *builder) buildCounting(n *html.Node, root *Style) {
	any := false
	for _, ns := range bd.styles {
		for _, st := range []*Style{ns.st, ns.before, ns.after} {
			if st == nil {
				continue
			}
			for _, op := range st.CounterReset {
				any = any || op.Reversed && !op.HasN
			}
		}
	}
	if !any {
		return
	}
	c := &builder{d: bd.d, styles: bd.styles, counting: true, revInit: map[revKey]int{}}
	c.build(n, root)
	bd.revInit = c.revInit
}

// clampCounter keeps a counter value in the range of a 32-bit integer.
func clampCounter(v int) int {
	return max(math.MinInt32, min(math.MaxInt32, v))
}

// applyCounters applies counter-reset, counter-increment and counter-set
// of an element or pseudo-element. A counter that is reset, or
// incremented or set without one in scope, is new: it is in scope for the
// element, its descendants and its following siblings, until children of
// the parent closes it.
func (bd *builder) applyCounters(st *Style) {
	// A list item increments list-item, unless it says otherwise.
	listItem := st.isListItem()
	for _, op := range st.CounterIncrement {
		if op.Name == "list-item" {
			listItem = false
		}
	}
	if !listItem && len(st.CounterReset) == 0 && len(st.CounterIncrement) == 0 && len(st.CounterSet) == 0 {
		return
	}
	if bd.counters == nil {
		bd.counters = map[string][]counter{}
	}
	if bd.counterLevel == nil {
		bd.counterLevel = map[string][]int{}
	}
	newCounter := func(name string, c counter) {
		// A counter of a preceding sibling is replaced, one of an
		// ancestor gets a nested one.
		c.contain = bd.contain
		lv := bd.counterLevel[name]
		if n := len(lv); n > 0 && lv[n-1] == bd.level {
			bd.counters[name][n-1] = c
			return
		}
		bd.counters[name] = append(bd.counters[name], c)
		bd.counterLevel[name] = append(lv, bd.level)
	}
	for _, op := range st.CounterReset {
		c := counter{v: op.N, reversed: op.Reversed}
		if op.Reversed && !op.HasN {
			key := bd.elem
			key.name = op.Name
			c.v = bd.revInit[key]
			if bd.counting {
				c.acc = &revAcc{key: key}
				bd.revInit[key] = 0
			}
		}
		newCounter(op.Name, c)
	}
	// The increments and the last set value of each counter.
	type change struct {
		inc    int
		set    int
		hasSet bool
	}
	var names []string
	changes := map[string]*change{}
	get := func(name string) *change {
		ch := changes[name]
		if ch == nil {
			ch = &change{}
			changes[name] = ch
			names = append(names, name)
		}
		return ch
	}
	// Incrementing or setting a counter that is not in scope, or one made
	// outside the style containment of the element, makes a new one.
	own := func(name string) {
		if cs := bd.counters[name]; len(cs) == 0 || cs[len(cs)-1].contain < bd.contain {
			newCounter(name, counter{})
		}
	}
	if listItem {
		own("list-item")
		inc := 1
		if c := bd.counters["list-item"]; len(c) > 0 && c[len(c)-1].reversed {
			inc = -1
		}
		get("list-item").inc = inc
	}
	for _, op := range st.CounterIncrement {
		ch := get(op.Name)
		ch.inc = clampCounter(ch.inc + op.N)
	}
	for _, op := range st.CounterSet {
		ch := get(op.Name)
		ch.set, ch.hasSet = op.N, true
	}
	for _, name := range names {
		ch := changes[name]
		own(name)
		cs := bd.counters[name]
		c := &cs[len(cs)-1]
		if v := c.v + ch.inc; v == clampCounter(v) {
			c.v = v // an increment past the range of the counter is ignored
		}
		if ch.hasSet {
			c.v = ch.set
		}
		if a := c.acc; a != nil && !a.done {
			if ch.inc != 0 {
				a.last = -ch.inc
			}
			if ch.hasSet {
				a.num += ch.set
				a.done = true
			} else {
				a.num -= ch.inc
			}
			bd.revInit[a.key] = clampCounter(a.num + a.last)
		}
	}
}

// counterScope returns a function that closes the counters made from now
// on, for the end of the children of an element.
func (bd *builder) counterScope() func() {
	if bd.counters == nil {
		bd.counters = map[string][]counter{}
	}
	lens := make(map[string]int, len(bd.counters))
	for k, v := range bd.counters {
		lens[k] = len(v)
	}
	bd.level++
	return func() {
		bd.level--
		for k, v := range bd.counters {
			if n, ok := lens[k]; !ok || n == 0 {
				delete(bd.counters, k)
				delete(bd.counterLevel, k)
			} else if len(v) > n {
				bd.counters[k] = v[:n]
				bd.counterLevel[k] = bd.counterLevel[k][:n]
			}
		}
	}
}

// counterValue returns the value of the innermost counter name, 0 when
// there is none.
func (bd *builder) counterValue(name string) int {
	if c := bd.counters[name]; len(c) > 0 {
		return c[len(c)-1].v
	}
	return 0
}

// quote returns the text of open-quote or close-quote at the current
// depth of nesting and changes the depth; no-open-quote and
// no-close-quote only change it.
func (bd *builder) quote(st *Style, which string) string {
	q := st.Quotes
	if q == nil {
		lang := st.quotesLang
		if lang == "" {
			lang = st.fx.lang
		}
		q = quotesFor(lang)
	}
	level := func(d int) int { return 2 * min(d, len(q)/2-1) }
	switch which {
	case "open-quote", "no-open-quote":
		d := bd.quoteDepth
		bd.quoteDepth++
		if which == "open-quote" && len(q) >= 2 {
			return q[level(d)]
		}
	case "close-quote", "no-close-quote":
		if bd.quoteDepth == 0 {
			return ""
		}
		bd.quoteDepth--
		if which == "close-quote" && len(q) >= 2 {
			return q[level(bd.quoteDepth)+1]
		}
	}
	return ""
}

// counterText formats a counter for counter() or, with all, counters().
func (bd *builder) counterText(name, sep, style string, all bool) string {
	c := bd.counters[name]
	if len(c) == 0 {
		c = []counter{{}}
	}
	if !all {
		return bd.formatCounter(c[len(c)-1].v, style)
	}
	parts := make([]string, len(c))
	for i, n := range c {
		parts[i] = bd.formatCounter(n.v, style)
	}
	return strings.Join(parts, sep)
}

// formatCounter formats a counter value in a list-style-type.
func formatCounter(n int, style string) string {
	switch style {
	case "none":
		return ""
	case "disc":
		return "\u2022"
	case "circle":
		return "\u25e6"
	case "square":
		return "\u25aa"
	case "disclosure-open":
		return "\u25be"
	case "disclosure-closed":
		return "\u25b8"
	case "decimal-leading-zero":
		if n >= 0 && n < 10 {
			return "0" + strconv.Itoa(n)
		}
		if n < 0 && n > -10 {
			return "-0" + strconv.Itoa(-n)
		}
	case "lower-roman", "upper-roman":
		if n > 0 && n < 4000 {
			return romanize(n, style == "upper-roman")
		}
	case "lower-alpha", "lower-latin", "upper-alpha", "upper-latin":
		if n > 0 {
			return alpha(n, strings.HasPrefix(style, "upper"))
		}
	case "armenian", "upper-armenian", "lower-armenian", "georgian":
		if t := additive(n, style); t != "" {
			return t
		}
	case "lower-greek":
		if n > 0 {
			const greek = "αβγδεζηθικλμνξοπρστυφχψω"
			rs := []rune(greek)
			var out []rune
			for ; n > 0; n = (n - 1) / len(rs) {
				out = append([]rune{rs[(n-1)%len(rs)]}, out...)
			}
			return string(out)
		}
	}
	return strconv.Itoa(n)
}

type nodeStyle struct {
	st            *Style
	before, after *Style
	marker        *Style // of ::marker, for a list item
	// The styles of ::before::marker and ::after::marker, for a
	// ::before or ::after that is a list item.
	beforeMarker, afterMarker *Style
	firstLetter               *Style
	firstLine                 *Style
	// lineSt is the style of an inline on the first line of a block
	// with ::first-line, which inherits from that of the line.
	lineSt *Style
	// letterDecls are the declarations of ::first-letter, for its style
	// in an inline that is not the block.
	letterDecls []matched
	// The styles of ::scroll-marker-group, ::scroll-marker (and that of
	// the active one), ::column::scroll-marker and ::scroll-button()s in
	// the order of scrollButtonDirs, see scrollmarker.go.
	scrollGroup                   *Style
	scrollMarker, scrollMarkerCur *Style
	columnMarker, columnMarkerCur *Style
	scrollButtons                 [4]*Style
	placeholder                   *Style
	slider                        [3]*Style // ::slider-track, ::slider-fill and ::slider-thumb
	fileButton                    *Style    // ::file-selector-button
	pickerIcon                    *Style    // ::picker-icon of a select
	// details is the style of the ::details-content of a details, with
	// those of its pseudo-elements.
	details *nodeStyle
	// layoutStates tells that the scroll pseudo-elements of the element
	// depend on the layout, see Document.layoutStates.
	layoutStates bool
}

func (bd *builder) newBox(kind boxKind, n *html.Node, st *Style) *Box {
	b := &Box{kind: kind, node: n, st: st, cssHeight: -1, colSpan: 1, rowSpan: 1}
	if st != nil && st.Motion != nil {
		bd.motion = append(bd.motion, b)
	}
	return b
}

func kindOf(st *Style) boxKind {
	switch st.Display {
	case "inline":
		return kInline
	case "table", "inline-table":
		return kTable
	case "table-row-group", "table-header-group", "table-footer-group":
		return kRowGroup
	case "table-row":
		return kRow
	case "flex", "inline-flex":
		return kFlex
	case "grid", "inline-grid":
		return kGrid
	}
	return kBlock
}

// build returns the boxes of node n (none, one, or for display: contents
// those of its children).
func (bd *builder) build(n *html.Node, parent *Style) []*Box {
	if n.Type != html.ElementNode {
		return bd.buildNode(n, parent)
	}
	ns := bd.styles[n]
	if ns == nil || ns.st.Display == "none" {
		return nil
	}
	st := ns.st
	if st.Position == "fixed" && bd.transformed > 0 {
		c := *st
		c.Position, c.fixedIn = "absolute", true
		st = &c
	}
	own, sink, done := bd.enterScroll(n, st)
	bd.ownMarker = own
	boxes := bd.buildNode(n, parent)
	done()
	bd.ownMarker = nil
	if len(boxes) == 0 || ns.scrollGroup == nil && ns.scrollButtons == [4]*Style{} {
		return boxes
	}
	return bd.withScrollPseudos(n, ns, sink, boxes, parent)
}

// buildNode builds the boxes of n, see build.
func (bd *builder) buildNode(n *html.Node, parent *Style) []*Box {
	switch n.Type {
	case html.TextNode:
		if n.Data == "" {
			return nil
		}
		b := bd.newBox(kText, nil, bd.textStyle(parent))
		b.text, b.textOf = n.Data, parent
		if bd.inRuby > 0 && parent.preserveBreaks() {
			// Preserved breaks in ruby are spaces.
			b.text = strings.ReplaceAll(b.text, "\n", " ")
		}
		return []*Box{b}
	case html.DocumentNode:
		var out []*Box
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			out = append(out, bd.build(c, parent)...)
		}
		return out
	case html.ElementNode:
	default:
		return nil
	}
	ns := bd.styles[n]
	if ns == nil || ns.st.Display == "none" {
		return nil
	}
	st := ns.st
	if st.Display == "contents" && contentsAsNone(n) {
		return nil
	}
	bd.elem = revKey{n: n}
	if st.Position == "fixed" && bd.transformed > 0 {
		// A transformed ancestor is its containing block, as for an
		// absolutely positioned box.
		c := *st
		c.Position, c.fixedIn = "absolute", true
		st = &c
	}
	if st.Display == "contents" {
		// Without a box it sets no counters, and its children are in
		// the counter scopes of its parent, as if they were its own.
		return bd.children(n, st, ns, nil)
	}
	if n.DataAtom == atom.Wbr && htmlElement(n) {
		// A break opportunity, whatever display, float and clear say.
		b := bd.newBox(kText, nil, bd.textStyle(st))
		b.text = "\u200b"
		return []*Box{b}
	}
	bd.applyCounters(st)
	if n.DataAtom == atom.Br {
		if bd.inRuby > 0 {
			return nil // a forced break in ruby is suppressed
		}
		b := bd.newBox(kBr, n, st)
		return []*Box{b}
	}
	if b := bd.contentImage(n, st); b != nil {
		return []*Box{b}
	}
	if b := bd.replaced(n, st); b != nil {
		b.placeholder, b.fileButton, b.pickerIcon = ns.placeholder, ns.fileButton, ns.pickerIcon
		if ns.slider != [3]*Style{} {
			b.slider = &ns.slider
		}
		switch b.st.Display {
		case "table-row", "table-row-group", "table-header-group", "table-footer-group",
			"table-cell", "table-column", "table-column-group", "table-caption":
			// A replaced element ignores the table-internal displays.
			c := *b.st
			c.Display = "inline"
			b.st = &c
		}
		if b.kind != kReplaced && st.isListItem() {
			// The alternative text of an image is a list item with a
			// marker, as an element is.
			b.listNumber = bd.counterValue("list-item")
			b.markerStr, b.markerCustom = bd.customMarker(st, b.listNumber)
			if ns.marker != nil {
				bd.markerStyle(b, n, ns.marker, "marker")
			}
			if st.Display != "list-item" && !st.markerOutside() {
				b.kids = append(bd.inlineMarker(b), b.kids...)
				for _, k := range b.kids {
					k.parent = b
				}
			}
		}
		return []*Box{b}
	}
	if n.DataAtom == atom.Fieldset && st.isListItem() && htmlElement(n) {
		// A fieldset acts as flow-root or inline-block: it has no marker.
		c := *st
		c.Display, c.ListItem = "block", false
		if st.Display != "list-item" {
			c.Display = "inline-block"
		}
		st = &c
	}
	switch st.Display {
	case "table-row", "table-cell", "table-row-group", "table-header-group", "table-footer-group",
		"table-column", "table-column-group", "table-caption":
		if (n.DataAtom == atom.Fieldset || n.DataAtom == atom.Button) && htmlElement(n) {
			// A fieldset acts as a block, and a button, like a replaced
			// element, as an inline with a layout-internal display.
			c := *st
			c.Display = "block"
			if n.DataAtom == atom.Button {
				c.Display = "inline-block"
			}
			st = &c
		}
	}
	if n.DataAtom == atom.Input && htmlElement(n) {
		// A button input holds only its label: it lays it out as a block
		// container whatever its inner display.
		c := *st
		switch st.Display {
		case "flex", "grid":
			c.Display = "block"
		case "inline-flex", "inline-grid":
			c.Display = "inline-block"
		}
		if c.Display != st.Display {
			// Not a block container by its display, which line-clamp
			// applies to.
			c.Clamp.On, c.Clamp.Lines = false, 0
		}
		st = &c
	}
	if (n.DataAtom == atom.Button || n.DataAtom == atom.Input || n.DataAtom == atom.Fieldset) && st.Display == "inline" && htmlElement(n) {
		// Button layout: an inline button is laid out as an inline-block,
		// though it still takes the text decorations of its parent. So is
		// an inline fieldset: it is always a block container, which as an
		// inline-level box is an atomic inline.
		c := *st
		c.Display = "inline-block"
		st = &c
	}
	b := bd.newBox(kindOf(st), n, st)
	if n.DataAtom == atom.Td || n.DataAtom == atom.Th {
		if v, err := strconv.Atoi(strings.TrimSpace(attrVal(n, "colspan"))); err == nil && v > 1 {
			b.colSpan = min(v, 1000)
		}
		if v, err := strconv.Atoi(strings.TrimSpace(attrVal(n, "rowspan"))); err == nil && v > 1 {
			b.rowSpan = min(v, 1000)
		} else if err == nil && v == 0 {
			b.rowSpan = 0 // to the end of the row group, see tableStructure
		}
	}
	if b.kind == kInline && n.DataAtom == atom.A {
		// Nothing special; links are found through the DOM when painting.
	}
	if st.isListItem() {
		b.listNumber = bd.counterValue("list-item")
		b.markerStr, b.markerCustom = bd.customMarker(st, b.listNumber)
	}
	kids := bd.children(n, st, ns, b)
	if n.DataAtom == atom.Input && htmlElement(n) {
		// A button input shows its value, or a default label, as its text.
		t := asciiLower(strings.TrimSpace(attrVal(n, "type")))
		label, ok := getAttr(n, "value")
		if !ok {
			label = map[string]string{"submit": "Submit", "reset": "Reset"}[t]
		}
		if (t == "submit" || t == "reset" || t == "button") && label != "" {
			k := bd.newBox(kText, nil, bd.textStyle(st))
			k.text = label
			kids = append(kids, k)
		}
	}
	if n.DataAtom == atom.Button || n.DataAtom == atom.Input {
		b.ctl = CtlSubmit
		if n.DataAtom == atom.Button {
			switch strings.ToLower(attrVal(n, "type")) {
			case "button":
				b.ctl = CtlButton
			case "reset":
				b.ctl = CtlReset
			}
		} else {
			switch strings.ToLower(attrVal(n, "type")) {
			case "button":
				b.ctl = CtlButton
			case "reset":
				b.ctl = CtlReset
			case "checkbox":
				b.ctl = CtlCheckbox // without its native look
			case "radio":
				b.ctl = CtlRadio
			}
		}
	}
	if ns.firstLine != nil && b.kind != kInline {
		b.firstLine = ns.firstLine
	}
	if ns.firstLetter != nil && b.kind == kBlock {
		bd.letterDecls, bd.letterPunct = ns.letterDecls, false
		kids, _ = bd.firstLetter(kids, b, ns.firstLetter)
	}
	if n.DataAtom == atom.Fieldset && htmlElement(n) && b.kind == kBlock {
		kids = bd.renderedLegend(b, kids)
	}
	if st.Ruby == "ruby" && b.kind != kInline {
		// A block ruby: a block with an inline ruby in it.
		rst := st.inherit()
		rst.Ruby = "ruby"
		r := bd.newBox(kInline, nil, rst)
		r.kids = kids
		for _, k := range kids {
			k.parent = r
		}
		bd.fixup(r)
		kids = []*Box{r}
	}
	for _, k := range kids {
		k.parent = b
	}
	b.kids = kids
	bd.fixup(b)
	return []*Box{b}
}

// renderedLegend finds the rendered legend of fieldset b among its kids:
// the first legend that is not floated or positioned out of flow. It
// moves it first and makes it a block, as its display is blockified.
func (bd *builder) renderedLegend(b *Box, kids []*Box) []*Box {
	for i, k := range kids {
		if k.node == nil || k.node.DataAtom != atom.Legend || !htmlElement(k.node) || k.isFloat() || k.outOfFlow() {
			continue
		}
		switch k.kind {
		case kText, kBr, kReplaced:
			continue
		case kInline:
			bd.blockify(k)
		default:
			if d, ok := strings.CutPrefix(k.st.Display, "inline-"); ok {
				st := *k.st
				st.Display = d
				if d == "block" {
					st.Display = "flow-root"
				}
				k.st = &st
			}
		}
		k.isLegend = true
		b.legend = k
		out := append([]*Box{k}, kids[:i]...)
		return append(out, kids[i+1:]...)
	}
	return kids
}

// firstLetter puts the first letter of the first line of a block, with the
// punctuation around it, in a box with the style of ::first-letter. It
// looks into the inline and in-flow block boxes that the line starts in;
// it returns whether it found the letter or something that ends the
// search, such as an image.
func (bd *builder) firstLetter(kids []*Box, parent *Box, fl *Style) ([]*Box, bool) {
	for i, k := range kids {
		switch k.kind {
		case kText:
			if bd.letterPunct && k.text != "" && unicode.IsSpace([]rune(k.text)[0]) {
				// Punctuation alone is the first letter.
				return kids, true
			}
			if k.st.preserveBreaks() {
				if t := strings.TrimLeft(k.text, " \t"); t != "" && t[0] == '\n' {
					return kids, true // a preserved line break ends the first line
				}
			}
			pre, letter, post, ok := splitFirstLetter(k.text, langOf(k.st))
			onlyPunct := false
			if !ok {
				if strings.TrimSpace(k.text) == "" {
					continue
				}
				// Punctuation that the letter follows in a later text.
				t := strings.TrimLeftFunc(k.text, unicode.IsSpace)
				if strings.IndexFunc(t, func(r rune) bool { return !unicode.IsPunct(r) }) >= 0 {
					return kids, true
				}
				pre, letter, post, onlyPunct = k.text[:len(k.text)-len(t)], t, "", true
			}
			from := k.textOf
			if from == nil && parent.kind == kInline {
				from = parent.st
			}
			if from != nil && bd.letterDecls != nil {
				// It inherits from the element the letter is in, which
				// may be an inline, a block inside the one it is of, or
				// an element without a box (display: contents).
				fl = computeStyle(bd.letterDecls, from, nil)
				fl.finish(from)
			}
			fl = initialLetter(fl, blockStyleOf(parent))
			box := bd.newBox(kindOf(fl), nil, fl)
			box.pseudo = "first-letter"
			t := bd.newBox(kText, nil, bd.textStyle(fl))
			t.text, t.parent = letter, box
			box.kids = []*Box{t}
			box.parent = parent
			bd.fixup(box)
			var repl []*Box
			if pre != "" {
				k2 := *k
				k2.text = pre
				repl = append(repl, &k2)
			}
			repl = append(repl, box)
			if post != "" {
				k.text = post
				repl = append(repl, k)
			}
			out := append(append([]*Box{}, kids[:i]...), repl...)
			if onlyPunct {
				bd.letterPunct = true
				rest, done := bd.firstLetter(kids[i+1:], parent, fl)
				out = append(out, rest...)
				if done {
					bd.letterPunct = false
				}
				return out, done
			}
			bd.letterPunct = false
			return append(out, kids[i+1:]...), true
		case kInline, kBlock:
			if k.st.floats() || k.st.Position == "absolute" || k.st.Position == "fixed" || k.pseudo == "marker" {
				continue // a marker is not part of the first letter
			}
			if k.rubyCol {
				// The letter is in the base of a ruby column.
				b := k.kids[0]
				nk, done := bd.firstLetter(b.kids, b, fl)
				for _, c := range nk {
					c.parent = b
				}
				b.kids = nk
				if done {
					return kids, true
				}
				continue
			}
			if k.kind == kBlock && k.node == nil && k.pseudo == "" && k.st.Display != "block" {
				return kids, true
			}
			if k.st.Display == "inline-block" || k.st.Display == "inline-table" {
				return kids, true
			}
			nk, done := bd.firstLetter(k.kids, k, fl)
			for _, c := range nk {
				c.parent = k
			}
			k.kids = nk
			// The first line is in the first block, which may have none.
			if done || k.kind == kBlock && !bd.letterPunct {
				return kids, true
			}
		default:
			// An image, or a line break that ends the first line.
			return kids, true
		}
	}
	return kids, false
}

// splitFirstLetter splits text in language lang into the white space
// before the first letter, the letter with its punctuation, and the rest.
// In Dutch the digraph IJ is one letter.
func splitFirstLetter(text, lang string) (pre, letter, post string, ok bool) {
	rs := []rune(text)
	i := 0
	// Only white space that collapses comes before it: a line that starts
	// with another space, such as a no-break space, has no first letter.
	for i < len(rs) && strings.ContainsRune(" \t\n\r\f", rs[i]) {
		i++
	}
	start := i
	// Punctuation before it, and the typographic space between them,
	// each with its combining marks.
	for i < len(rs) && (unicode.IsPunct(rs[i]) || i > start && typographicSpace(rs[i], true)) {
		i = graphemeEnd(rs, i)
	}
	// A space is no letter, but a control character such as U+000B is.
	if i >= len(rs) || strings.ContainsRune(" \t\n\r\f", rs[i]) || unicode.In(rs[i], unicode.Zs, unicode.Zl, unicode.Zp) {
		return "", "", "", false
	}
	if l := i; l+1 < len(rs) && (lang == "nl" || strings.HasPrefix(lang, "nl-")) && (rs[l] == 'I' && rs[l+1] == 'J' || rs[l] == 'i' && rs[l+1] == 'j') {
		i++
	}
	i = graphemeEnd(rs, i)
	// Punctuation after it, but for opening punctuation and dashes, which
	// go with what follows; typographic space only before punctuation.
	end := i
	for i < len(rs) {
		r := rs[i]
		if !typographicSpace(r, false) && (!unicode.IsPunct(r) || unicode.In(r, unicode.Ps, unicode.Pd)) {
			break
		}
		i = graphemeEnd(rs, i)
		if unicode.IsPunct(r) {
			end = i
		}
	}
	return string(rs[:start]), string(rs[start:end]), string(rs[end:]), true
}

// typographicSpace tells that r is a space that ::first-letter takes in
// between its letter and punctuation: one of the Zs category but U+0020
// and the ideographic space, and after the letter not a word separator
// such as a no-break space (CSS Pseudo-Elements 4, 2.3).
func typographicSpace(r rune, before bool) bool {
	if r == ' ' || r == 0x3000 || !unicode.Is(unicode.Zs, r) {
		return false
	}
	return before || r != 0xA0
}

// indicLinker tells that r is a virama that joins consonants into one
// grapheme cluster (InCB=Linker in Unicode 15.1).
func indicLinker(r rune) bool {
	switch r {
	case 0x094D, 0x09CD, 0x0ACD, 0x0B4D, 0x0C4D, 0x0D4D:
		return true
	}
	return false
}

// graphemeEnd returns the end of the grapheme cluster that starts at i,
// roughly: with its combining marks, emoji modifiers and joined emoji,
// and a pair of regional indicators as one flag.
func graphemeEnd(rs []rune, i int) int {
	isRI := func(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }
	if isRI(rs[i]) && i+1 < len(rs) && isRI(rs[i+1]) {
		i++
	}
	i++
	for i < len(rs) {
		r := rs[i]
		switch {
		case unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc) || r >= 0x1F3FB && r <= 0x1F3FF || r == 0x0E33 || r == 0x0EB3:
			i++
		case r == 0x200D && i+1 < len(rs):
			i += 2
		case indicLinker(rs[i-1]) && unicode.Is(unicode.Lo, r) && r>>7 == rs[i-1]>>7:
			i++ // a conjunct: a consonant after a virama of its script
		default:
			return i
		}
	}
	return i
}

// children builds the boxes of the children of n, with ::before and
// ::after, and the marker of b when it is a list item.
func (bd *builder) children(n *html.Node, st *Style, ns *nodeStyle, b *Box) []*Box {
	var out []*Box
	if st.Display != "contents" {
		defer bd.counterScope()()
	}
	if st.ContainStyle && st.Display != "contents" {
		// Its subtree, with its pseudo-elements, has counters and quotes
		// of its own: changes inside do not reach the elements after.
		// Without a box it has no containment.
		bd.contain++
		q := bd.quoteDepth
		defer func() { bd.contain, bd.quoteDepth = bd.contain-1, q }()
	}
	if st.containsFixed() {
		bd.transformed++
		defer func() { bd.transformed-- }()
	}
	if st.Ruby != "" && st.Display == "inline" {
		bd.inRuby++
		defer func() { bd.inRuby-- }()
	}
	if b != nil && st.isListItem() {
		// ::marker comes first, before ::before.
		if ms := ns.marker; ms != nil {
			bd.markerStyle(b, n, ms, "marker")
		}
		if st.Display != "list-item" && !st.markerOutside() {
			out = append(out, bd.inlineMarker(b)...)
		}
	}
	bd.scrollMarker(n, ns)
	bd.columnMarkers(n, ns)
	if ns != nil && ns.before != nil {
		out = append(out, bd.pseudoBox(n, ns.before, ns.beforeMarker, "before")...)
	}
	if st.cvHidden && st.Display != "contents" {
		// content-visibility: hidden skips the contents.
	} else if ns != nil && ns.details != nil {
		out = append(out, bd.detailsContent(n, st, ns.details)...)
	} else {
		bd.d.flatChildren(n, func(c *html.Node) {
			out = append(out, bd.build(c, st)...)
		})
	}
	if ns != nil && ns.after != nil {
		out = append(out, bd.pseudoBox(n, ns.after, ns.afterMarker, "after")...)
	}
	return out
}

// detailsContent builds the boxes of the contents of details n with
// style st: its summary, then its ::details-content with the rest.
func (bd *builder) detailsContent(n *html.Node, st *Style, ns *nodeStyle) []*Box {
	summary := detailsSummary(n)
	var out []*Box
	if summary != nil {
		out = bd.build(summary, st)
	}
	dc := ns.st
	if dc.Display == "none" {
		return out
	}
	b := bd.newBox(kindOf(dc), nil, dc)
	b.pseudo = "details-content"
	var kids []*Box
	if !dc.cvHidden || dc.Display == "contents" {
		if ns.before != nil {
			kids = append(kids, bd.pseudoBox(n, ns.before, nil, "details-content::before")...)
		}
		bd.d.flatChildren(n, func(c *html.Node) {
			if c != summary {
				kids = append(kids, bd.build(c, dc)...)
			}
		})
		if ns.after != nil {
			kids = append(kids, bd.pseudoBox(n, ns.after, nil, "details-content::after")...)
		}
	}
	if dc.Display == "contents" {
		return append(out, kids...)
	}
	if ns.firstLine != nil && b.kind != kInline {
		b.firstLine = ns.firstLine
	}
	if ns.firstLetter != nil && b.kind == kBlock {
		bd.letterDecls, bd.letterPunct = ns.letterDecls, false
		kids, _ = bd.firstLetter(kids, b, ns.firstLetter)
	}
	for _, k := range kids {
		k.parent = b
	}
	b.kids = kids
	bd.fixup(b)
	return append(out, b)
}

// markerStyle gives list item b of n the style ms of its ::marker, which
// is pseudo: marker, or before::marker or after::marker for a ::before
// or ::after.
func (bd *builder) markerStyle(b *Box, n *html.Node, ms *Style, pseudo string) {
	b.markerSt = ms
	bd.elem = revKey{n: n, pseudo: pseudo}
	bd.applyCounters(ms)
	switch {
	case ms.ContentNone:
		b.markerKind = markerNone
	case contentGradient(ms) != nil:
		c := *ms
		c.ListImage, c.ListGradient = "", contentGradient(ms)
		b.markerSt, b.markerKind = &c, markerImage
	case len(ms.Content) == 1 && strings.HasPrefix(ms.Content[0], "\x00url:"):
		// An image, drawn as that of list-style-image.
		c := *ms
		c.ListImage, c.ListRes = bd.contentURL(ms.Content[0])
		c.ListGradient = nil
		b.markerSt, b.markerKind = &c, markerImage
	case ms.Content != nil:
		b.markerKind, b.markerStr = markerContent, bd.contentText(n, ms)
	}
}

// contentText returns the text of the content of a pseudo-element of n
// with style st, without images.
func (bd *builder) contentText(n *html.Node, st *Style) string {
	var text strings.Builder
	for _, c := range st.Content {
		switch {
		case strings.HasPrefix(c, "\x00url:"):
		case strings.HasPrefix(c, "\x00"):
			text.WriteString(bd.contentItem(n, st, c))
		default:
			text.WriteString(c)
		}
	}
	return text.String()
}

// contentItem returns the text of a quote, counter or attr() in content.
func (bd *builder) contentItem(n *html.Node, st *Style, c string) string {
	switch {
	case strings.HasPrefix(c, "\x00quote:"):
		return bd.quote(st, strings.TrimPrefix(c, "\x00quote:"))
	case strings.HasPrefix(c, "\x00counter:") || strings.HasPrefix(c, "\x00counters:"):
		kind, rest, _ := strings.Cut(c[1:], ":")
		f := strings.SplitN(rest, "\x00", 3)
		if len(f) == 3 {
			bd.csStyle = st
			defer func() { bd.csStyle = nil }()
			return bd.counterText(f[0], f[1], f[2], kind == "counters")
		}
	case strings.HasPrefix(c, "\x00attr:"):
		name := strings.TrimPrefix(c, "\x00attr:")
		if !bd.d.xml {
			name = asciiLower(name)
		}
		return attrVal(n, name)
	}
	return ""
}

// contentsAsNone tells that display: contents on n is display: none, as
// HTML says for replaced elements, form controls and some others whose
// content is not their children.
func contentsAsNone(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Br, atom.Wbr, atom.Meter, atom.Progress, atom.Canvas, atom.Embed, atom.Object,
		atom.Audio, atom.Iframe, atom.Img, atom.Video, atom.Input, atom.Textarea, atom.Select,
		atom.Frame, atom.Frameset:
		return true
	}
	return false
}

// inlineMarker returns the marker of an inline list item, an inline box
// at the start of its content.
func (bd *builder) inlineMarker(b *Box) []*Box {
	st, t, shape, ok := listMarker(b)
	if !ok {
		return nil
	}
	if shape {
		t = map[string]string{"circle": "◦ ", "square": "▪ ", "disclosure-closed": "► ", "disclosure-open": "▼ "}[b.st.ListType]
		if t == "" {
			t = "• "
		}
	}
	ms := st.inherit() // the list item's own box properties are not the marker's
	if b.markerSt != nil {
		c := *st
		ms = &c
	}
	ms.Display, ms.WSCollapse, ms.NoWrap = "inline", "preserve", true
	m := bd.newBox(kInline, nil, ms)
	m.pseudo = "marker"
	tb := bd.newBox(kText, nil, bd.textStyle(ms))
	tb.text, tb.parent = t, m
	m.kids = []*Box{tb}
	return []*Box{m}
}

// pseudoBox returns the boxes of ::before or ::after of n, which is
// which, with style st and ms that of its ::marker.
func (bd *builder) pseudoBox(n *html.Node, st, ms *Style, which string) []*Box {
	if st.Content == nil || st.Display == "none" {
		return nil
	}
	b := bd.newBox(kindOf(st), nil, st)
	b.pseudo = which
	bd.elem = revKey{n: n, pseudo: which}
	if st.Display != "contents" {
		bd.applyCounters(st) // without a box it sets no counters
		if contentGradient(st) != nil {
			// A gradient replaces the pseudo-element, as an image would.
			r := bd.contentImage(nil, st)
			r.pseudo = which
			return []*Box{r}
		}
	}
	if st.isListItem() {
		b.listNumber = bd.counterValue("list-item")
		b.markerStr, b.markerCustom = bd.customMarker(st, b.listNumber)
		if ms != nil {
			bd.markerStyle(b, n, ms, which+"::marker")
		}
	}
	var text strings.Builder
	for _, c := range st.Content {
		switch {
		case strings.HasPrefix(c, "\x00quote:"), strings.HasPrefix(c, "\x00counter"), strings.HasPrefix(c, "\x00attr:"):
			text.WriteString(bd.contentItem(n, st, c))
		case strings.HasPrefix(c, "\x00url:"), strings.HasPrefix(c, "\x00img:"):
			ist := st.inherit()
			ist.Display = "inline-block"
			var ib *Box
			if strings.HasPrefix(c, "\x00img:") {
				// A gradient among other content: an anonymous replaced
				// element without a natural size, so of the default
				// object size, 300 by 150.
				img, _ := st.parseBgImage(strings.TrimPrefix(c, "\x00img:"), "")
				if img.Gradient == nil {
					continue
				}
				ib = bd.newBox(kReplaced, nil, ist)
				ib.img = &gradientContent{Uniform: image.Uniform{C: color.Transparent}, g: img.Gradient}
				ib.intrW, ib.intrH, ib.noRatio = 300*st.scale, 150*st.scale, true
			} else {
				u, res := bd.contentURL(c)
				img := bd.d.image(u, st)
				if img == nil {
					bd.d.wantImage(u)
					continue
				}
				ib = bd.newBox(kReplaced, nil, ist)
				ib.img, ib.imgURL = img, u
				iw, ih := imageSize(img)
				ib.intrW, ib.intrH = iw*st.scale/res, ih*st.scale/res
			}
			ib.parent = b
			if text.Len() > 0 {
				t := bd.newBox(kText, nil, bd.textStyle(st))
				t.text, t.parent = text.String(), b
				b.kids = append(b.kids, t)
				text.Reset()
			}
			b.kids = append(b.kids, ib)
		default:
			text.WriteString(c)
		}
	}
	if text.Len() > 0 {
		t := bd.newBox(kText, nil, bd.textStyle(st))
		t.text, t.parent = text.String(), b
		b.kids = append(b.kids, t)
	}
	if st.Display == "contents" {
		// Its content is in place of the box.
		return b.kids
	}
	bd.fixup(b)
	return []*Box{b}
}

// contentImage returns the box of element n when content gives it an
// image, which replaces it (CSS Generated Content 3, 1.2), or nil. An
// image that does not load leaves the element as it is.
func (bd *builder) contentImage(n *html.Node, st *Style) *Box {
	if g := contentGradient(st); g != nil {
		// No natural size: the default object size, 300 by 150.
		b := bd.newBox(kReplaced, n, st)
		b.img = &gradientContent{Uniform: image.Uniform{C: color.Transparent}, g: g}
		b.intrW, b.intrH, b.noRatio = 300*st.scale, 150*st.scale, true
		return b
	}
	if len(st.Content) != 1 || !strings.HasPrefix(st.Content[0], "\x00url:") {
		return nil
	}
	u, res := bd.contentURL(st.Content[0])
	img := bd.d.image(u, st)
	if img == nil {
		bd.d.wantImage(u)
		if bd.d.failed[u] {
			// A broken image still replaces the element, without its
			// alt text (which belongs to <img>) and with no size.
			return bd.newBox(kReplaced, n, st)
		}
		return nil
	}
	b := bd.newBox(kReplaced, n, st)
	b.img, b.imgURL = img, u
	if parts := strings.SplitN(st.Content[0], "\x00", 4); len(parts) == 4 {
		if fs, ok := (&Style{scale: st.scale}).parseFilters(parts[3]); ok {
			b.imgFilters = slices.DeleteFunc(fs, func(f Filter) bool { return f.Name == "url" })
		}
	}
	setNatural(b, img, st.scale)
	if res != 1 {
		b.intrW, b.intrH = b.intrW/res, b.intrH/res
	}
	return b
}

// contentGradient returns the gradient that is all of the content of
// st, or nil.
func contentGradient(st *Style) *Gradient {
	if len(st.Content) != 1 || !strings.HasPrefix(st.Content[0], "\x00img:") {
		return nil
	}
	img, _ := st.parseBgImage(strings.TrimPrefix(st.Content[0], "\x00img:"), "")
	return img.Gradient
}

// gradientContent is a gradient that content makes the image of a
// replaced box. It has no natural size: it is drawn at the size of the
// box.
type gradientContent struct {
	image.Uniform
	g *Gradient
}

func (*gradientContent) Bounds() image.Rectangle { return image.Rectangle{} }

// contentURL returns the URL of an image item of content and its
// resolution, which image-set() puts after it, else 1.
func (bd *builder) contentURL(c string) (string, float64) {
	u, r, _ := strings.Cut(strings.TrimPrefix(c, "\x00url:"), "\x00")
	res, err := strconv.ParseFloat(r, 64)
	if err != nil || res <= 0 {
		res = 1
	}
	return resolveURL(bd.d.baseURL, u), res
}

// replaced returns the box of an image or a form control, or nil.
func (bd *builder) replaced(n *html.Node, st *Style) *Box {
	sc := st.scale
	switch n.DataAtom {
	case atom.Img, atom.Image:
		src, density := bd.d.imageSource(n)
		src = WithCORS(src, crossOriginAttr(n))
		img := bd.d.image(src, st)
		if img == nil {
			bd.d.wantImage(src)
			alt := attrVal(n, "alt")
			w, h := st.Width, st.Height
			if src != "" && !bd.d.failed[src] && (!w.Auto || !h.Auto) {
				// Not loaded yet: keep its place.
				b := bd.newBox(kReplaced, n, st)
				return b
			}
			if alt == "" {
				b := bd.newBox(kReplaced, n, st)
				return b
			}
			b := bd.newBox(kInline, n, st)
			if st.Display != "inline" && st.Display != "inline-block" {
				b.kind = kindOf(st)
			} else {
				b.kind = kInline
			}
			t := bd.newBox(kText, nil, bd.textStyle(st))
			t.text, t.parent = alt, b
			b.kids = []*Box{t}
			bd.fixup(b)
			return b
		}
		b := bd.newBox(kReplaced, n, st)
		b.img, b.imgURL = img, src
		setNatural(b, img, sc)
		if density != 1 {
			b.intrW, b.intrH = b.intrW/density, b.intrH/density
		}
		return b
	case atom.Object, atom.Embed:
		switch doc, state := bd.d.frameDoc(n); state {
		case frameLoaded:
			b := bd.newBox(kReplaced, n, st)
			b.frame = doc
			b.intrW, b.intrH = 300*sc, 150*sc
			b.noRatio = true
			return b
		case framePending, frameFailed:
			return nil // the fallback content
		}
		data := attrVal(n, "data")
		if n.DataAtom == atom.Embed {
			data = attrVal(n, "src")
		}
		if data == "" {
			return nil
		}
		u := resolveURL(bd.d.baseURL, data)
		if img := bd.d.image(u, st); img != nil {
			b := bd.newBox(kReplaced, n, st)
			b.img, b.imgURL = img, u
			setNatural(b, img, sc)
			return b
		}
		bd.d.wantImage(u)
		return nil // the fallback content
	case atom.Svg:
		b := bd.newBox(kReplaced, n, st)
		w, _ := strconv.ParseFloat(strings.TrimSuffix(attrVal(n, "width"), "px"), 64)
		h, _ := strconv.ParseFloat(strings.TrimSuffix(attrVal(n, "height"), "px"), 64)
		// The aspect ratio comes from the viewBox, or a width and height.
		// A viewBox with an error, or of no size, gives none.
		vb := strings.Fields(strings.ReplaceAll(attrVal(n, "viewBox"), ",", " "))
		b.noRatio = (w == 0 || h == 0) && !(len(vb) == 4 && svgNum(vb[2]) > 0 && svgNum(vb[3]) > 0)
		if w == 0 || h == 0 {
			if f := strings.Fields(strings.ReplaceAll(attrVal(n, "viewBox"), ",", " ")); len(f) == 4 {
				vw, _ := strconv.ParseFloat(f[2], 64)
				vh, _ := strconv.ParseFloat(f[3], 64)
				if w == 0 && h == 0 && vw > 0 && vh > 0 {
					// The viewBox gives only the ratio: without a
					// natural width it fills the line, as an SVG image
					// with a percentage width does.
					b.fillW = true
					w, h = 300, 300*vh/vw
				} else if w == 0 && h > 0 && vh > 0 {
					w = h * vw / vh
				} else if h == 0 && w > 0 && vw > 0 {
					h = w * vh / vw
				}
			}
		}
		if w == 0 && h == 0 && !b.fillW && st.AspectRatio > 0 {
			// Without a natural size, aspect-ratio gives the ratio
			// that a viewBox would.
			b.fillW = true
			w, h = 300, 300/st.AspectRatio
		}
		// Without a size or a viewBox, the default size of replaced
		// elements, as in browsers.
		if w == 0 {
			w = 300
		}
		if h == 0 && !strings.HasSuffix(attrVal(n, "height"), "%") {
			h = 150
		}
		b.intrW, b.intrH = w*sc, h*sc
		return b
	case atom.Iframe, atom.Video, atom.Canvas, atom.Audio:
		b := bd.newBox(kReplaced, n, st)
		b.intrW, b.intrH = 300*sc, 150*sc
		if n.DataAtom == atom.Canvas {
			// Its attributes give its natural size.
			if v, err := strconv.Atoi(strings.TrimSpace(attrVal(n, "width"))); err == nil && v >= 0 {
				b.intrW = float64(v) * sc
			}
			if v, err := strconv.Atoi(strings.TrimSpace(attrVal(n, "height"))); err == nil && v >= 0 {
				b.intrH = float64(v) * sc
			}
			b.img = bd.d.canvases[n]
		}
		// Without data a video has the default size but no ratio, nor
		// have the controls of audio.
		b.noRatio = n.DataAtom == atom.Iframe || n.DataAtom == atom.Video || n.DataAtom == atom.Audio
		if n.DataAtom == atom.Audio {
			b.intrH = 54 * sc
		}
		if n.DataAtom == atom.Video {
			if p := attrVal(n, "poster"); p != "" {
				u := resolveURL(bd.d.baseURL, p)
				if img := bd.d.image(u, st); img != nil {
					// The poster gives its natural size.
					b.img, b.imgURL = img, u
					setNatural(b, img, sc)
					b.noRatio = false
				} else {
					bd.d.wantImage(u)
				}
			}
		}
		if n.DataAtom == atom.Iframe {
			b.frame, _ = bd.d.frameDoc(n)
		}
		return b
	case atom.Frameset:
		// It fills the viewport with its frames, see paintFrameset.
		b := bd.newBox(kReplaced, n, st)
		b.intrW, b.intrH = st.vw, st.vh
		b.noRatio = true
		return b
	case atom.Meter, atom.Progress:
		// A bar 5em or 10em wide and 1em high, with the part that its
		// value fills.
		b := bd.newBox(kReplaced, n, st)
		b.isGauge = true
		b.intrW, b.intrH = 5*st.FontSize, st.FontSize
		if n.DataAtom == atom.Progress {
			b.intrW = 10 * st.FontSize
		}
		b.noRatio = true
		b.gauge, b.gaugeColor = gaugeValue(n)
		return b
	case atom.Input:
		t := strings.ToLower(attrVal(n, "type"))
		b := bd.newBox(kReplaced, n, st)
		switch t {
		case "hidden":
			return nil
		case "checkbox", "radio":
			if st.AppearanceNone {
				// Without its native look it is an element like any
				// other, with ::before and ::after.
				return nil
			}
			b.ctl = CtlCheckbox
			if t == "radio" {
				b.ctl = CtlRadio
			}
			b.intrW, b.intrH = 13*sc, 13*sc
			if _, ok := getAttr(n, "switch"); ok && t == "checkbox" {
				// A switch: longer in its inline direction, which the
				// width is in the frame of its writing mode.
				b.isSwitch = true
				b.intrW = 22 * sc
			}
			b.noRatio = true // a natural size, not a ratio
		case "submit", "reset", "button":
			return nil // built as a button with a text child
		case "image":
			b.ctl = CtlSubmit
			src := resolveURL(bd.d.baseURL, attrVal(n, "src"))
			if img := bd.d.image(src, st); img != nil {
				b.img, b.imgURL = img, src
				iw, ih := imageSize(img)
				b.intrW, b.intrH = iw*sc, ih*sc
			} else {
				bd.d.wantImage(src)
				if alt := attrVal(n, "alt"); alt != "" && (src == "" || bd.d.failed[src]) {
					// Without its image it shows its alternative
					// text, as an img does, in the display it has.
					k := bd.newBox(kindOf(st), n, st)
					t := bd.newBox(kText, nil, bd.textStyle(st))
					t.text, t.parent = alt, k
					k.kids = []*Box{t}
					bd.fixup(k)
					return k
				}
				b.intrW, b.intrH = 20*sc, 20*sc
			}
		case "file":
			b.ctl = CtlFile
			b.ctlText = "(not supported)"
			b.intrW, b.intrH = 200*sc, 21*sc
		case "password":
			b.ctl = CtlPassword
			b.ctlText = strings.Repeat("•", len([]rune(bd.d.inputValue(n))))
		case "range":
			// A slider 129px wide, as in browsers.
			b.ctl = CtlRange
			b.gauge = bd.d.rangeFill(n)
			b.intrW = 129 * sc
		case "color", "date", "time", "datetime-local", "month", "week":
			b.ctl = CtlText
			b.ctlText = bd.d.inputValue(n)
		default:
			b.ctl = CtlText
			b.ctlText = bd.d.inputValue(n)
		}
		if b.ctl == CtlText || b.ctl == CtlPassword {
			// The natural width of the content box, 20 characters by
			// default.
			b.intrW = 145 * sc
			if v, ok := css.Number(attrVal(n, "size")); ok && v > 0 {
				b.intrW = v * 7 * sc
			} else if v, ok := numberFieldSize(n); ok && t == "number" {
				b.intrW = float64(v) * 7 * sc
			}
		}
		return b
	case atom.Textarea:
		b := bd.newBox(kReplaced, n, st)
		b.ctl = CtlTextArea
		b.ctlText = bd.d.inputValue(n)
		// The natural width of the content box: 20 columns by default.
		// Its height, of 2 rows by default, takes its line height in
		// layout.
		b.intrW, b.intrH, b.noRatio = 174*sc, 2, true
		if v, ok := htmlNonNegative(attrVal(n, "cols")); ok && v > 0 {
			b.intrW = float64(v*8+14) * sc
		}
		if v, ok := htmlNonNegative(attrVal(n, "rows")); ok && v > 0 {
			b.intrH = float64(v)
		}
		return b
	case atom.Select:
		b := bd.newBox(kReplaced, n, st)
		b.ctl = CtlSelect
		// The options that are not rendered do not show, nor size it.
		opts := slices.DeleteFunc(bd.d.Options(n), func(o Option) bool {
			ns := bd.styles[o.Node]
			return ns == nil || ns.st.Display == "none"
		})
		longest := ""
		for _, o := range opts {
			if len(o.Label) > len(longest) {
				longest = o.Label
			}
			if o.Selected {
				b.ctlText = o.Label
			}
		}
		if b.ctlText == "" && len(opts) > 0 {
			b.ctlText = opts[0].Label
		}
		if st.TextTransform != "" && st.TextTransform != "none" {
			b.ctlText, longest = transform(b.ctlText, st, false), transform(longest, st, false)
		}
		b.imgURL = longest // measured in layout
		if _, multi := getAttr(n, "multiple"); multi || selectSize(n) > 1 {
			// A list box shows its absolutely positioned descendants,
			// which it can be the containing block of.
			b.kids = bd.selectAbs(n, st)
			for _, k := range b.kids {
				k.parent = b
			}
		}
		return b
	}
	return nil
}

// selectAbs builds the boxes of the absolutely positioned descendants of
// the select n with style st.
func (bd *builder) selectAbs(n *html.Node, st *Style) []*Box {
	var out []*Box
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || c.DataAtom == atom.Select || c.DataAtom == atom.Datalist {
			continue
		}
		ns := bd.styles[c]
		if ns == nil || ns.st.Display == "none" {
			continue
		}
		if ns.st.outOfFlow() {
			out = append(out, bd.build(c, st)...)
		} else if !isVoid(c) {
			out = append(out, bd.selectAbs(c, ns.st)...)
		}
	}
	return out
}

// selectSize returns the size attribute of a select, 0 when it has none.
func selectSize(n *html.Node) int {
	if v, ok := htmlNonNegative(attrVal(n, "size")); ok {
		return v
	}
	return 0
}

// textStyle is the style of the text in an element: the inherited
// properties only.
func textStyle(parent *Style) *Style {
	st := parent.inherit()
	st.Display = "inline"
	return st
}

// Option is an option of a select element.
type Option struct {
	Node     *html.Node
	Label    string
	Value    string
	Selected bool
	Disabled bool
}

// SelectOptions returns the options of a select element: its option
// descendants, as HTML lists them.
func SelectOptions(sel *html.Node) []Option {
	return selectOptions(sel, func(n *html.Node) bool {
		_, ok := getAttr(n, "selected")
		return ok
	})
}

// selectOptions returns the options of a select element, with the
// selectedness that selected gives.
func selectOptions(sel *html.Node, selected func(*html.Node) bool) []Option {
	var out []Option
	var walk func(n *html.Node, inGroup bool)
	walk = func(n *html.Node, inGroup bool) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			switch {
			case c.DataAtom == atom.Option:
				// The label attribute unless it is empty, else the text,
				// which is the value without a value attribute too.
				text := strings.Join(strings.Fields(textContent(c)), " ")
				label := text
				if l := attrVal(c, "label"); l != "" {
					label = l
				}
				val, ok := getAttr(c, "value")
				if !ok {
					val = text
				}
				_, disabled := getAttr(c, "disabled")
				out = append(out, Option{Node: c, Label: label, Value: val, Selected: selected(c), Disabled: disabled})
			case c.DataAtom == atom.Select || c.DataAtom == atom.Datalist || c.DataAtom == atom.Hr || c.Data == "selectedcontent":
				// Not the options in these, nor in options.
			case c.DataAtom == atom.Optgroup:
				if !inGroup {
					walk(c, true) // but not those of an optgroup in an optgroup
				}
			default:
				walk(c, inGroup)
			}
		}
	}
	walk(sel, false)
	// Only the last selected option counts in a single select.
	if _, multi := getAttr(sel, "multiple"); !multi {
		last := -1
		for i := range out {
			if out[i].Selected {
				last = i
			}
		}
		for i := range out {
			out[i].Selected = i == last
		}
	}
	return out
}

func textContent(n *html.Node) string {
	var b strings.Builder
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// fixup makes the children of b fit its kind: block containers get either
// only block-level or only inline-level children, table parts get the
// missing table boxes around them, and flex containers get blocks.
// runIns gives the run-in boxes among the children of block container b
// their place, as CSS 2.1 does: one that holds only inline content and
// is followed by a block, past white space and out-of-flow boxes, becomes
// the first inline box of that block, and its clear applies to that
// block. A replaced run-in runs in as an atomic inline. Else it stays a
// block.
func (bd *builder) runIns(b *Box) {
	isRunIn := func(k *Box) bool {
		return (k.kind == kBlock || k.kind == kReplaced) && k.st.RunIn && k.st.Display == "block" && !k.outOfFlow() && !k.isFloat()
	}
	if !slices.ContainsFunc(b.kids, isRunIn) {
		return
	}
	var kids []*Box
	for i, k := range b.kids {
		if !isRunIn(k) || k.kind == kBlock && !k.inlineFC && len(k.kids) > 0 {
			kids = append(kids, k)
			continue
		}
		var next *Box
		for _, c := range b.kids[i+1:] {
			if !c.whitespaceOnly() && !c.outOfFlow() && !c.isFloat() {
				next = c
				break
			}
		}
		if next == nil || next.kind != kBlock || next.st.Display != "block" && next.st.Display != "list-item" || next.st.RunIn || next.ctl != CtlNone {
			kids = append(kids, k)
			continue
		}
		st := *k.st
		st.Display = "inline"
		if c := st.Clear; c != "none" {
			nst := *next.st
			switch nst.Clear {
			case "none", c:
				nst.Clear = c
			default:
				nst.Clear = "both"
			}
			next.st = &nst
			st.Clear = "none"
		}
		k.st, k.inlineFC = &st, false
		if k.kind == kBlock {
			k.kind = kInline
		}
		bd.runInto(next, k)
	}
	b.kids = kids
}

// runInto puts run-in box k at the start of the inline content of block
// b.
func (bd *builder) runInto(b, k *Box) {
	if b.inlineFC || len(b.kids) == 0 {
		k.parent = b
		b.kids = append([]*Box{k}, b.kids...)
		b.inlineFC = true
		return
	}
	// Before blocks it is in an anonymous block of its own.
	a := bd.anonBlock(b, []*Box{k})
	a.inlineFC = true
	k.parent = a
	b.kids = append([]*Box{a}, b.kids...)
}

func (bd *builder) fixup(b *Box) {
	switch b.kind {
	case kText, kBr, kReplaced:
		return
	case kTable:
		bd.fixTable(b)
		return
	case kRowGroup:
		bd.fixRows(b)
		return
	case kRow:
		bd.fixRow(b)
		return
	case kFlex, kGrid:
		var kids []*Box
		var run []*Box
		flush := func() {
			if len(run) == 0 {
				return
			}
			// Text of white space only is not rendered, also when
			// white-space preserves it.
			allWS := true
			for _, k := range run {
				if !k.blankText() {
					allWS = false
				}
			}
			if !allWS {
				kids = append(kids, bd.anonBlock(b, run))
			}
			run = nil
		}
		for _, k := range b.kids {
			if k.blockInside {
				bd.blockify(k)
			}
			if k.kind == kText || k.kind == kBr || k.kind == kInline && !k.outOfFlow() && !k.isFloat() {
				run = append(run, k)
				continue
			}
			flush()
			kids = append(kids, k)
		}
		flush()
		b.kids = kids
		return
	case kInline:
		bd.wrapMisparented(b)
		// Table parts in an inline go into an inline-table.
		bd.wrapTableParts(b)
		// An inline that holds blocks is split around them by the block
		// container it is in.
		b.kids = splitInlines(b.kids)
		for _, k := range b.kids {
			if isBlockInInline(k) {
				b.blockInside = true
				break
			}
		}
		if b.st.Ruby == "ruby" && !b.blockInside {
			bd.fixRuby(b)
		}
		return
	}
	bd.runIns(b)
	bd.wrapMisparented(b)
	b.kids = splitInlines(b.kids)
	bd.wrapTableParts(b)
	// A block container.
	hasBlock, hasInline := false, false
	for _, k := range b.kids {
		switch {
		case k.outOfFlow() || k.isFloat():
		case k.isInlineLevel():
			if !k.whitespaceOnly() {
				hasInline = true
			}
		default:
			hasBlock = true
		}
	}
	if !hasBlock {
		b.inlineFC = true
		return
	}
	if !hasInline {
		var kids []*Box
		for _, k := range b.kids {
			if k.isInlineLevel() {
				continue // white space between blocks
			}
			kids = append(kids, k)
		}
		b.kids = kids
		bd.insideMarker(b)
		return
	}
	var kids, run []*Box
	flush := func() {
		hasContent := false
		for _, k := range run {
			if k.isInlineLevel() && !k.whitespaceOnly() {
				hasContent = true
			}
		}
		if hasContent {
			kids = append(kids, bd.anonBlock(b, run))
		} else {
			for _, k := range run {
				if !k.isInlineLevel() {
					kids = append(kids, k)
				}
			}
		}
		run = nil
	}
	for _, k := range b.kids {
		if k.isInlineLevel() || k.outOfFlow() || k.isFloat() {
			run = append(run, k)
			continue
		}
		flush()
		kids = append(kids, k)
	}
	flush()
	b.kids = kids
	bd.insideMarker(b)
}

// insideMarker gives the inside marker of a list item that holds blocks to
// its first line: that of the anonymous block its first inline content is
// in, or a new one before its first block.
func (bd *builder) insideMarker(b *Box) {
	if b.st.Display != "list-item" || b.st.ListPos != "inside" || !hasMarker(b) {
		return
	}
	for i, k := range b.kids {
		if k.outOfFlow() || k.isFloat() {
			continue
		}
		if k.node == nil && k.kind == kBlock && k.inlineFC {
			k.markerOf = b
			return
		}
		a := bd.anonBlock(b, nil)
		a.inlineFC = true
		a.markerOf = b
		b.kids = append(b.kids[:i], append([]*Box{a}, b.kids[i:]...)...)
		return
	}
}

func (bd *builder) anonBlock(parent *Box, kids []*Box) *Box {
	st := parent.st.inherit()
	st.Display = "block"
	if parent.kind == kBlock {
		// The unicode-bidi of a block container is for all its lines.
		st.UnicodeBidi = parent.st.UnicodeBidi
	}
	a := bd.newBox(kBlock, nil, st)
	a.parent = parent
	a.kids = kids
	for _, k := range kids {
		k.parent = a
	}
	a.inlineFC = true
	return a
}

func isBlockInInline(k *Box) bool {
	return !k.isInlineLevel() && !k.outOfFlow() && !k.isFloat()
}

// blockify makes an inline that holds blocks a block, where it is not
// split: in a flex or grid container.
func (bd *builder) blockify(b *Box) {
	st := *b.st
	st.Display = "block"
	b.st = &st
	b.kind = kBlock
	b.fromInline = true
	b.blockInside = false
	bd.fixup(b)
}

// splitInlines replaces each inline among kids that holds blocks by the
// pieces of it (CSS 2 9.2.1.1): the inline content before a block in an
// inline box with its style, the block, the content after it in another.
// The left edge of the inline is on the first piece, the right edge on
// the last.
func splitInlines(kids []*Box) []*Box {
	split := false
	for _, k := range kids {
		if k.blockInside {
			split = true
			break
		}
	}
	if !split {
		return kids
	}
	var out []*Box
	for _, k := range kids {
		if !k.blockInside {
			out = append(out, k)
			continue
		}
		var pieces []*Box
		var run []*Box
		piece := func() {
			c := &Box{kind: kInline, node: k.node, st: k.st, cssHeight: -1, colSpan: 1, rowSpan: 1, kids: run}
			c.noStart, c.noEnd = k.noStart || len(pieces) > 0, true
			for _, r := range run {
				r.parent = c
			}
			pieces = append(pieces, c)
			run = nil
		}
		for _, c := range k.kids {
			if isBlockInInline(c) {
				piece()
				// The block moves and stacks with a relatively positioned
				// inline it is in.
				if (k.st.Position == "relative" || k.st.Position == "sticky") && c.st.Position == "static" {
					st := *c.st
					st.Position, st.Sticky = k.st.Position, k.st.Sticky
					st.Top, st.Right, st.Bottom, st.Left = k.st.Top, k.st.Right, k.st.Bottom, k.st.Left
					st.ZIndex, st.ZAuto = k.st.ZIndex, k.st.ZAuto
					c.st = &st
					c.relOf = pieces[0]
				} else if k.st.Position == "relative" {
					// A positioned block moves with it in an anonymous
					// block that does.
					st := k.st.inherit()
					st.Display, st.Position, st.Sticky = "block", "relative", k.st.Sticky
					st.Top, st.Right, st.Bottom, st.Left = k.st.Top, k.st.Right, k.st.Bottom, k.st.Left
					st.ZIndex, st.ZAuto = k.st.ZIndex, k.st.ZAuto
					w := &Box{kind: kBlock, st: st, cssHeight: -1, colSpan: 1, rowSpan: 1, kids: []*Box{c}, relOf: pieces[0]}
					c.parent, c = w, w
				}
				// It fades and is filtered with the inline too.
				if k.st.grouped() {
					st := *c.st
					st.Opacity *= k.st.Opacity
					if k.st.Filtered {
						st.Filtered = true
						st.Filters = append(slices.Clip(st.Filters), usedFilters(k.st)...)
					}
					// And masked, with its own box.
					if k.st.Mask && !st.Mask {
						st.Mask, st.Masks = true, k.st.Masks
					}
					if k.st.ClipPath != nil && st.ClipPath == nil {
						st.ClipPath = k.st.ClipPath
					}
					c.st = &st
				}
				pieces = append(pieces, c)
				continue
			}
			run = append(run, c)
		}
		piece()
		pieces[len(pieces)-1].noEnd = k.noEnd
		out = append(out, pieces...)
	}
	return out
}

func isTablePart(k *Box) bool {
	if k.outOfFlow() || k.isFloat() {
		return false
	}
	switch k.st.Display {
	case "table-row", "table-row-group", "table-header-group", "table-footer-group", "table-cell", "table-column", "table-column-group", "table-caption":
		return true
	}
	return false
}

// wrapTableParts puts rows and cells found outside a table into an
// anonymous table.
func (bd *builder) wrapTableParts(b *Box) {
	switch b.st.Display {
	case "table-column-group", "table-column":
		return // its columns are in place
	}
	found := false
	for _, k := range b.kids {
		if isTablePart(k) {
			found = true
			break
		}
	}
	if !found {
		return
	}
	var kids, run []*Box
	flush := func() {
		if len(run) == 0 {
			return
		}
		// White space only goes into the table between two of its parts.
		var tail []*Box
		for len(run) > 0 && run[len(run)-1].whitespaceOnly() {
			tail = append([]*Box{run[len(run)-1]}, tail...)
			run = run[:len(run)-1]
		}
		defer func() { kids = append(kids, tail...) }()
		st := b.st.inherit()
		st.Display = "table"
		if b.kind == kInline || b.st.RunIn {
			st.Display = "inline-table"
		}
		st.BorderSpacing, st.BorderSpacingV = 0, 0
		t := bd.newBox(kTable, nil, st)
		t.parent = b
		t.kids = run
		for _, k := range run {
			k.parent = t
		}
		bd.fixTable(t)
		kids = append(kids, t)
		run = nil
	}
	for _, k := range b.kids {
		if isTablePart(k) || len(run) > 0 && k.whitespaceOnly() {
			run = append(run, k)
			continue
		}
		flush()
		kids = append(kids, k)
	}
	flush()
	b.kids = kids
}

func (bd *builder) fixTable(t *Box) {
	var kids, cells []*Box
	flushCells := func() {
		if len(cells) == 0 {
			return
		}
		st := t.st.inherit()
		st.Display = "table-row"
		r := bd.newBox(kRow, nil, st)
		r.parent, r.kids = t, cells
		for _, c := range cells {
			c.parent = r
		}
		bd.fixRow(r)
		kids = append(kids, r)
		cells = nil
	}
	drop := blankBetweenParts(t.kids)
	for _, k := range t.kids {
		switch {
		case drop[k]:
		case k.kind == kRowGroup || k.kind == kRow || k.st.Display == "table-caption" || k.st.Display == "table-column" || k.st.Display == "table-column-group":
			flushCells()
			kids = append(kids, k)
		case k.outOfFlow():
			kids = append(kids, k)
		default:
			cells = append(cells, k)
		}
	}
	flushCells()
	t.kids = kids
}

// blankBetweenParts returns the blank text among the children of a table
// or row group that is dropped: what has table parts, or no box, on both
// sides. Between other boxes, which go into an anonymous cell, it stays.
func blankBetweenParts(kids []*Box) map[*Box]bool {
	drop := map[*Box]bool{}
	part := func(k *Box) bool {
		return isTablePart(k) || k.st.Display == "table-caption" || k.outOfFlow()
	}
	for i := 0; i < len(kids); i++ {
		if !kids[i].blankText() {
			continue
		}
		j := i
		for j < len(kids) && kids[j].blankText() {
			j++
		}
		if (i == 0 || part(kids[i-1])) && (j == len(kids) || part(kids[j])) {
			for _, k := range kids[i:j] {
				drop[k] = true
			}
		}
		i = j - 1
	}
	return drop
}

func (bd *builder) fixRows(g *Box) {
	var kids, cells []*Box
	flush := func() {
		if len(cells) == 0 {
			return
		}
		st := g.st.inherit()
		st.Display = "table-row"
		r := bd.newBox(kRow, nil, st)
		r.parent, r.kids = g, cells
		for _, c := range cells {
			c.parent = r
		}
		bd.fixRow(r)
		kids = append(kids, r)
		cells = nil
	}
	drop := blankBetweenParts(g.kids)
	for _, k := range g.kids {
		switch {
		case drop[k]:
		case k.kind == kRow:
			flush()
			kids = append(kids, k)
		default:
			cells = append(cells, k)
		}
	}
	flush()
	g.kids = kids
}

func (bd *builder) fixRow(r *Box) {
	var kids, run []*Box
	flush := func() {
		if len(run) == 0 {
			return
		}
		st := r.st.inherit()
		st.Display = "table-cell"
		c := bd.newBox(kBlock, nil, st)
		c.parent, c.kids = r, run
		for _, k := range run {
			k.parent = c
		}
		bd.fixup(c)
		kids = append(kids, c)
		run = nil
	}
	isCell := func(k *Box) bool { return k.st.Display == "table-cell" && !k.outOfFlow() }
	// Blank text between cells, or between a cell and the end of the row,
	// is dropped even when its white space is preserved.
	dropped := map[*Box]bool{}
	for i := 0; i < len(r.kids); i++ {
		if !r.kids[i].blankText() {
			continue
		}
		j := i
		for j < len(r.kids) && r.kids[j].blankText() {
			j++
		}
		if (i == 0 || isCell(r.kids[i-1])) && (j == len(r.kids) || isCell(r.kids[j])) {
			for _, k := range r.kids[i:j] {
				dropped[k] = true
			}
		}
		i = j - 1
	}
	for _, k := range r.kids {
		switch {
		case dropped[k]:
		case isCell(k):
			flush()
			kids = append(kids, k)
		case k.whitespaceOnly() && len(run) == 0:
		default:
			run = append(run, k)
		}
	}
	flush()
	r.kids = kids
}

var _ = css.Auto

// additiveSymbols are the additive counter styles of CSS Counter Styles,
// greatest weight first.
var additiveSymbols = map[string]struct {
	max     int
	weights []int
	symbols string
}{
	"armenian": {9999, []int{9000, 8000, 7000, 6000, 5000, 4000, 3000, 2000, 1000, 900, 800, 700, 600, 500, 400, 300, 200, 100, 90, 80, 70, 60, 50, 40, 30, 20, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1},
		"ՔՓՒՑՐՏՎՍՌՋՊՉՈՇՆՅՄՃՂՁՀԿԾԽԼԻԺԹԸԷԶԵԴԳԲԱ"},
	"lower-armenian": {9999, []int{9000, 8000, 7000, 6000, 5000, 4000, 3000, 2000, 1000, 900, 800, 700, 600, 500, 400, 300, 200, 100, 90, 80, 70, 60, 50, 40, 30, 20, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1},
		"քփւցրտվսռջպչոշնյմճղձհկծխլիժթըէզեդգբա"},
	"georgian": {19999, []int{10000, 9000, 8000, 7000, 6000, 5000, 4000, 3000, 2000, 1000, 900, 800, 700, 600, 500, 400, 300, 200, 100, 90, 80, 70, 60, 50, 40, 30, 20, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1},
		"ჵჰჯჴხჭწძცჩშყღქფჳტსრჟპოჲნმლკითჱზვედგბა"},
}

// additive formats n in an additive counter style, or returns "" when n is
// out of its range.
func additive(n int, style string) string {
	if style == "upper-armenian" {
		style = "armenian"
	}
	a := additiveSymbols[style]
	if n < 1 || n > a.max {
		return ""
	}
	syms := []rune(a.symbols)
	var b strings.Builder
	for i, w := range a.weights {
		for ; n >= w; n -= w {
			b.WriteRune(syms[i])
		}
	}
	return b.String()
}

// gaugeValue returns how far meter or progress bar n is filled, from 0
// to 1, and its color, as the HTML standard says; an indeterminate
// progress bar returns -1.
func gaugeValue(n *html.Node) (float64, css.Color) {
	attr := func(name string, def float64) float64 {
		if v, ok := htmlFloat(attrVal(n, name)); ok {
			return v
		}
		return def
	}
	if n.DataAtom == atom.Progress {
		accent := css.Color{R: 0x00, G: 0x75, B: 0xff, A: 255}
		if _, ok := getAttr(n, "value"); !ok {
			return -1, accent
		}
		mx := attr("max", 1)
		if mx <= 0 {
			mx = 1
		}
		v := min(max(attr("value", 0), 0), mx)
		return v / mx, accent
	}
	lo := attr("min", 0)
	hi := max(attr("max", 1), lo)
	v := min(max(attr("value", 0), lo), hi)
	low := min(max(attr("low", lo), lo), hi)
	high := min(max(attr("high", hi), low), hi)
	opt := min(max(attr("optimum", (lo+hi)/2), lo), hi)
	var good, okay, bad = css.Color{R: 0x10, G: 0x7c, B: 0x10, A: 255}, css.Color{R: 0xff, G: 0xb9, B: 0x00, A: 255}, css.Color{R: 0xd8, G: 0x3b, B: 0x01, A: 255}
	// The region of the value relative to that of the optimum: the
	// same, next to it, or two regions away.
	region := func(x float64) int {
		switch {
		case x < low:
			return 0
		case x > high:
			return 2
		}
		return 1
	}
	c := good
	switch d := region(v) - region(opt); {
	case d == 1 || d == -1:
		c = okay
	case d != 0:
		c = bad
	}
	f := 0.0
	if hi > lo {
		f = (v - lo) / (hi - lo)
	}
	return f, c
}

// numberFieldSize returns how many characters wide a number field is
// when its min and max are numbers and its step is not any: as wide as
// the widest of them and the step, the digits before and after the
// decimal point apart, as in browsers.
func numberFieldSize(n *html.Node) (int, bool) {
	step := strings.TrimSpace(attrVal(n, "step"))
	if strings.EqualFold(step, "any") {
		return 0, false
	}
	lo, ok1 := htmlFloat(attrVal(n, "min"))
	hi, ok2 := htmlFloat(attrVal(n, "max"))
	if !ok1 || !ok2 {
		return 0, false
	}
	st, ok := htmlFloat(step)
	if !ok || st <= 0 {
		st = 1
	}
	before, after := 0, 0
	for _, v := range []float64{lo, hi, st} {
		s := strconv.FormatFloat(math.Abs(v), 'f', -1, 64)
		b, a := len(s), 0
		if i := strings.IndexByte(s, '.'); i >= 0 {
			b, a = i, len(s)-i
		}
		if v < 0 {
			b++
		}
		before, after = max(before, b), max(after, a)
	}
	return before + after, true
}
