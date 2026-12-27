package script

import (
	"bytes"
	"context"
	"log/slog"
	"mime"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/textenc"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// This file has the documents of a page other than its own: those that
// scripts make, as with document.implementation.createDocument, and those
// of its frames. They are trees of their own; each node belongs to one
// document, its ownerDocument.

// documents are the other documents of a page.
type documents struct {
	info  map[*html.Node]*subdoc    // by their root
	owner map[*html.Node]*html.Node // the document of nodes that are not of the page's
	// realm has the documents of a realm other than the page's, see the
	// realms of the prelude, and born the document that a node not wrapped
	// yet was made in, when it was adopted into one of another realm since.
	realm map[*html.Node]bool
	born  map[*html.Node]*html.Node
	// frames are the iframe and object elements that have a document or
	// load one.
	frames  map[*html.Node]*frame
	loading int  // frames that the load event of the page waits for
	waiting bool // the load event waits for them
	fired   bool // the load event of the page was fired
}

// subdoc is a document other than the page's.
type subdoc struct {
	root  *html.Node
	url   string
	ctype string     // its content type, as document.contentType
	frame *html.Node // the iframe or object element it is shown in, or nil
	eng   *engine.Document
	dirty bool // changed since eng styled it
	shown bool // changed since the page showed it
	plain bool // a Document rather than an XMLDocument, as DOMParser makes
	// The parser that document.open made.
	parser *docParser
	// served is the type that a document shown as a page, such as an
	// image or text, was served as, which document.contentType gives.
	served string
}

// frame is the document of an iframe or object element.
type frame struct {
	doc      *html.Node
	gen      int            // of the load, so that only the last one counts
	nav      string         // the URL that a script navigated it to, see navigateFrame
	post     *fetch.Request // the form that it was navigated to post, if any
	blocking bool           // the load event of the page waits for it
}

// formTarget returns the iframe of the page that a form submits to,
// by the name in its target, or nil.
func (p *Page) formTarget(form, submitter *html.Node) *html.Node {
	target := attrVal(form, "target")
	if submitter != nil {
		if t, ok := attrValOK(submitter, "formtarget"); ok {
			target = t
		}
	}
	if target == "" || p.docOf(form) != p.doc.Root {
		return nil
	}
	var found *html.Node
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if found != nil {
			return
		}
		if n.Type == html.ElementNode && n.DataAtom == atom.Iframe && n.Namespace == "" && attrVal(n, "name") == target {
			found = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(p.doc.Root)
	return found
}

// navigateFrame loads u in an iframe of the page.
func (p *Page) navigateFrame(el *html.Node, u string) {
	p.initDocs()
	f := p.docs.frames[el]
	if f == nil {
		f = &frame{}
		p.docs.frames[el] = f
	}
	f.nav, f.post = u, nil
	p.loadFrame(el)
}

// postFrame loads the response to a form that frame element el posts.
func (p *Page) postFrame(el *html.Node, req fetch.Request) {
	p.navigateFrame(el, req.URL)
	f := p.docs.frames[el]
	f.post = &req
	p.loadFrame(el)
}

// maxFrame is the largest document that a frame loads.
const maxFrame = 16 << 20

func (p *Page) initDocs() {
	if p.docs.info == nil {
		p.docs.info = map[*html.Node]*subdoc{}
		p.docs.owner = map[*html.Node]*html.Node{}
		p.docs.frames = map[*html.Node]*frame{}
	}
}

// isDocument reports whether n is the root of a document, not a fragment.
func (p *Page) isDocument(n *html.Node) bool {
	if n == p.doc.Root {
		return true
	}
	_, ok := p.docs.info[n]
	return n.Type == html.DocumentNode && ok
}

// docOf returns the document that n belongs to; a document belongs to
// itself.
func (p *Page) docOf(n *html.Node) *html.Node {
	if p.isDocument(n) {
		return n
	}
	if d := p.docs.owner[n]; d != nil {
		return d
	}
	return p.doc.Root
}

// mainType is the content type of the page's document: XHTML when it was
// parsed as XML.
func (p *Page) mainType() string {
	if p.doc.XML() {
		return "application/xhtml+xml"
	}
	return "text/html"
}

// setOwner makes n and what is below it belong to doc.
func (p *Page) setOwner(n, doc *html.Node) {
	p.initDocs()
	if p.ceOn {
		defer p.ceAdopted(n, p.docOf(n), doc)
	}
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		if old := p.docs.owner[x]; old != nil && old != doc && (p.docs.realm[old] || p.docs.realm[doc]) && p.wrappers[x] == nil {
			// Its realm is that of the document it was made in, see
			// __make.
			if _, ok := p.docs.born[x]; !ok {
				if p.docs.born == nil {
					p.docs.born = map[*html.Node]*html.Node{}
				}
				p.docs.born[x] = old
			}
		}
		if doc == p.doc.Root {
			delete(p.docs.owner, x)
		} else {
			p.docs.owner[x] = doc
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if t := p.contents[x]; t != nil {
			walk(t)
		}
		if r := p.shadow.roots[x]; r != nil {
			walk(r)
		}
	}
	walk(n)
}

// adoptKids makes nodes that were put in a tree belong to its document.
func (p *Page) adoptKids(kids []*html.Node) {
	for _, k := range kids {
		if k.Parent == nil {
			continue
		}
		if d := p.docOf(k.Parent); p.docOf(k) != d {
			p.setOwner(k, d)
		}
	}
}

// subdocOf returns the other document that n is in, or nil.
func (p *Page) subdocOf(n *html.Node) *subdoc {
	if p.docs.info == nil {
		return nil
	}
	return p.docs.info[rootOf(n)]
}

// newSubdoc registers a document of root.
func (p *Page) newSubdoc(root *html.Node, u, ctype string) *subdoc {
	p.initDocs()
	d := &subdoc{root: root, url: u, ctype: ctype, dirty: true}
	p.docs.info[root] = d
	p.setOwner(root, root)
	return d
}

// xml reports whether names in the document keep their case.
func (d *subdoc) xml() bool { return d.ctype != "text/html" }

// xmlDoc reports whether n is in an XML document rather than an HTML one.
func (p *Page) xmlDoc(n *html.Node) bool {
	if d := p.docs.info[p.docOf(n)]; d != nil {
		return d.xml()
	}
	return p.doc.IsXML()
}

// scripting reports whether scripting is enabled in the document of n:
// in the page and the documents of frames.
func (p *Page) scripting(n *html.Node) bool {
	if d := p.docs.info[p.docOf(n)]; d != nil {
		return d.frame != nil
	}
	return true
}

// installDocuments adds the functions of documents to __n.
func (p *Page) installDocuments(n *goja.Object) {
	vm := p.vm
	p.initDocs()
	str := func(c goja.FunctionCall, i int) string {
		a := c.Argument(i)
		if goja.IsUndefined(a) || goja.IsNull(a) {
			return ""
		}
		return a.String()
	}
	must := func(c goja.FunctionCall, i int) *html.Node {
		x := node(c.Argument(i))
		if x == nil {
			panic(vm.NewTypeError("not a node"))
		}
		return x
	}
	set := func(name string, f func(c goja.FunctionCall) goja.Value) { n.Set(name, f) }
	p.installCSSOM(n)
	p.installGeometry(n)

	// A new empty document of a content type.
	set("newDocument", func(c goja.FunctionCall) goja.Value {
		root := &html.Node{Type: html.DocumentNode}
		p.newSubdoc(root, "about:blank", str(c, 0))
		return p.wrap(root)
	})
	// A new HTML document, as createHTMLDocument makes it.
	set("newHTMLDocument", func(c goja.FunctionCall) goja.Value {
		root, err := engine.ParseHTML(strings.NewReader("<!DOCTYPE html><html><head></head><body></body></html>"), true)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if !goja.IsUndefined(c.Argument(0)) {
			// A title element with a text node of the title, also when it
			// is empty.
			title := &html.Node{Type: html.ElementNode, Data: "title", DataAtom: atom.Title}
			title.AppendChild(&html.Node{Type: html.TextNode, Data: c.Argument(0).String()})
			root.LastChild.FirstChild.AppendChild(title)
		}
		p.newSubdoc(root, "about:blank", "text/html")
		return p.wrap(root)
	})
	set("doctype", func(c goja.FunctionCall) goja.Value {
		d := &html.Node{Type: html.DoctypeNode, Data: str(c, 0)}
		d.Attr = []html.Attribute{{Key: "public", Val: str(c, 1)}, {Key: "system", Val: str(c, 2)}}
		return p.wrap(d)
	})
	set("doctypeId", func(c goja.FunctionCall) goja.Value {
		for _, a := range must(c, 0).Attr {
			if a.Key == str(c, 1) {
				return vm.ToValue(a.Val)
			}
		}
		return vm.ToValue("")
	})
	// The frames of a document whose windows are its window[i], in tree
	// order: iframe and frame elements, and objects that show a document.
	set("frameEls", func(c goja.FunctionCall) goja.Value {
		var out []any
		var walk func(x *html.Node)
		walk = func(x *html.Node) {
			for k := x.FirstChild; k != nil; k = k.NextSibling {
				if k.Type != html.ElementNode || k.DataAtom == atom.Template && k.Namespace == "" {
					continue
				}
				if k.Namespace == "" {
					switch k.DataAtom {
					case atom.Iframe, atom.Frame:
						out = append(out, p.wrap(k))
					case atom.Object:
						if f := p.docs.frames[k]; f != nil && f.doc != nil {
							out = append(out, p.wrap(k))
						}
					}
				}
				walk(k)
			}
		}
		walk(must(c, 0))
		return vm.NewArray(out...)
	})
	// A document is of a realm other than the page's.
	set("realmDoc", func(c goja.FunctionCall) goja.Value {
		if p.docs.realm == nil {
			p.docs.realm = map[*html.Node]bool{}
		}
		p.docs.realm[must(c, 0)] = true
		return goja.Undefined()
	})
	// The document that a node is made in: its own, unless it was adopted
	// before it was wrapped.
	set("bornIn", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		if d := p.docs.born[x]; d != nil {
			return p.wrap(d)
		}
		if p.isDocument(x) {
			return goja.Null()
		}
		return p.wrap(p.docOf(x))
	})
	// Whether the document of a node is fully active: the page's, or that
	// of a frame of a fully active document. It is null for a document
	// that no frame shows.
	set("docActive", func(c goja.FunctionCall) goja.Value {
		d := p.docOf(must(c, 0))
		if d == p.doc.Root {
			return vm.ToValue(true)
		}
		if info := p.docs.info[d]; info == nil || info.frame == nil {
			return goja.Null()
		}
		return vm.ToValue(p.inFrameDoc(d))
	})
	set("owner", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		if p.isDocument(x) {
			return goja.Null()
		}
		return p.wrap(p.docOf(x))
	})
	set("adopt", func(c goja.FunctionCall) goja.Value {
		x, d := must(c, 0), must(c, 1)
		if x.Parent != nil && p.docOf(x) != d {
			p.changedNode(x.Parent)
			p.removeChild(x)
		}
		p.setOwner(x, d)
		return p.wrap(x)
	})
	// Whether the document of a node is an HTML document.
	set("docHTML", func(c goja.FunctionCall) goja.Value {
		if d := p.docs.info[p.docOf(must(c, 0))]; d != nil {
			return vm.ToValue(!d.xml())
		}
		return vm.ToValue(!p.doc.XML())
	})
	// The content type of the document of a node.
	set("docType", func(c goja.FunctionCall) goja.Value {
		if d := p.docs.info[p.docOf(must(c, 0))]; d != nil {
			if d.served != "" {
				return vm.ToValue(d.served)
			}
			return vm.ToValue(d.ctype)
		}
		return vm.ToValue(p.mainType())
	})
	set("docInfo", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		if x == p.doc.Root {
			return object(vm, map[string]any{"url": p.doc.URL, "type": p.mainType(), "main": true, "frame": goja.Null()})
		}
		d := p.docs.info[x]
		if d == nil {
			return goja.Null()
		}
		var fr goja.Value = goja.Null()
		if d.frame != nil && p.docs.frames[d.frame] != nil && p.docs.frames[d.frame].doc == x {
			fr = p.wrap(d.frame)
		}
		return object(vm, map[string]any{"url": d.url, "type": d.ctype, "main": false, "frame": fr, "plain": d.plain})
	})
	set("navigateFrame", func(c goja.FunctionCall) goja.Value {
		// Navigates the frame of an iframe element to an absolute URL,
		// as open in the frame does.
		el := must(c, 0)
		if f := p.docs.frames[el]; f != nil && p.connected(el) {
			f.nav = str(c, 1)
			p.loadFrame(el)
		}
		return goja.Undefined()
	})
	set("frameDoc", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		f := p.docs.frames[x]
		if f == nil || f.doc == nil || !p.connected(x) {
			return goja.Null()
		}
		return p.wrap(f.doc)
	})
	// The computed style of an element of another document, as an
	// object of property names and values, or null.
	set("frameComputed", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		d := p.subdocOf(x)
		if d == nil || x.Type != html.ElementNode {
			return goja.Null()
		}
		vals := p.computed(d, x)
		if vals == nil {
			return goja.Null()
		}
		out := map[string]any{}
		for k, v := range vals {
			out[k] = v
		}
		return object(vm, out)
	})
	set("parseString", func(c goja.FunctionCall) goja.Value {
		// DOMParser: a document of the page's URL, whose scripts never run.
		s, ctype := strings.ToValidUTF8(str(c, 0), "\uFFFD"), str(c, 1)
		u := p.doc.URL
		if v := str(c, 2); v != "" {
			u = v
		}
		var root *html.Node
		if ctype == "text/html" {
			root = browser.NewDocument(u, "text/html; charset=utf-8", []byte(s)).Root
		} else {
			root = parseXMLDocument(s)
		}
		d := p.newSubdoc(root, u, ctype)
		d.plain = true
		p.markStarted([]*html.Node{root}, true)
		return p.wrap(root)
	})
	set("parseDocument", func(c goja.FunctionCall) goja.Value {
		// The string of a DOMParser is text, whatever a <meta> says.
		root, ctype, _ := p.parseDocument([]byte(str(c, 0)), str(c, 1)+"; charset=utf-8", "about:blank")
		p.newSubdoc(root, p.doc.URL, ctype)
		return p.wrap(root)
	})
}

