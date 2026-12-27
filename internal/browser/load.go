// Package browser loads pages with their style sheets and images, and
// saves downloads. It has no user interface; the window calls it from
// goroutines and shows the results.
package browser

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"image"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
)

// Limits on what is loaded into memory.
const (
	maxPage  = 32 << 20
	maxSheet = 8 << 20
	maxImage = 24 << 20
	maxFont  = 16 << 20
	maxFrag  = 4 << 20

	// At most this many include-fragments are loaded for a page.
	maxFragments = 16
)

// Result is the outcome of loading a URL: a page to show, a download to
// save, or an error.
type Result struct {
	URL      string // after redirects, with the fragment of the request
	Doc      *engine.Document
	Download *fetch.Response // open; the caller saves or closes it
	Status   int
	Err      error
}

// Load loads a URL and the style sheets and frames of the page. status
// reports progress and may be nil.
func Load(ctx context.Context, c *fetch.Client, req fetch.Request, status func(string)) *Result {
	if status == nil {
		status = func(string) {}
	}
	res := loadPage(ctx, c, req, status)
	if res.Doc != nil && res.Err == nil {
		LoadFrames(ctx, c, res.Doc, status)
	}
	return res
}

// loadPage loads a URL and the style sheets of the page, not its frames.
func loadPage(ctx context.Context, c *fetch.Client, req fetch.Request, status func(string)) *Result {
	frag := ""
	if i := strings.IndexByte(req.URL, '#'); i >= 0 && !strings.HasPrefix(req.URL, "data:") {
		frag = req.URL[i:]
		req.URL = req.URL[:i]
	}
	lower := strings.ToLower(req.URL)
	switch {
	case lower == "about:blank":
		return &Result{URL: "about:blank", Doc: engine.ParseString("", "about:blank")}
	case lower == "about:home" || lower == "about:start":
		return &Result{URL: "about:home", Doc: engine.ParseString(HomePage, "about:home")}
	case strings.HasPrefix(lower, "view-source:"):
		target := req.URL[len("view-source:"):]
		status("Loading " + target)
		r, data, err := c.Get(ctx, target, req.Referer, "", maxPage)
		if err != nil && r == nil {
			return &Result{URL: req.URL, Err: err}
		}
		text := fetch.DecodeText(data, r.Header.Get("Content-Type"))
		page := "<!doctype html><title>Source of " + html.EscapeString(target) + "</title><pre style=\"white-space:pre-wrap;word-wrap:break-word\">" + html.EscapeString(text) + "</pre>"
		return &Result{URL: req.URL, Doc: engine.ParseString(page, target), Status: r.Status}
	case strings.HasPrefix(lower, "javascript:"):
		return &Result{URL: req.URL, Err: errors.New("JavaScript is not supported")}
	case strings.HasPrefix(lower, "mailto:") || strings.HasPrefix(lower, "tel:"):
		return &Result{URL: req.URL, Err: errExternal}
	}
	status("Connecting to " + hostOf(req.URL))
	resp, err := c.Open(ctx, req)
	if err != nil {
		return &Result{URL: req.URL, Err: err}
	}
	res := &Result{URL: resp.URL + frag, Status: resp.Status}
	ct := resp.ContentType
	switch {
	case resp.IsAttachment() && resp.Status < 400:
		res.Download = resp
		return res
	case ct == "text/html" || ct == "application/xhtml+xml" || ct == "" && resp.Status >= 300:
	case ct == "":
		// No type: look at the start. HTML is shown, anything else saved.
		br := bufio.NewReaderSize(resp.Body, 1024)
		head, _ := br.Peek(1024)
		resp.Body = readCloser{br, resp.Body}
		if !looksLikeHTML(head) && resp.Status < 400 {
			res.Download = resp
			return res
		}
	case ct == "application/octet-stream" && resp.Status >= 400:
		// An error page: show it.
	case strings.HasPrefix(ct, "text/") || ct == "application/json" || ct == "application/xml" || ct == "application/javascript" || strings.HasSuffix(ct, "+json") || strings.HasSuffix(ct, "+xml") && ct != "image/svg+xml":
		data, err := fetch.ReadAll(resp, maxPage)
		if err != nil && len(data) == 0 {
			res.Err = err
			return res
		}
		res.Doc = NewDocument(resp.URL, resp.Header.Get("Content-Type"), data)
		return res
	case fetch.IsImageType(ct):
		data, err := fetch.ReadAll(resp, maxImage)
		if err != nil {
			res.Err = err
			return res
		}
		res.Doc = NewDocument(resp.URL, ct, data)
		return res
	default:
		if resp.Status >= 400 {
			resp.Body.Close()
			res.Err = fmt.Errorf("the server answered %d", resp.Status)
			return res
		}
		res.Download = resp
		return res
	}
	data, err := fetch.ReadAll(resp, maxPage)
	if err != nil && len(data) == 0 {
		res.Err = err
		return res
	}
	if resp.Status >= 400 && len(bytes.TrimSpace(data)) == 0 {
		res.Err = fmt.Errorf("the server answered %d %s", resp.Status, http.StatusText(resp.Status))
		return res
	}
	status("Reading " + hostOf(resp.URL))
	header := resp.Header.Get("Content-Type")
	if ct != "text/html" && ct != "application/xhtml+xml" {
		// Untyped, or an error page: read as HTML.
		header = "text/html"
		if cs := resp.Charset(); cs != "" {
			header += "; charset=" + cs
		}
	}
	doc := NewDocument(resp.URL, header, data)
	if doc == nil {
		res.Err = errors.New("the page could not be read")
		return res
	}
	res.Doc = doc
	LoadFragments(ctx, c, doc, status)
	LoadSheets(ctx, c, doc, status)
	return res
}

