package script

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var moduleFiles = map[string]string{
	"/lib/a.js": `import { b, bump } from './b.js';
export const a = 'a' + b;
export { bump };
export default function hello() { return 'hello' }
log.push('a');`,
	"/lib/b.js": `export let b = 1;
export function bump() { b++ }
log.push('b');`,
	"/lib/star.js": `export * from './b.js'; export * as nsA from './a.js';`,
	"/lib/meta.js": `export const url = import.meta.url; export const rel = import.meta.resolve('./x.js');`,
	"/lib/dyn.js":  `log.push('dyn'); export const v = 42;`,
	"/lib/tla.js": `log.push('tla start');
await new Promise(r => setTimeout(r, 20));
export const late = 'late';
log.push('tla end');`,
	"/lib/after-tla.js": `import { late } from './tla.js'; log.push('after ' + late);`,
	"/lib/data.json":    `{"n": 7}`,
	"/lib/cycle1.js":    `import { two } from './cycle2.js'; export function one() { return 'one' + two() }`,
	"/lib/cycle2.js":    `import { one } from './cycle1.js'; export function two() { return 'two' } export function back() { return one() }`,
	"/lib/syntax.js": `class C { #x = 1; static #y = 2; static { C.z = 3 } get x() { return this.#x } static has(o) { return #x in o } }
async function* gen() { yield 1; yield 2 }
export async function collect() { const out = []; for await (const v of gen()) out.push(v); return out.join('') }
let o = null; o ??= { k: 1 }; o.k ||= 2;
export const values = [new C().x, C.z, C.has(new C()), o.k].join();`,
	"/lib/broken.js":             `import './missing.js'; log.push('never');`,
	"/lib/throws.js":             `throw new RangeError('thrown')`,
	"/lib/uses-throws.js":        `import './throws.js'; log.push('never');`,
	"/node_modules/pkg/index.js": `export const name = 'pkg';`,
	"/node_modules/pkg/sub.js":   `export const name = 'pkg/sub';`,
}

func moduleServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code, ok := moduleFiles[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, ".json") {
			w.Header().Set("Content-Type", "application/json")
		} else {
			w.Header().Set("Content-Type", "text/javascript")
		}
		w.Write([]byte(code))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestModules(t *testing.T) {
	srv := moduleServer(t)
	p, h := page(t, `<!doctype html><script>var log = [];</script>
<script type="importmap">{"imports": {"pkg": "/node_modules/pkg/index.js", "pkg/": "/node_modules/pkg/"}}</script>
<script type="module">
import hello, { a, bump } from '/lib/a.js';
import * as b from './lib/b.js';
import { name } from 'pkg';
import { name as sub } from 'pkg/sub.js';
import data from './lib/data.json' with { type: 'json' };
log.push('inline ' + a + ' ' + hello() + ' ' + name + ' ' + sub + ' ' + data.n);
bump();
window.live = b.b;
window.thisIs = String(this);
</script>
<script>log.push('classic');</script>
<script nomodule>log.push('nomodule');</script>
<script type="module" src="/lib/a.js"></script>
<script defer src="data:text/javascript,log.push('defer')"></script>
<script type="module">log.push('second inline'); document.addEventListener('DOMContentLoaded', () => log.push('dcl'));</script>`, srv.URL+"/")
	h.wait(t, func() bool { return p.loaded && p.pending == 0 })
	if got := eval(t, p, `log.join(', ')`); got != "classic, b, a, inline a1 hello pkg pkg/sub 7, defer, second inline, dcl" {
		t.Errorf("the scripts ran as %q", got)
	}
	for _, c := range [][2]string{
		{`live`, "2"},
		{`thisIs`, "undefined"},
	} {
		if got := eval(t, p, c[0]); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}

	// Dynamic imports, from classic scripts too.
	eval(t, p, `window.got = null; import('/lib/dyn.js').then(m => import('./lib/dyn.js').then(m2 => got = m.v + ' ' + (m === m2) + ' ' + Object.prototype.toString.call(m)), e => got = 'error ' + e)`)
	h.wait(t, func() bool { return eval(t, p, `String(got)`) != "null" })
	if got := eval(t, p, `got + ' ' + log.filter(x => x == 'dyn').length`); got != "42 true [object Module] 1" {
		t.Errorf("the dynamic import gave %q", got)
	}
	eval(t, p, `window.got = null; import('/lib/star.js').then(m => got = [m.b, typeof m.bump, m.nsA.a, typeof m.default].join(), e => got = 'error ' + e)`)
	h.wait(t, func() bool { return eval(t, p, `String(got)`) != "null" })
	if got := eval(t, p, `got`); got != "2,function,a1,undefined" {
		t.Errorf("export * gave %q", got)
	}
	eval(t, p, `window.got = null; import('/lib/meta.js').then(m => got = m.url + ' ' + m.rel)`)
	h.wait(t, func() bool { return eval(t, p, `String(got)`) != "null" })
	if got := eval(t, p, `got`); got != srv.URL+"/lib/meta.js "+srv.URL+"/lib/x.js" {
		t.Errorf("import.meta gave %q", got)
	}
	eval(t, p, `window.got = null; import('/lib/cycle1.js').then(m => import('/lib/cycle2.js').then(m2 => got = m.one() + m2.back()))`)
	h.wait(t, func() bool { return eval(t, p, `String(got)`) != "null" })
	if got := eval(t, p, `got`); got != "onetwoonetwo" {
		t.Errorf("the cycle gave %q", got)
	}
	eval(t, p, `window.got = null; import('/lib/syntax.js').then(m => m.collect().then(c => got = m.values + ' ' + c), e => got = 'error ' + e)`)
	h.wait(t, func() bool { return eval(t, p, `String(got)`) != "null" })
	if got := eval(t, p, `got`); got != "1,3,true,1 12" {
		t.Errorf("the lowered syntax gave %q", got)
	}
	eval(t, p, `window.got = null; import('/lib/broken.js').then(m => got = 'loaded', e => got = 'error ' + (e instanceof TypeError))`)
	h.wait(t, func() bool { return eval(t, p, `String(got)`) != "null" })
	if got := eval(t, p, `got`); got != "error true" {
		t.Errorf("a module that does not load gave %q", got)
	}
	eval(t, p, `window.got = null; import('/lib/uses-throws.js').then(m => got = 'loaded', e => import('/lib/throws.js').catch(e2 => got = e.name + ' ' + e.message + ' ' + (e === e2)))`)
	h.wait(t, func() bool { return eval(t, p, `String(got)`) != "null" })
	if got := eval(t, p, `got`); got != "RangeError thrown true" {
		t.Errorf("a module that throws gave %q", got)
	}

	// A module script that a script adds runs when it is ready.
	eval(t, p, `window.got = null; var s = document.createElement('script'); s.type = 'module'; s.textContent = "import { v } from '/lib/dyn.js'; got = 'added ' + v"; document.body.append(s)`)
	h.wait(t, func() bool { return eval(t, p, `String(got)`) != "null" })
	if got := eval(t, p, `got`); got != "added 42" {
		t.Errorf("the added module gave %q", got)
	}
	eval(t, p, `window.got = null; import('nothing').catch(e => got = e.name)`)
	h.wait(t, func() bool { return eval(t, p, `String(got)`) != "null" })
	if got := eval(t, p, `got`); got != "TypeError" {
		t.Errorf("an unmapped specifier gave %q", got)
	}
}

