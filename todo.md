# Todo: external tests to pass

The WPT reftest runner renders without running scripts, so only reftests
that render without script count. The testharness.js tests run through
internal/script in a runner of their own (see Next suites).

## Passing

- **Acid1** (`css/CSS2/css1/c5526c-display-000.xht` in WPT): passes.
- **Acid2** (`TestAcid2`, downloads the test and reference): passes.

## In progress

Each suite runs as its own test (`TestWPTCSS2`, `TestWPTSelectors` and so
on) with its own list of known failures in
`internal/raster/testdata/wpt-*-fail.txt`. Counts are of v0.1.38, those of css-inline and css-align of v0.1.40,
those of css-nesting, mediaqueries and motion of v0.1.41, those of
css-animations and css-shadow of v0.1.42, those that cross-origin tests
changed (CSS2, css-values, css-images, filter-effects, masking, svg) of
v0.1.44.

- **css/CSS2**: 5815 of 5860 pass.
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
  - [x] HTML in `<object>` (root-canvas-001), iframes
  - [x] cross-domain-iframe-paint-order (`{{hosts}}` filled in)
  - [x] floats in relatively positioned inlines, negative end margins
    of inlines in the fit of a line, new formatting contexts moved below
    floats they stick out into, col widths in max-content table widths,
    `larger`/`smaller` through the keyword table, U+2028 inside its bidi
    paragraph
  - [ ] bidi-004 (the space after a PDF should survive collapsing, which
    breaks white-space-collapsing-bidi-001), white-space-mixed-001 and
    quotes-036 (references against CSS Text and HTML rendering),
    font-family-rule-002a (needs a "White Space" font)
  - [ ] font metric differences with the reference fonts (css1 c55xx margin
    and padding tests, \*-replaced-height-002, em-inherit tests)
  - [ ] tests whose reference cannot match or that conflict with other tests
    (pseudo-007, s-11-1-1b-002..004, margin-bottom-applies-to-012..015,
    letter-spacing-080, inherit-computed-001, margin-collapse-038)
  - [x] CSS Syntax 3 preprocessing (CR, FF, NUL), escaped at-rule names,
    `@import` with `layer` and `supports()`
  - [x] CSS 2.1 bad-url tokens (uri-013): a bad url ends where its URL
    does and a `)` closes it, so `url(foo"bar)` leaves a string open and
    `url(() }` a parenthesis, where CSS Syntax 3 runs it to the next `)`
  - [ ] an at-rule in a declaration list as a malformed declaration that
    runs to the next `;` (declarations-009, as in CSS 2.1): CSS Syntax 3
    and CSS Nesting end it at its `}` and apply the declarations after
    `@media {...}` in a style rule, as browsers do, so this one stays
- **css/selectors**: 117 of 120 pass.
  - [x] own Selectors Level 4 engine: `:is`, `:where`, `:not`, `:has`,
    `:nth-child(An+B of S)`, `:lang()`, `:dir()`, form states, `:open`
  - [x] `:visited` (a link to the page itself; only colors, as browsers
    do), declarative shadow DOM with slots, `:host`, `:host()`,
    `:host-context()` and a featureless host
  - [x] `::slotted()`, `::part()` with `exportparts`, `:has-slotted`,
    `<link>` and `@import` style sheets in shadow trees (the tests of
    these here use script, see css/css-shadow)
  - [ ] first-line-bidi-001/002 (no Arabic glyphs in the Go fonts),
    any-link-attribute-removal (script)
- **css/css-backgrounds**: 478 of 490 pass.
  - [x] background layers, origin, clip (also `text` and `border-area`),
    `round`/`space`, gradients, `border-radius`, `box-shadow`
  - [x] `background-blend-mode` (also in the GDI painter),
    `background-attachment: local`, inline backgrounds and shadows painted
    over earlier text, SVG `<view>` fragments, currentColor from
    `::first-line`
  - [x] `box-decoration-break: clone` on inlines: each line has the
    margins, borders and padding of both sides, in the line and in the
    min-content width, and its own rounded corners and shadows
  - [x] conic gradients (also repeating, `from`, `at`, angle stops),
    color hints in all gradients, gradients in `image-set()`
  - [x] antialiased shapes, clips and shadows rasterized in floating point
    at any size (origin-border-box_with_radius)
  - [ ] extreme SVG viewBox sizes (the tile is about 1.6e12 px wide, past
    the 26.6 fixed point of oksvg even scaled down: the geometry would
    need clipping to the visible part first), origin-padding-box_with_radius
    (its reference leaves the image unclipped), tests that conflict with CSS2 (root-propagation-001, vector
    percent-width-percent-height), animations
- **css/css-flexbox**: 947 of 958 pass.
  - [x] the flex layout algorithm of the spec, alignment, baselines,
    wrap, percentages, aspect-ratio, abspos children, paint order
  - [x] images without a natural size, tables as items, stretched form
    controls, sizing keywords as flex bases
  - [x] intrinsic sizes of items with a width: the larger of the width and
    the content, and the automatic minimum from the content
  - [x] vertical writing modes: orthogonal items, baselines, physical and
    self alignment
  - [ ] scrollbars that take room (content-height-with-scrollbars), gap-015
    and row-001 that conflict with row-003/004,
    flexbox-baseline-multi-line-horiz-004 (baseline from the first line of
    a wrap-reverse row) that conflicts with flex-order-wrap-reverse-baseline
    (from the line at the top),
    flex-align-baseline-column-vert-lr/rl-rtl-wrap-reverse that conflict
    with align-baseline, `safe` against an outer containing block
    (safe-outer-cb-001/002), print
  - [ ] flex-container-min/max-content-001: their references go below the
    automatic minimum size (cases 13-15, 35, 37-39) and no browser passes
    them; the column half needs the intrinsic size algorithm the spec
    calls not web-compatible
