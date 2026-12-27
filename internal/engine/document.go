// Package engine lays out and paints HTML documents: the cascade, the box
// tree, block, inline, table, flex and grid layout, and a display list
// that a platform painter draws. It does not fetch anything itself; the
// caller asks it which style sheets and images it needs and hands them in.
package engine

import (
	"bytes"
	"image"
	"io"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/svg"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// sheetSlot is a style sheet in document order: a <style>, a <link>, or an
// @import of one of those.
type sheetSlot struct {
	url     string // empty for <style>
	media   string
	sheet   *css.Sheet
	text    string // of a loaded sheet
	base    string
	loaded  bool
	imports []*sheetSlot
	charset string // of the <link>
	// layer is the cascade layer of the @import, in the layers of the
	// sheet that imports it, "" for none; layersBefore is the number of
	// layers that sheet declares before the @import.
	layer        string
	layersBefore int
	// owner is the <style> or <link> element of the sheet, or of the
	// sheet that imports it; nil for the UA style sheet.
	owner *html.Node
}

// Refresh is a <meta http-equiv="refresh">.
type Refresh struct {
	Seconds int
	URL     string
}

// Document is a parsed HTML document with the resources it uses.
type Document struct {
	Charset    string                     // the encoding of the page, which its style sheets default to
	langMarked bool                       // the elements have their language attribute
	tiles      map[tileKey]image.Image    // small background images repeated
	biSlices   map[biSliceKey]image.Image // the parts of border images, see imageSlice
	grads      map[gradKey]image.Image    // gradients drawn at a size
	shadowImgs map[shadowKey]*image.RGBA  // the shadows of boxes, see shadowImage
	xml        bool                       // parsed as XML: element names are case-sensitive
	URL        string
	// ContentType is the type that the document was served as when it
	// shows something other than HTML, such as text in a <pre>.
	ContentType string
	// Source is the markup that an HTML document was parsed from, which
	// the page parses again with its scripts running as they come; nil
	// when it was nested too deep to parse as it is.
	Source    []byte
	baseURL   string
	origBase  string // baseURL before a <base>
	scripting bool   // scripts run in it
	Root      *html.Node
	filters   map[string]*svg.Filter // the SVG filters by id, see svgFilter
	Title     string
	// Visited reports whether a URL is in the history, for :visited
	// besides the page itself; nil for none.
	Visited func(url string) bool
	visits  map[string]visitState // of the links by href, see linkVisited
	// The shadow trees by host, in tree order, and the nodes assigned to
	// the slots in them, see shadowdom.go.
	shadows    map[*html.Node]*shadowTree
	shadowList []*shadowTree
	assigned   map[*html.Node][]*html.Node
	Refresh    *Refresh
	// slotOf is the slot that a node is assigned to, and slotTree the
	// shadow tree of a slot with nodes assigned to it.
	slotOf   map[*html.Node]*html.Node
	slotTree map[*html.Node]*shadowTree
	// canScroll holds the scroll buttons whose element can scroll their
	// way, from the last layout, see scrollmarker.go.
	canScroll map[scrollKey]bool
	// activeMarker holds the element whose scroll marker is active, by
	// its scroll container, from the last layout, where that is not the
	// first marker.
	activeMarker map[*html.Node]*html.Node
	// columns holds the column count of the multi-column containers with
	// column scroll markers, from the last layout.
	columns map[*html.Node]int
	// layoutStates tells that the scroll pseudo-elements depend on the
	// layout: a scroll button with a style for :enabled or :disabled, or
	// column scroll markers. rerender tells that the page is laid out
	// again for them.
	layoutStates, rerender bool

	slots []*sheetSlot
	// overrides are the texts of the sheets that scripts changed, and
	// disabledSheets the sheets they disabled, see SetSheetText.
	overrides      map[*html.Node]sheetOverride
	disabledSheets map[*html.Node]bool
	// adopted are the adopted style sheets of the document and its shadow
	// trees, by their roots.
	adopted map[*html.Node][]AdoptedSheet
	// loadedSheets keeps the sheets loaded so far by URL, see Changed.
	loadedSheets map[string]*sheetSlot
	uaSheet      *sheetSource
	index        *ruleIndex
	styleKey     [3]float64
	styles       map[*html.Node]*nodeStyle
	inline       map[string][]css.Decl

	// The query containers, see container.go: the sizes of their
	// content boxes in the last layout, whether the styles depend on
	// them, whether a style attribute has a cq unit, and the layouts of
	// a Render for them.
	cqSizes     map[*html.Node][2]float64
	cqStyled    map[*html.Node][2]float64 // the sizes the styles were computed with
	cqSizesUsed bool
	cqAny       bool // there is a size container
	cqInline    bool
	cqPass      int

	// Images holds decoded images by absolute URL.
	Images map[string]image.Image
	// canvases holds what scripts drew on <canvas> elements.
	canvases map[*html.Node]image.Image
	failed   map[string]bool
	// unoriented holds the images with an EXIF orientation as they are
	// stored, for image-orientation: none.
	unoriented map[string]image.Image
	wanted     map[string]bool
	svgs       map[svgKey]image.Image // SVG images drawn at their size
	svgLayers  map[svgKey]svgLayers   // inline <svg> drawn, see inlineSVG
	svgData    map[string]string      // the images of SVG <image> elements as data: URLs, see svgImageData
	// The elements of SVG files that clip-path and mask-image refer to,
	// by their markup; see svgTree.
	svgTrees map[string]*html.Node
	svgFiles map[*html.Node]*Document  // the documents of those, by root
	linked   map[linkedKey]image.Image // see linkedImage
	// The fonts of the last layout, which draw the text of SVG images,
	// and the documents of those images, by their markup; see
	// svgImageSource.
	fonts   FontSource
	svgDocs map[string]*Document
	// How deep the document is in SVG images, see maxImageDepth.
	imageDepth int
	target     *html.Node // of the fragment of the URL of an SVG image
	// The foreignObjects being drawn, in each other, see fobject.go, and
	// the links in those of the inline <svg>s drawn.
	foreign   int
	foreignIn []*html.Node

	// The web fonts, see fontface.go.
	faces     []*fontFace
	fontFiles map[string]*fontFile
	fontCache map[string][][]*WebFont
	featVals  map[string]map[string]map[string][]int
	palettes  map[string]map[string]*Palette // of @font-palette-values, by name and family
	mediaEnv  css.MediaEnv
	// Print lays the document out for the print media type, as for
	// printing or a PDF, instead of for the screen.
	Print bool

	// Values holds the values of form controls that the user changed.
	Values map[*html.Node]string
	// Checked holds the checkedness of checkboxes and radio buttons that
	// is not that of their checked attribute, and CheckedDirty those whose
	// checkedness the user or a script set, which no longer follows the
	// attribute.
	Checked      map[*html.Node]bool
	CheckedDirty map[*html.Node]bool
	// Selected holds the selectedness of options that is not that of
	// their selected attribute.
	Selected map[*html.Node]bool
	// entries are the entry lists that scripts made for the next
	// submission of forms, see SetEntries.
	entries map[*html.Node][]FormEntry

	// The nested documents, see frame.go: those of frames by URL, nil
	// when one did not load, and those of srcdoc attributes; the srcdoc
	// a document was made from, how deep it is nested, the document
	// that holds it and the element it was last shown in.
	frames    map[string]*Document
	srcdocs   map[*html.Node]*Document
	srcdoc    string
	depth     int
	parent    *Document
	container *html.Node
	// navs holds the documents that frame elements show in place of
	// that of their src, after they navigated, and frameScroll where
	// frames are scrolled to, in CSS pixels; both by frame element.
	navs        map[*html.Node]*Document
	frameScroll map[*html.Node]Point
	// boxScrolls holds where scroll containers are scrolled to, see
	// SetBoxScroll.
	boxScrolls map[*html.Node]Point
	// FrameScrollbars draws scroll bars in frames whose document does
	// not fit, and over scroll containers that the user scrolls, as the
	// app does; the reftests show them without.
	FrameScrollbars bool
}

var uaSheet = css.Parse(uaCSS)

var uaQuirksSheet = &sheetSource{sheet: css.Parse(uaQuirksCSS), ua: true}

// Parse parses an HTML document (UTF-8) loaded from pageURL.
func Parse(r io.Reader, pageURL string) (*Document, error) {
	src, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	src = bytes.TrimPrefix(src, []byte("\xef\xbb\xbf")) // a byte order mark is not text
	src = fixDoctype(src)
	root, flat, err := parseFixed(src)
	if err != nil {
		return nil, err
	}
	d := newDocument(root, pageURL)
	if !flat {
		d.Source = src
	}
	return d, nil
}

// parseHTML parses an HTML document (UTF-8).
func parseHTML(src []byte) (*html.Node, error) {
	src = bytes.TrimPrefix(src, []byte("\xef\xbb\xbf")) // a byte order mark is not text
	root, _, err := parseFixed(fixDoctype(src))
	return root, err
}

// parseFixed parses an HTML document whose doctype was fixed, and tells
// whether it was flattened.
func parseFixed(src []byte) (*html.Node, bool, error) {
	root, err := ParseHTML(bytes.NewReader(src), false)
	if err == nil {
		return root, false, nil
	}
	// The parser refuses documents nested more than 512 deep. Drop the
	// tags below a depth it accepts and try again.
	root, err = ParseHTML(bytes.NewReader(flatten(src, 200)), false)
	return root, true, err
}

func newDocument(root *html.Node, pageURL string) *Document {
	return newDocumentAt(root, pageURL, pageURL)
}

// newDocumentAt makes a document whose relative URLs resolve against base
// when it has no <base> of its own.
func newDocumentAt(root *html.Node, pageURL, base string) *Document {
	return makeDocument(root, pageURL, base, false)
}

// makeDocument makes a document of a tree that the HTML parser made, or
// the XML parser with xml, which leaves templates as they are.
func makeDocument(root *html.Node, pageURL, base string, xml bool) *Document {
	d := &Document{
		URL: pageURL, baseURL: base, origBase: base, Root: root, xml: xml,
		uaSheet: &sheetSource{sheet: uaSheet, ua: true},
		Images:  map[string]image.Image{}, failed: map[string]bool{}, wanted: map[string]bool{},
		Values: map[*html.Node]string{}, Checked: map[*html.Node]bool{}, CheckedDirty: map[*html.Node]bool{}, Selected: map[*html.Node]bool{}, inline: map[string][]css.Decl{},
	}
	if !xml {
		d.attachShadowRoots(root, nil)
	}
	d.scan()
	d.assignSlots()
	return d
}

var publicDoctype = regexp.MustCompile(`(?is)^((?:\s|<!--.*?-->)*)<!doctype\s+html\s+public\s*("[^"]*"|'[^']*')\s*>`)

// fixDoctype works around the parser putting a document in quirks mode
// when the doctype has a public identifier but no system identifier, or
// spells the name in capitals, as in <!DOCTYPE HTML PUBLIC "-//W3C//DTD
// HTML 4.01//EN">. Such a doctype is rewritten in lower case with an empty
// system identifier, except for the two public identifiers that do mean
// quirks mode without one.
func fixDoctype(src []byte) []byte {
	m := publicDoctype.FindSubmatchIndex(src)
	if m == nil {
		return src
	}
	id := strings.ToLower(string(src[m[4]+1 : m[5]-1]))
	if strings.HasPrefix(id, "-//w3c//dtd html 4.01 frameset//") || strings.HasPrefix(id, "-//w3c//dtd html 4.01 transitional//") {
		return src
	}
	out := make([]byte, 0, len(src)+16)
	out = append(out, src[:m[3]]...)
	out = append(out, "<!DOCTYPE html PUBLIC "...)
	out = append(out, src[m[4]:m[5]]...)
	out = append(out, ` "">`...)
	return append(out, src[m[1]:]...)
}

// flatten drops the start and end tags of elements nested deeper than
// limit, keeping their content.
func flatten(src []byte, limit int) []byte {
	var out bytes.Buffer
	z := html.NewTokenizer(bytes.NewReader(src))
	depth := 0
	skipped := 0 // open tags that were dropped
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return out.Bytes()
		case html.StartTagToken:
			name, _ := z.TagName()
			if voidElement(string(name)) {
				break
			}
			if depth >= limit {
				skipped++
				continue
			}
			depth++
		case html.EndTagToken:
			if skipped > 0 {
				skipped--
				continue
			}
			if depth > 0 {
				depth--
			}
		}
		out.Write(z.Raw())
	}
}

