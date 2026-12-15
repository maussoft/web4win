package engine

import (
	"bytes"
	"io"
	"strconv"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
)

// ComputedValues returns computed values of the style of element n, as
// getComputedStyle gives them, for a viewport of vw by vh CSS pixels. It
// has the properties that are simple to give; it is nil when n is not
// styled, as when it is not in the document.
func (d *Document) ComputedValues(n *html.Node, vw, vh float64) map[string]string {
	d.cascade(nil, vw, vh, 1)
	s := d.styleAlone(n, vw, vh)
	if s == nil {
		return nil
	}
	z := "auto"
	if !s.ZAuto {
		z = strconv.Itoa(s.ZIndex)
	}
	tt := s.TextTransform
	if tt == "" {
		tt = "none"
	}
	fl := s.Float
	if fl == "" {
		fl = "none"
	}
	pos := s.Position
	if pos == "" {
		pos = "static"
	}
	out := map[string]string{
		"display": s.Display, "position": pos, "float": fl, "z-index": z,
		"text-transform": tt, "cursor": s.Cursor, "white-space": whiteSpace(s),
		"visibility": s.Visibility, "opacity": strconv.FormatFloat(s.Opacity, 'g', -1, 64),
		"color": rgb(s.Color), "background-color": rgb(s.BgColor),
		"font-size": px(s.FontSize), "font-weight": strconv.Itoa(s.FontWeight),
	}
	if s.Display == "" {
		out["display"] = "inline"
	}
	for name, l := range map[string]css.Length{"width": s.Width, "height": s.Height} {
		if !l.Auto && l.Pct == 0 {
			out[name] = px(l.Px)
		} else {
			out[name] = "auto"
		}
	}
	return out
}

// styleAlone returns the style of element n, which the cascade leaves out
// when it is below an element that is not displayed.
func (d *Document) styleAlone(n *html.Node, vw, vh float64) *Style {
	if ns := d.styles[n]; ns != nil {
		return ns.st
	}
	var chain []*html.Node
	for x := n; x != nil && x.Type == html.ElementNode; x = x.Parent {
		chain = append([]*html.Node{x}, chain...)
	}
	if len(chain) == 0 || chain[0].Parent != d.Root {
		return nil // not in the document
	}
	i := len(chain) - 1
	for i >= 0 && d.styles[chain[i]] == nil {
		i--
	}
	parent := rootStyle(vw, vh, 1)
	if i >= 0 {
		parent = d.styles[chain[i]].st
	}
	old := d.styles
	d.styles = map[*html.Node]*nodeStyle{}
	defer func() { d.styles = old }()
	cx := &cascader{d: d, alone: true}
	for j := i + 1; j < len(chain); j++ {
		cx.anc.at(chain[j])
		legend := false
		cx.element(chain[j], parent, j == 0, &legend)
		ns := d.styles[chain[j]]
		if ns == nil {
			return nil
		}
		parent = ns.st
	}
	return parent
}

func px(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) + "px" }

func rgb(c css.Color) string {
	r, g, b := strconv.Itoa(int(c.R)), strconv.Itoa(int(c.G)), strconv.Itoa(int(c.B))
	if c.A == 255 {
		return "rgb(" + r + ", " + g + ", " + b + ")"
	}
	return "rgba(" + r + ", " + g + ", " + b + ", " + strconv.FormatFloat(float64(c.A)/255, 'g', 3, 64) + ")"
}

// whiteSpace gives white-space from its longhands.
func whiteSpace(s *Style) string {
	switch {
	case s.WSCollapse == "" && !s.NoWrap:
		return "normal"
	case s.WSCollapse == "" && s.NoWrap:
		return "nowrap"
	case s.WSCollapse == "preserve" && s.NoWrap:
		return "pre"
	case s.WSCollapse == "preserve":
		return "pre-wrap"
	case s.WSCollapse == "preserve-breaks" && !s.NoWrap:
		return "pre-line"
	case s.WSCollapse == "break-spaces" && !s.NoWrap:
		return "break-spaces"
	}
	return "normal"
}

// ParseXML parses an XML document, as one served as text/xml or
// image/svg+xml, into a tree of the form that ParseXHTML gives. Unlike
// ParseXHTML it fails when the document is not well-formed.
func ParseXML(r io.Reader, pageURL string) (*Document, error) {
	src, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	root, err := parseXMLTree(bytes.TrimPrefix(src, []byte("\xef\xbb\xbf")), false)
	if err != nil {
		return nil, err
	}
	return makeDocument(root, pageURL, pageURL, true), nil
}

// NewDocument makes a document of a tree that scripts made or parsed, an
// XML one with xml.
func NewDocument(root *html.Node, pageURL string, xml bool) *Document {
	return makeDocument(root, pageURL, pageURL, xml)
}

// NewDocumentAt makes a document of an HTML tree whose relative URLs
// resolve against base, as that of a srcdoc; "" is pageURL.
func NewDocumentAt(root *html.Node, pageURL, base string) *Document {
	if base == "" {
		base = pageURL
	}
	return makeDocument(root, pageURL, base, false)
}
