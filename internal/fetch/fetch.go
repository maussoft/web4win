// Package fetch loads resources over HTTP(S) and from data: and file:
// URLs, with cookies, and decodes text and images.
package fetch

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"image"
	_ "image/gif" // decoders for image.Decode
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/maussoft/web4win/internal/svg"
	"github.com/maussoft/web4win/internal/textenc"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
	"golang.org/x/net/publicsuffix"
)

// UserAgent is sent with every request. It is plain on purpose: sites
// that sniff for a known browser get no scripts to send it anyway.
var UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) web4win/0.1"

// Client loads resources. It is safe for use by several goroutines.
type Client struct {
	hc   *http.Client
	bare *http.Client // without cookies
	raw  *http.Client // without cookies and redirects, for Fetch
	jar  http.CookieJar
	// hosts maps host names to the addresses to connect to instead, see
	// MapHosts.
	hosts map[string]string
	// httpOnly holds the names of the cookies that scripts may not see,
	// by site, see ScriptCookies.
	mu       sync.Mutex
	httpOnly map[string]map[string]bool
	// preflights is the CORS-preflight cache, see Fetch.
	preflights map[preflightKey]time.Time
}

// New returns a client with its own cookie jar.
func New() *Client {
	jar, _ := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	dialer := &net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}
	c := &Client{jar: jar, httpOnly: map[string]map[string]bool{}}
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if host, port, err := net.SplitHostPort(addr); err == nil {
				if to, ok := c.mapped(host); ok {
					addr = net.JoinHostPort(to, port)
				}
			}
			return dialer.DialContext(ctx, network, addr)
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          50,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	c.hc = &http.Client{
		Transport: watchCookies{tr, c},
		Jar:       jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 20 {
				return errors.New("too many redirects")
			}
			req.Header.Set("User-Agent", UserAgent)
			// A redirect to plain http is followed over https too.
			if c.secure(req.URL) {
				req.Host = ""
			}
			return nil
		},
	}
	c.bare = &http.Client{Transport: tr, CheckRedirect: c.hc.CheckRedirect}
	c.raw = &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return c
}

// WrapTransport puts f's round tripper in place of the transport of the
// client, under its cookie handling. It is meant for tests and probes that
// record or replay responses, and is called before the first request.
func (c *Client) WrapTransport(f func(http.RoundTripper) http.RoundTripper) {
	rt := f(c.bare.Transport)
	c.hc.Transport = watchCookies{rt, c}
	c.bare.Transport = rt
	c.raw.Transport = rt
}

// MapHosts makes the client connect to the address m[name] for the host
// name, as if a resolver answered so, as the hosts file does. A name
// mapped to a loopback address counts as one: its plain http is not
// upgraded. It is meant for tests, and is called before the first
// request.
func (c *Client) MapHosts(m map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.hosts == nil {
		c.hosts = map[string]string{}
	}
	for k, v := range m {
		c.hosts[strings.ToLower(k)] = v
	}
}

// mapped returns the address that host is mapped to, see MapHosts.
func (c *Client) mapped(host string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	to, ok := c.hosts[strings.ToLower(strings.TrimSuffix(host, "."))]
	return to, ok
}

// secure upgrades u as Secure does, but not for a host mapped to a
// loopback address.
func (c *Client) secure(u *url.URL) bool {
	if to, ok := c.mapped(u.Hostname()); ok && isLoopback(to) {
		return false
	}
	return Secure(u)
}

// watchCookies notes the HttpOnly cookies that responses set.
type watchCookies struct {
	rt http.RoundTripper
	c  *Client
}

func (w watchCookies) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := w.rt.RoundTrip(r)
	if err == nil {
		for _, k := range resp.Cookies() {
			if k.HttpOnly {
				w.c.mu.Lock()
				site := siteOf(r.URL.Hostname())
				if w.c.httpOnly[site] == nil {
					w.c.httpOnly[site] = map[string]bool{}
				}
				w.c.httpOnly[site][k.Name] = true
				w.c.mu.Unlock()
			}
		}
	}
	return resp, err
}

