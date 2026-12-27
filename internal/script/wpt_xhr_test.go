package script

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/maussoft/web4win/internal/wpt"
)

// The .py handlers of xhr/resources that its tests use most, written
// again in Go, see wptPy.
func init() {
	const r = "/xhr/resources/"
	for k, f := range map[string]http.HandlerFunc{
		r + "content.py":                         xhrContent,
		r + "inspect-headers.py":                 xhrInspectHeaders,
		r + "status.py":                          xhrStatus,
		r + "redirect.py":                        xhrRedirect,
		r + "delay.py":                           xhrDelay,
		r + "trickle.py":                         xhrTrickle,
		r + "headers.py":                         xhrHeaders,
		r + "redirect-cors.py":                   xhrRedirectCORS,
		r + "reset-token.py":                     xhrResetToken,
		r + "access-control-preflight-denied.py": xhrPreflightDenied,
		r + "corsenabled.py":                     xhrCORSEnabled,
		r + "infinite-redirects.py":              xhrInfiniteRedirects,
		r + "requri.py":                          xhrRequestURI,
		r + "accept.py":                          xhrAccept,
		r + "echo-content-type.py":               xhrEchoContentType,
		r + "echo-content-cors.py":               xhrEchoContentCORS,
		r + "header-user-agent.py":               xhrHeaderUserAgent,
		r + "no-custom-header-on-preflight.py":   xhrNoCustomHeaderOnPreflight,
		r + "access-control-allow-lists.py":      xhrAllowLists,
		r + "access-control-basic-allow.py": func(w http.ResponseWriter, q *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			setOrigin(w, q)
			io.WriteString(w, "PASS: Cross-domain access allowed.")
		},
		r + "access-control-basic-allow-star.py": func(w http.ResponseWriter, q *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Access-Control-Allow-Origin", "*")
			io.WriteString(w, "PASS: Cross-domain access allowed.")
		},
		r + "access-control-basic-allow-no-credentials.py": func(w http.ResponseWriter, q *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			setOrigin(w, q)
			io.WriteString(w, "PASS: Cross-domain access allowed.")
		},
		r + "access-control-basic-denied.py": func(w http.ResponseWriter, q *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, "FAIL: Cross-domain access allowed.")
		},
		r + "access-control-basic-put-allow.py": func(w http.ResponseWriter, q *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			switch q.Method {
			case "OPTIONS":
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Methods", "PUT")
				setOrigin(w, q)
			case "PUT":
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				setOrigin(w, q)
				b, _ := io.ReadAll(q.Body)
				io.WriteString(w, "PASS: Cross-domain access allowed.\n"+string(b))
			default:
				io.WriteString(w, "Wrong method: "+q.Method)
			}
		},
		r + "access-control-basic-options-not-supported.py": func(w http.ResponseWriter, q *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			switch {
			case q.Method == "OPTIONS":
				w.WriteHeader(400)
			case q.Header.Get("Origin") != "":
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				setOrigin(w, q)
			default:
				w.WriteHeader(500)
			}
		},
		r + "access-control-preflight-request-invalid-status.py": func(w http.ResponseWriter, q *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			setOrigin(w, q)
			if q.Method == "OPTIONS" {
				w.Header().Set("Access-Control-Max-Age", "1")
				w.Header().Set("Access-Control-Allow-Headers", "x-pass")
				if code, err := strconv.Atoi(q.URL.Query().Get("code")); err == nil && code != 0 {
					w.WriteHeader(code)
				}
			}
		},
		r + "access-control-origin-header.py": func(w http.ResponseWriter, q *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Cache-Control", "no-cache, no-store")
			w.Header().Set("Access-Control-Allow-External", "true")
			w.Header().Set("Access-Control-Allow-Origin", "*")
			io.WriteString(w, "PASS: Cross-domain access allowed.\nHTTP_ORIGIN: "+q.Header.Get("Origin"))
		},
		r + "access-control-allow-with-body.py": func(w http.ResponseWriter, q *http.Request) {
			for k, v := range map[string]string{"Cache-Control": "no-store", "Access-Control-Allow-Headers": "X-Requested-With", "Access-Control-Max-Age": "0",
				"Access-Control-Allow-Origin": "*", "Access-Control-Allow-Methods": "*", "Vary": "Accept-Encoding", "Content-Type": "text/plain"} {
				w.Header().Set(k, v)
			}
			io.WriteString(w, "PASS")
		},
	} {
		wptPy[k] = f
	}
}

// setOrigin allows the origin of the request, as the handlers do with
// request.headers.get("origin").
func setOrigin(w http.ResponseWriter, r *http.Request) {
	if o := r.Header.Get("Origin"); o != "" {
		w.Header().Set("Access-Control-Allow-Origin", o)
	}
}

