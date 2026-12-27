package script

import (
	"math"
	"strings"
	"unicode/utf16"
	"weak"

	"github.com/dop251/goja"
	"golang.org/x/net/html"
)

// Live ranges and node iterators. Their boundary points follow the changes
// of the tree, as the DOM says: all changes go through insertChild,
// removeChild and replaceData. The page holds them weakly, so that those
// that scripts no longer hold go away.

// boundary is a boundary point: a node and an offset in it, in children or
// in UTF-16 code units of text.
type boundary struct {
	n   *html.Node
	off int
}

type liveRange struct{ start, end boundary }

// iterPointer is where a node iterator is: at a node, before or after it.
type iterPointer struct {
	n      *html.Node
	before bool
}

// nodeIter is the state of a NodeIterator. cand is the node it looks at
// while its filter runs; it moves with the tree as the reference does.
type nodeIter struct {
	root      *html.Node
	ref, cand iterPointer
	walking   bool
}

// liveRanges returns the ranges that scripts still hold.
func (p *Page) liveRanges() []*liveRange {
	if len(p.ranges) == 0 {
		return nil
	}
	var out []*liveRange
	keep := p.ranges[:0]
	for _, w := range p.ranges {
		if r := w.Value(); r != nil {
			out = append(out, r)
			keep = append(keep, w)
		}
	}
	clear(p.ranges[len(keep):])
	p.ranges = keep
	return out
}

func (p *Page) liveIters() []*nodeIter {
	if len(p.iters) == 0 {
		return nil
	}
	var out []*nodeIter
	keep := p.iters[:0]
	for _, w := range p.iters {
		if it := w.Value(); it != nil {
			out = append(out, it)
			keep = append(keep, w)
		}
	}
	clear(p.iters[len(keep):])
	p.iters = keep
	return out
}

func (p *Page) newRange(at *html.Node) *liveRange {
	r := &liveRange{start: boundary{at, 0}, end: boundary{at, 0}}
	p.ranges = append(p.ranges, weak.Make(r))
	return r
}

// insertChild puts k, which has no parent, in parent before before, or
// last.
func (p *Page) insertChild(parent, k, before *html.Node) {
	if before != nil && len(p.ranges) > 0 {
		i := index(before)
		for _, r := range p.liveRanges() {
			for _, b := range []*boundary{&r.start, &r.end} {
				if b.n == parent && b.off > i {
					b.off++
				}
			}
		}
	}
	p.treeVersion++
	if p.ceOn || p.docs.info != nil {
		// Adopted before it is inserted, so that its custom elements hear
		// of that first.
		if d := p.docOf(parent); p.docOf(k) != d {
			p.setOwner(k, d)
		}
	}
	parent.InsertBefore(k, before)
	if p.noting() {
		p.noteChildren(parent, []*html.Node{k}, nil, k.PrevSibling, before)
	}
	p.ceInserted(k)
}

// removeChild takes x out of its parent.
func (p *Page) removeChild(x *html.Node) {
	parent := x.Parent
	if parent == nil {
		return
	}
	if p.ceOn && !p.closed {
		if p.connected(x) {
			defer p.ceRemoved(x)
		} else {
			defer p.ceForms()
		}
	}
	if p.noting() {
		p.noteChildren(parent, nil, []*html.Node{x}, x.PrevSibling, x.NextSibling)
	}
	p.noteRemoving(parent, x)
	if len(p.ranges) > 0 {
		i := index(x)
		for _, r := range p.liveRanges() {
			for _, b := range []*boundary{&r.start, &r.end} {
				if contains(x, b.n) {
					b.n, b.off = parent, i
				} else if b.n == parent && b.off > i {
					b.off--
				}
			}
		}
	}
	for _, it := range p.liveIters() {
		it.removing(x, &it.ref)
		if it.walking {
			it.removing(x, &it.cand)
		}
	}
	p.treeVersion++
	parent.RemoveChild(x)
}

