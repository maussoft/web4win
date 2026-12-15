// Command web4png renders a web page to a PNG file with the web4win
// engine and the Go fonts. It is for testing the engine without Windows:
//
//	web4png [-w 1024] [-h 768] [-full] [-system] URL out.png
//
// With -system it uses the fonts of the computer.
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"sync"
	"time"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/raster"
)

func main() {
	w := flag.Int("w", 1024, "viewport width")
	h := flag.Int("h", 768, "viewport height")
	full := flag.Bool("full", false, "the whole page, not only the viewport")
	scale := flag.Float64("scale", 1, "device pixels per CSS pixel")
	system := flag.Bool("system", false, "use the installed fonts instead of the Go fonts")
	links := flag.Bool("links", false, "print the links")
	dump := flag.Bool("dump", false, "print the box tree")
	cpuprofile := flag.String("cpuprofile", "", "write a CPU profile of the last render to this file")
	flag.Parse()
	if flag.NArg() != 2 {
		fmt.Fprintln(os.Stderr, "usage: web4png [-w 1024] [-h 768] [-full] [-system] URL out.png")
		os.Exit(2)
	}
	target := flag.Arg(0)
	if !strings.Contains(target, ":") {
		abs, _ := filepath.Abs(target)
		target = "file://" + filepath.ToSlash(abs)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c := fetch.New()
	start := time.Now()
	res := browser.Load(ctx, c, fetch.Request{URL: target}, func(s string) { fmt.Fprintln(os.Stderr, s) })
	if res.Err != nil {
		fmt.Fprintln(os.Stderr, "error:", res.Err)
		os.Exit(1)
	}
	if res.Download != nil {
		res.Download.Body.Close()
		fmt.Printf("download: %s (%s, %d bytes) from %s\n", res.Download.Filename(), res.Download.ContentType, res.Download.Length, res.URL)
		return
	}
	fonts := &raster.Fonts{}
	if *system {
		dir, err := os.UserCacheDir()
		if err == nil {
			fonts.System, err = raster.LoadSystemFonts(filepath.Join(dir, "web4win"))
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	}
	doc := res.Doc
	vw, vh := float64(*w)**scale, float64(*h)**scale
	page := doc.Render(fonts, vw, vh, *scale)
	for round := 0; round < 8; round++ {
		urls := doc.FontRequests()
		if len(urls) == 0 {
			break
		}
		fmt.Fprintf(os.Stderr, "loading %d fonts\n", len(urls))
		var mu sync.Mutex
		got := map[string][]byte{}
		browser.LoadFonts(ctx, c, urls, doc.URL, func(u string, data []byte) {
			mu.Lock()
			got[u] = data
			mu.Unlock()
		})
		for u, data := range got {
			doc.SetFont(u, data)
		}
		page = doc.Render(fonts, vw, vh, *scale)
	}
	for round := 0; round < 3; round++ {
		urls := doc.ImageRequests()
		if len(urls) == 0 {
			break
		}
		fmt.Fprintf(os.Stderr, "loading %d images\n", len(urls))
		var mu sync.Mutex
		type loaded struct {
			img  image.Image
			data []byte
		}
		got := map[string]loaded{}
		browser.LoadImages(ctx, c, urls, doc.URL, func(u string, img image.Image, data []byte) {
			mu.Lock()
			got[u] = loaded{img, data}
			mu.Unlock()
		})
		for u, l := range got {
			doc.SetImageData(u, l.img, l.data)
		}
		// An object whose data is no image shows it as a document.
		browser.LoadFrames(ctx, c, doc, func(s string) { fmt.Fprintln(os.Stderr, s) })
		page = doc.Render(fonts, vw, vh, *scale)
	}
	if *cpuprofile != "" {
		pf, err := os.Create(*cpuprofile)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		pprof.StartCPUProfile(pf)
		for i := 0; i < 4; i++ {
			doc.Render(fonts, vw, vh, *scale)
		}
		pprof.StopCPUProfile()
		pf.Close()
	}
	t0 := time.Now()
	page = doc.Render(fonts, vw, vh, *scale)
	fmt.Fprintf(os.Stderr, "title %q, page %.0fx%.0f, %d ops, %d links, render %v, total %v\n",
		doc.Title, page.W, page.H, len(page.Ops), len(page.Links), time.Since(t0), time.Since(start))
	if *dump {
		page.Dump(os.Stdout)
	}
	if *links {
		for _, l := range page.Links {
			fmt.Printf("%v %s\n", l.R, l.URL)
		}
	}
	hh := int(vh)
	if *full {
		hh = min(int(page.H), 20000)
	}
	img := raster.Paint(page, int(vw), hh, 0)
	f, err := os.Create(flag.Arg(1))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_ = engine.OpText
}
