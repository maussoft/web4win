package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The request modes of the Fetch standard, for Request.Mode. A request
// without a mode is a navigation, which loads anything and is not
// checked.
const (
	ModeSameOrigin = "same-origin"
	ModeNoCORS     = "no-cors"
	ModeCORS       = "cors"
)

// The credentials modes of the Fetch standard, for Request.Credentials:
// whether cookies go along and are kept.
const (
	CredentialsOmit       = "omit"
	CredentialsSameOrigin = "same-origin"
	CredentialsInclude    = "include"
)

// The types of a response that Fetch filters, for Response.Type.
const (
	TypeBasic          = "basic"
	TypeCORS           = "cors"
	TypeOpaque         = "opaque"
	TypeOpaqueRedirect = "opaqueredirect"
)

// CORSError is the network error of a request that the rules of CORS, or
// its mode, do not allow.
type CORSError struct{ Reason string }

func (e *CORSError) Error() string { return e.Reason }

// IsCORSError tells that a load failed for the rules of CORS.
func IsCORSError(err error) bool {
	var ce *CORSError
	return errors.As(err, &ce)
}

func corsErr(format string, a ...any) error { return &CORSError{fmt.Sprintf(format, a...)} }

// Origin returns the origin of a URL serialized, as scheme://host:port
// without the default port, or "null" for an opaque origin: that of
// data:, file: and about: URLs, among others.
func Origin(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "null"
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "ws", "wss", "ftp":
	default:
		return "null"
	}
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := u.Port()
	if def := map[string]string{"http": "80", "https": "443", "ws": "80", "wss": "443", "ftp": "21"}[scheme]; port != "" && port != def {
		host += ":" + port
	}
	return scheme + "://" + host
}

// SameOrigin tells whether the URL u has the serialized origin origin.
// An opaque origin is like no other.
func SameOrigin(u, origin string) bool {
	o := Origin(u)
	return o != "null" && o == origin
}

