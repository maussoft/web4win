# Todo: external tests to pass

web4win has no JavaScript, so only tests that render without script count.
Script-driven tests (testharness.js, Acid3) are out of scope.

## Passing

- **Acid1** (`css/CSS2/css1/c5526c-display-000.xht` in WPT): passes.
- **Acid2** (`TestAcid2`, downloads the test and reference): passes.

## In progress

- **WPT CSS 2.1 reftests** (`css/CSS2`, `TestWPTCSS2`): 5777 of 5860 pass.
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

## Next suites

Add each to the WPT runner as its own test with its own failure list, in
this order (most used on real pages first):

1. **css/selectors**: the reftests; selectors are mostly done already.
2. **css/css-backgrounds**: multiple backgrounds, `background-size`,
   `border-radius`, `box-shadow`.
3. **css/css-flexbox**: flex layout is implemented, measure how far off it is.
4. **css/css-text** and **css/css-text-decor**: white-space, wrapping,
   `text-transform`, decorations.
5. **css/css-values**: units and `calc()`.
6. **css/css-color**: color syntax and `currentColor`, `opacity`.
7. **css/css-box**, **css/css-sizing**: `min-content`, `max-content`,
   `fit-content`, `box-sizing`, `aspect-ratio`.
8. **css/css-position**: sticky and fixed positioning.
9. **css/css-tables**: the CSS 3 table algorithm.
10. **css/css-lists**, **css/css-overflow**, **css/css-display**.
11. **css/css-grid**: grid layout is implemented, measure it.
12. **css/css-fonts**: `@font-face` with WOFF/WOFF2, font matching.
13. **css/css-multicol**: multi-column layout (not implemented).
14. **css/css-writing-modes**: vertical text (not implemented, low priority).
15. **svg** reftests that use no script.
16. **html/rendering**: the UA style sheet of the HTML spec
    (lists, tables, form controls, `hidden`, `<center>`, etc.).

## Other external tests

- **Acid3**: needs JavaScript, out of scope.
- **CSS Zen Garden** designs: render a set of them and compare with
  screenshots from a browser as a real-world check.
- **A list of popular sites** that work without JavaScript (Wikipedia,
  Hacker News, lite news sites, documentation sites): keep screenshots
  and check them by eye for regressions after big layout changes.
