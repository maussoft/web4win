package app

import (
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"golang.org/x/net/html"
)

const scriptPage = `<!doctype html><title>before</title><body style="margin:0">
<noscript><p id=ns>no scripts</p></noscript>
<a id=stay href="/other" style="display:block;height:20px">stay</a>
<a id=go href="/other" style="display:block;height:20px">go</a>
<input id=box type=checkbox>
<script>
document.title = 'after';
var p = document.createElement('p');
p.id = 'added';
p.textContent = 'added by a script';
document.body.appendChild(p);
document.getElementById('stay').addEventListener('click', function (e) { e.preventDefault(); window.clicked = (window.clicked || 0) + 1; });
document.getElementById('go').onclick = function () { location.href = '/third'; return false; };
document.getElementById('box').onclick = function (e) { if (window.locked) e.preventDefault(); };
</script>`

func TestScripts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/" {
			w.Write([]byte(scriptPage))
			return
		}
		w.Write([]byte("<!doctype html><title>" + strings.TrimPrefix(r.URL.Path, "/") + "</title>"))
	}))
	t.Cleanup(srv.Close)
	f := &fixture{t: t, w: &fakeWindow{queue: make(chan func(), 1000), pick: -1}, v: &fakeView{}, a: &fakeAddress{}, base: srv.URL}
	f.v.W, f.v.H = 800, 600
	f.Browser = New(f.w, f.v, f.a, &fakeList{}, browser.OpenHistory(""), fetch.New())
	f.NewTab(srv.URL+"/", 0, true)
	f.loaded()
	f.wait("the scripts", func() bool { return f.cur.jsDirty })
	f.Render(true)

	doc := f.cur.doc
	if doc.Title != "after" || f.w.title != "after - "+Name {
		t.Errorf("the title is %q, the window's %q", doc.Title, f.w.title)
	}
	page := f.v.Page()
	byID := func(id string) *html.Node {
		var found *html.Node
		var walk func(n *html.Node)
		walk = func(n *html.Node) {
			if engine.Attr(n, "id") == id && n.Type == html.ElementNode {
				found = n
			}
			for c := n.FirstChild; c != nil && found == nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(doc.Root)
		return found
	}
	if _, _, ok := page.ElementRect(byID("added")); !ok {
		t.Error("the element a script added is not laid out")
	}
	if _, _, ok := page.ElementRect(byID("ns")); ok {
		t.Error("the content of noscript shows")
	}

	// A click that a script cancels does not follow the link.
	followed := false
	stay := byID("stay")
	r, _, _ := page.ElementRect(stay)
	if n := f.v.ElementAt(r.X+5, r.Y+5); n != stay {
		t.Fatalf("the element at the first link is %v", n)
	}
	f.Click(stay, r.X+5, r.Y+5, false, false, func() { followed = true })
	if followed || f.cur.loading {
		t.Error("a cancelled click followed the link")
	}
	if v, _ := f.cur.js.Eval("window.clicked"); v != "1" {
		t.Errorf("the click handler ran %s times", v)
	}

	// A checkbox whose click is cancelled stays as it was.
	box := byID("box")
	f.Click(box, 0, 0, false, false, func() { t.Error("a checkbox went on to the default") })
	if !doc.IsChecked(box) {
		t.Error("a click does not check the checkbox")
	}
	f.cur.js.Eval("window.locked = true")
	f.Click(box, 0, 0, false, false, nil)
	if !doc.IsChecked(box) {
		t.Error("a cancelled click changed the checkbox")
	}

	// A script that goes elsewhere.
	r, _, _ = page.ElementRect(byID("go"))
	f.Click(byID("go"), r.X+5, r.Y+5, false, false, func() { followed = true })
	if followed {
		t.Error("returning false did not cancel the click")
	}
	f.loaded()
	if got := f.cur.currentURL(); got != srv.URL+"/third" {
		t.Errorf("the script went to %q", got)
	}
	if f.cur.js == nil || f.cur.doc.Title != "third" {
		t.Error("the scripts of the new page do not run")
	}

	// A javascript: URL runs in the page.
	f.cur.navigate(fetch.Request{URL: "javascript:document.title='set%20here'"}, true)
	if f.cur.loading || f.cur.doc.Title != "set here" {
		t.Errorf("after a javascript: URL: loading %v, title %q", f.cur.loading, f.cur.doc.Title)
	}
}

