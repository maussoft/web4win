package script

import (
	"testing"

	"github.com/maussoft/web4win/internal/wpt"
)

// wptFetchShared are the support files of fetch that the tests of its
// directories load from ../resources.
var wptFetchShared = []string{"fetch/api/resources"}

// TestWPTFetchHeaders runs the testharness.js tests of fetch/api/headers,
// see runWPT.
func TestWPTFetchHeaders(t *testing.T) {
	if !testing.Short() {
		wpt.Checkout(t, append([]string{"fetch/api/headers"}, wptFetchShared...)...)
	}
	runWPT(t, "fetch/api/headers", "testdata/wpt-fetch-headers-fail.txt")
}
