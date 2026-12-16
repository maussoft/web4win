// Package wpt fetches the Web Platform Tests for the tests of other
// packages: a sparse clone at a fixed commit, shared by the reftests of
// internal/raster and the script tests of internal/script.
package wpt

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The Web Platform Tests at a fixed commit, so that the lists of known
// failures stay valid.
const (
	Repo   = "https://github.com/web-platform-tests/wpt.git"
	Commit = "5b1610119463e24e1bd85746b390785d829a30ef"
)

// Checkout returns the directory of the Web Platform Tests with dirs
// checked out: $WEB4WIN_WPT, or a sparse clone at Commit in the user's
// cache directory, made on the first run and extended with the
// directories that a later run asks for. Without git or a network the
// test is skipped.
func Checkout(t testing.TB, dirs ...string) string {
	t.Helper()
	if dir := os.Getenv("WEB4WIN_WPT"); dir != "" {
		return dir
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = os.TempDir()
	}
	dir := filepath.Join(cache, "web4win", "wpt-"+Commit[:12])
	// Several test processes can share the checkout: a lock file keeps
	// two of them from changing it at once.
	lock := dir + ".lock"
	os.MkdirAll(filepath.Dir(lock), 0o755)
	for i := 0; ; i++ {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			f.Close()
			break
		}
		if i > 600 {
			t.Skipf("the Web Platform Tests checkout is locked by %s", lock)
		}
		time.Sleep(time.Second)
	}
	defer os.Remove(lock)
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("cannot download the Web Platform Tests: git %s: %v\n%s", strings.Join(args, " "), err, b)
		}
	}
	// The checkout is done when HEAD is the commit.
	if head, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output(); err == nil && strings.TrimSpace(string(head)) == Commit {
		// A directory can exist without being checked out, when a test
		// wrote into it: ask git which ones are.
		out, err := exec.Command("git", "-C", dir, "sparse-checkout", "list").Output()
		if err != nil {
			t.Skipf("cannot list the Web Platform Tests checkout: %v", err)
		}
		have := strings.Fields(string(out))
		var missing []string
		for _, d := range dirs {
			if !slices.Contains(have, d) {
				missing = append(missing, d)
			}
		}
		if len(missing) > 0 {
			t.Logf("adding %s to the Web Platform Tests in %s", strings.Join(missing, ", "), dir)
			git(append([]string{"sparse-checkout", "add", "--"}, missing...)...)
		}
		return dir
	}
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Skip(err)
	}
	t.Logf("downloading %s of the Web Platform Tests into %s", strings.Join(dirs, ", "), dir)
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(dir)
		}
	}()
	git("init", "-q")
	git("remote", "add", "origin", Repo)
	git("sparse-checkout", "set", "--no-cone", strings.Join(dirs, "\n"))
	git("fetch", "-q", "--depth", "1", "--filter=blob:none", "origin", Commit)
	git("checkout", "-q", "FETCH_HEAD")
	ok = true
	return dir
}