// Fetch loads a resource as the fetch algorithm of the Fetch standard
// does for a request of a document with the origin req.Origin: by the
// mode and credentials mode of the request, with the Origin header, a
// CORS preflight for a request that a form could not make, the checks of
// Access-Control-Allow-Origin and -Credentials on each response and
// redirect, and a response filtered by its type (see Response.Type). A
// request without an origin or a mode is loaded as Open loads it.
// Redirects are followed here, by the rules of the standard.
func (c *Client) Fetch(ctx context.Context, req Request) (*Response, error) {
	if req.Origin == "" || req.Mode == "" {
		return c.Open(ctx, req)
	}
	cur, err := url.Parse(req.URL)
	if err != nil {
		return nil, err
	}
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	creds := req.Credentials
	if creds == "" {
		creds = CredentialsSameOrigin
	}
	header := req.Header.Clone()
	if header == nil {
		header = http.Header{}
	}
	if req.ContentType != "" {
		header.Set("Content-Type", req.ContentType)
	}
	body := req.Body
	tainting := TypeBasic
	taintedOrigin := false // a redirect went from another origin to a third
	redirected := false
	for hops := 0; ; hops++ {
		if hops > 20 {
			return nil, errors.New("too many redirects")
		}
		// Plain http is upgraded before anything is compared, as Open
		// does.
		c.secure(cur)
		scheme := strings.ToLower(cur.Scheme)
		same := SameOrigin(cur.String(), req.Origin) && !taintedOrigin
		switch {
		case scheme == "data" || scheme == "about" || scheme == "blob":
			// Their responses are basic whatever the mode.
			if hops == 0 && scheme != "data" {
				return nil, fmt.Errorf("the %s: scheme is not supported", scheme)
			}
			r, err := c.Open(ctx, Request{URL: cur.String()})
			if err != nil {
				return nil, err
			}
			r.Type = TypeBasic
			if tainting != TypeBasic {
				// A redirect to data: is a network error for cors.
				r.Body.Close()
				return nil, corsErr("a redirect to a data: URL is not allowed")
			}
			r.Redirected = redirected
			return r, nil
		case scheme == "file":
			// Files are loaded as they are, by the rules of the caller.
			r, err := c.Open(ctx, Request{URL: cur.String()})
			if err == nil {
				r.Type = TypeBasic
			}
			return r, err
		case scheme != "http" && scheme != "https":
			return nil, fmt.Errorf("the %s: scheme is not supported", scheme)
		case same:
		case req.Mode == ModeSameOrigin:
			return nil, corsErr("%s is of another origin than %s", Origin(cur.String()), req.Origin)
		case req.Mode == ModeNoCORS:
			if req.Redirect != "" && req.Redirect != "follow" {
				return nil, corsErr("a no-cors request follows its redirects")
			}
			if hops == 0 && !SafelistedMethod(method) {
				return nil, corsErr("a no-cors request is GET, HEAD or POST")
			}
			tainting = TypeOpaque
		default:
			tainting = TypeCORS
		}
		origin := req.Origin
		if taintedOrigin {
			origin = "null"
		}
		h := header.Clone()
		// The Origin header goes with each CORS request and each one
		// that is no GET or HEAD.
		if tainting == TypeCORS || method != "GET" && method != "HEAD" {
			h.Set("Origin", origin)
		}
		if tainting == TypeCORS && (req.Preflight || !SafelistedMethod(method) && !c.cachedPreflight(origin, cur, creds == CredentialsInclude, "method", method) ||
			slices.ContainsFunc(UnsafeHeaderNames(header), func(n string) bool { return !c.cachedPreflight(origin, cur, creds == CredentialsInclude, "header", n) })) {
			if err := c.preflight(ctx, cur, method, header, origin, creds == CredentialsInclude, req.Referer); err != nil {
				return nil, err
			}
		}
		withCookies := creds == CredentialsInclude || creds == CredentialsSameOrigin && tainting == TypeBasic
		resp, err := c.send(ctx, cur, method, body, h, req, withCookies)
		if err != nil {
			return nil, err
		}
		if tainting == TypeCORS {
			if err := CORSCheck(resp.Header, origin, creds == CredentialsInclude); err != nil {
				resp.Body.Close()
				return nil, err
			}
		}
		loc := resp.Header.Get("Location")
		if isRedirect(resp.StatusCode) && loc != "" {
			switch req.Redirect {
			case "error":
				resp.Body.Close()
				return nil, corsErr("the request was redirected")
			case "manual":
				resp.Body.Close()
				return &Response{URL: cur.String(), Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil)), Type: TypeOpaqueRedirect, Params: map[string]string{}}, nil
			}
			next, err := cur.Parse(loc)
			resp.Body.Close()
			if err != nil {
				return nil, err
			}
			if ns := strings.ToLower(next.Scheme); ns != "http" && ns != "https" {
				return nil, fmt.Errorf("a redirect to the %s: scheme", ns)
			}
			if next.User != nil && (tainting == TypeCORS || req.Mode == ModeCORS && !SameOrigin(next.String(), req.Origin)) {
				return nil, corsErr("a CORS redirect to a URL with credentials")
			}
			code := resp.StatusCode
			if (code == 301 || code == 302) && method == "POST" || code == 303 && method != "GET" && method != "HEAD" {
				method = "GET"
				body = nil
				for _, k := range []string{"Content-Encoding", "Content-Language", "Content-Location", "Content-Type"} {
					header.Del(k)
				}
			}
			if Origin(next.String()) != Origin(cur.String()) {
				// Not sent to another origin.
				header.Del("Authorization")
				if Origin(cur.String()) != req.Origin {
					taintedOrigin = true
				}
			}
			cur = next
			redirected = true
			continue
		}
		r := &Response{URL: cur.String(), Status: resp.StatusCode, StatusText: statusText(resp), Header: resp.Header, Length: resp.ContentLength, Body: resp.Body, Type: tainting, Redirected: redirected}
		r.Header.Del("Set-Cookie")
		r.Header.Del("Set-Cookie2")
		r.ContentType, r.Params = parseType(r.Header.Get("Content-Type"))
		switch tainting {
		case TypeCORS:
			r.Header = exposed(resp.Header, creds == CredentialsInclude)
		case TypeOpaque:
			// The body stays, with the type, for what shows it (an image,
			// a style sheet): scripts get neither.
			r.InternalStatus = r.Status
			r.Status, r.StatusText, r.Header = 0, "", http.Header{}
		}
		return r, nil
	}
}