- **css/css-text**: 1428 of 1466 pass.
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
  - [x] `text-fit` (text-box and writing-mode pass only because neither
    side does those), `hyphenate-limit-chars` and `-lines`, soft hyphens
    styled by their inline box and taken when nothing else fits
  - [x] other space separators (also U+2007, U+202F, ogham) hanging,
    U+3000 after a breakable space, breaks before spaces with
    `line-break: anywhere`, the common ancestor deciding breaks at atomic
    inlines, more UAX 14 nonstarters, carriage returns as spaces
  - [x] `dir=auto` from the content (also `pre` and `textarea` as
    plaintext), embeddings reopened after paragraph breaks, justification
    in bidi lines and only after the last tab
  - [x] cluster breaks of Thai, Lao, Khmer, Myanmar and Javanese when
    nothing else breaks the line (no dictionary), segment breaks next to
    wide punctuation, percentages of letter-spacing and word-spacing
    inherited, combining marks spaced with their base, no optional
    ligatures with inter-character justification, hanging punctuation out
    of intrinsic widths, Pinyin and Hungarian spelling at hyphens
  - [x] tab stops fitted before the break and at the paragraph level in
    bidi, also before a negative text-indent, combining marks on spaces,
    Dutch hyphenation (with diminutive respelling), `text-indent: hanging
    each-line`, justification between CJK with `text-justify: auto`,
    `keep-all` breaks only as a last resort, overflow-wrap between
    grapheme clusters
  - [x] textarea rows in its line height, hanging and each-line indents in
    intrinsic widths, brackets kept with ideographs under `keep-all`,
    nested `wrap-inside: avoid`, segment breaks after a zero width space
    across box edges, breaks after text that overflow-wrap breaks, web
    font metrics rounded to whole pixels, the writing system from the
    script subtag, emoji modifiers and tags kept with `break-all`
  - [x] `text-spacing-trim` and the `text-spacing` shorthand, the TR #59
    punctuation of `text-autospace` for Chinese (upright text in vertical
    lines not spaced), `word-break: auto-phrase` for Japanese by a
    heuristic without a dictionary (a phrase starts where hiragana ends),
    the nearest common ancestor deciding breaks between boxes
  - [x] Greek and Lithuanian uppercase, full titlecase mappings,
    `math-auto`, UAX 29 MidLetter inside words, hanging of ideographic
    spaces and of punctuation next to empty inline boxes, atomic inlines
    as one unit in inter-character justification, `plaintext` paragraphs
    without strong characters, `loose` breaks between IN characters, the
    Uyghur and Cree hyphens, letter-spacing of Indic conjuncts and
    spacing marks, Arabic marks on a no-break space
  - [ ] hanging-punctuation-allow-end-001, force-end-001 and last-001
    (need a Japanese font), text-transform-upperlower-016 (its reference
    uses the simple mapping, SpecialCasing gives another),
    trailing-space-and-text-alignment-rtl-004 (its reference puts the
    trailing space against bidi rule L1),
    white-space-collapse-preserve-breaks-001 (its reference leaves out an
    empty first line), text-stroke-width-subpixel (aliased test painter)
  - [ ] auto-phrase-002 and word-space-transform-017/018/030 (need a Thai
    or kanji dictionary), Hungarian hyphenation (the patterns are 876 KB),
    Uyghur and Cree (no patterns), word-break-break-all-inline-009
    (conflicts with the tentative -007), line-breaking-022 (its &#x85;
    becomes an ellipsis), textarea-pre-wrap-012 (its reference hangs
    trailing spaces that fit, against white-space-pre-wrap-trailing-spaces-001),
    hanging-punctuation-first-ascii-quote
    (its reference needs script)
  - [ ] tests of the older letter-spacing model, between the letters of
    an element (letter-spacing-bidi-*, -nesting-*, 200-206), which
    conflict with the current one; tests that depend on font metrics or
    glyphs the test fonts lack (tab-size-spacing-001, opclns-201,
    trailing-other-space-separators-001/003/004, word-space-transform-003)
- **css/css-text-decor**: 308 of 311 pass.
  - [x] decoration lines, styles, colors, thickness, offsets, `text-shadow`
  - [x] `text-decoration-inset`, `-skip-ink`, `-skip-spaces`,
    `-webkit-text-stroke`, blurred text shadows, `from-font` thickness
    and position
  - [x] `text-emphasis` marks (style, color, position over and under,
    `auto` under for Chinese), lines grown to make room for them
  - [x] the four text-emphasis-position-*-002 (ruby breaking as its base
    text)
  - [x] vertical text: sides of underlines, emphasis marks, shadows
  - [ ] ruby-text-decoration-01, text-decoration-skip-spaces-001,
    text-shadow/dynamic-blur; ink skipping ignores upright characters
- **css/css-values**: 174 of 177 pass.
  - [x] calc() and the math functions, viewport and font units, `attr()`
    (also with namespace prefixes), `sibling-index()`, ex units of web
    fonts, the ic unit, ch of a zero-width 0
  - [x] `calc-size()` for widths, heights and their minimums and maximums,
    also of the automatic minimum size of flex items and boxes with an
    aspect ratio
  - [x] `url()` modifiers: `integrity()` checked for fonts and images,
    `cross-origin()` and `referrer-policy()` parsed
  - [x] ch and ic along vertical text, vi and vb by the writing mode
  - [ ] ch-unit-019 (ch is 0.5em when the first available font lacks "0",
    where we measure the fallback font), scrollbars (the url modifier
    tests pass with CORS and the hosts of the WPT server)
- **css/css-color**: 303 of 309 pass.
  - [x] CSS Color 4 and 5 syntax, color spaces, `color-mix()`, relative
    colors, group opacity in the test renderer
  - [ ] :visited, ICC profiles, xyz-d50-004 (its reference is 0.03 off
    the exact conversion, so gamut mapping gives 116 for 115), group opacity
    on screen (GDI fades each op)
- **css/css-box**: 39 of 39 pass.
  - [x] `margin-trim`, multicol spanners
- **css/css-sizing**: 559 of 572 pass.
  - [x] `aspect-ratio`, `min-content`/`max-content`/`fit-content`/
    `stretch` sizes, size containment, `contain-intrinsic-size`
  - [x] aspect-ratio on grid items and column flex items, `stretch` in
    min/max sizes and beside floats, clearance with percentage padding,
    the quirks-mode line height on lines without text
  - [x] `stretch()` on tables and cells, `min-content` and `max-content`
    table widths, inline SVG without a natural width, audio controls
    without a ratio, content-keyword heights with aspect-ratio, the
    automatic minimum width of selects with aspect-ratio, percentage
    heights in column flex items and table cells for intrinsic widths,
    radial gradients (intrinsic-percent-replaced-023)
  - [x] SVG images snapped to pixels
    (image-fractional-height-with-wide-aspect-ratio)
  - [x] iframes (responsive-iframe tests without the meta)
  - [x] range inputs 129px wide without padding, percentage widths of
    form controls resolved against zero for their min-content size
  - [ ] responsive-embedded-sizing of iframes, range inputs
    (range-percent-intrinsic-size-1: max-width percentages in grid
    tracks and nested flex; -2/2a are vertical), script
    (replaced-element-dynamic-aspect-ratio); max-content-input-001 needs
    textarea rows and cols in its font, which makes the textarea of
    line-clamp-form-textarea-003 too wide for the ellipsis, which its
    reference then clips
- **css/css-position**: 124 of 135 pass.
  - [x] sticky at the initial scroll position, inline containing blocks,
    transforms as containing blocks, translate transforms, static
    positions in right-to-left lines, abspos centering in flex
    containers, stretched abspos form controls, multicol
  - [x] inlines as containing blocks when they start right after a soft
    break or are broken by columns (008a/b, 010 and 012 pass only because
    their `vertical-rl` is ignored on both sides)
  - [x] vertical writing modes: over-constrained insets, static positions,
    orthogonal boxes shrunk to fit, sticky and translated boxes
  - [ ] sticky after scrolling (all 11 left, needs script)
- **css/css-tables**: 144 of 145 pass.
  - [x] column widths from `<col>`, spanning cells, empty columns,
    intrinsic sizes with min and max widths, percentage padding
  - [x] abspos tables
  - [x] `visibility: collapse` on rows and columns, collapsed borders in
    their style with joints and right-to-left tables, row and column
    backgrounds behind whole cells, the `rules` attribute, overflow
    clips without captions
  - [x] percentage heights in cells of a table of known height, and
    percentage-height scroll containers in cells measured as 0
  - [x] background-image-column (hard stops snapped), cell backgrounds
    kept out of wider half borders at the table edges
    (collapsed-border-background-inset)
  - [x] vertical writing modes, also of single cells and captions
  - [ ] print
- **css/css-lists**: 152 of 160 pass.
  - [x] list-item counter, reversed lists, `::marker`, `counter-set`,
    `@counter-style`, markers as bidi isolates, gradient markers,
    `align-content` on blocks, `-webkit-text-fill-color`
  - [ ] reversed lists nested directly in a list (8 tests expect the
    ancestor scoping of csswg issue 5477 that the spec dropped, and
    would break counter-list-item-2)
