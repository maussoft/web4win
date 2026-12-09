package engine

import (
	"slices"
	"testing"
)

func TestHyphenatorPoints(t *testing.T) {
	for _, tc := range []struct {
		lang, word string
		want       []int
	}{
		{"en", "hyphenation", []int{2, 6}},
		{"nl", "boterham", []int{2, 5}},
		{"nl", "cafeetje", []int{2, 5}}, // café-tje, with the spelling
		{"nl", "zeetje", []int{3}},      // zee-tje, as it is spelled
		{"fr", "boterham", nil},
	} {
		var got []int
		if h := hyphenatorFor(tc.lang); h != nil {
			got = h.points(tc.word, [3]int{})
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s %q: got %v, want %v", tc.lang, tc.word, got, tc.want)
		}
	}
}
