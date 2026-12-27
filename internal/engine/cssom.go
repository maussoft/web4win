package engine

import (
	"github.com/maussoft/web4win/internal/css"

	"golang.org/x/net/html"
)

// The CSS Object Model changes the rules of style sheets without changing
// the text they came from: the text of a changed sheet is that of its
// rules serialized, which the document uses instead, while the text of
// a <style> stays what it was.

// sheetOverride is the text of the rules of the sheet of a <style> or
// <link> as scripts changed them, for as long as the text of the <style>
// is base.
type sheetOverride struct {
	base, text string
}

// SetSheetText makes text the rules of the style sheet of n, a <style> or
// <link>, as long as the text of a <style> does not change. It takes
// effect when the sheets are found again, see Changed.
func (d *Document) SetSheetText(n *html.Node, text string) {
	if d.overrides == nil {
		d.overrides = map[*html.Node]sheetOverride{}
	}
	d.overrides[n] = sheetOverride{base: textContent(n), text: text}
}

// SetSheetDisabled disables the style sheet of n, a <style> or <link>, or
// enables it again.
func (d *Document) SetSheetDisabled(n *html.Node, disabled bool) {
	if d.disabledSheets == nil {
		d.disabledSheets = map[*html.Node]bool{}
	}
	if disabled {
		d.disabledSheets[n] = true
	} else {
		delete(d.disabledSheets, n)
	}
}

// styleSheet parses the sheet of the <style> n, the text of its rules if
// scripts changed them.
func (d *Document) styleSheet(n *html.Node) *css.Sheet {
	text := textContent(n)
	if o, ok := d.overrides[n]; ok {
		if o.base == text {
			return css.Parse(o.text)
		}
		delete(d.overrides, n)
	}
	return css.Parse(text)
}

// ImportText returns the text of the style sheet at u that an @import
// loaded for the sheet of n, "" when there is none.
func (d *Document) ImportText(n *html.Node, u string) string {
	var walk func(ss []*sheetSlot) (string, bool)
	walk = func(ss []*sheetSlot) (string, bool) {
		for _, s := range ss {
			if s.url == u && s.loaded && s.owner == n && s.sheet != nil {
				return s.text, true
			}
			if t, ok := walk(s.imports); ok {
				return t, true
			}
		}
		return "", false
	}
	t, _ := walk(d.slots)
	return t
}

// SheetText returns the text of the style sheet that the <link> n loaded,
// ok false while it is not loaded or when it failed.
func (d *Document) SheetText(n *html.Node) (string, bool) {
	for _, s := range d.slots {
		if s.owner == n && s.url != "" {
			return s.text, s.loaded && s.sheet != nil
		}
	}
	return "", false
}

// SetAdopted makes text the rules of the adopted style sheets of the
// document, which come after its other sheets.
func (d *Document) SetAdopted(text string) { d.adopted = text }