- **css/css-overflow**: 572 of 583 pass.
  - [x] `text-overflow`, `line-clamp`, `overflow-x`/`-y`,
    `overflow-clip-margin`
  - [x] `::scroll-marker`, `::scroll-marker-group` and `::scroll-button`
    at the initial scroll position, `continue: discard` in multicol,
    bidi ellipses
  - [x] rounded overflow clips, also with `overflow-clip-margin` (radii
    are kept to quarter pixels, which overflow-clip-margin-010 needs: its
    reference has 27.52px for 27.5px)
  - [x] line-clamp with floats (clipped at the clamp edge), `max-lines`
    with and without `auto`, the lines a block ellipsis displaces,
    `text-wrap: balance` with a clamp, `overflow: clip` not a BFC
  - [x] `overflow: visible` on images leaves their content unclipped
    (overflow-img-*), text-autospace before a text-overflow string,
    out-of-flow `::scroll-marker-group` without size containment
  - [x] line-clamp with ruby (but 005.tentative, which keeps the ruby
    line and puts the ellipsis after it), text-overflow-ruby
  - [x] positioned boxes faded with the inline with opacity they are in,
    outlines clipped by a clipping box
  - [x] the computed `overflow` of each axis kept apart from the used
    one, inline SVG clipped per axis to its overflow clip edge (with
    `overflow-clip-margin` and paint containment), the active scroll
    marker chosen by the positions of its targets after layout
  - [ ] margin-block-end-scroll-area-001 (script), tentative block-ellipsis-043..045 that
    contradict 039, missing glyphs, scrollbars, anchor positioning
    (scroll-marker-group-016), listbox selects, U+0301 as a missing glyph
    (grapheme tests), block-ellipsis-030 (its reference is 5.1ch wide)
- **css/css-display**: 120 of 123 pass.
  - [x] multi-keyword `display`, `run-in`, `display: contents`
  - [x] table-internal displays on fieldsets and buttons
  - [x] blockified root, `::first-letter` in `display: contents`, inline
    fieldsets as atomic inlines, list markers beside floats
  - [x] `clear` on a run-in applies to the block it runs into, replaced
    run-ins run in as atomic inlines
  - [ ] run-in contains-inline-004 and contains-table-caption-001: the
    references want the inline-table around the cell or caption on the
    baseline of its text, but a cell with only a float and a table
    without rows have no line to align, so by CSS 2.1 17.5.3 and 10.8.1
    their bottom edge goes on the baseline; run-in-replaced-001: its
    reference leaves out the text "Start of block." of the test
- **css/css-grid**: 850 of 1674 pass.
  - [x] the grid track sizing algorithm, placement, named areas,
    alignment, baselines, abspos in grid areas
  - [x] subgrid (71 of 89), `align-content: baseline` on items,
    self-alignment of abspos boxes, `content: url()` on items
  - [x] grid containers in vertical writing modes: rows across, columns
    down, tracks right to left or bottom to top, orthogonal subgrids
  - [x] baseline alignment in both axes, orthogonal items sized by their
    rows, the edge tracks of subgrids (grid-gap-002/003)
  - [ ] grid-lanes/masonry (about 800, out of scope; six tests of it
    passed only while blocks ignored `justify-self`)
  - [ ] grid-item-mixed-baseline-004 passed only while grid items were not
    broken in columns
  - [ ] grid-item-content-baseline-001..004, grid-item-mixed-baseline-001,
    grid-baseline-justify-001 and
    grid-self-baseline-changes-grid-area-size-009/012 expect other
    baselines than the spec seems to give
  - [ ] `safe` against the padding box of the container
    (staticpos-align-self-safe-*), orthogonal-positioned-grid-items-015/016,
    positioned-grid-items-sizing-001, subgrid/orthogonal-writing-mode-001,
    subgrid-item-with-margin-left-auto (its reference text differs)
- **css/css-fonts**: 337 of 349 pass.
  - [x] web fonts: `@font-face` with WOFF/WOFF2, font matching, OpenType
    shaping and features, variable fonts, `font-size-adjust`
  - [x] installed font families (the test harness installs the CSSTest
    fonts), `bolder` and `lighter` by the table of CSS Fonts 4,
    `font-palette` and `@font-palette-values` with COLRv0 glyphs in the
    test painter, system-ui and the other generic families, font-synthesis
    (small caps, `oblique-only`, in `::first-line`), the slnt axis for
    `font-style: auto`, rex/rch/rcap/ric
  - [x] `sign()` of mixed units in descriptors, `@font-feature-values`
    in `@layer`, synthesized `font-variant-position`, fallback past glyph
    0, rounded normal line heights of metric overrides
  - [x] synthesized obliques at their angle (also upright glyphs in
    vertical lines), `vert` and `vkrn` for upright text, avar 2,
    `math-style`, `math-depth` and `font-size: math`, COLRv1 glyphs and
    emoji fonts picked by variation selector and `font-variant-emoji`
    (in the test painter only, not on GDI)
  - [ ] font-variant-emoji-1 and -005 (need an installed emoji font),
    ui-serif/ui-rounded and other tests that need fonts the Go fonts
    cannot stand in for (standard-font-family, system-ui-ja-vs-zh/ur-vs-ar,
    PUA)
  - [x] hidden system font names (a leading dot), each script of a run
    shaped by itself
  - [x] the GDI painter spaces right-to-left runs by the advances of the
    layout, without letter-spacing after cursive letters (untried on
    Windows)
- **html/rendering**: 275 of 280 pass.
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
  - [x] iframes, srcdoc, HTML `<object>`/`<embed>`, framesets with rows
    and cols, body margin attributes of frames
  - [x] switches, the minimum size and hideable `::picker-icon` of
    `appearance: base-select`, legends aligned by their align attribute,
    fieldsets in vertical writing modes, the positioned children of list
    box selects
  - [ ] scrollbars and form controls inside frames, print tests, the rest
    of `base-select` (padding, inline-flex layout, `::picker(select)`),
    abs-pos-transferred-max-width-...-auto-height-containing-block (its
    reference is an image without the text of the test)
  - [x] `filter` (fieldset-containing-block)
  - [x] ruby layout (legend-display-rendering)
  - [ ] legend-tall and fieldset-painting-order expect a fieldset content
    box below 0, which the standard rules out; no browser passes
    legend-tall
- **css/css-multicol**: 398 of 405 pass.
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
  - [x] spanners: content kept in the row of columns between its
    spanners, forced breaks of spanners at the edges of nested multicols,
    spanners as block formatting contexts and skipped for containing
    blocks, breaks moved back before an avoided break, breaks in the
    empty part of a block below its content
  - [x] monolithic floats with their margins in balancing, forced breaks
    in the overflow of a block (fill-balance-030/035..039)
  - [x] nested multicols with `column-fill: auto` and no height filled in
    the outer fragmentainer, `break-inside: avoid` boxes taller than a
    column, orphans and widows given up when a worse break is in the row
    (multicol-nested-015/017/026/028/030/031)
  - [x] abspos boxes broken in the columns their containing block is in,
    also when it does not break (multicol-nested-032, fixed-in-\*,
    fixedpos-static-pos-\*), tables, row groups and rows broken in columns
    (table-cell-multicol-nested-\*), column-width at max-content, `columns:
    0`, inset/outset rules as ridge/groove, each column-height row
    balanced, first baseline from the highest column
  - [ ] multicol-nested-014 needs a float to go on in the row while a
    monolithic box beside it moves to the next outer fragmentainer: the
    columns are slices of one column, where both are at the same height.
    multicol-nested-016 wants the lines pushed to the next outer
    fragmentainer, as done, yet the three empty inner columns before them
    green; unclear how. abspos-multicol-in-second-outer-clipped (an abspos
    multicol is laid out after the outer columns),
    nested-floated-multicol-with-monolithic-child (a floated nested
    multicol is monolithic, Chrome breaks it). Done: a relative inline is
    the containing block of what is positioned in a block in it
    (multicol-oof-inline-cb-002)
  - [x] `box-decoration-break: clone` on blocks: each piece has the top and
    bottom borders and padding, which take room in its column, and at
    least a pixel of content (multicol-breaking-004, zero-height-003)
  - [ ] multicol-fill-balance-031 (passed only while ruby annotations
    were hidden; with them the word FAIL goes to column 2 and sticks out
    by 4px, probably font widths), multicol-under-vertical-rl-scroll (script)