func voidElement(name string) bool {
	switch strings.ToLower(name) {
	case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "source", "track", "wbr", "param":
		return true
	}
	return false
}

// ParseString parses an HTML document held in a string.
func ParseString(s, pageURL string) *Document {
	d, _ := Parse(strings.NewReader(s), pageURL)
	return d
}

// BaseURL is the URL that relative links resolve against.
func (d *Document) BaseURL() string { return d.baseURL }

// IsXML reports whether the document was parsed as XML.
func (d *Document) IsXML() bool { return d.xml }

// Quirks reports whether the document is in quirks mode: an HTML page
// without a doctype.
func (d *Document) Quirks() bool {
	if d.xml {
		return false
	}
	for c := d.Root.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.DoctypeNode {
			return false
		}
	}
	return true
}

// SheetCharset returns the encoding a style sheet at u has when neither
// it nor its response says: that of its <link>, else of the document.
func (d *Document) SheetCharset(u string) string {
	for _, s := range d.allSlots() {
		if s.url == u && s.charset != "" {
			return s.charset
		}
	}
	for _, c := range d.subDocs() {
		if slices.Contains(c.SheetRequests(), u) {
			return c.SheetCharset(u)
		}
	}
	return d.Charset
}

// Resolve makes a URL in the document absolute.
func (d *Document) Resolve(ref string) string { return resolveURL(d.baseURL, ref) }

