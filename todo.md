# Todo: external tests to pass

web4win has no JavaScript, so only tests that render without script count.
Script-driven tests (testharness.js, Acid3) are out of scope.

## Passing

- **Acid1** (`css/CSS2/css1/c5526c-display-000.xht` in WPT): passes.
- **Acid2** (`TestAcid2`, downloads the test and reference): passes.

## In progress

- **WPT CSS 2.1 reftests** (`css/CSS2`, `TestWPTCSS2`): 5778 of 5860 pass.
  The failures are listed in `internal/raster/testdata/wpt-css2-fail.txt`.
  What is left:
  - abspos static position inside relatively positioned inlines
    (abspos-inline-007/008, static-inside-inline-002)
  - multicol: floats-clear-multicol-*, column-visibility-004,
    border-collapse-visibility-collapse-* (needs `columns` and
    `visibility: collapse`)
  - `width: min-content`, `fit-content` (negative-margin-inline-005/006)
  - table captions wider than the table grid (floats-wrap-bfc-006)
  - abspos auto margins in all direction combinations
    (csswg-issues abspos-*-width-margin-000)
  - WOFF `@font-face` (line-height-203/206, content-height-005)
  - HTML in `<object>` (root-canvas-001), iframes (\*-iframe-paint-order)
  - font metric differences with the reference fonts (css1 c55xx margin
    and padding tests, \*-replaced-height-002, em-inherit tests)
  - tests whose reference cannot match or that conflict with other tests
    (pseudo-007, s-11-1-1b-002..004, margin-bottom-applies-to-012..015,
    letter-spacing-080, inherit-computed-001, margin-collapse-038)
  - CSS 2.1 error recovery that differs from CSS Syntax 3
    (declarations-009, uri-013)

- Each suite below runs as its own test (`TestWPTSelectors` and so on)
  with its own list in `internal/raster/testdata/wpt-*-fail.txt`:
  - **css/selectors**: 110 of 120 pass; the rest need shadow DOM, script,
    :visited history, SVG <use> or Arabic glyphs.
  - **css/css-backgrounds**: 449 of 490 pass; left are blend modes,
    `background-attachment: local`, extreme SVG sizes and root edge cases.
  - **css/css-flexbox**: 834 of 958 pass; left are mostly writing modes,
    aspect-ratio of images without a natural size and `min-content` as a
    size value.
  - **css/css-text**: 1064 of 1466 pass; about 260 need web fonts, others
    need textarea layout, `text-wrap: balance`, `hyphens: auto` or more
    of UAX 14.
  - **css/css-text-decor**: 244 of 311 pass; left are
    `text-decoration-inset`, skip-ink, emphasis marks and text-stroke.
  - **css/css-values**: 112 of 177 pass; left are `calc-size()`, the ic
    unit, web fonts and animations.
  - **css/css-color**: 296 of 309 pass; left are :visited, ICC profiles
    and gamut mapping corner cases.
  - **css/css-box**: 3 of 39 pass.
  - **css/css-sizing**: 194 of 572 pass.
  - **css/css-position**: 77 of 135 pass; left are multicol, vertical
    writing modes, sticky boxes after a scripted scroll, static positions
    in right-to-left bidi lines and abspos centering in flex containers.
  - **css/css-tables**: 107 of 145 pass; left are column widths of empty columns,
    visibility: collapse on columns, writing modes and collapsed border painting.
  - **css/css-lists**: 133 of 160 pass; left are @counter-style, bidi in
    markers, ::marker of nested pseudo-elements and marker alignment.
  - **css/css-overflow**: 418 of 583 pass; left are ::scroll-marker and
    scroll buttons, line-clamp with ruby, text-wrap: balance, multicol and
    margins of the clamped boxes, bidi and vertical ellipses, web fonts
    and rounded clips.
  - **css/css-display**: 109 of 123 pass; left are display: contents on form
    controls and details, and a few run-in cases.
  - **css/css-grid**: 443 of 1674 pass.
  - **css/css-fonts**: 134 of 349 pass.

## Next suites

Add each to the WPT runner as its own test with its own failure list, in
this order (most used on real pages first):

1. **css/css-multicol**: multi-column layout (not implemented).
2. **css/css-writing-modes**: vertical text (not implemented, low priority).
3. **svg** reftests that use no script.
4. **html/rendering**: the UA style sheet of the HTML spec
   (lists, tables, form controls, `hidden`, `<center>`, etc.).

## Other external tests

- **Acid3**: needs JavaScript, out of scope.
- **CSS Zen Garden** designs: render a set of them and compare with
  screenshots from a browser as a real-world check.
- **A list of popular sites** that work without JavaScript (Wikipedia,
  Hacker News, lite news sites, documentation sites): keep screenshots
  and check them by eye for regressions after big layout changes.
