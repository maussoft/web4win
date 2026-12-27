package script

import (
	"testing"

	"github.com/maussoft/web4win/internal/wpt"
)

// TestWPTCSSOM runs the testharness.js tests of css/cssom, see runWPT.
func TestWPTCSSOM(t *testing.T) {
	runWPTCSS(t, "css/cssom", "testdata/wpt-cssom-fail.txt")
}

// runWPTCSS runs the tests of a directory of css, see runWPT, with the
// scripts and style sheets of css/support that they load.
func runWPTCSS(t *testing.T, dir, fails string) {
	if !testing.Short() {
		wpt.Checkout(t, dir, "css/support")
	}
	runWPT(t, dir, fails)
}

// TestWPTCSSOMView runs the testharness.js tests of css/cssom-view, see
// runWPT, without those that need testdriver.js.
func TestWPTCSSOMView(t *testing.T) {
	if !testing.Short() {
		wpt.Checkout(t, "css/cssom-view", "css/support")
	}
	runWPTSkipping(t, "css/cssom-view", "testdata/wpt-cssom-view-fail.txt", true)
}
