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
		{"IJssel", "I"},
		{"\u104e\u0300T\u0300\u104e\u0300est", "\u104e\u0300T\u0300\u104e\u0300"},
	} {
		_, letter, _, ok := splitFirstLetter(c.text, "")
		if !ok || letter != c.letter {
			t.Errorf("%q: first letter %q, want %q", c.text, letter, c.letter)
		}
	}
	for _, c := range []struct{ text, letter string }{{"IJssel", "IJ"}, {"ijssel", "ij"}, {"Ijotalen", "I"}, {"“IJssel”", "“IJ"}} {
		if _, letter, _, _ := splitFirstLetter(c.text, "nl-nl"); letter != c.letter {
			t.Errorf("Dutch %q: first letter %q, want %q", c.text, letter, c.letter)
		}
	}
}
