package engine

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/maussoft/web4win/internal/css"
	xhtml "golang.org/x/net/html"
	"golang.org/x/text/unicode/bidi"
)

// SVG text is drawn as the outlines of its glyphs: a <text> element is
// written out as groups for it and its <tspan> elements, with a path for
// each run of glyphs, placed as its x, y, dx, dy and rotate attributes,
// text-anchor and dominant-baseline say. Fonts that do not give their
// outlines draw no SVG text.

// Outliner is a Font that gives the outlines of its glyphs.
type Outliner interface {
	// Outline returns the outlines of the glyphs of text as SVG path
	// data, scaled by k with the pen at x, y on the baseline and y
	// down, and the advance of the pen, scaled.
	Outline(text string, x, y, k float64) (d string, advance float64)
}

// svgFontProps are the properties of the font of SVG text, besides
// font-size, which the environment keeps in user units.
var svgFontProps = []string{"font", "font-family", "font-weight", "font-style", "font-stretch", "font-width", "font-variant",
	"font-variant-caps", "font-variant-ligatures", "font-variant-numeric", "font-variant-east-asian", "font-variant-position",
	"font-feature-settings", "font-variation-settings", "font-kerning", "font-size-adjust", "font-synthesis",
	"font-synthesis-weight", "font-synthesis-style", "font-optical-sizing", "letter-spacing", "word-spacing", "text-transform", "line-height", "text-shadow"}

// svgTextEnv is what the text of an element inherits.
type svgTextEnv struct {
	font     *Style // the font, its size aside
	anchor   string // text-anchor
	baseline string // dominant-baseline
	// The white space handling: "" collapses, "preserve" (xml:space)
	// keeps spaces, "pre", "pre-wrap" and "pre-line" also break lines.
	space  string
	hidden bool // visibility: hidden or collapse
	// paint-order puts the stroke under the fill.
	strokeFirst bool
	// A vertical writing-mode: the text is laid out as horizontal text
	// turned a quarter clockwise, its lines from the right, or from the
	// left with lr.
	vertical, lr bool
	letter       float64
	word         float64
	rtl          bool   // direction: rtl
	bidi         string // unicode-bidi, of the element only
}

// textEnv returns the text environment of the element c, of
// properties props and attributes attrs, within env.
func (w *svgWriter) textEnv(c *xhtml.Node, props map[string]string, attrs [][2]string, env svgEnv) svgTextEnv {
	t := env.text
	t.bidi = ""
	if t.font == nil {
		t.font = &Style{FontFamily: []string{"serif"}, FontWeight: 400, FontSize: 16, scale: 1}
		if w.st != nil {
			t.font = w.st
		}
	}
	get := func(k string) string {
		v := ""
		for _, a := range attrs {
			if a[0] == k {
				v = a[1]
			}
		}
		if p, ok := props[k]; ok {
			v = p
		}
		return strings.TrimSpace(v)
	}
	var font *Style
	for _, p := range svgFontProps {
		v := get(p)
		if v == "" {
			v = strings.TrimSpace(attrOf(c, p))
		}
		if v == "" {
			continue
		}
		if font == nil {
			font = t.font.inherit()
			font.scale = max(t.font.scale, 1e-9)
		}
		font.set(p, v, t.font, w.base())
	}
	if font != nil {
		t.font = font
		t.letter, t.word = font.LetterSpacing, font.WordSpacing
	}
	if v := strings.ToLower(get("text-anchor")); v != "" {
		t.anchor = v
	}
	if v := strings.ToLower(get("dominant-baseline")); v != "" {
		t.baseline = v
	}
	if po := strings.Fields(strings.ToLower(get("paint-order"))); len(po) > 0 {
		t.strokeFirst = po[0] == "stroke" || po[0] == "markers" && len(po) > 1 && po[1] == "stroke"
	}
	switch strings.ToLower(get("writing-mode")) {
	case "tb", "tb-rl", "vertical-rl", "sideways-rl":
		t.vertical, t.lr = true, false
	case "vertical-lr", "sideways-lr":
		t.vertical, t.lr = true, true
	case "horizontal-tb", "lr", "lr-tb", "rl", "rl-tb":
		t.vertical = false
	}
	if v := strings.ToLower(get("visibility")); v != "" {
		t.hidden = v == "hidden" || v == "collapse"
	}
	attrOr := func(k string) string {
		if v := get(k); v != "" {
			return strings.ToLower(v)
		}
		return strings.ToLower(strings.TrimSpace(attrOf(c, k)))
	}
	switch attrOr("direction") {
	case "rtl":
		t.rtl = true
	case "ltr":
		t.rtl = false
	}
	switch v := attrOr("unicode-bidi"); v {
	case "embed", "isolate", "bidi-override", "isolate-override", "plaintext":
		t.bidi = v
	}
	for _, a := range c.Attr {
		if a.Key == "xml:space" || a.Key == "space" && strings.Contains(a.Namespace, "xml") {
			if a.Val == "preserve" {
				t.space = "preserve"
			} else {
				t.space = ""
			}
		}
	}
	switch ws := strings.ToLower(get("white-space")); ws {
	case "pre", "pre-wrap", "pre-line":
		t.space = ws
	case "break-spaces":
		t.space = "pre-wrap"
	case "normal", "nowrap":
		t.space = ""
	}
	return t
}

// svgTextChar is a character of SVG text, with what places it.
type svgTextChar struct {
	r                 rune
	node              *xhtml.Node // the text node it is in
	x, y, dx, dy, rot float64
	hasX, hasY, hasR  bool
	brk               bool         // a line break, not drawn
	wrap              bool         // the first of a line that is wrapped
	first             bool         // in the ::first-letter
	level             int8         // the bidi embedding level
	path              *svgTextPath // the path of the <textPath> it is in
	fit               *svgTextFit  // the textLength it is in
}

