package script

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/wpt"
)

// wptDirs are checked out for every suite of testharness.js tests, next to
// the suite's own.
var wptDirs = []string{"resources", "common", "images", "fonts"}

// TestWPTDOMNodes runs the testharness.js tests of dom/nodes, see runWPT.
func TestWPTDOMNodes(t *testing.T) {
	runWPT(t, "dom/nodes", "testdata/wpt-dom-nodes-fail.txt")
}

// TestWPTDOMEvents runs the testharness.js tests of dom/events, see runWPT.
func TestWPTDOMEvents(t *testing.T) {
	runWPT(t, "dom/events", "testdata/wpt-dom-events-fail.txt")
}

// TestWPTCustomElements runs the testharness.js tests of custom-elements,
// see runWPT.
func TestWPTCustomElements(t *testing.T) {
	runWPT(t, "custom-elements", "testdata/wpt-custom-elements-fail.txt")
}

// wptReport stands in for /resources/testharnessreport.js: it hands the
// results of the page to the runner when the harness is done.
const wptReport = `setup({output: false});
add_completion_callback(function (tests, status) {
  __wptDone(JSON.stringify({
    status: status.status,
    message: status.message || '',
    tests: tests.map(function (t) {
      return {name: t.name, status: t.status, message: t.message || ''};
    })
  }));
});
`

// The statuses of testharness.js, of a subtest and of the harness.
var (
	wptTestStatus    = []string{"PASS", "FAIL", "TIMEOUT", "NOTRUN", "PRECONDITION_FAILED"}
	wptHarnessStatus = []string{"OK", "ERROR", "TIMEOUT", "PRECONDITION_FAILED"}
)

type wptResult struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
	Tests   []struct {
		Name    string `json:"name"`
		Status  int    `json:"status"`
		Message string `json:"message"`
	} `json:"tests"`
}

// runWPT runs each testharness.js test under dir, with scripts, in a page
// of its own, served from the checkout by a server like the one of the
// test suite. The failures are listed in the file fails, a line for each
// subtest that fails, as "path: name", or only "path" when the harness
// fails or all subtests of the file fail. The test fails when a failure
// is not listed, and logs the listed ones that pass.
// WEB4WIN_WPT_UPDATE=1 rewrites the list, WEB4WIN_WPT=dir uses a checkout
// of the Web Platform Tests instead of downloading one, WEB4WIN_WPT_RUN=re
// runs only the tests whose path matches and logs what their scripts log.
func runWPT(t *testing.T, dir, wptFails string) {
	runWPTSkipping(t, dir, wptFails, false)
}

