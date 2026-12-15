package engine

import "testing"

func TestReadyCounterStyles(t *testing.T) {
	format := func(n int, style string) string {
		bd := &builder{d: &Document{}}
		return bd.formatCounter(n, style)
	}
	for _, c := range []struct {
		style string
		n     int
		want  string
	}{
		{"thai", 105, "๑๐๕"},
		{"hebrew", 15, "טו"},
		{"hebrew", 10999, "י׳תתקצט"},
		{"hebrew", 999999, "תתקצט׳תתקצט"},
		{"hebrew", 1000000, "1000000"},
		{"hiragana", 49, "ああ"},
		{"cjk-earthly-branch", 13, "一三"},
		{"simp-chinese-informal", 0, "零"},
		{"simp-chinese-informal", 12, "十二"},
		{"simp-chinese-informal", 101, "一百零一"},
		{"simp-chinese-informal", 10010, "一万零十"},
		{"simp-chinese-informal", 100000001, "一亿零一"},
		{"simp-chinese-formal", 6001, "陆仟零壹"},
		{"trad-chinese-informal", -3, "負三"},
		{"japanese-informal", 1111, "千百十一"},
		{"japanese-informal", 10000, "一万"},
		{"japanese-formal", 6001, "六阡壱"},
		{"korean-hangul-formal", 6001, "육천일"},
		{"korean-hangul-formal", -1, "마이너스 일"},
		{"korean-hanja-informal", 10000, "萬"},
		{"ethiopic-numeric", 100, "፻"},
		{"ethiopic-numeric", 78010092, "፸፰፻፩፼፺፪"},
		{"ethiopic-numeric", 780100000092, "፸፰፻፩፼፼፺፪"},
	} {
		if got := format(c.n, c.style); got != c.want {
			t.Errorf("%d in %s: got %q, want %q", c.n, c.style, got, c.want)
		}
	}
}

func TestDisclosureSymbol(t *testing.T) {
	for _, c := range []struct {
		open    bool
		wm, dir string
		want    string
	}{
		{false, "", "", "▸"},
		{false, "", "rtl", "◂"},
		{false, "vertical-rl", "", "▾"},
		{false, "vertical-lr", "rtl", "▴"},
		{true, "", "rtl", "▾"},
		{true, "vertical-rl", "", "◂"},
		{true, "vertical-lr", "", "▸"},
	} {
		if got := disclosureSymbol(c.open, &Style{WritingMode: c.wm, Direction: c.dir}); got != c.want {
			t.Errorf("open %v in %q %q: got %q, want %q", c.open, c.wm, c.dir, got, c.want)
		}
	}
}

func TestSubstituteVarsKeepsTokensApart(t *testing.T) {
	vars := map[string]string{"--a": "orange", "--dash": "-", "--0": "green"}
	lookup := func(n string) (string, bool) { v, ok := vars[n]; return v, ok }
	for in, want := range map[string]string{
		"var(--a)red":       "orange red",
		"var(--dash)-":      "- -",
		"1px var(--a), x":   "1px orange, x",
		"var(--\\30)":       "green",
		"calc(var(--x, 2))": "calc(2)",
	} {
		if got, ok := substituteVars(in, lookup, 0); !ok || got != want {
			t.Errorf("%q: got %q, %v, want %q", in, got, ok, want)
		}
	}
}

func TestQuotesFor(t *testing.T) {
	for lang, want := range map[string]string{
		"": "“", "fr-FR": "«", "fr-CH": "‹", "JA": "「", "zh-TW": "「", "zh-Hans": "“", "zz": "“", "de-DE": "„",
	} {
		q := quotesFor(lang)
		if got := q[0]; lang == "fr-CH" {
			got = q[2]
			if got != want {
				t.Errorf("%q: inner %q, want %q", lang, got, want)
			}
		} else if got != want {
			t.Errorf("%q: %q, want %q", lang, got, want)
		}
	}
}
