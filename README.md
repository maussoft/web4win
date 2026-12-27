# web4win

A small web browser for Windows, written in Go with
[Windigo](https://github.com/rodrigocfd/windigo). Its first job is to get
another browser onto a machine: the start page has direct download links for
Firefox, Chrome and Brave, and a search box. It is also good enough for
reading documentation, search results and sites with a modest amount of
JavaScript.

web4win does not embed a browser engine. It parses HTML and CSS, lays out the
page and paints it with GDI itself, so the program is a single executable of
about 33 MB that needs nothing but Windows 10 or later.

![web4win](screenshot.png)

## Features

- HTML5 parsing.
- JavaScript (ES2020, by [goja](https://github.com/dop251/goja)): scripts
  run as the page loads, in order, with `defer`, `async` and
  `document.write`; a DOM with events, forms, timers, `fetch` and
  `XMLHttpRequest` (with CORS), cookies without the HttpOnly ones,
  `localStorage` kept per site, mutation and intersection observers,
  canvas 2D drawing, `alert`, `confirm` and `prompt` dialogs, and scripts
  in frames, ES modules with import maps and dynamic `import()`. Modules
  and syntax that goja lacks are converted by
  [esbuild](https://github.com/evanw/esbuild). A script gets 10 seconds of
  time at once.
- CSS: the cascade with specificity and `!important`, inheritance, custom
  properties (`var()`), `calc()`, `min()`, `max()` and `clamp()`, media
  queries, `@import` and `@supports`.
- Layout: blocks with margin collapsing, floats and clear, inline text with
  line breaking, alignment and justification, inline blocks, tables with
  colspan and rowspan, flexbox, a simple grid, relative, absolute, fixed and
  sticky (as relative) positioning, list markers, `::before` and `::after`.
- Painting: backgrounds with images and linear gradients, borders with
  radius, opacity, z-index, overflow clipping, `object-fit`. Rounded
  corners, circles and other curved shapes and clips are antialiased in
  software; text keeps the ClearType of GDI.
- Images: PNG, JPEG, GIF, WebP and BMP, with `srcset` and `<picture>`.
- Forms: text fields (native edit boxes), password fields, text areas,
  checkboxes, radio buttons, selects, submit and reset buttons, GET and POST.
- Boxes with `overflow: auto` or `scroll` scroll with the wheel, the keys
  and an overlay scroll bar.
- Back and forward with the scroll position kept, reload, stop, home, zoom,
  view source, a context menu for links, and meta refresh.
- Cookies, redirects, gzip and the usual charsets.
- Only secure connections: an `http://` address is loaded over `https://`,
  and a site without a valid certificate is not loaded at all. Only
  `localhost` and other loopback addresses are reached over plain http.
- Downloads go to the Downloads folder. A file is written as `.part` and
  renamed when it is complete, and it gets the mark of the web
  (`Zone.Identifier`), so SmartScreen checks an installer before it runs,
  like it does for files from any other browser. When a download is done
  web4win asks whether to open it.

Animations do not play: each animated element
shows one frame.

## Install

Download `web4win-<version>-amd64.msi` from the
[releases](https://github.com/maussoft/web4win/releases) and run it. It
installs `web4win.exe` in `%LOCALAPPDATA%\Programs\web4win` and adds a
"web4win" shortcut to the Start menu. It installs for the current user only,
so it does not need admin rights. Newer versions replace older ones. It does
not make itself the default browser.

To use it without installing, download `web4win-<version>-amd64.exe` instead
and run it from anywhere, for example from a USB stick on a fresh Windows.
It is the same program the installer installs. For Windows on ARM there is
`web4win-<version>-arm64.exe`, a native build that is only available as a
portable exe.

Each release has a `SHA256SUMS` file. To check a download, compare its hash
with the one listed there, for example in PowerShell:

    Get-FileHash web4win-<version>-amd64.exe

The installer and the exes are signed with a Certum code signing certificate
issued to Maussoft B.V. To check, right-click the file in Explorer, choose
Properties and open the "Digital Signatures" tab. SmartScreen may still warn
about a new release until enough people have downloaded it ("More info", "Run
anyway"). Do not run a file that is not signed by Maussoft B.V.

It runs on 64-bit Windows 10 and 11.

### Linux

On Linux web4win needs GTK 4.12 or newer. On Debian and Ubuntu (Ubuntu 24.04
or newer, Debian 13 or newer) download `web4win_<version>_amd64.deb`, or
`web4win_<version>_arm64.deb` for 64-bit ARM, and install it with

    sudo apt install ./web4win_<version>_amd64.deb

which also installs `libgtk-4-1`. It puts `web4win` in `/usr/bin` and adds
web4win to the applications menu. To remove it: `sudo apt remove web4win`.

On other distributions, install GTK 4 and download
`web4win-<version>-linux-amd64.tar.gz` (or `-linux-arm64.tar.gz`). It has
the `web4win` program, which runs from anywhere, and `web4win.desktop` and
`web4win.png` to add it to the menu yourself: put the program in your PATH,
for example in `~/.local/bin`, `web4win.desktop` in
`~/.local/share/applications` and `web4win.png` in
`~/.local/share/icons/hicolor/256x256/apps`.

The Linux files are not signed; check them against `SHA256SUMS`:

    sha256sum -c --ignore-missing SHA256SUMS

"Check for updates" opens the download page on Linux.

web4win checks for a newer release on request: the menu button (⋯) right of
the address bar has "Check for updates". An installed web4win downloads the
MSI, installs it and starts again; a portable copy opens the download page.
The MSI is only installed when its SHA-256 is the one in the release's
SHA256SUMS and it is signed by Maussoft B.V. Nothing is checked automatically.

## Keyboard

| Keys | Action |
| --- | --- |
| Ctrl+L, Alt+D, F6 | Address bar |
| Enter in the address bar | Go to the address, or search for the text |
| Up, Down in the address bar | Pick a page from the history list that shows while typing |
| Alt+Down, F4 in the address bar | Show the most recently visited pages |
| Shift+Delete in the history list | Remove the selected page from the history |
| Esc in the address bar | Close the history list, then undo the typing |
| Alt+Left, Backspace | Back |
| Alt+Right, Shift+Backspace | Forward |
| F5, Ctrl+R | Reload |
| Esc | Stop |
| Alt+Home | Start page |
| Ctrl+Plus, Ctrl+Minus, Ctrl+0, Ctrl+wheel | Zoom |
| Ctrl+C, Ctrl+A | Copy and select all (drag over the page to select) |
| Ctrl+U | View page source (in a new tab) |
| Ctrl+J | Open the Downloads folder |
| Alt+F | The menu of the menu button (⋯) |
| Ctrl+T | New tab |
| Ctrl+W, Ctrl+F4, middle click on a tab | Close the tab (the window with its last tab) |
| Ctrl+Shift+T | Reopen the last closed tab |
| Ctrl+Tab, Ctrl+PgDn | Next tab |
| Ctrl+Shift+Tab, Ctrl+PgUp | Previous tab |
| Ctrl+1 to Ctrl+8, Ctrl+9 | That tab, the last tab |
| Ctrl+click, middle click | Open a link in a new tab, in the background |
| Shift+click | Open a link in a new window |
| Ctrl+N | New window |

## Data

web4win keeps no log. When you record a problem in bugs4win, web4win sends to
it what you do and what it does, with pictures of its windows, until you stop the
recording. What you type in password boxes is left out.

## Build (on Linux)

Install the tools once:

    sudo apt install jq wixl msitools wine gh
    go install github.com/tc-hib/go-winres@latest
    go install github.com/mevdschee/simplysign-go/cmd/ssctl@latest

The icon, manifest (visual styles, DPI awareness) and version info are compiled
from `winres/` into `cmd/web4win/rsrc_windows_<arch>.syso`, which is not
committed. `run.sh` and `release.sh` generate it.

    go test ./...
    ./run.sh [url]

`run.sh` builds `web4win.exe` and runs it with Wine. `./run.sh --demo` shows
the start page with an empty history and keeps no history, for screenshots. If web4win stops
unexpectedly, the reason is in `%LOCALAPPDATA%\web4win\crash.log`, or in what
bugs4win recorded if you were recording a problem.

`./screenshot.sh` makes the picture in this readme, with `--demo`
in Wine and the title bar of Windows 11 drawn around it.

On Linux there is the start of a version with [GTK](https://gtk.org) 4.12 or
newer, which has to be installed (`libgtk-4-1` on Debian and Ubuntu; building
needs no C compiler or header files). It works as on Windows:

    go run ./cmd/web4win https://example.com

`cmd/web4png` renders a page to a PNG image without Windows, with the Go
fonts. It is handy for working on the layout engine:

    go run ./cmd/web4png -w 1100 -h 800 https://example.com page.png
    go run ./cmd/web4png -full -dump https://example.com page.png
    go run ./cmd/web4png -system https://example.com page.png

With `-system` it uses the fonts of the computer.

`cmd/web4pdf` renders a page to a PDF file, for invoices, reports and other
pages that are made to be printed:

    go run ./cmd/web4pdf invoice.html invoice.pdf
    go run ./cmd/web4pdf -paper letter -landscape -margin 0.5in https://example.com page.pdf
    go run ./cmd/web4pdf -paper 100x150mm label.html label.pdf

It lays the page out for the print media type (`-screen` for the screen) at
the width of the paper less the margins, with the fonts of the computer
(`-gofonts` for the Go fonts). `-paper` is a3, a4 (the default), a5, letter
or legal, or a width and height such as `210x297mm`, `8.5x11in` or
`100mmx6in`; `-margin` is 10mm by default. The page is cut into pages where
`break-before`, `break-after`, `page-break-before` or `page-break-after`
ask for it, and otherwise above a line of text, a table row, an image or an
element with `break-inside: avoid` that the end of the page would cut
through.

The pages are vectors: text is drawn with the outlines of its glyphs, the
same glyphs that web4win draws on the screen, each stored once; boxes,
borders and shapes are paths, images are images (photos as JPEG), and
opacity and blend modes are transparency groups. What PDF cannot draw, such
as blurs, shadows, filters, masks and color emoji, is drawn as an image at
300 dpi (`-dpi`). The text is also on the pages as an invisible layer, so
it can be selected, searched and copied, and the links are clickable.
`-raster` draws each page as one image instead. `@page` rules are not read
yet.

`./release.sh` releases a new version: it raises the version in
`winres/winres.json`, runs the tests, builds and signs the exes and the MSI
and builds the Linux `.deb` and `.tar.gz` files into `dist/`, commits, pushes
and creates the GitHub release. `./release.sh msi` only builds, to try the
installer, and `./release.sh linux` only builds the Linux files (it needs
`dpkg-deb`, from `dpkg`). See the top of the script for the signing.

## Tests

Besides unit tests for the CSS parser, the layout (margins, floats, tables,
flexbox, grid, positioning, forms) and loading and saving downloads against a
local test server, `internal/raster` renders
[Acid1](https://www.w3.org/Style/CSS/Test/CSS1/current/test5526c.htm), the
CSS1 conformance test, and compares it with the reference rendering. All its
boxes match to the pixel; only the text differs, because of the fonts. Acid2
needs features that web4win does not have. The scripts of
[Acid3](http://acid3.acidtests.org/) score 98/100 in `internal/script`
(set ACID3 to a folder with a copy of the test); its rendering is not
compared yet.

## Code

| Package | What it does |
| --- | --- |
| `internal/css` | CSS parsing: rules, values, lengths, colours, media queries |
| `internal/engine` | The document, the cascade, the box tree, layout and painting to a list of drawing operations |
| `internal/fetch` | HTTP(S), `data:` and `file:` loading with cookies and charsets |
| `internal/browser` | Loading a page with its style sheets and images, the start page, downloads |
| `internal/raster` | Draws the operations into an image in software, with the Go fonts (for tests and web4png) or the installed fonts |
| `internal/icons` | The Fluent icons of the toolbar buttons, drawn at the size the screen needs |
| `internal/app` | The browser without its window: tabs, navigation, commands, menus and scrolling, with the interfaces that a window implements |
| `internal/ui` | The window on Windows: tab strip, toolbar, address bar, page view, GDI fonts and painting |
| `internal/gtkui` | The window on Linux, with GTK and the software painter of `internal/raster` |
| `internal/svg` | SVG images, drawn with oksvg |
| `internal/pdf` | Writing PDF files: pages, images, forms, transparency, the text as an invisible layer and links |

## Licenses

web4win is MIT licensed. It uses only libraries that allow commercial use:

| Library | License |
| --- | --- |
| [Windigo](https://github.com/rodrigocfd/windigo) | MIT |
| [puregotk](https://github.com/jwijenbergh/puregotk) (only on Linux) | MIT |
| [purego](https://github.com/jwijenbergh/purego) (only on Linux) | Apache-2.0 |
| [golang.org/x/net](https://pkg.go.dev/golang.org/x/net) (HTML parser, charsets, public suffix list) | BSD-3-Clause |
| [golang.org/x/image](https://pkg.go.dev/golang.org/x/image) (WebP, BMP, scaling, Go fonts) | BSD-3-Clause |
| [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys), [golang.org/x/text](https://pkg.go.dev/golang.org/x/text) | BSD-3-Clause |
| [tdewolff/parse](https://github.com/tdewolff/parse) (CSS and JavaScript tokenizer) | MIT |
| [goja](https://github.com/dop251/goja) (JavaScript) | MIT |
| [esbuild](https://github.com/evanw/esbuild) (ES modules, newer syntax) | MIT |
| [brotli](https://github.com/andybalholm/brotli) | MIT |
| [go-text/typesetting](https://github.com/go-text/typesetting) (text shaping) | Unlicense or BSD-3-Clause |
| [oksvg](https://github.com/srwiley/oksvg), [rasterx](https://github.com/srwiley/rasterx) (drawing the toolbar icons) | BSD-3-Clause |

The toolbar icons are from
[Fluent UI System Icons](https://github.com/microsoft/fluentui-system-icons)
(MIT), see `internal/icons/svg/LICENSE`.

The English hyphenation patterns in `internal/engine/hyph-en-us.txt` are
from [hyph-utf8](https://www.hyphenation.org/tex) by Gerard D.C. Kuiken and
may be copied and distributed with their copyright notice, see that file.

The Acid1 test files in `internal/engine/testdata` are from the W3C and are
used under the W3C Test Suite License and the 3-clause BSD License.
