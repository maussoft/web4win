package engine

import (
	"strings"

	"golang.org/x/net/html"
)

// corsSep joins a URL to the CORS settings of the element or url() that
// asks for it (its crossorigin attribute or cross-origin() modifier), in
// the key of an image, font or style sheet: the same file loaded with
// and without CORS is a different resource, as browsers keep them apart.
const corsSep = "\x00cors:"

// WithCORS returns the key of the resource at u asked for with the CORS
// settings cors: "anonymous" or "use-credentials", or "" for none.
func WithCORS(u, cors string) string {
	if u == "" || cors == "" {
		return u
	}
	return u + corsSep + cors
}

// SplitRequest splits what ImageRequests, FontRequests or SheetRequests
// returns into the URL to load and its CORS settings: "" for none,
// "anonymous" or "use-credentials". An image or style sheet without them
// is a no-cors request; a font is always loaded with CORS, and "" is
// "anonymous" for it.
func SplitRequest(key string) (u, cors string) {
	u, cors, _ = strings.Cut(key, corsSep)
	return u, cors
}

// CORSSetting returns the CORS settings of a crossorigin attribute value,
// as HTML maps it: a missing attribute is none, use-credentials is
// itself, and any other value is anonymous.
func CORSSetting(v string, present bool) string {
	switch {
	case !present:
		return ""
	case strings.EqualFold(strings.TrimSpace(v), "use-credentials"):
		return "use-credentials"
	}
	return "anonymous"
}

// svgRefKey returns the key of the SVG file at u that a reference to an
// element in it (a paint server, marker, clip path or filter) loads: one
// of another origin is a CORS request, as SVG 2 fetches it, so that it
// is used only when its server allows it.
func (d *Document) svgRefKey(u string) string {
	if d.sameOrigin(u) {
		return u
	}
	return WithCORS(u, "anonymous")
}

// crossOriginAttr returns the CORS settings of the crossorigin attribute
// of an element.
func crossOriginAttr(n *html.Node) string {
	v, ok := getAttr(n, "crossorigin")
	return CORSSetting(v, ok)
}