// svgTextFit is the textLength of an element: what its glyphs are moved
// apart by, or stretched by with lengthAdjust="spacingAndGlyphs".
type svgTextFit struct {
	length  float64
	glyphs  bool
	extra   float64 // after each glyph but the last one
	scale   float64
	last    int // the last character
	natural float64
	n       int // the glyphs
}

// svgTextRun is a run of glyphs drawn as one path.
type svgTextRun struct {
	node   *xhtml.Node
	text   string
	font   Outliner
	k      float64 // the scale of the font
	x, y   float64
	rot    float64
	hasR   bool
	hidden bool
	// the stroke goes under the fill
	strokeFirst bool
	first       bool // the ::first-letter
	// On a <textPath>: its path, x along it and y across it, and the
	// advance of the glyphs; tf is the transform that places them.
	path *svgTextPath
	adv  float64
	tf   string
	sx   float64 // how the glyphs are stretched along the line, 0 for not
}

// svgTextElem is an element of SVG text: where its characters are, and
// what it inherits.
type svgTextElem struct {
	n          *xhtml.Node
	start, end int
	env        svgEnv
	attrs      [][2]string
	unboxed    bool         // display: contents: its attributes do not count
	path       *svgTextPath // of a <textPath>
	parent     *svgTextElem
	shift      string // baseline-shift, in lower case
}

