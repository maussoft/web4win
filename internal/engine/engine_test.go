package engine_test

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/raster"
)

func render(t *testing.T, src string, w float64) *engine.Page {
	t.Helper()
	d := engine.ParseString(src, "http://example.com/")
	return d.Render(&raster.Fonts{}, w, 600, 1)
}

// save writes the page to $WEB4WIN_PNG/name.png when that is set.
func save(t *testing.T, p *engine.Page, name string) {
	dir := os.Getenv("WEB4WIN_PNG")
	if dir == "" {
		return
	}
	img := raster.Paint(p, int(p.W), min(int(p.H), 4000), 0)
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, img)
}

func TestSmoke(t *testing.T) {
	p := render(t, `<!doctype html><title>Hi</title><h1>Hello</h1><p>Some <b>bold</b> and <a href="/x">a link</a>.</p>
<ul><li>one<li>two</ul><table border=1><tr><td>a<td>bb</table>`, 400)
	if p.Doc.Title != "Hi" {
		t.Errorf("title %q", p.Doc.Title)
	}
	if len(p.Links) == 0 || p.Links[0].URL != "http://example.com/x" {
		t.Errorf("links %+v", p.Links)
	}
	var texts []string
	for _, op := range p.Ops {
		if op.Kind == engine.OpText {
			texts = append(texts, op.Text)
		}
	}
	all := strings.Join(texts, "|")
	for _, want := range []string{"Hello", "bold", "a link", "one", "bb"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in %q", want, all)
		}
	}
	save(t, p, "smoke")
}
