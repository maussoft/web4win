package engine

import (
	"math"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/textenc"
	"github.com/maussoft/web4win/internal/weburl"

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
	if o := d.ownerOf(form); o != d {
		return o.Submit(form, submitter)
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
	var pairs [][2]string
	add := func(k, v string) { pairs = append(pairs, [2]string{k, v}) }
	entries, scripted := d.entries[form]
	delete(d.entries, form)
	walkElements(d.Root, func(n *html.Node) {
		if scripted {
			return // the scripts made the entry list
		}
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
				if name != "" && d.isChecked(n) {
					v, ok := getAttr(n, "value")
					if !ok {
						v = "on"
					}
					add(name, v)
				}
			case "file":
			default:
				if name != "" && t == "range" {
					add(name, formatRange(d.rangeValue(n)))
				} else if name != "" {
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
			opts := d.Options(n)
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
	if !scripted {
		for _, p := range pairs {
			entries = append(entries, FormEntry{Name: p[0], Value: p[1]})
		}
	}
	encoding := d.formEncoding(form)
	enctype := asciiLower(attrVal(form, "enctype"))
	if submitter != nil {
		if v, ok := getAttr(submitter, "formenctype"); ok {
			enctype = asciiLower(v)
		}
	}
	s := &Submission{Method: method}
	if method == "GET" {
		u, err := weburl.Parse(target, nil)
		if err != nil {
			return nil
		}
		u.Query, u.HasQuery = weburl.SerializeForm(formPairs(entries), textenc.NewEncoder(encoding)), true
		s.URL = u.String()
		return s
	}
	s.URL = target
	switch enctype {
	case "multipart/form-data":
		s.Body, s.ContentType = multipartBody(entries, encoding)
	case "text/plain":
		var b []byte
		for _, p := range formPairs(entries) {
			b = append(b, encodeText(p[0]+"="+p[1]+"\r\n", encoding)...)
		}
		s.Body, s.ContentType = b, "text/plain"
	default:
		s.Body = []byte(weburl.SerializeForm(formPairs(entries), textenc.NewEncoder(encoding)))
		s.ContentType = "application/x-www-form-urlencoded"
	}
	return s
}

// FormEntry is an entry of the entry list of a form: a name and a value,
// or a file, whose value is its name.
type FormEntry struct {
	Name, Value string
	File        bool
	Type        string // of the file
	Data        []byte // of the file
}

// crlf makes the newlines of the names and values of a form CR LF.
var crlf = strings.NewReplacer("\r\n", "\r\n", "\r", "\r\n", "\n", "\r\n")

// formPairs are the names and values of entries as they are sent as
// text, with files by their names.
func formPairs(entries []FormEntry) [][2]string {
	out := make([][2]string, len(entries))
	for i, e := range entries {
		out[i] = [2]string{crlf.Replace(e.Name), crlf.Replace(e.Value)}
	}
	return out
}

// encodeText encodes s in the encoding of a form, with the characters
// that it cannot encode as numeric character references.
func encodeText(s, encoding string) []byte {
	enc := textenc.NewEncoder(encoding)
	if enc == nil {
		return []byte(s)
	}
	var b []byte
	enc(s, func(p []byte) { b = append(b, p...) }, func(r rune) { b = append(b, "&#"+strconv.Itoa(int(r))+";"...) })
	return b
}

// multipartBody encodes entries as multipart/form-data.
func multipartBody(entries []FormEntry, encoding string) ([]byte, string) {
	boundary := "----web4winFormBoundary" + strconv.FormatInt(int64(len(entries))*7919+int64(rand.Uint32()), 36)
	esc := strings.NewReplacer("\r", "%0D", "\n", "%0A", `"`, "%22")
	var b []byte
	for _, e := range entries {
		b = append(b, "--"+boundary+"\r\n"...)
		b = append(b, "Content-Disposition: form-data; name=\""...)
		b = append(b, encodeText(esc.Replace(crlf.Replace(e.Name)), encoding)...)
		b = append(b, '"')
		if e.File {
			b = append(b, "; filename=\""...)
			b = append(b, encodeText(esc.Replace(e.Value), encoding)...)
			t := e.Type
			if t == "" {
				t = "application/octet-stream"
			}
			b = append(b, "\"\r\nContent-Type: "+t+"\r\n\r\n"...)
			b = append(b, e.Data...)
		} else {
			b = append(b, "\r\n\r\n"...)
			b = append(b, encodeText(crlf.Replace(e.Value), encoding)...)
		}
		b = append(b, "\r\n"...)
	}
	b = append(b, "--"+boundary+"--\r\n"...)
	return b, "multipart/form-data; boundary=" + boundary
}

// SetEntries gives the entry list of the next submission of a form, as
// the scripts of the page made it; nil to make it from the controls.
func (d *Document) SetEntries(form *html.Node, entries []FormEntry) {
	if o := d.ownerOf(form); o != d {
		o.SetEntries(form, entries)
		return
	}
	if entries == nil {
		delete(d.entries, form)
		return
	}
	if d.entries == nil {
		d.entries = map[*html.Node][]FormEntry{}
	}
	d.entries[form] = entries
}

// FormEncoding is the encoding a form is sent in.
func (d *Document) FormEncoding(form *html.Node) string { return d.ownerOf(form).formEncoding(form) }

// formEncoding is the encoding a form is sent in: the first encoding of
// its accept-charset, else that of the document.
func (d *Document) formEncoding(form *html.Node) string {
	for _, label := range strings.Fields(attrVal(form, "accept-charset")) {
		if name, ok := textenc.Lookup(label); ok {
			return name
		}
	}
	if name, ok := textenc.Lookup(d.Charset); ok {
		return name
	}
	return "UTF-8"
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
func (d *Document) SetValue(n *html.Node, v string) { d.ownerOf(n).Values[n] = v }

// ValueIsDirty tells that the value of a text control was set, by the
// user or a script, and no longer follows its default value.
func (d *Document) ValueIsDirty(n *html.Node) bool {
	_, ok := d.ownerOf(n).Values[n]
	return ok
}

// ClearValue makes the value of a text control its default value again.
func (d *Document) ClearValue(n *html.Node) { delete(d.ownerOf(n).Values, n) }

// ResetForm sets the controls of a form back to their initial values.
func (d *Document) ResetForm(form *html.Node) {
	if o := d.ownerOf(form); o != d {
		o.ResetForm(form)
		return
	}
	walkElements(d.Root, func(n *html.Node) {
		if FormOf(n) == form {
			delete(d.Values, n)
			delete(d.Checked, n)
			delete(d.CheckedDirty, n)
			delete(d.Selected, n)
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
	in := &Box{kind: kBlock, st: st, parent: b, lineT: b.lineT, cssHeight: -1, colSpan: 1, rowSpan: 1, inlineFC: true,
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

// controlFrame gives the form control b its geometry in the frame of its
// lines, to draw it there, and returns the map of that onto the page and
// what gives it back its own.
func (b *Box) controlFrame() (*affine, func()) {
	g, t := b.geo(), *b.lineT
	inv, _ := t.invert()
	physGeometry(b, inv)
	if mirrors(t) && b.ctl != CtlTextArea {
		// Its one line is mirrored, see lineMap; those of a textarea are
		// when they are painted.
		t = t.then(affine{1, 0, 0, -1, 0, 2*b.y + b.h})
	}
	return &t, func() { b.setGeo(g) }
}

// startSide returns the side of the page that the lines of b start on.
func (b *Box) startSide() int {
	s := 3
	if b.st.Direction == "rtl" {
		s = 1
	}
	if b.lineT == nil {
		return s
	}
	return physSide(linearPart(*b.lineT), s)
}

// snapControl is snapRect on the page for a rectangle in the frame that is
// painted in.
func (p *painter) snapControl(r Rect) Rect {
	if p.curT == nil {
		return snapRect(r)
	}
	inv, _ := p.curT.invert()
	return mapRect(inv, snapRect(mapRect(*p.curT, r)))
}

// thumb returns the size of the thumb of a range input, 0 for other boxes.
func (p *painter) thumb(b *Box) float64 {
	if b.ctl != CtlRange {
		return 0
	}
	return min(16*b.st.scale, b.w, b.h)
}

// sliderParts are the pseudo-elements of the parts of a range input, a
// meter or a progress (CSS Form Control Styling 1).
var sliderParts = [3]string{"slider-track", "slider-fill", "slider-thumb"}

// sliderPseudo tells that pseudo is one of sliderParts.
func sliderPseudo(pseudo string) bool {
	return pseudo == sliderParts[0] || pseudo == sliderParts[1] || pseudo == sliderParts[2]
}

// sliderColor returns the background color of part i of sliderParts of
// b, or def when it has none.
func sliderColor(b *Box, i int, def css.Color) css.Color {
	if b.slider != nil && b.slider[i] != nil && !b.slider[i].BgColor.IsZero() {
		return b.slider[i].BgColor
	}
	return def
}

// slider draws a range input in its content box r: a track, the part of it
// up to the value, and a thumb at the value.
func (p *painter) slider(b *Box, r Rect) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	sc := b.st.scale
	thumb := p.thumb(b)
	h := min(4*sc, r.H)
	at := r.X + (r.W-thumb)*b.gauge + thumb/2
	track := Rect{r.X, r.Y + (r.H-h)/2, r.W, h}
	fill := Rect{r.X, track.Y, at - r.X, h}
	if b.st.Direction == "rtl" {
		at = 2*r.X + r.W - at
		fill.X, fill.W = at, r.Right()-at
	}
	accent := b.st.accentColor(defaultAccent)
	p.emit(Op{Kind: OpFill, R: track, Color: sliderColor(b, 0, css.Color{R: 0xb2, G: 0xb2, B: 0xb2, A: 255}), Radius: h / 2})
	p.emit(Op{Kind: OpFill, R: fill, Color: sliderColor(b, 1, accent), Radius: h / 2})
	p.emit(Op{Kind: OpEllipse, R: Rect{at - thumb/2, r.Y + (r.H-thumb)/2, thumb, thumb}, Color: sliderColor(b, 2, accent)})
}

// rangeBounds returns the minimum, maximum and step of a range input, the
// step being 0 for any.
func rangeBounds(n *html.Node) (lo, hi, step float64) {
	lo, hi, step = 0, 100, 1
	if v, ok := htmlFloat(attrVal(n, "min")); ok {
		lo = v
	}
	if v, ok := htmlFloat(attrVal(n, "max")); ok {
		hi = v
	}
	if v, ok := htmlFloat(attrVal(n, "step")); ok && v > 0 {
		step = v
	} else if strings.EqualFold(strings.TrimSpace(attrVal(n, "step")), "any") {
		step = 0
	}
	return lo, max(hi, lo), step
}

// clampRange returns the value of a range input nearest to v that its
// bounds and step allow, as the HTML standard sanitizes it.
func clampRange(n *html.Node, v float64) float64 {
	lo, hi, step := rangeBounds(n)
	v = min(max(v, lo), hi)
	if step > 0 {
		k := math.Floor((v-lo)/step + 0.5)
		if lo+k*step > hi+1e-9 {
			k = math.Floor((hi-lo)/step + 1e-9)
		}
		v = lo + k*step
	}
	return v
}

// rangeValue returns the value of a range input: halfway when it has none.
func (d *Document) rangeValue(n *html.Node) float64 {
	lo, hi, _ := rangeBounds(n)
	v, ok := htmlFloat(d.inputValue(n))
	if !ok {
		v = lo + (hi-lo)/2
	}
	return clampRange(n, v)
}

// formatRange writes the value of a range input, without the noise of
// adding up steps.
func formatRange(v float64) string {
	return strconv.FormatFloat(math.Round(v*1e9)/1e9, 'f', -1, 64)
}

// rangeFill returns how far along its track the thumb of a range input is.
func (d *Document) rangeFill(n *html.Node) float64 {
	lo, hi, _ := rangeBounds(n)
	if hi <= lo {
		return 0
	}
	return (d.rangeValue(n) - lo) / (hi - lo)
}

// SetRangeAt gives the range input c the value at the point x, y of the
// page, or of the viewport when c is fixed.
func (d *Document) SetRangeAt(c *Control, x, y float64) {
	r := c.Content
	at, size := x-r.X, r.W
	if c.Start == 0 || c.Start == 2 {
		at, size = y-r.Y, r.H
	}
	if c.Start == 1 || c.Start == 2 {
		at = size - at
	}
	// The middle of the thumb goes from half its size to half its size
	// from the end, see slider.
	thumb := c.Thumb
	f := 0.0
	if size > thumb {
		f = min(max((at-thumb/2)/(size-thumb), 0), 1)
	}
	lo, hi, _ := rangeBounds(c.Node)
	d.SetValue(c.Node, formatRange(clampRange(c.Node, lo+f*(hi-lo))))
}
