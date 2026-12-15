package script

import (
	"bytes"
	"context"
	"log/slog"
	"net/url"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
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
	// What document.write wrote since document.open, to parse on close.
	open    bool
	written strings.Builder
}

// frame is the document of an iframe or object element.
type frame struct {
	doc      *html.Node
	gen      int  // of the load, so that only the last one counts
	blocking bool // the load event of the page waits for it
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

// setOwner makes n and what is below it belong to doc.
func (p *Page) setOwner(n, doc *html.Node) {
	p.initDocs()
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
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

// rootOf returns the top of the tree that n is in.
func rootOf(n *html.Node) *html.Node {
	for n.Parent != nil {
		n = n.Parent
	}
	return n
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

	// A new empty document of a content type.
	set("newDocument", func(c goja.FunctionCall) goja.Value {
		root := &html.Node{Type: html.DocumentNode}
		p.newSubdoc(root, "about:blank", str(c, 0))
		return p.wrap(root)
	})
	// A new HTML document, as createHTMLDocument makes it.
	set("newHTMLDocument", func(c goja.FunctionCall) goja.Value {
		markup := "<!DOCTYPE html><html><head>"
		if !goja.IsUndefined(c.Argument(0)) {
			markup += "<title>" + html.EscapeString(c.Argument(0).String()) + "</title>"
		}
		root, err := html.Parse(strings.NewReader(markup + "</head><body></body></html>"))
		if err != nil {
			panic(vm.NewGoError(err))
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
			x.Parent.RemoveChild(x)
		}
		p.setOwner(x, d)
		return p.wrap(x)
	})
	set("docInfo", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		if x == p.doc.Root {
			return object(vm, map[string]any{"url": p.doc.URL, "type": "text/html", "main": true, "frame": goja.Null()})
		}
		d := p.docs.info[x]
		if d == nil {
			return goja.Null()
		}
		var fr goja.Value = goja.Null()
		if d.frame != nil && p.docs.frames[d.frame] != nil && p.docs.frames[d.frame].doc == x {
			fr = p.wrap(d.frame)
		}
		return object(vm, map[string]any{"url": d.url, "type": d.ctype, "main": false, "frame": fr})
	})
	set("frameDoc", func(c goja.FunctionCall) goja.Value {
		x := must(c, 0)
		f := p.docs.frames[x]
		if f == nil || f.doc == nil || !p.connected(x) {
			return goja.Null()
		}
		return p.wrap(f.doc)
	})
	set("docOpen", func(c goja.FunctionCall) goja.Value {
		d := p.docs.info[must(c, 0)]
		if d == nil {
			return goja.Undefined()
		}
		p.removeChildren(d.root)
		d.open, d.dirty = true, true
		d.written.Reset()
		return goja.Undefined()
	})
	set("docWrite", func(c goja.FunctionCall) goja.Value {
		d := p.docs.info[must(c, 0)]
		if d == nil {
			return goja.Undefined()
		}
		if d.open {
			d.written.WriteString(str(c, 1))
			return goja.Undefined()
		}
		// Not opened: as on the page, it goes at the end of the body.
		body := bodyOf(d.root)
		if body == nil {
			return goja.Undefined()
		}
		kids := p.parseFragment(str(c, 1), body)
		for _, k := range kids {
			body.AppendChild(k)
		}
		p.adopted(kids)
		d.dirty = true
		return goja.Undefined()
	})
	set("docClose", func(c goja.FunctionCall) goja.Value {
		d := p.docs.info[must(c, 0)]
		if d == nil || !d.open {
			return goja.Undefined()
		}
		d.open = false
		root, err := html.Parse(strings.NewReader(d.written.String()))
		d.written.Reset()
		if err != nil {
			return goja.Undefined()
		}
		p.removeChildren(d.root)
		for k := root.FirstChild; k != nil; k = root.FirstChild {
			root.RemoveChild(k)
			d.root.AppendChild(k)
		}
		d.ctype, d.dirty = "text/html", true
		p.setOwner(d.root, d.root)
		return goja.Undefined()
	})
	// The computed style of an element of another document, as an
	// object of property names and values, or null.
	set("computed", func(c goja.FunctionCall) goja.Value {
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
	set("parseDocument", func(c goja.FunctionCall) goja.Value {
		root, ctype := p.parseDocument([]byte(str(c, 0)), str(c, 1), "about:blank")
		p.newSubdoc(root, p.doc.URL, ctype)
		return p.wrap(root)
	})
}

// connected reports whether n is in the page or another document.
func (p *Page) connected(n *html.Node) bool {
	return p.isDocument(rootOf(n))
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

// subdocChanged notes that the tree of another document changed.
func (p *Page) subdocChanged(n *html.Node) {
	if d := p.subdocOf(n); d != nil {
		d.dirty = true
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

// xmlType reports whether a content type is parsed as XML.
func xmlType(ct string) bool {
	return ct == "text/xml" || ct == "application/xml" || strings.HasSuffix(ct, "+xml")
}

// parseDocument parses data served as header into the tree of a
// document, and returns it with its content type. XML that is not
// well-formed gives a document with a parsererror element.
func (p *Page) parseDocument(data []byte, header, u string) (*html.Node, string) {
	ct, params := header, ""
	if i := strings.IndexByte(header, ';'); i >= 0 {
		ct, params = header[:i], header[i:]
	}
	ct = strings.ToLower(strings.TrimSpace(ct))
	if xmlType(ct) {
		if cs := fetch.DocCharset(data, header); cs != "utf-8" && cs != "" && !strings.Contains(strings.ToLower(params), "utf-8") {
			data = []byte(fetch.DecodeText(data, ct+"; charset="+cs))
		}
		d, err := engine.ParseXML(bytes.NewReader(data), u)
		if err == nil {
			return d.Root, ct
		}
		root := &html.Node{Type: html.DocumentNode}
		e := &html.Node{Type: html.ElementNode, Data: "parsererror", Namespace: "http://www.mozilla.org/newlayout/xml/parsererror.xml"}
		e.AppendChild(&html.Node{Type: html.TextNode, Data: err.Error()})
		root.AppendChild(e)
		return root, ct
	}
	d := browser.NewDocument(u, header, data)
	if d == nil {
		root, _ := html.Parse(strings.NewReader(""))
		return root, "text/html"
	}
	return d.Root, "text/html" // text and images too, shown in a page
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
// element when it is there.
func (p *Page) loadFrame(el *html.Node) {
	src, ok := p.frameURL(el)
	if !ok || p.closed {
		return
	}
	p.initDocs()
	f := p.docs.frames[el]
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
	if !isObject {
		srcdoc, hasSrcdoc = attrValOK(el, "srcdoc")
	}
	u := ""
	if !hasSrcdoc {
		if s := strings.TrimSpace(src); s != "" && s != "about:blank" {
			u = p.doc.Resolve(s)
		}
	}
	if !isObject && (f.doc == nil || u == "" || hasSrcdoc) {
		root, _ := html.Parse(strings.NewReader(srcdoc))
		d := p.newSubdoc(root, "about:blank", "text/html")
		d.frame, f.doc = el, root
	}
	if u == "" {
		if !isObject {
			// about:blank and srcdoc load at once, but load fires later.
			p.post(func() {
				if f.gen == gen {
					if hasSrcdoc {
						p.runFrameScripts(f.doc)
					}
					p.Dispatch(el, "load", nil)
				}
			})
		}
		return
	}
	if !sameOrigin(u, p.doc.URL) {
		// Its document is not the page's to see: only load fires.
		f.doc = nil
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
	p.pending++
	referrer := p.doc.URL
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
		resp, data, err := p.client.Get(ctx, u, referrer, "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8", maxFrame)
		p.post(func() {
			p.pending--
			if f.gen != gen {
				return
			}
			if f.blocking {
				defer p.frameDone()
				f.blocking = false
			}
			if resp == nil {
				slog.Info("frame", "url", u, "err", err)
				if isObject {
					p.Dispatch(el, "error", nil)
					return
				}
				p.Dispatch(el, "load", nil)
				return
			}
			if isObject && resp.Status >= 400 {
				f.doc = nil
				p.Dispatch(el, "error", nil)
				return
			}
			if isObject && fetch.IsImageType(resp.ContentType) && !xmlType(resp.ContentType) {
				f.doc = nil // an image, which has no document
				p.Dispatch(el, "load", nil)
				return
			}
			root, ctype := p.parseDocument(data, resp.Header.Get("Content-Type"), resp.URL)
			d := p.newSubdoc(root, resp.URL, ctype)
			d.frame, f.doc = el, root
			if sameOrigin(resp.URL, p.doc.URL) {
				p.runFrameScripts(root)
			}
			p.Dispatch(el, "load", nil)
		})
	}()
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
	p.setReadyState("complete")
	p.fire("load", true)
}

// runFrameScripts runs the inline scripts of the document of a frame, with
// its window as their global names.
func (p *Page) runFrameScripts(root *html.Node) {
	var codes []string
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if c.DataAtom == atom.Script && c.Namespace == "" {
				if j := p.job(c); j != nil && j.src == "" {
					codes = append(codes, j.code)
				}
				continue
			}
			walk(c)
		}
	}
	walk(root)
	if len(codes) == 0 {
		return
	}
	run, ok := goja.AssertFunction(p.vm.Get("__frameRun"))
	if !ok {
		return
	}
	d := p.docs.info[root]
	for _, code := range codes {
		p.run("script in frame "+d.url, func() error {
			_, err := run(goja.Undefined(), p.wrap(root), p.vm.ToValue(code))
			return err
		})
	}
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

// checkDocumentChild throws when x may not go in parent before before: a
// document has at most one element and one doctype, before the element,
// and no text.
func (p *Page) checkDocumentChild(parent, x, before *html.Node) {
	fail := func() { panic(domError(p.vm, "HierarchyRequestError", "the document cannot have that child")) }
	if !p.isDocument(parent) {
		if x.Type == html.DoctypeNode {
			fail()
		}
		return
	}
	hasElement := func(skip *html.Node) bool {
		for c := parent.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && c != skip {
				return true
			}
		}
		return false
	}
	doctypeAfter := func() bool {
		for c := before; c != nil; c = c.NextSibling {
			if c.Type == html.DoctypeNode {
				return true
			}
		}
		return false
	}
	switch x.Type {
	case html.TextNode:
		fail()
	case html.ElementNode:
		if hasElement(x) || doctypeAfter() {
			fail()
		}
	case html.DoctypeNode:
		for c := parent.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.DoctypeNode && c != x {
				fail()
			}
		}
		for c := parent.FirstChild; c != nil && c != before; c = c.NextSibling {
			if c.Type == html.ElementNode {
				fail()
			}
		}
	case html.DocumentNode:
		if p.isDocument(x) {
			return
		}
		elems := 0
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			switch c.Type {
			case html.ElementNode:
				elems++
			case html.TextNode:
				fail()
			}
		}
		if elems > 1 || elems == 1 && (hasElement(nil) || doctypeAfter()) {
			fail()
		}
	}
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
func (p *Page) subRect(d *subdoc, x *html.Node) goja.Value {
	if x.Type != html.ElementNode {
		return goja.Null()
	}
	vals := p.computed(d, x)
	if vals == nil || vals["display"] == "none" {
		return goja.Null()
	}
	size := func(k string) float64 {
		v, err := strconv.ParseFloat(strings.TrimSuffix(vals[k], "px"), 64)
		if err != nil {
			return 0
		}
		return v
	}
	return p.vm.NewArray(0, 0, size("width"), size("height"))
}
