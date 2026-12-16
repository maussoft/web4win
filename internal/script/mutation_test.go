package script

import "testing"

func TestMutationObserver(t *testing.T) {
	p, _ := page(t, `<!doctype html><body><div id=a><p id=b>one</p></div><script>
var log = [];
var show = (r) => r.type + ':' + (r.target.id || r.target.nodeName) +
  (r.addedNodes.length ? ' +' + [...r.addedNodes].map(n => n.nodeName).join(',') : '') +
  (r.removedNodes.length ? ' -' + [...r.removedNodes].map(n => n.nodeName).join(',') : '') +
  (r.attributeName ? ' ' + r.attributeName : '') + (r.oldValue !== null ? '=' + r.oldValue : '');
var mo = new MutationObserver((rs, o) => { log.push(rs.map(show).join(';')); });
var a = document.getElementById('a');
mo.observe(a, { childList: true, attributes: true, attributeOldValue: true, characterData: true, characterDataOldValue: true, subtree: true });
</script>`, "http://example.test/")
	run := func(code string) string {
		t.Helper()
		eval(t, p, `log = []; `+code)
		return eval(t, p, `log.join('|')`)
	}
	for _, c := range [][2]string{
		{`a.appendChild(document.createElement('i'))`, "childList:a +I"},
		{`a.setAttribute('title', 'x'); a.setAttribute('title', 'y')`, "attributes:a title;attributes:a title=x"},
		{`document.getElementById('b').firstChild.data = 'two'`, "characterData:#text=one"},
		{`a.innerHTML = '<b></b><u></u>'`, "childList:a +B,U -P,I"},
		{`var s = a.firstChild; a.removeChild(s); s.setAttribute('x', '1')`, "childList:a -B;attributes:B x"},
		{`var f = document.createDocumentFragment(); f.append(document.createElement('em'), 't'); a.appendChild(f)`, "childList:a +EM,#text"},
		{`a.insertAdjacentHTML('afterbegin', '<q></q><q></q>')`, "childList:a +Q,Q"},
		{`a.textContent = 'x'; mo.takeRecords().length`, ""},
		{`var u = a.lastChild; a.replaceChild(document.createElement('b'), u)`, "childList:a +B -#text"},
		{`a.replaceChildren(a.firstChild)`, "childList:a +B -B"},
		{`a.firstChild.outerHTML = '<s></s>'`, "childList:a +S -B"},
		{`var t = document.createTextNode('ab'); a.append(t); t.splitText(1); a.normalize()`, "childList:a +#text;childList:a +#text;characterData:#text=ab;characterData:#text=a;childList:a -#text"},
		{`mo.disconnect(); a.id = 'c'`, ""},
	} {
		if got := run(c[0]); got != c[1] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[1])
		}
	}
	// The records come in a microtask, after the script.
	if got := eval(t, p, `var seen = []; new MutationObserver(rs => seen.push(rs.length)).observe(document.body, { childList: true });
document.body.append('x'); document.body.append('y'); var now = seen.length; Promise.resolve().then(() => {}); now`); got != "0" {
		t.Errorf("delivered at once: %s", got)
	}
	if got := eval(t, p, `seen.join()`); got != "2" {
		t.Errorf("seen %q", got)
	}
	if got := eval(t, p, `var e; try { new MutationObserver(() => {}).observe(document.body, {}); } catch (x) { e = x.name } e`); got != "TypeError" {
		t.Errorf("observe without what: %s", got)
	}
}

func TestMutationObserverOrder(t *testing.T) {
	p, _ := page(t, `<!doctype html><body><div id=a><p id=b><i id=c></i></p></div><script id=s></script>`, "http://example.test/")
	// The observers are notified in the order they were made, and a removed
	// node stays observed until then.
	eval(t, p, `var order = []; var one = new MutationObserver(() => order.push('one')); var two = new MutationObserver((rs) => order.push('two:' + rs.map(r => r.target.id + r.attributeName).join()));
one.observe(a, { childList: true }); two.observe(a, { attributes: true, subtree: true });
b.remove(); c.setAttribute('x', '1')`)
	if got := eval(t, p, `order.join()`); got != "one,two:cx" {
		t.Errorf("order %q", got)
	}
	// A script without text runs once it gets some.
	if got := eval(t, p, `var ran = 0; s.appendChild(document.createTextNode('ran++')); s.appendChild(document.createTextNode('ran++')); ran`); got != "1" {
		t.Errorf("the empty script ran %s times", got)
	}
}

func TestNamedAccess(t *testing.T) {
	p, _ := page(t, `<!doctype html><body><div id=box></div><form name=f></form><img name=pic><a name=no></a><template><i id=in></i></template>
<script>var first = box.nodeName + (window.f && f.nodeName) + typeof pic + typeof no + typeof window.in;</script>`, "http://example.test/")
	for _, c := range [][2]string{
		{`first`, "DIVFORMobjectundefinedundefined"},
		{`document.body.insertAdjacentHTML('beforeend', '<p id=later></p>')`, ""},
		{`later.nodeName + ('later' in window)`, "Ptrue"},
		{`box.remove()`, ""},
		{`typeof box`, "undefined"},
		{`later = 5; later`, "5"},
		{`typeof location.href`, "string"},
	} {
		if got := eval(t, p, c[0]); got != c[1] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[1])
		}
	}
}

func TestBareWindowFunctions(t *testing.T) {
	p, _ := page(t, `<!doctype html><script>var heard = 0; addEventListener('x', () => heard++); dispatchEvent(new Event('x'));</script>`, "http://example.test/")
	if got := eval(t, p, `heard`); got != "1" {
		t.Errorf("heard %s", got)
	}
}

func TestIntersectionObserver(t *testing.T) {
	p, h := page(t, `<!doctype html><body><div id=a></div><script>
var seen = [];
new IntersectionObserver((es) => { for (var e of es) seen.push(e.target.id + ':' + e.isIntersecting + ':' + e.intersectionRatio); }, { threshold: [0, 1] }).observe(a);
</script>`, "http://example.test/")
	look := func(want string) {
		t.Helper()
		h.wait(t, func() bool { return eval(t, p, `seen.join()`) != "" })
		if got := eval(t, p, `var s = seen.join(); seen = []; s`); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	look("a:true:1")
	h.top = 596 // half in the viewport
	p.DispatchWindow("scroll")
	look("a:true:0.5")
	h.top = 1000
	p.DispatchWindow("resize")
	look("a:false:0")
}
