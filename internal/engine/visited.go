package engine

import (
	"net/url"
	"slices"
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

// visitState is the URL of a link and whether it was in the history when
// the styles were computed.
type visitState struct {
	url     string
	visited bool
}

// linkVisited reports whether link n points at a page in the history. It
// is asked for each element in a link, and remembers the answer by href
// until the styles are computed again.
func (d *Document) linkVisited(n *html.Node) bool {
	href, _ := getAttr(n, "href")
	s, ok := d.visits[href]
	if !ok {
		s.url = d.hrefURL(href)
		s.visited = d.urlVisited(s.url)
		if d.visits == nil {
			d.visits = map[string]visitState{}
		}
		d.visits[href] = s
	}
	return s.visited
}

// urlVisited reports whether the page at u is in the history. A document
// in a frame has the history of the page around it.
func (d *Document) urlVisited(u string) bool {
	if u == "" {
		return false
	}
	if p, err := url.Parse(d.URL); err == nil && keepHash(d.URL, p.String()) == u {
		return true
	}
	for ; d != nil; d = d.parent {
		if d.Visited != nil {
			return d.Visited(u)
		}
	}
	return false
}

// visitsChanged tells whether a link was visited, or taken out of the
// history, since the styles were computed.
func (d *Document) visitsChanged() bool {
	for _, s := range d.visits {
		if d.urlVisited(s.url) != s.visited {
			return true
		}
	}
	return false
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
	for a := range 2 {
		s.Gaps.Color[a] = visitedRuleColors(s.Gaps.Color[a], v.Gaps.Color[a])
	}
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

// visitedRuleColors returns the colours of the rules of a visited link v,
// with the alpha of the unvisited ones u: the alpha does not tell whether
// a link was visited.
func visitedRuleColors(u, v ruleList[gapColor]) ruleList[gapColor] {
	if len(v.lead)+len(v.rep)+len(v.trail) > 1 {
		// A list of colours does not apply to visited links, which
		// keep the initial value.
		return ruleList[gapColor]{lead: []gapColor{{cur: "currentcolor"}}}
	}
	alpha := func(us, vs []gapColor) []gapColor {
		out := slices.Clone(vs)
		for i := range out {
			if i < len(us) && us[i].cur == "" && out[i].cur == "" {
				out[i].c.A = us[i].c.A
			}
		}
		return out
	}
	if v.rep != nil {
		v.rep = alpha(u.rep, v.rep)
	}
	v.lead, v.trail = alpha(u.lead, v.lead), alpha(u.trail, v.trail)
	return v
}
