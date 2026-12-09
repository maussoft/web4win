package engine

import "testing"

func TestColorScheme(t *testing.T) {
	for _, tc := range []struct {
		v          string
		ok         bool
		dark, pref bool // used dark, with light and with dark preferred
	}{
		{"normal", true, false, false},
		{"light", true, false, false},
		{"dark", true, true, true},
		{"light dark", true, false, true},
		{"dark light", true, false, true},
		{"only dark", true, true, true},
		{"dark only", true, true, true},
		{"custom dark", true, true, true},
		{"only", false, false, false},
		{"only dark only", false, false, false},
		{"light normal", false, false, false},
	} {
		sc, ok := parseColorScheme(tc.v)
		if ok != tc.ok {
			t.Errorf("parseColorScheme(%q) ok = %v", tc.v, ok)
			continue
		}
		if dark, pref := usedDark(sc, false), usedDark(sc, true); ok && (dark != tc.dark || pref != tc.pref) {
			t.Errorf("usedDark(%q) = %v, %v, want %v, %v", sc, dark, pref, tc.dark, tc.pref)
		}
	}
	src := `<svg style='color-scheme: light dark'><rect fill='light-dark(purple, rgb(0, 0, 255))'/><rect fill="LIGHT-DARK(red,lime)"/></svg>`
	if svgDark(src, false) || !svgDark(src, true) || svgDark(`<svg><rect fill='light-dark(red, lime)'/></svg>`, true) {
		t.Error("svgDark does not follow the color-scheme of the root")
	}
	if got, want := darkColors(src), `<svg style='color-scheme: light dark'><rect fill='rgb(0, 0, 255)'/><rect fill="lime"/></svg>`; got != want {
		t.Errorf("darkColors = %s, want %s", got, want)
	}
}
