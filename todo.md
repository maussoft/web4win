# Todo: external tests to pass

web4win has no JavaScript, so only tests that render without script count.
Script-driven tests (testharness.js, Acid3) are out of scope.

## Passing

- **Acid1** (`css/CSS2/css1/c5526c-display-000.xht` in WPT): passes.
- **Acid2** (`TestAcid2`, downloads the test and reference): passes.

## In progress

Each suite runs as its own test (`TestWPTCSS2`, `TestWPTSelectors` and so
on) with its own list of known failures in
`internal/raster/testdata/wpt-*-fail.txt`. Counts are of v0.1.16.

- **css/CSS2**: 5802 of 5860 pass.
  - [x] XHTML, bidi, collapsing borders, outlines, floats, clearance and
    margin collapsing; `min-content` and `fit-content` widths; abspos
    static positions inside relatively positioned inlines, auto margins
    in all direction combinations
  - [x] WOFF `@font-face` (line-height-203/206, content-height-005)
  - [x] `visibility: collapse` on rows and columns (column-visibility-004,
    border-collapse-visibility-collapse-*)
  - [x] multicol: floats-clear-multicol-*
  - [ ] table captions wider than the table grid (floats-wrap-bfc-006): the
    test wants the grid narrower than the caption, as in CSS 2.1, where
    CSS Tables 3 makes the table as wide as the caption
  - [ ] HTML in `<object>` (root-canvas-001), iframes (\*-iframe-paint-order)
  - [ ] font metric differences with the reference fonts (css1 c55xx margin
    and padding tests, \*-replaced-height-002, em-inherit tests)
  - [ ] tests whose reference cannot match or that conflict with other tests
    (pseudo-007, s-11-1-1b-002..004, margin-bottom-applies-to-012..015,
    letter-spacing-080, inherit-computed-001, margin-collapse-038)
  - [ ] CSS 2.1 error recovery that differs from CSS Syntax 3
    (declarations-009, uri-013)
- **css/selectors**: 110 of 120 pass.
  - [x] own Selectors Level 4 engine: `:is`, `:where`, `:not`, `:has`,
    `:nth-child(An+B of S)`, `:lang()`, `:dir()`, form states, `:open`
  - [ ] shadow DOM (`:host`, featureless), `:visited`, SVG `<use>`,
    Arabic glyphs in `::first-line`