// requestHeaders sets the X-Request-* headers that content.py and
// corsenabled.py send.
func requestHeaders(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Request-Method", r.Method)
	q := r.URL.RawQuery
	if q == "" {
		q = "NO"
	}
	w.Header().Set("X-Request-Query", q)
	cl := "NO"
	if r.ContentLength >= 0 && (r.ContentLength > 0 || r.Header.Get("Content-Length") != "" || r.Method == "POST" || r.Method == "PUT") && r.ContentLength != 0 || r.ContentLength == 0 && r.Body != http.NoBody {
		cl = strconv.FormatInt(r.ContentLength, 10)
	}
	if v := r.Header.Get("Content-Length"); v != "" {
		cl = v
	}
	w.Header().Set("X-Request-Content-Length", cl)
	ct := "NO"
	if v, ok := r.Header["Content-Type"]; ok {
		ct = strings.Join(v, ", ")
	}
	w.Header().Set("X-Request-Content-Type", ct)
}

func xhrContent(w http.ResponseWriter, r *http.Request) {
	ct := "text/plain"
	if l := r.URL.Query().Get("response_charset_label"); r.URL.Query().Has("response_charset_label") {
		ct += ";charset=" + l
	}
	w.Header().Set("Content-Type", ct)
	requestHeaders(w, r)
	// The body is read before the answer is written, which ends reading it.
	b, _ := io.ReadAll(r.Body)
	if r.URL.Query().Has("content") {
		io.WriteString(w, r.URL.Query().Get("content"))
		return
	}
	w.Write(b)
}

func xhrStatus(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	code := 200
	if v := q.Get("code"); v != "" {
		code, _ = strconv.Atoi(v)
	}
	text := "OMG"
	if q.Has("text") {
		text = q.Get("text")
	}
	w.Header().Set("Content-Type", q.Get("type"))
	w.Header().Set("X-Request-Method", r.Method)
	w.Header().Set("Content-Length", strconv.Itoa(len(q.Get("content"))))
	io.WriteString(writeStatus(w, code, text), q.Get("content"))
}

// writeStatus writes the status line with a reason phrase of its own,
// which net/http does not: the connection is taken over and the response
// written as it is, with what is in the header so far, and closed after
// the body, which the caller then writes.
func writeStatus(w http.ResponseWriter, code int, text string) io.Writer {
	hj, ok := w.(http.Hijacker)
	if !ok || text == http.StatusText(code) {
		w.WriteHeader(code)
		return w
	}
	conn, buf, err := hj.Hijack()
	if err != nil {
		w.WriteHeader(code)
		return w
	}
	fmt.Fprintf(buf, "HTTP/1.1 %d %s\r\n", code, text)
	w.Header().Set("Connection", "close")
	w.Header().Write(buf)
	buf.WriteString("\r\n")
	return closingWriter{buf, conn}
}

// closingWriter writes the body of a response written by writeStatus,
// which ends with the connection.
type closingWriter struct {
	buf interface {
		Flush() error
		Write([]byte) (int, error)
	}
	conn io.Closer
}

func (c closingWriter) Write(b []byte) (int, error) {
	n, err := c.buf.Write(b)
	c.buf.Flush()
	c.conn.Close()
	return n, err
}

func xhrRedirect(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	code := 302
	if v := q.Get("code"); v != "" {
		code, _ = strconv.Atoi(v)
	}
	loc := r.URL.Path + "?followed"
	if q.Has("location") {
		loc = q.Get("location")
		if strings.HasPrefix(loc, "redirect.py") {
			loc += "&code=" + strconv.Itoa(code)
		}
	}
	if d := q.Get("delay"); d != "" {
		ms, _ := strconv.ParseFloat(d, 64)
		time.Sleep(time.Duration(ms) * time.Millisecond)
	}
	if q.Has("followed") {
		w.Header().Set("Content:Type", "text/plain")
		io.WriteString(w, "MAGIC HAPPENED")
		return
	}
	if loc != "" {
		w.Header().Set("Location", loc)
	}
	w.Header().Set("Content-Length", "4")
	io.WriteString(writeStatus(w, code, "WEBSRT MARKETING"), "TEST")
}

func xhrDelay(w http.ResponseWriter, r *http.Request) {
	ms := 500.0
	if v := r.URL.Query().Get("ms"); v != "" {
		ms, _ = strconv.ParseFloat(v, 64)
	}
	time.Sleep(time.Duration(ms * float64(time.Millisecond)))
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "YO")
	w.Header().Set("Content-Type", "text/plain")
	io.WriteString(w, "TEST_DELAY")
}

