// Package script runs the JavaScript of pages, with goja. A Page holds the
// scripts of one document: it runs them when the page loads, and later its
// event handlers, timers and the answers of its requests, all on the
// thread that the Host posts to. It changes the tree of the document; the
// Host lays the page out again after each change.
package script

import (
	_ "embed"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"strings"
	"sync"
	"time"
	"weak"

	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

//go:embed prelude.js
var prelude string

// forms.js is a part of the prelude, kept in a file of its own.
//
//go:embed forms.js
var formsPart string

var preludeProgram = goja.MustCompile("prelude.js", strings.Replace(prelude, "  // @include forms.js\n", formsPart, 1), true)

// Host is what a page needs of the browser. All of it is called on the
// thread that Post runs functions on.
type Host interface {
	// Post runs f later on the thread of the page. It may be called from
	// any goroutine.
	Post(f func())
	// Changed tells that the scripts changed the document; values tells
	// that they changed the text or state of form controls.
	Changed(values bool)
	// Navigate opens a URL in the tab of the page; replace replaces the
	// page in the history.
	Navigate(url string, replace bool)
	// Open opens a URL in a new tab.
	Open(url string)
	Reload()
	// Go goes back (-1) or forward (1) in the history.
	Go(delta int)
	// SetURL shows another address for the page, as history.pushState.
	SetURL(url string)
	// Submit sends a form, as a submit button does.
	Submit(form, submitter *html.Node)
	// Alert, Confirm and Prompt show a dialog and return when the user
	// answered it; the window goes on painting meanwhile, see Page.modal.
	// Prompt returns false when it is cancelled.
	Alert(msg string)
	Confirm(msg string) bool
	Prompt(msg, value string) (string, bool)
	// Viewport returns the size of the viewport and the scroll position,
	// in CSS pixels.
	Viewport() (w, h, sx, sy float64)
	ScrollTo(x, y float64)
	// Rect returns the border box of an element in the viewport, in CSS
	// pixels, as getBoundingClientRect.
	Rect(n *html.Node) (x, y, w, h float64, ok bool)
	// Focus puts the focus in an element; nil takes it to the page.
	Focus(n *html.Node)
}

// FontHost is a Host that has fonts, which draw the text of canvases.
// Without them the fonts of the last layout of the document do.
type FontHost interface {
	Fonts() engine.FontSource
}

// ScrollHost is a Host whose page has scroll containers that scripts
// scroll.
type ScrollHost interface {
	// BoxScroll returns where scroll container n is scrolled to, how far
	// it scrolls and the size of its scrollport, in CSS pixels; false
	// when n is none.
	BoxScroll(n *html.Node) (BoxScroll, bool)
	// ScrollBox scrolls scroll container n to x, y in CSS pixels.
	ScrollBox(n *html.Node, x, y float64)
	// ScrollIntoView scrolls the scroll containers that n is in so that
	// it shows: its top at their top, or its bottom at their bottom.
	ScrollIntoView(n *html.Node, top bool)
}

// BoxHost is a Host that tells what the layout made of the elements of
// its page, for the geometry that scripts ask for.
type BoxHost interface {
	// Box returns the boxes of element n, in CSS pixels in the viewport.
	Box(n *html.Node) (engine.ElementBox, bool)
	// ElementsAt returns the elements at a point of the viewport, in CSS
	// pixels, the topmost first.
	ElementsAt(x, y float64) []*html.Node
	// PageSize returns the size of the page laid out, in CSS pixels.
	PageSize() (w, h float64)
}

// BoxScroll is where a scroll container is scrolled to, X and Y from where
// it starts, how far it scrolls each way, and the size of its
// scrollport, W by H.
type BoxScroll struct {
	X, Y, MinX, MinY, MaxX, MaxY, W, H float64
}

// CanvasHost is a Host that shows what scripts drew on a canvas without
// laying out the page again.
type CanvasHost interface {
	// Drawn shows img on canvas n. It is false when the page has to be
	// laid out again for it, as when nothing shows the canvas yet.
	Drawn(n *html.Node, img image.Image) bool
}

// Page runs the scripts of a document.
type Page struct {
	// styleFired holds the <style> elements whose load event fired.
	styleFired map[*html.Node]bool
	doc        *engine.Document
	host       Host
	client     *fetch.Client
	vm         *goja.Runtime

	wrappers    map[*html.Node]*goja.Object
	contents    map[*html.Node]*html.Node // of templates, see templateContent
	make        goja.Callable             // the prelude's function that wraps a node
	dispatch    goja.Callable             // and the one that dispatches an event
	mutated     goja.Callable             // and the one that hears of changes, see mutation.go
	removing    goja.Callable             // and of nodes taken out
	named       goja.Callable             // and the one that sets the globals of ids, see named.go
	handlerAttr goja.Callable             // and the one that hears of handlers of the body, see mutation.go

	// ceOn tells that a custom element is defined, see custom.go, and
	// the prelude's functions that hear of their changes.
	ceOn                                       bool
	ceConnect, ceDisconnect, ceAdopt, ceParsed goja.Callable
	ceAttrFn, ceFormFn                         goja.Callable
	ceFaces                                    bool          // a form-associated custom element is defined
	formStateFn, inputTypeFn, optionFn         goja.Callable // see forms.go

	observed bool // a MutationObserver observes
	quiet    int  // see hush

	names       []name // the globals of ids, see named.go
	frames      int    // the frames of the document, see syncNames
	canvases    map[*html.Node]*canvas
	canvasDirty bool                        // a canvas was drawn on, see publishCanvases
	rgbas       map[image.Image]*image.RGBA // see rgbaOf
	namesStale  bool                        // they are to be set again

	dirty, values bool // see Host.Changed
	framesDirty   bool // the document of a frame changed
	sheets        bool // a <style> or <link> changed
	restyled      bool // the document heard of the changes, see restyle
	depth         int  // of calls into JavaScript
	closed        bool
	loaded        bool                // the scripts of the page ran
	current       *html.Node          // the script that runs
	ran           int                 // of the scripts of the page, see advance
	started       map[*html.Node]bool // the script elements that ran or load
	// The script elements whose force async flag is off: those the parser
	// made, and those whose async was set. The scripts that scripts put in
	// the document that run in order, as soon as they can.
	notForceAsync map[*html.Node]bool
	readyState    string // of the document, see setReadyState
	moving        int    // moveBefore moves nodes, which runs no scripts
	scriptBase    string // the base URL of the classic script that runs
	inOrder       []*scriptJob
	// The parser of the document while it parses, the script elements
	// that the parser made, which only it runs, and how many external
	// scripts run, whose document.write does not open the document.
	parsing       *docParser
	parserScripts map[*html.Node]bool
	ignoreWrites  map[*html.Node]int // by document
	throwOnWrite  map[*html.Node]int // by document, while the parser makes a custom element
	session       *store
	storagePart   string    // the partition of localStorage, see localStore
	docs          documents // the other documents, see documents.go
	shadow        shadowState

	modules map[string]*module // see module.go
	imports *importMap
	inlineN int // of the inline modules

	ranges []weak.Pointer[liveRange] // see range.go
	iters  []weak.Pointer[nodeIter]

	treeVersion int    // counts the changes to trees, see collections.go
	base        string // the base URL of the document, see baseURL
	baseVersion int    // the treeVersion base is of, plus one

	timers map[int]*time.Timer
	stop   *time.Timer // stops a script that runs too long, see run
	// While a dialog waits for the user, what would run JavaScript
	// waits for it, see modal.
	paused  int
	later   []func()
	nextID  int
	pending int // requests not answered yet

	mu   sync.Mutex
	done chan struct{} // closed by Close
}

// limit is how long a script may run before it is stopped.
var limit = 10 * time.Second

// New makes the scripts of a document. They run with Start.
func New(doc *engine.Document, host Host, client *fetch.Client) *Page {
	p := &Page{doc: doc, host: host, client: client, vm: goja.New(), wrappers: map[*html.Node]*goja.Object{}, contents: map[*html.Node]*html.Node{}, started: map[*html.Node]bool{}, readyState: "loading", ignoreWrites: map[*html.Node]int{}, throwOnWrite: map[*html.Node]int{}, timers: map[int]*time.Timer{}, done: make(chan struct{}), namesStale: true}
	p.vm.SetFieldNameMapper(goja.UncapFieldNameMapper())
	p.vm.SetMaxCallStackSize(2000)
	p.install()
	if _, err := p.vm.RunProgram(preludeProgram); err != nil {
		panic(fmt.Sprintf("the prelude does not run: %v", err)) // a bug
	}
	p.installIntl()
	p.installModules()
	p.dispatch = p.callable("__dispatch")
	if _, err := p.callable("__builtinsDone")(goja.Undefined()); err != nil {
		panic(err)
	}
	return p
}

func (p *Page) callable(name string) goja.Callable {
	f, ok := goja.AssertFunction(p.vm.Get(name))
	if !ok {
		panic("the prelude has no " + name)
	}
	return f
}

// Close stops the timers and requests of the page; nothing of it runs
// afterwards.
func (p *Page) Close() {
	if p.closed {
		return
	}
	p.closed = true
	forgetStorage(p)
	for id, t := range p.timers {
		t.Stop()
		delete(p.timers, id)
	}
	close(p.done)
	p.vm.Interrupt(errClosed)
}

var errClosed = errors.New("the page is closed")

// Doc returns the document of the page.
func (p *Page) Doc() *engine.Document { return p.doc }

// run calls f as JavaScript runs: a script that takes too long is stopped,
// errors are logged, and the host hears of changes afterwards.
func (p *Page) run(what string, f func() error) {
	if p.closed {
		return
	}
	if p.paused > 0 {
		p.later = append(p.later, func() { p.run(what, f) })
		return
	}
	p.depth++
	var stop *time.Timer
	if p.depth == 1 {
		vm := p.vm
		stop = time.AfterFunc(limit, func() { vm.Interrupt(errors.New("the script ran too long")) })
		p.stop = stop
	}
	err := func() (err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("%v", r)
			}
		}()
		if p.namesStale && p.depth == 1 {
			p.syncNames()
		}
		return f()
	}()
	if stop != nil {
		stop.Stop()
		p.stop = nil
		p.vm.ClearInterrupt()
	}
	p.depth--
	if err != nil && !p.closed {
		var ex *goja.Exception
		var syntax *goja.CompilerSyntaxError
		if errors.As(err, &ex) && p.report(ex.Value(), exceptionWhere(ex)) {
			// logged by the prelude
		} else if errors.As(err, &syntax) && p.reportSyntax(syntax) {
			// a script that does not parse, logged by the prelude
		} else {
			msg := err.Error()
			if ex != nil {
				msg = ex.String()
			}
			slog.Info("script", "in", what, "err", strings.TrimSpace(msg), "url", p.doc.URL)
		}
	}
	if p.depth == 0 {
		p.flush()
	}
}

