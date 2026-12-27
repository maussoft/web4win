package engine

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/maussoft/web4win/internal/htmlparse"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The marks of CDATA sections and processing instructions in the tree: a
// CDATA section is a text node and a processing instruction a comment,
// each with the mark as its Namespace, which those nodes do not use
// otherwise. The target of a processing instruction is its one attribute.
const (
	CDATAMark = "#cdata-section"
	PIMark    = htmlparse.PINamespace
)

const (
	nsXMLNamespace = "http://www.w3.org/XML/1998/namespace"
	nsXMLNS        = "http://www.w3.org/2000/xmlns/"
	nsXLink        = "http://www.w3.org/1999/xlink"
)

// XMLOptions are the options of ParseXMLTree.
type XMLOptions struct {
	// XHTML takes elements in no namespace as XHTML when the root element
	// has none, as a page served as XHTML is shown.
	XHTML bool
	// Prefixes keeps the prefixes of elements and attributes, as the DOM
	// has them: the name of an element with a prefix is its qualified
	// name, and an attribute with a namespace has the prefix before a NUL
	// in its Namespace.
	Prefixes bool
	// HTMLEntities lets the document use the named character references
	// of HTML. Without it, only those of a doctype of XHTML or MathML can.
	HTMLEntities bool
}

// XMLError is a well-formedness error of an XML document.
type XMLError struct {
	Line, Column int
	Msg          string
}

func (e *XMLError) Error() string {
	return fmt.Sprintf("line %d, column %d: %s", e.Line, e.Column, e.Msg)
}

// xmlParser parses XML 1.0 with namespaces, without validating.
type xmlParser struct {
	s        string
	i        int
	opt      XMLOptions
	entities map[string]string // declared in the internal subset
	html     bool              // the named references of HTML may be used
	root     *html.Node
	scopes   []map[string]string // the prefixes declared, by element
	noNS     bool                // the root element has no namespace
	depth    int                 // of entity expansion
	declared bool                // the last reference was to a declared entity
	inEntity bool                // parses the replacement text of an entity
}

// ParseXMLTree parses an XML document into a tree of the form that the
// HTML parser gives: HTML elements have no namespace, SVG and MathML
// elements "svg" and "math", elements in no namespace "-", and others
// their namespace. A document that is not well-formed gives an
// *XMLError.
func ParseXMLTree(src string, opt XMLOptions) (root *html.Node, err error) {
	src = strings.TrimPrefix(src, "\ufeff")
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	p := &xmlParser{s: src, opt: opt, html: opt.HTMLEntities, root: &html.Node{Type: html.DocumentNode}}
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(*XMLError)
			if !ok {
				panic(r)
			}
			root, err = nil, e
		}
	}()
	if !utf8.ValidString(src) {
		p.fail("the document is not UTF-8")
	}
	p.document()
	return p.root, nil
}

func (p *xmlParser) fail(format string, args ...any) {
	line, col := 1, 1
	for _, r := range p.s[:min(p.i, len(p.s))] {
		if r == '\n' {
			line, col = line+1, 1
		} else {
			col++
		}
	}
	panic(&XMLError{Line: line, Column: col, Msg: fmt.Sprintf(format, args...)})
}

func (p *xmlParser) eof() bool { return p.i >= len(p.s) }

func (p *xmlParser) at(s string) bool { return strings.HasPrefix(p.s[p.i:], s) }

func (p *xmlParser) expect(s string) {
	if !p.at(s) {
		p.fail("expected %q", s)
	}
	p.i += len(s)
}

func xmlSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// space skips white space and reports whether there was any.
func (p *xmlParser) space() bool {
	start := p.i
	for p.i < len(p.s) && xmlSpace(p.s[p.i]) {
		p.i++
	}
	return p.i > start
}

