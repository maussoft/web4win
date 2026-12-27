package script

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/textenc"
	"github.com/maussoft/web4win/internal/weburl"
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
	// The encoding of an external classic script whose response does
	// not say: its charset attribute, else that of its document.
	charset string
	base    string // of an inline script, when it was prepared
	// A module, deferred unless async; ready once all it imports is.
	module bool
	mod    *module
	// What is reported for a module that does not parse or link.
	parseErr goja.Value
}

// Start runs the scripts of the page in order, loading the external ones
// at the same time, then tells the page it is loaded. The deferred ones
// run after the others.
func (p *Page) Start() {
	if p.reparse() {
		p.startParsing()
		return
	}
	var now, later, async []*scriptJob
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if isScript(c) {
				p.setForceAsync(c, false)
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
	if s == p.readyState {
		return // it fires readystatechange only when it changes
	}
	p.readyState = s
	p.vm.Set("__readyState", s)
}

// job returns what is to run for a script element, or nil when it does
// not run: it ran already, or it is not JavaScript. Without modules, as in
// frames, the scripts for browsers without modules run instead of them.
func (p *Page) job(n *html.Node, modules bool) *scriptJob {
	if p.started[n] {
		return nil
	}
	module := false
	svg := n.Namespace == "svg"
	switch scriptType(n) {
	case "classic":
		if svg {
			break
		}
		if modules && hasAttr(n, "nomodule") {
			return nil
		}
		if hasAttr(n, "for") && hasAttr(n, "event") {
			// Only a script for the load event of the window runs.
			f := strings.Trim(attrVal(n, "for"), htmlSpace)
			e := strings.Trim(attrVal(n, "event"), htmlSpace)
			if !asciiEqualFold(f, "window") || !asciiEqualFold(e, "onload") && !asciiEqualFold(e, "onload()") {
				return nil
			}
		}
	case "module":
		if !modules || svg {
			return nil
		}
		module = true
	case "importmap":
		if svg {
			return nil
		}
		if modules {
			p.started[n] = true
			p.addImportMap(textContent(n))
		}
		return nil
	default:
		return nil
	}
	src, u := scriptSrc(n), ""
	if hasScriptSrc(n) {
		var ok bool
		base := p.baseURL()
		if p.docOf(n) != p.doc.Root {
			base = p.baseURLOf(n)
		}
		if u, ok = weburl.ParseRef(src, base); src == "" || !ok {
			// An empty or invalid src runs nothing, and the element hears
			// of the error in a task.
			p.started[n] = true
			p.post(func() { p.Dispatch(n, "error", nil) })
			return nil
		}
	}
	if !hasScriptSrc(n) && childText(n) == "" {
		return nil // runs once it gets text, see childrenChanged
	}
	p.started[n] = true
	if !hasScriptSrc(n) {
		// An inline script has the base URL of when it was prepared.
		return &scriptJob{n: n, code: childText(n), ready: !module, ok: true, module: module, base: p.baseURL()}
	}
	cs, ok := textenc.Lookup(attrVal(n, "charset"))
	if !ok {
		cs = p.doc.Charset
	}
	return &scriptJob{n: n, src: u, module: module, charset: cs}
}

// isScript reports whether n is a script element of HTML or SVG.
func isScript(n *html.Node) bool {
	return n.Type == html.ElementNode && (n.DataAtom == atom.Script && n.Namespace == "" || n.Namespace == "svg" && n.Data == "script")
}

// scriptSrc is the URL of the script of an element, as it is written: its
// src, or for SVG its href or else xlink:href.
func scriptSrc(n *html.Node) string {
	if n.Namespace != "svg" {
		return attrVal(n, "src")
	}
	for _, a := range n.Attr {
		if a.Key == "href" && a.Namespace == "" {
			return a.Val
		}
	}
	for _, a := range n.Attr {
		if a.Key == "href" && (a.Namespace == "xlink" || a.Namespace == "http://www.w3.org/1999/xlink") {
			return a.Val
		}
	}
	return ""
}

// hasScriptSrc reports whether the script of an element is external.
func hasScriptSrc(n *html.Node) bool {
	if n.Namespace != "svg" {
		return hasAttr(n, "src")
	}
	for _, a := range n.Attr {
		if a.Key == "href" && (a.Namespace == "" || a.Namespace == "xlink" || a.Namespace == "http://www.w3.org/1999/xlink") {
			return true
		}
	}
	return false
}

// scriptType is the type of the script of an element, as HTML finds it
// from its type and language attributes: classic, module, importmap, or
// "" for a script that is not run.
func scriptType(n *html.Node) string {
	t, ok := "", false
	for _, a := range n.Attr {
		if a.Key == "type" && a.Namespace == "" {
			t, ok = a.Val, true
		}
	}
	if l := attrVal(n, "language"); !ok && l != "" {
		t = "text/" + l
	} else if !ok || t == "" {
		return "classic"
	}
	// JavaScript types may have whitespace around them, module and
	// importmap not.
	switch raw := asciiLower(t); raw {
	case "module", "importmap":
		return raw
	}
	if ok {
		t = strings.Trim(t, htmlSpace)
	}
	t = asciiLower(t)
	switch t {
	case "application/ecmascript", "application/javascript", "application/x-ecmascript", "application/x-javascript",
		"text/ecmascript", "text/javascript", "text/javascript1.0", "text/javascript1.1", "text/javascript1.2",
		"text/javascript1.3", "text/javascript1.4", "text/javascript1.5", "text/jscript", "text/livescript",
		"text/x-ecmascript", "text/x-javascript":
		return "classic"
	}
	return ""
}

// htmlSpace is the ASCII whitespace of HTML.
const htmlSpace = "\t\n\f\r "

// integrityOK reports whether data matches integrity metadata, as
// Subresource Integrity checks it: one of the digests of its strongest
// algorithm, if it names any it knows.
func integrityOK(metadata string, data []byte) bool {
	digests := map[string][]string{}
	for _, tok := range strings.Fields(metadata) {
		alg, val, ok := strings.Cut(tok, "-")
		if !ok {
			continue
		}
		val, _, _ = strings.Cut(val, "?")
		alg = asciiLower(alg)
		switch alg {
		case "sha256", "sha384", "sha512":
			digests[alg] = append(digests[alg], val)
		}
	}
	var sum []byte
	var want []string
	switch {
	case digests["sha512"] != nil:
		s := sha512.Sum512(data)
		sum, want = s[:], digests["sha512"]
	case digests["sha384"] != nil:
		s := sha512.Sum384(data)
		sum, want = s[:], digests["sha384"]
	case digests["sha256"] != nil:
		s := sha256.Sum256(data)
		sum, want = s[:], digests["sha256"]
	default:
		return true
	}
	got := base64.StdEncoding.EncodeToString(sum)
	for _, w := range want {
		w = strings.NewReplacer("-", "+", "_", "/").Replace(w)
		if strings.TrimRight(w, "=") == strings.TrimRight(got, "=") {
			return true
		}
	}
	return false
}

// asciiEqualFold compares strings with ASCII letters in any case.
func asciiEqualFold(a, b string) bool { return asciiLower(a) == asciiLower(b) }

// load loads an external script, then calls then on the thread of the page.
func (p *Page) load(j *scriptJob, then func()) {
	if !p.docs.fired {
		// The script delays the load event of the window until it ran.
		p.docs.loading++
		next := then
		then = func() {
			next()
			p.frameDone()
		}
	}
	if j.module {
		p.loadModuleJob(j, then)
		return
	}
	p.pending++
	integrity := attrVal(j.n, "integrity")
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
		// An integrity check fails for an opaque response, whose bytes
		// the page may not see.
		code, ok := "", err == nil && resp != nil && integrityOK(integrity, data) && (integrity == "" || resp.Type != fetch.TypeOpaque)
		if ok {
			cs := j.charset
			if cs == "" {
				cs = "UTF-8"
			}
			ct := resp.Header.Get("Content-Type")
			if resp.Type == fetch.TypeOpaque && resp.ContentType != "" {
				ct = resp.ContentType
				if resp.Charset() != "" {
					ct += "; charset=" + resp.Charset()
				}
			}
			code = textenc.Decode(data, fetch.ResourceCharset(data, ct, cs))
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
		if j.parseErr != nil {
			p.report(j.parseErr, nil)
		} else {
			m := j.mod
			p.evaluate(m, func(err error) {
				if err != nil {
					p.report(p.failValue(m, err), nil)
				}
			})
		}
		if j.src != "" {
			p.Dispatch(j.n, "load", nil)
		}
		return
	}
	name, base := j.src, j.src
	if name == "" {
		name, base = p.doc.URL, j.base
		if base == "" {
			base = p.baseURL()
		}
	}
	old, oldBase := p.current, p.scriptBase
	p.current, p.scriptBase = j.n, base
	defer func() { p.scriptBase = oldBase }()
	if j.src != "" {
		// What an external script writes does not open the document.
		p.ignoreWrites[p.doc.Root]++
		defer func() { p.ignoreWrites[p.doc.Root]-- }()
	}
	p.run("script "+name, func() error {
		prog, err := compileScript(name, j.code, base)
		if err != nil {
			return err
		}
		_, err = p.vm.RunProgram(prog)
		return err
	})
	p.current = old
	if j.src != "" {
		p.Dispatch(j.n, "load", nil)
	}
}

// lowerImports turns the import() calls of code that is compiled from a
// string, as by setTimeout or an event handler attribute, into calls that
// goja parses, relative to the base URL of the document.
func (p *Page) lowerImports(code string) string {
	if !strings.Contains(code, "import") {
		return code
	}
	base := p.scriptBase // of the script that runs
	if base == "" {
		base = p.baseURL()
	}
	return rewriteImports(code, base)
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

// setForceAsync sets the force async flag of a script element, which is
// on unless a parser made it.
func (p *Page) setForceAsync(n *html.Node, on bool) {
	if on {
		delete(p.notForceAsync, n)
		return
	}
	if p.notForceAsync == nil {
		p.notForceAsync = map[*html.Node]bool{}
	}
	p.notForceAsync[n] = true
}

// inserted runs a script element that a script put in the document: an
// inline classic script at once, the others once they loaded, those that
// are not async in the order they were put in.
func (p *Page) inserted(n *html.Node) {
	if p.parserScripts[n] {
		return // the parser runs it, at its end tag
	}
	j := p.job(n, true)
	if j == nil {
		return
	}
	if j.ready {
		p.execute(j)
		return
	}
	if hasAttr(n, "async") || !p.notForceAsync[n] {
		p.load(j, func() { p.execute(j) })
		return
	}
	p.inOrder = append(p.inOrder, j)
	p.load(j, p.runInOrder)
}

// runInOrder runs the scripts that run in order that are next and loaded.
func (p *Page) runInOrder() {
	for len(p.inOrder) > 0 && p.inOrder[0].ready && !p.closed {
		j := p.inOrder[0]
		p.inOrder = p.inOrder[1:]
		p.execute(j)
	}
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
			code := p.lowerImports(c.Argument(0).String())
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
	if err == nil && (status < 200 || status >= 300) {
		err = fmt.Errorf("the server answered %d", status)
	}
	return resp, data, err
}
