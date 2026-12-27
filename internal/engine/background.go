package engine

import (
	"slices"
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// BgImage is one image of background-image: a URL, a gradient, or none.
type BgImage struct {
	URL      string
	Gradient *Gradient
	Alt      *BgImage // with a URL, the image to show when it fails to load
	// The resolution of the image in image pixels per CSS pixel, from
	// image-set(), 0 for 1: its natural size is divided by it.
	Res float64
	// The images of a cross-fade(), with their percentages.
	Fade []FadeImage
	// The image of a filter() and its filters.
	Filter *FilterImage
}

// FilterImage is the image of a filter() and the filters on it.
type FilterImage struct {
	Img     BgImage
	Filters []Filter
}

// FadeImage is an image of a cross-fade() and its percentage.
type FadeImage struct {
	Img BgImage
	Pct float64
}

func (i BgImage) none() bool {
	return i.URL == "" && i.Gradient == nil && i.Fade == nil && i.Filter == nil
}

// BgSize is a value of background-size.
type BgSize struct {
	Keyword string     // cover, contain, or "" for W and H
	W, H    css.Length // Auto for auto
}

// Backgrounds holds the background layer properties as lists. Layer i
// takes the i-th value of each list; a shorter list repeats.
type Backgrounds struct {
	Images     []BgImage
	Repeat     [][2]string // repeat, no-repeat, space or round, across and down
	PosX, PosY []css.Length
	Size       []BgSize
	Attach     []string // scroll, fixed or local
	Origin     []string // border-box, padding-box or content-box
	Clip       []string // the same, or text
	Blend      []string // background-blend-mode: normal, multiply, ...
}

// bgLayer is one layer of a background, with each of its properties.
type bgLayer struct {
	img                  BgImage
	repeat               [2]string
	pos                  [2]css.Length
	size                 BgSize
	attach, origin, clip string
	blend                string // the blend mode, "normal" or another
}

func nth[T any](l []T, i int, def T) T {
	if len(l) == 0 {
		return def
	}
	return l[i%len(l)]
}

// layers returns the layers, the top one first. There is always one, which
// may have no image.
func (b *Backgrounds) layers() []bgLayer {
	n := max(1, len(b.Images))
	out := make([]bgLayer, n)
	for i := range out {
		out[i] = bgLayer{
			img:    nth(b.Images, i, BgImage{}),
			repeat: nth(b.Repeat, i, [2]string{"repeat", "repeat"}),
			pos:    [2]css.Length{nth(b.PosX, i, css.Pct(0)), nth(b.PosY, i, css.Pct(0))},
			size:   nth(b.Size, i, BgSize{W: css.Auto, H: css.Auto}),
			attach: nth(b.Attach, i, "scroll"),
			origin: nth(b.Origin, i, "padding-box"),
			clip:   nth(b.Clip, i, "border-box"),
			blend:  nth(b.Blend, i, "normal"),
		}
	}
	return out
}

// hasImage tells whether a layer has an image.
func (b *Backgrounds) hasImage() bool {
	for _, im := range b.Images {
		if !im.none() {
			return true
		}
	}
	return false
}

// firstURL returns the URL of the first image layer, or "".
func (b *Backgrounds) firstURL() string {
	for _, im := range b.Images {
		if im.URL != "" {
			return im.URL
		}
	}
	return ""
}

// lengthPct parses a length or percentage, not auto.
func (s *Style) lengthPct(w string) (css.Length, bool) {
	l, ok := s.length(w)
	return l, ok && !l.Auto
}

func (s *Style) parseBgImage(x, baseURL string) (BgImage, bool) {
	lx := strings.ToLower(x)
	if lx == "none" {
		return BgImage{}, true
	}
	if u, mods := css.URLModifiers(x); u != "" || strings.HasPrefix(lx, "url(") {
		if u == "" {
			// url() with nothing loads nothing; one with a modifier
			// that is not valid is not valid.
			_, args, _ := css.Func(x)
			return BgImage{}, len(css.Fields(args)) <= 1
		}
		return BgImage{URL: withIntegrity(WithCORS(resolveURL(baseURL, u), mods.CrossOrigin), mods.Integrity)}, true
	}
	name, args, ok := css.Func(x)
	if !ok {
		return BgImage{}, false
	}
	switch {
	case name == "light-dark":
		// Pages are always shown in the light scheme.
		if parts := css.SplitTop(args, ','); len(parts) == 2 {
			light, ok := s.parseBgImage(strings.TrimSpace(parts[0]), baseURL)
			if _, ok2 := s.parseBgImage(strings.TrimSpace(parts[1]), baseURL); ok && ok2 {
				if light.none() {
					// none here is a transparent image, without a
					// natural size like a gradient.
					light.Gradient = &Gradient{Angle: 180, Stops: []GradientStop{{Pos: css.Auto}}}
				}
				return light, true
			}
		}
		return BgImage{}, false
	case name == "image":
		return s.parseImageFn(args, baseURL)
	case name == "cross-fade":
		return s.parseCrossFade(args, baseURL)
	case name == "filter":
		return s.parseFilterImage(args, baseURL)
	case strings.Contains(name, "gradient"):
		if g := s.parseGradient(name, args); g != nil {
			return BgImage{Gradient: g}, true
		}
		return BgImage{}, false
	case name == "image-set" || name == "-webkit-image-set":
		return s.parseImageSet(args, baseURL)
	}
	return BgImage{}, false
}

func isRepeatKW(w string) bool {
	return w == "repeat" || w == "no-repeat" || w == "space" || w == "round"
}

// parseRepeat parses one value of background-repeat.
func parseRepeat(ws []string) ([2]string, bool) {
	switch len(ws) {
	case 1:
		w := strings.ToLower(ws[0])
		switch {
		case w == "repeat-x":
			return [2]string{"repeat", "no-repeat"}, true
		case w == "repeat-y":
			return [2]string{"no-repeat", "repeat"}, true
		case isRepeatKW(w):
			return [2]string{w, w}, true
		}
	case 2:
		a, b := strings.ToLower(ws[0]), strings.ToLower(ws[1])
		if isRepeatKW(a) && isRepeatKW(b) {
			return [2]string{a, b}, true
		}
	}
	return [2]string{}, false
}

func posKeyword(w string) string {
	switch lw := strings.ToLower(w); lw {
	case "left", "right", "top", "bottom", "center":
		return lw
	}
	return ""
}

// edgeOffset is the position of an edge keyword with an offset from it.
func edgeOffset(k string, off css.Length) css.Length {
	switch k {
	case "right", "bottom":
		return css.Length{Px: -off.Px, Pct: 100 - off.Pct}
	case "center":
		return css.Pct(50)
	}
	return off
}

// parseBgPos parses a <bg-position> of one to four values.
func (s *Style) parseBgPos(ws []string) (x, y css.Length, ok bool) {
	type part struct {
		k   string
		l   css.Length
		off bool // a length follows the keyword, or is the value
	}
	var parts []part
	n := len(ws)
	if n == 0 || n > 4 {
		return x, y, false
	}
	if n <= 2 {
		for _, w := range ws {
			if k := posKeyword(w); k != "" {
				parts = append(parts, part{k: k})
			} else if l, ok := s.lengthPct(w); ok {
				parts = append(parts, part{l: l, off: true})
			} else {
				return x, y, false
			}
		}
	} else {
		for i := 0; i < n; {
			k := posKeyword(ws[i])
			if k == "" {
				return x, y, false
			}
			p := part{k: k}
			i++
			if i < n && posKeyword(ws[i]) == "" {
				l, ok := s.lengthPct(ws[i])
				if !ok || k == "center" {
					return x, y, false
				}
				p.l, p.off = l, true
				i++
			}
			parts = append(parts, p)
		}
		if len(parts) != 2 {
			return x, y, false
		}
	}
	val := func(p part) css.Length {
		if p.k == "" {
			return p.l
		}
		if !p.off {
			p.l = css.Pct(0)
		}
		return edgeOffset(p.k, p.l)
	}
	if len(parts) == 1 {
		p := parts[0]
		if p.k == "top" || p.k == "bottom" {
			return css.Pct(50), val(p), true
		}
		return val(p), css.Pct(50), true
	}
	a, b := parts[0], parts[1]
	if a.k == "top" || a.k == "bottom" || b.k == "left" || b.k == "right" {
		if a.k == "" || b.k == "" {
			return x, y, false
		}
		a, b = b, a
	}
	if a.k == "top" || a.k == "bottom" || b.k == "left" || b.k == "right" {
		return x, y, false
	}
	if n == 3 && (a.k == "" || b.k == "") {
		return x, y, false
	}
	return val(a), val(b), true
}

// parseBgPosAxis parses a value of background-position-x or -y.
func (s *Style) parseBgPosAxis(ws []string, horizontal bool) (css.Length, bool) {
	if len(ws) == 0 || len(ws) > 2 {
		return css.Length{}, false
	}
	k := posKeyword(ws[0])
	switch {
	case k == "":
		if len(ws) > 1 {
			return css.Length{}, false
		}
		return s.lengthPct(ws[0])
	case horizontal && (k == "top" || k == "bottom"), !horizontal && (k == "left" || k == "right"):
		return css.Length{}, false
	}
	off := css.Pct(0)
	if len(ws) == 2 {
		l, ok := s.lengthPct(ws[1])
		if !ok || k == "center" {
			return css.Length{}, false
		}
		off = l
	}
	return edgeOffset(k, off), true
}

func (s *Style) parseBgSize(ws []string) (BgSize, bool) {
	if len(ws) == 1 {
		switch w := strings.ToLower(ws[0]); w {
		case "cover", "contain":
			return BgSize{Keyword: w}, true
		}
	}
	if len(ws) == 0 || len(ws) > 2 {
		return BgSize{}, false
	}
	sz := BgSize{W: css.Auto, H: css.Auto}
	for i, w := range ws {
		l, ok := s.length(w)
		if !ok || strings.EqualFold(w, "none") || (l.Px < 0 || l.Pct < 0) && !strings.HasPrefix(strings.ToLower(w), "calc(") {
			return BgSize{}, false
		}
		if i == 0 {
			sz.W = l
		} else {
			sz.H = l
		}
	}
	return sz, true
}

// parseClip parses a value of background-clip: a box, or border-area
// and text, which may be given both.
func parseClip(ws []string) (string, bool) {
	if len(ws) == 1 && isBoxKW(strings.ToLower(ws[0])) {
		return strings.ToLower(ws[0]), true
	}
	var area, text bool
	for _, w := range ws {
		switch strings.ToLower(w) {
		case "border-area":
			if area {
				return "", false
			}
			area = true
		case "text":
			if text {
				return "", false
			}
			text = true
		default:
			return "", false
		}
	}
	switch {
	case area && text:
		return "border-area text", true
	case area:
		return "border-area", true
	case text:
		return "text", true
	}
	return "", false
}

func isBoxKW(w string) bool {
	return w == "border-box" || w == "padding-box" || w == "content-box"
}

// setBgList sets one of the background layer longhands.
func (s *Style) setBgList(prop, v, baseURL string) {
	groups := css.Groups(css.Fields(v))
	for _, g := range groups {
		if len(g) == 0 {
			return
		}
	}
	var bg Backgrounds
	for _, g := range groups {
		switch prop {
		case "background-image":
			if len(g) != 1 {
				return
			}
			im, ok := s.parseBgImage(g[0], baseURL)
			if !ok {
				return
			}
			bg.Images = append(bg.Images, im)
		case "background-repeat":
			r, ok := parseRepeat(g)
			if !ok {
				return
			}
			bg.Repeat = append(bg.Repeat, r)
		case "background-position":
			x, y, ok := s.parseBgPos(g)
			if !ok {
				return
			}
			bg.PosX, bg.PosY = append(bg.PosX, x), append(bg.PosY, y)
		case "background-position-x", "background-position-y":
			l, ok := s.parseBgPosAxis(g, prop == "background-position-x")
			if !ok {
				return
			}
			bg.PosX = append(bg.PosX, l)
		case "background-size":
			sz, ok := s.parseBgSize(g)
			if !ok {
				return
			}
			bg.Size = append(bg.Size, sz)
		case "background-blend-mode":
			if len(g) != 1 || !BlendModes[strings.ToLower(g[0])] {
				return
			}
			bg.Blend = append(bg.Blend, strings.ToLower(g[0]))
		case "background-attachment", "background-origin", "background-clip":
			w := strings.ToLower(g[0])
			ok := len(g) == 1
			switch prop {
			case "background-attachment":
				ok = ok && (w == "scroll" || w == "fixed" || w == "local")
				bg.Attach = append(bg.Attach, w)
			case "background-origin":
				ok = ok && isBoxKW(w)
				bg.Origin = append(bg.Origin, w)
			default:
				c, cok := parseClip(g)
				ok = cok
				bg.Clip = append(bg.Clip, c)
			}
			if !ok {
				return
			}
		}
	}
	switch prop {
	case "background-image":
		s.Bg.Images = bg.Images
	case "background-repeat":
		s.Bg.Repeat = bg.Repeat
	case "background-position":
		s.Bg.PosX, s.Bg.PosY = bg.PosX, bg.PosY
	case "background-position-x":
		s.Bg.PosX = bg.PosX
	case "background-position-y":
		s.Bg.PosY = bg.PosX
	case "background-size":
		s.Bg.Size = bg.Size
	case "background-attachment":
		s.Bg.Attach = bg.Attach
	case "background-origin":
		s.Bg.Origin = bg.Origin
	case "background-clip":
		s.Bg.Clip = bg.Clip
	case "background-blend-mode":
		s.Bg.Blend = bg.Blend
	}
}

// setBackground sets the background shorthand. A declaration that is not
// valid is ignored. Only the last layer may have a colour.
func (s *Style) setBackground(v, baseURL string) {
	groups := css.Groups(css.Fields(v))
	var bg Backgrounds
	var color css.Color
	colorCur := "" // the colour when it depends on currentColor
	for gi, g := range groups {
		if len(g) == 0 {
			return
		}
		last := gi == len(groups)-1
		l := bgLayer{repeat: [2]string{"repeat", "repeat"}, pos: [2]css.Length{css.Pct(0), css.Pct(0)},
			size: BgSize{W: css.Auto, H: css.Auto}, attach: "scroll"}
		var haveImg, haveRep, haveAttach, havePos, haveColor bool
		var boxes []string
		for i := 0; i < len(g); {
			w := g[i]
			lw := strings.ToLower(w)
			switch {
			case !haveImg && (lw == "none" || strings.Contains(lw, "(") && !strings.HasPrefix(lw, "calc(")):
				if im, ok := s.parseBgImage(w, baseURL); ok {
					l.img, haveImg = im, true
					i++
					continue
				}
				if c, cur, ok := css.ParseColor(lw); ok && last && !haveColor {
					if cur {
						c, _ = css.ParseColorWith(lw, s.Color)
						colorCur = lw
					}
					color, haveColor = c, true
					i++
					continue
				}
				return
			case lw == "repeat-x" || lw == "repeat-y" || isRepeatKW(lw):
				if haveRep {
					return
				}
				n := 1
				if isRepeatKW(lw) && i+1 < len(g) && isRepeatKW(strings.ToLower(g[i+1])) {
					n = 2
				}
				r, ok := parseRepeat(g[i : i+n])
				if !ok {
					return
				}
				l.repeat, haveRep = r, true
				i += n
				continue
			case lw == "scroll" || lw == "fixed" || lw == "local":
				if haveAttach {
					return
				}
				l.attach, haveAttach = lw, true
			case isBoxKW(lw) || lw == "text" || lw == "border-area":
				// text and border-area are only for the clip, which is
				// the second box.
				if len(boxes) == 2 || !isBoxKW(lw) && len(boxes) == 0 {
					return
				}
				boxes = append(boxes, lw)
			case posKeyword(lw) != "" || s.isLengthPct(lw):
				if havePos {
					return
				}
				j := i
				for j < len(g) && (posKeyword(g[j]) != "" || s.isLengthPct(g[j])) {
					j++
				}
				x, y, ok := s.parseBgPos(g[i:j])
				if !ok {
					return
				}
				l.pos, havePos = [2]css.Length{x, y}, true
				i = j
				if i < len(g) && g[i] == "/" {
					k := i + 1
					for k < len(g) && k < i+3 && (s.isLengthPct(g[k]) || strings.EqualFold(g[k], "auto") || k == i+1 && (strings.EqualFold(g[k], "cover") || strings.EqualFold(g[k], "contain"))) {
						k++
						if strings.EqualFold(g[k-1], "cover") || strings.EqualFold(g[k-1], "contain") {
							break
						}
					}
					sz, ok := s.parseBgSize(g[i+1 : k])
					if !ok {
						return
					}
					l.size = sz
					i = k
				}
				continue
			default:
				if c, cur, ok := css.ParseColor(lw); ok && last && !haveColor {
					if cur {
						c, _ = css.ParseColorWith(lw, s.Color)
						colorCur = lw
					}
					color, haveColor = c, true
				} else {
					return
				}
			}
			i++
		}
		l.origin, l.clip = "padding-box", "border-box"
		if len(boxes) > 0 {
			l.origin, l.clip = boxes[0], boxes[0]
			if len(boxes) == 2 {
				l.clip = boxes[1]
			}
		}
		bg.Images = append(bg.Images, l.img)
		bg.Repeat = append(bg.Repeat, l.repeat)
		bg.PosX, bg.PosY = append(bg.PosX, l.pos[0]), append(bg.PosY, l.pos[1])
		bg.Size = append(bg.Size, l.size)
		bg.Attach = append(bg.Attach, l.attach)
		bg.Origin = append(bg.Origin, l.origin)
		bg.Clip = append(bg.Clip, l.clip)
	}
	// background-blend-mode is not part of the shorthand.
	bg.Blend = s.Bg.Blend
	s.Bg, s.BgColor, s.bgCur = bg, color, colorCur
}

func (s *Style) isLengthPct(w string) bool {
	_, ok := s.lengthPct(w)
	return ok
}

var radiusCorner = map[string]int{
	"border-top-left-radius": 0, "border-top-right-radius": 1,
	"border-bottom-right-radius": 2, "border-bottom-left-radius": 3,
}

// setRadius sets border-radius or one of its corners.
func (s *Style) setRadius(prop, v string) {
	f := css.Fields(v)
	parse := func(ws []string) ([]css.Length, bool) {
		var out []css.Length
		for _, w := range ws {
			l, ok := s.lengthPct(w)
			if !ok {
				return nil, false
			}
			if l.IsPct() && l.Pct < 0 && l.Px <= 0 || !l.IsPct() && l.Px < 0 {
				if !strings.Contains(w, "(") {
					return nil, false // negative radii are invalid
				}
				l = css.Length{} // and math clamps them to 0
			}
			out = append(out, l)
		}
		return out, len(out) > 0
	}
	if i, ok := radiusCorner[prop]; ok {
		ls, ok := parse(f)
		if !ok || len(ls) > 2 {
			return
		}
		h, v := ls[0], ls[0]
		if len(ls) == 2 {
			v = ls[1]
		}
		s.Radius[i] = [2]css.Length{h, v}
		return
	}
	hs, vs := f, []string(nil)
	for i, w := range f {
		if w == "/" {
			hs, vs = f[:i], f[i+1:]
			if len(vs) == 0 {
				return
			}
			break
		}
	}
	// Four corners from one to four values, as for margins.
	expand := func(ws []string) ([4]css.Length, bool) {
		ls, ok := parse(ws)
		if !ok || len(ls) > 4 {
			return [4]css.Length{}, false
		}
		switch len(ls) {
		case 1:
			return [4]css.Length{ls[0], ls[0], ls[0], ls[0]}, true
		case 2:
			return [4]css.Length{ls[0], ls[1], ls[0], ls[1]}, true
		case 3:
			return [4]css.Length{ls[0], ls[1], ls[2], ls[1]}, true
		}
		return [4]css.Length{ls[0], ls[1], ls[2], ls[3]}, true
	}
	h, ok := expand(hs)
	if !ok {
		return
	}
	vv := h
	if vs != nil {
		if vv, ok = expand(vs); !ok {
			return
		}
	}
	for i := range 4 {
		s.Radius[i] = [2]css.Length{h[i], vv[i]}
	}
}

// Shadow is one shadow of box-shadow.
type Shadow struct {
	X, Y, Blur, Spread float64
	Color              css.Color
	Cur                bool // the colour is currentColor
	Inset              bool
}

// setShadows sets box-shadow; a value that is not valid is ignored.
func (s *Style) setShadows(v string) {
	if strings.EqualFold(strings.TrimSpace(v), "none") {
		s.Shadows = nil
		return
	}
	var out []Shadow
	for _, g := range css.Groups(css.Fields(v)) {
		sh := Shadow{Cur: true}
		var ls []float64
		haveColor, lenDone := false, false
		for _, w := range g {
			lw := strings.ToLower(w)
			if lw == "inset" {
				if sh.Inset {
					return
				}
				sh.Inset = true
				if len(ls) > 0 {
					lenDone = true
				}
				continue
			}
			if px, ok := s.px(w); ok {
				if lenDone || len(ls) == 4 {
					return
				}
				ls = append(ls, px)
				continue
			}
			c, cur, ok := css.ParseColor(lw)
			if !ok || haveColor {
				return
			}
			sh.Color, sh.Cur, haveColor = c, cur, true
			if len(ls) > 0 {
				lenDone = true
			}
		}
		if len(ls) < 2 || len(ls) > 2 && ls[2] < 0 {
			return
		}
		sh.X, sh.Y = ls[0], ls[1]
		if len(ls) > 2 {
			sh.Blur = ls[2]
		}
		if len(ls) > 3 {
			sh.Spread = ls[3]
		}
		out = append(out, sh)
	}
	s.Shadows = out
}

// parseImageFn parses the arguments of image(): an image and a colour
// to show when it cannot be loaded, or a colour by itself, an image of
// that colour without a natural size. As in earlier drafts, there may be
// more images, each shown when the ones before cannot be loaded. The
// direction it may start with is not used.
func (s *Style) parseImageFn(args, baseURL string) (BgImage, bool) {
	args = strings.TrimSpace(args)
	if f := css.Fields(args); len(f) > 0 {
		if w := strings.ToLower(f[0]); w == "ltr" || w == "rtl" {
			args = strings.TrimSpace(args[len(f[0]):])
		}
	}
	parts := css.SplitTop(args, ',')
	if len(parts) == 0 {
		return BgImage{}, false
	}
	var img BgImage
	if col := strings.TrimSpace(parts[len(parts)-1]); col != "" {
		if c, uc, ok := css.ParseColor(col); ok {
			val, _ := css.ParseColorValue(col, css.Color{})
			stop := GradientStop{Color: c, Val: val, Pos: css.Auto}
			if uc {
				stop.Cur = col
			}
			img.Gradient = &Gradient{Angle: 180, Stops: []GradientStop{stop}}
			parts = parts[:len(parts)-1]
		}
	}
	for i := len(parts) - 1; i >= 0; i-- {
		src := strings.TrimSpace(parts[i])
		u := css.URL(src)
		if q := css.Unquote(src); u == "" && q != src {
			u = q
		}
		if u == "" {
			return BgImage{}, false
		}
		alt := img
		img = BgImage{URL: resolveURL(baseURL, u)}
		if !alt.none() {
			img.Alt = &alt
		}
	}
	return img, !img.none()
}

// imageSetTypes are the media types image-set() can pick.
var imageSetTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/jpg": true, "image/pjpeg": true, "image/gif": true,
	"image/webp": true, "image/bmp": true, "image/x-ms-bmp": true, "image/svg+xml": true,
	"image/x-icon": true, "image/vnd.microsoft.icon": true,
}

