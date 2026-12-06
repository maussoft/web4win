package engine

import (
	"image"
	"strconv"
	"strings"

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
)

// Box is a node of the box tree. Positions are those of the content box,
// in page coordinates.
type Box struct {
	kind   boxKind
	node   *html.Node // nil for anonymous boxes
	st     *Style
	parent *Box
	kids   []*Box
	text   string // kText
	pseudo string

	img        image.Image
	imgURL     string
	intrW      float64 // intrinsic size of a replaced box, in device pixels
	intrH      float64
	ctl        ControlKind
	ctlText    string // text drawn in a control
	listNumber int

	// Layout results.
	x, y, w, h float64
	m, b, p    [4]float64
	lines      []*line
	inlineFC   bool   // the children are laid out in lines
	absKids    []*Box // absolutely positioned boxes positioned against this one
	staticX    float64
	staticY    float64
	floatList  *floats
	baseline   float64 // of the first line, for inline-block and table cells
	hasBase    bool
	lastBase   float64
	markerOp   []Op
	through    bool    // an empty block that its margins collapsed through
	throughY   float64 // where those margins start
	spanRects  []Rect  // inline boxes: the rectangles of their fragments
	minW, maxW float64
	intrDone   bool
	colSpan    int
	rowSpan    int
	cssHeight  float64 // a definite content height, -1 when auto
	colWidths  []float64
	grid       *tableGrid
	placed     bool // a float or positioned box that was placed already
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

func (b *Box) isFloat() bool { return b.st.floats() }

func (b *Box) whitespaceOnly() bool {
	if b.kind != kText {
		return false
	}
	ws := b.st.WhiteSpace
	if ws == "pre" || ws == "pre-wrap" || ws == "break-spaces" {
		return false
	}
	if ws == "pre-line" && strings.Contains(b.text, "\n") {
		return false
	}
	return strings.TrimLeft(b.text, " \t\n\r\f") == ""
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
	d       *Document
	styles  map[*html.Node]*nodeStyle
	counter []int
}

type nodeStyle struct {
	st            *Style
	before, after *Style
}

func (bd *builder) newBox(kind boxKind, n *html.Node, st *Style) *Box {
	return &Box{kind: kind, node: n, st: st, cssHeight: -1, colSpan: 1, rowSpan: 1}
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
	switch n.Type {
	case html.TextNode:
		if n.Data == "" {
			return nil
		}
		b := bd.newBox(kText, nil, textStyle(parent))
		b.text = n.Data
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
	if st.Display == "contents" {
		return bd.children(n, st, ns)
	}
	if n.DataAtom == atom.Br {
		b := bd.newBox(kBr, n, st)
		return []*Box{b}
	}
	if b := bd.replaced(n, st); b != nil {
		return []*Box{b}
	}
	b := bd.newBox(kindOf(st), n, st)
	if n.DataAtom == atom.Td || n.DataAtom == atom.Th {
		if v, err := strconv.Atoi(strings.TrimSpace(attrVal(n, "colspan"))); err == nil && v > 1 {
			b.colSpan = min(v, 1000)
		}
		if v, err := strconv.Atoi(strings.TrimSpace(attrVal(n, "rowspan"))); err == nil && v > 1 {
			b.rowSpan = min(v, 1000)
		}
	}
	if b.kind == kInline && n.DataAtom == atom.A {
		// Nothing special; links are found through the DOM when painting.
	}
	if st.Display == "list-item" {
		b.listNumber = bd.listNumber(n)
	}
	kids := bd.children(n, st, ns)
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
			}
		}
	}
	for _, k := range kids {
		k.parent = b
	}
	b.kids = kids
	bd.fixup(b)
	return []*Box{b}
}

func (bd *builder) listNumber(n *html.Node) int {
	if v, err := strconv.Atoi(strings.TrimSpace(attrVal(n, "value"))); err == nil {
		return v
	}
	num := 1
	if p := n.Parent; p != nil && p.DataAtom == atom.Ol {
		if v, err := strconv.Atoi(strings.TrimSpace(attrVal(p, "start"))); err == nil {
			num = v
		}
	}
	for s := n.PrevSibling; s != nil; s = s.PrevSibling {
		if s.Type != html.ElementNode {
			continue
		}
		if ns := bd.styles[s]; ns != nil && ns.st.Display == "list-item" {
			if v, err := strconv.Atoi(strings.TrimSpace(attrVal(s, "value"))); err == nil {
				return v + num
			}
			num++
		}
	}
	return num
}

