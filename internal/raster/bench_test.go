package raster

import (
	"fmt"
	"strings"
	"testing"

	"github.com/maussoft/web4win/internal/engine"
)

// The benchmarks render large pages like those people read: an article
// with many links, notes and tables, an application page of nested
// flexboxes and cards with a utility style sheet, and a list of stories in
// nested tables. The pages are generated, the same on each run. Compare
// two versions with several counts, and by allocations where the machine
// is busy:
//
//	go test ./internal/raster -run '^$' -bench Render -benchmem -count 5

var benchWords = strings.Fields(`the river station carries older water between
hills and a small town where engineers measured pressure during winter while
several workers repaired valves, pipes and concrete walls; later reports
describe how maintenance improved after 1934, although funding remained
limited until regional authorities agreed on common standards for safety`)

// benchText writes n words, other ones for each seed, with a link now and
// then when links is set.
func benchText(b *strings.Builder, seed, n int, links bool) {
	for i := range n {
		w := benchWords[(seed*31+i*i*7+i*13)%len(benchWords)]
		switch {
		case links && i%11 == 5:
			fmt.Fprintf(b, `<a href="/wiki/%s_%d" title="%s">%s</a> `, w, (seed+i)%97, w, w)
		case links && i%37 == 9:
			fmt.Fprintf(b, `<sup class="reference"><a href="#note-%d">[%d]</a></sup> `, seed+i, seed+i)
		case i%53 == 17:
			fmt.Fprintf(b, `<b>%s</b> `, w)
		case i%71 == 23:
			fmt.Fprintf(b, `<i>%s</i> `, w)
		default:
			b.WriteString(w + " ")
		}
	}
}