// parseImageSet parses the arguments of image-set(): images, each with
// a resolution and a type. Of those of a type that can be shown it picks
// the one with the lowest resolution of at least 1 dppx, or else the
// highest. A resolution of 0 shows nothing, as does a set without an
// image of a type that can be shown.
func (s *Style) parseImageSet(args, baseURL string) (BgImage, bool) {
	var best BgImage
	found := false
	better := func(r, than float64) bool {
		if r >= 1 && than >= 1 {
			return r < than
		}
		return r > than
	}
	for _, opt := range css.SplitTop(args, ',') {
		f := css.Fields(strings.TrimSpace(opt))
		if len(f) == 0 || len(f) > 3 {
			return BgImage{}, false
		}
		var img BgImage
		if u, mods := css.URLModifiers(f[0]); u != "" {
			img.URL = withIntegrity(WithCORS(resolveURL(baseURL, u), mods.CrossOrigin), mods.Integrity)
		} else if strings.HasPrefix(strings.ToLower(f[0]), "url(") || f[0] == `""` || f[0] == "''" {
			// An empty URL, an image that does not load.
		} else if q := css.Unquote(f[0]); q != f[0] {
			img.URL = resolveURL(baseURL, q)
		} else if gn, ga, ok := css.Func(f[0]); ok && strings.HasSuffix(strings.ToLower(gn), "gradient") {
			// A gradient, which has no natural size for a resolution
			// to change.
			g := s.parseGradient(strings.ToLower(gn), ga)
			if g == nil {
				return BgImage{}, false
			}
			img.Gradient = g
		} else {
			return BgImage{}, false
		}
		res, hasRes, supported, hasType := 1.0, false, true, false
		for _, w := range f[1:] {
			if n, a, ok := css.Func(w); ok && strings.EqualFold(n, "type") && !hasType {
				t := css.Unquote(strings.TrimSpace(a))
				if t == strings.TrimSpace(a) {
					return BgImage{}, false
				}
				supported, hasType = imageSetTypes[strings.ToLower(strings.TrimSpace(t))], true
				continue
			}
			d, ok := css.EvalMath(w, nil)
			if !ok || d.Unit != "dppx" || hasRes {
				return BgImage{}, false
			}
			if d.V < 0 {
				// A negative resolution is not valid; one from a math
				// function is clamped.
				if _, _, isFn := css.Func(w); !isFn {
					return BgImage{}, false
				}
				d.V = 0
			}
			res, hasRes = d.V, true
		}
		if !supported {
			continue
		}
		img.Res = res
		if !found || better(res, best.Res) {
			best, found = img, true
		}
	}
	if !found || best.Res == 0 {
		return BgImage{}, true
	}
	if best.Res == 1 {
		best.Res = 0
	}
	return best, true
}