// errWhere is where an error happened, for the error event.
type errWhere struct {
	file      string
	line, col int
}

// exceptionWhere is where an exception was thrown.
func exceptionWhere(ex *goja.Exception) *errWhere {
	for _, f := range ex.Stack() {
		if pos := f.Position(); pos.Line > 0 {
			return &errWhere{file: f.SrcName(), line: pos.Line, col: pos.Column}
		}
	}
	return nil
}

// reportSyntax reports a script that does not parse as a SyntaxError.
func (p *Page) reportSyntax(e *goja.CompilerSyntaxError) bool {
	ctor, ok := goja.AssertConstructor(p.vm.Get("SyntaxError"))
	if !ok {
		return false
	}
	v, err := ctor(nil, p.vm.ToValue(e.Message))
	if err != nil {
		return false
	}
	var w *errWhere
	if e.File != nil {
		pos := e.File.Position(e.Offset)
		w = &errWhere{file: e.File.Name(), line: max(pos.Line, 1), col: max(pos.Column, 1)}
	}
	return p.report(v, w)
}

// report fires an exception that no script caught at the window, as an
// error event, with where it happened when that is known; it reports
// whether that went.
func (p *Page) report(v goja.Value, where *errWhere) (ok bool) {
	f, isFunc := goja.AssertFunction(p.vm.GlobalObject().Get("__report"))
	if !isFunc {
		return false
	}
	if p.depth == 0 {
		vm := p.vm
		stop := time.AfterFunc(limit, func() { vm.Interrupt(errors.New("the error handler ran too long")) })
		defer func() {
			stop.Stop()
			vm.ClearInterrupt()
		}()
	}
	p.depth++
	defer func() {
		p.depth--
		if recover() != nil {
			ok = false
		}
	}()
	at := goja.Undefined()
	if where != nil {
		o := p.vm.NewObject()
		o.Set("filename", where.file)
		o.Set("lineno", where.line)
		o.Set("colno", where.col)
		at = o
	}
	_, err := f(goja.Undefined(), v, goja.Undefined(), at)
	return err == nil
}