// siteOf returns the registrable domain of a host.
func siteOf(host string) string {
	if s, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return s
	}
	return host
}

// ScriptCookies returns the cookies that a script of a page at u sees, as
// document.cookie: not the HttpOnly ones.
func (c *Client) ScriptCookies(u string) string {
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "http" && pu.Scheme != "https" {
		return ""
	}
	c.mu.Lock()
	hidden := c.httpOnly[siteOf(pu.Hostname())]
	c.mu.Unlock()
	var parts []string
	for _, k := range c.jar.Cookies(pu) {
		if !hidden[k.Name] {
			parts = append(parts, k.Name+"="+k.Value)
		}
	}
	return strings.Join(parts, "; ")
}

// SetScriptCookie sets a cookie as a script of a page at u does, with a
// line as in a Set-Cookie header. It does not replace an HttpOnly cookie.
func (c *Client) SetScriptCookie(u, line string) {
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "http" && pu.Scheme != "https" {
		return
	}
	k, err := http.ParseSetCookie(line)
	if err != nil {
		return
	}
	c.mu.Lock()
	hidden := c.httpOnly[siteOf(pu.Hostname())][k.Name]
	c.mu.Unlock()
	if hidden || k.HttpOnly {
		return
	}
	c.jar.SetCookies(pu, []*http.Cookie{k})
}

// Request is what to load.
type Request struct {
	URL         string
	Method      string // GET when empty
	Body        []byte
	ContentType string // of the body
	Referer     string
	Accept      string
	Header      http.Header // more headers, from scripts
	NoCookies   bool        // sends no cookies and keeps none

	// For Fetch: the serialized origin of the document that asks, the
	// mode and credentials mode (see ModeCORS and CredentialsInclude),
	// how redirects are handled ("follow", "error" or "manual"; follow
	// when empty), and whether a CORS request is preflighted even when it
	// is simple, as for an upload with listeners.
	Origin      string
	Mode        string
	Credentials string
	Redirect    string
	Preflight   bool
}

// Response is an open response. The caller reads or closes Body.
type Response struct {
	URL         string // after redirects
	Status      int
	Header      http.Header
	ContentType string // the media type, lower case, without parameters
	Params      map[string]string
	Length      int64 // -1 when unknown
	Body        io.ReadCloser

	// From Fetch: the reason phrase, the type of the filtered response
	// (TypeBasic, TypeCORS, TypeOpaque or TypeOpaqueRedirect; "" from
	// Open), and whether a redirect was followed. An opaque response has
	// status 0 and no headers, but keeps its body, ContentType and the
	// real status in InternalStatus for what shows it (an image or a style
	// sheet); scripts must not see them.
	InternalStatus int
	StatusText     string
	Type           string
	Redirected     bool
}

// Charset returns the charset parameter of the content type.
func (r *Response) Charset() string { return r.Params["charset"] }

// Filename returns the name to save the response under.
func (r *Response) Filename() string {
	if cd := r.Header.Get("Content-Disposition"); cd != "" {
		if _, p, err := mime.ParseMediaType(cd); err == nil {
			if n := p["filename"]; n != "" {
				return cleanName(n)
			}
		}
	}
	if u, err := url.Parse(r.URL); err == nil {
		if n := pathBase(u.Path); n != "" {
			return cleanName(n)
		}
	}
	ext := ".bin"
	if exts, _ := mime.ExtensionsByType(r.ContentType); len(exts) > 0 {
		ext = exts[0]
	}
	return "download" + ext
}

// IsAttachment tells that the server wants the response saved.
func (r *Response) IsAttachment() bool {
	cd := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Disposition")))
	return strings.HasPrefix(cd, "attachment")
}

// Secure upgrades a plain http URL to https, in place, and tells whether
// it did. Loopback addresses (localhost, 127.0.0.1, ::1) stay as they are:
// that traffic never leaves the machine.
func Secure(u *url.URL) bool {
	if !strings.EqualFold(u.Scheme, "http") || isLoopback(u.Hostname()) {
		return false
	}
	u.Scheme = "https"
	if u.Port() == "80" {
		u.Host = strings.TrimSuffix(u.Host, ":80")
	}
	return true
}

