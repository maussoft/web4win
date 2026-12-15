package engine

import (
	"testing"

	"github.com/maussoft/web4win/internal/css"
)

func TestRuleListAt(t *testing.T) {
	ints := func(v string) ruleList[string] {
		l, ok := parseRuleList(v, func(s string) (string, bool) { return s, s != "" })
		if !ok {
			t.Fatalf("%q does not parse", v)
		}
		return l
	}
	at := func(l ruleList[string], n int) string {
		var s string
		for i := range n {
			v, _ := l.at(i, n)
			s += v
		}
		return s
	}
	for _, c := range []struct {
		list string
		n    int
		want string
	}{
		{"a, b", 5, "ababa"},
		{"a, repeat(2, b, c)", 6, "abcbca"},
		{"a, repeat(auto, b, c), d", 6, "abcbcd"},
		{"repeat(auto, a)", 3, "aaa"},
		// More trailing values than the gaps that the leading ones
		// leave: the first ones are used.
		{"a, b, repeat(auto, x), c, d, e", 4, "abcd"},
		{"a, repeat(auto, x), b", 1, "a"},
	} {
		if got := at(ints(c.list), c.n); got != c.want {
			t.Errorf("%s for %d gaps: %s, want %s", c.list, c.n, got, c.want)
		}
	}
	for _, bad := range []string{"repeat(auto, a), repeat(auto, b)", "repeat(0, a)", "a,", "repeat(2)"} {
		if _, ok := parseRuleList(bad, func(s string) (string, bool) { return s, true }); ok {
			t.Errorf("%q parses", bad)
		}
	}
}

func TestGapStyle(t *testing.T) {
	parent := rootStyle(800, 600, 1)
	s := parent.inherit()
	s.set("color", "blue", parent, "")
	s.set("rule", "2px solid red, repeat(auto, dotted)", parent, "")
	s.set("row-rule-width", "thick", parent, "")
	s.set("column-rule-inset", "1px 2px / overlap-join", parent, "")
	s.set("rule-break", "intersection", parent, "")
	s.set("row-rule-break", "bogus", parent, "")
	s.set("rule-overlap", "column-over-row", parent, "")
	g := &s.Gaps
	if r := s.ruleAt(0, 0, 3); r.w != 2 || r.st != "solid" || r.col != (css.Color{R: 255, A: 255}) {
		t.Errorf("first column rule: %+v", r)
	}
	// The auto repeat has the initial width and colour.
	if r := s.ruleAt(0, 2, 3); r.w != 3 || r.st != "dotted" || r.col != (css.Color{B: 255, A: 255}) {
		t.Errorf("repeated column rule: %+v", r)
	}
	if r := s.ruleAt(1, 1, 3); r.w != 5 || r.st != "dotted" {
		t.Errorf("row rule: %+v", r)
	}
	if g.Inset[0][0].l.Px != 1 || g.Inset[0][1].l.Px != 2 || !g.Inset[0][2].join || !g.Inset[0][3].join {
		t.Errorf("column-rule-inset: %+v", g.Inset[0])
	}
	if g.Break != [2]string{"intersection", "intersection"} || g.Overlap != "column-over-row" {
		t.Errorf("rule-break %v, rule-overlap %q", g.Break, g.Overlap)
	}
	s.set("column-rule-style", "initial", parent, "")
	if r := s.ruleAt(0, 0, 3); r.w != 0 {
		t.Errorf("a rule with the initial style none is painted: %+v", r)
	}
}

// TestGapDecorations checks the segments of a gap: where they break and
// how the insets move their ends.
func TestGapDecorations(t *testing.T) {
	parent := rootStyle(800, 600, 1)
	st := parent.inherit()
	st.set("column-rule", "4px solid red", parent, "")
	cross := &gapLine{row: true, segs: []gapSegment{{s: 0, e: 10, vis: true}}}
	cross.rule = gapRuleAt{w: 6}
	line := func() []*gapLine {
		return []*gapLine{{vert: true, pos: 50,
			segs: []gapSegment{{s: 0, e: 100}, {s: 120, e: 200, split: true}, {s: 220, e: 300}},
			joins: []*gapJoin{{w: 20, crosses: []*gapLine{cross}, lo: 0, hi: 10},
				{w: 20, crosses: []*gapLine{cross}, lo: 0, hi: 10}}}}
	}
	spans := func(rs []gapRect) [][2]float64 {
		var out [][2]float64
		for _, r := range rs {
			out = append(out, [2]float64{r.r.Y, r.r.Bottom()})
		}
		return out
	}
	// normal breaks at the item across the middle segment.
	if got := spans(gapDecorations(st, gapGrid, line())); len(got) != 2 || got[0] != [2]float64{0, 100} || got[1] != [2]float64{220, 300} {
		t.Errorf("normal: %v", got)
	}
	// none goes through it.
	st.set("column-rule-break", "none", parent, "")
	if got := spans(gapDecorations(st, gapGrid, line())); len(got) != 1 || got[0] != [2]float64{0, 300} {
		t.Errorf("none: %v", got)
	}
	// overlap-join at a junction that a crossing rule touches: half the
	// junction and half that rule.
	st.set("column-rule-break", "intersection", parent, "")
	st.set("column-rule-inset", "5px / overlap-join", parent, "")
	if got := spans(gapDecorations(st, gapGrid, line())); len(got) != 2 || got[0] != [2]float64{5, 113} || got[1] != [2]float64{207, 295} {
		t.Errorf("intersection with insets: %v", got)
	}
}
