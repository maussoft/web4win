package script

import (
	"fmt"
	"testing"
)

// TestFrameRealms checks that a frame's window is a realm of its own: its
// interfaces, the nodes of its document and its exceptions are not the
// page's.
func TestFrameRealms(t *testing.T) {
	p, h := page(t, `<body><iframe></iframe><script>var log = [];</script>`, "http://example.test/")
	h.wait(t, func() bool { return p.pending == 0 })
	check(t, p, [][2]string{
		{`frames.length + ' ' + window.length + ' ' + (frames[0] === document.querySelector('iframe').contentWindow) + ' ' + (window[0] === frames[0])`, "1 1 true true"},
		{`var w = frames[0]; (w.Node !== Node) + ' ' + (w.Node.prototype !== Node.prototype) + ' ' + (Object.getPrototypeOf(w.Element) === w.Node) + ' ' + (w.Object === Object)`, "true true true true"},
		{`var d = w.document; (d instanceof w.Document) + ' ' + (d instanceof Document) + ' ' + (d.createElement('p') instanceof w.HTMLParagraphElement) + ' ' + (d.body instanceof w.HTMLBodyElement)`, "true false true true"},
		// Constructors make nodes of their window's document.
		{`var tx = new w.Text('x'); (tx.ownerDocument === d) + ' ' + (tx instanceof w.Text) + ' ' + (tx instanceof Text) + ' ' + (new w.Image() instanceof w.HTMLImageElement)`, "true true false true"},
		// Exceptions are of the realm of the function that throws them.
		{`try { tx.removeChild(d) } catch (e) { (e instanceof w.DOMException) + ' ' + e.name + ' ' + (e.constructor === w.DOMException) }`, "true NotFoundError true"},
		{`try { document.body.removeChild(tx) } catch (e) { (e instanceof DOMException) + ' ' + e.name }`, "true NotFoundError"},
		// A node keeps its realm when it is adopted.
		{`var el = d.createElement('div'); document.body.appendChild(el); (el.ownerDocument === document) + ' ' + (el instanceof w.HTMLDivElement)`, "true true"},
		{`var c = d.createElement('div'); c.innerHTML = '<p>x</p>'; document.body.appendChild(c); c.firstChild instanceof w.HTMLParagraphElement`, "true"},
		// Nodes are made in the realm of their document, whose method makes them.
		{`w.Document.prototype.createTextNode.call(document, 'x') instanceof Text`, "true"},
		{`var hd = d.implementation.createHTMLDocument(''); (hd instanceof w.Document) + ' ' + (hd.body instanceof w.HTMLBodyElement)`, "true true"},
		{`var r = new w.Range(); (r instanceof w.Range) + ' ' + (r.startContainer === d) + ' ' + (d.createRange() instanceof w.Range)`, "true true true"},
		{`var ev = new w.Event('x'); (ev instanceof w.Event) + ' ' + (ev instanceof Event) + ' ' + d.dispatchEvent(ev)`, "true false true"},
		{`w.Node.prototype.appendChild !== Node.prototype.appendChild`, "true"},
		// Custom elements of the frame's registry.
		{`class CE extends w.HTMLElement { connectedCallback() { log.push('connected') } }; w.customElements.define('x-a', CE); d.body.innerHTML = '<x-a></x-a>'; (d.body.firstChild instanceof CE) + ' ' + (d.body.firstChild instanceof w.HTMLElement) + ' ' + log.join()`, "true true connected"},
		{`try { w.customElements.define('a', class {}) } catch (e) { e.name + ' ' + (e.constructor === w.DOMException) }`, "SyntaxError true"},
		// The frames of a frame.
		{`d.body.appendChild(d.createElement('iframe')); w.length + ' ' + (w[0] === d.querySelector('iframe').contentWindow) + ' ' + (w[0].parent === w) + ' ' + (w[0].Node !== w.Node)`, "1 true true true"},
	})
	// The listeners of a frame's targets do not run once it is gone.
	check(t, p, [][2]string{
		{`var et = new w.EventTarget(); var n = 0; et.addEventListener('x', () => n++); et.dispatchEvent(new Event('x')); document.querySelector('iframe').remove(); et.dispatchEvent(new Event('x')); n`, "1"},
	})
}

// BenchmarkFrameRealm measures what a same-origin frame whose document a
// script uses costs.
func BenchmarkFrameRealm(b *testing.B) {
	p, h := page(b, `<body>`, "http://example.test/")
	h.queue = make(chan func(), 1<<20)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := p.Eval(fmt.Sprintf(`var f%d = document.createElement('iframe'); document.body.appendChild(f%d); var d = f%d.contentDocument; d.body.appendChild(d.createElement('div')).textContent = 'x'; f%d.remove();`, i, i, i, i)); err != nil {
			b.Fatal(err)
		}
	}
}