// flush tells the host of the changes the scripts made.
func (p *Page) flush() {
	if !p.closed {
		p.publishCanvases()
	}
	if p.closed || !p.dirty && !p.values && !p.framesDirty {
		return
	}
	values := p.values
	if p.framesDirty {
		p.framesDirty = false
		for _, d := range p.docs.info {
			if d.shown {
				d.shown = false
				d.eng.Changed(true)
			}
		}
	}
	if p.dirty && !p.restyled {
		p.doc.Changed(p.sheets)
	}
	p.dirty, p.values, p.sheets, p.restyled = false, false, false, false
	p.host.Changed(values)
}

// changed marks the tree changed.
func (p *Page) changed() { p.dirty, p.restyled, p.namesStale = true, false, true }

// wrap returns the object of a node for scripts, the same one each time.
func (p *Page) wrap(n *html.Node) goja.Value {
	if n == nil {
		return goja.Null()
	}
	if o := p.wrappers[n]; o != nil {
		return o
	}
	if p.make == nil {
		p.make = p.callable("__make") // while the prelude runs
	}
	name := n.Data
	if n.Type == html.ElementNode && n.Namespace == nsXHTML {
		name = name[strings.IndexByte(name, ':')+1:] // an HTML element with a prefix
	}
	v, err := p.make(goja.Undefined(), p.vm.ToValue(n), p.vm.ToValue(nodeKind(n)), p.vm.ToValue(name))
	if err != nil {
		panic(err)
	}
	o := v.ToObject(p.vm)
	p.wrappers[n] = o
	if p.docs.born != nil {
		delete(p.docs.born, n)
	}
	return o
}

