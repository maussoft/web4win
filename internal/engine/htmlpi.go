package engine

import (
	"io"
	"strings"

	"golang.org/x/net/html"
)

// Processing instructions in HTML, as the declarative partial updates
// proposal adds them to the HTML parser: <?target data> is a processing
// instruction when target starts with an ASCII letter or _, goes on with
// ASCII letters, digits, - and _, and does not start with xml in any case.
// Others stay the bogus comments they were. One ends at the first >, which
// a ? before it is not part of, and one that the end of the input ends is
// dropped.
//
// The parser of x/net/html makes a bogus comment of <?...>, as it does of
// <!--?...-->, and it decodes character references in comments, which the
// HTML standard does not. So ParseHTML first tokenizes the source to find
// its comments, puts a mark after the <? of each that starts so, another
// when the end of the input ends it, and a mark in place of each & in
// comments. After parsing it takes the marks out of the tree, making
// processing instructions of the comments that start with one.

const (
	piOpenMark = "\uFDD0" // after <?
	piEOFMark  = "\uFDD1" // after <? when the end of the input ends it
	ampMark    = "\uFDD2" // in place of & in a comment
)

// ParseHTML parses an HTML document with processing instructions, with
// scripting enabled or not.
func ParseHTML(r io.Reader, scripting bool) (*html.Node, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	s, marked := markPIs(string(b), nil, scripting)
	root, err := html.ParseWithOptions(strings.NewReader(s), html.ParseOptionEnableScripting(scripting))
	if err == nil && marked {
		unmarkPIs(root)
	}
	return root, err
}

// ParseHTMLFragment parses an HTML fragment in context with processing
// instructions, with scripting enabled or not.
func ParseHTMLFragment(s string, context *html.Node, scripting bool) ([]*html.Node, error) {
	s, marked := markPIs(s, context, scripting)
	nodes, err := html.ParseFragmentWithOptions(strings.NewReader(s), context, html.ParseOptionEnableScripting(scripting))
	if err == nil && marked {
		for i := 0; i < len(nodes); i++ {
			if unmarkPIs(nodes[i]) {
				nodes = append(nodes[:i], nodes[i+1:]...)
				i--
			}
		}
	}
	return nodes, err
}

// markPIs puts the marks in s, parsed in context (nil for a document) with
// scripting or not, and reports whether it did. A source that has a mark
// already is left as it is. The tokenizer goes by the start tags as the
// parser has it: foreign content and noscript without scripting have no raw
// text, CDATA sections are only in foreign content.
func markPIs(s string, context *html.Node, scripting bool) (string, bool) {
	if !strings.Contains(s, "<?") && !(strings.Contains(s, "<!") && strings.Contains(s, "&")) ||
		strings.ContainsAny(s, piOpenMark+piEOFMark+ampMark) {
		return s, false
	}
	var z *html.Tokenizer
	if context != nil && context.Type == html.ElementNode && context.Namespace == "" {
		z = html.NewTokenizerFragment(strings.NewReader(s), context.Data)
	} else {
		z = html.NewTokenizer(strings.NewReader(s))
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	foreign := 0 // the depth in svg and math, where CDATA sections are
	if context != nil && context.Namespace != "" {
		foreign = 1
	}
	marked := false
	for at := 0; ; {
		z.AllowCDATA(foreign > 0)
		tt := z.Next()
		if tt == html.ErrorToken {
			b.WriteString(s[at:])
			break
		}
		raw := s[at : at+len(z.Raw())]
		at += len(raw)
		switch tt {
		case html.StartTagToken, html.EndTagToken:
			name, _ := z.TagName()
			if tt == html.StartTagToken && (foreign > 0 || string(name) == "noscript" && !scripting) {
				z.NextIsNotRawText()
			}
			if string(name) == "svg" || string(name) == "math" {
				if tt == html.StartTagToken {
					foreign++
				} else if foreign > 0 {
					foreign--
				}
			}
		case html.CommentToken:
			if rest, ok := strings.CutPrefix(raw, "<?"); ok {
				b.WriteString("<?")
				if strings.HasSuffix(raw, ">") {
					b.WriteString(piOpenMark)
				} else {
					b.WriteString(piEOFMark)
				}
				raw = rest
				marked = true
			}
			if strings.Contains(raw, "&") {
				raw = strings.ReplaceAll(raw, "&", ampMark)
				marked = true
			}
		}
		b.WriteString(raw)
	}
	return b.String(), marked
}

// piUnmarker takes the marks out of a string.
var piUnmarker = strings.NewReplacer("<?"+piOpenMark, "<?", "<?"+piEOFMark, "<?", ampMark, "&")

// unmarkPIs takes the marks out of the tree of n, makes processing
// instructions of the comments that start with one and drops those that the
// end of the input ended. It reports whether n itself is to be dropped.
func unmarkPIs(n *html.Node) bool {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if unmarkPIs(c) {
			n.RemoveChild(c)
		}
		c = next
	}
	for i, a := range n.Attr {
		n.Attr[i].Key, n.Attr[i].Val = piUnmarker.Replace(a.Key), piUnmarker.Replace(a.Val)
	}
	if n.Type != html.CommentNode || n.Namespace != "" || !strings.HasPrefix(n.Data, "?") {
		n.Data = piUnmarker.Replace(n.Data)
		return false
	}
	rest, ok := strings.CutPrefix(n.Data[1:], piOpenMark)
	eof := false
	if !ok {
		rest, ok = strings.CutPrefix(n.Data[1:], piEOFMark)
		eof = ok
	}
	rest = piUnmarker.Replace(rest)
	if !ok {
		n.Data = "?" + rest // a comment <!--?...-->
		return false
	}
	if rest == "" || !(isASCIIAlpha(rest[0]) || rest[0] == '_') {
		if rest == "" && eof {
			return true
		}
		n.Data = "?" + rest
		return false
	}
	end := 0
	for end < len(rest) && (isASCIIAlpha(rest[end]) || rest[end] >= '0' && rest[end] <= '9' || rest[end] == '-' || rest[end] == '_') {
		end++
	}
	target := rest[:end]
	if end < len(rest) && !strings.ContainsRune("\t\n\f\r ?", rune(rest[end])) || strings.HasPrefix(strings.ToLower(target), "xml") {
		n.Data = "?" + rest
		return false
	}
	if eof {
		return true
	}
	data := strings.TrimLeft(rest[end:], "\t\n\f\r ")
	data = strings.TrimSuffix(data, "?")
	n.Namespace, n.Data = PIMark, data
	n.Attr = []html.Attribute{{Key: "target", Val: target}}
	return false
}

func isASCIIAlpha(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }
