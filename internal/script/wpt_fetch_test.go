package script

import (
	pathpkg "path"
	"regexp"
	"strings"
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

// TestWPTXHR runs the testharness.js tests of xhr, see runWPT, but not
// those that use a .py handler of the suite that is not written in Go in
// wptPy.
func TestWPTXHR(t *testing.T) {
	runWPTSkip(t, "xhr", "testdata/wpt-xhr-fail.txt", wptNeedsPy)
}

// wptPyRe matches the names of .py handlers in a test.
var wptPyRe = regexp.MustCompile(`[\w./-]*\.py\b`)

// wptNeedsPy tells whether a test at path, with the source src, uses a
// .py handler that wptPy does not have: one named in the test, relative
// to it or to the root.
func wptNeedsPy(path, src string) bool {
	for _, m := range wptPyRe.FindAllString(src, -1) {
		p := m
		if !strings.HasPrefix(p, "/") {
			p = pathpkg.Join("/", pathpkg.Dir(path), p)
		}
		if wptPy[pathpkg.Clean(p)] == nil {
			return true
		}
	}
	return false
}