// nodeKind is what the prelude makes of a node.
func nodeKind(n *html.Node) string {
	switch n.Type {
	case html.ElementNode:
		if n.Namespace == "svg" {
			if n.Data == "script" {
				return "svgscript"
			}
			return "svg"
		}
		if n.Namespace == nsXHTML {
			return "html"
		}
		if n.Namespace != "" {
			return "element"
		}
		switch n.DataAtom {
		case atom.Input:
			return "input"
		case atom.Textarea:
			return "textarea"
		case atom.Select:
			return "select"
		case atom.Option:
			return "option"
		case atom.Form:
			return "form"
		case atom.A, atom.Area:
			return "anchor"
		case atom.Img:
			return "image"
		case atom.Button:
			return "button"
		case atom.Template:
			return "template"
		case atom.Script:
			return "script"
		case atom.Iframe:
			return "iframe"
		case atom.Canvas:
			return "canvas"
		}
		return "html"
	case html.TextNode:
		if isCDATA(n) {
			return "cdata"
		}
		return "text"
	case html.CommentNode:
		if isPI(n) {
			return "pi"
		}
		return "comment"
	case html.DocumentNode:
		if isShadowRoot(n) {
			return "shadow"
		}
		return "document"
	case html.DoctypeNode:
		return "doctype"
	}
	return "node"
}

