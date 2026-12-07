package fetch

import (
	"net/http"
	"net/url"
	"testing"
)

func TestPercentDecode(t *testing.T) {
	cases := map[string]string{
		"%3Csvg width='100%'%3E": "<svg width='100%'>",
		"a%2":                    "a%2",
		"%zz%41":                 "%zzA",
	}
	for in, want := range cases {
		if got := percentDecode(in); got != want {
			t.Errorf("percentDecode(%q) = %q, want %q", in, got, want)
		}
	}
}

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

func TestSecure(t *testing.T) {
	for in, want := range map[string]string{
		"http://example.com/a?b=1":  "https://example.com/a?b=1",
		"HTTP://example.com:80/":    "https://example.com/",
		"http://example.com:8080/":  "https://example.com:8080/",
		"https://example.com/":      "https://example.com/",
		"http://localhost:8000/":    "http://localhost:8000/",
		"http://app.localhost/":     "http://app.localhost/",
		"http://127.0.0.1:5000/":    "http://127.0.0.1:5000/",
		"http://[::1]/":             "http://[::1]/",
		"http://192.168.1.1/":       "https://192.168.1.1/",
		"http://localhost.example/": "https://localhost.example/",
	} {
		u, _ := url.Parse(in)
		Secure(u)
		if u.String() != want {
			t.Errorf("%s: %s, want %s", in, u, want)
		}
	}
}

func TestRedirectToHTTP(t *testing.T) {
	c := New()
	req, _ := http.NewRequest(http.MethodGet, "http://example.com/next", nil)
	if err := c.hc.CheckRedirect(req, nil); err != nil {
		t.Fatal(err)
	}
	if req.URL.String() != "https://example.com/next" {
		t.Fatalf("redirect to %s", req.URL)
	}
}

func TestDecodeSVG(t *testing.T) {
	if !IsImageType("image/svg+xml") {
		t.Fatal("svg is not an image type")
	}
	img, err := DecodeImage([]byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="16" height="8"><rect width="16" height="8"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 32 || b.Dy() != 16 {
		t.Fatalf("drawn at %v, want twice its size", b)
	}
}