// statusText returns the reason phrase of a response.
func statusText(resp *http.Response) string {
	_, s, _ := strings.Cut(resp.Status, " ")
	return s
}

func isRedirect(code int) bool {
	return code == 301 || code == 302 || code == 303 || code == 307 || code == 308
}

// send makes one HTTP request without following redirects, with the
// cookies of the jar when withCookies, which then keeps the cookies of
// the response.
func (c *Client) send(ctx context.Context, u *url.URL, method string, body []byte, h http.Header, req Request, withCookies bool) (*http.Response, error) {
	target := *u
	target.Fragment = ""
	upgraded := c.secure(&target)
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	hr, err := http.NewRequestWithContext(ctx, method, target.String(), rd)
	if err != nil {
		return nil, err
	}
	hr.Header = h
	if hr.Header.Get("User-Agent") == "" {
		hr.Header.Set("User-Agent", UserAgent)
	}
	if req.Accept != "" && hr.Header.Get("Accept") == "" {
		hr.Header.Set("Accept", req.Accept)
	} else if hr.Header.Get("Accept") == "" {
		hr.Header.Set("Accept", "*/*")
	}
	if hr.Header.Get("Accept-Language") == "" {
		hr.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}
	if ru, err := url.Parse(req.Referer); err == nil && (ru.Scheme == "http" || ru.Scheme == "https") && !(ru.Scheme == "https" && target.Scheme == "http") {
		if Origin(ru.String()) != Origin(target.String()) {
			ru.Path, ru.RawQuery = "/", ""
		}
		ru.User, ru.Fragment = nil, ""
		hr.Header.Set("Referer", ru.String())
	}
	if withCookies && !req.NoCookies {
		for _, k := range c.jar.Cookies(&target) {
			hr.AddCookie(k)
		}
	}
	resp, err := c.raw.Do(hr)
	if err != nil {
		if upgraded {
			return nil, fmt.Errorf("%s is not available over a secure connection (https with a valid certificate), and web4win does not connect without one.\n\n%w", target.Hostname(), err)
		}
		return nil, err
	}
	if withCookies && !req.NoCookies {
		if ks := resp.Cookies(); len(ks) > 0 {
			c.jar.SetCookies(&target, ks)
			for _, k := range ks {
				if k.HttpOnly {
					c.mu.Lock()
					site := siteOf(target.Hostname())
					if c.httpOnly[site] == nil {
						c.httpOnly[site] = map[string]bool{}
					}
					c.httpOnly[site][k.Name] = true
					c.mu.Unlock()
				}
			}
		}
	}
	return resp, nil
}

