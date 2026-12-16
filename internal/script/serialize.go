package script

import (
	"errors"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/engine"
	"golang.org/x/net/html"
)

// The serializations of HTML and of DOM Parsing: innerHTML and outerHTML
// of nodes in HTML documents serialize as HTML, those of nodes in XML
// documents and XMLSerializer as XML.

// elementParts returns the namespace, "" for none, the prefix and the
// local name of an element.
func elementParts(n *html.Node) (ns, prefix, local string) {
	ns, local = elementNS(n), n.Data
	if n.Namespace != "" && n.Namespace != noNamespace {
		if i := strings.IndexByte(n.Data, ':'); i > 0 {
			prefix, local = n.Data[:i], n.Data[i+1:]
		}
	}
	return ns, prefix, local
}

// doctypeIDs returns the public and system identifiers of a doctype.
func doctypeIDs(n *html.Node) (public, system string) {
	for _, a := range n.Attr {
		switch a.Key {
		case "public":
			public = a.Val
		case "system":
			system = a.Val
		}
	}
	return public, system
}

// voidElement reports whether an HTML element has no end tag.
func voidElement(local string) bool {
	switch local {
	case "area", "base", "basefont", "bgsound", "br", "col", "embed", "frame", "hr", "img", "input", "keygen", "link", "meta", "param", "source", "track", "wbr":
		return true
	}
	return false
}

// serializeHTML writes the children of n as the HTML fragment
// serialization algorithm does; scripting tells whether scripting is
// enabled in the document, which keeps the text of <noscript> as it is.
func (p *Page) serializeHTML(b *strings.Builder, n *html.Node, scripting bool) {
	if t := p.templateContent(n); t != nil {
		n = t
	}
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		p.serializeHTMLNode(b, k, scripting)
	}
}

func (p *Page) serializeHTMLNode(b *strings.Builder, k *html.Node, scripting bool) {
	switch {
	case k.Type == html.ElementNode:
		ns, _, local := elementParts(k)
		tag := k.Data
		if ns == nsXHTML || ns == "http://www.w3.org/2000/svg" || ns == "http://www.w3.org/1998/Math/MathML" {
			tag = local
		}
		b.WriteByte('<')
		b.WriteString(tag)
		// An is value without an is attribute is written as one.
		if is, ok := engine.CustomElementIs(k); ok && !hasAttr(k, "is") {
			b.WriteString(` is="`)
			escapeHTML(b, is, true)
			b.WriteByte('"')
		}
		for _, a := range k.Attr {
			if engine.InternalAttr(a.Key) {
				continue
			}
			b.WriteByte(' ')
			uri, prefix := attrNS(a)
			switch {
			case uri == "":
				b.WriteString(a.Key)
			case uri == nsXML:
				b.WriteString("xml:" + a.Key)
			case uri == nsXMLNS && a.Key == "xmlns":
				b.WriteString("xmlns")
			case uri == nsXMLNS:
				b.WriteString("xmlns:" + a.Key)
			case uri == "http://www.w3.org/1999/xlink":
				b.WriteString("xlink:" + a.Key)
			case prefix != "":
				b.WriteString(prefix + ":" + a.Key)
			default:
				b.WriteString(a.Key)
			}
			b.WriteString(`="`)
			escapeHTML(b, a.Val, true)
			b.WriteByte('"')
		}
		b.WriteByte('>')
		if ns == nsXHTML && voidElement(local) {
			return
		}
		p.serializeHTML(b, k, scripting)
		b.WriteString("</" + tag + ">")
	case isCDATA(k), k.Type == html.TextNode:
		if par := k.Parent; par != nil && par.Type == html.ElementNode && elementNS(par) == nsXHTML {
			switch _, _, local := elementParts(par); local {
			case "style", "script", "xmp", "iframe", "noembed", "noframes", "plaintext":
				b.WriteString(k.Data)
				return
			case "noscript":
				if scripting {
					b.WriteString(k.Data)
					return
				}
			}
		}
		escapeHTML(b, k.Data, false)
	case isPI(k):
		b.WriteString("<?" + piTarget(k) + " " + k.Data + ">")
	case k.Type == html.CommentNode:
		b.WriteString("<!--" + k.Data + "-->")
	case k.Type == html.DoctypeNode:
		b.WriteString("<!DOCTYPE " + k.Data + ">")
	}
}