func xhrTrickle(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	const chunk = "TEST_TRICKLE\n"
	ms := 500.0
	if v := q.Get("ms"); v != "" {
		ms, _ = strconv.ParseFloat(v, 64)
	}
	delay := time.Duration(ms * float64(time.Millisecond))
	count := 50
	if v := q.Get("count"); v != "" {
		count, _ = strconv.Atoi(v)
	}
	if q.Has("specifylength") {
		w.Header().Set("Content-Length", strconv.Itoa(count*len(chunk)))
	}
	time.Sleep(delay)
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(200)
	f, _ := w.(http.Flusher)
	if f != nil {
		f.Flush()
	}
	time.Sleep(delay)
	for range count {
		io.WriteString(w, chunk)
		if f != nil {
			f.Flush()
		}
		time.Sleep(delay)
	}
}

func xhrHeaders(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/plain")
	h.Set("X-Custom-Header", "test")
	h.Set("Set-Cookie", "test")
	h.Set("Set-Cookie2", "test")
	h["X-Custom-Header-Empty"] = []string{""}
	h.Set("X-Custom-Header-Comma", "1")
	h.Add("X-Custom-Header-Comma", "2")
	h.Set("X-Custom-Header-Bytes", "\u2026")
	io.WriteString(w, "TEST")
}

func xhrRedirectCORS(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	loc := q.Get("location")
	code := 200
	switch r.Method {
	case "OPTIONS":
		if q.Has("redirect_preflight") {
			code = 302
			w.Header().Set("Location", loc)
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET")
		w.Header().Set("Access-Control-Max-Age", "1")
	case "GET":
		code = 302
		w.Header().Set("Location", loc)
	}
	if q.Has("allow_origin") {
		setOrigin(w, r)
	}
	if q.Has("allow_header") {
		w.Header().Set("Access-Control-Allow-Headers", q.Get("allow_header"))
	}
	w.WriteHeader(code)
}

func xhrResetToken(w http.ResponseWriter, r *http.Request) {
	setOrigin(w, r)
	wpt.StashPut(r.URL.Query().Get("token"), "")
	io.WriteString(w, "PASS")
}

func xhrPreflightDenied(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	token := q.Get("token")
	fail := func(m string) {
		w.WriteHeader(400)
		io.WriteString(w, "FAIL: "+m)
	}
	w.Header().Set("Cache-Control", "no-store")
	setOrigin(w, r)
	w.Header().Set("Access-Control-Max-Age", "1")
	state, _ := wpt.StashTake(token)
	if state == "" {
		state = "Uninitialized"
	}
	cmd := q.Get("command")
	switch {
	case cmd == "reset":
		if r.Method == "GET" {
			wpt.StashPut(token, "")
			io.WriteString(w, "Server state reset")
		} else {
			fail("Invalid Method.")
		}
	case state == "Uninitialized":
		if r.Method == "OPTIONS" {
			wpt.StashPut(token, "Denied")
			io.WriteString(w, "This request should not be displayed.")
		} else {
			fail(state)
		}
	case state == "Denied":
		if r.Method == "GET" && cmd == "complete" {
			wpt.StashPut(token, "")
			io.WriteString(w, "Request successfully blocked.")
		} else {
			wpt.StashPut(token, "Deny Ignored")
			fail("The request was not denied.")
		}
	case state == "Deny Ignored":
		wpt.StashPut(token, "")
		fail(state)
	default:
		wpt.StashPut(token, "")
		fail("Unknown Error.")
	}
}

func xhrCORSEnabled(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Credentials", "true")
	h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, FOO")
	h.Set("Access-Control-Allow-Headers", "x-test, x-foo")
	h.Set("Access-Control-Expose-Headers", "x-request-method, x-request-content-type, x-request-query, x-request-content-length, x-request-data")
	if d := r.URL.Query().Get("delay"); d != "" {
		s, _ := strconv.Atoi(d)
		time.Sleep(time.Duration(s) * time.Second)
	}
	if r.URL.Query().Has("safelist_content_type") {
		h.Add("Access-Control-Allow-Headers", "content-type")
	}
	requestHeaders(w, r)
	b, _ := io.ReadAll(r.Body)
	h.Set("X-Request-Data", string(b))
	io.WriteString(w, "Test")
}

func xhrInfiniteRedirects(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	loc := "http://" + r.Host + r.URL.Path
	page, typ, mix := "alternate", 302, 0
	if q.Get("page") == "alternate" {
		page = "default"
	}
	if q.Get("type") == "301" {
		typ = 301
	}
	if q.Get("mix") == "1" {
		mix = 1
		if typ == 301 {
			typ = 302
		} else {
			typ = 301
		}
	}
	next := fmt.Sprintf("%s?page=%s&type=%d&mix=%d", loc, page, typ, mix)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Location", next)
	w.WriteHeader(301)
	io.WriteString(w, "Hello guest. You have been redirected to "+next)
}

func xhrRequestURI(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("full") {
		u := url.URL{Scheme: "http", Host: r.Host, Path: r.URL.Path, RawQuery: r.URL.RawQuery}
		io.WriteString(w, u.String())
		return
	}
	io.WriteString(w, r.URL.RequestURI())
}

func xhrAccept(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	v := r.Header.Get("Accept")
	if _, ok := r.Header["Accept"]; !ok {
		v = "NO"
	}
	io.WriteString(w, v)
}

func xhrEchoContentType(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	io.WriteString(w, r.Header.Get("Content-Type"))
}

func xhrEchoContentCORS(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Request-Method", r.Method)
	cl, ct := "NO", "NO"
	if v := r.Header.Get("Content-Length"); v != "" {
		cl = v
	} else if r.ContentLength > 0 {
		cl = strconv.FormatInt(r.ContentLength, 10)
	}
	if v := r.Header.Get("Content-Type"); v != "" {
		ct = v
	}
	h.Set("X-Request-Content-Length", cl)
	h.Set("X-Request-Content-Type", ct)
	h.Set("Access-Control-Allow-Credentials", "true")
	h.Set("Content-Type", "text/plain")
	q := r.URL.Query()
	pick := func(header string) (string, bool) {
		if q.Has("origin") {
			return q.Get("origin"), true
		}
		_, ok := r.Header[http.CanonicalHeaderKey(header)]
		return r.Header.Get(header), ok
	}
	if v, ok := pick("Origin"); ok {
		h.Set("Access-Control-Allow-Origin", v)
	}
	if v, ok := pick("Access-Control-Request-Headers"); ok {
		h.Set("Access-Control-Allow-Headers", v)
	}
	if v, ok := pick("Access-Control-Request-Method"); ok {
		h.Set("Access-Control-Allow-Methods", "OPTIONS, "+v)
	}
	b, _ := io.ReadAll(r.Body)
	w.Write(b)
}

func xhrHeaderUserAgent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Max-Age", "0")
	w.Header().Set("Access-Control-Allow-Headers", "x-test")
	ua := r.Header.Get("User-Agent")
	switch {
	case r.Method == "OPTIONS" && ua == "":
		w.WriteHeader(400)
		io.WriteString(w, "FAIL: User-Agent header missing in preflight request.")
	case r.Method == "OPTIONS":
	case ua != "":
		io.WriteString(w, "PASS")
	default:
		w.WriteHeader(400)
		io.WriteString(w, "FAIL: User-Agent header missing in request")
	}
}

