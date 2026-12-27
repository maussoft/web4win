package css

import (
	"slices"
	"strings"

	tcss "github.com/tdewolff/parse/v2/css"
)

// Block is a CSS declaration block as the CSS Object Model has it: the
// declarations of longhands and custom properties in order, those of
// shorthands expanded.
type Block struct {
	decls []blockDecl
	// descriptors marks the block of an at-rule such as @font-face,
	// whose descriptors are kept whatever their values; page that of
	// @page, which takes properties and the page descriptors.
	descriptors, page bool
}

type blockDecl struct {
	prop, value string
	important   bool
	// A longhand set by a shorthand whose value has var() in it has the
	// value "": from is that shorthand and sub its value.
	from, sub string
}

// NewBlock returns the block of the declarations in text, as a style
// attribute holds them.
func NewBlock(text string) *Block {
	b := &Block{}
	b.SetText(text)
	return b
}

// SetText replaces the declarations of the block with those in text.
func (b *Block) SetText(text string) {
	b.decls = nil
	p := &sheetParser{toks: tokenize(text)}
	for _, d := range p.omDecls(0, len(p.toks)) {
		b.addParsed(d)
	}
}

// addParsed adds a declaration as parsed: a later one of a property
// replaces an earlier one, which moves to the end.
func (b *Block) addParsed(d Decl) {
	if !d.Important {
		// A declaration does not override an important one before it.
		prop := d.Prop
		if !strings.HasPrefix(prop, "--") {
			prop = Unprefix(strings.ToLower(prop))
		}
		longs := Longhands(prop)
		if longs == nil {
			longs = []string{prop}
		}
		for _, l := range longs {
			if x := b.find(l); x != nil && x.important {
				nb := &Block{descriptors: b.descriptors, page: b.page}
				if !nb.add(d.Prop, d.Value, false, false) {
					return
				}
				for _, nd := range nb.decls {
					if x := b.find(nd.prop); x == nil || !x.important {
						b.set1(nd)
					}
				}
				return
			}
		}
	}
	b.add(d.Prop, d.Value, d.Important, false)
}

// set1 sets a declaration, which goes at the end.
func (b *Block) set1(d blockDecl) {
	b.decls = slices.DeleteFunc(b.decls, func(x blockDecl) bool { return x.prop == d.prop })
	b.decls = append(b.decls, d)
}

// add sets prop to v in the block, which reports whether v is valid. In
// place updates a declaration that is there where it is; else it goes at
// the end.
func (b *Block) add(prop, v string, important, inPlace bool) bool {
	if !strings.HasPrefix(prop, "--") {
		prop = Unprefix(strings.ToLower(prop))
	}
	var longs []Decl
	if b.descriptors && !strings.HasPrefix(prop, "--") || b.page && pageDescriptors[prop] {
		v = strings.TrimSpace(v)
		if v == "" {
			return false
		}
		longs = []Decl{{Prop: prop, Value: NormalizeValue(prop, v)}}
	} else {
		var ok bool
		if longs, ok = ExpandDecl(prop, v); !ok {
			return false
		}
	}
	sub := ""
	if len(longs) > 0 && longs[0].Value == "" {
		sub = strings.TrimSpace(v)
	}
	for _, l := range longs {
		d := blockDecl{prop: l.Prop, value: l.Value, important: important}
		if sub != "" {
			d.from, d.sub = prop, sub
		}
		i := slices.IndexFunc(b.decls, func(x blockDecl) bool { return x.prop == l.Prop })
		switch {
		case i >= 0 && inPlace:
			b.decls[i] = d
			continue
		case i >= 0:
			b.decls = slices.Delete(b.decls, i, i+1)
		}
		b.decls = append(b.decls, d)
	}
	return true
}

// Set sets the property prop to v with the priority important, as
// setProperty does: an empty value removes it. It reports whether the
// block changed.
func (b *Block) Set(prop, v string, important bool) bool {
	if strings.TrimSpace(v) == "" {
		_, changed := b.Remove(prop)
		return changed
	}
	before := slices.Clone(b.decls)
	if !b.add(prop, v, important, true) {
		return false
	}
	return !slices.Equal(before, b.decls)
}

// Remove removes the property prop, the longhands of a shorthand, and
// returns its value before.
func (b *Block) Remove(prop string) (string, bool) {
	if !strings.HasPrefix(prop, "--") {
		prop = Unprefix(strings.ToLower(prop))
	}
	old := b.Get(prop)
	names := []string{prop}
	if l := Longhands(prop); l != nil {
		names = l
	}
	n := len(b.decls)
	b.decls = slices.DeleteFunc(b.decls, func(d blockDecl) bool { return slices.Contains(names, d.prop) })
	return old, len(b.decls) != n
}

func (b *Block) find(prop string) *blockDecl {
	for i := range b.decls {
		if b.decls[i].prop == prop {
			return &b.decls[i]
		}
	}
	return nil
}

// Get returns the value of prop, that of a shorthand when the block has
// all its longhands with the same priority and it can represent them,
// else "".
func (b *Block) Get(prop string) string {
	if !strings.HasPrefix(prop, "--") {
		prop = Unprefix(strings.ToLower(prop))
	}
	longs := Longhands(prop)
	if longs == nil {
		if d := b.find(prop); d != nil {
			return d.value
		}
		return ""
	}
	v, _, ok := b.shorthand(prop, nil)
	if !ok {
		return ""
	}
	return v
}

