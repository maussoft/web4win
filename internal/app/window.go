// Package app is the browser without its window: the tabs and their
// history, loading pages, the commands and menus, the list under the
// address bar and the scrolling of the page. The window of a platform
// implements the interfaces in this file; on Windows that is package ui.
//
// Everything here runs on the UI thread of the window, except Window.Post,
// which brings work back to it.
package app

import (
	"github.com/maussoft/web4win/internal/engine"
)

// Name is the name of the program.
const Name = "web4win"

// Window is the window of the platform around the page.
type Window interface {
	// Post runs f on the UI thread. It can be called from any goroutine.
	Post(f func())
	// RenderSoon calls Browser.RenderLoaded after a moment, once for all
	// the calls in between.
	RenderSoon()
	// Fonts returns the fonts to lay out pages with, or nil while the
	// window is not there yet.
	Fonts() engine.FontSource
	// Scale is the number of device pixels per CSS pixel without zoom.
	Scale() float64

	SetTitle(s string)
	SetStatus(s string)
	SetDownloadStatus(s string)
	// SetButtons enables the back and forward buttons; the reload button
	// stops while loading.
	SetButtons(back, forward, loading bool)
	// TabsChanged redraws the tab strip.
	TabsChanged()

	// ShowMenu shows the menu of the menu button, MainMenu.
	ShowMenu()
	// ChooseOption shows the options of a select under it, and returns
	// the index of the one picked, or -1.
	ChooseOption(c *engine.Control, opts []MenuItem) int
	ShowError(text string)
	// Confirm asks a question to answer with yes or no.
	Confirm(title, text string) bool
	// PageDialog shows a dialog of a page, for alert, confirm and
	// prompt: text with an OK button, with cancel a Cancel button too,
	// with input a text field of value too. It returns when it is
	// answered: the text of the field and whether OK was chosen. The
	// window goes on painting and running what is posted meanwhile.
	PageDialog(title, text string, cancel, input bool, value string) (string, bool)
	About()
	CheckForUpdates()

	CopyText(s string)
	// OpenExternal opens a file, folder or URL in the program for it.
	OpenExternal(target string) bool
	// OpenWindow opens a URL in a new window.
	OpenWindow(url string)
	// Close asks the window to close.
	Close()
}

// PageView is the part of the window that shows the page.
type PageView interface {
	// Size is the size of the area for the page in device pixels.
	Size() (w, h float64)
	Page() *engine.Page
	// SetPage shows a page, or nothing for nil. keepScroll keeps the
	// scroll position; otherwise it goes to the top.
	SetPage(p *engine.Page, keepScroll bool)
	ScrollTo(y float64)
	Scroll() (x, y float64)
	// SetScroll sets the scroll position for the page shown next.
	SetScroll(x, y float64)
	// FlushEdits stores the text of the text fields in the document.
	FlushEdits()
	// ClearEdits removes the text fields, to make them again from the
	// document.
	ClearEdits()
	Focus()
	// FocusFirstField focuses the text field with autofocus, if any.
	FocusFirstField() bool
	SelectedText() string
	SelectAll()
}

// AddressBar is the text field for the address.
type AddressBar interface {
	Text() string
	SetText(s string)
	SelectAll()
	// CaretToEnd puts the caret after the text, without a selection.
	CaretToEnd()
	Focus()
	Focused() bool
}

// SuggestList draws the list under the address bar.
type SuggestList interface {
	// Show shows the rows of Suggest.Items, replacing those shown.
	Show()
	Hide()
	Visible() bool
	// Redraw draws the list again after the selection changed.
	Redraw()
}
