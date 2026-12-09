package browser

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maussoft/web4win/internal/fetch"
	"golang.org/x/net/html"
)

// installer stands in for a browser installer: binary data that is not a
// page.
var installer = bytes.Repeat([]byte("MZ\x90\x00binary\x00"), 100000)

func server(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<!doctype html><title>Page</title><link rel=stylesheet href=/style.css><p>hello</p>`)
	})
	mux.HandleFunc("/style.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		io.WriteString(w, `p{color:red}`)
	})
	mux.HandleFunc("/latin1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=iso-8859-1")
		w.Write([]byte("<title>caf\xe9</title>"))
	})
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/page", http.StatusFound)
	})
	// Like download.mozilla.org: a redirect to the file.
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/files/Setup%20161.exe", http.StatusFound)
	})
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-msdownload")
		w.Write(installer)
	})
	mux.HandleFunc("/attach", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Disposition", `attachment; filename="..\evil/report.html"`)
		io.WriteString(w, "<p>saved, not shown")
	})
	mux.HandleFunc("/untyped", func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Content-Type"] = nil
		w.Write(installer)
	})
	mux.HandleFunc("/untyped-html", func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Content-Type"] = nil
		io.WriteString(w, "<!DOCTYPE html><title>sniffed</title>")
	})
	mux.HandleFunc("/text", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "<b>not bold</b>")
	})
	mux.HandleFunc("/missing", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(404)
	})
	mux.HandleFunc("/form", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<title>"+r.Method+" "+r.Form.Get("q")+"</title>")
	})
	mux.HandleFunc("/cookie", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("k"); err == nil {
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<title>cookie "+c.Value+"</title>")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "k", Value: "v", Path: "/"})
		http.Redirect(w, r, "/cookie", http.StatusFound)
	})
	mux.HandleFunc("/frames", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<!doctype html><title>Frames</title><iframe src=/page></iframe><iframe src=/frames></iframe><iframe srcdoc="<link rel=stylesheet href=/style.css>"></iframe><iframe src=file:///etc/passwd></iframe>`)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func load(t *testing.T, c *fetch.Client, req fetch.Request) *Result {
	t.Helper()
	return Load(context.Background(), c, req, nil)
}

func TestLoadPage(t *testing.T) {
	s := server(t)
	c := fetch.New()
	r := load(t, c, fetch.Request{URL: s.URL + "/redirect#part"})
	if r.Err != nil || r.Doc == nil {
		t.Fatalf("%+v", r)
	}
	if r.URL != s.URL+"/page#part" {
		t.Errorf("URL %s", r.URL)
	}
	if r.Doc.Title != "Page" {
		t.Errorf("title %q", r.Doc.Title)
	}
	if reqs := r.Doc.SheetRequests(); len(reqs) != 0 {
		t.Errorf("style sheets not loaded: %v", reqs)
	}

	r = load(t, c, fetch.Request{URL: s.URL + "/latin1"})
	if r.Doc == nil || r.Doc.Title != "café" {
		t.Errorf("latin1 title %+v", r)
	}

	r = load(t, c, fetch.Request{URL: s.URL + "/text"})
	if r.Doc == nil || !strings.Contains(textOf(r), "<b>not bold</b>") {
		t.Errorf("text shown as %q", textOf(r))
	}

	r = load(t, c, fetch.Request{URL: s.URL + "/untyped-html"})
	if r.Doc == nil || r.Doc.Title != "sniffed" {
		t.Errorf("untyped HTML: %+v", r)
	}

	r = load(t, c, fetch.Request{URL: s.URL + "/missing"})
	if r.Err == nil {
		t.Error("no error for a missing file")
	}

	r = load(t, c, fetch.Request{URL: s.URL + "/cookie"})
	if r.Doc == nil || r.Doc.Title != "cookie v" {
		t.Errorf("cookie: %+v", r)
	}

	r = load(t, c, fetch.Request{URL: s.URL + "/form", Method: "POST", Body: []byte("q=a+b"), ContentType: "application/x-www-form-urlencoded"})
	if r.Doc == nil || r.Doc.Title != "POST a b" {
		t.Errorf("post: %+v", r)
	}
}

func textOf(r *Result) string {
	if r.Doc == nil {
		return ""
	}
	var b strings.Builder
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(r.Doc.Root)
	return b.String()
}

