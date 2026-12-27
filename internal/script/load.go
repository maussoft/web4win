package script

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/textenc"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// maxScript is the largest script that is loaded.
const maxScript = 16 << 20

// scriptJob is a script of the page to run in turn.
type scriptJob struct {
	n     *html.Node
	code  string
	ready bool
	ok    bool // loaded; an external script that failed is skipped
	src   string
	// A module, deferred unless async; ready once all it imports is.
	module bool
	mod    *module
}

// Start runs the scripts of the page in order, loading the external ones
// at the same time, then tells the page it is loaded. The deferred ones
// run after the others.
func (p *Page) Start() {
	var now, later, async []*scriptJob
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if c.DataAtom == atom.Script && c.Namespace == "" {
				if j := p.job(c, true); j != nil {
					switch {
					case j.module && hasAttr(c, "async"):
						async = append(async, j)
					case j.module || j.src != "" && hasAttr(c, "defer") && !hasAttr(c, "async"):
						later = append(later, j)
					default:
						now = append(now, j)
					}
				}
				continue
			}
			if c.DataAtom == atom.Template && c.Namespace == "" {
				continue
			}
			walk(c)
		}
	}
	walk(p.doc.Root)
	p.startFrames(p.doc.Root)
	jobs := append(now, later...)
	p.setReadyState("loading")
	for _, j := range jobs {
		if !j.ready {
			p.load(j, func() { p.advance(jobs) })
		}
	}
	p.advance(jobs)
	for _, j := range async {
		p.load(j, func() { p.execute(j) })
	}
}

// advance runs the scripts that are next and loaded.
func (p *Page) advance(jobs []*scriptJob) {
	for len(jobs) > 0 && p.ran < len(jobs) {
		j := jobs[p.ran]
		if !j.ready {
			return
		}
		p.ran++
		p.execute(j)
		if p.closed {
			return
		}
	}
	if !p.loaded {
		p.loaded = true
		p.setReadyState("interactive")
		p.fire("DOMContentLoaded", false)
		p.fireLoad() // when the frames loaded

	}
}

// fire dispatches an event at the document, or the window with win.
func (p *Page) fire(typ string, win bool) {
	p.run(typ, func() error {
		target := p.wrap(p.doc.Root)
		if win {
			target = p.vm.GlobalObject()
		}
		_, err := p.dispatch(goja.Undefined(), target, p.vm.ToValue(typ), goja.Undefined())
		return err
	})
}

func (p *Page) setReadyState(s string) {
	p.vm.Set("__readyState", s)
}

// job returns what is to run for a script element, or nil when it does
// not run: it ran already, or it is not JavaScript. Without modules, as in
// frames, the scripts for browsers without modules run instead of them.
func (p *Page) job(n *html.Node, modules bool) *scriptJob {
	if p.started[n] {
		return nil
	}
	t := strings.ToLower(strings.TrimSpace(attrVal(n, "type")))
	module := false
	switch t {
	case "", "text/javascript", "application/javascript", "application/x-javascript", "text/ecmascript", "application/ecmascript", "text/jscript", "text/livescript":
		if modules && hasAttr(n, "nomodule") {
			return nil
		}
	case "module":
		if !modules {
			return nil
		}
		module = true
	case "importmap":
		if modules {
			p.started[n] = true
			p.addImportMap(textContent(n))
		}
		return nil
	default:
		return nil
	}
	if l := strings.ToLower(attrVal(n, "language")); t == "" && l != "" && !strings.HasPrefix(l, "javascript") {
		return nil
	}
	src := attrVal(n, "src")
	if src == "" && hasAttr(n, "src") {
		return nil // an empty src runs nothing
	}
	if src == "" && !hasAttr(n, "src") && childText(n) == "" {
		return nil // runs once it gets text, see childrenChanged
	}
	p.started[n] = true
	if src == "" {
		return &scriptJob{n: n, code: childText(n), ready: !module, ok: true, module: module}
	}
	u := p.doc.Resolve(src)
	return &scriptJob{n: n, src: u, module: module}
}

// load loads an external script, then calls then on the thread of the page.
func (p *Page) load(j *scriptJob, then func()) {
	if j.module {
		p.loadModuleJob(j, then)
		return
	}
	p.pending++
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
		resp, data, err := p.fetchScript(ctx, j)
		code, ok := "", err == nil && resp != nil
		if ok {
			ct := resp.Header.Get("Content-Type")
			if resp.Type == fetch.TypeOpaque && resp.Charset() != "" {
				ct = resp.ContentType + "; charset=" + resp.Charset()
			}
			code = decodeText(data, ct)
		} else {
			slog.Info("script", "url", j.src, "err", err)
		}
		p.post(func() {
			p.pending--
			j.code, j.ok, j.ready = code, ok, true
			then()
		})
	}()
}