// text writes the <text> element c, of attributes attrs; env is what it
// inherits, kenv what its content does.
func (w *svgWriter) text(c *xhtml.Node, attrs [][2]string, kenv svgEnv) {
	vert := kenv.text.vertical
	var chars []svgTextChar
	var elems []*svgTextElem
	byNode := map[*xhtml.Node]*svgTextElem{}
	// envs holds the environment of the content of each element.
	envs := map[*xhtml.Node]svgEnv{c: kenv}
	space := false    // the last character is a collapsible space
	wrapNext := false // the next character starts a line
	var gather func(n *xhtml.Node, env svgEnv, a [][2]string, parent *svgTextElem, shift string)
	gather = func(n *xhtml.Node, env svgEnv, a [][2]string, parent *svgTextElem, shift string) {
		e := &svgTextElem{n: n, start: len(chars), env: env, attrs: a, parent: parent, shift: shift}
		elems = append(elems, e)
		byNode[n] = e
		envs[n] = env
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			switch k.Type {
			case xhtml.TextNode:
				data := k.Data
				if tt := env.text.font.TextTransform; tt != "" && tt != "none" {
					mid := len(chars) > 0 && (unicode.IsLetter(chars[len(chars)-1].r) || unicode.IsDigit(chars[len(chars)-1].r))
					data = transform(data, env.text.font, mid)
				}
				for _, r := range data {
					switch env.text.space {
					case "preserve":
						if r == '\n' || r == '\r' || r == '\t' {
							r = ' '
						}
					case "pre", "pre-wrap":
						if r == '\r' {
							continue
						}
						if r == '\t' {
							r = ' '
						}
					case "pre-line":
						if r == '\r' {
							continue
						}
						if r == '\t' {
							r = ' '
						}
						if r == '\n' {
							// The spaces around a break collapse into
							// one at the end of the line, as browsers
							// lay it out.
							for len(chars) > 0 && chars[len(chars)-1].r == ' ' {
								chars = chars[:len(chars)-1]
							}
							space, wrapNext = true, true
							chars = append(chars, svgTextChar{r: ' ', node: k})
							continue
						}
						if r == ' ' && space {
							continue
						}
						space = r == ' '
					default:
						if r == '\n' || r == '\r' {
							continue
						}
						if r == '\t' {
							r = ' '
						}
						if r == ' ' && (space || len(chars) == 0) {
							continue
						}
						space = r == ' '
					}
					chars = append(chars, svgTextChar{r: r, node: k, brk: r == '\n', wrap: wrapNext})
					wrapNext = false
				}
			case xhtml.ElementNode:
				// A <textPath> is in the <text> itself.
				isPath := k.Namespace == "svg" && k.Data == "textPath" && n == c && !vert
				if k.Namespace != "svg" || k.Data != "tspan" && k.Data != "a" && !isPath {
					continue
				}
				props, kenv := w.props(k, env)
				if strings.EqualFold(props["display"], "none") || strings.EqualFold(attrOf(k, "display"), "none") {
					continue
				}
				if !svgConditionsPass(k) {
					continue
				}
				ka := w.attrs(k, props, env, false)
				shift, ok := props["baseline-shift"]
				if !ok {
					shift = attrOf(k, "baseline-shift")
				}
				if shift = strings.ToLower(strings.TrimSpace(shift)); !svgProps["baseline-shift"](shift) {
					shift = ""
				}
				if strings.EqualFold(props["display"], "contents") {
					idx := len(elems)
					kenv.text = w.textEnv(k, props, ka, kenv)
					gather(k, kenv, svgInherited(ka), e, "")
					elems[idx].unboxed = true
					continue
				}
				kenv.fs = svgFontSize(ka, props, env.fs, kenv.fs)
				kenv.text = w.textEnv(k, props, ka, kenv)
				var path *svgTextPath
				if isPath {
					if path = w.textPath(k, props, kenv); path == nil {
						continue
					}
				}
				idx := len(elems)
				gather(k, kenv, ka, e, shift)
				elems[idx].path = path
			}
		}
		e.end = len(chars)
	}
	gather(c, kenv, attrs, nil, "")
	if kenv.text.space == "" || kenv.text.space == "pre-line" {
		// Spaces at the end go.
		for len(chars) > 0 && chars[len(chars)-1].r == ' ' {
			chars = chars[:len(chars)-1]
		}
		for _, e := range elems {
			e.start, e.end = min(e.start, len(chars)), min(e.end, len(chars))
		}
	}
	// The positions of the attributes, the inner elements over the
	// outer ones.
	for _, e := range elems {
		if e.unboxed {
			continue
		}
		set := func(name string, base float64, f func(ch *svgTextChar, v float64)) {
			vals := strings.FieldsFunc(attrOf(e.n, name), func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' })
			for i, s := range vals {
				if e.start+i >= e.end {
					break
				}
				v, ok := svgTextLength(s, base, e.env.fs)
				if !ok {
					break
				}
				if unicode.Is(unicode.Mn, chars[e.start+i].r) {
					// A mark stays with its base.
					continue
				}
				f(&chars[e.start+i], v)
			}
		}
		if vert {
			// In the turned frame x is down and y is left.
			set("y", w.vp[1], func(ch *svgTextChar, v float64) { ch.x, ch.hasX = v, true })
			set("x", w.vp[0], func(ch *svgTextChar, v float64) { ch.y, ch.hasY = -v, true })
			set("dy", w.vp[1], func(ch *svgTextChar, v float64) { ch.dx = v })
			set("dx", w.vp[0], func(ch *svgTextChar, v float64) { ch.dy = -v })
		} else {
			set("x", w.vp[0], func(ch *svgTextChar, v float64) { ch.x, ch.hasX = v, true })
			set("y", w.vp[1], func(ch *svgTextChar, v float64) { ch.y, ch.hasY = v, true })
			set("dx", w.vp[0], func(ch *svgTextChar, v float64) { ch.dx = v })
			set("dy", w.vp[1], func(ch *svgTextChar, v float64) { ch.dy = v })
		}
		rots := strings.FieldsFunc(attrOf(e.n, "rotate"), func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' })
		for i := e.start; i < e.end && len(rots) > 0; i++ {
			s := rots[min(i-e.start, len(rots)-1)]
			v, ok := svgTextLength(s, 0, 0)
			if !ok {
				break
			}
			if unicode.Is(unicode.Mn, chars[i].r) {
				continue
			}
			chars[i].rot, chars[i].hasR = v, true
		}
	}
	firstAttrs := w.firstLetter(c, kenv, chars)
	// The element each character is in, and the path it is on.
	elemOf := make([]*svgTextElem, len(chars))
	for _, e := range elems {
		for i := e.start; i < e.end; i++ {
			elemOf[i] = e
			if e.path != nil {
				chars[i].path = e.path
			}
		}
	}
	fitted := false
	for _, e := range elems {
		if v := attrOf(e.n, "textLength"); v != "" && !e.unboxed && e.path == nil {
			base := w.vp[0]
			if vert {
				base = w.vp[1]
			}
			if l, ok := svgTextLength(v, base, e.env.fs); ok && l > 0 {
				// An inner element has its own length.
				fit := &svgTextFit{length: l, glyphs: attrOf(e.n, "lengthAdjust") == "spacingAndGlyphs", scale: 1}
				for i := e.start; i < e.end; i++ {
					if chars[i].path == nil {
						chars[i].fit, fitted = fit, true
					}
				}
			}
		}
	}
	w.reorder(chars, elems, elemOf, kenv.text.rtl)
	// Runs of glyphs, in chunks that text-anchor moves.
	var runs []svgTextRun
	type chunk struct {
		x0, x1 float64 // where the pen starts and ends
		start  int     // the first run
		anchor string
	}
	var chunks []*chunk
	px, py := 0.0, 0.0
	type fontKey struct {
		st *Style
		fs float64
	}
	fonts := map[fontKey]Font{}
	fontOf := func(e *svgTextElem) Font {
		st := e.env.text.font
		k := fontKey{st, e.env.fs}
		if f, ok := fonts[k]; ok {
			return f
		}
		var f Font
		if w.fonts != nil && st != nil && e.env.fs > 0 {
			fd := w.d.fontDesc(st, w.fonts)
			fd.Size = svgFontRef
			fd.OpticalSize = 0
			if ff, ok := w.fonts.Font(fd).(Outliner); ok {
				f = ff.(Font)
			}
		}
		fonts[k] = f
		return f
	}
	if size := w.inlineSize(c, kenv); size > 0 {
		w.wrapText(chars, elemOf, fontOf, size)
	}
	if fitted {
		fitText(chars, elemOf, fontOf)
	}
	lineX := 0.0 // where lines start
	if len(chars) > 0 && chars[0].hasX {
		lineX = chars[0].x
	}
	// How far each line reaches above and below its baseline, as CSS
	// lays out the line boxes of the text and the inline boxes of its
	// content in it, each with its line-height around its font.
	lineHeight := func(env svgEnv) float64 {
		if st := env.text.font; st != nil && st.lineZero {
			return 0
		} else if st != nil && st.lineFactor > 0 {
			return env.fs * st.lineFactor
		} else if st != nil && st.LineHeight > 0 {
			return st.LineHeight / max(st.scale, 1e-9)
		}
		return env.fs * 1.2
	}
	extent := func(e *svgTextElem) (float64, float64) {
		lh := lineHeight(e.env)
		f := fontOf(e)
		if f == nil {
			return lh / 2, lh / 2
		}
		k := e.env.fs / svgFontRef
		a, d := f.Ascent()*k, f.Descent()*k
		return (lh + a - d) / 2, (lh - a + d) / 2
	}
	strut := &svgTextElem{n: c, env: kenv}
	var lines [][2]float64           // above and below
	lineOf := map[*svgTextElem]int{} // the line each element starts on
	{
		a, b := extent(strut)
		lines = append(lines, [2]float64{a, b})
		seen := map[*svgTextElem]bool{}
		for i, ch := range chars {
			if ch.brk || ch.wrap {
				a, b := extent(strut)
				lines = append(lines, [2]float64{a, b})
				clear(seen)
				if ch.brk {
					continue
				}
			}
			if _, ok := lineOf[elemOf[i]]; !ok {
				lineOf[elemOf[i]] = len(lines) - 1
			}
			if e := elemOf[i]; !seen[e] && e.n != c {
				seen[e] = true
				a, b := extent(e)
				l := &lines[len(lines)-1]
				l[0], l[1] = max(l[0], a), max(l[1], b)
			}
		}
	}
	// baseline-shift moves the glyphs of an element and of what is in
	// it down by shiftOf, from the baseline of its parent (CSS Inline
	// Layout 3, 4.3): sub and super as for HTML, a length up, a
	// percentage of the line-height, and top, center and bottom to the
	// edges of the line, which its content gives at its baselines.
	shiftOf := map[*svgTextElem]float64{}
	for _, e := range elems {
		var up float64
		if e.parent != nil {
			up = shiftOf[e.parent]
		}
		switch e.shift {
		case "", "0", "baseline":
		case "sub":
			if e.parent != nil {
				up += e.parent.env.fs * 0.2
			}
		case "super":
			if e.parent != nil {
				up -= e.parent.env.fs * 0.34
			}
		case "top", "center", "bottom":
			l := lines[lineOf[e]]
			a, b := extent(e)
			switch e.shift {
			case "top":
				up = a - l[0]
			case "center":
				up = (l[1]-l[0])/2 - (b-a)/2
			default:
				up = l[1] - b
			}
		default:
			if v, ok := svgTextLength(e.shift, lineHeight(e.env), e.env.fs); ok {
				up -= v
			}
		}
		shiftOf[e] = up
	}
	line := 0
	newLine := false
	var onPath *svgTextPath // the path of the last character
	for i := 0; i < len(chars); {
		e := elemOf[i]
		ch := chars[i]
		if p := ch.path; p != onPath {
			// A <textPath> starts a chunk at its start offset; the
			// text after it goes on at its end.
			if len(chunks) > 0 {
				chunks[len(chunks)-1].x1 = px
			}
			if onPath != nil {
				at := max(0, min(px, onPath.total))
				if g, ok := onPath.seg(at); ok {
					px, py, _ = g.place(at, 0)
				}
			}
			if p != nil {
				px, py = p.start, 0
			}
			onPath = p
			chunks = append(chunks, &chunk{start: len(runs), x0: px, anchor: e.env.text.anchor})
			newLine = false
		}
		if onPath != nil {
			// Across the path only dy moves the glyphs.
			ch.hasY = false
		}
		if ch.brk || ch.wrap {
			// A line break: the next line starts below, at the x
			// of the first.
			lh := lineHeight(e.env)
			if line+1 < len(lines) {
				lh = lines[line][1] + lines[line+1][0]
			}
			line++
			if len(chunks) > 0 {
				chunks[len(chunks)-1].x1 = px
			}
			px = lineX
			if vert && kenv.text.lr {
				py -= lh
			} else {
				py += lh
			}
			newLine = true
			if ch.wrap {
				chars[i].wrap = false
			} else {
				i++
			}
			continue
		}
		if ch.hasX || ch.hasY || len(chunks) == 0 || newLine {
			if len(chunks) > 0 && !newLine {
				chunks[len(chunks)-1].x1 = px
			}
			if ch.hasX {
				px = ch.x
			}
			if ch.hasY {
				py = ch.y
			}
			chunks = append(chunks, &chunk{start: len(runs), x0: px, anchor: e.env.text.anchor})
			newLine = false
		}
		px += ch.dx
		py += ch.dy
		// The run goes on up to a character that is placed, or in
		// another node. A chunk that starts where the text is already
		// needs no run of its own, unless it is anchored by itself.
		stays := (e.env.text.anchor == "" || e.env.text.anchor == "start") && !kenv.text.rtl
		j := i + 1
		t := e.env.text
		if onPath != nil {
			// A glyph at a time, with the marks on it, which follow it
			// or, in right-to-left order, go before it.
			for j < len(chars) && chars[j].node == ch.node && unicode.Is(unicode.Mn, chars[j].r) {
				j++
			}
			if unicode.Is(unicode.Mn, ch.r) && j < len(chars) && chars[j].node == ch.node {
				j++
				slices.Reverse(chars[i:j])
				ch = chars[i]
			}
		} else if !ch.hasR && t.letter == 0 && t.word == 0 && (ch.fit == nil || ch.fit.extra == 0) {
			for j < len(chars) && chars[j].node == ch.node && chars[j].fit == ch.fit && chars[j].first == ch.first && chars[j].level == ch.level && !chars[j].brk && !chars[j].wrap && !chars[j].hasX && (!chars[j].hasY || stays && chars[j].y == py) && chars[j].dx == 0 && chars[j].dy == 0 && !chars[j].hasR {
				j++
			}
		}
		var s strings.Builder
		rs := make([]rune, 0, j-i)
		for _, c := range chars[i:j] {
			if !isBidiFormat(c.r) {
				rs = append(rs, c.r)
			}
		}
		if ch.level%2 == 1 && svgRTLScript(rs) && onPath == nil {
			// The font lays out right-to-left text from the logical
			// order.
			slices.Reverse(rs)
		}
		s.WriteString(string(rs))
		f := fontOf(e)
		if f == nil || len(rs) == 0 {
			i = j
			continue
		}
		k := e.env.fs / svgFontRef
		bl := t.baseline
		if vert && (bl == "" || bl == "auto") {
			bl = "central"
		}
		by := svgBaseline(f, bl)*k + shiftOf[e]
		_, adv := f.(Outliner).Outline(s.String(), 0, 0, k)
		runs = append(runs, svgTextRun{node: ch.node, text: s.String(), font: f.(Outliner), k: k, x: px, y: py + by, rot: ch.rot, hasR: ch.hasR,
			hidden: t.hidden, strokeFirst: t.strokeFirst, first: ch.first, path: onPath, adv: adv})
		adv += t.letter * float64(utf8.RuneCountInString(s.String()))
		if s.String() == " " {
			adv += t.word
		}
		if ft := ch.fit; ft != nil {
			adv *= ft.scale
			runs[len(runs)-1].sx = ft.scale
			if j <= ft.last {
				adv += ft.extra
			}
		}
		px += adv
		i = j
	}
	if len(chunks) > 0 {
		chunks[len(chunks)-1].x1 = px
	}
	// text-anchor moves each chunk by its advance.
	for k, ck := range chunks {
		end := len(runs)
		if k+1 < len(chunks) {
			end = chunks[k+1].start
		}
		width := ck.x1 - ck.x0
		shift := 0.0
		anchor := ck.anchor
		if kenv.text.rtl && !vert {
			// The start of right-to-left text is on the right.
			switch anchor {
			case "", "start":
				anchor = "end"
			case "end":
				anchor = "start"
			}
		}
		switch anchor {
		case "middle":
			shift = -width / 2
		case "end":
			shift = -width
		}
		for r := ck.start; r < end; r++ {
			runs[r].x += shift
		}
	}
	// The glyphs on a path go where their middle is on it.
	for i := range runs {
		r := &runs[i]
		if r.path == nil {
			continue
		}
		g, ok := r.path.seg(r.x + r.adv/2)
		if !ok {
			r.hidden = true
			continue
		}
		// The origin of the glyph, on the line its middle is on.
		var a float64
		r.x, r.y, a = g.place(r.x, r.y)
		if a != 0 {
			r.tf = "rotate(" + numStr(a) + " " + numStr(r.x) + " " + numStr(r.y) + ")"
		}
	}
	byText := map[*xhtml.Node][]svgTextRun{}
	for _, r := range runs {
		byText[r.node] = append(byText[r.node], r)
	}
	// shadowPaint is the paint of a fill or stroke v in the shadow sh.
	shadowPaint := func(v string, sh *Shadow) string {
		lv := strings.ToLower(strings.TrimSpace(v))
		if lv == "" || lv == "none" {
			return "none"
		}
		col := sh.Color
		if c, _, ok := css.ParseColor(lv); ok {
			col.A = uint8(math.Round(float64(col.A) * float64(c.A) / 255))
		}
		return svgColorString(col)
	}
	var write func(n *xhtml.Node, a [][2]string, sh *Shadow)
	var content func(n *xhtml.Node, sh *Shadow)
	write = func(n *xhtml.Node, a [][2]string, sh *Shadow) {
		var g [][2]string
		for _, at := range a {
			switch at[0] {
			case "x", "y", "dx", "dy", "rotate", "textLength", "lengthAdjust", "id", "width", "height", "href", "xlink:href",
				"path", "startOffset", "side", "method", "spacing":
				continue
			case "fill", "stroke":
				if w.clip {
					continue
				}
				if sh != nil {
					at[1] = shadowPaint(at[1], sh)
				}
			}
			g = append(g, at)
		}
		if w.clip && n == c {
			g = append(g, [2]string{"fill", "#000"}, [2]string{"stroke", "none"})
		}
		if n == c {
			// Text, which a clip path may have, unlike groups; see
			// svg.clipContent.
			g = append(g, [2]string{"data-w4w-text", ""})
		}
		w.open("g", svgSplitAlpha(g))
		if n == c && sh == nil && !w.clip {
			// The shadows go under the text, the first on top.
			shadows := kenv.text.font.TextShadow
			sc := max(kenv.text.font.scale, 1e-9)
			for i := len(shadows) - 1; i >= 0; i-- {
				s := &shadows[i]
				if s.Cur {
					s2 := *s
					s2.Color = kenv.color
					s = &s2
				}
				fill := kenv.fill
				if fill == "" {
					fill = "black"
				}
				ga := [][2]string{{"transform", "translate(" + numStr(s.X/sc) + " " + numStr(s.Y/sc) + ")"},
					{"fill", shadowPaint(fill, s)}, {"stroke", shadowPaint(kenv.strokePaint, s)}}
				if s.Blur > 0 {
					w.ids++
					id := "w4w-text-shadow-" + strconv.Itoa(w.ids)
					w.b.WriteString(`<filter id="` + id + `" x="-1" y="-1" width="3" height="3"><feGaussianBlur stdDeviation="` + numStr(s.Blur/sc/2) + `"/></filter>`)
					ga = append(ga, [2]string{"filter", "url(#" + id + ")"})
				}
				w.open("g", svgSplitAlpha(ga))
				content(n, s)
				w.b.WriteString("</g>")
			}
		}
		content(n, sh)
		w.b.WriteString("</g>")
	}
	content = func(n *xhtml.Node, sh *Shadow) {
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			switch k.Type {
			case xhtml.TextNode:
				for _, r := range byText[k] {
					if r.hidden {
						continue
					}
					d, _ := r.font.Outline(r.text, r.x, r.y, r.k)
					if d == "" {
						continue
					}
					t := r.tf
					if vert {
						t = "rotate(90)"
					}
					if r.hasR && r.rot != 0 {
						t += " rotate(" + numStr(r.rot) + " " + numStr(r.x) + " " + numStr(r.y) + ")"
					}
					// The turns of the glyph are in its outline: the paint
					// servers of the text are in the user space of the
					// text, not turned with each glyph.
					if m, ok := parseSVGTransform(t); ok && t != "" && (r.sx == 0 || r.sx == 1) {
						if td, ok := transformPathData(d, m); ok {
							d, t = td, ""
						}
					}
					pa := [][2]string{{"d", d}}
					if r.sx != 0 && r.sx != 1 {
						t += " translate(" + numStr(r.x) + " 0) scale(" + numStr(r.sx) + " 1) translate(" + numStr(-r.x) + " 0)"
					}
					if t != "" {
						pa = append(pa, [2]string{"transform", strings.TrimSpace(t)})
					}
					if r.first && !w.clip {
						for _, a := range firstAttrs {
							if sh != nil && (a[0] == "fill" || a[0] == "stroke") {
								a[1] = shadowPaint(a[1], sh)
							}
							pa = append(pa, a)
						}
						pa = svgSplitAlpha(pa)
					}
					if r.strokeFirst {
						w.open("path", append(pa, [2]string{"fill", "none"}))
						w.b.WriteString("</path>")
						pa = append(pa, [2]string{"stroke", "none"})
					}
					w.open("path", pa)
					w.b.WriteString("</path>")
				}
			case xhtml.ElementNode:
				if e := byNode[k]; e != nil {
					write(k, e.attrs, sh)
				}
			}
		}
	}
	write(c, attrs, nil)
}