func xhrNoCustomHeaderOnPreflight(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "x-test")
	w.Header().Set("Access-Control-Max-Age", "0")
	token := r.URL.Query().Get("token")
	x := r.Header.Get("X-Test")
	switch {
	case r.Method == "OPTIONS" && x != "":
		w.WriteHeader(400)
		io.WriteString(w, "FAIL: Invalid header in preflight request.")
	case r.Method == "OPTIONS":
		wpt.StashPut(token, "PASS")
	case x != "":
		v, _ := wpt.StashTake(token)
		if v == "" {
			v = "Uninitialized"
		}
		io.WriteString(w, v)
	default:
		w.WriteHeader(400)
		io.WriteString(w, "FAIL: X-Test header missing in request")
	}
}

func xhrAllowLists(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Has("origin") {
		w.Header().Set("Access-Control-Allow-Origin", q.Get("origin"))
	}
	if q.Has("headers") {
		w.Header().Set("Access-Control-Allow-Headers", q.Get("headers"))
	}
	if q.Has("methods") {
		w.Header().Set("Access-Control-Allow-Methods", q.Get("methods"))
	}
	m := map[string]string{}
	keys := make([]string, 0, len(r.Header))
	for k := range r.Header {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		m[strings.ToLower(k)] = r.Header.Values(k)[0]
	}
	m["host"] = r.Host
	b, _ := json.Marshal(m)
	w.Write(b)
}

// xhrInspectHeaders lists the request headers named filter_name, or the
// names of those with the value filter_value, as xhr's inspect-headers.py
// does.
func xhrInspectHeaders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Has("cors") {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Credentials", "true")
		h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, FOO")
		h.Set("Access-Control-Allow-Headers", "x-test, x-foo")
		h.Set("Access-Control-Expose-Headers", "x-request-method, x-request-content-type, x-request-query, x-request-content-length")
	}
	w.Header().Set("Content-Type", "text/plain")
	value, name := q.Get("filter_value"), strings.ToLower(q.Get("filter_name"))
	keys := make([]string, 0, len(r.Header))
	for k := range r.Header {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out strings.Builder
	for _, k := range keys {
		for _, v := range r.Header[k] {
			switch {
			case value != "":
				if v == value {
					out.WriteString(k + ",")
				}
			case strings.ToLower(k) == name:
				out.WriteString(k + ": " + v + "\n")
			}
		}
	}
	io.WriteString(w, out.String())
}
