package script

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/dop251/goja"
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
	json bool

	state   int
	err     error
	errVal  goja.Value // what its evaluation threw
	code    string
	deps    []modDep
	ns      *goja.Object // its namespace, made before it runs
	fetched []func()     // wait for it to be fetched
	settled []func(error)
	onStack bool // it is being evaluated, before an await
}

// moduleFor returns the module of an import, which starts to load when it
// is new.
func (p *Page) moduleFor(d modDep) *module {
	if m := p.modules[d.key()]; m != nil {
		return m
	}
	m := p.newModule(d.key(), d.url)
	m.json = d.json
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
		a := p.send(ctx, request{Method: "GET", URL: m.url, Credentials: "same-origin"}, nil)
		var code string
		var deps []modDep
		err := a.err
		final := m.url
		if err == nil && a.status >= 400 {
			err = fmt.Errorf("the server answered %d", a.status)
		}
		if err == nil {
			if a.url != "" {
				final = a.url
			}
			ct := ""
			for _, h := range a.headers {
				if h[0] == "content-type" {
					ct = h[1]
				}
			}
			code = decodeText(a.body, ct)
			if !m.json {
				code, deps, err = transformModule(code, final, imports)
			}
		}
		p.post(func() {
			p.pending--
			p.prepared(m, final, code, deps, err)
		})
	}()
}

// inlineModule makes the module of a script element without src.
func (p *Page) inlineModule(src string) *module {
	p.inlineN++
	m := p.newModule("inline:"+strconv.Itoa(p.inlineN), p.doc.URL)
	base := p.doc.BaseURL()
	m.base = base
	imports := p.imports
	p.pending++
	go func() {
		code, deps, err := transformModule(src, base, imports)
		p.post(func() {
			p.pending--
			p.prepared(m, base, code, deps, err)
		})
	}()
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
			for _, d := range m.deps {
				visit(p.moduleFor(d))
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

// graphErr returns why a module or one it imports cannot run.
func (p *Page) graphErr(root *module) error {
	seen := map[*module]bool{}
	var walk func(m *module) error
	walk = func(m *module) error {
		if seen[m] {
			return nil
		}
		seen[m] = true
		if m.state == modFailed {
			return fmt.Errorf("%s: %w", m.url, m.err)
		}
		for _, d := range m.deps {
			if dm := p.modules[d.key()]; dm != nil {
				if err := walk(dm); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return walk(root)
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
	var next func(i int)
	next = func(i int) {
		if i < len(m.deps) {
			d := p.modules[m.deps[i].key()]
			p.evaluate(d, func(err error) {
				if err != nil {
					m.errVal = d.errVal
					finish(err)
					return
				}
				next(i + 1)
			})
			return
		}
		p.runModule(m, finish)
	}
	m.onStack = true
	next(0)
	m.onStack = false
}

// moduleWrapper is what turns the code of a module into a function.
const moduleWrapper = "(async function (__w4w_meta, __w4w_dep, __w4w_toESM, __w4w_done) { 'use strict';\n"

// runModule runs the code of a module, whose imports ran.
func (p *Page) runModule(m *module, finish func(error)) {
	vm := p.vm
	if m.json {
		var failed error
		p.run("module "+m.url, func() error {
			parse, _ := goja.AssertFunction(vm.Get("JSON").ToObject(vm).Get("parse"))
			v, err := parse(goja.Undefined(), vm.ToValue(m.code))
			if err != nil {
				failed = err
				var ex *goja.Exception
				if errors.As(err, &ex) {
					m.errVal = ex.Value()
				}
				return err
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
		prog, err := goja.Compile(m.url, moduleWrapper+m.code+"\n})", true)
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
			if d := p.modules[c.Argument(0).String()]; d != nil {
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
		return err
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
		base, spec := c.Argument(0).String(), c.Argument(1).String()
		isJSON := false
		if o, ok := c.Argument(2).(*goja.Object); ok {
			if w, ok := o.Get("with").(*goja.Object); ok && w.Get("type") != nil {
				isJSON = w.Get("type").String() == "json"
			}
		}
		u, err := p.imports.resolve(spec, base)
		if err != nil {
			fail(nil, err)
			return vm.ToValue(promise)
		}
		m := p.moduleFor(modDep{url: u, json: isJSON})
		p.loadGraph(m, func() {
			p.run("import "+u, func() error {
				if err := p.graphErr(m); err != nil {
					fail(nil, err)
					return nil
				}
				p.evaluate(m, func(err error) {
					if err != nil {
						fail(m.errVal, err)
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
			j.mod = p.moduleFor(modDep{url: j.src})
		}
	}
	p.loadGraph(j.mod, func() {
		j.ok, j.ready = p.graphErr(j.mod) == nil, true
		then()
	})
}
