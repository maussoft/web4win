package raster

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"log"
	"math"
	"os"
	"strings"
	"sync"

	tsfont "github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/fontscan"
	"github.com/maussoft/web4win/internal/engine"
)

// SystemFonts are the fonts installed on the computer. Fonts draws with
// them instead of with the Go fonts when they are in its System field.
type SystemFonts struct {
	families map[string][]installedFace // by name in lower case without spaces
	all      []*systemFace

	mu sync.Mutex // for loading
}

// systemFace is a face of an installed font, loaded when it is first used.
type systemFace struct {
	family  string // in lower case without spaces
	weight  int
	italic  bool
	stretch float64 // 1 for normal
	has     func(rune) bool
	open    func() (*ot.Loader, io.Closer, error)

	loaded   bool
	face     *tsfont.Face // nil when it cannot be drawn
	variable bool         // has an axis for the weight
}

// LoadSystemFonts finds the installed fonts. It keeps an index of them in
// cacheDir, which makes it faster the next time.
func LoadSystemFonts(cacheDir string) (*SystemFonts, error) {
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return nil, err
	}
	fps, err := fontscan.SystemFonts(log.New(io.Discard, "", 0), cacheDir)
	if err != nil {
		return nil, err
	}
	s := &SystemFonts{}
	for _, fp := range fps {
		loc := fp.Location
		s.add(&systemFace{
			family: fp.Family, weight: int(fp.Aspect.Weight), italic: fp.Aspect.Style == tsfont.StyleItalic,
			stretch: float64(fp.Aspect.Stretch), has: fp.Runes.Contains,
			open: func() (*ot.Loader, io.Closer, error) {
				f, err := os.Open(loc.File)
				if err != nil {
					return nil, nil, err
				}
				lds, err := ot.NewLoaders(f)
				if err == nil && int(loc.Index) >= len(lds) {
					err = errors.New("no such font in the collection")
				}
				if err != nil {
					f.Close()
					return nil, nil, err
				}
				return lds[loc.Index], f, nil
			},
		})
	}
	return s, nil
}

// addData adds a font file as an installed font of family.
func (s *SystemFonts) addData(family string, weight int, italic bool, data []byte) {
	face := parseTS(data)
	s.add(&systemFace{family: tsfont.NormalizeFamily(family), weight: weight, italic: italic, stretch: 1,
		has: func(r rune) bool { g, ok := face.NominalGlyph(r); return ok && g != 0 },
		open: func() (*ot.Loader, io.Closer, error) {
			ld, err := ot.NewLoader(bytes.NewReader(data))
			return ld, io.NopCloser(nil), err
		}})
}

func (s *SystemFonts) add(f *systemFace) {
	if f.weight == 0 {
		f.weight = 400
	}
	if f.stretch == 0 {
		f.stretch = 1
	}
	if s.families == nil {
		s.families = map[string][]installedFace{}
	}
	s.families[f.family] = append(s.families[f.family], installedFace{system: f, weight: f.weight, italic: f.italic})
	s.all = append(s.all, f)
}

// load returns the font of f, or nil when it cannot be drawn.
func (s *SystemFonts) load(f *systemFace) *tsfont.Face {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f.loaded {
		return f.face
	}
	f.loaded = true
	ld, file, err := f.open()
	if err != nil {
		return nil
	}
	defer file.Close()
	ft, err := tsfont.NewFont(ld)
	if err != nil {
		return nil
	}
	f.face = tsfont.NewFace(ft)
	if t, err := ld.RawTable(ot.MustNewTag("fvar")); err == nil {
		f.variable = hasAxis(t, "wght")
	}
	return f.face
}

// hasAxis tells whether an fvar table has the axis tag.
func hasAxis(t []byte, tag string) bool {
	be := binary.BigEndian
	if len(t) < 16 {
		return false
	}
	at, n, size := int(be.Uint16(t[4:])), int(be.Uint16(t[8:])), int(be.Uint16(t[10:]))
	for i := range n {
		p := at + i*size
		if p+4 > len(t) {
			break
		}
		if string(t[p:p+4]) == tag {
			return true
		}
	}
	return false
}

// The installed fonts that stand in for the generic families, the first
// that there is.
var (
	sansFonts  = []string{"notosans", "dejavusans", "liberationsans", "arimo", "opensans", "roboto", "ubuntu", "cantarell", "freesans", "nimbussans"}
	serifFonts = []string{"notoserif", "liberationserif", "dejavuserif", "tinos", "freeserif", "nimbusroman"}
	monoFonts  = []string{"dejavusansmono", "notosansmono", "liberationmono", "cousine", "ubuntumono", "freemono", "nimbusmonops"}

	genericFonts = map[string][]string{
		"sans-serif": sansFonts, "system-ui": sansFonts, "ui-sans-serif": sansFonts, "ui-rounded": sansFonts,
		"-apple-system": sansFonts, "blinkmacsystemfont": sansFonts, "cursive": sansFonts, "fantasy": sansFonts,
		"serif": serifFonts, "ui-serif": serifFonts,
		"monospace": monoFonts, "ui-monospace": monoFonts,
	}

	// The fonts with the same widths as those that come with Windows.
	metricFonts = map[string][]string{
		"arial":         {"liberationsans", "arimo", "nimbussans"},
		"helvetica":     {"liberationsans", "arimo", "nimbussans"},
		"timesnewroman": {"liberationserif", "tinos", "nimbusroman"},
		"times":         {"liberationserif", "tinos", "nimbusroman"},
		"couriernew":    {"liberationmono", "cousine", "nimbusmonops"},
		"courier":       {"liberationmono", "cousine", "nimbusmonops"},
		"calibri":       {"carlito"},
		"cambria":       {"caladea"},
		"georgia":       {"gelasio"},
	}
)

