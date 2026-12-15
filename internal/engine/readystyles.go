package engine

import (
	"strings"
	"sync"
)

// readyCounterStyles are the predefined counter styles of CSS Counter
// Styles 3 that the older code of formatCounter does not know: the numeric
// styles of other scripts, the kana, the cyclic Han ordinals, the
// longhand East Asian styles and ethiopic-numeric. Each is as its
// @counter-style rule in the spec would define it.
var readyCounterStyles = sync.OnceValue(func() map[string]*counterStyle {
	m := map[string]*counterStyle{}
	style := func(system string, syms []string) *counterStyle {
		return &counterStyle{system: system, symbols: syms, negative: [2]string{"-", ""}, suffix: ". ", fallback: "decimal"}
	}
	digits := func(zero rune) []string {
		s := make([]string, 10)
		for i := range s {
			s[i] = string(zero + rune(i))
		}
		return s
	}
	for name, zero := range map[string]rune{
		"arabic-indic": 0x660, "bengali": 0x9e6, "cambodian": 0x17e0, "khmer": 0x17e0,
		"devanagari": 0x966, "gujarati": 0xae6, "gurmukhi": 0xa66, "kannada": 0xce6,
		"lao": 0xed0, "malayalam": 0xd66, "mongolian": 0x1810, "myanmar": 0x1040,
		"oriya": 0xb66, "persian": 0x6f0, "tamil": 0xbe6, "telugu": 0xc66,
		"thai": 0xe50, "tibetan": 0xf20,
	} {
		m[name] = style("numeric", digits(zero))
	}
	cjk := style("numeric", strings.Fields("〇 一 二 三 四 五 六 七 八 九"))
	cjk.ranges = [][2]int{{0, maxCounter}}
	cjk.suffix = "、"
	m["cjk-decimal"] = cjk

	// Hebrew to a higher range than its rule, as the spec allows: the
	// thousands are written as a number of their own with a geresh.
	heb := style("hebrew", nil)
	heb.ranges = [][2]int{{1, 999999}}
	for _, p := range strings.Split("400 ת,300 ש,200 ר,100 ק,90 צ,80 פ,70 ע,60 ס,50 נ,40 מ,30 ל,20 כ,"+
		"19 יט,18 יח,17 יז,16 טז,15 טו,10 י,9 ט,8 ח,7 ז,6 ו,5 ה,4 ד,3 ג,2 ב,1 א", ",") {
		w, s, _ := strings.Cut(p, " ")
		heb.weights = append(heb.weights, atoi(w))
		heb.symbols = append(heb.symbols, s)
	}
	m["hebrew"] = heb

	for name, syms := range map[string]string{
		"hiragana":       "あいうえおかきくけこさしすせそたちつてとなにぬねのはひふへほまみむめもやゆよらりるれろわゐゑをん",
		"hiragana-iroha": "いろはにほへとちりぬるをわかよたれそつねならむうゐのおくやまけふこえてあさきゆめみしゑひもせす",
		"katakana":       "アイウエオカキクケコサシスセソタチツテトナニヌネノハヒフヘホマミムメモヤユヨラリルレロワヰヱヲン",
		"katakana-iroha": "イロハニホヘトチリヌルヲワカヨタレソツネナラムウヰノオクヤマケフコエテアサキユメミシヱヒモセス",
	} {
		cs := style("alphabetic", strings.Split(syms, ""))
		cs.suffix = "、"
		m[name] = cs
	}
	for name, syms := range map[string]string{
		"cjk-earthly-branch": "子丑寅卯辰巳午未申酉戌亥",
		"cjk-heavenly-stem":  "甲乙丙丁戊己庚辛壬癸",
	} {
		cs := style("fixed", strings.Split(syms, ""))
		cs.first = 1
		cs.suffix = "、"
		cs.fallback = "cjk-decimal"
		m[name] = cs
	}

	// The longhand styles, over the extended range of the spec.
	long := func(kind byte, informal bool, digits, markers, groups, neg, suffix string) *counterStyle {
		cs := style("longhand", nil)
		cs.long = &longhand{kind: kind, informal: informal, digits: strings.Fields(digits), markers: strings.Fields(markers), groups: strings.Fields(groups)}
		cs.negative = [2]string{neg, ""}
		cs.suffix = suffix
		cs.fallback = "cjk-decimal"
		cs.ranges = [][2]int{{-maxLonghand, maxLonghand}}
		return cs
	}
	const (
		simp      = "零 一 二 三 四 五 六 七 八 九"
		trad      = simp
		hanja     = simp
		japanese  = "〇 一 二 三 四 五 六 七 八 九"
		informal  = "十 百 千"
		koreanNeg = "마이너스 "
	)
	m["simp-chinese-informal"] = long('c', true, simp, informal, "万 亿 万亿", "负", "、")
	m["simp-chinese-formal"] = long('c', false, "零 壹 贰 叁 肆 伍 陆 柒 捌 玖", "拾 佰 仟", "万 亿 万亿", "负", "、")
	m["trad-chinese-informal"] = long('c', true, trad, informal, "萬 億 兆", "負", "、")
	m["trad-chinese-formal"] = long('c', false, "零 壹 貳 參 肆 伍 陸 柒 捌 玖", "拾 佰 仟", "萬 億 兆", "負", "、")
	m["japanese-informal"] = long('j', true, japanese, informal, "万 億 兆", "マイナス", "、")
	m["japanese-formal"] = long('j', false, "零 壱 弐 参 四 伍 六 七 八 九", "拾 百 阡", "萬 億 兆", "マイナス", "、")
	m["korean-hangul-formal"] = long('k', false, "영 일 이 삼 사 오 육 칠 팔 구", "십 백 천", "만 억 조", koreanNeg, ", ")
	m["korean-hanja-informal"] = long('k', true, hanja, informal, "萬 億 兆", koreanNeg, ", ")
	m["korean-hanja-formal"] = long('k', false, "零 壹 貳 參 四 五 六 七 八 九", "拾 百 仟", "萬 億 兆", koreanNeg, ", ")
	// The names of the current spec, of which the ones above are now
	// legacy aliases.
	for name, alias := range map[string]string{
		"simp-chinese": "simp-chinese-informal", "trad-chinese": "trad-chinese-informal",
		"cjk-ideographic": "trad-chinese-informal", "japanese": "japanese-informal",
		"korean-hangul": "korean-hangul-formal", "korean-hanja": "korean-hanja-informal",
	} {
		m[name] = m[alias]
	}

	eth := style("ethiopic", nil)
	eth.suffix = "/ "
	m["ethiopic-numeric"] = eth
	return m
})