- **css/css-backgrounds**: 474 of 490 pass.
  - [x] background layers, origin, clip (also `text` and `border-area`),
    `round`/`space`, gradients, `border-radius`, `box-shadow`
  - [x] `background-blend-mode` (also in the GDI painter),
    `background-attachment: local`, inline backgrounds and shadows painted
    over earlier text, SVG `<view>` fragments, currentColor from
    `::first-line`
  - [ ] extreme SVG viewBox sizes (oksvg's 26.6 fixed point overflows),
    tests that conflict with CSS2 (root-propagation-001, vector
    percent-width-percent-height), `box-decoration-break: clone` on inlines,
    animations
- **css/css-flexbox**: 898 of 958 pass.
  - [x] the flex layout algorithm of the spec, alignment, baselines,
    wrap, percentages, aspect-ratio, abspos children, paint order
  - [x] images without a natural size, tables as items, stretched form
    controls, sizing keywords as flex bases
  - [ ] writing modes (55, also all baseline synthesis), scrollbars that
    take room, flex-container-min/max-content-001 (the newer intrinsic
    size algorithm), gap-015 and row-001 that conflict with row-003/004
- **css/css-text**: 1253 of 1466 pass.
  - [x] white-space, line breaking (UAX 14 basics), word-break,
    overflow-wrap, soft hyphens, tab-size, text-align
  - [x] web fonts, shaping across inline boxes (boundary-shaping),
    letter-spacing without cursive scripts and ignorable characters
  - [x] textarea layout, `text-wrap: balance`, `hyphens: auto` (English),
    `white-space-trim`, `word-space-transform`, `hanging-punctuation`,
    `text-justify`, `line-break` strictness, full-width and
    language-specific `text-transform`, segment breaks in CJK
  - [x] `text-autospace` and `text-autospace-size` (letter-spacing-200
    fails now: it predates `normal` as the initial value)
  - [ ] `text-autospace` in vertical text and the TR #59 punctuation of
    text-autospace-zh-001, `text-fit` (10), auto-phrase, hyphenation
    of other languages and `hyphenate-limit-*`, Thai dictionary breaks,
    letter-spacing in bidi and ligatures, hanging-punctuation-first-ascii-quote
    (its reference needs script)
- **css/css-text-decor**: 294 of 311 pass.
  - [x] decoration lines, styles, colors, thickness, offsets, `text-shadow`
  - [x] `text-decoration-inset`, `-skip-ink`, `-skip-spaces`,
    `-webkit-text-stroke`, blurred text shadows, `from-font` thickness
    and position
  - [ ] emphasis marks (need ruby layout first: about 160 tests pass now
    only because neither side draws them), vertical writing modes
- **css/css-values**: 122 of 177 pass.
  - [x] calc() and the math functions, viewport and font units, `attr()`,
    `sibling-index()`, ex units of web fonts, the ic unit
  - [ ] `calc-size()`, vertical ic, ch of a zero-width 0 (ch-unit-016/018),
    vertical ch (ch-unit-017/019), animations
- **css/css-color**: 298 of 309 pass.
  - [x] CSS Color 4 and 5 syntax, color spaces, `color-mix()`, relative
    colors, group opacity in the test renderer
  - [ ] :visited, ICC profiles, xyz-d50-004 (its reference clips), group opacity
    on screen (GDI fades each op)
- **css/css-box**: 39 of 39 pass.
  - [x] `margin-trim`, multicol spanners
- **css/css-sizing**: 485 of 572 pass.
  - [x] `aspect-ratio`, `min-content`/`max-content`/`fit-content`/
    `stretch` sizes, size containment, `contain-intrinsic-size`
  - [ ] iframes, replaced elements like video and object, writing modes,
    grid and flex aspect-ratio corner cases
- **css/css-position**: 96 of 135 pass.
  - [x] sticky at the initial scroll position, inline containing blocks,
    transforms as containing blocks, translate transforms, static
    positions in right-to-left lines, abspos centering in flex
    containers, stretched abspos form controls, multicol
  - [ ] writing modes (also in multicol), sticky after scrolling (needs script),
    an inline that starts right after a soft break as containing block
    (position-absolute-in-inline-004), print iframes
- **css/css-tables**: 136 of 145 pass.
  - [x] column widths from `<col>`, spanning cells, empty columns,
    intrinsic sizes with min and max widths, percentage padding
  - [x] abspos tables
  - [x] `visibility: collapse` on rows and columns, collapsed borders in
    their style with joints and right-to-left tables, row and column
    backgrounds behind whole cells, the `rules` attribute, overflow
    clips without captions
  - [ ] writing modes, percentage heights in cells, print,
    background-image-column (gradient edge pixels),
    collapsed-border-background-inset
- **css/css-lists**: 152 of 160 pass.
  - [x] list-item counter, reversed lists, `::marker`, `counter-set`,
    `@counter-style`, markers as bidi isolates, gradient markers,
    `align-content` on blocks, `-webkit-text-fill-color`
  - [ ] reversed lists nested directly in a list (8 tests expect the
    ancestor scoping of csswg issue 5477 that the spec dropped, and
    would break counter-list-item-2)
- **css/css-overflow**: 517 of 583 pass.
  - [x] `text-overflow`, `line-clamp`, `overflow-x`/`-y`,
    `overflow-clip-margin`
  - [x] `::scroll-marker`, `::scroll-marker-group` and `::scroll-button`
    at the initial scroll position, `continue: discard` in multicol,
    bidi ellipses
  - [ ] rounded overflow clips
    (overflow-clip-margin-010 has a radius off by 0.02px), line-clamp
    with ruby or floats, CSS styling of SVG children, scrollbars
- **css/css-display**: 114 of 123 pass.
  - [x] multi-keyword `display`, `run-in`, `display: contents`
  - [x] table-internal displays on fieldsets and buttons
  - [ ] display-contents-first-letter-002, -root-background, -sharing-001,
    display-flow-root-list-item-001, display-inline-on-block-container,
    run-in cases
- **css/css-grid**: 778 of 1674 pass.
  - [x] the grid track sizing algorithm, placement, named areas,
    alignment, baselines, abspos in grid areas
  - [x] subgrid (71 of 89), `align-content: baseline` on items,
    self-alignment of abspos boxes, `content: url()` on items
  - [ ] grid-lanes/masonry (about 800, out of scope), writing modes (also
    all the remaining baseline tests), subgrid grid-gap-002/003 (the
    references put the edges in one track),
    subgrid-item-with-margin-left-auto (its reference text differs)
- **css/css-fonts**: 260 of 349 pass.
  - [x] web fonts: `@font-face` with WOFF/WOFF2, font matching, OpenType
    shaping and features, variable fonts, `font-size-adjust`
  - [ ] font-palette, system-ui, font-variant-emoji, font-synthesis cases
  - [ ] the GDI painter still adds letter-spacing after the letters of
    cursive scripts, which layout leaves out (only the test painter
    follows it)
- **html/rendering**: 250 of 280 pass.
  - [x] presentational hints as the HTML standard maps them (tables with
    border, frame, rules, cellpadding and dimension parsing, hr, br clear,
    align on div and cells with their blocks, image attributes, list
    types), the quirks mode style sheet, `revert`, rendered legends of
    fieldsets, details, wbr, select sizing, labels of button inputs
  - [x] `::details-content`, `content-visibility: hidden`, native
    checkboxes, radios, meters and progress bars, `appearance: none`,
    text-overflow and `::placeholder` in text fields, fieldset painting
    order, blockified legends, `:heading` with `headingoffset`, the `all`
    shorthand, option and select details, video posters
  - [ ] iframes and frames (body-margin tests, framesets), legends with
    ruby display, tall legends of fixed-height fieldsets, `filter`,
    listbox selects, `appearance: base-select`, print tests, writing modes
- **css/css-multicol**: 348 of 405 pass.
  - [x] `column-count`, `column-width`, `columns`, `column-gap`, column
    rules in all border styles, `column-fill` (balance and auto, with
    height and max-height, overflow columns), `column-span: all`
    (also nested in blocks, rows of columns fitted in the room left),
    `break-before`/`-after: column`, `break-inside: avoid`, orphans and
    widows, intrinsic widths
  - [x] fragmentation of lines, blocks (backgrounds and borders sliced),
    floats, grid rows and flex lines, `overflow: clip` boxes, and
    abspos boxes with an offset whose containing block breaks
  - [x] nested multicol fragmentation, `column-height` and `column-wrap`
    of Multicol 2, spanners in nested multicols, margins of spanners,
    abspos at their static position in a broken block, list markers in
    spanners, orphans and widows in balancing
  - [ ] nested multicol edge cases (multicol-nested-002/005/014..017/
    026/028/030/031/032, table-cell-multicol-nested-\*), spanner edge
    cases (span-all-009/015/018, children-height-\*,
    spanner-fragmentation-004/009/011), parallel flows after spanners,
    fill-balance-03x, fixed positioning in multicol,
    `box-decoration-break: clone` on blocks (multicol-breaking-004),
    writing modes

## Next suites

Add each to the WPT runner as its own test with its own failure list, in
this order (most used on real pages first):

1. **css/css-writing-modes**: vertical text (not implemented, low priority).
2. **svg** reftests that use no script.

## Other external tests

- **Acid3**: needs JavaScript, out of scope.
- **CSS Zen Garden** designs: render a set of them and compare with
  screenshots from a browser as a real-world check.
- **A list of popular sites** that work without JavaScript (Wikipedia,
  Hacker News, lite news sites, documentation sites): keep screenshots
  and check them by eye for regressions after big layout changes.
