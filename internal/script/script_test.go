package script

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"golang.org/x/net/html"
)

// host runs what is posted when the test waits for it.
type host struct {
	queue    chan func()
	changes  int
	values   bool
	navigate string
	submits  int
	alerts   []string
	answer   string // of prompt and confirm, "" cancels
	// dialog runs while a dialog is shown, as the window runs what is
	// posted then.
	dialog func()
	top    float64 // where Rect puts elements
}

func (h *host) Post(f func())             { h.queue <- f }
func (h *host) Changed(values bool)       { h.changes++; h.values = h.values || values }
func (h *host) Navigate(u string, _ bool) { h.navigate = u }
func (h *host) Open(u string)             { h.navigate = "new:" + u }
func (h *host) Reload()                   {}
func (h *host) Go(int)                    {}
func (h *host) SetURL(string)             {}
func (h *host) Submit(_, _ *html.Node)    { h.submits++ }
func (h *host) Alert(m string) {
	h.alerts = append(h.alerts, m)
	if h.dialog != nil {
		h.dialog()
	}
}
func (h *host) Confirm(m string) bool {
	h.Alert(m)
	return h.answer != ""
}
func (h *host) Prompt(m, v string) (string, bool) {
	h.Alert(m + ":" + v)
	return h.answer, h.answer != ""
}
func (h *host) Viewport() (w, hh, x, y float64)                { return 800, 600, 0, 0 }
func (h *host) ScrollTo(x, y float64)                          {}
func (h *host) Rect(*html.Node) (x, y, w, hh float64, ok bool) { return 1, 2 + h.top, 3, 4, true }
func (h *host) Focus(*html.Node)                               {}

// page makes a page of markup and runs its scripts.
func page(t *testing.T, markup, u string) (*Page, *host) {
	t.Helper()
	doc := engine.ParseString(markup, u)
	h := &host{queue: make(chan func(), 1000)}
	p := New(doc, h, fetch.New())
	t.Cleanup(p.Close)
	p.Start()
	return p, h
}

// wait runs what is posted until done or the time is up.
func (h *host) wait(t *testing.T, done func() bool) {
	t.Helper()
	end := time.After(5 * time.Second)
	for !done() {
		select {
		case f := <-h.queue:
			f()
		case <-end:
			t.Fatal("timeout")
		}
	}
}

func eval(t *testing.T, p *Page, code string) string {
	t.Helper()
	out, err := p.Eval(code)
	if err != nil {
		t.Fatalf("%s: %v", code, err)
	}
	return out
}

func markupOf(p *Page) string {
	var b strings.Builder
	p.serializeHTML(&b, p.doc.Root, true)
	return b.String()
}

