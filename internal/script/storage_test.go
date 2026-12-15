package script

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalStorageKept(t *testing.T) {
	dir := t.TempDir()
	restart := func() {
		storesMu.Lock()
		stores = map[string]*store{}
		storesMu.Unlock()
	}
	SetStorageDir(dir)
	restart()
	t.Cleanup(func() { SetStorageDir(""); restart() })

	p, _ := page(t, `<!doctype html><script>localStorage.setItem('a', '1'); localStorage.b = 'two'; localStorage.setItem('a', 'one')</script>`, "https://example.test:8443/x")
	p.Close()
	SaveStorage()
	file := filepath.Join(dir, "https_3a_2f_2fexample.test_3a8443.json")
	if data, err := os.ReadFile(file); err != nil || string(data) != `[["b","two"],["a","one"]]` {
		t.Fatalf("the file has %q, %v", data, err)
	}

	restart()
	p, _ = page(t, `<!doctype html>`, "https://example.test:8443/y")
	if got := eval(t, p, `localStorage.getItem('a') + localStorage.b + localStorage.length + localStorage.key(0)`); got != "onetwo2b" {
		t.Errorf("after a restart: %s", got)
	}
	q, _ := page(t, `<!doctype html>`, "https://other.test/")
	if got := eval(t, q, `localStorage.length + ',' + sessionStorage.length`); got != "0,0" {
		t.Errorf("another origin: %s", got)
	}
	eval(t, p, `localStorage.clear()`)
	SaveStorage()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the file of an empty storage stays: %v", err)
	}
}
