package engine

import "testing"

// TestSplitFirstLetter checks which punctuation and spaces around the
// first letter ::first-letter takes.
func TestSplitFirstLetter(t *testing.T) {
	for _, c := range []struct{ text, letter string }{
		{"  Test", "T"},
		{"(T)est", "(T)"},
		{"T(rail", "T"},
		{"T–rail", "T"},
		{"–Test", "–T"},
		{"« T »est", "« T"},
		{"T .est", "T ."},
		{"T. est", "T."},
		{"_T_est", "_T_"},
	} {
		_, letter, _, ok := splitFirstLetter(c.text)
		if !ok || letter != c.letter {
			t.Errorf("%q: first letter %q, want %q", c.text, letter, c.letter)
		}
	}
}