func TestDOM(t *testing.T) {
	p, h := page(t, `<!doctype html><title>T</title><body><div id=a class="x y">one</div><ul><li>1<li>2</ul>
<script>
document.getElementById('a').textContent = 'changed';
var li = document.createElement('li'); li.className = 'new'; li.textContent = '3';
document.querySelector('ul').appendChild(li);
document.body.insertAdjacentHTML('beforeend', '<p id=p data-foo-bar="baz">para</p>');
</script>`, "http://example.test/")
	if !strings.Contains(markupOf(p), `<div id="a" class="x y">changed</div>`) || !strings.Contains(markupOf(p), `<li class="new">3</li>`) {
		t.Errorf("the tree is %s", markupOf(p))
	}
	if h.changes == 0 {
		t.Error("the host did not hear of the changes")
	}
	for _, c := range [][2]string{
		{`document.querySelectorAll('li').length`, "3"},
		{`document.title`, "T"},
		{`document.getElementById('p').dataset.fooBar`, "baz"},
		{`var a = document.getElementById('a'); a.classList.toggle('y'); a.className`, "x"},
		{`a.classList.contains('x') + ',' + a.matches('div.x') + ',' + !!a.closest('body')`, "true,true,true"},
		{`a.style.backgroundColor = 'red'; a.style.marginTop = '2px'; a.getAttribute('style')`, "background-color: red; margin-top: 2px;"},
		{`a.style.backgroundColor`, "red"},
		{`a.tagName + a.nodeType + a.parentNode.tagName`, "DIV1BODY"},
		{`document.body.children.length`, "4"},
		{`a.nextElementSibling.tagName`, "UL"},
		{`a === document.querySelector('#a')`, "true"},
		{`a instanceof HTMLElement && a instanceof Node && document instanceof Document`, "true"},
		{`var f = document.createDocumentFragment(); f.append('x', document.createElement('b')); document.body.append(f); document.body.lastChild.tagName`, "B"},
		{`a.getBoundingClientRect().width`, "3"},
		{`new URL('../b?c=d#e', 'https://h.test/x/y').href`, "https://h.test/b?c=d#e"},
		{`new URLSearchParams('a=1&b=x+y').get('b')`, "x y"},
		{`location.hostname + location.pathname`, "example.test/"},
		{`JSON.stringify([...document.querySelector('ul').children].map(e => e.textContent))`, `["1","2","3"]`},
		{`var t = document.createElement('template'); t.innerHTML = '<i>x</i>'; document.body.appendChild(t.content.cloneNode(true)); document.body.lastChild.tagName`, "I"},
		{`document.querySelector('[data-foo-bar=baz]').id`, "p"},
		{`btoa('hi') + atob('aGk=')`, "aGk=hi"},
		{`localStorage.setItem('k', 'v'); localStorage.getItem('k') + localStorage.length`, "v1"},
		{`typeof window.addEventListener + typeof requestAnimationFrame`, "functionfunction"},
	} {
		if got := eval(t, p, c[0]); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
	if _, err := p.Eval(`document.querySelector('a[')`); err == nil {
		t.Error("a bad selector does not throw")
	}
}

func TestEvents(t *testing.T) {
	p, _ := page(t, `<body><a id=l href="/next" onclick="window.inline = (window.inline || 0) + 1">link</a><button id=b>b</button>
<script>
var log = [];
document.addEventListener('click', function (e) { log.push('doc:' + e.target.id + ':' + e.eventPhase); }, true);
document.getElementById('b').addEventListener('click', function (e) { log.push('button'); e.preventDefault(); });
document.body.addEventListener('click', function (e) { log.push('body'); });
document.addEventListener('DOMContentLoaded', function () { log.push('ready'); });
window.onload = function () { log.push('load'); };
</script>`, "http://example.test/")
	if got := eval(t, p, `log.join(' ')`); got != "ready load" {
		t.Errorf("loading logs %q", got)
	}
	eval(t, p, `log = []`)
	b := p.doc.Root.LastChild.LastChild.FirstChild.NextSibling
	if !p.Dispatch(b, "click", nil) {
		t.Error("the button's click is not cancelled")
	}
	if got := eval(t, p, `log.join(' ')`); got != "doc:b:1 button body" {
		t.Errorf("clicking logs %q", got)
	}
	a := p.doc.Root.LastChild.LastChild.FirstChild
	if p.Dispatch(a, "click", nil) || eval(t, p, `window.inline`) != "1" {
		t.Error("the onclick attribute does not run, or cancels")
	}
	eval(t, p, `document.getElementById('l').onclick = function () { return false; }`)
	if !p.Dispatch(a, "click", nil) {
		t.Error("returning false does not cancel")
	}
}

func TestScriptsInOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow.js" {
			time.Sleep(100 * time.Millisecond)
		}
		w.Header().Set("Content-Type", "application/javascript")
		fmt.Fprintf(w, "log.push(%q);", r.URL.Path)
	}))
	defer srv.Close()
	p, h := page(t, `<script>var log = ['inline'];</script><script src="/slow.js"></script><script src="/fast.js"></script>
<script>log.push('after');</script><script defer src="/deferred.js"></script>
<script>document.write('<p id=w>written</p>'); var s = document.createElement('script'); s.src = '/added.js'; document.head.appendChild(s);</script>
<script type="text/template">log.push('never')</script>`, srv.URL+"/")
	h.wait(t, func() bool { return p.loaded && p.pending == 0 })
	if got := eval(t, p, `log.join(' ')`); got != "inline /slow.js /fast.js after /added.js /deferred.js" && got != "inline /slow.js /fast.js after /deferred.js /added.js" {
		t.Errorf("the scripts ran as %q", got)
	}
	if eval(t, p, `document.getElementById('w').textContent`) != "written" {
		t.Error("document.write wrote nothing")
	}
}

func TestTimersAndErrors(t *testing.T) {
	old := limit
	limit = 300 * time.Millisecond
	defer func() { limit = old }()
	p, h := page(t, `<script>throw new Error('boom')</script><script>var n = 0; var id = setInterval(function () { if (++n === 3) clearInterval(id); }, 10);
setTimeout(function () { document.body.textContent = 'later'; }, 20);</script>`, "http://example.test/")
	h.wait(t, func() bool { return eval(t, p, `n`) == "3" && strings.Contains(markupOf(p), "later") })
	start := time.Now()
	if _, err := p.Eval(`for (;;) {}`); err != nil {
		t.Log(err)
	}
	if time.Since(start) > 3*time.Second {
		t.Error("an endless loop is not stopped")
	}
	if eval(t, p, `1 + 1`) != "2" {
		t.Error("the page does not run after a stopped script")
	}
}

