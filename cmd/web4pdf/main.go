// Command web4pdf renders a web page to a PDF file with the web4win
// engine, for invoices, reports and other pages made to be printed:
//
//	web4pdf [-paper a4] [-landscape] [-margin 10mm] [-dpi 300] URL out.pdf
//
// The page is laid out for the print media type at the width of the
// paper, less the margins, and cut into pages, where break-before,
// break-after and page-break-before and -after ask for it, and otherwise
// where no line of text, table row or image is cut, when it can. The
// pages are drawn as vectors: text as the outlines of its glyphs, shapes
// as paths, images as images. What PDF cannot draw, such as blurs,
// filters and color emoji, is drawn as an image at the resolution of
// -dpi. With -raster each page is one image. The text is also on the
// pages as an invisible layer, so that it can be selected, searched and
// copied, and the links are clickable.
//
// The paper is a3, a4, a5, letter or legal, or a width and height such
// as 210x297mm, 8.5x11in or 100mmx150mm.
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/pdf"
	"github.com/maussoft/web4win/internal/raster"
)

// papers holds the paper sizes, in points, portrait.
var papers = map[string][2]float64{
	"a3":     {841.89, 1190.55},
	"a4":     {595.28, 841.89},
	"a5":     {419.53, 595.28},
	"letter": {612, 792},
	"legal":  {612, 1008},
}

const usage = "usage: web4pdf [-paper a4|letter|WxH] [-landscape] [-margin 10mm] [-dpi 300] [-raster] [-screen] [-gofonts] URL out.pdf"

