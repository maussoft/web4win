package engine

import "testing"

func TestParseInitialLetter(t *testing.T) {
	cases := []struct {
		v    string
		want [2]float64
		ok   bool
	}{
		{"normal", [2]float64{}, true},
		{"3", [2]float64{3, 3}, true},
		{"3.5", [2]float64{3.5, 3}, true},
		{"3 drop", [2]float64{3, 3}, true},
		{"raise 3", [2]float64{3, 1}, true},
		{"3 2", [2]float64{3, 2}, true},
		{"3 2.5", [2]float64{}, false},
		{"0.5", [2]float64{}, false},
		{"drop", [2]float64{}, false},
		{"3 drop raise", [2]float64{}, false},
	}
	for _, c := range cases {
		got, ok := parseInitialLetter(c.v)
		if ok != c.ok || ok && got != c.want {
			t.Errorf("%q: got %v %v, want %v %v", c.v, got, ok, c.want, c.ok)
		}
	}
}

// A drop initial of 3 lines is a float whose cap height reaches from that
// of the first line to the baseline of the third, which its top margin
// puts it on.
func TestInitialLetter(t *testing.T) {
	p := render(t, `<style>p::first-letter { initial-letter: 3 }</style><p id=p style="font: 20px/30px x; margin: 0">Abc def ghi jkl</p>`)
	b := byID(t, p, "p")
	var letter *Box
	for _, k := range b.kids {
		if k.pseudo == "first-letter" {
			letter = k
		}
	}
	if letter == nil || !letter.isFloat() {
		t.Fatal("the letter is not a float")
	}
	// The cap height of the fake fonts is 0.7em, their ascent 0.8em.
	size := (2*30 + 14) / 0.7
	base := 5 + 16 + 2*30.0
	if !near(letter.st.FontSize, size) || !near(letter.y-b.y, base-0.8*size) {
		t.Errorf("got the letter %v px at %v, want %v at %v", letter.st.FontSize, letter.y-b.y, size, base-0.8*size)
	}
}
