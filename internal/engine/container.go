package engine

import (
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
)

// Container queries. The size of a query container is known only after
// layout: the page is laid out with the sizes of the containers in the
// last layout, which none have at first, and again while those change.
// With size containment the size of a container does not depend on its
// contents, so this ends once each level of nested containers has its
// size.

// maxContainerPasses limits the layouts of one Render for the sizes of
// the query containers.
const maxContainerPasses = 4

// containerMatch reports whether an element, or a pseudo-element of it,
// meets the conditions of the @container rules a rule is in. The
// containers are looked for from n up: the parent of the element, or the
// element itself for its pseudo-elements, whose style is then self.
func (d *Document) containerMatch(conds [][]css.ContainerCond, n *html.Node, self *Style) bool {
	for _, level := range conds {
		ok := false
		for _, c := range level {
			if d.containerCond(c, n, self) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// containerCond evaluates one condition against the nearest container
// that has its name and can answer its size features: any element for
// style queries.
func (d *Document) containerCond(c css.ContainerCond, n *html.Node, self *Style) bool {
	if c.Axes != 0 {
		d.cqSizesUsed = true
	}
	for a := n; a != nil && a.Type == html.ElementNode; a = a.Parent {
		var st *Style
		if a == n && self != nil {
			st = self
		} else if ns := d.styles[a]; ns != nil {
			st = ns.st
		} else {
			continue
		}
		if c.Name != "" && !hasName(st.containerNames, c.Name) || c.Axes&st.containerType != c.Axes {
			continue
		}
		env := css.ContainerEnv{Var: func(name string) (string, bool) {
			// The computed value, with var() and attr() substituted.
			v, ok := st.Vars[name]
			if ok {
				v, ok = resolveVars(v, st.Vars, 0)
			}
			if ok {
				v, ok = resolveAttrs(resolveTree(v, &elemCtx{a, d.xml}), &elemCtx{a, d.xml})
			}
			return v, ok
		}, Syntax: func(name string) string { return d.index.syntaxes[name] }}
		if c.Axes != 0 {
			sz, ok := d.cqSizes[a]
			if !ok {
				return false
			}
			env.Width, env.Height = sz[0]/st.scale, sz[1]/st.scale
		}
		return c.Match(env)
	}
	return false
}

func hasName(names []string, name string) bool {
	for _, n := range names {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

// containerKids gives the children of a size container the size of its
// content box for their cq units, once it is known.
func (d *Document) containerKids(n *html.Node, st *Style) {
	if st.containerType == 0 {
		return
	}
	d.cqAny = true
	if sz, ok := d.cqSizes[n]; ok {
		st.cqKids[0] = sz[0]
		if st.containerType&2 != 0 {
			st.cqKids[1] = sz[1]
		}
	}
}

// filterPseudoContainers drops from rules those of pseudo-elements of n,
// whose style is st, that are in @container rules that do not match.
func (d *Document) filterPseudoContainers(rules []*compiledRule, n *html.Node, st *Style) []*compiledRule {
	out := rules[:0]
	for _, r := range rules {
		if r.cq == nil || r.pseudo == "" || d.containerMatch(r.cq, n, st) {
			out = append(out, r)
		}
	}
	return out
}

// containerSizes collects the sizes of the content boxes of the size
// containers in a layout and reports whether they changed since the
// styles were computed, when the styles depend on them.
func (d *Document) containerSizes(root *Box) bool {
	if !d.cqSizesUsed && !(d.cqAny && (d.index.cqUnits || d.cqInline)) {
		return false
	}
	sizes := map[*html.Node][2]float64{}
	var walk func(b *Box)
	walk = func(b *Box) {
		if b.node != nil && b.pseudo == "" && b.kind != kText && b.kind != kInline && b.st.containerType != 0 {
			if _, ok := sizes[b.node]; !ok {
				sizes[b.node] = [2]float64{b.w, b.h}
			}
		}
		for _, k := range b.kids {
			walk(k)
		}
	}
	walk(root)
	changed := len(sizes) != len(d.cqSizes)
	for n, sz := range sizes {
		if old, ok := d.cqSizes[n]; !ok || old != sz {
			changed = true
		}
	}
	d.cqSizes = sizes
	return changed
}