// fitText works out how the glyphs of chars fit in the textLength of the
// elements they are in, by the advances that they have themselves.
func fitText(chars []svgTextChar, elemOf []*svgTextElem, fontOf func(*svgTextElem) Font) {
	var fits []*svgTextFit
	for i := 0; i < len(chars); {
		ft, e := chars[i].fit, elemOf[i]
		j := i + 1
		for j < len(chars) && chars[j].fit == ft && elemOf[j] == e && !chars[j].hasX && chars[j].brk == chars[i].brk {
			j++
		}
		f := fontOf(e)
		if ft == nil || f == nil || chars[i].brk {
			i = j
			continue
		}
		if !slices.Contains(fits, ft) {
			fits = append(fits, ft)
		}
		rs := make([]rune, 0, j-i)
		for k := i; k < j; k++ {
			if r := chars[k].r; !isBidiFormat(r) {
				rs = append(rs, r)
				if !unicode.Is(unicode.Mn, r) {
					ft.n, ft.last = ft.n+1, k
					ft.natural += e.env.text.letter
					if r == ' ' {
						ft.natural += e.env.text.word
					}
				}
			}
		}
		_, adv := f.(Outliner).Outline(string(rs), 0, 0, e.env.fs/svgFontRef)
		ft.natural += adv
		i = j
	}
	for _, ft := range fits {
		if ft.natural <= 0 {
			continue
		}
		if ft.glyphs {
			ft.scale = ft.length / ft.natural
		} else if ft.n > 1 {
			ft.extra = (ft.length - ft.natural) / float64(ft.n-1)
		}
	}
}