// xmlEncodingRe finds the encoding in an XML declaration.
var xmlEncodingRe = regexp.MustCompile(`^<\?xml[^>]*encoding=["']([-_.a-zA-Z0-9]+)["']`)

// NewDocument makes the document that shows data loaded from u, sent as
// the Content-Type header: an HTML or XHTML page, plain text or other text
// in a <pre>, or a page with the image. It returns nil for other types.
// The style sheets and frames are still to be loaded.
func NewDocument(u, header string, data []byte) *engine.Document {
	ct, _, _ := mime.ParseMediaType(header)
	ct = strings.ToLower(ct)
	switch {
	case ct == "text/html" || ct == "application/xhtml+xml" || ct == "":
		parse := engine.Parse
		if ct == "application/xhtml+xml" {
			parse = engine.ParseXHTML
			if _, params, _ := mime.ParseMediaType(header); params["charset"] == "" {
				// XML is UTF-8 unless it says otherwise.
				cs := "utf-8"
				if m := xmlEncodingRe.FindSubmatch(data[:min(len(data), 1024)]); m != nil {
					cs = strings.ToLower(string(m[1]))
				}
				header = ct + "; charset=" + cs
			}
		}
		text := fetch.DecodeText(data, header)
		doc, err := parse(strings.NewReader(text), u)
		if err != nil {
			return nil
		}
		doc.Charset = fetch.DocCharset(data, header)
		return doc
	case fetch.IsImageType(ct):
		img, err := fetch.DecodeImage(data)
		page := "<!doctype html><title>" + html.EscapeString(fileTitle(u)) + "</title><body style=\"margin:0;background:#222\"><img style=\"display:block;margin:auto;max-width:100%\" src=\"" + html.EscapeString(u) + "\">"
		doc := engine.ParseString(page, u)
		if err != nil {
			img = nil
		}
		doc.SetImageData(u, img, data)
		doc.ContentType = ct
		return doc
	case strings.HasPrefix(ct, "text/") || ct == "application/json" || ct == "application/xml" || ct == "application/javascript" || strings.HasSuffix(ct, "+json") || strings.HasSuffix(ct, "+xml"):
		json := ct == "application/json" || ct == "text/json" || strings.HasSuffix(ct, "+json")
		if json {
			// JSON is UTF-8, whatever its type says.
			header = ct + "; charset=utf-8"
		}
		text := fetch.DecodeText(data, header)
		page := "<!doctype html><title>" + html.EscapeString(fileTitle(u)) + "</title><pre style=\"white-space:pre-wrap;word-wrap:break-word;margin:8px\">" + html.EscapeString(text) + "</pre>"
		doc := engine.ParseString(page, u)
		doc.ContentType = ct
		doc.Charset = fetch.DocCharset(data, header)
		return doc
	}
	return nil
}