func xmlNameStart(r rune) bool {
	return r == ':' || r == '_' || 'A' <= r && r <= 'Z' || 'a' <= r && r <= 'z' ||
		0xC0 <= r && r <= 0xD6 || 0xD8 <= r && r <= 0xF6 || 0xF8 <= r && r <= 0x2FF ||
		0x370 <= r && r <= 0x37D || 0x37F <= r && r <= 0x1FFF || 0x200C <= r && r <= 0x200D ||
		0x2070 <= r && r <= 0x218F || 0x2C00 <= r && r <= 0x2FEF || 0x3001 <= r && r <= 0xD7FF ||
		0xF900 <= r && r <= 0xFDCF || 0xFDF0 <= r && r <= 0xFFFD || 0x10000 <= r && r <= 0xEFFFF
}

func xmlNameChar(r rune) bool {
	return xmlNameStart(r) || r == '-' || r == '.' || '0' <= r && r <= '9' || r == 0xB7 ||
		0x300 <= r && r <= 0x36F || 0x203F <= r && r <= 0x2040
}

// xmlChar reports whether r matches the Char production.
func xmlChar(r rune) bool {
	return r == 0x9 || r == 0xA || r == 0xD || 0x20 <= r && r <= 0xD7FF || 0xE000 <= r && r <= 0xFFFD || 0x10000 <= r && r <= 0x10FFFF
}

// name reads a Name.
func (p *xmlParser) name() string {
	start := p.i
	for p.i < len(p.s) {
		r, n := utf8.DecodeRuneInString(p.s[p.i:])
		if p.i == start && !xmlNameStart(r) || !xmlNameChar(r) {
			break
		}
		p.i += n
	}
	if p.i == start {
		p.fail("expected a name")
	}
	return p.s[start:p.i]
}

// qname splits a qualified name, which has at most one colon, not at
// either end.
func (p *xmlParser) qname(s string) (prefix, local string) {
	i := strings.IndexByte(s, ':')
	if i < 0 {
		return "", s
	}
	prefix, local = s[:i], s[i+1:]
	if prefix == "" || local == "" || strings.IndexByte(local, ':') >= 0 {
		p.fail("%q is not a qualified name", s)
	}
	if r, _ := utf8.DecodeRuneInString(local); !xmlNameStart(r) {
		p.fail("%q is not a qualified name", s)
	}
	return prefix, local
}

func (p *xmlParser) document() {
	if p.at("<?xml") && len(p.s) > 5 && xmlSpace(p.s[5]) {
		end := strings.Index(p.s, "?>")
		if end < 0 {
			p.fail("unclosed XML declaration")
		}
		decl := p.s[5:end]
		if !strings.Contains(decl, "version") {
			p.fail("the XML declaration has no version")
		}
		p.i = end + 2
	}
	p.misc(p.root)
	if p.at("<!DOCTYPE") {
		p.doctype()
		p.misc(p.root)
	}
	if !p.at("<") || p.at("</") {
		p.fail("expected the root element")
	}
	p.element(p.root)
	p.misc(p.root)
	if !p.eof() {
		p.fail("content after the root element")
	}
}

// misc reads comments, processing instructions and white space.
func (p *xmlParser) misc(parent *html.Node) {
	for {
		p.space()
		switch {
		case p.at("<!--"):
			p.comment(parent)
		case p.at("<?"):
			p.pi(parent)
		default:
			return
		}
	}
}

func (p *xmlParser) comment(parent *html.Node) {
	p.i += 4
	end := strings.Index(p.s[p.i:], "-->")
	if end < 0 {
		p.fail("unclosed comment")
	}
	data := p.s[p.i : p.i+end]
	if strings.Contains(data, "--") || strings.HasSuffix(data, "-") {
		p.fail("-- in a comment")
	}
	p.chars(data)
	p.i += end + 3
	if parent != nil {
		parent.AppendChild(&html.Node{Type: html.CommentNode, Data: data})
	}
}