// svgRTLScript tells that rs has letters of a script written from right
// to left, which the fonts lay out so.
func svgRTLScript(rs []rune) bool {
	for _, r := range rs {
		if r >= 0x590 && r <= 0x8ff || r >= 0xfb1d && r <= 0xfdff || r >= 0xfe70 && r <= 0xfeff || r >= 0x10800 && r <= 0x10fff || r >= 0x1e800 && r <= 0x1efff {
			return true
		}
	}
	return false
}

// reorder resolves the bidi levels of chars, in elements elems whose
// unicode-bidi opens embeddings, isolates and overrides around their
// content, in a paragraph from right to left with rtl, and puts the
// characters of each line and of each chunk that is placed on its own
// in visual order, with elemOf.
func (w *svgWriter) reorder(chars []svgTextChar, elems []*svgTextElem, elemOf []*svgTextElem, rtl bool) {
	need := false
	for _, ch := range chars {
		if ch.r >= 0x590 && needsBidi(string(ch.r)) {
			need = true
			break
		}
	}
	for _, e := range elems {
		need = need || e.env.text.bidi != "" && e.end > e.start || e.env.text.rtl
	}
	if !need {
		return
	}
	// The classes of the characters, with the controls that the
	// elements put around them.
	opens := make([][]bidi.Class, len(chars)+1)
	closes := make([][]bidi.Class, len(chars)+1)
	for _, e := range elems {
		if e.end <= e.start || e.unboxed {
			continue
		}
		r := e.env.text.rtl
		var o []bidi.Class
		switch e.env.text.bidi {
		case "embed":
			o = []bidi.Class{map[bool]bidi.Class{false: bidi.LRE, true: bidi.RLE}[r]}
		case "bidi-override":
			o = []bidi.Class{map[bool]bidi.Class{false: bidi.LRO, true: bidi.RLO}[r]}
		case "isolate":
			o = []bidi.Class{map[bool]bidi.Class{false: bidi.LRI, true: bidi.RLI}[r]}
		case "isolate-override":
			o = []bidi.Class{map[bool]bidi.Class{false: bidi.LRI, true: bidi.RLI}[r], map[bool]bidi.Class{false: bidi.LRO, true: bidi.RLO}[r]}
		case "plaintext":
			o = []bidi.Class{bidi.FSI}
		}
		opens[e.start] = append(opens[e.start], o...)
		var cl []bidi.Class
		for i := len(o) - 1; i >= 0; i-- {
			if isIsolateInit(o[i]) {
				cl = append(cl, bidi.PDI)
			} else {
				cl = append(cl, bidi.PDF)
			}
		}
		closes[e.end] = append(cl, closes[e.end]...)
	}
	var cls []bidi.Class
	at := make([]int, len(chars)) // where each character is in cls
	for i, ch := range chars {
		cls = append(cls, closes[i]...)
		cls = append(cls, opens[i]...)
		at[i] = len(cls)
		c := bidiClass(ch.r)
		if ch.brk {
			c = bidi.WS
		}
		cls = append(cls, c)
	}
	cls = append(cls, closes[len(chars)]...)
	base := int8(0)
	if rtl {
		base = 1
	}
	lv := bidiLevels(cls, base)
	for i := range chars {
		chars[i].level = lv[at[i]]
	}
	// Each line and chunk in visual order (rule L2).
	start := 0
	for i := 1; i <= len(chars); i++ {
		if i < len(chars) && !chars[i].brk && !chars[i].wrap && !chars[i].hasX && !chars[i].hasY && !chars[i-1].brk && chars[i].path == chars[i-1].path {
			continue
		}
		seg := chars[start:i]
		hi, lo := int8(0), int8(127)
		for _, ch := range seg {
			hi, lo = max(hi, ch.level), min(lo, ch.level)
		}
		if lo%2 == 0 {
			lo++
		}
		order := make([]int, len(seg))
		for k := range order {
			order[k] = k
		}
		for l := hi; l >= lo; l-- {
			for k := 0; k < len(order); {
				if seg[order[k]].level < l {
					k++
					continue
				}
				m := k
				for m < len(order) && seg[order[m]].level >= l {
					m++
				}
				slices.Reverse(order[k:m])
				k = m
			}
		}
		moved := make([]svgTextChar, len(seg))
		movedElems := make([]*svgTextElem, len(seg))
		for k, o := range order {
			moved[k], movedElems[k] = seg[o], elemOf[start+o]
		}
		if order[0] != 0 {
			// The first in logical order places the chunk and starts
			// the line: the first in visual order does that now.
			first := seg[0]
			for k := range moved {
				if order[k] == 0 {
					moved[k].x, moved[k].y, moved[k].hasX, moved[k].hasY, moved[k].wrap = 0, 0, false, false, false
				}
			}
			moved[0].x, moved[0].y, moved[0].hasX, moved[0].hasY, moved[0].wrap = first.x, first.y, first.hasX, first.hasY, first.wrap
		}
		copy(seg, moved)
		copy(elemOf[start:i], movedElems)
		start = i
	}
}