// maxFrames is how many documents of frames are loaded for a page.
const maxFrames = 32

// LoadFrames loads the documents of the frames of a page, and those of
// the frames in them, with their style sheets.
func LoadFrames(ctx context.Context, c *fetch.Client, doc *engine.Document, status func(string)) {
	loaded := 0
	for round := 0; round < 5 && loaded < maxFrames; round++ {
		urls := doc.FrameRequests()
		if len(urls) == 0 || ctx.Err() != nil {
			break
		}
		urls = urls[:min(len(urls), maxFrames-loaded)]
		loaded += len(urls)
		status(fmt.Sprintf("Loading %d frames", len(urls)))
		var mu sync.Mutex
		got := map[string]*engine.Document{}
		LoadFrameDocs(ctx, c, urls, doc.URL, func(u string, d *engine.Document) {
			mu.Lock()
			got[u] = d
			mu.Unlock()
		})
		for _, u := range urls {
			doc.SetFrame(u, got[u])
		}
	}
	// The documents of srcdoc attributes have style sheets of their own.
	LoadSheets(ctx, c, doc, status)
}

// localFrame tells that u is a local file in a page from elsewhere, which
// does not show it.
func localFrame(u, referer string) bool {
	return strings.HasPrefix(strings.ToLower(u), "file:") && !strings.HasPrefix(strings.ToLower(referer), "file:")
}

// LoadFrameDocs loads the documents of frames, a few at a time, with
// their style sheets but not their frames, and calls got for each one
// (nil for a failure) from the loading goroutines.
func LoadFrameDocs(ctx context.Context, c *fetch.Client, urls []string, referer string, got func(u string, doc *engine.Document)) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for _, u := range urls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil || localFrame(u, referer) {
				got(u, nil)
				return
			}
			r := loadPage(ctx, c, fetch.Request{URL: u, Referer: referer}, func(string) {})
			if r.Download != nil {
				r.Download.Body.Close()
			}
			got(u, r.Doc)
		}()
	}
	wg.Wait()
}

type readCloser struct {
	io.Reader
	io.Closer
}

var errExternal = errors.New("this link opens another program")

// IsExternal tells that the error means the URL belongs to another program.
func IsExternal(err error) bool { return errors.Is(err, errExternal) }

func looksLikeHTML(data []byte) bool {
	head := strings.ToLower(string(data[:min(len(data), 1024)]))
	return strings.Contains(head, "<html") || strings.Contains(head, "<!doctype") || strings.Contains(head, "<head") || strings.Contains(head, "<body") || strings.Contains(head, "<p")
}

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return p.Host
	}
	return u
}

func fileTitle(u string) string {
	if p, err := url.Parse(u); err == nil {
		if i := strings.LastIndexByte(strings.TrimRight(p.Path, "/"), '/'); i >= 0 {
			if n := strings.TrimRight(p.Path, "/")[i+1:]; n != "" {
				return n
			}
		}
		return p.Host
	}
	return u
}

// LoadSheets loads the style sheets of a document, and the sheets they
// import, a few at a time.
func LoadSheets(ctx context.Context, c *fetch.Client, doc *engine.Document, status func(string)) {
	for round := 0; round < 8; round++ {
		urls := doc.SheetRequests()
		if len(urls) == 0 || ctx.Err() != nil {
			return
		}
		status(fmt.Sprintf("Loading %d style sheets", len(urls)))
		type res struct {
			u    string
			text string
			ok   bool
		}
		var mu sync.Mutex
		var out []res
		FetchSheets(ctx, c, doc, urls, func(u, text string, ok bool) {
			mu.Lock()
			out = append(out, res{u, text, ok})
			mu.Unlock()
		})
		for _, r := range out {
			doc.SetSheet(r.u, r.text, r.ok)
		}
	}
}

