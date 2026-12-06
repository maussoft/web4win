package raster

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
)

// acid2URL is where the Acid2 test and its reference are published.
const acid2URL = "https://www.webstandards.org/files/acid2/"

// acid2File returns a file of the Acid2 test. It is downloaded once into the
// user's cache directory; without a network the test is skipped.
func acid2File(t *testing.T, name string) []byte {
	t.Helper()
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = os.TempDir()
	}
	path := filepath.Join(cache, "web4win", "acid2", name)
	if b, err := os.ReadFile(path); err == nil {
		return b
	}
	if testing.Short() {
		t.Skip("Acid2 is not downloaded in short mode")
	}
	b, err := download(acid2URL + name)
	if err != nil {
		t.Skipf("Acid2 cannot be downloaded: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
		if err := os.WriteFile(path+".tmp", b, 0o644); err == nil {
			os.Rename(path+".tmp", path)
		}
	}
	return b
}

func download(u string) ([]byte, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	r, err := client.Get(u)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", u, r.Status)
	}
	return io.ReadAll(r.Body)
}

// TestAcid2 renders the Acid2 test, downloaded by acid2File, scrolled to its #top anchor, the way
// the test is meant to be viewed, and compares it with the reference page
// rendered by the same engine, which shows the reference image below the
// same "Hello World!". They must match to the pixel, except that an edge
// may be a pixel off: which side a pixel on a 45 degree corner between two
// borders belongs to is not defined.
func TestAcid2(t *testing.T) {
	const w, h = 800, 600
	refImg, err := png.Decode(bytes.NewReader(acid2File(t, "reference.png")))
	if err != nil {
		t.Fatal(err)
	}

	fonts := &Fonts{}
	doc := engine.ParseString(string(acid2File(t, "test.html")), "http://www.webstandards.org/files/acid2/test.html")
	page := renderWithImages(doc, fonts, w, h, nil)
	sy, ok := page.Anchor("top")
	if !ok {
		t.Fatal("no #top anchor")
	}
	sy = min(sy, page.H-h)
	got := Paint(page, w, h, sy)

	rdoc := engine.ParseString(string(acid2File(t, "reference.html")), "http://www.webstandards.org/files/acid2/reference.html")
	want := Paint(renderWithImages(rdoc, fonts, w, h, refImg), w, h, 0)

	same := func(a, b *image.RGBA, x0, y0, x1, y1 int) bool {
		r0, g0, b0, _ := a.At(x0, y0).RGBA()
		r1, g1, b1, _ := b.At(x1, y1).RGBA()
		return close16(r0, r1) && close16(g0, g1) && close16(b0, b1)
	}
	// near tells whether b has the colour of a at (x, y) within a pixel.
	near := func(a, b *image.RGBA, x, y int) bool {
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				if image.Pt(x+dx, y+dy).In(b.Bounds()) && same(a, b, x, y, x+dx, y+dy) {
					return true
				}
			}
		}
		return false
	}
	bad, edge := 0, 0
	diff := image.NewRGBA(got.Bounds())
	for y := range h {
		for x := range w {
			switch {
			case same(want, got, x, y, x, y):
				diff.Set(x, y, got.At(x, y))
				continue
			case near(want, got, x, y) && near(got, want, x, y):
				edge++
			default:
				bad++
			}
			diff.Pix[diff.PixOffset(x, y)] = 255
			diff.Pix[diff.PixOffset(x, y)+3] = 255
		}
	}
	t.Logf("%d pixels differ from the reference, %d on an edge that is a pixel off (scrolled to %.0f)", bad, edge, sy)
	if out := os.Getenv("WEB4WIN_PNG"); out != "" {
		save(t, filepath.Join(out, "acid2.png"), got)
		save(t, filepath.Join(out, "acid2-want.png"), want)
		save(t, filepath.Join(out, "acid2-diff.png"), diff)
	}
	if bad > 0 {
		t.Errorf("%d pixels differ from the reference", bad)
	}
}

// renderWithImages renders a document and decodes the data: URL images it
// asks for; other images get img.
func renderWithImages(doc *engine.Document, fonts *Fonts, w, h int, img image.Image) *engine.Page {
	for _, u := range doc.SheetRequests() {
		data := openData(u)
		doc.SetSheet(u, string(data), data != nil)
	}
	page := doc.Render(fonts, float64(w), float64(h), 1)
	for range 3 {
		urls := doc.ImageRequests()
		if len(urls) == 0 {
			break
		}
		for _, u := range urls {
			var m image.Image
			if data := openData(u); data != nil {
				m, _ = fetch.DecodeImage(data)
			} else {
				m = img
			}
			doc.SetImage(u, m)
		}
		page = doc.Render(fonts, float64(w), float64(h), 1)
	}
	return page
}

// openData returns the content of a data: URL, or nil for other URLs.
func openData(u string) []byte {
	if !strings.HasPrefix(u, "data:") {
		return nil
	}
	r, err := fetch.New().Open(context.Background(), fetch.Request{URL: u})
	if err != nil {
		return nil
	}
	defer r.Body.Close()
	data, _ := io.ReadAll(r.Body)
	return data
}

func TestFontSizesDoNotShareFaces(t *testing.T) {
	fs := &Fonts{}
	a := fs.Font(engine.FontDesc{Family: []string{"serif"}, Size: 24, Weight: 400})
	b := fs.Font(engine.FontDesc{Family: []string{"serif"}, Size: 240, Weight: 400})
	if a.Ascent() >= b.Ascent() {
		t.Errorf("ascent of 24px %v, of 240px %v", a.Ascent(), b.Ascent())
	}
}