// removing moves a pointer of the iterator off x, which is taken out of the
// tree.
func (it *nodeIter) removing(x *html.Node, ptr *iterPointer) {
	if x == it.root || !contains(it.root, x) || !contains(x, ptr.n) {
		return
	}
	if ptr.before {
		next := following(x, it.root)
		for next != nil && contains(x, next) {
			next = following(next, it.root)
		}
		if next != nil {
			ptr.n = next
			return
		}
		ptr.before = false
	}
	if x.PrevSibling == nil {
		ptr.n = x.Parent
		return
	}
	n := x.PrevSibling
	for n.LastChild != nil {
		n = n.LastChild
	}
	ptr.n = n
}

// step moves the candidate of the iterator, from its reference when first.
func (it *nodeIter) step(forward, first bool) *html.Node {
	if first {
		it.cand, it.walking = it.ref, true
	}
	c := &it.cand
	if forward {
		if c.before {
			c.before = false
			return c.n
		}
		n := following(c.n, it.root)
		if n == nil {
			it.walking = false
			return nil
		}
		c.n = n
		return n
	}
	if !c.before {
		c.before = true
		return c.n
	}
	n := preceding(c.n, it.root)
	if n == nil {
		it.walking = false
		return nil
	}
	c.n = n
	return n
}

// following is the node after n in tree order, within root.
func following(n, root *html.Node) *html.Node {
	if n.FirstChild != nil {
		return n.FirstChild
	}
	for ; n != nil && n != root; n = n.Parent {
		if n.NextSibling != nil {
			return n.NextSibling
		}
	}
	return nil
}

// preceding is the node before n in tree order, within root.
func preceding(n, root *html.Node) *html.Node {
	if n == root {
		return nil
	}
	if n.PrevSibling != nil {
		n = n.PrevSibling
		for n.LastChild != nil {
			n = n.LastChild
		}
		return n
	}
	return n.Parent
}

// replaceData replaces count code units of the text of n at off with s.
func (p *Page) replaceData(n *html.Node, off, count int, s string) {
	p.noteData(n)
	if off == 0 && count < 0 && len(p.ranges) == 0 {
		n.Data = s // all of it, with no range to follow
		p.sheetChanged(n.Parent, false)
		p.changedNode(n)
		return
	}
	d := utf16.Encode([]rune(n.Data))
	if off < 0 || off > len(d) {
		panic(domError(p.vm, "IndexSizeError", "the offset is outside the text"))
	}
	if count < 0 || off+count > len(d) {
		count = len(d) - off
	}
	add := utf16.Encode([]rune(s))
	for _, r := range p.liveRanges() {
		for _, b := range []*boundary{&r.start, &r.end} {
			if b.n != n {
				continue
			}
			if b.off > off && b.off <= off+count {
				b.off = off
			} else if b.off > off+count {
				b.off += len(add) - count
			}
		}
	}
	out := make([]uint16, 0, len(d)-count+len(add))
	out = append(append(append(out, d[:off]...), add...), d[off+count:]...)
	n.Data = string(utf16.Decode(out))
	p.sheetChanged(n.Parent, false)
	p.changedNode(n)
}

// splitText cuts a text node at off; the rest goes to a new node after it.
func (p *Page) splitText(n *html.Node, off int) *html.Node {
	d := utf16.Encode([]rune(n.Data))
	if off < 0 || off > len(d) {
		panic(domError(p.vm, "IndexSizeError", "the offset is outside the text"))
	}
	t := &html.Node{Type: html.TextNode, Data: string(utf16.Decode(d[off:]))}
	if parent := n.Parent; parent != nil {
		p.insertChild(parent, t, n.NextSibling)
		i := index(n)
		for _, r := range p.liveRanges() {
			for _, b := range []*boundary{&r.start, &r.end} {
				if b.n == n && b.off > off {
					b.n, b.off = t, b.off-off
				} else if b.n == parent && b.off == i+1 {
					b.off++
				}
			}
		}
		p.changedNode(parent)
	}
	p.replaceData(n, off, len(d)-off, "")
	return t
}