// children builds the boxes of the children of n, with ::before and
// ::after.
func (bd *builder) children(n *html.Node, st *Style, ns *nodeStyle) []*Box {
	var out []*Box
	if ns != nil && ns.before != nil {
		out = append(out, bd.pseudoBox(n, ns.before, "before")...)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, bd.build(c, st)...)
	}
	if ns != nil && ns.after != nil {
		out = append(out, bd.pseudoBox(n, ns.after, "after")...)
	}
	return out
}

func (bd *builder) pseudoBox(n *html.Node, st *Style, which string) []*Box {
	if st.Content == nil || st.Display == "none" {
		return nil
	}
	b := bd.newBox(kindOf(st), nil, st)
	b.pseudo = which
	var text strings.Builder
	for _, c := range st.Content {
		switch {
		case strings.HasPrefix(c, "\x00attr:"):
			text.WriteString(attrVal(n, strings.TrimPrefix(c, "\x00attr:")))
		case strings.HasPrefix(c, "\x00url:"):
			u := resolveURL(bd.d.baseURL, strings.TrimPrefix(c, "\x00url:"))
			if img := bd.d.Images[u]; img != nil {
				ist := st.inherit()
				ist.Display = "inline-block"
				ib := bd.newBox(kReplaced, nil, ist)
				ib.img, ib.imgURL = img, u
				sz := img.Bounds().Size()
				ib.intrW, ib.intrH = float64(sz.X)*st.scale, float64(sz.Y)*st.scale
				ib.parent = b
				if text.Len() > 0 {
					t := bd.newBox(kText, nil, textStyle(st))
					t.text, t.parent = text.String(), b
					b.kids = append(b.kids, t)
					text.Reset()
				}
				b.kids = append(b.kids, ib)
			} else {
				bd.d.wantImage(u)
			}
		default:
			text.WriteString(c)
		}
	}
	if text.Len() > 0 {
		t := bd.newBox(kText, nil, textStyle(st))
		t.text, t.parent = text.String(), b
		b.kids = append(b.kids, t)
	}
	bd.fixup(b)
	return []*Box{b}
}

// replaced returns the box of an image or a form control, or nil.
func (bd *builder) replaced(n *html.Node, st *Style) *Box {
	sc := st.scale
	switch n.DataAtom {
	case atom.Img, atom.Image:
		src := bd.d.imageSource(n)
		img := bd.d.Images[src]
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
			t := bd.newBox(kText, nil, textStyle(st))
			t.text, t.parent = alt, b
			b.kids = []*Box{t}
			return b
		}
		b := bd.newBox(kReplaced, n, st)
		b.img, b.imgURL = img, src
		sz := img.Bounds().Size()
		b.intrW, b.intrH = float64(sz.X)*sc, float64(sz.Y)*sc
		return b
	case atom.Object, atom.Embed:
		data := attrVal(n, "data")
		if n.DataAtom == atom.Embed {
			data = attrVal(n, "src")
		}
		if data == "" {
			return nil
		}
		u := resolveURL(bd.d.baseURL, data)
		if img := bd.d.Images[u]; img != nil {
			b := bd.newBox(kReplaced, n, st)
			b.img, b.imgURL = img, u
			sz := img.Bounds().Size()
			b.intrW, b.intrH = float64(sz.X)*sc, float64(sz.Y)*sc
			return b
		}
		bd.d.wantImage(u)
		return nil // the fallback content
	case atom.Svg:
		b := bd.newBox(kReplaced, n, st)
		w, _ := strconv.ParseFloat(strings.TrimSuffix(attrVal(n, "width"), "px"), 64)
		h, _ := strconv.ParseFloat(strings.TrimSuffix(attrVal(n, "height"), "px"), 64)
		if w == 0 || h == 0 {
			if f := strings.Fields(strings.ReplaceAll(attrVal(n, "viewBox"), ",", " ")); len(f) == 4 {
				vw, _ := strconv.ParseFloat(f[2], 64)
				vh, _ := strconv.ParseFloat(f[3], 64)
				if w == 0 && h == 0 && vw <= 64 && vh <= 64 {
					w, h = vw, vh
				} else if w == 0 && h > 0 && vh > 0 {
					w = h * vw / vh
				} else if h == 0 && w > 0 && vw > 0 {
					h = w * vh / vw
				}
			}
		}
		b.intrW, b.intrH = w*sc, h*sc
		return b
	case atom.Iframe, atom.Video, atom.Canvas, atom.Audio:
		b := bd.newBox(kReplaced, n, st)
		b.intrW, b.intrH = 300*sc, 150*sc
		if n.DataAtom == atom.Audio {
			b.intrH = 54 * sc
		}
		if n.DataAtom == atom.Video {
			if p := attrVal(n, "poster"); p != "" {
				u := resolveURL(bd.d.baseURL, p)
				if img := bd.d.Images[u]; img != nil {
					b.img, b.imgURL = img, u
				} else {
					bd.d.wantImage(u)
				}
			}
		}
		if n.DataAtom == atom.Iframe {
			b.ctlText = attrVal(n, "src")
		}
		return b
	case atom.Input:
		t := strings.ToLower(attrVal(n, "type"))
		b := bd.newBox(kReplaced, n, st)
		switch t {
		case "hidden":
			return nil
		case "checkbox":
			b.ctl = CtlCheckbox
			b.intrW, b.intrH = 13*sc, 13*sc
		case "radio":
			b.ctl = CtlRadio
			b.intrW, b.intrH = 13*sc, 13*sc
		case "submit", "reset", "button":
			return nil // built as a button with a text child
		case "image":
			b.ctl = CtlSubmit
			src := resolveURL(bd.d.baseURL, attrVal(n, "src"))
			if img := bd.d.Images[src]; img != nil {
				b.img, b.imgURL = img, src
				sz := img.Bounds().Size()
				b.intrW, b.intrH = float64(sz.X)*sc, float64(sz.Y)*sc
			} else {
				bd.d.wantImage(src)
				b.intrW, b.intrH = 20*sc, 20*sc
			}
		case "file":
			b.ctl = CtlFile
			b.ctlText = "Choose file (not supported)"
			b.intrW, b.intrH = 200*sc, 21*sc
		case "password":
			b.ctl = CtlPassword
			b.ctlText = strings.Repeat("•", len([]rune(bd.d.inputValue(n))))
		case "range", "color", "date", "time", "datetime-local", "month", "week":
			b.ctl = CtlText
			b.ctlText = bd.d.inputValue(n)
		default:
			b.ctl = CtlText
			b.ctlText = bd.d.inputValue(n)
		}
		return b
	case atom.Textarea:
		b := bd.newBox(kReplaced, n, st)
		b.ctl = CtlTextArea
		b.ctlText = bd.d.inputValue(n)
		return b
	case atom.Select:
		b := bd.newBox(kReplaced, n, st)
		b.ctl = CtlSelect
		opts := SelectOptions(n)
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
		b.imgURL = longest // measured in layout
		return b
	}
	return nil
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

