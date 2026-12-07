package engine

import (
	"fmt"
	"io"
	"strings"
)

// Dump writes the box tree, for debugging.
func (p *Page) Dump(w io.Writer) {
	if p.boxes != nil {
		dumpBox(w, p.boxes, 0)
	}
}

func dumpBox(w io.Writer, b *Box, depth int) {
	name := "anon"
	if b.node != nil {
		name = b.node.Data
		if id := attrVal(b.node, "id"); id != "" {
			name += "#" + id
		}
		if c := attrVal(b.node, "class"); c != "" {
			name += "." + strings.Join(strings.Fields(c), ".")
		}
	}
	if b.pseudo != "" {
		name += "::" + b.pseudo
	}
	text := ""
	if b.kind == kText {
		text = strings.TrimSpace(b.text)
		if len(text) > 40 {
			text = text[:40]
		}
		text = fmt.Sprintf(" %q", text)
	}
	pos := b.st.Position
	if b.st.Float != "none" {
		pos += " float " + b.st.Float
	}
	fmt.Fprintf(w, "%s%s [%s %s] %.0f,%.0f %.0fx%.0f%s\n", strings.Repeat("  ", depth), name, b.st.Display, pos, b.x, b.y, b.w, b.h, text)
	if len(b.colFrags) > 0 {
		fmt.Fprintf(w, "%s  frags %v\n", strings.Repeat("  ", depth), b.colFrags)
	}
	for _, k := range b.kids {
		dumpBox(w, k, depth+1)
	}
}