// node returns the node that a script handed in, or nil.
func node(v goja.Value) *html.Node {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	n, _ := v.Export().(*html.Node)
	return n
}

// Dispatch fires an event of type typ at n, as the user caused it, with
// the fields of init on the event. It reports whether a handler cancelled
// what the browser would do.
func (p *Page) Dispatch(n *html.Node, typ string, init map[string]any) (cancelled bool) {
	if p.closed || n == nil {
		return false
	}
	p.run(typ+" event", func() error {
		fields := p.vm.NewObject()
		for k, v := range init {
			if x, ok := v.(*html.Node); ok {
				fields.Set(k, p.wrap(x))
			} else {
				fields.Set(k, v)
			}
		}
		v, err := p.dispatch(goja.Undefined(), p.wrap(n), p.vm.ToValue(typ), fields)
		if err == nil {
			cancelled = v.ToBoolean()
		}
		return err
	})
	return cancelled
}

// Focused returns the element that has the focus in the page, or the
// body.
func (p *Page) Focused() *html.Node {
	if p.closed {
		return nil
	}
	var n *html.Node
	p.run("focus", func() error {
		v, err := p.callable("__focused")(goja.Undefined())
		n = node(v)
		return err
	})
	return n
}

// UserFocus moves the focus as the user pressing the mouse on n does: to
// the element that takes it, or away from the one that has it.
func (p *Page) UserFocus(n *html.Node) {
	if p.closed || n == nil {
		return
	}
	p.run("focus", func() error {
		_, err := p.callable("__userFocus")(goja.Undefined(), p.wrap(n))
		return err
	})
}

// DispatchWindow fires an event at the window, as resize or scroll.
func (p *Page) DispatchWindow(typ string) {
	if p.closed {
		return
	}
	p.run(typ+" event", func() error {
		_, err := p.dispatch(goja.Undefined(), p.vm.GlobalObject(), p.vm.ToValue(typ), goja.Undefined())
		return err
	})
}

// Eval runs code, as a javascript: URL; for tests too.
func (p *Page) Eval(code string) (string, error) {
	var out string
	var err error
	p.run("eval", func() error {
		var v goja.Value
		var prog *goja.Program
		prog, err = compileScript("", code, p.doc.BaseURL())
		if err == nil {
			v, err = p.vm.RunProgram(prog)
		}
		if err == nil && v != nil && !goja.IsUndefined(v) {
			out = v.String()
		}
		return nil
	})
	return out, err
}

// modal shows a dialog with f, which returns when the user answered it.
// The window runs what is posted meanwhile, to stay painted: the page
// first shows what the scripts changed, and what would run its scripts
// waits until the dialog is answered, as does the time limit of the
// script that shows it.
func (p *Page) modal(f func()) {
	p.flush()
	p.paused++
	if p.stop != nil {
		p.stop.Stop()
	}
	defer func() {
		p.paused--
		if p.stop != nil && p.depth > 0 {
			p.stop.Reset(limit)
		}
		if p.paused == 0 {
			later := p.later
			p.later = nil
			for _, f := range later {
				p.post(f)
			}
		}
	}()
	f()
}

// post runs f on the thread of the page, unless the page is closed by then.
func (p *Page) post(f func()) {
	p.host.Post(func() {
		if !p.closed {
			f()
		}
	})
}