// parseFilterImage parses the arguments of filter(): an image and the
// filter functions on it. References to SVG filters are left out.
func (s *Style) parseFilterImage(args, baseURL string) (BgImage, bool) {
	parts := css.SplitTop(args, ',')
	if len(parts) != 2 {
		return BgImage{}, false
	}
	img, ok := s.parseBgImage(strings.TrimSpace(parts[0]), baseURL)
	if !ok || img.none() {
		return BgImage{}, false
	}
	v := strings.TrimSpace(parts[1])
	fs, ok := s.parseFilters(v)
	if !ok || fs == nil && !strings.EqualFold(v, "none") {
		return BgImage{}, false
	}
	fs = slices.DeleteFunc(fs, func(f Filter) bool { return f.Name == "url" })
	return BgImage{Filter: &FilterImage{Img: img, Filters: fs}}, true
}

// parseCrossFade parses the arguments of cross-fade(): images or colours,
// each with a percentage. Those without one share what the others leave
// of 100%; percentages that add up to more are scaled down to 100%.
func (s *Style) parseCrossFade(args, baseURL string) (BgImage, bool) {
	var fade []FadeImage
	var given []bool
	sum, nGiven := 0.0, 0
	for _, part := range css.SplitTop(args, ',') {
		f := css.Fields(strings.TrimSpace(part))
		if len(f) == 0 || len(f) > 2 {
			return BgImage{}, false
		}
		pct, has := 0.0, false
		if len(f) == 2 {
			i := 0
			d, ok := css.EvalMath(f[0], nil)
			if !ok || d.Unit != "%" {
				i = 1
				if d, ok = css.EvalMath(f[1], nil); !ok || d.Unit != "%" {
					return BgImage{}, false
				}
			}
			if d.V < 0 || d.V > 100 {
				return BgImage{}, false
			}
			pct, has = d.V, true
			f = append(f[:i], f[i+1:]...)
		}
		var img BgImage
		if c, uc, ok := css.ParseColor(f[0]); ok {
			val, _ := css.ParseColorValue(f[0], css.Color{})
			stop := GradientStop{Color: c, Val: val, Pos: css.Auto}
			if uc {
				stop.Cur = f[0]
			}
			img.Gradient = &Gradient{Angle: 180, Stops: []GradientStop{stop}}
		} else {
			if strings.EqualFold(f[0], "none") {
				return BgImage{}, false
			}
			var ok bool
			if img, ok = s.parseBgImage(f[0], baseURL); !ok {
				return BgImage{}, false
			}
		}
		fade = append(fade, FadeImage{Img: img, Pct: pct})
		given = append(given, has)
		if has {
			sum += pct
			nGiven++
		}
	}
	if len(fade) == 0 {
		return BgImage{}, false
	}
	if nGiven < len(fade) {
		each := max(0, 100-sum) / float64(len(fade)-nGiven)
		for i := range fade {
			if !given[i] {
				fade[i].Pct = each
				sum += each
			}
		}
	}
	if sum > 100 {
		for i := range fade {
			fade[i].Pct *= 100 / sum
		}
	}
	return BgImage{Fade: fade}, true
}