// runWPTSkipping is runWPT, without the tests that use testdriver.js
// when noDriver is set: they need a driver of the browser for their user
// input, which the runner does not have.
func runWPTSkipping(t *testing.T, dir, wptFails string, noDriver bool) {
	if testing.Short() {
		t.Skip("the Web Platform Tests are not run in short mode")
	}
	root := wpt.Checkout(t, append([]string{dir}, wptDirs...)...)
	var filter *regexp.Regexp
	if re := os.Getenv("WEB4WIN_WPT_RUN"); re != "" {
		filter = regexp.MustCompile(re)
	} else {
		// The scripts of hundreds of pages log what goes wrong.
		old := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
		t.Cleanup(func() { slog.SetDefault(old) })
	}
	// A script of a test may run as long as the harness lets a long test
	// run, so that a slow loop does not fail only on a busy machine.
	oldLimit := limit
	limit = 60 * time.Second
	defer func() { limit = oldLimit }()
	tests := wptScriptTests(t, root, dir, filter, noDriver)
	srv := httptest.NewServer(wptHandler(root))
	defer srv.Close()

	type outcome struct {
		fails []string // the lines of the list
		why   []string // why each fails
		total int      // subtests
	}
	outcomes := make([]outcome, len(tests))
	sem := make(chan struct{}, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for i, tc := range tests {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			res, err := tc.run(srv.URL)
			o := &outcomes[i]
			if err != nil {
				o.fails, o.why = []string{tc.path}, []string{err.Error()}
				return
			}
			o.total = len(res.Tests)
			if filter != nil {
				// Each subtest that fails, also when the harness fails.
				for _, st := range res.Tests {
					if st.Status != 0 {
						t.Logf("%s: %s (%s: %s)", tc.path, st.Name, wptName(wptTestStatus, st.Status), st.Message)
					}
				}
			}
			if res.Status != 0 || len(res.Tests) == 0 {
				why := "no subtests"
				if res.Status != 0 {
					why = "harness " + wptName(wptHarnessStatus, res.Status) + ": " + res.Message
				}
				o.fails, o.why = []string{tc.path}, []string{why}
				return
			}
			for _, st := range res.Tests {
				if st.Status != 0 {
					// The list is read without the spaces at the ends of lines.
					o.fails = append(o.fails, strings.TrimSpace(tc.path+": "+wptEscape(st.Name)))
					o.why = append(o.why, wptName(wptTestStatus, st.Status)+": "+st.Message)
				}
			}
			if len(o.fails) == len(res.Tests) && len(res.Tests) > 1 {
				o.fails, o.why = []string{tc.path}, []string{fmt.Sprintf("all %d subtests fail, the first: %s", len(res.Tests), o.why[0])}
			}
		}()
	}
	wg.Wait()

	known := map[string]bool{}
	if b, err := os.ReadFile(wptFails); err == nil {
		for l := range strings.SplitSeq(string(b), "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
				known[l] = true
			}
		}
	}
	var fails, newFails []string
	failing := map[string]bool{}
	files, subtests, passFiles, passSubtests := len(tests), 0, 0, 0
	for i, tc := range tests {
		o := outcomes[i]
		subtests += o.total
		if len(o.fails) == 0 {
			passFiles++
			passSubtests += o.total
			continue
		}
		if o.fails[0] != tc.path {
			passSubtests += o.total - len(o.fails)
		}
		for j, f := range o.fails {
			fails = append(fails, f)
			failing[f] = true
			// A subtest fails as listed when its file is listed whole.
			if !known[f] && !known[tc.path] {
				newFails = append(newFails, f+" ("+wptEscape(o.why[j])+")")
			}
		}
	}
	var fixed []string
	for _, tc := range tests {
		for l := range known {
			if (l == tc.path || strings.HasPrefix(l, tc.path+": ")) && !failing[l] {
				fixed = append(fixed, l)
			}
		}
	}
	slices.Sort(fixed)
	t.Logf("%d of %d files and %d of %d subtests pass", passFiles, files, passSubtests, subtests)
	if os.Getenv("WEB4WIN_WPT_UPDATE") != "" {
		if filter != nil {
			t.Fatal("WEB4WIN_WPT_UPDATE with WEB4WIN_WPT_RUN would drop the other tests from the list")
		}
		var b bytes.Buffer
		fmt.Fprintf(&b, "# The testharness.js tests of %s in the Web Platform Tests that fail, see runWPT.\n", dir)
		for _, f := range fails {
			b.WriteString(f)
			b.WriteByte('\n')
		}
		if err := os.WriteFile(wptFails, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if len(fixed) > 0 {
		t.Logf("%d listed failures pass now, run with WEB4WIN_WPT_UPDATE=1 to update the list:\n%s", len(fixed), strings.Join(fixed, "\n"))
	}
	if len(newFails) > 0 {
		t.Errorf("%d failures that are not listed:\n%s", len(newFails), strings.Join(newFails, "\n"))
	}
}

// wptName returns the name of a status.
func wptName(names []string, s int) string {
	if s >= 0 && s < len(names) {
		return names[s]
	}
	return fmt.Sprint(s)
}

// wptEscape keeps a name or message on one line.
func wptEscape(s string) string {
	return strings.NewReplacer("\\", "\\\\", "\n", "\\n", "\r", "\\r").Replace(s)
}

type wptScriptTest struct {
	path string // the URL path, without the leading slash, with a variant
	long bool   // a timeout=long test
}

var (
	wptHarnessRe = regexp.MustCompile(`(?i)<script[^>]*src=["']?/resources/testharness\.js`)
	wptVariantRe = regexp.MustCompile(`(?i)<meta\s+name=["']?variant["']?\s+content=["']([^"']*)["']`)
	wptLongRe    = regexp.MustCompile(`(?i)<meta\s+name=["']?timeout["']?\s+content=["']?long`)
	wptMetaRe    = regexp.MustCompile(`(?m)^//\s*META:\s*(\w+)=(.*)$`)
	wptDriverRe  = regexp.MustCompile(`/resources/testdriver\.js`)
)

// wptScriptTests lists the testharness.js tests under dir: the pages that
// load the harness, and the pages that the server makes of .any.js and
// .window.js files, each variant on its own. With noDriver it leaves out
// those that load testdriver.js.
// wptSkipDirs are the directories of tests that cannot run here, see
// where they are added.
var wptSkipDirs = map[string]bool{}

func wptScriptTests(t *testing.T, root, dir string, filter *regexp.Regexp, noDriver bool) []wptScriptTest {
	var tests []wptScriptTest
	err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "support", "resources", "crashtests", "tools":
				return filepath.SkipDir
			}
			if rel, err := filepath.Rel(root, p); err == nil && wptSkipDirs[filepath.ToSlash(rel)] {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if strings.Contains(name, "-manual.") {
			return nil
		}
		var page string
		var variants []string
		long := false
		switch {
		case strings.HasSuffix(name, ".any.js"), strings.HasSuffix(name, ".window.js"):
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			meta := wptMeta(string(b))
			if noDriver && wptDriverRe.Match(b) {
				return nil
			}
			if g := meta["global"]; strings.HasSuffix(name, ".any.js") && len(g) > 0 && !wptWindowGlobal(g) {
				return nil
			}
			page = strings.TrimSuffix(rel, ".js") + ".html"
			variants = meta["variant"]
			long = slices.Contains(meta["timeout"], "long")
		case strings.HasSuffix(name, ".js"):
			return nil
		default:
			switch pathpkg.Ext(name) {
			case ".html", ".htm", ".xhtml", ".xht", ".svg":
			default:
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			src := string(b)
			if !wptHarnessRe.MatchString(src) || noDriver && wptDriverRe.MatchString(src) {
				return nil
			}
			page = rel
			for _, m := range wptVariantRe.FindAllStringSubmatch(src, -1) {
				variants = append(variants, m[1])
			}
			long = wptLongRe.MatchString(src)
		}
		if len(variants) == 0 {
			variants = []string{""}
		}
		for _, v := range variants {
			tc := wptScriptTest{path: page + v, long: long}
			if filter == nil || filter.MatchString(tc.path) {
				tests = append(tests, tc)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tests
}

// wptMeta returns the // META: lines of a .any.js or .window.js file.
func wptMeta(src string) map[string][]string {
	m := map[string][]string{}
	for _, l := range wptMetaRe.FindAllStringSubmatch(src, -1) {
		m[l[1]] = append(m[l[1]], strings.TrimSpace(l[2]))
	}
	return m
}

// wptWindowGlobal reports whether the global= values of a .any.js file
// include a window.
func wptWindowGlobal(globals []string) bool {
	for _, g := range globals {
		for s := range strings.SplitSeq(g, ",") {
			switch strings.TrimSpace(s) {
			case "window", "default":
				return true
			}
		}
	}
	return false
}

// run loads the test with its scripts and returns the results that the
// harness reports. The harness times out itself after 10 seconds, or 60
// for a long test; the page gets 10 seconds more, then the harness is
// told to time out.
func (tc wptScriptTest) run(base string) (res *wptResult, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	c := fetch.New()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	l := browser.Load(ctx, c, fetch.Request{URL: base + "/" + tc.path}, func(string) {})
	if l.Err != nil {
		return nil, l.Err
	}
	h := newLayoutHost(base, c, l.Doc)
	p := New(l.Doc, h, c)
	defer p.Close()
	// The tests that run side by side have a localStorage each.
	p.storagePart = tc.path
	done := make(chan string, 1)
	p.vm.Set("__wptDone", func(s string) {
		select {
		case done <- s:
		default:
		}
	})
	p.Start()
	limit := 20 * time.Second
	if tc.long {
		limit = 70 * time.Second
	}
	end := time.After(limit)
	forced := false
	for {
		select {
		case s := <-done:
			res = &wptResult{}
			if err := json.Unmarshal([]byte(s), res); err != nil {
				return nil, err
			}
			return res, nil
		case f := <-h.queue:
			f()
		case <-end:
			if forced {
				return nil, fmt.Errorf("timeout: the harness did not finish")
			}
			forced = true
			p.Eval("typeof tests == 'object' && tests && tests.timeout && tests.timeout()")
			end = time.After(5 * time.Second)
		}
	}
}

// wptHandler serves the checkout at root as the server of the test suite
// does, for what the testharness.js tests here need: files with the
// headers of their .headers files, the pages of .any.js and .window.js
// tests, the substitutions of .sub files for this server, and the report
// of the harness to the runner.
func wptHandler(root string) http.Handler {
	wptRoot = root
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := pathpkg.Clean("/" + r.URL.Path)
		if p == "/resources/WebIDLParser.js" {
			// An alias of the server of the test suite.
			p = "/resources/webidl2/lib/webidl2.js"
		}
		if p == "/resources/testharnessreport.js" {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			io.WriteString(w, wptReport)
			return
		}
		if f := wptPy[p]; f != nil {
			f(w, r)
			return
		}
		file := filepath.Join(root, filepath.FromSlash(p))
		for _, kind := range []string{".any", ".window"} {
			if strings.HasSuffix(p, kind+".html") {
				js := strings.TrimSuffix(p, ".html") + ".js"
				b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(js)))
				if err != nil {
					break
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				io.WriteString(w, wptWrapper(js, wptMeta(string(b))))
				return
			}
		}
		b, err := os.ReadFile(file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		ct := ""
		if h, err := os.ReadFile(file + ".headers"); err == nil {
			for line := range strings.SplitSeq(string(h), "\n") {
				if k, v, ok := strings.Cut(line, ":"); ok {
					k, v = strings.TrimSpace(k), strings.TrimSpace(v)
					if strings.EqualFold(k, "content-type") {
						ct = v
						continue
					}
					w.Header().Add(k, v)
				}
			}
		}
		if ct == "" {
			ct = wptType(p)
		}
		pipe := wptParsePipe(wptQuery(r).Get("pipe"))
		if strings.Contains(pathpkg.Base(p), ".sub.") || pipe.sub {
			b = wptSub(b, r)
		}
		w.Header().Set("Content-Type", ct)
		for _, h := range pipe.headers {
			w.Header().Set(h[0], h[1])
		}
		time.Sleep(pipe.delay)
		if pipe.status != 0 {
			w.WriteHeader(pipe.status)
		}
		w.Write(b)
	})
}

// wptPipe is what the pipe parameter of a URL asks the server of the
// test suite to do with a file: wait before it is sent, set headers and
// the status, or fill in its templates.
type wptPipe struct {
	delay   time.Duration
	headers [][2]string
	status  int
	sub     bool
}

// wptPipeRe matches a function of a pipe and its arguments.
var wptPipeRe = regexp.MustCompile(`(\w+)(?:\(([^)]*)\))?`)

// wptParsePipe reads the functions of a pipe: trickle with delays at
// the start only, header, status and sub.
func wptParsePipe(s string) wptPipe {
	var pp wptPipe
	for _, f := range strings.Split(s, "|") {
		m := wptPipeRe.FindStringSubmatch(strings.TrimSpace(f))
		if m == nil {
			continue
		}
		switch m[1] {
		case "trickle":
			for _, part := range strings.Split(m[2], ":") {
				if d, ok := strings.CutPrefix(part, "d"); ok {
					if sec, err := strconv.ParseFloat(d, 64); err == nil {
						pp.delay += time.Duration(sec * float64(time.Second))
					}
				}
			}
		case "header":
			if k, v, ok := strings.Cut(m[2], ","); ok {
				pp.headers = append(pp.headers, [2]string{k, v})
			}
		case "status":
			pp.status, _ = strconv.Atoi(m[2])
		case "sub":
			pp.sub = true
		}
	}
	return pp
}

// wptRoot is the checkout that the server serves, for the handlers of
// wptPy that read files.
var wptRoot string

// wptPy stands in for the .py handlers of the server of the test suite
// that the tests here use: small ones, written again in Go.
var wptPy = map[string]http.HandlerFunc{
	"/FileAPI/file/resources/echo-content-escaped.py": func(w http.ResponseWriter, r *http.Request) {
		// The body, with controls and bytes past ASCII escaped, but CR LF.
		body, _ := io.ReadAll(r.Body)
		var b strings.Builder
		for _, c := range body {
			switch {
			case c < 0x20 || c >= 0x7f:
				fmt.Fprintf(&b, "\\x%02x", c)
			case c == '\\':
				b.WriteString("\\\\")
			default:
				b.WriteByte(c)
			}
		}
		w.Header().Set("X-Request-Method", r.Method)
		w.Header().Set("X-Request-Content-Type", r.Header.Get("Content-Type"))
		w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
		io.WriteString(w, strings.ReplaceAll(b.String(), "\\x0d\\x0a", "\r\n"))
	},
	"/fetch/api/resources/echo-content.py": func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Request-Method", r.Method)
		w.Header().Set("X-Request-Content-Length", strconv.Itoa(len(body)))
		w.Header().Set("X-Request-Content-Type", r.Header.Get("Content-Type"))
		w.Header().Set("Content-Type", "text/plain")
		w.Write(body)
	},
	"/url/resources/percent-encoding.py": func(w http.ResponseWriter, r *http.Request) {
		// A link with the value as numeric character references in the
		// query and fragment, in a page in the encoding.
		v, _ := base64.StdEncoding.DecodeString(strings.ReplaceAll(r.URL.Query().Get("value"), " ", "+"))
		var refs strings.Builder
		for _, c := range string(v) {
			fmt.Fprintf(&refs, "&#x%X;", c)
		}
		w.Header().Set("Content-Type", "text/html;charset="+r.URL.Query().Get("encoding"))
		fmt.Fprintf(w, "<!doctype html>\n<a href=\"https://doesnotmatter.invalid/?%s#%s\">test</a>\n", refs.String(), refs.String())
	},
	"/encoding/resources/json-charset.py": func(w http.ResponseWriter, r *http.Request) {
		ct := r.URL.Query().Get("type")
		if ct == "" {
			ct = "application/json"
		}
		if r.URL.Query().Has("charset") {
			ct += ";charset=" + r.URL.Query().Get("charset")
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		io.WriteString(w, "{\"text\":\"\u2603\u00e9\"}")
	},
	"/encoding/resources/single-byte-raw.py": func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain;charset="+r.URL.Query().Get("label"))
		b := make([]byte, 255)
		for i := range b {
			b[i] = byte(i)
		}
		w.Write(b)
	},
	"/encoding/resources/text-html-meta-charset.py": func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<meta charset=\"%s\">hello encoding", r.URL.Query().Get("label"))
	},
	"/dom/nodes/encoding.py": func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<!doctype html><meta charset=\"%s\">", htmlEscape(r.URL.Query().Get("label")))
	},
	"/encoding/resources/text-plain-charset.py": func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain;charset="+r.URL.Query().Get("label"))
		io.WriteString(w, "hello encoding")
	},
}

