//go:build windows

package ui

import (
	"reflect"
	"testing"

	"github.com/maussoft/web4win/internal/engine"
)

// TestPickWeb checks that the families without @font-face rules are kept
// for when GDI does not take the web font, instead of none, which would
// draw the text in the default serif font.
func TestPickWeb(t *testing.T) {
	w := &engine.WebFont{}
	d := engine.FontDesc{
		Family: []string{"open sans", "system-ui", "sans-serif"},
		Web:    [][]*engine.WebFont{{w}, nil, nil},
	}
	got, rest := pickWeb(d)
	if got != w {
		t.Errorf("the web font is %v", got)
	}
	if want := []string{"system-ui", "sans-serif"}; !reflect.DeepEqual(rest, want) {
		t.Errorf("the other families are %q, want %q", rest, want)
	}
	// Not loaded yet.
	d.Web[0] = []*engine.WebFont{}
	if got, rest := pickWeb(d); got != nil || len(rest) != 2 {
		t.Errorf("before loading: %v, %q", got, rest)
	}
	// An installed font first.
	d.Family = []string{"arial", "open sans", "sans-serif"}
	d.Web = [][]*engine.WebFont{nil, {w}, nil}
	if got, rest := pickWeb(d); got != nil || !reflect.DeepEqual(rest, []string{"arial", "sans-serif"}) {
		t.Errorf("after an installed font: %v, %q", got, rest)
	}
}
