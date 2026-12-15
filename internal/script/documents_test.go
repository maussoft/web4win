package script

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// check evaluates each expression and compares what it gives.
func check(t *testing.T, p *Page, cases [][2]string) {
	t.Helper()
	for _, c := range cases {
		if got := eval(t, p, c[0]); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
}

func TestCreatedDocuments(t *testing.T) {
	p, _ := page(t, `<p id=x>page</p>`, "http://example.test/")
	check(t, p, [][2]string{
		{`var dt = document.implementation.createDocumentType('html', '-//W3C//DTD XHTML 1.0 Strict//EN', 'strict.dtd');
var d = document.implementation.createDocument('http://www.w3.org/1999/xhtml', 'html', dt);
d.nodeType + ' ' + d.contentType + ' ' + d.documentElement.namespaceURI + ' ' + (dt.ownerDocument === d) + ' ' + dt.publicId + ' ' + dt.systemId`,
			"9 application/xhtml+xml http://www.w3.org/1999/xhtml true -//W3C//DTD XHTML 1.0 Strict//EN strict.dtd"},
		{`d.documentElement.appendChild(d.createElementNS('http://www.w3.org/1999/xhtml', 'head')).appendChild(d.createElementNS('http://www.w3.org/1999/xhtml', 'title')).textContent = 'Sparrow';
d.documentElement.appendChild(d.createElementNS('http://www.w3.org/1999/xhtml', 'body')).appendChild(d.createElement('form'));
d.title + ' ' + d.forms.length + ' ' + (d.body.ownerDocument === d) + ' ' + (d.ownerDocument === null)`, "Sparrow 1 true true"},
		{`var x = document.implementation.createDocument(null, null, null); var r = x.createElement('Root'); x.appendChild(r);
x.documentElement.tagName + ' ' + r.namespaceURI + ' ' + (r.ownerDocument === x) + ' ' + x.childNodes.length`, "Root null true 1"},
		{`var e = x.createElement('e'); x.createElement('root').appendChild(e); e.parentNode.ownerDocument === x`, "true"},
		{`var h = document.implementation.createHTMLDocument('T'); h.title + ' ' + h.body.tagName + ' ' + h.doctype.name + ' ' + h.contentType`, "T BODY html text/html"},
		{`var m = h.importNode(document.getElementById('x'), true); (m.ownerDocument === h) + ' ' + m.textContent + ' ' + (document.getElementById('x').ownerDocument === document)`, "true page true"},
		{`var a = h.adoptNode(document.getElementById('x')); (a.ownerDocument === h) + ' ' + (document.getElementById('x') === null)`, "true true"},
		{`h.body.appendChild(a); document.body.appendChild(a); a.ownerDocument === document`, "true"},
		{`try { x.appendChild(x.createElement('second')); 'no error' } catch (e) { e.name }`, "HierarchyRequestError"},
		{`try { x.appendChild(x.createTextNode('t')); 'no error' } catch (e) { e.name }`, "HierarchyRequestError"},
		{`try { document.implementation.createDocumentType('a:', '', ''); 'no error' } catch (e) { e.name }`, "NamespaceError"},
		{`try { document.implementation.createDocumentType('<a', '', ''); 'no error' } catch (e) { e.name }`, "InvalidCharacterError"},
		{`document.implementation === document.implementation && document.implementation.hasFeature()`, "true"},
		{`var c = x.documentElement.cloneNode(true); c.ownerDocument === x`, "true"},
	})
}

func TestDocumentOpenWrite(t *testing.T) {
	p, _ := page(t, ``, "http://example.test/")
	check(t, p, [][2]string{
		{`var h = document.implementation.createHTMLDocument('');
h.open(); h.write('<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.01//EN"><title></title><span>'); h.write('<b>x</b></span>'); h.close();
h.childNodes.length + ' ' + h.doctype.publicId + ' ' + h.body.firstChild.tagName + ' ' + h.body.textContent + ' ' + (h.body.ownerDocument === h)`,
			"2 -//W3C//DTD HTML 4.01//EN SPAN x true"},
	})
}

func TestStyleSheets(t *testing.T) {
	p, _ := page(t, `<style>p { color: red } /* c */ @media print { p { color: blue } }</style><link rel=stylesheet href="/a.css">`, "http://example.test/")
	check(t, p, [][2]string{
		{`var s = document.styleSheets; s.length + ' ' + (s[0].href === null) + ' ' + s[1].href`, "2 true http://example.test/a.css"},
		{`var rules = s[0].cssRules; rules.length + ' ' + rules[0].selectorText + ' ' + rules[1].type`, "2 p 4"},
		{`s[0].insertRule('div { color: green }', 1); rules.length + ' ' + s[0].ownerNode.textContent.indexOf('div')`, "3 17"},
		{`s[0].deleteRule(0); rules.length + ' ' + rules[0].cssText`, "2 div { color: green }"},
		{`try { s[0].insertRule('x {}', 9); 'no error' } catch (e) { e.name }`, "IndexSizeError"},
	})
}

func TestFrames(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/frame.html":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<!DOCTYPE html><style>p:first-child { z-index: 2 } p.on:first-child { z-index: 3 }</style><p id=a>frame</p><script>parent.notified = document.getElementById('a').textContent;</script>`)
		case "/doc.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg" width="10"><rect width="7"/><text>abc</text></svg>`)
		case "/bad.xml":
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.Write([]byte("<root><fail>\xbf</fail></root>"))
		case "/data.xml":
			w.Header().Set("Content-Type", "text/xml")
			fmt.Fprint(w, `<root xmlns="urn:x"><Item/></root>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p, h := page(t, `<iframe id=f src="/frame.html"></iframe><object id=o data="/doc.svg"></object>
<script>var log = []; window.onload = function () { log.push('page ' + (document.getElementById('f').contentDocument.getElementById('a') !== null)); };
document.getElementById('f').onload = function () { log.push('frame'); };</script>`, srv.URL+"/")
	h.wait(t, func() bool { return p.pending == 0 && eval(t, p, `log.length`) == "2" })
	check(t, p, [][2]string{
		{`log.join()`, "frame,page true"},
		{`window.notified`, "frame"},
		{`var f = document.getElementById('f'); var fd = f.contentDocument; fd.URL.endsWith('/frame.html') + ' ' + (fd.defaultView === f.contentWindow) + ' ' + (f.contentWindow.parent === window) + ' ' + (fd.defaultView.frameElement === f)`, "true true true true"},
		{`var a = fd.getElementById('a'); fd.defaultView.getComputedStyle(a).zIndex`, "2"},
		{`a.className = 'on'; fd.defaultView.getComputedStyle(a, '').zIndex + ' ' + fd.defaultView.getComputedStyle(fd.documentElement).zIndex`, "3 auto"},
		{`fd.defaultView.getComputedStyle(fd.head).display`, "none"},
		{`var sd = document.getElementById('o').contentDocument; sd.contentType + ' ' + sd.documentElement.namespaceURI + ' ' + (document.getElementById('o').getSVGDocument() === sd)`, "image/svg+xml http://www.w3.org/2000/svg true"},
		{`var r = sd.getElementsByTagName('rect')[0]; r.width.baseVal.value + ' ' + sd.getElementsByTagName('text')[0].getNumberOfChars()`, "7 3"},
	})
	eval(t, p, `var g = document.createElement('iframe'); g.onload = function () { log.push(g.contentDocument.documentElement.localName); }; g.src = '/bad.xml'; document.body.appendChild(g);
var x = document.createElement('iframe'); x.onload = function () { log.push(x.contentDocument.documentElement.tagName + x.contentDocument.documentElement.firstChild.tagName); }; x.src = '/data.xml'; document.body.appendChild(x);
var b = document.createElement('iframe'); document.body.appendChild(b); log.push(b.contentDocument.body.tagName);`)
	h.wait(t, func() bool { return p.pending == 0 && eval(t, p, `log.length`) == "5" })
	check(t, p, [][2]string{
		{`log.slice(2).sort().join()`, "BODY,parsererror,rootItem"},
		{`b.remove(); b.contentDocument`, "null"},
	})
}

func TestDOMParser(t *testing.T) {
	p, _ := page(t, ``, "http://example.test/")
	check(t, p, [][2]string{
		{`var d = new DOMParser().parseFromString('<a><b c="1"/></a>', 'application/xml'); d.documentElement.firstChild.getAttribute('c') + ' ' + d.documentElement.namespaceURI`, "1 null"},
		{`var h = new DOMParser().parseFromString('<p>x', 'text/html'); h.body.firstChild.tagName + ' ' + (h.body.ownerDocument === h)`, "P true"},
	})
}