// connected reports whether n is in the page or another document.
func (p *Page) connected(n *html.Node) bool {
	return p.isDocument(p.shadowIncludingRoot(n))
}

// inFrameDoc reports whether n is in the document of a frame that is in
// the page, or in that of a frame of such a document: there frames load.
func (p *Page) inFrameDoc(n *html.Node) bool {
	for i := 0; i < 64; i++ {
		root := n
		for root.Parent != nil {
			root = root.Parent
		}
		if root == p.doc.Root {
			return i > 0
		}
		d := p.docs.info[root]
		if d == nil || d.frame == nil {
			return false
		}
		if f := p.docs.frames[d.frame]; f == nil || f.doc != root {
			return false
		}
		n = d.frame
	}
	return false
}

// frameSize returns the size of the viewport of a document, that of the
// frame it is in, in CSS pixels.
func (p *Page) frameSize(d *subdoc) (w, h float64) {
	if d.frame == nil || !p.inDocument(d.frame) {
		return 0, 0
	}
	if p.dirty {
		p.flush()
	}
	_, _, w, h, ok := p.host.Rect(d.frame)
	if !ok {
		return 0, 0
	}
	return w, h
}

// subdocChanged notes that the tree of another document changed, which
// the page shows again when it is that of a frame.
func (p *Page) subdocChanged(n *html.Node) {
	if d := p.subdocOf(n); d != nil {
		d.dirty = true
		if d.frame != nil && d.eng != nil {
			d.shown = true
			p.framesDirty = true
		}
	}
}

