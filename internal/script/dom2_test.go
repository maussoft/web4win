package script

import "testing"

// expect evaluates expressions and checks what they give.
// The elements with an id are in variables of that name.
func expect(t *testing.T, p *Page, cases [][2]string) {
	t.Helper()
	eval(t, p, `for (const e of document.querySelectorAll('[id]')) window[e.id] = e`)
	for _, c := range cases {
		if got := eval(t, p, c[0]); got != c[1] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[1])
		}
	}
}

func TestGetComputedStyle(t *testing.T) {
	p, _ := page(t, `<!DOCTYPE html><style>p { white-space: pre-wrap } p:last-child { color: rgb(0, 128, 0); z-index: 2; position: relative }
	#x::before { content: "a" } .hide { display: none }</style><div><p id=x>a</p><p id=y>b</p></div><div class=hide><b id=z>c</b></div>`, "http://x/")
	expect(t, p, [][2]string{
		{`getComputedStyle(x).whiteSpace`, "pre-wrap"},
		{`getComputedStyle(y).color`, "rgb(0, 128, 0)"},
		{`getComputedStyle(y).zIndex`, "2"},
		{`getComputedStyle(y).getPropertyValue('z-index')`, "2"},
		{`y.parentNode.removeChild(y); getComputedStyle(x).zIndex`, "2"},
		{`getComputedStyle(x, '::before').content`, `"a"`},
		{`getComputedStyle(x, '::after').content`, "none"},
		{`getComputedStyle(z).fontWeight`, "700"},
		{`getComputedStyle(z).display`, "inline"},
		{`getComputedStyle(document.createElement('p')).display`, ""},
		{`x.style.color = 'blue'; getComputedStyle(x).color`, "rgb(0, 0, 255)"},
		{`try { getComputedStyle(x).color = 'red'; 'no' } catch (e) { e.name }`, "NoModificationAllowedError"},
		{`getComputedStyle(x).length > 50`, "true"},
	})
}

func TestTables(t *testing.T) {
	p, _ := page(t, `<!DOCTYPE html><table id=t><tr><td>a<td>b</table>`, "http://x/")
	expect(t, p, [][2]string{
		{`t.rows.length + ',' + t.tBodies.length + ',' + t.rows[0].cells.length`, "1,1,2"},
		{`t.rows[0].cells[1].cellIndex`, "1"},
		{`var h = t.createTHead(); h === t.tHead && t.firstChild === h`, "true"},
		{`var r = h.insertRow(); r.rowIndex + ',' + r.sectionRowIndex + ',' + t.rows[1].rowIndex`, "0,0,1"},
		{`var c = t.createCaption(); t.firstChild === c && t.createCaption() === c`, "true"},
		{`var f = t.createTFoot(); f.insertRow(0); t.rows.length + ',' + (t.rows[2].parentNode === f)`, "3,true"},
		{`t.deleteRow(-1); t.deleteCaption(); t.deleteTHead(); t.deleteTFoot(); t.rows.length + ',' + t.childNodes.length`, "1,1"},
		{`t.rows[0].insertCell(0).cellIndex + ',' + t.rows[0].cells.length`, "0,3"},
		{`try { t.insertRow(5) } catch (e) { e.name }`, "IndexSizeError"},
		{`var u = document.createElement('table'); u.insertRow(0).parentNode.tagName`, "TBODY"},
		{`t.tBodies[0] instanceof HTMLTableSectionElement`, "true"},
	})
}

func TestFormControls(t *testing.T) {
	p, _ := page(t, `<!DOCTYPE html><form id=f name=login><input name=user><input type=image name=im><input type=radio name=r value=1><input type=radio name=r value=2></form><input id=out form=f name=extra>`, "http://x/")
	expect(t, p, [][2]string{
		{`f.elements.length + ',' + f.length`, "4,4"},
		{`f.elements.user === f.elements[0] && f.user === f.elements[0] && f[0] === f.elements[0]`, "true"},
		{`f.elements.extra === out && out.form === f`, "true"},
		{`f.elements.r.length + ',' + f.elements.r.value`, "2,"},
		{`f.elements.r[1].checked = true; f.elements.r.value`, "2"},
		{`f.elements.r[0].checked = true; f.elements.r[1].checked`, "false"},
		{`f.elements.nothing === undefined && f.elements.namedItem('nothing') === null`, "true"},
		{`document.forms.login === f`, "true"},
		{`var g = document.createElement('form'), i = document.createElement('input'); i.name = 'a'; g.appendChild(i); g.elements.length + ',' + (g.elements.a === i) + ',' + (i.form === g)`, "1,true,true"},
		{`document.body.appendChild(i); i.form === null`, "true"},
		{`var a = document.createElement('input'); a.type = 'radio'; a.name = 'q'; g.appendChild(a); var b = a.cloneNode(true); g.appendChild(b); a.checked = true; b.checked = true; a.checked`, "false"},
		{`var o = document.createElement('object'); o.setAttribute('data', 'x.html'); o.data`, "http://x/x.html"},
	})
}
