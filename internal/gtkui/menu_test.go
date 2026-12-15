//go:build linux

package gtkui

import "testing"

func TestMenuText(t *testing.T) {
	for in, want := range map[string]string{"&New tab": "_New tab", "Red && blue": "Red & blue", "a_b": "a__b", "Actual si&ze": "Actual si_ze"} {
		if got := mnemonic(in); got != want {
			t.Errorf("label %q is %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"Ctrl+Shift+T": "<Control><Shift>t", "F5": "F5", "Alt+Left": "<Alt>Left", "Ctrl+Plus": "<Control>plus", "Ctrl+0": "<Control>0"} {
		if got := accelerator(in); got != want {
			t.Errorf("keys %q are %q, want %q", in, got, want)
		}
	}
}
