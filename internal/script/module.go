package script

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/textenc"
)

// The states of a module.
const (
	modFetching = iota
	modFetched
	modFailed // to fetch or to parse
	modEvaluating
	modDone
)

// module is an ES module of the page, which goja runs as a function that
// esbuild made of it, see transformModule. A module runs once per URL.
type module struct {
	key  string // see modDep.key
	url  string // its import.meta.url
	base string // what its imports are relative to
	typ  string // see modDep
	// The integrity metadata that its response must match.
	integrity string

	// It failed to fetch, or else its error is what is reported for it:
	// a SyntaxError or TypeError made of err once asked for.
	fetchFail bool
	parseVal  goja.Value

	state   int
	err     error
	errVal  goja.Value // what its evaluation threw
	code    string
	// The program of code, compiled while it was fetched, or else nil.
	prog    *goja.Program
	progErr error
	deps    []modDep
	depMods []*module // the modules of deps, once the graph is loaded
	// The keys of the modules of its specifiers, and what it imports and
	// exports, see linkErr.
	specKeys map[string]string
	exports  *modExports
	ns      *goja.Object // its namespace, made before it runs
	fetched []func()     // wait for it to be fetched
	settled []func(error)
	onStack bool // it is being evaluated, before an await
}

// moduleFor returns the module of an import, which starts to load when it
// is new.
func (p *Page) moduleFor(d modDep) *module {
	return p.moduleWith(d, "")
}

// moduleWith is moduleFor for the module of a script element, whose
// response must match its integrity metadata.
func (p *Page) moduleWith(d modDep, integrity string) *module {
	if m := p.modules[d.key()]; m != nil {
		return m
	}
	m := p.newModule(d.key(), d.url)
	m.typ = d.typ
	m.integrity = integrity
	p.fetchModule(m)
	return m
}

func (p *Page) newModule(key, u string) *module {
	ns := p.vm.NewObject()
	ns.SetPrototype(nil)
	ns.DefineDataPropertySymbol(goja.SymToStringTag, p.vm.ToValue("Module"), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	m := &module{key: key, url: u, base: u, ns: ns}
	if p.modules == nil {
		p.modules = map[string]*module{}
	}
	p.modules[key] = m
	return m
}

// fetchModule loads a module and makes it ready to run, in the
// background.
func (p *Page) fetchModule(m *module) {
	p.pending++
	imports := p.imports
	key, u := m.key, m.url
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
		accept := "*/*"
		switch m.typ {
		case "json":
			accept = "application/json,*/*;q=0.5"
		case "css":
			accept = "text/css,*/*;q=0.1"
		case "text":
			accept = "text/plain,*/*;q=0.5"
		}
		a := p.send(ctx, request{Method: "GET", URL: m.url, Credentials: "same-origin", Headers: [][]string{{"Accept", accept}}}, nil)
		var code string
		var deps []modDep
		var specKeys map[string]string
		var exports *modExports
		err := a.err
		final := m.url
		if err == nil && (a.status < 200 || a.status > 299) {
			err = fmt.Errorf("the server answered %d", a.status)
		}
		ct := ""
		if err == nil {
			for _, h := range a.headers {
				if h[0] == "content-type" {
					ct = h[1]
				}
			}
			if !moduleMIME(m.typ, ct) {
				err = fmt.Errorf("a %s module is not served as %q", m.typ, ct)
			} else if !integrityOK(m.integrity, a.body) {
				err = errors.New("the response does not match the integrity metadata")
			}
		}
		fetchFail := err != nil
		if err == nil {
			if a.url != "" {
				final = a.url
			}
			// Modules are UTF-8, whatever their type says.
			code = textenc.DecodeUTF8(a.body, true)
			if m.typ == "" {
				src := code
				if exports, err = parseExports(src); err == nil {
					code, deps, specKeys, err = transformModule(src, final, imports)
				}
			}
		}
		// The program is compiled here too, away from the thread of the
		// page; it does not depend on the runtime that runs it.
		var prog *goja.Program
		var progErr error
		if err == nil && m.typ == "" {
			name := u
			if key == u {
				name = final
			}
			prog, progErr = compileModule(name, code)
		}
		p.post(func() {
			p.pending--
			m.fetchFail = fetchFail
			m.prog, m.progErr = prog, progErr
			m.specKeys, m.exports = specKeys, exports
			p.prepared(m, final, code, deps, err)
		})
	}()
}