func bodyOf(root *html.Node) *html.Node {
	for h := root.FirstChild; h != nil; h = h.NextSibling {
		if h.Type == html.ElementNode && h.DataAtom == atom.Html {
			for b := h.FirstChild; b != nil; b = b.NextSibling {
				if b.Type == html.ElementNode && (b.DataAtom == atom.Body || b.DataAtom == atom.Frameset) {
					return b
				}
			}
		}
	}
	return nil
}

// xmlDeclRe finds the encoding in an XML declaration.
var xmlDeclRe = regexp.MustCompile(`^<\?xml[^>]*encoding=["']([-_.a-zA-Z0-9]+)["']`)

// xmlType reports whether a content type is parsed as XML.
func xmlType(ct string) bool {
	return ct == "text/xml" || ct == "application/xml" || strings.HasSuffix(ct, "+xml")
}

// parseDocument parses data served as header into the tree of a
// document, and returns it with its content type and the document of the
// engine that shows it. XML that is not well-formed gives a document with
// a parsererror element.
func (p *Page) parseDocument(data []byte, header, u string) (*html.Node, string, *engine.Document) {
	ct, params := header, ""
	if i := strings.IndexByte(header, ';'); i >= 0 {
		ct, params = header[:i], header[i:]
	}
	ct = strings.ToLower(strings.TrimSpace(ct))
	if xmlType(ct) {
		cs, ok := fetch.DeclaredCharset(data, header)
		if m := xmlDeclRe.FindSubmatch(data[:min(len(data), 1024)]); !ok && m != nil {
			cs, ok = textenc.Lookup(string(m[1]))
		}
		if !ok {
			cs = "UTF-8" // XML is UTF-8 unless it says otherwise
		}
		if cs != "UTF-8" && !strings.Contains(strings.ToLower(params), "utf-8") {
			data = []byte(fetch.DecodeText(data, ct+"; charset="+cs))
		}
		root := parseXMLDocument(string(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
		d := engine.NewDocument(root, u, true)
		d.Charset = cs
		return root, ct, d
	}
	d := browser.NewDocument(u, header, data)
	if d == nil {
		root, _ := engine.ParseHTML(strings.NewReader(""), true)
		return root, "text/html", engine.NewDocument(root, u, false)
	}
	return d.Root, "text/html", d // text and images too, shown in a page
}

// parseXMLDocument parses an XML document into the tree that scripts see,
// with the prefixes of names. XML that is not well-formed gives a document
// with a parsererror element, as Firefox makes it.
func parseXMLDocument(s string) *html.Node {
	root, err := engine.ParseXMLTree(s, engine.XMLOptions{Prefixes: true})
	if err == nil {
		return root
	}
	root = &html.Node{Type: html.DocumentNode}
	e := &html.Node{Type: html.ElementNode, Data: "parsererror", Namespace: "http://www.mozilla.org/newlayout/xml/parsererror.xml"}
	e.AppendChild(&html.Node{Type: html.TextNode, Data: "XML Parsing Error: " + err.Error()})
	root.AppendChild(e)
	return root
}

// baseURLOf returns the base URL of the document of n: that of its first
// base element with an href, else its URL.
func (p *Page) baseURLOf(n *html.Node) string {
	doc := p.docOf(n)
	d := p.docs.info[doc]
	if d == nil {
		return p.doc.BaseURL()
	}
	u := d.url
	if u == "about:blank" || u == "about:srcdoc" || u == "" {
		u = p.doc.BaseURL()
	}
	var href string
	found := false
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		for k := x.FirstChild; k != nil && !found; k = k.NextSibling {
			if k.Type == html.ElementNode && k.DataAtom == atom.Base && k.Namespace == "" {
				if v, ok := attrValOK(k, "href"); ok {
					href, found = v, true
					return
				}
			}
			walk(k)
		}
	}
	walk(doc)
	if found {
		if b, err := url.Parse(u); err == nil {
			if r, err := b.Parse(strings.TrimSpace(href)); err == nil {
				return r.String()
			}
		}
	}
	return u
}

// frameURL returns the URL that an iframe or object element shows, "" for
// none, and whether it is an element that has a document.
func (p *Page) frameURL(n *html.Node) (string, bool) {
	if n.Type != html.ElementNode || n.Namespace != "" {
		return "", false
	}
	switch n.DataAtom {
	case atom.Iframe, atom.Frame:
		return attrVal(n, "src"), true
	case atom.Object:
		return attrVal(n, "data"), true
	}
	return "", false
}

// startFrames loads the documents of the frames at and below n.
func (p *Page) startFrames(n *html.Node) {
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		if _, ok := p.frameURL(x); ok {
			p.loadFrame(x)
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
}

// loadFrame loads the document of an iframe or object element: at once an
// empty one for an iframe, then the one of its URL. It fires load at the
// element when it is there. The first time, the document that the page
// loaded with it is taken, which the page shows; the documents of frames
// that scripts load are shown in their place.
func (p *Page) loadFrame(el *html.Node) {
	src, ok := p.frameURL(el)
	if !ok || p.closed {
		return
	}
	p.initDocs()
	f := p.docs.frames[el]
	first := f == nil
	if f == nil {
		f = &frame{}
		p.docs.frames[el] = f
	}
	f.gen++
	gen := f.gen
	if f.blocking {
		f.blocking = false
		p.frameDone()
	}
	isObject := el.DataAtom == atom.Object
	if isObject && strings.TrimSpace(src) == "" {
		f.doc = nil
		return
	}
	srcdoc, hasSrcdoc := "", false
	if !isObject && f.nav == "" {
		srcdoc, hasSrcdoc = attrValOK(el, "srcdoc")
	}
	u := f.nav
	if !hasSrcdoc && u == "" {
		if s := strings.TrimSpace(src); s != "" && s != "about:blank" {
			u = p.resolveIn(el, s)
		}
	}
	var shown *engine.Document // what the page shows already
	if first {
		shown = p.doc.FrameDocument(el)
		if shown != nil && (hasSrcdoc || u == "") != (shown.URL == "about:srcdoc" || shown.URL == "about:blank") {
			shown = nil
		}
		if shown != nil && xmlType(shown.ContentType) {
			shown = nil // shown as text: the script sees the XML
		}
	}
	if !isObject && (f.doc == nil || u == "" || hasSrcdoc) {
		if shown != nil && u == "" {
			d := p.newSubdoc(shown.Root, shown.URL, "text/html")
			d.frame, d.eng, f.doc = el, shown, shown.Root
		} else {
			root, _ := engine.ParseHTML(strings.NewReader(srcdoc), true)
			d := p.newSubdoc(root, "about:blank", "text/html")
			d.frame, f.doc = el, root
			if u == "" || !first {
				// Shown until its document is there.
				u, base := "about:blank", ""
				if hasSrcdoc {
					u, base = "about:srcdoc", p.baseIn(el)
				}
				d.eng = engine.NewDocumentAt(root, u, base)
				d.eng.SetScripting()
				p.showFrame(el, d.eng)
			}
		}
	}
	if u == "" {
		if !isObject {
			// about:blank and srcdoc load at once, but load fires later; a
			// srcdoc document delays the load event of the page.
			delay := hasSrcdoc && !p.docs.fired
			if delay {
				p.docs.loading++
			}
			p.post(func() {
				if f.gen == gen {
					if hasSrcdoc {
						p.runFrameScripts(f.doc, func() {
							p.Dispatch(el, "load", nil)
							if delay {
								p.frameDone()
							}
						})
						return
					}
					p.Dispatch(el, "load", nil)
				}
				if delay {
					p.frameDone()
				}
			})
		}
		return
	}
	if !sameOrigin(u, p.doc.URL) {
		// Its document is not the page's to see: only load fires.
		f.doc = nil
		if !first && !isObject {
			p.showFrame(el, nil) // the page loads it
		}
		p.post(func() {
			if f.gen == gen {
				p.Dispatch(el, "load", nil)
			}
		})
		return
	}
	if !p.docs.fired {
		f.blocking = true
		p.docs.loading++
	}
	// got takes the document of the frame, or nil when it did not load.
	got := func(eng *engine.Document, status int, ctype string) {
		if f.gen != gen {
			return
		}
		done := func() {
			if f.blocking {
				f.blocking = false
				p.frameDone()
			}
		}
		if eng == nil {
			defer done()
			if isObject {
				p.Dispatch(el, "error", nil)
				return
			}
			p.Dispatch(el, "load", nil)
			return
		}
		if isObject && status >= 400 {
			defer done()
			f.doc = nil
			p.Dispatch(el, "error", nil)
			return
		}
		if isObject && fetch.IsImageType(ctype) && !xmlType(ctype) {
			defer done()
			f.doc = nil // an image, which has no document
			p.Dispatch(el, "load", nil)
			return
		}
		p.adoptFrame(el, f, eng, ctype, func() {
			defer done()
			if f.gen == gen {
				p.Dispatch(el, "load", nil)
			}
		})
	}
	if shown != nil {
		ctype := "text/html"
		if shown.XML() {
			ctype = "application/xhtml+xml"
		}
		p.post(func() { got(shown, 200, ctype) })
		return
	}
	p.pending++
	referrer := p.doc.URL
	post := f.post
	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			select {
			case <-p.done:
				cancel()
			case <-ctx.Done():
			}
		}()
		accept := "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"
		var resp *fetch.Response
		var data []byte
		var err error
		if post != nil {
			req := *post
			req.Referer, req.Accept = referrer, accept
			if resp, err = p.client.Open(ctx, req); err == nil {
				data, err = fetch.ReadAll(resp, maxFrame)
			}
		} else {
			resp, data, err = p.client.Get(ctx, u, referrer, accept, maxFrame)
		}
		p.post(func() {
			p.pending--
			if resp == nil {
				slog.Info("frame", "url", u, "err", err)
				got(nil, 0, "")
				return
			}
			header := resp.Header.Get("Content-Type")
			mt, _, _ := mime.ParseMediaType(header)
			if _, ok := fetch.DeclaredCharset(data, header); !ok && (mt == "" || strings.EqualFold(mt, "text/html")) && origin(resp.URL) == origin(p.doc.URL) {
				// A document of the same origin that does not say its
				// encoding has that of the page.
				if header == "" {
					header = "text/html"
				}
				header += "; charset=" + p.encoding()
			}
			_, ctype, eng := p.parseDocument(data, header, resp.URL)
			if isObject && (resp.Status >= 400 || fetch.IsImageType(resp.ContentType)) {
				ctype = resp.ContentType
			}
			got(eng, resp.Status, ctype)
		})
	}()
}

