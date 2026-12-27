package script

import (
	"bytes"

	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/htmlparse"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The page parses its document again as a browser does, with the scripts
// running as their end tags are parsed: a script sees the document up to
// itself, and what it writes with document.write is parsed right after
// it. document.open gives a document a parser of its own, which takes
// its input from document.write until document.close.

// docParser is the HTML parser of a document while it parses.
type docParser struct {
	s    *htmlparse.Stream
	root *html.Node
	// The pending parsing-blocking script, the scripts that run when the
	// document is parsed, and how deep the scripts that the parser runs
	// are in each other.
	blocking *scriptJob
	deferred []*scriptJob
	nesting  int
	// The templates of declarative shadow roots that are not parsed yet.
	templates []*html.Node
	// done is called once the document of a frame is parsed and its
	// deferred scripts ran; ran counts those.
	done func()
	ran  int
	// created by document.open; running while it parses, so that a
	// script that loads does not start it again; finished once all of
	// the document was parsed; aborted by a later document.open.
	created, running, finished, aborted bool
}

// active reports whether the document still parses.
func (dp *docParser) active() bool { return dp != nil && !dp.finished && !dp.aborted }

// reparse reports whether the page parses its document again: an HTML
// document with scripts.
func (p *Page) reparse() bool { return reparsable(p.doc) }

func reparsable(d *engine.Document) bool {
	return !d.XML() && len(d.Source) > 0 && bytes.Contains(bytes.ToLower(d.Source), []byte("<script"))
}

// parseFrame parses the document of a frame again, running its scripts as
// they come, then fires its load events and calls then.
func (p *Page) parseFrame(d *subdoc, then func()) {
	root := d.root
	for k := root.FirstChild; k != nil; k = root.FirstChild {
		root.RemoveChild(k)
	}
	p.treeVersion++
	dp := &docParser{s: p.newStream(root), root: root}
	dp.done = func() {
		d.eng.Changed(true)
		p.frameParsed(root, then)
	}
	dp.s.Append(d.eng.Source)
	dp.s.Close()
	d.parser = dp
	p.pump(dp)
}

// startParsing parses the document of the page again, running its
// scripts as they come.
func (p *Page) startParsing() {
	root := p.doc.Root
	for k := root.FirstChild; k != nil; k = root.FirstChild {
		root.RemoveChild(k)
	}
	p.treeVersion++
	dp := &docParser{s: p.newStream(root), root: root}
	dp.s.Append(p.doc.Source)
	dp.s.Close()
	p.parsing = dp
	p.setReadyState("loading")
	p.pump(dp)
}

// parserOf returns the parser of a document, nil when it has none.
func (p *Page) parserOf(root *html.Node) *docParser {
	if root == p.doc.Root {
		return p.parsing
	}
	if d := p.docs.info[root]; d != nil {
		return d.parser
	}
	return nil
}

// pump parses until the parser waits: for a script to load, for input
// from document.write, or because the document is parsed.
func (p *Page) pump(dp *docParser) {
	if dp.running {
		return
	}
	dp.running = true
	defer func() { dp.running = false }()
	for !p.closed && dp.active() {
		if j := dp.blocking; j != nil {
			if !j.ready {
				return
			}
			dp.blocking = nil
			p.runParserScript(dp, j)
			continue
		}
		n := dp.s.Run(false)
		p.parsed(dp)
		if !dp.active() {
			return
		}
		if n != nil {
			p.parserScript(dp, n)
			continue
		}
		if dp.s.Done() {
			p.parseDone(dp)
		}
		return
	}
}

// spin parses what document.write put in, up to the insertion point.
func (p *Page) spin(dp *docParser) {
	for !p.closed && dp.active() && dp.blocking == nil {
		n := dp.s.Run(true)
		p.parsed(dp)
		if !dp.active() {
			return
		}
		if n == nil {
			if dp.s.Done() {
				p.parseDone(dp)
			}
			return
		}
		p.parserScript(dp, n)
	}
}

// parsed does what follows once the parser put nodes in the tree: the
// page lays out again, frames load, custom elements are upgraded and
// declarative shadow roots attached.
func (p *Page) parsed(dp *docParser) {
	kids := dp.s.Inserted()
	if len(kids) == 0 && len(dp.templates) == 0 {
		return
	}
	p.treeVersion++
	main := dp.root == p.doc.Root
	if main {
		p.changed()
	} else {
		p.subdocChanged(dp.root)
	}
	added := map[*html.Node]bool{}
	if !main {
		p.initDocs()
	}
	for _, k := range kids {
		added[k] = true
		if !main {
			p.docs.owner[k] = dp.root
		}
		if isScript(k) && k.Namespace == "svg" {
			if p.parserScripts == nil {
				p.parserScripts = map[*html.Node]bool{}
			}
			p.parserScripts[k] = true
		}
		if k.Type != html.ElementNode || k.Namespace != "" {
			continue
		}
		switch k.DataAtom {
		case atom.Script:
			if p.parserScripts == nil {
				p.parserScripts = map[*html.Node]bool{}
			}
			p.parserScripts[k] = true
			p.setForceAsync(k, false)
		case atom.Style, atom.Link:
			if main {
				p.sheetChanged(k, false)
			}
		case atom.Template:
			if main && hasAttr(k, "shadowrootmode") {
				dp.templates = append(dp.templates, k)
			}
		}
	}
	// A declarative shadow root is attached once its template is parsed.
	if len(dp.templates) > 0 {
		open := map[*html.Node]bool{}
		for _, n := range dp.s.OpenElements() {
			open[n] = true
		}
		var left []*html.Node
		for _, t := range dp.templates {
			if open[t] {
				left = append(left, t)
			} else if t.Parent != nil {
				p.doc.AttachShadowRoots(t.Parent, func(host, root *html.Node, mode string) { p.addShadow(host, root, mode) })
			}
		}
		dp.templates = left
	}
	// MutationObservers hear of each node, before the script that the
	// parser stopped at runs.
	if p.noting() {
		for _, k := range kids {
			if k.Parent != nil {
				p.noteChildren(k.Parent, []*html.Node{k}, nil, k.PrevSibling, k.NextSibling)
			}
		}
	}
	// The nodes put in the tree whose parents were there before.
	for _, k := range kids {
		if added[k.Parent] || !p.connected(k) {
			continue
		}
		walkNodes(k, func(x *html.Node) {
			if _, ok := p.frameURL(x); ok {
				p.loadFrame(x)
			}
		})
	}
}

// newStream returns a parser for the document root.
func (p *Page) newStream(root *html.Node) *htmlparse.Stream {
	s := htmlparse.NewStream(root, false)
	s.OnInsert(func(n *html.Node) {
		if n.Type == html.ElementNode && n.DataAtom == atom.Input && n.Namespace == "" {
			p.formDoc(n).RadioGroupChanged(n) // a checked radio button unchecks those before it
		}
		if !p.ceOn || n.Type != html.ElementNode || n.Namespace != "" {
			return
		}
		// A custom element is made and hears that it is connected before
		// its children are parsed; it cannot write to the document then.
		if root != p.doc.Root {
			p.initDocs()
			p.docs.owner[n] = root
		}
		p.throwOnWrite[root]++
		defer func() { p.throwOnWrite[root]-- }()
		if mayUpgrade(n) {
			p.ceCall(&p.ceParsed, "__ceParsed", []*html.Node{n})
		}
		p.ceForms()
	})
	return s
}

// walkNodes calls f with n and each node below it, in tree order.
func walkNodes(n *html.Node, f func(*html.Node)) {
	f(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walkNodes(c, f)
	}
}

// parserScript does what the parser does at the end tag of a script: it
// runs at once, after it loaded, or once the document is parsed.
func (p *Page) parserScript(dp *docParser, n *html.Node) {
	delete(p.parserScripts, n)
	main := dp.root == p.doc.Root
	j := p.job(n, main)
	if j == nil {
		if !p.started[n] && !hasAttr(n, "async") {
			// A script that did not start is no longer the parser's.
			p.setForceAsync(n, true)
		}
		return
	}
	if !main && j.src != "" {
		j.src = p.resolveIn(n, scriptSrc(n))
	}
	async, deferred := hasAttr(n, "async"), hasAttr(n, "defer")
	switch {
	case j.module && async, !j.module && j.src != "" && async:
		p.load(j, func() { p.executeFor(dp, j) })
	case j.module, j.src != "" && deferred && !dp.created:
		dp.deferred = append(dp.deferred, j)
		p.load(j, func() {
			if dp.finished {
				p.runDeferred(dp)
			}
		})
	case j.src != "":
		dp.blocking = j
		// The load event of the page waits for the scripts of the
		// documents of frames too.
		delay := !main && !p.docs.fired
		if delay {
			p.docs.loading++
		}
		p.load(j, func() {
			if dp.blocking == j && dp.nesting == 0 {
				p.pump(dp)
			}
			if delay {
				p.frameDone()
			}
		})
	default:
		p.runParserScript(dp, j)
	}
}

// runParserScript runs a script with the insertion point after it.
func (p *Page) runParserScript(dp *docParser, j *scriptJob) {
	dp.nesting++
	dp.s.PushInsertionPoint()
	p.executeFor(dp, j)
	dp.s.PopInsertionPoint()
	dp.nesting--
}

// executeFor runs a script of the document of a parser.
func (p *Page) executeFor(dp *docParser, j *scriptJob) {
	if dp.root == p.doc.Root {
		p.execute(j)
	} else {
		p.executeIn(dp.root, j)
	}
}

// runDeferred runs the deferred scripts that are next and loaded once the
// document is parsed, then goes on to its load events.
func (p *Page) runDeferred(dp *docParser) {
	if dp.root == p.doc.Root {
		p.advance(dp.deferred)
		return
	}
	for dp.ran < len(dp.deferred) {
		j := dp.deferred[dp.ran]
		if !j.ready {
			return
		}
		dp.ran++
		p.executeIn(dp.root, j)
	}
	if dp.done != nil {
		done := dp.done
		dp.done = nil
		done()
	}
}

// executeIn runs a script of another document with its window as the
// global object.
func (p *Page) executeIn(root *html.Node, j *scriptJob) {
	if !j.ok {
		p.Dispatch(j.n, "error", nil)
		return
	}
	name := j.src
	if name == "" {
		if d := p.docs.info[root]; d != nil {
			name = d.url
		}
	}
	old := p.current
	p.current = j.n
	if j.src != "" {
		p.ignoreWrites[root]++
	}
	p.runInFrame(root, "script in frame "+name, j.code)
	if j.src != "" {
		p.ignoreWrites[root]--
	}
	p.current = old
	if j.src != "" {
		p.Dispatch(j.n, "load", nil)
	}
}

// parseDone is the end of parsing: the deferred scripts run, then the
// document hears DOMContentLoaded and later load.
func (p *Page) parseDone(dp *docParser) {
	if dp.finished {
		return
	}
	dp.finished = true
	if dp.root != p.doc.Root {
		p.subdocChanged(dp.root)
		p.runDeferred(dp)
		return
	}
	p.doc.Changed(true)
	if dp.created && p.loaded {
		p.setReadyState("complete")
		return
	}
	p.setReadyState("interactive")
	p.ran = 0
	p.advance(dp.deferred)
}

// docOpen is document.open: the document is emptied and gets a parser
// that takes its input from document.write.
func (p *Page) docOpen(root *html.Node) {
	if p.xmlDocument(root) {
		panic(domError(p.vm, "InvalidStateError", "document.open is not for XML documents"))
	}
	if p.throwOnWrite[root] > 0 {
		panic(domError(p.vm, "InvalidStateError", "the parser makes a custom element"))
	}
	old := p.parserOf(root)
	if old.active() && old.nesting > 0 {
		return
	}
	if old != nil {
		old.aborted = true
		old.blocking = nil
	}
	if _, err := p.callable("__eraseListeners")(goja.Undefined(), p.wrap(root)); err != nil {
		panic(err)
	}
	p.removeChildren(root)
	dp := &docParser{s: p.newStream(root), root: root, created: true}
	if old != nil {
		// The load events that the old parser was to fire come when the
		// new one is done.
		dp.done, old.done = old.done, nil
	}
	dp.s.PushEndInsertionPoint()
	if root == p.doc.Root {
		p.parsing = dp
		p.setReadyState("loading")
		p.changed()
	} else if d := p.docs.info[root]; d != nil {
		d.parser, d.dirty = dp, true
		if f := p.docs.frames[d.frame]; d.frame != nil && f != nil && f.doc == root && p.connected(d.frame) {
			// The document of a frame gets the URL of the page.
			eng := engine.NewDocumentAt(root, p.doc.URL, p.doc.BaseURL())
			eng.SetScripting()
			if d.eng != nil {
				eng.Charset = d.eng.Charset
			}
			d.eng, d.url = eng, p.doc.URL
			p.showFrame(d.frame, eng)
		}
	}
}

// docWrite is document.write: the text goes in the input of the parser of
// the document at its insertion point, and is parsed at once.
func (p *Page) docWrite(root *html.Node, text string) {
	if p.xmlDocument(root) {
		panic(domError(p.vm, "InvalidStateError", "document.write is not for XML documents"))
	}
	if p.throwOnWrite[root] > 0 {
		panic(domError(p.vm, "InvalidStateError", "the parser makes a custom element"))
	}
	dp := p.parserOf(root)
	if dp != nil && dp.aborted {
		return
	}
	if !dp.active() || !dp.s.HasInsertionPoint() {
		if p.ignoreWrites[root] > 0 {
			return
		}
		p.docOpen(root)
		dp = p.parserOf(root)
		if !dp.active() || !dp.s.HasInsertionPoint() {
			return
		}
	}
	dp.s.Insert(text)
	if dp.blocking == nil {
		p.spin(dp)
	}
}

// docClose is document.close: the input of a parser that document.open
// made ends, and the rest of it is parsed.
func (p *Page) docClose(root *html.Node) {
	if p.xmlDocument(root) {
		panic(domError(p.vm, "InvalidStateError", "document.close is not for XML documents"))
	}
	if p.throwOnWrite[root] > 0 {
		panic(domError(p.vm, "InvalidStateError", "the parser makes a custom element"))
	}
	dp := p.parserOf(root)
	if !dp.active() || !dp.created {
		return
	}
	dp.s.Close()
	if dp.blocking == nil {
		p.pump(dp)
	}
}

// xmlDocument reports whether a document is an XML document, which has no
// document.write.
func (p *Page) xmlDocument(root *html.Node) bool {
	if root == p.doc.Root {
		return p.doc.XML()
	}
	d := p.docs.info[root]
	return d != nil && (xmlType(d.ctype) || d.ctype == "application/xhtml+xml")
}

func (p *Page) installParse(n *goja.Object) {
	must := func(c goja.FunctionCall) *html.Node {
		x := node(c.Argument(0))
		if x == nil {
			panic(p.vm.NewTypeError("not a node"))
		}
		return x
	}
	n.Set("docOpen", func(c goja.FunctionCall) goja.Value {
		p.docOpen(must(c))
		return goja.Undefined()
	})
	n.Set("docWrite", func(c goja.FunctionCall) goja.Value {
		p.docWrite(must(c), c.Argument(1).String())
		return goja.Undefined()
	})
	n.Set("docClose", func(c goja.FunctionCall) goja.Value {
		p.docClose(must(c))
		return goja.Undefined()
	})
	// Whether a document is in quirks mode, as its parser set it, or
	// else as its doctype says.
	n.Set("docQuirks", func(c goja.FunctionCall) goja.Value {
		root := must(c)
		if dp := p.parserOf(root); dp != nil {
			return p.vm.ToValue(dp.s.Quirks())
		}
		if root == p.doc.Root {
			return p.vm.ToValue(p.doc.Quirks())
		}
		for k := root.FirstChild; k != nil; k = k.NextSibling {
			if k.Type == html.DoctypeNode {
				return p.vm.ToValue(false)
			}
		}
		return p.vm.ToValue(true)
	})
	// The readiness of another document: loading while its parser runs.
	n.Set("docReady", func(c goja.FunctionCall) goja.Value {
		if dp := p.parserOf(must(c)); dp.active() {
			return p.vm.ToValue("loading")
		}
		return p.vm.ToValue("complete")
	})
}