// moduleMIME reports whether a module of a type may have the MIME type
// of a Content-Type: a JavaScript one, JSON, CSS, or any for text.
func moduleMIME(typ, ct string) bool {
	essence, _, _ := strings.Cut(ct, ";")
	essence = asciiLower(strings.Trim(essence, htmlSpace))
	switch typ {
	case "json":
		if essence == "application/json" || essence == "text/json" {
			return true
		}
		// A subtype that ends in +json.
		t, sub, ok := strings.Cut(essence, "/")
		return ok && httpToken(t) && httpToken(sub) && strings.HasSuffix(sub, "+json")
	case "css":
		return essence == "text/css"
	case "text":
		return true
	}
	switch essence {
	case "application/ecmascript", "application/javascript", "application/x-ecmascript", "application/x-javascript",
		"text/ecmascript", "text/javascript", "text/javascript1.0", "text/javascript1.1", "text/javascript1.2",
		"text/javascript1.3", "text/javascript1.4", "text/javascript1.5", "text/jscript", "text/livescript",
		"text/x-ecmascript", "text/x-javascript":
		return true
	}
	return false
}

// httpToken reports whether s is a token of HTTP, as the types of MIME
// types are.
func httpToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= ' ' || c >= 0x7f || strings.IndexByte("\"(),/:;<=>?@[\\]{}", c) >= 0 {
			return false
		}
	}
	return true
}

// inlineModule makes the module of a script element without src.
func (p *Page) inlineModule(src string) *module {
	p.inlineN++
	m := p.newModule("inline:"+strconv.Itoa(p.inlineN), p.doc.URL)
	base := p.doc.BaseURL()
	m.base = base
	// It is made at once, so that inline modules are ready in the order
	// they came, and taken in a task.
	exports, err := parseExports(src)
	var code string
	var deps []modDep
	var specKeys map[string]string
	if err == nil {
		code, deps, specKeys, err = transformModule(src, base, p.imports)
	}
	m.specKeys, m.exports = specKeys, exports
	p.pending++
	p.post(func() {
		p.pending--
		p.prepared(m, base, code, deps, err)
	})
	return m
}

// prepared takes a module that loaded, and loads what it imports.
func (p *Page) prepared(m *module, base, code string, deps []modDep, err error) {
	if m.key == m.url {
		m.url, m.base = base, base
	}
	m.code, m.deps, m.err = code, deps, err
	m.state = modFetched
	if err != nil {
		m.state = modFailed
		slog.Info("module", "url", m.url, "err", err)
	}
	if m.fetchFail && p.modules[m.key] == m {
		// A module that failed to fetch is fetched again when it is next
		// imported; those that wait for it now share the failure.
		delete(p.modules, m.key)
	}
	f := m.fetched
	m.fetched = nil
	for _, f := range f {
		f()
	}
}

// loadGraph calls then once a module and all it imports are fetched.
func (p *Page) loadGraph(root *module, then func()) {
	seen := map[*module]bool{}
	waiting := 0
	var visit func(m *module)
	visit = func(m *module) {
		if seen[m] {
			return
		}
		seen[m] = true
		waiting++
		got := func() {
			m.depMods = make([]*module, len(m.deps))
			for i, d := range m.deps {
				m.depMods[i] = p.moduleFor(d)
			}
			for _, dm := range m.depMods {
				visit(dm)
			}
			waiting--
			if waiting == 0 {
				then()
			}
		}
		if m.state == modFetching {
			m.fetched = append(m.fetched, got)
		} else {
			got()
		}
	}
	visit(root)
}

// graphErr returns why a module or one it imports cannot run: a module
// that failed to fetch, which counts first, or else the first that does
// not parse; nil when none.
func (p *Page) graphErr(root *module) *module {
	seen := map[*module]bool{}
	var parse *module
	var walk func(m *module) *module
	walk = func(m *module) *module {
		if seen[m] {
			return nil
		}
		seen[m] = true
		if m.state == modFailed {
			if m.fetchFail {
				return m
			}
			if parse == nil {
				parse = m
			}
			return nil
		}
		for _, dm := range m.depMods {
			if f := walk(dm); f != nil {
				return f
			}
		}
		return nil
	}
	if f := walk(root); f != nil {
		return f
	}
	return parse
}