func TestModuleTopLevelAwait(t *testing.T) {
	srv := moduleServer(t)
	p, h := page(t, `<script>var log = [];</script>
<script type="module" src="/lib/after-tla.js"></script>
<script type="module" async>log.push('async');</script>
<script type="module" src="/lib/missing.js" onerror="log.push('error event')"></script>`, srv.URL+"/")
	h.wait(t, func() bool { return p.loaded && p.pending == 0 && eval(t, p, `log.length`) == "5" })
	// The async one runs when it is ready, the error event comes in turn.
	if got := eval(t, p, `log.filter(x => x != 'async').join(', ')`); got != "tla start, error event, tla end, after late" {
		t.Errorf("the scripts ran as %q", got)
	}
}

func TestLowerClassic(t *testing.T) {
	p, _ := page(t, `<script>
class A { static #n = 0; static next() { return ++A.#n } }
async function* g() { yield 'x' }
var lowered = A.next() + A.next();
var re = /a/ / 1; // not a regular expression
var o = { import(x) { return x } };
var viaMethod = o.import(5);
</script>`, "http://example.test/")
	for _, c := range [][2]string{
		{`lowered`, "3"},
		{`typeof g`, "function"},
		{`viaMethod`, "5"},
	} {
		if got := eval(t, p, c[0]); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
}

func TestRewriteImports(t *testing.T) {
	for _, c := range [][2]string{
		{`import('./a.js')`, `__w4w_import("B", './a.js')`},
		{`x.import('a'); "import('a')"; /import(/.test(s)`, `x.import('a'); "import('a')"; /import(/.test(s)`},
		{"a / import(b) / `${import(c)}`", "a / __w4w_import(\"B\", b) / `${__w4w_import(\"B\", c)}`"},
		{`class A { import(x) { return import(x) } }`, `class A { import(x) { return __w4w_import("B", x) } }`},
	} {
		if got := rewriteImports(c[0], "B"); got != c[1] {
			t.Errorf("%s gave %s", c[0], got)
		}
	}
}

func TestImportMap(t *testing.T) {
	m, err := (*importMap)(nil).merge(`{"imports": {"a": "/x/a.js", "lib/": "https://cdn.test/lib/", "./rel.js": "/other.js"},
"scopes": {"/s/": {"a": "/s/a.js"}}}`, "https://h.test/p/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range [][3]string{
		{"a", "https://h.test/p/m.js", "https://h.test/x/a.js"},
		{"a", "https://h.test/s/m.js", "https://h.test/s/a.js"},
		{"lib/x/y.js", "https://h.test/m.js", "https://cdn.test/lib/x/y.js"},
		{"./rel.js", "https://h.test/p/m.js", "https://h.test/other.js"},
		{"../q.js", "https://h.test/p/m.js", "https://h.test/q.js"},
		{"https://e.test/z.js", "https://h.test/m.js", "https://e.test/z.js"},
	} {
		if got, err := m.resolve(c[0], c[1]); got != c[2] || err != nil {
			t.Errorf("%s in %s is %s, %v; want %s", c[0], c[1], got, err, c[2])
		}
	}
	if _, err := m.resolve("b", "https://h.test/m.js"); err == nil {
		t.Error("an unmapped bare specifier resolved")
	}
}
