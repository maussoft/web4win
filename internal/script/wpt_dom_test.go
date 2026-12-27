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

// TestWPTDOMParsing runs the testharness.js tests of domparsing, see runWPT.
func TestWPTDOMParsing(t *testing.T) {
	runWPT(t, "domparsing", "testdata/wpt-domparsing-fail.txt")
}

// TestWPTTimers runs the testharness.js tests of html/webappapis/timers,
// see runWPT.
func TestWPTTimers(t *testing.T) {
	runWPT(t, "html/webappapis/timers", "testdata/wpt-timers-fail.txt")
}

// TestWPTAtob runs the testharness.js tests of html/webappapis/atob, see
// runWPT.
func TestWPTAtob(t *testing.T) {
	runWPT(t, "html/webappapis/atob", "testdata/wpt-atob-fail.txt")
}

// TestWPTMicrotaskQueuing runs the testharness.js tests of
// html/webappapis/microtask-queuing, see runWPT.
func TestWPTMicrotaskQueuing(t *testing.T) {
	runWPT(t, "html/webappapis/microtask-queuing", "testdata/wpt-microtask-queuing-fail.txt")
}

// TestWPTWebStorage runs the testharness.js tests of webstorage, see
// runWPT.
func TestWPTWebStorage(t *testing.T) {
	runWPT(t, "webstorage", "testdata/wpt-webstorage-fail.txt")
}

// TestWPTUIEvents runs the testharness.js tests of uievents that do not
// need testdriver.js, see runWPTSkipping.
func TestWPTUIEvents(t *testing.T) {
	if !testing.Short() {
		// The IDL of its idlharness test and of what it depends on.
		wpt.Checkout(t, "interfaces/uievents.idl", "interfaces/html.idl", "interfaces/dom.idl")
	}
	runWPTSkipping(t, "uievents", "testdata/wpt-uievents-fail.txt", true)
}

// TestWPTDynamicMarkupInsertion runs the testharness.js tests of
// html/webappapis/dynamic-markup-insertion, see runWPT.
func TestWPTDynamicMarkupInsertion(t *testing.T) {
	runWPT(t, "html/webappapis/dynamic-markup-insertion", "testdata/wpt-dynamic-markup-insertion-fail.txt")
}

// TestWPTForms runs the testharness.js tests of html/semantics/forms that
// do not need testdriver.js, see runWPTSkipping.
func TestWPTForms(t *testing.T) {
	runWPTSkipping(t, "html/semantics/forms", "testdata/wpt-forms-fail.txt", true)
}