// svgFirstLetterProps are the properties of ::first-letter that SVG text
// is drawn with.
var svgFirstLetterProps = map[string]bool{"fill": true, "stroke": true, "fill-opacity": true, "stroke-opacity": true,
	"stroke-width": true}

// firstLetter marks the characters of the ::first-letter of the <text>
// element c, whose content inherits env, and returns the attributes they
// are drawn with: its first letter or digit, with the punctuation around
// it.
func (w *svgWriter) firstLetter(c *xhtml.Node, env svgEnv, chars []svgTextChar) [][2]string {
	index := w.rules()
	if index == nil {
		return nil
	}
	w.buf = index.match(c, w.buf)
	var attrs [][2]string
	for _, m := range declsFor(w.buf, nil, nil, "first-letter", w.base()) {
		p := m.d.Prop
		if !svgFirstLetterProps[p] {
			continue
		}
		v, ok := svgValue(p, strings.TrimSpace(m.d.Value), env)
		if !ok {
			continue
		}
		if p == "fill" || p == "stroke" {
			v = w.paint(v)
		}
		attrs = setAttr(attrs, p, v)
	}
	if attrs == nil {
		return nil
	}
	punct := func(r rune) bool { return unicode.In(r, unicode.Ps, unicode.Pe, unicode.Pi, unicode.Pf, unicode.Po) }
	i := 0
	for i < len(chars) && punct(chars[i].r) {
		i++
	}
	if i == len(chars) || !unicode.IsLetter(chars[i].r) && !unicode.IsDigit(chars[i].r) {
		return nil
	}
	i++
	for i < len(chars) && (unicode.Is(unicode.Mn, chars[i].r) || punct(chars[i].r)) {
		i++
	}
	for k := range chars[:i] {
		chars[k].first = true
	}
	return attrs
}

