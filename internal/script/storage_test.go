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
	if data, err := os.ReadFile(file); err != nil || string(data) != `[["a","one"],["b","two"]]` {
		t.Fatalf("the file has %q, %v", data, err)
	}

	restart()
	p, _ = page(t, `<!doctype html>`, "https://example.test:8443/y")
	if got := eval(t, p, `localStorage.getItem('a') + localStorage.b + localStorage.length + localStorage.key(0)`); got != "onetwo2a" {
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

func TestStorageEvent(t *testing.T) {
	const u = "https://storage-event.test/"
	p, _ := page(t, `<!doctype html><script>localStorage.clear()</script>`, u)
	q, hq := page(t, `<!doctype html><script>var got = []; addEventListener('storage', function (e) {
		got.push([e.key, e.oldValue, e.newValue, e.url, e.storageArea === localStorage].join())
	})</script>`, u+"q")
	other, ho := page(t, `<!doctype html><script>var got = 0; addEventListener('storage', function () { got++ })</script>`, "https://other.test/")
	eval(t, p, `localStorage.setItem('k', 'v'); localStorage.setItem('k', 'v'); localStorage.k = 'w'; sessionStorage.setItem('s', '1'); localStorage.clear()`)
	want := "k,,v," + u + ",true|k,v,w," + u + ",true|,,," + u + ",true"
	hq.wait(t, func() bool { return eval(t, q, `got.join('|')`) == want })
	for len(ho.queue) > 0 {
		(<-ho.queue)()
	}
	if got := eval(t, other, `got`); got != "0" {
		t.Errorf("another origin heard %s events", got)
	}
	if got := eval(t, p, `localStorage.length + ',' + sessionStorage.length + ',' + Object.keys(sessionStorage)`); got != "0,1,s" {
		t.Errorf("after the changes: %s", got)
	}
}
