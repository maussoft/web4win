package engine

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Submission is a form ready to send.
type Submission struct {
	Method      string // GET or POST
	URL         string
	Body        []byte
	ContentType string
}

// Submit builds the submission of a form. submitter is the button that
// was used, or nil (Enter in a text field).
func (d *Document) Submit(form, submitter *html.Node) *Submission {
	if form == nil {
		return nil
	}
	action := attrVal(form, "action")
	method := strings.ToUpper(attrVal(form, "method"))
	if submitter != nil {
		if v, ok := getAttr(submitter, "formaction"); ok {
			action = v
		}
		if v, ok := getAttr(submitter, "formmethod"); ok {
			method = strings.ToUpper(v)
		}
	}
	if method != "POST" {
		method = "GET"
	}
	target := d.Resolve(action)
	if strings.TrimSpace(action) == "" {
		target = d.URL
	}
	var vals url.Values = url.Values{}
	var order []string
	add := func(k, v string) {
		if _, ok := vals[k]; !ok {
			order = append(order, k)
		}
		vals[k] = append(vals[k], v)
	}
	walkElements(d.Root, func(n *html.Node) {
		if FormOf(n) != form {
			return
		}
		name := attrVal(n, "name")
		if _, disabled := getAttr(n, "disabled"); disabled {
			return
		}
		switch n.DataAtom {
		case atom.Input:
			t := strings.ToLower(attrVal(n, "type"))
			switch t {
			case "submit", "button", "reset", "image":
				if n == submitter && name != "" && t == "submit" {
					add(name, attrVal(n, "value"))
				}
				if n == submitter && t == "image" {
					prefix := ""
					if name != "" {
						prefix = name + "."
					}
					add(prefix+"x", "0")
					add(prefix+"y", "0")
				}
			case "checkbox", "radio":
				if name != "" && d.IsChecked(n) {
					v, ok := getAttr(n, "value")
					if !ok {
						v = "on"
					}
					add(name, v)
				}
			case "file":
			default:
				if name != "" {
					add(name, d.inputValue(n))
				}
			}
		case atom.Textarea:
			if name != "" {
				add(name, strings.ReplaceAll(strings.ReplaceAll(d.inputValue(n), "\r\n", "\n"), "\n", "\r\n"))
			}
		case atom.Select:
			if name == "" {
				return
			}
			opts := SelectOptions(n)
			_, multi := getAttr(n, "multiple")
			any := false
			for _, o := range opts {
				if o.Selected && !o.Disabled {
					add(name, o.Value)
					any = true
				}
			}
			if !any && !multi && len(opts) > 0 {
				add(name, opts[0].Value)
			}
		case atom.Button:
			if n == submitter && name != "" {
				add(name, attrVal(n, "value"))
			}
		}
	})
	var parts []string
	for _, k := range order {
		for _, v := range vals[k] {
			parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
		}
	}
	enc := strings.Join(parts, "&")
	s := &Submission{Method: method}
	if method == "GET" {
		u, err := url.Parse(target)
		if err != nil {
			return nil
		}
		u.RawQuery = enc
		u.Fragment = ""
		s.URL = u.String()
	} else {
		s.URL = target
		s.Body = []byte(enc)
		s.ContentType = "application/x-www-form-urlencoded"
	}
	return s
}

// IsSubmitButton tells whether a node submits its form when clicked.
func IsSubmitButton(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Button:
		t := strings.ToLower(attrVal(n, "type"))
		return t == "" || t == "submit"
	case atom.Input:
		t := strings.ToLower(attrVal(n, "type"))
		return t == "submit" || t == "image"
	}
	return false
}

// Attr returns an attribute of a node.
func Attr(n *html.Node, key string) string { return attrVal(n, key) }

// SetValue sets the value of a text control.
func (d *Document) SetValue(n *html.Node, v string) { d.Values[n] = v }

// ResetForm sets the controls of a form back to their initial values.
func (d *Document) ResetForm(form *html.Node) {
	walkElements(d.Root, func(n *html.Node) {
		if FormOf(n) == form {
			delete(d.Values, n)
			delete(d.Checked, n)
		}
	})
}

// ButtonAt finds the button element that contains a node, if any.
func ButtonAt(n *html.Node) *html.Node {
	for ; n != nil; n = n.Parent {
		if n.DataAtom == atom.Button || n.DataAtom == atom.Input {
			return n
		}
	}
	return nil
}

// textAreaLines lays out the text of the textarea b in an anonymous block
// in its content box, with its line breaking and alignment.
func (l *layouter) textAreaLines(b *Box) *Box {
	st := b.st.inherit()
	st.Display = "block"
	in := &Box{kind: kBlock, st: st, parent: b, cssHeight: -1, colSpan: 1, rowSpan: 1, inlineFC: true,
		x: b.x, y: b.y, w: b.w}
	// A textarea always preserves white space; whether lines wrap is
	// up to text-wrap-mode.
	if st.WSCollapse != "break-spaces" {
		st.WSCollapse = "preserve"
	}
	text := textStyle(st)
	in.kids = []*Box{{kind: kText, st: text, parent: in, text: b.ctlText, cssHeight: -1, colSpan: 1, rowSpan: 1}}
	in.h = l.layoutInline(in, nil) - b.y
	// The textarea scrolls its lines: text-overflow ends those that
	// overflow it.
	st.TextOverflow, st.Overflow = b.st.TextOverflow, "auto"
	l.textOverflow(in)
	shift(in, 0, controlShift(b.st, b.h-in.h, false))
	return in
}