// benchArticle is an article of an encyclopedia.
func benchArticle() string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><title>Article</title><style>
:root{--border:#a2a9b1;--link:#36c;--text:#202122}
*{box-sizing:border-box}
body{margin:0;font:14px/1.6 sans-serif;color:var(--text);background:#fff}
a{color:var(--link);text-decoration:none} a:hover{text-decoration:underline} a:visited{color:#6a60b0}
.page{display:flex;max-width:1200px;margin:0 auto}
.side{flex:0 0 180px;font-size:12px;padding:12px}.side ul{list-style:none;margin:0;padding:0}.side li{padding:3px 0}
.content{flex:1;min-width:0;padding:1em}
h1,h2{font-family:serif;font-weight:normal;border-bottom:1px solid var(--border);margin:1em 0 .25em}
p{margin:.5em 0}.infobox{float:right;width:270px;border:1px solid var(--border);background:#f8f9fa;margin:0 0 1em 1em;padding:4px;font-size:88%}
.infobox th{text-align:left;vertical-align:top}
.wikitable{border-collapse:collapse;margin:1em 0}.wikitable th,.wikitable td{border:1px solid var(--border);padding:.2em .4em}
.wikitable tr:nth-child(even){background:#f8f9fa}
.references{columns:2;font-size:90%}sup{line-height:1;font-size:80%}
.navbox ul{display:inline;margin:0;padding:0}.navbox li{display:inline}.navbox li::after{content:" · ";font-weight:bold}.navbox li:last-child::after{content:none}
</style><div class="page"><div class="side"><ul>`)
	for i := range 40 {
		fmt.Fprintf(&b, `<li><a href="/side/%d">`, i)
		benchText(&b, i, 2, false)
		b.WriteString(`</a></li>`)
	}
	b.WriteString(`</ul></div><div class="content"><h1>Article</h1><table class="infobox">`)
	for i := range 15 {
		fmt.Fprintf(&b, `<tr><th>%s</th><td>`, benchWords[i])
		benchText(&b, i, 6, true)
		b.WriteString(`</td></tr>`)
	}
	b.WriteString(`</table>`)
	for s := range 20 {
		fmt.Fprintf(&b, `<h2 id="s%d">Section %d</h2>`, s, s)
		for p := range 4 {
			b.WriteString(`<p>`)
			benchText(&b, s*10+p, 90, true)
			b.WriteString("</p>\n")
		}
		if s%4 == 1 {
			b.WriteString(`<table class="wikitable"><tr><th>Year<th>Place<th>Notes<th>Total</tr>`)
			for r := range 20 {
				fmt.Fprintf(&b, `<tr><td>%d<td><a href="/place/%d">%s</a><td>`, 1900+r, r, benchWords[r])
				benchText(&b, r+s, 8, true)
				fmt.Fprintf(&b, `<td>%d</tr>`, r*r*17)
			}
			b.WriteString(`</table>`)
		}
	}
	b.WriteString(`<ol class="references">`)
	for i := range 150 {
		fmt.Fprintf(&b, `<li id="note-%d"><a href="#s%d">^</a> `, i, i%20)
		benchText(&b, i, 12, true)
		b.WriteString(`</li>`)
	}
	b.WriteString(`</ol><div class="navbox">`)
	for g := range 8 {
		b.WriteString(`<div><ul>`)
		for i := range 25 {
			fmt.Fprintf(&b, `<li><a href="/nav/%d/%d">%s</a></li>`, g, i, benchWords[(g+i)%len(benchWords)])
		}
		b.WriteString(`</ul></div>`)
	}
	b.WriteString(`</div></div></div>`)
	return b.String()
}

// benchUtilities is a style sheet of small utility classes, most of which
// a page does not use, as CSS frameworks have.
func benchUtilities() string {
	var b strings.Builder
	b.WriteString(`*,::before,::after{box-sizing:border-box;border-width:0;border-style:solid;--tw-ring:0 0 #0000;--tw-shadow:0 0 #0000}
body{margin:0;font-family:system-ui,sans-serif;line-height:1.5}a{color:inherit;text-decoration:inherit}ul{list-style:none;margin:0;padding:0}h1,h2,h3,p{margin:0;font-size:inherit}
.flex{display:flex}.grid{display:grid}.flex-col{flex-direction:column}.flex-wrap{flex-wrap:wrap}.flex-1{flex:1 1 0%}.items-center{align-items:center}.justify-between{justify-content:space-between}
.shrink-0{flex-shrink:0}.min-w-0{min-width:0}.rounded{border-radius:.25rem}.border{border-width:1px;border-color:#e5e7eb}.truncate{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.shadow{--tw-shadow:0 1px 3px 0 rgb(0 0 0/.1);box-shadow:var(--tw-ring),var(--tw-shadow)}.font-bold{font-weight:700}.sticky{position:sticky;top:0}
`)
	for _, v := range []struct{ open, prefix, end string }{
		{"", "", ""}, {"", `hover\:`, ":hover"}, {"@media (min-width:640px){", `sm\:`, ""}, {"@media (min-width:1024px){", `lg\:`, ""}, {"@media (prefers-color-scheme:dark){", `dark\:`, ""},
	} {
		b.WriteString(v.open)
		for i := range 25 {
			for _, p := range []string{"p-%d{padding:%srem}", "px-%d{padding-left:%[2]srem;padding-right:%[2]srem}", "py-%d{padding-top:%[2]srem;padding-bottom:%[2]srem}", "m-%d{margin:%srem}", "mt-%d{margin-top:%srem}", "gap-%d{gap:%srem}", "w-%d{width:%srem}", "h-%d{height:%srem}", "text-%d{font-size:calc(.75rem + %srem / 4)}", "cols-%d{grid-template-columns:repeat(%[1]d,minmax(0,1fr))}", "bg-%d{background-color:rgb(%[1]d 99 235/.1)}", "c-%d{color:rgb(%[1]d 41 55)}"} {
				name, body, _ := strings.Cut(fmt.Sprintf(p+"%[3]s", i, fmt.Sprint(float64(i)/4), ""), "{")
				b.WriteString("." + v.prefix + name + v.end + "{" + body + "\n")
			}
		}
		if v.open != "" {
			b.WriteString("}\n")
		}
	}
	return b.String()
}

// benchApp is a page of nested flexboxes and a grid of cards.
func benchApp() string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><title>App</title><style>` + benchUtilities() + `</style><body class="flex flex-col c-17">
<header class="flex items-center justify-between px-6 py-3 border sticky"><a href="/" class="font-bold text-4">Site</a><nav class="flex gap-4">`)
	for i := range 8 {
		fmt.Fprintf(&b, `<a href="/%d" class="px-3 py-2 rounded hover:bg-5">%s</a>`, i, benchWords[i])
	}
	b.WriteString(`</nav></header><div class="flex flex-1"><aside class="w-24 shrink-0 p-4 flex flex-col gap-2">`)
	for i := range 60 {
		fmt.Fprintf(&b, `<a href="/docs/%d" class="flex items-center gap-2 px-2 py-1 rounded"><span class="w-4 h-4 bg-9 shrink-0"></span><span class="flex-1 truncate">`, i)
		benchText(&b, i, 4, false)
		b.WriteString(`</span></a>`)
	}
	b.WriteString(`</aside><main class="flex flex-col flex-1 min-w-0 p-6 gap-6">`)
	for s := range 10 {
		fmt.Fprintf(&b, `<section class="flex flex-col gap-4"><h2 class="font-bold text-5">Section %d</h2><div class="grid cols-1 sm:cols-2 lg:cols-3 gap-4">`, s)
		for c := range 12 {
			b.WriteString(`<article class="flex flex-col border rounded shadow p-4 gap-3"><div class="flex items-center justify-between"><h3 class="font-bold">`)
			benchText(&b, s+c, 3, false)
			fmt.Fprintf(&b, `</h3><span class="text-1 px-2 rounded bg-7">%d</span></div><div class="flex flex-col flex-1"><p class="flex-1">`, c*s)
			benchText(&b, s*12+c, 30, true)
			b.WriteString(`</p></div><ul class="flex flex-wrap gap-2">`)
			for i := range 5 {
				fmt.Fprintf(&b, `<li class="px-2 py-1 bg-3 rounded text-1">%s</li>`, benchWords[(s+c*3+i)%len(benchWords)])
			}
			b.WriteString(`</ul><div class="flex items-center gap-3"><span class="w-8 h-8 rounded bg-12 shrink-0"></span><div class="flex flex-col min-w-0"><span class="truncate">`)
			benchText(&b, c, 5, false)
			b.WriteString(`</span><span class="text-1 c-9">two days ago</span></div></div></article>`)
		}
		b.WriteString(`</div></section>`)
	}
	b.WriteString(`</main></div></body>`)
	return b.String()
}

// benchNews is a list of stories in nested tables, with little style.
func benchNews() string {
	var b strings.Builder
	b.WriteString(`<html><head><style>body{font-family:sans-serif;font-size:10pt;color:#828282}td{font-size:10pt}a:link{color:#000;text-decoration:none}a:visited{color:#828282}.sub{font-size:7pt}.sub a:link{color:#828282}</style></head><body><center><table width="85%" cellpadding="0" cellspacing="0" bgcolor="#f6f6ef"><tr><td><table cellpadding="0" cellspacing="0">`)
	for i := range 300 {
		fmt.Fprintf(&b, `<tr class="story"><td align="right" valign="top"><span>%d.</span></td><td valign="top"><center><a href="vote?id=%d">^</a></center></td><td><span><a href="https://example.com/story/%d">`, i+1, i, i)
		benchText(&b, i, 9, false)
		fmt.Fprintf(&b, `</a> (<a href="from?site=%d">example.com</a>)</span></td></tr><tr><td colspan="2"></td><td class="sub"><span>%d points by <a href="user?id=%d">%s</a> <a href="item?id=%d">3 hours ago</a> | <a href="hide?id=%d">hide</a> | <a href="item?id=%d">%d comments</a></span></td></tr><tr style="height:5px"></tr>`, i, i*7%400, i, benchWords[i%len(benchWords)], i, i, i, i*3%200)
	}
	b.WriteString(`</table></td></tr></table></center></body></html>`)
	return b.String()
}

// BenchmarkRender measures the first render of a page: parsing, the
// cascade, the layout and the display list, with the fonts loaded and the
// widths of the words measured before, as GDI keeps them too.
func BenchmarkRender(b *testing.B) {
	for _, p := range []struct {
		name string
		src  string
	}{{"Article", benchArticle()}, {"App", benchApp()}, {"News", benchNews()}} {
		b.Run(p.name, func(b *testing.B) {
			fonts := &Fonts{}
			b.ReportAllocs()
			for b.Loop() {
				engine.ParseString(p.src, "https://example.com/page").Render(fonts, 1280, 900, 1)
			}
		})
	}
}
