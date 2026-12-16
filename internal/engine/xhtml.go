package engine

import (
	"bytes"
	"io"

	"golang.org/x/net/html"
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
	return ParseXMLTree(string(src), XMLOptions{XHTML: xhtml, HTMLEntities: true})
}
