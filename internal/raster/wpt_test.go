package raster

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"net/url"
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
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/wpt"
	"golang.org/x/image/font/opentype"
)

// wptHost is where the reftests are, as their URLs go: the main origin
// of wptServer, set by wptCheckout.
var wptHost = "http://web-platform.test/"

// wptServer serves the checkout for what a reftest loads from the other
// origins of the suite, or through its templates, pipes and handlers; the
// plain files of the main origin are read from the checkout. wptClient
// loads from it, with CORS.
var (
	wptServerOnce sync.Once
	wptServer     *wpt.Server
	wptClient     *fetch.Client
)

// wptDirs are checked out for every suite, next to the suite's own.
var wptDirs = []string{"css/support", "css/reference", "fonts", "images"}

// wptSuiteDirs are the directories outside a suite that its tests use.
var wptSuiteDirs = map[string][]string{
	"html/rendering":   {"common", "css/css-sizing/aspect-ratio/support"},
	"css/css-grid":     {"quirks/reference"},
	"css/css-overflow": {"css/css-images/support"},
}

// Tests with these flags need a feature that a reftest cannot check here:
// user interaction, paged media, script, animation or a server.
var wptSkipFlags = []string{"interact", "paged", "dom", "animated", "userstyle", "http", "history", "scroll"}

// TestWPTCSS2 runs the CSS 2.1 reftests, see runWPT.
func TestWPTCSS2(t *testing.T) {
	runWPT(t, "css/CSS2", "testdata/wpt-css2-fail.txt")
}

// TestWPTSelectors runs the reftests of css/selectors, see runWPT.
func TestWPTSelectors(t *testing.T) {
	runWPT(t, "css/selectors", "testdata/wpt-selectors-fail.txt")
}

// TestWPTBackgrounds runs the reftests of css/css-backgrounds, see runWPT.
func TestWPTBackgrounds(t *testing.T) {
	runWPT(t, "css/css-backgrounds", "testdata/wpt-backgrounds-fail.txt")
}

// TestWPTBorders runs the reftests of css/css-borders, see runWPT.
func TestWPTBorders(t *testing.T) {
	runWPT(t, "css/css-borders", "testdata/wpt-borders-fail.txt")
}

// TestWPTFlexbox runs the reftests of css/css-flexbox, see runWPT.
func TestWPTFlexbox(t *testing.T) {
	runWPT(t, "css/css-flexbox", "testdata/wpt-flexbox-fail.txt")
}

// TestWPTText runs the reftests of css/css-text, see runWPT.
func TestWPTText(t *testing.T) {
	runWPT(t, "css/css-text", "testdata/wpt-text-fail.txt")
}

// TestWPTTextDecor runs the reftests of css/css-text-decor, see runWPT.
func TestWPTTextDecor(t *testing.T) {
	runWPT(t, "css/css-text-decor", "testdata/wpt-text-decor-fail.txt")
}

// TestWPTRuby runs the reftests of css/css-ruby, see runWPT.
func TestWPTRuby(t *testing.T) {
	runWPT(t, "css/css-ruby", "testdata/wpt-ruby-fail.txt")
}

// TestWPTValues runs the reftests of css/css-values, see runWPT.
func TestWPTValues(t *testing.T) {
	runWPT(t, "css/css-values", "testdata/wpt-values-fail.txt")
}

// TestWPTColor runs the reftests of css/css-color, see runWPT.
func TestWPTColor(t *testing.T) {
	runWPT(t, "css/css-color", "testdata/wpt-color-fail.txt")
}

// TestWPTBox runs the reftests of css/css-box, see runWPT.
func TestWPTBox(t *testing.T) {
	runWPT(t, "css/css-box", "testdata/wpt-box-fail.txt")
}

// TestWPTSizing runs the reftests of css/css-sizing, see runWPT.
func TestWPTSizing(t *testing.T) {
	runWPT(t, "css/css-sizing", "testdata/wpt-sizing-fail.txt")
}

