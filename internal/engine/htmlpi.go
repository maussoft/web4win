package engine

import (
	"io"
	"strings"

	"github.com/maussoft/web4win/internal/htmlparse"
	"golang.org/x/net/html"
)

// ParseHTML parses an HTML document, with scripting enabled or not. The
// parser of internal/htmlparse makes processing instructions of <?target
// data> as the declarative partial updates proposal has it, and keeps
// character references in comments as they are, as the HTML standard says.
func ParseHTML(r io.Reader, scripting bool) (*html.Node, error) {
	return htmlparse.ParseWithOptions(r, htmlparse.ParseOptionEnableScripting(scripting))
}

// ParseHTMLFragment parses an HTML fragment in context, with scripting
// enabled or not, as ParseHTML does a document.
func ParseHTMLFragment(s string, context *html.Node, scripting bool) ([]*html.Node, error) {
	return htmlparse.ParseFragmentWithOptions(strings.NewReader(s), context, htmlparse.ParseOptionEnableScripting(scripting))
}