// svgFontRef is the size that the fonts of SVG text are asked for at:
// their outlines are scaled to the font size, which may be a fraction of
// a pixel.
const svgFontRef = 500

// svgBaseline returns how far below the y of text in font f its
// alphabetic baseline is, for a dominant-baseline.
func svgBaseline(f Font, b string) float64 {
	asc, desc := f.Ascent(), f.Descent()
	switch b {
	case "central":
		return (asc - desc) / 2
	case "middle":
		if xh, ok := f.(XHeighter); ok && xh.XHeight() > 0 {
			return xh.XHeight() / 2
		}
		return (asc - desc) / 2
	case "hanging":
		return asc * 0.8
	case "mathematical":
		return asc / 2
	case "text-before-edge", "text-top":
		return asc
	case "text-after-edge", "text-bottom", "ideographic":
		return -desc
	}
	return 0
}

// svgTextLength parses a coordinate of SVG text: a length in user units,
// or a percentage of base.
func svgTextLength(s string, base, fs float64) (float64, bool) {
	s = strings.TrimSpace(s)
	if p, ok := strings.CutSuffix(s, "%"); ok {
		v, ok := svgUserLength(p, fs)
		return v / 100 * base, ok
	}
	v, ok := svgUserLength(s, fs)
	if ok && (math.IsNaN(v) || math.IsInf(v, 0)) {
		return 0, false
	}
	return v, ok
}

// svgFontSize returns the font size of an element of attributes attrs and
// properties props, whose parent's is parent; cascaded is what the
// properties gave it.
func svgFontSize(attrs [][2]string, props map[string]string, parent, cascaded float64) float64 {
	if _, ok := props["font-size"]; ok {
		return cascaded
	}
	for _, a := range attrs {
		if a[0] != "font-size" {
			continue
		}
		v := strings.TrimSpace(a[1])
		if p, ok := strings.CutSuffix(v, "%"); ok {
			if f, ok := svgUserLength(p, parent); ok {
				return parent * f / 100
			}
		} else if f, ok := svgUserLength(v, parent); ok && f >= 0 {
			return f
		}
	}
	return cascaded
}

// inlineSize returns the inline-size of the <text> element c, 0 for
// none.
func (w *svgWriter) inlineSize(c *xhtml.Node, env svgEnv) float64 {
	props, _ := w.props(c, env)
	v := strings.TrimSpace(props["inline-size"])
	if v == "" {
		v = strings.TrimSpace(attrOf(c, "inline-size"))
	}
	if v == "" {
		return 0
	}
	f, ok := svgTextLength(v, w.vp[0], env.fs)
	if !ok || f < 0 {
		return 0
	}
	return f
}