func isLoopback(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func pathBase(p string) string {
	p = strings.TrimRight(p, "/")
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	if u, err := url.PathUnescape(p); err == nil {
		p = u
	}
	return p
}

// cleanName makes a file name safe for Windows.
func cleanName(n string) string {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	var b strings.Builder
	for _, r := range n {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			r = '_'
		}
		b.WriteRune(r)
	}
	n = strings.Trim(b.String(), " .")
	if n == "" {
		n = "download"
	}
	// Names of devices cannot be files on Windows, with any extension.
	stem := strings.ToUpper(n)
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		n = "_" + n
	}
	if len(n) > 200 {
		ext := filepath.Ext(n)
		if len(ext) > 20 {
			ext = ""
		}
		n = n[:200-len(ext)] + ext
		for !utf8.ValidString(n) {
			n = n[:len(n)-len(ext)-1] + ext
		}
	}
	return n
}

// Open starts loading a resource.
func (c *Client) Open(ctx context.Context, req Request) (*Response, error) {
	u, err := url.Parse(req.URL)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(u.Scheme) {
	case "data":
		return openData(req.URL)
	case "file":
		return openFile(u)
	case "http", "https":
	default:
		return nil, fmt.Errorf("the %s: scheme is not supported", u.Scheme)
	}
	// web4win only connects with a valid certificate: plain http is
	// upgraded to https, and when the site has no valid https the load
	// fails rather than falling back.
	upgraded := c.secure(u)
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	if req.Body != nil {
		body = bytes.NewReader(req.Body)
	}
	hr, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	hr.Header.Set("User-Agent", UserAgent)
	accept := req.Accept
	if accept == "" {
		accept = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"
	}
	hr.Header.Set("Accept", accept)
	hr.Header.Set("Accept-Language", "en-US,en;q=0.9")
	for k, vs := range req.Header {
		for _, v := range vs {
			hr.Header.Add(k, v)
		}
	}
	if req.ContentType != "" {
		hr.Header.Set("Content-Type", req.ContentType)
	}
	if ru, err := url.Parse(req.Referer); err == nil && (ru.Scheme == "http" || ru.Scheme == "https") && !(ru.Scheme == "https" && u.Scheme == "http") {
		// Only the origin across sites, as browsers do.
		if ru.Host != u.Host {
			ru.Path, ru.RawQuery = "/", ""
		}
		ru.User, ru.Fragment = nil, ""
		hr.Header.Set("Referer", ru.String())
	}
	hc := c.hc
	if req.NoCookies {
		hc = c.bare
	}
	resp, err := hc.Do(hr)
	if err != nil {
		if upgraded {
			return nil, fmt.Errorf("%s is not available over a secure connection (https with a valid certificate), and web4win does not connect without one.\n\n%w", u.Hostname(), err)
		}
		return nil, err
	}
	r := &Response{URL: resp.Request.URL.String(), Status: resp.StatusCode, Header: resp.Header, Length: resp.ContentLength, Body: resp.Body}
	r.ContentType, r.Params = parseType(resp.Header.Get("Content-Type"))
	return r, nil
}

func parseType(ct string) (string, map[string]string) {
	if ct == "" {
		return "", map[string]string{}
	}
	t, p, err := mime.ParseMediaType(ct)
	if err != nil {
		t, _, _ = strings.Cut(ct, ";")
		return strings.ToLower(strings.TrimSpace(t)), map[string]string{}
	}
	return strings.ToLower(t), p
}