// wptWrapper is the page that the server of the test suite makes of a
// .any.js or .window.js test, with the scripts of its META lines.
func wptWrapper(js string, meta map[string][]string) string {
	var b strings.Builder
	b.WriteString("<!doctype html>\n<meta charset=utf-8>\n")
	if t := meta["title"]; len(t) > 0 {
		fmt.Fprintf(&b, "<title>%s</title>\n", htmlEscape(t[0]))
	}
	if strings.HasSuffix(js, ".any.js") {
		b.WriteString("<script>self.GLOBAL = {isWindow: function () { return true; }, isWorker: function () { return false; }, isShadowRealm: function () { return false; }};</script>\n")
	}
	b.WriteString("<script src=\"/resources/testharness.js\"></script>\n<script src=\"/resources/testharnessreport.js\"></script>\n")
	for _, s := range meta["script"] {
		fmt.Fprintf(&b, "<script src=\"%s\"></script>\n", htmlEscape(s))
	}
	b.WriteString("<div id=log></div>\n")
	fmt.Fprintf(&b, "<script src=\"%s\"></script>\n", htmlEscape(js))
	return b.String()
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// wptSubRe matches the templates of .sub files.
var wptSubRe = regexp.MustCompile(`\{\{([^}]*)\}\}`)

// wptSub fills in the templates of a .sub file that name this server;
// the other host names of the test suite are not served here.
func wptSub(b []byte, r *http.Request) []byte {
	host, port, _ := net.SplitHostPort(r.Host)
	return wptSubRe.ReplaceAllFunc(b, func(m []byte) []byte {
		k := strings.TrimSpace(string(m[2 : len(m)-2]))
		switch k {
		case "host", "domains[]", "location[hostname]":
			return []byte(host)
		case "ports[http][0]", "location[port]":
			return []byte(port)
		case "location[host]":
			return []byte(r.Host)
		case "location[scheme]":
			return []byte("http")
		case "location[server]":
			return []byte("http://" + r.Host)
		case "location[path]", "location[pathname]":
			return []byte(r.URL.Path)
		case "location[query]":
			if r.URL.RawQuery == "" {
				return nil
			}
			return []byte("?" + r.URL.RawQuery)
		}
		if strings.HasPrefix(k, "GET[") && strings.HasSuffix(k, "]") {
			return []byte(r.URL.Query().Get(k[4 : len(k)-1]))
		}
		return m
	})
}

// wptType is the Content-Type of a file by its extension, as the server
// of the test suite sends it.
func wptType(p string) string {
	switch strings.ToLower(pathpkg.Ext(p)) {
	case ".html", ".htm":
		return "text/html"
	case ".xht", ".xhtml":
		return "application/xhtml+xml"
	case ".xml":
		return "application/xml"
	case ".svg":
		return "image/svg+xml"
	case ".js", ".mjs":
		return "text/javascript"
	case ".json":
		return "application/json"
	case ".css":
		return "text/css"
	case ".txt":
		return "text/plain"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	case ".ttf":
		return "font/ttf"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	}
	return "application/octet-stream"
}