// adoptFrame makes eng the document of frame element el, runs its scripts
// and then calls then.
func (p *Page) adoptFrame(el *html.Node, f *frame, eng *engine.Document, ctype string, then func()) {
	root := eng.Root
	d := p.newSubdoc(root, eng.URL, ctype)
	if ctype == "text/html" && eng.ContentType != "" {
		d.served = eng.ContentType
	}
	d.frame, d.eng, f.doc = el, eng, root
	if el.DataAtom != atom.Object && p.doc.FrameDocument(el) != eng {
		p.showFrame(el, eng)
	}
	p.startFrames(root)
	if sameOrigin(eng.URL, p.doc.URL) {
		eng.SetScripting()
		p.runFrameScripts(root, then)
		return
	}
	then()
}

// FrameLoaded tells that frame element el shows doc now, as after a link
// in it was followed: its scripts run, and the element hears load.
func (p *Page) FrameLoaded(el *html.Node, doc *engine.Document) {
	if p.closed || doc == nil {
		return
	}
	p.initDocs()
	f := p.docs.frames[el]
	if f == nil {
		f = &frame{}
		p.docs.frames[el] = f
	}
	f.gen++
	if f.blocking {
		f.blocking = false
		p.frameDone()
	}
	if !sameOrigin(doc.URL, p.doc.URL) {
		f.doc = nil
		p.Dispatch(el, "load", nil)
		return
	}
	p.adoptFrame(el, f, doc, "text/html", func() { p.Dispatch(el, "load", nil) })
}

