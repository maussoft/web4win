package script

import (
	"strings"

	"github.com/dop251/goja"
)

// The names of elements and attributes, and their namespaces.

const (
	nsXHTML = "http://www.w3.org/1999/xhtml"
	nsXML   = "http://www.w3.org/XML/1998/namespace"
	nsXMLNS = "http://www.w3.org/2000/xmlns/"
	// noNamespace is the Namespace of an element in no namespace, as the
	// engine has it.
	noNamespace = "-"
)

func nameStart(r rune) bool {
	return r == ':' || r == '_' || 'A' <= r && r <= 'Z' || 'a' <= r && r <= 'z' ||
		0xC0 <= r && r <= 0xD6 || 0xD8 <= r && r <= 0xF6 || 0xF8 <= r && r <= 0x2FF ||
		0x370 <= r && r <= 0x37D || 0x37F <= r && r <= 0x1FFF || 0x200C <= r && r <= 0x200D ||
		0x2070 <= r && r <= 0x218F || 0x2C00 <= r && r <= 0x2FEF || 0x3001 <= r && r <= 0xD7FF ||
		0xF900 <= r && r <= 0xFDCF || 0xFDF0 <= r && r <= 0xFFFD || 0x10000 <= r && r <= 0xEFFFF
}

func nameChar(r rune) bool {
	return nameStart(r) || r == '-' || r == '.' || '0' <= r && r <= '9' || r == 0xB7 ||
		0x300 <= r && r <= 0x36F || 0x203F <= r && r <= 0x2040
}

// xmlName tells whether s matches the Name production of XML.
func xmlName(s string) bool {
	for i, r := range s {
		if i == 0 && !nameStart(r) || !nameChar(r) {
			return false
		}
	}
	return s != ""
}

// qualifiedName checks a namespace and a qualified name as createElementNS
// does, and splits the name. An empty namespace is none.
func qualifiedName(vm *goja.Runtime, ns *string, qname string) (prefix, local string) {
	if !xmlName(qname) {
		panic(domError(vm, "InvalidCharacterError", "'"+qname+"' is not a valid name"))
	}
	local = qname
	if i := strings.IndexByte(qname, ':'); i >= 0 {
		prefix, local = qname[:i], qname[i+1:]
		if prefix == "" || local == "" || strings.IndexByte(local, ':') >= 0 || !xmlName(local) {
			panic(domError(vm, "NamespaceError", "'"+qname+"' is not a valid qualified name"))
		}
	}
	bad := func() { panic(domError(vm, "NamespaceError", "'"+qname+"' does not fit its namespace")) }
	switch {
	case prefix != "" && ns == nil:
		bad()
	case prefix == "xml" && *ns != nsXML:
		bad()
	case (qname == "xmlns" || prefix == "xmlns") != (ns != nil && *ns == nsXMLNS):
		bad()
	}
	return prefix, local
}