// preflight asks the server whether a CORS request may be made, with an
// OPTIONS request without cookies, as the Fetch standard does.
func (c *Client) preflight(ctx context.Context, u *url.URL, method string, header http.Header, origin string, creds bool, referer string) error {
	h := http.Header{}
	h.Set("Origin", origin)
	h.Set("Accept", "*/*")
	h.Set("Access-Control-Request-Method", method)
	names := UnsafeHeaderNames(header)
	if len(names) > 0 {
		h.Set("Access-Control-Request-Headers", strings.Join(names, ","))
	}
	resp, err := c.send(ctx, u, "OPTIONS", nil, h, Request{Referer: referer}, false)
	if err != nil {
		return err
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	resp.Body.Close()
	if err := CORSCheck(resp.Header, origin, creds); err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return corsErr("the preflight of %s answered %d", Origin(u.String()), resp.StatusCode)
	}
	methods, ok := parseList(resp.Header.Values("Access-Control-Allow-Methods"))
	if !ok {
		return corsErr("Access-Control-Allow-Methods of %s cannot be parsed", Origin(u.String()))
	}
	allowHeaders, ok := parseList(resp.Header.Values("Access-Control-Allow-Headers"))
	if !ok {
		return corsErr("Access-Control-Allow-Headers of %s cannot be parsed", Origin(u.String()))
	}
	if !slices.Contains(methods, method) && !SafelistedMethod(method) && !(slices.Contains(methods, "*") && !creds) {
		return corsErr("%s does not allow %s requests from %s", Origin(u.String()), method, origin)
	}
	lower := make([]string, len(allowHeaders))
	for i, n := range allowHeaders {
		lower[i] = strings.ToLower(n)
	}
	for _, n := range names {
		if slices.Contains(lower, n) {
			continue
		}
		// The wildcard does not allow Authorization.
		if slices.Contains(lower, "*") && !creds && n != "authorization" {
			continue
		}
		return corsErr("%s does not allow the header %s from %s", Origin(u.String()), n, origin)
	}
	// Kept for Access-Control-Max-Age seconds, 5 without it.
	age := 5 * time.Second
	if v := resp.Header.Get("Access-Control-Max-Age"); v != "" {
		if n, err := strconv.ParseUint(v, 10, 32); err == nil {
			age = time.Duration(min(n, 7200)) * time.Second
		} else {
			age = 0
		}
	}
	if age > 0 {
		until := time.Now().Add(age)
		for _, m := range methods {
			c.cachePreflight(origin, u, creds, "method", m, until)
		}
		if len(methods) == 0 {
			c.cachePreflight(origin, u, creds, "method", method, until)
		}
		for _, n := range lower {
			c.cachePreflight(origin, u, creds, "header", n, until)
		}
	}
	return nil
}

// preflightKey is an entry of the CORS-preflight cache.
type preflightKey struct {
	origin, url string
	creds       bool
	kind, name  string // a method or a header name
}

func (c *Client) cachePreflight(origin string, u *url.URL, creds bool, kind, name string, until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.preflights == nil || len(c.preflights) > 4096 {
		c.preflights = map[preflightKey]time.Time{}
	}
	c.preflights[preflightKey{origin, u.String(), creds, kind, name}] = until
}

// cachedPreflight tells whether a preflight that is still fresh allowed
// the method or header name: "*" allows any without credentials, but not
// the Authorization header. A method is case-sensitive, a header name not.
func (c *Client) cachedPreflight(origin string, u *url.URL, creds bool, kind, name string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	fresh := func(n string) bool {
		t, ok := c.preflights[preflightKey{origin, u.String(), creds, kind, n}]
		return ok && now.Before(t)
	}
	if kind == "header" {
		name = strings.ToLower(name)
	}
	return fresh(name) || !creds && fresh("*") && !(kind == "header" && name == "authorization")
}

// parseList parses the comma-separated values of a header, as the
// Fetch standard extracts them; it is false when a value is not a token.
func parseList(vs []string) ([]string, bool) {
	var out []string
	for _, v := range vs {
		for p := range strings.SplitSeq(v, ",") {
			p = strings.Trim(p, " \t")
			if p == "" {
				continue
			}
			if !isToken(p) {
				return nil, false
			}
			out = append(out, p)
		}
	}
	return out, true
}

func isToken(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= ' ' || c >= 0x7f || strings.IndexByte("\"(),/:;<=>?@[\\]{}", c) >= 0 {
			return false
		}
	}
	return s != ""
}

