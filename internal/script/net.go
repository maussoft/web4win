package script

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/textenc"
)

// maxBody is the largest answer to a request of a script.
const maxBody = 32 << 20

// request is what fetch and XMLHttpRequest ask for.
type request struct {
	Method      string
	URL         string
	Headers     [][]string
	Body        goja.Value // a string or an ArrayBuffer, or undefined
	Credentials string     // omit, same-origin or include
}

// answer is what a request gets.
type answer struct {
	status     int
	statusText string
	url        string
	headers    [][2]string
	body       []byte
	err        error
}

// forbidden are the headers that scripts cannot set.
var forbidden = map[string]bool{
	"accept-charset": true, "accept-encoding": true, "access-control-request-headers": true, "access-control-request-method": true,
	"connection": true, "content-length": true, "cookie": true, "cookie2": true, "date": true, "dnt": true, "expect": true,
	"host": true, "keep-alive": true, "origin": true, "referer": true, "te": true, "trailer": true, "transfer-encoding": true,
	"upgrade": true, "via": true, "user-agent": true,
}

// installNet adds requests, cookies and storage.
func (p *Page) installNet(n *goja.Object) {
	vm := p.vm
	var mu sync.Mutex
	aborts := map[int]context.CancelFunc{}
	next := 0
	parse := func(v goja.Value) (request, []byte) {
		var r request
		o := v.ToObject(vm)
		r.Method = strings.ToUpper(o.Get("method").String())
		r.URL = o.Get("url").String()
		r.Credentials = o.Get("credentials").String()
		if h := o.Get("headers"); h != nil && !goja.IsUndefined(h) {
			vm.ExportTo(h, &r.Headers)
		}
		var body []byte
		if b := o.Get("body"); b != nil && !goja.IsUndefined(b) && !goja.IsNull(b) {
			if ab, ok := b.Export().(goja.ArrayBuffer); ok {
				body = ab.Bytes()
			} else {
				body = []byte(b.String())
			}
		}
		return r, body
	}
	toJS := func(a *answer) goja.Value {
		if a.err != nil {
			return object(vm, map[string]any{"error": a.err.Error()})
		}
		hs := make([]any, len(a.headers))
		for i, h := range a.headers {
			hs[i] = vm.NewArray(h[0], h[1])
		}
		return object(vm, map[string]any{
			"status": a.status, "statusText": a.statusText, "url": a.url, "headers": vm.NewArray(hs...),
			"body": vm.NewArrayBuffer(a.body),
		})
	}
	n.Set("request", func(c goja.FunctionCall) goja.Value {
		r, body := parse(c.Argument(0))
		cb, _ := goja.AssertFunction(c.Argument(1))
		ctx, cancel := context.WithCancel(context.Background())
		mu.Lock()
		next++
		id := next
		aborts[id] = cancel
		mu.Unlock()
		p.pending++
		go func() {
			go func() {
				select {
				case <-p.done:
					cancel()
				case <-ctx.Done():
				}
			}()
			a := p.send(ctx, r, body)
			cancel()
			p.post(func() {
				p.pending--
				mu.Lock()
				delete(aborts, id)
				mu.Unlock()
				if cb != nil {
					p.run("request", func() error {
						_, err := cb(goja.Undefined(), toJS(a))
						return err
					})
				}
			})
		}()
		return vm.ToValue(id)
	})
	n.Set("abort", func(c goja.FunctionCall) goja.Value {
		mu.Lock()
		if f := aborts[int(c.Argument(0).ToInteger())]; f != nil {
			f()
		}
		mu.Unlock()
		return goja.Undefined()
	})
	n.Set("requestSync", func(c goja.FunctionCall) goja.Value {
		r, body := parse(c.Argument(0))
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return toJS(p.send(ctx, r, body))
	})
	n.Set("decode", func(c goja.FunctionCall) goja.Value {
		ab, _ := c.Argument(0).Export().(goja.ArrayBuffer)
		return vm.ToValue(decodeText(ab.Bytes(), c.Argument(1).String()))
	})
	n.Set("utf8", func(c goja.FunctionCall) goja.Value {
		ab, _ := c.Argument(0).Export().(goja.ArrayBuffer)
		return vm.ToValue(textenc.DecodeUTF8(ab.Bytes(), c.Argument(1).ToBoolean()))
	})
	n.Set("encode", func(c goja.FunctionCall) goja.Value {
		return vm.ToValue(vm.NewArrayBuffer([]byte(c.Argument(0).String())))
	})
	// encodeInto writes the whole characters of a string that fit into a
	// Uint8Array as UTF-8, and returns the UTF-16 code units read and the
	// bytes written.
	n.Set("encodeInto", func(c goja.FunctionCall) goja.Value {
		var dst []byte
		if err := vm.ExportTo(c.Argument(1), &dst); err != nil {
			panic(vm.NewTypeError("encodeInto: not a Uint8Array"))
		}
		read, written := 0, 0
		for _, r := range c.Argument(0).String() {
			size := utf8.RuneLen(r)
			if written+size > len(dst) {
				break
			}
			utf8.EncodeRune(dst[written:], r)
			written += size
			read++
			if r >= 0x10000 {
				read++
			}
		}
		return vm.ToValue([]any{read, written})
	})
	// The encodings of the Encoding Standard, for TextDecoder: the name of
	// the encoding of a label, or null, and decoders.
	n.Set("encodingName", func(c goja.FunctionCall) goja.Value {
		if name, ok := textenc.Lookup(c.Argument(0).String()); ok {
			return vm.ToValue(name)
		}
		return goja.Null()
	})
	n.Set("newDecoder", func(c goja.FunctionCall) goja.Value {
		return vm.ToValue(textenc.NewDecoder(c.Argument(0).String(), c.Argument(1).ToBoolean(), c.Argument(2).ToBoolean()))
	})
	n.Set("decodeChunk", func(c goja.FunctionCall) goja.Value {
		d, _ := c.Argument(0).Export().(*textenc.Decoder)
		ab, _ := c.Argument(1).Export().(goja.ArrayBuffer)
		if d == nil {
			panic(vm.NewTypeError("not a decoder"))
		}
		s, err := d.Decode(ab.Bytes(), c.Argument(2).ToBoolean())
		if err != nil {
			panic(vm.NewTypeError("TextDecoder: " + err.Error()))
		}
		return vm.ToValue(s)
	})

	n.Set("cookie", func(goja.FunctionCall) goja.Value {
		return vm.ToValue(p.client.ScriptCookies(p.doc.URL))
	})
	n.Set("setCookie", func(c goja.FunctionCall) goja.Value {
		p.client.SetScriptCookie(p.doc.URL, c.Argument(0).String())
		return goja.Undefined()
	})

	storage := func(local bool) *store {
		if local {
			return localStore(origin(p.doc.URL))
		}
		if p.session == nil {
			p.session = &store{items: map[string]string{}}
		}
		return p.session
	}
	n.Set("storage", func(c goja.FunctionCall) goja.Value {
		s := storage(c.Argument(0).ToBoolean())
		op, k := c.Argument(1).String(), c.Argument(2).String()
		s.mu.Lock()
		defer s.mu.Unlock()
		switch op {
		case "get":
			if v, ok := s.items[k]; ok {
				return vm.ToValue(v)
			}
			return goja.Null()
		case "set":
			v := c.Argument(3).String()
			if s.size-len(s.items[k])+len(k)+len(v) > 5<<20 {
				panic(domError(vm, "QuotaExceededError", "the storage is full"))
			}
			if old, ok := s.items[k]; ok {
				s.size -= len(k) + len(old)
				s.remove(k)
			}
			s.items[k] = v
			s.order = append(s.order, k)
			s.size += len(k) + len(v)
			s.changed()
		case "remove":
			if old, ok := s.items[k]; ok {
				s.size -= len(k) + len(old)
				delete(s.items, k)
				s.remove(k)
				s.changed()
			}
		case "clear":
			s.items, s.order, s.size = map[string]string{}, nil, 0
			s.changed()
		case "keys":
			out := make([]any, len(s.order))
			for i, k := range s.order {
				out[i] = k
			}
			return vm.NewArray(out...)
		}
		return goja.Undefined()
	})
}