// moduleErrValue is the error that is reported for a module that failed
// to parse or link, the same object each time.
func (p *Page) moduleErrValue(m *module) goja.Value {
	if m.parseVal != nil {
		return m.parseVal
	}
	name, msg := "SyntaxError", fmt.Sprint(m.err)
	var me *moduleError
	if errors.As(m.err, &me) {
		name, msg = me.name, me.msg
	}
	if ctor, ok := goja.AssertConstructor(p.vm.Get(name)); ok {
		if v, err := ctor(nil, p.vm.ToValue(msg)); err == nil {
			m.parseVal = v
			return v
		}
	}
	m.parseVal = p.vm.ToValue(msg)
	return m.parseVal
}

// newError makes an error of the constructor of a name.
func (p *Page) newError(name, msg string) goja.Value {
	if ctor, ok := goja.AssertConstructor(p.vm.Get(name)); ok {
		if v, err := ctor(nil, p.vm.ToValue(msg)); err == nil {
			return v
		}
	}
	return p.vm.ToValue(msg)
}

// failValue is what a module threw when it ran, or an Error of err.
func (p *Page) failValue(m *module, err error) goja.Value {
	if m.errVal != nil {
		return m.errVal
	}
	if ctor, ok := goja.AssertConstructor(p.vm.Get("Error")); ok {
		if v, e := ctor(nil, p.vm.ToValue(fmt.Sprint(err))); e == nil {
			m.errVal = v
			return v
		}
	}
	return p.vm.ToValue(fmt.Sprint(err))
}

// evaluate runs a module after what it imports, then calls done. That is
// at once, unless one of them awaits at its top level.
func (p *Page) evaluate(m *module, done func(error)) {
	switch m.state {
	case modFailed, modDone:
		done(m.err)
		return
	case modEvaluating:
		if m.onStack {
			done(nil) // a cycle
		} else {
			m.settled = append(m.settled, done)
		}
		return
	}
	m.state = modEvaluating
	m.settled = append(m.settled, done)
	finish := func(err error) {
		m.state, m.err = modDone, err
		s := m.settled
		m.settled = nil
		for _, f := range s {
			f(err)
		}
	}
	// The imports run in order; one that awaits does not hold up the
	// next, only the module itself, which runs once all are done.
	pending, failed := 1, false
	settle := func(d *module, err error) {
		if failed {
			return
		}
		if err != nil {
			failed = true
			if d != nil {
				m.errVal = d.errVal
			}
			finish(err)
			return
		}
		pending--
		if pending == 0 {
			p.runModule(m, finish)
		}
	}
	m.onStack = true
	for _, d := range m.depMods {
		if failed {
			break
		}
		pending++
		p.evaluate(d, func(err error) { settle(d, err) })
	}
	m.onStack = false
	settle(nil, nil)
}

// compileModule compiles the code of a module, see moduleWrapper. It may be
// called on any goroutine.
func compileModule(name, code string) (*goja.Program, error) {
	return goja.Compile(name, moduleWrapper+code+"\n})", true)
}

// moduleWrapper is what turns the code of a module into a function.
const moduleWrapper = "(async function (__w4w_meta, __w4w_dep, __w4w_toESM, __w4w_done) { 'use strict';\n"

