package script

import (
	"testing"

	"github.com/maussoft/web4win/internal/wpt"
)

// wptDOMShared are the scripts in dom that the tests of its directories
// load as ../common.js and ../constants.js: the checkout is sparse, by
// patterns that match paths, so they are asked for by name.
var wptDOMShared = []string{"dom/common.js", "dom/constants.js"}

// runWPTDOM runs the tests of a directory of dom, see runWPT.
func runWPTDOM(t *testing.T, dir, fails string) {
	if !testing.Short() {
		wpt.Checkout(t, append([]string{dir}, wptDOMShared...)...)
	}
	runWPT(t, dir, fails)
}

// TestWPTDOMCollections runs the testharness.js tests of dom/collections,
// see runWPT.
func TestWPTDOMCollections(t *testing.T) {
	runWPTDOM(t, "dom/collections", "testdata/wpt-dom-collections-fail.txt")
}

// TestWPTDOMTraversal runs the testharness.js tests of dom/traversal, see
// runWPT.
func TestWPTDOMTraversal(t *testing.T) {
	runWPTDOM(t, "dom/traversal", "testdata/wpt-dom-traversal-fail.txt")
}

// TestWPTDOMRanges runs the testharness.js tests of dom/ranges, see runWPT.
func TestWPTDOMRanges(t *testing.T) {
	runWPTDOM(t, "dom/ranges", "testdata/wpt-dom-ranges-fail.txt")
}

// TestWPTDOMAbort runs the testharness.js tests of dom/abort, see runWPT.
func TestWPTDOMAbort(t *testing.T) {
	runWPTDOM(t, "dom/abort", "testdata/wpt-dom-abort-fail.txt")
}
