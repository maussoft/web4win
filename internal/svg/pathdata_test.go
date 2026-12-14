package svg

import "testing"

func TestCleanPath(t *testing.T) {
	for _, c := range [][2]string{
		{"m 0 0 l 3 -4 z # ignored suffix v 123", "m0 0 l3 -4 z"},
		{"m 0 0 l -9 11 -123 z", "m0 0 l-9 11"},
		{"# invalid", ""},
		{"M1,2 3,4", "M1 2 L3 4"},
		{"a1 1 0 010 2", ""},
		{"M0 0a1 1 0 010 2 1 1 0 1 0 0-2", "M0 0 a1 1 0 0 1 0 2 a1 1 0 1 0 0 -2"},
		{"M0 0 B 90 h 10", "M0 0 l0 10"},
		{"M0 0 b 45 b 45 l 10 0", "M0 0 l0 10"},
	} {
		if got := CleanPath(c[0]); got != c[1] {
			t.Errorf("CleanPath(%q) = %q, want %q", c[0], got, c[1])
		}
	}
}