// TestWPTPosition runs the reftests of css/css-position, see runWPT.
func TestWPTPosition(t *testing.T) {
	runWPT(t, "css/css-position", "testdata/wpt-position-fail.txt")
}

// TestWPTTables runs the reftests of css/css-tables, see runWPT.
func TestWPTTables(t *testing.T) {
	runWPT(t, "css/css-tables", "testdata/wpt-tables-fail.txt")
}

// TestWPTLists runs the reftests of css/css-lists, see runWPT.
func TestWPTLists(t *testing.T) {
	runWPT(t, "css/css-lists", "testdata/wpt-lists-fail.txt")
}

// TestWPTOverflow runs the reftests of css/css-overflow, see runWPT.
func TestWPTOverflow(t *testing.T) {
	runWPT(t, "css/css-overflow", "testdata/wpt-overflow-fail.txt")
}

// TestWPTDisplay runs the reftests of css/css-display, see runWPT.
func TestWPTDisplay(t *testing.T) {
	runWPT(t, "css/css-display", "testdata/wpt-display-fail.txt")
}

// TestWPTGrid runs the reftests of css/css-grid, see runWPT.
func TestWPTGrid(t *testing.T) {
	runWPT(t, "css/css-grid", "testdata/wpt-grid-fail.txt")
}

// TestWPTFonts runs the reftests of css/css-fonts, see runWPT.
func TestWPTFonts(t *testing.T) {
	runWPT(t, "css/css-fonts", "testdata/wpt-fonts-fail.txt")
}

// TestWPTHTMLRendering runs the reftests of html/rendering, see runWPT.
func TestWPTHTMLRendering(t *testing.T) {
	runWPT(t, "html/rendering", "testdata/wpt-html-rendering-fail.txt")
}

// TestWPTMulticol runs the reftests of css/css-multicol, see runWPT.
func TestWPTMulticol(t *testing.T) {
	runWPT(t, "css/css-multicol", "testdata/wpt-multicol-fail.txt")
}

// TestWPTConditional runs the reftests of css/css-conditional, see runWPT.
func TestWPTConditional(t *testing.T) {
	runWPT(t, "css/css-conditional", "testdata/wpt-conditional-fail.txt")
}

// TestWPTCascade runs the reftests of css/css-cascade, see runWPT.
func TestWPTCascade(t *testing.T) {
	runWPT(t, "css/css-cascade", "testdata/wpt-cascade-fail.txt")
}

// TestWPTImages runs the reftests of css/css-images, see runWPT.
func TestWPTImages(t *testing.T) {
	runWPT(t, "css/css-images", "testdata/wpt-images-fail.txt")
}

// TestWPTFilterEffects runs the reftests of css/filter-effects, see runWPT.
func TestWPTFilterEffects(t *testing.T) {
	runWPT(t, "css/filter-effects", "testdata/wpt-filter-effects-fail.txt")
}

// TestWPTMasking runs the reftests of css/css-masking, see runWPT.
func TestWPTMasking(t *testing.T) {
	runWPT(t, "css/css-masking", "testdata/wpt-masking-fail.txt")
}

// TestWPTCompositing runs the reftests of css/compositing, see runWPT.
func TestWPTCompositing(t *testing.T) {
	runWPT(t, "css/compositing", "testdata/wpt-compositing-fail.txt")
}

// TestWPTSVG runs the reftests of svg, see runWPT.
func TestWPTSVG(t *testing.T) {
	runWPT(t, "svg", "testdata/wpt-svg-fail.txt")
}

// TestWPTWritingModes runs the reftests of css/css-writing-modes, see runWPT.
func TestWPTWritingModes(t *testing.T) {
	runWPT(t, "css/css-writing-modes", "testdata/wpt-writing-modes-fail.txt")
}

// TestWPTAnimations runs the reftests of css/css-animations, see runWPT.
func TestWPTAnimations(t *testing.T) {
	runWPT(t, "css/css-animations", "testdata/wpt-animations-fail.txt")
}

