package engine

import (
	"strings"
	"testing"
)

func TestPhraseStart(t *testing.T) {
	for _, want := range []string{
		"東京へ|行きましょう。",
		"窓ぎわの|トットちゃん",
		"私は|昨日、|友達と|映画を|見ました。",
		"「日本語」の|文章は|読み書きを|お願いします！",
		"食べ物と|取り引きの|話し合い",
		"彼は|「はい」と|言った。|次は|（笑）",
		"2024年に|Webで|公開",
		"一生懸命働きます",
		"これを する",
	} {
		rs := []rune(strings.ReplaceAll(want, "|", ""))
		got := string(rs[0])
		for i := 1; i < len(rs); i++ {
			if phraseStart(rs, i) {
				got += "|"
			}
			got += string(rs[i])
		}
		if got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
}

// auto-phrase breaks lines between phrases, inside one only when it does
// not fit, and not at all in text of another language than Japanese.
func TestAutoPhrase(t *testing.T) {
	for _, c := range []struct{ attrs, want string }{
		{`lang=ja style="width:80px"`, "東京へ|行きまし|ょう"},
		{`lang=ja style="width:120px"`, "東京へ|行きましょう"},
		{`lang=zh style="width:80px"`, "東京へ行|きましょ|う"},
		{`lang=ja style="width:min-content"`, "東京へ|行きましょう"},
		{`lang=ja style="word-break:normal; word-space-transform:space auto-phrase"`, "東京へ 行きましょう"},
	} {
		src := `<!doctype html><style>div{font-size:20px; word-break:auto-phrase}</style><div ` + c.attrs + `>東京へ行きましょう</div>`
		if got := texts(ParseString(src, "http://example.com/").Render(cjkFonts{}, 400, 300, 1)); got != c.want {
			t.Errorf("%s: %s, want %s", c.attrs, got, c.want)
		}
	}
}
