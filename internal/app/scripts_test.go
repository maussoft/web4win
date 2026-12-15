package app

import (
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
