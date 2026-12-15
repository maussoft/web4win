package script

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/fetch"
)

func TestSmoke(t *testing.T) {
	urls := os.Getenv("SMOKE")
	if urls == "" {
		t.Skip()
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))
	for _, u := range strings.Fields(urls) {
		c := fetch.New()
		res := browser.Load(context.Background(), c, fetch.Request{URL: u}, func(string) {})
		if res.Err != nil {
			t.Logf("%s: %v", u, res.Err)
			continue
		}
		h := &host{queue: make(chan func(), 10000)}
		p := New(res.Doc, h, c)
		start := time.Now()
		p.Start()
		end := time.After(8 * time.Second)
	loop:
		for {
			select {
			case f := <-h.queue:
				f()
			case <-end:
				break loop
			}
		}
		t.Logf("%s: loaded %v ran %d in %v, title %q", u, p.loaded, p.ran, time.Since(start), res.Doc.Title)
		p.Close()
	}
}
