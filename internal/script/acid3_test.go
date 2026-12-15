package script

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/fetch"
)

// TestAcid3 runs Acid3 from a copy in the folder that ACID3 names, served
// with the content types of acid3.acidtests.org, and reports its score
// and the tests that fail.
func TestAcid3(t *testing.T) {
	dir := os.Getenv("ACID3")
	if dir == "" {
		t.Skip("ACID3 names no folder")
	}
	types := map[string]string{
		"": "text/html; charset=utf-8", "index.html": "text/html; charset=utf-8",
		"empty.css": "text/html; charset=utf-8", "empty.html": "text/html; charset=utf-8",
		"empty.png": "image/png", "empty.txt": "text/plain; charset=utf-8",
		"font.ttf": "application/x-truetype-font", "empty.xml": "application/xml;charset=utf-8",
		"xhtml.1": "text/xml", "xhtml.2": "text/xml", "xhtml.3": "text/xml", "svg.xml": "image/svg+xml",
		"reference.html": "text/html; charset=utf-8",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.URL.Path)
		if r.URL.Path == "/" {
			name = "index.html"
		}
		ct, ok := types[name]
		data, err := os.ReadFile(filepath.Join(dir, name))
		if !ok || err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Write(data)
	}))
	defer srv.Close()
	c := fetch.New()
	res := browser.Load(context.Background(), c, fetch.Request{URL: srv.URL + "/"}, func(string) {})
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	h := &host{queue: make(chan func(), 10000)}
	p := New(res.Doc, h, c)
	defer p.Close()
	p.Start()
	end := time.After(60 * time.Second)
	for {
		select {
		case f := <-h.queue:
			f()
			if v, _ := p.Eval("typeof tests == 'object' && index >= tests.length"); v == "true" {
				score, _ := p.Eval("score")
				log, _ := p.Eval("log")
				t.Logf("Acid3 score %s/100\n%s", score, log)
				return
			}
		case <-end:
			score, _ := p.Eval("score + ' (at test ' + index + ')'")
			log, _ := p.Eval("log")
			t.Fatalf("Acid3 did not finish: score %s\n%s", score, log)
		}
	}
}