// CORSCheck does the CORS check of the Fetch standard on the headers of
// a response to a request of origin: Access-Control-Allow-Origin has to
// be the origin, or * for a request without credentials, which needs
// Access-Control-Allow-Credentials: true besides.
func CORSCheck(h http.Header, origin string, creds bool) error {
	vs := h.Values("Access-Control-Allow-Origin")
	if len(vs) != 1 {
		return corsErr("the answer has no single Access-Control-Allow-Origin for %s", origin)
	}
	o := vs[0]
	if o == "*" && !creds {
		return nil
	}
	if o != origin {
		return corsErr("Access-Control-Allow-Origin %q does not allow %s", o, origin)
	}
	if !creds {
		return nil
	}
	if h.Get("Access-Control-Allow-Credentials") != "true" {
		return corsErr("Access-Control-Allow-Credentials does not allow credentials for %s", origin)
	}
	return nil
}

// exposed returns the headers of a CORS response that a script may see:
// the safelisted ones and those of Access-Control-Expose-Headers.
func exposed(h http.Header, creds bool) http.Header {
	names, _ := parseList(h.Values("Access-Control-Expose-Headers"))
	all := !creds && slices.Contains(names, "*")
	out := http.Header{}
	for k, vs := range h {
		lk := strings.ToLower(k)
		ok := all && lk != "set-cookie" && lk != "set-cookie2"
		switch lk {
		case "cache-control", "content-language", "content-length", "content-type", "expires", "last-modified", "pragma":
			ok = true
		}
		for _, n := range names {
			if strings.EqualFold(n, k) && lk != "set-cookie" && lk != "set-cookie2" {
				ok = true
			}
		}
		if ok {
			out[k] = vs
		}
	}
	return out
}

// SafelistedMethod tells whether a request with the method needs no
// preflight.
func SafelistedMethod(m string) bool {
	return m == "GET" || m == "HEAD" || m == "POST"
}

// UnsafeHeaderNames returns the names of the headers of a request that
// are not CORS-safelisted, in lower case, sorted, as the
// Access-Control-Request-Headers of a preflight lists them.
func UnsafeHeaderNames(h http.Header) []string {
	var out []string
	total := 0
	var safe []string
	for k, vs := range h {
		lk := strings.ToLower(k)
		v := strings.Join(vs, ", ")
		if len(vs) == 1 && SafelistedHeader(lk, v) {
			safe = append(safe, lk)
			total += len(v)
			continue
		}
		if !slices.Contains(out, lk) {
			out = append(out, lk)
		}
	}
	if total > 1024 {
		// All of them, when the safelisted values are too long together.
		for _, k := range safe {
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	slices.Sort(out)
	return out
}

// SafelistedHeader tells whether a request header name (in lower case)
// with value v is CORS-safelisted.
func SafelistedHeader(name, v string) bool {
	if len(v) > 128 {
		return false
	}
	switch name {
	case "accept":
		return !strings.ContainsFunc(v, corsUnsafeByte)
	case "accept-language", "content-language":
		for _, c := range []byte(v) {
			if !('0' <= c && c <= '9' || 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || strings.IndexByte(" *,-.;=", c) >= 0) {
				return false
			}
		}
		return true
	case "content-type":
		if strings.ContainsFunc(v, corsUnsafeByte) {
			return false
		}
		mt, _ := parseType(v)
		return mt == "application/x-www-form-urlencoded" || mt == "multipart/form-data" || mt == "text/plain"
	case "range":
		return simpleRange(v)
	}
	return false
}

// corsUnsafeByte is a CORS-unsafe request-header byte.
func corsUnsafeByte(r rune) bool {
	return r < 0x20 && r != '\t' || r == 0x7f || strings.ContainsRune("\"():<>?@[\\]{}", r)
}

// simpleRange tells whether a Range header asks for one range of bytes,
// as bytes=start-[end].
func simpleRange(v string) bool {
	rest, ok := strings.CutPrefix(v, "bytes=")
	if !ok {
		return false
	}
	a, b, ok := strings.Cut(rest, "-")
	if !ok || a == "" {
		return false
	}
	start, err := strconv.ParseUint(a, 10, 64)
	if err != nil {
		return false
	}
	if b == "" {
		return true
	}
	end, err := strconv.ParseUint(b, 10, 64)
	return err == nil && start <= end
}