const eventPage = `<!doctype html><body><div id=a><span id=b>b</span></div><input id=t><button id=c>c</button>
<script>
var log = [];
var put = (e) => log.push(e.type + ':' + (e.target.id || e.target.nodeName) + (e.key ? '=' + e.key + '/' + e.code + '/' + e.keyCode : '') + (e.relatedTarget ? '<' + e.relatedTarget.id : ''));
for (var k of ['mouseover', 'mouseout', 'mousemove', 'keydown', 'keypress', 'keyup', 'focusin', 'focusout']) document.addEventListener(k, put);
for (var id of ['a', 'b']) for (var k of ['mouseenter', 'mouseleave']) document.getElementById(id).addEventListener(k, put);
document.addEventListener('keydown', (e) => { if (e.key === 'x') e.preventDefault(); });
addEventListener('scroll', put);
</script>`

func TestScriptEvents(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(eventPage))
	}))
	t.Cleanup(srv.Close)
	f := &fixture{t: t, w: &fakeWindow{queue: make(chan func(), 1000), pick: -1}, v: &fakeView{}, a: &fakeAddress{}, base: srv.URL}
	f.v.W, f.v.H = 800, 600
	f.Browser = New(f.w, f.v, f.a, &fakeList{}, browser.OpenHistory(""), fetch.New())
	f.NewTab(srv.URL+"/", 0, true)
	f.loaded()
	f.wait("the scripts", func() bool { return f.cur.js != nil && f.cur.js.Doc() == f.cur.doc })
	byID := func(id string) *html.Node {
		var found *html.Node
		var walk func(n *html.Node)
		walk = func(n *html.Node) {
			if engine.Attr(n, "id") == id && n.Type == html.ElementNode {
				found = n
			}
			for c := n.FirstChild; c != nil && found == nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(f.cur.doc.Root)
		return found
	}
	logged := func() string {
		t.Helper()
		v, err := f.cur.js.Eval("var l = log.join(' '); log = []; l")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		do   func()
		want string
	}{
		{func() { f.MouseMove(byID("b"), 1, 1, false, false) }, "mouseover:b mouseenter:a mouseenter:b mousemove:b"},
		{func() { f.MouseMove(byID("b"), 2, 1, false, false) }, "mousemove:b"},
		{func() { f.MouseMove(byID("a"), 3, 1, false, false) }, "mouseout:b<a mouseleave:b<a mouseover:a<b mousemove:a"},
		{func() { f.MouseMove(nil, -1, -1, false, false) }, "mouseout:a mouseleave:a"},
		{func() {
			if f.Key(nil, true, KeyEvent{Key: "a"}) || f.Key(nil, false, KeyEvent{Key: "a"}) {
				t.Error("a key that nobody cancels is cancelled")
			}
		}, "keydown:BODY=a/KeyA/65 keypress:BODY=a/KeyA/97 keyup:BODY=a/KeyA/65"},
		{func() {
			if !f.Key(nil, true, KeyEvent{Key: "x"}) {
				t.Error("a cancelled key is not")
			}
		}, "keydown:BODY=x/KeyX/88"},
		{func() { f.FocusField(byID("t"), true) }, "focusin:t"},
		{func() { f.FocusField(byID("t"), true) }, ""},
		{func() { f.Key(byID("t"), true, KeyEvent{Key: "Enter"}) }, "keydown:t=Enter/Enter/13 keypress:t=Enter/Enter/13"},
		{func() { f.Key(nil, true, KeyEvent{Key: "ArrowLeft", Shift: true}) }, "keydown:t=ArrowLeft/ArrowLeft/37"},
		{func() { f.FocusField(byID("t"), false) }, "focusout:t"},
		{func() { f.Click(byID("c"), 0, 0, false, false, func() {}) }, "focusin:c"},
		{func() { f.Click(byID("b"), 0, 0, false, false, func() {}) }, "focusout:c"},
		{func() {
			f.Scrolled()
			f.Scrolled()
			f.wait("the scroll event", func() bool { return !f.cur.jsSaw })
		}, "scroll:#document"},
	} {
		c.do()
		if got := logged(); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestCanvasShows(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<!doctype html><canvas id=c width=20 height=10></canvas><script>c.getContext('2d').fillRect(0, 0, 5, 5)</script>`))
	}))
	t.Cleanup(srv.Close)
	f := &fixture{t: t, w: &fakeWindow{queue: make(chan func(), 1000), pick: -1}, v: &fakeView{}, a: &fakeAddress{}, base: srv.URL}
	f.v.W, f.v.H = 800, 600
	f.Browser = New(f.w, f.v, f.a, &fakeList{}, browser.OpenHistory(""), fetch.New())
	f.NewTab(srv.URL+"/", 0, true)
	f.loaded()
	f.wait("the scripts", func() bool { return f.cur.jsDirty })
	f.Render(true)
	for _, op := range f.v.Page().Ops {
		if op.Kind == engine.OpImage && op.Img != nil && op.Img.Bounds().Dx() == 20 {
			if r, g, b, a := op.Img.At(1, 1).RGBA(); r != 0 || g != 0 || b != 0 || a != 0xffff {
				t.Errorf("the canvas shows %v", op.Img.At(1, 1))
			}
			return
		}
	}
	t.Error("the canvas does not show what was drawn")
}

func TestPageDialogs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<!doctype html><title>t</title><script>alert('hi'); document.title = confirm('sure?') + ' ' + prompt('name', 'x')</script>`))
	}))
	t.Cleanup(srv.Close)
	f := &fixture{t: t, w: &fakeWindow{queue: make(chan func(), 1000), pick: -1, answer: "bob"}, v: &fakeView{}, a: &fakeAddress{}, base: srv.URL}
	f.v.W, f.v.H = 800, 600
	f.Browser = New(f.w, f.v, f.a, &fakeList{}, browser.OpenHistory(""), fetch.New())
	f.NewTab(srv.URL+"/", 0, true)
	f.loaded()
	f.wait("the scripts", func() bool { return f.cur.doc.Title == "true bob" })
	host := strings.TrimPrefix(srv.URL, "http://")
	if want := host + " says: hi," + host + " says: sure?," + host + " says: name"; strings.Join(f.w.dialogs, ",") != want {
		t.Errorf("dialogs %q, want %q", f.w.dialogs, want)
	}
}

