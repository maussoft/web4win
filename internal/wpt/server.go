package wpt

import (
	"crypto/rand"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maussoft/web4win/internal/fetch"
)

// The host names of the test suite, as in its config.json: tests use the
// host, its subdomains and an alternate host of another site, through
// the {{host}}, {{domains[...]}} and {{hosts[...][...]}} templates.
const (
	Host    = "web-platform.test"
	AltHost = "not-web-platform.test"
)

// Subdomains are the subdomains of both hosts that resolve; nonexistent
// is one that does not.
var Subdomains = []string{"www", "www1", "www2", "xn--n8j6ds53lwwkrqhv28a", "xn--lve-6lad"}

// The ports that the templates give for schemes that are not served
// here: connections to them fail.
var otherPorts = map[string][]string{
	"https": {"8443", "8444"}, "https-public": {"8445"}, "ws": {"8888"}, "wss": {"8889"},
	"h2": {"9000"}, "webtransport-h3": {"11000"},
}

// Server serves a checkout of the Web Platform Tests as the server of
// the test suite (wptserve) does, for what the tests here need: plain
// http on two ports, so that {{ports[http][0]}} and {{ports[http][1]}}
// are two origins, for all the host names of the suite (see Client), with
// the headers of .headers files, the templates of .sub files and the
// sub, header, status and slice pipes. The .py handlers of the suite are
// not run: those that tests need are written in Go, in Handlers.
type Server struct {
	Root  string
	Ports []string // of http
	// Handlers serve paths instead of files: the .py handlers that the
	// tests use, written in Go.
	Handlers map[string]http.HandlerFunc
	// Hook, when set, is asked first and tells whether it served the
	// request.
	Hook func(w http.ResponseWriter, r *http.Request) bool

	servers []*http.Server
}

// NewServer starts a server for the checkout at root on two free ports
// of the loopback address.
func NewServer(root string) (*Server, error) {
	s := &Server{Root: root, Handlers: map[string]http.HandlerFunc{}}
	for range 2 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			s.Close()
			return nil, err
		}
		_, port, _ := net.SplitHostPort(l.Addr().String())
		s.Ports = append(s.Ports, port)
		hs := &http.Server{Handler: s}
		s.servers = append(s.servers, hs)
		go hs.Serve(l)
	}
	return s, nil
}

// Close stops the server.
func (s *Server) Close() {
	for _, hs := range s.servers {
		hs.Close()
	}
}

// URL returns the URL of a path of the checkout on the main origin,
// http://web-platform.test:port.
func (s *Server) URL(path string) string {
	return "http://" + Host + ":" + s.Ports[0] + "/" + strings.TrimPrefix(path, "/")
}

// Hosts returns all the host names of the suite that resolve, mapped to
// the loopback address.
func Hosts() map[string]string {
	m := map[string]string{}
	for _, h := range []string{Host, AltHost} {
		m[h] = "127.0.0.1"
		for _, sub := range Subdomains {
			m[sub+"."+h] = "127.0.0.1"
		}
	}
	return m
}