func (p *xmlParser) pi(parent *html.Node) {
	p.i += 2
	target := p.name()
	if strings.EqualFold(target, "xml") {
		p.fail("the XML declaration is not at the start")
	}
	if strings.IndexByte(target, ':') >= 0 {
		p.fail("a processing instruction target with a colon")
	}
	data := ""
	if !p.at("?>") {
		if !p.space() {
			p.fail("expected white space after the target")
		}
		end := strings.Index(p.s[p.i:], "?>")
		if end < 0 {
			p.fail("unclosed processing instruction")
		}
		data = p.s[p.i : p.i+end]
		p.chars(data)
		p.i += end
	}
	p.i += 2
	if parent != nil {
		parent.AppendChild(&html.Node{Type: html.CommentNode, Namespace: PIMark, Data: data,
			Attr: []html.Attribute{{Key: "target", Val: target}}})
	}
}

// chars checks that s has only characters that XML allows.
func (p *xmlParser) chars(s string) {
	for _, r := range s {
		if !xmlChar(r) {
			p.fail("the character U+%04X is not allowed", r)
		}
	}
}

// literal reads a quoted string.
func (p *xmlParser) literal() string {
	if p.eof() || p.s[p.i] != '"' && p.s[p.i] != '\'' {
		p.fail("expected a quoted string")
	}
	q := p.s[p.i]
	end := strings.IndexByte(p.s[p.i+1:], q)
	if end < 0 {
		p.fail("unclosed string")
	}
	v := p.s[p.i+1 : p.i+1+end]
	p.i += end + 2
	return v
}

// htmlDoctypes are the public identifiers of the doctypes whose documents
// may use the named character references of HTML, as HTML lists them.
var htmlDoctypes = []string{
	"-//W3C//DTD XHTML 1.0 Transitional//EN",
	"-//W3C//DTD XHTML 1.1//EN",
	"-//W3C//DTD XHTML 1.0 Strict//EN",
	"-//W3C//DTD XHTML 1.0 Frameset//EN",
	"-//W3C//DTD XHTML Basic 1.0//EN",
	"-//W3C//DTD XHTML 1.1 plus MathML 2.0//EN",
	"-//W3C//DTD XHTML 1.1 plus MathML 2.0 plus SVG 1.1//EN",
	"-//W3C//DTD MathML 2.0//EN",
	"-//WAPFORUM//DTD XHTML Mobile 1.0//EN",
}

func (p *xmlParser) doctype() {
	p.i += len("<!DOCTYPE")
	if !p.space() {
		p.fail("expected white space after DOCTYPE")
	}
	dt := &html.Node{Type: html.DoctypeNode, Data: p.name()}
	ws := p.space()
	var public, system string
	hasPublic, hasSystem := false, false
	if ws && p.at("PUBLIC") {
		p.i += 6
		if !p.space() {
			p.fail("expected white space after PUBLIC")
		}
		public, hasPublic = p.literal(), true
		for _, r := range public {
			if !(r == ' ' || r == '\n' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || strings.ContainsRune("-'()+,./:=?;!*#@$_%", r)) {
				p.fail("a character the public identifier does not allow")
			}
		}
		if !p.space() {
			p.fail("expected white space and the system identifier")
		}
		system, hasSystem = p.literal(), true
		p.space()
	} else if ws && p.at("SYSTEM") {
		p.i += 6
		if !p.space() {
			p.fail("expected white space after SYSTEM")
		}
		system, hasSystem = p.literal(), true
		p.space()
	}
	if hasPublic {
		dt.Attr = append(dt.Attr, html.Attribute{Key: "public", Val: public})
		for _, id := range htmlDoctypes {
			if public == id {
				p.html = true
			}
		}
	}
	if hasSystem {
		dt.Attr = append(dt.Attr, html.Attribute{Key: "system", Val: system})
	}
	if p.at("[") {
		p.i++
		p.subset()
		p.space()
	}
	p.expect(">")
	p.root.AppendChild(dt)
}

