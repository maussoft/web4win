package engine

import (
	"strings"
	"testing"
)

func TestSelection(t *testing.T) {
	// Characters are 10px wide, lines 24px high.
	p := render(t, `<body style="margin:0;font-size:20px"><p style="margin:0;width:100px">aaaa bbbb cccc dddd eeee ffff</p>`)
	a, ok := p.TextPosAt(62, 10)
	b, ok2 := p.TextPosAt(22, 58)
	if !ok || !ok2 {
		t.Fatal("no text found")
	}
	got := p.TextBetween(a, b)
	if want := "bbb\ncccc dddd\nee"; strings.Join(strings.Fields(strings.ReplaceAll(got, "\n", " | ")), " ") != "bbb | cccc dddd | ee" {
		t.Errorf("selected %q, want %q", got, want)
	}
	// Backwards gives the same text.
	if back := p.TextBetween(b, a); back != got {
		t.Errorf("backwards %q, forwards %q", back, got)
	}
	rs := p.SelectionRects(a, b)
	if len(rs) < 3 || rs[0].X != 60 || rs[len(rs)-1].X != 0 || rs[len(rs)-1].Right() != 20 {
		t.Errorf("the selection covers %v", rs)
	}
	// Past the end of a line is its end; below the text is the end of it.
	if pos, _ := p.TextPosAt(300, 10); p.TextBetween(a, pos) != "bbb" && strings.TrimSpace(p.TextBetween(a, pos)) != "bbb" {
		t.Errorf("to the right of the line: %q", p.TextBetween(a, pos))
	}
	if pos, _ := p.TextPosAt(5, 290); pos != p.LastTextPos() && !strings.HasSuffix(p.TextBetween(a, pos), "ffff") {
		t.Errorf("below the text: %q", p.TextBetween(a, pos))
	}
	if !p.OverText(5, 10) || p.OverText(150, 10) {
		t.Error("the text cursor is not over the text only")
	}
}

func TestSelectWordAndParagraph(t *testing.T) {
	// Characters are 10px wide, lines 24px high.
	p := render(t, `<body style="margin:0;font-size:20px"><p style="margin:0 0 20px;width:100px">aaaa bbbb cccc dddd</p><p style="margin:0">eeee</p>`)
	pos, ok := p.CharPosAt(68, 10) // in bbbb, nearer its end
	if !ok {
		t.Fatal("no text found")
	}
	if a, b := p.WordAt(pos); strings.TrimSpace(p.TextBetween(a, b)) != "bbbb" {
		t.Errorf("the word is %q", p.TextBetween(a, b))
	}
	a, b := p.ParagraphAt(pos)
	if got := strings.Join(strings.Fields(p.TextBetween(a, b)), " "); got != "aaaa bbbb cccc dddd" {
		t.Errorf("the paragraph is %q", got)
	}
}