- **css/css-cascade**: 41 of 41 pass (most of the suite is script).
  - [x] cascade layers: named, anonymous and nested layers, `@layer`
    statements, `@import ... layer()`, layers declared only in the media
    that match, unlayered rules over layered ones and the other way round
    for `!important`, `revert-layer` (also in `all`)
  - [x] layers order `@font-face` and `@counter-style` too, `all:
    inherit`, `@scope` with scoping roots, limits, implicit roots and
    scope proximity
  - [x] `<style>`, `<base>` and `<title>` in a `<template>` left out of
    the document, implicit `@scope` in shadow trees, `:visited`
  - [x] `revert-layer` in `@keyframes`, `!important` over animations,
    `@keyframes` and `@property` ordered by layers
- **css/css-conditional**: 144 of 145 pass.
  - [x] `@supports` by the engine's own property parsing, shorthands
    valid only as a whole, SVG properties by their values, `selector()`
    with known `-webkit-` pseudo-elements, `font-tech()` with COLRv0
    and palettes, `font-format()`
  - [x] media queries by Media Queries 4: unknown features and values
    are unknown (`not (unknown)` is false), malformed queries are
    `not all`, nested `@media` and `@import` lists joined as lists
  - [x] container queries: size queries against the sizes of their
    containers (laid out again until they settle), `container-type`,
    `-name`, cq units, style() queries, `@property` syntax for them
  - [x] size containers as formatting contexts moved down past floats,
    registered colours with `none` channels in style queries
  - [ ] inline-size-bfc-floats (the container must be restyled at each
    width tried beside the floats), scroll-state(), vertical writing modes
  - [x] `@keyframes` in `@media` and `@supports`
- **css/css-images**: 426 of 428 pass.
  - [x] linear, radial and conic gradients, `image-set()`
  - [x] `object-fit` and `object-position` with SVG images (all
    `preserveAspectRatio` values, sharp at the used size), `object-view-box`
  - [x] gradients `in <colorspace>` with hue methods (Oklab when a stop is
    not a legacy color), `image()`, `cross-fade()`, image-set `type()`
    and resolutions (also srcset densities), `image-orientation` from
    EXIF in JPEG and PNG (eXIf and ImageMagick zTXt), `image-rendering`
  - [x] per-element `color-scheme` for `light-dark()`, inside image
    markers on the first line
  - [x] `.sub` cross-origin tests (CORS and the hosts of the WPT server)
  - [ ] fallbacks-and-annotations004/005 (their references cannot match)
- **css/filter-effects**: 313 of 328 pass.
  - [x] the `filter` functions, in the test painter and on GDI, as
    stacking contexts and containing blocks
  - [x] `url()` SVG filters with all primitives but feImage, filter and
    primitive regions, linearRGB, on HTML and inline SVG elements;
    `backdrop-filter` (also on GDI); paused animations of filters
  - [x] `feImage` of elements and `data:` SVG images (with
    preserveAspectRatio and svgView fragments), the `filter()` image
    function in backgrounds, masks, border-image and content, backdrop
    roots skip isolation-only layers
  - [x] objectBoundingBox of filters on boxes with what is drawn in them
    (filter-region-transformed-child-001)
  - [x] filters of other `<svg>` elements and of SVG files, negative
    stdDeviation and baseFrequency, hidden elements that a filter draws
  - [x] feImage of raster images, a tainted backdrop that
    feDisplacementMap does not displace by
  - [x] positioned inlines with group effects painted as one group with
    what is positioned in them, layers rounded to 8 bits
  - [ ] filter-url-cross-origin-iframe-007 (url() filters should leave
    out the content of cross-origin frames), other cross-origin iframes
    (12), backdrop-filter-svg-foreignObject
    (foreignObject is drawn into an image),
    backdrop-filter-reference-filter (its reference inverts in sRGB);
    on GDI glyphs reaching past the estimated bounds of a filtered group
    are cut
- **css/css-borders**: 237 of 239 pass.
  - [x] `border-image` with all longhands, on inlines broken over lines
    (slice and clone) and on GDI
  - [x] `corner-shape` (all keywords and `superellipse()`, the `corner`
    shorthands) on backgrounds, borders, shadows, outlines and clips,
    concave corners scaled down, the side and logical border-radius
    shorthands
  - [x] `border-shape` with one or two shapes, backgrounds, overflow,
    shadows and outlines following it (also on GDI), double outlines and
    outline corners grown as shadows are
  - [x] dashed and dotted outlines along rounded corners, outlines inset
    from shaped corners by coverage, SVG images in the color scheme of
    their root (border-image-color-scheme)
  - [x] `offset-path` with shaped corners
  - [ ] the tentative side-shorthands-001/002
- **css/css-masking**: 402 of 405 pass.
  - [x] `clip-path` with all basic shapes and reference boxes, `url()` to
    SVG `<clipPath>`; `mask` and its longhands with images, gradients and
    SVG `<mask>`, composite and mode; `clip: rect()`; in the test painter
    and on GDI
  - [x] CSS styling of inline SVG children, clip-path and mask on
    elements inside SVG, mix-blend-mode
  - [x] clip paths, masks and filters of other svg elements and of SVG
    files, clipPath units and clip-rule, reference boxes, objectBoundingBox
    content scaled up against the fixed point of oksvg
  - [x] CSS mask layers on SVG elements (images, gradients and masks
    placed, repeated, clipped and composited), images in mask content
  - [x] `zoom`, animations, mask-with-rotation and clip-path-content-clip-002
    (SVG drawn in floating point)
  - [ ] clip-path-with-transform-and-zoom (its inline SVG target),
    clip-fixed-pos-transform-descendant-001,
    clip-path-element-userSpaceOnUse-004 (its reference cannot match)

- **css/compositing**: 51 of 52 pass.
  - [x] `mix-blend-mode` (also plus-lighter and plus-darker, inside SVG
    and over iframes), `isolation`, on GDI too (against the page: no
    isolated groups on screen)
  - [ ] video
- **css/css-ruby**: 109 of 118 pass.
  - [x] ruby, rb, rt, rtc, rp and the ruby display values, pairing,
    over and under, `ruby-align`, breaks between columns only
  - [x] `ruby-overhang` (spaces and adjacent text), tab stops in bases,
    ruby in `::first-line`, nested pairing of spanning annotations, base
    containers kept for bidi and containing blocks, anonymous ruby around
    stray bases and annotations
  - [x] breaking inside bases and annotations, breaks around columns as
    their base text (break-within-bases, ruby-line-breaking-002)
  - [x] spaces at the edges of bases collapse with the text around them,
    breaks between bases without annotations, segment breaks between
    ideographs removed across boxes and ruby
  - [ ] block-ruby-001 (its reference forbids breaks between bases, which
    ruby-intrinsic-isize-001/003 and CSS Ruby need), ruby-line-breaking-001
    (no break inside a base, as `rb { white-space: nowrap }` of the
    sample style sheet would give), vertical ruby, min-content sizes of breakable columns, the old box model of ruby-box-generation-001..005 and
    intra-base-white-space-001, refs that conflict (ruby-bidi-003 with
    ruby-align-space-around, improperly-contained-annotation-001 with
    empty-ruby-base-container), rt-display-001 (needs line-height normal
    on rt, which 99 text-emphasis references do not), ruby-justification-001
    (rtc as a plain inline), ruby-overhang-spaces-015/019 (font
    and subpixel), ruby-reflow-001-opaqueruby