// normalize joins the adjacent exclusive text nodes below n and removes the
// empty ones.
func (p *Page) normalize(n *html.Node) {
	for k := n.FirstChild; k != nil; {
		if !exclusiveText(k) {
			p.normalize(k)
			k = k.NextSibling
			continue
		}
		length := u16len(k.Data)
		if length == 0 {
			next := k.NextSibling
			p.removeChild(k)
			p.changedNode(n)
			k = next
			continue
		}
		var more strings.Builder
		for x := k.NextSibling; x != nil && exclusiveText(x); x = x.NextSibling {
			more.WriteString(x.Data)
		}
		if more.Len() > 0 {
			p.replaceData(k, length, 0, more.String())
		}
		for x := k.NextSibling; x != nil && exclusiveText(x); x = x.NextSibling {
			i := index(x)
			for _, r := range p.liveRanges() {
				for _, b := range []*boundary{&r.start, &r.end} {
					if b.n == x {
						b.n, b.off = k, b.off+length
					} else if b.n == n && b.off == i {
						b.n, b.off = k, length
					}
				}
			}
			length += u16len(x.Data)
		}
		for x := k.NextSibling; x != nil && exclusiveText(x); x = k.NextSibling {
			p.removeChild(x)
			p.changedNode(n)
		}
		k = k.NextSibling
	}
}

// exclusiveText reports whether n is a Text node that is not a CDATA
// section.
func exclusiveText(n *html.Node) bool { return n.Type == html.TextNode && !isCDATA(n) }

func index(n *html.Node) int {
	i := 0
	for k := n.PrevSibling; k != nil; k = k.PrevSibling {
		i++
	}
	return i
}

// contains tells whether b is a or below it.
func contains(a, b *html.Node) bool {
	for ; b != nil; b = b.Parent {
		if a == b {
			return true
		}
	}
	return false
}

func rootOf(n *html.Node) *html.Node {
	for n.Parent != nil {
		n = n.Parent
	}
	return n
}

func u16len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// substring returns count code units of s from off.
func substring(s string, off, count int) string {
	d := utf16.Encode([]rune(s))
	if off > len(d) {
		off = len(d)
	}
	if count < 0 || off+count > len(d) {
		count = len(d) - off
	}
	return string(utf16.Decode(d[off : off+count]))
}

func isCharData(n *html.Node) bool { return n.Type == html.TextNode || n.Type == html.CommentNode }

// isFragment tells a DocumentFragment from a Document.
// isFragment tells that n is a DocumentFragment, also a ShadowRoot.
func isFragment(n *html.Node) bool {
	return n.Type == html.DocumentNode && (n.Data == "#fragment" || n.Data == shadowRootData)
}

// nodeLength is the length of a node in the offsets of boundary points.
func nodeLength(n *html.Node) int {
	switch n.Type {
	case html.DoctypeNode:
		return 0
	case html.TextNode, html.CommentNode:
		return u16len(n.Data)
	}
	i := 0
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		i++
	}
	return i
}

// precedes tells whether a comes before b in tree order.
func precedes(a, b *html.Node) bool {
	if a == b {
		return false
	}
	chain := func(n *html.Node) []*html.Node {
		var out []*html.Node
		for ; n != nil; n = n.Parent {
			out = append(out, n)
		}
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
		return out
	}
	ca, cb := chain(a), chain(b)
	i := 0
	for i < len(ca) && i < len(cb) && ca[i] == cb[i] {
		i++
	}
	switch {
	case i == len(ca):
		return true // a is above b
	case i == len(cb), i == 0:
		return false
	}
	for k := ca[i]; k != nil; k = k.NextSibling {
		if k == cb[i] {
			return true
		}
	}
	return false
}

// position compares two boundary points of one tree: -1 when a is before
// b, 0 when they are equal, 1 when a is after b.
func position(a, b boundary) int {
	if a.n == b.n {
		switch {
		case a.off < b.off:
			return -1
		case a.off > b.off:
			return 1
		}
		return 0
	}
	if precedes(b.n, a.n) {
		return -position(b, a)
	}
	if contains(a.n, b.n) {
		child := b.n
		for child.Parent != a.n {
			child = child.Parent
		}
		if index(child) < a.off {
			return 1
		}
	}
	return -1
}

