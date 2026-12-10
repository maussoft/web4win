package engine

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// A link is visited when its URL is in the history: the page of the
// document itself, or one Visited reports. As browsers do to keep the
// history private, an element is styled twice when it is in a visited
// link, its relevant link (the link itself or the nearest one around it):
// once with all links unvisited and once with the relevant link visited,
// where :visited matches it and :link not. The colors come from the
// second style and everything else from the first.

// visitedLink returns the relevant link of element n when it is visited:
// n or the nearest element around it that is a link.
func (d *Document) visitedLink(n *html.Node) *html.Node {
	for a := n; a != nil && a.Type == html.ElementNode; a = a.Parent {
		if isLink(a) {
			if d.linkVisited(a) {
				return a
			}
			return nil
		}
	}
	return nil
}

// linkVisited reports whether link n points at a page in the history.
func (d *Document) linkVisited(n *html.Node) bool {
	href, _ := getAttr(n, "href")
	u := d.hrefURL(href)
	if u == "" {
		return false
	}
	if p, err := url.Parse(d.URL); err == nil && keepHash(d.URL, p.String()) == u {
		return true
	}
	return d.Visited != nil && d.Visited(u)
}

// hrefURL resolves the href of a link against the base URL: an empty one
// is the base URL without its fragment.
func (d *Document) hrefURL(href string) string {
	if strings.TrimSpace(href) != "" {
		return keepHash(href, resolveURL(d.baseURL, href))
	}
	b, err := url.Parse(d.baseURL)
	if err != nil || d.baseURL == "" {
		return ""
	}
	b.Fragment, b.RawFragment = "", ""
	return b.String()
}

// takeVisited takes the colors that a visited link changes from v, the
// style of the element matched with its relevant link visited.
func (s *Style) takeVisited(v *Style) {
	s.Color = v.Color
	s.BgColor, s.bgCur = v.BgColor, v.bgCur
	s.BorderColor, s.borderCur = v.BorderColor, v.borderCur
	s.OutlineColor, s.outlineColorSet, s.outlineCur = v.OutlineColor, v.outlineColorSet, v.outlineCur
	s.Cols.RuleColor, s.Cols.ruleCur = v.Cols.RuleColor, v.Cols.ruleCur
	s.DecoColor, s.decoColorCur = v.DecoColor, v.decoColorCur
	s.EmphColor, s.emphColorSet = v.EmphColor, v.emphColorSet
	s.fill, s.stroke = v.fill, v.stroke
}

// keepHash adds the # of an empty fragment that the URL u parsed from
// ref lost: a URL with one is another page in the history.
func keepHash(ref, u string) string {
	if u != "" && strings.Contains(ref, "#") && !strings.Contains(u, "#") {
		return u + "#"
	}
	return u
}
