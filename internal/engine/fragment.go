package engine

import (
	"strings"

	"golang.org/x/net/html"
)

// Fragment is an <include-fragment src="..."> element: a part of the page
// that a script would load later and put in its place, as GitHub does
// with the assets of a release. web4win loads it itself, before it shows
// the page.
type Fragment struct {
	Node   *html.Node
	URL    string // absolute
	Accept string // the media type it asks for, "" for HTML
}

// FragmentRequests returns the include-fragment elements that are still to
// be loaded, in document order.
func (d *Document) FragmentRequests() []Fragment {
	var out []Fragment
	walkElements(d.Root, func(n *html.Node) {
		if n.Data != "include-fragment" {
			return
		}
		src := strings.TrimSpace(attrVal(n, "src"))
		if src == "" {
			return
		}
		out = append(out, Fragment{Node: n, URL: d.Resolve(src), Accept: attrVal(n, "accept")})
	})
	return out
}

// SetFragment puts the loaded HTML of a fragment in place of its fallback
// content. ok false keeps the fallback. Either way the fragment is not
// asked for again.
func (d *Document) SetFragment(f Fragment, text string, ok bool) {
	removeAttr(f.Node, "src")
	if !ok {
		return
	}
	nodes, err := html.ParseFragmentWithOptions(strings.NewReader(text), f.Node, html.ParseOptionEnableScripting(false))
	if err != nil {
		return
	}
	for c := f.Node.FirstChild; c != nil; {
		next := c.NextSibling
		f.Node.RemoveChild(c)
		c = next
	}
	for _, n := range nodes {
		f.Node.AppendChild(n)
	}
}
