package app

import (
	"strings"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
)

// Command is what a key or a menu item does.
type Command uint16

// The commands. Their numbers are the ids of the menu items on Windows.
const (
	CmdBack Command = 0x9000 + iota
	CmdForward
	CmdReload
	CmdStop
	CmdHome
	CmdAddress
	CmdZoomIn
	CmdZoomOut
	CmdZoomReset
	CmdNewWindow
	CmdClose
	CmdViewSource
	CmdCopy
	CmdSelectAll
	CmdDownloads
	CmdOpenLink
	CmdOpenLinkNew
	CmdCopyLink
	CmdMenu
	CmdCheckUpdates
	CmdSaveLink
	CmdAbout
	CmdNewTab
	CmdCloseTab
	CmdNextTab
	CmdPrevTab
	CmdLastTab
	CmdReopenTab
	CmdOpenLinkTab
	CmdTabReload
	CmdTabDuplicate
	CmdTabClose
	CmdTabCloseOthers
	CmdTab1               // to CmdTab1+7: Ctrl+1 to Ctrl+8
	CmdEnd  = CmdTab1 + 8 // after the last command
)

// Run runs a command.
func (b *Browser) Run(c Command) {
	if c >= CmdTab1 && c < CmdEnd {
		if i := int(c - CmdTab1); i < len(b.tabs) {
			b.SwitchTo(b.tabs[i])
		}
		return
	}
	switch c {
	case CmdBack:
		b.cur.goBack()
	case CmdForward:
		b.cur.goForward()
	case CmdReload:
		b.cur.reloadPage()
	case CmdStop:
		if b.addr.Focused() && (b.Sug.Visible() || !b.cur.loading) {
			b.EscapeAddress()
			return
		}
		b.cur.stop()
	case CmdHome:
		b.cur.open("about:home", true)
	case CmdAddress:
		b.addr.Focus()
		b.addr.SelectAll()
	case CmdZoomIn:
		b.setZoom(b.cur.zoom + 10)
	case CmdZoomOut:
		b.setZoom(b.cur.zoom - 10)
	case CmdZoomReset:
		b.setZoom(100)
	case CmdNewWindow:
		b.win.OpenWindow("about:home")
	case CmdClose:
		b.win.Close()
	case CmdViewSource:
		if d := b.cur.doc; d != nil && !strings.HasPrefix(d.URL, "about:") {
			b.NewTab("view-source:"+b.cur.currentURL(), b.tabIndex(b.cur)+1, true)
		}
	case CmdCopy:
		if t := b.view.SelectedText(); t != "" {
			b.win.CopyText(t)
		}
	case CmdSelectAll:
		b.view.SelectAll()
	case CmdDownloads:
		b.win.OpenExternal(browser.DownloadsDir())
	case CmdMenu:
		b.win.ShowMenu()
	case CmdCheckUpdates:
		b.win.CheckForUpdates()
	case CmdAbout:
		b.win.About()
	case CmdNewTab:
		b.NewTab("about:home", len(b.tabs), true)
	case CmdCloseTab:
		b.CloseTab(b.cur)
	case CmdNextTab:
		b.SwitchTo(b.tabs[(b.tabIndex(b.cur)+1)%len(b.tabs)])
	case CmdPrevTab:
		b.SwitchTo(b.tabs[(b.tabIndex(b.cur)+len(b.tabs)-1)%len(b.tabs)])
	case CmdLastTab:
		b.SwitchTo(b.tabs[len(b.tabs)-1])
	case CmdReopenTab:
		b.reopenTab()
	case CmdOpenLink, CmdOpenLinkTab, CmdOpenLinkNew, CmdCopyLink, CmdSaveLink:
		if b.ctxLink != nil {
			b.runLink(c, b.ctxLink.URL)
		}
	case CmdTabReload, CmdTabDuplicate, CmdTabClose, CmdTabCloseOthers:
		b.runTab(c, b.ctxTab)
	}
}

// runLink runs a command of the menu of a link.
func (b *Browser) runLink(c Command, u string) {
	switch c {
	case CmdOpenLink:
		b.cur.followLink(u)
	case CmdOpenLinkTab:
		b.openInTab(u)
	case CmdOpenLinkNew:
		b.win.OpenWindow(u)
	case CmdCopyLink:
		b.win.CopyText(u)
	case CmdSaveLink:
		b.saveLink(u)
	}
}

// runTab runs a command of the menu of tab t.
func (b *Browser) runTab(c Command, t *Tab) {
	if c == CmdTabCloseOthers {
		for _, o := range append([]*Tab(nil), b.tabs...) {
			if o != t {
				b.CloseTab(o)
			}
		}
		return
	}
	if t == nil {
		return
	}
	switch c {
	case CmdTabReload:
		t.reloadPage()
	case CmdTabDuplicate:
		if t.index >= 0 {
			n := b.newTabReq(t.history[t.index].req, b.tabIndex(t)+1, true)
			n.zoom = t.zoom
		}
	case CmdTabClose:
		b.CloseTab(t)
	}
}

