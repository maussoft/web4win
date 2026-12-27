package htmlparse

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// run parses src, writing for each script what writes returns for its
// text, and returns the document as markup.
func run(t *testing.T, src string, writes func(code string) []string) string {
	t.Helper()
	doc := &Node{Type: DocumentNode}
	s := NewStream(doc, true)
	s.Append([]byte(src))
	s.Close()
	var exec func(n *Node)
	exec = func(n *Node) {
		code := ""
		if n.FirstChild != nil {
			code = n.FirstChild.Data
		}
		s.PushInsertionPoint()
		for _, w := range writes(code) {
			s.Insert(w)
			for {
				sc := s.Run(true)
				if sc == nil {
					break
				}
				exec(sc)
			}
		}
		s.PopInsertionPoint()
	}
	for !s.Done() {
		if sc := s.Run(false); sc != nil {
			exec(sc)
		}
	}
	var b strings.Builder
	html.Render(&b, doc)
	return b.String()
}

func TestStream(t *testing.T) {
	for _, c := range []struct {
		src    string
		writes map[string][]string
		want   string
	}{
		{"<p>a<script>1</script>b", map[string][]string{"1": {"<i>x", "y</i>"}}, "<html><head></head><body><p>a<script>1</script><i>xy</i>b</p></body></html>"},
		{"<script>1</script>c", map[string][]string{"1": {"<", "!", "-", "-", "x", "-", "-", ">"}}, "<html><head><script>1</script><!--x--></head><body>c</body></html>"},
		{"<body><script>1</script>c", map[string][]string{"1": {"<script>2</script>", "B"}, "2": {"A"}}, "<html><head></head><body><script>1</script><script>2</script>ABc</body></html>"},
		{"<body><script>1</script>/span>", map[string][]string{"1": {"<span>x<"}}, "<html><head></head><body><script>1</script><span>x</span></body></html>"},
		{"<body><script>1</script>abc", map[string][]string{"1": {"&no", "tin;"}}, "<html><head></head><body><script>1</script>∉abc</body></html>"},
	} {
		got := run(t, c.src, func(code string) []string { return c.writes[code] })
		if got != c.want {
			t.Errorf("%q:\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestStreamByChar(t *testing.T) {
	for _, c := range []struct{ write, want string }{
		{"<i id=test>Filler Text</i><b>Filler Text", "<i id=\"test\">Filler Text</i><b>Filler Text</b>"},
		{"<!--comment--><i>x</i>", "<!--comment--><i>x</i>"},
		{"<svg><![CDATA[x]]></svg>", "<svg>x</svg>"},
	} {
		got := run(t, "<body><script>1</script>", func(code string) []string {
			if code != "1" {
				return nil
			}
			return strings.Split(c.write, "")
		})
		want := "<html><head></head><body><script>1</script>" + c.want + "</body></html>"
		if got != want {
			t.Errorf("%q:\n got %s\nwant %s", c.write, got, want)
		}
	}
}
