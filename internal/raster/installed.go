package raster

import (
	"encoding/binary"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/maussoft/web4win/internal/webfont"
	"golang.org/x/image/font/opentype"
)

// installedFace is a face of an installed font family.
type installedFace struct {
	font   *opentype.Font
	system *systemFace // instead of font, in SystemFonts
	weight int
	italic bool
}

// Install adds the sfnt font data to the installed fonts, under each of
// its family names: the legacy and typographic family names of the name
// table, in every language. Install is not safe to call while fonts are
// looked up.
func (fs *Fonts) Install(data []byte) error {
	f, err := opentype.Parse(data)
	if err != nil {
		return err
	}
	info := webfont.ReadInfo(data)
	face := installedFace{font: f, weight: info.Weight, italic: info.Italic}
	if face.weight == 0 {
		face.weight = 400
	}
	if fs.families == nil {
		fs.families = map[string][]installedFace{}
	}
	for _, n := range familyNames(webfont.Table(data, "name")) {
		fs.families[n] = append(fs.families[n], face)
	}
	return nil
}

// familyNames returns the family names (name IDs 1 and 16) of a name
// table, in lower case and without duplicates.
func familyNames(t []byte) []string {
	be := binary.BigEndian
	if len(t) < 6 {
		return nil
	}
	count, base := int(be.Uint16(t[2:])), int(be.Uint16(t[4:]))
	var out []string
	for i := range count {
		r := 6 + 12*i
		if r+12 > len(t) {
			break
		}
		platform, enc := be.Uint16(t[r:]), be.Uint16(t[r+2:])
		id := be.Uint16(t[r+6:])
		n, off := int(be.Uint16(t[r+8:])), base+int(be.Uint16(t[r+10:]))
		if id != 1 && id != 16 || off+n > len(t) {
			continue
		}
		b := t[off : off+n]
		var s string
		switch {
		case platform == 0 || platform == 3:
			u := make([]uint16, len(b)/2)
			for j := range u {
				u[j] = be.Uint16(b[2*j:])
			}
			s = string(utf16.Decode(u))
		case platform == 1 && enc == 0:
			// Mac Roman: only its ASCII part is read.
			s = strings.Map(func(r rune) rune {
				if r >= 0x80 {
					return -1
				}
				return r
			}, string(b))
		default:
			continue
		}
		s = strings.ToLower(s)
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// matchInstalled picks the face of an installed family as the font
// matching of CSS does: by style, then by weight. It tells whether the
// face is to be made bold or slanted.
func matchInstalled(fam []installedFace, weight int, italic bool) (f installedFace, bold, slant bool) {
	var cands []installedFace
	for _, f := range fam {
		if f.italic == italic {
			cands = append(cands, f)
		}
	}
	if len(cands) == 0 {
		cands = fam
	}
	best := -1
	// better tells whether a face of weight a is preferred to one of b.
	better := func(a, b int) bool {
		rank := func(x int) (int, int) {
			switch {
			case x == weight:
				return 0, 0
			case weight >= 400 && weight <= 500 && x > weight && x <= 500:
				return 1, x - weight
			case weight <= 500 && x < weight:
				return 2, weight - x
			case weight > 500 && x > weight:
				return 1, x - weight
			case weight > 500:
				return 2, weight - x
			default: // above, for weights up to 500
				return 3, x - weight
			}
		}
		ra, da := rank(a)
		rb, db := rank(b)
		return ra < rb || ra == rb && da < db
	}
	for i, c := range cands {
		if best < 0 || better(c.weight, cands[best].weight) {
			best = i
		}
	}
	f = cands[best]
	return f, weight >= 600 && f.weight < 600, italic && !f.italic
}
