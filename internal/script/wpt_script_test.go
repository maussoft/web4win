package script

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestWPTScriptElement runs the testharness.js tests of
// html/semantics/scripting-1/the-script-element, see runWPT.
func TestWPTScriptElement(t *testing.T) {
	runWPT(t, wptScriptDir, "testdata/wpt-script-element-fail.txt")
}

const wptScriptDir = "html/semantics/scripting-1/the-script-element"

// wptStash is the stash of the server of the test suite, which its .py
// handlers keep state in between requests.
var wptStash = struct {
	sync.Mutex
	m map[string]any
}{m: map[string]any{}}

// wptTestName matches the names of tests that load-error-events.py takes.
var wptTestName = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)

// wptQuery parses the query of a request as the server of the test suite
// does, with semicolons kept in the values.
func wptQuery(r *http.Request) url.Values {
	v := url.Values{}
	for part := range strings.SplitSeq(r.URL.RawQuery, "&") {
		if part == "" {
			continue
		}
		k, val, _ := strings.Cut(part, "=")
		k, _ = url.QueryUnescape(k)
		val, _ = url.QueryUnescape(val)
		v.Add(k, val)
	}
	return v
}

func init() {
	// These tests move script elements between frames while the
	// documents of the frames come in over seconds, which needs frames
	// whose documents are parsed as their responses stream in.
	wptSkipDirs[wptScriptDir+"/moving-between-documents"] = true
	d := "/" + wptScriptDir + "/"
	js := func(w http.ResponseWriter, status int, body string) {
		w.Header().Set("Content-Type", "text/javascript")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
	wptPy[d+"log.py"] = func(w http.ResponseWriter, r *http.Request) {
		id, err1 := strconv.Atoi(wptQuery(r).Get("id"))
		sec, err2 := strconv.Atoi(wptQuery(r).Get("sec"))
		if err1 != nil || err2 != nil {
			http.Error(w, "Invalid parameter", 400)
			return
		}
		time.Sleep(time.Duration(sec) * time.Second)
		js(w, 200, fmt.Sprintf("log('%d')", id))
	}
	wptPy[d+"cacheable-script-throw.py"] = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-control", "public, max-age=100")
		js(w, 200, "throw('fox');")
	}
	wptPy[d+"script-not-found-not-executed.py"] = func(w http.ResponseWriter, r *http.Request) {
		js(w, 404, `test1_token = "script executed";`)
	}
	wptPy[d+"script-not-found-not-executed-2.py"] = func(w http.ResponseWriter, r *http.Request) {
		js(w, 200, `test2_token = "script executed";`)
	}
	wptPy[d+"serve-with-content-type.py"] = func(w http.ResponseWriter, r *http.Request) {
		fn, ct := wptQuery(r).Get("fn"), wptQuery(r).Get("ct")
		b, err := os.ReadFile(filepath.Join(wptRoot, filepath.FromSlash(pathpkg.Clean(d+fn))))
		if err != nil || ct == "" {
			http.Error(w, "Not enough parameters or file not found", 400)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Write(b)
	}
	wptPy[d+"module/resources/delayed-modulescript.py"] = func(w http.ResponseWriter, r *http.Request) {
		ms, err := strconv.ParseFloat(wptQuery(r).Get("ms"), 64)
		if err != nil {
			ms = 500
		}
		time.Sleep(time.Duration(ms * float64(time.Millisecond)))
		js(w, 200, "export let delayedLoaded = true;")
	}
	redirect := func(w http.ResponseWriter, r *http.Request) {
		q := wptQuery(r)
		status := 302
		if s, err := strconv.Atoi(q.Get("status")); err == nil {
			status = s
		}
		w.Header().Set("Location", q.Get("location"))
		w.WriteHeader(status)
	}
	wptPy[d+"module/dynamic-import/beta/redirect.py"] = redirect
	wptPy["/common/redirect.py"] = redirect
	// An empty response, after a delay.
	wptPy["/common/slow.py"] = func(w http.ResponseWriter, r *http.Request) {
		ms, err := strconv.ParseFloat(wptQuery(r).Get("delay"), 64)
		if err != nil {
			ms = 2000
		}
		time.Sleep(time.Duration(ms * float64(time.Millisecond)))
	}
	// A module that fails the first time, or always, counting requests.
	wptPy[d+"module-fetch-tester.py"] = func(w http.ResponseWriter, r *http.Request) {
		q := wptQuery(r)
		key := "fetch-tester:" + q.Get("key")
		wptStash.Lock()
		n, _ := wptStash.m[key].(int)
		if q.Get("action") == "stat" {
			wptStash.Unlock()
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, n)
			return
		}
		n++
		wptStash.m[key] = n
		wptStash.Unlock()
		mode := q.Get("mode")
		if mode == "" {
			mode = "fail-first"
		}
		if mode == "always-fail" || mode == "fail-first" && n == 1 {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(404)
			io.WriteString(w, "not found")
			return
		}
		w.Header().Set("Content-Type", "application/javascript")
		io.WriteString(w, "export default 'hello';")
	}
	// Text, then JavaScript, or the other way around, by request.
	for name, textFirst := range map[string]bool{"serve-text-then-js.py": true, "serve-js-then-text.py": false} {
		wptPy[d+"text-module/"+name] = func(w http.ResponseWriter, r *http.Request) {
			key := name + ":" + wptQuery(r).Get("key")
			wptStash.Lock()
			n, _ := wptStash.m[key].(int)
			wptStash.m[key] = n + 1
			wptStash.Unlock()
			if (n == 0) == textFirst {
				w.Header().Set("Content-Type", "text/plain")
				io.WriteString(w, "hello")
				return
			}
			w.Header().Set("Content-Type", "application/javascript")
			io.WriteString(w, "export default 'world';")
		}
	}
	// The referrer and the Accept header of a request, in a resource of
	// each type of module.
	for _, c := range []struct{ dir, ct, before, after string }{
		{"module/resources/", "text/javascript", "export const referrer = '", "';"},
		{"css-module/resources/", "text/css", `.referrer { content: "`, `" }`},
		{"json-module/", "application/json", `{"referrer": "`, `"}`},
		{"text-module/", "text/plain", "", ""},
	} {
		wptPy[d+c.dir+"referrer-checker.py"] = func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", c.ct)
			w.Header().Set("Access-Control-Allow-Origin", "*")
			io.WriteString(w, c.before+r.Header.Get("Referer")+c.after)
		}
	}
	for _, c := range []struct{ dir, ct, before, after string }{
		{"json-module/", "application/json", `{"accept": "`, `"}`},
		{"text-module/", "text/plain", "", ""},
	} {
		wptPy[d+c.dir+"http-accept-header-checker.py"] = func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", c.ct)
			w.Header().Set("Access-Control-Allow-Origin", "*")
			io.WriteString(w, c.before+r.Header.Get("Accept")+c.after)
		}
	}
	// A script that runs or one that fails, by the name of its test.
	wptPy[d+"resources/load-error-events.py"] = func(w http.ResponseWriter, r *http.Request) {
		test := wptQuery(r).Get("test")
		if !wptTestName.MatchString(test) {
			http.Error(w, "bad test", 400)
			return
		}
		if strings.Contains(test, "_load") {
			js(w, 200, `"use strict"; `+test+`.executed = true;`)
			return
		}
		js(w, 404, `"use strict"; `+test+`.test.step(function() { assert_unreached("404 script should not be executed"); });`)
	}
	for _, c := range []struct{ dir, found, missing string }{
		{"text-module/", `"./file.txt" with { type: "text" }`, `"./not_found.txt" with { type: "text" }`},
		{"json-module/", `"./module.json" with { type: "json"}`, `"./not_found.json" with { type: "json"}`},
		{"css-module/resources/", `"./basic.css" with { type: "css"}`, `"./not_found.css" with { type: "css"}`},
	} {
		wptPy[d+c.dir+"load-error-events.py"] = func(w http.ResponseWriter, r *http.Request) {
			test := wptQuery(r).Get("test")
			if !wptTestName.MatchString(test) {
				http.Error(w, "bad test", 400)
				return
			}
			if strings.Contains(test, "_load") {
				js(w, 200, "import "+c.found+"; "+test+".executed = true;")
				return
			}
			js(w, 200, "import "+c.missing+"; "+test+`.test.step(function() { assert_unreached("404 script should not be executed"); });`)
		}
	}
	wptPy[d+"css-module/resources/record-fetch.py"] = func(w http.ResponseWriter, r *http.Request) {
		key, action := wptQuery(r).Get("key"), wptQuery(r).Get("action")
		wptStash.Lock()
		defer wptStash.Unlock()
		n, _ := wptStash.m["record-fetch:"+key].(int)
		switch action {
		case "incCount":
			wptStash.m["record-fetch:"+key] = n + 1
			w.Header().Set("Content-Type", "text/css")
			io.WriteString(w, "#test { background-color: #FF0000; }")
		case "getCount":
			w.Header().Set("Content-Type", "text/json")
			fmt.Fprintf(w, `{"count": %d }`, n)
		default:
			http.Error(w, "Invalid action", 400)
		}
	}
	// A response that the test sets up first, and how often it was asked
	// for.
	wptPy[d+"serve-custom-response.py"] = func(w http.ResponseWriter, r *http.Request) {
		type custom struct {
			networkError bool
			runs, status int
			ct           string
		}
		q := wptQuery(r)
		key := "custom:" + q.Get("key")
		wptStash.Lock()
		defer wptStash.Unlock()
		c, _ := wptStash.m[key].(*custom)
		if c == nil {
			c = &custom{status: 200, ct: "application/javascript"}
			wptStash.m[key] = c
		}
		switch q.Get("action") {
		case "stat":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, c.runs)
			return
		case "reset-stat":
			c.runs = 0
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, "OK")
			return
		case "set":
			if s, err := strconv.Atoi(q.Get("code")); err == nil {
				c.status = s
			}
			if q.Has("content-type") {
				c.ct = q.Get("content-type")
			}
			if q.Has("network-error") {
				c.networkError = strings.EqualFold(q.Get("network-error"), "true")
			}
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, "OK")
			return
		}
		c.runs++
		if c.networkError {
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("Content-Type", c.ct)
		w.WriteHeader(c.status)
		switch c.ct {
		case "application/javascript":
			io.WriteString(w, "export default 'hello';")
		case "application/json":
			io.WriteString(w, `{"hello": "world"}`)
		case "text/css":
			io.WriteString(w, "#test { background-color: rgb(0, 255, 0); }")
		default:
			io.WriteString(w, "42")
		}
	}
}