// TestWPTViewport runs the reftests of css/css-viewport, see runWPT.
func TestWPTViewport(t *testing.T) {
	runWPT(t, "css/css-viewport", "testdata/wpt-viewport-fail.txt")
}

// TestWPTTransforms runs the reftests of css/css-transforms, see runWPT.
func TestWPTTransforms(t *testing.T) {
	runWPT(t, "css/css-transforms", "testdata/wpt-transforms-fail.txt")
}

// TestWPTGaps runs the reftests of css/css-gaps, see runWPT.
func TestWPTGaps(t *testing.T) {
	runWPT(t, "css/css-gaps", "testdata/wpt-gaps-fail.txt")
}

// TestWPTInline runs the reftests of css/css-inline, see runWPT.
func TestWPTInline(t *testing.T) {
	runWPT(t, "css/css-inline", "testdata/wpt-inline-fail.txt")
}

// TestWPTBreak runs the reftests of css/css-break, see runWPT.
func TestWPTBreak(t *testing.T) {
	runWPT(t, "css/css-break", "testdata/wpt-break-fail.txt")
}

// TestWPTShapes runs the reftests of css/css-shapes, see runWPT.
func TestWPTShapes(t *testing.T) {
	runWPT(t, "css/css-shapes", "testdata/wpt-shapes-fail.txt")
}

// TestWPTMotion runs the reftests of css/motion, see runWPT.
func TestWPTMotion(t *testing.T) {
	runWPT(t, "css/motion", "testdata/wpt-motion-fail.txt")
}

// TestWPTCounterStyles runs the reftests of css/css-counter-styles, see runWPT.
func TestWPTCounterStyles(t *testing.T) {
	runWPT(t, "css/css-counter-styles", "testdata/wpt-counter-styles-fail.txt")
}

// TestWPTWOFF2 runs the reftests of css/WOFF2, see runWPT.
func TestWPTWOFF2(t *testing.T) {
	runWPT(t, "css/WOFF2", "testdata/wpt-woff2-fail.txt")
}

// TestWPTContent runs the reftests of css/css-content, see runWPT.
func TestWPTContent(t *testing.T) {
	runWPT(t, "css/css-content", "testdata/wpt-content-fail.txt")
}

// TestWPTUI runs the reftests of css/css-ui, see runWPT.
func TestWPTUI(t *testing.T) {
	runWPT(t, "css/css-ui", "testdata/wpt-ui-fail.txt")
}

// TestWPTAlign runs the reftests of css/css-align, see runWPT.
func TestWPTAlign(t *testing.T) {
	runWPT(t, "css/css-align", "testdata/wpt-align-fail.txt")
}

// TestWPTNesting runs the reftests of css/css-nesting, see runWPT.
func TestWPTNesting(t *testing.T) {
	runWPT(t, "css/css-nesting", "testdata/wpt-nesting-fail.txt")
}

// TestWPTVariables runs the reftests of css/css-variables, see runWPT.
func TestWPTVariables(t *testing.T) {
	runWPT(t, "css/css-variables", "testdata/wpt-variables-fail.txt")
}

// TestWPTMediaQueries runs the reftests of css/mediaqueries, see runWPT.
func TestWPTMediaQueries(t *testing.T) {
	runWPT(t, "css/mediaqueries", "testdata/wpt-mediaqueries-fail.txt")
}

// TestWPTLogical runs the reftests of css/css-logical, see runWPT.
func TestWPTLogical(t *testing.T) {
	runWPT(t, "css/css-logical", "testdata/wpt-logical-fail.txt")
}

// TestWPTContain runs the reftests of css/css-contain, see runWPT.
func TestWPTContain(t *testing.T) {
	runWPT(t, "css/css-contain", "testdata/wpt-contain-fail.txt")
}

// TestWPTPseudo runs the reftests of css/css-pseudo, see runWPT.
func TestWPTPseudo(t *testing.T) {
	runWPT(t, "css/css-pseudo", "testdata/wpt-pseudo-fail.txt")
}

