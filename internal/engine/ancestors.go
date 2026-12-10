package engine

import (
	"slices"

	"golang.org/x/net/html"
)

// ancestorFilter is a counting Bloom filter of the ids, classes and tags
// of the ancestors of the element that the cascade styles. A selector
// whose ancestor compounds need one that no ancestor has cannot match, so
// its rule is passed over without walking up the tree, as browsers do.
type ancestorFilter struct {
	counts [ancestorBits]uint32
	pushed []uint32     // the hashes of the elements pushed, in order
	sizes  []int        // how many hashes each element pushed
	nodes  []*html.Node // the elements pushed, outermost first
	chain  []*html.Node // scratch for at
}

const ancestorBits = 1 << 12

// ancestorHash is the hash of an id ('#'), class ('.') or tag ('t').
func ancestorHash(kind byte, s string) uint32 {
	h := uint32(2166136261)
	h = (h ^ uint32(kind)) * 16777619
	for i := 0; i < len(s); i++ {
		h = (h ^ uint32(s[i])) * 16777619
	}
	return h
}

// slots returns the two counters of a hash.
func (f *ancestorFilter) slots(h uint32) (int, int) {
	return int(h & (ancestorBits - 1)), int(h>>16) & (ancestorBits - 1)
}

// push adds element n as the innermost ancestor: the keys that its
// compounds match by, as simple.match reads them.
func (f *ancestorFilter) push(n *html.Node) {
	start := len(f.pushed)
	f.pushed = append(f.pushed, ancestorHash('t', n.Data))
	id, class := false, false
	for _, a := range n.Attr {
		if a.Namespace != "" {
			continue
		}
		switch {
		case a.Key == "id" && !id:
			id = true
			f.pushed = append(f.pushed, ancestorHash('#', a.Val))
		case a.Key == "class" && !class:
			class = true
			v := a.Val
			for i := 0; i < len(v); {
				for i < len(v) && isHTMLSpaceByte(v[i]) {
					i++
				}
				j := i
				for j < len(v) && !isHTMLSpaceByte(v[j]) {
					j++
				}
				if j > i {
					f.pushed = append(f.pushed, ancestorHash('.', v[i:j]))
				}
				i = j
			}
		}
	}
	for _, h := range f.pushed[start:] {
		a, b := f.slots(h)
		f.counts[a]++
		f.counts[b]++
	}
	f.sizes = append(f.sizes, len(f.pushed)-start)
	f.nodes = append(f.nodes, n)
}

// pop takes the innermost ancestor away.
func (f *ancestorFilter) pop() {
	k := len(f.sizes) - 1
	start := len(f.pushed) - f.sizes[k]
	for _, h := range f.pushed[start:] {
		a, b := f.slots(h)
		f.counts[a]--
		f.counts[b]--
	}
	f.pushed, f.sizes, f.nodes = f.pushed[:start], f.sizes[:k], f.nodes[:k]
}

// at makes the filter that of the element ancestors of n, keeping those
// it has in common with the elements pushed.
func (f *ancestorFilter) at(n *html.Node) {
	chain := f.chain[:0]
	for p := parentElement(n); p != nil; p = parentElement(p) {
		chain = append(chain, p)
	}
	slices.Reverse(chain)
	k := 0
	for k < len(chain) && k < len(f.nodes) && chain[k] == f.nodes[k] {
		k++
	}
	for len(f.nodes) > k {
		f.pop()
	}
	for _, p := range chain[k:] {
		f.push(p)
	}
	clear(chain)
	f.chain = chain[:0]
}

// mayMatch tells whether the ancestors may have all of the hashes.
func (f *ancestorFilter) mayMatch(hashes []uint32) bool {
	for _, h := range hashes {
		a, b := f.slots(h)
		if f.counts[a] == 0 || f.counts[b] == 0 {
			return false
		}
	}
	return true
}

// ancestorHashes returns the hashes of the ids, classes and tags that the
// ancestors of an element must have for s to match it: those of the
// compounds left of a descendant or child combinator. A compound left of
// a sibling combinator matches a sibling, of the element or of an
// ancestor, which is no ancestor itself.
func ancestorHashes(s *selector) []uint32 {
	var out []uint32
	for i, c := range s.combs {
		if c != ' ' && c != '>' {
			continue
		}
		p := s.parts[i]
		// A tag in mixed case matches HTML elements in lower case.
		if p.tag != "" && p.tag == p.tagLower {
			out = append(out, ancestorHash('t', p.tag))
		}
		for _, x := range p.subs {
			if x.kind == '#' || x.kind == '.' && x.name != "" {
				out = append(out, ancestorHash(x.kind, x.name))
			}
		}
	}
	return out
}