// runModule runs the code of a module, whose imports ran.
func (p *Page) runModule(m *module, finish func(error)) {
	vm := p.vm
	if m.typ != "" {
		var failed error
		p.run("module "+m.url, func() error {
			var v goja.Value
			var err error
			switch m.typ {
			case "json":
				parse, _ := goja.AssertFunction(vm.Get("JSON").ToObject(vm).Get("parse"))
				v, err = parse(goja.Undefined(), vm.ToValue(m.code))
			case "css":
				// A constructed style sheet with the text.
				var sheet *goja.Object
				if ctor, ok := goja.AssertConstructor(vm.Get("CSSStyleSheet")); ok {
					opts := vm.NewObject()
					opts.Set("baseURL", m.url) // its URLs are relative to it
					sheet, err = ctor(nil, opts)
				} else {
					err = errors.New("no CSSStyleSheet")
				}
				if err == nil {
					replace, _ := goja.AssertFunction(sheet.Get("replaceSync"))
					if replace == nil {
						err = errors.New("no replaceSync")
					} else if _, err = replace(sheet, vm.ToValue(m.code)); err == nil {
						v = sheet
					}
				}
			default:
				v = vm.ToValue(m.code)
			}
			if err != nil {
				failed = err
				var ex *goja.Exception
				if errors.As(err, &ex) {
					m.errVal = ex.Value()
				}
				return nil // reported by the script that runs it
			}
			m.ns.Set("default", v)
			return nil
		})
		finish(failed)
		return
	}
	var result goja.Value
	var failed error
	p.run("module "+m.url, func() (err error) {
		defer func() {
			if err != nil {
				failed = err
				var ex *goja.Exception
				if errors.As(err, &ex) {
					m.errVal = ex.Value()
				}
			}
		}()
		prog, err := m.prog, m.progErr
		if prog == nil && err == nil {
			prog, err = compileModule(m.url, m.code)
		}
		if err != nil {
			return err
		}
		v, err := vm.RunProgram(prog)
		if err != nil {
			return err
		}
		fn, ok := goja.AssertFunction(v)
		if !ok {
			return errors.New("not a function")
		}
		meta := vm.NewObject()
		meta.Set("url", m.url)
		meta.Set("resolve", func(c goja.FunctionCall) goja.Value {
			u, err := p.imports.resolve(c.Argument(0).String(), m.base)
			if err != nil {
				panic(vm.NewTypeError(err.Error()))
			}
			return vm.ToValue(u)
		})
		dep := func(c goja.FunctionCall) goja.Value {
			key := c.Argument(0).String()
			for i, d := range m.deps {
				if d.key() == key && i < len(m.depMods) {
					return m.depMods[i].ns
				}
			}
			if d := p.modules[key]; d != nil {
				return d.ns
			}
			return goja.Undefined()
		}
		same := func(c goja.FunctionCall) goja.Value { return c.Argument(0) }
		fill := func(c goja.FunctionCall) goja.Value {
			p.fillNamespace(m.ns, c.Argument(0).ToObject(vm))
			return goja.Undefined()
		}
		result, err = fn(goja.Undefined(), meta, vm.ToValue(dep), vm.ToValue(same), vm.ToValue(fill))
		if err != nil {
			failed = err
			var ex *goja.Exception
			if errors.As(err, &ex) {
				m.errVal = ex.Value()
			}
			return nil // reported by the script that runs it
		}
		return nil
	})
	if failed != nil || result == nil {
		if failed == nil {
			failed = errors.New("the module did not run")
		}
		finish(failed)
		return
	}
	pr, ok := result.Export().(*goja.Promise)
	if !ok {
		finish(nil)
		return
	}
	switch pr.State() {
	case goja.PromiseStateFulfilled:
		finish(nil)
		return
	case goja.PromiseStateRejected:
		m.errVal = pr.Result()
		err := fmt.Errorf("%s", pr.Result())
		slog.Info("script", "in", "module "+m.url, "err", err, "url", p.doc.URL)
		finish(err)
		return
	}
	// It awaits at its top level.
	p.run("module "+m.url, func() error {
		then, _ := goja.AssertFunction(result.ToObject(vm).Get("then"))
		if then == nil {
			finish(nil)
			return nil
		}
		_, err := then(result, vm.ToValue(func(goja.FunctionCall) goja.Value {
			finish(nil)
			return goja.Undefined()
		}), vm.ToValue(func(c goja.FunctionCall) goja.Value {
			m.errVal = c.Argument(0)
			err := fmt.Errorf("%s", c.Argument(0))
			slog.Info("script", "in", "module "+m.url, "err", err, "url", p.doc.URL)
			finish(err)
			return goja.Undefined()
		}))
		return err
	})
}