// send does a request of a script, with the rules of CORS for other
// origins: a request that a form could not make is asked first, cookies go
// along only when asked for, and the answer is only given when the server
// allows it.
func (p *Page) send(ctx context.Context, r request, body []byte) *answer {
	u, err := url.Parse(r.URL)
	if err != nil {
		return &answer{err: err}
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "data":
	case "file":
		if !strings.HasPrefix(p.doc.URL, "file:") {
			return &answer{err: errors.New("a page on the web cannot load files")}
		}
	default:
		return &answer{err: fmt.Errorf("the %s: scheme is not supported", scheme)}
	}
	method := r.Method
	if method == "" || method == "UNDEFINED" {
		method = "GET"
	}
	from := origin(p.doc.URL)
	cross := scheme != "data" && origin(r.URL) != from
	header := http.Header{}
	simple := method == "GET" || method == "HEAD" || method == "POST"
	var custom []string
	contentType := ""
	for _, h := range r.Headers {
		if len(h) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(h[0]))
		if forbidden[k] || strings.HasPrefix(k, "proxy-") || strings.HasPrefix(k, "sec-") || k == "" {
			continue
		}
		if k == "content-type" {
			contentType = h[1]
			mt := strings.ToLower(strings.TrimSpace(strings.SplitN(h[1], ";", 2)[0]))
			if mt != "application/x-www-form-urlencoded" && mt != "multipart/form-data" && mt != "text/plain" {
				simple = false
				custom = append(custom, k)
			}
			continue
		}
		header.Add(h[0], h[1])
		if k != "accept" && k != "accept-language" && k != "content-language" {
			simple = false
			custom = append(custom, k)
		}
	}
	withCookies := r.Credentials != "omit" && (!cross || r.Credentials == "include")
	if cross {
		header.Set("Origin", from)
		if !simple {
			if err := p.preflight(ctx, r.URL, method, custom, from, withCookies); err != nil {
				return &answer{err: err}
			}
		}
	}
	accept := header.Get("Accept")
	if accept == "" {
		accept = "*/*"
	}
	header.Del("Accept")
	resp, err := p.client.Open(ctx, fetch.Request{URL: r.URL, Method: method, Body: body, ContentType: contentType, Referer: p.doc.URL, Accept: accept, Header: header, NoCookies: !withCookies})
	if err != nil {
		return &answer{err: err}
	}
	data, err := fetch.ReadAll(resp, maxBody)
	if err != nil && len(data) == 0 && resp.Status < 400 {
		return &answer{err: err}
	}
	if cross && !allowed(resp.Header, from, withCookies) {
		return &answer{err: fmt.Errorf("%s does not let %s read its answer (CORS)", origin(r.URL), from)}
	}
	a := &answer{status: resp.Status, statusText: http.StatusText(resp.Status), url: resp.URL, body: data}
	for k, vs := range resp.Header {
		lk := strings.ToLower(k)
		if lk == "set-cookie" || lk == "set-cookie2" {
			continue
		}
		for _, v := range vs {
			a.headers = append(a.headers, [2]string{lk, v})
		}
	}
	return a
}