// scan finds the base URL, the title, the refresh and the style sheets.
func (d *Document) scan() {
	var walk func(n *html.Node)
	foundBase := false
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.DataAtom {
			case atom.Base:
				if h, ok := getAttr(n, "href"); ok && !foundBase {
					d.baseURL = resolveURL(d.baseURL, h)
					foundBase = true
				}
			case atom.Title:
				if d.Title == "" && (n.Namespace == "" || n.Parent != nil && n.Parent.Parent == d.Root) {
					d.Title = strings.Join(strings.Fields(textContent(n)), " ")
				}
			case atom.Meta:
				if strings.EqualFold(attrVal(n, "http-equiv"), "refresh") && d.Refresh == nil {
					d.Refresh = parseRefresh(attrVal(n, "content"))
				}
			case atom.Style:
				if isStyleType(attrVal(n, "type")) && !d.disabledSheets[n] {
					d.slots = append(d.slots, &sheetSlot{media: attrVal(n, "media"), base: d.baseURL, loaded: true, sheet: d.styleSheet(n), owner: n})
				}
			case atom.Link:
				if s := d.linkSheet(n); s != nil {
					d.slots = append(d.slots, s)
				}
			case atom.Math:
				return
			case atom.Template:
				// The contents of a template are not in the document.
				if htmlElement(n) {
					return
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(d.Root)
	d.slots = append(d.slots, d.adoptedSlots(d.Root)...)
	// Relative URLs of <style> sheets resolve against <base>, which may
	// come after them.
	for _, s := range d.slots {
		if s.url == "" {
			s.base = d.baseURL
		}
	}
	for _, s := range d.slots {
		if s.sheet != nil {
			d.addImports(s)
		}
	}
}

// linkSheet returns the style sheet of a <link>, nil when it is not one
// that applies.
func (d *Document) linkSheet(n *html.Node) *sheetSlot {
	isSheet, alt := false, false
	for _, r := range strings.Fields(strings.ToLower(attrVal(n, "rel"))) {
		switch r {
		case "stylesheet":
			isSheet = true
		case "alternate":
			alt = true
		}
	}
	href := attrVal(n, "href")
	if !isSheet || alt || href == "" || !isStyleType(attrVal(n, "type")) {
		return nil
	}
	if _, disabled := getAttr(n, "disabled"); disabled || d.disabledSheets[n] {
		return nil
	}
	u := resolveURL(d.baseURL, href)
	return &sheetSlot{url: WithCORS(u, crossOriginAttr(n)), media: attrVal(n, "media"), base: u, charset: attrVal(n, "charset"), owner: n}
}

// allSlots returns the style sheets of the document and of its shadow
// trees.
func (d *Document) allSlots() []*sheetSlot {
	if len(d.shadowList) == 0 {
		return d.slots
	}
	out := slices.Clone(d.slots)
	for _, t := range d.shadowList {
		out = append(out, t.slots...)
	}
	return out
}

// loadedSheets adds the loaded sheets with a URL in ss and their imports
// to loaded, by URL.
func loadedSheets(ss []*sheetSlot, loaded map[string]*sheetSlot) {
	for _, s := range ss {
		if s.url != "" && s.loaded {
			loaded[s.url] = s
		}
		loadedSheets(s.imports, loaded)
	}
}

// reuseSheets gives the sheets in ss that are not loaded what loaded has
// for their URL.
func reuseSheets(ss []*sheetSlot, loaded map[string]*sheetSlot) {
	for _, s := range ss {
		if old := loaded[s.url]; old != nil && !s.loaded {
			s.loaded, s.sheet, s.text, s.imports = true, old.sheet, old.text, old.imports
			continue
		}
		reuseSheets(s.imports, loaded)
	}
}

func isStyleType(t string) bool {
	t = strings.ToLower(strings.TrimSpace(t))
	return t == "" || t == "text/css"
}

func parseRefresh(c string) *Refresh {
	c = strings.TrimSpace(c)
	secs, rest, _ := strings.Cut(c, ";")
	if !strings.Contains(secs, "url") && strings.ContainsAny(secs, ",") {
		secs, rest, _ = strings.Cut(c, ",")
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(secs), 64)
	if err != nil {
		return nil
	}
	r := &Refresh{Seconds: int(n)}
	rest = strings.TrimSpace(rest)
	if len(rest) > 3 && strings.EqualFold(rest[:3], "url") {
		rest = strings.TrimSpace(rest[3:])
		rest = strings.TrimSpace(strings.TrimPrefix(rest, "="))
	}
	r.URL = strings.Trim(rest, `'" `)
	return r
}

func (d *Document) addImports(s *sheetSlot) {
	for _, im := range s.sheet.Imports {
		// After a rule it is ignored; invalid rules do not count.
		if im.Late || slices.ContainsFunc(s.sheet.Rules[:im.Rules], func(r css.Rule) bool { return validSelector(r.Selector) }) {
			continue
		}
		u := resolveURL(s.base, im.URL)
		if len(s.imports) > 32 {
			break
		}
		s.imports = append(s.imports, &sheetSlot{url: u, media: im.Media, base: u, layer: im.Layer, layersBefore: im.Layers, owner: s.owner})
	}
}

// SheetRequests returns the URLs of the style sheets that are needed and
// not loaded yet.
func (d *Document) SheetRequests() []string {
	var out []string
	var walk func(ss []*sheetSlot, depth int)
	walk = func(ss []*sheetSlot, depth int) {
		for _, s := range ss {
			if !s.loaded {
				out = append(out, s.url)
			}
			if depth < 8 {
				walk(s.imports, depth+1)
			}
		}
	}
	walk(d.allSlots(), 0)
	for _, c := range d.subDocs() {
		for _, u := range c.SheetRequests() {
			if !slices.Contains(out, u) {
				out = append(out, u)
			}
		}
	}
	return out
}

// SetSheet hands in a style sheet that was requested. A failed load is
// given with ok false.
func (d *Document) SetSheet(u, text string, ok bool) {
	var walk func(ss []*sheetSlot)
	walk = func(ss []*sheetSlot) {
		for _, s := range ss {
			if s.url == u && !s.loaded {
				s.loaded = true
				if ok {
					s.sheet, s.text = css.Parse(text), text
					d.addImports(s)
				}
			}
			walk(s.imports)
		}
	}
	walk(d.allSlots())
	d.index = nil
	for _, c := range d.subDocs() {
		c.SetSheet(u, text, ok)
	}
}

// ImageRequests returns the URLs of the images that the last Render needed
// and that are not loaded yet.
func (d *Document) ImageRequests() []string {
	var out []string
	seen := map[string]bool{}
	for k := range d.wanted {
		if _, ok := d.Images[k]; !ok && !d.failed[k] {
			// An image with an integrity check is the file at its URL.
			if u, _ := splitIntegrity(k); !seen[u] {
				seen[u] = true
				out = append(out, u)
			}
		}
	}
	for _, c := range d.subDocs() {
		for _, u := range c.ImageRequests() {
			if !seen[u] {
				seen[u] = true
				out = append(out, u)
			}
		}
	}
	return out
}

// SetCanvas hands in what a script drew on a <canvas>, which the element
// shows in the next layout; nil takes it away.
func (d *Document) SetCanvas(n *html.Node, img image.Image) {
	if img == nil {
		delete(d.canvases, n)
		return
	}
	if d.canvases == nil {
		d.canvases = map[*html.Node]image.Image{}
	}
	d.canvases[n] = img
}

// ReplaceCanvas shows img on canvas n of page p, a layout of the
// document, and keeps it for the next, as SetCanvas does, without laying
// out the page again. It is false, and changes nothing, when p does not
// show what the canvas had as it is, as through a filter, or img has
// another size: the document has to be laid out again for it.
func (p *Page) ReplaceCanvas(n *html.Node, img image.Image) bool {
	d := p.Doc
	old := d.canvases[n]
	if old == nil || img == nil || old.Bounds() != img.Bounds() {
		return false
	}
	found := false
	for i := range p.Ops {
		if op := &p.Ops[i]; op.Kind == OpImage && op.Img == old {
			found = true
		}
	}
	if !found {
		return false
	}
	for i := range p.Ops {
		if op := &p.Ops[i]; op.Kind == OpImage && op.Img == old {
			op.Img = img
		}
	}
	d.canvases[n] = img
	// A repaint paints it too, see Page.Repaint.
	var walk func(b *Box)
	walk = func(b *Box) {
		if b.img == old {
			b.img = img
		}
		for _, k := range b.kids {
			walk(k)
		}
	}
	if p.boxes != nil {
		walk(p.boxes)
	}
	return true
}

// SetImage hands in an image; nil marks it as failed. The images of
// url()s with an integrity() modifier fail, as the file is not known;
// see SetImageData.
func (d *Document) SetImage(u string, img image.Image) {
	d.SetImageData(u, img, nil)
}

// SetImageData hands in an image and the file it was decoded from, which
// the url()s with an integrity() modifier check; img nil marks it as
// failed.
func (d *Document) SetImageData(u string, img image.Image, data []byte) {
	// Inline SVG may use what it refers to in the file.
	d.svgs, d.svgLayers = nil, nil
	for _, c := range d.subDocs() {
		c.SetImageData(u, img, data)
	}
	var ds digests
	for k := range d.wanted {
		ku, meta := splitIntegrity(k)
		if ku != u || meta == "" {
			continue
		}
		if ds == nil && data != nil {
			ds = digestsOf(data)
		}
		// The response of a no-cors request of another origin is
		// opaque, which no integrity check matches.
		if img == nil || !d.sameOrigin(ku) || !integrityMatches(meta, ds) {
			d.failed[k] = true
		} else {
			d.Images[k] = d.imageView(u, img)
		}
	}
	// Inline SVG drawn before is drawn again, with the image.
	d.svgs, d.svgLayers = nil, nil
	if img == nil {
		d.failed[u] = true
		return
	}
	if o, ok := img.(orientedImage); ok {
		// Shown turned as its EXIF data says, unless image-orientation
		// is none.
		if d.unoriented == nil {
			d.unoriented = map[string]image.Image{}
		}
		d.unoriented[u] = o.Unoriented()
		for k, m := range d.Images {
			if m == img {
				d.Images[k] = o.Shown()
			}
		}
		img = o.Shown()
	}
	d.Images[u] = d.imageView(u, img)
}

// orientedImage is an image with an EXIF orientation, see fetch.Oriented.
type orientedImage interface {
	Shown() image.Image
	Unoriented() image.Image
}

// image returns the loaded image at u as a box with style st shows it:
// as stored when image-orientation is none, which an image from another
// origin does not take.
func (d *Document) image(u string, st *Style) image.Image {
	if st != nil && st.NoOrient {
		if m := d.unoriented[u]; m != nil && d.sameOrigin(u) {
			return m
		}
	}
	m := d.Images[u]
	if si, ok := m.(*svg.Image); ok && st != nil && st.LinkParams != "" {
		return d.linkedImage(si, st)
	}
	return m
}

// linkedImage returns the SVG image si drawn with the parameters of the
// link-parameters property of st. A typed <color> parameter takes the
// colour of the element for currentcolor, and is left out when it is no
// colour.
func (d *Document) linkedImage(si *svg.Image, st *Style) image.Image {
	params := linkParams(st.LinkParams, st.Color)
	var key strings.Builder
	for _, k := range slices.Sorted(maps.Keys(params)) {
		key.WriteString(k + ":" + params[k] + ";")
	}
	lk := linkedKey{si, key.String()}
	if m, ok := d.linked[lk]; ok {
		return m
	}
	m := si.Linked(params, nil)
	if d.linked == nil || len(d.linked) > 256 {
		d.linked = map[linkedKey]image.Image{}
	}
	d.linked[lk] = m
	return m
}

// linkParams returns the parameters of the value v of link-parameters,
// with cur as currentcolor.
func linkParams(v string, cur css.Color) map[string]string {
	params := map[string]string{}
	for _, p := range svg.ParseParams(v) {
		v := p.Value
		if strings.EqualFold(p.Type, "<color>") {
			c, isCur, ok := css.ParseColor(v)
			if !ok {
				continue
			}
			if isCur {
				c = cur
			}
			v = svgColorString(c)
		}
		params[p.Name] = v
	}
	return params
}

// linkedKey is an SVG image with linked parameters, see linkedImage.
type linkedKey struct {
	img    *svg.Image
	params string
}

// sameOrigin tells whether the image at u is CORS-same-origin with the
// document: of its origin, a data: URL, or loaded with CORS (which fails
// when the server does not allow it).
func (d *Document) sameOrigin(u string) bool {
	u, _ = splitIntegrity(u)
	if strings.HasPrefix(strings.ToLower(u), "data:") {
		return true
	}
	if _, cors := SplitRequest(u); cors != "" {
		return true
	}
	a, err1 := url.Parse(u)
	b, err2 := url.Parse(d.URL)
	return err1 == nil && err2 == nil && strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

// imageView is the image at u: an SVG image may have a view that the
// fragment of u names.
func (d *Document) imageView(u string, img image.Image) image.Image {
	u, _ = splitIntegrity(u)
	u, _ = SplitRequest(u)
	if si, ok := img.(*svg.Image); ok && si.Src != "" {
		if _, frag, ok := strings.Cut(u, "#"); ok {
			return si.View(frag)
		}
	}
	return img
}

func (d *Document) wantImage(u string) {
	if u == "" || strings.HasPrefix(u, "javascript:") {
		return
	}
	if _, ok := d.Images[u]; !ok && !d.failed[u] {
		d.wanted[u] = true
	}
}

// imageSource picks the URL of an <img>: src, or the first candidate of
// srcset when there is no src, with its density from a srcset x
// descriptor, else 1.
func (d *Document) imageSource(n *html.Node) (string, float64) {
	density := 1.0
	src := strings.TrimSpace(attrVal(n, "src"))
	if src == "" || strings.HasPrefix(src, "data:image/gif;base64,R0lGOD") && attrVal(n, "data-src") != "" {
		if ds := attrVal(n, "data-src"); ds != "" {
			src = ds
		}
	}
	if src == "" {
		if ss := attrVal(n, "srcset"); ss != "" {
			src, density = bestSrcset(ss)
		}
	}
	if src == "" {
		// A <picture> may have it in a <source>.
		if p := n.Parent; p != nil && p.DataAtom == atom.Picture {
			for c := p.FirstChild; c != nil; c = c.NextSibling {
				if c.DataAtom == atom.Source {
					if ss := attrVal(c, "srcset"); ss != "" {
						src, density = bestSrcset(ss)
						break
					}
				}
			}
		}
	}
	if src == "" {
		return "", 1
	}
	return resolveURL(d.baseURL, src), density
}

// bestSrcset picks the candidate of a srcset of the highest density, or
// the width nearest to 1000 pixels. density is that of its x descriptor,
// 1 for others.
func bestSrcset(ss string) (best string, density float64) {
	cands := strings.Split(ss, ",")
	bestW := 0.0
	for _, c := range cands {
		f := strings.Fields(c)
		if len(f) == 0 {
			continue
		}
		w := 1.0
		if len(f) > 1 {
			v := strings.TrimRight(f[1], "wx")
			w, _ = strconv.ParseFloat(v, 64)
			if strings.HasSuffix(f[1], "w") {
				w /= 1000 // prefer a width near 1000
				if w > 1 {
					w = 2 - w
				}
			}
		}
		if best == "" || w > bestW {
			best, bestW, density = f[0], w, 1
			if len(f) > 1 && strings.HasSuffix(f[1], "x") && w > 0 {
				density = w
			}
		}
	}
	return best, density
}

// inputValue returns the current value of a text control.
func (d *Document) inputValue(n *html.Node) string {
	if v, ok := d.Values[n]; ok {
		return v
	}
	if n.DataAtom == atom.Textarea {
		return strings.TrimPrefix(textContent(n), "\n")
	}
	return attrVal(n, "value")
}

// InputValue returns the current value of a text control.
func (d *Document) InputValue(n *html.Node) string { return d.ownerOf(n).inputValue(n) }

// autofocused returns the element that has the focus as the page loads:
// the first with the autofocus attribute that is not disabled, or nil.
func (d *Document) autofocused() *html.Node {
	var find func(n *html.Node) *html.Node
	find = func(n *html.Node) *html.Node {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if _, ok := getAttr(c, "autofocus"); ok && htmlElement(c) {
				if _, off := getAttr(c, "disabled"); !off {
					return c
				}
			}
			if f := find(c); f != nil {
				return f
			}
		}
		return nil
	}
	return find(d.Root)
}

// IsChecked tells whether a checkbox or radio button is checked.
func (d *Document) IsChecked(n *html.Node) bool { return d.ownerOf(n).isChecked(n) }

func (d *Document) isChecked(n *html.Node) bool {
	if v, ok := d.Checked[n]; ok {
		return v
	}
	_, ok := getAttr(n, "checked")
	return ok
}

// SetChecked checks or unchecks a checkbox or radio button, as the user
// or a script does: from then on it no longer follows its checked
// attribute. Checking a radio button unchecks the others of its group.
func (d *Document) SetChecked(n *html.Node, on bool) {
	if o := d.ownerOf(n); o != d {
		o.SetChecked(n, on)
		return
	}
	d.CheckedDirty[n] = true
	d.Checked[n] = on
	d.RadioGroupChanged(n)
}

// SetCheckedness sets the checkedness of n without making it dirty.
func (d *Document) SetCheckedness(n *html.Node, on bool) {
	if o := d.ownerOf(n); o != d {
		o.SetCheckedness(n, on)
		return
	}
	d.Checked[n] = on
	d.RadioGroupChanged(n)
}

// OptionSelected tells the selectedness of option n.
func (d *Document) OptionSelected(n *html.Node) bool {
	if v, ok := d.ownerOf(n).Selected[n]; ok {
		return v
	}
	_, ok := getAttr(n, "selected")
	return ok
}

// SetOptionSelected sets the selectedness of option n.
func (d *Document) SetOptionSelected(n *html.Node, on bool) { d.ownerOf(n).Selected[n] = on }

// OptionInserted follows the insertion of option n: when it is selected
// and its select allows one selected option, the others are not.
func (d *Document) OptionInserted(n *html.Node) {
	o := d.ownerOf(n)
	var sel *html.Node
	for p := n.Parent; p != nil && p.Type == html.ElementNode; p = p.Parent {
		if htmlElement(p) && (p.DataAtom == atom.Datalist || p.DataAtom == atom.Option || p.DataAtom == atom.Hr || p.Data == "selectedcontent") {
			return
		}
		if htmlElement(p) && p.DataAtom == atom.Select {
			sel = p
			break
		}
	}
	if sel == nil || !o.OptionSelected(n) {
		return
	}
	if _, multi := getAttr(sel, "multiple"); multi {
		return
	}
	for _, opt := range SelectOptions(sel) {
		if opt.Node != n && o.OptionSelected(opt.Node) {
			o.Selected[opt.Node] = false
		}
	}
}

// CheckedAttrChanged follows a change of the checked attribute of n: the
// checkedness of a control that is not dirty is that of the attribute.
func (d *Document) CheckedAttrChanged(n *html.Node) {
	if o := d.ownerOf(n); o != d {
		o.CheckedAttrChanged(n)
		return
	}
	if d.CheckedDirty[n] {
		return
	}
	delete(d.Checked, n)
	d.RadioGroupChanged(n)
}

// ClearChecked makes the checkedness of n that of its checked attribute
// again, as resetting it does.
func (d *Document) ClearChecked(n *html.Node) {
	if o := d.ownerOf(n); o != d {
		o.ClearChecked(n)
		return
	}
	delete(d.CheckedDirty, n)
	delete(d.Checked, n)
	d.RadioGroupChanged(n)
}

// CheckedIsDirty tells that the user or a script set the checkedness of n.
func (d *Document) CheckedIsDirty(n *html.Node) bool { return d.ownerOf(n).CheckedDirty[n] }

// RadioGroupChanged unchecks the other radio buttons of the group of n
// when n is a checked radio button: after it became checked, its name,
// type or form owner changed or it was put in a tree.
func (d *Document) RadioGroupChanged(n *html.Node) {
	if o := d.ownerOf(n); o != d {
		o.RadioGroupChanged(n)
		return
	}
	if !isRadio(n) || !d.isChecked(n) {
		return
	}
	name := attrVal(n, "name")
	if name == "" {
		return // a radio button without a name is in no group
	}
	// The group is of the radio buttons with the name in the same form
	// owner and tree.
	form := FormOf(n)
	root := n
	for root.Parent != nil {
		root = root.Parent
	}
	walkElements(root, func(o *html.Node) {
		if o != n && isRadio(o) && attrVal(o, "name") == name && FormOf(o) == form && d.isChecked(o) {
			d.Checked[o] = false
		}
	})
}

func isRadio(n *html.Node) bool {
	return n.DataAtom == atom.Input && htmlElement(n) && asciiLower(strings.TrimSpace(attrVal(n, "type"))) == "radio"
}

// SelectOption selects option i of a select element.
func (d *Document) SelectOption(sel *html.Node, i int) {
	for k, o := range SelectOptions(sel) {
		d.SetOptionSelected(o.Node, k == i)
	}
}

// Options returns the options of a select element with their
// selectedness, see SelectOptions.
func (d *Document) Options(sel *html.Node) []Option {
	o := d.ownerOf(sel)
	return selectOptions(sel, func(n *html.Node) bool { return o.OptionSelected(n) })
}

func removeAttr(n *html.Node, k string) {
	out := n.Attr[:0]
	for _, a := range n.Attr {
		if a.Key != k {
			out = append(out, a)
		}
	}
	n.Attr = out
}

func walkElements(n *html.Node, f func(*html.Node)) {
	if n.Type == html.ElementNode {
		f(n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walkElements(c, f)
	}
}

// FormOf returns the form a control belongs to.
func FormOf(n *html.Node) *html.Node {
	if id := attrVal(n, "form"); id != "" {
		root := n
		for root.Parent != nil {
			root = root.Parent
		}
		var found *html.Node
		walkElements(root, func(o *html.Node) {
			if found == nil && o.DataAtom == atom.Form && attrVal(o, "id") == id {
				found = o
			}
		})
		if found != nil {
			return found
		}
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.DataAtom == atom.Form {
			return p
		}
	}
	return nil
}

// sheets returns the style sheets in cascade order.
func (d *Document) sheets() []*sheetSource { return d.sheetsFrom(d.slots) }

// sheetsFrom returns the style sheets of slots in cascade order, after
// those of the UA.
func (d *Document) sheetsFrom(slots []*sheetSlot) []*sheetSource {
	out := []*sheetSource{d.uaSheet}
	if d.Quirks() {
		out = append(out, uaQuirksSheet)
	}
	// The cascade layers of all author sheets, in the order they are
	// declared: the layers of a sheet go inside the layer of its
	// @import, and the anonymous ones are told apart by the sheet.
	order := &[]css.LayerDecl{}
	declare := func(full, media string) {
		for i := 0; i <= len(full); i++ {
			if i == len(full) || full[i] == '.' {
				if l := (css.LayerDecl{Name: full[:i], Media: media}); !slices.Contains(*order, l) {
					*order = append(*order, l)
				}
			}
		}
	}
	id := 0
	var walk func(ss []*sheetSlot, media, prefix string, depth int)
	walk = func(ss []*sheetSlot, media, prefix string, depth int) {
		for _, s := range ss {
			if s.sheet == nil {
				continue
			}
			m := sheetMedia(media, s.media)
			id++
			src := &sheetSource{sheet: s.sheet, base: s.base, media: m, layerPrefix: prefix, id: id, layerOrder: order, owner: s.owner}
			done := 0
			declareUpTo := func(n int) {
				for ; done < n && done < len(s.sheet.Layers); done++ {
					l := s.sheet.Layers[done]
					declare(src.layer(l.Name), css.JoinMedia(m, l.Media))
				}
			}
			if depth < 8 {
				// Imports come first, with the layers declared before
				// them.
				for _, im := range s.imports {
					declareUpTo(im.layersBefore)
					p := prefix
					if im.layer != "" {
						p = src.layer(im.layer)
						declare(p, sheetMedia(m, im.media))
					}
					walk([]*sheetSlot{im}, m, p, depth+1)
				}
			}
			declareUpTo(len(s.sheet.Layers))
			out = append(out, src)
		}
	}
	walk(slots, "", "", 0)
	return out
}

// sheetMedia is the media query list of a sheet with the media own in a
// sheet for media outer.
func sheetMedia(outer, own string) string {
	if own == "" || strings.EqualFold(strings.TrimSpace(own), "all") {
		return outer
	}
	return css.JoinMedia(outer, own)
}

// cascade computes the style of every element for a viewport. The fonts
// measure the ch unit.
func (d *Document) cascade(fonts FontSource, vw, vh, scale float64) {
	key := [3]float64{vw, vh, scale}
	if d.index == nil {
		if !d.langMarked {
			markLanguages(d.Root, "")
			for _, t := range d.shadowList {
				markLanguages(t.root, attrVal(t.host, langAttr))
			}
			d.langMarked = true
		}
		d.index = compileRules(d.sheets(), d.xml)
		d.compileShadows()
		d.styles = nil
		d.faces, d.fontCache, d.featVals, d.palettes = nil, nil, nil, nil
	}
	d.mediaEnv = css.MediaEnv{Width: vw / scale, Height: vh / scale, Print: d.Print, Custom: d.index.customMedia}
	changed := d.index.updateMedia(d.mediaEnv)
	for _, t := range d.shadowList {
		changed = t.index.updateMedia(d.mediaEnv) || changed
	}
	if changed {
		d.fontCache, d.featVals = nil, nil
	}
	if d.styles != nil && !changed && key == d.styleKey && !d.visitsChanged() {
		return
	}
	d.styleKey = key
	d.styles = map[*html.Node]*nodeStyle{}
	d.visits = nil
	d.cqSizesUsed, d.cqAny = false, false
	d.index.container = func(conds [][]css.ContainerCond, n *html.Node) bool { return d.containerMatch(conds, n, nil) }
	d.index.ctx.targetCurrent = map[*html.Node]bool{}
	d.index.ctx.target = d.target
	d.index.ctx.checked = func(n *html.Node) (bool, bool) { v, ok := d.Checked[n]; return v, ok }
	for _, t := range d.shadowList {
		t.index.container, t.index.ctx.targetCurrent = d.index.container, d.index.ctx.targetCurrent
	}
	d.layoutStates = false
	root := rootStyle(vw, vh, scale)
	root.fonts = newStyleFonts(fonts, d)
	d.cqStyled = d.cqSizes
	cx := &cascader{d: d}
	if d.Root.Type == html.ElementNode {
		cx.anc.at(d.Root)
		cx.anc.push(d.Root)
	}
	cx.kids(d.Root, root)
}

// cascader computes the styles of elements, see cascade.
type cascader struct {
	d         *Document
	buf, vbuf []*compiledRule
	anc       ancestorFilter // of the element being styled
	tree      *shadowTree    // of the elements being styled, nil for the document
	alone     bool           // only the element itself is styled, not its content
	// shared holds the styles that other elements can have too, see
	// shareKey, and key the room for its keys.
	shared map[shareKey]*nodeStyle
	key    []byte
	// line is the style that the part on the first line of a block with
	// ::first-line of the element being styled inherits from: that
	// ::first-line, or the line style of an inline it is in. nil when
	// the element is not in the first line of such a block.
	line *Style
}

// shareKey is what the style of most elements is made of: the style of
// the parent and the element's name, language, rules, presentational
// hints and style attribute, as appendShareKey writes them. Elements with
// the same key, such as the cells of a column, share one style.
type shareKey struct {
	parent *Style
	rest   string
}

// appendShareKey appends to b what the style of c is made of besides the
// style of its parent. ok is false when it depends on more.
func appendShareKey(b []byte, c *html.Node, rules []*compiledRule, hints []css.Decl) (key []byte, ok bool) {
	if c.DataAtom == atom.Html || c.DataAtom == atom.Details || c.DataAtom == atom.Legend {
		return b, false
	}
	str := func(s string) { b = append(append(b, s...), 0) }
	str(c.Namespace)
	str(c.Data)
	str(attrVal(c, langAttr))
	if c.DataAtom == atom.Input {
		str(attrVal(c, "type"))
	}
	for _, r := range rules {
		if r.cq != nil || r.depth() > 0 {
			return b, false
		}
		b = strconv.AppendInt(b, int64(r.order), 36)
		if r.prox != 0 {
			b = strconv.AppendInt(append(b, '~'), int64(r.prox), 36)
		}
		b = append(b, ',')
	}
	for _, h := range hints {
		str(h.Prop)
		str(h.Value)
	}
	b = append(b, 0)
	return append(b, attrVal(c, "style")...), true
}

// shares tells whether the style ns, of an element with a share key, does
// for the others with that key.
func (ns *nodeStyle) shares(elem *elemCtx) bool {
	st := ns.st
	if ns.scrollGroup != nil || ns.scrollMarker != nil || ns.columnMarker != nil || ns.scrollButtons != [4]*Style{} || ns.layoutStates {
		return false
	}
	// Decorations are found back by the style of their box.
	return !elem.used && st.Deco == 0 && st.containerType == 0 && !st.ScrollTargetGroup
}

// kids computes the styles of the children of n, whose style is parent,
// and of their descendants.
func (cx *cascader) kids(n *html.Node, parent *Style) {
	d := cx.d
	// The children of a details but its summary are in its
	// ::details-content, which they inherit from.
	var dc *Style
	var summary *html.Node
	if ns := d.styles[n]; ns != nil && ns.details != nil {
		dc, summary = ns.details.st, detailsSummary(n)
	}
	outer := parent
	// The first legend of a fieldset that is not floated or out of
	// the flow is its rendered legend.
	legend := n.DataAtom == atom.Fieldset && htmlElement(n) && parent.Display != "contents"
	// The children in the flat tree: those of a shadow tree, or the
	// nodes assigned to a slot, which are in the tree of its host.
	tree, inner := cx.tree, cx.tree
	if t := d.shadows[n]; t != nil {
		inner = t
	} else if _, ok := d.assigned[n]; ok && tree != nil {
		inner = tree.outer
	}
	d.flatChildren(n, func(c *html.Node) {
		if c.Type != html.ElementNode {
			return
		}
		parent := outer
		if dc != nil && c != summary {
			parent = dc
		}
		if c.Namespace == "svg" && c.Data != "svg" || c.Namespace == "math" && c.Data != "math" {
			return
		}
		cx.tree = inner
		cx.element(c, parent, n == d.Root, &legend)
	})
	cx.tree = tree
}

// match returns the rules that match element c: those of its tree, and
// for a shadow host those of its shadow tree.
func (cx *cascader) match(c *html.Node, buf []*compiledRule) []*compiledRule {
	ix := cx.d.index
	if cx.tree != nil {
		ix = cx.tree.index
	}
	buf = ix.matchIn(c, buf, &cx.anc)
	if t := cx.d.shadows[c]; t != nil {
		for _, r := range t.index.match(c, nil) {
			if !r.ua {
				buf = append(buf, r)
			}
		}
	}
	return cx.d.matchShadowPseudos(c, cx.tree, buf)
}

// element computes the style of element c, whose parent has style
// parent, and those of its descendants. root tells that c is the root
// element; legend that c may be the rendered legend of its fieldset,
// which it then clears when c is.
func (cx *cascader) element(c *html.Node, parent *Style, root bool, legend *bool) {
	d := cx.d
	cx.buf = cx.match(c, cx.buf)
	buf := cx.buf
	var inl []css.Decl
	if sa, ok := getAttr(c, "style"); ok && sa != "" {
		inl, ok = d.inline[sa]
		if !ok {
			inl = css.ParseInline(sa)
			d.inline[sa] = inl
		}
		d.cqInline = d.cqInline || hasCQUnit(sa)
	}
	h := hints(c, parent.units(), d.container)
	if c.Namespace == "svg" && (c.Data != "svg" || cx.alone) {
		h = append(h, svgHints(c)...)
	}
	link := d.visitedLink(c)
	key, share := []byte(nil), false
	if !root && link == nil && cx.tree == nil && d.shadows[c] == nil && cx.line == nil {
		key, share = appendShareKey(cx.key[:0], c, buf, h)
		cx.key = key
	}
	if share {
		if ns := cx.shared[shareKey{parent, string(key)}]; ns != nil {
			d.styles[c] = ns
			cx.descend(c, ns.st)
			return
		}
	}
	elem := &elemCtx{n: c, xml: d.xml}
	ix := d.index
	if cx.tree != nil {
		ix = cx.tree.index
	}
	st := d.animatedStyle(declsFor(buf, inl, h, "", d.baseURL), parent, elem, ix)
	if link != nil {
		ix.ctx.visited = link
		cx.vbuf = cx.match(c, cx.vbuf)
		ix.ctx.visited = nil
		st.takeVisited(d.animatedStyle(declsFor(cx.vbuf, inl, h, "", d.baseURL), parent, elem, ix))
	}
	st.finish(parent)
	if root {
		st.blockifyRoot()
	}
	buf = d.filterPseudoContainers(buf, c, st)
	cx.buf = buf
	d.containerKids(c, st)
	if *legend && c.DataAtom == atom.Legend && htmlElement(c) && !st.floats() && !st.outOfFlow() && st.Display != "none" && st.Display != "contents" {
		st.blockifyLegend()
		*legend = false
	}
	st.fx.lang = attrVal(c, langAttr)
	st.resolveFromFont()
	if c.DataAtom == atom.Html {
		st.rootSize = st.FontSize
		st.rootLH = st.lineHeightPx(st.normalLineHeight())
		st.setRootFont()
	}
	ns := &nodeStyle{st: st}
	hasPseudo, scrolls := false, st.ScrollMarkerGroup != ""
	for _, r := range buf {
		if r.pseudo != "" && !r.ua {
			hasPseudo = true
			scrolls = true
			break
		}
		hasPseudo = hasPseudo || r.pseudo != "" && !scrollPseudo(r.pseudo) && r.pseudo != "scroll-marker-group" && r.pseudo != "marker"
	}
	if scrolls {
		states := d.layoutStates
		d.layoutStates = false
		d.scrollPseudos(c, buf, st, elem, ns)
		ns.layoutStates = d.layoutStates
		d.layoutStates = states || ns.layoutStates
	}
	d.targetGroups(c, st, d.index.ctx.targetCurrent)
	if hasPseudo && st.isListItem() {
		if ds := declsFor(buf, nil, nil, "marker", d.baseURL); len(ds) > 0 {
			ps := d.animatedStyle(ds, st, elem, ix)
			ps.finish(st)
			ns.marker = ps
		}
	}
	if hasPseudo && (!isVoid(c) || st.AppearanceNone && isCheckable(c)) {
		for _, which := range []string{"before", "after", "first-letter", "first-line"} {
			ds := declsFor(buf, nil, nil, which, d.baseURL)
			if len(ds) == 0 {
				continue
			}
			if which == "first-letter" || which == "first-line" {
				ps := d.animatedStyle(ds, st, elem, ix)
				ps.finish(st)
				if which == "first-letter" {
					ns.firstLetter, ns.letterDecls = ps, ds
				} else {
					ns.firstLine = ps
				}
				continue
			}
			ps := d.animatedStyle(ds, st, elem, ix)
			if ps.Content == nil || len(ps.Content) == 0 && ps.Display == "inline" && ps.Width.Auto && ps.Height.Auto && ps.Clear == "none" && ps.BgColor.IsZero() && ps.BorderWidth == [4]float64{} {
				if ps.Content == nil {
					continue
				}
			}
			ps.finish(st)
			var ms *Style
			if ps.isListItem() {
				if ds := declsFor(buf, nil, nil, which+"::marker", d.baseURL); len(ds) > 0 {
					ms = d.animatedStyle(ds, ps, elem, ix)
					ms.finish(ps)
				}
			}
			if which == "before" {
				ns.before, ns.beforeMarker = ps, ms
			} else {
				ns.after, ns.afterMarker = ps, ms
			}
		}
	}
	if (c.DataAtom == atom.Input || c.DataAtom == atom.Textarea) && htmlElement(c) {
		if ds := declsFor(buf, nil, nil, "placeholder", d.baseURL); len(ds) > 0 {
			ps := d.animatedStyle(ds, st, elem, ix)
			ps.finish(st)
			ns.placeholder = ps
		}
		if ds := declsFor(buf, nil, nil, "file-selector-button", d.baseURL); len(ds) > 0 {
			ps := d.animatedStyle(ds, st, elem, ix)
			ps.finish(st)
			ns.fileButton = ps
		}
	}
	if c.DataAtom == atom.Select && htmlElement(c) {
		if ds := declsFor(buf, nil, nil, "picker-icon", d.baseURL); len(ds) > 0 {
			ps := d.animatedStyle(ds, st, elem, ix)
			ps.finish(st)
			ns.pickerIcon = ps
		}
	}
	if (c.DataAtom == atom.Input || c.DataAtom == atom.Meter || c.DataAtom == atom.Progress) && htmlElement(c) {
		for i, p := range sliderParts {
			if ds := declsFor(buf, nil, nil, p, d.baseURL); len(ds) > 0 {
				ps := d.animatedStyle(ds, st, elem, ix)
				ps.finish(st)
				ns.slider[i] = ps
			}
		}
	}
	if c.DataAtom == atom.Details && htmlElement(c) {
		ns.details = d.detailsContent(c, buf, st, elem)
	}
	if cx.line != nil && st.Display == "inline" {
		// Its style on the first line, which inherits from that of the
		// line: the font-relative lengths of its box follow that font.
		ls := computeStyle(declsFor(buf, inl, h, "", d.baseURL), cx.line, elem)
		ls.finish(cx.line)
		ls.fx.lang = st.fx.lang
		ls.resolveFromFont()
		ns.lineSt = ls
	}
	d.styles[c] = ns
	if share && ns.shares(elem) {
		if cx.shared == nil {
			cx.shared = map[shareKey]*nodeStyle{}
		}
		cx.shared[shareKey{parent, string(key)}] = ns
	}
	line := cx.line
	switch {
	case ns.firstLine != nil:
		cx.line = ns.firstLine
	case ns.lineSt != nil:
		cx.line = ns.lineSt
	default:
		cx.line = nil
	}
	cx.descend(c, st)
	cx.line = line
}

// descend computes the styles of the descendants of c, whose style is st.
func (cx *cascader) descend(c *html.Node, st *Style) {
	if st.Display != "none" && !cx.alone {
		cx.anc.push(c)
		cx.kids(c, st)
		cx.anc.pop()
	}
}

// isCheckable reports whether n is a checkbox or a radio button.
func isCheckable(n *html.Node) bool {
	if n.DataAtom != atom.Input || !htmlElement(n) {
		return false
	}
	t := asciiLower(strings.TrimSpace(attrVal(n, "type")))
	return t == "checkbox" || t == "radio"
}

func isVoid(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Img, atom.Input, atom.Br, atom.Col, atom.Embed, atom.Source, atom.Track, atom.Wbr, atom.Select, atom.Textarea, atom.Iframe:
		return true
	}
	return false
}

// resolveURL resolves ref against base. A bad reference resolves to "".
func resolveURL(base, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	// Tabs and newlines in a URL do not count.
	ref = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, ref)
	r, err := url.Parse(ref)
	if err != nil {
		// Spaces and other characters that browsers accept.
		r, err = url.Parse(strings.ReplaceAll(ref, " ", "%20"))
		if err != nil {
			return ""
		}
	}
	if r.IsAbs() || base == "" {
		return r.String()
	}
	b, err := url.Parse(base)
	if err != nil {
		return r.String()
	}
	return b.ResolveReference(r).String()
}

// detailsContent returns the styles of the ::details-content of details
// n with style st, the slot of its contents but the summary, with those
// of its ::before, ::after, ::first-letter and ::first-line.
func (d *Document) detailsContent(n *html.Node, buf []*compiledRule, st *Style, elem *elemCtx) *nodeStyle {
	pseudo := func(which string, parent *Style) (*Style, []matched) {
		ds := declsFor(buf, nil, nil, which, d.baseURL)
		if len(ds) == 0 {
			return nil, nil
		}
		ps := d.animatedStyle(ds, parent, elem, d.index)
		ps.finish(parent)
		return ps, ds
	}
	dc, _ := pseudo("details-content", st)
	if dc == nil {
		dc = st.inherit()
		dc.Display = "block"
		dc.finish(st)
	}
	ns := &nodeStyle{st: dc}
	ns.firstLetter, ns.letterDecls = pseudo("details-content::first-letter", dc)
	ns.firstLine, _ = pseudo("details-content::first-line", dc)
	for _, which := range []string{"before", "after"} {
		ps, _ := pseudo("details-content::"+which, dc)
		if ps == nil || ps.Content == nil {
			continue
		}
		if which == "before" {
			ns.before = ps
		} else {
			ns.after = ps
		}
	}
	return ns
}

// detailsSummary returns the summary of details n: its first summary
// child, or nil.
func detailsSummary(n *html.Node) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.DataAtom == atom.Summary && htmlElement(c) {
			return c
		}
	}
	return nil
}
