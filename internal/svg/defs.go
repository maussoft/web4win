package svg

import (
	"html"
	"regexp"
	"slices"
	"strings"
)

// A document is the markup around the content of clip paths, masks and
// groups that are drawn on their own, see renderLayer. Such a layer is read
// again for each element that has one, as the tiles of a pattern, so it
// gets only the elements that it refers to.
type document struct {
	tree *xnode
	ids  map[string]*xnode // the first element with each id
	// The style sheets, which apply to any markup.
	styles []*xnode
	// It has lengths in percent of its viewport.
	percent bool
	// The size of a CSS pixel in pixels, in which the width of a
	// non-scaling stroke is.
	unit float64
}

func newDocument(tree *xnode) *document {
	d := &document{tree: tree, unit: 1, ids: map[string]*xnode{}, percent: pctRe.MatchString(tree.src)}
	var walk func(n *xnode)
	walk = func(n *xnode) {
		for _, k := range n.kids {
			if id := k.attrs["id"]; id != "" && d.ids[id] == nil {
				d.ids[id] = k
			}
			if k.name == "style" {
				d.styles = append(d.styles, k)
			}
			walk(k)
		}
	}
	walk(tree)
	return d
}

// defs returns the markup of the elements that markup refers to, and of
// those that these refer to, in the order and in the groups they have in
// the document.
func (d *document) defs(markup string) string {
	if d == nil {
		return ""
	}
	need := map[*xnode]bool{}
	var add func(n *xnode)
	scan := func(s string) {
		for _, id := range references(s) {
			if n := d.ids[id]; n != nil {
				add(n)
			}
		}
	}
	add = func(n *xnode) {
		for a := n; a != nil; a = a.parent {
			if need[a] {
				return // with what it is in
			}
		}
		need[n] = true
		scan(d.markup(n))
	}
	scan(markup)
	for _, n := range d.styles {
		add(n)
	}
	if len(need) == 0 {
		return ""
	}
	// The groups around them give them what they inherit.
	around := map[*xnode]bool{}
	for n := range need {
		for a := n.parent; a != nil && !around[a]; a = a.parent {
			around[a] = true
		}
	}
	var b strings.Builder
	var write func(n *xnode)
	write = func(n *xnode) {
		for _, k := range n.kids {
			switch {
			case need[k]:
				b.WriteString(d.markup(k))
			case around[k] && (k.parent == d.tree || k.end <= k.close):
				// The root element, or one without an end.
				write(k)
			case around[k]:
				b.WriteString(d.tree.src[k.start:k.content])
				write(k)
				b.WriteString(d.tree.src[k.close:k.end])
			}
		}
	}
	write(d.tree)
	// Their own defs would end those they are put in.
	return defsTagRe.ReplaceAllString(b.String(), "")
}

// markup returns the markup of the element n, "" when it has no end.
func (d *document) markup(n *xnode) string {
	return d.tree.src[n.start:max(n.start, n.end)]
}

var defsTagRe = regexp.MustCompile(`</?defs\b[^>]*>`)

// references returns what may be ids that the markup s refers to: what
// follows each # in it, up to what can end a reference in an attribute or
// in url().
func references(s string) []string {
	var out []string
	for {
		i := strings.IndexByte(s, '#')
		if i < 0 {
			return out
		}
		s = s[i+1:]
		j := strings.IndexAny(s, `"'()<>`)
		if j < 0 {
			j = len(s)
		}
		id := s[:j]
		if strings.Contains(id, "&") {
			id = strings.TrimRight(html.UnescapeString(id), `"'`)
		}
		id = strings.TrimSpace(id)
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
}