// showFrame makes the page show doc in frame element el, or the document
// of its src for nil.
func (p *Page) showFrame(el *html.Node, doc *engine.Document) {
	p.doc.SetFrameDoc(el, doc)
	p.framesDirty = true
	if p.depth == 0 {
		p.flush()
	}
}

// baseIn returns the base URL of the document of n.
func (p *Page) baseIn(n *html.Node) string {
	if d := p.subdocOf(n); d != nil && d.eng != nil {
		return d.eng.BaseURL()
	}
	return p.doc.BaseURL()
}

// resolveIn resolves a URL in the document of n.
func (p *Page) resolveIn(n *html.Node, ref string) string {
	if d := p.subdocOf(n); d != nil && d.eng != nil {
		return d.eng.Resolve(ref)
	}
	return p.doc.Resolve(ref)
}

// frameDone notes that a frame that the load event waits for loaded.
func (p *Page) frameDone() {
	p.docs.loading--
	if p.docs.loading == 0 && p.docs.waiting {
		p.fireLoad()
	}
}

// fireLoad fires the load event of the page, once its frames loaded.
func (p *Page) fireLoad() {
	if p.docs.loading > 0 {
		p.docs.waiting = true
		return
	}
	p.docs.waiting = false
	p.docs.fired = true
	p.styleLoads(p.doc.Root)
	p.setReadyState("complete")
	p.fire("load", true)
}