// A canvas that is drawn on again shows on the page without laying it out.
func TestCanvasRepaints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<!doctype html><canvas id=c width=20 height=10></canvas><script>var ctx = c.getContext('2d'); ctx.fillRect(0, 0, 5, 5);
onclick = () => { ctx.fillStyle = 'red'; ctx.fillRect(0, 0, 5, 5); }</script>`))
	}))
	t.Cleanup(srv.Close)
	f := &fixture{t: t, w: &fakeWindow{queue: make(chan func(), 1000), pick: -1}, v: &fakeView{}, a: &fakeAddress{}, base: srv.URL}
	f.v.W, f.v.H = 800, 600
	f.Browser = New(f.w, f.v, f.a, &fakeList{}, browser.OpenHistory(""), fetch.New())
	f.NewTab(srv.URL+"/", 0, true)
	f.loaded()
	f.wait("the scripts", func() bool { return f.cur.jsDirty })
	f.Render(true)
	page := f.v.Page()
	shown := func() color.Color {
		for _, op := range f.v.Page().Ops {
			if op.Kind == engine.OpImage && op.Img != nil && op.Img.Bounds().Dx() == 20 {
				return op.Img.At(1, 1)
			}
		}
		return nil
	}
	if r, _, _, a := shown().RGBA(); r != 0 || a != 0xffff {
		t.Fatalf("the canvas shows %v", shown())
	}
	f.cur.js.Dispatch(f.cur.doc.Root, "click", nil)
	if r, _, _, _ := shown().RGBA(); r != 0xffff {
		t.Errorf("the canvas shows %v after it was drawn on", shown())
	}
	if f.v.Page() != page || f.cur.jsDirty {
		t.Error("the page was laid out again")
	}
}

func TestModuleScripts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<!doctype html><title>before</title><body style="margin:0">
<script type="importmap">{"imports": {"app": "/js/app.js"}}</script>
<script type="module">import { title, add } from 'app'; document.title = title; add();</script>
<script nomodule>document.title = 'nomodule';</script>`))
		case "/js/app.js":
			w.Header().Set("Content-Type", "text/javascript")
			w.Write([]byte(`import { make } from './dom.js';
export const title = 'from a module';
export function add() { document.body.append(make()) }`))
		case "/js/dom.js":
			w.Header().Set("Content-Type", "text/javascript")
			w.Write([]byte(`export function make() { const p = document.createElement('p'); p.id = 'added'; p.textContent = 'added by a module'; return p }`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	f := &fixture{t: t, w: &fakeWindow{queue: make(chan func(), 1000), pick: -1}, v: &fakeView{}, a: &fakeAddress{}, base: srv.URL}
	f.v.W, f.v.H = 800, 600
	f.Browser = New(f.w, f.v, f.a, &fakeList{}, browser.OpenHistory(""), fetch.New())
	f.NewTab(srv.URL+"/", 0, true)
	f.loaded()
	f.wait("the modules", func() bool { return f.cur.doc.Title == "from a module" && f.cur.jsDirty })
	f.Render(true)
	var added *html.Node
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if engine.Attr(n, "id") == "added" && n.Type == html.ElementNode {
			added = n
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(f.cur.doc.Root)
	if added == nil {
		t.Fatal("the module added nothing")
	}
	if _, _, ok := f.v.Page().ElementRect(added); !ok {
		t.Error("the element a module added is not laid out")
	}
	if f.w.title != "from a module - "+Name {
		t.Errorf("the window's title is %q", f.w.title)
	}
}