// fillNamespace makes the namespace of a module show the exports that its
// code made, live. It is called again for the exports added since.
func (p *Page) fillNamespace(ns, from *goja.Object) {
	have := map[string]bool{"__esModule": true}
	for _, k := range ns.GetOwnPropertyNames() {
		have[k] = true
	}
	for _, k := range from.GetOwnPropertyNames() {
		if have[k] {
			continue
		}
		k := k
		get := p.vm.ToValue(func(goja.FunctionCall) goja.Value { return from.Get(k) })
		ns.DefineAccessorProperty(k, get, nil, goja.FLAG_FALSE, goja.FLAG_TRUE)
	}
}

// errAlreadyFailed is an error whose promise was rejected already.
var errAlreadyFailed = errors.New("rejected")

// installModules adds what dynamic imports call.
func (p *Page) installModules() {
	vm := p.vm
	vm.Set("__w4w_import", func(c goja.FunctionCall) goja.Value {
		promise, resolve, reject := vm.NewPromise()
		fail := func(v goja.Value, err error) {
			if v == nil {
				v = vm.NewTypeError(err.Error())
			}
			reject(v)
		}
		base, specV := c.Argument(0).String(), c.Argument(1)
		var spec string
		var with map[string]string
		err := func() (err error) {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("%v", r)
					if ex, ok := r.(*goja.Exception); ok {
						fail(ex.Value(), nil)
						err = errAlreadyFailed
					}
				}
			}()
			spec = specV.String()
			opts := c.Argument(2)
			if goja.IsUndefined(opts) {
				return nil
			}
			o, ok := opts.(*goja.Object)
			if !ok {
				return errors.New("the options of import() are not an object")
			}
			w := o.Get("with")
			if w == nil || goja.IsUndefined(w) {
				return nil
			}
			wo, ok := w.(*goja.Object)
			if !ok {
				return errors.New("the import attributes are not an object")
			}
			with = map[string]string{}
			for _, k := range wo.Keys() {
				v := wo.Get(k)
				if _, isStr := v.Export().(string); !isStr {
					return errors.New("an import attribute is not a string")
				}
				with[k] = v.String()
			}
			return nil
		}()
		if err == errAlreadyFailed {
			return vm.ToValue(promise)
		}
		if err != nil {
			fail(nil, err)
			return vm.ToValue(promise)
		}
		u, err := p.imports.resolve(spec, base)
		if err != nil {
			fail(nil, err)
			return vm.ToValue(promise)
		}
		typ, err := importAttributes(with)
		if err != nil {
			fail(nil, err)
			return vm.ToValue(promise)
		}
		m := p.moduleFor(modDep{url: u, typ: typ})
		p.loadGraph(m, func() {
			p.run("import "+u, func() error {
				if f := p.graphErr(m); f != nil {
					if f.fetchFail {
						fail(nil, fmt.Errorf("%s: %v", f.url, f.err))
					} else {
						fail(p.moduleErrValue(f), nil)
					}
					return nil
				}
				if msg := p.linkErr(m); msg != "" {
					fail(p.newError("SyntaxError", msg), nil)
					return nil
				}
				p.evaluate(m, func(err error) {
					if err != nil {
						fail(p.failValue(m, err), err)
						return
					}
					resolve(m.ns)
				})
				return nil
			})
		})
		return vm.ToValue(promise)
	})
}

// addImportMap adds the import map of a script element.
func (p *Page) addImportMap(text string) {
	m, err := p.imports.merge(text, p.doc.BaseURL())
	if err != nil {
		slog.Info("import map", "err", err, "url", p.doc.URL)
		return
	}
	p.imports = m
}

// loadModuleJob loads the module of a script element and all it imports.
func (p *Page) loadModuleJob(j *scriptJob, then func()) {
	if j.mod == nil {
		if j.src == "" {
			j.mod = p.inlineModule(j.code)
		} else {
			j.mod = p.moduleWith(modDep{url: j.src}, attrVal(j.n, "integrity"))
		}
	}
	p.loadGraph(j.mod, func() {
		f := p.graphErr(j.mod)
		j.ok, j.ready = f == nil || !f.fetchFail, true
		if f != nil && !f.fetchFail {
			j.parseErr = p.moduleErrValue(f)
		} else if f == nil {
			if msg := p.linkErr(j.mod); msg != "" {
				j.parseErr = p.newError("SyntaxError", msg)
			}
		}
		then()
	})
}
