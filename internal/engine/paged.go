package engine

import (
	"sort"

	"golang.org/x/net/html/atom"
)

// Breaks returns what a paged rendering of the page, as for a PDF, needs
// to know to choose where to end its pages. forced holds, sorted, the
// positions where break-before or break-after asks for a new page. avoid
// holds the vertical spans that should not be cut: elements with
// break-inside: avoid, table rows and replaced elements such as images.
// The lines of text are not in it: they are in the operations.
func (p *Page) Breaks() (forced []float64, avoid [][2]float64) {
	var walk func(b *Box)
	walk = func(b *Box) {
		if b.node != nil && b.st != nil && b.kind != kText {
			r := b.borderBox()
			if r.H > 0 {
				c := &b.st.Cols
				if pageBreak(c.Before) {
					forced = append(forced, r.Y)
				}
				if pageBreak(c.After) {
					forced = append(forced, r.Bottom())
				}
				if c.Inside == "avoid" || c.Inside == "avoid-page" || b.node.DataAtom == atom.Tr || b.img != nil {
					avoid = append(avoid, [2]float64{r.Y, r.Bottom()})
				}
			}
		}
		for _, k := range b.kids {
			walk(k)
		}
		for _, k := range b.absKids {
			walk(k)
		}
	}
	if p.boxes != nil {
		walk(p.boxes)
	}
	sort.Float64s(forced)
	return forced, avoid
}

// pageBreak tells that a break-before or break-after value forces a page
// break.
func pageBreak(v string) bool {
	switch v {
	case "page", "always", "all", "left", "right", "recto", "verso":
		return true
	}
	return false
}