// FetchSheets loads style sheets of a document and hands each to got, from
// other goroutines; it returns when all are there. It reads doc only
// before it starts.
func FetchSheets(ctx context.Context, c *fetch.Client, doc *engine.Document, urls []string, got func(u, text string, ok bool)) {
	quirks := doc.Quirks()
	charsets := make([]string, len(urls))
	for i, u := range urls {
		charsets[i] = doc.SheetCharset(u)
	}
	referer := doc.URL
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, u := range urls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r, data, err := getResource(ctx, c, u, referer, "text/css,*/*;q=0.1", false, maxSheet)
			if err != nil || r == nil {
				got(u, "", false)
				return
			}
			// Outside quirks mode only a sheet sent as CSS counts.
			if r.ContentType != "" && r.ContentType != "text/css" && !quirks {
				got(u, "", false)
				return
			}
			got(u, fetch.DecodeText(data, "text/css; charset="+fetch.CSSCharset(r.Charset(), charsets[i], data)), true)
		}()
	}
	wg.Wait()
}

// LoadFragments loads the include-fragment elements of a page, which a
// script would load after the page is shown (GitHub's release assets,
// for one), and puts their HTML in place. A fragment that brings more of
// them is followed for a few rounds, up to maxFragments in all.
func LoadFragments(ctx context.Context, c *fetch.Client, doc *engine.Document, status func(string)) {
	loaded := 0
	for round := 0; round < 3 && loaded < maxFragments; round++ {
		frags := doc.FragmentRequests()
		if len(frags) == 0 || ctx.Err() != nil {
			return
		}
		frags = frags[:min(len(frags), maxFragments-loaded)]
		loaded += len(frags)
		status(fmt.Sprintf("Loading %d parts of the page", len(frags)))
		type res struct {
			text string
			ok   bool
		}
		out := make([]res, len(frags))
		var wg sync.WaitGroup
		sem := make(chan struct{}, 6)
		for i, f := range frags {
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				accept := f.Accept
				if accept == "" {
					accept = "text/html"
				}
				r, data, err := c.Get(ctx, f.URL, doc.URL, accept, maxFrag)
				if err != nil || r == nil || (r.ContentType != "" && r.ContentType != "text/html" && !strings.HasSuffix(r.ContentType, "+html")) {
					return
				}
				out[i] = res{text: fetch.DecodeText(data, r.Header.Get("Content-Type")), ok: true}
			}()
		}
		wg.Wait()
		for i, f := range frags {
			doc.SetFragment(f, out[i].text, out[i].ok)
		}
	}
}

// LoadImages loads images, a few at a time, and calls got for each one
// (nil for a failure) with the file it was decoded from, from the loading
// goroutines.
func LoadImages(ctx context.Context, c *fetch.Client, urls []string, referer string, got func(u string, img image.Image, data []byte)) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, u := range urls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			_, data, err := getResource(ctx, c, u, referer, "image/webp,image/png,image/jpeg,image/gif,image/*;q=0.8,*/*;q=0.5", false, maxImage)
			if err != nil {
				got(u, nil, nil)
				return
			}
			img, err := fetch.DecodeImage(data)
			if err != nil {
				got(u, nil, nil)
				return
			}
			got(u, img, data)
		}()
	}
	wg.Wait()
}

// LoadFonts loads the font files of @font-face rules, a few at a time,
// and calls got for each one (nil for a failure) from the loading
// goroutines. The data is checked when the document gets it.
func LoadFonts(ctx context.Context, c *fetch.Client, urls []string, referer string, got func(u string, data []byte)) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for _, u := range urls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				got(u, nil)
				return
			}
			r, data, err := getResource(ctx, c, u, referer, "font/woff2;q=1.0,font/woff;q=0.9,*/*;q=0.5", true, maxFont)
			if err != nil || r == nil {
				got(u, nil)
				return
			}
			got(u, data)
		}()
	}
	wg.Wait()
}

// EncodeForm builds the URL or the body of a form submission.
func EncodeForm(pairs [][2]string) string {
	v := make([]string, 0, len(pairs))
	for _, p := range pairs {
		v = append(v, url.QueryEscape(p[0])+"="+url.QueryEscape(p[1]))
	}
	return strings.Join(v, "&")
}