// escapeHTML escapes a string as HTML serializes text, or an attribute
// value with attr.
func escapeHTML(b *strings.Builder, s string, attr bool) {
	for _, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == 0xA0:
			b.WriteString("&nbsp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '"' && attr:
			b.WriteString("&quot;")
		default:
			b.WriteRune(r)
		}
	}
}

// errNotWellFormed is returned by serializeXML for a node that cannot be
// serialized as well-formed XML.
var errNotWellFormed = errors.New("the node cannot be serialized as well-formed XML")

// prefixMap is the namespace prefix map of DOM Parsing: the prefixes of
// each namespace, "" for none, in the order they were added.
type prefixMap map[string][]string

func (m prefixMap) clone() prefixMap {
	c := make(prefixMap, len(m))
	for k, v := range m {
		c[k] = append([]string(nil), v...)
	}
	return c
}

func (m prefixMap) has(ns, prefix string) bool {
	for _, p := range m[ns] {
		if p == prefix {
			return true
		}
	}
	return false
}

// preferred retrieves a preferred prefix string: prefix when it is one of
// the namespace, else the last one added; ok is false when there is none.
func (m prefixMap) preferred(prefix, ns string) (string, bool) {
	list := m[ns]
	if len(list) == 0 {
		return "", false
	}
	for _, p := range list {
		if p == prefix {
			return p, true
		}
	}
	return list[len(list)-1], true
}

// xmlSerializer runs the XML serialization algorithm of DOM Parsing.
type xmlSerializer struct {
	p          *Page
	b          strings.Builder
	wellFormed bool // the require well-formed flag
	index      int  // the prefix index
}

// serializeXML produces an XML serialization of n, of its children only
// with children.
func (p *Page) serializeXML(n *html.Node, wellFormed, children bool) (s string, err error) {
	x := &xmlSerializer{p: p, wellFormed: wellFormed, index: 1}
	defer func() {
		if r := recover(); r != nil {
			if r != errNotWellFormed {
				panic(r)
			}
			s, err = "", errNotWellFormed
		}
	}()
	m := prefixMap{nsXML: {"xml"}}
	var none *string
	if children {
		if t := p.templateContent(n); t != nil {
			n = t
		}
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			x.node(k, none, m)
		}
	} else {
		x.node(n, none, m)
	}
	return x.b.String(), nil
}

func (x *xmlSerializer) fail() { panic(errNotWellFormed) }

// xmlChars reports whether s matches the Char production of XML.
func xmlChars(s string) bool {
	for _, r := range s {
		if !(r == 0x9 || r == 0xA || r == 0xD || 0x20 <= r && r <= 0xD7FF || 0xE000 <= r && r <= 0xFFFD || 0x10000 <= r && r <= 0x10FFFF) {
			return false
		}
	}
	return true
}

