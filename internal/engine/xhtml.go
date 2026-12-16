package engine

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	nsXHTML = "http://www.w3.org/1999/xhtml"
	nsSVG   = "http://www.w3.org/2000/svg"
	nsMath  = "http://www.w3.org/1998/Math/MathML"
	// nsNone is the Namespace of an element in no namespace.
	nsNone = "-"
)

// ParseXHTML parses an XHTML document, one served as application/xhtml+xml.
// Unlike HTML it has no implied elements, a CDATA section is text and an
// empty element tag such as <div/> has no content. A document that is not
// well-formed XML is parsed as HTML.
func ParseXHTML(r io.Reader, pageURL string) (*Document, error) {
	src, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	root, err := parseXML(src)
	if err != nil {
		return Parse(bytes.NewReader(src), pageURL)
	}
	return makeDocument(root, pageURL, pageURL, true), nil
}

// parseXML builds the tree of an XHTML document in the form the HTML parser
// gives: HTML elements have no namespace, SVG and MathML elements "svg" and
// "math".
func parseXML(src []byte) (*html.Node, error) { return parseXMLTree(src, true) }

// parseXMLTree is parseXML; without xhtml an element in no namespace is
// in none, the root too, rather than taken as XHTML.
func parseXMLTree(src []byte, xhtml bool) (*html.Node, error) {
	dec := xml.NewDecoder(bytes.NewReader(src))
	dec.Entity = xml.HTMLEntity
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	root := &html.Node{Type: html.DocumentNode}
	cur := root
	noNS := false // the root element has no namespace
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch tok := tok.(type) {
		case xml.StartElement:
			n := &html.Node{Type: html.ElementNode}
			switch tok.Name.Space {
			case nsSVG:
				n.Namespace = "svg"
			case nsMath:
				n.Namespace = "math"
			case "":
				// In no namespace, under a root that has one, as with
				// xmlns="". A document without any is taken as XHTML.
				if cur != root && !noNS || !xhtml {
					n.Namespace = nsNone
				}
			case nsXHTML:
			default:
				n.Namespace = tok.Name.Space
			}
			n.Data = tok.Name.Local
			if n.Namespace == "" || n.Namespace == "svg" || n.Namespace == "math" {
				n.DataAtom = atom.Lookup([]byte(n.Data))
			}
			for _, a := range tok.Attr {
				at := html.Attribute{Key: a.Name.Local, Val: a.Value}
				switch a.Name.Space {
				case "", nsXHTML:
				case "xmlns":
					at.Namespace = "xmlns" // a declaration, kept for the DOM
				case "http://www.w3.org/XML/1998/namespace":
					at.Namespace = "xml"
				case "http://www.w3.org/1999/xlink":
					at.Namespace = "xlink"
				default:
					at.Namespace = a.Name.Space
				}
				if a.Name.Space == "" && a.Name.Local == "xmlns" {
					at.Namespace = "xmlns"
				}
				n.Attr = append(n.Attr, at)
			}
			if cur == root && tok.Name.Space == "" {
				noNS = true
			}
			cur.AppendChild(n)
			cur = n
		case xml.EndElement:
			if cur.Parent != nil {
				cur = cur.Parent
			}
		case xml.CharData:
			if cur == root {
				continue
			}
			if l := cur.LastChild; l != nil && l.Type == html.TextNode {
				l.Data += string(tok)
			} else {
				cur.AppendChild(&html.Node{Type: html.TextNode, Data: string(tok)})
			}
		case xml.Comment:
			cur.AppendChild(&html.Node{Type: html.CommentNode, Data: string(tok)})
		case xml.Directive:
			d := strings.TrimSpace(string(tok))
			if len(d) >= 7 && strings.EqualFold(d[:7], "doctype") && cur == root {
				root.AppendChild(&html.Node{Type: html.DoctypeNode, Data: "html"})
			}
		}
	}
	hasElement := false
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		hasElement = hasElement || c.Type == html.ElementNode
	}
	if !hasElement || cur != root {
		return nil, io.ErrUnexpectedEOF
	}
	return root, nil
}