func (r *liveRange) collapsed() bool { return r.start == r.end }

func (r *liveRange) common() *html.Node {
	n := r.start.n
	for !contains(n, r.end.n) {
		n = n.Parent
	}
	return n
}

// containsNode tells whether all of n is in the range.
func (r *liveRange) containsNode(n *html.Node) bool {
	return rootOf(n) == rootOf(r.start.n) && position(boundary{n, 0}, r.start) > 0 && position(boundary{n, nodeLength(n)}, r.end) < 0
}

// partly tells whether n holds one boundary point of the range but not
// the other.
func (r *liveRange) partly(n *html.Node) bool {
	return contains(n, r.start.n) != contains(n, r.end.n)
}

// setBoundary puts the start or the end of the range at a boundary point.
func (p *Page) setBoundary(r *liveRange, end bool, n *html.Node, off int) {
	if n.Type == html.DoctypeNode {
		panic(domError(p.vm, "InvalidNodeTypeError", "a range cannot be in a doctype"))
	}
	if off < 0 || off > nodeLength(n) {
		panic(domError(p.vm, "IndexSizeError", "the offset is outside the node"))
	}
	b := boundary{n, off}
	other := rootOf(n) != rootOf(r.start.n)
	if end {
		if other || position(b, r.start) < 0 {
			r.start = b
		}
		r.end = b
	} else {
		if other || position(b, r.end) > 0 {
			r.end = b
		}
		r.start = b
	}
}

// rangeText is what toString of a range gives: the text in it.
func rangeText(r *liveRange) string {
	s, e := r.start, r.end
	if s.n == e.n && s.n.Type == html.TextNode {
		return substring(s.n.Data, s.off, e.off-s.off)
	}
	var b strings.Builder
	if s.n.Type == html.TextNode {
		b.WriteString(substring(s.n.Data, s.off, -1))
	}
	root := r.common()
	for n := following(root, root); n != nil; n = following(n, root) {
		if n.Type == html.TextNode && r.containsNode(n) {
			b.WriteString(n.Data)
		}
	}
	if e.n.Type == html.TextNode {
		b.WriteString(substring(e.n.Data, 0, e.off))
	}
	return b.String()
}

// contentMode is what rangeContent does with what is in a range.
type contentMode int

const (
	deleteMode contentMode = iota
	extractMode
	cloneMode
)

// rangeContent deletes, extracts or clones what is in a range; the last
// two return it in a fragment.
func (p *Page) rangeContent(r *liveRange, mode contentMode) *html.Node {
	if mode == deleteMode {
		p.deleteContents(r)
		return nil
	}
	return p.extract(r, mode == cloneMode)
}

func (p *Page) deleteContents(r *liveRange) {
	if r.collapsed() {
		return
	}
	s, e := r.start, r.end
	if s.n == e.n && isCharData(s.n) {
		p.replaceData(s.n, s.off, e.off-s.off, "")
		return
	}
	var remove []*html.Node
	common := r.common()
	for n := following(common, common); n != nil; {
		if r.containsNode(n) {
			remove = append(remove, n)
			n = skip(n, common)
			continue
		}
		n = following(n, common)
	}
	at := insertionPoint(r)
	if isCharData(s.n) {
		p.replaceData(s.n, s.off, -1, "")
	}
	for _, n := range remove {
		p.detach(n)
	}
	if isCharData(e.n) {
		p.replaceData(e.n, 0, e.off, "")
	}
	r.start, r.end = at, at
}

// skip is the node after n in tree order, past its descendants.
func skip(n, root *html.Node) *html.Node {
	for ; n != nil && n != root; n = n.Parent {
		if n.NextSibling != nil {
			return n.NextSibling
		}
	}
	return nil
}

// insertionPoint is where a range collapses after its content goes.
func insertionPoint(r *liveRange) boundary {
	s, e := r.start, r.end
	if contains(s.n, e.n) {
		return s
	}
	ref := s.n
	for !contains(ref.Parent, e.n) {
		ref = ref.Parent
	}
	return boundary{ref.Parent, index(ref) + 1}
}