// ns is the context namespace, nil for null.
func (x *xmlSerializer) node(n *html.Node, ns *string, m prefixMap) {
	b := &x.b
	switch {
	case n.Type == html.ElementNode:
		x.element(n, ns, m)
	case n.Type == html.DocumentNode:
		if x.wellFormed && x.p.isDocument(n) {
			has := false
			for k := n.FirstChild; k != nil; k = k.NextSibling {
				has = has || k.Type == html.ElementNode
			}
			if !has {
				x.fail()
			}
		}
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			x.node(k, ns, m)
		}
	case isCDATA(n):
		b.WriteString("<![CDATA[" + n.Data + "]]>")
	case n.Type == html.TextNode:
		if x.wellFormed && !xmlChars(n.Data) {
			x.fail()
		}
		for _, r := range n.Data {
			switch r {
			case '&':
				b.WriteString("&amp;")
			case '<':
				b.WriteString("&lt;")
			case '>':
				b.WriteString("&gt;")
			default:
				b.WriteRune(r)
			}
		}
	case isPI(n):
		t := piTarget(n)
		if x.wellFormed && (strings.Contains(t, ":") || strings.EqualFold(t, "xml") || !xmlChars(n.Data) || strings.Contains(n.Data, "?>")) {
			x.fail()
		}
		b.WriteString("<?" + t + " " + n.Data + "?>")
	case n.Type == html.CommentNode:
		if x.wellFormed && (!xmlChars(n.Data) || strings.Contains(n.Data, "--") || strings.HasSuffix(n.Data, "-")) {
			x.fail()
		}
		b.WriteString("<!--" + n.Data + "-->")
	case n.Type == html.DoctypeNode:
		public, system := doctypeIDs(n)
		if x.wellFormed {
			for _, r := range public {
				if !(r == 0x20 || r == 0xD || r == 0xA || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || strings.ContainsRune("-'()+,./:=?;!*#@$_%", r)) {
					x.fail()
				}
			}
			if strings.Contains(system, `"`) && strings.Contains(system, "'") {
				x.fail()
			}
		}
		b.WriteString("<!DOCTYPE " + n.Data)
		if public != "" {
			b.WriteString(` PUBLIC "` + public + `"`)
		}
		if system != "" && public == "" {
			b.WriteString(" SYSTEM")
		}
		if system != "" {
			b.WriteString(` "` + system + `"`)
		}
		b.WriteString(">")
	}
}

func strp(s string) *string { return &s }

