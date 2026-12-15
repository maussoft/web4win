package engine

import (
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

// upperCase maps s to upper case with the full mappings of Unicode and
// those of the language tag. Greek and Lithuanian are done here, as
// x/text drops the dialytika of Greek and composes what Lithuanian leaves.
func upperCase(tag language.Tag, s string) string {
	switch b, _ := tag.Base(); b.String() {
	case "el":
		return greekUpper(s)
	case "lt":
		return cases.Upper(language.Und).String(lithuanianUpper(s))
	}
	return cases.Upper(tag).String(s)
}

// lithuanianUpper removes the combining dot above after a soft-dotted
// letter, with no mark of combining class 0 or 230 between them, as
// SpecialCasing does for Lithuanian (After_Soft_Dotted).
func lithuanianUpper(s string) string {
	if !strings.ContainsRune(s, 0x307) {
		return s
	}
	var b strings.Builder
	dotted := false
	for _, r := range s {
		switch {
		case r == 0x307 && dotted:
			continue
		case SoftDotted(r):
			dotted = true
		case !isMark(r) || r <= 0x314 || r >= 0x33d && r <= 0x344 || r == 0x346 || r >= 0x34a && r <= 0x34c:
			// A base, or a mark of class 230 above (not those below).
			dotted = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

// SoftDotted tells whether r has the Soft_Dotted property: its dot goes
// when an accent is put above it.
func SoftDotted(r rune) bool {
	switch r {
	case 'i', 'j', 0x12f, 0x249, 0x268, 0x29d, 0x2b2, 0x3f3, 0x456, 0x458, 0x1d62, 0x1d96, 0x1da4, 0x1da8,
		0x1e2d, 0x1ecb, 0x2071, 0x2148, 0x2149, 0x2c7c:
		return true
	}
	return false
}

// The diacritics of Greek letters, as greekUpper sees them.
const (
	grAccent    = 1 << iota // tonos, oxia, varia, perispomeni, psili, dasia
	grDialytika             // the diaeresis
	grYpogegrammeni
)

// greekDiacritic returns what the combining mark r is to greekUpper, or 0.
func greekDiacritic(r rune) int {
	switch r {
	case 0x300, 0x301, 0x302, 0x303, 0x311, 0x313, 0x314, 0x342, 0x343:
		return grAccent
	case 0x308:
		return grDialytika
	case 0x344:
		return grAccent | grDialytika
	case 0x345:
		return grYpogegrammeni
	}
	return 0
}

// greekUpper maps s to upper case by the Greek rules of CLDR: the accents
// go, a diaeresis stays, an iota or upsilon after an accented vowel gets
// one (as the accent kept it from forming a diphthong), the disjunctive ή
// keeps its tonos, and an ypogegrammeni becomes a capital iota.
func greekUpper(s string) string {
	rs := []rune(s)
	var b strings.Builder
	cased := false        // the text so far ends in a cased letter
	accentBefore := false // and that is a vowel with an accent and no diaeresis
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		d := []rune(norm.NFD.String(string(r)))
		base := d[0]
		if !unicode.Is(unicode.Greek, base) || !unicode.IsLetter(base) {
			b.WriteString(cases.Upper(language.Und).String(string(r)))
			if !caseIgnorable(r) {
				cased = isCased(r)
				accentBefore = false
			}
			continue
		}
		flags, ypo := 0, 0
		for _, m := range d[1:] {
			f := greekDiacritic(m)
			flags |= f
			if f&grYpogegrammeni != 0 {
				ypo++
			}
		}
		precomposed := flags&grAccent != 0
		for i+1 < len(rs) && greekDiacritic(rs[i+1]) != 0 {
			i++
			f := greekDiacritic(rs[i])
			flags |= f
			if f&grYpogegrammeni != 0 {
				ypo++
			}
		}
		up := unicode.ToUpper(base)
		vowel := strings.ContainsRune("ΑΕΗΙΟΥΩ", up)
		if vowel && accentBefore && (up == 'Ι' || up == 'Υ') {
			flags |= grDialytika
		}
		accentBefore = vowel && flags&(grAccent|grDialytika) == grAccent
		tonos := false
		if up == 'Η' && flags&grAccent != 0 && ypo == 0 && !cased && !followedByCased(rs[i+1:]) {
			// The disjunctive ή ("or").
			if precomposed {
				up = 'Ή'
			} else {
				tonos = true
			}
		} else if flags&grDialytika != 0 {
			switch up {
			case 'Ι':
				up, flags = 'Ϊ', flags&^grDialytika
			case 'Υ':
				up, flags = 'Ϋ', flags&^grDialytika
			}
		}
		b.WriteRune(up)
		if flags&grDialytika != 0 {
			b.WriteRune(0x308)
		}
		if tonos {
			b.WriteRune(0x301)
		}
		for range ypo {
			b.WriteRune('Ι')
		}
		cased = true
	}
	return b.String()
}

// followedByCased tells whether a cased letter comes first in rs, after
// case-ignorable characters.
func followedByCased(rs []rune) bool {
	for _, r := range rs {
		if !caseIgnorable(r) {
			return isCased(r)
		}
	}
	return false
}

func isCased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r)
}

// caseIgnorable approximates the Case_Ignorable property.
func caseIgnorable(r rune) bool {
	switch r {
	case '\'', '.', ':', '^', '`', 0xb7, 0x2018, 0x2019, 0x2024, 0xfe13, 0xfe52, 0xfe55, 0xff07, 0xff0e, 0xff1a:
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}

// mathItalic returns the mathematical italic form of r, as
// text-transform: math-auto maps it (the italic mappings of MathML Core).
func mathItalic(r rune) (rune, bool) {
	switch {
	case r == 'h':
		return 0x210e, true
	case r >= 'A' && r <= 'Z':
		return 0x1d434 + r - 'A', true
	case r >= 'a' && r <= 'z':
		return 0x1d44e + r - 'a', true
	case r == 0x3f4:
		return 0x1d6f3, true
	case r >= 0x391 && r <= 0x3a9 && r != 0x3a2:
		return 0x1d6e2 + r - 0x391, true
	case r >= 0x3b1 && r <= 0x3c9:
		return 0x1d6fc + r - 0x3b1, true
	}
	if i, ok := map[rune]rune{0x131: 0x1d6a4, 0x237: 0x1d6a5, 0x2207: 0x1d6fb, 0x2202: 0x1d715, 0x3f5: 0x1d716,
		0x3d1: 0x1d717, 0x3f0: 0x1d718, 0x3d5: 0x1d719, 0x3f1: 0x1d71a, 0x3d6: 0x1d71b}[r]; ok {
		return i, true
	}
	return r, false
}