func TestLoadSpecial(t *testing.T) {
	c := fetch.New()
	if r := load(t, c, fetch.Request{URL: "about:home"}); r.Doc == nil || r.Doc.Title != "web4win" {
		t.Errorf("home: %+v", r)
	}
	if r := load(t, c, fetch.Request{URL: "javascript:alert(1)"}); r.Err == nil {
		t.Error("javascript: should fail")
	}
	if r := load(t, c, fetch.Request{URL: "mailto:a@example.com"}); !IsExternal(r.Err) {
		t.Errorf("mailto: %v", r.Err)
	}
	if r := load(t, c, fetch.Request{URL: "data:text/html,<title>d</title>"}); r.Doc == nil || r.Doc.Title != "d" {
		t.Errorf("data: %+v", r)
	}
}

// TestDownload follows a redirect to an installer, as the links on the
// start page do, and saves it.
func TestDownload(t *testing.T) {
	s := server(t)
	c := fetch.New()
	dir := t.TempDir()
	save := func(path string) string {
		t.Helper()
		r := load(t, c, fetch.Request{URL: s.URL + path})
		if r.Err != nil || r.Download == nil {
			t.Fatalf("%s: not a download: %+v", path, r)
		}
		var calls int
		got, err := Save(context.Background(), r.Download, dir, func(done, total int64) { calls++ })
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	p := save("/latest")
	if filepath.Base(p) != "Setup 161.exe" {
		t.Errorf("saved as %s", p)
	}
	data, err := os.ReadFile(p)
	if err != nil || !bytes.Equal(data, installer) {
		t.Errorf("content differs (%v)", err)
	}
	if _, err := os.Stat(p + ".part"); !os.IsNotExist(err) {
		t.Error("the .part file is left")
	}
	// The same again gets another name.
	if p2 := save("/latest"); filepath.Base(p2) != "Setup 161 (2).exe" {
		t.Errorf("second copy saved as %s", p2)
	}
	// An attachment is saved even when it is HTML, under a safe name.
	if p3 := save("/attach"); filepath.Dir(p3) != dir || filepath.Base(p3) != "report.html" {
		t.Errorf("attachment saved as %s", p3)
	}
	// Without a content type binary data is saved.
	if p4 := save("/untyped"); filepath.Base(p4) != "untyped" {
		t.Errorf("untyped saved as %s", p4)
	} else if data, _ := os.ReadFile(p4); !bytes.Equal(data, installer) {
		t.Error("untyped content differs")
	}
}

func TestDownloadCancel(t *testing.T) {
	s := server(t)
	c := fetch.New()
	dir := t.TempDir()
	r := load(t, c, fetch.Request{URL: s.URL + "/latest"})
	if r.Download == nil {
		t.Fatal("not a download")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Save(ctx, r.Download, dir, nil); err == nil {
		t.Error("no error after cancel")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Errorf("files left after cancel: %v", entries)
	}
}

func TestIncludeFragment(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/release", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<!doctype html><h1>v1</h1><details open><summary>Assets</summary>
<include-fragment src="/assets"><p>Loading</p></include-fragment>
<include-fragment src="/missing"><p>fallback</p></include-fragment></details>`)
	})
	mux.HandleFunc("/assets", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "text/html" {
			t.Errorf("Accept %q", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<ul><li><a href="/dl/app.msi">app.msi</a></li></ul><include-fragment src="/more"></include-fragment>`)
	})
	mux.HandleFunc("/more", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<a href="/dl/app.exe">app.exe</a>`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res := Load(context.Background(), fetch.New(), fetch.Request{URL: srv.URL + "/release"}, nil)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	var b strings.Builder
	html.Render(&b, res.Doc.Root)
	page := b.String()
	for _, want := range []string{"app.msi", "app.exe", "fallback"} {
		if !strings.Contains(page, want) {
			t.Errorf("%q is missing from %s", want, page)
		}
	}
	if strings.Contains(page, "Loading") {
		t.Error("the fallback of a loaded fragment is still there")
	}
	if len(res.Doc.FragmentRequests()) != 0 {
		t.Error("fragments are left to load")
	}
}

// The frames of a page are loaded with it, those in them too, up to a
// depth that ends a page that holds itself; a local file is not shown in
// a page from the web.
func TestLoadFrames(t *testing.T) {
	s := server(t)
	r := load(t, fetch.New(), fetch.Request{URL: s.URL + "/frames"})
	if r.Err != nil || r.Doc == nil {
		t.Fatalf("%+v", r)
	}
	if reqs := r.Doc.FrameRequests(); len(reqs) != 0 {
		t.Errorf("frames not loaded: %v", reqs)
	}
	if reqs := r.Doc.SheetRequests(); len(reqs) != 0 {
		t.Errorf("style sheets of frames not loaded: %v", reqs)
	}
	if localFrame("file:///etc/passwd", s.URL) != true || localFrame("file:///a", "file:///b") {
		t.Error("local frames")
	}
}
