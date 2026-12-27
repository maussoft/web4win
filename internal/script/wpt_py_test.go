package script

import (
	"encoding/hex"
	"net/http"
	"strings"
)

// The .py handlers of fetch and xhr that their tests use, written again
// in Go, see wptPy.
func init() {
	for k, f := range map[string]http.HandlerFunc{
		"/fetch/api/resources/inspect-headers.py": inspectHeaders,
		"/dom/nodes/Document-contentType/support/contenttype_setter.py": func(w http.ResponseWriter, r *http.Request) {
			// No Content-Type unless the query sets one, as wptserve has it.
			q := r.URL.Query()
			if q.Get("type") != "" && q.Get("subtype") != "" && q.Get("removeContentType") == "" {
				w.Header().Set("Content-Type", q.Get("type")+"/"+q.Get("subtype"))
			} else {
				w.Header()["Content-Type"] = nil
			}
			content := "<head>"
			if m := q.Get("mime"); m != "" {
				content += `<meta http-equiv="Content-Type" content="` + m + `; charset=utf-8"/>`
			}
			w.Write([]byte(content + "</head>"))
		},
		"/fetch/api/resources/echo-header-bytes.py": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			var lines []string
			for _, h := range strings.Split(r.URL.Query().Get("headers"), "|") {
				lines = append(lines, h+": "+hex.EncodeToString([]byte(wptHeader(r, h))))
			}
			w.Write([]byte(strings.Join(lines, "\n")))
		},
	} {
		wptPy[k] = f
	}
}

// wptHeader returns the value of a request header as wptserve gives it:
// the values of a repeated header joined.
func wptHeader(r *http.Request, name string) string {
	return strings.Join(r.Header.Values(name), ", ")
}

// inspectHeaders answers with the request headers named in the headers
// parameter as x-request-<name> headers, and with CORS headers for the
// cors parameter.
func inspectHeaders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var checked []string
	if q.Has("headers") {
		checked = strings.Split(q.Get("headers"), "|")
		for _, h := range checked {
			if _, ok := r.Header[http.CanonicalHeaderKey(h)]; ok {
				w.Header().Add("x-request-"+h, wptHeader(r, h))
			}
		}
	}
	if q.Has("cors") {
		if o := r.Header.Get("Origin"); o != "" {
			w.Header().Add("Access-Control-Allow-Origin", o)
		} else {
			w.Header().Add("Access-Control-Allow-Origin", "*")
		}
		w.Header().Add("Access-Control-Allow-Credentials", "true")
		w.Header().Add("Access-Control-Allow-Methods", "GET, POST, HEAD")
		var exposed []string
		for _, h := range checked {
			exposed = append(exposed, "x-request-"+h)
		}
		w.Header().Add("Access-Control-Expose-Headers", strings.Join(exposed, ", "))
		if q.Has("allow_headers") {
			w.Header().Add("Access-Control-Allow-Headers", q.Get("allow_headers"))
		} else {
			var names []string
			for k := range r.Header {
				names = append(names, strings.ToLower(k))
			}
			w.Header().Add("Access-Control-Allow-Headers", strings.Join(names, ", "))
		}
	}
	w.Header().Set("Content-Type", "text/plain")
}