- **svg**: 563 of 581 pass.
  - [x] .svg tests as documents, CSS styling of inline SVG (selectors,
    var(), units, transforms, d:path()), `<use>`, symbol, switch, nested
    viewports, markers, paint-order, context-fill/-stroke,
    non-scaling-stroke, pathLength, path data up to its first error,
    svgView() and xywh= fragments, nested clips and masks, group opacity
  - [x] `<image>` (raster and SVG), `<text>` and `<tspan>` as glyph
    outlines (positions, anchors, baselines, inline-size, spacing,
    paint-order, shadows, in clip paths), the transform attribute of the
    outer svg, paint fallbacks, miter joins and width 1 by default,
    `<use>`, markers and gradients in other files, linked parameters
    (`link-parameters`, `param()` url modifiers and `:~:param()`)
  - [x] patterns, any 2D transform of the outer svg, bidi and
    `::first-letter` in SVG text, markers on non-scaling strokes, linked
    parameters in feImage, inherited currentColor in paint fallbacks, the
    path-length property, missing and negative radii
  - [x] `<textPath>` (startOffset, side, the path attribute, basic shapes
    and transformed hrefs, bidi), text of SVG images and backgrounds in
    the fonts of the document
  - [x] foreignObject with HTML content, SVG images as documents of their
    own (style sheets, `:target`, `@font-face` from data: URLs), external
    files in `<use>`, paint servers and markers, textLength, bearings,
    animations at rest, mix-blend-mode of inline SVG with the page
  - [x] paths, strokes (joins, caps, dashes) and gradients drawn by our
    own scanner in floating point, gradients in the user space of their
    shape; clip paths, masks and effect groups read only the definitions
    they use, so pattern-heavy files draw in under half a second (were
    15 to over 60s); CSS `zoom`
  - [x] SVG images drawn again when scaled, `<mpath>` and the rotate of
    animateMotion, animations taken at a `t=` media fragment, `<use>` of
    HTML files and of resources without an svg root, unclipped markers of
    filled shapes, glyph rotations built into the outlines
  - [ ] paint-context-006 (2 pixels outside a marker clip), marker-005
    and text-shadow-03 (references that differ from the spec's drawing),
    svg-with-outline (script, and outline on SVG elements),
    text-bidi-controls-anchors-1/2 (1 level on a few pixels), lang and
    xml:lang (need a CJK font), `<object>` with SVG as a document,
    display-none-mask (conflicts with the other mask
    tests), running animations, `inline-size` text (hand-made
    references whose lines are narrower than FreeSans measures them), textPath
    `method="stretch"` and `spacing`; a mask on a foreignObject whose
    content has `will-change: transform` is not applied
- **css/css-writing-modes**: 1115 of 1131 pass.
  - [x] vertical-rl, vertical-lr and sideways writing modes laid out in
    frames mapped onto the page, orthogonal flows sized as in
    css-writing-modes 7.3, text turned by quarter turns (also on GDI),
    logical properties by writing mode and direction, grid containers
  - [x] the central baseline, upright and mixed text-orientation by
    UAX #50, text-combine-upright, bidi and inline boxes in vertical lines,
    the principal writing mode from the body, the room of orthogonal flows,
    tables, multicol, flex and form controls in vertical frames
  - [ ] ch-units-vrl-007/008 (want horizontal ch for upright text, passed
    only while vertical ch was ignored), sizing-orthog-htb-in-vrl-*
    (references scrolled by script), checkbox and radio baselines (1px,
    font metrics), text-combine-upright-value-* and -compression-007,
    wm-propagation-body-042/054 (subpixel differences), sideways-inline-002/003,
    wm-propagation-svg-root-scrollbar

- **css/css-transforms**: 707 of 712 pass.
  - [x] 2D transforms, the individual properties (also 3D), `transform-box`,
    a transform on the root; 3D with `perspective`, `backface-visibility`
    and `preserve-3d`, planes sorted by depth and cut where they cross;
    the transform attribute of SVG elements read as SVG, with the CSS
    properties over it, and gradients that turn and skew with their shape
  - [ ] css-transform-scale-001-manual (hover), css-transform-inherit-rotate
    (its reference is not in the checkout), svg-matrix-045/047 (a pattern
    under a skew in a clip), scale-animation-with-var-001; projections are
    cut off 1536px around their box, cut planes may show a faint seam
- **css/css-animations**: 16 of 17 pass.
  - [x] `@keyframes` and `animation-*` without a clock: paused animations
    and those over 60s at the time of their delay, other finite ones
    ended, endless ones at rest (and never hiding content); all
    interpolable properties, `steps()`, `linear()`, `animation-composition`
    (accumulate as add), `@property` with initial values and syntax
  - [x] `::part()`, keyframes looked up in the tree of the rule that set
    the animation
  - [ ] anchor positioning (keyframes-tree-scoped-property-with-var);
    gradients and images swap halfway instead of blending
- **css/css-viewport**: 101 of 104 pass.
  - [x] `zoom`: lengths, fonts, inheritance, replaced elements, controls,
    iframes, clip, mask and SVG references, `-webkit-` aliases,
    `shape-outside`
  - [ ] `block-step-size`, one that needs script and the WPT host, small
    SVG differences
- **css/css-gaps**: 342 of 551 pass.
  - [x] gap decorations of grid, flex and multicol: column and row rules
    with lists and `repeat()`, `rule-break`, insets, `rule-overlap` and
    visibility, also in vertical writing modes and in columns
  - [x] gap decorations of grid and flex containers worked out per piece
    when columns break them (gaps at breaks dropped but counted in the
    color lists), grids broken between empty rows, nested multicols
    with clone, a visited link's list of rule colors
  - [x] gaps truncated at column breaks in grids, subgrids and column
    flex containers, rows after a truncated gap grown into it where an
    item spans it, gaps of a definite-height flex container in its last
    piece. Some of these rules are fitted to Chrome's references (a
    spanning item grows the row, a spanning subgrid truncates the gap)
  - [ ] grid-lanes (203, out of scope); flex 008 (column rule height),
    009, 012 (Chrome restarts at the column edge after an overflowing
    monolithic item), subgrid 002 (a 1px seam, Chrome's 1/64px column
    widths break flex 020), subgrid 011, multicol-gap-decorations-007
    (a row of columns after a spanner a full column-height tall)
- **css/css-shapes**: 234 of 236 pass.
  - [x] `shape-outside` with basic shapes, boxes, images and gradients,
    `shape-margin`, `shape-image-threshold`, also in vertical writing
    modes; only line boxes take the shape, floats and BFCs the margin box
  - [ ] shape-image-024 (the image upscale blurs its edge by 1px),
    spec-examples/shape-outside-008 (Ahem 1px lower, font metric rounding)
- **css/motion**: 93 of 93 pass.
  - [x] `offset-path` (ray(), basic shapes, path(), url() of SVG shapes,
    coord boxes), `offset-distance`, `-position`, `-anchor`, `-rotate`,
    also on SVG elements in their user space
  - [ ] not done: interpolation, the viewBox of a url() shape,
    `offset-position` alone, `offset-path: url()` on SVG elements