// runFrameScripts runs the scripts of the document of a frame in turn,
// with its window as their global object, loading the external ones at
// the same time. Then the document hears DOMContentLoaded and the window
// load, and then is called.
func (p *Page) runFrameScripts(root *html.Node, then func()) {
	if d := p.docs.info[root]; d != nil && d.eng != nil && d.eng.Root == root && reparsable(d.eng) {
		p.parseFrame(d, then)
		return
	}
	var jobs []*scriptJob
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if isScript(c) {
				if j := p.job(c, false); j != nil {
					if src := scriptSrc(c); src != "" {
						j.src = p.resolveIn(c, src)
					}
					jobs = append(jobs, j)
				}
				continue
			}
			walk(c)
		}
	}
	walk(root)
	d := p.docs.info[root]
	next, finished := 0, false
	var advance func()
	advance = func() {
		for next < len(jobs) && jobs[next].ready {
			j := jobs[next]
			next++
			if p.closed {
				return
			}
			if !j.ok {
				p.Dispatch(j.n, "error", nil)
				continue
			}
			name := j.src
			if name == "" {
				name = d.url
			}
			p.runInFrame(root, "script in frame "+name, j.code)
			if j.src != "" {
				p.Dispatch(j.n, "load", nil)
			}
		}
		if next < len(jobs) || finished {
			return
		}
		finished = true
		p.frameParsed(root, then)
	}
	for _, j := range jobs {
		if !j.ready {
			p.load(j, advance)
		}
	}
	advance()
}