func TestForms(t *testing.T) {
	p, h := page(t, `<form id=f action="/s"><input name=q value=start><input type=checkbox id=c><select id=s><option>a<option value=bee>b</select><button id=b>go</button></form>
<script>document.getElementById('f').addEventListener('submit', function (e) { window.sent = new FormData(e.target).get('q'); });</script>`, "http://example.test/")
	for _, c := range [][2]string{
		{`var q = document.querySelector('[name=q]'); q.value`, "start"},
		{`q.value = 'typed'; q.value`, "typed"},
		{`var c = document.getElementById('c'); c.click(); c.checked`, "true"},
		{`var s = document.getElementById('s'); s.value = 'bee'; s.selectedIndex + s.value`, "1bee"},
		{`document.getElementById('b').click(); window.sent`, "typed"},
		{`document.getElementById('f').elements.length`, "4"},
	} {
		if got := eval(t, p, c[0]); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
	if !h.values || h.submits != 1 {
		t.Errorf("values changed: %v, submits %d", h.values, h.submits)
	}
}

func TestRequests(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		if r.Header.Get("Cookie") != "" {
			t.Errorf("a cross-origin request sent cookies %q", r.Header.Get("Cookie"))
		}
		fmt.Fprint(w, "other")
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "secret", Value: "1", HttpOnly: true})
		http.SetCookie(w, &http.Cookie{Name: "plain", Value: "2"})
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"path": %q, "method": %q}`, r.URL.Path, r.Method)
	}))
	defer srv.Close()
	p, h := page(t, `<script>
var out = {};
fetch('/data').then(function (r) { return r.json(); }).then(function (j) { out.fetch = j.path; });
var x = new XMLHttpRequest(); x.open('POST', '/xhr'); x.onload = function () { out.xhr = JSON.parse(x.responseText).method; }; x.send('body');
fetch('`+other.URL+`/open').then(function (r) { return r.text(); }).then(function (t) { out.open = t; });
fetch('`+other.URL+`/closed').then(function () { out.closed = 'read'; }, function () { out.closed = 'refused'; });
</script>`, srv.URL+"/")
	h.wait(t, func() bool { return eval(t, p, `Object.keys(out).length`) == "4" })
	if got := eval(t, p, `JSON.stringify(out)`); got != `{"fetch":"/data","xhr":"POST","open":"other","closed":"refused"}` && !strings.Contains(got, `"closed":"refused"`) {
		t.Errorf("the requests gave %s", got)
	}
	if got := eval(t, p, `document.cookie`); got != "plain=2" {
		t.Errorf("document.cookie is %q", got)
	}
	eval(t, p, `document.cookie = 'secret=stolen'; document.cookie = 'mine=3'`)
	if got := eval(t, p, `document.cookie`); !strings.Contains(got, "mine=3") || strings.Contains(got, "stolen") {
		t.Errorf("after setting: %q", got)
	}
}

func TestDialogs(t *testing.T) {
	p, h := page(t, `<!doctype html><body><script>var log = [];</script>`, "http://example.test/")
	// While a dialog is shown the window runs what is posted: the timers
	// of the page wait until it is answered.
	h.dialog = func() {
		for {
			select {
			case f := <-h.queue:
				f()
				continue
			case <-time.After(50 * time.Millisecond):
			}
			return
		}
	}
	h.answer = "yes"
	if got := eval(t, p, `setTimeout(() => log.push('timer'), 0); document.body.className = 'shown'; var c = confirm('sure?'); log.push('after'); c`); got != "true" {
		t.Errorf("confirm: got %s", got)
	}
	if h.changes == 0 {
		t.Error("the page did not show the changes before the dialog")
	}
	h.wait(t, func() bool { return eval(t, p, `log.join()`) == "after,timer" })
	if got := eval(t, p, `prompt('name', 'x')`); got != "yes" {
		t.Errorf("prompt: got %s", got)
	}
	h.answer = ""
	if got := eval(t, p, `String(prompt('name')) + ' ' + confirm('ok?')`); got != "null false" {
		t.Errorf("cancelled: got %s", got)
	}
	if want := "sure?,name:x,name:,ok?"; strings.Join(h.alerts, ",") != want {
		t.Errorf("dialogs %q, want %q", h.alerts, want)
	}
}
