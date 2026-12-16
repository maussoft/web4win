package browser

import (
	"context"
	"fmt"
	"image"
	"sync"

	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
)

// LoadResources loads the web fonts, images and frames that a document
// asks for as it is laid out, for a page drawn once rather than in a
// window: render lays the document out again, and is called after each
// round that loaded something. status reports progress and may be nil.
func LoadResources(ctx context.Context, c *fetch.Client, doc *engine.Document, render func(), status func(string)) {
	if status == nil {
		status = func(string) {}
	}
	for round := 0; round < 8; round++ {
		urls := doc.FontRequests()
		if len(urls) == 0 {
			break
		}
		status(fmt.Sprintf("loading %d fonts", len(urls)))
		var mu sync.Mutex
		got := map[string][]byte{}
		LoadFonts(ctx, c, urls, doc.URL, func(u string, data []byte) {
			mu.Lock()
			got[u] = data
			mu.Unlock()
		})
		for u, data := range got {
			doc.SetFont(u, data)
		}
		render()
	}
	for round := 0; round < 3; round++ {
		urls := doc.ImageRequests()
		if len(urls) == 0 {
			break
		}
		status(fmt.Sprintf("loading %d images", len(urls)))
		var mu sync.Mutex
		type loaded struct {
			img  image.Image
			data []byte
		}
		got := map[string]loaded{}
		LoadImages(ctx, c, urls, doc.URL, func(u string, img image.Image, data []byte) {
			mu.Lock()
			got[u] = loaded{img, data}
			mu.Unlock()
		})
		for u, l := range got {
			doc.SetImageData(u, l.img, l.data)
		}
		// An object whose data is no image shows it as a document.
		LoadFrames(ctx, c, doc, status)
		render()
	}
}