// find returns the face for a family of a font-family list, with whether
// it is to be made bold or slanted, and nil when there is none. generic
// tells that the family is a generic one, after which no other is needed.
func (s *SystemFonts) find(family string, d engine.FontDesc) (f *systemFace, bold, slant, generic bool) {
	lf := strings.ToLower(family)
	names, generic := genericFonts[lf]
	if !generic {
		n := tsfont.NormalizeFamily(family)
		names = append([]string{n}, metricFonts[n]...)
	}
	for _, n := range names {
		if fam := s.families[n]; fam != nil {
			if f, bold, slant = s.match(fam, d); f != nil {
				return f, bold, slant, generic
			}
		}
	}
	if generic && len(s.all) > 0 {
		// None of the usual ones: any font with letters.
		f, bold, slant = s.fallback('x', d)
	}
	return f, bold, slant, generic
}

// match picks the face of a family: by width, then by style and weight.
func (s *SystemFonts) match(fam []installedFace, d engine.FontDesc) (f *systemFace, bold, slant bool) {
	want := 1.0
	if d.Stretch > 0 {
		want = d.Stretch / 100
	}
	dist := math.Inf(1)
	var cands []installedFace
	for _, c := range fam {
		if s.load(c.system) == nil {
			continue
		}
		switch e := math.Abs(c.system.stretch - want); {
		case e < dist:
			dist, cands = e, []installedFace{c}
		case e == dist:
			cands = append(cands, c)
		}
	}
	if len(cands) == 0 {
		return nil, false, false
	}
	m, bold, slant := matchInstalled(cands, d.Weight, d.Italic)
	return m.system, bold && !m.system.variable, slant
}

// fallback returns the face for a character that the fonts asked for do
// not have, or nil.
func (s *SystemFonts) fallback(r rune, d engine.FontDesc) (f *systemFace, bold, slant bool) {
	mono, serif := false, false
	for _, fam := range d.Family {
		g := genericFonts[strings.ToLower(fam)]
		mono = mono || len(g) > 0 && g[0] == monoFonts[0]
		serif = serif || len(g) > 0 && g[0] == serifFonts[0]
	}
	cjk := cjkRegion(d.Lang)
	failed := map[*systemFace]bool{}
	for {
		var best *systemFace
		bestScore := math.Inf(1)
		for _, c := range s.all {
			if failed[c] || !c.has(r) {
				continue
			}
			v := float64(fallbackRank(c.family, r, cjk, mono, serif))*1000 + math.Abs(float64(c.weight-d.Weight)) + 200*math.Abs(c.stretch-1)
			if c.italic != d.Italic {
				v += 50
			}
			if v < bestScore || v == bestScore && c.family < best.family {
				best, bestScore = c, v
			}
		}
		if best == nil {
			return nil, false, false
		}
		if s.load(best) != nil {
			return best, d.Weight >= 600 && best.weight < 600 && !best.variable, d.Italic && !best.italic
		}
		failed[best] = true
	}
}

// fallbackRank orders the families that have r, the lowest first.
func fallbackRank(family string, r rune, cjk string, mono, serif bool) int {
	rank := 20
	switch {
	case strings.Contains(family, "emoji"):
		if r >= 0x1f000 {
			return -1
		}
		return 40
	case strings.HasPrefix(family, "notosans"):
		rank = 0
	case strings.HasPrefix(family, "notoserif"):
		rank = 2
	case strings.HasPrefix(family, "dejavu"), strings.HasPrefix(family, "liberation"):
		rank = 3
	case strings.HasPrefix(family, "noto"):
		rank = 6
	case strings.HasPrefix(family, "free"):
		rank = 8
	}
	if serif != strings.Contains(family, "serif") {
		rank += 3
	}
	if mono != strings.Contains(family, "mono") {
		rank += 4
	}
	if strings.Contains(family, "cjk") && !strings.HasSuffix(family, cjk) {
		rank += 2
	}
	return rank
}

// cjkRegion is the end of the name of the Noto CJK fonts with the forms
// of the characters for a language.
func cjkRegion(lang string) string {
	l := strings.ToLower(lang)
	switch {
	case strings.HasPrefix(l, "ja"):
		return "jp"
	case strings.HasPrefix(l, "ko"):
		return "kr"
	case strings.HasPrefix(l, "zh-hk"), strings.HasPrefix(l, "zh-hant-hk"):
		return "hk"
	case strings.HasPrefix(l, "zh-tw"), strings.HasPrefix(l, "zh-hant"):
		return "tc"
	}
	return "sc"
}