func (p *Page) extract(r *liveRange, clone bool) *html.Node {
	frag := &html.Node{Type: html.DocumentNode, Data: "#fragment"}
	if r.collapsed() {
		return frag
	}
	s, e := r.start, r.end
	cut := func(n *html.Node, off, count int) {
		c := cloneNode(n, false)
		c.Data = substring(n.Data, off, count)
		frag.AppendChild(c)
		if !clone {
			p.replaceData(n, off, count, "")
		}
	}
	if s.n == e.n && isCharData(s.n) {
		cut(s.n, s.off, e.off-s.off)
		return frag
	}
	common := r.common()
	var first, last *html.Node
	var inside []*html.Node
	for k := common.FirstChild; k != nil; k = k.NextSibling {
		switch {
		case r.containsNode(k):
			if k.Type == html.DoctypeNode {
				panic(domError(p.vm, "HierarchyRequestError", "a doctype cannot be moved into a fragment"))
			}
			inside = append(inside, k)
		case r.partly(k):
			if first == nil && !contains(s.n, e.n) {
				first = k
			} else if !contains(e.n, s.n) {
				last = k
			}
		}
	}
	at := insertionPoint(r)
	if first != nil {
		if isCharData(first) {
			cut(s.n, s.off, -1)
		} else {
			c := cloneNode(first, false)
			frag.AppendChild(c)
			sub := &liveRange{start: s, end: boundary{first, nodeLength(first)}}
			p.appendAll(c, p.extract(sub, clone))
		}
	}
	for _, k := range inside {
		if clone {
			frag.AppendChild(cloneNode(k, true))
		} else {
			p.detach(k)
			frag.AppendChild(k)
		}
	}
	if last != nil {
		if isCharData(last) {
			cut(e.n, 0, e.off)
		} else {
			c := cloneNode(last, false)
			frag.AppendChild(c)
			sub := &liveRange{start: boundary{last, 0}, end: e}
			p.appendAll(c, p.extract(sub, clone))
		}
	}
	if !clone {
		r.start, r.end = at, at
	}
	return frag
}

// appendAll moves the children of a fragment that is not in the tree to
// the end of n.
func (p *Page) appendAll(n, frag *html.Node) {
	p.treeVersion++
	for k := frag.FirstChild; k != nil; k = frag.FirstChild {
		frag.RemoveChild(k)
		n.AppendChild(k)
	}
}

// rangeInsert puts x at the start of the range, as insertNode.
func (p *Page) rangeInsert(r *liveRange, x *html.Node) {
	s := r.start
	if s.n.Type == html.CommentNode || s.n.Type == html.TextNode && s.n.Parent == nil || s.n == x {
		panic(domError(p.vm, "HierarchyRequestError", "the node cannot go there"))
	}
	var ref *html.Node
	if s.n.Type == html.TextNode {
		ref = s.n
	} else {
		ref = s.n.FirstChild
		for i := 0; i < s.off && ref != nil; i++ {
			ref = ref.NextSibling
		}
	}
	parent := s.n
	if ref != nil {
		parent = ref.Parent
	}
	p.checkInsert(parent, x, ref)
	if s.n.Type == html.TextNode {
		ref = p.splitText(s.n, s.off)
	}
	if x == ref {
		ref = ref.NextSibling
	}
	if x.Parent != nil {
		p.detach(x)
	}
	off := nodeLength(parent)
	if ref != nil {
		off = index(ref)
	}
	if isFragment(x) {
		off += nodeLength(x)
	} else {
		off++
	}
	collapsed := r.collapsed()
	p.insert(parent, x, ref)
	if collapsed {
		r.end = boundary{parent, off}
	}
}