func main() {
	paper := flag.String("paper", "a4", "paper size: a3, a4, a5, letter, legal, or width x height, as 210x297mm or 8.5x11in")
	landscape := flag.Bool("landscape", false, "turn the paper a quarter")
	marginFlag := flag.String("margin", "10mm", "the margin on every side, in mm, cm, in, pt or px")
	dpi := flag.Float64("dpi", 300, "the resolution of what is drawn as images")
	rasterOnly := flag.Bool("raster", false, "draw each page as one image instead of as vectors")
	screen := flag.Bool("screen", false, "lay the page out for the screen media type instead of print")
	goFonts := flag.Bool("gofonts", false, "use the Go fonts instead of the installed fonts")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, usage)
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 2 {
		flag.Usage()
		os.Exit(2)
	}
	size, err := parsePaper(*paper)
	if err != nil {
		fail(err)
	}
	if *landscape {
		size[0], size[1] = size[1], size[0]
	}
	margin, err := parseLength(*marginFlag, "mm")
	if err != nil {
		fail(err)
	}
	if *dpi < 36 || *dpi > 1200 {
		fail(fmt.Errorf("the resolution must be between 36 and 1200 dpi"))
	}
	if 2*margin >= min(size[0], size[1]) {
		fail(fmt.Errorf("the margins leave no room on the paper"))
	}
	target := flag.Arg(0)
	if !strings.Contains(target, ":") {
		abs, _ := filepath.Abs(target)
		target = "file://" + filepath.ToSlash(abs)
	}
	status := func(s string) { fmt.Fprintln(os.Stderr, s) }

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c := fetch.New()
	res := browser.Load(ctx, c, fetch.Request{URL: target}, status)
	if res.Err != nil {
		fail(res.Err)
	}
	if res.Download != nil {
		res.Download.Body.Close()
		fail(fmt.Errorf("%s is a download (%s), not a page", res.URL, res.Download.ContentType))
	}
	fonts := &raster.Fonts{}
	if !*goFonts {
		dir, err := os.UserCacheDir()
		if err == nil {
			fonts.System, err = raster.LoadSystemFonts(filepath.Join(dir, "web4win"))
		}
		if err != nil {
			status("using the Go fonts: " + err.Error())
		}
	}

	// The layout is in device pixels at the resolution of the pages.
	scale := *dpi / 96
	k := 72 / *dpi // points per device pixel
	vw := math.Floor((size[0] - 2*margin) / k)
	vh := math.Floor((size[1] - 2*margin) / k)
	doc := res.Doc
	doc.Print = !*screen
	page := doc.Render(fonts, vw, vh, scale)
	browser.LoadResources(ctx, c, doc, func() { page = doc.Render(fonts, vw, vh, scale) }, status)

	forced, avoid := page.Breaks()
	end := 0.0
	inMask := 0
	for _, op := range page.Ops {
		switch op.Kind {
		case engine.OpMask:
			inMask++
		case engine.OpMaskEnd:
			inMask--
		}
		if op.Fixed || inMask > 0 {
			continue
		}
		top, bottom, ok := extent(op)
		if !ok {
			continue
		}
		end = max(end, bottom)
		if op.Kind == engine.OpText {
			avoid = append(avoid, [2]float64{top, bottom})
		}
	}
	end = min(math.Ceil(end), page.H)
	starts := paginate(end, vh, forced, avoid)

	out, err := os.Create(flag.Arg(1))
	if err != nil {
		fail(err)
	}
	w := pdf.NewWriter(out)
	vec := newPainter(w, page, vw, vh)
	imgW, imgH := vw*k, vh*k
	top := size[1] - margin
	docURL := withoutFragment(doc.URL)
	for i, y0 := range starts {
		y1 := end
		if i+1 < len(starts) {
			y1 = starts[i+1]
		}
		p := pdf.Page{W: size[0], H: size[1]}
		if *rasterOnly {
			name, err := w.Image(paint(page, int(vw), int(vh), y0, y1), false, false)
			if err != nil {
				fail(err)
			}
			p.Content = fmt.Appendf(nil, "%s 0 0 %s %s %s cm %s Do\n", pdf.Num(imgW), pdf.Num(imgH), pdf.Num(margin), pdf.Num(top-imgH), name)
		} else {
			p.Content, err = vec.content(y0, y1, margin, top, k)
			if err != nil {
				fail(err)
			}
		}
		// toPt turns a position on the layout, or in the viewport for a
		// fixed one, into one on the page.
		toPt := func(x, y float64, fixed bool) (float64, float64) {
			if !fixed {
				y -= y0
			}
			return margin + x*k, top - y*k
		}
		inMask := 0
		for _, op := range page.Ops {
			switch op.Kind {
			case engine.OpMask:
				inMask++
			case engine.OpMaskEnd:
				inMask--
			}
			if op.Kind != engine.OpText || op.Font == nil || op.Color.A == 0 || inMask > 0 {
				continue
			}
			mid := op.Y - (op.Font.Ascent()-op.Font.Descent())/2
			if op.Fixed && (mid < 0 || mid >= y1-y0) || !op.Fixed && (mid < y0 || mid >= y1) {
				continue
			}
			n := float64(len([]rune(op.Text)))
			width := op.Font.Width(op.Text) + math.Abs(op.Spacing)*n
			if op.ScaleX > 0 {
				width *= op.ScaleX
			}
			// PDF has text in the order it is drawn in, which readers
			// put back in logical order.
			text := op.Text
			if op.RTL {
				text = engine.VisualText(text)
			}
			x, y := toPt(op.X, op.Y, op.Fixed)
			p.Texts = append(p.Texts, pdf.Text{X: x, Y: y, Size: (op.Font.Ascent() + op.Font.Descent()) * k,
				Width: width * k, Rot: int(op.Rot), Text: text})
		}
		for _, l := range page.Links {
			ly0, ly1 := l.R.Y, l.R.Bottom()
			if !l.Fixed {
				ly0, ly1 = max(ly0, y0)-y0, min(ly1, y1)-y0
			} else {
				ly1 = min(ly1, y1-y0)
			}
			if ly1 <= ly0 || l.R.W <= 0 || l.URL == "" {
				continue
			}
			link := pdf.Link{X0: margin + l.R.X*k, X1: margin + l.R.Right()*k, Y0: top - ly1*k, Y1: top - ly0*k, URL: l.URL}
			if u, err := url.Parse(l.URL); err == nil && u.Fragment != "" && withoutFragment(l.URL) == docURL {
				if ay, ok := page.Anchor(u.Fragment); ok {
					at := 0
					for j, s := range starts {
						if ay >= s {
							at = j
						}
					}
					link.URL, link.DestPage, link.DestY = "", at, top-(ay-starts[at])*k
				}
			}
			p.Links = append(p.Links, link)
		}
		if err := w.AddPage(p); err != nil {
			fail(err)
		}
	}
	if err := w.Close(pdf.Info{Title: doc.Title, Producer: "web4pdf"}); err != nil {
		fail(err)
	}
	if err := out.Close(); err != nil {
		fail(err)
	}
	if len(starts) == 1 {
		status("1 page")
	} else {
		status(fmt.Sprintf("%d pages", len(starts)))
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

// paint draws the part of the layout from y0 to y1 into an opaque image
// of w x h pixels, the page without its margins.
func paint(page *engine.Page, w, h int, y0, y1 float64) *image.RGBA {
	p := *page
	p.Ops = make([]engine.Op, 0, len(page.Ops)+2)
	p.Ops = append(p.Ops, engine.Op{Kind: engine.OpClip, R: engine.Rect{X: 0, Y: y0, W: float64(w), H: y1 - y0}})
	p.Ops = append(p.Ops, page.Ops...)
	p.Ops = append(p.Ops, engine.Op{Kind: engine.OpUnclip})
	img := raster.Paint(&p, w, h, y0)
	// Over white, as the PNG of an opaque image has no alpha.
	for i := 3; i < len(img.Pix); i += 4 {
		if a := img.Pix[i]; a != 255 {
			for j := i - 3; j < i; j++ {
				img.Pix[j] += 255 - a
			}
			img.Pix[i] = 255
		}
	}
	return img
}

// extent returns the top and bottom of what an operation draws on the
// layout, or false for one that draws nothing by itself.
func extent(op engine.Op) (top, bottom float64, ok bool) {
	switch op.Kind {
	case engine.OpText:
		if op.Font == nil {
			return 0, 0, false
		}
		return op.Y - op.Font.Ascent(), op.Y + op.Font.Descent(), true
	case engine.OpPoly:
		if len(op.Pts) == 0 {
			return 0, 0, false
		}
		top, bottom = math.Inf(1), math.Inf(-1)
		for _, p := range op.Pts {
			top, bottom = min(top, p.Y), max(bottom, p.Y)
		}
		return top, bottom, true
	case engine.OpFill, engine.OpImage, engine.OpEllipse, engine.OpStroke:
		if op.R.W <= 0 || op.R.H <= 0 {
			return 0, 0, false
		}
		return op.R.Y, op.R.Bottom(), true
	}
	return 0, 0, false
}

// paginate returns where each page starts on a layout of height total,
// for pages of height pageH. A page ends at the first forced break on it,
// or else above the spans to avoid that it would cut, when they fit on a
// page, as long as that leaves something on it.
func paginate(total, pageH float64, forced []float64, avoid [][2]float64) []float64 {
	starts := []float64{0}
	y0 := 0.0
	fi := 0
	for {
		for fi < len(forced) && forced[fi] <= y0+1 {
			fi++
		}
		limit := y0 + pageH
		var cut float64
		switch {
		case fi < len(forced) && forced[fi] <= limit && forced[fi] < total-1:
			cut = forced[fi]
		case limit >= total:
			return starts
		default:
			cut = limit
			for changed := true; changed; {
				changed = false
				for _, a := range avoid {
					if a[0] < cut && a[1] > cut && a[0] > y0+1 && a[1]-a[0] <= pageH {
						cut, changed = a[0], true
					}
				}
			}
			cut = math.Floor(cut)
			if cut <= y0 {
				cut = limit
			}
		}
		starts = append(starts, cut)
		y0 = cut
	}
}

// units are the units of lengths, in points.
var units = []struct {
	suffix string
	pt     float64
}{{"mm", 72 / 25.4}, {"cm", 72 / 2.54}, {"in", 72}, {"pt", 1}, {"px", 0.75}}

// parseLength parses a length such as 10mm, 0.5in or 36pt into points.
// A number alone is in the unit def.
func parseLength(s, def string) (float64, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	v, unit := s, def
	for _, u := range units {
		if strings.HasSuffix(s, u.suffix) {
			v, unit = strings.TrimSpace(strings.TrimSuffix(s, u.suffix)), u.suffix
			break
		}
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || n < 0 || math.IsInf(n, 0) {
		return 0, fmt.Errorf("bad length %q", s)
	}
	for _, u := range units {
		if u.suffix == unit {
			return n * u.pt, nil
		}
	}
	return 0, fmt.Errorf("bad length %q", s)
}

// parsePaper parses a paper size: a name of papers, or a width and
// height such as 210x297mm, 8.5x11in or 100mmx6in, in points. When only
// the height has a unit, the width has it too; a number alone is in mm.
func parsePaper(s string) ([2]float64, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if p, ok := papers[s]; ok {
		return p, nil
	}
	w, h, ok := strings.Cut(s, "x")
	if !ok {
		return [2]float64{}, fmt.Errorf("unknown paper size %q: use a3, a4, a5, letter, legal or a size such as 210x297mm", s)
	}
	unit := "mm"
	for _, u := range units {
		if strings.HasSuffix(strings.TrimSpace(h), u.suffix) {
			unit = u.suffix
		}
	}
	pw, err1 := parseLength(w, unit)
	ph, err2 := parseLength(h, unit)
	if err1 != nil || err2 != nil || pw < 72 || ph < 72 || pw > 14400 || ph > 14400 {
		return [2]float64{}, fmt.Errorf("bad paper size %q: from 1 to 200 inches a side", s)
	}
	return [2]float64{pw, ph}, nil
}

func withoutFragment(u string) string {
	if i := strings.IndexByte(u, '#'); i >= 0 {
		return u[:i]
	}
	return u
}
