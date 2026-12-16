package script

import "testing"

// TestWPTURL runs the testharness.js tests of url, see runWPT.
func TestWPTURL(t *testing.T) {
	runWPT(t, "url", "testdata/wpt-url-fail.txt")
}

// TestWPTEncoding runs the testharness.js tests of encoding, see runWPT.
func TestWPTEncoding(t *testing.T) {
	runWPT(t, "encoding", "testdata/wpt-encoding-fail.txt")
}