// subset reads the internal subset of a doctype, up to and with its "]",
// and keeps the general entities that it declares.
func (p *xmlParser) subset() {
	for {
		p.space()
		switch {
		case p.eof():
			p.fail("unclosed internal subset")
		case p.at("]"):
			p.i++
			return
		case p.at("<!--"):
			p.comment(nil)
		case p.at("<?"):
			p.pi(nil)
		case p.at("<!ENTITY"):
			p.i += len("<!ENTITY")
			if !p.space() {
				p.fail("expected white space after ENTITY")
			}
			param := false
			if p.at("%") {
				p.i++
				param = true
				p.space()
			}
			name := p.name()
			if !p.space() {
				p.fail("expected white space after the entity name")
			}
			value, internal := "", false
			switch {
			case p.at("\"") || p.at("'"):
				value, internal = p.literal(), true
			case p.at("SYSTEM"):
				p.i += 6
				p.space()
				p.literal()
			case p.at("PUBLIC"):
				p.i += 6
				p.space()
				p.literal()
				p.space()
				p.literal()
			default:
				p.fail("expected the value of the entity")
			}
			p.space()
			if p.at("NDATA") {
				p.i += 5
				p.space()
				p.name()
				p.space()
			}
			p.expect(">")
			if internal && !param {
				if p.entities == nil {
					p.entities = map[string]string{}
				}
				if _, ok := p.entities[name]; !ok {
					p.entities[name] = value
				}
			}
		case p.at("<!"):
			// ELEMENT, ATTLIST and NOTATION declarations: skipped.
			p.i += 2
			for !p.eof() && p.s[p.i] != '>' {
				if p.s[p.i] == '"' || p.s[p.i] == '\'' {
					p.literal()
					continue
				}
				p.i++
			}
			p.expect(">")
		case p.at("%"):
			p.i++
			p.name()
			p.expect(";")
		default:
			p.fail("unexpected content in the internal subset")
		}
	}
}

// reference reads a character or entity reference after its "&" and
// returns its text.
func (p *xmlParser) reference() string {
	p.i++
	if p.at("#") {
		p.i++
		base := 10
		if p.at("x") {
			p.i++
			base = 16
		}
		start := p.i
		for p.i < len(p.s) && p.s[p.i] != ';' {
			p.i++
		}
		n, err := strconv.ParseUint(p.s[start:p.i], base, 32)
		if err != nil || p.i == start || p.eof() {
			p.fail("a bad character reference")
		}
		p.i++
		if !xmlChar(rune(n)) {
			p.fail("a character reference to a character XML does not allow")
		}
		return string(rune(n))
	}
	name := p.name()
	p.expect(";")
	switch name {
	case "lt":
		return "<"
	case "gt":
		return ">"
	case "amp":
		return "&"
	case "apos":
		return "'"
	case "quot":
		return "\""
	}
	if v, ok := p.entities[name]; ok {
		p.declared = true
		return p.expand(v)
	}
	if p.html {
		if v, ok := xml.HTMLEntity[name]; ok {
			return v
		}
	}
	p.fail("the entity %q is not defined", name)
	return ""
}

// markupEntity reads a reference to a declared entity whose replacement
// text has markup, and returns that text.
func (p *xmlParser) markupEntity() (string, bool) {
	if p.at("&#") {
		return "", false
	}
	end := strings.IndexByte(p.s[p.i:], ';')
	if end < 0 {
		return "", false
	}
	v, ok := p.entities[p.s[p.i+1:p.i+end]]
	if !ok || !strings.Contains(v, "<") {
		return "", false
	}
	p.i += end + 1
	return v, true
}

// expand expands the references in the value of an entity.
func (p *xmlParser) expand(v string) string {
	if !strings.Contains(v, "&") {
		return v
	}
	p.depth++
	if p.depth > 8 {
		p.fail("entities nest too deep")
	}
	defer func() { p.depth-- }()
	sub := &xmlParser{s: v, opt: p.opt, entities: p.entities, html: p.html, depth: p.depth}
	var b strings.Builder
	for !sub.eof() {
		if sub.s[sub.i] == '&' {
			b.WriteString(sub.reference())
			continue
		}
		b.WriteByte(sub.s[sub.i])
		sub.i++
	}
	if b.Len() > 1<<20 {
		p.fail("an entity expands too far")
	}
	return b.String()
}