func openData(s string) (*Response, error) {
	rest := strings.TrimPrefix(s, "data:")
	if len(rest) == len(s) {
		rest = s[5:]
	}
	meta, data, ok := strings.Cut(rest, ",")
	if !ok {
		return nil, errors.New("bad data: URL")
	}
	b64 := strings.HasSuffix(strings.ToLower(meta), ";base64")
	if b64 {
		meta = meta[:len(meta)-7]
	}
	var body []byte
	if b64 {
		d := percentDecode(data)
		d = strings.Map(func(r rune) rune {
			if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
				return -1
			}
			return r
		}, d)
		var err error
		body, err = base64.StdEncoding.DecodeString(d)
		if err != nil {
			body, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(d, "="))
			if err != nil {
				return nil, err
			}
		}
	} else {
		body = []byte(percentDecode(data))
	}
	if meta == "" {
		meta = "text/plain;charset=US-ASCII"
	}
	r := &Response{URL: s, Status: 200, Header: http.Header{}, Length: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}
	r.ContentType, r.Params = parseType(meta)
	return r, nil
}

// percentDecode decodes the %XX escapes of s, as the URL standard does: a
// % that is not followed by two hex digits stays as it is.
func percentDecode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	unhex := func(c byte) int {
		switch {
		case '0' <= c && c <= '9':
			return int(c - '0')
		case 'a' <= c && c <= 'f':
			return int(c-'a') + 10
		case 'A' <= c && c <= 'F':
			return int(c-'A') + 10
		}
		return -1
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if h, l := unhex(s[i+1]), unhex(s[i+2]); h >= 0 && l >= 0 {
				b = append(b, byte(h<<4|l))
				i += 2
				continue
			}
		}
		b = append(b, s[i])
	}
	return string(b)
}

func filePath(u *url.URL) string {
	p := u.Path
	if runtime.GOOS == "windows" {
		if u.Host != "" && u.Host != "localhost" {
			return `\\` + u.Host + filepath.FromSlash(p)
		}
		p = strings.TrimPrefix(p, "/")
	}
	return filepath.FromSlash(p)
}

func openFile(u *url.URL) (*Response, error) {
	p := filePath(u)
	fi, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if fi.IsDir() {
		return dirListing(u, p)
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	r := &Response{URL: u.String(), Status: 200, Header: http.Header{}, Length: fi.Size(), Body: f}
	ext := strings.ToLower(filepath.Ext(p))
	ct := mime.TypeByExtension(ext)
	if ext == ".xht" || ext == ".xhtml" {
		// Windows does not always know these.
		ct = "application/xhtml+xml"
	}
	if ct == "" {
		head := make([]byte, 512)
		n, _ := f.Read(head)
		ct = http.DetectContentType(head[:n])
		f.Seek(0, io.SeekStart)
	}
	r.ContentType, r.Params = parseType(ct)
	return r, nil
}

func dirListing(u *url.URL, p string) (*Response, error) {
	entries, err := os.ReadDir(p)
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir() != entries[j].IsDir() {
			return entries[i].IsDir()
		}
		return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
	})
	var b strings.Builder
	base := u.String()
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	fmt.Fprintf(&b, "<!doctype html><title>Index of %s</title><h1>Index of %s</h1><p><a href=\"../\">Parent folder</a></p><table>", html.EscapeString(p), html.EscapeString(p))
	for _, e := range entries {
		name := e.Name()
		href := url.PathEscape(name)
		size := ""
		if e.IsDir() {
			href += "/"
			name += "/"
		} else if fi, err := e.Info(); err == nil {
			size = fmt.Sprintf("%d bytes", fi.Size())
		}
		fmt.Fprintf(&b, "<tr><td><a href=\"%s\">%s</a></td><td style=\"padding-left:2em;text-align:right\">%s</td></tr>", base+href, html.EscapeString(name), size)
	}
	b.WriteString("</table>")
	body := b.String()
	return &Response{URL: base, Status: 200, Header: http.Header{}, ContentType: "text/html", Params: map[string]string{"charset": "utf-8"},
		Length: int64(len(body)), Body: io.NopCloser(strings.NewReader(body))}, nil
}

// ReadAll reads a response body up to limit bytes and closes it.
func ReadAll(r *Response, limit int64) ([]byte, error) {
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return data, err
	}
	if int64(len(data)) > limit {
		return data[:limit], fmt.Errorf("larger than %d bytes", limit)
	}
	return data, nil
}