// TestWPTShadow runs the reftests of css/css-shadow (CSS Scoping and
// CSS Shadow Parts), see runWPT.
func TestWPTShadow(t *testing.T) {
	runWPT(t, "css/css-shadow", "testdata/wpt-shadow-fail.txt")
}

// runWPT renders each reftest under dir and its reference and compares
// them. The tests that fail are listed in the file fails; the test fails
// when another one fails, and logs the listed ones that pass.
// WEB4WIN_WPT_UPDATE=1 rewrites the list, WEB4WIN_WPT=dir uses a checkout
// of the Web Platform Tests instead of downloading one, WEB4WIN_WPT_RUN=re
// runs only the tests whose path matches, and with WEB4WIN_PNG=dir the
// failures are saved as images.
func runWPT(t *testing.T, dir, wptFails string) {
	if testing.Short() {
		t.Skip("the Web Platform Tests are not run in short mode")
	}
	root := wptCheckout(t, dir)
	ahem, err := os.ReadFile(filepath.Join(root, "fonts", "Ahem.ttf"))
	if err != nil {
		t.Fatal(err)
	}
	ahemFont, err := opentype.Parse(ahem)
	if err != nil {
		t.Fatal(err)
	}
	// The CSSTest fonts are installed, as the tests that use them ask.
	installed := &Fonts{}
	csstest, _ := filepath.Glob(filepath.Join(root, "fonts", "CSSTest", "*.ttf"))
	for _, p := range csstest {
		b, err := os.ReadFile(p)
		if err == nil {
			err = installed.Install(b)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	newFonts := func() *Fonts {
		return &Fonts{Extra: map[string]*opentype.Font{"ahem": ahemFont}, Aliased: true, families: installed.families}
	}
	// A Fonts is not safe for concurrent use: each worker has its own.
	pool := make(chan *Fonts, runtime.GOMAXPROCS(0))
	for range cap(pool) {
		pool <- newFonts()
	}

	var filter *regexp.Regexp
	if re := os.Getenv("WEB4WIN_WPT_RUN"); re != "" {
		filter = regexp.MustCompile(re)
	}
	tests := wptTests(t, root, dir, filter)
	out := os.Getenv("WEB4WIN_PNG")

	results := make([]string, len(tests)) // "" when passed, else the reason
	var wg sync.WaitGroup
	for i, tc := range tests {
		wg.Add(1)
		fonts := <-pool
		go func() {
			defer wg.Done()
			done := make(chan string, 1)
			go func() {
				defer func() {
					if r := recover(); r != nil {
						done <- fmt.Sprintf("panic: %v", r)
					}
				}()
				done <- tc.run(root, fonts, out)
			}()
			select {
			case r := <-done:
				results[i] = r
				pool <- fonts
			case <-time.After(20 * time.Second):
				// The fonts stay with the test that hangs.
				results[i] = "timeout"
				pool <- newFonts()
			}
		}()
	}
	wg.Wait()

	known := map[string]bool{}
	if b, err := os.ReadFile(wptFails); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
				known[l] = true
			}
		}
	}
	var fails, newFails, fixed []string
	for i, tc := range tests {
		if results[i] == "" {
			if known[tc.path] {
				fixed = append(fixed, tc.path)
			}
			continue
		}
		fails = append(fails, tc.path)
		if !known[tc.path] {
			newFails = append(newFails, tc.path+": "+results[i])
		}
	}
	t.Logf("%d of %d tests pass", len(tests)-len(fails), len(tests))
	if os.Getenv("WEB4WIN_WPT_UPDATE") != "" {
		if filter != nil {
			t.Fatal("WEB4WIN_WPT_UPDATE with WEB4WIN_WPT_RUN would drop the other tests from the list")
		}
		var b bytes.Buffer
		fmt.Fprintf(&b, "# The reftests of %s in the Web Platform Tests that fail, see runWPT.\n", dir)
		for _, f := range fails {
			b.WriteString(f + "\n")
		}
		if err := os.WriteFile(wptFails, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if len(fixed) > 0 {
		t.Logf("%d listed tests pass now, run with WEB4WIN_WPT_UPDATE=1 to update the list:\n%s", len(fixed), strings.Join(fixed, "\n"))
	}
	if len(newFails) > 0 {
		t.Errorf("%d tests fail that are not listed:\n%s", len(newFails), strings.Join(newFails, "\n"))
	}
}

// wptCheckout returns the directory of the Web Platform Tests with the
// directories of a suite, see wpt.Checkout.
func wptCheckout(t *testing.T, suite string) string {
	root := wpt.Checkout(t, append(append([]string{suite}, wptDirs...), wptSuiteDirs[suite]...)...)
	wptServerOnce.Do(func() {
		srv, err := wpt.NewServer(root)
		if err != nil {
			t.Fatal(err)
		}
		srv.Handlers = wptPy
		wptServer, wptClient = srv, srv.Client()
		wptHost = srv.URL("")
	})
	return root
}

// wptPy stands in for the .py handlers that the reftests use, written in
// Go.
var wptPy = map[string]http.HandlerFunc{
	// The green image (or Ahem) when the request has the cookie it
	// expects, else the red one (or nothing), with CORS headers.
	"/css/css-values/urls/support/cross-origin-credentials.py": func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		k, _ := r.Cookie(q.Get("cookie"))
		passes := (k != nil && k.Value == "1") == (q.Get("expect") == "cookie")
		w.Header().Set("Cache-Control", "no-store")
		if q.Get("acao") == "origin" {
			w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		} else {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		file := "css/support/1x1-red.png"
		if passes {
			file = "css/support/1x1-green.png"
		}
		ct := "image/png"
		if q.Get("kind") == "font" {
			if !passes {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			file, ct = "fonts/Ahem.ttf", "font/ttf"
		}
		b, _ := os.ReadFile(filepath.Join(wptServer.Root, filepath.FromSlash(file)))
		w.Header().Set("Content-Type", ct)
		w.Write(b)
	},
}

// wptLocal tells whether the file at u can be read from the checkout as
// the server sends it: one of the main origin without templates, pipes or
// a handler.
func wptLocal(u string) bool {
	if !strings.HasPrefix(u, wptHost) {
		return false
	}
	p, q, _ := strings.Cut(strings.TrimPrefix(u, wptHost), "?")
	p, _, _ = strings.Cut(p, "#")
	return !strings.Contains(q, "pipe=") && !strings.Contains(pathpkg.Base(p), ".sub.") && !strings.HasSuffix(p, ".py")
}

// wptGet loads a resource from wptServer for a document at referer, as
// the browser loads one of its kind ("image", "font" or "sheet"), with
// the CORS settings of the key (see engine.SplitRequest). It returns nil
// when the load fails, and the media type of the response.
func wptGet(key, referer, kind string) ([]byte, string) {
	u, cors := engine.SplitRequest(key)
	req := fetch.Request{URL: u, Referer: referer, Origin: fetch.Origin(referer), Mode: fetch.ModeNoCORS, Credentials: fetch.CredentialsSameOrigin}
	if cors != "" || kind == "font" {
		req.Mode = fetch.ModeCORS
	}
	if cors == "use-credentials" {
		req.Credentials = fetch.CredentialsInclude
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, err := wptClient.Fetch(ctx, req)
	if err != nil {
		return nil, ""
	}
	b, err := fetch.ReadAll(r, 32<<20)
	status := r.Status
	if r.Type == fetch.TypeOpaque {
		status = r.InternalStatus
	}
	if err != nil || status >= 400 {
		return nil, ""
	}
	return b, r.ContentType
}

type wptTest struct {
	path     string // relative to the checkout, with slashes
	refs     []string
	mismatch []bool
	maxDiff  int // the fuzzy allowance: per channel, and in pixels
	maxCount int
}

var (
	wptLinkRe  = regexp.MustCompile(`(?is)<(?:[a-z]+:)?link\b[^>]*>`)
	wptRelRe   = regexp.MustCompile(`(?is)\brel\s*=\s*["']?(match|mismatch)\b`)
	wptHrefRe  = regexp.MustCompile(`(?is)\bhref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	wptFlagsRe = regexp.MustCompile(`(?is)<(?:[a-z]+:)?meta\s+name=["']flags["']\s+content=["']([^"']*)["']`)
	wptFuzzyRe = regexp.MustCompile(`(?is)<(?:[a-z]+:)?meta\s+name=(?:"fuzzy"|'fuzzy'|fuzzy)\s+content=(?:"([^"]*)"|'([^']*)'|([^\s>]*))`)
	wptRangeRe = regexp.MustCompile(`(?:(maxDifference|totalPixels)\s*=\s*)?(\d+)(?:\s*-\s*(\d+))?`)
)

// wptRefRe matches the names of reference files, as WPT tells them apart.
var wptRefRe = regexp.MustCompile(`(^|[-_])(not)?ref([-_]|$)`)

// wptTests lists the reftests under dir that can run here.
func wptTests(t *testing.T, root, dir string, filter *regexp.Regexp) []wptTest {
	var tests []wptTest
	err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "support", "reference", "reftest", "generate", "tools":
				return filepath.SkipDir
			}
			return nil
		}
		switch pathpkg.Ext(d.Name()) {
		case ".xht", ".html", ".htm", ".xhtml", ".svg":
		default:
			return nil
		}
		// References are not tests, though some link to a reference of
		// their own.
		if wptRefRe.MatchString(strings.TrimSuffix(d.Name(), pathpkg.Ext(d.Name()))) {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if filter != nil && !filter.MatchString(rel) {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		src := string(b)
		if strings.Contains(strings.ToLower(src), "<script") {
			return nil
		}
		if m := wptFlagsRe.FindStringSubmatch(src); m != nil {
			for _, f := range strings.Fields(m[1]) {
				if slices.Contains(wptSkipFlags, f) {
					return nil
				}
			}
		}
		tc := wptTest{path: rel}
		for _, l := range wptLinkRe.FindAllString(src, -1) {
			rm := wptRelRe.FindStringSubmatch(l)
			hm := wptHrefRe.FindStringSubmatch(l)
			if rm == nil || hm == nil {
				continue
			}
			href := strings.TrimSpace(hm[1] + hm[2] + hm[3])
			ref, err := url.Parse(href)
			if err != nil {
				continue
			}
			base, _ := url.Parse(wptHost + rel)
			tc.refs = append(tc.refs, strings.TrimPrefix(base.ResolveReference(ref).String(), wptHost))
			tc.mismatch = append(tc.mismatch, strings.EqualFold(rm[1], "mismatch"))
		}
		if len(tc.refs) == 0 {
			return nil
		}
		if m := wptFuzzyRe.FindStringSubmatch(src); m != nil {
			// The ranges are named, or the maximum difference and the
			// number of pixels in that order; a reference URL may come
			// first.
			fz := m[1] + m[2] + m[3]
			if i := strings.LastIndexByte(fz, ':'); i >= 0 {
				fz = fz[i+1:]
			}
			for i, r := range wptRangeRe.FindAllStringSubmatch(fz, -1) {
				n, _ := strconv.Atoi(r[2])
				if r[3] != "" {
					n, _ = strconv.Atoi(r[3])
				}
				if r[1] == "maxDifference" || r[1] == "" && i == 0 {
					tc.maxDiff = n
				} else {
					tc.maxCount = n
				}
			}
		}
		tests = append(tests, tc)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tests
}

// run renders the test and its references and returns why it fails, or
// "" when it passes. As in wptrunner, the references are alternatives: it
// passes when it looks like one of the match references or unlike one of
// the mismatch references.
func (tc wptTest) run(root string, fonts *Fonts, out string) string {
	got, err := wptRender(root, tc.path, fonts)
	if err != nil {
		return err.Error()
	}
	var why string
	for i, ref := range tc.refs {
		want, err := wptRender(root, ref, fonts)
		if err != nil {
			if why == "" {
				why = ref + ": " + err.Error()
			}
			continue
		}
		n := wptDiff(got, want, tc.maxDiff)
		same := n <= tc.maxCount
		if same != tc.mismatch[i] {
			return ""
		}
		if why != "" {
			continue
		}
		if out != "" {
			name := strings.NewReplacer("/", "_").Replace(tc.path)
			savePNG(filepath.Join(out, name+".png"), got)
			savePNG(filepath.Join(out, name+"-ref.png"), want)
		}
		if tc.mismatch[i] {
			why = "looks like the mismatch reference " + ref
		} else {
			why = fmt.Sprintf("%d pixels differ from %s", n, ref)
		}
	}
	return why
}

// wptDiff counts the pixels whose channels differ by more than max.
func wptDiff(a, b *image.RGBA, max int) int {
	n := 0
	for i := 0; i < len(a.Pix); i += 4 {
		for c := range 3 {
			d := int(a.Pix[i+c]) - int(b.Pix[i+c])
			if d > max || d < -max {
				n++
				break
			}
		}
	}
	return n
}

// wptRender renders a file of the checkout in an 800x600 viewport, with
// the style sheets and images it refers to.
func wptRender(root, rel string, fonts *Fonts) (*image.RGBA, error) {
	const w, h = 800, 600
	if rel == "about:blank" {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
		return img, nil
	}
	docURL := wptHost + rel
	var doc *engine.Document
	// read loads what the document asks for, by its key and kind (see
	// wptGet); a plain file of the main origin is read from the checkout.
	read := func(key, kind string) []byte {
		u, _ := engine.SplitRequest(key)
		if strings.HasPrefix(u, "data:") {
			return openData(u)
		}
		if !wptLocal(u) {
			if !strings.HasPrefix(u, "http:") {
				return nil
			}
			b, ct := wptGet(key, docURL, kind)
			if kind == "sheet" && ct != "text/css" && !(doc != nil && doc.Quirks()) {
				return nil // only a sheet sent as CSS counts
			}
			return b
		}
		p, err := url.PathUnescape(strings.TrimPrefix(u, wptHost))
		if err != nil {
			return nil
		}
		if i := strings.IndexAny(p, "?#"); i >= 0 {
			p = p[:i]
		}
		b, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(pathpkg.Clean("/"+p))))
		return b
	}
	src := read(docURL, "document")
	if src == nil {
		return nil, fmt.Errorf("%s not found", rel)
	}
	parse := engine.Parse
	if ext := pathpkg.Ext(rel); ext == ".xht" || ext == ".xhtml" || ext == ".svg" {
		parse = engine.ParseXHTML
	}
	// A UTF-8 byte order mark is not text, as when the browser decodes it.
	var err error
	doc, err = parse(bytes.NewReader(bytes.TrimPrefix(src, []byte("\xef\xbb\xbf"))), docURL)
	if err != nil {
		return nil, err
	}
	ct := "text/html"
	if ext := pathpkg.Ext(rel); ext == ".xht" || ext == ".xhtml" || ext == ".svg" {
		ct = "application/xhtml+xml"
	}
	doc.Charset = fetch.DocCharset(src, ct)
	var page *engine.Page
	// The frames are loaded first; an <object> whose data is no image
	// asks for a document only after its image failed, so then the
	// resources are loaded once more.
	for range 2 {
		for range 5 {
			urls := doc.FrameRequests()
			if len(urls) == 0 {
				break
			}
			for _, u := range urls {
				doc.SetFrame(u, wptFrame(root, u))
			}
		}
		page = wptResources(root, doc, read, fonts, w, h)
		if len(doc.FrameRequests()) == 0 {
			break
		}
	}
	return Paint(page, w, h, 0), nil
}

// wptResources loads the style sheets, fonts and images of a document
// and its frames from the checkout, as it asks for them, and renders it.
func wptResources(root string, doc *engine.Document, read func(key, kind string) []byte, fonts *Fonts, w, h float64) *engine.Page {
	for range 4 {
		urls := doc.SheetRequests()
		if len(urls) == 0 {
			break
		}
		for _, u := range urls {
			b := read(u, "sheet")
			if !doc.Quirks() && !isCSSFile(root, u) {
				b = nil
			}
			text := fetch.DecodeText(b, "text/css; charset="+fetch.CSSCharset("", doc.SheetCharset(u), b))
			doc.SetSheet(u, text, b != nil)
		}
	}
	page := doc.Render(fonts, w, h, 1)
	// The test is taken when the fonts it uses are loaded, or failed: a
	// source that fails makes the next one wanted.
	for range 8 {
		urls := doc.FontRequests()
		if len(urls) == 0 {
			break
		}
		for _, u := range urls {
			doc.SetFont(u, read(u, "font"))
		}
		page = doc.Render(fonts, w, h, 1)
	}
	for range 3 {
		urls := doc.ImageRequests()
		if len(urls) == 0 {
			break
		}
		for _, u := range urls {
			var m image.Image
			b := read(u, "image")
			if b != nil {
				m, _ = fetch.DecodeImage(b)
			}
			doc.SetImageData(u, m, b)
		}
		page = doc.Render(fonts, w, h, 1)
	}
	return page
}

// wptFrame returns the document of a frame at u, as the server of the
// test suite sends it, or nil.
func wptFrame(root, u string) *engine.Document {
	if strings.HasPrefix(u, "data:") {
		r, err := fetch.New().Open(context.Background(), fetch.Request{URL: u})
		if err != nil {
			return nil
		}
		defer r.Body.Close()
		data, _ := io.ReadAll(r.Body)
		return browser.NewDocument(u, r.Header.Get("Content-Type"), data)
	}
	if !wptLocal(u) {
		if !strings.HasPrefix(u, "http:") {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		r, err := wptClient.Open(ctx, fetch.Request{URL: u})
		if err != nil {
			return nil
		}
		data, err := fetch.ReadAll(r, 32<<20)
		if err != nil || r.Status >= 400 {
			return nil
		}
		return browser.NewDocument(r.URL, r.Header.Get("Content-Type"), data)
	}
	p, err := url.PathUnescape(strings.TrimPrefix(u, wptHost))
	if err != nil {
		return nil
	}
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	f := filepath.Join(root, filepath.FromSlash(pathpkg.Clean("/"+p)))
	data, err := os.ReadFile(f)
	if err != nil {
		return nil
	}
	return browser.NewDocument(u, wptContentType(f), data)
}

// wptContentType is the Content-Type that the server of the test suite
// sends file f with: from the .headers file next to it, else by its
// extension.
func wptContentType(f string) string {
	if h, err := os.ReadFile(f + ".headers"); err == nil {
		for _, line := range strings.Split(string(h), "\n") {
			if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "content-type") {
				return strings.TrimSpace(v)
			}
		}
	}
	switch strings.ToLower(pathpkg.Ext(f)) {
	case ".html", ".htm":
		return "text/html"
	case ".xht", ".xhtml", ".xml":
		return "application/xhtml+xml"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".css":
		return "text/css"
	case ".txt":
		return "text/plain"
	}
	return "application/octet-stream"
}

// isCSSFile reports whether the server of the test suite sends the file
// at u as text/css: by its extension, or the .headers file next to it.
func isCSSFile(root, u string) bool {
	u, _ = engine.SplitRequest(u)
	if !wptLocal(u) {
		return true
	}
	p, _ := url.PathUnescape(strings.TrimPrefix(u, wptHost))
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	f := filepath.Join(root, filepath.FromSlash(pathpkg.Clean("/"+p)))
	if h, err := os.ReadFile(f + ".headers"); err == nil {
		for _, line := range strings.Split(string(h), "\n") {
			if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "content-type") {
				mt, _, _ := strings.Cut(strings.TrimSpace(v), ";")
				return strings.EqualFold(strings.TrimSpace(mt), "text/css")
			}
		}
	}
	return pathpkg.Ext(p) == ".css"
}

func savePNG(name string, img image.Image) {
	if f, err := os.Create(name); err == nil {
		png.Encode(f, img)
		f.Close()
	}
}
