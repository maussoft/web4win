package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/maussoft/web4win/internal/wpt"
	"golang.org/x/net/html"
)

// TestHTMLProcessingInstructions runs the tree construction tests of
// processing instructions in the Web Platform Tests.
func TestHTMLProcessingInstructions(t *testing.T) {
	root := wpt.Checkout(t, "html/syntax/parsing")
	b, err := os.ReadFile(filepath.Join(root, "html/syntax/parsing/resources/processing-instructions.dat"))
	if err != nil {
		t.Skip(err)
	}
	for _, tc := range strings.Split(string(b), "\n\n#data\n") {
		tc = strings.TrimPrefix(tc, "#data\n")
		data, rest, _ := strings.Cut(tc, "\n#errors\n")
		_, want, _ := strings.Cut(rest, "#document\n")
		want = strings.TrimRight(want, "\n")
		doc, err := ParseHTML(strings.NewReader(data), !strings.Contains(rest, "#script-off\n"))
		if err != nil {
			t.Errorf("%q: %v", data, err)
			continue
		}
		var got strings.Builder
		dumpTree(&got, doc, 0)
		if g := strings.TrimRight(got.String(), "\n"); g != want {
			t.Errorf("%q:\ngot\n%s\nwant\n%s", data, g, want)
		}
	}
}

// TestHTMLCommentReferences checks that character references in comments
// stay as they are.
func TestHTMLCommentReferences(t *testing.T) {
	doc, err := ParseHTML(strings.NewReader(`<!--&amp;--><p title="&amp;">&amp;<!x &lt;><?a b="&lt;"?>`), true)
	if err != nil {
		t.Fatal(err)
	}
	var got strings.Builder
	dumpTree(&got, doc, 0)
	want := `| <!-- &amp; -->
| <html>
|   <head>
|   <body>
|     <p>
|       title="&"
|       "&"
|       <!-- x &lt; -->
|       <?a b="&lt;"?>
`
	if got.String() != want {
		t.Errorf("got\n%s\nwant\n%s", got.String(), want)
	}
}

// dumpTree writes the tree of n as the tree construction tests show it.
func dumpTree(b *strings.Builder, n *html.Node, depth int) {
	line := func(d int, s string) {
		b.WriteString("| " + strings.Repeat("  ", d) + s + "\n")
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch {
		case c.Type == html.ElementNode:
			name := c.Data
			if c.Namespace != "" {
				name = c.Namespace + " " + name
			}
			line(depth, "<"+name+">")
			var attrs []string
			for _, a := range c.Attr {
				k := a.Key
				if a.Namespace != "" {
					k = a.Namespace + " " + k
				}
				attrs = append(attrs, k+`="`+a.Val+`"`)
			}
			slices.Sort(attrs)
			for _, a := range attrs {
				line(depth+1, a)
			}
			if c.Data == "template" && c.Namespace == "" {
				line(depth+1, "content")
				dumpTree(b, c, depth+2)
				continue
			}
		case c.Type == html.TextNode:
			line(depth, `"`+c.Data+`"`)
		case c.Type == html.CommentNode && c.Namespace == PIMark:
			line(depth, "<?"+c.Attr[0].Val+" "+c.Data+"?>")
		case c.Type == html.CommentNode:
			line(depth, "<!-- "+c.Data+" -->")
		case c.Type == html.DoctypeNode:
			line(depth, "<!DOCTYPE "+c.Data+">")
		}
		dumpTree(b, c, depth+1)
	}
}