// execute runs a script and fires load or error at its element.
func (p *Page) execute(j *scriptJob) {
	if !j.ok {
		p.Dispatch(j.n, "error", nil)
		return
	}
	if j.module {
		p.evaluate(j.mod, func(error) {})
		if j.src != "" {
			p.Dispatch(j.n, "load", nil)
		}
		return
	}
	name, base := j.src, j.src
	if name == "" {
		name, base = p.doc.URL, p.doc.BaseURL()
	}
	old := p.current
	p.current = j.n
	p.run("script "+name, func() error {
		prog, err := compileScript(name, j.code, base)
		if err != nil {
			return err
		}
		_, err = p.vm.RunProgram(prog)
		return err
	})
	p.current = old
	p.insertWritten(j.n)
	if j.src != "" {
		p.Dispatch(j.n, "load", nil)
	}
}

// compileScript compiles a classic script; syntax that goja lacks is
// lowered first.
func compileScript(name, code, base string) (*goja.Program, error) {
	prog, err := goja.Compile(name, code, false)
	if err == nil {
		return prog, nil
	}
	lowered, lerr := lowerScript(code, base)
	if lerr != nil {
		return nil, err
	}
	if prog, lerr := goja.Compile(name, lowered, false); lerr == nil {
		return prog, nil
	}
	return nil, err
}

// inserted runs a script element that a script put in the document.
func (p *Page) inserted(n *html.Node) {
	j := p.job(n, true)
	if j == nil {
		return
	}
	if j.ready {
		p.execute(j)
		return
	}
	p.load(j, func() { p.execute(j) })
}

// write is document.write: while a script of the page runs, the markup goes
// after it; later it goes at the end of the body.
func (p *Page) write(s string) {
	if p.current != nil && p.current.Parent != nil {
		p.written[p.current] += s
		return
	}
	body := p.body()
	if body == nil {
		return
	}
	kids := p.parseFragment(s, body)
	for _, k := range kids {
		p.insertChild(body, k, nil)
	}
	p.changed()
	p.adopted(kids)
}

// insertWritten puts what a script wrote after it.
func (p *Page) insertWritten(n *html.Node) {
	s, ok := p.written[n]
	if !ok {
		return
	}
	delete(p.written, n)
	if n.Parent == nil {
		return
	}
	parent, next := n.Parent, n.NextSibling
	if parent.Type == html.ElementNode && parent.DataAtom == atom.Head && parent.Namespace == "" {
		// The body starts here: what may be in the head stays after the
		// script, the rest goes at the start of the body.
		body := p.body()
		var first *html.Node
		if body != nil {
			first = body.FirstChild
		}
		kids := p.parseFragment(s, body)
		for _, k := range kids {
			if k.Type == html.ElementNode && headElement(k.DataAtom) || body == nil {
				p.insertChild(parent, k, next)
			} else if k.Type != html.TextNode || strings.TrimSpace(k.Data) != "" || first != nil {
				p.insertChild(body, k, first)
			}
		}
		p.changed()
		p.adopted(kids)
		return
	}
	kids := p.parseFragment(s, parent)
	for _, k := range kids {
		p.insertChild(parent, k, next)
	}
	p.changed()
	p.adopted(kids)
}

func headElement(a atom.Atom) bool {
	switch a {
	case atom.Script, atom.Style, atom.Link, atom.Meta, atom.Title, atom.Base, atom.Noscript, atom.Template:
		return true
	}
	return false
}

