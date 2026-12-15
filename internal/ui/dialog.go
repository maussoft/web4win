//go:build windows

package ui

import (
	"strings"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
)

// The dialogs of pages: alert, confirm and prompt. The script that shows
// one waits for the answer, in the modal loop of the dialog, which
// dispatches the messages of the window too: it goes on painting, and
// runs what is posted.

// PageDialog implements app.Window.
func (a *App) PageDialog(title, text string, cancel, input bool, value string) (string, bool) {
	if !input {
		flags := uint32(0x40) // MB_OK|MB_ICONINFORMATION
		if cancel {
			flags = 0x01 | 0x20 // MB_OKCANCEL|MB_ICONQUESTION
		}
		return "", messageBox(uintptr(a.wnd.Hwnd()), text, title, flags) == 1 // IDOK
	}
	// The lines of the text, those too long for a line counted as more.
	lines := 0
	for _, l := range strings.Split(text, "\n") {
		lines += 1 + len([]rune(l))/64
	}
	lines = min(max(lines, 1), 20)
	textH := 18 * lines
	wnd := plainModal(a.wnd, ui.OptsModal().Title(title).Size(ui.Dpi(440, textH+100)))
	ui.NewStatic(wnd, ui.OptsStatic().Text(text).Position(ui.Dpi(14, 14)).Size(ui.Dpi(412, textH)).
		CtrlStyle(co.SS_LEFT|co.SS_NOPREFIX|co.SS_EDITCONTROL))
	edit := ui.NewEdit(wnd, ui.OptsEdit().Text(value).Position(ui.Dpi(14, textH+22)).Width(ui.DpiX(412)))
	ok := ui.NewButton(wnd, ui.OptsButton().Text("OK").Position(ui.Dpi(244, textH+60)).Width(ui.DpiX(88)).
		CtrlId(uint16(co.ID_OK)).CtrlStyle(co.BS_DEFPUSHBUTTON))
	no := ui.NewButton(wnd, ui.OptsButton().Text("Cancel").Position(ui.Dpi(338, textH+60)).Width(ui.DpiX(88)).
		CtrlId(uint16(co.ID_CANCEL)))
	answer, chosen := value, false
	wnd.On().WmCreate(func(_ ui.WmCreate) int {
		edit.SetSelection(0, -1)
		edit.Hwnd().SetFocus()
		return 0
	})
	closeWnd := func() { wnd.Hwnd().SendMessage(co.WM_CLOSE, 0, 0) }
	ok.On().BnClicked(func() { // also Enter
		answer, chosen = edit.Text(), true
		closeWnd()
	})
	no.On().BnClicked(closeWnd) // also Esc
	wnd.ShowModal()
	if !chosen {
		return "", false
	}
	return answer, true
}
