package engine

import (
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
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
		if c.Name != "" && !hasName(st.containerNames, c.Name) || c.Axes&^containerAxes(st) != 0 {
			continue
		}
		env := css.ContainerEnv{Var: func(name string) (string, bool) {
			// The computed value, with var() and attr() substituted.
			v, ok := st.Vars[name]
			if ok {
				v, ok = resolveVars(v, st.Vars, 0)
			}
			if ok {
				v, ok = resolveAttrs(resolveTree(v, &elemCtx{n: a, xml: d.xml}), &elemCtx{n: a, xml: d.xml})
			}
			return v, ok
		}, Syntax: func(name string) string { return d.index.registered[name].Syntax },
			Initial: func(name string) string { return d.index.registered[name].Initial }}
		if c.Axes != 0 {
			sz, ok := d.cqSizes[a]
			if !ok {
				return false
			}
			env.Width, env.Height = sz[0]/st.scale, sz[1]/st.scale
			env.Vertical = wmOf(st).vertical()
		}
		return c.Match(env)
	}
	return false
}

// containerAxes returns the sizes that a query can ask of a container, as
// in css.ContainerCond.Axes: both of a size container, and only that in
// the inline axis with container-type: inline-size.
func containerAxes(st *Style) uint8 {
	switch {
	case st.containerType == 0:
		return 0
	case st.containerType&2 != 0:
		return 1 | 2 | 4 | 8
	case wmOf(st).vertical():
		return 2 | 4
	}
	return 1 | 4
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

// restyleContainers computes the styles again for the sizes of the
// query containers in the last layout. Only those of the containers
// whose sizes changed and of their descendants can depend on them: the
// conditions of @container rules are of the ancestors of an element,
// or of the element itself for its pseudo-elements, and the cq units
// are of the nearest container. The styles of the other elements stay.
func (d *Document) restyleContainers() {
	var roots []*html.Node
	dirty := func(n *html.Node) bool {
		if d.styles[n] == nil {
			// Not styled, so in no subtree that is.
			return true
		}
		// The children of a fieldset and of a details depend on
		// their siblings and their parent: they are restyled with
		// the parent.
		r := n
		for {
			p := r.Parent
			if p == nil || p == d.Root || p.Type != html.ElementNode || d.styles[p] == nil {
				return false
			}
			if (p.DataAtom == atom.Fieldset || p.DataAtom == atom.Details) && htmlElement(p) {
				r = p
				continue
			}
			break
		}
		roots = append(roots, r)
		return true
	}
	ok := true
	for n, sz := range d.cqSizes {
		if old, had := d.cqStyled[n]; !had || old != sz {
			ok = ok && dirty(n)
		}
	}
	for n := range d.cqStyled {
		if _, has := d.cqSizes[n]; !has {
			ok = ok && dirty(n)
		}
	}
	// Shadow trees are restyled as a whole.
	if !ok || d.shadowList != nil {
		d.styles = nil
		return
	}
	// The roots in the subtree of another are restyled with it.
	in := map[*html.Node]bool{}
	for _, r := range roots {
		in[r] = true
	}
	cx := &cascader{d: d}
	for _, r := range roots {
		nested := false
		for a := r.Parent; a != nil; a = a.Parent {
			if in[a] {
				nested = true
				break
			}
		}
		if nested || d.styles[r] == nil {
			continue
		}
		walkElements(r, func(n *html.Node) {
			delete(d.styles, n)
			delete(d.index.ctx.targetCurrent, n)
		})
		legend := false
		cx.anc.at(r)
		cx.element(r, d.styles[r.Parent].st, false, &legend)
	}
	d.layoutStates = false
	for _, ns := range d.styles {
		d.layoutStates = d.layoutStates || ns.layoutStates
	}
	d.cqStyled = d.cqSizes
}