// wrapText breaks the lines of chars that are wider than size at spaces,
// which become line breaks.
func (w *svgWriter) wrapText(chars []svgTextChar, elemOf []*svgTextElem, fontOf func(*svgTextElem) Font, size float64) {
	// width measures the characters from i to j, shaped as runs of an
	// element each, with their kerning.
	width := func(i, j int) float64 {
		wd := 0.0
		for i < j {
			e := elemOf[i]
			k := i + 1
			for k < j && elemOf[k] == e {
				k++
			}
			if f, ok := fontOf(e).(Outliner); ok {
				var s strings.Builder
				for _, c := range chars[i:k] {
					s.WriteRune(c.r)
				}
				_, a := f.Outline(s.String(), 0, 0, e.env.fs/svgFontRef)
				wd += a + e.env.text.letter*float64(k-i)
			}
			i = k
		}
		return wd
	}
	start := 0
	lastSpace := -1
	for i := 0; i < len(chars); i++ {
		ch := &chars[i]
		if ch.brk {
			start, lastSpace = i+1, -1
			continue
		}
		if ch.r == ' ' {
			lastSpace = i
			continue
		}
		if lastSpace >= 0 && (i+1 == len(chars) || chars[i+1].r == ' ' || chars[i+1].brk) && width(start, i+1) > size {
			// The word goes to the next line.
			chars[lastSpace+1].wrap = true
			start, lastSpace = lastSpace+1, -1
		}
	}
}

// svgInherited returns the attributes of attrs that are inherited
// properties, which an element unboxed by display: contents keeps for
// its content.
func svgInherited(attrs [][2]string) [][2]string {
	var out [][2]string
	for _, a := range attrs {
		switch a[0] {
		case "opacity", "filter", "clip-path", "mask", "transform", "display", "x", "y", "dx", "dy", "rotate",
			"mix-blend-mode", "isolation", "id", "class", "style", "textLength", "lengthAdjust", "width", "height",
			"href", "xlink:href", "viewBox", "preserveAspectRatio":
			continue
		}
		out = append(out, a)
	}
	return out
}

// svgSplitAlpha writes the fills and strokes of attrs in colours that are
// not opaque, which the renderer does not read, as opaque colours with
// their alpha in fill-opacity and stroke-opacity.
func svgSplitAlpha(attrs [][2]string) [][2]string {
	for i := 0; i < len(attrs); i++ {
		k := attrs[i][0]
		if k != "fill" && k != "stroke" {
			continue
		}
		v := strings.TrimSpace(attrs[i][1])
		if !strings.Contains(v, "(") || strings.HasPrefix(strings.ToLower(v), "url(") {
			continue
		}
		c, cur, ok := css.ParseColor(v)
		if !ok || cur || c.A == 255 {
			continue
		}
		a := float64(c.A) / 255
		if k := math.Round(a*100) / 100; math.Abs(k-a) <= 0.5/255 {
			// The alpha as it was written, more likely than not.
			a = k
		}
		c.A = 255
		attrs[i][1] = svgColorString(c)
		found := false
		for j := range attrs {
			if attrs[j][0] == k+"-opacity" {
				attrs[j][1] = numStr(svgFraction(attrs[j][1]) * a)
				found = true
			}
		}
		if !found {
			attrs = append(attrs, [2]string{k + "-opacity", numStr(a)})
		}
	}
	return attrs
}

// svgTextMarkup returns the markup of the SVG <text> element n, for the
// shape of a clip path when clip is set, with a viewport of vp user units.
func (d *Document) svgTextMarkup(n *xhtml.Node, fonts FontSource, vp [2]float64, clip bool) string {
	var chain []*xhtml.Node
	var root *xhtml.Node
	for a := n.Parent; a != nil && a.Type == xhtml.ElementNode && a.Namespace == "svg"; a = a.Parent {
		chain = append(chain, a)
		root = a
	}
	var st *Style
	if root != nil {
		if ns := d.styles[root]; ns != nil {
			st = ns.st
		}
		chain = chain[:len(chain)-1]
	}
	w := &svgWriter{d: d, fonts: fonts, seen: map[*xhtml.Node]bool{}, vp: vp, st: st, clip: clip}
	env := svgEnv{color: css.Color{A: 255}, fs: 16}
	if st != nil {
		env.color, env.vars, env.fs = st.Color, st.Vars, st.FontSize/max(st.scale, 1e-9)
	}
	if root != nil {
		env.text = w.textEnv(root, nil, nil, env)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		a := chain[i]
		props, kenv := w.props(a, env)
		attrs := w.attrs(a, props, env, false)
		kenv.fs = svgFontSize(attrs, props, env.fs, kenv.fs)
		kenv.text = w.textEnv(a, props, attrs, kenv)
		env = kenv
	}
	w.element(n, env, false, nil)
	return w.b.String()
}

// transformPathData returns the path data d, of absolute moves, lines,
// curves and closes only, as the outlines of glyphs are, mapped by m;
// false for other path data.
func transformPathData(d string, m affine) (string, bool) {
	var b strings.Builder
	b.Grow(len(d))
	pair, n := false, 0.0
	for i := 0; i < len(d); {
		c := d[i]
		switch {
		case c == 'M' || c == 'L' || c == 'Q' || c == 'C' || c == 'T' || c == 'S' || c == 'Z':
			if pair {
				return "", false
			}
			b.WriteByte(c)
			i++
		case c == ' ' || c == ',' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '-' || c == '+' || c == '.' || c >= '0' && c <= '9':
			j := i + 1
			for j < len(d) && (d[j] >= '0' && d[j] <= '9' || d[j] == '.' || d[j] == 'e' || d[j] == 'E' ||
				(d[j] == '-' || d[j] == '+') && (d[j-1] == 'e' || d[j-1] == 'E')) {
				j++
			}
			f, err := strconv.ParseFloat(d[i:j], 64)
			if err != nil {
				return "", false
			}
			i = j
			if !pair {
				n, pair = f, true
				continue
			}
			x, y := m.apply(n, f)
			pair = false
			if last := b.Len(); last > 0 {
				if p := b.String()[last-1]; p != 'M' && p != 'L' && p != 'Q' && p != 'C' && p != 'T' && p != 'S' && p != 'Z' {
					b.WriteByte(' ')
				}
			}
			b.WriteString(numStr(x))
			b.WriteByte(' ')
			b.WriteString(numStr(y))
		default:
			return "", false
		}
	}
	return b.String(), !pair
}