// surround puts what is in the range in n, and n in its place.
func (p *Page) surround(r *liveRange, n *html.Node) {
	common := r.common()
	for k := following(common, common); k != nil; k = following(k, common) {
		if k.Type != html.TextNode && r.partly(k) {
			panic(domError(p.vm, "InvalidStateError", "the range cuts through a node that is not text"))
		}
	}
	if n.Type == html.DocumentNode || n.Type == html.DoctypeNode {
		panic(domError(p.vm, "InvalidNodeTypeError", "the node cannot hold the range"))
	}
	frag := p.extract(r, false)
	for k := n.FirstChild; k != nil; k = n.FirstChild {
		p.detach(k)
	}
	p.rangeInsert(r, n)
	p.insert(n, frag, nil)
	parent := n.Parent
	i := index(n)
	r.start, r.end = boundary{parent, i}, boundary{parent, i + 1}
}

// detach takes x out of its parent, as removeChild does.
func (p *Page) detach(x *html.Node) {
	if x.Parent == nil {
		return
	}
	if p.inDocument(x) {
		p.sheetChanged(x, true)
	}
	p.changedNode(x.Parent)
	p.removeChild(x)
}

// checkInsert throws when x cannot go in parent before child, as the DOM
// says.
func (p *Page) checkInsert(parent, x, child *html.Node) { p.checkValid(parent, x, child, false, false) }

// checkReplace throws when x cannot take the place of child in parent.
func (p *Page) checkReplace(parent, x, child *html.Node) { p.checkValid(parent, x, child, true, false) }

// checkReplaceAll throws when x cannot take the place of all children of
// parent: those do not count (whatwg/dom#1045).
func (p *Page) checkReplaceAll(parent, x *html.Node) { p.checkValid(parent, x, nil, false, true) }

func (p *Page) checkValid(parent, x, child *html.Node, replace, all bool) {
	hierarchy := func(msg string) { panic(domError(p.vm, "HierarchyRequestError", msg)) }
	if parent.Type != html.ElementNode && parent.Type != html.DocumentNode {
		hierarchy("the node cannot have children")
	}
	if p.hostIncludingContains(x, parent) {
		hierarchy("the node would contain itself")
	}
	if child != nil && child.Parent != parent || replace && child == nil {
		panic(domError(p.vm, "NotFoundError", "the node before which to insert is not a child"))
	}
	switch x.Type {
	case html.ElementNode, html.TextNode, html.CommentNode, html.DoctypeNode:
	case html.DocumentNode:
		if !isFragment(x) {
			hierarchy("a document cannot be inserted")
		}
	default:
		hierarchy("the node cannot be inserted")
	}
	isDoc := parent.Type == html.DocumentNode && !isFragment(parent)
	if x.Type == html.TextNode && isDoc {
		hierarchy("a document cannot hold text")
	}
	if x.Type == html.DoctypeNode && !isDoc {
		hierarchy("a doctype goes in a document")
	}
	if !isDoc {
		return
	}
	// When child is replaced, it does not count, nor do any children when
	// all are.
	has := func(t html.NodeType, from, to *html.Node) bool {
		if all {
			return false
		}
		for k := from; k != to; k = k.NextSibling {
			if k.Type == t && !(replace && k == child) {
				return true
			}
		}
		return false
	}
	doctypeAfter := child != nil && (!replace && child.Type == html.DoctypeNode || has(html.DoctypeNode, child.NextSibling, nil))
	switch x.Type {
	case html.DocumentNode:
		elems := 0
		for k := x.FirstChild; k != nil; k = k.NextSibling {
			switch k.Type {
			case html.ElementNode:
				elems++
			case html.TextNode:
				hierarchy("a document cannot hold text")
			}
		}
		if elems > 1 || elems == 1 && (has(html.ElementNode, parent.FirstChild, nil) || doctypeAfter) {
			hierarchy("a document has one element")
		}
	case html.ElementNode:
		if has(html.ElementNode, parent.FirstChild, nil) || doctypeAfter {
			hierarchy("a document has one element")
		}
	case html.DoctypeNode:
		if has(html.DoctypeNode, parent.FirstChild, nil) || child != nil && has(html.ElementNode, parent.FirstChild, child) || child == nil && has(html.ElementNode, parent.FirstChild, nil) {
			hierarchy("a document has one doctype, before its element")
		}
	}
}