const (
	maxCounter  = 1<<31 - 1
	maxLonghand = 1e16 - 1
)

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

// longhand is the algorithm of the longhand East Asian counter styles:
// Chinese ('c'), Japanese ('j') or Korean ('k'), formal or informal.
type longhand struct {
	kind     byte
	informal bool
	digits   []string // 0 to 9
	markers  []string // of the tens, hundreds and thousands
	groups   []string // of the groups of 10^4, 10^8 and 10^12
}

// format writes a value that is not negative, by the extended algorithm
// of CSS Counter Styles 3.
func (lh *longhand) format(n int) string {
	if n == 0 {
		return lh.digits[0]
	}
	// The groups of four digits, the ones group first.
	var groups []int
	for ; n > 0; n /= 10000 {
		groups = append(groups, n%10000)
	}
	var parts []string // per group, most significant first
	zero := false      // a zero waits to be written, for Chinese
	var b strings.Builder
	for gi := len(groups) - 1; gi >= 0; gi-- {
		g := groups[gi]
		var s strings.Builder
		if g == 0 {
			zero = zero || lh.kind == 'c' && gi != len(groups)-1
			parts = append(parts, "")
			continue
		}
		top := gi == len(groups)-1
		started := false
		for p := 3; p >= 0; p-- {
			d := g
			for range p {
				d /= 10
			}
			d %= 10
			if d == 0 {
				if started || !top {
					zero = zero || lh.kind == 'c'
				}
				continue
			}
			// Trailing zeros of the group are dropped: only zeros
			// followed by a digit are written.
			if zero {
				s.WriteString(lh.digits[0])
				zero = false
			}
			started = true
			drop := false
			switch {
			case p == 0:
			case lh.kind == 'c':
				drop = lh.informal && p == 1 && g >= 10 && g <= 19
			case lh.informal:
				drop = d == 1
			}
			if !drop {
				s.WriteString(lh.digits[d])
			}
			if p > 0 {
				s.WriteString(lh.markers[p-1])
			}
		}
		// Trailing zeros of a group are not written.
		if g%10 == 0 {
			zero = false
		}
		if gi > 0 {
			if lh.kind == 'k' && lh.informal && gi == 1 && g == 1 {
				s.Reset()
			}
			s.WriteString(lh.groups[gi-1])
		}
		parts = append(parts, s.String())
	}
	sep := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		b.WriteString(sep)
		b.WriteString(p)
		if lh.kind == 'k' {
			sep = " "
		}
	}
	return b.String()
}