// Client returns a client that resolves the host names of the suite to
// the server.
func (s *Server) Client() *fetch.Client {
	c := fetch.New()
	c.MapHosts(Hosts())
	return c
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.Hook != nil && s.Hook(w, r) {
		return
	}
	p := pathpkg.Clean("/" + r.URL.Path)
	if f := s.Handlers[p]; f != nil {
		f(w, r)
		return
	}
	file := filepath.Join(s.Root, filepath.FromSlash(p))
	b, err := os.ReadFile(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(p, ".py") {
		http.Error(w, "the .py handlers of the test suite are not run here", http.StatusNotImplemented)
		return
	}
	ct := ""
	header := func(name string) {
		h, err := os.ReadFile(name)
		if err != nil {
			return
		}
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
	header(filepath.Join(filepath.Dir(file), "__dir__.headers"))
	header(file + ".headers")
	if ct == "" {
		ct = Type(p)
	}
	w.Header().Set("Content-Type", ct)
	status := http.StatusOK
	pipes := ParsePipes(Query(r).Get("pipe"))
	var trickle []string
	if strings.Contains(pathpkg.Base(p), ".sub.") {
		pipes = append([]Pipe{{Name: "sub"}}, pipes...)
	}
	for _, pp := range pipes {
		switch pp.Name {
		case "sub":
			b = s.Sub(b, r)
		case "status":
			if len(pp.Args) > 0 {
				if n, err := strconv.Atoi(pp.Args[0]); err == nil {
					status = n
				}
			}
		case "header":
			if len(pp.Args) >= 2 {
				if len(pp.Args) >= 3 && strings.EqualFold(pp.Args[2], "true") {
					w.Header().Add(pp.Args[0], pp.Args[1])
				} else {
					w.Header().Set(pp.Args[0], pp.Args[1])
				}
			}
		case "slice":
			start, end := 0, len(b)
			if len(pp.Args) > 0 && pp.Args[0] != "" && pp.Args[0] != "null" {
				start, _ = strconv.Atoi(pp.Args[0])
			}
			if len(pp.Args) > 1 && pp.Args[1] != "" && pp.Args[1] != "null" {
				end, _ = strconv.Atoi(pp.Args[1])
			}
			start, end = max(0, min(start, len(b))), max(0, min(end, len(b)))
			if start > end {
				start = end
			}
			b = b[start:end]
		case "trickle":
			if len(pp.Args) > 0 {
				trickle = strings.Split(pp.Args[0], ":")
			}
		}
	}
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	// trickle sends the body in parts: dN waits N seconds, a number sends
	// that many bytes.
	f, _ := w.(http.Flusher)
	for _, tok := range trickle {
		if d, ok := strings.CutPrefix(tok, "d"); ok {
			if sec, err := strconv.ParseFloat(d, 64); err == nil {
				if f != nil {
					f.Flush()
				}
				time.Sleep(time.Duration(sec * float64(time.Second)))
			}
		} else if n, err := strconv.Atoi(tok); err == nil {
			n = min(max(n, 0), len(b))
			w.Write(b[:n])
			b = b[n:]
		}
	}
	w.Write(b)
}

// Query parses the query of a request as the server of the test suite
// does: unlike url.ParseQuery, it keeps the semicolons in the values.
func Query(r *http.Request) url.Values {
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

// Pipe is a function of the pipe parameter of a query.
type Pipe struct {
	Name string
	Args []string
}

// ParsePipes parses the value of the pipe parameter: functions with
// arguments in parentheses, separated by |, where a backslash escapes
// the next character.
func ParsePipes(v string) []Pipe {
	var out []Pipe
	for len(v) > 0 {
		i := strings.IndexAny(v, "(|")
		if i < 0 {
			out = append(out, Pipe{Name: strings.TrimSpace(v)})
			break
		}
		p := Pipe{Name: strings.TrimSpace(v[:i])}
		if v[i] == '|' {
			out = append(out, p)
			v = v[i+1:]
			continue
		}
		v = v[i+1:]
		var arg strings.Builder
		j := 0
		for ; j < len(v); j++ {
			c := v[j]
			if c == '\\' && j+1 < len(v) {
				j++
				arg.WriteByte(v[j])
				continue
			}
			if c == ',' || c == ')' {
				p.Args = append(p.Args, strings.TrimSpace(arg.String()))
				arg.Reset()
				if c == ')' {
					break
				}
				continue
			}
			arg.WriteByte(c)
		}
		out = append(out, p)
		v = strings.TrimPrefix(strings.TrimLeft(v[min(j+1, len(v)):], " "), "|")
	}
	return out
}

// subRe matches a template of a .sub file.
var subRe = regexp.MustCompile(`\{\{([^{}]*)\}\}`)

// Sub fills in the templates of a .sub file as the sub pipe of wptserve
// does, for a request r: the host names and ports, the location of the
// request, its GET parameters and headers, uuid() and variables set with
// {{$name:...}}. A template it does not know stays as it is. Values are
// escaped for HTML.
func (s *Server) Sub(b []byte, r *http.Request) []byte {
	vars := map[string]string{}
	host := r.Host
	hostname, port, err := net.SplitHostPort(host)
	if err != nil {
		hostname, port = host, "80"
	}
	return subRe.ReplaceAllFunc(b, func(m []byte) []byte {
		expr := strings.TrimSpace(string(m[2 : len(m)-2]))
		name := ""
		if strings.HasPrefix(expr, "$") {
			v, rest, ok := strings.Cut(expr[1:], ":")
			if !ok {
				if val, ok := vars[v]; ok {
					return []byte(val)
				}
				return m
			}
			name, expr = v, strings.TrimSpace(rest)
		}
		val, ok := s.subValue(expr, r, hostname, port)
		if !ok {
			return m
		}
		val = html.EscapeString(val)
		if name != "" {
			vars[name] = val
		}
		return []byte(val)
	})
}

// subKeys splits a template like hosts[alt][www] into its name and keys.
func subKeys(expr string) (string, []string, bool) {
	name, rest, _ := strings.Cut(expr, "[")
	if rest == "" {
		return name, nil, true
	}
	rest = "[" + rest
	var keys []string
	for rest != "" {
		if rest[0] != '[' {
			return "", nil, false
		}
		end := strings.IndexByte(rest, ']')
		if end < 0 {
			return "", nil, false
		}
		keys = append(keys, rest[1:end])
		rest = rest[end+1:]
	}
	return name, keys, true
}

func (s *Server) subValue(expr string, r *http.Request, hostname, port string) (string, bool) {
	if expr == "uuid()" {
		var u [16]byte
		rand.Read(u[:])
		u[6] = u[6]&0x0f | 0x40
		u[8] = u[8]&0x3f | 0x80
		return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:]), true
	}
	name, keys, ok := subKeys(expr)
	if !ok {
		return "", false
	}
	domain := func(base, sub string) string {
		if sub == "" {
			return base
		}
		return sub + "." + base
	}
	switch {
	case name == "host" && len(keys) == 0:
		return Host, true
	case name == "url_base" && len(keys) == 0:
		return "/", true
	case name == "domains" && len(keys) == 1:
		return domain(Host, keys[0]), true
	case name == "hosts" && len(keys) == 2:
		switch keys[0] {
		case "":
			return domain(Host, keys[1]), true
		case "alt":
			return domain(AltHost, keys[1]), true
		}
	case name == "ports" && len(keys) == 2:
		i, err := strconv.Atoi(keys[1])
		if err != nil || i < 0 {
			return "", false
		}
		ports := s.Ports
		if keys[0] != "http" {
			ports = otherPorts[keys[0]]
		}
		if i < len(ports) {
			return ports[i], true
		}
	case name == "location" && len(keys) == 1:
		switch keys[0] {
		case "scheme":
			return "http", true
		case "host":
			return r.Host, true
		case "hostname":
			return hostname, true
		case "port":
			return port, true
		case "path", "pathname":
			return r.URL.Path, true
		case "query":
			if r.URL.RawQuery == "" {
				return "", true
			}
			return "?" + r.URL.RawQuery, true
		case "server":
			return "http://" + r.Host, true
		}
	case name == "GET" && len(keys) == 1:
		return r.URL.Query().Get(keys[0]), true
	case name == "headers" && len(keys) == 1:
		return r.Header.Get(keys[0]), true
	}
	return "", false
}

// Type is the Content-Type of a file by its extension, as the server of
// the test suite sends it.
func Type(p string) string {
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
	case ".webp":
		return "image/webp"
	case ".ico":
		return "image/x-icon"
	case ".ttf":
		return "font/ttf"
	case ".otf":
		return "font/otf"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	case ".wasm":
		return "application/wasm"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".wav":
		return "audio/wav"
	case ".ogg", ".oga":
		return "audio/ogg"
	}
	return "application/octet-stream"
}

// stash is the key-value store of the server, that .py handlers written
// in Go share as those of the suite share wptserve's stash.
var stash = struct {
	sync.Mutex
	m map[string]string
}{m: map[string]string{}}

// StashPut keeps a value under a key, see StashTake.
func StashPut(key, v string) {
	stash.Lock()
	stash.m[key] = v
	stash.Unlock()
}

// StashTake returns the value under key and removes it, as the stash of
// wptserve does.
func StashTake(key string) (string, bool) {
	stash.Lock()
	defer stash.Unlock()
	v, ok := stash.m[key]
	delete(stash.m, key)
	return v, ok
}