type xmlAttr struct {
	qname, value string
}

// lookup returns the namespace of a prefix in scope.
func (p *xmlParser) lookup(prefix string) (string, bool) {
	if prefix == "xml" {
		return nsXMLNamespace, true
	}
	for i := len(p.scopes) - 1; i >= 0; i-- {
		if ns, ok := p.scopes[i][prefix]; ok {
			return ns, ns != "" || prefix == ""
		}
	}
	return "", prefix == ""
}

func (p *xmlParser) element(parent *html.Node) {
	p.i++
	qname := p.name()
	var attrs []xmlAttr
	for {
		ws := p.space()
		if p.at(">") || p.at("/>") {
			break
		}
		if !ws {
			p.fail("expected white space before an attribute")
		}
		a := xmlAttr{qname: p.name()}
		p.space()
		p.expect("=")
		p.space()
		a.value = p.attrValue()
		for _, o := range attrs {
			if o.qname == a.qname {
				p.fail("the attribute %q is repeated", a.qname)
			}
		}
		attrs = append(attrs, a)
	}
	empty := p.at("/>")
	if empty {
		p.i += 2
	} else {
		p.i++
	}

	// The namespace declarations.
	scope := map[string]string{}
	for _, a := range attrs {
		prefix, local := p.qname(a.qname)
		switch {
		case prefix == "" && local == "xmlns":
			if a.value == nsXMLNamespace || a.value == nsXMLNS {
				p.fail("the default namespace cannot be %q", a.value)
			}
			scope[""] = a.value
		case prefix == "xmlns":
			if local == "xmlns" || a.value == nsXMLNS {
				p.fail("the xmlns prefix cannot be declared")
			}
			if (local == "xml") != (a.value == nsXMLNamespace) {
				p.fail("the xml prefix is only for the XML namespace")
			}
			if a.value == "" {
				p.fail("the prefix %q cannot be undeclared", local)
			}
			scope[local] = a.value
		}
	}
	p.scopes = append(p.scopes, scope)
	defer func() { p.scopes = p.scopes[:len(p.scopes)-1] }()

	prefix, local := p.qname(qname)
	uri, ok := p.lookup(prefix)
	if !ok || prefix == "xmlns" {
		p.fail("the prefix %q is not declared", prefix)
	}
	n := &html.Node{Type: html.ElementNode, Data: local}
	switch uri {
	case nsSVG:
		n.Namespace = "svg"
	case nsMath:
		n.Namespace = "math"
	case "":
		// A document without any namespace is taken as XHTML.
		if parent != p.root && !p.noNS || !p.opt.XHTML {
			n.Namespace = nsNone
		}
	case nsXHTML:
		if prefix != "" && p.opt.Prefixes {
			n.Namespace = nsXHTML
		}
	default:
		n.Namespace = uri
	}
	if prefix != "" && p.opt.Prefixes && n.Namespace != "" {
		n.Data = qname
	} else if n.Namespace == "" || n.Namespace == "svg" || n.Namespace == "math" {
		n.DataAtom = atom.Lookup([]byte(n.Data))
	}
	if parent == p.root && uri == "" {
		p.noNS = true
	}
	type expanded struct{ ns, local string }
	seen := map[expanded]bool{}
	for _, a := range attrs {
		prefix, local := p.qname(a.qname)
		at := html.Attribute{Key: local, Val: a.value}
		ns := ""
		switch {
		case prefix == "" && local == "xmlns":
			at.Namespace, ns = "xmlns", nsXMLNS
		case prefix == "xmlns":
			at.Namespace, ns = "xmlns", nsXMLNS
		case prefix == "":
		default:
			u, ok := p.lookup(prefix)
			if !ok {
				p.fail("the prefix %q is not declared", prefix)
			}
			ns = u
			switch {
			case u == nsXMLNamespace:
				at.Namespace = "xml"
			case u == nsXLink && (prefix == "xlink" || !p.opt.Prefixes):
				at.Namespace = "xlink"
			case p.opt.Prefixes:
				at.Namespace = prefix + "\x00" + u
			default:
				at.Namespace = u
			}
		}
		if e := (expanded{ns, local}); seen[e] {
			p.fail("the attribute %q is repeated", a.qname)
		} else {
			seen[e] = true
		}
		n.Attr = append(n.Attr, at)
	}
	parent.AppendChild(n)
	if empty {
		return
	}
	p.content(n)
	p.expect("</")
	if end := p.name(); end != qname {
		p.fail("the end tag %q does not match %q", end, qname)
	}
	p.space()
	p.expect(">")
}

