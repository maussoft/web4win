package engine

import (
	"strings"

	"golang.org/x/net/html"
)

// The custom elements of the HTML standard: scripts define and upgrade
// them (see package script), and :defined matches the elements whose
// custom element state is "uncustomized" or "custom". The state that
// scripts set is kept in an internal attribute; without it the state is
// the one that elements are made with.

// Internal attributes that hold the custom element state and the is value
// of an element, which scripts set.
const (
	CEStateAttr = "-w4w-ce"
	CEIsAttr    = "-w4w-is"
	// CEStatesAttr holds the custom states of the CustomStateSet of a
	// custom element, which :state() matches, each ended by a 0 byte.
	CEStatesAttr = "-w4w-states"
	// CEFormAttr marks a form-associated custom element, a form control
	// that can be disabled.
	CEFormAttr = "-w4w-face"
)

// ValidCustomElementName reports whether name is a valid custom element
// name: a valid element local name that starts with a lowercase ASCII
// letter, has a hyphen and no uppercase ASCII letters, and is not one of
// the names that SVG and MathML have.
func ValidCustomElementName(name string) bool {
	if name == "" || name[0] < 'a' || name[0] > 'z' || !strings.Contains(name, "-") {
		return false
	}
	for i := 0; i < len(name); i++ {
		switch c := name[i]; {
		case c >= 'A' && c <= 'Z', c == 0, c == '\t', c == '\n', c == '\f', c == '\r', c == ' ', c == '/', c == '>':
			return false
		}
	}
	switch name {
	case "annotation-xml", "color-profile", "font-face", "font-face-src", "font-face-uri", "font-face-format", "font-face-name", "missing-glyph":
		return false
	}
	return true
}

// CustomElementIs returns the is value of element n, false when it is
// null: the one that a script made it with, or else that of its is
// attribute, as the parser makes an element.
func CustomElementIs(n *html.Node) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == CEIsAttr {
			return a.Val[min(len(a.Val), 1):], a.Val != ""
		}
	}
	if _, ok := HTMLLocalName(n); !ok {
		return "", false
	}
	return getAttr(n, "is")
}

// HTMLLocalName returns the local name of n when it is an element in the
// HTML namespace, which has a prefix in its name when its namespace is
// given in full.
func HTMLLocalName(n *html.Node) (string, bool) {
	if n.Type != html.ElementNode {
		return "", false
	}
	switch n.Namespace {
	case "":
		return n.Data, true
	case nsXHTML:
		return n.Data[strings.IndexByte(n.Data, ':')+1:], true
	}
	return "", false
}

// CEIsValue is the value of CEIsAttr for an is value; "" for null.
func CEIsValue(is string, ok bool) string {
	if !ok {
		return ""
	}
	return "=" + is
}

// CustomElementState returns the custom element state of element n:
// "undefined", "failed", "uncustomized", "precustomized" or "custom".
func CustomElementState(n *html.Node) string {
	if v, ok := getAttr(n, CEStateAttr); ok {
		return v
	}
	local, ok := HTMLLocalName(n)
	if !ok {
		return "uncustomized"
	}
	if _, ok := CustomElementIs(n); ok || ValidCustomElementName(local) {
		return "undefined"
	}
	return "uncustomized"
}

// customElementDefined tells that :defined matches n.
func customElementDefined(n *html.Node) bool {
	switch CustomElementState(n) {
	case "uncustomized", "custom":
		return true
	}
	return false
}

// hasCustomState tells that :state(state) matches n.
func hasCustomState(n *html.Node, state string) bool {
	v, ok := getAttr(n, CEStatesAttr)
	return ok && strings.Contains("\x00"+v, "\x00"+state+"\x00")
}