// hasLoadHandler reports whether the body of a document has an onload
// attribute, a handler of its window.
func hasLoadHandler(root *html.Node) bool {
	b := bodyOf(root)
	if b == nil {
		return false
	}
	_, ok := attrValOK(b, "onload")
	return ok
}

// frameParsed fires DOMContentLoaded and load at the document of a frame
// and its window once its scripts ran, then calls then.
func (p *Page) frameParsed(root *html.Node, then func()) {
	if p.wrappers[root] == nil && !hasLoadHandler(root) {
		// No script can hear of it: its window is not made, see the
		// realms of the prelude.
		then()
		return
	}
	p.Dispatch(root, "DOMContentLoaded", map[string]any{"bubbles": true})
	p.run("load event", func() error {
		w := p.vm.Get("__frameWindow")
		fn, ok := goja.AssertFunction(w)
		if !ok {
			return nil
		}
		win, err := fn(goja.Undefined(), p.wrap(root))
		if err != nil || win == nil || goja.IsNull(win) {
			return err
		}
		_, err = p.dispatch(goja.Undefined(), win, p.vm.ToValue("load"), goja.Undefined())
		return err
	})
	then()
}

// runInFrame runs the code of a script of the document root of a frame.
func (p *Page) runInFrame(root *html.Node, what, code string) {
	run, ok := goja.AssertFunction(p.vm.Get("__frameRun"))
	if !ok {
		return
	}
	if _, err := parser.ParseFile(nil, "", code, 0); err != nil {
		if lowered, err := lowerScript(code, p.baseIn(root)); err == nil {
			code = lowered
		}
	}
	names := declaredNames(code)
	p.run(what, func() error {
		_, err := run(goja.Undefined(), p.wrap(root), p.vm.ToValue(code), p.vm.ToValue(names))
		return err
	})
}

