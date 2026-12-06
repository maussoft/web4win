package engine

import "testing"

// TestRobust renders documents with odd structure. None may panic, and
// the page must have a sane size.
func TestRobust(t *testing.T) {
	docs := []string{
		``,
		`<table></table>`,
		`<table><caption>only a caption</caption></table>`,
		`<table><tbody></tbody></table>`,
		`<table><tr></tr></table>`,
		`<table><thead><tr><th>h</thead><tbody></tbody></table>`,
		`<table><tr><td rowspan=5>a<td colspan=0>b</table>`,
		`<table><tr><td colspan=1000>x</table>`,
		`<div style="display:table-row">row without table</div>`,
		`<div style="display:table-cell">cell without table</div>`,
		`<span style="display:table-caption">caption</span>`,
		`<div style="display:flex"></div>`,
		`<div style="display:grid;grid-template-columns:repeat(0,1fr)"><i>a</i></div>`,
		`<div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(100px,1fr))"><i>a</i><i>b</i></div>`,
		`<div style="display:grid;grid-column:5/2"><i style="grid-column:-1/-5">a</i></div>`,
		`<div style="display:flex;flex-wrap:wrap"><div style="flex:1 0 0"></div><div style="width:-5px"></div></div>`,
		`<div style="float:left;width:100%"></div><div style="float:right;width:100%">x</div>text`,
		`<ul><li style="display:list-item;list-style:decimal-leading-zero">x</ul>`,
		`<ol start=-3 reversed><li>a<li>b</ol>`,
		`<p style="position:absolute;inset:0;width:auto">abs</p>`,
		`<p style="position:fixed;bottom:0;right:0">fixed</p>`,
		`<div style="width:calc(100% - 10000px);margin:-500px">neg</div>`,
		`<div style="font-size:0">zero font</div>`,
		`<div style="font-size:100000px">huge font</div>`,
		`<div style="line-height:-1">bad line height</div>`,
		`<div style="padding:100%">padding</div>`,
		`<pre>` + "\t\ttabs\n\n\n" + `</pre>`,
		`<span>inline <div>block in inline</div> more</span>`,
		`<a href=x><table><tr><td>table in a link</table></a>`,
		`<img width=0 height=0><img width=100000 height=100000><img src=x alt="alt text">`,
		`<input type=checkbox checked><input type=radio><select><option>a</select><textarea></textarea><button></button>`,
		`<select></select><select multiple size=3><optgroup label=g></optgroup></select>`,
		`<div style="display:contents"><div style="display:contents">deep contents</div></div>`,
		`<div style="columns:3">columns are not supported but must not break</div>`,
		`<svg width=10 height=10></svg><iframe></iframe><video></video><object></object>`,
		`<p>` + string(make([]byte, 0)) + `&nbsp;&#0;&#xD800;&#x10FFFF;</p>`,
		`<style>@media (min-width:1px){@supports (display:grid){p{color:red}}}</style><p>x`,
		`<style>p::before{content:counter(x) attr(title) "\"";display:block}</style><p title=t>x`,
		`<div style="white-space:pre-wrap;word-break:break-all;overflow-wrap:anywhere">aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa</div>`,
		`<div style="width:1px">` + "日本語のテキスト" + `</div>`,
	}
	// Deep nesting.
	deep := ""
	for range 300 {
		deep += "<div><span>"
	}
	docs = append(docs, deep+"x")
	for _, src := range docs {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("panic for %q: %v", src, r)
				}
			}()
			for _, w := range []float64{0, 1, 320, 1200} {
				p := ParseString(src, "http://x/").Render(fakeFonts{}, w, 600, 1)
				if p.W < w || p.H < 600 || p.W > 1e6 || p.H > 1e7 {
					t.Errorf("page %vx%v at width %v for %q", p.W, p.H, w, src)
				}
			}
		}()
	}
}