- **css/css-inline**: 179 of 185 pass.
  - [x] `text-box-trim`, `text-box-edge` and `text-box` through nested
    blocks, `initial-letter` (as a float sunk to its baseline),
    `alignment-baseline` and `baseline-shift` as longhands of
    vertical-align, quirks-mode `<br>` line heights
  - [x] text-box-trim of inline boxes, with floats, line-clamp, `<br
    clear>`, block-in-inline and ruby, central lines; the BASE table of
    web fonts; `baseline-shift: center` and the central, ideographic,
    mathematical and hanging alignment baselines (also on SVG tspans);
    raised and sunk initial letters that push lines down, letters beside
    earlier floats and letters
  - [x] text-box-trim at column breaks (CSSWG issues 5335 and 11363),
    relative offsets in columns applied after breaking, initial letters
    raised over ruby
  - [x] ruby annotations under a line take the leading over the next
    line (initial letters raised or dropped under ruby), auto underlines
    just under the baseline (the underline of an initial letter)
  - [ ] text-box-trim-multicol-014 (its reference breaks widows: 2),
    initial-letter-with-tab and -indentation (references without a spec
    basis), -float-001-vrl (references conflict); the BASE table of installed fonts, alignment
    baselines of atomic inlines
- **css/css-break**: 851 of 1182 pass (also its flexbox, grid, table and
  grid-lanes folders).
  - [x] flex and grid items broken in columns where all items side by side
    can break, forced breaks in items, abspos boxes broken with their
    containing block, clone without room for edges at a break
  - [x] overflow clips in columns (hidden content takes no room, abspos
    clipped to the pieces), broken blocks ending at cloned edges,
    abspos static positions and offsets at breaks, margins truncated at
    a break and kept after a forced one
  - [x] repeated table headers and footers, bottom edges kept with the
    last content, unbreakable and empty boxes overflowing blocks of a
    definite height, abspos boxes broken between their own lines, floats
    between the lines of their block, table cells as flows of their own
  - [x] each piece of a broken box transformed on its own, rows of flex
    and grid items and table cells grown where columns push content in
    them, column flex lines moved and broken line by line, row and column
    backgrounds per piece, orphans and widows against avoided breaks
  - [x] abspos boxes as flows of their own: they fill the columns after
    their containing block, also by their static position, in inline
    containing blocks, below spanners and in nested multicols, count in
    balancing when their height is known, and get a transformed piece
    per column; relative offsets applied after breaking
  - [ ] out-of-flow-in-multicolumn 027/028 (multicol in an abspos box),
    049, 058/062 (relative inlines around blocks), 063 and transform-014/025
    (vertical writing modes), 071/096 (outer balancing), 086/088, 099,
    109/111/114/115 (overflow clips), 117; box-decoration-break-clone-005;
    about 50 flex fragmentation
    tests (alignment after growth, negative margins with forced breaks,
    aspect-ratio), grid-item-fragmentation-027/038/039 and the grid oof and
    monolithic-overflow tests, more repeated headers (captions, clipping
    boxes, abspos), floats (5); grid-lanes (about 140); print
- **css/css-contain**: 300 of 310 pass.
  - [x] style containment (counters, list-item and quotes scoped), no
    propagation from a contained root or body, no baseline under layout
    containment, containment dropped on internal table and ruby boxes,
    size-contained multicol and selects
  - [x] size-contained grids and fieldsets with a legend, the bottom-edge
    baseline of size-contained scroll containers, layout and paint
    containment as stacking contexts, paint containment of tables
  - [ ] positioned inlines painted with their line, not in z-index order
    (layout-017/018, paint-021/025, also without contain), scrollbars,
    fragmentation, the tentative button and select tests
- **css/css-pseudo**: 107 of 111 pass (the tests without script).
  - [x] markers laid out as text (spacing, transforms, wrapping, bidi) on
    a line of their own when outside, image markers, a UA `::marker` rule;
    `::first-letter` punctuation, IJ and Indic conjuncts; opacity of
    `::first-line`; `::slider-*`, `::file-selector-button`; em units on
    `::first-line` borders, outside markers in vertical text
  - [ ] first-letter-with-quote/-with-span (conflict with CSS2
    first-letter-quote-002/005), grammar and spelling errors
- **css/css-counter-styles**: 229 of 236 pass.
  - [x] all predefined styles (also the long CJK, hebrew and ethiopic),
    `symbols()`, extends loops, padding by grapheme
  - [ ] disclosure markers in Ahem (no triangle glyphs), system-additive
    and system-symbolic (references need script)
- **css/WOFF2**: 293 of 298 pass.
  - [x] the file checked as OTS checks it: extra data, loca lengths,
    reserved hmtx flags rejected
  - [ ] tabledata-glyf-bbox-001 (CFF metrics), directory-knowntags-001 and
    tabledata-glyf-origlength-001..003 (text 8px higher, cause unknown)
- **css/css-variables**: 181 of 181 pass.
  - [x] custom properties computed per element with loop detection,
    invalid at computed-value time as `unset`, tokens kept apart, `{}`
    blocks as whole values, CSS-wide keywords from substitution
- **css/css-ui**: 114 of 116 pass.
  - [x] `outline-offset: inset`, negative offsets limited, outline widths
    snapped, `accent-color`, `outline-color: auto`, auto outlines around
    overflowing content, `revert` to UA shorthands
  - [ ] the tentative menulist-button mismatch tests
- **css/css-content**: 55 of 55 pass.
  - [x] `quotes: auto` by language (CLDR) and `match-parent`, gradients
    and `image-set()` as content that replaces an element, gradients in
    mixed content as images of the default object size
- **css/css-align**: 60 of 67 pass.
  - [x] `justify-self` and `justify-items` on blocks and tables,
    `align-content` making a block a formatting context and aligning
    table cells, inline grids lined up by a text field item,
    self-alignment of abspos boxes in their static-position rectangle
    (css-break column-grid-lanes-oof-fragmentation-012 fails since)
  - [x] grid baselines of text fields in vertical text and synthesized
    ones, a table baseline from the cells aligned on its first row, last
    baselines from the last row, synthesized row baselines,
    `align-content` on a block broken by columns kept at the start
  - [ ] baselines of scroll containers (baseline-of-scrollable-1a/1b conflict
    with CSS2 inline-block-baseline-003..006), align-self-static-position-003
    and -007 (half a pixel of line height from the Go font metrics),
    block-justify-self (its text wraps in the Go fonts),
    align-content-block-break-overflow-010/020 (a fixed-height box should
    fill each column it breaks in, needs columns.go reworked)
- **css/mediaqueries**: 45 of 48 pass.
  - [x] math functions in values, ranges of ratios and resolutions,
    `@custom-media` (names compared case-insensitively, as queries are
    lowercased before matching)
  - [ ] prefers-color-scheme in SVG images, print
- **css/css-nesting**: 12 of 12 pass.
  - [x] `@scope` nested in a style rule scoped to its elements (`&` in the
    prelude), declarations directly in `@scope` applied to the scoping
    root, `:has()` invalid inside `:has()`
- **css/css-logical**: 5 of 5 pass.
- **css/css-shadow**: 36 of 36 pass (css-shadow-parts and css-scoping were
  merged into it).
  - [x] `::slotted()` through nested slots, `::part()` out through
    `exportparts`, `:has-slotted`, normal declarations of the outer tree
    over the inner and `!important` the other way round
  - [ ] an outer `::part` rule should beat the part's own style attribute,
    container queries of `::part` rules are checked against the light-tree
    parent, the scripted tests (most of the suite) are not run here

## Other open work

Found while fixing the above, outside the reftests:

