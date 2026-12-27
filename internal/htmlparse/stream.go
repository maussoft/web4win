// Package htmlparse is the HTML parser of golang.org/x/net/html, changed
// to parse a document as its input comes, as the parser of a browser does:
// it stops after the end tag of each script so that the script can run,
// and takes the text that a script writes with document.write at the
// insertion point. The trees it makes are of golang.org/x/net/html nodes.
package htmlparse

import (
	"fmt"
	"io"
)

// A Stream parses a document whose input comes in parts: from the network
// with Append and Close, and from scripts with Insert.
type Stream struct {
	p    *parser
	z    *Tokenizer
	ips  []int // the insertion points, the innermost last
	done bool
	err  error
}

// NewStream returns a parser that builds the document in doc, an empty
// document node, with the scripting flag of the parser set to scripting.
func NewStream(doc *Node, scripting bool) *Stream {
	z := NewStreamTokenizer()
	p := &parser{
		tokenizer:  z,
		doc:        doc,
		scripting:  scripting,
		framesetOK: true,
		im:         initialIM,
		stream:     true,
	}
	return &Stream{p: p, z: z}
}

// Append adds input at the end, as it comes from the network.
func (s *Stream) Append(b []byte) {
	s.z.Insert(s.z.Len(), b)
}

// Close tells that no more input comes after what the stream has.
func (s *Stream) Close() { s.z.SetEOF() }

// Done reports whether the whole document was parsed.
func (s *Stream) Done() bool { return s.done }

// Err returns why the parser stopped before the end, as when the elements
// are nested too deep.
func (s *Stream) Err() error { return s.err }

// PushInsertionPoint sets the insertion point where the parser is, as when
// it runs a script, keeping the one before for PopInsertionPoint.
func (s *Stream) PushInsertionPoint() { s.ips = append(s.ips, s.z.Pos()) }

// PushEndInsertionPoint sets the insertion point at the end of the input,
// as document.open does.
func (s *Stream) PushEndInsertionPoint() { s.ips = append(s.ips, s.z.Len()) }

// PopInsertionPoint gives the insertion point back the value it had before
// the last PushInsertionPoint.
func (s *Stream) PopInsertionPoint() {
	if len(s.ips) > 0 {
		s.ips = s.ips[:len(s.ips)-1]
	}
}

// HasInsertionPoint reports whether the insertion point is defined.
func (s *Stream) HasInsertionPoint() bool { return len(s.ips) > 0 }

// Insert puts text in the input just before the insertion point.
func (s *Stream) Insert(text string) {
	if len(s.ips) == 0 || text == "" {
		return
	}
	i := s.ips[len(s.ips)-1]
	s.z.Insert(i, []byte(text))
	for k := range s.ips {
		if s.ips[k] >= i {
			s.ips[k] += len(text)
		}
	}
}

// Inserted returns the nodes that the parser put in the tree since it was
// last called, in the order they were put there.
func (s *Stream) Inserted() []*Node {
	n := s.p.inserted
	s.p.inserted = nil
	return n
}

// OnInsert makes the parser call f with each node that it puts in the
// tree, at once.
func (s *Stream) OnInsert(f func(*Node)) { s.p.onInsert = f }

// OpenElements returns the stack of open elements, the current node last.
func (s *Stream) OpenElements() []*Node { return s.p.oe }

// Run parses the input it has, up to the insertion point with toIP, and
// returns the script element whose end tag it parsed, which is to run
// before the parser goes on, or nil at the end of the input. The text of
// the tree is up to date when it returns.
func (s *Stream) Run(toIP bool) (script *Node) {
	if s.done {
		return nil
	}
	if toIP && len(s.ips) > 0 {
		s.z.SetStop(s.ips[len(s.ips)-1])
	} else {
		s.z.SetStop(-1)
	}
	defer s.flushText()
	defer func() {
		if r := recover(); r != nil {
			s.done, s.err = true, fmt.Errorf("%v", r)
			script = nil
		}
	}()
	p := s.p
	for {
		n := p.oe.top()
		p.tokenizer.AllowCDATA(n != nil && n.Namespace != "")
		if p.tokenizer.Next() == WaitToken {
			return nil
		}
		p.tok = p.tokenizer.Token()
		eof := false
		if p.tok.Type == ErrorToken {
			if err := p.tokenizer.Err(); err != nil && err != io.EOF {
				s.done, s.err = true, err
				return nil
			}
			eof = true
		}
		p.parseCurrentToken()
		if eof {
			s.done = true
			return nil
		}
		if p.script != nil {
			script, p.script = p.script, nil
			return script
		}
	}
}

// flushText puts the text that the parser keeps for text nodes in them.
func (s *Stream) flushText() {
	for n, b := range s.p.textNodes {
		n.Data = string(b)
	}
	s.p.textNodes = nil
}

// Quirks reports whether the document is in quirks mode.
func (s *Stream) Quirks() bool { return s.p.quirks }