// Get loads a resource into memory.
func (c *Client) Get(ctx context.Context, rawURL, referer, accept string, limit int64) (*Response, []byte, error) {
	r, err := c.Open(ctx, Request{URL: rawURL, Referer: referer, Accept: accept})
	if err != nil {
		return nil, nil, err
	}
	data, err := ReadAll(r, limit)
	if err == nil && r.Status >= 400 {
		err = fmt.Errorf("%d %s", r.Status, http.StatusText(r.Status))
	}
	return r, data, err
}

// DecodeText converts text in a charset to UTF-8, see TextCharset. A
// byte order mark wins over the charset and is dropped.
func DecodeText(data []byte, contentType string) string {
	return textenc.Decode(data, TextCharset(data, contentType))
}

// CSSCharset returns the encoding of a style sheet: the charset of the
// response, else that of an @charset rule at its start, else env (that of
// the link or the document), else UTF-8. A byte order mark wins over all
// of them when the sheet is decoded.
func CSSCharset(httpCharset, env string, data []byte) string {
	if httpCharset != "" {
		return httpCharset
	}
	if strings.HasPrefix(string(data), `@charset "`) {
		rest := string(data[10:min(len(data), 60)])
		if i := strings.IndexByte(rest, '"'); i > 0 {
			cs := strings.ToLower(rest[:i])
			if strings.HasPrefix(cs, "utf-16") {
				return "utf-8" // a sheet that says so is not UTF-16
			}
			return cs
		}
	}
	if env != "" {
		return env
	}
	return "utf-8"
}

// DocCharset returns the encoding of a document with the content type
// ct, as the Encoding Standard names it: that of a byte order mark, the
// content type, an XML declaration or a <meta>, else windows-1252 for
// HTML and UTF-8 for XML.
func DocCharset(data []byte, ct string) string {
	if cs := bomCharset(data); cs != "" {
		return cs
	}
	head := data[:min(len(data), 1024)]
	if bytes.HasPrefix(head, []byte("<?xml")) && typeCharset(ct) == "" {
		if m := xmlEncodingRe.FindSubmatch(head); m != nil {
			if cs, ok := textenc.Lookup(string(m[1])); ok {
				return cs
			}
		}
	}
	if _, ok := DeclaredCharset(data, ct); !ok {
		// Without a byte order mark or a charset, XML is UTF-8.
		mt, _, _ := strings.Cut(strings.ToLower(ct), ";")
		if mt = strings.TrimSpace(mt); mt == "text/xml" || mt == "application/xml" || strings.HasSuffix(mt, "+xml") {
			return "UTF-8"
		}
	}
	return TextCharset(data, ct)
}

var xmlEncodingRe = regexp.MustCompile(`^<\?xml[^>]*encoding=["']([-_.a-zA-Z0-9]+)["']`)

// DecodeImage decodes PNG, JPEG, GIF, WebP, BMP and ICO images. Images larger
// than 64 megapixels are refused. An image with an EXIF orientation is an
// *Oriented.
func DecodeImage(data []byte) (img image.Image, err error) {
	defer func() {
		// The decoders are not all hardened against broken files.
		if r := recover(); r != nil {
			img, err = nil, fmt.Errorf("broken image: %v", r)
		}
	}()
	if svg.IsSVG(data) {
		// Drawn at twice its size, to stay sharp on scaled screens.
		return svg.Decode(data, 2)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 64<<20 {
		return nil, errors.New("image too large")
	}
	img, _, err = image.Decode(bytes.NewReader(data))
	if err == nil {
		if o := exifOrientation(data); o > 1 {
			return &Oriented{Image: Orient(img, o), Raw: img, Orientation: o}, nil
		}
	}
	return img, err
}

// IsImageType tells whether a media type is an image this package decodes.
func IsImageType(t string) bool {
	switch t {
	case "image/png", "image/jpeg", "image/jpg", "image/pjpeg", "image/gif", "image/webp", "image/bmp", "image/x-ms-bmp", "image/svg+xml", "image/x-icon", "image/vnd.microsoft.icon":
		return true
	}
	return false
}