// nsOrNull is the namespace of DOM Parsing for one of the engine: "" is
// null.
func nsOrNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func sameNS(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// key is the key of a namespace in a prefixMap, "" for null.
func key(ns *string) string {
	if ns == nil {
		return ""
	}
	return *ns
}

func (x *xmlSerializer) element(n *html.Node, inherited *string, pm prefixMap) {
	b := &x.b
	nsStr, prefix, local := elementParts(n)
	if x.wellFormed && (strings.Contains(local, ":") || !xmlName(local)) {
		x.fail()
	}
	b.WriteByte('<')
	qname := ""
	skipEnd, ignoreNSDef := false, false
	m := pm.clone()
	localPrefixes := map[string]string{}
	localDefault := x.recordNamespaces(n, m, localPrefixes)
	ns := nsOrNull(nsStr)
	switch {
	case sameNS(inherited, ns):
		if localDefault != nil {
			ignoreNSDef = true
		}
		if nsStr == nsXML {
			qname = "xml:" + local
		} else {
			qname = local
		}
		b.WriteString(qname)
	default:
		candidate, ok := m.preferred(prefix, key(ns))
		if prefix == "xmlns" {
			if x.wellFormed {
				x.fail()
			}
			candidate, ok = prefix, true
		}
		switch {
		case ok:
			qname = candidate + ":" + local
			if localDefault != nil && *localDefault != nsXML {
				inherited = nsOrNull(*localDefault)
			}
			b.WriteString(qname)
		case prefix != "":
			if _, taken := localPrefixes[prefix]; taken {
				prefix = x.generate(m, key(ns))
			} else {
				m[key(ns)] = append(m[key(ns)], prefix)
			}
			qname = prefix + ":" + local
			b.WriteString(qname + " xmlns:" + prefix + `="`)
			x.attrValue(nsStr)
			b.WriteByte('"')
			if localDefault != nil {
				inherited = nsOrNull(*localDefault)
			}
		case localDefault == nil || !sameNS(nsOrNull(*localDefault), ns):
			ignoreNSDef = true
			qname = local
			inherited = ns
			b.WriteString(qname + ` xmlns="`)
			x.attrValue(nsStr)
			b.WriteByte('"')
		default:
			qname = local
			inherited = ns
			b.WriteString(qname)
		}
	}
	x.attributes(n, m, localPrefixes, ignoreNSDef)
	if n.FirstChild == nil {
		if nsStr == nsXHTML && voidElement(local) {
			b.WriteString(" /")
			skipEnd = true
		} else if nsStr != nsXHTML {
			b.WriteString("/")
			skipEnd = true
		}
	}
	b.WriteByte('>')
	if skipEnd {
		return
	}
	kids := n
	if t := x.p.templateContent(n); t != nil {
		kids = t
	}
	for k := kids.FirstChild; k != nil; k = k.NextSibling {
		x.node(k, inherited, m)
	}
	b.WriteString("</" + qname + ">")
}

// generate generates a prefix for a namespace.
func (x *xmlSerializer) generate(m prefixMap, ns string) string {
	p := "ns" + strconv.Itoa(x.index)
	x.index++
	m[ns] = append(m[ns], p)
	return p
}

// recordNamespaces records the namespace information of an element: the
// prefixes its attributes declare go in m and local, and the value of its
// default namespace declaration is returned, nil for none.
func (x *xmlSerializer) recordNamespaces(n *html.Node, m prefixMap, local map[string]string) *string {
	var def *string
	for _, a := range n.Attr {
		if engine.InternalAttr(a.Key) {
			continue
		}
		uri, prefix := attrNS(a)
		if uri != nsXMLNS {
			continue
		}
		if prefix == "" {
			def = strp(a.Val)
			continue
		}
		prefixDef, nsDef := a.Key, a.Val
		if nsDef == nsXML {
			continue
		}
		if m.has(nsDef, prefixDef) {
			continue
		}
		m[nsDef] = append(m[nsDef], prefixDef)
		local[prefixDef] = nsDef
	}
	return def
}

func (x *xmlSerializer) attributes(n *html.Node, m prefixMap, localPrefixes map[string]string, ignoreNSDef bool) {
	b := &x.b
	type name struct{ ns, local string }
	seen := map[name]bool{}
	for _, a := range n.Attr {
		if engine.InternalAttr(a.Key) {
			continue
		}
		uri, prefix := attrNS(a)
		if uri == "" && a.Key == "xmlns" && !x.wellFormed {
			// An xmlns attribute in no namespace would declare the
			// default namespace when parsed again: browsers drop it.
			continue
		}
		if x.wellFormed && seen[name{uri, a.Key}] {
			x.fail()
		}
		seen[name{uri, a.Key}] = true
		candidate, ok := "", false
		if uri != "" {
			candidate, ok = m.preferred(prefix, uri)
			if uri == nsXMLNS {
				lp, has := localPrefixes[a.Key]
				if a.Val == nsXML || prefix == "" && ignoreNSDef || prefix != "" && (!has || lp != a.Val) {
					continue
				}
				if x.wellFormed && (a.Val == nsXMLNS || a.Val == "") {
					x.fail()
				}
				if prefix == "xmlns" {
					candidate, ok = "xmlns", true
				}
			} else if !ok {
				candidate, ok = x.generate(m, uri), true
				b.WriteString(" xmlns:" + candidate + `="`)
				x.attrValue(uri)
				b.WriteByte('"')
			}
		}
		b.WriteByte(' ')
		if ok {
			b.WriteString(candidate + ":")
		}
		if x.wellFormed && (strings.Contains(a.Key, ":") || !xmlName(a.Key) || a.Key == "xmlns" && uri == "") {
			x.fail()
		}
		b.WriteString(a.Key + `="`)
		x.attrValue(a.Val)
		b.WriteByte('"')
	}
}

// attrValue writes an attribute value, escaped.
func (x *xmlSerializer) attrValue(s string) {
	if x.wellFormed && !xmlChars(s) {
		x.fail()
	}
	for _, r := range s {
		switch r {
		case '&':
			x.b.WriteString("&amp;")
		case '"':
			x.b.WriteString("&quot;")
		case '<':
			x.b.WriteString("&lt;")
		case '>':
			x.b.WriteString("&gt;")
		case '\t':
			x.b.WriteString("&#9;")
		case '\n':
			x.b.WriteString("&#10;")
		case '\r':
			x.b.WriteString("&#13;")
		default:
			x.b.WriteRune(r)
		}
	}
}