// ReloadOrStop is the reload button, which stops while a page loads.
func (b *Browser) ReloadOrStop() {
	if b.cur.loading {
		b.cur.stop()
	} else {
		b.cur.reloadPage()
	}
}

// EscapeAddress is Escape in the address bar: it closes the history list
// first, and then undoes the typing.
func (b *Browser) EscapeAddress() {
	if b.Sug.Visible() {
		b.Sug.Cancel()
		return
	}
	b.cur.showAddress()
	b.addr.SelectAll()
}

// MenuItem is an item of a menu. Without a label it is a line between
// items.
type MenuItem struct {
	Cmd      Command
	Label    string // with & before the key of the item
	Key      string // the keys that do the same
	Disabled bool
	Checked  bool
}

// TabMenu returns the menu of a tab, whose items are for that tab.
func (b *Browser) TabMenu(t *Tab) []MenuItem {
	b.ctxTab = t
	return []MenuItem{
		{Cmd: CmdNewTab, Label: "&New tab", Key: "Ctrl+T"},
		{},
		{Cmd: CmdTabReload, Label: "&Reload"},
		{Cmd: CmdTabDuplicate, Label: "&Duplicate"},
		{},
		{Cmd: CmdTabClose, Label: "&Close tab", Key: "Ctrl+W"},
		{Cmd: CmdTabCloseOthers, Label: "Close &other tabs", Disabled: len(b.tabs) < 2},
		{Cmd: CmdReopenTab, Label: "Reopen closed &tab", Key: "Ctrl+Shift+T", Disabled: len(b.closed) == 0},
	}
}

// PageMenu returns the context menu of the page, on link l or nil.
func (b *Browser) PageMenu(l *engine.Link) []MenuItem {
	b.ctxLink = l
	var m []MenuItem
	if l != nil {
		m = append(m,
			MenuItem{Cmd: CmdOpenLink, Label: "&Open link"},
			MenuItem{Cmd: CmdOpenLinkTab, Label: "Open link in new &tab"},
			MenuItem{Cmd: CmdOpenLinkNew, Label: "Open link in new &window"},
			MenuItem{Cmd: CmdSaveLink, Label: "&Save link as download"},
			MenuItem{Cmd: CmdCopyLink, Label: "Copy link &address"},
			MenuItem{})
	}
	t := b.cur
	return append(m,
		MenuItem{Cmd: CmdBack, Label: "&Back", Key: "Alt+Left", Disabled: !t.canBack()},
		MenuItem{Cmd: CmdForward, Label: "&Forward", Key: "Alt+Right", Disabled: !t.canForward()},
		MenuItem{Cmd: CmdReload, Label: "&Reload", Key: "F5"},
		MenuItem{},
		MenuItem{Cmd: CmdCopy, Label: "&Copy", Key: "Ctrl+C", Disabled: b.view.SelectedText() == ""},
		MenuItem{Cmd: CmdSelectAll, Label: "Select &all", Key: "Ctrl+A"},
		MenuItem{},
		MenuItem{Cmd: CmdZoomIn, Label: "Zoom &in", Key: "Ctrl+Plus"},
		MenuItem{Cmd: CmdZoomOut, Label: "Zoom &out", Key: "Ctrl+Minus"},
		MenuItem{Cmd: CmdZoomReset, Label: "Actual si&ze", Key: "Ctrl+0"},
		MenuItem{},
		MenuItem{Cmd: CmdViewSource, Label: "View page &source", Key: "Ctrl+U"})
}

// MainMenu returns the menu of the menu button.
func (b *Browser) MainMenu() []MenuItem {
	return []MenuItem{
		{Cmd: CmdNewTab, Label: "New &tab", Key: "Ctrl+T"},
		{Cmd: CmdNewWindow, Label: "&New window", Key: "Ctrl+N"},
		{},
		{Cmd: CmdZoomIn, Label: "Zoom &in", Key: "Ctrl+Plus"},
		{Cmd: CmdZoomOut, Label: "Zoom &out", Key: "Ctrl+Minus"},
		{Cmd: CmdZoomReset, Label: "Actual si&ze", Key: "Ctrl+0"},
		{},
		{Cmd: CmdViewSource, Label: "View page &source", Key: "Ctrl+U"},
		{Cmd: CmdDownloads, Label: "Open &Downloads folder", Key: "Ctrl+J"},
		{},
		{Cmd: CmdCheckUpdates, Label: "Check for &updates..."},
		{Cmd: CmdAbout, Label: "&About " + Name},
	}
}
