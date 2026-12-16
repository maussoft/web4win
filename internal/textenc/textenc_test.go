package textenc

import "testing"

func TestLookup(t *testing.T) {
	for label, want := range map[string]string{" UTF8\n": "UTF-8", "KOI8-r": "KOI8-R", "latin1": "windows-1252", "sjis": "Shift_JIS", "x-user-defined": "x-user-defined", "utf-16": "UTF-16LE"} {
		if got, ok := Lookup(label); !ok || got != want {
			t.Errorf("Lookup(%q) = %q, %v, want %q", label, got, ok, want)
		}
	}
	for _, label := range []string{"utf-32", "\u212aoi8-r", "utf-8\v", "\u00a0utf-8", ""} {
		if got, ok := Lookup(label); ok {
			t.Errorf("Lookup(%q) = %q, want none", label, got)
		}
	}
}

func TestDecode(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want string
	}{
		{"UTF-8", "\xef\xbb\xbfa\xe2\x82b\xf0\x9f\x98", "a\ufffdb\ufffd"},
		{"UTF-8", "\xed\xa0\x80", "\ufffd\ufffd\ufffd"},
		{"UTF-16LE", "\xff\xfea\x00\x00\xd8b\x00c", "a\ufffdb\ufffd"},
		{"UTF-16BE", "\xd8\x3d\xde\x00", "\U0001f600"},
		{"windows-1252", "\x80\x81", "€\u0081"},
		{"Shift_JIS", "\x82\xa0", "あ"},
		{"replacement", "abc", "\ufffd"},
	} {
		if got := Decode([]byte(c.in), c.name); got != c.want {
			t.Errorf("Decode(%q, %s) = %q, want %q", c.in, c.name, got, c.want)
		}
	}
	// A sequence cut between chunks.
	d := NewDecoder("UTF-8", true, false)
	a, err1 := d.Decode([]byte("\xe2\x82"), true)
	b, err2 := d.Decode([]byte("\xac"), false)
	if a+b != "€" || err1 != nil || err2 != nil {
		t.Errorf("streaming: %q %q %v %v", a, b, err1, err2)
	}
	if _, err := NewDecoder("UTF-8", true, false).Decode([]byte("\xff"), false); err == nil {
		t.Error("a fatal decoder did not fail")
	}
}

func TestEncoder(t *testing.T) {
	enc := NewEncoder("Shift_JIS")
	if got := string(EncodeHTML(enc, "aあ¥−Ā")); got != "a\x82\xa0\\\x81|&#256;" {
		t.Errorf("Shift_JIS: %q", got)
	}
	if NewEncoder("UTF-16LE") != nil {
		t.Error("UTF-16 does not encode forms in UTF-8")
	}
}
