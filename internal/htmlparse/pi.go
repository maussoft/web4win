package htmlparse

import "strings"

// PINamespace is the Namespace of a processing instruction: a CommentNode
// with it has the instruction's data as its Data and its target as the
// attribute "target".
const PINamespace = "#processing-instruction"

// comment returns the node of the current comment token, or nil when it is
// to be dropped.
//
// Processing instructions in HTML, as the declarative partial updates
// proposal adds them to the parser: <?target data> is a processing
// instruction when target starts with an ASCII letter or _, goes on with
// ASCII letters, digits, - and _, and does not start with xml in any case.
// Others stay the bogus comments they were. One ends at the first >, which
// a ? before it is not part of, and one that the end of the input ends is
// dropped.
func (p *parser) comment() *Node {
	n := &Node{Type: CommentNode, Data: p.tok.Data}
	if p.tok.PI == piNone || !strings.HasPrefix(n.Data, "?") {
		return n
	}
	eof := p.tok.PI == piEOF
	rest := n.Data[1:]
	if rest == "" || !(isASCIIAlpha(rest[0]) || rest[0] == '_') {
		if rest == "" && eof {
			return nil
		}
		return n
	}
	end := 0
	for end < len(rest) && (isASCIIAlpha(rest[end]) || rest[end] >= '0' && rest[end] <= '9' || rest[end] == '-' || rest[end] == '_') {
		end++
	}
	target := rest[:end]
	if end < len(rest) && !strings.ContainsRune("\t\n\f\r ?", rune(rest[end])) || strings.HasPrefix(strings.ToLower(target), "xml") {
		return n
	}
	if eof {
		return nil
	}
	data := strings.TrimLeft(rest[end:], "\t\n\f\r ")
	data = strings.TrimSuffix(data, "?")
	n.Namespace, n.Data = PINamespace, data
	n.Attr = []Attribute{{Key: "target", Val: target}}
	return n
}

func isASCIIAlpha(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }
