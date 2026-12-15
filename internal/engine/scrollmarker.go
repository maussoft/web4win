package engine

import (
	"math"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Scroll markers and scroll buttons (css-overflow-5), as they are at the
// initial scroll position: a scroll container with scroll-marker-group
// has a ::scroll-marker-group box beside it, which holds the
// ::scroll-marker of each element that the container is the nearest
// scroll container of. An element has its ::scroll-button()s after it.
// The first marker of a group is the active one, which :target-current
// matches, and a button is disabled when its element cannot scroll that
// way.

// The scroll buttons in the order of their boxes, with the physical
// directions that select them in a horizontal writing mode.
var scrollButtonDirs = [4]struct{ logical, ltr, rtl string }{
	{"block-start", "up", "up"},
	{"inline-start", "left", "right"},
	{"inline-end", "right", "left"},
	{"block-end", "down", "down"},
}

func parseScrollMarkerGroup(v string) (string, bool) {
	if v == "none" {
		return "", true
	}
	side, mode := "", ""
	for _, f := range strings.Fields(v) {
		switch f {
		case "before", "after":
			if side != "" {
				return "", false
			}
			side = f
		case "links", "tabs":
			if mode != "" {
				return "", false
			}
			mode = f
		default:
			return "", false
		}
	}
	if side == "" {
		return "", false
	}
	return side, true
}

// scrollPseudos computes the styles of the scroll marker group, the scroll
// marker and the scroll buttons of element n with style st, from the
// rules buf that match it.
func (d *Document) scrollPseudos(n *html.Node, buf []*compiledRule, st *Style, elem *elemCtx, ns *nodeStyle) {
	author := map[string]bool{}
	states := false
	for _, r := range buf {
		if !r.ua && r.pseudo != "" {
			author[r.pseudo] = true
			states = states || len(r.sel.states) > 0
		}
	}
	// They inherit from n, but their boxes are not in its box: they are
	// blockified by the box they are in, see laidOutIn.
	box := *st
	box.Display = "block"
	compute := func(pseudos []string, state func(string) bool) *Style {
		ps := d.animatedStyle(stateDecls(buf, pseudos, state, d.baseURL), st, elem, d.index)
		ps.finish(&box)
		return ps
	}
	if st.ScrollMarkerGroup != "" {
		// The group is block-level, like the scroll container it is
		// beside.
		ns.scrollGroup = compute([]string{"scroll-marker-group"}, func(string) bool { return false })
		ns.scrollGroup.blockify("flex")
	}
	for _, p := range []string{"scroll-marker", "column::scroll-marker"} {
		if !author[p] {
			continue
		}
		pseudos := []string{p}
		ms := compute(pseudos, func(string) bool { return false })
		if ms.Content == nil {
			continue
		}
		cur := ms
		if states {
			cur = compute(pseudos, func(s string) bool { return s == "target-current" })
			// Which marker is active depends on the layout.
			d.layoutStates = d.layoutStates || p == "scroll-marker"
		}
		if p == "scroll-marker" {
			ns.scrollMarker, ns.scrollMarkerCur = ms, cur
		} else if st.Cols.Count > 0 || !st.Cols.Width.Auto {
			ns.columnMarker, ns.columnMarkerCur = ms, cur
			d.layoutStates = true
		}
	}
	for i, dir := range scrollButtonDirs {
		phys := dir.ltr
		if st.Direction == "rtl" {
			phys = dir.rtl
		}
		pseudos := []string{"scroll-button(" + dir.logical + ")", "scroll-button(" + phys + ")", "scroll-button(*)"}
		if !author[pseudos[0]] && !author[pseudos[1]] && !author[pseudos[2]] {
			continue
		}
		disabled := !d.canScroll[scrollKey{n, i}]
		bs := compute(pseudos, func(s string) bool {
			switch s {
			case "enabled":
				d.layoutStates = true
				return !disabled
			case "disabled":
				d.layoutStates = true
				return disabled
			}
			return false
		})
		if bs.Content != nil {
			ns.scrollButtons[i] = bs
		}
	}
}

// scrollKey names a scroll button: its element and its index in
// scrollButtonDirs.
type scrollKey struct {
	n   *html.Node
	dir int
}

// targetGroups marks the active scroll marker of each scroll marker group
// that the element n with style st makes with scroll-target-group: the
// first link to an element of the document in it.
func (d *Document) targetGroups(n *html.Node, st *Style, current map[*html.Node]bool) {
	if !st.ScrollTargetGroup {
		return
	}
	var first *html.Node
	walkElements(n, func(c *html.Node) {
		if first != nil || c == n || !htmlElement(c) || c.DataAtom != atom.A && c.DataAtom != atom.Area {
			return
		}
		href, ok := getAttr(c, "href")
		if !ok {
			return
		}
		_, frag, ok := strings.Cut(href, "#")
		if ok && frag != "" && elementByID(d.Root, frag) != nil {
			first = c
		}
	})
	if first != nil {
		current[first] = true
	}
}

// elementByID returns the first element in the tree of n with the id.
func elementByID(n *html.Node, id string) *html.Node {
	var found *html.Node
	walkElements(n, func(c *html.Node) {
		if found == nil && attrVal(c, "id") == id {
			if _, ok := getAttr(c, "id"); ok {
				found = c
			}
		}
	})
	return found
}

// markerSink collects the scroll markers of a scroll container.
type markerSink struct {
	group    *Style // the style of the scroll marker group, nil for none
	markers  []*Box
	scroller *html.Node   // the scroll container
	targets  []*html.Node // the elements of the markers, in tree order
}

// markerScope tells which scroll container collects the markers of an
// element by how it is positioned: the nearest scroll container in its
// chain of containing blocks.
type markerScope struct {
	flow, abs, fixed *markerSink
}

func (s markerScope) of(st *Style) *markerSink {
	switch st.Position {
	case "absolute":
		return s.abs
	case "fixed":
		return s.fixed
	}
	return s.flow
}

// enterScroll sets the marker scope for the descendants of element n,
// with style st, and returns the sink of its own marker, the sink of its
// markers when it is a scroll container, and what restores the scope.
func (bd *builder) enterScroll(n *html.Node, st *Style) (own, sink *markerSink, done func()) {
	saved := bd.markers
	own = saved.of(st)
	inner := saved
	inner.flow = own
	if bd.scrollContainer(n, st) {
		sink = &markerSink{scroller: n}
		if st.ScrollMarkerGroup != "" {
			sink.group = bd.styles[n].scrollGroup
		}
		bd.sinks = append(bd.sinks, sink)
		inner.flow = sink
	}
	layout := st.containsFixed()
	if st.positioned() || layout {
		inner.abs = inner.flow
	}
	if layout {
		inner.fixed = inner.flow
	}
	bd.markers = inner
	return own, sink, func() { bd.markers = saved }
}

// scrollContainer tells that element n with style st is a scroll
// container: the root is that of the viewport.
func (bd *builder) scrollContainer(n *html.Node, st *Style) bool {
	if isRootElement(n) {
		return true
	}
	switch st.Overflow {
	case "hidden", "auto", "scroll", "overlay":
	default:
		return false
	}
	switch st.Display {
	case "inline", "contents", "table-row", "table-row-group", "table-header-group", "table-footer-group", "table-column", "table-column-group":
		return false
	}
	if n.DataAtom == atom.Body && n.Parent != nil {
		// The body's overflow is the viewport's when the root's is visible.
		if ps := bd.styles[n.Parent]; ps != nil && ps.st.Overflow == "visible" {
			return false
		}
	}
	return true
}

// scrollMarker builds the ::scroll-marker of n into the sink of the
// scroll container it belongs to.
func (bd *builder) scrollMarker(n *html.Node, ns *nodeStyle) {
	sink := bd.ownMarker
	bd.ownMarker = nil
	if sink == nil || sink.group == nil || ns == nil || ns.scrollMarker == nil {
		return
	}
	st := ns.scrollMarker
	active := len(sink.markers) == 0 // the first one, before a layout
	if a, ok := bd.d.activeMarker[sink.scroller]; ok {
		active = a == n
	}
	if active {
		st = ns.scrollMarkerCur
	}
	sink.targets = append(sink.targets, n)
	st = laidOutIn(st, sink.group)
	for _, m := range bd.pseudoBox(n, st, nil, "scroll-marker") {
		sink.markers = append(sink.markers, m)
	}
}

// columnMarkers builds the ::column::scroll-marker of each column of n, as
// many as the last layout made, into the sink of the scroll container of
// the columns.
func (bd *builder) columnMarkers(n *html.Node, ns *nodeStyle) {
	sink := bd.markers.flow
	if sink == nil || sink.group == nil || ns == nil || ns.columnMarker == nil {
		return
	}
	for range max(1, bd.d.columns[n]) {
		st := ns.columnMarker
		if len(sink.markers) == 0 {
			st = ns.columnMarkerCur
		}
		for _, m := range bd.pseudoBox(n, laidOutIn(st, sink.group), nil, "scroll-marker") {
			sink.markers = append(sink.markers, m)
		}
	}
}

// markerGroup returns the ::scroll-marker-group box of n, with the
// markers of sink.
func (bd *builder) markerGroup(n *html.Node, ns *nodeStyle, sink *markerSink) *Box {
	if sink == nil || sink.group == nil {
		return nil
	}
	st := sink.group
	if st.Display == "none" {
		return nil
	}
	if st.ContainSize != 0 && (st.outOfFlow() || st.floats()) {
		// Size containment is of an in-flow group only (csswg-drafts
		// issue 11166): one out of flow is as large as its markers.
		c := *st
		c.ContainSize = 0
		st = &c
	}
	g := bd.newBox(kindOf(st), nil, st)
	g.pseudo = "scroll-marker-group"
	g.kids = sink.markers
	for _, k := range g.kids {
		k.parent = g
	}
	bd.fixup(g)
	return g
}

// scrollButtons returns the ::scroll-button() boxes of n.
func (bd *builder) scrollButtons(n *html.Node, ns *nodeStyle, parent *Style) []*Box {
	var out []*Box
	for _, st := range ns.scrollButtons {
		if st == nil {
			continue
		}
		for _, b := range bd.pseudoBox(n, laidOutIn(st, parent), nil, "scroll-button") {
			out = append(out, b)
		}
	}
	return out
}

// withScrollPseudos puts the marker group and the scroll buttons of n
// around its boxes: before or after them, or for the root in its box.
// parent is the style of the parent of n.
func (bd *builder) withScrollPseudos(n *html.Node, ns *nodeStyle, sink *markerSink, boxes []*Box, parent *Style) []*Box {
	root := isRootElement(n)
	if root {
		parent = ns.st
	}
	g := bd.markerGroup(n, ns, sink)
	buttons := bd.scrollButtons(n, ns, parent)
	if g == nil && len(buttons) == 0 {
		return boxes
	}
	if root && len(boxes) == 1 {
		// The root has them as its first or last children.
		r := boxes[0]
		var kids []*Box
		if g != nil && ns.st.ScrollMarkerGroup == "before" {
			kids = append(kids, g)
		}
		kids = append(kids, r.kids...)
		kids = append(kids, buttons...)
		if g != nil && ns.st.ScrollMarkerGroup == "after" {
			kids = append(kids, g)
		}
		for _, k := range kids {
			k.parent = r
		}
		r.kids = kids
		bd.fixup(r)
		return boxes
	}
	var out []*Box
	if g != nil && ns.st.ScrollMarkerGroup == "before" {
		out = append(out, g)
	}
	out = append(out, boxes...)
	out = append(out, buttons...)
	if g != nil && ns.st.ScrollMarkerGroup == "after" {
		out = append(out, g)
	}
	return out
}

// isButton tells that b is laid out as a button: a button element or a
// scroll button.
func isButton(b *Box) bool {
	return b.pseudo == "scroll-button" || b.node != nil && b.node.DataAtom == atom.Button
}

// laidOutIn returns style st of a box whose parent box has style parent:
// blockified in a flex or grid container.
func laidOutIn(st, parent *Style) *Style {
	pd := parent.Display
	if pd == "contents" {
		pd = parent.boxParent
	}
	c := *st
	c.blockify(pd)
	if c.Display == st.Display {
		return st
	}
	return &c
}

// updateCanScroll finds which scroll buttons in the box tree of b can
// scroll their element, at its initial scroll position, how many
// columns the containers with column scroll markers have and which
// scroll markers of the sinks are active. It tells whether that changed.
func (d *Document) updateCanScroll(b *Box, sinks []*markerSink) bool {
	can := map[scrollKey]bool{}
	var walk func(b *Box)
	walk = func(b *Box) {
		if b.node != nil && b.pseudo == "" {
			if ns := d.styles[b.node]; ns != nil && ns.scrollButtons != [4]*Style{} && scrolls(b) {
				ext, pb := scrollExtent(b), b.paddingBox()
				past := map[string]bool{
					"top":    ext.Y < pb.Y-0.5,
					"right":  ext.Right() > pb.Right()+0.5,
					"bottom": ext.Bottom() > pb.Bottom()+0.5,
					"left":   ext.X < pb.X-0.5,
				}
				can[scrollKey{b.node, 2}] = past[b.st.physSideOf("inline-end")]
				can[scrollKey{b.node, 3}] = past[b.st.physSideOf("block-end")]
			}
		}
		for _, k := range b.kids {
			walk(k)
		}
	}
	walk(b)
	changed := len(can) != len(d.canScroll)
	cols := map[*html.Node]int{}
	var count func(b *Box)
	count = func(b *Box) {
		if b.mcol != nil && b.node != nil && b.pseudo == "" {
			if ns := d.styles[b.node]; ns != nil && ns.columnMarker != nil {
				n := 0
				for _, s := range b.mcol.sets {
					n += max(s.n, s.cols)
				}
				cols[b.node] = n
				changed = changed || d.columns[b.node] != n
			}
		}
		for _, k := range b.kids {
			count(k)
		}
	}
	count(b)
	d.columns = cols
	for k, v := range can {
		if d.canScroll[k] != v {
			changed = true
		}
	}
	d.canScroll = can
	active := activeMarkers(b, sinks)
	if len(active) != len(d.activeMarker) {
		changed = true
	}
	for k, v := range active {
		if d.activeMarker[k] != v {
			changed = true
		}
	}
	d.activeMarker = active
	return changed
}

// activeMarkers selects the active scroll marker of each scroll container
// of sinks in the box tree of b, at the initial scroll position
// (css-overflow-5 "Selecting the active scroll marker"): of the elements
// of its markers, those nearest to it in the block axis, of these the
// nearest in the inline axis, and of these the first. It returns those
// that are not the first element, by their scroll container.
func activeMarkers(b *Box, sinks []*markerSink) map[*html.Node]*html.Node {
	active := map[*html.Node]*html.Node{}
	targets := map[*html.Node][]*html.Node{}
	for _, s := range sinks {
		if s.group != nil && len(s.targets) > 1 && !isRootElement(s.scroller) {
			targets[s.scroller] = s.targets
		}
	}
	if len(targets) == 0 {
		return active
	}
	boxes := map[*html.Node]*Box{}
	var walk func(k *Box)
	walk = func(k *Box) {
		if k.node != nil && k.pseudo == "" && boxes[k.node] == nil {
			boxes[k.node] = k
		}
		for _, c := range k.kids {
			walk(c)
		}
	}
	walk(b)
	for scroller, ts := range targets {
		sb := boxes[scroller]
		if sb == nil || !scrolls(sb) {
			continue
		}
		pb, ext := sb.paddingBox(), scrollExtent(sb)
		// pos is the scroll position at which target box t is at the
		// start of the scrollport in the axis with that start side.
		pos := func(t *Box, side string) float64 {
			r := t.borderBox()
			var p, end float64
			switch side {
			case "top":
				p, end = r.Y-pb.Y, ext.Bottom()-pb.Bottom()
			case "bottom":
				p, end = pb.Bottom()-r.Bottom(), pb.Y-ext.Y
			case "left":
				p, end = r.X-pb.X, ext.Right()-pb.Right()
			default:
				p, end = pb.Right()-r.Right(), pb.X-ext.X
			}
			return max(0, min(p, end))
		}
		sel := []*html.Node{}
		for _, t := range ts {
			if boxes[t] != nil {
				sel = append(sel, t)
			}
		}
		for _, axis := range []string{"block-start", "inline-start"} {
			side := sb.st.physSideOf(axis)
			best := math.Inf(1)
			for _, t := range sel {
				best = min(best, pos(boxes[t], side))
			}
			var near []*html.Node
			for _, t := range sel {
				if pos(boxes[t], side) <= best+0.5 {
					near = append(near, t)
				}
			}
			sel = near
		}
		if len(sel) > 0 && sel[0] != ts[0] {
			active[scroller] = sel[0]
		}
	}
	return active
}

// scrollExtent returns the box around the padding box of the scroll
// container b and its content, on the page.
func scrollExtent(b *Box) Rect {
	ext := b.paddingBox()
	var walk func(k *Box)
	walk = func(k *Box) {
		for _, ln := range k.lines {
			r := Rect{X: k.x, Y: ln.y, H: ln.h}
			if k.lineT != nil && len(ln.frags) > 0 {
				r.X = ln.frags[0].x // k.x is on the page
			}
			for _, f := range ln.frags {
				if f.kind != fAtomic {
					r = r.Union(Rect{f.x, ln.y, f.w, ln.h})
				}
			}
			if k.lineT != nil {
				r = mapRect(*k.lineT, r)
			}
			ext = ext.Union(r)
		}
		for _, c := range k.kids {
			if c.st.Position == "fixed" || c.clamped || c.kind == kText {
				continue
			}
			if c.kind != kInline {
				ext = ext.Union(c.borderBox())
			}
			if !clips(c) {
				walk(c)
			}
		}
	}
	walk(b)
	return ext
}