// shorthand returns the value and priority of the shorthand prop for
// the declarations of the block, but those in done.
func (b *Block) shorthand(prop string, done map[string]bool) (string, bool, bool) {
	longs := Longhands(prop)
	vals := make([]string, len(longs))
	important := false
	from, sub := "", ""
	for i, l := range longs {
		d := b.find(l)
		if d == nil || done[l] {
			return "", false, false
		}
		if i == 0 {
			important, from, sub = d.important, d.from, d.sub
		} else if d.important != important {
			return "", false, false
		}
		if d.from != from || d.sub != sub {
			return "", false, false
		}
		vals[i] = d.value
	}
	if from != "" {
		// Pending substitution: only the shorthand that set them.
		if from != prop {
			return "", false, false
		}
		return sub, important, true
	}
	v, ok := ShorthandValue(prop, vals)
	return v, important, ok
}

// Priority returns "important" when prop is, all longhands of a shorthand.
func (b *Block) Priority(prop string) string {
	if !strings.HasPrefix(prop, "--") {
		prop = Unprefix(strings.ToLower(prop))
	}
	longs := Longhands(prop)
	if longs == nil {
		longs = []string{prop}
	}
	for _, l := range longs {
		if d := b.find(l); d == nil || !d.important {
			return ""
		}
	}
	return "important"
}

// Len returns the number of declarations.
func (b *Block) Len() int { return len(b.decls) }

// Item returns the property of the declaration at i, "" when there is none.
func (b *Block) Item(i int) string {
	if i < 0 || i >= len(b.decls) {
		return ""
	}
	return b.decls[i].prop
}

// Names returns the properties of the declarations in order.
func (b *Block) Names() []string {
	out := make([]string, len(b.decls))
	for i, d := range b.decls {
		out[i] = d.prop
	}
	return out
}

// Text serializes the block as the CSS Object Model does: the longhands
// that a shorthand can represent as that shorthand, at the place of the
// first of them.
func (b *Block) Text() string {
	var out []string
	done := map[string]bool{}
	for _, d := range b.decls {
		if done[d.prop] {
			continue
		}
		served := false
		for _, sh := range ShorthandsOf(d.prop) {
			v, important, ok := b.shorthand(sh, done)
			if !ok || important != d.important {
				continue
			}
			for _, l := range Longhands(sh) {
				done[l] = true
			}
			out = append(out, serializeDecl(sh, v, important))
			served = true
			break
		}
		if served {
			continue
		}
		done[d.prop] = true
		v := d.value
		if d.from != "" {
			v = ""
		}
		out = append(out, serializeDecl(d.prop, v, d.important))
	}
	return strings.Join(out, " ")
}

func serializeDecl(prop, v string, important bool) string {
	s := prop + ": " + v
	if important {
		s += " !important"
	}
	return s + ";"
}

// omDecls parses the declarations in toks[a:b] of a block that holds
// only declarations, without checking their values.
func (p *sheetParser) omDecls(a, b int) []Decl {
	var out []Decl
	for i := a; i < b; {
		switch p.toks[i].TokenType {
		case tcss.WhitespaceToken, tcss.SemicolonToken:
			i++
			continue
		case tcss.AtKeywordToken:
			// An at-rule: up to its block or ";".
			j := i + 1
			for j < b && p.toks[j].TokenType != tcss.SemicolonToken && p.toks[j].TokenType != tcss.LeftBraceToken {
				j = p.skip(j, b)
			}
			if j < b {
				j = p.skip(j, b)
			}
			i = j
			continue
		}
		j := i
		for j < b && p.toks[j].TokenType != tcss.SemicolonToken {
			j = p.skip(j, b)
		}
		if d, ok := p.omDecl(i, j); ok {
			out = append(out, d)
		}
		i = j
	}
	return out
}

// omDecl parses the declaration in toks[a:b]: a name, a colon and a
// value, with !important at its end.
func (p *sheetParser) omDecl(a, b int) (Decl, bool) {
	toks := p.toks[a:b]
	if len(toks) < 2 || toks[0].TokenType != tcss.IdentToken && toks[0].TokenType != tcss.CustomPropertyNameToken {
		return Decl{}, false
	}
	k := 1
	for k < len(toks) && toks[k].TokenType == tcss.WhitespaceToken {
		k++
	}
	if k >= len(toks) || toks[k].TokenType != tcss.ColonToken {
		return Decl{}, false
	}
	val := toks[k+1:]
	name := Unescape(string(toks[0].Data))
	custom := strings.HasPrefix(name, "--")
	if !custom && !blocksValid(val) {
		return Decl{}, false
	}
	d, ok := decl(toks[0].Data, val)
	if !ok && !(custom && d.Prop != "--") {
		return Decl{}, false
	}
	if custom {
		// The value as written, but for comments and the white space at
		// its ends; !important is not part of it.
		v := strings.TrimSpace(tokensText(val))
		if loc := importantRe.FindStringIndex(v); loc != nil {
			v = strings.TrimSpace(v[:loc[0]])
		}
		d.Value = v
		if !validVars(val) {
			return Decl{}, false
		}
	}
	return d, true
}

// Clone returns a copy of the block.
func (b *Block) Clone() *Block {
	return &Block{decls: slices.Clone(b.decls), descriptors: b.descriptors, page: b.page}
}

// NewBlockOf returns the block of the declarations in text of a kind: 0
// for properties, 1 for the descriptors of at-rules such as @font-face
// and 2 for those of @page.
func NewBlockOf(text string, kind int) *Block {
	b := &Block{descriptors: kind == 1, page: kind == 2}
	b.SetText(text)
	return b
}

// Kind returns the kind of the block, see NewBlockOf.
func (b *Block) Kind() int {
	switch {
	case b.descriptors:
		return 1
	case b.page:
		return 2
	}
	return 0
}
