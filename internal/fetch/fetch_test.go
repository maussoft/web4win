package fetch

import (
	"net/http"
	"testing"
)

func TestFilename(t *testing.T) {
	cases := []struct{ url, cd, ct, want string }{
		{"https://x/files/Firefox%20Setup%20161.exe", "", "", "Firefox Setup 161.exe"},
		{"https://x/dl?id=1", `attachment; filename="ChromeSetup.exe"`, "", "ChromeSetup.exe"},
		{"https://x/dl", `attachment; filename="..\..\Windows\evil.exe"`, "", "evil.exe"},
		{"https://x/dl", `attachment; filename="a:b*c?.txt"`, "", "a_b_c_.txt"},
		{"https://x/con.txt", "", "", "_con.txt"},
		{"https://x/NUL", "", "", "_NUL"},
		{"https://x/", "", "application/pdf", "download.pdf"},
		{"https://x/latest/winx64/", "", "", "winx64"},
		{"https://x/ .. ", "", "", "download"},
	}
	for _, c := range cases {
		r := &Response{URL: c.url, Header: http.Header{}, ContentType: c.ct}
		if c.cd != "" {
			r.Header.Set("Content-Disposition", c.cd)
		}
		if got := r.Filename(); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.url, c.cd, got, c.want)
		}
	}
}

func TestDecodeText(t *testing.T) {
	if got := DecodeText([]byte("caf\xe9"), "text/plain; charset=iso-8859-1"); got != "café" {
		t.Errorf("latin1: %q", got)
	}
	if got := DecodeText([]byte(`<meta charset="windows-1252"><p>caf`+"\xe9"), "text/html"); got[len(got)-2:] != "é" {
		t.Errorf("meta charset: %q", got)
	}
	if got := DecodeText([]byte("\xef\xbb\xbfhi"), ""); got != "hi" {
		t.Errorf("BOM: %q", got)
	}
}
