package engine

// uaCSS is the default style sheet, after the one in the HTML standard.
const uaCSS = `
html, address, blockquote, body, dd, div, dl, dt, fieldset, form, frame, frameset,
h1, h2, h3, h4, h5, h6, noframes, ol, p, ul, center, dir, hr, menu, pre,
article, aside, footer, header, hgroup, main, nav, section, figure, figcaption,
legend, details, summary, dialog[open], search, optgroup { display: block }
head, script, style, link, meta, title, template, noembed, param, datalist,
area, base, basefont, [hidden], dialog, rp, source, track, noscript[data-web4win-hide], noscript[-w4w-script] { display: none }
input[type=hidden i] { display: none !important }
li { display: list-item; text-align: match-parent }
table { display: table; border-spacing: 2px; border-collapse: separate; box-sizing: border-box; text-indent: 0 }
caption { display: table-caption; text-align: center }
thead { display: table-header-group; vertical-align: middle }
tbody { display: table-row-group; vertical-align: middle }
tfoot { display: table-footer-group; vertical-align: middle }
tr { display: table-row; vertical-align: inherit }
table > tr { vertical-align: middle }
td, th { display: table-cell; vertical-align: inherit; padding: 1px }
th { font-weight: bold; text-align: -web4win-th-center }
col { display: table-column }
thead, tbody, tfoot, tr { border-color: inherit }
table:is([rules=none i], [rules=groups i], [rules=rows i], [rules=cols i], [rules=all i],
  [frame=void i], [frame=above i], [frame=below i], [frame=hsides i], [frame=lhs i],
  [frame=rhs i], [frame=vsides i], [frame=box i], [frame=border i]),
table:is([rules=none i], [rules=groups i], [rules=rows i], [rules=cols i], [rules=all i])
  > :is(tr, thead > tr, tbody > tr, tfoot > tr) > :is(td, th) { border-color: black }
colgroup { display: table-column-group }
body { margin: 8px }
p, dl, multicol { margin-block: 1em }
blockquote, figure { margin-block: 1em; margin-inline: 40px }
dd { margin-inline-start: 40px }
address, cite, dfn, em, i, var { font-style: italic }
b, strong { font-weight: bolder }
:where(:heading) { font-weight: bold }
:where(:heading(1)) { font-size: 2em; margin-block: 0.67em }
:where(:heading(2)) { font-size: 1.5em; margin-block: 0.83em }
:where(:heading(3)) { font-size: 1.17em; margin-block: 1em }
:where(:heading(4)) { margin-block: 1.33em }
:where(:heading(5)) { font-size: 0.83em; margin-block: 1.67em }
:where(:heading(6, 7, 8, 9)) { font-size: 0.67em; margin-block: 2.33em }
article h1, aside h1, nav h1, section h1 { font-size: 1.5em; margin-block: 0.83em }
pre, listing, xmp, plaintext { white-space: pre; margin-block: 1em }
pre, code, kbd, samp, tt, listing, xmp, plaintext { font-family: monospace; text-autospace: no-autospace }
pre code, pre kbd, pre samp, pre tt { font-size: 1em }
textarea { font-family: monospace }
ul, ol, menu, dir { margin-block: 1em; padding-inline-start: 40px; counter-reset: list-item }
ol { list-style-type: decimal }
ul ul, ol ul, ul ol, ol ol, menu ul, ul menu { margin-block: 0 }
ul ul, ol ul, menu ul { list-style-type: circle }
ul ul ul, ul ol ul, ol ul ul, ol ol ul { list-style-type: square }
u, ins { text-decoration: underline }
s, strike, del { text-decoration: line-through }
big { font-size: larger }
small { font-size: smaller }
sub { vertical-align: sub; font-size: smaller }
sup { vertical-align: super; font-size: smaller }
nobr { white-space: nowrap }
center { text-align: -webkit-center }
a:link, a[href] { color: #0000EE; text-decoration: underline; cursor: pointer }
a:visited { color: #551A8B }
slot { display: contents }
mark { background-color: yellow; color: black }
abbr[title], acronym[title] { text-decoration: dotted underline }
hr { color: gray; border-style: inset; border-width: 1px; margin: 0.5em auto; overflow: hidden }
fieldset { margin: 0 2px; padding: 0.35em 0.75em 0.625em; border: 2px groove #ddd }
legend { padding: 0 2px }
legend[align=left i] { justify-self: left }
legend[align=center i] { justify-self: center }
legend[align=right i] { justify-self: right }
img { display: inline-block }
marquee { display: inline-block; text-align: initial; overflow: hidden !important }
iframe { border: 2px inset #eee; display: inline-block }
video, audio, canvas, object, embed { display: inline-block }
audio:not([controls]) { display: none !important }
input::placeholder, textarea::placeholder { color: #757575 }
meter, progress { display: inline-block; box-sizing: border-box; vertical-align: -0.2em }
details > summary:first-of-type { display: list-item; counter-increment: list-item 0; list-style: disclosure-closed inside }
details[open] > summary:first-of-type { list-style-type: disclosure-open }
details::details-content { display: block }
details:not([open])::details-content { content-visibility: hidden }
input, select, button, textarea { display: inline-block; font: 13.333px Arial, sans-serif; color: black; letter-spacing: normal; word-spacing: normal; text-transform: none; text-indent: 0; text-align: start }
input, textarea { background-color: white; border: 2px inset #767676; padding-block: 1px; padding-inline: 2px }
select, button, input[type=checkbox], input[type=radio], input[type=submit], input[type=button], input[type=reset], input[type=image],
input[type=file], input[type=range], input[type=color] { box-sizing: border-box }
input[type=checkbox], input[type=radio] { margin: 3px 3px 3px 4px; padding: 0; border: none; background-color: transparent }
input[type=submit], input[type=button], input[type=reset], button {
  width: auto; height: auto; padding-block: 1px; padding-inline: 6px; border: 2px outset #767676; background-color: #efefef; text-align: center; white-space: nowrap }
::scroll-button(*) { display: inline-block; font: 13.333px Arial, sans-serif; color: black; letter-spacing: normal; word-spacing: normal;
  text-transform: none; text-indent: 0; box-sizing: border-box; padding-block: 1px; padding-inline: 6px; border: 2px outset #767676; background-color: #efefef;
  text-align: center; white-space: nowrap }
::scroll-marker, ::column::scroll-marker { color: #0000EE; text-decoration: underline; cursor: pointer }
input[type=file]::file-selector-button { margin-inline-end: 4px; padding-block: 1px; padding-inline: 6px; border: 2px outset #767676;
  background-color: #efefef; color: black }
::marker { unicode-bidi: isolate; font-variant-numeric: tabular-nums; white-space-collapse: preserve; text-transform: none }
::scroll-marker-group { contain: layout size !important }
input[type=image] { padding: 0; border: none; background-color: transparent }
select { border: 1px solid #767676; background-color: white; padding-block: 0; padding-inline: 2px }
select[multiple] { height: auto }
textarea { white-space: pre-wrap; font-size: 13.333px; vertical-align: text-bottom }
input:not([type=range i], [type=checkbox i], [type=radio i]) { overflow: clip !important; overflow-clip-margin: 0 !important }
input[type=file] { border: none; background: none; width: auto }
input[type=range] { padding: 0; border: none; background: none }
input[type=color] { inline-size: 50px; block-size: 27px }
option { display: block; white-space: nowrap }
[dir]:dir(ltr) { direction: ltr }
[dir]:dir(rtl) { direction: rtl }
[dir]:not(html):not(bdo), bdi { unicode-bidi: isolate }
bdo { unicode-bidi: bidi-override }
bdi:not([dir]) { unicode-bidi: plaintext }
:is(pre, textarea)[dir=auto i]:not(bdo) { unicode-bidi: plaintext }
q::before { content: open-quote }
q::after { content: close-quote }
br::before { content: "\A"; white-space: pre-line }
ruby { display: ruby }
rb { display: ruby-base }
rt { display: ruby-text }
rtc { display: ruby-text-container }
rtc, rt { font-size: 50%; line-height: 1; text-emphasis: none; text-indent: 0 }
rtc:lang(zh), rt:lang(zh) { ruby-align: center }
rtc:lang(zh-TW), rt:lang(zh-TW) { font-size: 30% }
rtc > rt { font-size: inherit }
ruby, rb, rt, rtc { unicode-bidi: isolate }
noscript { display: block }
span > noscript, a > noscript, p > noscript { display: inline }
svg:not(:root) { overflow: hidden }
`

// uaQuirksCSS is added to uaCSS for documents in quirks mode, after the
// HTML standard. Its border-box sizing of input and textarea is left out:
// their widths here are fixed rather than intrinsic.
const uaQuirksCSS = `
img[align=left i] { margin-right: 3px }
img[align=right i] { margin-left: 3px }
li { list-style-position: inside }
li :is(dir, menu, ol, ul) { list-style-position: outside }
:is(dir, menu, ol, ul) :is(dir, menu, ol, ul, li) { list-style-position: unset }
table { font-weight: initial; font-style: initial; font-variant: initial; font-size: initial; line-height: initial; white-space: initial; text-align: initial }
form { margin-block-end: 1em }
`

// webkitBoxDisplay values above are handled in the style code.