// installRanges puts the functions of ranges and node iterators in n.
func (p *Page) installRanges(n *goja.Object) {
	vm := p.vm
	set := func(name string, f func(c goja.FunctionCall) goja.Value) { n.Set(name, f) }
	rng := func(c goja.FunctionCall) *liveRange {
		r, _ := c.Argument(0).Export().(*liveRange)
		if r == nil {
			panic(vm.NewTypeError("not a range"))
		}
		return r
	}
	must := func(v goja.Value) *html.Node {
		x := node(v)
		if x == nil {
			panic(vm.NewTypeError("not a node"))
		}
		return x
	}
	num := func(v goja.Value) int {
		f := v.ToFloat()
		if f != f || f < 0 {
			return int(uint32(v.ToInteger())) // as unsigned long
		}
		return int(f)
	}
	set("index", func(c goja.FunctionCall) goja.Value { return vm.ToValue(index(must(c.Argument(0)))) })
	set("length", func(c goja.FunctionCall) goja.Value { return vm.ToValue(nodeLength(must(c.Argument(0)))) })
	set("replaceData", func(c goja.FunctionCall) goja.Value {
		x := must(c.Argument(0))
		count := -1
		if v := c.Argument(2); !goja.IsUndefined(v) {
			count = num(v)
		}
		p.replaceData(x, num(c.Argument(1)), count, c.Argument(3).String())
		return goja.Undefined()
	})
	set("substring", func(c goja.FunctionCall) goja.Value {
		x := must(c.Argument(0))
		off := num(c.Argument(1))
		if off > u16len(x.Data) {
			panic(domError(vm, "IndexSizeError", "the offset is outside the text"))
		}
		return vm.ToValue(substring(x.Data, off, num(c.Argument(2))))
	})
	set("splitText", func(c goja.FunctionCall) goja.Value {
		return p.wrap(p.splitText(must(c.Argument(0)), num(c.Argument(1))))
	})
	set("normalize", func(c goja.FunctionCall) goja.Value {
		p.normalize(must(c.Argument(0)))
		return goja.Undefined()
	})
	set("checkInsert", func(c goja.FunctionCall) goja.Value {
		p.checkInsert(must(c.Argument(0)), must(c.Argument(1)), node(c.Argument(2)))
		return goja.Undefined()
	})
	set("checkReplace", func(c goja.FunctionCall) goja.Value {
		p.checkReplace(must(c.Argument(0)), must(c.Argument(1)), must(c.Argument(2)))
		return goja.Undefined()
	})

	set("rangeNew", func(c goja.FunctionCall) goja.Value { return vm.ToValue(p.newRange(must(c.Argument(0)))) })
	set("rangeBounds", func(c goja.FunctionCall) goja.Value {
		r := rng(c)
		return vm.NewArray(p.wrap(r.start.n), r.start.off, p.wrap(r.end.n), r.end.off, p.wrap(r.common()), r.collapsed())
	})
	set("rangeSet", func(c goja.FunctionCall) goja.Value {
		p.setBoundary(rng(c), c.Argument(1).ToBoolean(), must(c.Argument(2)), num(c.Argument(3)))
		return goja.Undefined()
	})
	set("rangeCollapse", func(c goja.FunctionCall) goja.Value {
		r := rng(c)
		if c.Argument(1).ToBoolean() {
			r.end = r.start
		} else {
			r.start = r.end
		}
		return goja.Undefined()
	})
	set("rangeCopy", func(c goja.FunctionCall) goja.Value {
		r := rng(c)
		o := p.newRange(r.start.n)
		o.start, o.end = r.start, r.end
		return vm.ToValue(o)
	})
	set("rangeCompare", func(c goja.FunctionCall) goja.Value {
		r := rng(c)
		o, _ := c.Argument(2).Export().(*liveRange)
		if o == nil {
			panic(vm.NewTypeError("not a range"))
		}
		var a, b boundary
		how := c.Argument(1).ToFloat()
		if math.IsNaN(how) || math.IsInf(how, 0) {
			how = 0 // unsigned short, as Web IDL converts it
		}
		switch uint16(int64(math.Trunc(how))) {
		case 0: // START_TO_START
			a, b = r.start, o.start
		case 1: // START_TO_END
			a, b = r.end, o.start
		case 2: // END_TO_END
			a, b = r.end, o.end
		case 3: // END_TO_START
			a, b = r.start, o.end
		default:
			panic(domError(vm, "NotSupportedError", "not a way to compare ranges"))
		}
		if rootOf(r.start.n) != rootOf(o.start.n) {
			panic(domError(vm, "WrongDocumentError", "the ranges are in different trees"))
		}
		return vm.ToValue(position(a, b))
	})
	set("rangePoint", func(c goja.FunctionCall) goja.Value {
		// comparePoint, or with a third argument isPointInRange.
		r, x, off := rng(c), must(c.Argument(1)), num(c.Argument(2))
		test := c.Argument(3).ToBoolean()
		if rootOf(x) != rootOf(r.start.n) {
			if test {
				return vm.ToValue(false)
			}
			panic(domError(vm, "WrongDocumentError", "the node is in another tree"))
		}
		if x.Type == html.DoctypeNode {
			panic(domError(vm, "InvalidNodeTypeError", "a range cannot be in a doctype"))
		}
		if off > nodeLength(x) {
			panic(domError(vm, "IndexSizeError", "the offset is outside the node"))
		}
		b := boundary{x, off}
		res := 0
		if position(b, r.start) < 0 {
			res = -1
		} else if position(b, r.end) > 0 {
			res = 1
		}
		if test {
			return vm.ToValue(res == 0)
		}
		return vm.ToValue(res)
	})
	set("rangeIntersects", func(c goja.FunctionCall) goja.Value {
		r, x := rng(c), must(c.Argument(1))
		if rootOf(x) != rootOf(r.start.n) {
			return vm.ToValue(false)
		}
		parent := x.Parent
		if parent == nil {
			return vm.ToValue(true)
		}
		i := index(x)
		return vm.ToValue(position(boundary{parent, i}, r.end) < 0 && position(boundary{parent, i + 1}, r.start) > 0)
	})
	set("rangeContent", func(c goja.FunctionCall) goja.Value {
		return p.wrap(p.rangeContent(rng(c), contentMode(c.Argument(1).ToInteger())))
	})
	set("rangeInsert", func(c goja.FunctionCall) goja.Value {
		p.rangeInsert(rng(c), must(c.Argument(1)))
		return goja.Undefined()
	})
	set("rangeSurround", func(c goja.FunctionCall) goja.Value {
		p.surround(rng(c), must(c.Argument(1)))
		return goja.Undefined()
	})
	set("rangeText", func(c goja.FunctionCall) goja.Value { return vm.ToValue(rangeText(rng(c))) })

	iter := func(c goja.FunctionCall) *nodeIter {
		it, _ := c.Argument(0).Export().(*nodeIter)
		if it == nil {
			panic(vm.NewTypeError("not a node iterator"))
		}
		return it
	}
	set("iterNew", func(c goja.FunctionCall) goja.Value {
		root := must(c.Argument(0))
		it := &nodeIter{root: root, ref: iterPointer{root, true}}
		p.iters = append(p.iters, weak.Make(it))
		return vm.ToValue(it)
	})
	set("iterRef", func(c goja.FunctionCall) goja.Value {
		it := iter(c)
		return vm.NewArray(p.wrap(it.ref.n), it.ref.before)
	})
	set("iterStep", func(c goja.FunctionCall) goja.Value {
		return p.wrap(iter(c).step(c.Argument(1).ToBoolean(), c.Argument(2).ToBoolean()))
	})
	set("iterDone", func(c goja.FunctionCall) goja.Value {
		it := iter(c)
		if c.Argument(1).ToBoolean() {
			it.ref = it.cand
		}
		it.walking = false
		return goja.Undefined()
	})
}
