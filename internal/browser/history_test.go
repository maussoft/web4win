package browser

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func urls(v []Visit) []string {
	var out []string
	for _, x := range v {
		out = append(out, x.URL)
	}
	return out
}

func TestHistoryAddDedup(t *testing.T) {
	h := OpenHistory("")
	h.Add("https://example.com/", "Example")
	h.Add("https://go.dev/doc", "Docs")
	h.Add("https://EXAMPLE.com", "")
	h.Add("about:home", "New tab")
	h.Add("data:text/html,x", "")
	got := h.Recent(10)
	if len(got) != 2 || got[0].URL != "https://EXAMPLE.com" || got[0].Title != "Example" || got[1].URL != "https://go.dev/doc" {
		t.Fatalf("got %+v", got)
	}
	for i := range MaxHistory + 10 {
		h.Add(fmt.Sprintf("https://site%d.test/", i), "")
	}
	if n := len(h.Recent(1000)); n != MaxHistory {
		t.Errorf("kept %d visits, want %d", n, MaxHistory)
	}
}

func TestHistoryMatch(t *testing.T) {
	h := OpenHistory("")
	h.Add("https://www.example.com/", "Example Domain")
	h.Add("https://news.ycombinator.com/", "Hacker News")
	h.Add("https://en.wikipedia.org/wiki/Example", "Example - Wikipedia")
	h.Add("https://exam.test/", "")
	h.Add("https://go.dev/", "The Go Programming Language")

	cases := []struct {
		q    string
		want []string
	}{
		// URL prefixes first (most recent first), then titles and URLs
		// that contain it.
		{"exam", []string{"https://exam.test/", "https://www.example.com/", "https://en.wikipedia.org/wiki/Example"}},
		{"https://www.exa", []string{"https://www.example.com/"}},
		{"www.exa", []string{"https://www.example.com/"}},
		{"news", []string{"https://news.ycombinator.com/"}},
		{"hacker", []string{"https://news.ycombinator.com/"}},
		{"program", []string{"https://go.dev/"}},
		{"go lang", []string{"https://go.dev/"}},
		{"WIKI", []string{"https://en.wikipedia.org/wiki/Example"}},
		{"nothing", nil},
		{"  ", nil},
	}
	for _, c := range cases {
		got := urls(h.Match(c.q, 8))
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("Match(%q) = %v, want %v", c.q, got, c.want)
		}
	}
	if got := h.Match("e", 2); len(got) != 2 {
		t.Errorf("Match with a limit of 2 gave %d", len(got))
	}
}

func TestHistoryRemove(t *testing.T) {
	h := OpenHistory("")
	h.Add("https://a.test/", "A")
	h.Add("https://b.test/", "B")
	h.Remove("https://a.test")
	if got := urls(h.Recent(10)); fmt.Sprint(got) != "[https://b.test/]" {
		t.Errorf("after Remove: %v", got)
	}
}

func TestHistoryFileMerge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "history.json")
	// Two windows with the same file.
	w1 := OpenHistory(path)
	w2 := OpenHistory(path)
	w1.Add("https://one.test/", "One")
	if err := w1.Save(); err != nil {
		t.Fatal(err)
	}
	w2.Add("https://two.test/", "Two")
	if err := w2.Save(); err != nil {
		t.Fatal(err)
	}
	// w2 kept what w1 saved, and w1 sees what w2 saved.
	if got := urls(w1.Recent(10)); fmt.Sprint(got) != "[https://two.test/ https://one.test/]" {
		t.Errorf("w1 sees %v", got)
	}
	// A removal in one window is not undone by the save of another.
	w1.Remove("https://two.test/")
	if err := w1.Save(); err != nil {
		t.Fatal(err)
	}
	w2.Add("https://three.test/", "")
	if err := w2.Save(); err != nil {
		t.Fatal(err)
	}
	w1.Save()
	if got := urls(OpenHistory(path).Recent(10)); fmt.Sprint(got) != "[https://three.test/ https://one.test/]" {
		t.Errorf("after the saves: %v", got)
	}

	// A broken file is an empty history.
	os.WriteFile(path, []byte("{not json"), 0o644)
	if got := OpenHistory(path).Recent(10); len(got) != 0 {
		t.Errorf("broken file gave %v", got)
	}
}

func TestHistoryVisited(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	h := OpenHistory(path)
	h.Add("https://example.com/", "Example")
	h.Visit("https://example.com/doc#part")
	h.Visit("about:home")
	for u, want := range map[string]bool{
		"https://EXAMPLE.com":          true,
		"https://example.com/doc#part": true,
		"https://example.com/doc":      false,
		"about:home":                   false,
	} {
		if got := h.Visited(u); got != want {
			t.Errorf("visited %s: %v, want %v", u, got, want)
		}
	}
	if n := len(h.Recent(10)); n != 1 {
		t.Errorf("%d pages in the list, want 1", n)
	}
	if err := h.Save(); err != nil {
		t.Fatal(err)
	}
	// What was only visited is not in the file.
	other := OpenHistory(path)
	if !other.Visited("https://example.com/") || other.Visited("https://example.com/doc#part") {
		t.Error("the file has other pages than the list")
	}
	h.Visit("https://example.com/")
	h.Remove("https://example.com/")
	if h.Visited("https://example.com/") {
		t.Error("a removed page is still visited")
	}
}