// preflight asks a server of another origin whether a request may be made.
func (p *Page) preflight(ctx context.Context, u, method string, headers []string, from string, cookies bool) error {
	h := http.Header{}
	h.Set("Origin", from)
	h.Set("Access-Control-Request-Method", method)
	if len(headers) > 0 {
		h.Set("Access-Control-Request-Headers", strings.Join(headers, ","))
	}
	resp, err := p.client.Open(ctx, fetch.Request{URL: u, Method: "OPTIONS", Referer: p.doc.URL, Accept: "*/*", Header: h, NoCookies: true})
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.Status < 200 || resp.Status > 299 || !allowed(resp.Header, from, cookies) {
		return fmt.Errorf("%s does not allow requests from %s (CORS)", origin(u), from)
	}
	list := func(k string) map[string]bool {
		out := map[string]bool{}
		for _, v := range strings.Split(resp.Header.Get(k), ",") {
			out[strings.ToLower(strings.TrimSpace(v))] = true
		}
		return out
	}
	methods, names := list("Access-Control-Allow-Methods"), list("Access-Control-Allow-Headers")
	if method != "GET" && method != "HEAD" && method != "POST" && !methods[strings.ToLower(method)] && !(methods["*"] && !cookies) {
		return fmt.Errorf("%s does not allow %s requests from %s (CORS)", origin(u), method, from)
	}
	for _, k := range headers {
		if !names[k] && !(names["*"] && !cookies) {
			return fmt.Errorf("%s does not allow the header %s from %s (CORS)", origin(u), k, from)
		}
	}
	return nil
}

// allowed reports whether the headers of an answer let from read it.
func allowed(h http.Header, from string, cookies bool) bool {
	o := strings.TrimSpace(h.Get("Access-Control-Allow-Origin"))
	if o == "*" {
		return !cookies
	}
	if o != from {
		return false
	}
	return !cookies || strings.EqualFold(strings.TrimSpace(h.Get("Access-Control-Allow-Credentials")), "true")
}

// origin returns the origin of a URL, as scheme://host:port, "null" for
// one without a host.
func origin(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "null"
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port := u.Port(); port != "" && port != defaultPort(scheme) {
		host += ":" + port
	}
	return scheme + "://" + host
}