// ethiopic writes a positive value in the ethiopic-numeric style.
func ethiopic(n int) string {
	if n == 1 {
		return "፩"
	}
	const tens, units = "፲፳፴፵፶፷፸፹፺", "፩፪፫፬፭፮፯፰፱"
	t, u := []rune(tens), []rune(units)
	var groups []int
	for ; n > 0; n /= 100 {
		groups = append(groups, n%100)
	}
	var b strings.Builder
	for i := len(groups) - 1; i >= 0; i-- {
		g := groups[i]
		if g != 0 && !(g == 1 && (i == len(groups)-1 || i%2 == 1)) {
			if g/10 > 0 {
				b.WriteRune(t[g/10-1])
			}
			if g%10 > 0 {
				b.WriteRune(u[g%10-1])
			}
		}
		if i%2 == 1 && g != 0 {
			b.WriteRune('፻')
		} else if i%2 == 0 && i > 0 {
			b.WriteRune('፼')
		}
	}
	return b.String()
}

// basicCounterStyles are the predefined counter styles that formatCounter
// formats itself, as their @counter-style rules in the spec define them:
// a style that extends one has its system, so that its own range or pad
// apply to the algorithm and not to the limits of formatCounter.
var basicCounterStyles = sync.OnceValue(func() map[string]*counterStyle {
	m := map[string]*counterStyle{}
	style := func(system string, syms []string) *counterStyle {
		return &counterStyle{system: system, symbols: syms, negative: [2]string{"-", ""}, suffix: ". ", fallback: "decimal"}
	}
	m["decimal"] = style("numeric", strings.Split("0123456789", ""))
	dlz := *m["decimal"]
	dlz.pad, dlz.padSym = 2, "0"
	m["decimal-leading-zero"] = &dlz
	lower := strings.Split("abcdefghijklmnopqrstuvwxyz", "")
	m["lower-alpha"] = style("alphabetic", lower)
	m["lower-latin"] = m["lower-alpha"]
	m["upper-alpha"] = style("alphabetic", strings.Split("ABCDEFGHIJKLMNOPQRSTUVWXYZ", ""))
	m["upper-latin"] = m["upper-alpha"]
	m["lower-greek"] = style("alphabetic", strings.Split("αβγδεζηθικλμνξοπρστυφχψω", ""))
	for _, upper := range []bool{false, true} {
		cs := style("additive", nil)
		cs.ranges = [][2]int{{1, 3999}}
		cs.weights = []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
		cs.symbols = strings.Fields("m cm d cd c xc l xl x ix v iv i")
		name := "lower-roman"
		if upper {
			cs.symbols = strings.Fields("M CM D CD C XC L XL X IX V IV I")
			name = "upper-roman"
		}
		m[name] = cs
	}
	for name, a := range additiveSymbols {
		cs := style("additive", strings.Split(a.symbols, ""))
		cs.ranges = [][2]int{{1, a.max}}
		cs.weights = a.weights
		m[name] = cs
	}
	m["upper-armenian"] = m["armenian"]
	for name, sym := range map[string]string{
		"disc": "•", "circle": "◦", "square": "▪",
		"disclosure-open": "▾", "disclosure-closed": "▸",
	} {
		cs := style("cyclic", []string{sym})
		cs.suffix = " "
		if d, ok := strings.CutPrefix(name, "disclosure-"); ok {
			cs.disclosure = d
		}
		m[name] = cs
	}
	return m
})