// declaredNames returns the names that a script declares at its top
// level, which become properties of its window.
func declaredNames(code string) []string {
	prog, err := parser.ParseFile(nil, "", code, 0)
	if err != nil {
		return []string{}
	}
	seen := map[string]bool{"arguments": true, "eval": true}
	out := []string{}
	add := func(id *ast.Identifier) {
		if id != nil && !seen[string(id.Name)] {
			seen[string(id.Name)] = true
			out = append(out, string(id.Name))
		}
	}
	bindings := func(list []*ast.Binding) {
		for _, b := range list {
			if id, ok := b.Target.(*ast.Identifier); ok {
				add(id)
			}
		}
	}
	for _, d := range prog.DeclarationList {
		bindings(d.List)
	}
	for _, s := range prog.Body {
		switch s := s.(type) {
		case *ast.FunctionDeclaration:
			add(s.Function.Name)
		case *ast.ClassDeclaration:
			add(s.Class.Name)
		case *ast.LexicalDeclaration:
			bindings(s.List)
		}
	}
	return out
}

// sameOrigin reports whether two URLs have the same scheme, host and port.
func sameOrigin(a, b string) bool {
	ua, err1 := url.Parse(a)
	ub, err2 := url.Parse(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return ua.Scheme == ub.Scheme && strings.EqualFold(ua.Host, ub.Host)
}

func attrValOK(n *html.Node, k string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == k && a.Namespace == "" {
			return a.Val, true
		}
	}
	return "", false
}

// formDoc returns the document of the engine that holds the state of the
// form controls of n's document.
func (p *Page) formDoc(n *html.Node) *engine.Document {
	d := p.docs.info[p.docOf(n)]
	if d == nil {
		return p.doc
	}
	if d.eng == nil {
		d.eng = engine.NewDocument(d.root, d.url, d.xml())
	}
	return d.eng
}

// computed returns the computed values of element x of another document.
func (p *Page) computed(d *subdoc, x *html.Node) map[string]string {
	vw, vh := p.frameSize(d)
	eng := p.formDoc(x)
	if d.dirty {
		eng.Changed(true)
		d.dirty = false
	}
	return eng.ComputedValues(x, vw, vh)
}

// subRect is getBoundingClientRect of an element of another document,
// which the page does not lay out: an element with a width and height
// in pixels is that big.
func (p *Page) subRect(d *subdoc, x *html.Node) (engine.Rect, bool) {
	if x.Type != html.ElementNode {
		return engine.Rect{}, false
	}
	vals := p.computed(d, x)
	if vals == nil || vals["display"] == "none" {
		return engine.Rect{}, false
	}
	size := func(k string) float64 {
		v, err := strconv.ParseFloat(strings.TrimSuffix(vals[k], "px"), 64)
		if err != nil {
			return 0
		}
		return v
	}
	return engine.Rect{W: size("width"), H: size("height")}, true
}

// selectorEnv is what the selectors of a script see of the document of n:
// whether it is XML, and the element that the fragment of its URL names.
func (p *Page) selectorEnv(n *html.Node) engine.SelectorEnv {
	d := p.docOf(n)
	u, ctype := p.doc.URL, p.mainType()
	if info := p.docs.info[d]; info != nil {
		u, ctype = info.url, info.ctype
	}
	env := engine.SelectorEnv{XML: ctype != "text/html", FormState: p.formState}
	if i := strings.IndexByte(u, '#'); i >= 0 && i < len(u)-1 && p.connected(n) {
		id := u[i+1:]
		if s, err := url.PathUnescape(id); err == nil {
			id = s
		}
		env.Target = elementByID(d, id)
	}
	return env
}

// elementByID returns the first element in tree order below root whose id
// is id, or nil.
func elementByID(root *html.Node, id string) *html.Node {
	for k := root.FirstChild; k != nil; k = k.NextSibling {
		if k.Type != html.ElementNode {
			continue
		}
		for _, a := range k.Attr {
			if a.Key == "id" && a.Namespace == "" && a.Val == id {
				return k
			}
		}
		if e := elementByID(k, id); e != nil {
			return e
		}
	}
	return nil
}