- JavaScript (internal/script, with goja): scripts, events, timers,
  fetch and XHR, MutationObserver, IntersectionObserver, `window[id]`,
  localStorage kept per origin, key, focus, mouse-move, scroll and resize
  events from both views, canvas 2D (paths, text in the page's fonts,
  gradients, patterns, clip, dashes, shadows, all composite operations;
  repainted without a layout), modal `alert`, `confirm` and `prompt`,
  and scripts in frames with their own window run in the app.
  MutationObserver reports as the DOM standard says (parser insertions
  at each pause of the parser), with Attr nodes, a live NamedNodeMap and live collections. ES modules,
  import maps, dynamic `import()` and syntax goja lacks go through esbuild
  (about 4.5 MB). Custom elements (define, upgrade, reactions,
  customized built-ins, `:defined`, `:state()`, ElementInternals and
  form-associated elements), shadow roots attached by scripts (rendered,
  with slots and event retargeting), activation behavior in dispatch.
  Each same-origin frame has a realm of its own (copies of the
  interface objects, made when a script first touches the frame).
  Open: manual slot
  assignment, `slotchange`, `delegatesFocus`, scripts and iframes in
  shadow trees, goja's WeakMap slows down past 1e5 keys
  (weak.Make on each get), TransformStream and other streams, structuredClone,
  WeakRef, regex `v`/`d` flags, code in eval and `new Function` not
  lowered, no module MIME check, cycles that read an export too early
  get undefined, modules in frames, canvas `filter` and letter-spacing, bidi in canvas
  text, `requestAnimationFrame` on timers, no focus event for autofocus
  before the scripts start, scripts in cross-origin
  frames, `clientX` in frames relative to the top page. Not yet tried
  on real Windows (the dialogs and events are only vetted).

- SVG `<text>` on GDI (outlines from ExtTextOut in a path, not
  GetGlyphOutline, for font linking and Uniscribe), variable web fonts
  drawn by GDI at their weight (an instance without variations is made for
  each place on the axes; it loses the hinting): checked under Wine only.
  To check on real Windows: SVG text from linked fonts (Arabic, CJK),
  synthetic bold outlines, the number of GDI handles.
- The edit box the app puts over a vertical text field or textarea shows
  its text horizontally.
- Range inputs are drawn as sliders that a click sets; there is no
  dragging and no keyboard control yet.
- Vertical text on GDI: `vert` glyphs from GSUB and metrics from vmtx and
  VORG, wide characters from the East Asian fonts of Windows by `lang`.
  Seen under Wine with Noto Sans CJK only; to check with Yu Gothic, MS
  Gothic and YaHei. Fallback for serif pages comes from sans-serif fonts,
  and vertical SVG text gets no `vert` glyphs.

- A `<select>` sits on its bottom edge, not its text baseline (text
  fields do now): with the Go fonts its text baseline is 15px where the
  strut ascent of its parent is 16px (x/image rounds metrics up), which
  breaks 5 WPT select tests that pass in browsers by a rounding tie.
  Rounding the Go fonts' metrics to the nearest pixel would add 12 CSS2
  passes but break 4 others.
- Scroll containers scroll in the app: the wheel moves the innermost box
  that can still move, overlay bars (only in the app, so reftests are
  unchanged) can be dragged and paged, the scroll keys move the box
  clicked last, and scripts have `scrollTop`, `scrollTo`,
  `scrollIntoView` and the scroll event. Scrolling a box or frame
  repaints without a layout unless the page has orthogonal writing-mode
  boxes. Open: boxes in transforms or columns draw bars but cannot be
  scrolled by the user, no auto-scroll while selecting,
  `::-webkit-scrollbar { display: none }`, bars on the left in RTL, a
  fragment on first load does not scroll boxes, a half-visible text field
  is not editable. Classic scrollbars that take room (branch
  worktree-agent-aa511203435e8f1d9, not merged) are 13 tests fewer.
- Performance: the first render takes a quarter to half of the time it did
  (`BenchmarkRender` in internal/raster) and GDI painting is 2 to 5 times
  faster in memory under Wine (`BenchmarkPaint` in internal/ui). Left:
  garbage collection, painting only `ps.rcPaint` and what a scroll
  uncovers. Blurred, filtered and masked layers are now kept between
  paints (scrolling such pages is 5 to 40 times faster under Wine), and
  `shadowSliced` draws shadows of very large boxes on GDI only. On Linux,
  text on the screen gets contrast as in Chromium, and layers are only
  as large as what is in them (scrolling helpbuoy.com, with its filtered
  icons, went from 600 to 12ms a step).
- Frames scroll with the wheel and their own bars, and their links
  (with `target`) and forms work. Open: navigation in a frame is not in
  the tab's history, arrow keys do not scroll a frame, two frames with
  the same src share one document, scrolling a frame lays out the whole
  page; untried on Windows, as are the GDI blend changes.
- Real sites compared with Chromium (about 40, see the v0.1.38 commits):
  open are `animation-timeline: view()` in `@supports` (css-tricks.com),
  csszengarden 218 and 220 (fonts, not looked into), synthesized
  all-small-caps, small caps under ::first-line. An empty flex item no
  longer keeps others from shrinking in the min-content width, against
  the spec's shared fraction but as browsers do.
- Text selection: dragging along the lines, double click for a word,
  triple click for a paragraph (lines without a gap between them). The
  Windows side is only vetted.
- Linux release files: tar.gz and .deb for amd64 and arm64 from
  release.sh (`./release.sh linux` builds only those); the arm64 build
  has not been run.
- CORS in the loader (internal/fetch/cors.go): request modes and
  credentials, preflights with a cache, filtered responses, crossorigin
  on img, link, script and SVG image, fonts as CORS requests, tainted
  canvases and CSSOM origin-clean. Both WPT runners use internal/wpt,
  a server on two ports for web-platform.test and its subdomains with
  the templates, `.headers` and pipes of wptserve. Open: https ports,
  most `.py` handlers (answered 501), header values with control bytes
  (net/http rejects them), postMessage between frames, workers, blob:
  URLs.
- Web fonts that GDI refuses now fall back to the next families of the
  list; not yet checked on real Windows whether GDI refuses any (seen on
  maussoft.com, not reproduced under Wine).

## Next suites

Add each to the WPT runner as its own test with its own failure list.
All the reftest suites planned so far run.