func (p *Page) body() *html.Node {
	for h := p.doc.Root.FirstChild; h != nil; h = h.NextSibling {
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

// log writes what console writes.
func (p *Page) log(level, msg string) {
	if len(msg) > 2000 {
		msg = msg[:2000] + "…"
	}
	switch level {
	case "error":
		slog.Info("console.error", "msg", msg, "url", p.doc.URL)
	case "warn":
		slog.Info("console.warn", "msg", msg, "url", p.doc.URL)
	default:
		slog.Debug("console", "msg", msg, "url", p.doc.URL)
	}
}

// installTimers adds setTimeout and its kind.
func (p *Page) installTimers(n *goja.Object) {
	vm := p.vm
	// A timer that has not run yet: when it is due, and the order it was
	// set in. A timer runs after those that are due no later and were set
	// before it, as HTML says, which timers of Go that fire at once do not
	// keep to.
	type dueTimer struct {
		at    time.Time
		seq   int
		run   func()
		level int // its timer nesting level
	}
	due := map[int]*dueTimer{}
	seq := 0
	level := 0 // the timer nesting level of the timer task that runs
	before := func(a, b *dueTimer) bool {
		return a.at.Before(b.at) || a.at.Equal(b.at) && a.seq < b.seq
	}
	var fire func(id int)
	fire = func(id int) {
		t := due[id]
		if t == nil {
			return
		}
		if p.paused > 0 {
			// It goes on when the dialog is answered, see modal.
			p.later = append(p.later, func() { fire(id) })
			return
		}
		var ids []int
		for k, o := range due {
			if k == id || !before(t, o) {
				ids = append(ids, k)
			}
		}
		slices.SortFunc(ids, func(a, b int) int {
			if before(due[a], due[b]) {
				return -1
			}
			return 1
		})
		for _, k := range ids {
			if o := due[k]; o != nil && p.paused == 0 {
				o.run()
			}
		}
	}
	arm := func(id int, t *dueTimer, d time.Duration) {
		seq++
		t.at, t.seq = time.Now().Add(d), seq
		due[id] = t
		if old := p.timers[id]; old != nil {
			old.Stop()
		}
		p.timers[id] = time.AfterFunc(d, func() { p.post(func() { fire(id) }) })
	}
	add := func(c goja.FunctionCall, repeat bool) goja.Value {
		f, ok := goja.AssertFunction(c.Argument(0))
		if !ok {
			code := c.Argument(0).String()
			f = func(goja.Value, ...goja.Value) (goja.Value, error) { return vm.RunString(code) }
		}
		// The timeout is a long of WebIDL; past a nesting level of 5 it is
		// at least 4 ms.
		ms := int64(int32(uint32(int64(toLong(c.Argument(1))))))
		if ms < 0 {
			ms = 0
		}
		args := append([]goja.Value(nil), c.Arguments[min(2, len(c.Arguments)):]...)
		p.nextID++
		id := p.nextID
		t := &dueTimer{level: level + 1}
		var run func()
		run = func() {
			if due[id] != t {
				return
			}
			delete(due, id)
			if !repeat {
				delete(p.timers, id)
			}
			old := level
			level = t.level
			p.run("timer", func() error {
				_, err := f(vm.GlobalObject(), args...)
				return err
			})
			level = old
			if _, live := p.timers[id]; live && repeat {
				t.level++
				arm(id, t, timerDelay(ms, t.level))
			}
		}
		t.run = run
		arm(id, t, timerDelay(ms, t.level))
		return vm.ToValue(id)
	}
	clear := func(c goja.FunctionCall) goja.Value {
		id := int(c.Argument(0).ToInteger())
		if t := p.timers[id]; t != nil {
			t.Stop()
			delete(p.timers, id)
		}
		delete(due, id)
		return goja.Undefined()
	}
	n.Set("setTimeout", func(c goja.FunctionCall) goja.Value { return add(c, false) })
	n.Set("setInterval", func(c goja.FunctionCall) goja.Value { return add(c, true) })
	n.Set("clearTimer", clear)
	// microtask runs a microtask, in which no timer task runs.
	n.Set("microtask", func(c goja.FunctionCall) goja.Value {
		f, _ := goja.AssertFunction(c.Argument(0))
		old := level
		level = 0
		defer func() { level = old }()
		v, err := f(goja.Undefined())
		if err != nil {
			panic(err)
		}
		return v
	})
	start := time.Now()
	n.Set("now", func(goja.FunctionCall) goja.Value {
		return vm.ToValue(float64(time.Since(start).Microseconds()) / 1000)
	})
}

// timerDelay is the delay of a timer of ms milliseconds at a nesting
// level: at least 4 ms past level 5, as HTML clamps it.
func timerDelay(ms int64, level int) time.Duration {
	if level > 5 && ms < 4 {
		ms = 4
	}
	return time.Duration(ms) * time.Millisecond
}

// toLong converts a value as WebIDL converts it to a long, without the
// wrapping into 32 bits.
func toLong(v goja.Value) float64 {
	if v == nil || goja.IsUndefined(v) {
		return 0
	}
	f := v.ToFloat()
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	f = math.Trunc(f)
	return math.Mod(f, 1<<32)
}

func attrVal(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k && a.Namespace == "" {
			return a.Val
		}
	}
	return ""
}

// childText joins the text nodes that are children of n: the source of a
// script.
func childText(n *html.Node) string {
	var b strings.Builder
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		if k.Type == html.TextNode {
			b.WriteString(k.Data)
		}
	}
	return b.String()
}

func hasAttr(n *html.Node, k string) bool {
	for _, a := range n.Attr {
		if a.Key == k && a.Namespace == "" {
			return true
		}
	}
	return false
}

// decodeText decodes a script or the text of a response: in the charset
// of its type, else UTF-8, as browsers do, not the sniffing of HTML that
// takes text with ASCII at its start for windows-1252.
func decodeText(data []byte, contentType string) string {
	return textenc.Decode(data, fetch.ResourceCharset(data, contentType, "UTF-8"))
}

// fetchScript loads a classic script: a no-cors request, or a CORS
// request when the element has a crossorigin attribute, which then fails
// when the server does not allow it.
func (p *Page) fetchScript(ctx context.Context, j *scriptJob) (*fetch.Response, []byte, error) {
	req := fetch.Request{URL: j.src, Referer: p.doc.URL, Accept: "*/*", Origin: origin(p.doc.URL), Mode: fetch.ModeNoCORS, Credentials: fetch.CredentialsSameOrigin}
	switch crossOrigin(j.n) {
	case "anonymous":
		req.Mode = fetch.ModeCORS
	case "use-credentials":
		req.Mode, req.Credentials = fetch.ModeCORS, fetch.CredentialsInclude
	}
	resp, err := p.client.Fetch(ctx, req)
	if err != nil {
		return nil, nil, err
	}
	data, err := fetch.ReadAll(resp, maxScript)
	status := resp.Status
	if resp.Type == fetch.TypeOpaque {
		status = resp.InternalStatus
	}
	if err == nil && status >= 400 {
		err = fmt.Errorf("the server answered %d", status)
	}
	return resp, data, err
}