// attrValue reads a quoted attribute value, normalized.
func (p *xmlParser) attrValue() string {
	if p.eof() || p.s[p.i] != '"' && p.s[p.i] != '\'' {
		p.fail("expected a quoted attribute value")
	}
	q := p.s[p.i]
	p.i++
	var b strings.Builder
	for {
		if p.eof() {
			p.fail("unclosed attribute value")
		}
		c := p.s[p.i]
		switch {
		case c == q:
			p.i++
			return b.String()
		case c == '<':
			p.fail("< in an attribute value")
		case c == '&':
			p.declared = false
			v := p.reference()
			if p.declared && strings.Contains(v, "<") {
				p.fail("< in an attribute value")
			}
			b.WriteString(v)
		case c == '\t' || c == '\n':
			b.WriteByte(' ')
			p.i++
		default:
			r, n := utf8.DecodeRuneInString(p.s[p.i:])
			if !xmlChar(r) {
				p.fail("the character U+%04X is not allowed", r)
			}
			b.WriteRune(r)
			p.i += n
		}
	}
}

// xmlText adds text to n, to its last text node if it has one.
func xmlText(n *html.Node, s string) {
	if l := n.LastChild; l != nil && l.Type == html.TextNode && l.Namespace == "" {
		l.Data += s
		return
	}
	n.AppendChild(&html.Node{Type: html.TextNode, Data: s})
}

// content reads the content of element n up to its end tag.
func (p *xmlParser) content(n *html.Node) {
	for {
		switch {
		case p.eof():
			if p.inEntity {
				return
			}
			p.fail("the element %q is not closed", n.Data)
		case p.at("</"):
			return
		case p.at("<!--"):
			p.comment(n)
		case p.at("<![CDATA["):
			p.i += 9
			end := strings.Index(p.s[p.i:], "]]>")
			if end < 0 {
				p.fail("unclosed CDATA section")
			}
			data := p.s[p.i : p.i+end]
			p.chars(data)
			p.i += end + 3
			n.AppendChild(&html.Node{Type: html.TextNode, Namespace: CDATAMark, Data: data})
		case p.at("<?"):
			p.pi(n)
		case p.at("<!"):
			p.fail("unexpected markup")
		case p.at("<"):
			p.element(n)
		case p.at("&"):
			if v, ok := p.markupEntity(); ok {
				// An entity with markup is parsed in place.
				p.depth++
				if p.depth > 8 {
					p.fail("entities nest too deep")
				}
				sub := &xmlParser{s: v, opt: p.opt, entities: p.entities, html: p.html, root: p.root, scopes: p.scopes, noNS: p.noNS, depth: p.depth, inEntity: true}
				sub.content(n)
				p.depth--
				continue
			}
			xmlText(n, p.reference())
		default:
			start := p.i
			for p.i < len(p.s) && p.s[p.i] != '<' && p.s[p.i] != '&' {
				p.i++
			}
			s := p.s[start:p.i]
			if strings.Contains(s, "]]>") {
				p.fail("]]> in text")
			}
			p.chars(s)
			xmlText(n, s)
		}
	}
}
