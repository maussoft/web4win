package browser

// HomePage is the start page (about:home): a search box and the official
// download links of other browsers.
const HomePage = `<!doctype html>
<html>
<head>
<title>web4win</title>
<style>
body { font-family: "Segoe UI", system-ui, sans-serif; margin: 0; color: #1b1b1b; background: #f3f3f3 }
.wrap { max-width: 720px; margin: 0 auto; padding: 48px 24px }
h1 { font-size: 34px; font-weight: 600; margin: 0 0 4px }
.sub { color: #555; margin: 0 0 32px }
form.search { display: flex; margin-bottom: 40px }
form.search input[type=text] { flex: 1; box-sizing: border-box; height: 38px; font-size: 16px; padding: 4px 10px; border: 1px solid #8a8a8a; border-radius: 4px 0 0 4px; background: white }
form.search button { box-sizing: border-box; height: 38px; padding: 0 18px; font-size: 15px; border: 1px solid #005fb8; background: #005fb8; color: white; border-radius: 0 4px 4px 0 }
h2 { font-size: 20px; font-weight: 600; margin: 0 0 12px }
.cards { display: grid; grid-template-columns: repeat(2, 1fr); gap: 12px }
.card { background: white; border: 1px solid #e0e0e0; border-radius: 6px; padding: 14px 16px }
.card b { display: block; font-size: 16px; margin-bottom: 6px }
.card a { color: #005fb8 }
.card .small { font-size: 13px; color: #666; margin-top: 6px }
.note { font-size: 13px; color: #666; margin-top: 28px; line-height: 1.5 }
</style>
</head>
<body>
<div class="wrap">
<h1>web4win</h1>
<p class="sub">A small web browser without JavaScript.</p>
<form class="search" action="https://html.duckduckgo.com/html/" method="post">
<input type="text" name="q" placeholder="Search with DuckDuckGo or type an address above">
<button type="submit">Search</button>
</form>
<h2>Get another browser</h2>
<div class="cards">
<div class="card"><b>Firefox</b>
<a href="https://download.mozilla.org/?product=firefox-latest-ssl&amp;os=win64&amp;lang=en-US">Download for Windows (64-bit)</a>
<div class="small"><a href="https://download.mozilla.org/?product=firefox-latest-ssl&amp;os=win64-aarch64&amp;lang=en-US">ARM64</a> &middot; <a href="https://www.mozilla.org/firefox/all/">other languages</a></div></div>
<div class="card"><b>Google Chrome</b>
<a href="https://dl.google.com/chrome/install/latest/chrome_installer.exe">Download for Windows</a>
<div class="small"><a href="https://www.google.com/chrome/">chrome website</a></div></div>
<div class="card"><b>Brave</b>
<a href="https://laptop-updates.brave.com/latest/winx64">Download for Windows (64-bit)</a>
<div class="small"><a href="https://brave.com/download/">brave website</a></div></div>
<div class="card"><b>Microsoft Edge</b>
Edge comes with Windows.
<div class="small"><a href="https://www.microsoft.com/edge/download">edge website</a></div></div>
</div>
<p class="note">Downloads are saved in your Downloads folder. When one is done web4win asks whether to
run it. Installers are checked by Windows SmartScreen like downloads of any other browser.</p>
</div>
</body>
</html>
`
