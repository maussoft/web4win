package app

import (
	"strings"

	"github.com/maussoft/web4win/internal/browser"
)

const (
	maxMatches = 8  // rows while typing
	maxRecent  = 12 // rows of the most recent pages
)

// Suggest is the list under the address bar, of the pages of the history
// that match what is typed. The keys stay with the address bar, which
// moves the selection.
type Suggest struct {
	Items []browser.Visit
	Sel   int // the selected row, -1 for the typed text

	b     *Browser
	list  SuggestList
	typed string // the text the user typed, shown again when no row is selected
	text  string // the text of the address bar after the last change
}

// Visible tells whether the list is open.
func (s *Suggest) Visible() bool { return s.list.Visible() }

// show shows items under the address bar, or hides the list when there
// are none.
func (s *Suggest) show(items []browser.Visit) {
	if len(items) == 0 {
		s.Hide()
		return
	}
	s.Items, s.Sel = items, -1
	s.list.Show()
}

// Hide closes the list.
func (s *Suggest) Hide() {
	s.list.Hide()
	s.Items, s.Sel = nil, -1
}

// Edited is called after a key or a paste in the address bar: what the user
// typed is matched against the history.
func (s *Suggest) Edited() {
	t := s.b.addr.Text()
	if t == s.text {
		return
	}
	s.text, s.typed = t, t
	s.show(s.b.history.Match(t, maxMatches))
}

// Open shows the list without typing: the most recent pages, or with
// typed the matches of what was typed when there are any.
func (s *Suggest) Open(typed bool) {
	b := s.b
	t := b.addr.Text()
	s.text, s.typed = t, t
	var items []browser.Visit
	if typed && t != "" && t != b.cur.address {
		items = b.history.Match(t, maxMatches)
	}
	if len(items) == 0 {
		items = b.history.Recent(maxRecent)
	}
	s.show(items)
}

// Toggle closes the list, or opens it with the most recent pages.
func (s *Suggest) Toggle() {
	if s.Visible() {
		s.Cancel()
	} else {
		s.Open(false)
	}
}

// Move moves the selection by d rows and puts its URL in the address bar;
// above the first row is the typed text.
func (s *Suggest) Move(d int) {
	n := len(s.Items)
	sel := s.Sel + d
	switch {
	case sel < -1:
		sel = n - 1
	case sel >= n:
		sel = -1
	}
	s.Select(sel)
}

// Select selects row i, -1 for the typed text, and shows it in the
// address bar.
func (s *Suggest) Select(i int) {
	s.Sel = i
	t := s.typed
	if i >= 0 {
		t = s.Items[i].URL
	}
	s.setText(t)
	s.list.Redraw()
}

func (s *Suggest) setText(t string) {
	s.text = t
	s.b.addr.SetText(t)
	s.b.addr.CaretToEnd()
}

// Cancel closes the list and shows what was typed again.
func (s *Suggest) Cancel() {
	if s.Sel >= 0 {
		s.setText(s.typed)
	}
	s.Hide()
}

// Remove takes the selected row out of the history.
func (s *Suggest) Remove() {
	if s.Sel < 0 || s.Sel >= len(s.Items) {
		return
	}
	s.b.history.Remove(s.Items[s.Sel].URL)
	s.b.saveHistory()
	sel := s.Sel
	items := append(s.Items[:sel:sel], s.Items[sel+1:]...)
	s.show(items)
	s.Select(min(sel, len(items)-1))
}

// Pick opens row i.
func (s *Suggest) Pick(i int) {
	if i < 0 || i >= len(s.Items) {
		return
	}
	u := s.Items[i].URL
	s.Hide()
	s.b.OpenTyped(u)
}

// PickInTab opens row i in a new tab.
func (s *Suggest) PickInTab(i int) {
	if i < 0 || i >= len(s.Items) {
		return
	}
	u := s.Items[i].URL
	s.Cancel()
	s.b.NewTab(u, len(s.b.tabs), true)
}

// DisplayURL is a URL as the list shows it: without "https://" and
// without the slash of an empty path.
func DisplayURL(u string) string {
	u = strings.TrimPrefix(u, "https://")
	if n := len(u); n > 0 && u[n-1] == '/' {
		rest := u[:n-1]
		if !strings.Contains(rest, "/") {
			u = rest
		}
	}
	return u
}
