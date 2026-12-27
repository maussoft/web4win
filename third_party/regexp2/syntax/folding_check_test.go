package syntax

import (
	"testing"
	"unicode"
)

func TestFoldingRunesComplete(t *testing.T) {
	f := foldingRunes()
	set := map[rune]bool{}
	for _, r := range f {
		set[r] = true
	}
	for ch := rune(0); ch <= unicode.MaxRune; ch++ {
		if (unicode.SimpleFold(ch) != ch) != set[ch] {
			t.Fatalf("rune %U: folds %v, in table %v", ch, unicode.SimpleFold(ch) != ch, set[ch])
		}
	}
	t.Logf("%d folding runes", len(f))
}