// SelectOptions returns the options of a select element.
func SelectOptions(sel *html.Node) []Option {
	var out []Option
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if c.DataAtom == atom.Option {
				label := strings.Join(strings.Fields(textContent(c)), " ")
				if l, ok := getAttr(c, "label"); ok {
					label = l
				}
				val, ok := getAttr(c, "value")
				if !ok {
					val = label
				}
				_, selected := getAttr(c, "selected")
				_, disabled := getAttr(c, "disabled")
				out = append(out, Option{Node: c, Label: label, Value: val, Selected: selected, Disabled: disabled})
			} else if c.DataAtom == atom.Optgroup {
				walk(c)
			}
		}
	}
	walk(sel)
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
			allWS := true
			for _, k := range run {
				if !k.whitespaceOnly() {
					allWS = false
				}
			}
			if !allWS {
				kids = append(kids, bd.anonBlock(b, run))
			}
			run = nil
		}
		for _, k := range b.kids {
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
		// An inline that holds blocks becomes a block itself.
		for _, k := range b.kids {
			if !k.isInlineLevel() && !k.outOfFlow() && !k.isFloat() {
				st := *b.st
				st.Display = "block"
				b.st = &st
				b.kind = kBlock
				break
			}
		}
		if b.kind == kInline {
			bd.wrapTableParts(b)
			return
		}
	}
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
}

func (bd *builder) anonBlock(parent *Box, kids []*Box) *Box {
	st := parent.st.inherit()
	st.Display = "block"
	a := bd.newBox(kBlock, nil, st)
	a.parent = parent
	a.kids = kids
	for _, k := range kids {
		k.parent = a
	}
	a.inlineFC = true
	return a
}

func isTablePart(k *Box) bool {
	if k.outOfFlow() || k.isFloat() {
		return false
	}
	switch k.st.Display {
	case "table-row", "table-row-group", "table-header-group", "table-footer-group", "table-cell":
		return true
	}
	return false
}

// wrapTableParts puts rows and cells found outside a table into an
// anonymous table.
func (bd *builder) wrapTableParts(b *Box) {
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
		st := b.st.inherit()
		st.Display = "table"
		if b.kind == kInline {
			st.Display = "inline-table"
		}
		st.BorderSpacing = 0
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
	for _, k := range t.kids {
		switch {
		case k.whitespaceOnly():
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
	for _, k := range g.kids {
		switch {
		case k.whitespaceOnly():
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
	for _, k := range r.kids {
		switch {
		case k.st.Display == "table-cell" && !k.outOfFlow():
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