- **WPT testharness.js tests**: the script tests of the same checkout,
  run through internal/script by `runWPT` in internal/script/wpt_test.go.
  A local server serves the checkout (with `.headers`, the pages of
  `.any.js` and `.window.js` tests and simple `.sub` templates) and a
  `testharnessreport.js` that hands the results to the runner. The lists
  in internal/script/testdata name a failing subtest as `path: name`, or
  only the path when the harness fails or all its subtests do.
  - [x] `dom/nodes`: 331 of 402 files, 15915 of 16238 subtests pass.
    `dom/events`: 101 of 206 files, 667 of 884 subtests pass. Done:
    `attachShadow`, activation behavior, the interface of each HTML
    element, namespace prefixes in selectors, `compareDocumentPosition`,
    event handler attributes, `moveBefore` (as a removal and an
    insertion), processing instructions in the HTML parser (made by our
    copy of the x/net/html parser, which also keeps character references
    in comments) with their pseudo-attributes, event dispatch by the
    event-path algorithm of the DOM standard, namespaced attributes kept
    apart from null-namespace ones, TouchEvent, a realm per frame,
    constraint validation. Left: what `moveBefore` should preserve,
    `[*|TiTlE]` in XHTML, CSS animation and transition events (several
    moveBefore tests wait for `transitionstart`), postMessage between
    frames,
    the 162 xml-parser PI subtests (a PI without a root element is not
    well-formed), relatedTarget.window.html "Retarget a shadow-tree
    relatedTarget" (against the spec and the same file's early-return
    test), NodeList-static-length-getter-tampered-* near the harness
    timeout on a busy machine
  - [x] `dom/collections`: 12 of 12 files, 60 of 60 subtests.
    `dom/traversal`: 16 of 18 files, 1604 of 1610. `dom/ranges`: 44 of 69
    files, 44473 of 44710 (left: clonable shadow roots in cloneContents,
    the tentative OpaqueRange and `Range.expand`, StaticRange-constructor).
    `dom/abort`: 6 of 6 files, 37 of 37
  - [x] `domparsing`: 43 of 98 files, 774 of 2684 subtests. Own XML
    parser (CDATA, PIs, doctype entities, well-formedness errors), HTML
    and XML serialization as the specs say, DOMParser, innerHTML and
    friends in XML documents, the `setHTMLUnsafe` family. Left: the
    streaming `stream*` APIs (about 40 files), the Sanitizer API
    (setHTML and the safe positional methods), Trusted Types, force-async
    fragment scripts
  - [x] `html/webappapis/timers`: 17 of 17 files, 26 of 26 (a nesting
    test under 4 ms is flaky and listed). `atob`: 1 of 1, 380 of 380.
    `microtask-queuing`: 4 of 4, 9 of 9
  - [x] `custom-elements`: 112 of 222 files, 4087 of 4839 subtests. The
    parser now constructs custom elements as it inserts them. Left:
    scoped registries,
    errors reported to the definition's window, `connectedMoveCallback`
    called by moveBefore, focus of form-associated elements,
    computed accessible names
  - [x] `url`: 46 of 50 files, 10186 of 10196 subtests, with our own WHATWG
    URL parser (internal/weburl). Left: 7 IdnaTestV2 cases that x/net's
    idna rejects, scripts in frames, idlharness (`/interfaces`)
  - [x] `encoding`: 1241 of 1264 files, 1139681 of 1139873 subtests, all
    encodings of the Encoding Standard (internal/textenc), used for
    documents, forms, TextEncoder/TextDecoder and `characterSet`. Left:
    SharedArrayBuffer variants (goja), TextDecoderStream and
    TextEncoderStream, UTF-8 sniffing of undeclared documents (kept on
    purpose), GB18030 tables beyond what WPT checks, scripts without a
    charset decoded as UTF-8
  - [x] `html/webappapis/dynamic-markup-insertion`: 113 of 165 files, 229
    of 369 subtests. Pages with scripts are parsed again by a streaming
    parser (internal/htmlparse, a copy of x/net/html's with insertion
    points) that stops after each `</script>`: document.write, writeln,
    open and close as the standard says, parser-blocking, deferred and
    async scripts, DOMContentLoaded at the end of the parse, frames
    loaded as the parser inserts them. Left: module scripts in frames,
    window.open with an opener, navigation, history, reload and
    window.stop, limited-quirks rendering, the
    annotation-xml fragment bug, history-state (frames share one history,
    flaky by order)
  - [x] `css/cssom`: 183 of 271 files, 3718 of 3938 subtests. CSSOM backed
    by the engine's parser (internal/css/om*.go): style sheets and rule
    trees, insertRule and friends kept as overrides of the `<style>` text,
    declaration blocks with shorthands, serialization of values, selectors
    and media lists, adopted sheets (also in shadow trees), CSS.supports
    and CSS.escape, origin-clean sheets. Left: caret positions,
    styles of `::highlight()`, `::backdrop` and other pseudo-elements,
    alternate sheet sets, shorthands not yet
    expanded (font, font-variant, background), @page property access
  - [x] `webstorage`: 43 of 54 files, 1282 of 1293 subtests. Storage per
    window with named properties, quota errors and `storage` events to
    the other windows. Left: window.open, BroadcastChannel, the
    partitioned tests (need postMessage between frames)
  - [x] `uievents`: 17 of 18 files, 278 of 284 subtests, without the 57
    files that need testdriver.js (skipped). The UI event interfaces with
    their attributes, conversions and init methods, `window[i]` and
    `length` for frames. Left: a testdriver vendor (click, send_keys,
    action sequences), `offsetX`/`offsetY`, cross-origin frames
  - [x] `html/semantics/forms`: 295 of 420 files, 4454 of 5215 subtests
    (internal/script/forms.js). Constraint validation (patterns by RE2),
    the input type state machine and value sanitization, valueAsNumber
    and valueAsDate, stepUp/stepDown, selection of text controls, form
    owners, form.elements and RadioNodeList, the option list of the
    customizable select, the entry list and formdata event, FormData with
    files, multipart/form-data and text/plain submissions posted into
    target frames; checkedness and selectedness kept as state. Left: the
    form element pointer of the parser, most of customizable-select,
    label activation, submission from detached or navigated frames, the
    v-flag pattern syntax. form-double-submit* and
    input-untrusted-key-event are flaky and listed
  - [x] `html/semantics/scripting-1/the-script-element`: 327 of 408 files,
    1778 of 1979 subtests (moving-between-documents, 56 files, is skipped:
    it needs frames that parse as the response streams in). Script types
    and `language`, force-async and insertion order, scripts delaying the
    load event, charset and integrity, `<svg:script>`, module MIME, status
    and integrity checks, JSON, CSS and text modules, linking errors
    (internal/script/link.go). Left: `import()` in eval and Function
    (goja), `javascript:` URLs, blob URLs, workers, TDZ in module cycles
  - [x] `css/cssom-view`: 154 of 234 files, 1907 of 2271 subtests, without
    the testdriver files. Script tests are laid out at 800x600 with Ahem
    (internal/script/wpt_layout_test.go); getBoundingClientRect and
    getClientRects, offset/client/scroll sizes, scrolling with options,
    scroll-margin and scroll-padding, smooth scrolling, scroll and
    scrollend events, elementFromPoint, MediaQueryList change events.
    Left: getBoxQuads and convert*FromNode, caretPositionFromPoint, range
    rects of text, subpixel scroll and offset values, hit testing of image
    maps, SVG and pseudo-elements
  - [x] `xhr`: 222 of 301 files, 1025 of 1153 subtests (57 files with
    `.py` handlers not written in Go are skipped). XMLHttpRequest rewritten
    to its standard on the CORS loader. Left: workers, postMessage between
    frames, ProgressEvent details, overrideMimeType edge cases
  - [x] `fetch/api/headers`: 12 of 14 files, 239 of 293 subtests (the rest
    are header values with control bytes, which net/http rejects)
  - [ ] `cookies`, the rest of `fetch`
- **test262**: mostly tests goja, which runs it upstream (`tc39_test.go`),
  so use it to tell goja bugs from our own rather than as a suite of our
  own. Gaps inherited from goja: async generators, modules and dynamic
  `import()`, WeakRef and FinalizationRegistry, SharedArrayBuffer and
  Atomics, Temporal, decorators and some RegExp features (unicode
  property escapes, the `v` flag, match indices). The one browser part
  is `IsHTMLDDA` (`document.all`).
- **Interop 2026**: once testharness tests run, check the focus areas
  that apply (dialog and popover, CSS zoom, the event loop) on wpt.fyi.

## Other external tests

- **Acid3**: the scripts score 98/100 (TestAcid3 with ACID3 set to a copy
  of the test). Test 35 wants the root not to match :first-child, which
  Selectors 4 and WPT now say it does; test 46 needs a host that lays out
  frames. The rendering is not compared with the reference yet.
- **CSS Zen Garden** designs: render a set of them and compare with
  screenshots from a browser as a real-world check.
- **A list of popular sites** that work with little JavaScript (Wikipedia,
  Hacker News, lite news sites, documentation sites): keep screenshots
  and check them by eye for regressions after big layout changes.
